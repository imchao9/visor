package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/server/internal/notifier"
	"github.com/imchao9/visor/shared/protocol"
)

func (s *Server) registerBlockerRoutes() {
	// Primary paths required by API spec + /api/v1 aliases for consistency with existing clients
	s.mux.HandleFunc("GET /api/blockers", s.handleListBlockers)
	s.mux.HandleFunc("POST /api/blockers/{id}/resolve", s.handleResolveBlocker)
	s.mux.HandleFunc("GET /api/v1/blockers", s.handleListBlockers)
	s.mux.HandleFunc("POST /api/v1/blockers/{id}/resolve", s.handleResolveBlocker)

	// Blocker notification switch & test trigger
	s.mux.HandleFunc("GET /api/settings/notifications", s.handleGetNotificationSettings)
	s.mux.HandleFunc("PUT /api/settings/notifications", s.handleSaveNotificationSettings)
	s.mux.HandleFunc("POST /api/settings/notifications/test", s.handleTestNotification)
	s.mux.HandleFunc("GET /api/v1/settings/notifications", s.handleGetNotificationSettings)
	s.mux.HandleFunc("PUT /api/v1/settings/notifications", s.handleSaveNotificationSettings)
	s.mux.HandleFunc("POST /api/v1/settings/notifications/test", s.handleTestNotification)

	// Serve built-in Web / Desktop UI directly at GET / when available locally
	s.mux.HandleFunc("GET /{$}", s.handleWebConsole)
}

func (s *Server) handleListBlockers(w http.ResponseWriter, r *http.Request) {
	now := model.NowUnix()
	items, err := s.store.ListBlockers(now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []model.BlockerItem{}
	}
	writeJSON(w, http.StatusOK, model.BlockerListResponse{
		Blockers:    items,
		Count:       len(items),
		GeneratedAt: now,
	})
}

func (s *Server) handleResolveBlocker(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "blocker id is required")
		return
	}
	var req model.ResolveBlockerRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid resolve JSON")
			return
		}
	}

	kind, taskID, subTaskID, nodeID, err := s.store.ResolveBlocker(id, req.Note)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "blocker not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if subTaskID != "" {
		if st, sErr := s.store.GetSubTask(subTaskID); sErr == nil {
			s.hub.EnrichSubTask(&st)
			s.hub.BroadcastEvent(protocol.EventSubTaskUpdated, st.NodeID, st.TaskID, st.ID, st.LatestRunID, st)
		}
	}
	if taskID != "" {
		if task, tErr := s.store.GetTask(taskID); tErr == nil {
			s.hub.EnrichTask(&task)
			s.hub.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
		}
	}
	s.hub.BroadcastBlockerUpdate(nodeID, taskID, subTaskID, id)

	writeJSON(w, http.StatusOK, model.ResolveBlockerResponse{
		OK:         true,
		Resolved:   true,
		ID:         id,
		Kind:       kind,
		ResolvedAt: model.NowUnix(),
	})
}

func (s *Server) handleGetNotificationSettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.GetNotificationSettings()
	cfg.ServerNativeAvailable = notifier.IsNativeAvailable()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveNotificationSettings(w http.ResponseWriter, r *http.Request) {
	var req model.NotificationSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid notification settings JSON")
		return
	}
	saved, err := s.store.SaveNotificationSettings(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	saved.ServerNativeAvailable = notifier.IsNativeAvailable()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectName  string `json:"project_name,omitempty"`
		SessionTitle string `json:"session_title,omitempty"`
		Reason       string `json:"reason,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	n := s.hub.Notifier()
	if n == nil {
		writeErr(w, http.StatusServiceUnavailable, "notifier not initialized")
		return
	}
	if err := n.SendTest(req.ProjectName, req.SessionTitle, req.Reason); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                      true,
		"sent":                    true,
		"server_native_available": notifier.IsNativeAvailable(),
	})
}

func (s *Server) handleWebConsole(w http.ResponseWriter, r *http.Request) {
	candidates := []string{
		strings.TrimSpace(os.Getenv("VISOR_WEB_UI_PATH")),
		filepath.Join("mac-client", "ui", "index.html"),
		filepath.Join("..", "mac-client", "ui", "index.html"),
		filepath.Join("..", "..", "mac-client", "ui", "index.html"),
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "ui", "index.html"),
			filepath.Join(dir, "mac-client", "ui", "index.html"),
			filepath.Join(dir, "..", "mac-client", "ui", "index.html"),
		)
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, p)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "visor-server",
		"status":  "ok",
		"hint":    "Web UI file mac-client/ui/index.html not found relative to server cwd",
	})
}
