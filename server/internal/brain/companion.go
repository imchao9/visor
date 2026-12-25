package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

var (
	ErrLLMNotConfigured = errors.New("尚未配置大模型 API Key，请先前往「我的 → 主控 AI 与视觉模型」配置后重试")
	ErrLLMTimeout       = errors.New("大模型响应超时，请稍后重试")
	ErrLLMUpstream      = errors.New("大模型服务调用失败")
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CompanionUserSnapshot aggregates real user state from SQLite and live Hub nodes.
type CompanionUserSnapshot struct {
	Nodes        []model.Node
	Tasks        []model.Task
	Report7d     model.FleetReport
	Approvals    []model.Approval
	Goals        []model.GrowthGoal
	PastSessions []model.CompanionSession
}

type CompanionReplyResult struct {
	Reply            string
	Suggestions      []string
	TopicTag         string
	SessionTitle     string
	Summary          string
	ModelName        string
	LatencyMS        int64
	PromptTokens     int
	CompletionTokens int
	Meta             map[string]string
}

// BuildCompanionContext computes a real-time context snapshot and data-grounded guide cards
// directly from the user's persisted tasks, todos, growth goals, and online nodes.
func BuildCompanionContext(role string, snap CompanionUserSnapshot, cfg model.BrainSettings) model.CompanionContext {
	normRole, ok := model.NormalizeCompanionRole(role)
	if !ok {
		normRole = model.CompanionRoleMentor
	}

	metrics := model.CompanionContextMetrics{
		PendingApprovals:  len(snap.Approvals),
		BugDone7d:         snap.Report7d.TotalBugDone,
		CompanionSessions: len(snap.PastSessions),
	}

	projectSet := make(map[string]struct{})
	activeProjects := make([]string, 0)
	addProject := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if _, exists := projectSet[key]; exists {
			return
		}
		projectSet[key] = struct{}{}
		activeProjects = append(activeProjects, name)
	}

	for _, n := range snap.Nodes {
		if n.Status != protocol.NodeStatusOffline {
			metrics.OnlineNodes++
			metrics.RunningLocalAgents += n.RunningAgentCount
		}
		for _, p := range n.Projects {
			addProject(p.Name)
		}
		for _, ag := range n.LocalAgents {
			addProject(ag.Project)
		}
	}

	recentTasks := make([]model.CompanionRecentTask, 0, 8)
	openTodosOut := make([]model.CompanionRecentTask, 0, 6)
	var firstFailedTask *model.CompanionRecentTask
	var firstPendingReviewTask *model.CompanionRecentTask
	var firstDoneTask *model.CompanionRecentTask
	var pendingTodos []model.Task

	for _, t := range snap.Tasks {
		addProject(t.ProjectName)
		title := strings.TrimSpace(t.CleanTitle)
		if title == "" {
			title = strings.TrimSpace(t.Title)
		}
		if t.Kind == protocol.TaskKindManual {
			metrics.TodosTotal++
			if t.Status == protocol.StatusDone {
				metrics.TodosDone++
			} else if t.Status != protocol.StatusCancelled {
				pendingTodos = append(pendingTodos, t)
				if len(openTodosOut) < 6 {
					openTodosOut = append(openTodosOut, model.CompanionRecentTask{
						ID:          t.ID,
						Title:       title,
						ProjectName: t.ProjectName,
						Kind:        t.Kind,
						Status:      t.Status,
						Summary:     truncateRunes(strings.TrimSpace(t.Description), 90),
						UpdatedAt:   t.UpdatedAt,
					})
				}
			}
			continue
		}

		metrics.TasksTotal++
		switch t.Status {
		case protocol.StatusDone:
			metrics.TasksDone++
		case protocol.StatusRunning, protocol.StatusDispatched, protocol.StatusQueued, protocol.StatusPendingConfirm, protocol.StatusWaitingApproval:
			metrics.TasksRunning++
		case protocol.StatusFailed, protocol.StatusBlocked:
			metrics.TasksFailed++
		case protocol.StatusPendingReview:
			metrics.TasksPendingReview++
		}

		summary := ""
		if len(t.SubTasks) > 0 {
			for _, st := range t.SubTasks {
				if strings.TrimSpace(st.Summary) != "" {
					summary = strings.TrimSpace(st.Summary)
					break
				}
			}
		}
		rt := model.CompanionRecentTask{
			ID:          t.ID,
			Title:       title,
			ProjectName: t.ProjectName,
			Kind:        t.Kind,
			Status:      t.Status,
			Summary:     truncateRunes(summary, 90),
			UpdatedAt:   t.UpdatedAt,
		}
		if len(recentTasks) < 8 {
			recentTasks = append(recentTasks, rt)
		}
		if firstFailedTask == nil && (t.Status == protocol.StatusFailed || t.Status == protocol.StatusBlocked) {
			cp := rt
			firstFailedTask = &cp
		}
		if firstPendingReviewTask == nil && t.Status == protocol.StatusPendingReview {
			cp := rt
			firstPendingReviewTask = &cp
		}
		if firstDoneTask == nil && t.Status == protocol.StatusDone {
			cp := rt
			firstDoneTask = &cp
		}
	}

	sort.Strings(activeProjects)
	metrics.ActiveProjects = len(activeProjects)

	goals := snap.Goals
	if goals == nil {
		goals = make([]model.GrowthGoal, 0)
	}
	metrics.GoalsTotal = len(goals)
	progSum := 0
	var firstActiveGoal *model.GrowthGoal
	for i := range goals {
		g := goals[i]
		progSum += g.Progress
		if g.Status == model.GrowthGoalStatusCompleted || g.Progress >= 100 {
			metrics.GoalsCompleted++
		} else if firstActiveGoal == nil && g.Status == model.GrowthGoalStatusActive {
			cp := g
			firstActiveGoal = &cp
		}
	}
	if metrics.GoalsTotal > 0 {
		metrics.GoalsAvgProgress = progSum / metrics.GoalsTotal
	}

	cards := buildContextualGuideCards(
		normRole,
		firstActiveGoal,
		firstFailedTask,
		firstPendingReviewTask,
		firstDoneTask,
		pendingTodos,
		activeProjects,
		len(snap.Approvals),
		metrics.RunningLocalAgents,
	)

	modelName := strings.TrimSpace(cfg.Model)
	if !cfg.HasAPIKey {
		modelName = ""
	}

	return model.CompanionContext{
		Role:            normRole,
		ModelConfigured: cfg.HasAPIKey && strings.TrimSpace(cfg.APIKey) != "",
		ModelName:       modelName,
		GeneratedAt:     model.NowUnix(),
		Metrics:         metrics,
		Goals:           goals,
		OpenTodos:       openTodosOut,
		RecentTasks:     recentTasks,
		ActiveProjects:  activeProjects,
		GuideCards:      cards,
	}
}

func buildContextualGuideCards(
	role string,
	activeGoal *model.GrowthGoal,
	failedTask *model.CompanionRecentTask,
	reviewTask *model.CompanionRecentTask,
	doneTask *model.CompanionRecentTask,
	pendingTodos []model.Task,
	activeProjects []string,
	pendingApprovalCount int,
	runningLocalAgents int,
) []model.CompanionGuideCard {
	cards := make([]model.CompanionGuideCard, 0, 4)

	if role == model.CompanionRoleMentor {
		if activeGoal != nil {
			cards = append(cards, model.CompanionGuideCard{
				ID:       "ctx_goal_" + activeGoal.ID,
				Role:     role,
				Title:    "推进目标：" + truncateRunes(activeGoal.Title, 18),
				Subtitle: fmt.Sprintf("当前进度 %d%% · 结合近期任务制定下一步刻意练习", activeGoal.Progress),
				Prompt:   fmt.Sprintf("结合我当前的学习成长目标「%s」（进度 %d%%）以及最近的真实任务记录，帮我诊断卡点并给出这周最值得做的 1 个刻意练习动作。", activeGoal.Title, activeGoal.Progress),
				Tag:      "学习进度",
				Grounded: true,
			})
		}
		if failedTask != nil {
			cards = append(cards, model.CompanionGuideCard{
				ID:       "ctx_fail_" + failedTask.ID,
				Role:     role,
				Title:    "复盘卡点：" + truncateRunes(failedTask.Title, 18),
				Subtitle: "从真实失败/阻塞记录提炼根因与防错机制",
				Prompt:   fmt.Sprintf("结合我最近的失败/阻塞任务「%s」，请用根因分析框架帮我复盘问题出在哪里，并提炼 1 条后续可复用的检查习惯。", failedTask.Title),
				Tag:      "卡点复盘",
				Grounded: true,
			})
		}
		if doneTask != nil {
			cards = append(cards, model.CompanionGuideCard{
				ID:       "ctx_done_" + doneTask.ID,
				Role:     role,
				Title:    "沉淀经验：" + truncateRunes(doneTask.Title, 18),
				Subtitle: "从最近已完成任务里萃取可迁移的工程判断力",
				Prompt:   fmt.Sprintf("针对我最近完成的任务「%s」，请向我提出 3 个苏格拉底式复盘问题，帮我把这次实践沉淀成可迁移的方法论。", doneTask.Title),
				Tag:      "深度复盘",
				Grounded: true,
			})
		}
		if len(activeProjects) > 0 && len(cards) < 4 {
			proj := activeProjects[0]
			cards = append(cards, model.CompanionGuideCard{
				ID:       "ctx_proj_" + proj,
				Role:     role,
				Title:    "架构挑刺：" + truncateRunes(proj, 18),
				Subtitle: "围绕当前活跃项目的边界条件与演进债做推演",
				Prompt:   fmt.Sprintf("我正在持续演进项目「%s」，请结合我在这个项目上的任务记录，从扩展性、复杂度和回滚成本三个维度先提出 3 个尖锐的检视问题。", proj),
				Tag:      "架构评审",
				Grounded: true,
			})
		}

		// Fill remaining slots (up to 4) with honest general prompts without fabricating user history.
		defaults := []model.CompanionGuideCard{
			{
				ID:       "mentor_general_decision",
				Role:     role,
				Title:    "关键技术 / 产品权衡",
				Subtitle: "澄清核心约束，避免过早优化或陷入局部最优",
				Prompt:   "我正在做一个关键的技术与交付权衡，请先用 3 个问题帮我把隐含约束和最坏后果摆到桌面上。",
				Tag:      "决策辅导",
			},
			{
				ID:       "mentor_general_growth",
				Role:     role,
				Title:    "梳理我的成长盲区",
				Subtitle: "结合系统里已有的真实任务与待办做阶段诊断",
				Prompt:   "请基于你目前能看到的我全部真实任务记录、待办和学习目标，客观分析我最近的推进节奏和最明显的 1~2 个盲区；如果数据不足也请直接告诉我。",
				Tag:      "真实诊断",
			},
			{
				ID:       "mentor_general_plan",
				Role:     role,
				Title:    "拆解 4 周刻意练习计划",
				Subtitle: "将抽象成长目标落成每周可验证的真实输出物",
				Prompt:   "我想把接下来 4 周的能力提升计划落到具体工程实践上，请帮我设计一套可验证的刻意练习框架。",
				Tag:      "成长路径",
			},
			{
				ID:       "mentor_general_retro",
				Role:     role,
				Title:    "10 分钟结构化复盘",
				Subtitle: "用「事实 → 归因 → 迁移」完成一次高质量回顾",
				Prompt:   "带我做一次 10 分钟结构化复盘，先问我第一个最关键的事实问题，我们一问一答推进。",
				Tag:      "深度复盘",
			},
		}
		for _, d := range defaults {
			if len(cards) >= 4 {
				break
			}
			cards = append(cards, d)
		}
		return cards
	}

	// Assistant role
	if pendingApprovalCount > 0 {
		cards = append(cards, model.CompanionGuideCard{
			ID:       "ctx_asst_approvals",
			Role:     role,
			Title:    fmt.Sprintf("核对 %d 项待审批操作", pendingApprovalCount),
			Subtitle: "逐条评估当前等待确认的高危命令与影响范围",
			Prompt:   "请帮我梳理当前所有待审批的高危操作，逐条说明影响范围并给出通过或拒绝建议。",
			Tag:      "风险确认",
			Grounded: true,
		})
	}
	if len(pendingTodos) > 0 && len(cards) < 4 {
		cards = append(cards, model.CompanionGuideCard{
			ID:       "ctx_asst_todos",
			Role:     role,
			Title:    fmt.Sprintf("排期 %d 项未完成待办", len(pendingTodos)),
			Subtitle: "区分必须亲手处理与可委派给 Agent 的事项",
			Prompt:   "请读取我当前的未完成待办和进行中任务，按紧急重要程度给我排一个今日推进顺序，并标出哪些适合直接交给 Agent。",
			Tag:      "日程规划",
			Grounded: true,
		})
	}
	if reviewTask != nil && len(cards) < 4 {
		cards = append(cards, model.CompanionGuideCard{
			ID:       "ctx_asst_review_" + reviewTask.ID,
			Role:     role,
			Title:    "生成验收清单：" + truncateRunes(reviewTask.Title, 15),
			Subtitle: "基于待验收任务摘要快速列出检查项",
			Prompt:   fmt.Sprintf("针对待验收任务「%s」，帮我整理一份简明扼要的验收检查清单和下一步同步文案。", reviewTask.Title),
			Tag:      "验收协助",
			Grounded: true,
		})
	}
	if failedTask != nil && len(cards) < 4 {
		cards = append(cards, model.CompanionGuideCard{
			ID:       "ctx_asst_fail_" + failedTask.ID,
			Role:     role,
			Title:    "排查阻塞任务：" + truncateRunes(failedTask.Title, 15),
			Subtitle: "定位失败原因并给出可直接重派的修正指令",
			Prompt:   fmt.Sprintf("我有一个失败/阻塞任务「%s」，请结合其状态摘要帮我列出最可能的排查步骤，并起草一条更稳妥的重派指令。", failedTask.Title),
			Tag:      "阻塞处理",
			Grounded: true,
		})
	}
	if runningLocalAgents > 0 && len(cards) < 4 {
		cards = append(cards, model.CompanionGuideCard{
			ID:       "ctx_asst_agents",
			Role:     role,
			Title:    fmt.Sprintf("汇总运行中的 %d 个本机 Agent", runningLocalAgents),
			Subtitle: "快速梳理各项目并行进展与最需关注的节点",
			Prompt:   "请结合当前在线节点上正在运行的本地 Agent 会话和派发任务，帮我做一份一分钟进度简报并标出需要我介入的事项。",
			Tag:      "实时进度",
			Grounded: true,
		})
	}
	asstDefaults := []model.CompanionGuideCard{
		{
			ID:       "asst_general_brief",
			Role:     role,
			Title:    "生成今日真实进度简报",
			Subtitle: "汇总真实已完成、进行中与阻塞项，可直接发出",
			Prompt:   "请基于我系统里真实的任务和待办数据，帮我起草一份可直接发给团队的简洁进度简报，不要编造未发生的进展。",
			Tag:      "文案起草",
		},
		{
			ID:       "asst_general_dispatch",
			Role:     role,
			Title:    "润色 Agent 执行指令",
			Subtitle: "把模糊想法改写为清晰、带验收标准的工程提示词",
			Prompt:   "帮我把一个模糊的功能想法改写成结构化、带边界条件和验收标准的 Agent 任务指令，先问我需求背景。",
			Tag:      "指令优化",
		},
		{
			ID:       "asst_general_meeting",
			Role:     role,
			Title:    "提炼会议行动清单",
			Subtitle: "把零散纪要转成带负责人和截止时间的 Checklist",
			Prompt:   "我准备贴一段会议纪要给你，帮我拆成清晰的行动项、待确认问题和风险清单。",
			Tag:      "纪要整理",
		},
		{
			ID:       "asst_general_priority",
			Role:     role,
			Title:    "梳理今日核心优先级",
			Subtitle: "收敛当前事项，找出最关键的 1~3 件必做项",
			Prompt:   "结合我当前的任务与待办状态，帮我收敛今天最关键的 3 件优先事项。",
			Tag:      "日程规划",
		},
	}
	for _, d := range asstDefaults {
		if len(cards) >= 4 {
			break
		}
		cards = append(cards, d)
	}
	return cards
}

// GenerateCompanionReply calls the real configured OpenAI-compatible LLM with full live user data
// and conversation history. It NEVER falls back to local mock or hardcoded replies.
func GenerateCompanionReply(
	ctx context.Context,
	role string,
	history []model.CompanionMessage,
	userContent string,
	contextTags []string,
	snap CompanionUserSnapshot,
	cfg model.BrainSettings,
) (CompanionReplyResult, error) {
	normRole, ok := model.NormalizeCompanionRole(role)
	if !ok {
		return CompanionReplyResult{}, fmt.Errorf("invalid companion role: %s", role)
	}
	trimmedInput := strings.TrimSpace(userContent)
	if trimmedInput == "" {
		return CompanionReplyResult{}, fmt.Errorf("消息内容不能为空")
	}
	if !cfg.HasAPIKey || strings.TrimSpace(cfg.APIKey) == "" || strings.TrimSpace(cfg.BaseURL) == "" {
		return CompanionReplyResult{}, ErrLLMNotConfigured
	}

	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		modelName = "gpt-4o-mini"
	}

	userCtxText, stats := formatCompanionUserContext(normRole, snap, contextTags)
	sysPrompt := buildCompanionSystemPrompt(normRole, userCtxText)

	messages := make([]ChatMessage, 0, 20)
	messages = append(messages, ChatMessage{Role: "system", Content: sysPrompt})

	// Include up to the most recent 16 persisted turns from this session.
	startIdx := 0
	if len(history) > 16 {
		startIdx = len(history) - 16
	}
	historyUsed := 0
	for _, h := range history[startIdx:] {
		r := strings.ToLower(strings.TrimSpace(h.Role))
		if r != model.CompanionMsgRoleUser && r != model.CompanionMsgRoleAssistant {
			continue
		}
		c := strings.TrimSpace(h.Content)
		if c == "" {
			continue
		}
		messages = append(messages, ChatMessage{
			Role:    r,
			Content: truncateRunes(c, 2200),
		})
		historyUsed++
	}
	messages = append(messages, ChatMessage{Role: "user", Content: trimmedInput})

	startedAt := time.Now()
	rawContent, usage, err := callChatCompletionMessages(ctx, cfg, modelName, messages, 0.45, 55*time.Second)
	latencyMS := time.Since(startedAt).Milliseconds()
	if err != nil {
		return CompanionReplyResult{}, err
	}

	parsed := parseCompanionLLMOutput(rawContent, normRole)
	if strings.TrimSpace(parsed.Reply) == "" {
		return CompanionReplyResult{}, fmt.Errorf("%w: 模型返回空内容", ErrLLMUpstream)
	}

	meta := map[string]string{
		"source":               "llm",
		"role":                 normRole,
		"model":                modelName,
		"latency_ms":           strconv.FormatInt(latencyMS, 10),
		"context_tasks":        strconv.Itoa(stats.TasksCount),
		"context_todos":        strconv.Itoa(stats.TodosCount),
		"context_goals":        strconv.Itoa(stats.GoalsCount),
		"context_projects":     strconv.Itoa(stats.ProjectsCount),
		"context_approvals":    strconv.Itoa(stats.ApprovalsCount),
		"context_online_nodes": strconv.Itoa(stats.OnlineNodes),
		"history_turns":        strconv.Itoa(historyUsed),
	}
	if usage.PromptTokens > 0 {
		meta["prompt_tokens"] = strconv.Itoa(usage.PromptTokens)
	}
	if usage.CompletionTokens > 0 {
		meta["completion_tokens"] = strconv.Itoa(usage.CompletionTokens)
	}

	return CompanionReplyResult{
		Reply:            parsed.Reply,
		Suggestions:      parsed.Suggestions,
		TopicTag:         parsed.TopicTag,
		SessionTitle:     parsed.SessionTitle,
		Summary:          parsed.Summary,
		ModelName:        modelName,
		LatencyMS:        latencyMS,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		Meta:             meta,
	}, nil
}

type companionContextStats struct {
	TasksCount     int
	TodosCount     int
	GoalsCount     int
	ProjectsCount  int
	ApprovalsCount int
	OnlineNodes    int
}

func formatCompanionUserContext(role string, snap CompanionUserSnapshot, contextTags []string) (string, companionContextStats) {
	var b strings.Builder
	stats := companionContextStats{
		GoalsCount:     len(snap.Goals),
		ApprovalsCount: len(snap.Approvals),
	}

	b.WriteString("【用户真实运行数据快照（来自 Visor 服务端实时读取）】\n")
	b.WriteString("当前服务端时间：")
	b.WriteString(time.Now().Format("2006-01-02 15:04:05 MST"))
	b.WriteString("\n")
	if len(contextTags) > 0 {
		b.WriteString("用户聚焦标签：")
		b.WriteString(strings.Join(contextTags, "、"))
		b.WriteString("\n")
	}

	// Collect tasks, todos, nodes, projects, local agents once so both roles share verified facts.
	var agentTasks []model.Task
	var openTodos []model.Task
	doneTodoCount := 0
	for _, t := range snap.Tasks {
		if t.Kind == protocol.TaskKindManual {
			stats.TodosCount++
			if t.Status == protocol.StatusDone {
				doneTodoCount++
			} else if t.Status != protocol.StatusCancelled {
				openTodos = append(openTodos, t)
			}
		} else {
			stats.TasksCount++
			agentTasks = append(agentTasks, t)
		}
	}

	projectSeen := map[string]bool{}
	var projectNames []string
	var localAgentLines []string
	var nodeLines []string
	for _, n := range snap.Nodes {
		if n.Status != protocol.NodeStatusOffline {
			stats.OnlineNodes++
		}
		nodeState := "离线"
		if n.Status == protocol.NodeStatusIdle {
			nodeState = "在线空闲"
		} else if n.Status == protocol.NodeStatusBusy {
			nodeState = "在线忙碌"
		}
		nodeDesc := fmt.Sprintf("- %s [%s]", nonEmpty(n.Name, n.ID), nodeState)
		if n.Status != protocol.NodeStatusOffline {
			nodeDesc += fmt.Sprintf("（本机运行中 Agent %d 个，近24h %d 个）", n.RunningAgentCount, n.TodayAgentCount)
			if strings.TrimSpace(n.CurrentSummary) != "" {
				nodeDesc += "：" + truncateRunes(n.CurrentSummary, 70)
			}
		}
		nodeLines = append(nodeLines, nodeDesc)

		for _, p := range n.Projects {
			pn := strings.TrimSpace(p.Name)
			if pn != "" && !projectSeen[strings.ToLower(pn)] {
				projectSeen[strings.ToLower(pn)] = true
				projectNames = append(projectNames, pn)
			}
		}
		for _, ag := range n.LocalAgents {
			if len(localAgentLines) >= 6 {
				break
			}
			agTitle := strings.TrimSpace(ag.CleanTitle)
			if agTitle == "" {
				agTitle = strings.TrimSpace(ag.Title)
			}
			localAgentLines = append(localAgentLines, fmt.Sprintf("- [%s/%s|%s] %s (%d步) %s",
				ag.Agent, nonEmpty(ag.Project, "未分项目"), ag.Status, truncateRunes(agTitle, 60), ag.StepCount, truncateRunes(ag.Summary, 80)))
		}
	}
	stats.ProjectsCount = len(projectNames)

	writeGoalsSection := func(idx int) {
		b.WriteString(fmt.Sprintf("\n%d) 学习与成长目标进度：\n", idx))
		if len(snap.Goals) == 0 {
			b.WriteString("- 当前尚未登记学习/成长目标。\n")
		} else {
			for i, g := range snap.Goals {
				if i >= 10 {
					break
				}
				line := fmt.Sprintf("- [%s | 进度 %d%% | %s] %s", g.Status, g.Progress, g.Category, g.Title)
				if strings.TrimSpace(g.Description) != "" {
					line += "（" + truncateRunes(g.Description, 90) + "）"
				}
				if strings.TrimSpace(g.Notes) != "" {
					line += " 备注：" + truncateRunes(g.Notes, 80)
				}
				b.WriteString(line + "\n")
			}
		}
	}
	writeReportSection := func(idx int) {
		b.WriteString(fmt.Sprintf("\n%d) 近 7 天执行战报：总任务 %d，已完成 %d（修 Bug %d），进行中 %d，待验收 %d，失败/阻塞 %d。\n",
			idx, snap.Report7d.TotalTasks, snap.Report7d.TotalDone, snap.Report7d.TotalBugDone,
			snap.Report7d.TotalRunning, snap.Report7d.TotalPendingReview, snap.Report7d.TotalFailed))
	}
	writeTasksSection := func(idx int) {
		b.WriteString(fmt.Sprintf("\n%d) 近期工程 / Agent 任务记录（共 %d 条，展示最近 10 条）：\n", idx, len(agentTasks)))
		if len(agentTasks) == 0 {
			b.WriteString("- 暂无工程任务记录。\n")
		} else {
			for i, t := range agentTasks {
				if i >= 10 {
					break
				}
				title := strings.TrimSpace(t.CleanTitle)
				if title == "" {
					title = strings.TrimSpace(t.Title)
				}
				proj := ""
				if strings.TrimSpace(t.ProjectName) != "" {
					proj = "[" + t.ProjectName + "] "
				}
				sum := ""
				if len(t.SubTasks) > 0 && strings.TrimSpace(t.SubTasks[0].Summary) != "" {
					sum = " -> " + truncateRunes(t.SubTasks[0].Summary, 100)
				}
				b.WriteString(fmt.Sprintf("- (%s) %s%s%s\n", t.Status, proj, truncateRunes(title, 80), sum))
			}
		}
	}
	writeTodosSection := func(idx int) {
		b.WriteString(fmt.Sprintf("\n%d) 个人待办进度（已完成 %d / 总计 %d，未完成 %d）：\n", idx, doneTodoCount, stats.TodosCount, len(openTodos)))
		if len(openTodos) == 0 {
			b.WriteString("- 当前没有未完成的个人待办。\n")
		} else {
			for i, td := range openTodos {
				if i >= 8 {
					break
				}
				line := "- " + truncateRunes(td.Title, 80)
				if strings.TrimSpace(td.Description) != "" && td.Description != td.Title {
					line += "：" + truncateRunes(td.Description, 80)
				}
				b.WriteString(line + "\n")
			}
		}
	}
	writeNodesSection := func(idx int) {
		b.WriteString(fmt.Sprintf("\n%d) 节点与项目实战环境（在线节点 %d/%d）：\n", idx, stats.OnlineNodes, len(snap.Nodes)))
		if len(nodeLines) > 0 {
			b.WriteString(strings.Join(nodeLines, "\n") + "\n")
		} else {
			b.WriteString("- 尚未接入 Mac 执行节点。\n")
		}
		if len(projectNames) == 0 {
			b.WriteString("- 暂未发现活跃项目。\n")
		} else {
			shown := projectNames
			if len(shown) > 12 {
				shown = shown[:12]
			}
			b.WriteString("- 活跃项目：" + strings.Join(shown, "、") + "\n")
		}
		if len(localAgentLines) > 0 {
			b.WriteString("- 近期本地 Agent 实战记录：\n")
			b.WriteString(strings.Join(localAgentLines, "\n") + "\n")
		}
	}
	writeApprovalsSection := func(idx int) {
		if len(snap.Approvals) == 0 {
			if role == model.CompanionRoleAssistant {
				b.WriteString(fmt.Sprintf("\n%d) 待审批高危操作：当前 0 项。\n", idx))
			}
			return
		}
		b.WriteString(fmt.Sprintf("\n%d) 待审批高危操作（%d 项）：\n", idx, len(snap.Approvals)))
		for i, a := range snap.Approvals {
			if i >= 5 {
				break
			}
			nodePrefix := ""
			if strings.TrimSpace(a.NodeName) != "" {
				nodePrefix = "[" + a.NodeName + "] "
			}
			b.WriteString(fmt.Sprintf("- %s%s：%s (%s)\n", nodePrefix, a.ToolName, truncateRunes(a.Description, 70), truncateRunes(a.CommandPreview, 70)))
		}
	}
	writePastSessionsSection := func(idx int) {
		if len(snap.PastSessions) == 0 {
			return
		}
		label := "历史复盘对话脉络"
		if role == model.CompanionRoleAssistant {
			label = "近期助理对话主题"
		}
		b.WriteString(fmt.Sprintf("\n%d) %s（最多展示最近 5 条）：\n", idx, label))
		for i, ps := range snap.PastSessions {
			if i >= 5 {
				break
			}
			b.WriteString(fmt.Sprintf("- [%s] %s：%s\n", ps.TopicTag, truncateRunes(ps.Title, 40), truncateRunes(ps.Summary, 70)))
		}
	}

	if role == model.CompanionRoleAssistant {
		// Assistant focuses first on immediate execution state: approvals, todos, tasks, live nodes, then history/goals.
		writeApprovalsSection(1)
		writeTodosSection(2)
		writeTasksSection(3)
		writeNodesSection(4)
		writeReportSection(5)
		writePastSessionsSection(6)
		if len(snap.Goals) > 0 {
			writeGoalsSection(7)
		}
	} else {
		// Growth Mentor focuses first on long-term goals and 7d retrospectives.
		writeGoalsSection(1)
		writeReportSection(2)
		writeTasksSection(3)
		writeTodosSection(4)
		writeNodesSection(5)
		writeApprovalsSection(6)
		writePastSessionsSection(7)
	}

	return b.String(), stats
}

func buildCompanionSystemPrompt(role, realUserCtx string) string {
	if role == model.CompanionRoleAssistant {
		return `你是用户在「灵镜 Visor」中的真实「执行助理（Assistant）」。
职责：基于用户真实的待审批高危操作、未完成个人待办、进行中/待验收/失败任务、在线 Mac 节点与本机 Agent 实时状态，帮用户快速收敛今日优先级、起草同步简报、提炼会议行动清单、排查阻塞任务，或把模糊想法改写成可直接发往「灵镜」派发给 AI Agent 执行的结构化工程指令。

严格原则：
1. 【忠于真实数据】必须以【用户真实运行数据快照】为唯一事实依据；回答优先级、简报、进度或委派建议时，主动引用快照里真实的待办名称、任务名、项目名、节点名与待审批项；若某项数据为 0 或为空（如暂无待办、无在线节点或无待审批操作），必须如实说明，严禁编造任何未发生的任务、数字或进展！
2. 【行动导向】优先给出可直接落地的排序、清单、文案草稿或可直接复制到「灵镜」派发的 Agent 指令；涉及待审批或失败阻塞任务时优先提醒风险与下一步处理动作。
3. 【表达格式】回答简洁干练、结构清晰，使用适合手机阅读的中文 Markdown（小标题、加粗、列表），避免空泛鸡汤。
4. 【输出格式】严格输出 JSON（不要在 JSON 外加 markdown 代码块或额外解释）：
{
  "reply": "给用户的正式中文 Markdown 回复内容",
  "suggestions": ["紧扣本轮上下文的后续短追问1（<=18字）", "后续短追问2", "后续短追问3"],
  "topic_tag": "2~4字主题标签，如 日程规划 / 文案起草 / 验收协助 / 风险确认 / 阻塞处理 / 指令优化",
  "session_title": "若本轮适合作为会话标题，给出不超过16字的简洁标题",
  "summary": "不超过36字的本轮进展摘要"
}

` + realUserCtx
	}

	return `你是用户在「灵镜 Visor」中的真实「成长导师（Growth Mentor）」。
你的核心使命不是给敷衍的套话或仓促答案，而是结合用户真实的工程任务记录、学习/成长目标进度、个人待办、活跃项目和历史复盘脉络，通过关键提问、框架拆解、反例校验和可执行刻意练习，帮用户看清隐藏约束并真正提升判断力与系统掌控力。

严格原则：
1. 【忠于真实数据】必须基于下方【用户真实运行数据快照】展开分析。当用户的任务记录、失败/返工任务、待办进度或学习目标与当前问题相关时，主动点名引用具体任务名、项目名或进度百分比；若某些数据在快照中为空，必须坦诚告知目前尚无记录并引导补充，严禁编造不存在的经历、指标或任务！
2. 【导师对话风格】先直击核心判断或框架，再给出有深度的拆解或反例校验，并在结尾留 1 个真正值得用户停下来思考的关键追问（或具体到本周可落地的 1 个刻意练习动作）。避免泛泛的说教和空洞口号。
3. 【表达格式】使用清晰克制的中文 Markdown（支持标题、要点列表、加粗、引用块），段落紧凑、适合手机阅读。
4. 【输出格式】严格返回 JSON（不要在 JSON 外包裹 markdown 代码块或附加多余说明）：
{
  "reply": "给用户的正式中文 Markdown 回复内容",
  "suggestions": ["贴合本轮讨论的下一步追问1（<=18字）", "下一步追问2", "下一步追问3"],
  "topic_tag": "2~4字主题标签，如 架构评审 / 决策辅导 / 深度复盘 / 学习进度 / 成长路径",
  "session_title": "不超过16字的会话标题",
  "summary": "不超过36字的本轮核心洞察摘要"
}

` + realUserCtx
}

type llmUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func callChatCompletionMessages(
	ctx context.Context,
	cfg model.BrainSettings,
	modelName string,
	messages []ChatMessage,
	temp float64,
	timeout time.Duration,
) (string, llmUsage, error) {
	payload := map[string]any{
		"model":       modelName,
		"temperature": temp,
		"messages":    messages,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return "", llmUsage{}, err
	}

	endpoint := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/") + "/chat/completions"
	httpCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(httpCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return "", llmUsage{}, fmt.Errorf("%w: invalid endpoint: %v", ErrLLMUpstream, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(httpCtx.Err(), context.DeadlineExceeded) {
			return "", llmUsage{}, ErrLLMTimeout
		}
		return "", llmUsage{}, fmt.Errorf("%w: %v", ErrLLMUpstream, err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode >= 300 {
		msg := extractUpstreamErrorMessage(respBytes)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		} else {
			msg = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, msg)
		}
		return "", llmUsage{}, fmt.Errorf("%w: %s", ErrLLMUpstream, msg)
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage llmUsage `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &completion); err != nil {
		return "", llmUsage{}, fmt.Errorf("%w: 模型响应格式异常", ErrLLMUpstream)
	}
	if len(completion.Choices) == 0 || strings.TrimSpace(completion.Choices[0].Message.Content) == "" {
		return "", llmUsage{}, fmt.Errorf("%w: 模型返回空响应", ErrLLMUpstream)
	}
	return completion.Choices[0].Message.Content, completion.Usage, nil
}

func extractUpstreamErrorMessage(body []byte) string {
	var parsed struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != nil {
		switch v := parsed.Error.(type) {
		case string:
			return truncateRunes(v, 180)
		case map[string]any:
			if m, ok := v["message"].(string); ok && strings.TrimSpace(m) != "" {
				return truncateRunes(m, 180)
			}
		}
	}
	return truncateRunes(strings.TrimSpace(string(body)), 180)
}

type parsedCompanionOutput struct {
	Reply        string   `json:"reply"`
	Suggestions  []string `json:"suggestions"`
	TopicTag     string   `json:"topic_tag"`
	SessionTitle string   `json:"session_title"`
	Summary      string   `json:"summary"`
}

func parseCompanionLLMOutput(raw, role string) parsedCompanionOutput {
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "```") {
		if idx := strings.Index(cleaned, "\n"); idx >= 0 {
			cleaned = cleaned[idx+1:]
		}
		cleaned = strings.TrimSuffix(strings.TrimSpace(cleaned), "```")
		cleaned = strings.TrimSpace(cleaned)
	}

	var out parsedCompanionOutput
	if json.Unmarshal([]byte(cleaned), &out) == nil && strings.TrimSpace(out.Reply) != "" {
		out.Reply = strings.TrimSpace(out.Reply)
		out.Suggestions = cleanSuggestions(out.Suggestions)
		out.TopicTag = truncateRunes(strings.TrimSpace(out.TopicTag), 10)
		out.SessionTitle = truncateRunes(strings.TrimSpace(out.SessionTitle), 24)
		out.Summary = truncateRunes(strings.TrimSpace(out.Summary), 48)
		return out
	}

	// If model wrapped JSON with surrounding text, try extracting the outermost JSON object.
	if first := strings.Index(cleaned, "{"); first >= 0 {
		if last := strings.LastIndex(cleaned, "}"); last > first {
			var sub parsedCompanionOutput
			if json.Unmarshal([]byte(cleaned[first:last+1]), &sub) == nil && strings.TrimSpace(sub.Reply) != "" {
				sub.Reply = strings.TrimSpace(sub.Reply)
				sub.Suggestions = cleanSuggestions(sub.Suggestions)
				sub.TopicTag = truncateRunes(strings.TrimSpace(sub.TopicTag), 10)
				sub.SessionTitle = truncateRunes(strings.TrimSpace(sub.SessionTitle), 24)
				sub.Summary = truncateRunes(strings.TrimSpace(sub.Summary), 48)
				return sub
			}
		}
	}

	// Fallback to preserving the genuine raw LLM Markdown text (still 100% real LLM output).
	defaultTag := "深度思考"
	if role == model.CompanionRoleAssistant {
		defaultTag = "效率协作"
	}
	return parsedCompanionOutput{
		Reply:       strings.TrimSpace(raw),
		Suggestions: make([]string, 0),
		TopicTag:    defaultTag,
	}
}

func cleanSuggestions(raw []string) []string {
	out := make([]string, 0, 3)
	seen := make(map[string]bool)
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, truncateRunes(s, 28))
		if len(out) >= 3 {
			break
		}
	}
	return out
}
