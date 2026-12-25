package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/model"
)

type DiagnosticReportInput struct {
	Source               string          `json:"source"`                 // android | mac | web
	Trigger              string          `json:"trigger"`                // manual | shake | task_card | screen_record | voice_live | voice_report | crash | auto
	Note                 string          `json:"note"`                   // optional user description
	AppVersion           string          `json:"app_version"`            // e.g. 0.11.0 (12)
	Device               string          `json:"device"`                 // e.g. Xiaomi / Android 16
	NodeID               string          `json:"node_id"`                // active remote node ID if any
	ScreenContext        string          `json:"screen_context"`         // e.g. DISPATCH | REMOTE_CONTROL | VOICE_LIVE | THREAD
	TaskID               string          `json:"task_id"`                // optional bound task ID
	SubTaskID            string          `json:"subtask_id"`             // optional bound subtask ID
	ScreenshotB64        string          `json:"screenshot_b64"`         // optional JPEG screenshot of exact client scene
	AppLogcat            string          `json:"app_logcat"`             // optional in-app process logcat tail
	RecordingDurationSec int             `json:"recording_duration_sec"` // optional screen recording duration in seconds
	CrashTrace           string          `json:"crash_trace"`            // optional uncaught stacktrace
	State                json.RawMessage `json:"state"`                  // current UI/stream state snapshot
	Events               json.RawMessage `json:"events"`                 // client ring-buffer breadcrumbs
}

type DiagSubTaskSnap struct {
	ID           string `json:"id"`
	NodeName     string `json:"node_name"`
	AgentTool    string `json:"agent_tool"`
	ExecutorType string `json:"executor_type"`
	Status       string `json:"status"`
	Summary      string `json:"summary,omitempty"`
	ExitCode     int    `json:"exit_code,omitempty"`
	RunLogTail   string `json:"run_log_tail,omitempty"`
}

type DiagTaskSnap struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	Status    string            `json:"status"`
	Kind      string            `json:"kind"`
	UpdatedAt int64             `json:"updated_at"`
	SubTasks  []DiagSubTaskSnap `json:"subtasks,omitempty"`
}

const (
	DiagStatusOpen       = "open"
	DiagStatusInProgress = "in_progress"
	DiagStatusFixed      = "fixed"
	DiagStatusWontFix    = "wont_fix"
	DiagStatusNeedsInfo  = "needs_info"
)

func normalizeFixStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "open", "pending", "new", "todo":
		return DiagStatusOpen, true
	case "in_progress", "in-progress", "fixing", "triaging", "processing":
		return DiagStatusInProgress, true
	case "fixed", "resolved", "done", "closed":
		return DiagStatusFixed, true
	case "wont_fix", "wont-fix", "wontfix", "ignored", "ignore", "invalid", "duplicate":
		return DiagStatusWontFix, true
	case "needs_info", "needs-info", "blocked", "need_info":
		return DiagStatusNeedsInfo, true
	default:
		return "", false
	}
}

func effectiveFixStatus(rep *StoredDiagnosticReport) string {
	if rep == nil {
		return DiagStatusOpen
	}
	if st, ok := normalizeFixStatus(rep.FixStatus); ok {
		return st
	}
	return DiagStatusOpen
}

func isResolvedFixStatus(st string) bool {
	return st == DiagStatusFixed || st == DiagStatusWontFix
}

func parseFixStatusFilter(raw string) (map[string]bool, bool) {
	q := strings.ToLower(strings.TrimSpace(raw))
	if q == "" || q == "all" {
		return nil, true
	}
	allowed := make(map[string]bool)
	for _, part := range strings.Split(q, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		switch p {
		case "unresolved", "pending", "active":
			allowed[DiagStatusOpen] = true
			allowed[DiagStatusInProgress] = true
			allowed[DiagStatusNeedsInfo] = true
		case "resolved":
			allowed[DiagStatusFixed] = true
			allowed[DiagStatusWontFix] = true
		default:
			st, ok := normalizeFixStatus(p)
			if !ok {
				return nil, false
			}
			allowed[st] = true
		}
	}
	if len(allowed) == 0 {
		return nil, true
	}
	return allowed, true
}

func writeDiagnosticReportAtomic(path string, rep StoredDiagnosticReport) error {
	rawOut, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := fmt.Sprintf("%s.tmp.%d", path, time.Now().UnixNano())
	if err := os.WriteFile(tmpPath, rawOut, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

type DiagnosticStatusUpdateInput struct {
	FixStatus string  `json:"fix_status"`
	Status    string  `json:"status"` // alias for fix_status
	FixNote   *string `json:"fix_note"`
	Note      *string `json:"note"` // alias for fix_note
	FixCommit *string `json:"fix_commit"`
	FixedBy   *string `json:"fixed_by"`
}

type StoredDiagnosticReport struct {
	ReportID             string          `json:"report_id"`
	ReceivedAt           int64           `json:"received_at"`
	ReceivedAtISO        string          `json:"received_at_iso"`
	ClientIP             string          `json:"client_ip"`
	Source               string          `json:"source"`
	Trigger              string          `json:"trigger"`
	Note                 string          `json:"note"`
	FixStatus            string          `json:"fix_status"`
	FixNote              string          `json:"fix_note,omitempty"`
	FixCommit            string          `json:"fix_commit,omitempty"`
	FixedBy              string          `json:"fixed_by,omitempty"`
	FixedAt              int64           `json:"fixed_at,omitempty"`
	FixedAtISO           string          `json:"fixed_at_iso,omitempty"`
	FixUpdatedAt         int64           `json:"fix_updated_at,omitempty"`
	FixUpdatedAtISO      string          `json:"fix_updated_at_iso,omitempty"`
	AppVersion           string          `json:"app_version"`
	Device               string          `json:"device"`
	NodeID               string          `json:"node_id"`
	ScreenContext        string          `json:"screen_context,omitempty"`
	TaskID               string          `json:"task_id,omitempty"`
	SubTaskID            string          `json:"subtask_id,omitempty"`
	HasScreenshot        bool            `json:"has_screenshot"`
	ScreenshotURL        string          `json:"screenshot_url,omitempty"`
	HasVideo             bool            `json:"has_video"`
	VideoURL             string          `json:"video_url,omitempty"`
	VideoSizeBytes       int64           `json:"video_size_bytes,omitempty"`
	RecordingDurationSec int             `json:"recording_duration_sec,omitempty"`
	AppLogcat            string          `json:"app_logcat,omitempty"`
	CrashTrace           string          `json:"crash_trace,omitempty"`
	State                json.RawMessage `json:"state,omitempty"`
	ClientEvents         json.RawMessage `json:"client_events,omitempty"`
	RecentTasks          []DiagTaskSnap  `json:"recent_tasks,omitempty"`
	DaemonAttached       bool            `json:"daemon_attached"`
	DaemonNodeID         string          `json:"daemon_node_id,omitempty"`
	DaemonDiag           json.RawMessage `json:"daemon_diag,omitempty"`
	DaemonError          string          `json:"daemon_error,omitempty"`
}

func (s *Server) diagnosticsDir() string {
	return filepath.Join(filepath.Dir(s.artifactsDir), "diagnostics")
}

func (s *Server) collectRecentTaskSnaps(focusTaskID, focusSubID string) []DiagTaskSnap {
	allTasks, err := s.store.ListTasks("agent", "all")
	if err != nil || len(allTasks) == 0 {
		return nil
	}
	var ordered []model.Task
	if focusTaskID != "" {
		for _, t := range allTasks {
			if t.ID == focusTaskID {
				ordered = append(ordered, t)
				break
			}
		}
	}
	for _, t := range allTasks {
		if len(ordered) >= 4 {
			break
		}
		if t.ID == focusTaskID {
			continue
		}
		ordered = append(ordered, t)
	}

	out := make([]DiagTaskSnap, 0, len(ordered))
	for _, t := range ordered {
		snap := DiagTaskSnap{
			ID:        t.ID,
			Title:     t.Title,
			Status:    t.Status,
			Kind:      t.Kind,
			UpdatedAt: t.UpdatedAt,
		}
		for _, st := range t.SubTasks {
			ss := DiagSubTaskSnap{
				ID:           st.ID,
				NodeName:     st.NodeName,
				AgentTool:    st.AgentTool,
				ExecutorType: st.ExecutorType,
				Status:       st.Status,
				Summary:      st.Summary,
			}
			needLog := st.ID == focusSubID || t.ID == focusTaskID || st.Status == "failed" || st.Status == "blocked" || st.Status == "pending_review"
			if needLog {
				if runs, rErr := s.store.ListRunsBySubTask(st.ID); rErr == nil && len(runs) > 0 {
					latest := runs[0]
					ss.ExitCode = latest.ExitCode
					logText := latest.LogText
					if len(logText) > 1800 {
						logText = "..." + logText[len(logText)-1800:]
					}
					ss.RunLogTail = logText
				}
			}
			snap.SubTasks = append(snap.SubTasks, ss)
		}
		out = append(out, snap)
	}
	return out
}

func (s *Server) handleSubmitDiagnosticReport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read diagnostic payload")
		return
	}
	var in DiagnosticReportInput
	if err := json.Unmarshal(body, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if in.Source == "" {
		in.Source = "android"
	}
	if in.Trigger == "" {
		in.Trigger = "manual"
	}

	now := time.Now()
	reportID := fmt.Sprintf("diag_%d_%s", now.Unix(), strings.ReplaceAll(uuid.NewString(), "-", "")[:6])
	clientIP := r.Header.Get("X-Real-IP")
	if clientIP == "" {
		clientIP = r.RemoteAddr
	}

	dir := s.diagnosticsDir()
	_ = os.MkdirAll(dir, 0o755)

	hasShot := false
	shotURL := ""
	if rawB64 := strings.TrimSpace(in.ScreenshotB64); rawB64 != "" {
		if idx := strings.Index(rawB64, ","); idx >= 0 && strings.HasPrefix(rawB64, "data:") {
			rawB64 = rawB64[idx+1:]
		}
		if imgBytes, decErr := base64.StdEncoding.DecodeString(rawB64); decErr == nil && len(imgBytes) > 0 {
			shotPath := filepath.Join(dir, reportID+".jpg")
			if os.WriteFile(shotPath, imgBytes, 0o600) == nil {
				hasShot = true
				shotURL = "/api/v1/diagnostics/" + reportID + "/screenshot"
			}
		}
	}

	// Pull live Mac daemon ring-buffer breadcrumbs for end-to-end timeline correlation
	daemonNodeID, daemonPayload, dErr := s.hub.RequestNodeDiag(in.NodeID, 2*time.Second)

	logcat := strings.TrimSpace(in.AppLogcat)
	if len(logcat) > 64*1024 {
		logcat = logcat[len(logcat)-64*1024:]
	}

	stored := StoredDiagnosticReport{
		ReportID:             reportID,
		ReceivedAt:           now.Unix(),
		ReceivedAtISO:        now.Format(time.RFC3339),
		ClientIP:             clientIP,
		Source:               in.Source,
		Trigger:              in.Trigger,
		Note:                 strings.TrimSpace(in.Note),
		FixStatus:            DiagStatusOpen,
		AppVersion:           in.AppVersion,
		Device:               in.Device,
		NodeID:               in.NodeID,
		ScreenContext:        strings.TrimSpace(in.ScreenContext),
		TaskID:               strings.TrimSpace(in.TaskID),
		SubTaskID:            strings.TrimSpace(in.SubTaskID),
		HasScreenshot:        hasShot,
		ScreenshotURL:        shotURL,
		RecordingDurationSec: in.RecordingDurationSec,
		AppLogcat:            logcat,
		CrashTrace:           in.CrashTrace,
		State:                in.State,
		ClientEvents:         in.Events,
		RecentTasks:          s.collectRecentTaskSnaps(strings.TrimSpace(in.TaskID), strings.TrimSpace(in.SubTaskID)),
		DaemonAttached:       dErr == nil && len(daemonPayload) > 0,
		DaemonNodeID:         daemonNodeID,
		DaemonDiag:           daemonPayload,
	}
	if dErr != nil {
		stored.DaemonError = dErr.Error()
	}

	outPath := filepath.Join(dir, reportID+".json")
	s.diagMu.Lock()
	writeErrVal := writeDiagnosticReportAtomic(outPath, stored)
	if writeErrVal == nil {
		pruneOldDiagnostics(dir, 50)
	}
	s.diagMu.Unlock()
	if writeErrVal != nil {
		writeErr(w, http.StatusInternalServerError, "failed to save diagnostic report")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"report_id":       reportID,
		"received_at":     stored.ReceivedAt,
		"fix_status":      stored.FixStatus,
		"has_screenshot":  hasShot,
		"daemon_attached": stored.DaemonAttached,
		"daemon_node_id":  stored.DaemonNodeID,
	})
}

func (s *Server) handleListDiagnosticReports(w http.ResponseWriter, r *http.Request) {
	limit := 5
	if q := r.URL.Query().Get("limit"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 && n <= 50 {
			limit = n
		}
	}
	full := r.URL.Query().Get("full") == "1" || limit == 1

	statusParam := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusParam == "" {
		statusParam = strings.TrimSpace(r.URL.Query().Get("fix_status"))
	}
	statusFilter, ok := parseFixStatusFilter(statusParam)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid status filter: expected open|in_progress|fixed|wont_fix|needs_info|unresolved|resolved|all")
		return
	}

	dir := s.diagnosticsDir()
	entries, err := os.ReadDir(dir)
	counts := map[string]int{
		DiagStatusOpen:       0,
		DiagStatusInProgress: 0,
		DiagStatusFixed:      0,
		DiagStatusWontFix:    0,
		DiagStatusNeedsInfo:  0,
		"total":              0,
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"reports": []any{}, "counts": counts})
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))

	out := make([]any, 0, limit)
	for _, name := range names {
		raw, rErr := os.ReadFile(filepath.Join(dir, name))
		if rErr != nil {
			continue
		}
		var rep StoredDiagnosticReport
		if json.Unmarshal(raw, &rep) != nil {
			continue
		}
		rep.FixStatus = effectiveFixStatus(&rep)
		counts[rep.FixStatus]++
		counts["total"]++

		if statusFilter != nil && !statusFilter[rep.FixStatus] {
			continue
		}
		if len(out) >= limit {
			continue
		}
		if full {
			out = append(out, rep)
		} else {
			item := map[string]any{
				"report_id":              rep.ReportID,
				"received_at_iso":        rep.ReceivedAtISO,
				"source":                 rep.Source,
				"trigger":                rep.Trigger,
				"screen_context":         rep.ScreenContext,
				"task_id":                rep.TaskID,
				"note":                   rep.Note,
				"fix_status":             rep.FixStatus,
				"app_version":            rep.AppVersion,
				"device":                 rep.Device,
				"has_screenshot":         rep.HasScreenshot,
				"has_video":              rep.HasVideo,
				"video_size_bytes":       rep.VideoSizeBytes,
				"recording_duration_sec": rep.RecordingDurationSec,
				"has_logcat":             rep.AppLogcat != "",
				"has_crash":              rep.CrashTrace != "",
				"daemon_attached":        rep.DaemonAttached,
			}
			if rep.FixNote != "" {
				item["fix_note"] = rep.FixNote
			}
			if rep.FixCommit != "" {
				item["fix_commit"] = rep.FixCommit
			}
			if rep.FixedBy != "" {
				item["fixed_by"] = rep.FixedBy
			}
			if rep.FixedAtISO != "" {
				item["fixed_at_iso"] = rep.FixedAtISO
			}
			if rep.FixUpdatedAtISO != "" {
				item["fix_updated_at_iso"] = rep.FixUpdatedAtISO
			}
			out = append(out, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": out, "counts": counts})
}

func (s *Server) handleGetDiagnosticReport(w http.ResponseWriter, r *http.Request) {
	id := filepath.Base(strings.TrimSpace(r.PathValue("id")))
	if id == "" || strings.Contains(id, "..") {
		writeErr(w, http.StatusBadRequest, "invalid report id")
		return
	}
	if !strings.HasSuffix(id, ".json") {
		id += ".json"
	}
	raw, err := os.ReadFile(filepath.Join(s.diagnosticsDir(), id))
	if err != nil {
		writeErr(w, http.StatusNotFound, "diagnostic report not found")
		return
	}
	var rep StoredDiagnosticReport
	if json.Unmarshal(raw, &rep) == nil {
		rep.FixStatus = effectiveFixStatus(&rep)
		writeJSON(w, http.StatusOK, rep)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleUpdateDiagnosticStatus(w http.ResponseWriter, r *http.Request) {
	id := filepath.Base(strings.TrimSpace(r.PathValue("id")))
	id = strings.TrimSuffix(id, ".json")
	if id == "" || id == "." || strings.Contains(id, "..") {
		writeErr(w, http.StatusBadRequest, "invalid report id")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read status payload")
		return
	}
	var in DiagnosticStatusUpdateInput
	if err := json.Unmarshal(body, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	rawStatus := strings.TrimSpace(in.FixStatus)
	if rawStatus == "" {
		rawStatus = strings.TrimSpace(in.Status)
	}
	if rawStatus == "" {
		writeErr(w, http.StatusBadRequest, "fix_status is required")
		return
	}
	normStatus, ok := normalizeFixStatus(rawStatus)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid fix_status: expected open|in_progress|fixed|wont_fix|needs_info")
		return
	}

	jsonPath := filepath.Join(s.diagnosticsDir(), id+".json")
	s.diagMu.Lock()
	defer s.diagMu.Unlock()

	rawJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "diagnostic report not found")
		return
	}
	var stored StoredDiagnosticReport
	if err := json.Unmarshal(rawJSON, &stored); err != nil {
		writeErr(w, http.StatusInternalServerError, "corrupted diagnostic report")
		return
	}

	now := time.Now()
	stored.FixStatus = normStatus
	stored.FixUpdatedAt = now.Unix()
	stored.FixUpdatedAtISO = now.Format(time.RFC3339)

	if in.FixNote != nil {
		stored.FixNote = strings.TrimSpace(*in.FixNote)
	} else if in.Note != nil {
		stored.FixNote = strings.TrimSpace(*in.Note)
	}
	if in.FixCommit != nil {
		stored.FixCommit = strings.TrimSpace(*in.FixCommit)
	}
	if in.FixedBy != nil {
		stored.FixedBy = strings.TrimSpace(*in.FixedBy)
	}

	if normStatus == DiagStatusFixed {
		stored.FixedAt = now.Unix()
		stored.FixedAtISO = now.Format(time.RFC3339)
	} else {
		stored.FixedAt = 0
		stored.FixedAtISO = ""
	}

	if err := writeDiagnosticReportAtomic(jsonPath, stored); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to update diagnostic status")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"report_id":          stored.ReportID,
		"fix_status":         stored.FixStatus,
		"fix_note":           stored.FixNote,
		"fix_commit":         stored.FixCommit,
		"fixed_by":           stored.FixedBy,
		"fixed_at":           stored.FixedAt,
		"fixed_at_iso":       stored.FixedAtISO,
		"fix_updated_at":     stored.FixUpdatedAt,
		"fix_updated_at_iso": stored.FixUpdatedAtISO,
	})
}

func (s *Server) handleGetDiagnosticScreenshot(w http.ResponseWriter, r *http.Request) {
	id := filepath.Base(strings.TrimSpace(r.PathValue("id")))
	id = strings.TrimSuffix(id, ".json")
	id = strings.TrimSuffix(id, ".jpg")
	if id == "" || strings.Contains(id, "..") {
		writeErr(w, http.StatusBadRequest, "invalid report id")
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.diagnosticsDir(), id+".jpg"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "screenshot not found")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleUploadDiagnosticVideo(w http.ResponseWriter, r *http.Request) {
	id := filepath.Base(strings.TrimSpace(r.PathValue("id")))
	id = strings.TrimSuffix(id, ".json")
	id = strings.TrimSuffix(id, ".mp4")
	if id == "" || strings.Contains(id, "..") {
		writeErr(w, http.StatusBadRequest, "invalid report id")
		return
	}
	dir := s.diagnosticsDir()
	jsonPath := filepath.Join(dir, id+".json")
	if _, err := os.Stat(jsonPath); err != nil {
		writeErr(w, http.StatusNotFound, "diagnostic report not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 24*1024*1024)
	videoBytes, err := io.ReadAll(r.Body)
	if err != nil || len(videoBytes) < 128 {
		writeErr(w, http.StatusBadRequest, "invalid or empty video payload")
		return
	}

	mp4Path := filepath.Join(dir, id+".mp4")
	if err := os.WriteFile(mp4Path, videoBytes, 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to save diagnostic video")
		return
	}

	s.diagMu.Lock()
	rawJSON, rErr := os.ReadFile(jsonPath)
	if rErr == nil {
		var stored StoredDiagnosticReport
		if json.Unmarshal(rawJSON, &stored) == nil {
			stored.FixStatus = effectiveFixStatus(&stored)
			stored.HasVideo = true
			stored.VideoURL = "/api/v1/diagnostics/" + id + "/video"
			stored.VideoSizeBytes = int64(len(videoBytes))
			if d := r.URL.Query().Get("duration"); d != "" {
				if sec, err := strconv.Atoi(d); err == nil && sec > 0 {
					stored.RecordingDurationSec = sec
				}
			}
			_ = writeDiagnosticReportAtomic(jsonPath, stored)
		}
	}
	s.diagMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"report_id":        id,
		"has_video":        true,
		"video_url":        "/api/v1/diagnostics/" + id + "/video",
		"video_size_bytes": len(videoBytes),
	})
}

func (s *Server) handleGetDiagnosticVideo(w http.ResponseWriter, r *http.Request) {
	id := filepath.Base(strings.TrimSpace(r.PathValue("id")))
	id = strings.TrimSuffix(id, ".json")
	id = strings.TrimSuffix(id, ".mp4")
	if id == "" || strings.Contains(id, "..") {
		writeErr(w, http.StatusBadRequest, "invalid report id")
		return
	}
	mp4Path := filepath.Join(s.diagnosticsDir(), id+".mp4")
	if st, err := os.Stat(mp4Path); err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "diagnostic video not found")
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, mp4Path)
}

func pruneOldDiagnostics(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return
	}
	sort.Strings(names)

	// Prefer pruning oldest resolved (fixed/wont_fix) reports first so unresolved issues are preserved.
	var resolved, unresolved []string
	for _, name := range names {
		raw, rErr := os.ReadFile(filepath.Join(dir, name))
		if rErr != nil {
			resolved = append(resolved, name)
			continue
		}
		var rep StoredDiagnosticReport
		if json.Unmarshal(raw, &rep) != nil {
			resolved = append(resolved, name)
			continue
		}
		if isResolvedFixStatus(effectiveFixStatus(&rep)) {
			resolved = append(resolved, name)
		} else {
			unresolved = append(unresolved, name)
		}
	}

	toRemove := len(names) - keep
	pruneOrder := append(resolved, unresolved...)
	if toRemove > len(pruneOrder) {
		toRemove = len(pruneOrder)
	}
	for _, old := range pruneOrder[:toRemove] {
		base := strings.TrimSuffix(old, ".json")
		_ = os.Remove(filepath.Join(dir, old))
		_ = os.Remove(filepath.Join(dir, base+".jpg"))
		_ = os.Remove(filepath.Join(dir, base+".mp4"))
	}
}
