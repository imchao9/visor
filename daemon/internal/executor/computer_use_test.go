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
	"sync"
	"sync/atomic"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func makeTestJPEG(t *testing.T, w, h int, variant int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.RGBA
			switch variant {
			case 0:
				// Left dark, right bright
				if x < w/2 {
					c = color.RGBA{R: 30, G: 35, B: 45, A: 255}
				} else {
					c = color.RGBA{R: 235, G: 235, B: 235, A: 255}
				}
			case 1:
				// Top bright, bottom dark
				if y < h/2 {
					c = color.RGBA{R: 240, G: 240, B: 245, A: 255}
				} else {
					c = color.RGBA{R: 20, G: 25, B: 30, A: 255}
				}
			default:
				// Checkerboard
				if ((x/32)+(y/32))%2 == 0 {
					c = color.RGBA{R: 220, G: 220, B: 220, A: 255}
				} else {
					c = color.RGBA{R: 40, G: 40, B: 40, A: 255}
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestNormalizeVisionActionCoordsAndAliases(t *testing.T) {
	// 1. Pixel coordinates on 1440x900
	act := protocol.ComputerUseAction{Action: "left_click", XNorm: 720, YNorm: 450}
	rescaled := normalizeVisionAction(&act, 2, 1440, 900)
	if !rescaled || act.Action != "click" || act.Display != 2 {
		t.Fatalf("unexpected normalized action: rescaled=%v act=%+v", rescaled, act)
	}
	if math.Abs(act.XNorm-0.5) > 0.001 || math.Abs(act.YNorm-0.5) > 0.001 {
		t.Fatalf("expected (0.5, 0.5), got (%.3f, %.3f)", act.XNorm, act.YNorm)
	}

	// 2. 0..1000 coordinate space (y=960 > h=900 detects 0..1000 cleanly)
	drag := protocol.ComputerUseAction{Action: "swipe", XNorm: 200, YNorm: 960, EndXNorm: 800, EndYNorm: 960}
	rescaled = normalizeVisionAction(&drag, 1, 1440, 900)
	if !rescaled || drag.Action != "drag" {
		t.Fatalf("expected drag rescaled, got rescaled=%v act=%+v", rescaled, drag)
	}
	if math.Abs(drag.XNorm-0.2) > 0.001 || math.Abs(drag.YNorm-0.96) > 0.001 ||
		math.Abs(drag.EndXNorm-0.8) > 0.001 || math.Abs(drag.EndYNorm-0.96) > 0.001 {
		t.Fatalf("unexpected 0..1000 normalized drag coords: %+v", drag)
	}

	// 3. Standard 0..1 stays unchanged & aliases canonicalize
	hk := protocol.ComputerUseAction{Action: "press_key", Keys: []string{"cmd", "l"}}
	if normalizeVisionAction(&hk, 1, 1440, 900) {
		t.Fatalf("hotkey should not report rescaled")
	}
	if hk.Action != "hotkey" {
		t.Fatalf("expected press_key -> hotkey, got %q", hk.Action)
	}
}

func TestAnnotateVisionTargetJPEGDrawsOrangeCrosshair(t *testing.T) {
	base := makeTestJPEG(t, 320, 200, 0)
	annotated := annotateVisionTargetJPEG(base, protocol.ComputerUseAction{
		Action: "click", XNorm: 0.5, YNorm: 0.5,
	}, 1)
	if annotated == base {
		t.Fatalf("expected annotated JPEG to differ from original")
	}
	raw, err := base64.StdEncoding.DecodeString(annotated)
	if err != nil {
		t.Fatalf("decode annotated b64: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode annotated jpeg: %v", err)
	}
	// Center pixel at (160, 100) should be strongly reddish-orange (#E85D2A)
	r, g, b, _ := img.At(160, 100).RGBA()
	if r>>8 < 180 || b>>8 > 100 || (r>>8) <= (g>>8) {
		t.Fatalf("expected orange marker at center, got RGB=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestAutonomousVisionLoopRetriesTransientAndHandlesArrayContent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch n {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream 502"))
		case 2:
			// Return multimodal array-style content for step 1 click
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": []map[string]any{
							{"type": "text", "text": `{"thought":"点击搜索按钮","action":{"action":"click","x_norm":0.5,"y_norm":0.5}}`},
						},
					},
				}},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `{"thought":"页面已打开，任务完成","action":{"action":"done"}}`,
					},
				}},
			})
		}
	}))
	defer srv.Close()

	runner, err := NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner.visionHTTPClient = srv.Client()
	runner.visionSettleScale = 0.005

	frame0 := makeTestJPEG(t, 320, 200, 0)
	frame1 := makeTestJPEG(t, 320, 200, 1)
	var frameStep atomic.Int32
	runner.captureDisplayFn = func(displayIdx, quality, maxWidth int) (string, int, int, []protocol.DisplayInfo, error) {
		if frameStep.Add(1) == 1 {
			return frame0, 1440, 900, nil, nil
		}
		return frame1, 1440, 900, nil, nil
	}
	var executed []protocol.ComputerUseAction
	runner.executeGUIFn = func(act protocol.ComputerUseAction) error {
		executed = append(executed, act)
		return nil
	}
	runner.getCursorPosFn = func() (float64, float64, bool) { return 720, 450, true }

	var artifacts []string
	status, code, summary := runner.runAutonomousVisionLoop(context.Background(), protocol.TaskDispatchPayload{
		Prompt: "打开搜索",
		Vision: &protocol.VisionConfig{BaseURL: srv.URL, APIKey: "sk-test", Model: "vision-test", MaxStep: 5},
	}, nil, Callbacks{
		OnLog: func(_, _ string) {},
		OnArtifact: func(name, _, _ string) {
			artifacts = append(artifacts, name)
		},
	})

	if status != protocol.StatusDone || code != 0 {
		t.Fatalf("expected done/0, got %s/%d (summary=%s)", status, code, summary)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 HTTP calls (1 retry + step1 + step2), got %d", calls.Load())
	}
	if len(executed) != 1 || executed[0].Action != "click" {
		t.Fatalf("expected 1 click executed, got %+v", executed)
	}
	if len(artifacts) < 2 {
		t.Fatalf("expected annotated step + done artifacts, got %v", artifacts)
	}
}

func TestAutonomousVisionLoopSurfacesUnsupportedVisionModelImmediately(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"unknown variant image_url, expected text"}}`))
	}))
	defer srv.Close()

	runner, _ := NewRunner(t.TempDir())
	runner.visionHTTPClient = srv.Client()
	runner.visionSettleScale = 0.005
	frame := makeTestJPEG(t, 200, 150, 0)
	runner.captureDisplayFn = func(int, int, int) (string, int, int, []protocol.DisplayInfo, error) {
		return frame, 1440, 900, nil, nil
	}

	status, code, summary := runner.runAutonomousVisionLoop(context.Background(), protocol.TaskDispatchPayload{
		Prompt: "帮我点开浏览器",
		Vision: &protocol.VisionConfig{BaseURL: srv.URL, APIKey: "sk-test", Model: "deepseek-chat", MaxStep: 5},
	}, nil, Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
	})

	if status != protocol.StatusFailed || code != 1 {
		t.Fatalf("expected failed/1, got %s/%d", status, code)
	}
	if calls.Load() != 1 {
		t.Fatalf("non-retryable unsupported_vision should fail fast without retries, got %d calls", calls.Load())
	}
	if !strings.Contains(summary, "不支持图片视觉输入") {
		t.Fatalf("expected actionable Chinese error message, got %q", summary)
	}
}

func TestAutonomousVisionLoopStuckDetectionAbortsGracefully(t *testing.T) {
	var sawRecoveryHint atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body bytes.Buffer
		_, _ = body.ReadFrom(r.Body)
		if strings.Contains(body.String(), "系统纠偏提示") {
			sawRecoveryHint.Store(true)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"thought":"再次尝试点击按钮","action":{"action":"click","x_norm":0.3,"y_norm":0.4}}`,
				},
			}},
		})
	}))
	defer srv.Close()

	runner, _ := NewRunner(t.TempDir())
	runner.visionHTTPClient = srv.Client()
	runner.visionSettleScale = 0.005
	sameFrame := makeTestJPEG(t, 240, 160, 0)
	runner.captureDisplayFn = func(int, int, int) (string, int, int, []protocol.DisplayInfo, error) {
		return sameFrame, 1440, 900, nil, nil
	}
	runner.executeGUIFn = func(protocol.ComputerUseAction) error { return nil }
	runner.getCursorPosFn = func() (float64, float64, bool) { return 432, 360, true }

	status, code, summary := runner.runAutonomousVisionLoop(context.Background(), protocol.TaskDispatchPayload{
		Prompt: "点某个无响应按钮",
		Vision: &protocol.VisionConfig{BaseURL: srv.URL, APIKey: "sk-test", Model: "vision-test", MaxStep: 12},
	}, nil, Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
	})

	if status != protocol.StatusPendingReview || code != 0 {
		t.Fatalf("expected pending_review/0 on stuck abort, got %s/%d (summary=%s)", status, code, summary)
	}
	if !sawRecoveryHint.Load() {
		t.Fatalf("expected stuck recovery hint to be injected before aborting")
	}
	if !strings.Contains(summary, "避免原地死循环") {
		t.Fatalf("expected stuck summary, got %q", summary)
	}
}

func TestAutonomousVisionLoopPhysicalMouseFailSafe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"thought":"点击下一步","action":{"action":"click","x_norm":0.4,"y_norm":0.4}}`,
				},
			}},
		})
	}))
	defer srv.Close()

	runner, _ := NewRunner(t.TempDir())
	runner.visionHTTPClient = srv.Client()
	runner.visionSettleScale = 0.005

	var step atomic.Int32
	f0 := makeTestJPEG(t, 240, 160, 0)
	f1 := makeTestJPEG(t, 240, 160, 1)
	runner.captureDisplayFn = func(int, int, int) (string, int, int, []protocol.DisplayInfo, error) {
		if step.Add(1) == 1 {
			return f0, 1440, 900, nil, nil
		}
		return f1, 1440, 900, nil, nil
	}
	var execCount atomic.Int32
	runner.executeGUIFn = func(protocol.ComputerUseAction) error {
		execCount.Add(1)
		return nil
	}

	// After step 1 click, AI cursor is recorded at (500, 300). Before step 2 click, human moves cursor to (900, 300)!
	var posCalls atomic.Int32
	runner.getCursorPosFn = func() (float64, float64, bool) {
		if posCalls.Add(1) == 1 {
			return 500, 300, true
		}
		return 900, 300, true
	}

	status, code, summary := runner.runAutonomousVisionLoop(context.Background(), protocol.TaskDispatchPayload{
		Prompt: "自动操作",
		Vision: &protocol.VisionConfig{BaseURL: srv.URL, APIKey: "sk-test", Model: "vision-test", MaxStep: 8},
	}, nil, Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
	})

	if status != protocol.StatusPendingReview || code != 0 {
		t.Fatalf("expected pending_review/0 on mouse fail-safe, got %s/%d (%s)", status, code, summary)
	}
	if execCount.Load() != 1 {
		t.Fatalf("expected step 2 click NOT to execute after human mouse takeover, executed=%d", execCount.Load())
	}
	if !strings.Contains(summary, "急停") {
		t.Fatalf("expected fail-safe message, got %q", summary)
	}
}

func TestAutonomousVisionLoopHighRiskApprovalGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"thought":"点击立即支付按钮完成扣款","risk_level":"high","risk_reason":"确认支付订单","action":{"action":"click","x_norm":0.6,"y_norm":0.8}}`,
				},
			}},
		})
	}))
	defer srv.Close()

	runner, _ := NewRunner(t.TempDir())
	runner.visionHTTPClient = srv.Client()
	runner.visionSettleScale = 0.005
	frame := makeTestJPEG(t, 240, 160, 0)
	runner.captureDisplayFn = func(int, int, int) (string, int, int, []protocol.DisplayInfo, error) {
		return frame, 1440, 900, nil, nil
	}

	var executed atomic.Int32
	runner.executeGUIFn = func(protocol.ComputerUseAction) error {
		executed.Add(1)
		return nil
	}

	var mu sync.Mutex
	var events []string
	status, code, summary := runner.runAutonomousVisionLoop(context.Background(), protocol.TaskDispatchPayload{
		Prompt: "帮我下单",
		Vision: &protocol.VisionConfig{BaseURL: srv.URL, APIKey: "sk-test", Model: "vision-test", MaxStep: 5},
	}, nil, Callbacks{
		OnLog: func(_, _ string) {},
		OnArtifact: func(name, _, _ string) {
			mu.Lock()
			events = append(events, "artifact:"+name)
			mu.Unlock()
		},
		OnNeedApproval: func(tool, reason, preview string) (bool, error) {
			mu.Lock()
			events = append(events, "approval:"+tool+":"+reason)
			mu.Unlock()
			return false, nil
		},
	})

	if status != protocol.StatusBlocked || code != 1 {
		t.Fatalf("expected blocked/1 when payment denied, got %s/%d (%s)", status, code, summary)
	}
	if executed.Load() != 0 {
		t.Fatalf("high-risk click must not execute when denied")
	}
	if len(events) < 2 || !strings.HasPrefix(events[0], "artifact:vision_approval_") || !strings.HasPrefix(events[1], "approval:computer_use:") {
		t.Fatalf("expected annotated screenshot uploaded BEFORE approval prompt, got events=%v", events)
	}
}
