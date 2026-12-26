package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/executor"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/daemon/internal/stream"
	"github.com/imchao9/visor/shared/protocol"
)

var (
	BuildVersion = "1.1.0"
	BuildNumber  = "2"
)

type Config struct {
	ServerURL            string                                           `json:"server_url"`
	NodeID               string                                           `json:"node_id"`
	Token                string                                           `json:"token"`
	Name                 string                                           `json:"name"`
	GroupName            string                                           `json:"group_name"`
	RoleTag              string                                           `json:"role_tag"`
	SandboxRoot          string                                           `json:"sandbox_root"`
	ExtraTags            []string                                         `json:"extra_tags"`
	ClipboardSyncEnabled *bool                                            `json:"clipboard_sync_enabled,omitempty"`
	HeartbeatThumb       bool                                             `json:"heartbeat_thumb"`
	ScreenshotOverrides  map[string]protocol.ScreenshotPolicyRuleOverride `json:"screenshot_overrides,omitempty"`
	MemoryPackOverride   *protocol.MemoryPackOverride                     `json:"memory_pack,omitempty"`

	ScreenshotSyncEnabled *bool `json:"screenshot_sync_enabled,omitempty"`
	AutoOpenURLEnabled    *bool `json:"auto_open_url_enabled,omitempty"`
}

func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func SaveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

// Pair redeems a one-time 6-digit pair code from visor-server and persists the node token.
func Pair(serverURL, pairCode, name, groupName, roleTag, sandboxRoot string, extraTags []string) (Config, error) {
	hostname, _ := os.Hostname()
	if name == "" {
		name = hostname
	}
	if groupName == "" {
		groupName = name
	}
	if roleTag == "" {
		roleTag = "技术"
	}
	caps := macos.DetectCapabilities(extraTags)
	execs := []string{protocol.ExecutorCLI, protocol.ExecutorDesktop, protocol.ExecutorShell, protocol.ExecutorComputerUse}

	body, _ := json.Marshal(map[string]any{
		"code":         strings.TrimSpace(pairCode),
		"name":         name,
		"group_name":   groupName,
		"role_tag":     roleTag,
		"os":           runtime.GOOS,
		"arch":         runtime.GOARCH,
		"hostname":     hostname,
		"capabilities": caps,
		"executors":    execs,
		"sandbox_root": sandboxRoot,
	})

	endpoint := strings.TrimRight(serverURL, "/") + "/api/v1/nodes/pair"
	resp, err := http.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return Config{}, fmt.Errorf("pair request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return Config{}, fmt.Errorf("pair rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed struct {
		NodeID string `json:"node_id"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return Config{}, err
	}
	return Config{
		ServerURL:      strings.TrimRight(serverURL, "/"),
		NodeID:         parsed.NodeID,
		Token:          parsed.Token,
		Name:           name,
		GroupName:      groupName,
		RoleTag:        roleTag,
		SandboxRoot:    sandboxRoot,
		ExtraTags:      extraTags,
		HeartbeatThumb: false,
	}, nil
}

type activeRunInfo struct {
	SubTaskID string
	Summary   string
	StartedAt time.Time
}

type Daemon struct {
	transfers transferState
	cfg       Config
	runner    *executor.Runner
	udpSrv    *stream.UDPServer
	clipboard *macos.ClipboardBridge

	heartbeatMu   sync.Mutex
	heartbeatBase *protocol.NodeHeartbeatPayload
	ompModels     macos.OMPModelCatalog
	writeMu       sync.Mutex
	conn          *websocket.Conn

	stateMu          sync.Mutex
	activeRuns       map[string]context.CancelFunc // runID -> cancel
	activeRunMeta    map[string]activeRunInfo      // runID -> metadata for accurate heartbeat & reconnect reconciliation
	pendingReliable  []protocol.WSEnvelope         // lifecycle envelopes (run.started / run.completed) buffered across transient WS drops
	pendingApprovals map[string]chan string        // approvalID -> "approve" | "deny"
	streamCancel     context.CancelFunc            // active remote push stream cancel
	streamKeyCh      chan struct{}                 // non-disruptive IDR keyframe trigger for active cloud H.264
	streamParamsKey  string                        // active stream parameter signature
	streamLastTouch  time.Time                     // renewed on keepalive and every user input
	streamLastKeyReq time.Time                     // rate-limit external IDR keyframe requests
	streamingH264    bool
	screenshotPolicy protocol.ScreenshotPolicyConfig
	dispatchPolicy   protocol.DispatchPolicyConfig
}

func NewDaemon(cfg Config) (*Daemon, error) {
	if cfg.SandboxRoot == "" {
		home, _ := os.UserHomeDir()
		cfg.SandboxRoot = filepath.Join(home, "VisorWorkspace")
	}
	runner, err := executor.NewRunner(cfg.SandboxRoot)
	if err != nil {
		return nil, err
	}
	runner.ServerURL = strings.TrimRight(cfg.ServerURL, "/")
	runner.NodeToken = cfg.Token
	runner.CleanupExpiredAttachments()
	udpSrv, uErr := stream.NewUDPServer()
	if uErr != nil {
		log.Printf("[daemon] UDP direct server init skipped: %v", uErr)
	}
	return &Daemon{
		cfg:              cfg,
		runner:           runner,
		udpSrv:           udpSrv,
		activeRuns:       make(map[string]context.CancelFunc),
		activeRunMeta:    make(map[string]activeRunInfo),
		pendingApprovals: make(map[string]chan string),
		screenshotPolicy: protocol.DefaultScreenshotPolicy(),
		dispatchPolicy:   protocol.DefaultDispatchPolicy(),
	}, nil
}

// EffectiveMemoryPackConfig merges server-pushed (or per-dispatch) memory pack settings with daemon-local overrides.
func (d *Daemon) EffectiveMemoryPackConfig(dispatched *protocol.MemoryPackConfig) protocol.MemoryPackConfig {
	var base protocol.MemoryPackConfig
	if dispatched != nil {
		base = protocol.NormalizeMemoryPackConfig(*dispatched)
	} else {
		d.stateMu.Lock()
		base = d.dispatchPolicy.Normalize().MemoryPack
		d.stateMu.Unlock()
	}
	return protocol.ApplyMemoryPackOverride(base, d.cfg.MemoryPackOverride)
}

// EffectiveScreenshotRule merges server-pushed policy (or per-dispatch rule) with client-side overrides.
func (d *Daemon) EffectiveScreenshotRule(executorType string, dispatched *protocol.ScreenshotPolicyRule) protocol.ScreenshotPolicyRule {
	canon := protocol.CanonicalExecutorType(executorType)
	var base protocol.ScreenshotPolicyRule
	if dispatched != nil {
		base = protocol.NormalizeScreenshotRule(canon, *dispatched)
	} else {
		d.stateMu.Lock()
		pol := d.screenshotPolicy
		d.stateMu.Unlock()
		base = pol.ResolveRule(canon)
	}
	if len(d.cfg.ScreenshotOverrides) > 0 {
		if ov, ok := d.cfg.ScreenshotOverrides[canon]; ok {
			return protocol.ApplyScreenshotOverride(canon, base, &ov)
		}
		// Also check case-insensitive key match
		for k, ov := range d.cfg.ScreenshotOverrides {
			if protocol.CanonicalExecutorType(k) == canon {
				ovCopy := ov
				return protocol.ApplyScreenshotOverride(canon, base, &ovCopy)
			}
		}
	}
	return base
}

// Run starts local services first. Only registered nodes connect to a relay.
func (d *Daemon) Run(ctx context.Context) error {
	relay := strings.TrimSpace(d.cfg.ServerURL) != ""
	if relay && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && (d.cfg.ClipboardSyncEnabled == nil || *d.cfg.ClipboardSyncEnabled) {
		clipboardCtx, cancel := context.WithCancel(ctx)
		d.clipboard = macos.NewClipboardBridge(clipboardCtx, d.pushClipboardChange)
		if runtime.GOOS == "darwin" && (d.cfg.ScreenshotSyncEnabled == nil || *d.cfg.ScreenshotSyncEnabled) {
			go macos.WatchScreenshots(clipboardCtx, d.pushClipboardChange)
		}
		defer func() {
			cancel()
			<-d.clipboard.Done()
		}()
	}
	if srv, err := d.startTransfers(ctx); err != nil {
		log.Print("[daemon] LAN transfer listener unavailable")
	} else {
		defer srv.Close()
	}
	changes := make(chan struct{}, 1)
	signal := func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
	d.runner.AgyACP.SetStateChangeCallback(signal)
	defer d.runner.AgyACP.Close()
	d.runner.CodexAppServer.SetStateChangeCallback(signal)
	defer d.runner.CodexAppServer.Close()
	d.runner.OMPACP.SetStateChangeCallback(signal)
	defer d.runner.OMPACP.Close()
	if relay && runtime.GOOS != "windows" && !strings.EqualFold(strings.TrimSpace(os.Getenv("VISOR_AGY_HOOKS")), "false") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			closeHooks, hookErr := startAgyHookServer(home, signal)
			if hookErr != nil {
				log.Printf("[Antigravity] 无法启动 Hook 状态接收器: %v", hookErr)
			} else {
				defer closeHooks()
			}
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-changes:
				timer := time.NewTimer(200 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				select {
				case <-changes:
				default:
				}
				d.sendHeartbeatSnapshot(false)
			}
		}
	}()

	if relay {
		macos.StartLiveQuotaRefresher(ctx)
	}
	if d.udpSrv != nil {
		var inputErrMu sync.Mutex
		var lastInputErr string
		var lastInputErrAt time.Time
		d.udpSrv.SetInputErrorHandler(func(action string, err error) {
			errText := err.Error()
			inputErrMu.Lock()
			throttle := strings.Contains(errText, "NEED_ACCESSIBILITY") &&
				errText == lastInputErr &&
				time.Since(lastInputErrAt) < 5*time.Second
			if !throttle {
				lastInputErr = errText
				lastInputErrAt = time.Now()
			}
			inputErrMu.Unlock()
			if throttle {
				return
			}
			resP, _ := json.Marshal(protocol.RemoteActionResultPayload{
				OK:    false,
				Error: fmt.Sprintf("%s: %v", action, err),
			})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:    protocol.MsgRemoteActionResult,
				Payload: resP,
			})
		})
		d.udpSrv.Start(ctx)
		d.udpSrv.StartDiscovery(ctx, d.cfg.NodeID, d.cfg.Name, d.cfg.ServerURL)
	}
	if !relay {
		<-ctx.Done()
		return nil
	}
	backoff := 2 * time.Second
	var (
		lastDisconnErr string
		lastDisconnLog time.Time
		disconnStreak  int
	)
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		err := d.connectAndServe(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			backoff = 2 * time.Second
			disconnStreak = 0
			lastDisconnErr = ""
			continue
		}
		errMsg := err.Error()
		if errMsg == lastDisconnErr {
			disconnStreak++
			if time.Since(lastDisconnLog) >= 5*time.Minute {
				log.Printf("[daemon] still disconnected (%s, %d attempts), reconnecting in %v...", errMsg, disconnStreak, backoff)
				lastDisconnLog = time.Now()
			}
		} else {
			if disconnStreak > 1 {
				log.Printf("[daemon] previous disconnect (%s) repeated %d times", lastDisconnErr, disconnStreak)
			}
			lastDisconnErr = errMsg
			disconnStreak = 1
			lastDisconnLog = time.Now()
			log.Printf("[daemon] disconnected (%v), reconnecting in %v...", err, backoff)
		}
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return nil
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (d *Daemon) wsURL() (string, error) {
	u, err := url.Parse(d.cfg.ServerURL)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http", "":
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws/node"
	q := u.Query()
	q.Set("token", d.cfg.Token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (d *Daemon) connectAndServe(ctx context.Context) error {
	endpoint, err := d.wsURL()
	if err != nil {
		return err
	}
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		return err
	}
	d.writeMu.Lock()
	d.conn = conn
	d.writeMu.Unlock()

	defer func() {
		d.stopRemoteStream()
		d.writeMu.Lock()
		d.conn = nil
		d.writeMu.Unlock()
		_ = conn.Close()
	}()

	log.Printf("[daemon] connected to %s as %s (%s)", d.cfg.ServerURL, d.cfg.Name, d.cfg.NodeID)
	diag.Record("ws", "connected", map[string]any{"node_id": d.cfg.NodeID, "name": d.cfg.Name})

	_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		return nil
	})

	if err := d.sendRegister(); err != nil {
		return err
	}
	d.flushPendingReliable()
	d.sendHeartbeat()

	hbCtx, hbCancel := context.WithCancel(ctx)
	clipboardMessages := make(chan protocol.WSEnvelope, 16)
	clipboardDone := make(chan struct{})
	go func() {
		defer close(clipboardDone)
		for hbCtx.Err() == nil {
			select {
			case <-hbCtx.Done():
				return
			case env := <-clipboardMessages:
				if hbCtx.Err() == nil {
					d.handleEnvelope(hbCtx, env)
				}
			}
		}
	}()
	defer func() {
		hbCancel()
		<-clipboardDone
	}()
	go func() {
		ticker := time.NewTicker(6 * time.Second)
		pingTicker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		defer pingTicker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				d.sendHeartbeat()
			case <-pingTicker.C:
				d.writeMu.Lock()
				if d.conn == conn {
					_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
					_ = conn.WriteMessage(websocket.PingMessage, nil)
				}
				d.writeMu.Unlock()
			}
		}
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		var env protocol.WSEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		// Keep live fire-and-forget remote inputs strictly in WebSocket arrival order
		// by enqueueing them synchronously onto the ordered coalescing input worker.
		if env.Type == protocol.MsgRemoteInput && env.ReqID == "" {
			d.handleRemoteInputFast(env)
			continue
		}
		// Apply clipboard writes and pulls in arrival order without holding the WS reader.
		if env.Type == protocol.MsgClipboardSync || env.Type == protocol.MsgClipboardPullReq {
			select {
			case clipboardMessages <- env:
			case <-hbCtx.Done():
				return hbCtx.Err()
			}
			continue
		}
		go func(e protocol.WSEnvelope) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[daemon][PANIC] handleEnvelope type=%s recovered=%v", e.Type, r)
				}
			}()
			d.handleEnvelope(ctx, e)
		}(env)
	}
}

func (d *Daemon) pushClipboardChange(snapshot macos.ClipboardSnapshot) {
	if snapshot.Empty {
		return
	}
	_ = d.sendClipboard(snapshot, true)
}

func (d *Daemon) sendClipboard(snapshot macos.ClipboardSnapshot, auto bool) error {
	payload, _ := json.Marshal(protocol.ClipboardPushPayload{
		Kind: snapshot.Kind, Text: snapshot.Text, MimeType: snapshot.MimeType, ImageB64: snapshot.ImageB64,
		Width: snapshot.Width, Height: snapshot.Height, SHA256: snapshot.SHA256,
		SourceDevice: "mac", SourceNodeID: d.cfg.NodeID, SourceName: d.cfg.Name, AutoSync: auto,
	})
	return d.sendEnvelope(protocol.WSEnvelope{Type: protocol.MsgClipboardPush, Payload: payload})
}

func (d *Daemon) applyClipboardSync(ctx context.Context, payload protocol.ClipboardSyncPayload) error {
	item := payload.Item
	if d.clipboard == nil || (item.SourceNodeID == d.cfg.NodeID && !payload.AlsoPaste) {
		return nil
	}
	switch item.Kind {
	case protocol.ClipboardKindText:
		if err := d.clipboard.WriteText(ctx, item.Text, item.SHA256); err != nil {
			return err
		}
	case protocol.ClipboardKindImage:
		image, err := d.downloadClipboardImage(ctx, item)
		if err != nil {
			return err
		}
		if err := d.clipboard.WriteImage(ctx, item.MimeType, image, item.SHA256); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported clipboard kind")
	}
	if payload.OpenURL != "" && item.Kind == "text" && item.SourceDevice == "android" &&
		!item.AutoSync && item.TargetNodeID == d.cfg.NodeID && !payload.AlsoPaste &&
		(d.cfg.AutoOpenURLEnabled == nil || *d.cfg.AutoOpenURLEnabled) &&
		protocol.FirstWebURL(item.Text) == payload.OpenURL {
		return macos.OpenHandoffURL(ctx, payload.OpenURL)
	}
	if payload.AlsoPaste && ctx.Err() == nil {
		return macos.PressHotkey([]string{"cmd", "v"})
	}
	return nil
}

func (d *Daemon) downloadClipboardImage(ctx context.Context, item protocol.ClipboardItem) ([]byte, error) {
	if !protocol.IsSafeClipboardID(item.ID) || item.NodeImageURL != "/api/v1/node/clipboard/"+item.ID+"/image" {
		return nil, fmt.Errorf("invalid clipboard image URL")
	}
	endpoint := strings.TrimRight(d.cfg.ServerURL, "/") + item.NodeImageURL
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid clipboard image request")
	}
	req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	httpClient := http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("clipboard image download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("clipboard image download returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxClipboardImageBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > protocol.MaxClipboardImageBytes {
		return nil, fmt.Errorf("invalid clipboard image download size")
	}
	return raw, nil
}

func (d *Daemon) readClipboardForPull(ctx context.Context, raw json.RawMessage) protocol.ClipboardPullRespPayload {
	var req protocol.ClipboardPullReqPayload
	if json.Unmarshal(raw, &req) != nil {
		return protocol.ClipboardPullRespPayload{Error: "invalid clipboard pull request"}
	}
	if d.clipboard == nil {
		return protocol.ClipboardPullRespPayload{Error: "clipboard sync disabled"}
	}
	snap, err := d.clipboard.Read(ctx, req.IncludeImage)
	if err != nil {
		return protocol.ClipboardPullRespPayload{Error: "clipboard read failed"}
	}
	return protocol.ClipboardPullRespPayload{
		Empty: snap.Empty, Kind: snap.Kind, Text: snap.Text, MimeType: snap.MimeType,
		ImageB64: snap.ImageB64, Width: snap.Width, Height: snap.Height, SHA256: snap.SHA256,
	}
}

func (d *Daemon) sendEnvelope(env protocol.WSEnvelope) error {
	env.NodeID = d.cfg.NodeID
	if env.Timestamp == 0 {
		env.Timestamp = time.Now().Unix()
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if d.conn == nil {
		return fmt.Errorf("not connected")
	}
	_ = d.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return d.conn.WriteMessage(websocket.TextMessage, raw)
}

func (d *Daemon) sendReliableEnvelope(env protocol.WSEnvelope) {
	if err := d.sendEnvelope(env); err == nil {
		return
	}
	d.stateMu.Lock()
	if len(d.pendingReliable) >= 64 {
		d.pendingReliable = d.pendingReliable[1:]
	}
	d.pendingReliable = append(d.pendingReliable, env)
	d.stateMu.Unlock()
	log.Printf("[daemon] buffered %s (run=%s) for delivery after reconnect", env.Type, env.RunID)
}

func (d *Daemon) flushPendingReliable() {
	d.stateMu.Lock()
	if len(d.pendingReliable) == 0 {
		d.stateMu.Unlock()
		return
	}
	queued := make([]protocol.WSEnvelope, len(d.pendingReliable))
	copy(queued, d.pendingReliable)
	d.pendingReliable = nil
	d.stateMu.Unlock()

	var failed []protocol.WSEnvelope
	for _, env := range queued {
		if err := d.sendEnvelope(env); err != nil {
			failed = append(failed, env)
		} else {
			log.Printf("[daemon] flushed queued %s (run=%s) after reconnect", env.Type, env.RunID)
		}
	}
	if len(failed) > 0 {
		d.stateMu.Lock()
		d.pendingReliable = append(failed, d.pendingReliable...)
		d.stateMu.Unlock()
	}
}

func (d *Daemon) sendRegister() error {
	hostname, _ := os.Hostname()
	displays := macos.ListDisplays()
	w, h := macos.GetScreenSize()
	var lanAddrs []string
	var udpPort int
	var lanToken string
	var transferPort int
	if d.udpSrv != nil {
		lanAddrs = d.udpSrv.LANAddrs()
		udpPort = d.udpSrv.Port()
		lanToken = d.udpSrv.Token()
	}
	if srv := d.transfers.server; srv != nil {
		transferPort = srv.Port()
		if d.udpSrv == nil {
			lanAddrs = srv.LANAddrs()
			lanToken = srv.Token()
		}
	}
	d.stateMu.Lock()
	activeIDs := make([]string, 0, len(d.activeRuns))
	for runID := range d.activeRuns {
		activeIDs = append(activeIDs, runID)
	}
	d.stateMu.Unlock()

	var ompModels []string
	if models := d.ompModels.Snapshot(); models != nil {
		ompModels = *models
	}
	payload, _ := json.Marshal(protocol.NodeRegisterPayload{
		OMPModels:    ompModels,
		Name:         d.cfg.Name,
		GroupName:    d.cfg.GroupName,
		RoleTag:      d.cfg.RoleTag,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		Hostname:     hostname,
		Capabilities: macos.DetectCapabilities(d.cfg.ExtraTags),
		Executors:    []string{protocol.ExecutorCLI, protocol.ExecutorDesktop, protocol.ExecutorShell, protocol.ExecutorComputerUse},
		SandboxRoot:  d.runner.SandboxRoot,
		ScreenWidth:  w,
		ScreenHeight: h,
		Displays:     displays,
		Projects:     macos.ScanLocalProjects(d.runner.SandboxRoot),
		WakeTargets:  stream.WakeTargets(),
		LANAddrs:     lanAddrs,
		UDPPort:      udpPort,
		TransferPort: transferPort,
		LANToken:     lanToken,
		ActiveRunIDs: activeIDs,
		Version:      fmt.Sprintf("%s+#%s", BuildVersion, BuildNumber),
	})
	return d.sendEnvelope(protocol.WSEnvelope{
		Type:    protocol.MsgNodeRegister,
		Payload: payload,
	})
}

func (d *Daemon) liveAgentTasks() []protocol.LocalAgentTask {
	tasks := append(d.runner.AgyACP.LocalTasksSnapshot(), d.runner.CodexAppServer.LocalTasksSnapshot()...)
	return append(tasks, d.runner.OMPACP.LocalTasksSnapshot()...)
}

func mergeLiveAgentTasks(tasks, active []protocol.LocalAgentTask) []protocol.LocalAgentTask {
	type taskKey struct{ agent, id string }
	index := make(map[taskKey]int, len(tasks))
	for i, task := range tasks {
		index[taskKey{task.Agent, task.ID}] = i
	}
	for _, live := range active {
		if i, exists := index[taskKey{live.Agent, live.ID}]; exists {
			task := &tasks[i]
			task.Transport = live.Transport
			if live.Model != "" {
				task.Model = live.Model
			}
			if live.Status == "idle" && task.UpdatedAt > live.UpdatedAt {
				continue
			}
			task.Status, task.UpdatedAt = live.Status, live.UpdatedAt
			if task.ProjectPath == "" {
				task.ProjectPath = live.ProjectPath
			}
			task.PendingQuestions = live.PendingQuestions
			task.Blocked, task.IsBlocked, task.BlockedType = live.Blocked, live.IsBlocked, live.BlockedType
			task.BlockedPriority, task.BlockedReason = live.BlockedPriority, live.BlockedReason
			task.ActionRequired, task.BlockedSince, task.WaitingOn = live.ActionRequired, live.BlockedSince, live.WaitingOn
		} else {
			index[taskKey{live.Agent, live.ID}] = len(tasks)
			tasks = append(tasks, live)
		}
	}
	return tasks
}

func (d *Daemon) sendHeartbeat() {
	d.sendHeartbeatSnapshot(true)
}

func (d *Daemon) sendHeartbeatSnapshot(refresh bool) {
	d.heartbeatMu.Lock()
	defer d.heartbeatMu.Unlock()
	d.stateMu.Lock()
	busy := len(d.activeRuns) > 0
	var subID, summary string
	var latest time.Time
	for _, info := range d.activeRunMeta {
		if latest.IsZero() || info.StartedAt.After(latest) {
			latest = info.StartedAt
			subID = info.SubTaskID
			summary = info.Summary
		}
	}
	if len(d.activeRunMeta) > 1 && summary != "" {
		summary = fmt.Sprintf("(%d个并行) %s", len(d.activeRunMeta), summary)
	}
	d.stateMu.Unlock()

	status := protocol.NodeStatusIdle
	if busy {
		status = protocol.NodeStatusBusy
	}
	if refresh || d.heartbeatBase == nil {
		cpu, mem := macos.CollectBasicMetrics()
		agents, running, today := macos.ScanLocalAgentBaseline()
		d.heartbeatBase = &protocol.NodeHeartbeatPayload{
			CPUPercent: cpu, MemPercent: mem,
			Projects:    macos.ScanLocalProjects(d.runner.SandboxRoot),
			LocalAgents: agents, RunningAgentCount: running, TodayAgentCount: today,
		}
	}
	hb := *d.heartbeatBase
	hb.OMPModels = d.ompModels.Snapshot()
	hb.Status, hb.CurrentSubTaskID, hb.CurrentSummary = status, subID, summary
	now := time.Now()
	baseRunning, baseToday := macos.LocalAgentCounts(hb.LocalAgents, now)
	hb.LocalAgents = macos.OverlayAgyHookTasks(append([]protocol.LocalAgentTask(nil), hb.LocalAgents...))
	hb.LocalAgents = mergeLiveAgentTasks(hb.LocalAgents, d.liveAgentTasks())
	running, today := macos.LocalAgentCounts(hb.LocalAgents, now)
	hb.RunningAgentCount += running - baseRunning
	hb.TodayAgentCount += today - baseToday
	for _, ag := range hb.LocalAgents {
		if ag.IsBlocked || ag.Blocked {
			hb.BlockedAgentCount++
		}
	}
	if refresh && d.cfg.HeartbeatThumb && runtime.GOOS == "darwin" && !d.isLiveVideoStreaming() {
		if b64, _, _, err := macos.CaptureScreenJPEG(35, 480); err == nil {
			hb.ScreenPreviewB64 = b64
		}
	}
	payload, _ := json.Marshal(hb)
	_ = d.sendEnvelope(protocol.WSEnvelope{
		Type:    protocol.MsgNodeHeartbeat,
		Payload: payload,
	})
}

func (d *Daemon) handleEnvelope(ctx context.Context, env protocol.WSEnvelope) {
	switch env.Type {
	case protocol.MsgTransferIncoming:
		var item protocol.TransferItem
		if json.Unmarshal(env.Payload, &item) == nil {
			d.receiveTransfer(ctx, item)
		}
	case protocol.MsgNodeRegistered:
		var regAck protocol.NodeRegisteredPayload
		if json.Unmarshal(env.Payload, &regAck) == nil {
			if regAck.ScreenshotPolicy != nil {
				d.stateMu.Lock()
				d.screenshotPolicy = regAck.ScreenshotPolicy.Normalize()
				d.stateMu.Unlock()
				log.Printf("[daemon] synced server screenshot policy v%d (overrides=%d)", regAck.ScreenshotPolicy.Version, len(d.cfg.ScreenshotOverrides))
			}
			if regAck.DispatchPolicy != nil {
				norm := regAck.DispatchPolicy.Normalize()
				d.stateMu.Lock()
				d.dispatchPolicy = norm
				d.stateMu.Unlock()
				log.Printf("[daemon] synced server dispatch policy v%d (memory_pack=%v max_chars=%d)", norm.Version, norm.MemoryPack.Enabled, norm.MemoryPack.MaxChars)
			}
		}

	case protocol.MsgNodePolicyUpdated:
		var pol protocol.ScreenshotPolicyConfig
		if json.Unmarshal(env.Payload, &pol) == nil {
			norm := pol.Normalize()
			d.stateMu.Lock()
			d.screenshotPolicy = norm
			d.stateMu.Unlock()
			log.Printf("[daemon] updated screenshot policy v%d from server", norm.Version)
		}

	case protocol.MsgNodeDispatchPolicyUpdated:
		var dp protocol.DispatchPolicyConfig
		if json.Unmarshal(env.Payload, &dp) == nil {
			norm := dp.Normalize()
			d.stateMu.Lock()
			d.dispatchPolicy = norm
			d.stateMu.Unlock()
			log.Printf("[daemon] updated dispatch policy v%d from server (memory_pack=%v max_chars=%d)", norm.Version, norm.MemoryPack.Enabled, norm.MemoryPack.MaxChars)
		}

	case protocol.MsgTaskDispatch:
		var task protocol.TaskDispatchPayload
		if err := json.Unmarshal(env.Payload, &task); err != nil {
			return
		}
		d.handleTaskDispatch(ctx, task)

	case protocol.MsgTaskCancel:
		var cancelReq protocol.TaskCancelPayload
		if err := json.Unmarshal(env.Payload, &cancelReq); err != nil {
			return
		}
		d.stateMu.Lock()
		if fn, ok := d.activeRuns[cancelReq.RunID]; ok {
			fn()
		}
		d.stateMu.Unlock()

	case protocol.MsgThreadMessage:
		var msg protocol.ThreadMessagePayload
		if err := json.Unmarshal(env.Payload, &msg); err != nil {
			return
		}
		log.Printf("[daemon] thread message from controller: %s", msg.Content)
		// Subtask-scoped follow-up messages are actively re-dispatched by the center server;
		// only echo acknowledgement for bare node-level messages with no subtask context.
		if strings.TrimSpace(msg.SubTaskID) == "" {
			reply, _ := json.Marshal(protocol.ThreadMessagePayload{
				TaskID:    msg.TaskID,
				SubTaskID: msg.SubTaskID,
				NodeID:    d.cfg.NodeID,
				Sender:    "node",
				MsgType:   "text",
				Content:   fmt.Sprintf("已收到主控消息：%s", msg.Content),
			})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:      protocol.MsgThreadMessage,
				TaskID:    msg.TaskID,
				SubTaskID: msg.SubTaskID,
				Payload:   reply,
			})
		}

	case protocol.MsgApprovalDecision:
		var dec protocol.ApprovalDecisionPayload
		if err := json.Unmarshal(env.Payload, &dec); err != nil {
			return
		}
		d.stateMu.Lock()
		ch, ok := d.pendingApprovals[dec.ApprovalID]
		if ok {
			delete(d.pendingApprovals, dec.ApprovalID)
		}
		d.stateMu.Unlock()
		if ok {
			select {
			case ch <- dec.Decision:
			default:
			}
		}

	case protocol.MsgWebRTCSignal:
		if d.udpSrv == nil {
			return
		}
		var sig struct {
			Kind     string `json:"kind"`
			PeerAddr string `json:"peer_addr"`
		}
		if json.Unmarshal(env.Payload, &sig) == nil && sig.Kind == "udp_p2p_offer" {
			pubAddr := d.udpSrv.DiscoverPublicAddr()
			if sig.PeerAddr != "" {
				d.udpSrv.PunchTo(sig.PeerAddr)
			}
			ans, _ := json.Marshal(map[string]any{
				"kind":         "udp_p2p_answer",
				"peer_addr":    pubAddr,
				"wake_targets": stream.WakeTargets(),
				"lan_addrs":    d.udpSrv.LANAddrs(),
				"lan_token":    d.udpSrv.Token(),
			})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:    protocol.MsgWebRTCSignal,
				ReqID:   env.ReqID,
				Payload: ans,
			})
		}

	case protocol.MsgDiagDumpReq:
		dump, _ := json.Marshal(map[string]any{
			"node_id":   d.cfg.NodeID,
			"name":      d.cfg.Name,
			"os":        runtime.GOOS,
			"arch":      runtime.GOARCH,
			"displays":  macos.ListDisplays(),
			"dumped_at": time.Now().Format(time.RFC3339),
			"events":    diag.Snapshot(),
		})
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgDiagDumpResp,
			ReqID:   env.ReqID,
			Payload: dump,
		})

	case protocol.MsgAgyConvDetailReq:
		var req protocol.AgyConvDetailReqPayload
		_ = json.Unmarshal(env.Payload, &req)
		detail := macos.GetAntigravityConversationDetailPaged(req)
		for _, live := range d.liveAgentTasks() {
			if live.ID == req.ConversationID && (live.Status == "running" || live.UpdatedAt >= detail.UpdatedAt) {
				detail.Agent, detail.Status = live.Agent, live.Status
				if detail.Error != "" {
					detail.Title, detail.ProjectID, detail.Error = live.Title, live.ProjectID, ""
				}
				if live.Model != "" {
					detail.Model = live.Model
				}
				if live.Agent == protocol.ToolCodex || live.Agent == protocol.ToolOMP {
					detail.UpdatedAt = live.UpdatedAt
					if detail.ProjectID == "" {
						detail.ProjectID = live.ProjectID
					}
					if detail.ProjectPath == "" {
						detail.ProjectPath = live.ProjectPath
					}
				}
				detail.PendingQuestions = live.PendingQuestions
				detail.IsBlocked, detail.BlockedType, detail.BlockedPriority = live.IsBlocked, live.BlockedType, live.BlockedPriority
				detail.BlockedReason, detail.ActionRequired, detail.BlockedSince = live.BlockedReason, live.ActionRequired, live.BlockedSince
				break
			}
		}
		raw, _ := json.Marshal(detail)
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgAgyConvDetailResp,
			ReqID:   env.ReqID,
			Payload: raw,
		})

	case protocol.MsgAgyConvAnswerReq:
		var req protocol.AgyConvAnswerReqPayload
		_ = json.Unmarshal(env.Payload, &req)
		reqID := env.ReqID
		go func() {
			ansCtx, cancel := context.WithTimeout(ctx, 22*time.Second)
			defer cancel()
			resp, handled := d.runner.OMPACP.AnswerPendingQuestion(req.ConversationID, req)
			if !handled {
				resp, handled = d.runner.AgyACP.AnswerPendingQuestion(req.ConversationID, req)
			}
			if !handled {
				resp, handled = d.runner.CodexAppServer.AnswerPendingQuestion(req.ConversationID, req)
			}
			if !handled {
				resp = macos.AnswerAntigravityPendingQuestions(ansCtx, req)
			}
			raw, _ := json.Marshal(resp)
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:    protocol.MsgAgyConvAnswerResp,
				ReqID:   reqID,
				Payload: raw,
			})
			if resp.Delivered && !handled {
				// The desktop answer can change transcript state outside the ACP manager.
				go d.sendHeartbeat()
			}
		}()

	case protocol.MsgNodeFileReadReq:
		var req protocol.NodeFileReadReqPayload
		_ = json.Unmarshal(env.Payload, &req)
		resp := d.handleNodeFileRead(req)
		raw, _ := json.Marshal(resp)
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgNodeFileReadResp,
			ReqID:   env.ReqID,
			Payload: raw,
		})

	case protocol.MsgClipboardSync:
		var syncPayload protocol.ClipboardSyncPayload
		if json.Unmarshal(env.Payload, &syncPayload) == nil {
			if err := d.applyClipboardSync(ctx, syncPayload); err != nil && ctx.Err() == nil {
				log.Printf("[daemon] clipboard sync failed: %v", err)
			}
		}

	case protocol.MsgClipboardPullReq:
		resp := d.readClipboardForPull(ctx, env.Payload)
		if ctx.Err() != nil {
			return
		}
		raw, _ := json.Marshal(resp)
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type: protocol.MsgClipboardPullResp, ReqID: env.ReqID, Payload: raw,
		})

	case protocol.MsgUsageStatsReq:
		var req protocol.UsageStatsReqPayload
		_ = json.Unmarshal(env.Payload, &req)
		stats := macos.CollectLocalUsageStatsWithRequest(req)
		stats.NodeID = d.cfg.NodeID
		stats.NodeName = d.cfg.Name
		raw, _ := json.Marshal(stats)
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgUsageStatsResp,
			ReqID:   env.ReqID,
			Payload: raw,
		})

	case protocol.MsgRemoteStreamStart:
		var req protocol.RemoteStreamStartPayload
		_ = json.Unmarshal(env.Payload, &req)
		d.startRemoteStream(ctx, req)

	case "remote.relay_open":
		if d.udpSrv != nil {
			var req struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(env.Payload, &req)
			d.udpSrv.StartCloudRelay(ctx, d.cfg.ServerURL, d.cfg.Token, req.SessionID)
		}

	case protocol.MsgRemoteStreamStop:
		d.stopRemoteStream()

	case protocol.MsgRemoteStreamKeyframe:
		d.requestRemoteKeyFrame()

	case protocol.MsgRemoteScreenCapture:
		var req protocol.RemoteScreenCapturePayload
		_ = json.Unmarshal(env.Payload, &req)
		dispIdx := req.Display
		if dispIdx <= 0 {
			dispIdx = 1
		}
		b64, w, h, displays, err := macos.CaptureDisplayJPEG(dispIdx, req.Quality, req.MaxWidth)
		if err != nil {
			log.Printf("[daemon] screen capture error: %v", err)
			resP, _ := json.Marshal(protocol.RemoteActionResultPayload{OK: false, Error: err.Error()})
			_ = d.sendEnvelope(protocol.WSEnvelope{Type: protocol.MsgRemoteActionResult, ReqID: env.ReqID, Payload: resP})
			return
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", dispIdx, b64)))
		frameHash := hex.EncodeToString(sum[:8])
		frame := protocol.RemoteScreenFramePayload{
			Display:    dispIdx,
			Displays:   displays,
			Width:      w,
			Height:     h,
			Format:     "jpeg",
			FrameHash:  frameHash,
			CapturedAt: time.Now().UnixMilli(),
		}
		if req.LastHash != "" && req.LastHash == frameHash {
			frame.Unchanged = true
		} else {
			frame.DataB64 = b64
		}
		frameP, _ := json.Marshal(frame)
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgRemoteScreenFrame,
			ReqID:   env.ReqID,
			Payload: frameP,
		})

	case protocol.MsgRemoteInput:
		d.handleRemoteInputSync(env)

	case protocol.MsgRemoteTermExec:
		var req protocol.RemoteTermExecPayload
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return
		}
		termCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		exitCode, _ := d.runner.RunRemoteTerm(termCtx, req, func(chunk string) {
			outP, _ := json.Marshal(protocol.RemoteTermOutputPayload{
				SessionID: req.SessionID,
				Chunk:     chunk,
				Done:      false,
			})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:    protocol.MsgRemoteTermOutput,
				ReqID:   env.ReqID,
				Payload: outP,
			})
		})
		doneP, _ := json.Marshal(protocol.RemoteTermOutputPayload{
			SessionID: req.SessionID,
			ExitCode:  exitCode,
			Done:      true,
		})
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgRemoteTermOutput,
			ReqID:   env.ReqID,
			Payload: doneP,
		})
	}
}

func (d *Daemon) isLiveVideoStreaming() bool {
	d.stateMu.Lock()
	cloudH264 := d.streamingH264
	d.stateMu.Unlock()
	if cloudH264 {
		return true
	}
	return d.udpSrv != nil && d.udpSrv.IsStreaming()
}

func isContinuousRemoteInput(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "move", "mouse_drag", "mouse_down", "scroll":
		return true
	default:
		return false
	}
}

// handleRemoteInputFast runs directly on the WS read loop for fire-and-forget remote inputs
// (ReqID == "") so mouse_down -> mouse_drag -> mouse_up arrive at the ordered coalescing queue
// in exact arrival order without spawning competing goroutines or triggering full screenshots.
func (d *Daemon) handleRemoteInputFast(env protocol.WSEnvelope) {
	var act protocol.ComputerUseAction
	if err := json.Unmarshal(env.Payload, &act); err != nil {
		return
	}
	d.stateMu.Lock()
	if d.streamingH264 {
		d.streamLastTouch = time.Now()
	}
	d.stateMu.Unlock()

	if d.isLiveVideoStreaming() || isContinuousRemoteInput(act.Action) {
		macos.EnqueueGUIAction(act, func(err error) {
			resP, _ := json.Marshal(protocol.RemoteActionResultPayload{OK: false, Error: err.Error()})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:    protocol.MsgRemoteActionResult,
				Payload: resP,
			})
		})
		return
	}
	// Non-video JPEG fallback for discrete result-changing actions (click / mouse_up / hotkey / type)
	go d.handleRemoteInputSync(env)
}

func (d *Daemon) handleRemoteInputSync(env protocol.WSEnvelope) {
	var act protocol.ComputerUseAction
	if err := json.Unmarshal(env.Payload, &act); err != nil {
		return
	}
	dispIdx := act.Display
	if dispIdx <= 0 {
		dispIdx = 1
	}
	err := macos.ExecuteGUIAction(act)
	res := protocol.RemoteActionResultPayload{OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	} else {
		d.stateMu.Lock()
		if d.streamingH264 {
			// Active user input keeps the Cloud H.264 stream alive so it NEVER freezes mid-session!
			d.streamLastTouch = time.Now()
		}
		d.stateMu.Unlock()
		// Never trigger expensive full-screen screencapture+sips when H.264 video (Cloud or UDP)
		// is active OR during continuous drag/move/scroll gestures!
		if !d.isLiveVideoStreaming() && !isContinuousRemoteInput(act.Action) {
			time.Sleep(60 * time.Millisecond)
			if b64, w, h, displays, sErr := macos.CaptureDisplayJPEG(dispIdx, 40, 860); sErr == nil {
				sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", dispIdx, b64)))
				if env.ReqID != "" {
					res.ScreenshotB64 = b64
				}
				frameP, _ := json.Marshal(protocol.RemoteScreenFramePayload{
					Display:    dispIdx,
					Displays:   displays,
					Width:      w,
					Height:     h,
					Format:     "jpeg",
					DataB64:    b64,
					FrameHash:  hex.EncodeToString(sum[:8]),
					CapturedAt: time.Now().UnixMilli(),
				})
				_ = d.sendEnvelope(protocol.WSEnvelope{
					Type:    protocol.MsgRemoteScreenFrame,
					ReqID:   env.ReqID,
					Payload: frameP,
				})
			}
		}
	}
	if env.ReqID != "" || err != nil {
		resP, _ := json.Marshal(res)
		_ = d.sendEnvelope(protocol.WSEnvelope{
			Type:    protocol.MsgRemoteActionResult,
			ReqID:   env.ReqID,
			Payload: resP,
		})
	}
}

func (d *Daemon) requestRemoteKeyFrame() {
	now := time.Now()
	d.stateMu.Lock()
	var kch chan struct{}
	if d.streamingH264 && d.streamCancel != nil {
		d.streamLastTouch = now
		if now.Sub(d.streamLastKeyReq) >= 500*time.Millisecond {
			d.streamLastKeyReq = now
			kch = d.streamKeyCh
		}
	}
	d.stateMu.Unlock()
	if kch != nil {
		select {
		case kch <- struct{}{}:
		default:
		}
	}
}

func (d *Daemon) stopRemoteStream() {
	d.stateMu.Lock()
	if d.streamCancel != nil {
		d.streamCancel()
		d.streamCancel = nil
	}
	d.streamKeyCh = nil
	d.streamParamsKey = ""
	d.streamingH264 = false
	d.stateMu.Unlock()
}

// startRemoteStream continuously pushes adaptive frames over WebSocket (no HTTP polling overhead!):
// - In Cloud H.264 mode: renewable 180s activity lease (refreshed on keepalive & every user input) + zero-restart IDR refresh!
func (d *Daemon) startRemoteStream(parentCtx context.Context, req protocol.RemoteStreamStartPayload) {
	dispIdx := req.Display
	if dispIdx <= 0 {
		dispIdx = 1
	}
	fps := req.FPS
	if fps <= 0 {
		fps = 6
	}
	if fps > 12 {
		fps = 12
	}
	quality := req.Quality
	if quality <= 0 {
		quality = 38
	}
	maxWidth := req.MaxWidth
	if maxWidth <= 0 {
		maxWidth = 860
	}

	// Fast hardware H.264 High-Profile Cloud Relay mode (sharp 1080p text cleanly under 3Mbps ceiling after Base64)
	if strings.EqualFold(req.Codec, "h264") && stream.FindCaptureBinary() != "" {
		h264FPS := req.FPS
		if h264FPS <= 0 || h264FPS > 24 {
			h264FPS = 24
		}
		bitrate := req.BitrateKbps
		if bitrate <= 0 {
			bitrate = 1200
		}
		if bitrate > 1500 {
			bitrate = 1500
		}
		h264Width := req.MaxWidth
		if h264Width <= 0 {
			h264Width = 1920
		}
		paramsKey := fmt.Sprintf("h264:%d:%d:%d:%d", dispIdx, h264FPS, bitrate, h264Width)

		// Non-disruptive keepalive refresh: if the exact same Cloud H.264 stream is already running,
		// just extend its lease AND emit an instant fresh IDR keyframe without killing visor-capture!
		d.stateMu.Lock()
		if d.streamingH264 && d.streamCancel != nil && d.streamParamsKey == paramsKey {
			d.streamLastTouch = time.Now()
			kch := d.streamKeyCh
			d.stateMu.Unlock()
			if kch != nil {
				select {
				case kch <- struct{}{}:
				default:
				}
			}
			diag.Record("cloud", "h264_keepalive", map[string]any{"disp": dispIdx})
			return
		}
		d.stateMu.Unlock()

		d.stopRemoteStream()
		streamCtx, cancel := context.WithCancel(parentCtx)
		keyCh := make(chan struct{}, 4)

		d.stateMu.Lock()
		d.streamCancel = cancel
		d.streamKeyCh = keyCh
		d.streamParamsKey = paramsKey
		d.streamLastTouch = time.Now()
		d.streamingH264 = true
		d.stateMu.Unlock()
		diag.Record("cloud", "h264_start", map[string]any{
			"disp": dispIdx, "fps": h264FPS, "kbps": bitrate, "width": h264Width,
		})
		displays := macos.ListDisplays()
		w, h := 1920, 1080
		for _, di := range displays {
			if di.Index == dispIdx {
				w, h = int(di.Width), int(di.Height)
				break
			}
		}
		// Idle watchdog: only expire if no keepalive AND no user input for 180 consecutive seconds
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-streamCtx.Done():
					return
				case <-ticker.C:
					d.stateMu.Lock()
					idle := time.Since(d.streamLastTouch)
					d.stateMu.Unlock()
					if idle > 180*time.Second {
						diag.Record("cloud", "h264_idle_stop", map[string]any{"idle_s": int(idle.Seconds())})
						cancel()
						return
					}
				}
			}
		}()
		go func() {
			defer func() {
				cancel()
				d.stateMu.Lock()
				if d.streamKeyCh == keyCh {
					d.streamCancel = nil
					d.streamingH264 = false
					d.streamKeyCh = nil
					d.streamParamsKey = ""
				}
				d.stateMu.Unlock()
			}()
			type cloudH264Frame struct {
				au       []byte
				keyFrame bool
			}
			frameCh := make(chan cloudH264Frame, 3)
			sendDone := make(chan struct{})
			var needKeyFrame atomic.Bool
			needKeyFrame.Store(true)
			var lastDropKeyReqMu sync.Mutex
			var lastDropKeyReq time.Time
			triggerKeyRecovery := func(restarting bool) {
				lastDropKeyReqMu.Lock()
				shouldReq := restarting || time.Since(lastDropKeyReq) >= 800*time.Millisecond
				if shouldReq {
					lastDropKeyReq = time.Now()
				}
				lastDropKeyReqMu.Unlock()
				if shouldReq {
					select {
					case keyCh <- struct{}{}:
					default:
					}
				}
			}
			go func() {
				defer close(sendDone)
				for {
					select {
					case <-streamCtx.Done():
						return
					case fr := <-frameCh:
						var frameDisplays []protocol.DisplayInfo
						if fr.keyFrame {
							frameDisplays = displays
						}
						frameP, _ := json.Marshal(protocol.RemoteScreenFramePayload{
							Display:    dispIdx,
							Displays:   frameDisplays,
							Width:      w,
							Height:     h,
							Format:     "h264",
							KeyFrame:   fr.keyFrame,
							DataB64:    base64.StdEncoding.EncodeToString(fr.au),
							CapturedAt: time.Now().UnixMilli(),
						})
						sendStart := time.Now()
						if err := d.sendEnvelope(protocol.WSEnvelope{
							Type:    protocol.MsgRemoteScreenFrame,
							Payload: frameP,
						}); err != nil {
							cancel()
							return
						}
						// Large IDR keyframes (50-100KB raw) legitimately take 150-350ms on a 3Mbps cloud link;
						// do not mistake normal IDR upload time for congestion and trigger an IDR self-storm.
						writeElapsed := time.Since(sendStart)
						congested := (!fr.keyFrame && writeElapsed > 180*time.Millisecond && len(frameCh) >= 2) ||
							(fr.keyFrame && writeElapsed > 500*time.Millisecond && len(frameCh) >= 2)
						if congested {
							droppedStale := false
							for {
								select {
								case stale := <-frameCh:
									if stale.keyFrame {
										select {
										case frameCh <- stale:
										default:
										}
										goto doneDrainStale
									}
									droppedStale = true
								default:
									goto doneDrainStale
								}
							}
						doneDrainStale:
							if droppedStale {
								needKeyFrame.Store(true)
								triggerKeyRecovery(false)
							}
						}
					}
				}
			}()
			onCaptureRestart := func() {
				needKeyFrame.Store(true)
				triggerKeyRecovery(true)
			}
			stream.RunH264CaptureWithRetry(streamCtx, "cloud", dispIdx, h264FPS, bitrate, h264Width, keyCh, onCaptureRestart, func(au []byte, keyFrame bool) bool {
				if streamCtx.Err() != nil {
					return false
				}
				if keyFrame {
					needKeyFrame.Store(false)
					// Fresh IDR supersedes any stale queued frames so Cloud H.264 snaps straight to real-time
					for {
						select {
						case <-frameCh:
						default:
							goto enqueueKey
						}
					}
				enqueueKey:
					select {
					case frameCh <- cloudH264Frame{au: au, keyFrame: true}:
					case <-streamCtx.Done():
						return false
					default:
					}
					return true
				}
				if needKeyFrame.Load() {
					// Skip orphaned P-frames until the requested IDR arrives so we don't waste bandwidth or stall MediaCodec
					triggerKeyRecovery(false)
					return true
				}
				select {
				case frameCh <- cloudH264Frame{au: au, keyFrame: false}:
				default:
					// Cloud WS send queue is congested: drop P-frame and wait cleanly for an immediate IDR
					needKeyFrame.Store(true)
					triggerKeyRecovery(false)
				}
				return true
			})
			cancel()
			<-sendDone
		}()
		return
	}

	d.stopRemoteStream()
	streamCtx, cancel := context.WithTimeout(parentCtx, 180*time.Second)
	d.stateMu.Lock()
	d.streamCancel = cancel
	d.streamLastTouch = time.Now()
	d.stateMu.Unlock()

	go func() {
		defer cancel()
		frameInterval := time.Second / time.Duration(fps)
		var lastHash string
		var idleStreak int
		sentHD := false

		for {
			select {
			case <-streamCtx.Done():
				return
			default:
			}
			t0 := time.Now()

			b64, w, h, displays, err := macos.CaptureDisplayJPEG(dispIdx, quality, maxWidth)
			if err != nil {
				time.Sleep(500 * time.Millisecond)
				continue
			}

			sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", dispIdx, b64)))
			curHash := hex.EncodeToString(sum[:8])

			if curHash != lastHash {
				lastHash = curHash
				idleStreak = 0
				sentHD = false
				frameP, _ := json.Marshal(protocol.RemoteScreenFramePayload{
					Display:    dispIdx,
					Displays:   displays,
					Width:      w,
					Height:     h,
					Format:     "jpeg",
					DataB64:    b64,
					FrameHash:  curHash,
					CapturedAt: time.Now().UnixMilli(),
				})
				if err := d.sendEnvelope(protocol.WSEnvelope{
					Type:    protocol.MsgRemoteScreenFrame,
					Payload: frameP,
				}); err != nil {
					return
				}
			} else {
				idleStreak++
				// Once the screen has settled (~600ms), send 1 crisp HD frame for sharp text reading!
				if !sentHD && idleStreak >= 3 && maxWidth < 1280 {
					sentHD = true
					if hdB64, hw, hh, hDisp, hErr := macos.CaptureDisplayJPEG(dispIdx, 62, 1280); hErr == nil {
						frameP, _ := json.Marshal(protocol.RemoteScreenFramePayload{
							Display:    dispIdx,
							Displays:   hDisp,
							Width:      hw,
							Height:     hh,
							Format:     "jpeg",
							DataB64:    hdB64,
							FrameHash:  curHash,
							CapturedAt: time.Now().UnixMilli(),
						})
						_ = d.sendEnvelope(protocol.WSEnvelope{
							Type:    protocol.MsgRemoteScreenFrame,
							Payload: frameP,
						})
					}
				}
			}

			elapsed := time.Since(t0)
			// Slow down polling slightly when screen is totally static to save Mac CPU
			targetWait := frameInterval
			if idleStreak > 6 {
				targetWait = 350 * time.Millisecond
			}
			if wait := targetWait - elapsed; wait > 0 {
				select {
				case <-time.After(wait):
				case <-streamCtx.Done():
					return
				}
			}
		}
	}()
}

func (d *Daemon) handleTaskDispatch(parentCtx context.Context, task protocol.TaskDispatchPayload) {
	runCtx, cancel := context.WithCancel(parentCtx)
	src := task.SourceLabel
	if src == "" {
		src = "主控"
	}
	runSummary := fmt.Sprintf("正在: [来自「%s」派给你的事] %s", src, task.Title)

	d.stateMu.Lock()
	d.activeRuns[task.RunID] = cancel
	d.activeRunMeta[task.RunID] = activeRunInfo{
		SubTaskID: task.SubTaskID,
		Summary:   runSummary,
		StartedAt: time.Now(),
	}
	d.stateMu.Unlock()

	defer func() {
		cancel()
		d.stateMu.Lock()
		delete(d.activeRuns, task.RunID)
		delete(d.activeRunMeta, task.RunID)
		d.stateMu.Unlock()
		d.sendHeartbeat()
	}()

	d.sendReliableEnvelope(protocol.WSEnvelope{
		Type:      protocol.MsgRunStarted,
		TaskID:    task.TaskID,
		SubTaskID: task.SubTaskID,
		RunID:     task.RunID,
	})

	effRule := d.EffectiveScreenshotRule(task.ExecutorType, task.ScreenshotRule)
	task.ScreenshotRule = &effRule
	effMem := d.EffectiveMemoryPackConfig(task.MemoryPack)
	task.MemoryPack = &effMem

	var (
		sessionMu     sync.Mutex
		boundProjID   = strings.TrimSpace(task.ProjectID)
		boundConvID   = strings.TrimSpace(task.ConversationID)
		logTailMu     sync.Mutex
		logTailBuf    strings.Builder
		resMetaMu     sync.Mutex
		resultText    string
		stepLogs      []string
		artifactPaths []string
		errorMsg      string
	)

	status, exitCode, summary := d.runner.ExecuteTask(runCtx, task, executor.Callbacks{
		OnLog: func(stream, chunk string) {
			logTailMu.Lock()
			if logTailBuf.Len() > 4096 {
				s := logTailBuf.String()
				logTailBuf.Reset()
				logTailBuf.WriteString(s[len(s)-2048:])
			}
			logTailBuf.WriteString(chunk)
			logTailMu.Unlock()

			lp, _ := json.Marshal(protocol.RunLogPayload{Stream: stream, Chunk: chunk})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:      protocol.MsgRunLog,
				TaskID:    task.TaskID,
				SubTaskID: task.SubTaskID,
				RunID:     task.RunID,
				Payload:   lp,
			})
		},
		OnArtifact: func(name, mimeType, dataB64 string) {
			ap, _ := json.Marshal(protocol.RunArtifactPayload{
				Name:     name,
				MimeType: mimeType,
				DataB64:  dataB64,
			})
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:      protocol.MsgRunArtifact,
				TaskID:    task.TaskID,
				SubTaskID: task.SubTaskID,
				RunID:     task.RunID,
				Payload:   ap,
			})
		},
		OnArtifactMeta: func(art protocol.RunArtifactPayload) {
			ap, _ := json.Marshal(art)
			_ = d.sendEnvelope(protocol.WSEnvelope{
				Type:      protocol.MsgRunArtifact,
				TaskID:    task.TaskID,
				SubTaskID: task.SubTaskID,
				RunID:     task.RunID,
				Payload:   ap,
			})
		},
		OnSessionBound: func(projectID, conversationID, agentTool string) {
			cid := strings.TrimSpace(conversationID)
			pid := strings.TrimSpace(projectID)
			if cid == "" && pid == "" {
				return
			}
			sessionMu.Lock()
			if pid != "" {
				boundProjID = pid
			}
			if cid != "" {
				boundConvID = cid
			}
			curPid, curCid := boundProjID, boundConvID
			sessionMu.Unlock()
			sp, _ := json.Marshal(protocol.RunSessionBoundPayload{
				ProjectID:      curPid,
				ConversationID: curCid,
				AgentTool:      agentTool,
			})
			d.sendReliableEnvelope(protocol.WSEnvelope{
				Type:      protocol.MsgRunSessionBound,
				TaskID:    task.TaskID,
				SubTaskID: task.SubTaskID,
				RunID:     task.RunID,
				Payload:   sp,
			})
		},
		OnNeedApproval: func(toolName, description, commandPreview string) (bool, error) {
			aprID := "apr_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
			ch := make(chan string, 1)
			d.stateMu.Lock()
			d.pendingApprovals[aprID] = ch
			d.stateMu.Unlock()
			defer func() {
				d.stateMu.Lock()
				delete(d.pendingApprovals, aprID)
				d.stateMu.Unlock()
			}()

			ap, _ := json.Marshal(protocol.ApprovalRequestPayload{
				ApprovalID:     aprID,
				TaskID:         task.TaskID,
				SubTaskID:      task.SubTaskID,
				RunID:          task.RunID,
				NodeID:         d.cfg.NodeID,
				ToolName:       toolName,
				Description:    description,
				CommandPreview: commandPreview,
			})
			if err := d.sendEnvelope(protocol.WSEnvelope{
				Type:      protocol.MsgApprovalRequest,
				TaskID:    task.TaskID,
				SubTaskID: task.SubTaskID,
				RunID:     task.RunID,
				Payload:   ap,
			}); err != nil {
				return false, err
			}

			select {
			case decision := <-ch:
				return decision == "approve", nil
			case <-time.After(10 * time.Minute):
				return false, fmt.Errorf("approval timed out")
			case <-runCtx.Done():
				return false, runCtx.Err()
			}
		},
		OnResultMeta: func(resText string, steps []string, artPaths []string, errMsg string) {
			resMetaMu.Lock()
			resultText = resText
			stepLogs = steps
			artifactPaths = artPaths
			errorMsg = errMsg
			resMetaMu.Unlock()
		},
	})

	sessionMu.Lock()
	finalProjID, finalConvID := boundProjID, boundConvID
	sessionMu.Unlock()

	resMetaMu.Lock()
	finalResultText := resultText
	finalStepLogs := stepLogs
	finalArtPaths := artifactPaths
	finalErrMsg := errorMsg
	resMetaMu.Unlock()
	if strings.TrimSpace(finalResultText) == "" {
		finalResultText = strings.TrimSpace(summary)
	}

	logTailMu.Lock()
	tailStr := logTailBuf.String()
	logTailMu.Unlock()

	var blockedReason, waitingOn string
	if isBlocked, waitCat, reason := protocol.ClassifyBlockerFromExecution(status, exitCode, summary, tailStr); isBlocked {
		blockedReason = reason
		waitingOn = waitCat
		if status == protocol.StatusFailed {
			status = protocol.StatusBlocked
		}
	}

	cp, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:         status,
		ExitCode:       exitCode,
		Summary:        summary,
		ResultText:     finalResultText,
		StepLogs:       finalStepLogs,
		ArtifactPaths:  finalArtPaths,
		ErrorMessage:   finalErrMsg,
		BlockedReason:  blockedReason,
		WaitingOn:      waitingOn,
		ProjectID:      finalProjID,
		ConversationID: finalConvID,
	})
	d.sendReliableEnvelope(protocol.WSEnvelope{
		Type:      protocol.MsgRunCompleted,
		TaskID:    task.TaskID,
		SubTaskID: task.SubTaskID,
		RunID:     task.RunID,
		Payload:   cp,
	})
}
