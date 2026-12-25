package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/imchao9/visor/server/internal/db"
)

func (s *Server) handleRecordRemoteUsage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Events []db.RemoteUsageEvent `json:"events"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.Events) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recorded": 0})
		return
	}
	if err := s.store.RecordRemoteUsageBatch(req.Events); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recorded": len(req.Events)})
}

func (s *Server) handleGetRemoteUsage(w http.ResponseWriter, r *http.Request) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 90 {
			days = parsed
		}
	}
	summary, err := s.store.GetRemoteUsageSummary(days)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
