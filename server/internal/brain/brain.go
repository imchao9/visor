package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	ActionDispatchTask   = "dispatch_task"
	ActionChatReply      = "chat_reply"
	ActionReportTasks    = "report_tasks"
	ActionLocalAgents    = "local_agents"
	ActionStatusNodes    = "status_nodes"
	ActionConfirmTask    = "confirm_task"
	ActionCancelTask     = "cancel_task"
	ActionReviewSubTask  = "review_subtask"
	ActionRetryFailed    = "retry_failed"
	ActionDecideApproval = "decide_approval"
	ActionCreateTodo     = "create_todo"
	ActionRemoteAction   = "remote_action"
	ActionOpenRemote     = "open_remote"
	ActionCapabilities   = "capabilities"
	ActionLiveBriefing   = "live_briefing"
	ActionListTodos      = "list_todos"
	ActionInspectAgyConv = "inspect_agy_conv"
	ActionSelectProject  = "select_project"
)

// LiveContext provides real-time server state (tasks, todos, approvals) so the LLM Brain
// can answer questions and coordinate work with full situational awareness.
type LiveContext struct {
	RecentTasks      []model.Task
	PendingApprovals []model.Approval
}

type PlanResult struct {
	Action          string                      `json:"action"`       // dispatch_task | report_tasks | status_nodes | confirm_task | ...
	PlannerMode     string                      `json:"planner_mode"` // llm | local_smart | voice_instant
	Explanation     string                      `json:"explanation"`
	SpeechText      string                      `json:"speech_text,omitempty"`
	ReportPeriod    string                      `json:"report_period,omitempty"` // today | 7d | all
	TargetNodeIDs   []string                    `json:"target_node_ids,omitempty"`
	ReviewAction    string                      `json:"review_action,omitempty"`     // approve | reject
	ApprovalDec     string                      `json:"approval_decision,omitempty"` // approve | deny
	RemoteAction    *protocol.ComputerUseAction `json:"remote_action,omitempty"`
	InspectNodeID   string                      `json:"inspect_node_id,omitempty"`
	InspectConvID   string                      `json:"inspect_conv_id,omitempty"`
	SelectedProject *protocol.LocalProject      `json:"selected_project,omitempty"`
	ClearProject    bool                        `json:"clear_project,omitempty"`
	TaskRequest     model.CreateTaskRequest     `json:"task_request"`
}

// PlanCommand turns a natural-language (voice or text) instruction sent to the Master Controller
// into either an instant fleet operation or a concrete TaskRequest.
func PlanCommand(ctx context.Context, req model.ControllerCommandRequest, nodes []model.Node, cfg model.BrainSettings) (PlanResult, error) {
	return PlanCommandWithContext(ctx, req, nodes, LiveContext{}, cfg)
}

// PlanCommandWithContext is the full-context entry point used by the server API and Voice Live.
func PlanCommandWithContext(ctx context.Context, req model.ControllerCommandRequest, nodes []model.Node, liveCtx LiveContext, cfg model.BrainSettings) (PlanResult, error) {
	cmd := strings.TrimSpace(req.Command)
	hasAttachments := len(req.Attachments) > 0
	if cmd == "" && hasAttachments {
		cmd = fmt.Sprintf("请查看并分析附带的 %d 张图片，给出排查结论或处理建议", len(req.Attachments))
		req.Command = cmd
	}
	if cmd == "" {
		return PlanResult{}, fmt.Errorf("指令不能为空")
	}

	// Images/screenshots default to Antigravity multimodal execution unless user explicitly chose another tool
	userTool := req.PreferredTool
	if hasAttachments && (strings.TrimSpace(req.PreferredTool) == "" || strings.EqualFold(strings.TrimSpace(req.PreferredTool), protocol.ToolAuto)) {
		req.PreferredTool = protocol.ToolAntigravity
		if hasOMPCue(strings.ToLower(cmd)) {
			req.PreferredTool = protocol.ToolOMP
			userTool = protocol.ToolOMP
		}
	}

	hasLLM := cfg.HasAPIKey && cfg.APIKey != ""
	prefTool := strings.ToLower(strings.TrimSpace(req.PreferredTool))
	prefExec := strings.ToLower(strings.TrimSpace(req.PreferredExecutor))

	// Allow spoken override: "直接发..." / "不用核对..."
	lower := strings.ToLower(cmd)
	if strings.Contains(lower, "直接发") || strings.Contains(lower, "直接派") || strings.Contains(lower, "不用核对") || strings.Contains(lower, "跳过核对") {
		req.RequiresConfirm = false
	}

	// Normalize frequent SenseVoice ASR homophones for remote screen UI commands (e.g. "晴空这里的文字" -> "清空这里的文字")
	if req.FromRemote {
		cmd = normalizeRemoteScreenASR(cmd)
		req.Command = cmd
	}

	tool := detectTool(cmd, req.PreferredTool)
	executor := detectExecutor(cmd, req.PreferredExecutor, tool)
	projectTargets, projectErr := ResolveProjectTargets(nodes, req.TargetNodeIDs, req.ProjectID, req.ProjectName, req.WorkingDir, tool, executor)
	localReq := req
	if len(projectTargets) > 0 {
		localReq.TargetNodeIDs = make([]string, 0, len(projectTargets))
		for _, target := range projectTargets {
			localReq.TargetNodeIDs = append(localReq.TargetNodeIDs, target.NodeID)
		}
	}
	finishDispatch := func(res PlanResult) (PlanResult, error) {
		if res.Action != ActionDispatchTask {
			return res, nil
		}
		if projectErr != nil {
			msg := projectErr.Error()
			return PlanResult{Action: ActionChatReply, PlannerMode: res.PlannerMode, Explanation: msg, SpeechText: msg}, nil
		}
		applyProjectContext(&res.TaskRequest, req, nodes, projectTargets)
		applyAttachmentsContext(&res.TaskRequest, req)
		executorReq := req
		executorReq.PreferredTool = userTool
		applyAntigravityDefaults(&res.TaskRequest, executorReq, nodes)
		if res.PlannerMode == "direct" || res.PlannerMode == "local_smart" ||
			(res.PlannerMode == "llm" && hasProjectContext(req.ProjectID, req.ProjectName, req.WorkingDir)) {
			res.Explanation = buildDispatchExplanation(res.TaskRequest, nodes)
			res.SpeechText = res.Explanation
		}
		return res, nil
	}

	// Fast-path: When user is actively viewing a Mac screen in Remote Control and speaks a screen UI instruction
	// (e.g. "清空这里的文字", "请把这个对话框清空一下", "把输入框改成...", "点一下发送按钮"), dispatch directly to Vision Computer Use in 0ms!
	// Skip this when caller explicitly requested DirectDispatch with a coding tool (e.g. Remote "发送给 Antigravity").
	if req.FromRemote && !hasAttachments && !req.DirectDispatch &&
		(prefTool == "" || prefTool == protocol.ToolAuto) &&
		(prefExec == "" || prefExec == "auto" || prefExec == protocol.ExecutorComputerUse) &&
		isScreenUIInstruction(cmd, true) {
		if len(nodes) == 0 {
			return PlanResult{}, fmt.Errorf("当前没有已注册的执行节点，请先在「我的」配对至少一台 Mac")
		}
		node := pickTargetOrBest(nodes, localReq.TargetNodeIDs)
		dispLabel := ""
		if req.ActiveDisplay > 0 {
			dispLabel = fmt.Sprintf("（第 %d 屏）", req.ActiveDisplay)
		}
		return finishDispatch(PlanResult{
			Action:      ActionDispatchTask,
			PlannerMode: "remote_vision_instant",
			Explanation: fmt.Sprintf("正在视觉识别 %s%s 画面并执行：%s", node.Name, dispLabel, shortTitle(cmd)),
			SpeechText:  fmt.Sprintf("正在看%s屏幕并帮你%s", node.Name, shortTitle(cmd)),
			TaskRequest: model.CreateTaskRequest{
				Title:           shortTitle(cmd),
				Description:     cmd,
				Kind:            protocol.TaskKindSingleAgent,
				ExecutorType:    protocol.ExecutorComputerUse,
				AgentTool:       protocol.ToolAuto,
				RequiresConfirm: false,
				SourceLabel:     "灵镜 · 远控视觉",
				SubTasks: []model.CreateSubTaskInput{{
					NodeID:       node.ID,
					Title:        shortTitle(cmd),
					Prompt:       cmd,
					ExecutorType: protocol.ExecutorComputerUse,
					AgentTool:    protocol.ToolAuto,
				}},
			},
		})
	}

	// Explicit dispatch and clear text commands bypass LLM planning.
	if shouldDirectDispatch(req, nodes) {
		if len(nodes) == 0 {
			return PlanResult{}, fmt.Errorf("当前没有已注册的执行节点，请先在「我的」配对至少一台 Mac")
		}
		res := planLocally(localReq, nodes)
		res.Action = ActionDispatchTask
		if req.DirectDispatch {
			res.PlannerMode = "direct"
		}
		return finishDispatch(res)
	}

	if !hasAttachments {
		if instant, ok := detectInstantIntent(req, nodes, req.VoiceMode && hasLLM); ok {
			return finishDispatch(instant)
		}
	}
	if len(nodes) == 0 {
		return PlanResult{}, fmt.Errorf("当前没有已注册的执行节点，请先在「我的」配对至少一台 Mac")
	}

	if hasLLM && (req.VoiceMode || !hasClearTaskDispatchIntent(req, nodes)) {
		res, err := planWithLLM(ctx, req, nodes, liveCtx, cfg)
		if err == nil {
			if res.Action == "" {
				res.Action = ActionDispatchTask
			}
			return finishDispatch(res)
		}
		logBrainPlanFallback(err)
	}
	res := planLocally(localReq, nodes)
	res.Action = ActionDispatchTask
	return finishDispatch(res)
}

func hasExplicitDispatchOverride(req model.ControllerCommandRequest) bool {
	if req.DirectDispatch || len(req.Attachments) > 0 {
		return true
	}
	prefTool := strings.ToLower(strings.TrimSpace(req.PreferredTool))
	if prefTool != "" && prefTool != protocol.ToolAuto {
		return true
	}
	prefExec := strings.ToLower(strings.TrimSpace(req.PreferredExecutor))
	if prefExec != "" && prefExec != "auto" {
		return true
	}
	return false
}

func shouldDirectDispatch(req model.ControllerCommandRequest, nodes []model.Node) bool {
	if req.VoiceMode {
		return false
	}
	if hasExplicitDispatchOverride(req) {
		return true
	}
	if detectTool(req.Command, req.PreferredTool) != protocol.ToolAuto {
		return true
	}
	return false
}

func hasClearTaskDispatchIntent(req model.ControllerCommandRequest, nodes []model.Node) bool {
	cmd := strings.TrimSpace(req.Command)
	if cmd == "" {
		return false
	}
	lower := strings.ToLower(cmd)
	hasStrongActionCue := containsAny(lower,
		"修复", "修一下", "修掉", "去修", "帮我修",
		"重构", "开发", "实现", "新增", "写一个", "做一个",
		"跑单测", "跑一下", "单元测试", "编译", "构建", "部署", "发布新版本", "发版本",
		"排查并", "定位并", "帮我写", "帮我改", "帮我优化", "帮我实现", "帮我加",
		"修改", "改一下", "改造", "优化一下", "加一个", "加上", "删掉", "移除", "调整", "升级", "接入", "集成", "补全",
		"http://", "https://", "/users/", ".go", ".ts", ".tsx", ".kt", ".rs", ".html", ".py",
	)
	if isPureQuestionWithoutAction(lower) && !hasStrongActionCue {
		return false
	}
	if hasStrongActionCue {
		return true
	}
	if strings.TrimSpace(req.ProjectID) != "" || strings.TrimSpace(req.WorkingDir) != "" {
		return true
	}
	if MatchProjectInText(cmd, nodes) != nil || len(matchMentionedNodes(cmd, nodes)) > 0 {
		return true
	}
	return false
}

func isPureQuestionWithoutAction(lower string) bool {
	if strings.HasSuffix(lower, "?") || strings.HasSuffix(lower, "？") {
		return true
	}
	return containsAny(lower, "为什么", "怎么回事", "怎么没", "去哪里", "去哪了", "跑去哪", "怎么样", "进展如何", "做到哪", "有啥", "有哪些", "是什么", "能否帮我看")
}

var (
	brainLogMu   sync.Mutex
	brainLogLast time.Time
)

func logBrainPlanFallback(err error) {
	if err == nil {
		return
	}
	brainLogMu.Lock()
	defer brainLogMu.Unlock()
	if time.Since(brainLogLast) < 60*time.Second {
		return
	}
	brainLogLast = time.Now()
	log.Printf("[brain][WARN] LLM planning failed, falling back to local rule planner: %v", err)
}

func detectInstantIntent(req model.ControllerCommandRequest, nodes []model.Node, voiceSmartLLM bool) (PlanResult, bool) {
	cmd := strings.TrimSpace(req.Command)
	lower := strings.ToLower(cmd)
	mentioned := matchMentionedNodes(cmd, nodes)
	targetIDs := append([]string(nil), req.TargetNodeIDs...)
	if len(targetIDs) == 0 {
		for _, n := range mentioned {
			targetIDs = append(targetIDs, n.ID)
		}
	}

	// Skip rigid canned replies/templates when Voice Live has a live LLM available,
	// so every conversational / status / project / Antigravity question gets a real smart answer.
	if !voiceSmartLLM {
		// A0. Simple greetings / casual chat ("你好", "在吗", "测试一下")
		if len([]rune(cmd)) <= 10 && containsAny(lower, "你好", "您好", "哈喽", "hello", "hi", "在吗", "在不在", "喂", "早上好", "晚上好") {
			online := 0
			for _, n := range nodes {
				if n.Status != protocol.NodeStatusOffline {
					online++
				}
			}
			reply := fmt.Sprintf("我在！当前有 %d 台电脑在线。你可以直接说话派发任务，或者说「上报每台机器修了多少bug」「打开主力Mac控屏」。", online)
			return PlanResult{
				Action:      ActionChatReply,
				PlannerMode: "voice_instant",
				Explanation: reply,
				SpeechText:  reply,
			}, true
		}

		// A. Capabilities / Help ("你能干什么", "有哪些能力", "支持什么语音指令")
		if containsAny(lower, "你能干什么", "你能做什么", "有什么功能", "有哪些功能", "有哪些能力", "什么能力", "支持哪些指令", "语音能做什么", "怎么用语音") {
			help := "一个语音框就能操控全部电脑：1. 说「上报每台机器修了多少bug」看任务战报；2. 说「让主力Mac用Claude修登录bug」派活；3. 说「确认发送」「全部验收通过」「允许审批」「重派失败任务」管流程；4. 说「打开主力Mac控屏」或「打开主力Mac的微信」直接控机；5. 说「记个待办：明早10点评审」随口记事。"
			return PlanResult{
				Action:      ActionCapabilities,
				PlannerMode: "voice_instant",
				Explanation: help,
				SpeechText:  help,
			}, true
		}

		// B0. Live Local Computer AI Agent Tasks & Executive Briefing
		hasAgentSubject := hasOMPCue(lower) || containsAny(lower, "agent", "antigravity", "反重力", "claude", "codex", "muse", "ai应用", "ai任务", "本地agent", "电脑agent")
		hasQueryIntent := containsAny(lower, "多少", "几个", "哪些", "什么任务", "在跑", "跑了", "正在跑", "运行", "活动", "状态", "列表", "看看", "查一下", "查看", "情况", "进度", "执行了", "做了", "总结")
		isDispatchAction := containsAny(lower, "去修", "帮我修", "帮我写", "帮我改", "帮我优化", "去写", "去改", "跑单测", "跑一下", "重构", "新建任务", "创建一个", "调用", "用claude", "用 claude", "用codex", "用 codex", "用muse", "用 muse", "用omp", "用 omp", "用agy", "用 agy", "桌面端", "客户端", "命令行", "优化", "修改", "改一下", "改造", "实现", "新增", "加一个", "加上", "删掉", "移除", "调整", "升级", "排查", "定位", "写一个", "做一个", "开发", "重做", "修复这个", "修复一下", "修一下", "修掉", "部署")

		if !isDispatchAction && (containsAny(lower, "汇报一下", "给我汇报", "同步进度", "同步一下", "工作简报", "语音简报", "来个简报", "有什么要处理", "现在怎么样", "整体情况", "整体进度", "电脑执行了哪些", "电脑它执行了哪些", "执行了哪些具体", "做了哪些具体任务") ||
			(containsAny(lower, "电脑", "机器") && containsAny(lower, "执行了哪些", "跑了哪些", "做了什么", "在干嘛", "在忙什么") && containsAny(lower, "任务", "总结", "汇报", "看看", "一下"))) {
			return PlanResult{
				Action:        ActionLiveBriefing,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: targetIDs,
				Explanation:   "正在汇总当前设备、本地 Agent、任务进度与待办",
			}, true
		}

		// Quick Todo List Query ("有什么待办", "念一下待办", "我的待办")
		if !isDispatchAction && containsAny(lower, "待办") && containsAny(lower, "什么", "哪些", "几个", "多少", "念", "读", "看看", "查看", "列表", "汇报") &&
			!containsAny(lower, "记个", "记一个", "添加", "新建", "创建", "加个") {
			return PlanResult{
				Action:      ActionListTodos,
				PlannerMode: "voice_instant",
				Explanation: "正在查看你的未完成待办",
			}, true
		}

		if hasAgentSubject && hasQueryIntent && !isDispatchAction {
			return PlanResult{
				Action:        ActionLocalAgents,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: targetIDs,
				Explanation:   "正在查看电脑本地 Agent 实时任务状态",
			}, true
		}

		// B. Bug / Task Status Report
		lowerNoUI := strings.NewReplacer("进度条", "", "状态栏", "", "状态码", "", "状态机", "", "状态标签", "", "状态灯", "").Replace(lower)
		hasReportVerb := containsAny(lowerNoUI, "上报", "汇报", "报告", "统计", "汇总", "战报", "日报", "周报", "多少", "几个", "情况", "进度", "状态")
		hasTaskNoun := containsAny(lowerNoUI, "bug", "修复", "修了", "任务", "战报", "日报", "周报", "完成", "做了", "工作量", "成果")
		if !isDispatchAction && (hasReportVerb && hasTaskNoun) && !containsAny(lower, "去修", "帮我修", "修复这个", "修复一下", "修一下", "新建任务", "创建一个") {
			period := "all"
			if containsAny(lower, "今天", "今日", "当天", "日报") {
				period = "today"
			} else if containsAny(lower, "本周", "这周", "一周", "近7天", "近七天", "最近7天", "周报") {
				period = "7d"
			}
			return PlanResult{
				Action:        ActionReportTasks,
				PlannerMode:   "voice_instant",
				ReportPeriod:  period,
				TargetNodeIDs: targetIDs,
				Explanation:   "正在汇总各台机器的任务与 Bug 修复状态",
			}, true
		}

		// C. Fleet / Node Online Status
		if !isDispatchAction && containsAny(lowerNoUI, "哪些机器在线", "几台机器", "几台电脑", "设备状态", "机器状态", "节点状态", "电脑状态", "在线状态", "电脑在线", "机器在线", "节点在线", "设备在线", "运行状态", "在线吗", "在干嘛", "在忙什么", "查看设备") &&
			!containsAny(lower, "ai应用", "antigravity", "claude", "codex", "muse", "进程") {
			return PlanResult{
				Action:        ActionStatusNodes,
				PlannerMode:   "voice_instant",
				ReportPeriod:  "today",
				TargetNodeIDs: targetIDs,
				Explanation:   "正在查询所有机器在线与运行状态",
			}, true
		}
	}

	// D. Confirm / Cancel Pending Task ("确认发送", "核对通过", "取消发送")
	if len([]rune(cmd)) <= 16 {
		if containsAny(lower, "确认发送", "确认派发", "核对通过", "核对后发送", "核对发送", "确认执行", "确定发送", "确定派发", "同意发送") {
			return PlanResult{
				Action:      ActionConfirmTask,
				PlannerMode: "voice_instant",
				Explanation: "正在确认并派发最新待核对任务",
			}, true
		}
		if containsAny(lower, "取消发送", "取消任务", "取消刚才", "停止任务", "终止任务", "别发了") {
			return PlanResult{
				Action:      ActionCancelTask,
				PlannerMode: "voice_instant",
				Explanation: "正在取消当前任务",
			}, true
		}
	}

	// E. Review SubTasks ("验收通过", "全部通过", "打回重发")
	if len([]rune(cmd)) <= 20 {
		if containsAny(lower, "验收通过", "全部通过", "通过验收", "审核通过", "确认完成") {
			return PlanResult{
				Action:        ActionReviewSubTask,
				PlannerMode:   "voice_instant",
				ReviewAction:  "approve",
				TargetNodeIDs: targetIDs,
				Explanation:   "正在验收通过待审核任务",
			}, true
		}
		if containsAny(lower, "打回重发", "打回重做", "验收不通过", "打回任务", "打回") {
			return PlanResult{
				Action:        ActionReviewSubTask,
				PlannerMode:   "voice_instant",
				ReviewAction:  "reject",
				TargetNodeIDs: targetIDs,
				Explanation:   "正在打回并重新派发任务",
			}, true
		}
	}

	// F. Retry Failed Tasks ("重派失败任务", "重试失败")
	if containsAny(lower, "重派失败", "重试失败", "重新跑失败", "重发失败", "失败的重派", "重派一下") {
		return PlanResult{
			Action:        ActionRetryFailed,
			PlannerMode:   "voice_instant",
			TargetNodeIDs: targetIDs,
			Explanation:   "正在重派失败的子任务",
		}, true
	}

	// G. Decide Risk Approval ("允许审批", "批准执行", "拒绝审批", or short "批准"/"拒绝" in Voice Live mode)
	if len([]rune(cmd)) <= 18 {
		if containsAny(lower, "允许审批", "批准执行", "同意审批", "批准高危", "允许执行", "批准操作", "通过审批") ||
			(req.VoiceMode && containsAny(stripSpokenNoise(lower), "批准", "允许", "同意")) {
			return PlanResult{
				Action:      ActionDecideApproval,
				PlannerMode: "voice_instant",
				ApprovalDec: "approve",
				Explanation: "正在批准待确认的高危操作",
			}, true
		}
		if containsAny(lower, "拒绝审批", "拒绝执行", "拒绝高危", "拒绝操作", "不同意执行") ||
			(req.VoiceMode && containsAny(stripSpokenNoise(lower), "拒绝", "不批准", "不同意")) {
			return PlanResult{
				Action:      ActionDecideApproval,
				PlannerMode: "voice_instant",
				ApprovalDec: "deny",
				Explanation: "正在拒绝高危操作并安全中止",
			}, true
		}
	}

	// H. Quick Personal Todo ("记个待办：...", "待办：...", "todo: ...", "提醒我...", "别忘了...")
	cleanedForTodo := stripSpokenNoise(cmd)
	for _, cand := range []string{cmd, cleanedForTodo} {
		candLower := strings.ToLower(cand)
		for _, prefix := range []string{
			"记个待办", "记一个待办", "记录待办", "加个待办", "添加待办", "新建待办", "创建待办", "个人待办",
			"待办：", "待办:", "待办 ",
			"todo：", "todo:", "todo ",
			"备忘：", "备忘:", "备忘 ",
			"记一下待办", "帮我记一下", "记一下：", "记一下:", "记一下 ",
			"提醒我", "别忘了", "别忘记",
		} {
			if strings.HasPrefix(candLower, prefix) {
				title := strings.TrimSpace(strings.TrimLeft(cand[len(prefix):], "：:，, "))
				if title != "" {
					return PlanResult{
						Action:      ActionCreateTodo,
						PlannerMode: "voice_instant",
						Explanation: fmt.Sprintf("已记下个人待办「%s」", shortTitle(title)),
						SpeechText:  fmt.Sprintf("好的，已帮你记下待办：%s", shortTitle(title)),
						TaskRequest: model.CreateTaskRequest{
							Title:       shortTitle(title),
							Description: title,
							Kind:        protocol.TaskKindManual,
							ProjectID:   req.ProjectID,
							ProjectName: req.ProjectName,
							ProjectPath: req.WorkingDir,
							WorkingDir:  req.WorkingDir,
							SourceLabel: "灵镜 · 快捷待办",
						},
					}, true
				}
			}
		}
	}

	// I. Open Live Remote Control Screen ("打开主力Mac控屏", "看看主力Mac屏幕", "远程控制主力Mac")
	if !req.FromRemote && len(nodes) > 0 && containsAny(lower, "控屏", "远程控制", "连上桌面", "看看屏幕", "看下屏幕", "看一眼屏幕", "查看屏幕", "远程桌面") &&
		!containsAny(lower, "写", "改", "修", "跑", "测试", "分析") {
		node := pickTargetOrBest(nodes, targetIDs)
		return PlanResult{
			Action:        ActionOpenRemote,
			PlannerMode:   "voice_instant",
			TargetNodeIDs: []string{node.ID},
			Explanation:   fmt.Sprintf("正在打开 %s 实时远控画面", node.Name),
			SpeechText:    fmt.Sprintf("好的，正在为你打开%s的实时画面", node.Name),
		}, true
	}

	// J. Direct Instant Mac Desktop Action ("打开主力Mac的微信", "主力Mac截屏", "主力Mac锁屏")
	if len(nodes) > 0 && len([]rune(cmd)) <= 22 && !containsAny(lower, "帮我写", "帮我改", "帮我修", "跑单测", "分析", "重构", "总结", "检查") {
		node := pickTargetOrBest(nodes, targetIDs)
		if containsAny(lower, "截屏", "截个屏", "截张图", "截图看看") {
			return PlanResult{
				Action:        ActionOpenRemote,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: []string{node.ID},
				Explanation:   fmt.Sprintf("正在查看 %s 实时屏幕", node.Name),
				SpeechText:    fmt.Sprintf("正在连接%s的屏幕画面", node.Name),
			}, true
		}
		if containsAny(lower, "锁屏", "锁定屏幕") {
			return PlanResult{
				Action:        ActionRemoteAction,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: []string{node.ID},
				RemoteAction:  &protocol.ComputerUseAction{Action: "lock_screen"},
				Explanation:   fmt.Sprintf("已向 %s 发送锁屏指令", node.Name),
				SpeechText:    fmt.Sprintf("已帮你将%s锁屏", node.Name),
			}, true
		}
		if containsAny(lower, "显示桌面", "回到桌面", "返回桌面") {
			return PlanResult{
				Action:        ActionRemoteAction,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: []string{node.ID},
				RemoteAction:  &protocol.ComputerUseAction{Action: "show_desktop"},
				Explanation:   fmt.Sprintf("已让 %s 显示桌面", node.Name),
				SpeechText:    fmt.Sprintf("已帮%s显示桌面", node.Name),
			}, true
		}
		if containsAny(lower, "所有窗口", "调度中心") {
			return PlanResult{
				Action:        ActionRemoteAction,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: []string{node.ID},
				RemoteAction:  &protocol.ComputerUseAction{Action: "mission_control"},
				Explanation:   fmt.Sprintf("已打开 %s 的调度中心", node.Name),
				SpeechText:    fmt.Sprintf("已帮%s展开所有窗口", node.Name),
			}, true
		}
		if containsAny(lower, "唤醒屏幕", "亮屏", "唤醒电脑") {
			return PlanResult{
				Action:        ActionRemoteAction,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: []string{node.ID},
				RemoteAction:  &protocol.ComputerUseAction{Action: "wake_screen"},
				Explanation:   fmt.Sprintf("已唤醒 %s 屏幕", node.Name),
				SpeechText:    fmt.Sprintf("已帮你唤醒%s屏幕", node.Name),
			}, true
		}
		if appName := extractDirectOpenApp(cmd, nodes); appName != "" {
			return PlanResult{
				Action:        ActionRemoteAction,
				PlannerMode:   "voice_instant",
				TargetNodeIDs: []string{node.ID},
				RemoteAction:  &protocol.ComputerUseAction{Action: "open_app", AppName: appName},
				Explanation:   fmt.Sprintf("已在 %s 打开 %s", node.Name, appName),
				SpeechText:    fmt.Sprintf("好的，已在%s上打开%s", node.Name, appName),
			}, true
		}
	}

	return PlanResult{}, false
}

func containsAny(text string, subs ...string) bool {
	for _, s := range subs {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

func pickTargetOrBest(nodes []model.Node, targetIDs []string) model.Node {
	if len(targetIDs) > 0 {
		for _, n := range nodes {
			if n.ID == targetIDs[0] {
				return n
			}
		}
	}
	return pickBestNode(nodes, protocol.ToolAuto, protocol.ExecutorCLI)
}

func stripSpokenNoise(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "。！？，、.!?, ")
	for _, p := range []string{"请你", "请帮我", "请", "帮我", "麻烦帮我", "麻烦", "给我"} {
		if strings.HasPrefix(s, p) && len([]rune(strings.TrimSpace(strings.TrimPrefix(s, p)))) >= 2 {
			s = strings.TrimSpace(strings.TrimPrefix(s, p))
			break
		}
	}
	return strings.TrimRight(strings.TrimSpace(s), "。！？，、.!?, ")
}

func extractDirectOpenApp(cmd string, nodes []model.Node) string {
	cmd = stripSpokenNoise(cmd)
	idx := strings.Index(cmd, "打开")
	prefixLen := len("打开")
	if idx < 0 {
		idx = strings.Index(cmd, "启动")
		prefixLen = len("启动")
	}
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(cmd[idx+prefixLen:])
	for _, n := range nodes {
		if n.Name != "" {
			rest = strings.ReplaceAll(rest, n.Name, "")
		}
	}
	rest = strings.TrimSpace(strings.TrimLeft(rest, "的上的 "))
	rest = strings.TrimRight(rest, "。！？!,. 吧呀啊呢一下")
	rest = strings.TrimSpace(rest)
	if rest == "" || len([]rune(rest)) > 16 {
		return ""
	}
	appMap := map[string]string{
		"微信":          "WeChat",
		"wechat":      "WeChat",
		"飞书":          "Lark",
		"信息":          "Messages",
		"浏览器":         "Google Chrome",
		"chrome":      "Google Chrome",
		"safari":      "Safari",
		"终端":          "Terminal",
		"terminal":    "Terminal",
		"访达":          "Finder",
		"finder":      "Finder",
		"antigravity": "Antigravity",
		"反重力":         "Antigravity",
		"codex":       "Codex",
		"claude":      "Claude",
		"cursor":      "Cursor",
		"xcode":       "Xcode",
		"备忘录":         "Notes",
	}
	if mapped, ok := appMap[strings.ToLower(rest)]; ok {
		return mapped
	}
	return ""
}

// planWithLLM invokes an OpenAI-compatible Chat Completions endpoint with full live Mac context
// (projects, Antigravity conversations, Visor tasks, todos, approvals, and multi-turn history).
func planWithLLM(ctx context.Context, req model.ControllerCommandRequest, nodes []model.Node, liveCtx LiveContext, cfg model.BrainSettings) (PlanResult, error) {
	type projectBrief struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Path         string `json:"path"`
		RunningCount int    `json:"running_count,omitempty"`
	}
	type agyBrief struct {
		ID      string `json:"id"`
		Agent   string `json:"agent"`
		Project string `json:"project,omitempty"`
		Title   string `json:"title"`
		Status  string `json:"status"`
		Steps   int    `json:"steps,omitempty"`
		Summary string `json:"summary,omitempty"`
	}
	type nodeBrief struct {
		ID           string         `json:"id"`
		Name         string         `json:"name"`
		Role         string         `json:"role"`
		Status       string         `json:"status"`
		Capabilities []string       `json:"capabilities"`
		RunningAgent int            `json:"running_agents,omitempty"`
		TodayAgent   int            `json:"today_agents,omitempty"`
		Projects     []projectBrief `json:"projects,omitempty"`
		LocalAgents  []agyBrief     `json:"local_agents,omitempty"`
	}
	briefs := make([]nodeBrief, 0, len(nodes))
	for _, n := range nodes {
		nb := nodeBrief{
			ID:           n.ID,
			Name:         n.Name,
			Role:         n.RoleTag,
			Status:       n.Status,
			Capabilities: n.Capabilities,
			RunningAgent: n.RunningAgentCount,
			TodayAgent:   n.TodayAgentCount,
		}
		for i, p := range n.Projects {
			if i >= 18 {
				break
			}
			nb.Projects = append(nb.Projects, projectBrief{
				ID:           p.ID,
				Name:         p.Name,
				Path:         p.Path,
				RunningCount: p.RunningCount,
			})
		}
		for i, ag := range n.LocalAgents {
			if i >= 12 {
				break
			}
			nb.LocalAgents = append(nb.LocalAgents, agyBrief{
				ID:      ag.ID,
				Agent:   ag.Agent,
				Project: ag.Project,
				Title:   ag.Title,
				Status:  ag.Status,
				Steps:   ag.StepCount,
				Summary: ag.Summary,
			})
		}
		briefs = append(briefs, nb)
	}
	nodesJSON, _ := json.Marshal(briefs)

	var taskLines []string
	var todoLines []string
	for _, t := range liveCtx.RecentTasks {
		if t.Kind == protocol.TaskKindManual {
			if t.Status != protocol.StatusDone && t.Status != protocol.StatusCancelled && len(todoLines) < 8 {
				todoLines = append(todoLines, t.Title)
			}
			continue
		}
		if len(taskLines) < 6 {
			sum := ""
			if len(t.SubTasks) > 0 && t.SubTasks[0].Summary != "" {
				sum = " | " + t.SubTasks[0].Summary
			}
			taskLines = append(taskLines, fmt.Sprintf("[%s] %s%s", t.Status, t.Title, sum))
		}
	}
	var aprLines []string
	for _, a := range liveCtx.PendingApprovals {
		aprLines = append(aprLines, fmt.Sprintf("%s(%s): %s", a.ToolName, a.Description, a.CommandPreview))
	}

	sysPrompt := `你是「灵镜 · 主控」智能随身助理与分布式调度大脑。你掌握用户电脑上的真实项目列表（Antigravity 项目）、Antigravity 正在运行/最近的会话任务及进展摘要、灵镜派发任务与个人待办。
只返回严格 JSON，不要包含 markdown 代码块或多余解释。

重要规则：
1. 根据用户意图选择最合适的 action：
   - "chat_reply"：用户是在询问状态、查看项目列表、了解 Antigravity 任务进展、汇报/总结工作、讨论方案、追问上下文、或闲聊时，必须结合下方真实上下文直接给出具体、有信息量的中文回答（严禁只回“已为你检查XX”之类不含真实数据的空话）：
     {"action": "chat_reply", "explanation": "结构化展示给用户看的中文回答", "speech_text": "可选：更适合口语播报的精简版"}
     【排版要求（严禁把长回答挤成一整段！）】：
     - 第 1 行用 1 句简短核心结论总览（不超过 45 字）；
     - 接下来用换行分点列出关键信息，每条以「• 小标题：内容」开头（把不同项目、设备、结论、卡点拆成独立条目，每条简洁明了）；
     - 如果最后要给出可执行的下一步建议或追问，另起一行以「👉 」开头写一句用户可直接点击执行的短指令（例如：👉 拉取 ADB 刷机分析的最新对话）；
     - 不要使用 **、###、反引号等 Markdown 符号，直接用纯中文和「• 」「👉 」即可。
   - "create_todo"：当用户要求记录个人待办、备忘、提醒事项（如“帮我记个待办…”“明天提醒我…”“记一下要做什么”），【必须】返回 create_todo 让系统真实落盘，严禁用 chat_reply 假装已记下：
     {"action": "create_todo", "title": "简短待办标题", "description": "完整待办内容", "explanation": "好的，已帮你记下待办：XX"}
   - "inspect_agy_conv"：当用户明确追问某个具体 Antigravity 任务/会话的详细内容、最新回复、做了什么细节、或者当前 summary 信息不够回答时，返回该 action 让系统实时读取该会话最新对话记录再向用户汇报：
     {"action": "inspect_agy_conv", "node_id": "节点ID", "conversation_id": "对应 local_agents 中的 id", "explanation": "正在查看该 Antigravity 任务的最新对话详情"}
   - "select_project"：当用户明确说要切换/选中某个项目（如“切到 cm-agent 项目”“接下来在 Visor 里干活”“取消选中项目”），返回：
     {"action": "select_project", "project_id": "对应 projects 中的 id（取消则留空）", "project_name": "项目名（取消则留空）", "clear_project": false, "explanation": "已切换到 XX 项目"}
   - "dispatch_task"：只要用户表达了想让电脑操作界面、打开应用、点击/输入、写/改代码、跑命令、重新生成、或让 Antigravity/Codex/Claude 执行实际动作，【必须】返回 action="dispatch_task"！
2. 如果需要电脑执行任务，支持的 executor_type:
   - "desktop": 用户明确要求通过桌面客户端执行或在桌面侧栏查看会话时使用
   - "cli": 默认通过本机官方命令行执行编程任务。Antigravity 优先使用 ACP，支持后台执行和进度回传。
   - "computer_use": 通用视觉 Computer Use 操作电脑桌面任意界面
   - "shell": 执行 macOS 终端 zsh 命令 — 注意！当 executor_type 为 "shell" 时，prompt 必须是【可直接执行的合法 zsh/bash 命令】，严禁把中文自然语言放进 shell 的 prompt！
3. 支持的 agent_tool: "antigravity" | "codex" | "gemini_codex" | "claude" | "muse" | "omp" | "shell" | "auto"
   - 当用户希望“让 Gemini / Antigravity 规划并委托 Codex 写代码”或“Gemini 委托 Codex 干活”时，选择 "gemini_codex"（executor_type 用 "cli"）。
   注意用户语音可能把 Antigravity 说成 Antivirus/反重力/安提，把 Codex 说成 CodeDesk。
   【强约束】如果下方「用户偏好工具」不是 auto，必须严格使用该工具（禁止擅自降级为 shell）；如果「偏好模式」不是 auto，必须严格使用该模式！
4. 【严禁丢信息】如果用户原始指令中包含网址链接（http/https URL）、文件路径、报错日志、项目名或粘贴的参考素材，必须在 subtask 的 prompt 中完整原样保留，严禁省略或篡改！
5. 【项目绑定】如果用户已选中当前项目，或在话里提到了 projects 列表中的某个项目名，务必在 subtask 中填好对应的 project_id 和 working_dir（填该项目的真实 path）。
6. 【语音容错】用户输入可能来自语音识别，若出现轻微同音误差（如「晴空/星空」=「清空」、「反重力/安提」=「Antigravity」），请结合项目上下文直接理解真实意图，不要因谐音字反问。

执行任务时的输出 JSON 格式:
{
  "action": "dispatch_task",
  "title": "简短任务标题",
  "kind": "single_agent | multi_split | multi_fanout",
  "explanation": "给用户看的一句话调度说明",
  "subtasks": [
    {
      "node_id": "必须在可用节点列表中",
      "title": "子任务标题",
      "prompt": "发给该节点的清晰具体指令（shell 模式必须为合法可执行命令）",
      "executor_type": "cli | desktop | computer_use | shell",
      "agent_tool": "antigravity | codex | gemini_codex | claude | muse | omp | shell | auto",
      "target_app": "当 executor_type 为 desktop 时填 Antigravity / Codex / Claude 等",
      "project_id": "可选：匹配到的项目 id",
      "working_dir": "可选：匹配到的项目绝对路径"
    }
  ]
}`

	if req.FromRemote {
		dispNum := req.ActiveDisplay
		if dispNum <= 0 {
			dispNum = 1
		}
		sysPrompt += fmt.Sprintf(`

【远程控屏实时视觉模式强化要求】
- 用户此刻正在手机「远程控屏」界面实时看着电脑第 %d 屏！
- 只要用户是在针对当前看到的画面下达界面操作指令（如清空这里/输入框/对话框的文字、把输入框内容改成XX、点击某个按钮/选项、关闭弹窗、识别屏幕上写了什么、滚动页面等），【必须】返回 action="dispatch_task" 且 subtask 的 executor_type="computer_use"！
- 只有当用户明确要求写/改项目代码、运行终端命令、或调用 Antigravity/Codex/Claude CLI 干研发任务时，才使用 executor_type="cli" 或 "shell"。`, dispNum)
	}

	if req.VoiceMode {
		sysPrompt += `

【语音 Live 免看屏办公模式强化要求】
- 你正在和用户实时语音通话，像一位极聪明、熟悉所有项目进展的贴身技术副驾，绝不机械念模板或复读字段名！
- explanation 会被直接朗读：用自然、干练的中文口语（通常 2~4 句话直击重点），严禁出现 Markdown 符号（#、**、反引号）、UUID、长路径或编号列表轰炸。
- 如果用户问“现在电脑/Antigravity 在干嘛”或“汇报一下”：直接挑出正在运行和最关键的 2~3 个项目任务，用人话讲清楚每个任务具体在做什么进展（利用 local_agents.summary），最后顺口提一句有没有待审批或失败任务，并主动问要不要深入看某个项目或派个活。
- 如果用户追问某个 Antigravity 任务的细节、结论或最新结果（例如“new-lesson-research 那个数据分析做到哪了？”），优先返回 action="inspect_agy_conv" 去拉真实对话详情，不要胡乱猜测！
- 如果用户明确要派活，返回 dispatch_task，explanation 用一句自然口语说清已安排给哪个工具在哪个项目执行。`
	}

	histStr := ""
	if len(req.History) > 0 {
		var hLines []string
		start := 0
		if len(req.History) > 12 {
			start = len(req.History) - 12
		}
		for _, turn := range req.History[start:] {
			role := "用户"
			if turn.Role == "assistant" {
				role = "助理"
			}
			hLines = append(hLines, fmt.Sprintf("%s：%s", role, turn.Text))
		}
		histStr = "\n最近对话上下文:\n" + strings.Join(hLines, "\n")
	}

	curProjStr := "无（未限定项目）"
	if req.ProjectName != "" || req.WorkingDir != "" {
		curProjStr = fmt.Sprintf("name=%s, id=%s, path=%s", req.ProjectName, req.ProjectID, req.WorkingDir)
	}
	extraCtx := ""
	if len(taskLines) > 0 {
		extraCtx += "\n最近灵镜派发任务:\n- " + strings.Join(taskLines, "\n- ")
	}
	if len(todoLines) > 0 {
		extraCtx += "\n未完成个人待办: " + strings.Join(todoLines, "；")
	}
	if len(aprLines) > 0 {
		extraCtx += "\n待审批高危操作: " + strings.Join(aprLines, "；")
	}
	if len(req.Attachments) > 0 {
		names := make([]string, 0, len(req.Attachments))
		for _, a := range req.Attachments {
			names = append(names, a.Name)
		}
		extraCtx += fmt.Sprintf("\n用户附带图片附件（共 %d 张，需派发给支持多模态的 AI Agent 如 Antigravity，禁止退化为 shell）: %s", len(req.Attachments), strings.Join(names, ", "))
	}

	userMsg := fmt.Sprintf(
		"在线节点、项目列表与 Antigravity 本地任务: %s\n当前选中项目: %s\n用户偏好工具: %s | 偏好模式: %s | 指定节点: %v%s%s\n用户最新指令: %s",
		string(nodesJSON),
		curProjStr,
		req.PreferredTool,
		req.PreferredExecutor,
		req.TargetNodeIDs,
		extraCtx,
		histStr,
		req.Command,
	)

	modelName := strings.TrimSpace(cfg.Model)
	if req.VoiceMode && strings.HasSuffix(strings.ToLower(modelName), "-lite") &&
		strings.TrimSpace(cfg.VisionModel) != "" &&
		strings.TrimSpace(cfg.VisionBaseURL) == "" &&
		strings.TrimSpace(cfg.VisionAPIKey) == "" {
		modelName = strings.TrimSpace(cfg.VisionModel)
	}

	content, err := callChatCompletion(ctx, cfg, modelName, sysPrompt, userMsg, 0.2, 28*time.Second)
	if err != nil && modelName != strings.TrimSpace(cfg.Model) && strings.TrimSpace(cfg.Model) != "" {
		content, err = callChatCompletion(ctx, cfg, strings.TrimSpace(cfg.Model), sysPrompt, userMsg, 0.2, 25*time.Second)
	}
	if err != nil {
		return PlanResult{}, err
	}

	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var parsed struct {
		Action         string                     `json:"action"`
		Title          string                     `json:"title"`
		Description    string                     `json:"description"`
		Kind           string                     `json:"kind"`
		Explanation    string                     `json:"explanation"`
		SpeechText     string                     `json:"speech_text"`
		NodeID         string                     `json:"node_id"`
		ConversationID string                     `json:"conversation_id"`
		ProjectID      string                     `json:"project_id"`
		ProjectName    string                     `json:"project_name"`
		ClearProject   bool                       `json:"clear_project"`
		SubTasks       []model.CreateSubTaskInput `json:"subtasks"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		if req.VoiceMode && content != "" && !strings.HasPrefix(content, "{") {
			return PlanResult{
				Action:      ActionChatReply,
				PlannerMode: "llm",
				Explanation: content,
				SpeechText:  content,
			}, nil
		}
		return PlanResult{}, fmt.Errorf("invalid llm plan json")
	}
	switch parsed.Action {
	case ActionChatReply:
		if !hasExplicitDispatchOverride(req) && strings.TrimSpace(parsed.Explanation) != "" {
			return PlanResult{
				Action:      ActionChatReply,
				PlannerMode: "llm",
				Explanation: parsed.Explanation,
				SpeechText:  nonEmpty(parsed.SpeechText, parsed.Explanation),
			}, nil
		}
	case ActionCreateTodo:
		if !hasExplicitDispatchOverride(req) {
			todoTitle := strings.TrimSpace(nonEmpty(parsed.Title, parsed.Description))
			if todoTitle == "" {
				todoTitle = shortTitle(req.Command)
			}
			todoDesc := strings.TrimSpace(nonEmpty(parsed.Description, req.Command))
			msg := nonEmpty(parsed.Explanation, fmt.Sprintf("已记下个人待办「%s」", shortTitle(todoTitle)))
			return PlanResult{
				Action:      ActionCreateTodo,
				PlannerMode: "llm",
				Explanation: msg,
				SpeechText:  msg,
				TaskRequest: model.CreateTaskRequest{
					Title:       shortTitle(todoTitle),
					Description: todoDesc,
					Kind:        protocol.TaskKindManual,
					ProjectID:   req.ProjectID,
					ProjectName: req.ProjectName,
					ProjectPath: req.WorkingDir,
					WorkingDir:  req.WorkingDir,
					SourceLabel: "灵镜 · 主控",
				},
			}, nil
		}
	case ActionInspectAgyConv:
		convID := strings.TrimSpace(parsed.ConversationID)
		nodeID := strings.TrimSpace(parsed.NodeID)
		if convID == "" || nodeID == "" {
			rNode, rConv := resolveAgyConversationTarget(nodes, nodeID, convID, parsed.ProjectName, req.Command)
			if nodeID == "" {
				nodeID = rNode
			}
			if convID == "" {
				convID = rConv
			}
		}
		if convID != "" {
			return PlanResult{
				Action:        ActionInspectAgyConv,
				PlannerMode:   "llm",
				InspectNodeID: nodeID,
				InspectConvID: convID,
				Explanation:   nonEmpty(parsed.Explanation, "正在读取该 Antigravity 任务的最新进展"),
			}, nil
		}
		return PlanResult{
			Action:      ActionChatReply,
			PlannerMode: "llm",
			Explanation: "未找到匹配的本地 Antigravity 会话，请明确指定项目名称或会话标题后重试。",
			SpeechText:  "未找到匹配的本地 Antigravity 会话，请再说一下项目名或任务名。",
		}, nil
	case ActionSelectProject:
		if !hasExplicitDispatchOverride(req) {
			if parsed.ClearProject || (strings.TrimSpace(parsed.ProjectID) == "" && strings.TrimSpace(parsed.ProjectName) == "") {
				return PlanResult{
					Action:       ActionSelectProject,
					PlannerMode:  "llm",
					ClearProject: true,
					Explanation:  nonEmpty(parsed.Explanation, "已取消项目限定，接下来可以在任意项目执行任务。"),
					SpeechText:   nonEmpty(parsed.Explanation, "已取消项目限定。"),
				}, nil
			}
			if proj := findProjectInNodes(nodes, parsed.ProjectID, parsed.ProjectName); proj != nil {
				msg := fmt.Sprintf("已切换到 %s 项目，接下来你的任务都会在这里执行。", proj.Name)
				return PlanResult{
					Action:          ActionSelectProject,
					PlannerMode:     "llm",
					SelectedProject: proj,
					Explanation:     msg,
					SpeechText:      msg,
				}, nil
			}
			targetDesc := nonEmpty(strings.TrimSpace(parsed.ProjectName), strings.TrimSpace(parsed.ProjectID))
			msg := fmt.Sprintf("未在在线节点中找到名为「%s」的项目，未切换项目。", targetDesc)
			return PlanResult{
				Action:      ActionChatReply,
				PlannerMode: "llm",
				Explanation: msg,
				SpeechText:  msg,
			}, nil
		}
	}
	if len(parsed.SubTasks) == 0 {
		return PlanResult{}, fmt.Errorf("invalid llm plan json: empty subtasks for action %q", parsed.Action)
	}

	validIDs := map[string]bool{}
	for _, n := range nodes {
		validIDs[n.ID] = true
	}
	// Extract URLs from original command so LLM planner never silently drops reference links.
	var cmdURLs []string
	for _, tok := range strings.Fields(req.Command) {
		if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") {
			cmdURLs = append(cmdURLs, tok)
		}
	}

	prefTool := strings.ToLower(strings.TrimSpace(req.PreferredTool))
	prefExec := strings.ToLower(strings.TrimSpace(req.PreferredExecutor))

	var cleanSubs []model.CreateSubTaskInput
	for _, st := range parsed.SubTasks {
		if !validIDs[st.NodeID] {
			continue
		}
		// Strictly honor explicit user tool/executor choices so LLM never silently downgrades Antigravity/Codex/Claude to shell.
		if prefTool != "" && prefTool != protocol.ToolAuto {
			st.AgentTool = prefTool
			if prefTool == protocol.ToolShell && (prefExec == "" || prefExec == "auto") {
				st.ExecutorType = protocol.ExecutorShell
			} else if prefTool != protocol.ToolShell && st.ExecutorType == protocol.ExecutorShell {
				st.ExecutorType = protocol.ExecutorCLI
				st.Prompt = strings.TrimSpace(req.Command)
			}
		}
		if prefExec != "" && prefExec != "auto" {
			if st.ExecutorType == protocol.ExecutorShell && prefExec != protocol.ExecutorShell {
				st.Prompt = strings.TrimSpace(req.Command)
			}
			st.ExecutorType = prefExec
		}
		if st.TargetApp == "" && st.ExecutorType == protocol.ExecutorDesktop {
			st.TargetApp = DefaultAppForTool(st.AgentTool)
		}
		if st.ExecutorType != protocol.ExecutorShell && len(cmdURLs) > 0 {
			missingURL := false
			for _, u := range cmdURLs {
				if !strings.Contains(st.Prompt, u) {
					missingURL = true
					break
				}
			}
			if missingURL {
				st.Prompt = strings.TrimSpace(st.Prompt) + "\n\n【用户原始附带参考信息（请务必保留并参考）】\n" + strings.TrimSpace(req.Command)
			}
		}
		cleanSubs = append(cleanSubs, st)
	}
	if len(cleanSubs) == 0 {
		return PlanResult{}, fmt.Errorf("no valid node in llm plan")
	}

	kind := parsed.Kind
	if kind == "" {
		if len(cleanSubs) == 1 {
			kind = protocol.TaskKindSingleAgent
		} else {
			kind = protocol.TaskKindMultiSplit
		}
	}

	return PlanResult{
		PlannerMode: "llm",
		Explanation: parsed.Explanation,
		SpeechText:  parsed.Explanation,
		TaskRequest: model.CreateTaskRequest{
			Title:           nonEmpty(parsed.Title, shortTitle(req.Command)),
			Description:     req.Command,
			Kind:            kind,
			ExecutorType:    cleanSubs[0].ExecutorType,
			AgentTool:       cleanSubs[0].AgentTool,
			TargetApp:       cleanSubs[0].TargetApp,
			ProjectID:       cleanSubs[0].ProjectID,
			WorkingDir:      cleanSubs[0].WorkingDir,
			RequiresConfirm: req.RequiresConfirm,
			SourceLabel:     "灵镜 · 主控",
			SubTasks:        cleanSubs,
		},
	}, nil
}

func callChatCompletion(ctx context.Context, cfg model.BrainSettings, modelName, sysPrompt, userMsg string, temp float64, timeout time.Duration) (string, error) {
	payload := map[string]any{
		"model":       modelName,
		"temperature": temp,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": userMsg},
		},
	}
	rawBody, _ := json.Marshal(payload)

	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	httpCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(httpCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("llm status %d: %s", resp.StatusCode, string(respBytes))
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &completion); err != nil || len(completion.Choices) == 0 {
		return "", fmt.Errorf("empty llm response")
	}
	return completion.Choices[0].Message.Content, nil
}

// PolishASRTranscript uses the configured LLM (e.g. DeepSeek Flash) with live project/node hotwords
// to fix SenseVoiceSmall homophone & mixed Chinese/English technical term typos while preserving intent.
func PolishASRTranscript(ctx context.Context, rawText string, hotwords []string, cfg model.BrainSettings) string {
	clean := strings.TrimSpace(rawText)
	runes := []rune(clean)
	if len(runes) < 3 || len(runes) > 180 || !cfg.HasAPIKey || strings.TrimSpace(cfg.APIKey) == "" {
		return clean
	}
	hwList := []string{"主力Mac", "Antigravity", "Codex", "Claude", "Visor", "ADB", "DuerOS", "清空", "对话框", "输入框"}
	seen := map[string]bool{}
	for _, h := range hwList {
		seen[strings.ToLower(h)] = true
	}
	for _, h := range hotwords {
		h = strings.TrimSpace(h)
		if h != "" && !seen[strings.ToLower(h)] && len(hwList) < 28 {
			seen[strings.ToLower(h)] = true
			hwList = append(hwList, h)
		}
	}

	sysPrompt := "你是中文/中英混合语音识别(ASR)极速纠偏器。仅修正明显的同音错别字（如晴空/星空→清空、之里→这里）和专有名词拼写，保持原句意思、语气和长度，绝不回答问题、绝不扩写、绝不加引号或解释，只输出修正后的纯文本。常用专有名词：" + strings.Join(hwList, "、")

	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		modelName = "deepseek-flash"
	}
	payload := map[string]any{
		"model":            modelName,
		"temperature":      0.0,
		"reasoning_effort": "low",
		"max_tokens":       600,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": clean},
		},
	}
	rawBody, _ := json.Marshal(payload)
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	httpCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(httpCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return clean
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return clean
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return clean
	}
	respBytes, _ := io.ReadAll(resp.Body)
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &completion); err != nil || len(completion.Choices) == 0 {
		return clean
	}
	out := strings.TrimSpace(completion.Choices[0].Message.Content)
	out = strings.Trim(out, "「」\"'“”` ")
	if out == "" || strings.Contains(out, "\n") {
		return clean
	}
	// Guard against hallucination or unintended expansion
	outRunes := []rune(out)
	if float64(len(outRunes)) < float64(len(runes))*0.4 || float64(len(outRunes)) > float64(len(runes))*2.2+6 {
		return clean
	}
	return out
}

// SummarizeAgyDetailDeterministic builds a structured Chinese summary directly from local turns without an LLM call.
func SummarizeAgyDetailDeterministic(detail protocol.AgyConvDetailRespPayload) string {
	statusLabel := "空闲/已完成"
	if detail.Status == "running" {
		statusLabel = "执行中"
	}
	projLabel := nonEmpty(detail.Project, "本地工作区")
	head := fmt.Sprintf("「%s」（%s · %s · 共 %d 步）", nonEmpty(detail.Title, "Antigravity 会话"), projLabel, statusLabel, detail.StepCount)
	if len(detail.Turns) == 0 {
		return head + "\n• 暂无可展示的最近对话轮次"
	}
	start := 0
	if len(detail.Turns) > 3 {
		start = len(detail.Turns) - 3
	}
	var lines []string
	lines = append(lines, head)
	for _, t := range detail.Turns[start:] {
		who := "用户"
		if t.Role == "agent" {
			who = "Agent"
		}
		txt := truncateRunes(strings.ReplaceAll(strings.TrimSpace(t.Text), "\n", " "), 140)
		if txt != "" {
			lines = append(lines, fmt.Sprintf("• %s：%s", who, txt))
		}
	}
	return strings.Join(lines, "\n")
}

// OptimizePromptForDispatch rewrites a rough user instruction into a clear, actionable engineering prompt
// for explicit user review and confirmation before dispatching.
func OptimizePromptForDispatch(ctx context.Context, req model.OptimizePromptRequest, nodes []model.Node, cfg model.BrainSettings) (model.OptimizePromptResponse, error) {
	orig := strings.TrimSpace(req.Command)
	if orig == "" {
		return model.OptimizePromptResponse{}, fmt.Errorf("请先输入需要优化的任务内容")
	}
	if !cfg.HasAPIKey || strings.TrimSpace(cfg.APIKey) == "" || strings.TrimSpace(cfg.BaseURL) == "" {
		return model.OptimizePromptResponse{}, ErrLLMNotConfigured
	}

	projName := strings.TrimSpace(req.ProjectName)
	workDir := strings.TrimSpace(req.WorkingDir)
	if projName == "" && (req.ProjectID != "" || workDir == "") {
		if p := findProjectInNodes(nodes, req.ProjectID, req.ProjectName); p != nil {
			projName = p.Name
			if workDir == "" {
				workDir = p.Path
			}
		} else if p := MatchProjectInText(orig, nodes); p != nil {
			projName = p.Name
			if workDir == "" {
				workDir = p.Path
			}
		}
	}

	sysPrompt := `你是资深研发架构师与 AI Agent 提示词工程师。请把用户的原始口语/草稿指令改写为结构清晰、边界明确、可直接派发给编程 Agent（Antigravity / Codex / Claude）执行的高质量工程提示词。

严格要求：
1. 必须完整保留用户原文中的所有 URL 链接、文件路径、报错日志、接口名、版本号和核心诉求，严禁丢失或编造任何未提供的路径/依赖。
2. 补全清晰结构：目标与背景、关键执行步骤/检查范围、约束与完成验收标准（含自测/构建要求）；语言简练直接，不要套话废话。
3. 只输出严格 JSON（不要 markdown 代码块）：
{
  "optimized_prompt": "改写后可直接发给 Agent 执行的完整提示词（保留换行以便阅读）",
  "suggested_title": "不超过24字的任务短标题",
  "reason": "一句话说明优化了哪部分（<=30字）"
}`

	projLine := "未指定项目"
	if projName != "" || workDir != "" {
		projLine = fmt.Sprintf("%s (%s)", nonEmpty(projName, "目标项目"), workDir)
	}
	userMsg := fmt.Sprintf("目标项目：%s\n执行工具偏好：%s | 模式：%s\n用户原始指令：\n%s",
		projLine, nonEmpty(req.PreferredTool, "auto"), nonEmpty(req.PreferredExecutor, "auto"), orig)

	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		modelName = "deepseek-chat"
	}
	started := time.Now()
	raw, err := callChatCompletion(ctx, cfg, modelName, sysPrompt, userMsg, 0.25, 22*time.Second)
	latencyMS := time.Since(started).Milliseconds()
	if err != nil {
		return model.OptimizePromptResponse{}, fmt.Errorf("%w: %v", ErrLLMUpstream, err)
	}

	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var parsed struct {
		OptimizedPrompt string `json:"optimized_prompt"`
		SuggestedTitle  string `json:"suggested_title"`
		Reason          string `json:"reason"`
	}
	optPrompt := ""
	suggestedTitle := ""
	reason := ""
	if json.Unmarshal([]byte(cleaned), &parsed) == nil && strings.TrimSpace(parsed.OptimizedPrompt) != "" {
		optPrompt = strings.TrimSpace(parsed.OptimizedPrompt)
		suggestedTitle = strings.TrimSpace(parsed.SuggestedTitle)
		reason = strings.TrimSpace(parsed.Reason)
	} else if cleaned != "" && !strings.HasPrefix(cleaned, "{") {
		optPrompt = cleaned
	}
	if optPrompt == "" {
		return model.OptimizePromptResponse{}, fmt.Errorf("%w: 模型未返回有效的优化提示词", ErrLLMUpstream)
	}

	// Preserve any URLs present in original input so nothing is dropped.
	var missingURLs []string
	for _, tok := range strings.Fields(orig) {
		if (strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://")) && !strings.Contains(optPrompt, tok) {
			missingURLs = append(missingURLs, tok)
		}
	}
	if len(missingURLs) > 0 {
		optPrompt += "\n\n参考链接：\n" + strings.Join(missingURLs, "\n")
	}

	return model.OptimizePromptResponse{
		OriginalPrompt:  orig,
		OptimizedPrompt: optPrompt,
		SuggestedTitle:  suggestedTitle,
		Reason:          nonEmpty(reason, "已补全执行步骤与验收标准"),
		Model:           modelName,
		LatencyMS:       latencyMS,
	}, nil
}

func resolveAgyConversationTarget(nodes []model.Node, nodeID, convID, projName, cmd string) (string, string) {
	cid := strings.TrimSpace(convID)
	nid := strings.TrimSpace(nodeID)
	if cid != "" {
		for _, n := range nodes {
			if nid != "" && n.ID != nid {
				continue
			}
			for _, ag := range n.LocalAgents {
				if ag.ID == cid {
					return n.ID, ag.ID
				}
			}
		}
		return nid, cid
	}
	// Try matching by project name or text tokens across local agents
	q := strings.ToLower(strings.TrimSpace(nonEmpty(projName, cmd)))
	if q == "" {
		return nid, ""
	}
	for _, n := range nodes {
		if nid != "" && n.ID != nid {
			continue
		}
		for _, ag := range n.LocalAgents {
			pn := strings.ToLower(strings.TrimSpace(ag.Project))
			tl := strings.ToLower(strings.TrimSpace(ag.Title))
			if (pn != "" && strings.Contains(q, pn)) || (tl != "" && strings.Contains(q, tl)) {
				return n.ID, ag.ID
			}
		}
	}
	return nid, ""
}

// SummarizeAgyDetailForVoice turns raw Antigravity conversation turns into a crisp, executive spoken update.
func SummarizeAgyDetailForVoice(ctx context.Context, question string, detail protocol.AgyConvDetailRespPayload, cfg model.BrainSettings) string {
	var turnsText []string
	for _, t := range detail.Turns {
		role := "用户"
		if t.Role == "agent" {
			role = "Antigravity"
		}
		turnsText = append(turnsText, role+"："+t.Text)
	}
	fallback := fmt.Sprintf("「%s」属于 %s 项目，目前状态是 %s，共 %d 步。", detail.Title, nonEmpty(detail.Project, "本地"), detail.Status, detail.StepCount)
	if len(detail.Turns) > 0 {
		fallback += "最新动态：" + detail.Turns[len(detail.Turns)-1].Text
	}
	if !cfg.HasAPIKey || cfg.APIKey == "" {
		return fallback
	}

	sys := `你是用户的语音办公副驾。根据下面 Antigravity 任务的真实最近对话记录，用自然口语（2~4句话）精准回答用户刚才的问题：讲清楚当前做到了哪一步、核心结论或产出是什么、有没有卡点或待办。不要用 Markdown 符号，不要念文件路径或 UUID。`
	user := fmt.Sprintf("用户问题：%s\n任务标题：%s\n所属项目：%s\n状态：%s（共 %d 步）\n最近对话记录：\n%s",
		question, detail.Title, detail.Project, detail.Status, detail.StepCount, strings.Join(turnsText, "\n---\n"))

	modelName := strings.TrimSpace(cfg.Model)
	if strings.HasSuffix(strings.ToLower(modelName), "-lite") && strings.TrimSpace(cfg.VisionModel) != "" {
		modelName = strings.TrimSpace(cfg.VisionModel)
	}
	out, err := callChatCompletion(ctx, cfg, modelName, sys, user, 0.2, 20*time.Second)
	if err != nil && modelName != strings.TrimSpace(cfg.Model) && strings.TrimSpace(cfg.Model) != "" {
		out, err = callChatCompletion(ctx, cfg, strings.TrimSpace(cfg.Model), sys, user, 0.2, 20*time.Second)
	}
	if err != nil || strings.TrimSpace(out) == "" {
		return fallback
	}
	return strings.TrimSpace(out)
}

// GenerateAgySessionSummary produces a structured executive summary of an entire Antigravity conversation
// (goal, current progress, completed milestones, blockers, and concrete next-step decisions).
func GenerateAgySessionSummary(ctx context.Context, detail protocol.AgyConvDetailRespPayload, cfg model.BrainSettings) protocol.AgyConvSummary {
	now := time.Now().Unix()
	fallback := protocol.AgyConvSummary{
		Goal:          nonEmpty(detail.Title, "当前 Antigravity 会话"),
		CurrentStatus: fmt.Sprintf("所属项目 %s，状态 %s（共 %d 步）", nonEmpty(detail.Project, "本地"), detail.Status, detail.StepCount),
		GeneratedAt:   now,
		BasedOnSteps:  detail.StepCount,
	}
	if len(detail.Turns) > 0 {
		last := detail.Turns[len(detail.Turns)-1]
		fallback.CurrentStatus = truncateRunes(last.Text, 160)
	}
	if !cfg.HasAPIKey || cfg.APIKey == "" {
		return fallback
	}

	// Build full-session context: earlier checkpoint summary + recent 26 real turns
	var ctxParts []string
	if strings.TrimSpace(detail.CheckpointText) != "" {
		ctxParts = append(ctxParts, "【早期阶段上下文摘要（Checkpoint）】\n"+truncateRunes(detail.CheckpointText, 1800))
	}
	startIdx := 0
	if len(detail.Turns) > 26 {
		startIdx = len(detail.Turns) - 26
	}
	var turnLines []string
	for _, t := range detail.Turns[startIdx:] {
		role := "用户"
		if t.Role == "agent" {
			role = "Antigravity"
		}
		meta := ""
		if len(t.Tools) > 0 {
			meta = " [" + strings.Join(t.Tools, " / ") + "]"
		}
		turnLines = append(turnLines, fmt.Sprintf("#%d %s%s: %s", t.StepIndex, role, meta, truncateRunes(t.Text, 500)))
	}
	if len(turnLines) > 0 {
		ctxParts = append(ctxParts, "【最近真实对话轮次（按时间正序，最后一条为最新进展）】\n"+strings.Join(turnLines, "\n---\n"))
	}

	sys := `你是一位极其敏锐的研发技术主管与项目助理。请阅读下面 Antigravity 会话的完整上下文（早期摘要 + 最近对话轮次），帮正在手机上快速审阅的用户提炼一份结构化的「会话进度与决策简报」。

严格只输出 JSON（不要 markdown 代码块，不要多余解释）：
{
  "goal": "一句话说明整个会话的核心目标与背景（25~60字）",
  "current_status": "清晰说明现在做到哪一步了、刚完成什么、目前处于什么状态（40~110字）",
  "completed": [
    "已完成的关键里程碑/产出1（简练具体，带关键文件名/结果/数字）",
    "已完成的关键里程碑/产出2"
  ],
  "blockers": [
    "当前卡点、待硬件/人工配合项或风险（没有则为空数组 []）"
  ],
  "next_decisions": [
    "具体可执行的下一步决策或待用户确认的行动项1（写得像可以直接点选发给 AI 执行的短句）",
    "备选或后续决策项2"
  ]
}
要求：
- 忠实于真实对话，严禁编造！特别关注最后几轮（最新进展与当前等待用户配合的事项）。
- completed 最多 4 条，blockers 最多 3 条，next_decisions 给 1~3 条最有价值的决策建议。
- 全部使用简洁自然的中文，避免冗余废话和 Markdown 符号（**、#、` + "`" + `）。`

	user := fmt.Sprintf("会话标题：%s\n所属项目：%s (%s)\n当前状态：%s（总计 %d 步，总轮次 %d）\n\n%s",
		detail.Title, detail.Project, detail.ProjectPath, detail.Status, detail.StepCount, detail.TotalTurns, strings.Join(ctxParts, "\n\n"))

	modelName := strings.TrimSpace(cfg.Model)
	if strings.HasSuffix(strings.ToLower(modelName), "-lite") && strings.TrimSpace(cfg.VisionModel) != "" {
		modelName = strings.TrimSpace(cfg.VisionModel)
	}
	raw, err := callChatCompletion(ctx, cfg, modelName, sys, user, 0.15, 28*time.Second)
	if err != nil && modelName != strings.TrimSpace(cfg.Model) && strings.TrimSpace(cfg.Model) != "" {
		raw, err = callChatCompletion(ctx, cfg, strings.TrimSpace(cfg.Model), sys, user, 0.15, 25*time.Second)
	}
	if err != nil || strings.TrimSpace(raw) == "" {
		return fallback
	}
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var parsed protocol.AgyConvSummary
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return fallback
	}
	if strings.TrimSpace(parsed.Goal) == "" {
		parsed.Goal = fallback.Goal
	}
	if strings.TrimSpace(parsed.CurrentStatus) == "" {
		parsed.CurrentStatus = fallback.CurrentStatus
	}
	parsed.GeneratedAt = now
	parsed.BasedOnSteps = detail.StepCount
	return parsed
}

func truncateRunes(s string, max int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= max {
		return string(rs)
	}
	return string(rs[:max]) + "…"
}

// ReviseShellCommand asks the Brain LLM to revise an existing shell command with user feedback
// (from reject comment or thread follow-up) so re-dispatched shell tasks stay valid zsh syntax.
func ReviseShellCommand(ctx context.Context, origCmd, prevSummary, feedback, workDir string, cfg model.BrainSettings) (string, error) {
	if !cfg.HasAPIKey || cfg.APIKey == "" {
		return "", fmt.Errorf("no brain api key")
	}
	sys := `你是 macOS zsh 命令助手。根据原命令、上次执行结果和用户最新修改/补充要求，输出一条可直接执行的合法 zsh 命令。
严格要求：
- 只输出纯命令行文本，不要 Markdown 代码块，不要任何中文解释。
- 禁止破坏性修改，除非用户明确要求。`
	user := fmt.Sprintf("工作目录：%s\n原命令：%s\n上次执行结果：%s\n用户最新要求：%s",
		workDir, origCmd, prevSummary, feedback)
	modelName := strings.TrimSpace(cfg.Model)
	out, err := callChatCompletion(ctx, cfg, modelName, sys, user, 0.1, 15*time.Second)
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	out = strings.TrimPrefix(out, "```bash")
	out = strings.TrimPrefix(out, "```zsh")
	out = strings.TrimPrefix(out, "```sh")
	out = strings.TrimPrefix(out, "```")
	out = strings.TrimSuffix(out, "```")
	out = strings.TrimSpace(out)
	if out == "" {
		return "", fmt.Errorf("empty revised shell command")
	}
	return out, nil
}

func findProjectInNodes(nodes []model.Node, id, name string) *protocol.LocalProject {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		return strings.NewReplacer("-", "", "_", "", " ", "", "+", "").Replace(s)
	}
	targetID := strings.TrimSpace(id)
	targetName := norm(name)
	for _, n := range nodes {
		for _, p := range n.Projects {
			if targetID != "" && p.ID == targetID {
				cp := p
				return &cp
			}
		}
	}
	if targetName != "" {
		for _, n := range nodes {
			for _, p := range n.Projects {
				pn := norm(p.Name)
				if pn == targetName || (len(targetName) >= 3 && (strings.Contains(pn, targetName) || strings.Contains(targetName, pn))) {
					cp := p
					return &cp
				}
			}
		}
	}
	return nil
}

func applyAttachmentsContext(tr *model.CreateTaskRequest, req model.ControllerCommandRequest) {
	if tr == nil || len(req.Attachments) == 0 {
		return
	}
	if len(tr.Attachments) == 0 {
		tr.Attachments = append([]model.Attachment(nil), req.Attachments...)
	}
	for i := range tr.SubTasks {
		if len(tr.SubTasks[i].Attachments) == 0 {
			tr.SubTasks[i].Attachments = append([]model.Attachment(nil), req.Attachments...)
		}
		if tr.SubTasks[i].ExecutorType == protocol.ExecutorShell {
			tr.SubTasks[i].ExecutorType = protocol.ExecutorCLI
			if tr.SubTasks[i].AgentTool == "" || tr.SubTasks[i].AgentTool == protocol.ToolShell || tr.SubTasks[i].AgentTool == protocol.ToolAuto {
				tr.SubTasks[i].AgentTool = protocol.ToolAntigravity
			}
		}
	}
}

func wantsExplicitCLI(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	return containsAny(lower, "命令行", "cli", "终端", "后台静默", "静默执行", "headless", "agy -p")
}

// DefaultAntigravityExecutor prefers the official CLI (ACP first).
// App-only Macs can still use the GUI when the project is registered.
func DefaultAntigravityExecutor(node model.Node, id, workDir string) string {
	if hasCap(node, "antigravity-cli") {
		return protocol.ExecutorCLI
	}
	if hasCap(node, "antigravity-app") && AllowsAntigravityDesktopDefault(node, id, workDir) {
		return protocol.ExecutorDesktop
	}
	return ""
}

func wantsAntigravityDesktop(text string) bool {
	// The task may concern a desktop bug without requesting GUI execution.
	lower := strings.Join(strings.Fields(strings.ToLower(text)), "")
	if wantsExplicitCLI(lower) {
		return false
	}
	return containsAny(lower, "用桌面端", "通过桌面", "在桌面端", "发到桌面", "发送到桌面", "桌面侧栏", "桌面会话") ||
		(containsAny(lower, "antigravity", "antivirus", "反重力", "安提", "agy") &&
			containsAny(lower, "客户端", "桌面", "侧栏", "desktop", "antigravity.app", "antigravityapp"))
}

func applyAntigravityDefaults(tr *model.CreateTaskRequest, req model.ControllerCommandRequest, nodes []model.Node) {
	if tr == nil || len(tr.SubTasks) == 0 {
		return
	}
	prefExec := strings.ToLower(strings.TrimSpace(req.PreferredExecutor))
	if prefExec != "" && prefExec != "auto" {
		return
	}
	preferCLI := len(tr.SubTasks) == 1 && wantsExplicitCLI(req.Command)
	nodesByID := make(map[string]model.Node, len(nodes))
	for _, node := range nodes {
		nodesByID[node.ID] = node
	}
	changed := false
	for i := range tr.SubTasks {
		st := &tr.SubTasks[i]
		if st.ExecutorType != protocol.ExecutorCLI && st.ExecutorType != protocol.ExecutorDesktop {
			continue
		}
		tool := strings.ToLower(strings.TrimSpace(st.AgentTool))
		if tool != "" && tool != protocol.ToolAuto && tool != protocol.ToolAntigravity && tool != "agy" {
			continue
		}
		if st.TargetApp != "" && !strings.EqualFold(st.TargetApp, "Antigravity") {
			continue
		}
		node := nodesByID[st.NodeID]
		id, dir := nonEmpty(st.ProjectID, tr.ProjectID), nonEmpty(st.WorkingDir, tr.WorkingDir)
		route := DefaultAntigravityExecutor(node, id, dir)
		if !preferCLI && (wantsAntigravityDesktop(st.Prompt) || (len(tr.SubTasks) == 1 && wantsAntigravityDesktop(req.Command))) {
			if hasCap(node, "antigravity-app") && AllowsAntigravityDesktopDefault(node, id, dir) {
				route = protocol.ExecutorDesktop
			}
		} else if route == protocol.ExecutorDesktop && (preferCLI || wantsExplicitCLI(st.Prompt)) {
			route = ""
		}
		switch route {
		case protocol.ExecutorCLI:
			st.ExecutorType, st.AgentTool, st.TargetApp = protocol.ExecutorCLI, protocol.ToolAntigravity, ""
		case protocol.ExecutorDesktop:
			st.ExecutorType, st.AgentTool, st.TargetApp = protocol.ExecutorDesktop, protocol.ToolAntigravity, "Antigravity"
		default:
			if st.ExecutorType == protocol.ExecutorDesktop {
				st.ExecutorType, st.TargetApp = protocol.ExecutorCLI, ""
			}
			if (tool == protocol.ToolAntigravity || tool == "agy") && (strings.TrimSpace(req.PreferredTool) == "" || strings.EqualFold(req.PreferredTool, protocol.ToolAuto)) {
				st.AgentTool, st.TargetApp = protocol.ToolAuto, ""
			}
		}
		changed = true
	}
	if changed {
		tr.ExecutorType = tr.SubTasks[0].ExecutorType
		tr.AgentTool = tr.SubTasks[0].AgentTool
		tr.TargetApp = tr.SubTasks[0].TargetApp
	}
}

// MatchProjectInText scans known projects across nodes and returns the best project mentioned in text.
// Uses longest match first and enforces word-boundary safety for short pure-ASCII names (e.g. "app", "api").
func MatchProjectInText(text string, nodes []model.Node) *protocol.LocalProject {
	rawLower := strings.ToLower(strings.TrimSpace(text))
	if rawLower == "" {
		return nil
	}
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		return strings.NewReplacer("-", "", "_", "", " ", "", "+", "").Replace(s)
	}
	haystack := norm(text)
	if haystack == "" {
		return nil
	}
	isASCIIWordChar := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
	}
	isPureASCII := func(s string) bool {
		for i := 0; i < len(s); i++ {
			if s[i] >= 128 {
				return false
			}
		}
		return true
	}
	containsWholeASCIIWord := func(hay, needle string) bool {
		idx := 0
		for {
			pos := strings.Index(hay[idx:], needle)
			if pos < 0 {
				return false
			}
			start := idx + pos
			end := start + len(needle)
			leftOK := start == 0 || !isASCIIWordChar(hay[start-1])
			rightOK := end == len(hay) || !isASCIIWordChar(hay[end])
			if leftOK && rightOK {
				return true
			}
			idx = start + 1
		}
	}

	var best *protocol.LocalProject
	bestLen := 0
	for _, n := range nodes {
		for _, p := range n.Projects {
			name := strings.TrimSpace(p.Name)
			key := norm(name)
			if len([]rune(key)) < 3 {
				continue
			}
			matched := false
			if isPureASCII(name) && len(key) <= 5 {
				matched = containsWholeASCIIWord(rawLower, strings.ToLower(name))
			} else {
				matched = strings.Contains(haystack, key)
			}
			if matched && len(key) > bestLen {
				bestLen = len(key)
				cp := p
				best = &cp
			}
		}
	}
	return best
}

// PickDefaultNode selects the best target node for automatic task dispatch
// (preferring idle online nodes with matching capabilities, then any online node, then first registered node).
func PickDefaultNode(nodes []model.Node, tool, execType string) (model.Node, bool) {
	if len(nodes) == 0 {
		return model.Node{}, false
	}
	return pickBestNode(nodes, tool, execType), true
}

func buildDispatchExplanation(tr model.CreateTaskRequest, nodes []model.Node) string {
	nodeNameByID := make(map[string]string, len(nodes))
	for _, n := range nodes {
		nodeNameByID[n.ID] = n.Name
	}
	if tr.Kind == protocol.TaskKindMultiSplit && len(tr.SubTasks) > 1 {
		return fmt.Sprintf("已拆分为 %d 个子任务准备执行", len(tr.SubTasks))
	}
	seen := map[string]bool{}
	var targetNames []string
	for _, st := range tr.SubTasks {
		nm := nodeNameByID[st.NodeID]
		if nm == "" {
			nm = st.NodeID
		}
		if !seen[nm] {
			seen[nm] = true
			targetNames = append(targetNames, nm)
		}
	}
	targetLabel := strings.Join(targetNames, " / ")
	if targetLabel == "" {
		targetLabel = "电脑"
	}
	tool := tr.AgentTool
	execType := tr.ExecutorType
	if len(tr.SubTasks) > 0 {
		if tr.SubTasks[0].AgentTool != "" {
			tool = tr.SubTasks[0].AgentTool
		}
		if tr.SubTasks[0].ExecutorType != "" {
			execType = tr.SubTasks[0].ExecutorType
		}
	}
	modeDesc := toolDisplayName(tool)
	if execType == protocol.ExecutorComputerUse {
		modeDesc = "看屏视觉"
	} else if execType == protocol.ExecutorShell {
		modeDesc = "终端命令"
	} else if execType == protocol.ExecutorDesktop {
		modeDesc = fmt.Sprintf("%s 桌面端", nonEmpty(tr.TargetApp, toolDisplayName(tool)))
	} else if tool != "" && tool != protocol.ToolAuto {
		modeDesc = fmt.Sprintf("%s（%s）", toolDisplayName(tool), execDisplayName(execType))
	}
	projName := protocol.ProjectNameFromPath(tr.WorkingDir)
	if projName == "" && len(tr.SubTasks) > 0 {
		projName = protocol.ProjectNameFromPath(tr.SubTasks[0].WorkingDir)
	}
	projNote := ""
	if projName != "" {
		projNote = fmt.Sprintf(" · 项目 %s", projName)
	}
	if tr.RequiresConfirm {
		return fmt.Sprintf("已准备好任务：由 %s 通过 %s%s 执行，待你确认派发", targetLabel, modeDesc, projNote)
	}
	return fmt.Sprintf("已交给 %s · %s%s 执行", targetLabel, modeDesc, projNote)
}

// ProjectTarget pairs a node with the project identity it reported.
type ProjectTarget struct {
	NodeID  string
	Project protocol.LocalProject
}

func hasProjectContext(id, name, workDir string) bool {
	return strings.TrimSpace(id) != "" || strings.TrimSpace(name) != "" || strings.TrimSpace(workDir) != ""
}

// ResolveProjectTargets resolves explicit project context before selecting a dispatch node.
// A stronger match elsewhere prevents a same-name checkout from claiming the request.
func ResolveProjectTargets(nodes []model.Node, targetIDs []string, id, name, workDir, tool, executor string) ([]ProjectTarget, error) {
	if !hasProjectContext(id, name, workDir) {
		return nil, nil
	}
	type match struct {
		node    model.Node
		project protocol.LocalProject
		rank    int
	}
	matches := make([]match, 0, len(nodes))
	bestRank := 0
	primaryID := ""
	for _, node := range nodes {
		project, rank := matchNodeProject(node, id, name, workDir)
		if rank == 0 {
			continue
		}
		matches = append(matches, match{node: node, project: project, rank: rank})
		if rank > bestRank {
			bestRank, primaryID = rank, project.ID
		}
	}
	var owners []model.Node
	projects := make(map[string]protocol.LocalProject, len(matches))
	for _, m := range matches {
		// A real ID can identify the same project at a different local path.
		sameProjectID := len(targetIDs) > 0 && m.rank == 2 && m.project.ID == primaryID && !strings.HasPrefix(primaryID, "sandbox:")
		if m.rank == bestRank || sameProjectID {
			owners = append(owners, m.node)
			projects[m.node.ID] = m.project
		}
	}
	if len(owners) == 0 {
		// Unregistered paths and legacy project IDs are validated by the Daemon.
		if strings.TrimSpace(name) != "" && strings.TrimSpace(id) == "" && strings.TrimSpace(workDir) == "" {
			return nil, fmt.Errorf("未在已注册节点找到项目「%s」，请选择项目或填写工作目录", name)
		}
		return nil, nil
	}

	allowed := make(map[string]bool, len(targetIDs))
	for _, nid := range targetIDs {
		allowed[nid] = true
	}
	var online []model.Node
	var ownerNames, selectedNames []string
	for _, node := range owners {
		label := nonEmpty(node.Name, node.ID)
		ownerNames = append(ownerNames, label)
		if len(allowed) != 0 && !allowed[node.ID] {
			continue
		}
		selectedNames = append(selectedNames, label)
		if node.Status != protocol.NodeStatusOffline {
			online = append(online, node)
		}
	}
	if len(selectedNames) == 0 {
		return nil, fmt.Errorf("目标节点未找到该项目，项目实际位于 %s，请选择该项目所属节点", strings.Join(ownerNames, "、"))
	}
	if len(online) == 0 {
		return nil, fmt.Errorf("项目所在的目标节点 %s 已离线，请上线后重试", strings.Join(selectedNames, "、"))
	}

	best := pickBestNode(online, tool, executor)
	targets := []ProjectTarget{{NodeID: best.ID, Project: projects[best.ID]}}
	if len(allowed) != 0 {
		for _, node := range online {
			if node.ID != best.ID {
				targets = append(targets, ProjectTarget{NodeID: node.ID, Project: projects[node.ID]})
			}
		}
	}
	return targets, nil
}

func matchNodeProject(node model.Node, id, name, workDir string) (protocol.LocalProject, int) {
	id, name, workDir = strings.TrimSpace(id), strings.TrimSpace(name), strings.TrimSpace(workDir)
	var best protocol.LocalProject
	bestRank := 0
	for _, project := range node.Projects {
		rank := 0
		switch {
		case projectHasPath(project, workDir):
			rank = 3
		case id != "" && !strings.EqualFold(id, "default-cli-project") && project.ID == id:
			rank = 2
		case name != "" && strings.EqualFold(strings.TrimSpace(project.Name), name):
			rank = 1
		}
		if rank > bestRank {
			best, bestRank = project, rank
		}
	}
	return best, bestRank
}

func projectHasPath(project protocol.LocalProject, workDir string) bool {
	if workDir == "" {
		return false
	}
	dir := filepath.Clean(workDir)
	if path := strings.TrimSpace(project.Path); path != "" && filepath.Clean(path) == dir {
		return true
	}
	for _, path := range project.Paths {
		if path = strings.TrimSpace(path); path != "" && filepath.Clean(path) == dir {
			return true
		}
	}
	return false
}

// AllowsAntigravityDesktopDefault checks whether the default can use a registered Desktop project.
func AllowsAntigravityDesktopDefault(node model.Node, id, workDir string) bool {
	id, workDir = strings.TrimSpace(id), strings.TrimSpace(workDir)
	if strings.EqualFold(id, "default-cli-project") {
		id = ""
	}
	if id == "" && workDir == "" {
		return true
	}
	project, rank := matchNodeProject(node, id, "", workDir)
	return rank != 0 && project.Source == "antigravity" && project.ID != "" &&
		!strings.HasPrefix(project.ID, "sandbox:") &&
		(id == "" || id == project.ID) && (workDir == "" || projectHasPath(project, workDir))
}

func applyProjectContext(tr *model.CreateTaskRequest, req model.ControllerCommandRequest, nodes []model.Node, targets []ProjectTarget) {
	explicit := hasProjectContext(req.ProjectID, req.ProjectName, req.WorkingDir)
	byNode := make(map[string]protocol.LocalProject, len(targets))
	for _, target := range targets {
		byNode[target.NodeID] = target.Project
	}
	nodesByID := make(map[string]model.Node, len(nodes))
	for _, node := range nodes {
		nodesByID[node.ID] = node
	}
	if explicit {
		for i := range tr.SubTasks {
			st := &tr.SubTasks[i]
			st.ProjectID, st.WorkingDir = req.ProjectID, req.WorkingDir
			// The Controller request has no conversation ID. The model cannot pin a session.
			st.ConversationID, st.SessionReuse = "", nil
			if len(targets) != 0 {
				project, ok := byNode[st.NodeID]
				if !ok {
					st.NodeID, project = targets[0].NodeID, targets[0].Project
				}
				st.ProjectID, st.WorkingDir = project.ID, project.Path
			} else if len(req.TargetNodeIDs) != 0 && !slices.Contains(req.TargetNodeIDs, st.NodeID) {
				st.NodeID = req.TargetNodeIDs[0]
			}
		}
		tr.ProjectID, tr.WorkingDir = req.ProjectID, req.WorkingDir
		if len(tr.SubTasks) > 0 {
			tr.ProjectID, tr.WorkingDir = tr.SubTasks[0].ProjectID, tr.SubTasks[0].WorkingDir
		}
		if len(targets) > 1 {
			// A project without a local ID or primary path must not inherit another node's values.
			tr.ProjectID, tr.WorkingDir = "", ""
		}
		return
	}

	for i := range tr.SubTasks {
		st := &tr.SubTasks[i]
		local := []model.Node{nodesByID[st.NodeID]}
		if st.WorkingDir != "" || tr.WorkingDir != "" {
			continue
		}
		if id := nonEmpty(st.ProjectID, tr.ProjectID); id != "" {
			if p := findProjectInNodes(local, id, ""); p != nil {
				st.WorkingDir = p.Path
			}
		} else if p := MatchProjectInText(req.Command, local); p != nil {
			st.ProjectID, st.WorkingDir = p.ID, p.Path
		}
	}
	if len(tr.SubTasks) == 1 && tr.ProjectID == "" && tr.WorkingDir == "" {
		tr.ProjectID, tr.WorkingDir = tr.SubTasks[0].ProjectID, tr.SubTasks[0].WorkingDir
	}
}

// planLocally provides zero-API-key deterministic planning for Antigravity / Codex / Claude Code / Shell / Desktop.
func planLocally(req model.ControllerCommandRequest, nodes []model.Node) PlanResult {
	cmd := strings.TrimSpace(req.Command)
	defaultTool := detectTool(cmd, req.PreferredTool)
	defaultExec := detectExecutor(cmd, req.PreferredExecutor, defaultTool)

	// 1. Check if user explicitly pre-selected node IDs in the UI
	if len(req.TargetNodeIDs) > 0 {
		subs := make([]model.CreateSubTaskInput, 0, len(req.TargetNodeIDs))
		for _, nid := range req.TargetNodeIDs {
			subs = append(subs, model.CreateSubTaskInput{
				NodeID:       nid,
				Title:        shortTitle(cmd),
				Prompt:       cmd,
				ExecutorType: defaultExec,
				AgentTool:    defaultTool,
				TargetApp:    DefaultAppForTool(defaultTool),
			})
		}
		kind := protocol.TaskKindSingleAgent
		if len(subs) > 1 {
			kind = protocol.TaskKindMultiFanout
		}
		return PlanResult{
			PlannerMode: "local_smart",
			Explanation: fmt.Sprintf("主控已规划：使用 %s（%s 模式）派发给 %d 台指定节点", toolDisplayName(defaultTool), execDisplayName(defaultExec), len(subs)),
			TaskRequest: model.CreateTaskRequest{
				Title:           shortTitle(cmd),
				Description:     cmd,
				Kind:            kind,
				ExecutorType:    defaultExec,
				AgentTool:       defaultTool,
				TargetApp:       DefaultAppForTool(defaultTool),
				RequiresConfirm: req.RequiresConfirm,
				SourceLabel:     "灵镜 · 主控",
				SubTasks:        subs,
			},
		}
	}

	// 2. Check for multi-clause split commands (e.g., "让小A 用Antigravity..., 让小B 用Codex...")
	clauses := splitClauses(cmd)
	var splitSubs []model.CreateSubTaskInput
	seenNode := map[string]bool{}
	if len(clauses) > 1 {
		for _, cl := range clauses {
			matched := matchMentionedNodes(cl, nodes)
			if len(matched) == 1 && !seenNode[matched[0].ID] {
				seenNode[matched[0].ID] = true
				t := detectTool(cl, req.PreferredTool)
				e := detectExecutor(cl, req.PreferredExecutor, t)
				splitSubs = append(splitSubs, model.CreateSubTaskInput{
					NodeID:       matched[0].ID,
					Title:        shortTitle(cl),
					Prompt:       cl,
					ExecutorType: e,
					AgentTool:    t,
					TargetApp:    DefaultAppForTool(t),
				})
			}
		}
	}
	if len(splitSubs) >= 2 {
		return PlanResult{
			PlannerMode: "local_smart",
			Explanation: fmt.Sprintf("主控已拆分为 %d 个节点子任务（多机拆分）", len(splitSubs)),
			TaskRequest: model.CreateTaskRequest{
				Title:           shortTitle(cmd),
				Description:     cmd,
				Kind:            protocol.TaskKindMultiSplit,
				ExecutorType:    splitSubs[0].ExecutorType,
				AgentTool:       splitSubs[0].AgentTool,
				TargetApp:       splitSubs[0].TargetApp,
				RequiresConfirm: req.RequiresConfirm,
				SourceLabel:     "灵镜 · 主控",
				SubTasks:        splitSubs,
			},
		}
	}

	// 3. Match mentioned nodes or broadcast keywords ("所有" / "全部" / "三端")
	targets := matchMentionedNodes(cmd, nodes)
	if len(targets) == 0 {
		lower := strings.ToLower(cmd)
		if strings.Contains(lower, "三端") {
			for _, n := range nodes {
				for _, c := range n.Capabilities {
					if c == "三端测试" {
						targets = append(targets, n)
						break
					}
				}
			}
		}
		if len(targets) == 0 && (strings.Contains(lower, "全部") || strings.Contains(lower, "所有") || strings.Contains(lower, "一起") || strings.Contains(lower, "每台")) {
			for _, n := range nodes {
				if n.Status != protocol.NodeStatusOffline {
					targets = append(targets, n)
				}
			}
			if len(targets) == 0 {
				targets = nodes
			}
		}
	}
	if len(targets) == 0 {
		// Pick best online node matching the tool capability, or first online node, or first node
		targets = []model.Node{pickBestNode(nodes, defaultTool, defaultExec)}
	}

	subs := make([]model.CreateSubTaskInput, 0, len(targets))
	targetNames := make([]string, 0, len(targets))
	for _, n := range targets {
		targetNames = append(targetNames, n.Name)
		subs = append(subs, model.CreateSubTaskInput{
			NodeID:       n.ID,
			Title:        shortTitle(cmd),
			Prompt:       cmd,
			ExecutorType: defaultExec,
			AgentTool:    defaultTool,
			TargetApp:    DefaultAppForTool(defaultTool),
		})
	}

	kind := protocol.TaskKindSingleAgent
	if len(subs) > 1 {
		kind = protocol.TaskKindMultiFanout
	}

	return PlanResult{
		PlannerMode: "local_smart",
		Explanation: fmt.Sprintf("主控已规划 → [%s] 使用 %s（%s 模式）执行", strings.Join(targetNames, " / "), toolDisplayName(defaultTool), execDisplayName(defaultExec)),
		TaskRequest: model.CreateTaskRequest{
			Title:           shortTitle(cmd),
			Description:     cmd,
			Kind:            kind,
			ExecutorType:    defaultExec,
			AgentTool:       defaultTool,
			TargetApp:       DefaultAppForTool(defaultTool),
			RequiresConfirm: req.RequiresConfirm,
			SourceLabel:     "灵镜 · 主控",
			SubTasks:        subs,
		},
	}
}

func detectTool(text, preferred string) string {
	pref := strings.ToLower(strings.TrimSpace(preferred))
	if pref != "" && pref != protocol.ToolAuto {
		if pref == "gemini-codex" || pref == "gemini->codex" || pref == "gc" {
			return protocol.ToolGeminiCodex
		}
		return pref
	}
	lower := strings.ToLower(text)
	if hasOMPCue(lower) {
		return protocol.ToolOMP
	}
	// Explicit Gemini-delegates-to-Codex collaboration patterns
	hasGemini := strings.Contains(lower, "gemini") || strings.Contains(lower, "antigravity") || strings.Contains(lower, "反重力")
	hasCodex := strings.Contains(lower, "codex") || strings.Contains(lower, "codedesk") || strings.Contains(lower, "code desk")
	hasDelegateCue := strings.Contains(lower, "委托") || strings.Contains(lower, "派给") || strings.Contains(lower, "交给") ||
		strings.Contains(lower, "调度") || strings.Contains(lower, "让codex") || strings.Contains(lower, "让 codex") ||
		strings.Contains(lower, "->") || strings.Contains(lower, "→") || strings.Contains(lower, "协同") || strings.Contains(lower, "配合")
	if strings.HasPrefix(lower, "/gc ") || strings.HasPrefix(lower, "/gemini-codex") || strings.Contains(lower, "gemini_codex") ||
		(hasGemini && hasCodex && hasDelegateCue) {
		return protocol.ToolGeminiCodex
	}
	switch {
	case strings.Contains(lower, "antigravity") || strings.Contains(lower, "agy") || strings.Contains(lower, "antivirus") || strings.Contains(lower, "反重力"):
		return protocol.ToolAntigravity
	case hasCodex:
		return protocol.ToolCodex
	case strings.Contains(lower, "claude") || strings.Contains(lower, "克劳德"):
		return protocol.ToolClaude
	case hasMuseCue(lower):
		return protocol.ToolMuse
	case strings.Contains(lower, "shell") || strings.Contains(lower, "bash") || strings.Contains(lower, "zsh"):
		return protocol.ToolShell
	default:
		return protocol.ToolAuto
	}
}

var ompCuePattern = regexp.MustCompile(`(^/?omp|(?:用|让)\s*omp)([^a-z0-9_]|$)|\boh[- ]my[- ]pi\b`)

func hasOMPCue(lower string) bool {
	return ompCuePattern.MatchString(strings.TrimSpace(lower))
}

func hasMuseCue(lower string) bool {
	if strings.HasPrefix(lower, "/muse ") || lower == "/muse" || strings.Contains(lower, "muse code") || strings.Contains(lower, "muse-code") {
		return true
	}
	idx := 0
	for {
		pos := strings.Index(lower[idx:], "muse")
		if pos < 0 {
			return false
		}
		start := idx + pos
		end := start + 4
		prevASCII := start > 0 && ((lower[start-1] >= 'a' && lower[start-1] <= 'z') || (lower[start-1] >= '0' && lower[start-1] <= '9'))
		nextASCII := end < len(lower) && ((lower[end] >= 'a' && lower[end] <= 'z') || (lower[end] >= '0' && lower[end] <= '9'))
		if !prevASCII && !nextASCII {
			return true
		}
		idx = end
	}
}

func normalizeRemoteScreenASR(cmd string) string {
	s := strings.TrimSpace(cmd)
	s = strings.ReplaceAll(s, "之里", "这里")
	if containsAny(s, "文字", "这里", "输入框", "对话框", "聊天框", "文本框", "内容", "一下", "掉") {
		s = strings.NewReplacer("晴空", "清空", "星空", "清空", "轻空", "清空", "清控", "清空").Replace(s)
	}
	return s
}

func isScreenUIInstruction(cmd string, fromRemote bool) bool {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	if lower == "" {
		return false
	}
	// Never hijack explicit coding / CLI / terminal commands
	if hasOMPCue(lower) || containsAny(lower, "写代码", "改代码", "修bug", "修 bug", "跑单测", "单元测试", "编译", "构建", "部署", "git ", "commit", "push", "codex", "claude", "muse", "antigravity", "反重力", "命令行", "终端", "shell", "记个待办", "提醒我") {
		return false
	}
	// Strong UI editing/clicking cues (work anywhere, especially from Remote Control)
	if containsAny(lower, "清空", "清掉", "清除文字", "清除内容", "清除这里", "删掉文字", "删除文字", "删掉这里", "删除这里", "输入框", "对话框", "聊天框", "文本框", "点一下", "点击", "双击", "右键", "按钮", "弹窗", "关掉这个", "关闭弹窗", "勾选", "取消勾选", "全选") {
		return true
	}
	if fromRemote {
		// Contextual deictic cues when user is staring directly at the Mac screen
		if containsAny(lower, "这里", "这个", "这段", "上面", "下面", "左边", "右边", "屏幕", "画面", "界面", "窗口", "改成", "替换成", "填入", "写进", "识别", "念一下", "看看写了什么", "往下滑", "往上滑", "往下滚", "往上滚") {
			return true
		}
	}
	return false
}

func detectExecutor(text, preferred, tool string) string {
	if strings.EqualFold(strings.TrimSpace(tool), protocol.ToolGeminiCodex) || strings.EqualFold(strings.TrimSpace(tool), protocol.ToolOMP) {
		return protocol.ExecutorCLI
	}
	pref := strings.ToLower(strings.TrimSpace(preferred))
	if pref != "" && pref != "auto" {
		return pref
	}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "computer use") || strings.Contains(lower, "视觉") || strings.Contains(lower, "自主操作屏幕") || strings.Contains(lower, "截屏操作") || isScreenUIInstruction(text, false):
		return protocol.ExecutorComputerUse
	case strings.Contains(lower, "桌面") || strings.Contains(lower, "客户端") || strings.Contains(lower, "打开") || strings.Contains(lower, "界面") || strings.Contains(lower, "窗口") || strings.Contains(lower, "desktop") || strings.Contains(lower, "app"):
		return protocol.ExecutorDesktop
	case strings.Contains(lower, "命令行") || strings.Contains(lower, "cli") || strings.Contains(lower, "终端"):
		if tool == protocol.ToolShell {
			return protocol.ExecutorShell
		}
		return protocol.ExecutorCLI
	default:
		if tool == protocol.ToolShell {
			return protocol.ExecutorShell
		}
		return protocol.ExecutorCLI
	}
}

func DefaultAppForTool(tool string) string {
	switch strings.ToLower(tool) {
	case protocol.ToolAntigravity:
		return "Antigravity"
	case protocol.ToolCodex, protocol.ToolGeminiCodex:
		return "Codex"
	case protocol.ToolClaude:
		return "Claude"
	case protocol.ToolMuse:
		return "Muse"
	default:
		return "Antigravity"
	}
}

func matchMentionedNodes(text string, nodes []model.Node) []model.Node {
	lower := strings.ToLower(text)
	var out []model.Node
	for _, n := range nodes {
		if n.Name != "" && strings.Contains(lower, strings.ToLower(n.Name)) {
			out = append(out, n)
		}
	}
	return out
}

func pickBestNode(nodes []model.Node, tool, execType string) model.Node {
	desiredCap := ""
	if execType == protocol.ExecutorDesktop {
		desiredCap = tool + "-app"
	} else if tool == protocol.ToolGeminiCodex {
		desiredCap = "codex-cli"
	} else if tool != "" && tool != protocol.ToolAuto {
		desiredCap = tool + "-cli"
	}
	// Prefer idle online node with matching capability
	for _, n := range nodes {
		if n.Status == protocol.NodeStatusIdle && hasCap(n, desiredCap) {
			return n
		}
	}
	for _, n := range nodes {
		if n.Status != protocol.NodeStatusOffline && hasCap(n, desiredCap) {
			return n
		}
	}
	for _, n := range nodes {
		if n.Status == protocol.NodeStatusIdle {
			return n
		}
	}
	for _, n := range nodes {
		if n.Status != protocol.NodeStatusOffline {
			return n
		}
	}
	return nodes[0]
}

func hasCap(n model.Node, capName string) bool {
	if capName == "" {
		return false
	}
	for _, c := range n.Capabilities {
		if strings.EqualFold(c, capName) {
			return true
		}
	}
	return false
}

func splitClauses(cmd string) []string {
	replacer := strings.NewReplacer("；", "\n", ";", "\n", "，让", "\n让", ",让", "\n让", "、让", "\n让", "同时让", "\n让")
	normalized := replacer.Replace(cmd)
	rawParts := strings.Split(normalized, "\n")
	var out []string
	for _, p := range rawParts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func shortTitle(s string) string {
	cleaned := protocol.CleanTaskTitle(s, "", "", "").CleanTitle
	rs := []rune(strings.TrimSpace(cleaned))
	if len(rs) <= 28 {
		return string(rs)
	}
	return string(rs[:28]) + "…"
}

func nonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func toolDisplayName(t string) string {
	switch t {
	case protocol.ToolAntigravity:
		return "Antigravity"
	case protocol.ToolCodex:
		return "Codex"
	case protocol.ToolGeminiCodex:
		return "Gemini → Codex"
	case protocol.ToolClaude:
		return "Claude Code"
	case protocol.ToolOMP:
		return "OMP"
	case protocol.ToolMuse:
		return "Muse Code"
	case protocol.ToolShell:
		return "终端"
	default:
		return "智能助手"
	}
}

func execDisplayName(e string) string {
	switch e {
	case protocol.ExecutorDesktop:
		return "桌面端"
	case protocol.ExecutorComputerUse:
		return "看屏视觉"
	case protocol.ExecutorShell:
		return "终端"
	default:
		return "后台命令行"
	}
}
