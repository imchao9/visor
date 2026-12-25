package protocol

import (
	"encoding/json"
	"strings"
)

// Task execution kinds
const (
	TaskKindManual      = "manual"
	TaskKindSingleAgent = "single_agent"
	TaskKindMultiSplit  = "multi_split"
	TaskKindMultiFanout = "multi_fanout"
)

// Executor types supported by nodes
const (
	ExecutorCLI         = "cli"
	ExecutorDesktop     = "desktop"
	ExecutorShell       = "shell"
	ExecutorComputerUse = "computer_use"
)

// Supported AI coding tools
const (
	ToolAuto        = "auto"
	ToolAntigravity = "antigravity"
	ToolCodex       = "codex"
	ToolClaude      = "claude"
	ToolMuse        = "muse"
	ToolOMP         = "omp"
	ToolGeminiCodex = "gemini_codex"
	ToolShell       = "shell"
)

// StoryLogTag marks a structured human-readable run summary emitted into run logs.
const StoryLogTag = "[StoryJSON] "

// RunStoryStage captures one human-friendly phase in a task execution story.
type RunStoryStage struct {
	Role   string `json:"role"`             // gemini | codex | antigravity | claude | muse | system
	Title  string `json:"title"`            // e.g. "Gemini 拆解方案"
	Detail string `json:"detail,omitempty"` // concise summary
	Status string `json:"status"`           // done | running | failed | skipped
}

// RunStoryFileChange represents a single workspace file changed by a run.
type RunStoryFileChange struct {
	Path    string `json:"path"`
	Status  string `json:"status,omitempty"` // M | A | D | ??
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

// RunStorySummary gives desktop/mobile UIs a crisp Apple-style executive summary of a run.
type RunStorySummary struct {
	Mode           string               `json:"mode,omitempty"` // gemini_codex | antigravity | codex | claude | muse | desktop | shell
	Conclusion     string               `json:"conclusion"`
	Stages         []RunStoryStage      `json:"stages,omitempty"`
	ChangedFiles   []RunStoryFileChange `json:"changed_files,omitempty"`
	NativeApp      string               `json:"native_app,omitempty"`     // Antigravity | Codex | Claude | Muse
	NativeSession  string               `json:"native_session,omitempty"` // conversation/thread ID for handoff
	WorkingDir     string               `json:"working_dir,omitempty"`
	NativeVisible  bool                 `json:"native_visible,omitempty"`  // true if directly visible in vendor GUI sidebar
	DelegatedBrief string               `json:"delegated_brief,omitempty"` // Gemini -> Codex brief preview
}

// Unified task and subtask statuses
const (
	StatusTodo            = "todo"
	StatusInProgress      = "in_progress"
	StatusPendingConfirm  = "pending_confirm"
	StatusQueued          = "queued"
	StatusDispatched      = "dispatched"
	StatusRunning         = "running"
	StatusWaitingApproval = "waiting_approval"
	StatusPendingReview   = "pending_review"
	StatusDone            = "done"
	StatusFailed          = "failed"
	StatusBlocked         = "blocked"
	StatusCancelled       = "cancelled"
)

// Node presence states
const (
	NodeStatusIdle    = "idle"
	NodeStatusBusy    = "busy"
	NodeStatusOffline = "offline"
)

// WebSocket message types
const (
	// Node <-> Server
	MsgNodeRegister              = "node.register"
	MsgNodeRegistered            = "node.registered"
	MsgNodeHeartbeat             = "node.heartbeat"
	MsgNodePolicyUpdated         = "node.policy_updated"
	MsgNodeDispatchPolicyUpdated = "node.dispatch_policy_updated"

	// Task dispatch & run lifecycle
	MsgTaskDispatch    = "task.dispatch"
	MsgTaskCancel      = "task.cancel"
	MsgRunStarted      = "run.started"
	MsgRunLog          = "run.log"
	MsgRunArtifact     = "run.artifact"
	MsgRunSessionBound = "run.session_bound"
	MsgRunCompleted    = "run.completed"

	// Sub-thread messaging & interactive approval (DeskFleet-inspired)
	MsgThreadMessage    = "thread.message"
	MsgApprovalRequest  = "approval.request"
	MsgApprovalDecision = "approval.decision"

	// Remote control & Computer Use (UU-Remote style MVP + WebRTC UDP P2P)
	MsgRemoteScreenCapture  = "remote.screen_capture"
	MsgRemoteStreamStart    = "remote.stream_start"
	MsgRemoteStreamStop     = "remote.stream_stop"
	MsgRemoteStreamKeyframe = "remote.stream_keyframe"
	MsgRemoteScreenFrame    = "remote.screen_frame"
	MsgRemoteInput          = "remote.input"
	MsgRemoteActionResult   = "remote.action_result"
	MsgRemoteTermExec       = "remote.term_exec"
	MsgRemoteTermOutput     = "remote.term_output"
	MsgWebRTCSignal         = "webrtc.signal"

	// Remote diagnostics (on-demand daemon breadcrumb dump for end-to-end troubleshooting)
	MsgDiagDumpReq  = "diag.dump_req"
	MsgDiagDumpResp = "diag.dump_resp"

	// Antigravity local conversation detail inspection & interactive decision answering
	MsgAgyConvDetailReq  = "agy.conv_detail_req"
	MsgAgyConvDetailResp = "agy.conv_detail_resp"
	MsgAgyConvAnswerReq  = "agy.conv_answer_req"
	MsgAgyConvAnswerResp = "agy.conv_answer_resp"

	// Scoped read-only node workspace file inspection (for mobile attachment preview)
	MsgNodeFileReadReq  = "node.file_read_req"
	MsgNodeFileReadResp = "node.file_read_resp"

	// Local token & project usage statistics (on-demand RPC from server to daemon)
	MsgUsageStatsReq  = "usage.stats_req"
	MsgUsageStatsResp = "usage.stats_resp"

	MsgClipboardPush      = "clipboard.push"
	MsgClipboardSync      = "clipboard.sync"
	MsgClipboardPullReq   = "clipboard.pull_req"
	MsgClipboardPullResp  = "clipboard.pull_resp"
	EventClipboardUpdated = "event.clipboard_updated"
	EventClipboardCleared = "event.clipboard_cleared"

	// Server -> Android app live events
	EventNodeUpdated              = "event.node_updated"
	EventTaskUpdated              = "event.task_updated"
	EventTaskDeleted              = "event.task_deleted"
	EventSubTaskUpdated           = "event.subtask_updated"
	EventRunLog                   = "event.run_log"
	EventThreadMessage            = "event.thread_message"
	EventApprovalRequested        = "event.approval_requested"
	EventApprovalDecided          = "event.approval_decided"
	EventBlockerUpdated           = "event.blocker_updated"
	EventRemoteScreen             = "event.remote_screen"
	EventRemoteTerm               = "event.remote_term"
	EventRemoteActionResult       = "event.remote_action_result"
	EventScreenshotPolicyUpdated  = "event.screenshot_policy_updated"
	EventDispatchPolicyUpdated    = "event.dispatch_policy_updated"
	EventProjectTodoRunnerUpdated = "event.project_todo_runner_updated"
)

// WSEnvelope is the standard wire frame over WebSocket.
type WSEnvelope struct {
	Type      string          `json:"type"`
	ReqID     string          `json:"req_id,omitempty"`
	NodeID    string          `json:"node_id,omitempty"`
	TaskID    string          `json:"task_id,omitempty"`
	SubTaskID string          `json:"subtask_id,omitempty"`
	RunID     string          `json:"run_id,omitempty"`
	Timestamp int64           `json:"timestamp"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// DisplayInfo describes one physical display attached to a macOS node (Quartz top-left origin).
type DisplayInfo struct {
	Index  int     `json:"index"` // 1-based index matching macOS screencapture -D
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// NodeRegisterPayload is sent by daemon upon WebSocket connection.
type WakeTarget struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Broadcast string `json:"broadcast"`
}

type NodeRegisterPayload struct {
	WakeTargets  []WakeTarget   `json:"wake_targets,omitempty"`
	Name         string         `json:"name"`
	GroupName    string         `json:"group_name"`
	RoleTag      string         `json:"role_tag"`
	OS           string         `json:"os"`
	Arch         string         `json:"arch"`
	Hostname     string         `json:"hostname"`
	Capabilities []string       `json:"capabilities"`
	OMPModels    []string       `json:"omp_models,omitempty"`
	Executors    []string       `json:"executors"`
	SandboxRoot  string         `json:"sandbox_root"`
	ScreenWidth  int            `json:"screen_width"`
	ScreenHeight int            `json:"screen_height"`
	Displays     []DisplayInfo  `json:"displays,omitempty"`
	Projects     []LocalProject `json:"projects,omitempty"`
	LANAddrs     []string       `json:"lan_addrs,omitempty"`
	TransferPort int            `json:"transfer_port,omitempty"`
	UDPPort      int            `json:"udp_port,omitempty"`
	LANToken     string         `json:"lan_token,omitempty"`
	ActiveRunIDs []string       `json:"active_run_ids,omitempty"`
	Version      string         `json:"version"`
}

// LocalProject describes a configured workspace/project on a node (e.g. Antigravity projects + sandbox repos).
type LocalProject struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Path         string   `json:"path"`
	Paths        []string `json:"paths,omitempty"`
	Source       string   `json:"source,omitempty"` // antigravity | sandbox
	RunningCount int      `json:"running_count,omitempty"`
	RecentCount  int      `json:"recent_count,omitempty"`
	LastActiveAt int64    `json:"last_active_at,omitempty"`
}

// LocalAgentRelationRef summarizes a related local agent session.
type LocalAgentRelationRef struct {
	ID            string `json:"id"`
	Agent         string `json:"agent,omitempty"`
	Title         string `json:"title,omitempty"`
	Status        string `json:"status,omitempty"`
	IsBlocked     bool   `json:"is_blocked,omitempty"`
	BlockedReason string `json:"blocked_reason,omitempty"`
	RelationKind  string `json:"relation_kind,omitempty"` // delegated | subagent
	DelegationTag string `json:"delegation_tag,omitempty"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
	StepCount     int    `json:"step_count,omitempty"`
}

// LocalAgentTask describes a local AI coding agent session (Antigravity / Claude Code / Codex) on a node.
type LocalAgentTask struct {
	Transport        string            `json:"transport,omitempty"`
	Model            string            `json:"model,omitempty"`
	ID               string            `json:"id"`
	Agent            string            `json:"agent"` // antigravity | claude | codex
	Title            string            `json:"title"`
	CleanTitle       string            `json:"clean_title,omitempty"`
	RawTitle         string            `json:"raw_title,omitempty"`
	Project          string            `json:"project,omitempty"`
	ProjectID        string            `json:"project_id,omitempty"`
	ProjectPath      string            `json:"project_path,omitempty"`
	Summary          string            `json:"summary,omitempty"`
	Status           string            `json:"status"` // running | idle
	StepCount        int               `json:"step_count,omitempty"`
	UpdatedAt        int64             `json:"updated_at,omitempty"`
	Blocked          bool              `json:"blocked,omitempty"`
	IsBlocked        bool              `json:"is_blocked,omitempty"`
	BlockedType      string            `json:"blocked_type,omitempty"`
	BlockedPriority  string            `json:"blocked_priority,omitempty"` // P0 | P1 | P2
	BlockedReason    string            `json:"blocked_reason,omitempty"`
	ActionRequired   string            `json:"action_required,omitempty"`
	BlockedSince     int64             `json:"blocked_since,omitempty"`
	WaitingOn        string            `json:"waiting_on,omitempty"`
	PendingQuestions []PendingQuestion `json:"pending_questions,omitempty"`
	ParentID         string            `json:"parent_id,omitempty"`
	ParentAgent      string            `json:"parent_agent,omitempty"`
	ParentTitle      string            `json:"parent_title,omitempty"`
	RelationKind     string            `json:"relation_kind,omitempty"` // delegated | subagent
	DelegationTag    string            `json:"delegation_tag,omitempty"`
	ManualStatus     string            `json:"manual_status,omitempty"` // "" (auto) | done | attention | archived
}

// AgyConvTurn represents one real user or agent turn inside a local Antigravity conversation.
type AgyConvTurn struct {
	Role         string   `json:"role"` // user | agent | system
	Text         string   `json:"text"`
	StepIndex    int      `json:"step_index,omitempty"`
	Timestamp    int64    `json:"timestamp,omitempty"`
	Tools        []string `json:"tools,omitempty"`
	Focus        string   `json:"focus,omitempty"`
	Kind         string   `json:"kind,omitempty"` // user | agent | tool | approval | error | done
	HasError     bool     `json:"has_error,omitempty"`
	IsApproval   bool     `json:"is_approval,omitempty"`
	IsCompletion bool     `json:"is_completion,omitempty"`
}

// AgyConvMilestone indexes a key jump target across an entire long conversation.
type AgyConvMilestone struct {
	TurnIndex int    `json:"turn_index"` // 0-based index in full chronological conversation
	StepIndex int    `json:"step_index,omitempty"`
	Kind      string `json:"kind"` // user | agent | tool | approval | error | done
	Label     string `json:"label"`
	Timestamp int64  `json:"timestamp,omitempty"`
}

// AgyConvSummary is an AI-generated executive summary of an entire Antigravity session.
type AgyConvSummary struct {
	Goal          string   `json:"goal"`
	CurrentStatus string   `json:"current_status"`
	Completed     []string `json:"completed,omitempty"`
	Blockers      []string `json:"blockers,omitempty"`
	NextDecisions []string `json:"next_decisions,omitempty"`
	GeneratedAt   int64    `json:"generated_at,omitempty"`
	BasedOnSteps  int      `json:"based_on_steps,omitempty"`
}

// AgyConvDetailReqPayload requests detailed turn snippets for one Antigravity conversation on a node.
type AgyConvDetailReqPayload struct {
	ConversationID string `json:"conversation_id"`
	Offset         int    `json:"offset,omitempty"` // 0-based start turn index when paging; <=0 with Limit>0 returns latest window unless FromStart=true
	Limit          int    `json:"limit,omitempty"`  // max turns to return (0 = default window)
	FromStart      bool   `json:"from_start,omitempty"`
}

// AgyConvDetailRespPayload returns rich metadata and dialogue turns for an Antigravity conversation.
type AgyConvDetailRespPayload struct {
	ConversationID   string                  `json:"conversation_id"`
	Agent            string                  `json:"agent,omitempty"` // antigravity | codex | claude | muse | omp
	Model            string                  `json:"model,omitempty"`
	Title            string                  `json:"title"`
	CleanTitle       string                  `json:"clean_title,omitempty"`
	RawTitle         string                  `json:"raw_title,omitempty"`
	Project          string                  `json:"project,omitempty"`
	ProjectID        string                  `json:"project_id,omitempty"`
	ProjectPath      string                  `json:"project_path,omitempty"`
	Status           string                  `json:"status"`
	Killed           bool                    `json:"killed,omitempty"`
	StepCount        int                     `json:"step_count"`
	UpdatedAt        int64                   `json:"updated_at"`
	TotalTurns       int                     `json:"total_turns,omitempty"`
	WindowOffset     int                     `json:"window_offset,omitempty"`
	HasMore          bool                    `json:"has_more,omitempty"`
	CheckpointText   string                  `json:"checkpoint_text,omitempty"`
	Turns            []AgyConvTurn           `json:"turns,omitempty"`
	Milestones       []AgyConvMilestone      `json:"milestones,omitempty"`
	Summary          *AgyConvSummary         `json:"summary,omitempty"`
	IsBlocked        bool                    `json:"is_blocked,omitempty"`
	BlockedType      string                  `json:"blocked_type,omitempty"`
	BlockedPriority  string                  `json:"blocked_priority,omitempty"`
	BlockedReason    string                  `json:"blocked_reason,omitempty"`
	ActionRequired   string                  `json:"action_required,omitempty"`
	BlockedSince     int64                   `json:"blocked_since,omitempty"`
	PendingQuestions []PendingQuestion       `json:"pending_questions,omitempty"`
	Parent           *LocalAgentRelationRef  `json:"parent,omitempty"`
	Children         []LocalAgentRelationRef `json:"children,omitempty"`
	ManualStatus     string                  `json:"manual_status,omitempty"` // "" (auto) | done | attention | archived
	Error            string                  `json:"error,omitempty"`
}

// NodeHeartbeatPayload is reported every 15-30 seconds (or on state transition).
type NodeHeartbeatPayload struct {
	Status            string           `json:"status"`
	OMPModels         *[]string        `json:"omp_models,omitempty"`
	CPUPercent        float64          `json:"cpu_percent"`
	MemPercent        float64          `json:"mem_percent"`
	CurrentSubTaskID  string           `json:"current_subtask_id,omitempty"`
	CurrentSummary    string           `json:"current_summary,omitempty"`
	ScreenPreviewB64  string           `json:"screen_preview_b64,omitempty"`
	Projects          []LocalProject   `json:"projects,omitempty"`
	LocalAgents       []LocalAgentTask `json:"local_agents,omitempty"`
	RunningAgentCount int              `json:"running_agent_count,omitempty"`
	TodayAgentCount   int              `json:"today_agent_count,omitempty"`
	BlockedAgentCount int              `json:"blocked_agent_count,omitempty"`
}

// ComputerUseAction describes one atomic GUI action on a macOS node.
type ComputerUseAction struct {
	Action          string   `json:"action"`              // screenshot | click | double_click | triple_click | right_click | middle_click | move | mouse_down | mouse_drag | mouse_up | drag | scroll | type | type_enter | clear_input | replace_input | replace_input_enter | click_and_type | click_and_type_enter | hotkey | press_key | open_app | open_url | wait | yield_to_user | done
	Display         int      `json:"display,omitempty"`   // 1-based display index (0 or 1 = primary display)
	TargetElementID int      `json:"target_id,omitempty"` // Optional Set-of-Marks AXUIElement ID (resolved to exact center coordinates)
	XNorm           float64  `json:"x_norm,omitempty"`
	YNorm           float64  `json:"y_norm,omitempty"`
	EndXNorm        float64  `json:"end_x_norm,omitempty"` // Target X for atomic drag action (0..1)
	EndYNorm        float64  `json:"end_y_norm,omitempty"` // Target Y for atomic drag action (0..1)
	DXNorm          float64  `json:"dx_norm,omitempty"`    // Coalesced relative X displacement (normalized display width)
	DYNorm          float64  `json:"dy_norm,omitempty"`    // Coalesced relative Y displacement (normalized display height)
	Seq             uint64   `json:"seq,omitempty"`        // Monotonic client input sequence for reorder protection & coalescing
	Text            string   `json:"text,omitempty"`
	Keys            []string `json:"keys,omitempty"`
	DeltaY          int      `json:"delta_y,omitempty"`
	DeltaX          int      `json:"delta_x,omitempty"`
	AppName         string   `json:"app_name,omitempty"`
	URL             string   `json:"url,omitempty"`
	WaitMs          int      `json:"wait_ms,omitempty"`
}

// VisionConfig passes optional multimodal LLM credentials to a node for autonomous Computer Use loops.
type VisionConfig struct {
	Provider string  `json:"provider,omitempty"` // auto | gemini_cu | gemini | openai
	BaseURL  string  `json:"base_url,omitempty"`
	APIKey   string  `json:"api_key,omitempty"`
	Model    string  `json:"model,omitempty"`
	MaxStep  int     `json:"max_step,omitempty"`
	Display  int     `json:"display,omitempty"`   // 1-based macOS display index currently viewed by user
	PointerX float64 `json:"pointer_x,omitempty"` // Optional last touched/cursor normalized X (0..1)
	PointerY float64 `json:"pointer_y,omitempty"` // Optional last touched/cursor normalized Y (0..1)
}

// TaskAttachment carries an image or file attachment dispatched alongside a task.
type TaskAttachment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	URL       string `json:"url,omitempty"`
	DataB64   string `json:"data_b64,omitempty"`
}

// TaskDispatchPayload is pushed by the server to a target node.
type TaskDispatchPayload struct {
	TaskID                string                `json:"task_id"`
	SubTaskID             string                `json:"subtask_id"`
	RunID                 string                `json:"run_id"`
	Title                 string                `json:"title"`
	Prompt                string                `json:"prompt"`
	ExecutorType          string                `json:"executor_type"`
	AgentTool             string                `json:"agent_tool,omitempty"` // antigravity | codex | claude | shell | auto
	Model                 string                `json:"model,omitempty"`
	Effort                string                `json:"effort,omitempty"`
	Mode                  string                `json:"mode,omitempty"`
	TargetApp             string                `json:"target_app,omitempty"` // Antigravity | Codex | Claude
	ProjectID             string                `json:"project_id,omitempty"`
	ConversationID        string                `json:"conversation_id,omitempty"` // Optional existing Antigravity conversation ID to resume
	WorkingDir            string                `json:"working_dir,omitempty"`
	UseWorktree           bool                  `json:"use_worktree,omitempty"` // DeskFleet-style isolated git worktree
	SourceLabel           string                `json:"source_label,omitempty"`
	Attachments           []TaskAttachment      `json:"attachments,omitempty"`
	ComputerUseActions    []ComputerUseAction   `json:"computer_use_actions,omitempty"`
	Vision                *VisionConfig         `json:"vision,omitempty"`
	ScreenshotRule        *ScreenshotPolicyRule `json:"screenshot_rule,omitempty"`
	ForceNewSession       bool                  `json:"force_new_session,omitempty"`
	MemoryPack            *MemoryPackConfig     `json:"memory_pack,omitempty"`
	PreInjectedMemoryPack string                `json:"pre_injected_memory_pack,omitempty"`
	PreInjectedMemoryMeta *MemoryPackReport     `json:"pre_injected_memory_meta,omitempty"`
	SessionReuse          *SessionReuseDecision `json:"session_reuse,omitempty"`
}

// NodeRegisteredPayload is returned by server when acknowledging node.register.
type NodeRegisteredPayload struct {
	NodeID           string                  `json:"node_id"`
	ScreenshotPolicy *ScreenshotPolicyConfig `json:"screenshot_policy,omitempty"`
	DispatchPolicy   *DispatchPolicyConfig   `json:"dispatch_policy,omitempty"`
}

// ApprovalRequestPayload asks the mobile controller to approve a risky tool/command before execution.
type ApprovalRequestPayload struct {
	ApprovalID     string `json:"approval_id"`
	TaskID         string `json:"task_id"`
	SubTaskID      string `json:"subtask_id"`
	RunID          string `json:"run_id"`
	NodeID         string `json:"node_id"`
	ToolName       string `json:"tool_name"`
	Description    string `json:"description"`
	CommandPreview string `json:"command_preview"`
}

// ApprovalDecisionPayload delivers user's approve/deny choice back to the paused daemon.
type ApprovalDecisionPayload struct {
	ApprovalID string `json:"approval_id"`
	Decision   string `json:"decision"` // approve | deny
	Comment    string `json:"comment,omitempty"`
}

// WebRTCSignalPayload carries UDP P2P WebRTC offer/answer/ICE candidates between Android and Mac daemon.
type WebRTCSignalPayload struct {
	SessionID  string          `json:"session_id"`
	SignalType string          `json:"signal_type"` // offer | answer | candidate
	SDP        string          `json:"sdp,omitempty"`
	Candidate  json.RawMessage `json:"candidate,omitempty"`
}

// TaskCancelPayload requests aborting an active run.
type TaskCancelPayload struct {
	SubTaskID string `json:"subtask_id"`
	RunID     string `json:"run_id"`
}

// RunLogPayload streams stdout/stderr chunks during execution.
type RunLogPayload struct {
	Stream string `json:"stream"` // stdout | stderr | system
	Chunk  string `json:"chunk"`
}

// RunArtifactPayload reports an output file, screenshot, or lightweight terminal snapshot.
type RunArtifactPayload struct {
	Name          string `json:"name"`
	MimeType      string `json:"mime_type"`
	SizeBytes     int64  `json:"size_bytes,omitempty"`
	URL           string `json:"url,omitempty"`
	DataB64       string `json:"data_b64,omitempty"`
	Kind          string `json:"kind,omitempty"`  // screenshot | terminal_snapshot | file
	Stage         string `json:"stage,omitempty"` // submitted | step | progress | approval | error | final
	Step          int    `json:"step,omitempty"`
	WorkspaceRoot string `json:"workspace_root,omitempty"`
	RelPath       string `json:"rel_path,omitempty"`
	CapturedAt    int64  `json:"captured_at,omitempty"`
	ExpiresAt     int64  `json:"expires_at,omitempty"`
}

// NodeFileReadReqPayload requests a bounded, workspace-contained read from a node.
type NodeFileReadReqPayload struct {
	WorkspaceRoot string `json:"workspace_root"`
	RelPath       string `json:"rel_path"`
	MetaOnly      bool   `json:"meta_only,omitempty"`
	Offset        int64  `json:"offset,omitempty"`
	Limit         int64  `json:"limit,omitempty"`
}

// NodeFileReadRespPayload returns metadata and optional bounded file bytes from a node.
type NodeFileReadRespPayload struct {
	Name          string `json:"name,omitempty"`
	MimeType      string `json:"mime_type,omitempty"`
	SizeBytes     int64  `json:"size_bytes,omitempty"`
	Offset        int64  `json:"offset,omitempty"`
	ReturnedBytes int64  `json:"returned_bytes,omitempty"`
	Truncated     bool   `json:"truncated,omitempty"`
	HasMore       bool   `json:"has_more,omitempty"`
	NextOffset    int64  `json:"next_offset,omitempty"`
	DataB64       string `json:"data_b64,omitempty"`
	ModTime       int64  `json:"mod_time,omitempty"`
	SHA256        string `json:"sha256,omitempty"`
	StatusCode    int    `json:"status_code,omitempty"`
	Error         string `json:"error,omitempty"`
}

// RunSessionBoundPayload informs the server that a running task bound to a local AI conversation.
type RunSessionBoundPayload struct {
	ProjectID      string `json:"project_id,omitempty"`
	ConversationID string `json:"conversation_id"`
	AgentTool      string `json:"agent_tool,omitempty"`
}

// RunCompletedPayload marks a run finished and sends structured execution results back to controller.
type RunCompletedPayload struct {
	Status         string   `json:"status"` // pending_review | failed | blocked | cancelled | done
	ExitCode       int      `json:"exit_code"`
	Summary        string   `json:"summary"`
	ResultText     string   `json:"result_text,omitempty"`
	StepLogs       []string `json:"step_logs,omitempty"`
	ArtifactPaths  []string `json:"artifact_paths,omitempty"`
	ErrorMessage   string   `json:"error_message,omitempty"`
	BlockedReason  string   `json:"blocked_reason,omitempty"`
	WaitingOn      string   `json:"waiting_on,omitempty"`
	ProjectID      string   `json:"project_id,omitempty"`
	ConversationID string   `json:"conversation_id,omitempty"`
}

// ThreadMessagePayload represents a message inside a node/subtask thread.
type ThreadMessagePayload struct {
	ID           string `json:"id,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	SubTaskID    string `json:"subtask_id,omitempty"`
	NodeID       string `json:"node_id"`
	Sender       string `json:"sender"`   // controller | node | system
	MsgType      string `json:"msg_type"` // text | log | artifact | action
	Content      string `json:"content"`
	AttachmentID string `json:"attachment_id,omitempty"`
	CreatedAt    int64  `json:"created_at,omitempty"`
}

// RemoteScreenCapturePayload asks a node to capture its current display.
type RemoteScreenCapturePayload struct {
	Display  int    `json:"display,omitempty"`   // 1-based display index (0 or 1 = primary)
	Quality  int    `json:"quality,omitempty"`   // 1..100
	MaxWidth int    `json:"max_width,omitempty"` // e.g. 1280
	LastHash string `json:"last_hash,omitempty"` // Skip sending duplicate unchanged frames to save bandwidth
}

// RemoteStreamStartPayload starts a continuous adaptive push stream from a node (no HTTP polling!).
type RemoteStreamStartPayload struct {
	Display     int    `json:"display,omitempty"`      // 1-based display index
	FPS         int    `json:"fps,omitempty"`          // Target FPS (e.g. 24 for H.264, 4..6 for JPEG)
	Quality     int    `json:"quality,omitempty"`      // JPEG quality (e.g. 58)
	MaxWidth    int    `json:"max_width,omitempty"`    // e.g. 1280 or 1920
	Codec       string `json:"codec,omitempty"`        // h264 | jpeg (default jpeg for web compatibility)
	BitrateKbps int    `json:"bitrate_kbps,omitempty"` // H.264 target bitrate in kbps (e.g. 750)
}

// RemoteScreenFramePayload returns an encoded screenshot or H.264 video access unit.
type RemoteScreenFramePayload struct {
	Display    int           `json:"display"`
	Displays   []DisplayInfo `json:"displays,omitempty"`
	Width      int           `json:"width"`
	Height     int           `json:"height"`
	Format     string        `json:"format"` // jpeg | png | h264
	KeyFrame   bool          `json:"key_frame,omitempty"`
	DataB64    string        `json:"data_b64,omitempty"`
	FrameHash  string        `json:"frame_hash,omitempty"`
	Unchanged  bool          `json:"unchanged,omitempty"`
	CapturedAt int64         `json:"captured_at"`
}

// RemoteActionResultPayload reports the outcome of a remote input/GUI action.
type RemoteActionResultPayload struct {
	OK            bool   `json:"ok"`
	Error         string `json:"error,omitempty"`
	ScreenshotB64 string `json:"screenshot_b64,omitempty"`
}

// RemoteTermExecPayload runs a command in the node's sandboxed remote terminal.
type RemoteTermExecPayload struct {
	SessionID  string `json:"session_id"`
	Command    string `json:"command"`
	WorkingDir string `json:"working_dir,omitempty"`
}

// ExtractStoryFromLog parses the latest structured [StoryJSON] line from a run log.
func ExtractStoryFromLog(rawLog string) *RunStorySummary {
	if strings.TrimSpace(rawLog) == "" {
		return nil
	}
	var latest *RunStorySummary
	for _, line := range strings.Split(rawLog, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "[StoryJSON]") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "[StoryJSON]"))
		if payload == "" {
			continue
		}
		var s RunStorySummary
		if err := json.Unmarshal([]byte(payload), &s); err == nil {
			cp := s
			latest = &cp
		}
	}
	return latest
}

// RemoteTermOutputPayload streams output from a remote terminal command.
type RemoteTermOutputPayload struct {
	SessionID string `json:"session_id"`
	Chunk     string `json:"chunk"`
	ExitCode  int    `json:"exit_code,omitempty"`
	Done      bool   `json:"done"`
}
