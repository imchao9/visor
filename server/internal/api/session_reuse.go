package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

// SessionMatchQuery describes an incoming task/subtask awaiting session-reuse matching.
type SessionMatchQuery struct {
	TaskKind               string
	ExecutorType           string
	AgentTool              string
	TargetApp              string
	ProjectID              string
	ProjectName            string
	WorkingDir             string
	Title                  string
	Intent                 string
	ExplicitConversationID string
	ForceNewSession        bool
}

func (s *Server) handleGetDispatchPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.GetDispatchPolicy())
}

func (s *Server) handleSaveDispatchPolicy(w http.ResponseWriter, r *http.Request) {
	var req protocol.DispatchPolicyConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid dispatch policy JSON")
		return
	}
	saved, err := s.store.SaveDispatchPolicy(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastDispatchPolicy(saved)
	writeJSON(w, http.StatusOK, saved)
}

// collectSessionCandidates merges live node heartbeat sessions with recent server-stored sessions
// on the same node, deduplicating by conversation ID (preferring fresh live heartbeat metadata).
func (s *Server) collectSessionCandidates(nodeID string) []protocol.LocalAgentTask {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil
	}
	liveAgents, _ := s.hub.GetNodeAgentSnapshot(nodeID)
	dbSessions := s.store.ListRecentProjectSessions(nodeID, 40)

	seen := make(map[string]bool, len(liveAgents)+len(dbSessions))
	out := make([]protocol.LocalAgentTask, 0, len(liveAgents)+len(dbSessions))
	for _, ag := range liveAgents {
		id := strings.TrimSpace(ag.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ag)
	}
	for _, ag := range dbSessions {
		id := strings.TrimSpace(ag.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ag)
	}
	return out
}

// applySessionReuseForCreateTask resolves session reuse before task persistence & dispatch.
func (s *Server) applySessionReuseForCreateTask(req *model.CreateTaskRequest) {
	if req == nil || req.Kind == protocol.TaskKindManual {
		return
	}
	cfg := s.store.GetDispatchPolicy().SessionReuse
	now := model.NowUnix()

	resolveProjectName := func(projID, workDir string) string {
		if strings.TrimSpace(workDir) != "" {
			return filepath.Base(filepath.Clean(workDir))
		}
		if strings.HasPrefix(projID, "sandbox:") {
			return strings.TrimPrefix(projID, "sandbox:")
		}
		return ""
	}

	// Expand multi-node fanout into per-node subtasks so each node matches its own local sessions independently.
	if len(req.SubTasks) == 0 && len(req.NodeIDs) > 1 {
		prompt := srFirstNonEmpty(req.Description, req.Title)
		req.SubTasks = make([]model.CreateSubTaskInput, 0, len(req.NodeIDs))
		for _, nid := range req.NodeIDs {
			req.SubTasks = append(req.SubTasks, model.CreateSubTaskInput{
				NodeID:          nid,
				Title:           req.Title,
				Prompt:          prompt,
				ExecutorType:    req.ExecutorType,
				AgentTool:       req.AgentTool,
				TargetApp:       req.TargetApp,
				ProjectID:       req.ProjectID,
				ForceNewSession: req.ForceNewSession,
				WorkingDir:      req.WorkingDir,
				UseWorktree:     req.UseWorktree,
				Attachments:     req.Attachments,
			})
		}
	}

	if len(req.SubTasks) > 0 {
		for i := range req.SubTasks {
			st := &req.SubTasks[i]
			forceNew := st.ForceNewSession || req.ForceNewSession
			st.ForceNewSession = forceNew
			explicitConv := strings.TrimSpace(st.ConversationID)
			workDir := srFirstNonEmpty(st.WorkingDir, req.WorkingDir)
			projID := srFirstNonEmpty(st.ProjectID, req.ProjectID)
			execType := srFirstNonEmpty(st.ExecutorType, req.ExecutorType)
			tool := srFirstNonEmpty(st.AgentTool, req.AgentTool)
			targetApp := srFirstNonEmpty(st.TargetApp, req.TargetApp)

			cands := s.collectSessionCandidates(st.NodeID)
			if parentConv := strings.TrimSpace(req.ConversationID); explicitConv == "" && parentConv != "" {
				if len(req.SubTasks) == 1 {
					explicitConv = parentConv
				} else {
					for _, candidate := range cands {
						if strings.TrimSpace(candidate.ID) == parentConv {
							explicitConv = parentConv
							break
						}
					}
				}
			}
			dec := MatchSessionForDispatch(SessionMatchQuery{
				TaskKind:               req.Kind,
				ExecutorType:           execType,
				AgentTool:              tool,
				TargetApp:              targetApp,
				ProjectID:              projID,
				ProjectName:            resolveProjectName(projID, workDir),
				WorkingDir:             workDir,
				Title:                  srFirstNonEmpty(st.Title, req.Title),
				Intent:                 srFirstNonEmpty(st.Prompt, req.Description, req.Title),
				ExplicitConversationID: explicitConv,
				ForceNewSession:        forceNew,
			}, cands, cfg, now)

			st.SessionReuse = &dec
			st.ConversationID = ""
			if dec.Reused && dec.SessionID != "" {
				st.ConversationID = dec.SessionID
				if st.ProjectID == "" && dec.ProjectID != "" {
					st.ProjectID = dec.ProjectID
				}
				if (strings.TrimSpace(st.AgentTool) == "" || strings.EqualFold(st.AgentTool, protocol.ToolAuto)) && dec.Agent != "" {
					st.AgentTool = dec.Agent
				}
			}
		}
		if req.SessionReuse == nil && len(req.SubTasks) > 0 && req.SubTasks[0].SessionReuse != nil {
			cp := *req.SubTasks[0].SessionReuse
			req.SessionReuse = &cp
			if len(req.SubTasks) == 1 && cp.Reused && req.ConversationID == "" && !req.ForceNewSession {
				req.ConversationID = cp.SessionID
			}
		}
		return
	}

	// Single node via NodeIDs
	if len(req.NodeIDs) == 1 {
		nodeID := req.NodeIDs[0]
		explicitConv := strings.TrimSpace(req.ConversationID)
		if req.ForceNewSession {
			req.ConversationID = ""
			explicitConv = ""
		}
		cands := s.collectSessionCandidates(nodeID)
		dec := MatchSessionForDispatch(SessionMatchQuery{
			TaskKind:               req.Kind,
			ExecutorType:           req.ExecutorType,
			AgentTool:              req.AgentTool,
			TargetApp:              req.TargetApp,
			ProjectID:              req.ProjectID,
			ProjectName:            resolveProjectName(req.ProjectID, req.WorkingDir),
			WorkingDir:             req.WorkingDir,
			Title:                  req.Title,
			Intent:                 srFirstNonEmpty(req.Description, req.Title),
			ExplicitConversationID: explicitConv,
			ForceNewSession:        req.ForceNewSession,
		}, cands, cfg, now)
		req.SessionReuse = &dec
		req.ConversationID = ""
		if dec.Reused && dec.SessionID != "" {
			req.ConversationID = dec.SessionID
			if req.ProjectID == "" && dec.ProjectID != "" {
				req.ProjectID = dec.ProjectID
			}
			if (strings.TrimSpace(req.AgentTool) == "" || strings.EqualFold(req.AgentTool, protocol.ToolAuto)) && dec.Agent != "" {
				req.AgentTool = dec.Agent
			}
		}
	}
}

// MatchSessionForDispatch evaluates recent sessions on the target node and returns an explicit
// reuse-or-new decision with full score breakdown.
func MatchSessionForDispatch(query SessionMatchQuery, candidates []protocol.LocalAgentTask, cfg protocol.SessionReuseConfig, nowUnix int64) protocol.SessionReuseDecision {
	normCfg := protocol.NormalizeSessionReuseConfig(cfg)
	if nowUnix <= 0 {
		nowUnix = model.NowUnix()
	}

	if !isSessionReuseApplicable(query) {
		return protocol.SessionReuseDecision{
			Mode:   protocol.SessionModeNotApplicable,
			Reused: false,
			Label:  "",
			Reason: "当前任务类型不适用会话复用",
		}
	}

	// Explicit force_new_session always wins to prevent accidental reuse.
	if query.ForceNewSession {
		return protocol.SessionReuseDecision{
			Mode:      protocol.SessionModeForcedNew,
			Reused:    false,
			ForcedNew: true,
			Threshold: normCfg.Threshold,
			Label:     "新建会话（强制新建）",
			Reason:    "已显式指定 force_new_session=true，跳过历史会话复用",
		}
	}

	// Caller explicitly pinned a conversation_id.
	if cid := strings.TrimSpace(query.ExplicitConversationID); cid != "" {
		title := ""
		agent := ""
		if strings.HasPrefix(cid, protocol.OMPConversationPrefix) {
			agent = protocol.ToolOMP
			if !srAgentCompatible(query, protocol.LocalAgentTask{Agent: agent, ID: cid}) {
				return protocol.SessionReuseDecision{
					Mode: protocol.SessionModeNew, Threshold: normCfg.Threshold,
					Label: "新建会话", Reason: "派发工具与显式指定的 OMP 会话不兼容",
				}
			}
		}
		projID := strings.TrimSpace(query.ProjectID)
		for _, c := range candidates {
			if strings.TrimSpace(c.ID) == cid {
				if matches, comparable := srCompareProject(query, c); comparable && !matches {
					return protocol.SessionReuseDecision{
						Mode:      protocol.SessionModeNew,
						Threshold: normCfg.Threshold,
						Label:     "新建会话",
						Reason:    "显式指定的会话与目标项目归属冲突",
					}
				}
				title = srFirstNonEmpty(c.CleanTitle, c.Title, c.RawTitle)
				agent = srFirstNonEmpty(agent, c.Agent)
				if projID == "" {
					projID = strings.TrimSpace(c.ProjectID)
				}
				break
			}
		}
		return protocol.SessionReuseDecision{
			Mode:         protocol.SessionModeExplicit,
			Reused:       true,
			SessionID:    cid,
			SessionTitle: title,
			Agent:        agent,
			ProjectID:    projID,
			Score:        1.0,
			Threshold:    normCfg.Threshold,
			Label:        formatReusedSessionLabel(title, cid),
			Reason:       "复用调用方显式指定的会话",
		}
	}

	if !normCfg.Enabled {
		return protocol.SessionReuseDecision{
			Mode:      protocol.SessionModeNew,
			Reused:    false,
			Threshold: normCfg.Threshold,
			Label:     "新建会话",
			Reason:    "会话复用策略已关闭",
		}
	}

	if !srQueryHasProject(query) {
		return protocol.SessionReuseDecision{
			Mode:      protocol.SessionModeNew,
			Reused:    false,
			Threshold: normCfg.Threshold,
			Label:     "新建会话",
			Reason:    "未确定所属项目，避免跨项目误复用，默认新建会话",
		}
	}

	var (
		best          *protocol.LocalAgentTask
		bestScore     float64
		bestSim       float64
		bestRecency   float64
		bestQualScore float64
		bestQualCand  *protocol.LocalAgentTask
		bestQualSim   float64
		bestQualRec   float64
	)

	for i := range candidates {
		cand := candidates[i]
		eligible, score, sim, recency, _ := ScoreSessionCandidate(query, cand, normCfg, nowUnix)
		if !eligible {
			continue
		}
		if best == nil || score > bestScore {
			cp := cand
			best = &cp
			bestScore = score
			bestSim = sim
			bestRecency = recency
		}
		// Track candidates passing similarity floor for reuse eligibility
		minSim := math.Min(protocol.MinSessionTextSimilarityFloor, normCfg.Threshold*0.5)
		if sim >= minSim && (bestQualCand == nil || score > bestQualScore) {
			cp := cand
			bestQualCand = &cp
			bestQualScore = score
			bestQualSim = sim
			bestQualRec = recency
		}
	}

	if bestQualCand != nil && bestQualScore >= normCfg.Threshold {
		title := srFirstNonEmpty(bestQualCand.CleanTitle, bestQualCand.Title, bestQualCand.RawTitle)
		return protocol.SessionReuseDecision{
			Mode:               protocol.SessionModeReused,
			Reused:             true,
			SessionID:          strings.TrimSpace(bestQualCand.ID),
			SessionTitle:       title,
			Agent:              srCanonicalAgent(bestQualCand.Agent, bestQualCand.ID),
			ProjectID:          srFirstNonEmpty(bestQualCand.ProjectID, query.ProjectID),
			Score:              round4(bestQualScore),
			SimilarityScore:    round4(bestQualSim),
			RecencyScore:       round4(bestQualRec),
			Threshold:          normCfg.Threshold,
			BestCandidateID:    strings.TrimSpace(bestQualCand.ID),
			BestCandidateTitle: title,
			BestCandidateScore: round4(bestQualScore),
			Label:              formatReusedSessionLabel(title, bestQualCand.ID),
			Reason: fmt.Sprintf("同项目匹配命中（总分 %.2f ≥ 阈值 %.2f；相似度 %.2f，活跃度 %.2f）",
				bestQualScore, normCfg.Threshold, bestQualSim, bestQualRec),
		}
	}

	dec := protocol.SessionReuseDecision{
		Mode:      protocol.SessionModeNew,
		Reused:    false,
		Threshold: normCfg.Threshold,
		Label:     "新建会话",
		Reason:    "同项目近期无匹配度达标的历史会话，已新建会话",
	}
	if best != nil {
		bTitle := srFirstNonEmpty(best.CleanTitle, best.Title, best.RawTitle)
		dec.BestCandidateID = strings.TrimSpace(best.ID)
		dec.BestCandidateTitle = bTitle
		dec.BestCandidateScore = round4(bestScore)
		dec.SimilarityScore = round4(bestSim)
		dec.RecencyScore = round4(bestRecency)
		dec.Reason = fmt.Sprintf("最高候选「%s」得分 %.2f 低于复用阈值 %.2f（相似度 %.2f，活跃度 %.2f），已新建会话",
			srTruncateRunes(bTitle, 20), bestScore, normCfg.Threshold, bestSim, bestRecency)
	}
	return dec
}

// ScoreSessionCandidate scores one candidate session against query using:
//   - Hard gate: strict project match + resumable session ID + agent compatibility + max age window
//   - Similarity (title Dice + keyword/summary F1 overlap)
//   - Recency exponential decay (half-life in hours)
func ScoreSessionCandidate(query SessionMatchQuery, cand protocol.LocalAgentTask, cfg protocol.SessionReuseConfig, nowUnix int64) (eligible bool, totalScore, simScore, recencyScore float64, rejectReason string) {
	normCfg := protocol.NormalizeSessionReuseConfig(cfg)
	if nowUnix <= 0 {
		nowUnix = model.NowUnix()
	}

	cid := strings.TrimSpace(cand.ID)
	if cid == "" || strings.HasPrefix(strings.ToLower(cid), "cli_") {
		return false, 0, 0, 0, "ephemeral_or_empty_id"
	}
	st := strings.ToLower(strings.TrimSpace(cand.Status))
	if st == "ended" || st == "killed" {
		return false, 0, 0, 0, "session_ended"
	}
	if !srAgentCompatible(query, cand) {
		return false, 0, 0, 0, "agent_mismatch"
	}
	if !srMatchProjectStrict(query, cand) {
		return false, 0, 0, 0, "project_mismatch"
	}

	// Recency decay: exponential half-life decay exp(-ln(2) * ageHours / halfLifeHours)
	recency := 0.20
	if cand.UpdatedAt > 0 {
		ageSec := nowUnix - cand.UpdatedAt
		if ageSec < 0 {
			ageSec = 0
		}
		ageHours := float64(ageSec) / 3600.0
		if ageHours > float64(normCfg.MaxAgeHours) {
			return false, 0, 0, 0, "too_old"
		}
		recency = math.Exp(-math.Ln2 * ageHours / normCfg.HalfLifeHours)
	}

	qTitle := strings.TrimSpace(query.Title)
	qIntent := strings.TrimSpace(query.Intent)
	qCombined := strings.TrimSpace(qTitle + " " + qIntent)
	candTitle := srFirstNonEmpty(cand.CleanTitle, cand.Title, cand.RawTitle)
	candSummary := strings.TrimSpace(cand.Summary)
	candCombined := strings.TrimSpace(candTitle + " " + candSummary)

	if qCombined == "" || candCombined == "" {
		return false, 0, 0, 0, "empty_text"
	}

	titleSim := srBigramSim(qTitle, candTitle)
	if qIntent != "" && qIntent != qTitle {
		intentTitleSim := 0.92 * srBigramSim(qIntent, candTitle)
		if intentTitleSim > titleSim {
			titleSim = intentTitleSim
		}
	}

	kwSim := srKeywordOverlap(qCombined, candCombined)
	sumSim := 0.0
	if candSummary != "" {
		sumSim = srKeywordOverlap(qCombined, candSummary)
	}

	var sim float64
	if candSummary != "" {
		blend1 := 0.50*titleSim + 0.30*kwSim + 0.20*sumSim
		blend2 := 0.65*kwSim + 0.35*sumSim
		sim = math.Max(titleSim, math.Max(blend1, blend2))
	} else {
		blend := 0.60*titleSim + 0.40*kwSim
		sim = math.Max(titleSim, blend)
	}
	if sim > 1.0 {
		sim = 1.0
	}

	wSum := normCfg.TitleWeight + normCfg.RecencyWeight
	if wSum <= 0 {
		wSum = 1.0
	}
	total := (normCfg.TitleWeight*sim + normCfg.RecencyWeight*recency) / wSum
	if total > 1.0 {
		total = 1.0
	}
	return true, total, sim, recency, ""
}

func isSessionReuseApplicable(q SessionMatchQuery) bool {
	if strings.EqualFold(strings.TrimSpace(q.TaskKind), protocol.TaskKindManual) {
		return false
	}
	execType := strings.ToLower(strings.TrimSpace(q.ExecutorType))
	tool := strings.ToLower(strings.TrimSpace(q.AgentTool))
	if execType == protocol.ExecutorShell || tool == protocol.ToolShell {
		return false
	}
	if execType == protocol.ExecutorComputerUse && tool != protocol.ToolAntigravity {
		return false
	}
	return true
}

func srCanonicalAgent(agent, convID string) string {
	a := strings.ToLower(strings.TrimSpace(agent))
	if a == protocol.ToolAntigravity || a == "agy" {
		return protocol.ToolAntigravity
	}
	if a == protocol.ToolClaude || a == "claude-code" {
		return protocol.ToolClaude
	}
	if a == protocol.ToolCodex {
		return protocol.ToolCodex
	}
	if a == protocol.ToolOMP {
		return protocol.ToolOMP
	}
	if a == protocol.ToolMuse || a == "muse-code" {
		return protocol.ToolMuse
	}
	id := strings.ToLower(strings.TrimSpace(convID))
	switch {
	case strings.HasPrefix(id, "claude_"):
		return protocol.ToolClaude
	case strings.HasPrefix(id, "codex_"):
		return protocol.ToolCodex
	case strings.HasPrefix(id, protocol.OMPConversationPrefix):
		return protocol.ToolOMP
	case strings.HasPrefix(id, "muse_"):
		return protocol.ToolMuse
	default:
		return protocol.ToolAntigravity
	}
}

func srAgentCompatible(q SessionMatchQuery, cand protocol.LocalAgentTask) bool {
	candAgent := srCanonicalAgent(cand.Agent, cand.ID)
	reqTool := strings.ToLower(strings.TrimSpace(q.AgentTool))
	execType := strings.ToLower(strings.TrimSpace(q.ExecutorType))
	targetApp := strings.ToLower(strings.TrimSpace(q.TargetApp))

	// Desktop and CLI use different Antigravity session stores. Older nodes may
	// omit transport, so keep their existing compatibility behavior.
	if candAgent == protocol.ToolAntigravity {
		switch cand.Transport {
		case "desktop":
			if execType == protocol.ExecutorCLI {
				return false
			}
		case "cli", "acp":
			if execType == protocol.ExecutorDesktop {
				return false
			}
		}
	}

	// Desktop execution pins to the target desktop app's agent
	if execType == protocol.ExecutorDesktop {
		switch targetApp {
		case "codex":
			return candAgent == protocol.ToolCodex
		case "claude":
			return candAgent == protocol.ToolClaude
		case "muse":
			return candAgent == protocol.ToolMuse
		case "antigravity", "":
			if reqTool == "" || reqTool == protocol.ToolAuto || reqTool == protocol.ToolAntigravity {
				return candAgent == protocol.ToolAntigravity
			}
		}
	}

	switch reqTool {
	case "", protocol.ToolAuto:
		return candAgent == protocol.ToolAntigravity || candAgent == protocol.ToolClaude || candAgent == protocol.ToolCodex || candAgent == protocol.ToolMuse || candAgent == protocol.ToolOMP
	case protocol.ToolAntigravity, "agy":
		return candAgent == protocol.ToolAntigravity
	case protocol.ToolClaude, "claude-code":
		return candAgent == protocol.ToolClaude
	case protocol.ToolCodex, protocol.ToolGeminiCodex:
		return candAgent == protocol.ToolCodex
	case protocol.ToolOMP:
		return candAgent == protocol.ToolOMP
	case protocol.ToolMuse, "muse-code":
		return candAgent == protocol.ToolMuse
	default:
		return false
	}
}

func srIsConcreteProjectID(id string) bool {
	t := strings.TrimSpace(id)
	return t != "" && !strings.EqualFold(t, "default-cli-project") && !strings.HasPrefix(strings.ToLower(t), "sandbox:")
}

func srQueryHasProject(q SessionMatchQuery) bool {
	return srIsConcreteProjectID(q.ProjectID) || strings.TrimSpace(q.WorkingDir) != "" || strings.TrimSpace(q.ProjectName) != ""
}

func srMatchProjectStrict(q SessionMatchQuery, cand protocol.LocalAgentTask) bool {
	matches, _ := srCompareProject(q, cand)
	return matches
}

func srCompareProject(q SessionMatchQuery, cand protocol.LocalAgentTask) (matches, comparable bool) {
	qID := strings.TrimSpace(q.ProjectID)
	cID := strings.TrimSpace(cand.ProjectID)
	concreteIDs := srIsConcreteProjectID(qID) && srIsConcreteProjectID(cID)
	if concreteIDs && qID != cID {
		return false, true
	}

	qDir := strings.TrimSpace(q.WorkingDir)
	cDir := strings.TrimSpace(cand.ProjectPath)
	if qDir != "" && cDir != "" {
		return filepath.Clean(qDir) == filepath.Clean(cDir), true
	}
	if concreteIDs {
		return true, true
	}

	qName := strings.TrimSpace(q.ProjectName)
	cName := strings.TrimSpace(cand.Project)
	if qName == "" && qDir != "" {
		qName = filepath.Base(filepath.Clean(qDir))
	}
	if cName == "" && cDir != "" {
		cName = filepath.Base(filepath.Clean(cDir))
	}
	if qName != "" && cName != "" {
		return strings.EqualFold(qName, cName), true
	}
	return false, false
}

var srStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "that": true, "this": true, "from": true, "into": true,
	"please": true, "help": true, "fix": true, "update": true, "check": true,
	"请帮": true, "帮我": true, "一下": true, "这个": true, "那个": true, "继续": true, "处理": true, "问题": true, "修复": true, "修改": true, "优化": true,
}

func srExtractKeywordSet(text string, filterStop bool) map[string]bool {
	out := map[string]bool{}
	s := strings.ToLower(strings.TrimSpace(text))
	if s == "" {
		return out
	}

	// Extract ASCII/identifier tokens (e.g. websocket, oauth, agents.md, ime_padding)
	var asciiBuf []rune
	var hanRun []rune
	flushASCII := func() {
		if len(asciiBuf) >= 2 {
			tok := string(asciiBuf)
			if !filterStop || !srStopWords[tok] {
				out[tok] = true
			}
		}
		asciiBuf = asciiBuf[:0]
	}
	flushHan := func() {
		if len(hanRun) == 1 {
			tok := string(hanRun)
			if !filterStop {
				out[tok] = true
			}
		} else if len(hanRun) >= 2 {
			for i := 0; i < len(hanRun)-1; i++ {
				bg := string(hanRun[i : i+2])
				if !filterStop || !srStopWords[bg] {
					out[bg] = true
				}
			}
		}
		hanRun = hanRun[:0]
	}

	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			hanRun = append(hanRun, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			flushHan()
			asciiBuf = append(asciiBuf, r)
		default:
			flushASCII()
			flushHan()
		}
	}
	flushASCII()
	flushHan()
	return out
}

func srKeywordOverlap(a, b string) float64 {
	sa := srExtractKeywordSet(a, true)
	sb := srExtractKeywordSet(b, true)
	if len(sa) == 0 || len(sb) == 0 {
		sa = srExtractKeywordSet(a, false)
		sb = srExtractKeywordSet(b, false)
	}
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	inter := 0
	for k := range sa {
		if sb[k] {
			inter++
		}
	}
	if inter == 0 {
		return 0
	}
	// Dice / F1 overlap + slight boost if smaller query set is largely covered
	dice := (2.0 * float64(inter)) / float64(len(sa)+len(sb))
	minSet := len(sa)
	if len(sb) < minSet {
		minSet = len(sb)
	}
	coverage := float64(inter) / float64(minSet)
	if minSet >= 2 && coverage >= 0.75 {
		return math.Max(dice, 0.55*coverage+0.45*dice)
	}
	return dice
}

func srNormalizeCompact(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func srBigramSim(a, b string) float64 {
	na := srNormalizeCompact(a)
	nb := srNormalizeCompact(b)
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
		return 0.68 + 0.32*(float64(minLen)/float64(maxLen))
	}
	if len(ra) < 2 || len(rb) < 2 {
		return 0
	}
	ba := make(map[string]int, len(ra)-1)
	for i := 0; i < len(ra)-1; i++ {
		ba[string(ra[i:i+2])]++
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

func formatReusedSessionLabel(title, convID string) string {
	label := strings.TrimSpace(title)
	if label == "" {
		short := strings.TrimSpace(convID)
		if len(short) > 10 {
			short = short[:10]
		}
		label = short
	}
	return fmt.Sprintf("复用自会话「%s」", srTruncateRunes(label, 18))
}

func srTruncateRunes(s string, max int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= max {
		return string(rs)
	}
	return string(rs[:max]) + "…"
}

func srFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
