package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

var errFallbackToGenerateContent = errors.New("gemini interactions unsupported; fallback to generateContent")

const defaultGeminiBaseURL = "https://generativelanguage.googleapis.com"

// resolveVisionProvider picks the wire protocol for Computer Use:
// - "gemini_cu": Gemini Native Computer Use (/v1/interactions with environment="desktop")
// - "gemini":    Gemini Native Multimodal (/v1beta/models/{model}:generateContent)
// - "openai":    OpenAI-compatible (/chat/completions)
func resolveVisionProvider(cfg protocol.VisionConfig) string {
	explicit := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if explicit == "gemini_cu" || explicit == "gemini" || explicit == "openai" {
		return explicit
	}
	baseLower := strings.ToLower(strings.TrimSpace(cfg.BaseURL))
	modelLower := strings.ToLower(strings.TrimSpace(cfg.Model))

	// OpenAI-compatible Gemini endpoint explicitly contains /openai
	if strings.Contains(baseLower, "/openai") {
		return "openai"
	}
	isGeminiHost := baseLower == "" || strings.Contains(baseLower, "generativelanguage.googleapis.com")
	isGeminiModel := strings.HasPrefix(modelLower, "gemini")
	if isGeminiHost && isGeminiModel {
		if strings.HasPrefix(modelLower, "gemini-4") || strings.HasPrefix(modelLower, "gemini-3") {
			return "gemini_cu"
		}
		return "gemini"
	}
	if strings.Contains(baseLower, "generativelanguage.googleapis.com") {
		return "gemini"
	}
	return "openai"
}

func normalizeGeminiRootURL(baseURL string) string {
	u := strings.TrimSpace(baseURL)
	if u == "" {
		return defaultGeminiBaseURL
	}
	u = strings.TrimRight(u, "/")
	for _, suffix := range []string{"/v1beta/openai", "/v1/openai", "/v1beta", "/v1"} {
		if strings.HasSuffix(strings.ToLower(u), suffix) {
			u = strings.TrimRight(u[:len(u)-len(suffix)], "/")
			break
		}
	}
	if u == "" {
		return defaultGeminiBaseURL
	}
	return u
}

func (r *Runner) captureAXTree(displayIdx, maxElements int) (*macos.AXSnapshot, error) {
	if r.captureAXTreeFn != nil {
		return r.captureAXTreeFn(displayIdx, maxElements)
	}
	return macos.CaptureAXTree(displayIdx, maxElements)
}

func resolveActionAXTarget(act *protocol.ComputerUseAction, ax *macos.AXSnapshot) (string, bool) {
	if act == nil || act.TargetElementID <= 0 || ax == nil {
		return "", false
	}
	el, ok := ax.FindByID(act.TargetElementID)
	if !ok {
		return "", false
	}
	act.XNorm = el.CX
	act.YNorm = el.CY
	label := el.Label
	if label == "" {
		label = el.Role
	}
	return fmt.Sprintf("#%d %s (%q)", el.ID, el.Role, truncate(label, 24)), true
}

// --- Gemini Native Computer Use (/v1/interactions, environment="desktop") ---

type geminiInteractionResp struct {
	ID    string                  `json:"id"`
	Steps []geminiInteractionStep `json:"steps"`
}

type geminiInteractionStep struct {
	Type      string                    `json:"type"` // function_call | model_output | thought
	ID        string                    `json:"id,omitempty"`
	CallID    string                    `json:"call_id,omitempty"`
	Name      string                    `json:"name,omitempty"`
	Arguments map[string]any            `json:"arguments,omitempty"`
	Content   []geminiInteractionOutput `json:"content,omitempty"`
}

type geminiInteractionOutput struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

func geminiComputerUseTools() []map[string]any {
	return []map[string]any{
		{
			"type":                              "computer_use",
			"environment":                       "desktop",
			"enable_prompt_injection_detection": true,
		},
		{
			"type":        "function",
			"name":        "open_app",
			"description": "Directly launches or activates a macOS application by name (e.g., 'Google Chrome', 'Safari', 'WeChat', 'Messages', 'Finder', 'Notes'). Prefer this over hunting for Dock icons.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"app_name": map[string]any{"type": "string", "description": "macOS application name"},
					"intent":   map[string]any{"type": "string", "description": "Short Chinese summary of why opening this app"},
				},
				"required": []string{"app_name"},
			},
		},
		{
			"type":        "function",
			"name":        "open_url",
			"description": "Directly opens an http/https URL in the user's default browser without manually clicking the address bar.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":    map[string]any{"type": "string", "description": "Full https:// or http:// URL"},
					"intent": map[string]any{"type": "string", "description": "Short Chinese summary of why opening this URL"},
				},
				"required": []string{"url"},
			},
		},
		{
			"type":        "function",
			"name":        "click_element",
			"description": "Clicks (or types into) a numbered macOS Accessibility UI element from the provided Set-of-Marks element list with 100% pixel accuracy.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"element_id":  map[string]any{"type": "integer", "description": "The 1-based [N] number from the screenshot badge and AX element list"},
					"click_type":  map[string]any{"type": "string", "enum": []string{"click", "double_click", "right_click", "clear_input", "replace_input"}, "description": "Optional action type (default click)"},
					"text":        map[string]any{"type": "string", "description": "Optional text to type after clicking"},
					"press_enter": map[string]any{"type": "boolean", "description": "Press Enter after typing"},
					"intent":      map[string]any{"type": "string", "description": "Short Chinese summary of this action"},
				},
				"required": []string{"element_id"},
			},
		},
		{
			"type":        "function",
			"name":        "yield_to_user",
			"description": "Pause automation and hand control back to the user when encountering CAPTCHA, 2FA/OTP login, payment confirmation, or ambiguous choices requiring human judgment.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reason": map[string]any{"type": "string", "description": "Clear Chinese explanation of what the user needs to do"},
				},
				"required": []string{"reason"},
			},
		},
	}
}

func (r *Runner) postGeminiInteraction(ctx context.Context, cfg protocol.VisionConfig, prevID string, input any) (geminiInteractionResp, error) {
	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		modelName = "gemini-4-hydrogen"
	}
	payload := map[string]any{
		"model": modelName,
		"input": input,
		"tools": geminiComputerUseTools(),
	}
	if prevID != "" {
		payload["previous_interaction_id"] = prevID
	} else {
		payload["system_instruction"] = "你是运行在用户 macOS 电脑上的专业 Computer Use 操控代理。请使用中文简洁说明每一步 intent 和最终总结；打开应用优先用 open_app，打开网址优先用 open_url，截图中带有橘色编号 [N] 且在控件列表中的按钮/输入框优先用 click_element 以获得 100% 精准点击；遇到验证码、二次认证、登录密码或需人工判断的场景调用 yield_to_user；任务完成后直接用简洁中文总结结果，不再发起工具调用。"
	}

	raw, _ := json.Marshal(payload)
	endpoint := normalizeGeminiRootURL(cfg.BaseURL) + "/v1/interactions"
	httpCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(httpCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return geminiInteractionResp{}, &visionAPIError{Retryable: false, Category: "request", Message: "构造 Gemini Interactions 请求失败: " + err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", strings.TrimSpace(cfg.APIKey))

	resp, err := r.visionClient().Do(req)
	if err != nil {
		return geminiInteractionResp{}, &visionAPIError{Retryable: true, Category: "network", Message: "Gemini Computer Use 网络请求失败: " + err.Error()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		if prevID == "" && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNotImplemented || resp.StatusCode == http.StatusBadRequest) {
			lower := strings.ToLower(string(body))
			if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNotImplemented ||
				strings.Contains(lower, "computer_use") || strings.Contains(lower, "interactions") ||
				strings.Contains(lower, "not supported") || strings.Contains(lower, "unknown") {
				return geminiInteractionResp{}, fmt.Errorf("%w: HTTP %d %s", errFallbackToGenerateContent, resp.StatusCode, truncate(strings.TrimSpace(string(body)), 160))
			}
		}
		return geminiInteractionResp{}, classifyVisionHTTPError(resp.StatusCode, modelName, string(body))
	}

	var parsed geminiInteractionResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return geminiInteractionResp{}, &visionAPIError{Retryable: true, Category: "parse_json", Message: "解析 Gemini Interactions 响应失败: " + err.Error()}
	}
	return parsed, nil
}

func (r *Runner) postGeminiInteractionWithRetry(ctx context.Context, cfg protocol.VisionConfig, prevID string, input any, cb Callbacks) (geminiInteractionResp, error) {
	var lastErr error
	for attempt := 0; attempt <= visionRequestMaxRetries; attempt++ {
		if attempt > 0 {
			backoff := r.scaledDuration(time.Duration(attempt) * 700 * time.Millisecond)
			cb.OnLog("system", fmt.Sprintf("[Gemini ComputerUse 重试] 请求异常（%v），%v 后第 %d 次重试...\n", truncate(lastErr.Error(), 90), backoff, attempt))
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return geminiInteractionResp{}, ctx.Err()
			}
		}
		res, err := r.postGeminiInteraction(ctx, cfg, prevID, input)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if errors.Is(err, errFallbackToGenerateContent) {
			return geminiInteractionResp{}, err
		}
		var vErr *visionAPIError
		if errors.As(err, &vErr) && !vErr.Retryable {
			return geminiInteractionResp{}, err
		}
		if ctx.Err() != nil {
			return geminiInteractionResp{}, ctx.Err()
		}
	}
	return geminiInteractionResp{}, lastErr
}

func argFloat(args map[string]any, key string) (float64, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func argInt(args map[string]any, key string) (int, bool) {
	f, ok := argFloat(args, key)
	if !ok {
		return 0, false
	}
	return int(math.Round(f)), true
}

func argString(args map[string]any, key string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func argBool(args map[string]any, key string) bool {
	v, ok := args[key]
	if !ok || v == nil {
		return false
	}
	b, _ := v.(bool)
	return b
}

func argStringSlice(args map[string]any, key string) []string {
	v, ok := args[key]
	if !ok || v == nil {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func extractGeminiSafetyDecision(args map[string]any) (decision, explanation string) {
	raw, ok := args["safety_decision"]
	if !ok || raw == nil {
		return "", ""
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return "", ""
	}
	return strings.ToLower(argString(m, "decision")), argString(m, "explanation")
}

// mapGeminiDesktopCall translates an official Gemini Computer Use function_call (0..999 coordinates)
// or custom macOS extension call into an Visor ComputerUseAction.
func mapGeminiDesktopCall(name string, args map[string]any, displayIdx int, ax *macos.AXSnapshot) (visionDecision, string, bool) {
	intent := argString(args, "intent")
	if intent == "" {
		intent = argString(args, "reason")
	}
	fname := strings.ToLower(strings.TrimSpace(name))
	dec := visionDecision{
		Thought: intent,
		Action:  protocol.ComputerUseAction{Display: displayIdx},
	}

	scale1000 := func(v float64) float64 {
		if v > 1.0 {
			v = v / 1000.0
		}
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}

	switch fname {
	case "yield_to_user":
		dec.Action.Action = "yield_to_user"
		dec.Action.Text = argString(args, "reason")
		return dec, "", true

	case "open_app":
		dec.Action.Action = "open_app"
		dec.Action.AppName = argString(args, "app_name")
		return dec, "", true

	case "open_url", "navigate":
		dec.Action.Action = "open_url"
		dec.Action.URL = argString(args, "url")
		return dec, "", true

	case "click_element":
		elID, _ := argInt(args, "element_id")
		clickType := strings.ToLower(argString(args, "click_type"))
		txt := argString(args, "text")
		enter := argBool(args, "press_enter")
		dec.Action.TargetElementID = elID
		if txt != "" {
			if clickType == "replace_input" {
				if enter {
					dec.Action.Action = "replace_input_enter"
				} else {
					dec.Action.Action = "replace_input"
				}
			} else {
				if enter {
					dec.Action.Action = "click_and_type_enter"
				} else {
					dec.Action.Action = "click_and_type"
				}
			}
			dec.Action.Text = txt
		} else {
			switch clickType {
			case "double_click", "right_click", "clear_input":
				dec.Action.Action = clickType
			default:
				dec.Action.Action = "click"
			}
		}
		label, ok := resolveActionAXTarget(&dec.Action, ax)
		if !ok {
			return dec, fmt.Sprintf("未在当前 AX 控件树中找到标号 #%d", elID), false
		}
		return dec, label, true

	case "click", "double_click", "triple_click", "middle_click", "right_click", "mouse_down", "mouse_up", "move":
		x, _ := argFloat(args, "x")
		y, _ := argFloat(args, "y")
		dec.Action.Action = fname
		dec.Action.XNorm = scale1000(x)
		dec.Action.YNorm = scale1000(y)
		return dec, "", true

	case "drag_and_drop":
		sx, _ := argFloat(args, "start_x")
		sy, _ := argFloat(args, "start_y")
		ex, _ := argFloat(args, "end_x")
		ey, _ := argFloat(args, "end_y")
		dec.Action.Action = "drag"
		dec.Action.XNorm = scale1000(sx)
		dec.Action.YNorm = scale1000(sy)
		dec.Action.EndXNorm = scale1000(ex)
		dec.Action.EndYNorm = scale1000(ey)
		return dec, "", true

	case "type":
		txt := argString(args, "text")
		enter := argBool(args, "press_enter")
		x, hasX := argFloat(args, "x")
		y, hasY := argFloat(args, "y")
		dec.Action.Text = txt
		if hasX && hasY {
			dec.Action.XNorm = scale1000(x)
			dec.Action.YNorm = scale1000(y)
			if enter {
				dec.Action.Action = "click_and_type_enter"
			} else {
				dec.Action.Action = "click_and_type"
			}
		} else {
			if enter {
				dec.Action.Action = "type_enter"
			} else {
				dec.Action.Action = "type"
			}
		}
		return dec, "", true

	case "press_key", "key_down", "key_up":
		k := argString(args, "key")
		dec.Action.Action = "hotkey"
		if k != "" {
			dec.Action.Keys = []string{k}
		}
		return dec, "", true

	case "hotkey":
		dec.Action.Action = "hotkey"
		dec.Action.Keys = argStringSlice(args, "keys")
		return dec, "", true

	case "scroll":
		x, hasX := argFloat(args, "x")
		y, hasY := argFloat(args, "y")
		if hasX && hasY {
			dec.Action.XNorm = scale1000(x)
			dec.Action.YNorm = scale1000(y)
		} else {
			dec.Action.XNorm = 0.5
			dec.Action.YNorm = 0.5
		}
		dir := strings.ToLower(argString(args, "direction"))
		mag, hasMag := argInt(args, "magnitude_in_pixels")
		if !hasMag || mag <= 0 {
			mag = 300
		}
		ticks := int(math.Round(float64(mag) / 50.0))
		if ticks < 2 {
			ticks = 2
		}
		if ticks > 18 {
			ticks = 18
		}
		dec.Action.Action = "scroll"
		switch dir {
		case "up":
			dec.Action.DeltaY = ticks
		case "left":
			dec.Action.DeltaX = ticks
		case "right":
			dec.Action.DeltaX = -ticks
		default: // down
			dec.Action.DeltaY = -ticks
		}
		return dec, "", true

	case "wait":
		sec, hasSec := argFloat(args, "seconds")
		if !hasSec || sec <= 0 {
			sec = 1
		}
		dec.Action.Action = "wait"
		dec.Action.WaitMs = int(sec * 1000)
		return dec, "", true

	case "take_screenshot":
		dec.Action.Action = "screenshot"
		return dec, "", true

	default:
		return dec, fmt.Sprintf("不支持的动作 %q", fname), false
	}
}

// runGeminiNativeComputerUseLoop runs a stateful multi-turn Gemini Computer Use (/v1/interactions) loop
// enhanced with macOS AXUIElement Set-of-Marks grounding, perceptual stuck detection, physical mouse Fail-Safe,
// and native safety_decision -> Visor mobile approval integration.
func (r *Runner) runGeminiNativeComputerUseLoop(
	ctx context.Context,
	task protocol.TaskDispatchPayload,
	localAtts []MaterializedAttachment,
	cb Callbacks,
	sc *ScreenshotController,
	displayIdx, maxSteps int,
) (string, int, string, bool) {
	cb.OnLog("system", fmt.Sprintf("[Gemini ComputerUse] 启动原生桌面控屏（模型=%s，显示器 %d，最多 %d 步，已启用 AX 控件树标框 + 人工急停 + 安全审批）\n",
		task.Vision.Model, displayIdx, maxSteps))
	diag.Record("computer_use", "start_gemini_cu", map[string]any{
		"display":   displayIdx,
		"model":     task.Vision.Model,
		"max_steps": maxSteps,
	})

	emitVisionArtifact := func(name, b64, stage string, step int) {
		if b64 == "" {
			return
		}
		now := time.Now()
		allowed := false
		switch stage {
		case "approval":
			allowed = sc.CanCaptureApproval()
		case "error":
			allowed = sc.CanCaptureError()
		case "final":
			allowed = sc.CanCaptureFinal()
		default:
			allowed = true
		}
		if !allowed {
			return
		}
		emitArtifact(cb, sc.BuildImageArtifact(name, b64, stage, step, now))
		sc.RecordCapture(step, now)
	}

	observe := func(step int) (rawB64, somB64 string, w, h int, ax *macos.AXSnapshot, err error) {
		rawB64, w, h, _, err = r.captureDisplay(displayIdx, sc.Quality(), sc.MaxWidth())
		if err != nil {
			select {
			case <-time.After(r.scaledDuration(350 * time.Millisecond)):
			case <-ctx.Done():
				return "", "", 0, 0, nil, ctx.Err()
			}
			rawB64, w, h, _, err = r.captureDisplay(displayIdx, sc.Quality(), sc.MaxWidth())
			if err != nil {
				return "", "", 0, 0, nil, err
			}
		}
		ax, _ = r.captureAXTree(displayIdx, 55)
		somB64 = macos.AnnotateSetOfMarksJPEG(rawB64, ax)
		return rawB64, somB64, w, h, ax, nil
	}

	rawB64, somB64, w, h, curAX, err := observe(1)
	if err != nil {
		if ctx.Err() != nil {
			return protocol.StatusCancelled, 130, "视觉任务已取消", false
		}
		cb.OnLog("stderr", "初始截屏失败: "+err.Error()+"\n")
		return protocol.StatusFailed, 1, "截屏失败: " + err.Error(), false
	}

	axCatalog := macos.FormatAXCatalog(curAX)
	initText := fmt.Sprintf("当前显示器: 第 %d 屏 (%dx%d)\n用户目标: %s", displayIdx, w, h, task.Prompt)
	if task.Vision.PointerX > 0 || task.Vision.PointerY > 0 {
		initText += fmt.Sprintf("\n用户最近关注参考位置: x=%.0f, y=%.0f (0-1000 网格)", task.Vision.PointerX*1000, task.Vision.PointerY*1000)
	}
	if axCatalog != "" {
		initText += "\n\n" + axCatalog
	}

	initInput := []map[string]any{
		{"type": "text", "text": initText},
		{"type": "image", "data": somB64, "mime_type": "image/jpeg"},
	}
	for i, att := range localAtts {
		if i >= 4 || att.DataB64 == "" {
			break
		}
		mime := att.MimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		initInput = append(initInput, map[string]any{
			"type":      "image",
			"data":      att.DataB64,
			"mime_type": mime,
		})
	}

	t0 := time.Now()
	interaction, err := r.postGeminiInteractionWithRetry(ctx, *task.Vision, "", initInput, cb)
	if err != nil {
		if errors.Is(err, errFallbackToGenerateContent) {
			cb.OnLog("system", "[Gemini ComputerUse] 当前端点/模型未开启 /v1/interactions，自动平滑切换至 Gemini 原生多模态控屏模式...\n")
			return "", 0, "", true
		}
		emitVisionArtifact("vision_error_step_1.jpg", rawB64, "error", 1)
		return protocol.StatusFailed, 1, err.Error(), false
	}

	var (
		prevFP            [24]byte
		prevFPOK          bool
		stagnantSteps     int
		consecutiveErrs   int
		lastActionMutated bool
		lastActionSummary string
		aiCursorX         float64
		aiCursorY         float64
		aiCursorValid     bool
	)
	prevFP, prevFPOK = computeJPEGPerceptualHash(rawB64)

	for step := 1; step <= maxSteps; step++ {
		select {
		case <-ctx.Done():
			return protocol.StatusCancelled, 130, "视觉任务已取消", false
		default:
		}

		thinkMs := time.Since(t0).Milliseconds()

		var fnCalls []geminiInteractionStep
		var modelTexts []string
		for _, st := range interaction.Steps {
			switch st.Type {
			case "function_call":
				fnCalls = append(fnCalls, st)
			case "model_output":
				for _, blk := range st.Content {
					if blk.Type == "text" && strings.TrimSpace(blk.Text) != "" {
						modelTexts = append(modelTexts, strings.TrimSpace(blk.Text))
					}
				}
			}
		}

		if len(fnCalls) == 0 {
			if step > 1 || sc.CapturedCount() == 0 {
				emitVisionArtifact(fmt.Sprintf("vision_done_step_%d.jpg", step), rawB64, "final", step)
			}
			summary := truncate(strings.TrimSpace(strings.Join(modelTexts, "\n")), 480)
			if summary == "" {
				summary = "已完成 Gemini Computer Use 桌面操作"
			}
			diag.Record("computer_use", "done_gemini_cu", map[string]any{"steps": step})
			return protocol.StatusDone, 0, summary, false
		}

		var fnResponses []map[string]any
		mutatedThisTurn := false

		for _, fc := range fnCalls {
			callID := fc.CallID
			if callID == "" {
				callID = fc.ID
			}
			dec, axInfo, mappedOK := mapGeminiDesktopCall(fc.Name, fc.Arguments, displayIdx, curAX)
			actLower := dec.Action.Action

			thoughtLog := dec.Thought
			if thoughtLog == "" {
				thoughtLog = fc.Name
			}
			if axInfo != "" && mappedOK {
				thoughtLog = fmt.Sprintf("%s [AX %s]", thoughtLog, axInfo)
			}
			cb.OnLog("stdout", fmt.Sprintf("Step %d/%d: %s — %s (%dms)\n", step, maxSteps, actLower, thoughtLog, thinkMs))
			lastActionSummary = formatActionBrief(dec.Action)

			if actLower == "yield_to_user" {
				reason := dec.Action.Text
				if reason == "" {
					reason = "需要你亲自协助完成当前步骤（如登录/验证码/人工确认）"
				}
				emitVisionArtifact(fmt.Sprintf("vision_yield_step_%d.jpg", step), rawB64, "approval", step)
				cb.OnLog("system", "[Gemini ComputerUse 请求人工介入] "+reason+"\n")
				return protocol.StatusPendingReview, 0, "需要你人工介入：" + reason, false
			}

			// Physical Fail-Safe check before every pointer/input action
			if aiCursorValid {
				if cx, cy, ok := r.getCursorPos(); ok {
					drift := math.Hypot(cx-aiCursorX, cy-aiCursorY)
					if drift > visionFailSafeDriftPt {
						msg := fmt.Sprintf("第 %d 步前检测到本机人工移动鼠标（位移 %.0fpt），已自动急停并交还控制权", step, drift)
						cb.OnLog("system", "[ComputerUse Fail-Safe] "+msg+"\n")
						emitVisionArtifact(fmt.Sprintf("vision_failsafe_step_%d.jpg", step), rawB64, "error", step)
						return protocol.StatusPendingReview, 0, msg, false
					}
				}
			}

			// Gemini native safety_decision + local heuristic risk guard
			safetyDec, safetyExp := extractGeminiSafetyDecision(fc.Arguments)
			if safetyDec == "blocked" {
				reason := safetyExp
				if reason == "" {
					reason = "被 Gemini 安全策略拦截"
				}
				cb.OnLog("stderr", "[Gemini 安全拦截] "+reason+"\n")
				return protocol.StatusBlocked, 1, "安全策略中止：" + reason, false
			}

			needApproval := safetyDec == "require_confirmation"
			riskReason := safetyExp
			if !needApproval {
				if localRisky, localReason := detectComputerUseRisk(dec); localRisky {
					needApproval = true
					riskReason = localReason
				}
			}
			if riskReason == "" {
				riskReason = "检测到敏感桌面操作，需主控确认"
			}

			annotatedB64 := annotateVisionTargetJPEG(rawB64, dec.Action, step)
			safetyAck := false
			if needApproval && cb.OnNeedApproval != nil {
				emitVisionArtifact(fmt.Sprintf("vision_approval_step_%d.jpg", step), annotatedB64, "approval", step)
				cb.OnLog("system", fmt.Sprintf("[Gemini 安全审批] 第 %d 步（%s），等待主控审批...\n", step, riskReason))
				approved, apErr := cb.OnNeedApproval("computer_use", riskReason, formatActionPreview(dec))
				if apErr != nil || !approved {
					cb.OnLog("stderr", "[Gemini 安全审批] 主控已拒绝或超时，操控安全中止。\n")
					return protocol.StatusBlocked, 1, "高危桌面操作未获主控批准：" + riskReason, false
				}
				cb.OnLog("system", fmt.Sprintf("[Gemini 安全审批] 主控已批准，继续执行第 %d 步。\n", step))
				safetyAck = true
				aiCursorValid = false
			}

			isKeyAction := actLower == "drag" || actLower == "double_click" || actLower == "right_click"
			if sc.CanCaptureStep(step, isKeyAction, time.Now()) {
				emitVisionArtifact(fmt.Sprintf("vision_step_%d_%s.jpg", step, actLower), annotatedB64, "step", step)
			}

			resPayload := map[string]any{"status": "ok"}
			if safetyAck {
				resPayload["safety_acknowledgement"] = true
			}
			if !mappedOK {
				resPayload["status"] = "error"
				resPayload["error"] = axInfo
				consecutiveErrs++
			} else if actLower != "screenshot" {
				if actLower != "wait" {
					mutatedThisTurn = true
				}
				if execErr := r.executeGUI(dec.Action); execErr != nil {
					resPayload["status"] = "error"
					resPayload["error"] = execErr.Error()
					consecutiveErrs++
					cb.OnLog("stderr", fmt.Sprintf("第 %d 步执行动作 (%s) 失败: %v\n", step, actLower, execErr))
					if consecutiveErrs >= 3 {
						emitVisionArtifact(fmt.Sprintf("vision_fail_step_%d.jpg", step), annotatedB64, "error", step)
						return protocol.StatusFailed, 1, fmt.Sprintf("连续 %d 步桌面操控执行失败（最近错误：%v）", consecutiveErrs, execErr), false
					}
				} else {
					consecutiveErrs = 0
					if actionMovesCursor(actLower) {
						if cx, cy, ok := r.getCursorPos(); ok {
							aiCursorX, aiCursorY, aiCursorValid = cx, cy, true
						}
					}
				}
			}

			settle := 520 * time.Millisecond
			if actLower == "open_app" || actLower == "open_url" {
				settle = 1200 * time.Millisecond
			} else if actLower == "drag" {
				settle = 680 * time.Millisecond
			} else if actLower == "screenshot" {
				settle = 100 * time.Millisecond
			}
			select {
			case <-time.After(r.scaledDuration(settle)):
			case <-ctx.Done():
				return protocol.StatusCancelled, 130, "视觉任务已取消", false
			}

			// Capture fresh post-action screen & AX tree
			nextRaw, nextSom, nw, nh, nextAX, obsErr := observe(step + 1)
			if obsErr != nil {
				if ctx.Err() != nil {
					return protocol.StatusCancelled, 130, "视觉任务已取消", false
				}
				return protocol.StatusFailed, 1, "动作后截屏失败: " + obsErr.Error(), false
			}
			rawB64, somB64, w, h, curAX = nextRaw, nextSom, nw, nh, nextAX

			// Stagnation detection on mutating actions
			lastActionMutated = mutatedThisTurn
			fp, fpOK := computeJPEGPerceptualHash(rawB64)
			if prevFPOK && fpOK && lastActionMutated {
				dist := hammingDistanceBytes(prevFP[:], fp[:])
				if dist <= 5 {
					stagnantSteps++
					cb.OnLog("system", fmt.Sprintf("[Gemini ComputerUse 自检] 画面几乎无变化（汉明距=%d，连续停滞 %d 次）\n", dist, stagnantSteps))
					if stagnantSteps >= visionStuckAbortCount {
						emitVisionArtifact(fmt.Sprintf("vision_stuck_step_%d.jpg", step), rawB64, "error", step)
						return protocol.StatusPendingReview, 0, fmt.Sprintf("连续 %d 步操作后屏幕无明显变化，已自动停止（最近动作：%s）。", stagnantSteps, lastActionSummary), false
					}
					if stagnantSteps >= visionStuckWarnCount {
						resPayload["warning"] = "屏幕连续无变化，请勿重复点击同一坐标，改用快捷键、滚动、click_element 或其他路径。"
					}
				} else {
					stagnantSteps = 0
				}
			}
			prevFP, prevFPOK = fp, fpOK

			if nextAXCat := macos.FormatAXCatalog(curAX); nextAXCat != "" {
				resPayload["ax_elements"] = nextAXCat
			}
			resJSON, _ := json.Marshal(resPayload)
			fnResponses = append(fnResponses, map[string]any{
				"type":    "function_result",
				"name":    fc.Name,
				"call_id": callID,
				"result": []map[string]any{
					{"type": "text", "text": string(resJSON)},
					{"type": "image", "data": somB64, "mime_type": "image/jpeg"},
				},
			})
		}

		if step == maxSteps {
			break
		}
		t0 = time.Now()
		interaction, err = r.postGeminiInteractionWithRetry(ctx, *task.Vision, interaction.ID, fnResponses, cb)
		if err != nil {
			emitVisionArtifact(fmt.Sprintf("vision_error_step_%d.jpg", step+1), rawB64, "error", step+1)
			return protocol.StatusFailed, 1, err.Error(), false
		}
	}

	if sc.CanCaptureFinal() {
		emitVisionArtifact("vision_final.jpg", rawB64, "final", maxSteps)
	}
	return protocol.StatusPendingReview, 0, fmt.Sprintf("已执行 %d 步 Gemini Computer Use 操控并回传最终画面，请查看确认", maxSteps), false
}

// --- Gemini Native Multimodal generateContent (/v1beta/models/{model}:generateContent) ---

func (r *Runner) askGeminiGenerateContentAction(
	ctx context.Context,
	cfg protocol.VisionConfig,
	sysPrompt, userText, somImgB64 string,
	refAtts []MaterializedAttachment,
) (visionDecision, error) {
	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		modelName = "gemini-3.8-flash"
	}
	modelName = strings.TrimPrefix(modelName, "models/")

	parts := []map[string]any{
		{"text": userText},
		{
			"inlineData": map[string]string{
				"mimeType": "image/jpeg",
				"data":     somImgB64,
			},
		},
	}
	for i, att := range refAtts {
		if i >= 4 || att.DataB64 == "" {
			break
		}
		mime := att.MimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		parts = append(parts, map[string]any{
			"inlineData": map[string]string{
				"mimeType": mime,
				"data":     att.DataB64,
			},
		})
	}

	reqBody := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": sysPrompt}},
		},
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
		"generationConfig": map[string]any{
			"temperature":      0.1,
			"responseMimeType": "application/json",
		},
	}
	raw, _ := json.Marshal(reqBody)

	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", normalizeGeminiRootURL(cfg.BaseURL), modelName)
	httpCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(httpCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: false, Category: "request", Message: "构造 Gemini generateContent 请求失败: " + err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", strings.TrimSpace(cfg.APIKey))

	resp, err := r.visionClient().Do(req)
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: true, Category: "network", Message: "Gemini 视觉模型网络请求失败: " + err.Error()}
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		return visionDecision{}, classifyVisionHTTPError(resp.StatusCode, modelName, string(respBytes))
	}

	text, err := extractGeminiGenerateContentText(respBytes)
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: true, Category: "empty_response", Message: err.Error()}
	}
	dec, err := parseVisionDecisionJSON(text)
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: true, Category: "parse_json", Message: err.Error()}
	}
	return dec, nil
}

func extractGeminiGenerateContentText(respBytes []byte) (string, error) {
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Candidates) == 0 {
		return "", errors.New("Gemini 视觉模型返回空响应")
	}
	var sb strings.Builder
	for _, p := range parsed.Candidates[0].Content.Parts {
		if strings.TrimSpace(p.Text) != "" {
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(p.Text)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", errors.New("Gemini 视觉模型返回空内容")
	}
	return out, nil
}
