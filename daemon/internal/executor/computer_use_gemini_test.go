package executor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

func makeSolidTestJPEG(w, h int, c color.RGBA) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75})
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestResolveVisionProvider(t *testing.T) {
	cases := []struct {
		cfg  protocol.VisionConfig
		want string
	}{
		{protocol.VisionConfig{Provider: "auto", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-4-hydrogen"}, "gemini_cu"},
		{protocol.VisionConfig{Provider: "auto", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-3.8-flash"}, "gemini_cu"},
		{protocol.VisionConfig{Provider: "auto", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-2.5-flash"}, "gemini"},
		{protocol.VisionConfig{Provider: "auto", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-2.5-flash"}, "openai"},
		{protocol.VisionConfig{Provider: "auto", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o"}, "openai"},
		{protocol.VisionConfig{Provider: "gemini_cu", BaseURL: "https://my-proxy.example.com", Model: "gemini-4-neon"}, "gemini_cu"},
		{protocol.VisionConfig{Provider: "gemini", BaseURL: "https://my-proxy.example.com", Model: "gemini-2.5-pro"}, "gemini"},
	}
	for _, tc := range cases {
		if got := resolveVisionProvider(tc.cfg); got != tc.want {
			t.Fatalf("resolveVisionProvider(%+v) = %q, want %q", tc.cfg, got, tc.want)
		}
	}
}

func TestSetOfMarksAnnotationAndAXCatalog(t *testing.T) {
	raw := makeSolidTestJPEG(320, 200, color.RGBA{R: 240, G: 240, B: 235, A: 255})
	snap := &macos.AXSnapshot{
		App:     "Google Chrome",
		Window:  "Visor Console",
		Display: 1,
		Trusted: true,
		Elements: []macos.AXElement{
			{ID: 1, Role: "textfield", Label: "搜索框", Value: "hello", CX: 0.45, CY: 0.25, X: 0.25, Y: 0.20, W: 0.40, H: 0.10},
			{ID: 2, Role: "button", Label: "提交", CX: 0.72, CY: 0.25, X: 0.68, Y: 0.20, W: 0.08, H: 0.10},
		},
	}
	cat := macos.FormatAXCatalog(snap)
	if !strings.Contains(cat, "Google Chrome") || !strings.Contains(cat, `[1] textfield "搜索框"`) || !strings.Contains(cat, `[2] button "提交"`) {
		t.Fatalf("unexpected AX catalog:\n%s", cat)
	}
	annotated := macos.AnnotateSetOfMarksJPEG(raw, snap)
	if annotated == "" || annotated == raw {
		t.Fatalf("expected annotated Set-of-Marks JPEG to differ from raw")
	}
	decoded, err := base64.StdEncoding.DecodeString(annotated)
	if err != nil {
		t.Fatalf("invalid base64: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(decoded)); err != nil {
		t.Fatalf("annotated JPEG unreadable: %v", err)
	}
}

func TestGeminiNativeComputerUseLoop_WithAXAndSafetyApproval(t *testing.T) {
	var turn int32
	var sawSafetyAck atomic.Bool
	var sawPrevID atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/interactions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-goog-api-key") != "gem-test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		cur := atomic.AddInt32(&turn, 1)

		w.Header().Set("Content-Type", "application/json")
		switch cur {
		case 1:
			// Turn 1: Click AX element #2 with native Gemini safety_decision = require_confirmation
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "inter_001",
				"steps": []map[string]any{
					{
						"type":    "function_call",
						"call_id": "call_1",
						"name":    "click_element",
						"arguments": map[string]any{
							"element_id": 2,
							"intent":     "点击提交按钮",
							"safety_decision": map[string]any{
								"decision":    "require_confirmation",
								"explanation": "即将点击提交按钮，请确认",
							},
						},
					},
				},
			})
		case 2:
			if prev, _ := req["previous_interaction_id"].(string); prev == "inter_001" {
				sawPrevID.Store(true)
			}
			if inputs, ok := req["input"].([]any); ok && len(inputs) > 0 {
				if fr, ok := inputs[0].(map[string]any); ok {
					if resArr, ok := fr["result"].([]any); ok && len(resArr) > 0 {
						if txtPart, ok := resArr[0].(map[string]any); ok {
							if txt, ok := txtPart["text"].(string); ok {
								var inner map[string]any
								if json.Unmarshal([]byte(txt), &inner) == nil {
									if ack, _ := inner["safety_acknowledgement"].(bool); ack {
										sawSafetyAck.Store(true)
									}
								}
							}
						}
					}
				}
			}
			// Turn 2: Final completion with no function calls
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "inter_002",
				"steps": []map[string]any{
					{
						"type": "model_output",
						"content": []map[string]any{
							{"type": "text", "text": "已成功点击提交按钮并完成操作"},
						},
					},
				},
			})
		}
	}))
	defer srv.Close()

	frameIdx := 0
	var executed []protocol.ComputerUseAction
	approvalCalled := false

	runner := &Runner{
		visionHTTPClient:  srv.Client(),
		visionSettleScale: 0.01,
		captureDisplayFn: func(displayIdx, quality, maxWidth int) (string, int, int, []protocol.DisplayInfo, error) {
			frameIdx++
			if frameIdx == 1 {
				return makeSolidTestJPEG(320, 200, color.RGBA{R: 250, G: 250, B: 250, A: 255}), 1440, 900, nil, nil
			}
			return makeSolidTestJPEG(320, 200, color.RGBA{R: 40, G: 180, B: 90, A: 255}), 1440, 900, nil, nil
		},
		captureAXTreeFn: func(displayIdx, maxElements int) (*macos.AXSnapshot, error) {
			return &macos.AXSnapshot{
				App:     "Safari",
				Window:  "Demo",
				Display: 1,
				Trusted: true,
				Elements: []macos.AXElement{
					{ID: 2, Role: "button", Label: "提交", CX: 0.725, CY: 0.315, X: 0.68, Y: 0.28, W: 0.09, H: 0.07},
				},
			}, nil
		},
		executeGUIFn: func(act protocol.ComputerUseAction) error {
			executed = append(executed, act)
			return nil
		},
		getCursorPosFn: func() (float64, float64, bool) { return 500, 300, true },
	}

	task := protocol.TaskDispatchPayload{
		Prompt:       "点击提交按钮",
		ExecutorType: protocol.ExecutorComputerUse,
		Vision: &protocol.VisionConfig{
			Provider: "gemini_cu",
			BaseURL:  srv.URL,
			APIKey:   "gem-test-key",
			Model:    "gemini-4-hydrogen",
			MaxStep:  6,
			Display:  1,
		},
	}

	status, exitCode, summary := runner.runAutonomousVisionLoop(context.Background(), task, nil, Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
		OnNeedApproval: func(toolName, description, preview string) (bool, error) {
			approvalCalled = true
			return true, nil
		},
	})

	if status != protocol.StatusDone || exitCode != 0 {
		t.Fatalf("expected StatusDone/0, got %s/%d summary=%q", status, exitCode, summary)
	}
	if !approvalCalled {
		t.Fatalf("expected Gemini safety_decision to trigger OnNeedApproval")
	}
	if !sawPrevID.Load() || !sawSafetyAck.Load() {
		t.Fatalf("expected previous_interaction_id and safety_acknowledgement=true in turn 2 (prev=%v ack=%v)", sawPrevID.Load(), sawSafetyAck.Load())
	}
	if len(executed) != 1 || math.Abs(executed[0].XNorm-0.725) > 0.001 || math.Abs(executed[0].YNorm-0.315) > 0.001 {
		t.Fatalf("expected exact AX coordinate click (0.725, 0.315), got %+v", executed)
	}
}

func TestGeminiNativeComputerUseLoop_FallbackToGenerateContent(t *testing.T) {
	var genCalled atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/interactions" {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1beta/models/gemini-4-hydrogen:generateContent") {
			c := genCalled.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if c == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"candidates": []map[string]any{
						{"content": map[string]any{"parts": []map[string]any{
							{"text": `{"thought":"点击标号1搜索框","risk_level":"low","action":{"action":"click","target_id":1}}`},
						}}},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{
					{"content": map[string]any{"parts": []map[string]any{
						{"text": `{"thought":"已完成搜索框点击","risk_level":"low","action":{"action":"done"}}`},
					}}},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	var executed []protocol.ComputerUseAction
	frame := 0
	runner := &Runner{
		visionHTTPClient:  srv.Client(),
		visionSettleScale: 0.01,
		captureDisplayFn: func(displayIdx, quality, maxWidth int) (string, int, int, []protocol.DisplayInfo, error) {
			frame++
			if frame == 1 {
				return makeSolidTestJPEG(320, 200, color.RGBA{R: 255, G: 255, B: 255, A: 255}), 1440, 900, nil, nil
			}
			return makeSolidTestJPEG(320, 200, color.RGBA{R: 30, G: 30, B: 30, A: 255}), 1440, 900, nil, nil
		},
		captureAXTreeFn: func(displayIdx, maxElements int) (*macos.AXSnapshot, error) {
			return &macos.AXSnapshot{
				App: "Chrome",
				Elements: []macos.AXElement{
					{ID: 1, Role: "search", Label: "搜索", CX: 0.41, CY: 0.12, X: 0.25, Y: 0.10, W: 0.32, H: 0.04},
				},
			}, nil
		},
		executeGUIFn: func(act protocol.ComputerUseAction) error {
			executed = append(executed, act)
			return nil
		},
		getCursorPosFn: func() (float64, float64, bool) { return 400, 200, true },
	}

	task := protocol.TaskDispatchPayload{
		Prompt:       "点击搜索框",
		ExecutorType: protocol.ExecutorComputerUse,
		Vision: &protocol.VisionConfig{
			Provider: "gemini_cu",
			BaseURL:  srv.URL,
			APIKey:   "gem-test-key",
			Model:    "gemini-4-hydrogen",
			MaxStep:  6,
			Display:  1,
		},
	}

	status, code, summary := runner.runAutonomousVisionLoop(context.Background(), task, nil, Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
	})
	if status != protocol.StatusDone || code != 0 {
		t.Fatalf("expected StatusDone/0 after fallback, got %s/%d summary=%q", status, code, summary)
	}
	if genCalled.Load() != 2 {
		t.Fatalf("expected 2 generateContent calls after fallback, got %d", genCalled.Load())
	}
	if len(executed) != 1 || math.Abs(executed[0].XNorm-0.41) > 0.001 || math.Abs(executed[0].YNorm-0.12) > 0.001 {
		t.Fatalf("expected AX fallback click at (0.41, 0.12), got %+v", executed)
	}
}
