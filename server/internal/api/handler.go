package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/brain"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type Server struct {
	store        *db.Store
	hub          *hub.Hub
	artifactsDir string
	apiKey       string
	mux          *http.ServeMux

	transferMu    sync.Mutex
	transferLimit int64
	agySumMu      sync.RWMutex
	agySumCache   map[string]protocol.AgyConvSummary
	diagMu        sync.Mutex
	todoRunnerMu  sync.Mutex
	bindLimiter   *ipRateLimiter
}

func NewServer(store *db.Store, h *hub.Hub, artifactsDir string) *Server {
	return NewServerWithAuth(store, h, artifactsDir, "")
}

func NewServerWithAuth(store *db.Store, h *hub.Hub, artifactsDir, apiKey string) *Server {
	s := &Server{
		store:         store,
		transferLimit: protocol.MaxTransferFileBytes,
		hub:           h,
		artifactsDir:  artifactsDir,
		apiKey:        strings.TrimSpace(apiKey),
		mux:           http.NewServeMux(),
		agySumCache:   make(map[string]protocol.AgyConvSummary),
		bindLimiter:   newIPRateLimiter(),
	}
	if h != nil {
		h.SetRunCompletedHook(s.handleRunCompletedForTodoRunner)
	}
	s.registerRoutes()
	if store != nil {
		s.startTransferCleanup()
	}
	return s
}

func (s *Server) Handler() http.Handler {
	return corsMiddleware(s.recoverAndErrorMiddleware(s.authMiddleware(s.mux)))
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.apiKey == "" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		// Public/node-authenticated endpoints:
		// - /api/v1/health (status probe)
		// - /api/v1/nodes/pair, /api/v1/nodes/register (Mac host pairing / self-registration)
		// - /api/v1/clients/bind (protected by one-time 6-digit bind code + rate limit)
		// - /api/v1/node/* (protected by per-node SHA-256 token)
		// - /ws/node (protected by per-node SHA-256 token)
		p := r.URL.Path
		if p == "/" || p == "/api/v1/health" || p == "/api/v1/nodes/pair" || p == "/api/v1/nodes/register" ||
			p == "/api/v1/clients/bind" || p == "/ws/node" || p == "/ws/node-relay" ||
			p == "/api/v1/node/bind-codes" || p == "/api/v1/node/clients" ||
			strings.HasPrefix(p, "/api/v1/node/clients/") ||
			strings.HasPrefix(p, "/api/v1/node/attachments/") ||
			strings.HasPrefix(p, "/api/v1/node/clipboard/") ||
			p == "/api/v1/node/clipboard" || p == "/api/v1/node/transfers" || strings.HasPrefix(p, "/api/v1/node/transfers/") ||
			p == "/api/v1/releases/android/latest" || p == "/download" || strings.HasPrefix(p, "/releases/") {
			next.ServeHTTP(w, r)
			return
		}
		provided := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
		if provided == "" {
			provided = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if provided == s.apiKey {
			next.ServeHTTP(w, r.WithContext(withAuthPrincipal(r.Context(), authPrincipal{isAdmin: true})))
			return
		}
		if strings.HasPrefix(provided, "visor_cli_") {
			allowed, err := s.store.AllowedNodesForClientToken(provided)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "auth lookup failed")
				return
			}
			if len(allowed) == 0 {
				writeErr(w, http.StatusUnauthorized, "unauthorized: client authorization revoked or invalid")
				return
			}
			// Admin-only server management endpoints remain restricted to global admin key
			if p == "/api/v1/pair-codes" ||
				(r.Method == http.MethodPut && strings.HasPrefix(p, "/api/v1/settings/")) ||
				p == "/api/v1/diagnostics/server-errors" {
				writeErr(w, http.StatusForbidden, "forbidden: admin access required")
				return
			}
			// Centralized node isolation: a bound mobile client may ONLY access its bound Mac node(s)
			if nodeID := extractNodeIDFromPath(p); nodeID != "" && !allowed[nodeID] {
				writeErr(w, http.StatusForbidden, "forbidden: device not authorized for this node")
				return
			}
			next.ServeHTTP(w, r.WithContext(withAuthPrincipal(r.Context(), authPrincipal{
				isAdmin:      false,
				allowedNodes: allowed,
			})))
			return
		}
		writeErr(w, http.StatusUnauthorized, "unauthorized: invalid or missing Visor API key")
		return
	})
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/stats/usage", s.handleGetUsageStats)

	// Pairing & Nodes
	s.mux.HandleFunc("POST /api/v1/pair-codes", s.handleCreatePairCode)
	s.mux.HandleFunc("POST /api/v1/nodes/pair", s.handlePairNode)
	s.mux.HandleFunc("POST /api/v1/nodes/register", s.handleRegisterNodeOpen)
	s.mux.HandleFunc("POST /api/v1/node/bind-codes", s.handleCreateClientBindCode)
	s.mux.HandleFunc("GET /api/v1/node/clients", s.handleListNodeClients)
	s.mux.HandleFunc("DELETE /api/v1/node/clients/{id}", s.handleRevokeNodeClient)
	s.mux.HandleFunc("POST /api/v1/clients/bind", s.handleRedeemClientBindCode)
	s.mux.HandleFunc("GET /api/v1/nodes", s.handleListNodes)
	s.mux.HandleFunc("GET /api/v1/nodes/{id}", s.handleGetNode)
	s.mux.HandleFunc("GET /api/v1/nodes/{id}/antigravity/conversations/{convId}", s.handleGetAgyConvDetail)
	s.mux.HandleFunc("PUT /api/v1/nodes/{id}/antigravity/conversations/{convId}/status", s.handleUpdateAgyConvStatus)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/antigravity/conversations/{convId}/summary", s.handleSummarizeAgyConv)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/antigravity/conversations/{convId}/messages", s.handleSendAgyConvMessage)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/antigravity/conversations/{convId}/answer", s.handleAnswerAgyConv)

	// Remote control & Computer Use endpoints
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/screen", s.handleNodeScreenCapture)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/input", s.handleNodeRemoteInput)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/term", s.handleNodeRemoteTerm)

	// Clipboard history and node synchronization
	s.registerTransferRoutes()
	s.mux.HandleFunc("GET /api/v1/clipboard", s.handleListClipboard)
	s.mux.HandleFunc("POST /api/v1/clipboard", s.handlePushClipboard)
	s.mux.HandleFunc("DELETE /api/v1/clipboard/{id}", s.handleDeleteClipboardItem)
	s.mux.HandleFunc("DELETE /api/v1/clipboard", s.handleClearClipboard)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/clipboard/pull", s.handlePullNodeClipboard)
	s.mux.HandleFunc("GET /api/v1/node/clipboard/{id}/image", s.handleNodeDownloadClipboardImage)

	// Sub-thread messaging
	s.mux.HandleFunc("GET /api/v1/nodes/{id}/messages", s.handleListMessages)
	s.mux.HandleFunc("POST /api/v1/nodes/{id}/messages", s.handleSendMessage)

	// Tasks & SubTasks & Runs
	s.mux.HandleFunc("GET /api/v1/tasks", s.handleListTasks)
	s.mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	s.mux.HandleFunc("POST /api/v1/tasks/cleanup", s.handleCleanupTasks)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/conversation", s.handleResolveTaskConversation)
	s.mux.HandleFunc("PATCH /api/v1/tasks/{id}", s.handleUpdateManualTask)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/execute", s.handleExecuteTodo)
	s.mux.HandleFunc("DELETE /api/v1/tasks/{id}", s.handleDeleteTask)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/confirm", s.handleConfirmTask)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/cancel", s.handleCancelTask)

	s.mux.HandleFunc("GET /api/v1/subtasks/{id}/runs", s.handleListRuns)
	s.mux.HandleFunc("POST /api/v1/subtasks/{id}/retry", s.handleRetrySubTask)
	s.mux.HandleFunc("POST /api/v1/subtasks/{id}/review", s.handleReviewSubTask)

	// Master Controller natural-language command & AI Brain settings
	s.mux.HandleFunc("POST /api/v1/attachments", s.handleUploadAttachment)
	s.mux.HandleFunc("POST /api/v1/attachments/workspace-open", s.handleOpenWorkspaceAttachment)
	s.mux.HandleFunc("GET /api/v1/attachments/{id}/meta", s.handleGetAttachmentMeta)
	s.mux.HandleFunc("GET /api/v1/attachments/{id}/content", s.handleGetAttachmentContent)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/attachments", s.handleCreateTaskAttachment)
	s.mux.HandleFunc("GET /api/v1/node/attachments/{id}", s.handleNodeDownloadAttachment)
	s.mux.HandleFunc("POST /api/v1/controller/command", s.handleControllerCommand)
	s.mux.HandleFunc("POST /api/v1/controller/optimize-prompt", s.handleOptimizePrompt)
	s.mux.HandleFunc("POST /api/v1/asr/transcribe", s.handleASRTranscribe)
	s.mux.HandleFunc("GET /api/v1/reports/nodes", s.handleNodeReports)
	s.mux.HandleFunc("GET /api/v1/projects/overview", s.handleProjectsOverview)
	s.mux.HandleFunc("GET /api/v1/projects/detail", s.handleProjectDetail)
	s.mux.HandleFunc("GET /api/v1/projects/todo-runner", s.handleGetProjectTodoRunners)
	s.mux.HandleFunc("POST /api/v1/projects/todo-runner/start", s.handleStartProjectTodoRunner)
	s.mux.HandleFunc("POST /api/v1/projects/todo-runner/stop", s.handleStopProjectTodoRunner)
	s.mux.HandleFunc("GET /api/v1/settings/brain", s.handleGetBrainSettings)
	s.mux.HandleFunc("PUT /api/v1/settings/brain", s.handleSaveBrainSettings)
	s.mux.HandleFunc("GET /api/v1/settings/screenshot-policy", s.handleGetScreenshotPolicy)
	s.mux.HandleFunc("PUT /api/v1/settings/screenshot-policy", s.handleSaveScreenshotPolicy)
	s.mux.HandleFunc("GET /api/v1/settings/dispatch-policy", s.handleGetDispatchPolicy)
	s.mux.HandleFunc("PUT /api/v1/settings/dispatch-policy", s.handleSaveDispatchPolicy)

	// Interactive Tool Permission Approvals (DeskFleet-inspired)
	s.mux.HandleFunc("GET /api/v1/approvals", s.handleListApprovals)
	s.mux.HandleFunc("POST /api/v1/approvals/{id}/decide", s.handleDecideApproval)

	// Blocker aggregation, resolve, notification settings & web UI
	s.registerBlockerRoutes()
	s.mux.HandleFunc("GET /api/v1/attention", s.handleGetAttention)

	// Real Companion (Growth Mentor & Assistant) + Learning/Growth Goals
	s.mux.HandleFunc("GET /api/v1/companions/mentor/goals", s.handleListGrowthGoals)
	s.mux.HandleFunc("POST /api/v1/companions/mentor/goals", s.handleCreateGrowthGoal)
	s.mux.HandleFunc("PATCH /api/v1/companions/mentor/goals/{id}", s.handleUpdateGrowthGoal)
	s.mux.HandleFunc("DELETE /api/v1/companions/mentor/goals/{id}", s.handleDeleteGrowthGoal)
	s.mux.HandleFunc("GET /api/v1/companions/{role}/context", s.handleGetCompanionContext)
	s.mux.HandleFunc("GET /api/v1/companions/{role}/sessions", s.handleListCompanionSessions)
	s.mux.HandleFunc("POST /api/v1/companions/{role}/sessions", s.handleCreateCompanionSession)
	s.mux.HandleFunc("POST /api/v1/companions/{role}/messages", s.handleSendCompanionMessageByRole)
	s.mux.HandleFunc("DELETE /api/v1/companions/sessions/{sessionId}", s.handleDeleteCompanionSession)
	s.mux.HandleFunc("GET /api/v1/companions/sessions/{sessionId}/messages", s.handleListCompanionMessages)
	s.mux.HandleFunc("POST /api/v1/companions/sessions/{sessionId}/messages", s.handleSendCompanionMessageBySession)

	// UDP / WebRTC ICE servers (STUN + optional self-hosted coturn TURN)
	s.mux.HandleFunc("GET /api/v1/rtc/ice-servers", s.handleGetICEServers)

	// Privacy-safe Remote Control High-Frequency Usage Telemetry & Gesture Insights
	s.mux.HandleFunc("POST /api/v1/telemetry/remote-usage", s.handleRecordRemoteUsage)
	s.mux.HandleFunc("GET /api/v1/telemetry/remote-usage", s.handleGetRemoteUsage)

	// Remote Diagnostics & Client Blackbox Upload (Screenshot + MP4 Screen Recording + Logs)
	s.mux.HandleFunc("POST /api/v1/diagnostics/report", s.handleSubmitDiagnosticReport)
	s.mux.HandleFunc("GET /api/v1/diagnostics/latest", s.handleListDiagnosticReports)
	s.mux.HandleFunc("GET /api/v1/diagnostics/server-errors", s.handleListServerErrors)
	s.mux.HandleFunc("GET /api/v1/diagnostics/{id}", s.handleGetDiagnosticReport)
	s.mux.HandleFunc("PATCH /api/v1/diagnostics/{id}", s.handleUpdateDiagnosticStatus)
	s.mux.HandleFunc("PATCH /api/v1/diagnostics/{id}/status", s.handleUpdateDiagnosticStatus)
	s.mux.HandleFunc("POST /api/v1/diagnostics/{id}/status", s.handleUpdateDiagnosticStatus)
	s.mux.HandleFunc("GET /api/v1/diagnostics/{id}/screenshot", s.handleGetDiagnosticScreenshot)
	s.mux.HandleFunc("POST /api/v1/diagnostics/{id}/video", s.handleUploadDiagnosticVideo)
	s.mux.HandleFunc("GET /api/v1/diagnostics/{id}/video", s.handleGetDiagnosticVideo)

	// WebSockets
	s.mux.HandleFunc("GET /ws/node", s.hub.ServeNodeWS)
	s.mux.HandleFunc("GET /ws/node-relay", s.hub.ServeRelayHostWS)
	s.mux.HandleFunc("GET /ws/relay", s.handleRelayViewerWS)
	s.mux.HandleFunc("GET /ws/app", func(w http.ResponseWriter, r *http.Request) {
		s.hub.ServeScopedAppWS(w, r, principalFromRequest(r).allowedNodes)
	})

	// Static artifacts & Android OTA releases
	fs := http.FileServer(http.Dir(s.artifactsDir))
	s.mux.Handle("GET /artifacts/", http.StripPrefix("/artifacts/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := filepath.Clean("/" + r.URL.Path)
		first, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		if strings.EqualFold(first, "transfers") {
			http.NotFound(w, r)
			return
		}
		fs.ServeHTTP(w, r)
	})))
	s.mux.HandleFunc("GET /artifacts/clipboard/", http.NotFound)
	s.mux.HandleFunc("GET /artifacts/clipboard/{file}", s.handleAppDownloadClipboardImage)
	s.mux.HandleFunc("GET /api/v1/releases/android/latest", s.handleLatestAndroidRelease)
	s.mux.HandleFunc("GET /releases/{file}", s.handleDownloadReleaseFile)
	s.mux.HandleFunc("GET /download", s.handleDownloadLandingPage)
}

func (s *Server) handleRelayViewerWS(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	if nodeID == "" {
		writeErr(w, http.StatusBadRequest, "missing node_id")
		return
	}
	if !principalFromRequest(r).canAccessNode(nodeID) {
		writeErr(w, http.StatusForbidden, "forbidden: device not authorized for this node")
		return
	}
	s.hub.ServeRelayViewerWS(w, r)
}

func (s *Server) releasesDir() string {
	return filepath.Join(filepath.Dir(s.artifactsDir), "releases")
}

func (s *Server) handleLatestAndroidRelease(w http.ResponseWriter, r *http.Request) {
	manifestPath := filepath.Join(s.releasesDir(), "android-latest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no android release published yet")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleDownloadReleaseFile(w http.ResponseWriter, r *http.Request) {
	file := filepath.Base(strings.TrimSpace(r.PathValue("file")))
	if file == "" || file == "." || strings.Contains(file, "..") {
		writeErr(w, http.StatusBadRequest, "invalid filename")
		return
	}
	fullPath := filepath.Join(s.releasesDir(), file)
	if st, err := os.Stat(fullPath); err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "release file not found")
		return
	}
	if strings.HasSuffix(strings.ToLower(file), ".apk") {
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, file))
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleDownloadLandingPage(w http.ResponseWriter, r *http.Request) {
	var meta struct {
		VersionCode int    `json:"version_code"`
		VersionName string `json:"version_name"`
		Notes       string `json:"notes"`
		SizeBytes   int64  `json:"size_bytes"`
		DownloadURL string `json:"download_url"`
	}
	if raw, err := os.ReadFile(filepath.Join(s.releasesDir(), "android-latest.json")); err == nil {
		_ = json.Unmarshal(raw, &meta)
	}
	if meta.VersionName == "" {
		meta.VersionName = "latest"
	}
	sizeMB := ""
	if meta.SizeBytes > 0 {
		sizeMB = fmt.Sprintf(" · %.1f MB", float64(meta.SizeBytes)/(1024.0*1024.0))
	}
	dlPath := "/visor/releases/visor-latest.apk"
	if strings.HasPrefix(meta.DownloadURL, "/releases/") {
		dlPath = "/visor" + meta.DownloadURL
	}
	html := fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1" />
<title>下载 灵镜 Visor</title>
<style>
  body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;background:#f7f6f3;color:#151619;display:flex;min-height:100vh;align-items:center;justify-content:center;padding:24px;box-sizing:border-box}
  .card{width:100%%;max-width:400px;background:#fff;border:1px solid #e9e6df;border-radius:24px;padding:30px 24px;text-align:center;box-shadow:0 10px 30px rgba(0,0,0,.04)}
  .badge{display:inline-block;background:#fceee8;color:#e85d2a;font-size:12px;font-weight:600;padding:4px 12px;border-radius:999px;margin-bottom:14px}
  h1{margin:0 0 8px;font-size:24px;font-weight:700}
  .ver{font-size:13px;color:#63656e;margin-bottom:18px}
  .notes{text-align:left;background:#f7f6f3;border-radius:14px;padding:12px 14px;font-size:13px;line-height:1.6;color:#3f4149;margin-bottom:22px;white-space:pre-line}
  .btn{display:block;width:100%%;box-sizing:border-box;background:#e85d2a;color:#fff;text-decoration:none;font-size:16px;font-weight:600;padding:14px 18px;border-radius:999px}
  .tip{margin-top:14px;font-size:12px;color:#9b9da6;line-height:1.5}
</style>
</head>
<body>
  <div class="card">
    <div class="badge">Android 客户端</div>
    <h1>灵镜 Visor</h1>
    <div class="ver">v%s · 第 %d 版%s</div>
    %s
    <a class="btn" href="%s">立即下载并安装 APK</a>
    <div class="tip">微信内如无法直接下载，请点右上角「···」选择在浏览器中打开。<br/>安装后可在「我的 → 检查更新」内直接一键在线更新。</div>
  </div>
</body>
</html>`,
		meta.VersionName, meta.VersionCode, sizeMB,
		func() string {
			if strings.TrimSpace(meta.Notes) == "" {
				return ""
			}
			return `<div class="notes">` + strings.ReplaceAll(meta.Notes, "<", "&lt;") + `</div>`
		}(),
		dlPath,
	)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(html))
}

var (
	ServerVersion = "1.1.0"
	ServerBuild   = "2"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	nodes, _ := s.store.ListNodes()
	onlineCount := 0
	for _, n := range nodes {
		if n.Status != protocol.NodeStatusOffline {
			onlineCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"service":         "visor-server",
		"version":         ServerVersion,
		"build":           ServerBuild,
		"version_display": fmt.Sprintf("v%s · 第%s版", ServerVersion, ServerBuild),
		"server_time":     model.NowUnix(),
		"nodes_total":     len(nodes),
		"nodes_online":    onlineCount,
	})
}

func (s *Server) handleCreatePairCode(w http.ResponseWriter, r *http.Request) {
	pc, err := s.store.CreatePairCode(15 * time.Minute)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, pc)
}

func (s *Server) handlePairNode(w http.ResponseWriter, r *http.Request) {
	var req model.PairNodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	resp, err := s.store.RedeemPairCode(req)
	if errors.Is(err, db.ErrInvalidCode) {
		writeErr(w, http.StatusUnauthorized, "配对码无效或已过期")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastEvent(protocol.EventNodeUpdated, resp.NodeID, "", "", "", resp.Node)
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	tag := strings.TrimSpace(r.URL.Query().Get("capability"))
	var (
		nodes []model.Node
		err   error
	)
	if tag != "" {
		nodes, err = s.store.ListNodesByCapability(tag)
	} else {
		nodes, err = s.store.ListNodes()
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichNodes(nodes)
	principal := principalFromRequest(r)
	if !principal.isAdmin {
		filtered := make([]model.Node, 0, len(nodes))
		for _, n := range nodes {
			if principal.canAccessNode(n.ID) {
				filtered = append(filtered, n)
			}
		}
		nodes = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	n, err := s.store.GetNode(nodeID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichNode(&n)
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) handleGetAgyConvDetail(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	convID := r.PathValue("convId")
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	fromStart := r.URL.Query().Get("from_start") == "1" || strings.EqualFold(r.URL.Query().Get("from_start"), "true")
	detail, err := s.hub.RequestAgyConvDetailPaged(nodeID, protocol.AgyConvDetailReqPayload{
		ConversationID: convID,
		Offset:         offset,
		Limit:          limit,
		FromStart:      fromStart,
	}, 6*time.Second)
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线")
		return
	}
	if err != nil {
		low := strings.ToLower(err.Error())
		switch {
		case strings.Contains(low, "not found"), strings.Contains(low, "not_found"):
			writeErr(w, http.StatusNotFound, err.Error())
		case strings.Contains(low, "invalid"):
			writeErr(w, http.StatusBadRequest, err.Error())
		case strings.Contains(low, "timeout"):
			writeErr(w, http.StatusGatewayTimeout, err.Error())
		default:
			writeErr(w, http.StatusBadGateway, err.Error())
		}
		return
	}
	cacheKey := convID + ":" + strconv.Itoa(detail.StepCount)
	s.agySumMu.RLock()
	if cached, ok := s.agySumCache[cacheKey]; ok {
		cp := cached
		detail.Summary = &cp
	}
	s.agySumMu.RUnlock()
	detail.ManualStatus = s.hub.ResolveLocalAgentManualStatus(nodeID, convID, detail.Status, detail.StepCount, detail.UpdatedAt)
	if detail.ManualStatus == "done" || detail.ManualStatus == "archived" {
		detail.IsBlocked = false
		detail.BlockedReason = ""
		detail.ActionRequired = ""
		detail.PendingQuestions = nil
	}
	detail.CheckpointText = "" // keep mobile payload lightweight
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdateAgyConvStatus(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimSpace(r.PathValue("id"))
	convID := strings.TrimSpace(r.PathValue("convId"))
	if nodeID == "" || convID == "" {
		writeErr(w, http.StatusBadRequest, "node_id 和 conversation_id 不能为空")
		return
	}
	var req struct {
		Status    string `json:"status"`
		StepCount int    `json:"step_count"`
		UpdatedAt int64  `json:"updated_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	norm, err := s.hub.SetLocalAgentManualStatus(nodeID, convID, req.Status, req.StepCount, req.UpdatedAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"node_id":         nodeID,
		"conversation_id": convID,
		"manual_status":   norm,
	})
}

func (s *Server) handleSummarizeAgyConv(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	convID := r.PathValue("convId")
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"

	detail, err := s.hub.RequestAgyConvDetail(nodeID, convID, 6*time.Second)
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	cacheKey := convID + ":" + strconv.Itoa(detail.StepCount)
	if !force {
		s.agySumMu.RLock()
		if cached, ok := s.agySumCache[cacheKey]; ok {
			s.agySumMu.RUnlock()
			writeJSON(w, http.StatusOK, cached)
			return
		}
		s.agySumMu.RUnlock()
	}

	brainCfg := s.store.GetBrainSettings()
	summary := brain.GenerateAgySessionSummary(r.Context(), detail, brainCfg)

	s.agySumMu.Lock()
	if len(s.agySumCache) > 80 {
		s.agySumCache = make(map[string]protocol.AgyConvSummary)
	}
	s.agySumCache[cacheKey] = summary
	s.agySumMu.Unlock()

	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleSendAgyConvMessage(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimSpace(r.PathValue("id"))
	convID := strings.TrimSpace(r.PathValue("convId"))
	if nodeID == "" || convID == "" {
		writeErr(w, http.StatusBadRequest, "node_id and conversation_id are required")
		return
	}
	var req struct {
		Model         string             `json:"model,omitempty"`
		Effort        string             `json:"effort,omitempty"`
		Mode          string             `json:"mode,omitempty"`
		Content       string             `json:"content"`
		Title         string             `json:"title,omitempty"`
		ProjectID     string             `json:"project_id,omitempty"`
		ProjectName   string             `json:"project_name,omitempty"`
		WorkingDir    string             `json:"working_dir,omitempty"`
		AttachmentIDs []string           `json:"attachment_ids,omitempty"`
		Attachments   []model.Attachment `json:"attachments,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	atts := s.resolveAttachments(req.AttachmentIDs, req.Attachments)
	content := strings.TrimSpace(req.Content)
	if content == "" && len(atts) == 0 {
		writeErr(w, http.StatusBadRequest, "content or attachments is required")
		return
	}
	if content == "" && len(atts) > 0 {
		content = fmt.Sprintf("发送了 %d 张图片，请结合图片继续分析或处理。", len(atts))
	}
	node, err := s.store.GetNode(nodeID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.hub.IsNodeOnline(nodeID) {
		writeErr(w, http.StatusConflict, "目标节点当前离线，请确保 Mac 在线后重试")
		return
	}

	agentTool := protocol.ToolAntigravity
	resumeConvID := convID
	switch {
	case strings.HasPrefix(convID, "codex_"):
		agentTool = protocol.ToolCodex
		// Preserve codex_<uuid> so daemon runs `codex exec resume <uuid>` instead of starting a blank session.
		resumeConvID = convID
	case strings.HasPrefix(convID, "cli_codex_"):
		agentTool = protocol.ToolCodex
		resumeConvID = ""
	case strings.HasPrefix(convID, "claude_"):
		agentTool = protocol.ToolClaude
		// Preserve claude_<uuid> so daemon runs `claude --resume <uuid>`.
		resumeConvID = convID
	case strings.HasPrefix(convID, "cli_claude_"):
		agentTool = protocol.ToolClaude
		resumeConvID = ""
	case strings.HasPrefix(convID, protocol.OMPConversationPrefix):
		agentTool = protocol.ToolOMP
	case strings.HasPrefix(convID, "muse_"):
		agentTool = protocol.ToolMuse
		// Preserve muse_<uuid> so daemon runs `muse exec --session-id <uuid>`.
		resumeConvID = convID
	case strings.HasPrefix(convID, "cli_muse_"):
		agentTool = protocol.ToolMuse
		resumeConvID = ""
	case strings.HasPrefix(convID, "cli_"):
		resumeConvID = ""
	}
	hasAgyApp := false
	for _, capName := range node.Capabilities {
		if strings.EqualFold(strings.TrimSpace(capName), "antigravity-app") {
			hasAgyApp = true
			break
		}
	}
	execType := protocol.ExecutorCLI
	targetApp := ""
	var isAgyCLI bool
	// Heartbeats can omit an older CLI session that still has a persisted binding.
	agents := s.collectSessionCandidates(nodeID)
	for _, agent := range agents {
		if agent.ID == resumeConvID && agent.Agent == protocol.ToolOMP && req.WorkingDir == "" {
			req.WorkingDir = agent.ProjectPath
		}
		if agent.ID == resumeConvID && agent.Agent == protocol.ToolAntigravity && (agent.Transport == "acp" || agent.Transport == "cli") {
			isAgyCLI = true
			if req.WorkingDir == "" {
				req.WorkingDir = agent.ProjectPath
			}
			break
		}
	}

	if agentTool == protocol.ToolAntigravity && hasAgyApp && resumeConvID != "" && !isAgyCLI {
		execType = protocol.ExecutorDesktop
		targetApp = "Antigravity"
	}
	rawTitle := strings.TrimSpace(req.Title)
	rawTitle = strings.TrimPrefix(rawTitle, "继续会话：")
	rawTitle = strings.TrimPrefix(rawTitle, "继续会话:")
	cleanRes := protocol.CleanTaskTitle(rawTitle, content, strings.TrimSpace(req.ProjectName), strings.TrimSpace(req.WorkingDir))
	title := strings.TrimSpace(cleanRes.CleanTitle)
	if title == "" {
		runes := []rune(content)
		if len(runes) > 36 {
			title = string(runes[:36]) + "…"
		} else {
			title = content
		}
	}

	explicitReuse := &protocol.SessionReuseDecision{
		Mode:         protocol.SessionModeExplicit,
		Reused:       resumeConvID != "",
		SessionID:    resumeConvID,
		SessionTitle: title,
		Agent:        agentTool,
		ProjectID:    strings.TrimSpace(req.ProjectID),
		Score:        1.0,
		Label:        formatReusedSessionLabel(title, convID),
		Reason:       "IDE 对话追问显式复用当前会话",
	}
	if resumeConvID == "" {
		explicitReuse.Mode = protocol.SessionModeNew
		explicitReuse.Reused = false
		explicitReuse.Label = "新建会话"
	}

	task, err := s.store.CreateTask(model.CreateTaskRequest{
		Title:           title,
		Description:     content,
		Kind:            protocol.TaskKindSingleAgent,
		ExecutorType:    execType,
		AgentTool:       agentTool,
		TargetApp:       targetApp,
		ProjectID:       strings.TrimSpace(req.ProjectID),
		ConversationID:  resumeConvID,
		SessionReuse:    explicitReuse,
		WorkingDir:      strings.TrimSpace(req.WorkingDir),
		RequiresConfirm: false,
		SourceLabel:     "IDE 对话追问",
		NodeIDs:         []string{nodeID},
		Attachments:     atts,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	s.hub.SetTaskAgyOptions(task.ID, req.Model, req.Effort, req.Mode)
	updated, dispatchErrs, dErr := s.hub.DispatchTask(task.ID)
	if updated.ID != "" {
		task = updated
	}
	if dErr != nil {
		writeErr(w, http.StatusInternalServerError, dErr.Error())
		return
	}
	if len(dispatchErrs) > 0 {
		for _, msg := range dispatchErrs {
			writeErr(w, http.StatusConflict, msg)
			return
		}
	}
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":              true,
		"conversation_id": convID,
		"task":            task,
		"sent_at":         model.NowUnix(),
	})
}

func (s *Server) handleAnswerAgyConv(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimSpace(r.PathValue("id"))
	convID := strings.TrimSpace(r.PathValue("convId"))
	if nodeID == "" || convID == "" {
		writeErr(w, http.StatusBadRequest, "node_id and conversation_id are required")
		return
	}
	var req struct {
		Agent       string                           `json:"agent,omitempty"`
		RequestID   string                           `json:"request_id,omitempty"`
		Title       string                           `json:"title,omitempty"`
		ProjectID   string                           `json:"project_id,omitempty"`
		ProjectName string                           `json:"project_name,omitempty"`
		WorkingDir  string                           `json:"working_dir,omitempty"`
		Questions   []protocol.PendingQuestion       `json:"questions,omitempty"`
		Answers     []protocol.PendingQuestionAnswer `json:"answers"`
		SummaryText string                           `json:"summary_text,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.Answers) == 0 && strings.TrimSpace(req.SummaryText) == "" {
		writeErr(w, http.StatusBadRequest, "answers or summary_text is required")
		return
	}
	if _, err := s.store.GetNode(nodeID); errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.hub.IsNodeOnline(nodeID) {
		writeErr(w, http.StatusConflict, "目标节点当前离线，请确保 Mac 在线后重试")
		return
	}

	summaryText := strings.TrimSpace(req.SummaryText)
	if summaryText == "" {
		summaryText = protocol.FormatPendingQuestionAnswers(req.Questions, req.Answers)
	}

	// Codex / Claude Code / Muse Code sessions don't have an Antigravity desktop ask_question card;
	// dispatch the formatted decision directly via their native session resume pipeline.
	isNonAgy := strings.HasPrefix(convID, "codex_") || strings.HasPrefix(convID, "claude_") || strings.HasPrefix(convID, "muse_") ||
		strings.EqualFold(strings.TrimSpace(req.Agent), "codex") || strings.EqualFold(strings.TrimSpace(req.Agent), "claude") || strings.EqualFold(strings.TrimSpace(req.Agent), "muse")
	isOMP := strings.HasPrefix(convID, protocol.OMPConversationPrefix) || strings.EqualFold(strings.TrimSpace(req.Agent), protocol.ToolOMP)
	if isOMP {
		if strings.TrimSpace(req.RequestID) == "" {
			writeErr(w, http.StatusBadRequest, "request_id is required for OMP decision cards")
			return
		}
		req.Agent = protocol.ToolOMP
	}
	if isNonAgy && !isOMP {
		if summaryText == "" {
			writeErr(w, http.StatusBadRequest, "formatted answer text is empty")
			return
		}
		agentTool := protocol.ToolCodex
		if strings.HasPrefix(convID, "claude_") || strings.EqualFold(strings.TrimSpace(req.Agent), "claude") {
			agentTool = protocol.ToolClaude
		} else if strings.HasPrefix(convID, "muse_") || strings.EqualFold(strings.TrimSpace(req.Agent), "muse") {
			agentTool = protocol.ToolMuse
		}
		resumeConvID := convID
		if strings.HasPrefix(convID, "cli_") {
			resumeConvID = ""
		}
		cleanRes := protocol.CleanTaskTitle(req.Title, summaryText, req.ProjectName, req.WorkingDir)
		title := firstNonEmptyStr(cleanRes.CleanTitle, "决策回复")
		task, err := s.store.CreateTask(model.CreateTaskRequest{
			Title:           title,
			Description:     summaryText,
			Kind:            protocol.TaskKindSingleAgent,
			ExecutorType:    protocol.ExecutorCLI,
			AgentTool:       agentTool,
			ProjectID:       strings.TrimSpace(req.ProjectID),
			ConversationID:  resumeConvID,
			WorkingDir:      strings.TrimSpace(req.WorkingDir),
			RequiresConfirm: false,
			SourceLabel:     "决策卡片回复",
			NodeIDs:         []string{nodeID},
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		updated, dispatchErrs, dErr := s.hub.DispatchTask(task.ID)
		if updated.ID != "" {
			task = updated
		}
		if dErr != nil {
			writeErr(w, http.StatusInternalServerError, dErr.Error())
			return
		}
		if len(dispatchErrs) > 0 {
			for _, msg := range dispatchErrs {
				writeErr(w, http.StatusConflict, msg)
				return
			}
		}
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
		writeJSON(w, http.StatusOK, protocol.AgyConvAnswerRespPayload{
			ConversationID: convID,
			Delivered:      true,
			Method:         "text_dispatch",
			Verified:       true,
			Message:        "已将决策发送至会话继续执行",
		})
		return
	}

	// Route native decision cards to the daemon that owns the pending request.
	resp, err := s.hub.RequestAgyConvAnswer(nodeID, protocol.AgyConvAnswerReqPayload{
		ConversationID: convID,
		RequestID:      strings.TrimSpace(req.RequestID),
		Agent:          firstNonEmptyStr(req.Agent, protocol.ToolAntigravity),
		Title:          strings.TrimSpace(req.Title),
		ProjectID:      strings.TrimSpace(req.ProjectID),
		ProjectName:    strings.TrimSpace(req.ProjectName),
		WorkingDir:     strings.TrimSpace(req.WorkingDir),
		Answers:        req.Answers,
		SummaryText:    summaryText,
	}, 26*time.Second)
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线，请确保 Mac 在线后重试")
		return
	}
	if err != nil {
		low := strings.ToLower(err.Error())
		if strings.Contains(low, "timeout") {
			writeErr(w, http.StatusGatewayTimeout, "提交决策超时，请检查 Mac 屏幕或重试")
			return
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if resp.Delivered {
		s.hub.BroadcastEvent(protocol.EventBlockerUpdated, nodeID, "", "", "", map[string]any{
			"conversation_id": convID,
			"resolved":        true,
			"method":          resp.Method,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleNodeScreenCapture(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	var req protocol.RemoteScreenCapturePayload
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Quality <= 0 {
		req.Quality = 65
	}
	if req.MaxWidth <= 0 {
		req.MaxWidth = 1280
	}
	reqID := "scr_" + uuid.NewString()[:8]
	pBytes, _ := json.Marshal(req)
	err := s.hub.SendToNode(nodeID, protocol.WSEnvelope{
		Type:      protocol.MsgRemoteScreenCapture,
		ReqID:     reqID,
		NodeID:    nodeID,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"req_id": reqID, "status": "requested"})
}

func (s *Server) handleNodeRemoteInput(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	var action protocol.ComputerUseAction
	if err := json.NewDecoder(r.Body).Decode(&action); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid input action")
		return
	}
	reqID := "inp_" + uuid.NewString()[:8]
	pBytes, _ := json.Marshal(action)
	err := s.hub.SendToNode(nodeID, protocol.WSEnvelope{
		Type:      protocol.MsgRemoteInput,
		ReqID:     reqID,
		NodeID:    nodeID,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"req_id": reqID, "status": "sent"})
}

func (s *Server) handleNodeRemoteTerm(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	var req protocol.RemoteTermExecPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	if req.SessionID == "" {
		req.SessionID = "term_" + uuid.NewString()[:8]
	}
	reqID := "trm_" + uuid.NewString()[:8]
	pBytes, _ := json.Marshal(req)
	err := s.hub.SendToNode(nodeID, protocol.WSEnvelope{
		Type:      protocol.MsgRemoteTermExec,
		ReqID:     reqID,
		NodeID:    nodeID,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"req_id": reqID, "session_id": req.SessionID})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	taskID := r.URL.Query().Get("task_id")
	subTaskID := r.URL.Query().Get("subtask_id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	msgs, err := s.store.ListThreadMessages(nodeID, taskID, subTaskID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ensureThreadMessageAttachments(msgs)
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	var req model.SendMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid message JSON")
		return
	}
	atts := s.resolveAttachments(req.AttachmentIDs, req.Attachments)
	content := strings.TrimSpace(req.Content)
	if content == "" && len(atts) == 0 {
		writeErr(w, http.StatusBadRequest, "content or attachments is required")
		return
	}
	if content == "" && len(atts) > 0 {
		content = fmt.Sprintf("发送了 %d 张图片，请结合图片继续分析或处理。", len(atts))
	}
	msg, err := s.store.AddThreadMessage(model.ThreadMessage{
		TaskID:    req.TaskID,
		SubTaskID: req.SubTaskID,
		NodeID:    nodeID,
		Sender:    "controller",
		MsgType:   req.MsgType,
		Content:   content,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, att := range atts {
		if att.URL == "" {
			continue
		}
		if att.ID != "" {
			s.store.BindAttachmentScope(att.ID, req.TaskID, req.SubTaskID, "", nodeID)
		}
		if aMsg, aErr := s.store.AddThreadMessage(model.ThreadMessage{
			TaskID:       req.TaskID,
			SubTaskID:    req.SubTaskID,
			NodeID:       nodeID,
			Sender:       "controller",
			MsgType:      "artifact",
			Content:      fmt.Sprintf("%s|%s", att.Name, att.URL),
			AttachmentID: att.ID,
			Attachments:  []model.Attachment{att},
		}); aErr == nil {
			s.hub.BroadcastEvent(protocol.EventThreadMessage, nodeID, aMsg.TaskID, aMsg.SubTaskID, "", aMsg)
		}
	}
	pBytes, _ := json.Marshal(protocol.ThreadMessagePayload{
		ID:        msg.ID,
		TaskID:    msg.TaskID,
		SubTaskID: msg.SubTaskID,
		NodeID:    msg.NodeID,
		Sender:    msg.Sender,
		MsgType:   msg.MsgType,
		Content:   msg.Content,
		CreatedAt: msg.CreatedAt,
	})
	_ = s.hub.SendToNode(nodeID, protocol.WSEnvelope{
		Type:      protocol.MsgThreadMessage,
		NodeID:    nodeID,
		TaskID:    msg.TaskID,
		SubTaskID: msg.SubTaskID,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	s.hub.BroadcastEvent(protocol.EventThreadMessage, nodeID, msg.TaskID, msg.SubTaskID, "", msg)

	// Turn subtask thread follow-up messages into real agent continuation runs (not passive echoes!)
	if strings.TrimSpace(req.SubTaskID) != "" {
		if st, sErr := s.store.GetSubTask(req.SubTaskID); sErr == nil {
			if len(atts) > 0 {
				if merged, mErr := s.store.AppendSubTaskAttachments(st.ID, atts); mErr == nil {
					st = merged
				}
			}
			if st.Status == protocol.StatusRunning || st.Status == protocol.StatusDispatched || st.Status == protocol.StatusWaitingApproval {
				if sysMsg, mErr := s.store.AddThreadMessage(model.ThreadMessage{
					TaskID:    st.TaskID,
					SubTaskID: st.ID,
					NodeID:    nodeID,
					Sender:    "system",
					MsgType:   "text",
					Content:   "当前任务正在执行中，已记录补充消息；如需立即按新要求重跑可先停止当前任务。",
				}); mErr == nil {
					s.hub.BroadcastEvent(protocol.EventThreadMessage, nodeID, sysMsg.TaskID, sysMsg.SubTaskID, "", sysMsg)
				}
			} else {
				updated, _ := s.applySubTaskFollowUp(r.Context(), st, content, "主控追问与补充要求")
				if _, _, dErr := s.hub.DispatchSubTask(updated.ID); dErr == nil {
					if sysMsg, mErr := s.store.AddThreadMessage(model.ThreadMessage{
						TaskID:    st.TaskID,
						SubTaskID: st.ID,
						NodeID:    nodeID,
						Sender:    "system",
						MsgType:   "action",
						Content:   "已收到追问，正在基于上下文继续执行…",
					}); mErr == nil {
						s.hub.BroadcastEvent(protocol.EventThreadMessage, nodeID, sysMsg.TaskID, sysMsg.SubTaskID, "", sysMsg)
					}
				} else if sysMsg, mErr := s.store.AddThreadMessage(model.ThreadMessage{
					TaskID:    st.TaskID,
					SubTaskID: st.ID,
					NodeID:    nodeID,
					Sender:    "system",
					MsgType:   "text",
					Content:   "追问续跑暂未触发：" + dErr.Error(),
				}); mErr == nil {
					s.hub.BroadcastEvent(protocol.EventThreadMessage, nodeID, sysMsg.TaskID, sysMsg.SubTaskID, "", sysMsg)
				}
			}
		}
	}

	writeJSON(w, http.StatusCreated, msg)
}

func (s *Server) applySubTaskFollowUp(ctx context.Context, st model.SubTask, feedback, heading string) (model.SubTask, error) {
	fb := strings.TrimSpace(feedback)
	if fb == "" {
		return st, nil
	}
	nextPrompt := st.Prompt
	nextExec := st.ExecutorType
	nextTool := st.AgentTool

	if st.ExecutorType == protocol.ExecutorShell {
		brainCfg := s.store.GetBrainSettings()
		if revised, err := brain.ReviseShellCommand(ctx, st.Prompt, st.Summary, fb, st.WorkingDir, brainCfg); err == nil && revised != "" {
			nextPrompt = revised
		} else {
			// If LLM cannot revise shell safely, seamlessly promote to CLI Agent with full context
			nextExec = protocol.ExecutorCLI
			nextTool = protocol.ToolAuto
			nextPrompt = fmt.Sprintf("原任务命令：%s\n上次执行结果：%s\n\n【%s】\n%s", st.Prompt, st.Summary, heading, fb)
		}
	} else if cid := strings.TrimSpace(st.ConversationID); cid != "" && !strings.HasPrefix(cid, "cli_") {
		// Resuming an existing native session (Antigravity Desktop / Codex / Claude / Muse):
		// the native session already holds full prior context, so send only the fresh follow-up
		// instead of snowballing old prompts and handoff boilerplate into the chat input.
		if heading == "主控打回修改要求" {
			nextPrompt = fmt.Sprintf("【%s】\n%s", heading, fb)
		} else {
			nextPrompt = fb
		}
	} else {
		var b strings.Builder
		b.WriteString(strings.TrimSpace(st.Prompt))
		prevSum := strings.TrimSpace(st.Summary)
		if prevSum != "" &&
			!strings.HasPrefix(prevSum, "节点已重启或连接中断") &&
			!strings.HasPrefix(prevSum, "任务已被主控取消") &&
			!isDesktopHandoffPlaceholderSummary(prevSum) {
			b.WriteString("\n\n【上次执行结果】\n")
			b.WriteString(prevSum)
		}
		b.WriteString("\n\n【")
		b.WriteString(heading)
		b.WriteString("】\n")
		b.WriteString(fb)
		nextPrompt = b.String()
	}

	updated, err := s.store.UpdateSubTaskForFollowUp(st.ID, nextPrompt, nextExec, nextTool)
	if err != nil {
		return st, err
	}
	return updated, nil
}

func isDesktopHandoffPlaceholderSummary(summary string) bool {
	s := strings.TrimSpace(summary)
	if s == "" {
		return false
	}
	return strings.HasPrefix(s, "已在 Antigravity 桌面端") ||
		strings.HasPrefix(s, "已通过桌面端 Antigravity") ||
		strings.HasPrefix(s, "已将指令转交 Antigravity 桌面端")
}

func (s *Server) cancelTaskActiveWork(taskID string) {
	if existing, err := s.store.GetTask(taskID); err == nil {
		s.hub.ClearTaskLive(existing)
		for _, st := range existing.SubTasks {
			if st.Status == protocol.StatusRunning || st.Status == protocol.StatusDispatched || st.Status == protocol.StatusWaitingApproval {
				_ = s.hub.CancelSubTask(st.ID)
			}
		}
	}
	if pendingAprs, err := s.store.ListPendingApprovalsByTask(taskID); err == nil {
		for _, apr := range pendingAprs {
			decided, dErr := s.store.DecideApproval(apr.ID, "deny", "任务已取消或删除")
			pBytes, _ := json.Marshal(protocol.ApprovalDecisionPayload{
				ApprovalID: apr.ID,
				Decision:   "deny",
				Comment:    "任务已取消或删除",
			})
			_ = s.hub.SendToNode(apr.NodeID, protocol.WSEnvelope{
				Type:      protocol.MsgApprovalDecision,
				NodeID:    apr.NodeID,
				TaskID:    apr.TaskID,
				SubTaskID: apr.SubTaskID,
				RunID:     apr.RunID,
				Timestamp: model.NowUnix(),
				Payload:   pBytes,
			})
			if dErr == nil {
				s.hub.BroadcastEvent(protocol.EventApprovalDecided, decided.NodeID, decided.TaskID, decided.SubTaskID, decided.RunID, decided)
			}
		}
	}
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	status := r.URL.Query().Get("status")
	tasks, err := s.store.ListTasks(kind, status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichTasks(tasks)
	s.enrichTasksWithBlockers(tasks)
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) applyCreateTaskSmartDefaults(req *model.CreateTaskRequest) error {
	if req == nil {
		return nil
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	if req.Title == "" && req.Description != "" {
		cleaned := protocol.CleanTaskTitle(req.Description, "", "", req.WorkingDir).CleanTitle
		if cleaned != "" {
			req.Title = cleaned
		} else {
			rs := []rune(req.Description)
			if len(rs) > 32 {
				req.Title = string(rs[:32]) + "…"
			} else {
				req.Title = req.Description
			}
		}
	}
	if req.Title == "" && len(req.Attachments) > 0 {
		req.Title = fmt.Sprintf("分析附带的 %d 张图片", len(req.Attachments))
		if req.Description == "" {
			req.Description = fmt.Sprintf("请查看并分析附带的 %d 张图片，给出排查结论或处理建议", len(req.Attachments))
		}
	}

	// Smartly infer task kind when omitted so callers only need to pass text + optional context
	if strings.TrimSpace(req.Kind) == "" {
		switch {
		case len(req.SubTasks) > 1:
			req.Kind = protocol.TaskKindMultiSplit
		case len(req.NodeIDs) > 1 || strings.TrimSpace(req.CapabilityTag) != "":
			req.Kind = protocol.TaskKindMultiFanout
		case len(req.SubTasks) == 1 || len(req.NodeIDs) == 1 ||
			strings.TrimSpace(req.AgentTool) != "" || strings.TrimSpace(req.ExecutorType) != "" ||
			strings.TrimSpace(req.ProjectID) != "" || strings.TrimSpace(req.WorkingDir) != "" ||
			strings.TrimSpace(req.ProjectName) != "" || strings.TrimSpace(req.ProjectPath) != "" ||
			len(req.Attachments) > 0:
			req.Kind = protocol.TaskKindSingleAgent
		default:
			req.Kind = protocol.TaskKindManual
		}
	}
	if req.Kind == protocol.TaskKindManual {
		return nil
	}

	nodes, err := s.store.ListNodes()
	if err != nil {
		return nil
	}
	s.hub.EnrichNodes(nodes)
	if len(nodes) == 0 {
		return nil
	}

	req.WorkingDir = srFirstNonEmpty(req.WorkingDir, req.ProjectPath)
	if err := applyCreateTaskProjectTargets(req, nodes); err != nil {
		return err
	}

	// Apply implicit project inference only on the already selected node.
	if req.ProjectID == "" && req.WorkingDir == "" && len(req.SubTasks) == 0 && len(req.NodeIDs) == 1 {
		for _, node := range nodes {
			if node.ID == req.NodeIDs[0] {
				if project := brain.MatchProjectInText(req.Title+" "+req.Description, []model.Node{node}); project != nil {
					req.ProjectID, req.WorkingDir = project.ID, project.Path
				}
				break
			}
		}
	}

	// Unscoped image requests retain the Antigravity default. Scoped requests can
	// use the registered Desktop project or the node's automatic CLI selection.
	if len(req.Attachments) > 0 && req.ProjectID == "" && req.WorkingDir == "" && len(req.SubTasks) == 0 &&
		(strings.TrimSpace(req.AgentTool) == "" || strings.EqualFold(req.AgentTool, protocol.ToolAuto)) {
		req.AgentTool = protocol.ToolAntigravity
	}

	// Only infer a task-level executor for a single target with no explicit route.
	if strings.TrimSpace(req.ExecutorType) == "" && (strings.TrimSpace(req.AgentTool) == "" || strings.EqualFold(req.AgentTool, protocol.ToolAuto) || strings.EqualFold(req.AgentTool, protocol.ToolAntigravity)) {
		targetID, projectID, workDir := "", req.ProjectID, req.WorkingDir
		if len(req.SubTasks) == 1 {
			st := req.SubTasks[0]
			if st.ExecutorType != "" || st.TargetApp != "" || (st.AgentTool != "" && st.AgentTool != protocol.ToolAuto && st.AgentTool != protocol.ToolAntigravity) {
				return nil
			}
			targetID = st.NodeID
			projectID = srFirstNonEmpty(st.ProjectID, projectID)
			workDir = srFirstNonEmpty(st.WorkingDir, workDir)
		} else if len(req.SubTasks) == 0 && len(req.NodeIDs) == 1 {
			targetID = req.NodeIDs[0]
		}
		if req.TargetApp != "" || targetID == "" {
			return nil
		}
		pinned := req.ConversationID
		if len(req.SubTasks) == 1 {
			pinned = srFirstNonEmpty(req.SubTasks[0].ConversationID, pinned)
		}
		if pinned != "" && !req.ForceNewSession && (len(req.SubTasks) == 0 || !req.SubTasks[0].ForceNewSession) {
			for _, candidate := range s.collectSessionCandidates(targetID) {
				if candidate.ID != pinned {
					continue
				}
				if candidate.Agent == protocol.ToolAntigravity && candidate.Transport == "desktop" {
					req.ExecutorType, req.AgentTool, req.TargetApp = protocol.ExecutorDesktop, protocol.ToolAntigravity, "Antigravity"
				}
				// Preserve the pinned agent instead of inferring a different tool.
				return nil
			}
		}
		for _, n := range nodes {
			if n.ID != targetID {
				continue
			}
			if route := brain.DefaultAntigravityExecutor(n, projectID, workDir); route != "" {
				req.ExecutorType, req.AgentTool = route, protocol.ToolAntigravity
				if route == protocol.ExecutorDesktop {
					req.TargetApp = "Antigravity"
				}
			}
			break
		}
	}
	return nil
}

func applyCreateTaskProjectTargets(req *model.CreateTaskRequest, nodes []model.Node) error {
	if len(req.SubTasks) != 0 {
		return nil
	}
	targetIDs := req.NodeIDs
	if tag := strings.TrimSpace(req.CapabilityTag); len(targetIDs) == 0 && tag != "" {
		for _, node := range nodes {
			for _, capability := range node.Capabilities {
				if strings.EqualFold(capability, tag) {
					targetIDs = append(targetIDs, node.ID)
					break
				}
			}
		}
		if len(targetIDs) == 0 {
			return nil
		}
	}
	projectName := strings.TrimSpace(req.ProjectName)
	if id := strings.TrimSpace(req.ProjectID); projectName == "" && !strings.EqualFold(id, "default-cli-project") && !strings.HasPrefix(id, "sandbox:") {
		// Older task clients also used project_id to send the project name.
		projectName = id
	}
	targets, err := brain.ResolveProjectTargets(nodes, targetIDs, req.ProjectID, projectName, req.WorkingDir, req.AgentTool, req.ExecutorType)
	if err != nil {
		return err
	}
	switch {
	case len(targets) == 1:
		target := targets[0]
		req.NodeIDs = []string{target.NodeID}
		req.ProjectID, req.WorkingDir = target.Project.ID, target.Project.Path
		req.ProjectName, req.ProjectPath = target.Project.Name, target.Project.Path
	case len(targets) > 1:
		req.SubTasks = make([]model.CreateSubTaskInput, 0, len(targets))
		for _, target := range targets {
			req.SubTasks = append(req.SubTasks, model.CreateSubTaskInput{
				NodeID: target.NodeID, ProjectID: target.Project.ID, WorkingDir: target.Project.Path,
			})
		}
		req.ProjectID, req.WorkingDir, req.ProjectPath = "", "", ""
	case len(targetIDs) == 0:
		if best, ok := brain.PickDefaultNode(nodes, req.AgentTool, req.ExecutorType); ok {
			req.NodeIDs = []string{best.ID}
		}
	}
	return nil
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req model.CreateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task JSON")
		return
	}
	if atts := s.resolveAttachments(req.AttachmentIDs, req.Attachments); len(atts) > 0 {
		req.Attachments = atts
	}
	if err := s.applyCreateTaskSmartDefaults(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Kind == protocol.TaskKindManual {
		s.enrichManualTodoProject(&req)
	}
	s.applySessionReuseForCreateTask(&req)
	task, err := s.store.CreateTask(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hub.SetTaskAgyOptions(task.ID, req.Model, req.Effort, req.Mode)
	if strings.TrimSpace(req.PreInjectedMemoryPack) != "" {
		s.hub.SetTaskPreMemoryPack(task.ID, req.PreInjectedMemoryPack, req.PreInjectedMemoryMeta)
	}

	dispatchErrors := map[string]string{}
	if task.Kind != protocol.TaskKindManual && !task.RequiresConfirm {
		updated, errs, _ := s.hub.DispatchTask(task.ID)
		if updated.ID != "" {
			task = updated
		}
		dispatchErrors = errs
	}

	s.hub.EnrichTask(&task)
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", task.ID, "", "", task)
	if task.Kind == protocol.TaskKindManual {
		s.onTodoChangedForRunner(task)
		if refreshed, gErr := s.store.GetTask(task.ID); gErr == nil {
			task = refreshed
		}
	}
	if task.Blocked {
		s.hub.BroadcastBlockerUpdate("", task.ID, "", task.ID)
		s.hub.NotifyBlockerAsync(task.ID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"task":            task,
		"session_reuse":   task.SessionReuse,
		"dispatch_errors": dispatchErrors,
	})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := s.store.GetTask(taskID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichTask(&task)
	s.enrichSingleTaskWithBlockers(&task)
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleUpdateManualTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	var req model.UpdateManualTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !req.ClearProject && (req.ProjectID != nil || req.ProjectName != nil || req.ProjectPath != nil) {
		var qID, qName, qPath string
		if req.ProjectID != nil {
			qID = *req.ProjectID
		}
		if req.ProjectName != nil {
			qName = *req.ProjectName
		}
		if req.ProjectPath != nil {
			qPath = *req.ProjectPath
		}
		if strings.TrimSpace(qID) == "" && strings.TrimSpace(qName) == "" && strings.TrimSpace(qPath) == "" {
			req.ClearProject = true
		} else {
			pid, pname, ppath, _ := s.enrichProjectFieldsFromNodes(qID, qName, qPath)
			req.ProjectID = &pid
			req.ProjectName = &pname
			req.ProjectPath = &ppath
		}
	}
	task, err := s.store.UpdateManualTask(taskID, req)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", task.ID, "", "", task)
	if task.Kind == protocol.TaskKindManual {
		s.onTodoChangedForRunner(task)
		if refreshed, gErr := s.store.GetTask(task.ID); gErr == nil {
			task = refreshed
		}
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleConfirmTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, err := s.store.ConfirmTaskDispatch(taskID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	task, dispatchErrs, err := s.hub.DispatchTask(taskID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichTask(&task)
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", task.ID, "", "", task)
	s.hub.BroadcastBlockerUpdate("", task.ID, "", task.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"task":            task,
		"dispatch_errors": dispatchErrs,
	})
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, err := s.store.GetTask(taskID); errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cancelTaskActiveWork(taskID)
	task, err := s.store.CancelTask(taskID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichTask(&task)
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", task.ID, "", "", task)
	s.hub.BroadcastBlockerUpdate("", task.ID, "", task.ID)
	s.handleTaskCancelledOrDeletedForTodoRunner(taskID, "当前执行任务已取消，队列已暂停")
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	// Always abort active daemon runs & unblock pending approvals before deleting DB rows
	s.cancelTaskActiveWork(taskID)
	if err := s.store.DeleteTask(taskID); errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.ClearTaskAgyOptions(taskID)
	s.hub.BroadcastEvent(protocol.EventTaskDeleted, "", taskID, "", "", map[string]any{"id": taskID})
	s.hub.BroadcastBlockerUpdate("", taskID, "", taskID)
	s.handleTaskCancelledOrDeletedForTodoRunner(taskID, "当前执行任务已删除，队列已暂停")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": taskID})
}

func (s *Server) handleCleanupTasks(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.store.CleanupStaleTasks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastEvent(protocol.EventTaskDeleted, "", "", "", "", map[string]any{"cleaned": deleted})
	s.hub.BroadcastBlockerUpdate("", "", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"deleted_count": deleted})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	subTaskID := r.PathValue("id")
	runs, err := s.store.ListRunsBySubTask(subTaskID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	taskID := ""
	if st, sErr := s.store.GetSubTask(subTaskID); sErr == nil {
		taskID = st.TaskID
	}
	s.ensureRunArtifactAttachments(runs, taskID)
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleRetrySubTask(w http.ResponseWriter, r *http.Request) {
	subTaskID := r.PathValue("id")
	var req struct {
		AgentTool    string `json:"agent_tool,omitempty"`
		ExecutorType string `json:"executor_type,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if strings.TrimSpace(req.AgentTool) != "" || strings.TrimSpace(req.ExecutorType) != "" {
		if _, err := s.store.UpdateSubTaskTool(subTaskID, req.AgentTool, req.ExecutorType); errors.Is(err, db.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "subtask not found")
			return
		} else if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	run, st, err := s.hub.DispatchSubTask(subTaskID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "subtask not found")
		return
	}
	if errors.Is(err, hub.ErrNodeOffline) {
		writeErr(w, http.StatusConflict, "目标节点当前离线，无法重派")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":     run,
		"subtask": st,
	})
}

func (s *Server) handleReviewSubTask(w http.ResponseWriter, r *http.Request) {
	subTaskID := r.PathValue("id")
	var req model.ReviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid review JSON")
		return
	}
	result, err := s.reviewSubTask(r.Context(), subTaskID, req)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "subtask not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

type reviewResult struct {
	SubTask         model.SubTask `json:"subtask"`
	RedispatchError string        `json:"redispatch_error"`
	task            *model.Task
}

// Both entry points must update the same task, linked todo and blocker state.
func (s *Server) reviewSubTask(ctx context.Context, subTaskID string, req model.ReviewRequest) (reviewResult, error) {
	st, err := s.store.ReviewSubTask(subTaskID, req.Action, req.Comment)
	if err != nil {
		return reviewResult{}, err
	}
	var redispatchErr string
	if req.Action == "reject" {
		if strings.TrimSpace(req.Comment) != "" {
			st, err = s.applySubTaskFollowUp(ctx, st, req.Comment, "主控打回修改要求")
			if err != nil {
				return reviewResult{}, err
			}
		}
		if _, updatedSt, dErr := s.hub.DispatchSubTask(subTaskID); dErr != nil {
			redispatchErr = dErr.Error()
			if updatedSt.ID != "" {
				st = updatedSt
			}
		} else {
			st = updatedSt
		}
	}

	result := reviewResult{SubTask: st, RedispatchError: redispatchErr}
	s.hub.BroadcastEvent(protocol.EventSubTaskUpdated, st.NodeID, st.TaskID, st.ID, st.LatestRunID, st)
	if task, tErr := s.store.GetTask(st.TaskID); tErr == nil {
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, st.NodeID, task.ID, "", "", task)
		result.task = &task
		if req.Action == "approve" && task.Status == protocol.StatusDone {
			s.handleSubTaskApprovedForTodoRunner(task, st)
		}
	}
	s.hub.BroadcastBlockerUpdate(st.NodeID, st.TaskID, st.ID, st.ID)
	return result, nil
}

func (s *Server) handleASRTranscribe(w http.ResponseWriter, r *http.Request) {
	// Accept raw WAV bytes (up to 20MB ~ 10 minutes of 16kHz mono PCM) and forward to local SenseVoiceSmall ASR
	r.Body = http.MaxBytesReader(w, r.Body, 20*1024*1024)
	audioBytes, err := io.ReadAll(r.Body)
	if err != nil || len(audioBytes) < 64 {
		writeErr(w, http.StatusBadRequest, "音频数据为空或过短")
		return
	}
	asrURL := strings.TrimSpace(os.Getenv("VISOR_ASR_URL"))
	if asrURL == "" {
		asrURL = "http://127.0.0.1:8091/transcribe"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, asrURL, bytes.NewReader(audioBytes))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("Content-Type", "audio/wav")
	httpClient := &http.Client{Timeout: 60 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "语音识别服务暂不可用："+err.Error())
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		writeErr(w, http.StatusBadGateway, "语音识别失败："+strings.TrimSpace(string(respBody)))
		return
	}
	var asrOut struct {
		Text       string `json:"text"`
		DurationMs int    `json:"duration_ms"`
	}
	if json.Unmarshal(respBody, &asrOut) == nil && strings.TrimSpace(asrOut.Text) != "" {
		rawText := strings.TrimSpace(asrOut.Text)
		brainCfg := s.store.GetBrainSettings()
		if brainCfg.HasAPIKey && brainCfg.APIKey != "" {
			var hotwords []string
			if nodes, nErr := s.store.ListNodes(); nErr == nil {
				s.hub.EnrichNodes(nodes)
				for _, n := range nodes {
					if n.Name != "" {
						hotwords = append(hotwords, n.Name)
					}
					for _, p := range n.Projects {
						if p.Name != "" {
							hotwords = append(hotwords, p.Name)
						}
					}
				}
			}
			polished := brain.PolishASRTranscript(r.Context(), rawText, hotwords, brainCfg)
			if polished != "" && polished != rawText {
				fmt.Printf("[asr] deepseek polish: %q -> %q\n", rawText, polished)
				asrOut.Text = polished
				if updated, mErr := json.Marshal(asrOut); mErr == nil {
					respBody = updated
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBody)
}

func (s *Server) handleNodeReports(w http.ResponseWriter, r *http.Request) {
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	var filter []string
	if nodeID != "" {
		filter = []string{nodeID}
	}
	report, err := s.store.BuildFleetReport(period, filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleControllerCommand(w http.ResponseWriter, r *http.Request) {
	var req model.ControllerCommandRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid controller command JSON")
		return
	}
	if atts := s.resolveAttachments(req.AttachmentIDs, req.Attachments); len(atts) > 0 {
		req.Attachments = atts
	}
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichNodes(nodes)
	recentTasks, _ := s.store.ListTasks("all", "all")
	pendingAprs, _ := s.store.ListApprovals("pending")
	brainCfg := s.store.GetBrainSettings()
	startedAt := time.Now()
	plan, err := brain.PlanCommandWithContext(r.Context(), req, nodes, brain.LiveContext{
		RecentTasks:      recentTasks,
		PendingApprovals: pendingAprs,
	}, brainCfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fmt.Printf("[controller] cmd=%q -> action=%s mode=%s latency_ms=%d explain=%q\n",
		req.Command, plan.Action, plan.PlannerMode, time.Since(startedAt).Milliseconds(), plan.Explanation)

	switch plan.Action {
	case brain.ActionCapabilities, brain.ActionChatReply:
		sp := plan.SpeechText
		if sp == "" {
			sp = plan.Explanation
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  plan.Explanation,
			"speech_text":  cleanForSpeech(sp),
		})
		return

	case brain.ActionSelectProject:
		msg := plan.Explanation
		if plan.ClearProject {
			msg = "已取消项目限定，接下来可以在任意项目执行任务。"
		} else if plan.SelectedProject != nil && strings.TrimSpace(plan.SelectedProject.Name) != "" {
			msg = fmt.Sprintf("已锁定项目「%s」，接下来发送的指令将默认在该项目执行。", plan.SelectedProject.Name)
		}
		sp := plan.SpeechText
		if sp == "" {
			sp = msg
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":           plan.Action,
			"planner_mode":     plan.PlannerMode,
			"explanation":      msg,
			"speech_text":      cleanForSpeech(sp),
			"selected_project": plan.SelectedProject,
			"clear_project":    plan.ClearProject,
		})
		return

	case brain.ActionInspectAgyConv:
		inspectNodeID := strings.TrimSpace(plan.InspectNodeID)
		inspectConvID := strings.TrimSpace(plan.InspectConvID)
		if inspectNodeID == "" && inspectConvID != "" {
			for _, n := range nodes {
				for _, ag := range n.LocalAgents {
					if ag.ID == inspectConvID {
						inspectNodeID = n.ID
						break
					}
				}
				if inspectNodeID != "" {
					break
				}
			}
		}
		if inspectNodeID == "" || inspectConvID == "" {
			msg := "未找到匹配的在线节点或本地 Antigravity 会话，请明确指定项目名称或会话标题。"
			writeJSON(w, http.StatusOK, map[string]any{
				"action":       brain.ActionChatReply,
				"planner_mode": plan.PlannerMode,
				"explanation":  msg,
				"speech_text":  cleanForSpeech(msg),
			})
			return
		}
		detail, dErr := s.hub.RequestAgyConvDetail(inspectNodeID, inspectConvID, 6*time.Second)
		if dErr != nil {
			msg := "暂时没拉到这个 Antigravity 任务的最新对话详情：" + dErr.Error()
			writeJSON(w, http.StatusOK, map[string]any{
				"action":          plan.Action,
				"planner_mode":    plan.PlannerMode,
				"inspect_node_id": inspectNodeID,
				"inspect_conv_id": inspectConvID,
				"explanation":     msg,
				"speech_text":     cleanForSpeech(msg),
			})
			return
		}
		var summary string
		if req.VoiceMode {
			summary = brain.SummarizeAgyDetailForVoice(r.Context(), req.Command, detail, brainCfg)
		} else {
			summary = brain.SummarizeAgyDetailDeterministic(detail)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":          plan.Action,
			"planner_mode":    plan.PlannerMode,
			"inspect_node_id": inspectNodeID,
			"inspect_conv_id": inspectConvID,
			"explanation":     summary,
			"speech_text":     cleanForSpeech(summary),
			"agy_detail":      detail,
		})
		return

	case brain.ActionLiveBriefing:
		allTasks, _ := s.store.ListTasks("all", "all")
		pendingAprs, _ := s.store.ListApprovals("pending")
		var speechParts []string
		var detailLines []string

		onlineCount := 0
		totalRunningAg := 0
		var agentHighlights []string
		for _, n := range nodes {
			if n.Status == protocol.NodeStatusOffline {
				continue
			}
			onlineCount++
			totalRunningAg += n.RunningAgentCount
			detailLines = append(detailLines, fmt.Sprintf("• %s：在线（本地 Agent 运行中 %d 个，近24小时 %d 个）", n.Name, n.RunningAgentCount, n.TodayAgentCount))
			for _, ag := range n.LocalAgents {
				if len(agentHighlights) >= 3 {
					break
				}
				proj := ""
				if ag.Project != "" {
					proj = ag.Project + "项目的"
				}
				stLabel := "最近处理过"
				if ag.Status == "running" {
					stLabel = "正在跑"
				}
				agentHighlights = append(agentHighlights, fmt.Sprintf("%s%s「%s」", stLabel, proj, ag.Title))
				detailLines = append(detailLines, fmt.Sprintf("  - [%s] %s", ag.Status, ag.Title))
			}
		}
		if onlineCount == 0 {
			speechParts = append(speechParts, "目前没有在线的电脑节点。")
		} else {
			nodePart := fmt.Sprintf("当前有 %d 台电脑在线", onlineCount)
			if totalRunningAg > 0 {
				nodePart += fmt.Sprintf("，本地正在运行 %d 个 Agent 任务", totalRunningAg)
			}
			if len(agentHighlights) > 0 {
				nodePart += "，主要包括：" + strings.Join(agentHighlights, "；")
			}
			speechParts = append(speechParts, nodePart+"。")
		}

		if len(pendingAprs) > 0 {
			speechParts = append(speechParts, fmt.Sprintf("有 %d 条高危操作等你审批，说「批准」或「拒绝」即可。", len(pendingAprs)))
		}

		runningT, reviewT, failedT, todoCount := 0, 0, 0, 0
		var todoTitles []string
		var reviewTitles []string
		for _, t := range allTasks {
			if t.Kind == protocol.TaskKindManual {
				if t.Status != protocol.StatusDone && t.Status != protocol.StatusCancelled {
					todoCount++
					if len(todoTitles) < 3 {
						todoTitles = append(todoTitles, t.Title)
					}
				}
				continue
			}
			switch t.Status {
			case protocol.StatusRunning, protocol.StatusWaitingApproval, protocol.StatusDispatched, protocol.StatusQueued:
				runningT++
			case protocol.StatusPendingReview:
				reviewT++
				if len(reviewTitles) < 2 {
					reviewTitles = append(reviewTitles, t.Title)
				}
			case protocol.StatusFailed:
				failedT++
			}
		}
		if runningT > 0 || reviewT > 0 || failedT > 0 {
			var tp []string
			if runningT > 0 {
				tp = append(tp, fmt.Sprintf("%d 个进行中", runningT))
			}
			if reviewT > 0 {
				tp = append(tp, fmt.Sprintf("%d 个待验收", reviewT))
			}
			if failedT > 0 {
				tp = append(tp, fmt.Sprintf("%d 个失败", failedT))
			}
			s := "派发任务方面，目前有 " + strings.Join(tp, "、")
			if len(reviewTitles) > 0 {
				s += "，待验收的是「" + strings.Join(reviewTitles, "」「") + "」"
			}
			speechParts = append(speechParts, s+"。")
		}
		if todoCount > 0 {
			speechParts = append(speechParts, fmt.Sprintf("个人待办还有 %d 条，包括：%s。", todoCount, strings.Join(todoTitles, "、")))
		} else {
			speechParts = append(speechParts, "目前没有未完成的个人待办。")
		}

		spoken := cleanForSpeech(strings.Join(speechParts, ""))
		explain := spoken
		if len(detailLines) > 0 {
			explain = spoken + "\n\n" + strings.Join(detailLines, "\n")
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  explain,
			"speech_text":  spoken,
		})
		return

	case brain.ActionListTodos:
		todos, _ := s.store.ListTasks("manual", "all")
		var open []string
		for _, t := range todos {
			if t.Status != protocol.StatusDone && t.Status != protocol.StatusCancelled {
				open = append(open, t.Title)
			}
		}
		var msg string
		if len(open) == 0 {
			msg = "你目前没有未完成的个人待办，想记新的直接对我说「记个待办」就行。"
		} else {
			top := open
			if len(top) > 5 {
				top = top[:5]
			}
			var numbered []string
			for i, title := range top {
				numbered = append(numbered, fmt.Sprintf("第%d条，%s", i+1, title))
			}
			msg = fmt.Sprintf("你目前有 %d 条未完成待办：%s。", len(open), strings.Join(numbered, "；"))
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  msg,
			"speech_text":  cleanForSpeech(msg),
		})
		return

	case brain.ActionLocalAgents:
		filter := map[string]bool{}
		for _, id := range plan.TargetNodeIDs {
			filter[id] = true
		}
		var sections []string
		totalRunning := 0
		totalToday := 0
		for _, n := range nodes {
			if len(filter) > 0 && !filter[n.ID] {
				continue
			}
			if n.Status == protocol.NodeStatusOffline {
				sections = append(sections, fmt.Sprintf("%s 当前离线", n.Name))
				continue
			}
			totalRunning += n.RunningAgentCount
			totalToday += n.TodayAgentCount
			var lines []string
			lines = append(lines, fmt.Sprintf("%s：正在运行 %d 个 Agent 任务，近 24 小时共 %d 个", n.Name, n.RunningAgentCount, n.TodayAgentCount))
			shown := 0
			for _, ag := range n.LocalAgents {
				if shown >= 6 {
					break
				}
				tag := "空闲"
				if ag.Status == "running" {
					tag = "运行中"
				} else if n.RunningAgentCount > 0 && shown >= n.RunningAgentCount+2 {
					break
				}
				proj := ""
				if ag.Project != "" {
					proj = "[" + ag.Project + "] "
				}
				lines = append(lines, fmt.Sprintf("• %s · %s%s", tag, proj, ag.Title))
				shown++
			}
			sections = append(sections, strings.Join(lines, "\n"))
		}
		summary := "当前没有在线设备上报本地 Agent 状态。"
		if len(sections) > 0 {
			summary = strings.Join(sections, "\n\n")
		}
		speech := fmt.Sprintf("当前电脑正在运行 %d 个 Agent 任务，近 24 小时共 %d 个。", totalRunning, totalToday)
		if len(nodes) > 0 {
			var titles []string
			for _, n := range nodes {
				for _, ag := range n.LocalAgents {
					if len(titles) >= 3 {
						break
					}
					titles = append(titles, ag.Title)
				}
			}
			if len(titles) > 0 {
				speech += "最近的任务有：" + strings.Join(titles, "、") + "。"
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  summary,
			"speech_text":  cleanForSpeech(speech),
		})
		return

	case brain.ActionReportTasks, brain.ActionStatusNodes:
		report, rErr := s.store.BuildFleetReport(plan.ReportPeriod, plan.TargetNodeIDs)
		if rErr != nil {
			writeErr(w, http.StatusInternalServerError, rErr.Error())
			return
		}
		nodeByID := map[string]model.Node{}
		for _, n := range nodes {
			nodeByID[n.ID] = n
		}
		summary := report.SummaryText
		if plan.Action == brain.ActionStatusNodes {
			var parts []string
			for _, nr := range report.Nodes {
				st := "离线"
				if nr.Status == protocol.NodeStatusIdle {
					st = "空闲"
				} else if nr.Status == protocol.NodeStatusBusy {
					st = "忙碌"
				}
				if nr.Status == protocol.NodeStatusOffline {
					parts = append(parts, fmt.Sprintf("%s离线", nr.NodeName))
				} else {
					nLive := nodeByID[nr.NodeID]
					agentExtra := ""
					if nLive.RunningAgentCount > 0 || nLive.TodayAgentCount > 0 {
						agentExtra = fmt.Sprintf("，本地 Agent 运行中 %d 个（近24h %d 个）", nLive.RunningAgentCount, nLive.TodayAgentCount)
					}
					parts = append(parts, fmt.Sprintf("%s%s（CPU %.0f%%，内存 %.0f%%%s）", nr.NodeName, st, nr.CPUPercent, nr.MemPercent, agentExtra))
				}
			}
			if len(parts) > 0 {
				summary = fmt.Sprintf("当前共 %d 台设备，在线 %d 台：%s。", report.TotalNodes, report.OnlineNodes, strings.Join(parts, "；"))
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  summary,
			"speech_text":  summary,
			"report":       report,
		})
		return

	case brain.ActionConfirmTask:
		tasks, _ := s.store.ListTasks("agent", protocol.StatusPendingConfirm)
		if len(tasks) == 0 {
			msg := "当前没有待核对的任务。"
			writeJSON(w, http.StatusOK, map[string]any{
				"action":       plan.Action,
				"planner_mode": plan.PlannerMode,
				"explanation":  msg,
				"speech_text":  msg,
			})
			return
		}
		target := tasks[0]
		if _, cErr := s.store.ConfirmTaskDispatch(target.ID); cErr != nil {
			writeErr(w, http.StatusInternalServerError, cErr.Error())
			return
		}
		dispatched, dispatchErrs, _ := s.hub.DispatchTask(target.ID)
		if dispatched.ID != "" {
			target = dispatched
		}
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", target.ID, "", "", target)
		s.hub.BroadcastBlockerUpdate("", target.ID, "", target.ID)
		msg := fmt.Sprintf("已确认并派发任务「%s」", target.Title)
		writeJSON(w, http.StatusOK, map[string]any{
			"action":          plan.Action,
			"task":            target,
			"planner_mode":    plan.PlannerMode,
			"explanation":     msg,
			"speech_text":     msg,
			"dispatch_errors": dispatchErrs,
		})
		return

	case brain.ActionCancelTask:
		tasks, _ := s.store.ListTasks("agent", "all")
		var target *model.Task
		for i := range tasks {
			st := tasks[i].Status
			if st == protocol.StatusPendingConfirm || st == protocol.StatusRunning || st == protocol.StatusWaitingApproval || st == protocol.StatusDispatched || st == protocol.StatusQueued {
				target = &tasks[i]
				break
			}
		}
		if target == nil {
			msg := "当前没有进行中或待发送的任务可取消。"
			writeJSON(w, http.StatusOK, map[string]any{
				"action":       plan.Action,
				"planner_mode": plan.PlannerMode,
				"explanation":  msg,
				"speech_text":  msg,
			})
			return
		}
		s.cancelTaskActiveWork(target.ID)
		cancelled, cErr := s.store.CancelTask(target.ID)
		if cErr != nil {
			writeErr(w, http.StatusInternalServerError, cErr.Error())
			return
		}
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", cancelled.ID, "", "", cancelled)
		s.hub.BroadcastBlockerUpdate("", cancelled.ID, "", cancelled.ID)
		msg := fmt.Sprintf("已取消任务「%s」", cancelled.Title)
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"task":         cancelled,
			"planner_mode": plan.PlannerMode,
			"explanation":  msg,
			"speech_text":  msg,
		})
		return

	case brain.ActionReviewSubTask:
		tasks, _ := s.store.ListTasks("agent", "all")
		filter := map[string]bool{}
		for _, id := range plan.TargetNodeIDs {
			filter[id] = true
		}
		count, deferred := 0, 0
		var lastTask *model.Task
		for _, t := range tasks {
			for _, st := range t.SubTasks {
				if st.Status != protocol.StatusPendingReview {
					continue
				}
				if len(filter) > 0 && !filter[st.NodeID] {
					continue
				}
				result, rErr := s.reviewSubTask(r.Context(), st.ID, model.ReviewRequest{Action: plan.ReviewAction})
				if rErr != nil {
					continue
				}
				if result.RedispatchError != "" {
					deferred++
				}
				if result.task != nil {
					lastTask = result.task
				}
				count++
			}
		}
		msg := "当前没有待验收的任务。"
		if count > 0 {
			if plan.ReviewAction == "approve" {
				msg = fmt.Sprintf("已验收通过 %d 个子任务。", count)
			} else if deferred > 0 {
				msg = fmt.Sprintf("已打回 %d 个子任务，其中 %d 个尚未成功重派。", count, deferred)
			} else {
				msg = fmt.Sprintf("已打回并重新派发 %d 个子任务。", count)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"task":         lastTask,
			"planner_mode": plan.PlannerMode,
			"explanation":  msg,
			"speech_text":  msg,
		})
		return

	case brain.ActionRetryFailed:
		tasks, _ := s.store.ListTasks("agent", "all")
		filter := map[string]bool{}
		for _, id := range plan.TargetNodeIDs {
			filter[id] = true
		}
		count := 0
		for _, t := range tasks {
			for _, st := range t.SubTasks {
				if st.Status != protocol.StatusFailed && st.Status != protocol.StatusBlocked {
					continue
				}
				if len(filter) > 0 && !filter[st.NodeID] {
					continue
				}
				if _, _, dErr := s.hub.DispatchSubTask(st.ID); dErr == nil {
					count++
				}
			}
		}
		msg := "当前没有失败的任务需要重派。"
		if count > 0 {
			msg = fmt.Sprintf("已为你重派 %d 个失败任务。", count)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  msg,
			"speech_text":  msg,
		})
		return

	case brain.ActionDecideApproval:
		aprs, _ := s.store.ListApprovals("pending")
		if len(aprs) == 0 {
			msg := "当前没有待处理的高危审批。"
			writeJSON(w, http.StatusOK, map[string]any{
				"action":       plan.Action,
				"planner_mode": plan.PlannerMode,
				"explanation":  msg,
				"speech_text":  msg,
			})
			return
		}
		apr, dErr := s.store.DecideApproval(aprs[0].ID, plan.ApprovalDec, "语音审批")
		if dErr != nil {
			writeErr(w, http.StatusInternalServerError, dErr.Error())
			return
		}
		pBytes, _ := json.Marshal(protocol.ApprovalDecisionPayload{
			ApprovalID: apr.ID,
			Decision:   plan.ApprovalDec,
			Comment:    "语音审批",
		})
		_ = s.hub.SendToNode(apr.NodeID, protocol.WSEnvelope{
			Type:      protocol.MsgApprovalDecision,
			NodeID:    apr.NodeID,
			TaskID:    apr.TaskID,
			SubTaskID: apr.SubTaskID,
			RunID:     apr.RunID,
			Timestamp: model.NowUnix(),
			Payload:   pBytes,
		})
		s.hub.BroadcastEvent(protocol.EventApprovalDecided, apr.NodeID, apr.TaskID, apr.SubTaskID, apr.RunID, apr)
		if plan.ApprovalDec == "approve" {
			_, _ = s.store.ClearSubTaskBlocked(apr.SubTaskID)
			s.hub.SetSubTaskLiveActivity(apr.SubTaskID, "审批已通过，继续执行…")
			if st, sErr := s.store.SetSubTaskStatus(apr.SubTaskID, protocol.StatusRunning); sErr == nil {
				s.hub.EnrichSubTask(&st)
				s.hub.BroadcastEvent(protocol.EventSubTaskUpdated, apr.NodeID, st.TaskID, st.ID, apr.RunID, st)
				if task, tErr := s.store.GetTask(st.TaskID); tErr == nil {
					s.hub.EnrichTask(&task)
					s.hub.BroadcastEvent(protocol.EventTaskUpdated, apr.NodeID, task.ID, "", "", task)
				}
			}
		} else {
			_, _, _, _, _ = s.store.ResolveBlocker(apr.SubTaskID, "语音拒绝高危操作")
			s.hub.ClearSubTaskLive(apr.SubTaskID)
		}
		s.hub.BroadcastBlockerUpdate(apr.NodeID, apr.TaskID, apr.SubTaskID, apr.SubTaskID)
		msg := fmt.Sprintf("已批准 %s 的高危操作，节点继续执行。", apr.NodeName)
		if plan.ApprovalDec == "deny" {
			msg = fmt.Sprintf("已拒绝 %s 的高危操作并安全中止。", apr.NodeName)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  msg,
			"speech_text":  msg,
		})
		return

	case brain.ActionCreateTodo:
		if plan.TaskRequest.ProjectID == "" {
			plan.TaskRequest.ProjectID = req.ProjectID
		}
		if plan.TaskRequest.ProjectName == "" {
			plan.TaskRequest.ProjectName = req.ProjectName
		}
		if plan.TaskRequest.ProjectPath == "" {
			plan.TaskRequest.ProjectPath = req.WorkingDir
		}
		s.enrichManualTodoProject(&plan.TaskRequest)
		task, cErr := s.store.CreateTask(plan.TaskRequest)
		if cErr != nil {
			writeErr(w, http.StatusBadRequest, cErr.Error())
			return
		}
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", task.ID, "", "", task)
		s.onTodoChangedForRunner(task)
		if refreshed, gErr := s.store.GetTask(task.ID); gErr == nil {
			task = refreshed
		}
		todoMsg := fmt.Sprintf("已记下个人待办「%s」", task.Title)
		if task.ProjectName != "" {
			todoMsg = fmt.Sprintf("已记下项目「%s」待办「%s」", task.ProjectName, task.Title)
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"action":       plan.Action,
			"task":         task,
			"planner_mode": plan.PlannerMode,
			"explanation":  todoMsg,
			"speech_text":  todoMsg,
		})
		return

	case brain.ActionOpenRemote:
		targetID := ""
		if len(plan.TargetNodeIDs) > 0 {
			targetID = plan.TargetNodeIDs[0]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":              plan.Action,
			"open_remote_node_id": targetID,
			"planner_mode":        plan.PlannerMode,
			"explanation":         plan.Explanation,
			"speech_text":         plan.SpeechText,
		})
		return

	case brain.ActionRemoteAction:
		if len(plan.TargetNodeIDs) == 0 || plan.RemoteAction == nil {
			writeErr(w, http.StatusBadRequest, "missing remote target or action")
			return
		}
		nodeID := plan.TargetNodeIDs[0]
		pBytes, _ := json.Marshal(plan.RemoteAction)
		if sendErr := s.hub.SendToNode(nodeID, protocol.WSEnvelope{
			Type:      protocol.MsgRemoteInput,
			ReqID:     "vact_" + uuid.NewString()[:8],
			NodeID:    nodeID,
			Timestamp: model.NowUnix(),
			Payload:   pBytes,
		}); sendErr != nil {
			msg := "目标机器当前离线，无法直接执行桌面操作。"
			writeJSON(w, http.StatusOK, map[string]any{
				"action":       plan.Action,
				"planner_mode": plan.PlannerMode,
				"explanation":  msg,
				"speech_text":  msg,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"action":       plan.Action,
			"planner_mode": plan.PlannerMode,
			"explanation":  plan.Explanation,
			"speech_text":  plan.SpeechText,
		})
		return
	}

	// Default: ActionDispatchTask
	if req.ForceNewSession {
		plan.TaskRequest.ForceNewSession = true
		for i := range plan.TaskRequest.SubTasks {
			plan.TaskRequest.SubTasks[i].ForceNewSession = true
		}
	}
	if srcTodoID := strings.TrimSpace(req.SourceTodoID); srcTodoID != "" && plan.TaskRequest.Kind != protocol.TaskKindManual {
		plan.TaskRequest.SourceTodoID = srcTodoID
	}
	s.applySessionReuseForCreateTask(&plan.TaskRequest)
	task, err := s.store.CreateTask(plan.TaskRequest)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if srcTodoID := strings.TrimSpace(plan.TaskRequest.SourceTodoID); srcTodoID != "" {
		_ = s.store.SetTodoLinkedTask(srcTodoID, task.ID)
		if updatedTodo, gErr := s.store.GetTask(srcTodoID); gErr == nil {
			s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", updatedTodo.ID, "", "", updatedTodo)
		}
	}
	if req.ActiveDisplay > 0 || req.PointerX > 0 || req.PointerY > 0 {
		s.hub.SetTaskVisionHint(task.ID, req.ActiveDisplay, req.PointerX, req.PointerY)
	}
	s.hub.SetTaskAgyOptions(task.ID, req.Model, req.Effort, req.Mode)
	if strings.TrimSpace(req.PreInjectedMemoryPack) != "" {
		s.hub.SetTaskPreMemoryPack(task.ID, req.PreInjectedMemoryPack, req.PreInjectedMemoryMeta)
	}

	dispatchErrors := map[string]string{}
	if task.Kind != protocol.TaskKindManual && !task.RequiresConfirm {
		updated, errs, _ := s.hub.DispatchTask(task.ID)
		if updated.ID != "" {
			task = updated
		}
		dispatchErrors = errs
	}

	s.hub.EnrichTask(&task)
	explanation := buildRealDispatchExplanation(task, nodes, dispatchErrors)
	if task.SessionReuse != nil && strings.TrimSpace(task.SessionReuse.Label) != "" {
		explanation = strings.TrimSpace(explanation) + " · " + task.SessionReuse.Label
	}
	speech := explanation
	if task.Status == protocol.StatusPendingConfirm {
		speech += "，请说确认发送或点击核对。"
	}
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", task.ID, "", "", task)
	if task.Blocked {
		s.hub.BroadcastBlockerUpdate("", task.ID, "", task.ID)
		s.hub.NotifyBlockerAsync(task.ID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"action":          brain.ActionDispatchTask,
		"task":            task,
		"session_reuse":   task.SessionReuse,
		"planner_mode":    plan.PlannerMode,
		"explanation":     explanation,
		"speech_text":     speech,
		"dispatch_errors": dispatchErrors,
	})
}

func (s *Server) handleOptimizePrompt(w http.ResponseWriter, r *http.Request) {
	var req model.OptimizePromptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid optimize prompt JSON")
		return
	}
	if strings.TrimSpace(req.Command) == "" {
		writeErr(w, http.StatusBadRequest, "请先输入需要优化的任务内容")
		return
	}
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichNodes(nodes)
	brainCfg := s.store.GetBrainSettings()
	res, err := brain.OptimizePromptForDispatch(r.Context(), req, nodes, brainCfg)
	if err != nil {
		switch {
		case errors.Is(err, brain.ErrLLMNotConfigured):
			writeErr(w, http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, brain.ErrLLMUpstream):
			writeErr(w, http.StatusBadGateway, err.Error())
		default:
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	fmt.Printf("[controller] optimize-prompt model=%s latency_ms=%d orig_len=%d opt_len=%d\n",
		res.Model, res.LatencyMS, len([]rune(res.OriginalPrompt)), len([]rune(res.OptimizedPrompt)))
	writeJSON(w, http.StatusOK, res)
}

func buildRealDispatchExplanation(task model.Task, nodes []model.Node, dispatchErrors map[string]string) string {
	nodeNames := make(map[string]string, len(nodes))
	for _, n := range nodes {
		nodeNames[n.ID] = n.Name
	}
	var targets []string
	seen := map[string]bool{}
	for _, st := range task.SubTasks {
		name := strings.TrimSpace(st.NodeName)
		if name == "" {
			name = strings.TrimSpace(nodeNames[st.NodeID])
		}
		if name == "" {
			name = st.NodeID
		}
		if name != "" && !seen[name] {
			seen[name] = true
			targets = append(targets, name)
		}
	}
	targetLabel := strings.Join(targets, " / ")
	if targetLabel == "" {
		targetLabel = "目标节点"
	}
	title := strings.TrimSpace(task.CleanTitle)
	if title == "" {
		title = strings.TrimSpace(task.Title)
	}
	if title == "" {
		title = "新任务"
	}
	proj := strings.TrimSpace(task.ProjectName)
	if proj == "" && len(task.SubTasks) > 0 {
		proj = protocol.ProjectNameFromPath(task.SubTasks[0].WorkingDir)
	}
	projPart := ""
	if proj != "" {
		projPart = " · " + proj
	}
	if task.Status == protocol.StatusPendingConfirm {
		return fmt.Sprintf("已创建待核对任务「%s」→ %s%s", title, targetLabel, projPart)
	}
	if len(dispatchErrors) > 0 || task.Blocked {
		return fmt.Sprintf("任务「%s」已创建（%s 离线或暂未派发，待恢复后执行）%s", title, targetLabel, projPart)
	}
	return fmt.Sprintf("已发布「%s」→ %s%s", title, targetLabel, projPart)
}

func (s *Server) handleGetBrainSettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.GetBrainSettings()
	// Never return raw secret API keys to client
	cfg.APIKey = ""
	cfg.VisionAPIKey = ""
	cfg.ClearVisionBaseURL = false
	cfg.ClearVisionAPIKey = false
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSaveBrainSettings(w http.ResponseWriter, r *http.Request) {
	var req model.BrainSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid settings JSON")
		return
	}
	saved, err := s.store.SaveBrainSettings(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	saved.APIKey = ""
	saved.VisionAPIKey = ""
	saved.ClearVisionBaseURL = false
	saved.ClearVisionAPIKey = false
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}
	list, err := s.store.ListApprovals(status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": list})
}

func (s *Server) handleDecideApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req model.DecideApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	apr, err := s.store.DecideApproval(id, req.Decision, req.Comment)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "approval not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	// Deliver decision immediately to waiting macOS daemon
	pBytes, _ := json.Marshal(protocol.ApprovalDecisionPayload{
		ApprovalID: apr.ID,
		Decision:   req.Decision,
		Comment:    req.Comment,
	})
	_ = s.hub.SendToNode(apr.NodeID, protocol.WSEnvelope{
		Type:      protocol.MsgApprovalDecision,
		NodeID:    apr.NodeID,
		TaskID:    apr.TaskID,
		SubTaskID: apr.SubTaskID,
		RunID:     apr.RunID,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	s.hub.BroadcastEvent(protocol.EventApprovalDecided, apr.NodeID, apr.TaskID, apr.SubTaskID, apr.RunID, apr)
	if req.Decision == "approve" {
		_, _ = s.store.ClearSubTaskBlocked(apr.SubTaskID)
		s.hub.SetSubTaskLiveActivity(apr.SubTaskID, "审批已通过，继续执行…")
		if st, sErr := s.store.SetSubTaskStatus(apr.SubTaskID, protocol.StatusRunning); sErr == nil {
			s.hub.EnrichSubTask(&st)
			s.hub.BroadcastEvent(protocol.EventSubTaskUpdated, apr.NodeID, st.TaskID, st.ID, apr.RunID, st)
			if task, tErr := s.store.GetTask(st.TaskID); tErr == nil {
				s.hub.EnrichTask(&task)
				s.hub.BroadcastEvent(protocol.EventTaskUpdated, apr.NodeID, task.ID, "", "", task)
			}
		}
	} else {
		_, _, _, _, _ = s.store.ResolveBlocker(apr.SubTaskID, "用户已拒绝高危操作")
		s.hub.ClearSubTaskLive(apr.SubTaskID)
	}
	s.hub.BroadcastBlockerUpdate(apr.NodeID, apr.TaskID, apr.SubTaskID, apr.SubTaskID)
	writeJSON(w, http.StatusOK, apr)
}

func (s *Server) handleGetICEServers(w http.ResponseWriter, r *http.Request) {
	servers := []model.ICEServer{
		{URLs: []string{"stun:stun.l.google.com:19302", "stun:stun.miwifi.com:3478"}},
	}
	if turnURL := strings.TrimSpace(os.Getenv("VISOR_TURN_URL")); turnURL != "" {
		servers = append(servers, model.ICEServer{
			URLs:       strings.Split(turnURL, ","),
			Username:   os.Getenv("VISOR_TURN_USER"),
			Credential: os.Getenv("VISOR_TURN_PASS"),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ice_servers": servers})
}

func cleanForSpeech(s string) string {
	r := strings.NewReplacer(
		"**", "",
		"__", "",
		"###", "",
		"##", "",
		"#", "",
		"`", "",
		"•", "",
		"\r", "",
		"\n\n", "。",
		"\n", "，",
	)
	out := strings.TrimSpace(r.Replace(s))
	for strings.Contains(out, "。。") {
		out = strings.ReplaceAll(out, "。。", "。")
	}
	for strings.Contains(out, "，，") {
		out = strings.ReplaceAll(out, "，，", "，")
	}
	runes := []rune(out)
	if len(runes) > 420 {
		cut := 420
		for i := 419; i >= 260; i-- {
			if runes[i] == '。' || runes[i] == '！' || runes[i] == '？' || runes[i] == '；' {
				cut = i + 1
				break
			}
		}
		out = strings.TrimSpace(string(runes[:cut]))
		if !strings.HasSuffix(out, "。") && !strings.HasSuffix(out, "！") && !strings.HasSuffix(out, "？") {
			out += "。"
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
