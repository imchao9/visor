package api

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func (s *Server) handleGetScreenshotPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.GetScreenshotPolicy())
}

func (s *Server) handleSaveScreenshotPolicy(w http.ResponseWriter, r *http.Request) {
	var req protocol.ScreenshotPolicyConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid screenshot policy JSON")
		return
	}
	saved, err := s.store.SaveScreenshotPolicy(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastScreenshotPolicy(saved)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleResolveTaskConversation(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.PathValue("id"))
	subID := strings.TrimSpace(r.URL.Query().Get("subtask_id"))
	task, err := s.store.GetTask(taskID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var sub *model.SubTask
	for i := range task.SubTasks {
		if subID == "" || task.SubTasks[i].ID == subID {
			sub = &task.SubTasks[i]
			break
		}
	}
	if sub == nil && len(task.SubTasks) > 0 {
		sub = &task.SubTasks[0]
	}

	var (
		nodeOnline bool
		nodeName   string
		agents     []protocol.LocalAgentTask
	)
	if sub != nil && sub.NodeID != "" {
		nodeName = sub.NodeName
		nodeOnline = s.hub.IsNodeOnline(sub.NodeID)
		agents, _ = s.hub.GetNodeAgentSnapshot(sub.NodeID)
	}

	probe := func(nodeID, convID string) (protocol.AgyConvDetailRespPayload, error) {
		return s.hub.RequestAgyConvDetail(nodeID, convID, 4*time.Second)
	}
	res := resolveAntigravityConversationForTask(task, sub, nodeOnline, nodeName, agents, probe)
	writeJSON(w, http.StatusOK, res)
}

func resolveAntigravityConversationForTask(
	task model.Task,
	sub *model.SubTask,
	nodeOnline bool,
	nodeName string,
	agents []protocol.LocalAgentTask,
	probeFn func(nodeID, convID string) (protocol.AgyConvDetailRespPayload, error),
) model.TaskConversationResolution {
	res := model.TaskConversationResolution{
		TaskID:    task.ID,
		MatchType: "none",
	}
	if task.Kind == protocol.TaskKindManual || sub == nil {
		res.State = "not_applicable"
		res.Reason = "个人待办不关联 Antigravity 会话"
		return res
	}

	res.SubTaskID = sub.ID
	res.NodeID = sub.NodeID
	res.NodeName = firstNonEmptyStr(nodeName, sub.NodeName, sub.NodeID)
	res.ProjectID = strings.TrimSpace(sub.ProjectID)
	res.ConversationID = strings.TrimSpace(sub.ConversationID)

	tool := strings.ToLower(strings.TrimSpace(firstNonEmptyStr(sub.AgentTool, task.AgentTool)))
	isOMP := tool == protocol.ToolOMP || strings.HasPrefix(res.ConversationID, protocol.OMPConversationPrefix)
	agentName := "Antigravity"
	if isOMP {
		agentName = "OMP"
	}
	if res.ConversationID == "" {
		execType := strings.ToLower(strings.TrimSpace(firstNonEmptyStr(sub.ExecutorType, task.ExecutorType)))
		if !isOMP && tool != "" && tool != protocol.ToolAntigravity && tool != protocol.ToolAuto {
			res.State = "not_applicable"
			res.Reason = "该任务未由 Antigravity 执行，无对应会话"
			return res
		}
		if (execType == protocol.ExecutorShell || execType == protocol.ExecutorComputerUse) && tool != protocol.ToolAntigravity {
			res.State = "not_applicable"
			res.Reason = "当前执行模式（Shell/视觉操控）不产生 Antigravity 会话"
			return res
		}
	}

	if !nodeOnline {
		res.State = "node_offline"
		res.Reason = "目标电脑当前离线，无法定位或打开会话"
		return res
	}

	// Priority 1: exact association by project_id + conversation_id
	if res.ConversationID != "" {
		var exact *protocol.LocalAgentTask
		for i := range agents {
			if agents[i].ID == res.ConversationID {
				cp := agents[i]
				if res.ProjectID == "" || cp.ProjectID == res.ProjectID || exact == nil {
					exact = &cp
				}
			}
		}
		if exact != nil {
			res.ProjectID = firstNonEmptyStr(exact.ProjectID, res.ProjectID)
			res.MatchType = "exact"
			res.Conversation = exact
			if exact.Status == "ended" || exact.Status == "killed" {
				res.Available = false
				res.State = "ended"
				res.Reason = "关联的 " + agentName + " 会话已结束"
				return res
			}
			res.Available = true
			if exact.Status == "running" {
				res.State = "available_running"
			} else {
				res.State = "available_idle"
			}
			return res
		}

		// Not in top-25 heartbeat cache: probe daemon directly when online
		if probeFn != nil {
			detail, err := probeFn(sub.NodeID, res.ConversationID)
			if err == nil && detail.Error == "" {
				if detail.Killed || detail.Status == "ended" {
					res.Available = false
					res.State = "ended"
					res.MatchType = "exact"
					res.Reason = "关联的 " + agentName + " 会话已结束或关闭"
					return res
				}
				st := detail.Status
				if st == "" {
					st = "idle"
				}
				conv := protocol.LocalAgentTask{
					ID:          detail.ConversationID,
					Agent:       firstNonEmptyStr(detail.Agent, strings.ToLower(agentName)),
					Model:       detail.Model,
					Title:       firstNonEmptyStr(detail.CleanTitle, detail.Title),
					CleanTitle:  detail.CleanTitle,
					RawTitle:    detail.RawTitle,
					Project:     detail.Project,
					ProjectID:   detail.ProjectID,
					ProjectPath: detail.ProjectPath,
					Status:      st,
					StepCount:   detail.StepCount,
					UpdatedAt:   detail.UpdatedAt,
				}
				res.Available = true
				res.MatchType = "exact"
				res.ProjectID = firstNonEmptyStr(detail.ProjectID, res.ProjectID)
				res.Conversation = &conv
				if st == "running" {
					res.State = "available_running"
				} else {
					res.State = "available_idle"
				}
				return res
			}
			res.Available = false
			res.State = "not_found"
			res.Reason = "关联的 " + agentName + " 会话不存在或已被清理"
			return res
		}

		res.Available = false
		res.State = "ended"
		res.Reason = "关联会话不在近期活跃列表（可能已结束）"
		return res
	}

	// Priority 2: fuzzy match by project + title
	taskProjID := strings.TrimSpace(sub.ProjectID)
	taskProjName := strings.TrimSpace(task.ProjectName)
	taskWorkDir := strings.TrimSpace(firstNonEmptyStr(sub.WorkingDir, task.ProjectPath))
	if taskProjName == "" && taskWorkDir != "" {
		taskProjName = filepath.Base(filepath.Clean(taskWorkDir))
	}
	hasTaskProj := taskProjID != "" || taskProjName != "" || taskWorkDir != ""
	taskTitle := firstNonEmptyStr(task.CleanTitle, task.Title, sub.Title)

	var best *protocol.LocalAgentTask
	bestScore := 0.0
	for i := range agents {
		ag := agents[i]
		agentMatches := isAntigravityLocalAgent(ag)
		if isOMP {
			agentMatches = hasTaskProj && !sub.ForceNewSession && srCanonicalAgent(ag.Agent, ag.ID) == protocol.ToolOMP
		}
		if !agentMatches || ag.Status == "ended" || ag.Status == "killed" {
			continue
		}
		projMatch, projConflict := matchProjectIdentity(taskProjID, taskProjName, taskWorkDir, ag)
		if hasTaskProj && projConflict {
			continue
		}
		agTitle := firstNonEmptyStr(ag.CleanTitle, ag.Title, ag.RawTitle)
		titleSim := computeTitleSimilarity(taskTitle, agTitle)
		if hasTaskProj {
			if !projMatch || titleSim < 0.35 {
				continue
			}
		} else if titleSim < 0.60 {
			continue
		}
		score := titleSim
		if projMatch {
			score += 0.45
		}
		if ag.Status == "running" {
			score += 0.05
		}
		// Mild time proximity tie-breaker
		if task.UpdatedAt > 0 && ag.UpdatedAt > 0 {
			diffHrs := math.Abs(float64(ag.UpdatedAt-task.UpdatedAt)) / 3600.0
			if diffHrs < 24 {
				score += 0.05 * (1.0 - diffHrs/24.0)
			}
		}
		if score > bestScore {
			bestScore = score
			cp := ag
			best = &cp
		}
	}

	if best != nil {
		res.Available = true
		res.MatchType = "fuzzy"
		res.ConversationID = best.ID
		res.ProjectID = firstNonEmptyStr(best.ProjectID, res.ProjectID)
		res.Conversation = best
		res.FallbackHint = "未记录精确会话 ID，已按项目与标题模糊匹配定位"
		if best.Status == "running" {
			res.State = "available_running"
		} else {
			res.State = "available_idle"
		}
		return res
	}

	if sub.Status == protocol.StatusQueued || sub.Status == protocol.StatusPendingConfirm {
		res.State = "not_started"
		res.Reason = "任务尚未启动，暂未生成 " + agentName + " 会话"
		return res
	}
	res.State = "not_found"
	res.Reason = "未找到匹配的 " + agentName + " 会话（可能已结束或超过保留期）"
	return res
}

func isAntigravityLocalAgent(ag protocol.LocalAgentTask) bool {
	a := strings.ToLower(strings.TrimSpace(ag.Agent))
	id := strings.ToLower(strings.TrimSpace(ag.ID))
	if a == "codex" || a == "claude" || a == "muse" || a == protocol.ToolOMP || strings.HasPrefix(id, protocol.OMPConversationPrefix) || strings.HasPrefix(id, "codex_") || strings.HasPrefix(id, "claude_") || strings.HasPrefix(id, "muse_") || strings.HasPrefix(id, "cli_") {
		return false
	}
	return a == "" || a == "antigravity"
}

func matchProjectIdentity(taskProjID, taskProjName, taskWorkDir string, ag protocol.LocalAgentTask) (matched bool, conflict bool) {
	agProjID := strings.TrimSpace(ag.ProjectID)
	agProjName := strings.TrimSpace(ag.Project)
	agProjPath := strings.TrimSpace(ag.ProjectPath)
	if agProjName == "" && agProjPath != "" {
		agProjName = filepath.Base(filepath.Clean(agProjPath))
	}
	hasAgProj := (agProjID != "" && agProjID != "default-cli-project") || agProjName != "" || agProjPath != ""
	if !hasAgProj {
		return false, false
	}

	if taskProjID != "" && !strings.HasPrefix(taskProjID, "sandbox:") && agProjID != "" && strings.EqualFold(taskProjID, agProjID) {
		return true, false
	}
	if taskWorkDir != "" && agProjPath != "" {
		tw := filepath.Clean(taskWorkDir)
		ap := filepath.Clean(agProjPath)
		if tw == ap || strings.HasPrefix(tw, ap+string(filepath.Separator)) || strings.HasPrefix(ap, tw+string(filepath.Separator)) {
			return true, false
		}
	}
	if taskProjName != "" && agProjName != "" && strings.EqualFold(taskProjName, agProjName) {
		return true, false
	}
	return false, true
}

func normalizeMatchText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func computeTitleSimilarity(a, b string) float64 {
	na := normalizeMatchText(a)
	nb := normalizeMatchText(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1.0
	}
	ra := []rune(na)
	rb := []rune(nb)
	minLen := len(ra)
	maxLen := len(rb)
	if minLen > maxLen {
		minLen, maxLen = maxLen, minLen
	}
	if minLen >= 4 && (strings.Contains(na, nb) || strings.Contains(nb, na)) {
		ratio := float64(minLen) / float64(maxLen)
		return 0.65 + 0.35*ratio
	}
	if len(ra) < 2 || len(rb) < 2 {
		return 0
	}
	ba := make(map[string]int, len(ra)-1)
	for i := 0; i < len(ra)-1; i++ {
		bg := string(ra[i : i+2])
		ba[bg]++
	}
	inter := 0
	for i := 0; i < len(rb)-1; i++ {
		bg := string(rb[i : i+2])
		if ba[bg] > 0 {
			inter++
			ba[bg]--
		}
	}
	return (2.0 * float64(inter)) / float64((len(ra)-1)+(len(rb)-1))
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
