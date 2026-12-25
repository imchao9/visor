package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/imchao9/visor/server/internal/brain"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
)

func (s *Server) collectCompanionSnapshot(role string) brain.CompanionUserSnapshot {
	nodes, _ := s.store.ListNodes()
	s.hub.EnrichNodes(nodes)
	tasks, _ := s.store.ListTasks("all", "all")
	report7d, _ := s.store.BuildFleetReport("7d", nil)
	approvals, _ := s.store.ListApprovals("pending")
	goals, _ := s.store.ListGrowthGoals()
	pastSessions, _ := s.store.ListCompanionSessions(role, 20)

	return brain.CompanionUserSnapshot{
		Nodes:        nodes,
		Tasks:        tasks,
		Report7d:     report7d,
		Approvals:    approvals,
		Goals:        goals,
		PastSessions: pastSessions,
	}
}

func (s *Server) handleGetCompanionContext(w http.ResponseWriter, r *http.Request) {
	role, ok := model.NormalizeCompanionRole(r.PathValue("role"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "unsupported companion role (expected mentor or assistant)")
		return
	}
	snap := s.collectCompanionSnapshot(role)
	brainCfg := s.store.GetBrainSettings()
	ctxData := brain.BuildCompanionContext(role, snap, brainCfg)
	writeJSON(w, http.StatusOK, ctxData)
}

func (s *Server) handleListCompanionSessions(w http.ResponseWriter, r *http.Request) {
	role, ok := model.NormalizeCompanionRole(r.PathValue("role"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "unsupported companion role (expected mentor or assistant)")
		return
	}
	sessions, err := s.store.ListCompanionSessions(role, 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleCreateCompanionSession(w http.ResponseWriter, r *http.Request) {
	role, ok := model.NormalizeCompanionRole(r.PathValue("role"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "unsupported companion role (expected mentor or assistant)")
		return
	}
	var req model.CreateCompanionSessionRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	sess, err := s.store.CreateCompanionSession(role, req.Title, req.TopicTag)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleDeleteCompanionSession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeErr(w, http.StatusBadRequest, "sessionId is required")
		return
	}
	err := s.store.DeleteCompanionSession(sessionID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": sessionID})
}

func (s *Server) handleListCompanionMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeErr(w, http.StatusBadRequest, "sessionId is required")
		return
	}
	msgs, err := s.store.ListCompanionMessages(sessionID, 200)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleSendCompanionMessageByRole(w http.ResponseWriter, r *http.Request) {
	role, ok := model.NormalizeCompanionRole(r.PathValue("role"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "unsupported companion role (expected mentor or assistant)")
		return
	}
	var req model.SendCompanionMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.Role = role
	s.executeCompanionSendMessage(w, r, req)
}

func (s *Server) handleSendCompanionMessageBySession(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeErr(w, http.StatusBadRequest, "sessionId is required")
		return
	}
	var req model.SendCompanionMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.SessionID = sessionID
	s.executeCompanionSendMessage(w, r, req)
}

func (s *Server) executeCompanionSendMessage(w http.ResponseWriter, r *http.Request, req model.SendCompanionMessageRequest) {
	content := strings.TrimSpace(req.Content)
	if content == "" {
		writeErr(w, http.StatusBadRequest, "消息内容不能为空")
		return
	}

	sessionID := strings.TrimSpace(req.SessionID)
	var history []model.CompanionMessage
	role := ""

	if sessionID != "" {
		existing, err := s.store.GetCompanionSession(sessionID, true)
		if errors.Is(err, db.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "会话不存在或已被删除")
			return
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if req.Role != "" {
			if normReqRole, ok := model.NormalizeCompanionRole(req.Role); !ok || normReqRole != existing.Role {
				writeErr(w, http.StatusBadRequest, "session role mismatch")
				return
			}
		}
		role = existing.Role
		history = existing.Messages
	} else {
		normRole, ok := model.NormalizeCompanionRole(req.Role)
		if !ok {
			writeErr(w, http.StatusBadRequest, "role is required when creating a new session")
			return
		}
		role = normRole
	}

	brainCfg := s.store.GetBrainSettings()
	snap := s.collectCompanionSnapshot(role)

	replyRes, err := brain.GenerateCompanionReply(
		r.Context(),
		role,
		history,
		content,
		req.ContextTags,
		snap,
		brainCfg,
	)
	if err != nil {
		log.Printf("[companion] role=%s session=%s status=error err=%v", role, sessionID, err)
		switch {
		case errors.Is(err, brain.ErrLLMNotConfigured):
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": err.Error(),
				"code":  "llm_not_configured",
			})
		case errors.Is(err, brain.ErrLLMTimeout):
			writeJSON(w, http.StatusGatewayTimeout, map[string]string{
				"error": err.Error(),
				"code":  "llm_timeout",
			})
		case errors.Is(err, brain.ErrLLMUpstream):
			writeJSON(w, http.StatusBadGateway, map[string]string{
				"error": err.Error(),
				"code":  "llm_upstream_error",
			})
		default:
			writeErr(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	resp, err := s.store.SaveCompanionTurn(db.CompanionTurnInput{
		SessionID:        sessionID,
		Role:             role,
		UserContent:      content,
		ReplyContent:     replyRes.Reply,
		ReplySuggestions: replyRes.Suggestions,
		ReplyMeta:        replyRes.Meta,
		SessionTitle:     replyRes.SessionTitle,
		SessionSummary:   replyRes.Summary,
		TopicTag:         replyRes.TopicTag,
	})
	if err != nil {
		log.Printf("[companion] role=%s session=%s status=db_error err=%v", role, sessionID, err)
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	savedSID := ""
	if resp.Session != nil {
		savedSID = resp.Session.ID
	}
	log.Printf("[companion] role=%s session=%s model=%s latency_ms=%d tasks=%s goals=%s todos=%s projects=%s status=ok",
		role, savedSID, replyRes.ModelName, replyRes.LatencyMS,
		replyRes.Meta["context_tasks"], replyRes.Meta["context_goals"],
		replyRes.Meta["context_todos"], replyRes.Meta["context_projects"])

	writeJSON(w, http.StatusOK, resp)
}

// --- Growth Mentor Learning / Capability Goals CRUD ---

func (s *Server) handleListGrowthGoals(w http.ResponseWriter, r *http.Request) {
	goals, err := s.store.ListGrowthGoals()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"goals": goals})
}

func (s *Server) handleCreateGrowthGoal(w http.ResponseWriter, r *http.Request) {
	var req model.CreateGrowthGoalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	goal, err := s.store.CreateGrowthGoal(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, goal)
}

func (s *Server) handleUpdateGrowthGoal(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "goal id is required")
		return
	}
	var req model.UpdateGrowthGoalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	goal, err := s.store.UpdateGrowthGoal(id, req)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "goal not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, goal)
}

func (s *Server) handleDeleteGrowthGoal(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "goal id is required")
		return
	}
	err := s.store.DeleteGrowthGoal(id)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "goal not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}
