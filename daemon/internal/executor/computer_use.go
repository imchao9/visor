package executor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"math"
	"math/bits"
	"net/http"
	"strings"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	defaultVisionMaxSteps   = 16
	maxVisionStepsCeiling   = 30
	visionStuckWarnCount    = 2
	visionStuckAbortCount   = 3
	visionFailSafeDriftPt   = 85.0
	visionRequestMaxRetries = 2
)

type visionDecision struct {
	Thought    string                     `json:"thought"`
	RiskLevel  string                     `json:"risk_level,omitempty"`  // low | medium | high
	RiskReason string                     `json:"risk_reason,omitempty"` // optional explanation when risk_level == high
	Action     protocol.ComputerUseAction `json:"action"`
}

type visionAPIError struct {
	StatusCode int
	Retryable  bool
	Category   string
	Message    string
}

func (e *visionAPIError) Error() string {
	return e.Message
}

func (r *Runner) captureDisplay(displayIdx, quality, maxWidth int) (string, int, int, []protocol.DisplayInfo, error) {
	if r.captureDisplayFn != nil {
		return r.captureDisplayFn(displayIdx, quality, maxWidth)
	}
	return macos.CaptureDisplayJPEG(displayIdx, quality, maxWidth)
}

func (r *Runner) executeGUI(act protocol.ComputerUseAction) error {
	if r.executeGUIFn != nil {
		return r.executeGUIFn(act)
	}
	return macos.ExecuteGUIAction(act)
}

func (r *Runner) getCursorPos() (float64, float64, bool) {
	if r.getCursorPosFn != nil {
		return r.getCursorPosFn()
	}
	return macos.GetCursorPosition()
}

func (r *Runner) visionClient() *http.Client {
	if r.visionHTTPClient != nil {
		return r.visionHTTPClient
	}
	return http.DefaultClient
}

func (r *Runner) scaledDuration(d time.Duration) time.Duration {
	if r.visionSettleScale > 0 && r.visionSettleScale < 1 {
		scaled := time.Duration(float64(d) * r.visionSettleScale)
		if scaled < time.Millisecond {
			return time.Millisecond
		}
		return scaled
	}
	return d
}

// runAutonomousVisionLoop performs resilient Observe (screenshot + perceptual hash)
// -> Think (independent Vision LLM with retries) -> Guardrails (fail-safe & high-risk approval)
// -> Act (macOS CoreGraphics) steps with target-annotated screenshots and diagnostic telemetry.
func (r *Runner) runAutonomousVisionLoop(ctx context.Context, task protocol.TaskDispatchPayload, localAtts []MaterializedAttachment, cb Callbacks) (string, int, string) {
	maxSteps := task.Vision.MaxStep
	if maxSteps <= 0 {
		maxSteps = defaultVisionMaxSteps
	}
	if maxSteps > maxVisionStepsCeiling {
		maxSteps = maxVisionStepsCeiling
	}
	displayIdx := task.Vision.Display
	if displayIdx <= 0 {
		displayIdx = 1
	}

	sc := NewScreenshotController(protocol.ExecutorComputerUse, task.ScreenshotRule)
	provider := resolveVisionProvider(*task.Vision)
	if provider == "gemini_cu" {
		st, code, sum, fallback := r.runGeminiNativeComputerUseLoop(ctx, task, localAtts, cb, sc, displayIdx, maxSteps)
		if !fallback {
			return st, code, sum
		}
		provider = "gemini"
	}

	cb.OnLog("system", fmt.Sprintf("[ComputerUse Vision] 启动视觉控屏（协议=%s，显示器 %d，模型=%s，最多 %d 步，截图策略=%s/%dq/%dpx/最多%d张，已启用 AX 标框、防死循环与人工急停保护）\n",
		provider, displayIdx, task.Vision.Model, maxSteps, sc.Rule().Mode, sc.Quality(), sc.MaxWidth(), sc.Rule().MaxCount))
	diag.Record("computer_use", "start", map[string]any{
		"provider":  provider,
		"display":   displayIdx,
		"model":     task.Vision.Model,
		"max_steps": maxSteps,
	})

	var (
		history           []string
		mutatedGUI        bool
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

	for step := 1; step <= maxSteps; step++ {
		select {
		case <-ctx.Done():
			diag.Record("computer_use", "cancelled", map[string]any{"step": step})
			return protocol.StatusCancelled, 130, "视觉任务已取消"
		default:
		}

		// Capture screenshot using tiered computer_use quality/maxWidth with 1 quick retry.
		b64, w, h, _, err := r.captureDisplay(displayIdx, sc.Quality(), sc.MaxWidth())
		if err != nil {
			cb.OnLog("stderr", fmt.Sprintf("第 %d 步首次截屏失败（%v），重试一次...\n", step, err))
			select {
			case <-time.After(r.scaledDuration(350 * time.Millisecond)):
			case <-ctx.Done():
				return protocol.StatusCancelled, 130, "视觉任务已取消"
			}
			b64, w, h, _, err = r.captureDisplay(displayIdx, sc.Quality(), sc.MaxWidth())
			if err != nil {
				cb.OnLog("stderr", "截屏失败: "+err.Error()+"\n")
				diag.Record("computer_use", "capture_error", map[string]any{"step": step, "err": err.Error()})
				return protocol.StatusFailed, 1, "截屏失败: " + err.Error()
			}
		}

		// Perceptual screen-change check (ignores menu bar clock & minor JPEG noise)
		fp, fpOK := computeJPEGPerceptualHash(b64)
		screenChanged := true
		if step > 1 && prevFPOK && fpOK && lastActionMutated {
			dist := hammingDistanceBytes(prevFP[:], fp[:])
			if dist <= 5 {
				screenChanged = false
				stagnantSteps++
				cb.OnLog("system", fmt.Sprintf("[ComputerUse 自检] 第 %d 步画面与上一步几乎一致（汉明距=%d，连续停滞 %d 次）\n", step, dist, stagnantSteps))
				diag.Record("computer_use", "stagnant", map[string]any{
					"step":     step,
					"hamming":  dist,
					"stagnant": stagnantSteps,
				})
				if stagnantSteps >= visionStuckAbortCount {
					emitVisionArtifact(fmt.Sprintf("vision_stuck_step_%d.jpg", step), b64, "error", step)
					summary := fmt.Sprintf("连续 %d 步操作后屏幕无明显变化，已自动停止避免原地死循环（最近动作：%s）。请查看回传截图或在「远程控机」接管。", stagnantSteps, lastActionSummary)
					cb.OnLog("stderr", "[ComputerUse 自检] "+summary+"\n")
					return protocol.StatusPendingReview, 0, summary
				}
			} else {
				stagnantSteps = 0
			}
		}

		recoveryHint := ""
		if stagnantSteps >= visionStuckWarnCount {
			recoveryHint = fmt.Sprintf("警告：连续 %d 步操作后画面几乎无变化！严禁重复点击同一坐标，请立即换策略（如改用快捷键 hotkey、滚轮 scroll、open_url 直开网址、open_app 切换应用，或点击其他明确控件）。", stagnantSteps)
		} else if consecutiveErrs >= 1 {
			recoveryHint = "注意：上一步 GUI 动作执行报错，请检查目标动作类型和参数，选择更稳妥的替代方案。"
		}

		axSnap, _ := r.captureAXTree(displayIdx, 55)
		somB64 := macos.AnnotateSetOfMarksJPEG(b64, axSnap)
		axCatalog := macos.FormatAXCatalog(axSnap)

		tThink := time.Now()
		decision, err := r.askVisionNextActionWithRetry(ctx, provider, *task.Vision, displayIdx, task.Prompt, history, recoveryHint, axCatalog, somB64, w, h, localAtts, cb)
		thinkMs := time.Since(tThink).Milliseconds()
		if err != nil {
			cb.OnLog("stderr", fmt.Sprintf("第 %d 步视觉规划失败: %v\n", step, err))
			cat := "unknown"
			var vErr *visionAPIError
			if errors.As(err, &vErr) {
				cat = vErr.Category
			}
			diag.Record("computer_use", "vision_error", map[string]any{
				"step":     step,
				"ms":       thinkMs,
				"category": cat,
				"err":      truncate(err.Error(), 180),
			})
			emitVisionArtifact(fmt.Sprintf("vision_error_step_%d.jpg", step), b64, "error", step)
			return protocol.StatusFailed, 1, err.Error()
		}

		// Resolve Set-of-Marks AX element target_id into 100% exact center coordinates when provided
		if axLabel, ok := resolveActionAXTarget(&decision.Action, axSnap); ok {
			cb.OnLog("system", fmt.Sprintf("[ComputerUse AX 精准定位] 命中控件 %s -> (%.3f, %.3f)\n", axLabel, decision.Action.XNorm, decision.Action.YNorm))
		}

		// Normalize aliases and coordinate spaces (supports 0..1, 0..1000, or pixel fallback)
		coordNormalized := normalizeVisionAction(&decision.Action, displayIdx, w, h)
		if coordNormalized {
			cb.OnLog("system", fmt.Sprintf("[ComputerUse 坐标纠偏] 已将模型输出的非归一化坐标修正为 (%.3f, %.3f)\n", decision.Action.XNorm, decision.Action.YNorm))
		}

		actLower := decision.Action.Action
		cb.OnLog("stdout", fmt.Sprintf("Step %d/%d: %s — %s (%dms)\n", step, maxSteps, actLower, decision.Thought, thinkMs))
		diag.Record("computer_use", "step", map[string]any{
			"step":           step,
			"action":         actLower,
			"think_ms":       thinkMs,
			"screen_changed": screenChanged,
			"stagnant":       stagnantSteps,
		})

		lastActionSummary = formatActionBrief(decision.Action)
		history = append(history, fmt.Sprintf("Step %d: %s (%s)", step, lastActionSummary, truncate(decision.Thought, 160)))
		if len(history) > 16 {
			history = history[len(history)-16:]
		}

		if actLower == "yield_to_user" {
			emitVisionArtifact(fmt.Sprintf("vision_yield_step_%d.jpg", step), b64, "approval", step)
			reason := strings.TrimSpace(decision.Action.Text)
			if reason == "" {
				reason = strings.TrimSpace(decision.Thought)
			}
			if reason == "" {
				reason = "需要你亲自协助完成当前步骤"
			}
			return protocol.StatusPendingReview, 0, "需要你人工介入：" + truncate(reason, 360)
		}

		if actLower == "done" {
			if step > 1 || sc.CapturedCount() == 0 {
				emitVisionArtifact(fmt.Sprintf("vision_done_step_%d.jpg", step), b64, "final", step)
			}
			summary := truncate(decision.Thought, 420)
			if summary == "" {
				summary = "已完成屏幕视觉操作"
			}
			diag.Record("computer_use", "done", map[string]any{"steps": step, "mutated": mutatedGUI})
			return protocol.StatusDone, 0, summary
		}

		annotatedB64 := annotateVisionTargetJPEG(b64, decision.Action, step)

		// Physical Fail-Safe: if the user physically moved the local Mac mouse since our last pointer action, abort cleanly!
		if aiCursorValid {
			if curX, curY, ok := r.getCursorPos(); ok {
				drift := math.Hypot(curX-aiCursorX, curY-aiCursorY)
				if drift > visionFailSafeDriftPt {
					msg := fmt.Sprintf("第 %d 步前检测到本机人工移动鼠标（位移 %.0fpt），已自动急停并交还控制权", step, drift)
					cb.OnLog("system", "[ComputerUse Fail-Safe] "+msg+"\n")
					diag.Record("computer_use", "failsafe_abort", map[string]any{"step": step, "drift_pt": int(drift)})
					emitVisionArtifact(fmt.Sprintf("vision_failsafe_step_%d.jpg", step), b64, "error", step)
					return protocol.StatusPendingReview, 0, msg
				}
			}
		}

		// High-risk GUI action interception: send target-annotated screenshot first, then wait for mobile/desktop approval.
		if risky, reason := detectComputerUseRisk(decision); risky && cb.OnNeedApproval != nil {
			emitVisionArtifact(fmt.Sprintf("vision_approval_step_%d.jpg", step), annotatedB64, "approval", step)
			preview := formatActionPreview(decision)
			cb.OnLog("system", fmt.Sprintf("[ComputerUse 安全审批] 第 %d 步检测到敏感桌面操作（%s），等待主控审批...\n", step, reason))
			diag.Record("computer_use", "approval_wait", map[string]any{
				"step":   step,
				"action": actLower,
				"reason": reason,
			})
			approved, apErr := cb.OnNeedApproval("computer_use", reason, preview)
			if apErr != nil || !approved {
				cb.OnLog("stderr", "[ComputerUse 安全审批] 主控已拒绝或审批超时，视觉操控安全中止。\n")
				diag.Record("computer_use", "approval_denied", map[string]any{"step": step, "reason": reason})
				return protocol.StatusBlocked, 1, "高危桌面操作未获主控批准：" + reason
			}
			cb.OnLog("system", fmt.Sprintf("[ComputerUse 安全审批] 主控已批准，继续执行第 %d 步。\n", step))
			// User may have moved the mouse while reviewing the screen before approving.
			aiCursorValid = false
		}

		// Emit step screenshots according to unified screenshot policy (computer_use defaults to every_step for replay & verification).
		isKeyAction := actLower == "drag" || actLower == "double_click" || actLower == "right_click"
		if sc.CanCaptureStep(step, isKeyAction, time.Now()) {
			emitVisionArtifact(fmt.Sprintf("vision_step_%d_%s.jpg", step, actLower), annotatedB64, "step", step)
		}

		isMutating := actLower != "wait" && actLower != "screenshot"
		if isMutating {
			mutatedGUI = true
		}
		lastActionMutated = isMutating

		if err := r.executeGUI(decision.Action); err != nil {
			consecutiveErrs++
			cb.OnLog("stderr", fmt.Sprintf("第 %d 步执行动作 (%s) 失败: %v\n", step, actLower, err))
			history = append(history, fmt.Sprintf("Step %d Error: %v", step, err))
			diag.Record("computer_use", "act_error", map[string]any{
				"step":   step,
				"action": actLower,
				"err":    truncate(err.Error(), 160),
			})
			if consecutiveErrs >= 3 {
				emitVisionArtifact(fmt.Sprintf("vision_fail_step_%d.jpg", step), annotatedB64, "error", step)
				return protocol.StatusFailed, 1, fmt.Sprintf("连续 %d 步桌面操控执行失败（最近错误：%v）", consecutiveErrs, err)
			}
		} else {
			consecutiveErrs = 0
			if actionMovesCursor(actLower) {
				if cx, cy, ok := r.getCursorPos(); ok {
					aiCursorX, aiCursorY, aiCursorValid = cx, cy, true
				}
			}
		}

		prevFP, prevFPOK = fp, fpOK

		settle := 520 * time.Millisecond
		switch actLower {
		case "open_app", "open_url":
			settle = 1200 * time.Millisecond
		case "drag":
			settle = 680 * time.Millisecond
		}
		select {
		case <-time.After(r.scaledDuration(settle)):
		case <-ctx.Done():
			return protocol.StatusCancelled, 130, "视觉任务已取消"
		}
	}

	if sc.CanCaptureFinal() {
		if b64, _, _, _, err := r.captureDisplay(displayIdx, sc.Quality(), sc.MaxWidth()); err == nil {
			emitVisionArtifact("vision_final.jpg", b64, "final", maxSteps)
		}
	}
	diag.Record("computer_use", "max_steps", map[string]any{"max_steps": maxSteps})
	return protocol.StatusPendingReview, 0, fmt.Sprintf("已执行 %d 步自主视觉操控并回传最终画面，请查看确认", maxSteps)
}

func (r *Runner) askVisionNextActionWithRetry(ctx context.Context, provider string, cfg protocol.VisionConfig, displayIdx int, goal string, history []string, recoveryHint, axCatalog, imgB64 string, w, h int, refAtts []MaterializedAttachment, cb Callbacks) (visionDecision, error) {
	var lastErr error
	for attempt := 0; attempt <= visionRequestMaxRetries; attempt++ {
		if attempt > 0 {
			backoff := r.scaledDuration(time.Duration(attempt) * 700 * time.Millisecond)
			cb.OnLog("system", fmt.Sprintf("[ComputerUse 重试] 视觉模型请求异常（%v），%v 后进行第 %d 次重试...\n", truncate(lastErr.Error(), 90), backoff, attempt))
			diag.Record("computer_use", "vision_retry", map[string]any{"attempt": attempt})
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return visionDecision{}, ctx.Err()
			}
		}
		dec, err := r.askVisionNextAction(ctx, provider, cfg, displayIdx, goal, history, recoveryHint, axCatalog, imgB64, w, h, refAtts)
		if err == nil {
			return dec, nil
		}
		lastErr = err
		var vErr *visionAPIError
		if errors.As(err, &vErr) && !vErr.Retryable {
			return visionDecision{}, err
		}
		if ctx.Err() != nil {
			return visionDecision{}, ctx.Err()
		}
	}
	return visionDecision{}, lastErr
}

func (r *Runner) askVisionNextAction(ctx context.Context, provider string, cfg protocol.VisionConfig, displayIdx int, goal string, history []string, recoveryHint, axCatalog, imgB64 string, w, h int, refAtts []MaterializedAttachment) (visionDecision, error) {
	sys := `你是 macOS 视觉 Computer Use 操控 Agent。你正在看用户当前操控的 Mac 屏幕截图（若截图上有橘色数字标签 [1][2]... 且下方附带了可交互控件列表，优先填写 target_id 实现 100% 精准点击），请输出下一步唯一一个动作的严格 JSON（不要 markdown 代码块，不要任何多余文字）：
{
  "thought": "用简洁中文写清楚：1) 你识别到目标区域/输入框里当前具体有什么文字或状态；2) 这一步要做什么",
  "risk_level": "low | medium | high",
  "risk_reason": "仅当 risk_level=high 时填写（如支付/删除/外发消息/密码输入）",
  "action": {
    "action": "clear_input | replace_input | replace_input_enter | click_and_type | click_and_type_enter | click | double_click | triple_click | right_click | drag | type | type_enter | hotkey | open_app | open_url | scroll | wait | yield_to_user | done",
    "target_id": 0,
    "x_norm": 0.5,
    "y_norm": 0.5,
    "end_x_norm": 0.7,
    "end_y_norm": 0.5,
    "text": "",
    "keys": ["cmd", "a"],
    "app_name": "",
    "url": "",
    "delta_y": -5,
    "wait_ms": 500
  }
}

动作使用规范（优先 AX 标号与系统捷径，减少盲点误差与往返耗时）：
1. 若目标按钮/输入框出现在下方「可交互控件标号」中，优先填入对应正整数 "target_id"（系统会自动落点到该控件精确中心）；无标号区域则填归一化坐标 x_norm / y_norm（0.0~1.0）。
2. 打开网页优先直接用 action="open_url"（填 url="https://..."），打开应用优先用 action="open_app"（填 app_name），不要在 Dock 或浏览器地址栏绕远路盲点。
3. 清空输入框/对话框里的文字 -> 优先一步用 "clear_input"（填 target_id 或 x_norm, y_norm），系统会自动点击聚焦并 Cmd+A + Backspace 清空。
4. 替换输入框文字 -> 用 "replace_input"（不回车）或 "replace_input_enter"（替换并回车发送），填 target_id 或 x_norm, y_norm 和 text；追加输入用 "click_and_type" 或 "click_and_type_enter"。
5. 拖拽窗口/滑块/选区 -> 用 "drag"（填起点 x_norm, y_norm 与终点 end_x_norm, end_y_norm）。
6. 区分【真实已输入文字】与【灰色占位提示词 placeholder】：若要求清空输入框且截图中已仅剩空白或灰色 placeholder，立刻返回 action="done" 并总结结果。
7. 遇到验证码、二次认证（2FA/OTP）、密码登录或需要人工决策时，返回 action="yield_to_user" 并在 text 中说明需要用户完成的操作。
8. 涉及付款/转账/下单、永久删除/清空数据、对外发送聊天或邮件、密码/验证码提交时，务必将 risk_level 设为 "high" 并写明 risk_reason。
9. 当用户目标已经完成时，务必返回 action="done"，并用一句清晰的中文在 thought 里汇总结果。`

	histText := "无"
	if len(history) > 0 {
		histText = strings.Join(history, "\n")
	}

	pointerHint := ""
	if cfg.PointerX > 0 || cfg.PointerY > 0 {
		pointerHint = fmt.Sprintf("\n用户最近触碰/关注参考位置: x_norm=%.3f, y_norm=%.3f（仅作多输入框消歧参考，仍以画面真实元素坐标为准）", cfg.PointerX, cfg.PointerY)
	}
	hintBlock := ""
	if strings.TrimSpace(recoveryHint) != "" {
		hintBlock = "\n【系统纠偏提示】" + recoveryHint
	}
	axBlock := ""
	if strings.TrimSpace(axCatalog) != "" {
		axBlock = "\n\n" + axCatalog
	}
	userText := fmt.Sprintf("当前显示器: 第 %d 屏 (%dx%d)%s%s\n用户目标: %s\n已执行步骤:\n%s%s", displayIdx, w, h, pointerHint, hintBlock, goal, histText, axBlock)

	if provider == "gemini" {
		return r.askGeminiGenerateContentAction(ctx, cfg, sys, userText, imgB64, refAtts)
	}

	userParts := []map[string]any{
		{
			"type": "text",
			"text": userText,
		},
		{
			"type": "image_url",
			"image_url": map[string]string{
				"url": "data:image/jpeg;base64," + imgB64,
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
		userParts = append(userParts, map[string]any{
			"type": "image_url",
			"image_url": map[string]string{
				"url": fmt.Sprintf("data:%s;base64,%s", mime, att.DataB64),
			},
		})
	}

	reqBody := map[string]any{
		"model":       cfg.Model,
		"temperature": 0.1,
		"messages": []map[string]any{
			{"role": "system", "content": sys},
			{
				"role":    "user",
				"content": userParts,
			},
		},
	}
	raw, _ := json.Marshal(reqBody)

	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	httpCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(httpCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: false, Category: "request", Message: "构造视觉模型请求失败: " + err.Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	resp, err := r.visionClient().Do(httpReq)
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: true, Category: "network", Message: "视觉模型网络请求失败: " + err.Error()}
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		return visionDecision{}, classifyVisionHTTPError(resp.StatusCode, cfg.Model, string(respBytes))
	}

	text, err := extractVisionContentText(respBytes)
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: true, Category: "empty_response", Message: err.Error()}
	}

	dec, err := parseVisionDecisionJSON(text)
	if err != nil {
		return visionDecision{}, &visionAPIError{Retryable: true, Category: "parse_json", Message: err.Error()}
	}
	return dec, nil
}

func classifyVisionHTTPError(statusCode int, modelName, body string) *visionAPIError {
	lower := strings.ToLower(body)
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return &visionAPIError{
			StatusCode: statusCode,
			Retryable:  false,
			Category:   "auth",
			Message:    fmt.Sprintf("视觉模型 API 鉴权失败（HTTP %d），请在「设置 → Computer Use 视觉模型」检查独立 Key 配置", statusCode),
		}
	}
	if statusCode == http.StatusBadRequest || statusCode == http.StatusUnprocessableEntity {
		if strings.Contains(lower, "image_url") || strings.Contains(lower, "unknown variant") ||
			strings.Contains(lower, "vision") || strings.Contains(lower, "multimodal") ||
			strings.Contains(lower, "image") && (strings.Contains(lower, "not support") || strings.Contains(lower, "unsupported") || strings.Contains(lower, "invalid")) {
			return &visionAPIError{
				StatusCode: statusCode,
				Retryable:  false,
				Category:   "unsupported_vision",
				Message:    fmt.Sprintf("当前模型（%s）不支持图片视觉输入，请在「设置 → Computer Use 视觉模型」单独配置支持多模态的 BaseURL / Key / 模型（如 Gemini、Qwen-VL、GPT-4o 或 Claude）", modelName),
			}
		}
	}
	retryable := statusCode == http.StatusTooManyRequests || statusCode == http.StatusRequestTimeout || statusCode >= 500
	cat := "http_error"
	if statusCode == http.StatusTooManyRequests {
		cat = "rate_limit"
	} else if statusCode >= 500 {
		cat = "server_error"
	}
	return &visionAPIError{
		StatusCode: statusCode,
		Retryable:  retryable,
		Category:   cat,
		Message:    fmt.Sprintf("视觉模型调用失败（HTTP %d）: %s", statusCode, truncate(strings.TrimSpace(body), 180)),
	}
}

func extractVisionContentText(respBytes []byte) (string, error) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", errors.New("视觉模型返回空响应")
	}
	rawContent := bytes.TrimSpace(parsed.Choices[0].Message.Content)
	if len(rawContent) == 0 || bytes.Equal(rawContent, []byte("null")) {
		return "", errors.New("视觉模型返回空内容")
	}
	if rawContent[0] == '"' {
		var s string
		if err := json.Unmarshal(rawContent, &s); err != nil {
			return "", fmt.Errorf("解析视觉响应文本失败: %w", err)
		}
		return strings.TrimSpace(s), nil
	}
	if rawContent[0] == '[' {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(rawContent, &parts); err == nil {
			var sb strings.Builder
			for _, p := range parts {
				if p.Text != "" {
					if sb.Len() > 0 {
						sb.WriteByte('\n')
					}
					sb.WriteString(p.Text)
				}
			}
			out := strings.TrimSpace(sb.String())
			if out != "" {
				return out, nil
			}
		}
	}
	return strings.TrimSpace(string(rawContent)), nil
}

func parseVisionDecisionJSON(raw string) (visionDecision, error) {
	text := strings.TrimSpace(raw)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```JSON")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	if start := strings.Index(text, "{"); start >= 0 {
		if end := strings.LastIndex(text, "}"); end > start {
			text = text[start : end+1]
		}
	}
	var dec visionDecision
	if err := json.Unmarshal([]byte(text), &dec); err != nil {
		return visionDecision{}, fmt.Errorf("解析视觉动作 JSON 失败: %w (raw=%s)", err, truncate(text, 120))
	}
	if strings.TrimSpace(dec.Action.Action) == "" {
		return visionDecision{}, fmt.Errorf("视觉模型未返回有效的 action 字段 (raw=%s)", truncate(text, 120))
	}
	return dec, nil
}

// normalizeVisionAction canonicalizes action aliases, pins display, and rescales non-normalized
// coordinates (e.g. 0..1000 Gemini/Qwen-VL grid or logical pixels) safely into [0.0..1.0].
func normalizeVisionAction(act *protocol.ComputerUseAction, displayIdx, screenW, screenH int) bool {
	act.Display = displayIdx
	a := strings.ToLower(strings.TrimSpace(act.Action))
	switch a {
	case "left_click", "tap":
		a = "click"
	case "dblclick", "doubleclick":
		a = "double_click"
	case "context_click", "rightclick":
		a = "right_click"
	case "press_key", "key", "shortcut", "key_combo":
		a = "hotkey"
	case "swipe", "drag_and_drop":
		a = "drag"
	case "navigate", "open_browser", "goto_url":
		a = "open_url"
	case "finish", "complete", "completed":
		a = "done"
	}
	act.Action = a

	rescaled := false
	normalizePair := func(x, y *float64) {
		if *x > 1.0 || *y > 1.0 {
			rescaled = true
			useThousand := false
			if *x <= 1000 && *y <= 1000 {
				if (screenW > 0 && *x > float64(screenW)) || (screenH > 0 && *y > float64(screenH)) || screenW <= 0 || screenH <= 0 {
					useThousand = true
				}
			}
			if useThousand {
				*x = *x / 1000.0
				*y = *y / 1000.0
			} else if screenW > 0 && screenH > 0 {
				*x = *x / float64(screenW)
				*y = *y / float64(screenH)
			} else {
				*x = *x / 1000.0
				*y = *y / 1000.0
			}
		}
		if *x < 0 {
			*x = 0
		} else if *x > 1 {
			*x = 1
		}
		if *y < 0 {
			*y = 0
		} else if *y > 1 {
			*y = 1
		}
	}

	if actionUsesPoint(a) {
		normalizePair(&act.XNorm, &act.YNorm)
	}
	if a == "drag" {
		normalizePair(&act.EndXNorm, &act.EndYNorm)
	}
	return rescaled
}

func actionUsesPoint(action string) bool {
	switch action {
	case "click", "double_click", "triple_click", "middle_click", "right_click", "move", "mouse_down", "mouse_drag", "mouse_up", "drag", "scroll",
		"clear_input", "replace_input", "replace_input_enter", "click_and_type", "click_and_type_enter":
		return true
	default:
		return false
	}
}

func actionMovesCursor(action string) bool {
	return actionUsesPoint(action)
}

func detectComputerUseRisk(dec visionDecision) (bool, string) {
	act := strings.ToLower(strings.TrimSpace(dec.Action.Action))
	if act == "done" || act == "wait" || act == "screenshot" || act == "scroll" || act == "move" {
		return false, ""
	}
	if strings.EqualFold(strings.TrimSpace(dec.RiskLevel), "high") {
		reason := strings.TrimSpace(dec.RiskReason)
		if reason == "" {
			reason = "视觉模型标记为高风险桌面操作"
		}
		return true, reason
	}

	combined := strings.ToLower(dec.Thought + "\n" + dec.Action.Text + "\n" + dec.Action.URL + "\n" + strings.Join(dec.Action.Keys, "+"))
	type riskPattern struct {
		reason   string
		keywords []string
	}
	patterns := []riskPattern{
		{
			reason:   "涉及支付、转账或提交订单",
			keywords: []string{"确认支付", "立即支付", "付款", "转账", "提交订单", "立即下单", "扣款", "pay now", "confirm payment", "place order", "wire transfer"},
		},
		{
			reason:   "涉及永久删除、清空数据或卸载操作",
			keywords: []string{"永久删除", "清空回收站", "彻底删除", "格式化", "注销账号", "删除账号", "rm -rf", "empty trash", "delete account", "permanently delete", "format disk"},
		},
		{
			reason:   "涉及密码、验证码或支付凭据输入",
			keywords: []string{"输入密码", "登录密码", "支付密码", "银行卡号", "验证码", "enter password", "cvv", "otp"},
		},
	}
	for _, p := range patterns {
		for _, kw := range p.keywords {
			if strings.Contains(combined, kw) {
				return true, p.reason
			}
		}
	}

	// Outbound message/email dispatch: only trigger when actually sending/submitting
	isSendAction := act == "click" || act == "type_enter" || act == "replace_input_enter" || act == "click_and_type_enter" || act == "hotkey"
	if isSendAction {
		for _, kw := range []string{"发送邮件", "群发消息", "发送给客户", "发布公告", "send email", "publish announcement"} {
			if strings.Contains(combined, kw) {
				return true, "涉及对外发送邮件或群发消息"
			}
		}
	}

	return false, ""
}

func formatActionBrief(act protocol.ComputerUseAction) string {
	switch act.Action {
	case "click", "double_click", "right_click", "clear_input":
		return fmt.Sprintf("%s(%.2f,%.2f)", act.Action, act.XNorm, act.YNorm)
	case "drag":
		return fmt.Sprintf("drag(%.2f,%.2f->%.2f,%.2f)", act.XNorm, act.YNorm, act.EndXNorm, act.EndYNorm)
	case "open_app":
		return fmt.Sprintf("open_app(%s)", act.AppName)
	case "open_url":
		u := act.URL
		if u == "" {
			u = act.Text
		}
		return fmt.Sprintf("open_url(%s)", truncate(u, 60))
	case "hotkey":
		return fmt.Sprintf("hotkey(%s)", strings.Join(act.Keys, "+"))
	case "scroll":
		return fmt.Sprintf("scroll(dy=%d,dx=%d)", act.DeltaY, act.DeltaX)
	default:
		if act.Text != "" {
			return fmt.Sprintf("%s(%s)", act.Action, truncate(act.Text, 36))
		}
		return act.Action
	}
}

func formatActionPreview(dec visionDecision) string {
	brief := formatActionBrief(dec.Action)
	if strings.TrimSpace(dec.Thought) != "" {
		return truncate(brief+" · "+strings.TrimSpace(dec.Thought), 220)
	}
	return brief
}

// computeJPEGPerceptualHash computes a 192-bit (16x12) luminance average hash of a JPEG frame,
// skipping the top 5% menu bar strip so macOS clock ticks do not trigger false changes.
func computeJPEGPerceptualHash(imgB64 string) ([24]byte, bool) {
	var zero [24]byte
	raw, err := base64.StdEncoding.DecodeString(imgB64)
	if err != nil || len(raw) == 0 {
		return zero, false
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return zero, false
	}
	bounds := img.Bounds()
	bw, bh := bounds.Dx(), bounds.Dy()
	if bw < 16 || bh < 16 {
		return zero, false
	}

	const cols, rows = 16, 12
	topSkip := bh / 20 // skip macOS menu bar (~5%)
	usableH := bh - topSkip
	if usableH < rows {
		topSkip = 0
		usableH = bh
	}

	var luma [cols * rows]uint64
	var sum uint64
	for ry := 0; ry < rows; ry++ {
		sy := bounds.Min.Y + topSkip + (ry*usableH)/rows + usableH/(rows*2)
		if sy >= bounds.Max.Y {
			sy = bounds.Max.Y - 1
		}
		for rx := 0; rx < cols; rx++ {
			sx := bounds.Min.X + (rx*bw)/cols + bw/(cols*2)
			if sx >= bounds.Max.X {
				sx = bounds.Max.X - 1
			}
			r, g, b, _ := img.At(sx, sy).RGBA()
			// Rec.601 luminance in 16-bit channel space
			yVal := (299*uint64(r) + 587*uint64(g) + 114*uint64(b)) / 1000
			luma[ry*cols+rx] = yVal
			sum += yVal
		}
	}
	avg := sum / uint64(cols*rows)
	var out [24]byte
	for idx, v := range luma {
		if v >= avg {
			out[idx/8] |= 1 << uint(idx%8)
		}
	}
	return out, true
}

func hammingDistanceBytes(a, b []byte) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	dist := 0
	for i := 0; i < n; i++ {
		dist += bits.OnesCount8(a[i] ^ b[i])
	}
	return dist
}

// annotateVisionTargetJPEG overlays a crisp Visor orange (#E85D2A) crosshair ring (and drag line)
// on the step JPEG so mobile & desktop users can visually verify exactly where Computer Use acted.
func annotateVisionTargetJPEG(imgB64 string, act protocol.ComputerUseAction, step int) string {
	if !actionUsesPoint(act.Action) || imgB64 == "" {
		return imgB64
	}
	raw, err := base64.StdEncoding.DecodeString(imgB64)
	if err != nil {
		return imgB64
	}
	src, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return imgB64
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return imgB64
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)

	cx := int(math.Round(act.XNorm * float64(w-1)))
	cy := int(math.Round(act.YNorm * float64(h-1)))
	orange := color.RGBA{R: 232, G: 93, B: 42, A: 255}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}

	radius := w / 65
	if radius < 14 {
		radius = 14
	}
	if radius > 26 {
		radius = 26
	}

	// Draw white outer halo + orange target ring + center dot + crosshair
	drawCircleRing(rgba, cx, cy, radius+2, 3, white)
	drawCircleRing(rgba, cx, cy, radius, 3, orange)
	drawFilledCircle(rgba, cx, cy, 4, orange)
	drawLineThick(rgba, cx-radius-8, cy, cx-radius+3, cy, 2, orange)
	drawLineThick(rgba, cx+radius-3, cy, cx+radius+8, cy, 2, orange)
	drawLineThick(rgba, cx, cy-radius-8, cx, cy-radius+3, 2, orange)
	drawLineThick(rgba, cx, cy+radius-3, cx, cy+radius+8, 2, orange)

	// For drag actions, also draw vector line + destination ring
	if act.Action == "drag" {
		ex := int(math.Round(act.EndXNorm * float64(w-1)))
		ey := int(math.Round(act.EndYNorm * float64(h-1)))
		drawLineThick(rgba, cx, cy, ex, ey, 3, orange)
		drawCircleRing(rgba, ex, ey, radius/2+4, 2, white)
		drawCircleRing(rgba, ex, ey, radius/2+2, 2, orange)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 72}); err != nil {
		return imgB64
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func setPixelSafe(img *image.RGBA, x, y int, c color.RGBA) {
	if x >= 0 && y >= 0 && x < img.Bounds().Dx() && y < img.Bounds().Dy() {
		img.SetRGBA(x, y, c)
	}
}

func drawCircleRing(img *image.RGBA, cx, cy, r, thickness int, c color.RGBA) {
	rOut := float64(r) + float64(thickness)/2.0
	rIn := float64(r) - float64(thickness)/2.0
	if rIn < 0 {
		rIn = 0
	}
	rOutSq := rOut * rOut
	rInSq := rIn * rIn
	lim := int(math.Ceil(rOut))
	for dy := -lim; dy <= lim; dy++ {
		for dx := -lim; dx <= lim; dx++ {
			dSq := float64(dx*dx + dy*dy)
			if dSq <= rOutSq && dSq >= rInSq {
				setPixelSafe(img, cx+dx, cy+dy, c)
			}
		}
	}
}

func drawFilledCircle(img *image.RGBA, cx, cy, r int, c color.RGBA) {
	rSq := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= rSq {
				setPixelSafe(img, cx+dx, cy+dy, c)
			}
		}
	}
}

func drawLineThick(img *image.RGBA, x0, y0, x1, y1, thickness int, c color.RGBA) {
	dx := x1 - x0
	dy := y1 - y0
	steps := int(math.Max(math.Abs(float64(dx)), math.Abs(float64(dy))))
	if steps <= 0 {
		drawFilledCircle(img, x0, y0, thickness/2+1, c)
		return
	}
	r := thickness / 2
	for i := 0; i <= steps; i++ {
		x := x0 + dx*i/steps
		y := y0 + dy*i/steps
		drawFilledCircle(img, x, y, r, c)
	}
}
