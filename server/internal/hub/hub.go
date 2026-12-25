package hub

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/server/internal/notifier"
	"github.com/imchao9/visor/shared/protocol"
)

var ErrNodeOffline = errors.New("target node is offline")

var upgrader = websocket.Upgrader{
	ReadBufferSize:  64 * 1024,
	WriteBufferSize: 64 * 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type wsClient struct {
	allowedNodes map[string]bool
	id           string
	conn         *websocket.Conn
	send         chan []byte
	screenSend   chan []byte
	screenSubs   map[string]time.Time
	closeOnce    sync.Once
	closed       bool
	mu           sync.Mutex
}

const (
	screenSubLeaseDuration = 210 * time.Second
	screenQueueMaxPFrames  = 3
	hubKeyFrameMinInterval = 800 * time.Millisecond
)

func (c *wsClient) subscribeScreen(nodeID string) {
	if nodeID == "" {
		return
	}
	c.mu.Lock()
	if c.screenSubs == nil {
		c.screenSubs = make(map[string]time.Time)
	}
	c.screenSubs[nodeID] = time.Now()
	c.mu.Unlock()
}

func (c *wsClient) refreshScreenSubIfActive(nodeID string) {
	if nodeID == "" {
		return
	}
	c.mu.Lock()
	if c.screenSubs != nil {
		if _, ok := c.screenSubs[nodeID]; ok {
			c.screenSubs[nodeID] = time.Now()
		}
	}
	c.mu.Unlock()
}

func (c *wsClient) unsubscribeScreen(nodeID string) bool {
	if nodeID == "" {
		return false
	}
	c.mu.Lock()
	_, existed := c.screenSubs[nodeID]
	if existed {
		delete(c.screenSubs, nodeID)
	}
	c.mu.Unlock()
	return existed
}

func (c *wsClient) clearScreenSubs() []string {
	c.mu.Lock()
	var nodes []string
	for nodeID := range c.screenSubs {
		nodes = append(nodes, nodeID)
	}
	c.screenSubs = nil
	c.mu.Unlock()
	return nodes
}

func (c *wsClient) isSubscribedToScreen(nodeID string, now time.Time) bool {
	if nodeID == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.screenSubs == nil {
		return false
	}
	ts, ok := c.screenSubs[nodeID]
	if !ok {
		return false
	}
	if now.Sub(ts) > screenSubLeaseDuration {
		delete(c.screenSubs, nodeID)
		return false
	}
	return true
}

func (c *wsClient) closeSend() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		close(c.send)
		c.mu.Unlock()
	})
}

func (c *wsClient) writePump() {
	ticker := time.NewTicker(25 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		// Prioritize control/event/input messages over live video frames so bursts never stall interactions
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
			continue
		default:
		}
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case frame := <-c.screenSend:
			_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if err := c.conn.WriteMessage(websocket.TextMessage, frame); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *wsClient) enqueue(data []byte) bool {
	return c.enqueueWithMaxDepth(data, 0)
}

func (c *wsClient) enqueueWithMaxDepth(data []byte, maxDepth int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	if maxDepth > 0 && len(c.send) >= maxDepth {
		return false
	}
	select {
	case c.send <- data:
		return true
	default:
		return false
	}
}

// enqueueScreenFrame uses a dedicated tight video queue so:
// 1. Fresh IDR keyframes evict all stale queued video frames immediately (zero backlog);
// 2. Congested P-frames drop cleanly at depth >= screenQueueMaxPFrames and signal dropped=true for fast IDR recovery;
// 3. Control/chat/input messages in c.send are never dropped or stalled by video bursts.
func (c *wsClient) enqueueScreenFrame(data []byte, isKeyFrame bool) (sent bool, dropped bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false, false
	}
	if c.screenSend == nil {
		if !isKeyFrame && len(c.send) >= 4 {
			return false, true
		}
		select {
		case c.send <- data:
			return true, false
		default:
			return false, !isKeyFrame
		}
	}
	if isKeyFrame {
		for {
			select {
			case <-c.screenSend:
			default:
				goto pushKey
			}
		}
	pushKey:
		select {
		case c.screenSend <- data:
			return true, false
		default:
			return false, false
		}
	}
	if len(c.screenSend) >= screenQueueMaxPFrames {
		return false, true
	}
	select {
	case c.screenSend <- data:
		return true, false
	default:
		return false, true
	}
}

type nodeAgentSnapshot struct {
	Projects          []protocol.LocalProject
	LocalAgents       []protocol.LocalAgentTask
	RunningAgentCount int
	BlockedAgentCount int
	TodayAgentCount   int
}

type visionTargetHint struct {
	Display  int
	PointerX float64
	PointerY float64
}

type agyDispatchOptions struct {
	model, effort, mode string
}

type preInjectedMemoryEntry struct {
	Block string
	Meta  *protocol.MemoryPackReport
}

type subTaskLiveState struct {
	Activity  string
	StepCount int
	StartedAt int64
	UpdatedAt int64
}

type Hub struct {
	store        *db.Store
	artifactsDir string
	notifier     *notifier.BlockerNotifier

	mu                      sync.RWMutex
	nodes                   map[string]*wsClient
	apps                    map[string]*wsClient
	agentSnaps              map[string]nodeAgentSnapshot
	visionHints             map[string]visionTargetHint
	preMemoryPacks          map[string]preInjectedMemoryEntry
	agyOptions              map[string]agyDispatchOptions
	subLive                 map[string]subTaskLiveState
	maxRetriesBeforeBlocked int
	stallTimeoutSec         int64
	localStallTimeoutSec    int64

	clipboardMu        sync.Mutex
	clipboardPullNodes map[string]string // guarded by diagMu
	diagMu             sync.Mutex
	diagWaiters        map[string]chan json.RawMessage
	lastKeyReqAt       map[string]time.Time

	relayMu sync.Mutex
	relays  map[string]*relaySession

	onRunCompleted func(task model.Task, sub model.SubTask, cp protocol.RunCompletedPayload)

	stopCh    chan struct{}
	closeOnce sync.Once
}

func (h *Hub) SetRunCompletedHook(fn func(task model.Task, sub model.SubTask, cp protocol.RunCompletedPayload)) {
	h.mu.Lock()
	h.onRunCompleted = fn
	h.mu.Unlock()
}

func safeGo(label string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[hub][PANIC] goroutine=%s recovered=%v", label, r)
			}
		}()
		fn()
	}()
}

func New(store *db.Store, artifactsDir string) *Hub {
	_ = os.MkdirAll(filepath.Join(artifactsDir, "clipboard"), 0o700)
	_ = os.MkdirAll(filepath.Join(artifactsDir, "previews"), 0o755)
	_ = os.MkdirAll(filepath.Join(artifactsDir, "runs"), 0o755)
	h := &Hub{
		store:              store,
		artifactsDir:       artifactsDir,
		nodes:              make(map[string]*wsClient),
		apps:               make(map[string]*wsClient),
		agentSnaps:         make(map[string]nodeAgentSnapshot),
		visionHints:        make(map[string]visionTargetHint),
		preMemoryPacks:     make(map[string]preInjectedMemoryEntry),
		subLive:            make(map[string]subTaskLiveState),
		diagWaiters:        make(map[string]chan json.RawMessage),
		clipboardPullNodes: make(map[string]string),
		lastKeyReqAt:       make(map[string]time.Time),
		stopCh:             make(chan struct{}),
	}
	h.initBlockerSupport()
	go h.watchdogLoop()
	return h
}

// SetTaskVisionHint remembers which display & touch point a remote-control vision task targets.
func (h *Hub) SetTaskVisionHint(taskID string, display int, pointerX, pointerY float64) {
	if strings.TrimSpace(taskID) == "" {
		return
	}
	h.mu.Lock()
	h.visionHints[taskID] = visionTargetHint{
		Display:  display,
		PointerX: pointerX,
		PointerY: pointerY,
	}
	h.mu.Unlock()
}

// SetTaskPreMemoryPack caches a client-collected memory pack for upcoming dispatch of taskID.
func (h *Hub) SetTaskPreMemoryPack(taskID, block string, meta *protocol.MemoryPackReport) {
	taskID = strings.TrimSpace(taskID)
	block = strings.TrimSpace(block)
	if taskID == "" || block == "" {
		return
	}
	var metaCopy *protocol.MemoryPackReport
	if meta != nil {
		cp := *meta
		metaCopy = &cp
	}
	h.mu.Lock()
	if len(h.preMemoryPacks) > 256 {
		h.preMemoryPacks = make(map[string]preInjectedMemoryEntry)
	}
	h.preMemoryPacks[taskID] = preInjectedMemoryEntry{Block: block, Meta: metaCopy}
	h.mu.Unlock()
}

// SetTaskAgyOptions keeps execution-only overrides for subsequent dispatch in this server process.
func (h *Hub) SetTaskAgyOptions(taskID, modelID, effort, mode string) {
	opts := agyDispatchOptions{strings.TrimSpace(modelID), strings.TrimSpace(effort), strings.TrimSpace(mode)}
	if opts == (agyDispatchOptions{}) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.agyOptions == nil {
		h.agyOptions = make(map[string]agyDispatchOptions)
	}
	h.agyOptions[taskID] = opts
}

func (h *Hub) ClearTaskAgyOptions(taskID string) {
	h.mu.Lock()
	delete(h.agyOptions, taskID)
	h.mu.Unlock()
}

func (h *Hub) EnrichNode(n *model.Node) {
	if n == nil {
		return
	}
	h.mu.RLock()
	snap, ok := h.agentSnaps[n.ID]
	h.mu.RUnlock()
	if ok {
		n.Projects = snap.Projects
		n.LocalAgents = snap.LocalAgents
		n.RunningAgentCount = snap.RunningAgentCount
		n.BlockedAgentCount = snap.BlockedAgentCount
		n.TodayAgentCount = snap.TodayAgentCount
	}
}

func (h *Hub) EnrichNodes(nodes []model.Node) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for i := range nodes {
		if snap, ok := h.agentSnaps[nodes[i].ID]; ok {
			nodes[i].Projects = snap.Projects
			nodes[i].LocalAgents = snap.LocalAgents
			nodes[i].RunningAgentCount = snap.RunningAgentCount
			nodes[i].BlockedAgentCount = snap.BlockedAgentCount
			nodes[i].TodayAgentCount = snap.TodayAgentCount
		}
	}
}

// GetNodeAgentSnapshot returns a snapshot of a node's cached local agents and projects.
func (h *Hub) GetNodeAgentSnapshot(nodeID string) ([]protocol.LocalAgentTask, []protocol.LocalProject) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	snap, ok := h.agentSnaps[nodeID]
	if !ok {
		return nil, nil
	}
	agents := append([]protocol.LocalAgentTask(nil), snap.LocalAgents...)
	projs := append([]protocol.LocalProject(nil), snap.Projects...)
	return agents, projs
}

// applyLocalAgentStatusOverrides merges persisted manual status overrides onto a node's local agent list,
// automatically clearing stale done/archived overrides whenever the underlying session resumes activity.
func (h *Hub) applyLocalAgentStatusOverrides(nodeID string, agents []protocol.LocalAgentTask) ([]protocol.LocalAgentTask, int) {
	out := append([]protocol.LocalAgentTask(nil), agents...)
	overrides, err := h.store.ListLocalAgentStatusOverridesByNode(nodeID)
	if err != nil {
		overrides = nil
	}
	blockedCnt := 0
	for i := range out {
		ag := &out[i]
		if o, ok := overrides[ag.ID]; ok {
			if o.ShouldAutoClear(ag.Status, ag.StepCount, ag.UpdatedAt) {
				_ = h.store.DeleteLocalAgentStatusOverride(nodeID, ag.ID)
				ag.ManualStatus = ""
			} else {
				ag.ManualStatus = o.Status
				if o.Status == "done" || o.Status == "archived" {
					ag.Blocked = false
					ag.IsBlocked = false
					ag.BlockedReason = ""
					ag.ActionRequired = ""
					ag.PendingQuestions = nil
				}
			}
		}
		if ag.IsBlocked || ag.Blocked {
			blockedCnt++
		}
	}
	return out, blockedCnt
}

// ResolveLocalAgentManualStatus returns the effective manual status for a single conversation detail view,
// auto-clearing stale done/archived overrides if the session has resumed activity.
func (h *Hub) ResolveLocalAgentManualStatus(nodeID, convID, liveStatus string, liveSteps int, liveUpdatedAt int64) string {
	o, ok, err := h.store.GetLocalAgentStatusOverride(nodeID, convID)
	if err != nil || !ok {
		return ""
	}
	if o.ShouldAutoClear(liveStatus, liveSteps, liveUpdatedAt) {
		_ = h.store.DeleteLocalAgentStatusOverride(nodeID, convID)
		return ""
	}
	return o.Status
}

// SetLocalAgentManualStatus persists a user's manual status override for a local IDE conversation,
// immediately updates the in-memory node snapshot, and broadcasts event.node_updated to all clients.
func (h *Hub) SetLocalAgentManualStatus(nodeID, convID, rawStatus string, baseSteps int, baseUpdatedAt int64) (string, error) {
	norm, ok := db.NormalizeLocalAgentManualStatus(rawStatus)
	if !ok {
		return "", fmt.Errorf("invalid status %q (expected auto, done, attention, or archived)", rawStatus)
	}

	h.mu.RLock()
	snap := h.agentSnaps[nodeID]
	for _, ag := range snap.LocalAgents {
		if ag.ID == convID {
			if baseSteps <= 0 {
				baseSteps = ag.StepCount
			}
			if baseUpdatedAt <= 0 {
				baseUpdatedAt = ag.UpdatedAt
			}
			break
		}
	}
	h.mu.RUnlock()

	if err := h.store.SetLocalAgentStatusOverride(nodeID, convID, norm, baseSteps, baseUpdatedAt); err != nil {
		return "", err
	}

	var updatedAgents []protocol.LocalAgentTask
	h.mu.Lock()
	if curSnap, exists := h.agentSnaps[nodeID]; exists {
		nextAgents := append([]protocol.LocalAgentTask(nil), curSnap.LocalAgents...)
		blockedCnt := 0
		for i := range nextAgents {
			if nextAgents[i].ID == convID {
				nextAgents[i].ManualStatus = norm
				if norm == "done" || norm == "archived" {
					nextAgents[i].Blocked = false
					nextAgents[i].IsBlocked = false
					nextAgents[i].BlockedReason = ""
					nextAgents[i].ActionRequired = ""
					nextAgents[i].PendingQuestions = nil
				}
			}
			if nextAgents[i].IsBlocked || nextAgents[i].Blocked {
				blockedCnt++
			}
		}
		curSnap.LocalAgents = nextAgents
		curSnap.BlockedAgentCount = blockedCnt
		h.agentSnaps[nodeID] = curSnap
		updatedAgents = nextAgents
	}
	h.mu.Unlock()

	if len(updatedAgents) > 0 && (norm == "done" || norm == "archived") {
		h.HandleLocalAgentsHeartbeat(nodeID, updatedAgents)
	}
	if n, err := h.store.GetNode(nodeID); err == nil {
		h.EnrichNode(&n)
		h.BroadcastEvent(protocol.EventNodeUpdated, nodeID, "", "", "", n)
	}
	return norm, nil
}

// BroadcastScreenshotPolicy pushes an updated screenshot policy live to all online daemons and apps.
func (h *Hub) BroadcastScreenshotPolicy(cfg protocol.ScreenshotPolicyConfig) {
	pBytes, err := json.Marshal(cfg)
	if err != nil {
		return
	}
	nodeEnv, err := json.Marshal(protocol.WSEnvelope{
		Type:      protocol.MsgNodePolicyUpdated,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	if err == nil {
		h.mu.RLock()
		for _, n := range h.nodes {
			n.enqueue(nodeEnv)
		}
		h.mu.RUnlock()
	}
	h.BroadcastEvent(protocol.EventScreenshotPolicyUpdated, "", "", "", "", cfg)
}

// BroadcastDispatchPolicy pushes updated memory-pack / session-reuse policy live to all online daemons and apps.
func (h *Hub) BroadcastDispatchPolicy(cfg protocol.DispatchPolicyConfig) {
	pBytes, err := json.Marshal(cfg)
	if err != nil {
		return
	}
	nodeEnv, err := json.Marshal(protocol.WSEnvelope{
		Type:      protocol.MsgNodeDispatchPolicyUpdated,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
	if err == nil {
		h.mu.RLock()
		for _, n := range h.nodes {
			n.enqueue(nodeEnv)
		}
		h.mu.RUnlock()
	}
	h.BroadcastEvent(protocol.EventDispatchPolicyUpdated, "", "", "", "", cfg)
}

var (
	reHubANSI       = regexp.MustCompile(`\x1b\[[;\d]*[ -/]*[@-~]`)
	reHubStepLine   = regexp.MustCompile(`(?i)^(?:Step\s*(\d+)(?:\s*/\s*\d+)?(?:\s*\([^)]*\))?|第\s*(\d+)\s*步)[:：]\s*([^—\-\n]{1,32})?\s*[—\-]?\s*(.*)$`)
	reHubPureSep    = regexp.MustCompile(`^[-=_*~·•]{3,}$`)
	reHubDirExtract = regexp.MustCompile(`(?:自动定位到项目目录|使用指定项目目录)[:：]\s*([^\s]+)`)
)

func (h *Hub) SetSubTaskLiveActivity(subTaskID, activity string) {
	if strings.TrimSpace(subTaskID) == "" {
		return
	}
	now := model.NowUnix()
	h.mu.Lock()
	cur := h.subLive[subTaskID]
	if cur.StartedAt == 0 {
		cur.StartedAt = now
	}
	if strings.TrimSpace(activity) != "" {
		cur.Activity = truncateLiveRunes(strings.TrimSpace(activity), 96)
	}
	cur.UpdatedAt = now
	h.subLive[subTaskID] = cur
	h.mu.Unlock()
}

func (h *Hub) initSubTaskLive(subTaskID, activity string, resetStart bool) {
	if strings.TrimSpace(subTaskID) == "" {
		return
	}
	now := model.NowUnix()
	h.mu.Lock()
	cur := h.subLive[subTaskID]
	if resetStart || cur.StartedAt == 0 {
		cur.StartedAt = now
		cur.StepCount = 0
	}
	if strings.TrimSpace(activity) != "" {
		cur.Activity = truncateLiveRunes(strings.TrimSpace(activity), 96)
	}
	cur.UpdatedAt = now
	h.subLive[subTaskID] = cur
	h.mu.Unlock()
}

func (h *Hub) recordSubTaskLogProgress(subTaskID, chunk string) {
	if strings.TrimSpace(subTaskID) == "" || strings.TrimSpace(chunk) == "" {
		return
	}
	activity, stepNum, isStep := parseLiveActivityFromLogChunk(chunk)
	now := model.NowUnix()
	h.mu.Lock()
	cur := h.subLive[subTaskID]
	if cur.StartedAt == 0 {
		cur.StartedAt = now
	}
	if activity != "" {
		cur.Activity = activity
	}
	if isStep {
		if stepNum > cur.StepCount {
			cur.StepCount = stepNum
		} else {
			cur.StepCount++
		}
	}
	cur.UpdatedAt = now
	h.subLive[subTaskID] = cur
	h.mu.Unlock()
}

func (h *Hub) ClearSubTaskLive(subTaskID string) {
	if strings.TrimSpace(subTaskID) == "" {
		return
	}
	h.mu.Lock()
	delete(h.subLive, subTaskID)
	h.mu.Unlock()
}

func (h *Hub) ClearTaskLive(task model.Task) {
	h.mu.Lock()
	for _, st := range task.SubTasks {
		delete(h.subLive, st.ID)
	}
	h.mu.Unlock()
}

func (h *Hub) EnrichSubTask(st *model.SubTask) {
	if st == nil {
		return
	}
	if st.DisplayState == "" {
		st.DisplayState = protocol.DisplayStateForStatus(st.Status)
	}
	if st.Status != protocol.StatusRunning && st.Status != protocol.StatusDispatched && st.Status != protocol.StatusWaitingApproval {
		return
	}
	h.mu.RLock()
	live, ok := h.subLive[st.ID]
	h.mu.RUnlock()
	if !ok {
		return
	}
	st.LiveActivity = live.Activity
	st.LiveStepCount = live.StepCount
	st.LiveUpdatedAt = live.UpdatedAt
	st.StartedAt = live.StartedAt
	st.CurrentAction = live.Activity
	st.StepCount = live.StepCount
}

func (h *Hub) EnrichTask(t *model.Task) {
	if t == nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	h.enrichTaskLocked(t)
}

func (h *Hub) EnrichTasks(tasks []model.Task) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ti := range tasks {
		h.enrichTaskLocked(&tasks[ti])
	}
}

func (h *Hub) enrichTaskLocked(t *model.Task) {
	if t == nil {
		return
	}
	if t.DisplayState == "" {
		t.DisplayState = protocol.DisplayStateForStatus(t.Status)
	}
	maxSteps := t.StepCount
	latestAction := t.CurrentAction
	var latestUpdated int64
	hasRunning := false
	hasFailed := false
	for i := range t.SubTasks {
		st := &t.SubTasks[i]
		if st.DisplayState == "" {
			st.DisplayState = protocol.DisplayStateForStatus(st.Status)
		}
		if st.Status == protocol.StatusRunning || st.Status == protocol.StatusDispatched || st.Status == protocol.StatusWaitingApproval {
			hasRunning = true
			if live, ok := h.subLive[st.ID]; ok {
				st.LiveActivity = live.Activity
				st.LiveStepCount = live.StepCount
				st.LiveUpdatedAt = live.UpdatedAt
				st.StartedAt = live.StartedAt
				st.CurrentAction = live.Activity
				st.StepCount = live.StepCount
				if live.StepCount > maxSteps {
					maxSteps = live.StepCount
				}
				if live.Activity != "" && live.UpdatedAt >= latestUpdated {
					latestAction = live.Activity
					latestUpdated = live.UpdatedAt
				}
			}
		} else if st.Status == protocol.StatusFailed || st.Status == protocol.StatusBlocked {
			hasFailed = true
		}
	}
	if hasRunning {
		t.DisplayState = protocol.DisplayStateRunning
	} else if hasFailed && t.Status != protocol.StatusDone {
		t.DisplayState = protocol.DisplayStateFailed
	}
	t.StepCount = maxSteps
	if latestAction != "" {
		t.CurrentAction = latestAction
	}
}

func parseLiveActivityFromLogChunk(chunk string) (activity string, stepNum int, isStep bool) {
	for _, rawLine := range strings.Split(chunk, "\n") {
		line := strings.TrimSpace(reHubANSI.ReplaceAllString(rawLine, ""))
		if line == "" || reHubPureSep.MatchString(line) {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "tokens used" || lower == "codex" || lower == "user" || lower == "exec" ||
			strings.HasPrefix(lower, "hook:") || strings.HasPrefix(lower, "warning:") ||
			strings.HasPrefix(lower, "openai codex v") || strings.HasPrefix(lower, "workdir:") ||
			strings.HasPrefix(lower, "model:") || strings.HasPrefix(lower, "provider:") ||
			strings.HasPrefix(lower, "approval:") || strings.HasPrefix(lower, "sandbox:") ||
			strings.HasPrefix(lower, "reasoning ") || strings.HasPrefix(lower, "session id:") ||
			strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			continue
		}

		// Structured "Step N: action — detail"
		if m := reHubStepLine.FindStringSubmatch(line); m != nil {
			nStr := m[1]
			if nStr == "" {
				nStr = m[2]
			}
			if n, err := strconv.Atoi(nStr); err == nil && n > stepNum {
				stepNum = n
			}
			action := strings.TrimSpace(m[3])
			detail := strings.TrimSpace(m[4])
			switch {
			case action != "" && detail != "":
				activity = truncateLiveRunes(action+" · "+detail, 96)
			case detail != "":
				activity = truncateLiveRunes(detail, 96)
			case action != "":
				activity = truncateLiveRunes(action, 96)
			}
			isStep = true
			continue
		}

		if strings.HasPrefix(line, "[MemoryPackJSON]") || strings.HasPrefix(line, "[StoryJSON]") {
			continue
		}
		if strings.HasPrefix(line, "[MemoryPack]") {
			msg := strings.TrimSpace(strings.TrimPrefix(line, "[MemoryPack]"))
			if msg != "" {
				activity = truncateLiveRunes(msg, 96)
			}
			continue
		}
		if strings.HasPrefix(line, "[SessionReuse]") {
			msg := strings.TrimSpace(strings.TrimPrefix(line, "[SessionReuse]"))
			if msg != "" {
				activity = truncateLiveRunes(msg, 96)
			}
			continue
		}

		if strings.HasPrefix(line, "[安全审批]") {
			msg := strings.TrimSpace(strings.TrimPrefix(line, "[安全审批]"))
			if msg != "" {
				activity = truncateLiveRunes(msg, 96)
			}
			continue
		}

		if strings.HasPrefix(line, "[Desktop]") {
			msg := strings.TrimSpace(strings.TrimPrefix(line, "[Desktop]"))
			if msg != "" {
				activity = truncateLiveRunes(msg, 96)
			}
			continue
		}

		if strings.HasPrefix(line, "[ComputerUse") {
			if idx := strings.Index(line, "]"); idx >= 0 && idx+1 < len(line) {
				msg := strings.TrimSpace(line[idx+1:])
				if msg != "" {
					activity = truncateLiveRunes(msg, 96)
				}
			}
			continue
		}

		if strings.HasPrefix(line, "[Visor]") {
			if dm := reHubDirExtract.FindStringSubmatch(line); dm != nil {
				base := protocol.ProjectNameFromPath(dm[1])
				if base != "" {
					activity = "进入项目 " + base
				}
				continue
			}
			switch {
			case strings.Contains(lower, "antigravity cli") || strings.Contains(lower, "(agy)"):
				activity = "正在启动 Antigravity…"
			case strings.Contains(lower, "claude code"):
				activity = "正在启动 Claude Code…"
			case strings.Contains(lower, "codex cli"):
				activity = "正在启动 Codex…"
			case strings.Contains(lower, "muse code"):
				activity = "正在启动 Muse Code…"
			case strings.Contains(line, "继续 Muse Code 会话"):
				activity = "正在续接 Muse Code 会话…"
			case strings.Contains(line, "已连接 Antigravity 会话"):
				activity = "已连接 Antigravity，正在思考与规划…"
			case strings.Contains(line, "继续 Antigravity 会话"):
				activity = "正在续接 Antigravity 会话…"
			case strings.Contains(line, "已接收") && strings.Contains(line, "图片附件"):
				activity = "已接收截图附件，准备分析…"
			case strings.Contains(line, "切换至") || strings.Contains(line, "回退") || strings.Contains(line, "失败") || strings.Contains(line, "错误"):
				msg := strings.TrimSpace(strings.TrimPrefix(line, "[Visor]"))
				if msg != "" {
					activity = truncateLiveRunes(msg, 96)
				}
			}
			continue
		}

		// Clean plain output line (strip leading markdown markers and inline absolute paths)
		clean := strings.TrimLeft(line, "#>*•- ")
		clean = strings.TrimSpace(clean)
		if clean == "" || strings.HasPrefix(clean, "↳") {
			continue
		}
		if cleaned := protocol.CleanTaskSummary(clean, "", "", "", 96); cleaned != "" {
			activity = cleaned
		} else {
			activity = truncateLiveRunes(clean, 96)
		}
	}
	return activity, stepNum, isStep
}

func truncateLiveRunes(s string, maxRunes int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= maxRunes {
		return string(rs)
	}
	return string(rs[:maxRunes]) + "…"
}

func (h *Hub) Close() {
	h.closeOnce.Do(func() {
		close(h.stopCh)
	})
}

func (h *Hub) watchdogLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	lastArtifactCleanup := time.Time{}
	for {
		select {
		case <-h.stopCh:
			return
		case <-ticker.C:
			if lastArtifactCleanup.IsZero() || time.Since(lastArtifactCleanup) >= 30*time.Minute {
				lastArtifactCleanup = time.Now()
				if n, cErr := h.store.CleanupExpiredRunArtifacts(h.artifactsDir, model.NowUnix()); cErr == nil && n > 0 {
					log.Printf("[hub] cleaned %d expired run screenshot artifacts", n)
				}
			}
			staleBefore := time.Now().Add(-90 * time.Second).Unix()
			staleNodes, err := h.store.MarkStaleNodesOffline(staleBefore)
			if err == nil {
				for _, n := range staleNodes {
					h.BroadcastEvent(protocol.EventNodeUpdated, n.ID, "", "", "", n)
					h.HandleNodeOfflineBlocking(n)
				}
			}
			// Recover subtasks stuck in "dispatched" (daemon never acked run.started) after 90s
			if requeued, rErr := h.store.RequeueStaleDispatchedSubTasks(staleBefore); rErr == nil {
				for _, st := range requeued {
					h.ClearSubTaskLive(st.ID)
					log.Printf("[hub] requeued stale dispatched subtask %s on node %s", st.ID, st.NodeID)
					h.BroadcastEvent(protocol.EventSubTaskUpdated, st.NodeID, st.TaskID, st.ID, st.LatestRunID, st)
					if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
						h.EnrichTask(&task)
						h.BroadcastEvent(protocol.EventTaskUpdated, st.NodeID, task.ID, "", "", task)
					}
					if h.IsNodeOnline(st.NodeID) {
						sid := st.ID
						safeGo("watchdog_requeue_dispatch", func() {
							_, _, _ = h.DispatchSubTask(sid)
						})
					}
				}
			}
			h.CheckStaleBlockedWork(model.NowUnix())
		}
	}
}

func (h *Hub) IsNodeOnline(nodeID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.nodes[nodeID]
	return ok
}

// ServeNodeWS handles WebSocket connections from visor-daemon instances.
func (h *Hub) ServeNodeWS(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		authHeader := r.Header.Get("Authorization")
		token = strings.TrimPrefix(authHeader, "Bearer ")
	}
	node, err := h.store.AuthenticateNode(strings.TrimSpace(token))
	if err != nil {
		http.Error(w, "unauthorized node token", http.StatusUnauthorized)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(16 * 1024 * 1024) // Allow up to 16MB for high-res screenshots/artifacts

	client := &wsClient{
		id:   node.ID,
		conn: conn,
		send: make(chan []byte, 128),
	}

	h.mu.Lock()
	if old, exists := h.nodes[node.ID]; exists {
		old.closeSend()
	}
	h.nodes[node.ID] = client
	h.mu.Unlock()

	safeGo("node_write_pump", client.writePump)

	updatedNode, err := h.store.SetNodeStatus(node.ID, protocol.NodeStatusIdle, "", "")
	if err == nil {
		h.BroadcastEvent(protocol.EventNodeUpdated, node.ID, "", "", "", updatedNode)
	}

	log.Printf("[hub] node connected: %s (%s)", node.Name, node.ID)

	// Automatically dispatch any queued subtasks waiting for this node to come online!
	nid := node.ID
	safeGo("node_auto_dispatch", func() {
		time.Sleep(400 * time.Millisecond)
		if subIDs, qErr := h.store.ListQueuedSubTaskIDsByNode(nid); qErr == nil {
			for _, sid := range subIDs {
				if _, _, dErr := h.DispatchSubTask(sid); dErr == nil {
					log.Printf("[hub] auto-dispatched queued subtask %s to %s", sid, nid)
				}
			}
		}
	})

	defer func() {
		h.mu.Lock()
		isCurrent := false
		if cur, ok := h.nodes[node.ID]; ok && cur == client {
			delete(h.nodes, node.ID)
			isCurrent = true
		}
		h.mu.Unlock()
		client.closeSend()

		if isCurrent {
			offlineNode, err := h.store.SetNodeStatus(node.ID, protocol.NodeStatusOffline, "", "")
			if err == nil {
				h.BroadcastEvent(protocol.EventNodeUpdated, node.ID, "", "", "", offlineNode)
				h.HandleNodeOfflineBlocking(offlineNode)
			}
			log.Printf("[hub] node disconnected: %s (%s)", node.Name, node.ID)
		}
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var env protocol.WSEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		env.NodeID = node.ID
		h.handleNodeMessage(client, node.ID, env)
	}
}

// ServeAppWS handles WebSocket connections from the Android client.
func (h *Hub) ServeAppWS(w http.ResponseWriter, r *http.Request) {
	h.ServeScopedAppWS(w, r, nil)
}
func (h *Hub) ServeScopedAppWS(w http.ResponseWriter, r *http.Request, allowed map[string]bool) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(4 * 1024 * 1024)

	clientID := "app_" + uuid.NewString()[:8]
	client := &wsClient{
		id:           clientID,
		allowedNodes: allowed,
		conn:         conn,
		send:         make(chan []byte, 256),
		screenSend:   make(chan []byte, screenQueueMaxPFrames+1),
	}

	h.mu.Lock()
	h.apps[clientID] = client
	h.mu.Unlock()

	safeGo("app_write_pump", client.writePump)

	defer func() {
		prevSubs := client.clearScreenSubs()
		h.mu.Lock()
		delete(h.apps, clientID)
		h.mu.Unlock()
		client.closeSend()
		for _, nodeID := range prevSubs {
			if !h.hasAnyScreenSubscriber(nodeID) {
				_ = h.SendToNode(nodeID, protocol.WSEnvelope{
					Type:      protocol.MsgRemoteStreamStop,
					NodeID:    nodeID,
					Timestamp: model.NowUnix(),
				})
			}
		}
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var env protocol.WSEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		h.handleAppMessage(client, env)
	}
}

func (h *Hub) hasAnyScreenSubscriber(nodeID string) bool {
	if nodeID == "" {
		return false
	}
	now := time.Now()
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, app := range h.apps {
		if app.isSubscribedToScreen(nodeID, now) {
			return true
		}
	}
	return false
}

func (h *Hub) handleAppMessage(client *wsClient, env protocol.WSEnvelope) {
	if client != nil && client.allowedNodes != nil && env.NodeID != "" && !client.allowedNodes[env.NodeID] {
		return
	}
	switch env.Type {
	case protocol.MsgClipboardPush:
		var push protocol.ClipboardPushPayload
		if json.Unmarshal(env.Payload, &push) == nil {
			push.OpenURL = "" // Browser actions require the authenticated, node-scoped REST path.
			_, _, _ = h.IngestClipboard(push)
		}

	case protocol.MsgRemoteStreamStart,
		protocol.MsgRemoteScreenCapture,
		protocol.MsgRemoteStreamKeyframe:
		if env.NodeID == "" {
			return
		}
		if client != nil {
			client.subscribeScreen(env.NodeID)
		}
		_ = h.SendToNode(env.NodeID, env)
	case protocol.MsgRemoteStreamStop:
		if env.NodeID == "" {
			return
		}
		if client != nil {
			client.unsubscribeScreen(env.NodeID)
		}
		if !h.hasAnyScreenSubscriber(env.NodeID) {
			_ = h.SendToNode(env.NodeID, env)
		}
	case protocol.MsgRemoteInput:
		if env.NodeID == "" {
			return
		}
		if client != nil {
			client.refreshScreenSubIfActive(env.NodeID)
		}
		_ = h.SendToNode(env.NodeID, env)
	case protocol.MsgRemoteTermExec,
		protocol.MsgWebRTCSignal:
		if env.NodeID == "" {
			return
		}
		_ = h.SendToNode(env.NodeID, env)
	}
}

func (h *Hub) handleNodeMessage(client *wsClient, nodeID string, env protocol.WSEnvelope) {
	switch env.Type {
	case protocol.MsgClipboardPush:
		var push protocol.ClipboardPushPayload
		if json.Unmarshal(env.Payload, &push) != nil {
			return
		}
		push.SourceNodeID = nodeID
		if push.SourceDevice == "" {
			push.SourceDevice = "mac"
		}
		if push.SourceName == "" {
			if node, err := h.store.GetNode(nodeID); err == nil {
				push.SourceName = node.Name
			}
		}
		_, _, _ = h.IngestClipboard(push)

	case protocol.MsgNodeRegister:
		var reg protocol.NodeRegisterPayload
		if err := json.Unmarshal(env.Payload, &reg); err != nil {
			return
		}
		updated, err := h.store.UpdateNodeRegistration(nodeID, reg)
		if err != nil {
			return
		}
		if len(reg.Projects) > 0 {
			h.mu.Lock()
			snap := h.agentSnaps[nodeID]
			snap.Projects = reg.Projects
			h.agentSnaps[nodeID] = snap
			h.mu.Unlock()
			h.EnrichNode(&updated)
		}
		policy := h.store.GetScreenshotPolicy()
		dispatchPolicy := h.store.GetDispatchPolicy()
		ackPayload, _ := json.Marshal(map[string]any{
			"node_id":           nodeID,
			"server_time":       model.NowUnix(),
			"screenshot_policy": policy,
			"dispatch_policy":   dispatchPolicy,
		})
		ack, _ := json.Marshal(protocol.WSEnvelope{
			Type:      protocol.MsgNodeRegistered,
			NodeID:    nodeID,
			Timestamp: model.NowUnix(),
			Payload:   ackPayload,
		})
		client.enqueue(ack)
		// Reconcile any orphaned running/dispatched subtasks from before a daemon restart/crash
		if orphans, oErr := h.store.ReconcileOrphanedRuns(nodeID, reg.ActiveRunIDs, model.NowUnix()-5); oErr == nil && len(orphans) > 0 {
			for _, st := range orphans {
				h.ClearSubTaskLive(st.ID)
				log.Printf("[hub] reconciled orphaned subtask %s (run=%s) on node %s", st.ID, st.LatestRunID, nodeID)
				h.BroadcastEvent(protocol.EventSubTaskUpdated, nodeID, st.TaskID, st.ID, st.LatestRunID, st)
				if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
					h.EnrichTask(&task)
					h.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
				}
				if st.Blocked {
					h.BroadcastBlockerUpdate(nodeID, st.TaskID, st.ID, st.ID)
					h.NotifyBlockerAsync(st.ID)
				}
			}
		}
		if len(reg.ActiveRunIDs) == 0 {
			if n, nErr := h.store.SetNodeStatus(nodeID, protocol.NodeStatusIdle, "", ""); nErr == nil {
				updated = n
				h.EnrichNode(&updated)
			}
		}
		h.BroadcastEvent(protocol.EventNodeUpdated, nodeID, "", "", "", updated)

	case protocol.MsgNodeHeartbeat:
		var hb protocol.NodeHeartbeatPayload
		if err := json.Unmarshal(env.Payload, &hb); err != nil {
			return
		}
		previewURL := ""
		if hb.ScreenPreviewB64 != "" {
			if saved, err := h.saveBase64File(filepath.Join("previews", nodeID+".jpg"), hb.ScreenPreviewB64); err == nil {
				previewURL = fmt.Sprintf("/artifacts/%s?t=%d", saved, time.Now().Unix())
			}
		}
		effectiveAgents, blockedCnt := h.applyLocalAgentStatusOverrides(nodeID, hb.LocalAgents)
		h.mu.Lock()
		prev := h.agentSnaps[nodeID]
		projs := hb.Projects
		if len(projs) == 0 {
			projs = prev.Projects
		}
		h.agentSnaps[nodeID] = nodeAgentSnapshot{
			Projects:          projs,
			LocalAgents:       effectiveAgents,
			RunningAgentCount: hb.RunningAgentCount,
			BlockedAgentCount: blockedCnt,
			TodayAgentCount:   hb.TodayAgentCount,
		}
		h.mu.Unlock()
		updated, err := h.store.UpdateNodeHeartbeat(nodeID, hb, previewURL)
		if err == nil {
			h.EnrichNode(&updated)
			h.BroadcastEvent(protocol.EventNodeUpdated, nodeID, "", "", "", updated)
		}
		h.HandleLocalAgentsHeartbeat(nodeID, effectiveAgents)

	case protocol.MsgRunStarted:
		st, err := h.store.MarkRunStarted(env.RunID, env.SubTaskID)
		if err == nil {
			h.initSubTaskLive(st.ID, "正在启动执行环境…", true)
			h.EnrichSubTask(&st)
			summary := fmt.Sprintf("正在: %s", st.Title)
			if n, nErr := h.store.SetNodeStatus(nodeID, protocol.NodeStatusBusy, st.ID, summary); nErr == nil {
				h.BroadcastEvent(protocol.EventNodeUpdated, nodeID, "", "", "", n)
			}
			h.BroadcastEvent(protocol.EventSubTaskUpdated, nodeID, st.TaskID, st.ID, env.RunID, st)
			if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
				h.EnrichTask(&task)
				h.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
			}
		}

	case protocol.MsgRunLog:
		var lp protocol.RunLogPayload
		if err := json.Unmarshal(env.Payload, &lp); err != nil {
			return
		}
		_ = h.store.AppendRunLog(env.RunID, lp.Chunk)
		if unblocked, ok := h.store.TouchSubTaskProgress(env.RunID, env.SubTaskID); ok && unblocked != nil {
			h.EnrichSubTask(unblocked)
			h.BroadcastEvent(protocol.EventSubTaskUpdated, nodeID, unblocked.TaskID, unblocked.ID, env.RunID, *unblocked)
			h.BroadcastBlockerUpdate(nodeID, unblocked.TaskID, unblocked.ID, unblocked.ID)
		}
		h.recordSubTaskLogProgress(env.SubTaskID, lp.Chunk)
		h.BroadcastEvent(protocol.EventRunLog, nodeID, env.TaskID, env.SubTaskID, env.RunID, lp)

	case protocol.MsgRunArtifact:
		var ap protocol.RunArtifactPayload
		if err := json.Unmarshal(env.Payload, &ap); err != nil {
			return
		}
		var runMeta model.Run
		hasRunMeta := false
		if env.RunID != "" {
			if r, rErr := h.store.GetRun(env.RunID); rErr == nil {
				runMeta = r
				hasRunMeta = true
				// Safety ceiling against runaway uploads while still respecting client-side overrides (up to 60)
				if len(r.Artifacts) >= 60 {
					return
				}
			}
		}
		artURL := strings.TrimSpace(ap.URL)
		var (
			savedRelPath string
			sizeBytes    = ap.SizeBytes
			sampleBytes  []byte
			sourceKind   = protocol.AttachmentSourceRunArtifact
			wsRoot       string
		)
		if ap.DataB64 != "" {
			safeName := filepath.Base(strings.TrimSpace(ap.Name))
			if safeName == "" || safeName == "." || safeName == "/" || safeName == ".." {
				safeName = fmt.Sprintf("artifact_%d.bin", time.Now().UnixMilli())
			}
			safeRunID := filepath.Base(strings.TrimSpace(env.RunID))
			if safeRunID == "" || safeRunID == "." || safeRunID == ".." || safeRunID == "/" {
				safeRunID = fmt.Sprintf("run_%d", time.Now().UnixMilli())
			}
			relPath := filepath.Join("runs", safeRunID, safeName)
			if saved, raw, err := h.saveBase64FileWithBytes(relPath, ap.DataB64); err == nil {
				savedRelPath = saved
				artURL = "/artifacts/" + saved
				sizeBytes = int64(len(raw))
				if len(raw) > 512 {
					sampleBytes = raw[:512]
				} else {
					sampleBytes = raw
				}
			}
		} else if strings.HasPrefix(artURL, "/artifacts/") {
			if cleanRel, err := protocol.ValidateCleanRelPath(strings.TrimPrefix(artURL, "/artifacts/")); err == nil {
				savedRelPath = cleanRel
			}
		} else if strings.TrimSpace(ap.WorkspaceRoot) != "" && strings.TrimSpace(ap.RelPath) != "" {
			if cleanRel, err := protocol.ValidateCleanRelPath(ap.RelPath); err == nil {
				sourceKind = protocol.AttachmentSourceWorkspaceFile
				wsRoot = filepath.Clean(ap.WorkspaceRoot)
				savedRelPath = cleanRel
			}
		}

		if artURL != "" || (sourceKind == protocol.AttachmentSourceWorkspaceFile && savedRelPath != "") {
			cls := protocol.ClassifyAttachment(ap.Name, ap.MimeType, sampleBytes)
			normMime := strings.TrimSpace(ap.MimeType)
			if normMime == "" || strings.EqualFold(normMime, "application/octet-stream") {
				normMime = cls.MimeType
			}
			kind := strings.TrimSpace(ap.Kind)
			if kind == "" {
				switch {
				case cls.PreviewKind == protocol.PreviewKindImage:
					kind = protocol.ArtifactKindScreenshot
				case strings.Contains(strings.ToLower(ap.Name), "terminal_snapshot"):
					kind = protocol.ArtifactKindTerminalSnapshot
				default:
					kind = protocol.ArtifactKindFile
				}
			}
			capturedAt := ap.CapturedAt
			if capturedAt <= 0 {
				capturedAt = model.NowUnix()
			}
			expiresAt := ap.ExpiresAt
			if expiresAt <= 0 && kind != protocol.ArtifactKindFile {
				retHours := 0
				if hasRunMeta && runMeta.ScreenshotPolicy != nil {
					retHours = runMeta.ScreenshotPolicy.RetentionHours
				} else if hasRunMeta {
					retHours = h.store.GetScreenshotPolicy().ResolveRule(runMeta.ExecutorType).RetentionHours
				}
				expiresAt = protocol.ComputeArtifactExpiry(capturedAt, retHours)
			}

			var savedAtt model.Attachment
			if savedRelPath != "" {
				attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
				attURL := artURL
				if attURL == "" {
					attURL = "/api/v1/attachments/" + attID + "/content"
				}
				if createdAtt, sErr := h.store.SaveAttachment(model.Attachment{
					ID:            attID,
					Name:          ap.Name,
					MimeType:      normMime,
					SizeBytes:     sizeBytes,
					RelPath:       savedRelPath,
					URL:           attURL,
					SourceKind:    sourceKind,
					PreviewKind:   cls.PreviewKind,
					TaskID:        env.TaskID,
					SubTaskID:     env.SubTaskID,
					RunID:         env.RunID,
					NodeID:        nodeID,
					WorkspaceRoot: wsRoot,
					CreatedAt:     capturedAt,
				}); sErr == nil {
					savedAtt = createdAtt
					if artURL == "" {
						artURL = createdAtt.ContentURL
					}
				}
			}

			_ = h.store.AddRunArtifact(env.RunID, model.Artifact{
				AttachmentID: savedAtt.ID,
				Name:         ap.Name,
				MimeType:     normMime,
				SizeBytes:    sizeBytes,
				URL:          artURL,
				Kind:         kind,
				Stage:        strings.TrimSpace(ap.Stage),
				Step:         ap.Step,
				CapturedAt:   capturedAt,
				ExpiresAt:    expiresAt,
			})
			var msgAtts []model.Attachment
			if savedAtt.ID != "" {
				msgAtts = []model.Attachment{savedAtt}
			}
			msg, err := h.store.AddThreadMessage(model.ThreadMessage{
				TaskID:       env.TaskID,
				SubTaskID:    env.SubTaskID,
				NodeID:       nodeID,
				Sender:       "node",
				MsgType:      "artifact",
				Content:      fmt.Sprintf("%s|%s", ap.Name, artURL),
				AttachmentID: savedAtt.ID,
				Attachments:  msgAtts,
			})
			if err == nil {
				h.BroadcastEvent(protocol.EventThreadMessage, nodeID, env.TaskID, env.SubTaskID, env.RunID, msg)
			}
		}

	case protocol.MsgRunSessionBound:
		var sp protocol.RunSessionBoundPayload
		if err := json.Unmarshal(env.Payload, &sp); err != nil {
			return
		}
		if strings.TrimSpace(env.SubTaskID) == "" || (strings.TrimSpace(sp.ConversationID) == "" && strings.TrimSpace(sp.ProjectID) == "") {
			return
		}
		if st, sErr := h.store.UpdateSubTaskSession(env.SubTaskID, sp.ProjectID, sp.ConversationID); sErr == nil {
			h.EnrichSubTask(&st)
			h.BroadcastEvent(protocol.EventSubTaskUpdated, nodeID, st.TaskID, st.ID, env.RunID, st)
			if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
				h.EnrichTask(&task)
				h.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
			}
		}

	case protocol.MsgRunCompleted:
		var cp protocol.RunCompletedPayload
		if err := json.Unmarshal(env.Payload, &cp); err != nil {
			log.Printf("[hub][ERROR] invalid run.completed payload (run=%s): %v", env.RunID, err)
			return
		}
		if strings.TrimSpace(cp.ConversationID) != "" || strings.TrimSpace(cp.ProjectID) != "" {
			_, _ = h.store.UpdateSubTaskSession(env.SubTaskID, cp.ProjectID, cp.ConversationID)
		}
		h.ClearSubTaskLive(env.SubTaskID)
		st, err := h.store.CompleteRunWithResult(env.RunID, env.SubTaskID, cp)
		if err != nil {
			log.Printf("[hub][ERROR] CompleteRunWithResult failed (run=%s sub=%s): %v", env.RunID, env.SubTaskID, err)
		} else {
			st = h.HandleRunCompletedBlocking(nodeID, env.RunID, st, cp)
			remCnt, remSubID, remTitle := h.store.CountActiveRunsByNode(nodeID)
			nextStatus := protocol.NodeStatusIdle
			nextSub := ""
			nextSum := ""
			if remCnt > 0 {
				nextStatus = protocol.NodeStatusBusy
				nextSub = remSubID
				if remCnt > 1 {
					nextSum = fmt.Sprintf("(%d个进行中) 正在: %s", remCnt, remTitle)
				} else {
					nextSum = fmt.Sprintf("正在: %s", remTitle)
				}
			}
			if n, nErr := h.store.SetNodeStatus(nodeID, nextStatus, nextSub, nextSum); nErr == nil {
				h.BroadcastEvent(protocol.EventNodeUpdated, nodeID, "", "", "", n)
			}
			replyBody := strings.TrimSpace(cp.ResultText)
			if replyBody == "" {
				replyBody = strings.TrimSpace(cp.Summary)
			}
			if replyBody != "" {
				if msg, mErr := h.store.AddThreadMessage(model.ThreadMessage{
					TaskID:    st.TaskID,
					SubTaskID: st.ID,
					NodeID:    nodeID,
					Sender:    "node",
					MsgType:   "text",
					Content:   replyBody,
				}); mErr == nil {
					h.BroadcastEvent(protocol.EventThreadMessage, nodeID, st.TaskID, st.ID, env.RunID, msg)
				}
			}
			h.BroadcastEvent(protocol.EventSubTaskUpdated, nodeID, st.TaskID, st.ID, env.RunID, st)
			if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
				h.EnrichTask(&task)
				h.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
				h.mu.RLock()
				hook := h.onRunCompleted
				h.mu.RUnlock()
				if hook != nil {
					taskCopy, subCopy, cpCopy := task, st, cp
					safeGo("run_completed_hook", func() {
						hook(taskCopy, subCopy, cpCopy)
					})
				}
			}
		}

	case protocol.MsgThreadMessage:
		var mp protocol.ThreadMessagePayload
		if err := json.Unmarshal(env.Payload, &mp); err != nil {
			return
		}
		msg, err := h.store.AddThreadMessage(model.ThreadMessage{
			TaskID:    mp.TaskID,
			SubTaskID: mp.SubTaskID,
			NodeID:    nodeID,
			Sender:    "node",
			MsgType:   mp.MsgType,
			Content:   mp.Content,
		})
		if err == nil {
			h.BroadcastEvent(protocol.EventThreadMessage, nodeID, msg.TaskID, msg.SubTaskID, "", msg)
		}

	case protocol.MsgApprovalRequest:
		var req protocol.ApprovalRequestPayload
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return
		}
		apr, err := h.store.CreateApproval(model.Approval{
			ID:             req.ApprovalID,
			TaskID:         req.TaskID,
			SubTaskID:      req.SubTaskID,
			RunID:          req.RunID,
			NodeID:         nodeID,
			ToolName:       req.ToolName,
			Description:    req.Description,
			CommandPreview: req.CommandPreview,
			Status:         "pending",
		})
		if err == nil {
			aprDesc := strings.TrimSpace(req.Description)
			if aprDesc == "" {
				aprDesc = strings.TrimSpace(req.CommandPreview)
			}
			if aprDesc == "" {
				aprDesc = "敏感操作"
			}
			h.SetSubTaskLiveActivity(apr.SubTaskID, "等待你审批："+aprDesc)
			aprReason := "高危操作等待你授权：" + aprDesc
			if st, newly, sErr := h.store.MarkSubTaskBlocked(apr.SubTaskID, protocol.StatusWaitingApproval, aprReason, protocol.WaitingOnUserApproval, 0); sErr == nil {
				h.EnrichSubTask(&st)
				h.BroadcastEvent(protocol.EventSubTaskUpdated, nodeID, st.TaskID, st.ID, apr.RunID, st)
				if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
					h.EnrichTask(&task)
					h.BroadcastEvent(protocol.EventTaskUpdated, nodeID, task.ID, "", "", task)
				}
				h.BroadcastBlockerUpdate(nodeID, st.TaskID, st.ID, st.ID)
				if newly {
					h.NotifyBlockerAsync(st.ID)
				}
			}
			h.BroadcastEvent(protocol.EventApprovalRequested, nodeID, apr.TaskID, apr.SubTaskID, apr.RunID, apr)
		}

	case protocol.MsgRemoteScreenFrame:
		// Zero-disk fast path: forward live stream frames straight to connected apps in memory (<1ms)!
		// Preview thumbnails on disk are already updated periodically by 30s node heartbeats.
		isKeyFrame := env.ReqID != "" || bytes.Contains(env.Payload, []byte(`"key_frame":true`))
		h.BroadcastScreenFrame(protocol.WSEnvelope{
			Type:      protocol.EventRemoteScreen,
			ReqID:     env.ReqID,
			NodeID:    nodeID,
			Timestamp: model.NowUnix(),
			Payload:   env.Payload,
		}, isKeyFrame)

	case protocol.MsgRemoteTermOutput:
		h.BroadcastRawEnvelope(protocol.WSEnvelope{
			Type:      protocol.EventRemoteTerm,
			ReqID:     env.ReqID,
			NodeID:    nodeID,
			Timestamp: model.NowUnix(),
			Payload:   env.Payload,
		})

	case protocol.MsgRemoteActionResult:
		h.BroadcastRawEnvelope(protocol.WSEnvelope{
			Type:      protocol.EventRemoteActionResult,
			ReqID:     env.ReqID,
			NodeID:    nodeID,
			Timestamp: model.NowUnix(),
			Payload:   env.Payload,
		})

	case protocol.MsgWebRTCSignal:
		h.BroadcastRawEnvelope(env)

	case protocol.MsgDiagDumpResp, protocol.MsgAgyConvDetailResp, protocol.MsgAgyConvAnswerResp, protocol.MsgNodeFileReadResp, protocol.MsgUsageStatsResp, protocol.MsgClipboardPullResp:
		if env.ReqID != "" {
			h.diagMu.Lock()
			ch, ok := h.diagWaiters[env.ReqID]
			owner, clipboard := h.clipboardPullNodes[env.ReqID]
			if clipboard != (env.Type == protocol.MsgClipboardPullResp) || (clipboard && owner != nodeID) {
				ok = false
			}
			if ok {
				delete(h.diagWaiters, env.ReqID)
			}
			h.diagMu.Unlock()
			if ok {
				select {
				case ch <- env.Payload:
				default:
				}
			}
		}
	}
}

// GetNodeProjects returns the latest registered local project roots for a node.
func (h *Hub) GetNodeProjects(nodeID string) []protocol.LocalProject {
	h.mu.RLock()
	defer h.mu.RUnlock()
	snap, ok := h.agentSnaps[nodeID]
	if !ok || len(snap.Projects) == 0 {
		return nil
	}
	out := make([]protocol.LocalProject, len(snap.Projects))
	copy(out, snap.Projects)
	return out
}

// RequestNodeFileRead requests a strictly scoped, workspace-contained file read from an online daemon node.
func (h *Hub) RequestNodeFileRead(nodeID string, req protocol.NodeFileReadReqPayload, timeout time.Duration) (protocol.NodeFileReadRespPayload, error) {
	targetID := strings.TrimSpace(nodeID)
	if targetID == "" {
		return protocol.NodeFileReadRespPayload{}, ErrNodeOffline
	}
	reqID := "nfr_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ch := make(chan json.RawMessage, 1)
	h.diagMu.Lock()
	h.diagWaiters[reqID] = ch
	h.diagMu.Unlock()
	defer func() {
		h.diagMu.Lock()
		delete(h.diagWaiters, reqID)
		h.diagMu.Unlock()
	}()

	reqPayload, _ := json.Marshal(req)
	if err := h.SendToNode(targetID, protocol.WSEnvelope{
		Type:      protocol.MsgNodeFileReadReq,
		ReqID:     reqID,
		NodeID:    targetID,
		Timestamp: model.NowUnix(),
		Payload:   reqPayload,
	}); err != nil {
		return protocol.NodeFileReadRespPayload{}, err
	}

	select {
	case raw := <-ch:
		var resp protocol.NodeFileReadRespPayload
		if err := json.Unmarshal(raw, &resp); err != nil {
			return protocol.NodeFileReadRespPayload{}, err
		}
		if resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-time.After(timeout):
		return protocol.NodeFileReadRespPayload{}, errors.New("node file read timeout")
	}
}

// RequestAgyConvDetail fetches recent turns and live metadata for one local Antigravity conversation from a node.
func (h *Hub) RequestAgyConvDetail(nodeID, convID string, timeout time.Duration) (protocol.AgyConvDetailRespPayload, error) {
	return h.RequestAgyConvDetailPaged(nodeID, protocol.AgyConvDetailReqPayload{
		ConversationID: convID,
	}, timeout)
}

// RequestAgyConvDetailPaged fetches windowed dialogue turns + full milestones for one local conversation from a node.
func (h *Hub) RequestAgyConvDetailPaged(nodeID string, req protocol.AgyConvDetailReqPayload, timeout time.Duration) (protocol.AgyConvDetailRespPayload, error) {
	targetID := strings.TrimSpace(nodeID)
	if targetID == "" {
		h.mu.RLock()
		for id := range h.nodes {
			targetID = id
			break
		}
		h.mu.RUnlock()
	}
	if targetID == "" {
		return protocol.AgyConvDetailRespPayload{}, ErrNodeOffline
	}
	reqID := "agy_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ch := make(chan json.RawMessage, 1)
	h.diagMu.Lock()
	h.diagWaiters[reqID] = ch
	h.diagMu.Unlock()
	defer func() {
		h.diagMu.Lock()
		delete(h.diagWaiters, reqID)
		h.diagMu.Unlock()
	}()

	reqPayload, _ := json.Marshal(req)
	if err := h.SendToNode(targetID, protocol.WSEnvelope{
		Type:      protocol.MsgAgyConvDetailReq,
		ReqID:     reqID,
		NodeID:    targetID,
		Timestamp: model.NowUnix(),
		Payload:   reqPayload,
	}); err != nil {
		return protocol.AgyConvDetailRespPayload{}, err
	}

	select {
	case raw := <-ch:
		var resp protocol.AgyConvDetailRespPayload
		if err := json.Unmarshal(raw, &resp); err != nil {
			return protocol.AgyConvDetailRespPayload{}, err
		}
		if resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-time.After(timeout):
		return protocol.AgyConvDetailRespPayload{}, errors.New("antigravity detail timeout")
	}
}

// RequestAgyConvAnswer delivers structured decision answers to a paused local agent conversation on a node.
func (h *Hub) RequestAgyConvAnswer(nodeID string, req protocol.AgyConvAnswerReqPayload, timeout time.Duration) (protocol.AgyConvAnswerRespPayload, error) {
	targetID := strings.TrimSpace(nodeID)
	if targetID == "" {
		return protocol.AgyConvAnswerRespPayload{}, ErrNodeOffline
	}
	reqID := "agya_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ch := make(chan json.RawMessage, 1)
	h.diagMu.Lock()
	h.diagWaiters[reqID] = ch
	h.diagMu.Unlock()
	defer func() {
		h.diagMu.Lock()
		delete(h.diagWaiters, reqID)
		h.diagMu.Unlock()
	}()

	reqPayload, _ := json.Marshal(req)
	if err := h.SendToNode(targetID, protocol.WSEnvelope{
		Type:      protocol.MsgAgyConvAnswerReq,
		ReqID:     reqID,
		NodeID:    targetID,
		Timestamp: model.NowUnix(),
		Payload:   reqPayload,
	}); err != nil {
		return protocol.AgyConvAnswerRespPayload{}, err
	}

	select {
	case raw := <-ch:
		var resp protocol.AgyConvAnswerRespPayload
		if err := json.Unmarshal(raw, &resp); err != nil {
			return protocol.AgyConvAnswerRespPayload{}, err
		}
		return resp, nil
	case <-time.After(timeout):
		return protocol.AgyConvAnswerRespPayload{}, errors.New("decision submit timeout")
	}
}

// OnlineNodeIDs returns a snapshot of currently connected node IDs.
func (h *Hub) OnlineNodeIDs() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, 0, len(h.nodes))
	for id := range h.nodes {
		out = append(out, id)
	}
	return out
}

// RequestUsageStats requests local token, cost, quota, and project statistics from one online daemon node.
func (h *Hub) RequestUsageStats(nodeID string, req protocol.UsageStatsReqPayload, timeout time.Duration) (protocol.UsageStatsRespPayload, error) {
	targetID := strings.TrimSpace(nodeID)
	if targetID == "" {
		h.mu.RLock()
		for id := range h.nodes {
			targetID = id
			break
		}
		h.mu.RUnlock()
	}
	if targetID == "" {
		return protocol.UsageStatsRespPayload{}, ErrNodeOffline
	}
	reqID := "usg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ch := make(chan json.RawMessage, 1)
	h.diagMu.Lock()
	h.diagWaiters[reqID] = ch
	h.diagMu.Unlock()
	defer func() {
		h.diagMu.Lock()
		delete(h.diagWaiters, reqID)
		h.diagMu.Unlock()
	}()

	reqPayload, _ := json.Marshal(req)
	if err := h.SendToNode(targetID, protocol.WSEnvelope{
		Type:      protocol.MsgUsageStatsReq,
		ReqID:     reqID,
		NodeID:    targetID,
		Timestamp: model.NowUnix(),
		Payload:   reqPayload,
	}); err != nil {
		return protocol.UsageStatsRespPayload{}, err
	}

	select {
	case raw := <-ch:
		var resp protocol.UsageStatsRespPayload
		if err := json.Unmarshal(raw, &resp); err != nil {
			return protocol.UsageStatsRespPayload{}, err
		}
		if resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-time.After(timeout):
		return protocol.UsageStatsRespPayload{}, errors.New("usage stats request timeout")
	}
}

// RequestNodeDiag asks an online daemon for its recent in-memory diagnostic ring buffer.
func (h *Hub) RequestNodeDiag(nodeID string, timeout time.Duration) (string, json.RawMessage, error) {
	targetID := strings.TrimSpace(nodeID)
	if targetID == "" {
		h.mu.RLock()
		for id := range h.nodes {
			targetID = id
			break
		}
		h.mu.RUnlock()
	}
	if targetID == "" {
		return "", nil, ErrNodeOffline
	}
	reqID := "diag_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ch := make(chan json.RawMessage, 1)
	h.diagMu.Lock()
	h.diagWaiters[reqID] = ch
	h.diagMu.Unlock()
	defer func() {
		h.diagMu.Lock()
		delete(h.diagWaiters, reqID)
		h.diagMu.Unlock()
	}()

	if err := h.SendToNode(targetID, protocol.WSEnvelope{
		Type:      protocol.MsgDiagDumpReq,
		ReqID:     reqID,
		NodeID:    targetID,
		Timestamp: model.NowUnix(),
	}); err != nil {
		return targetID, nil, err
	}

	select {
	case payload := <-ch:
		return targetID, payload, nil
	case <-time.After(timeout):
		return targetID, nil, errors.New("daemon diag timeout")
	}
}

func (h *Hub) SendToNode(nodeID string, env protocol.WSEnvelope) error {
	h.mu.RLock()
	client, ok := h.nodes[nodeID]
	h.mu.RUnlock()
	if !ok {
		return ErrNodeOffline
	}
	if env.Timestamp == 0 {
		env.Timestamp = model.NowUnix()
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if !client.enqueue(raw) {
		return errors.New("node send queue full")
	}
	return nil
}

func (h *Hub) BroadcastEvent(eventType, nodeID, taskID, subTaskID, runID string, payload any) {
	pBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}
	h.BroadcastRawEnvelope(protocol.WSEnvelope{
		Type:      eventType,
		NodeID:    nodeID,
		TaskID:    taskID,
		SubTaskID: subTaskID,
		RunID:     runID,
		Timestamp: model.NowUnix(),
		Payload:   pBytes,
	})
}

func (h *Hub) BroadcastRawEnvelope(env protocol.WSEnvelope) {
	raw, err := json.Marshal(env)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, app := range h.apps {
		if app.allowedNodes != nil && env.NodeID != "" && !app.allowedNodes[env.NodeID] {
			continue
		}
		app.enqueue(raw)
	}
}

// BroadcastScreenFrame forwards live screen frames ONLY to apps that actively subscribed
// to env.NodeID's screen stream, preventing idle desktop/background clients from doubling
// cloud egress bandwidth or triggering false keyframe storms.
// One-shot screen captures (env.ReqID != "") fall back to all apps if no active subscriber exists.
func (h *Hub) BroadcastScreenFrame(env protocol.WSEnvelope, isKeyFrame bool) {
	raw, err := json.Marshal(env)
	if err != nil {
		return
	}
	now := time.Now()
	anyDropped := false
	matchedSubs := 0

	h.mu.RLock()
	for _, app := range h.apps {
		if app.allowedNodes != nil && env.NodeID != "" && !app.allowedNodes[env.NodeID] {
			continue
		}
		if env.NodeID != "" && !app.isSubscribedToScreen(env.NodeID, now) {
			continue
		}
		matchedSubs++
		_, dropped := app.enqueueScreenFrame(raw, isKeyFrame)
		if dropped {
			anyDropped = true
		}
	}
	if matchedSubs == 0 && env.ReqID != "" {
		// Preserve compatibility for REST-triggered one-shot screen captures (POST /api/v1/nodes/{id}/screen)
		for _, app := range h.apps {
			if app.allowedNodes != nil && env.NodeID != "" && !app.allowedNodes[env.NodeID] {
				continue
			}
			_, _ = app.enqueueScreenFrame(raw, true)
		}
	}
	h.mu.RUnlock()

	if anyDropped && !isKeyFrame && env.NodeID != "" {
		h.maybeRequestNodeKeyFrame(env.NodeID)
	}
}

func (h *Hub) maybeRequestNodeKeyFrame(nodeID string) {
	now := time.Now()
	h.diagMu.Lock()
	if h.lastKeyReqAt == nil {
		h.lastKeyReqAt = make(map[string]time.Time)
	}
	if prev, ok := h.lastKeyReqAt[nodeID]; ok && now.Sub(prev) < hubKeyFrameMinInterval {
		h.diagMu.Unlock()
		return
	}
	h.lastKeyReqAt[nodeID] = now
	h.diagMu.Unlock()

	_ = h.SendToNode(nodeID, protocol.WSEnvelope{
		Type:      protocol.MsgRemoteStreamKeyframe,
		NodeID:    nodeID,
		Timestamp: model.NowUnix(),
	})
}

// DispatchSubTask creates a new Run (preserving history) and pushes it to the assigned node.
func (h *Hub) DispatchSubTask(subTaskID string) (model.Run, model.SubTask, error) {
	st, err := h.store.GetSubTask(subTaskID)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	task, err := h.store.GetTask(st.TaskID)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	if !h.IsNodeOnline(st.NodeID) {
		nodeLabel := strings.TrimSpace(st.NodeName)
		if nodeLabel == "" {
			nodeLabel = st.NodeID
		}
		offlineReason := fmt.Sprintf("目标节点「%s」当前离线，等待节点上线后自动派发", nodeLabel)
		if blockedSt, newly, bErr := h.store.MarkSubTaskBlocked(st.ID, "", offlineReason, protocol.WaitingOnExternalDependency, 0); bErr == nil {
			st = blockedSt
			h.BroadcastBlockerUpdate(st.NodeID, st.TaskID, st.ID, st.ID)
			if newly {
				h.NotifyBlockerAsync(st.ID)
			}
		}
		return model.Run{}, st, ErrNodeOffline
	}

	screenshotRule := h.store.GetScreenshotPolicy().ResolveRule(st.ExecutorType)
	run, updatedSub, err := h.store.CreateRunWithPolicy(subTaskID, st.ExecutorType, &screenshotRule)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}

	var visionCfg *protocol.VisionConfig
	if st.ExecutorType == protocol.ExecutorComputerUse || st.ExecutorType == protocol.ExecutorDesktop {
		bs := h.store.GetBrainSettings()
		vURL, vKey, vModel, vMaxSteps, _ := bs.EffectiveVision()
		if strings.TrimSpace(vKey) != "" {
			h.mu.RLock()
			hint := h.visionHints[st.TaskID]
			h.mu.RUnlock()
			disp := hint.Display
			if disp <= 0 {
				disp = 1
			}
			visionCfg = &protocol.VisionConfig{
				Provider: bs.EffectiveVisionProvider(),
				BaseURL:  vURL,
				APIKey:   vKey,
				Model:    vModel,
				MaxStep:  vMaxSteps,
				Display:  disp,
				PointerX: hint.PointerX,
				PointerY: hint.PointerY,
			}
		}
	}

	dispatchAtts := h.prepareDispatchAttachments(st.Attachments)
	dispatchPolicy := h.store.GetDispatchPolicy()
	memCfg := dispatchPolicy.MemoryPack
	h.mu.RLock()
	preMem := h.preMemoryPacks[st.TaskID]
	agy := h.agyOptions[st.TaskID]
	h.mu.RUnlock()

	dispatchPayload, _ := json.Marshal(protocol.TaskDispatchPayload{
		TaskID:                st.TaskID,
		SubTaskID:             st.ID,
		RunID:                 run.ID,
		Title:                 st.Title,
		Prompt:                st.Prompt,
		ExecutorType:          st.ExecutorType,
		AgentTool:             st.AgentTool,
		Model:                 agy.model,
		Effort:                agy.effort,
		Mode:                  agy.mode,
		TargetApp:             st.TargetApp,
		ProjectID:             st.ProjectID,
		ConversationID:        st.ConversationID,
		WorkingDir:            st.WorkingDir,
		UseWorktree:           st.UseWorktree,
		SourceLabel:           task.SourceLabel,
		Attachments:           dispatchAtts,
		Vision:                visionCfg,
		ScreenshotRule:        &screenshotRule,
		ForceNewSession:       st.ForceNewSession,
		MemoryPack:            &memCfg,
		PreInjectedMemoryPack: preMem.Block,
		PreInjectedMemoryMeta: preMem.Meta,
		SessionReuse:          st.SessionReuse,
	})

	err = h.SendToNode(st.NodeID, protocol.WSEnvelope{
		Type:      protocol.MsgTaskDispatch,
		NodeID:    st.NodeID,
		TaskID:    st.TaskID,
		SubTaskID: st.ID,
		RunID:     run.ID,
		Timestamp: model.NowUnix(),
		Payload:   dispatchPayload,
	})
	if err != nil {
		return run, updatedSub, err
	}

	nodeLabel := strings.TrimSpace(updatedSub.NodeName)
	if nodeLabel == "" {
		nodeLabel = "电脑"
	}
	h.initSubTaskLive(st.ID, "已派发到 "+nodeLabel+"，准备启动…", true)
	h.EnrichSubTask(&updatedSub)

	h.BroadcastEvent(protocol.EventSubTaskUpdated, st.NodeID, st.TaskID, st.ID, run.ID, updatedSub)
	if updatedTask, tErr := h.store.GetTask(st.TaskID); tErr == nil {
		h.EnrichTask(&updatedTask)
		h.BroadcastEvent(protocol.EventTaskUpdated, st.NodeID, updatedTask.ID, "", "", updatedTask)
	}
	return run, updatedSub, nil
}

// DispatchTask dispatches all queued subtasks of a task. Returns map of subtaskID -> error string for offline nodes.
func (h *Hub) DispatchTask(taskID string) (model.Task, map[string]string, error) {
	task, err := h.store.GetTask(taskID)
	if err != nil {
		return model.Task{}, nil, err
	}
	errs := make(map[string]string)
	for _, st := range task.SubTasks {
		if st.Status == protocol.StatusQueued || st.Status == protocol.StatusPendingConfirm {
			if _, _, dErr := h.DispatchSubTask(st.ID); dErr != nil {
				errs[st.ID] = dErr.Error()
			}
		}
	}
	updated, err := h.store.GetTask(taskID)
	if err == nil {
		h.EnrichTask(&updated)
	}
	return updated, errs, err
}

func (h *Hub) CancelSubTask(subTaskID string) error {
	h.ClearSubTaskLive(subTaskID)
	st, err := h.store.GetSubTask(subTaskID)
	if err != nil {
		return err
	}
	if st.LatestRunID == "" {
		return nil
	}
	payload, _ := json.Marshal(protocol.TaskCancelPayload{
		SubTaskID: st.ID,
		RunID:     st.LatestRunID,
	})
	return h.SendToNode(st.NodeID, protocol.WSEnvelope{
		Type:      protocol.MsgTaskCancel,
		NodeID:    st.NodeID,
		TaskID:    st.TaskID,
		SubTaskID: st.ID,
		RunID:     st.LatestRunID,
		Timestamp: model.NowUnix(),
		Payload:   payload,
	})
}

func (h *Hub) prepareDispatchAttachments(atts []model.Attachment) []protocol.TaskAttachment {
	if len(atts) == 0 {
		return nil
	}
	const maxInlineFile = 4 * 1024 * 1024
	const maxInlineTotal = 12 * 1024 * 1024
	totalInline := 0
	out := make([]protocol.TaskAttachment, 0, len(atts))
	for _, a := range atts {
		ta := protocol.TaskAttachment{
			ID:        a.ID,
			Name:      a.Name,
			MimeType:  a.MimeType,
			SizeBytes: a.SizeBytes,
			URL:       a.URL,
		}
		relPath := a.RelPath
		if relPath == "" && a.ID != "" {
			if stored, err := h.store.GetAttachment(a.ID); err == nil {
				relPath = stored.RelPath
				if ta.Name == "" {
					ta.Name = stored.Name
				}
				if ta.MimeType == "" {
					ta.MimeType = stored.MimeType
				}
				if ta.SizeBytes == 0 {
					ta.SizeBytes = stored.SizeBytes
				}
				if ta.URL == "" {
					ta.URL = stored.URL
				}
			}
		}
		if relPath == "" && strings.HasPrefix(ta.URL, "/artifacts/") {
			relPath = strings.TrimPrefix(ta.URL, "/artifacts/")
		}
		if relPath != "" {
			fullPath := filepath.Join(h.artifactsDir, filepath.FromSlash(relPath))
			if raw, err := os.ReadFile(fullPath); err == nil && len(raw) > 0 {
				ta.SizeBytes = int64(len(raw))
				if len(raw) <= maxInlineFile && totalInline+len(raw) <= maxInlineTotal {
					ta.DataB64 = base64.StdEncoding.EncodeToString(raw)
					totalInline += len(raw)
				}
			}
		}
		out = append(out, ta)
	}
	return out
}

func (h *Hub) saveBase64File(relPath, dataB64 string) (string, error) {
	saved, _, err := h.saveBase64FileWithBytes(relPath, dataB64)
	return saved, err
}

func (h *Hub) saveBase64FileWithBytes(relPath, dataB64 string) (string, []byte, error) {
	if idx := strings.Index(dataB64, ","); idx >= 0 && strings.HasPrefix(dataB64, "data:") {
		dataB64 = dataB64[idx+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return "", nil, err
	}
	cleanRel, err := protocol.ValidateCleanRelPath(filepath.ToSlash(relPath))
	if err != nil {
		return "", nil, err
	}
	fullPath := filepath.Join(h.artifactsDir, filepath.FromSlash(cleanRel))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(fullPath, raw, 0o644); err != nil {
		return "", nil, err
	}
	return cleanRel, raw, nil
}
