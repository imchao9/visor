package model

import (
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type Node struct {
	WakeTargets       []protocol.WakeTarget     `json:"wake_targets,omitempty"`
	ID                string                    `json:"id"`
	Name              string                    `json:"name"`
	GroupName         string                    `json:"group_name"`
	RoleTag           string                    `json:"role_tag"`
	OS                string                    `json:"os"`
	Arch              string                    `json:"arch"`
	Hostname          string                    `json:"hostname"`
	Capabilities      []string                  `json:"capabilities"`
	OMPModels         []string                  `json:"omp_models,omitempty"`
	Executors         []string                  `json:"executors"`
	Status            string                    `json:"status"` // idle | busy | offline
	CPUPercent        float64                   `json:"cpu_percent"`
	MemPercent        float64                   `json:"mem_percent"`
	CurrentSubTaskID  string                    `json:"current_subtask_id,omitempty"`
	CurrentSummary    string                    `json:"current_summary,omitempty"`
	SandboxRoot       string                    `json:"sandbox_root,omitempty"`
	ScreenWidth       int                       `json:"screen_width"`
	ScreenHeight      int                       `json:"screen_height"`
	Displays          []protocol.DisplayInfo    `json:"displays,omitempty"`
	LANAddrs          []string                  `json:"lan_addrs,omitempty"`
	TransferPort      int                       `json:"transfer_port,omitempty"`
	UDPPort           int                       `json:"udp_port,omitempty"`
	LANToken          string                    `json:"lan_token,omitempty"`
	PreviewURL        string                    `json:"preview_url,omitempty"`
	Projects          []protocol.LocalProject   `json:"projects,omitempty"`
	LocalAgents       []protocol.LocalAgentTask `json:"local_agents,omitempty"`
	RunningAgentCount int                       `json:"running_agent_count,omitempty"`
	BlockedAgentCount int                       `json:"blocked_agent_count,omitempty"`
	TodayAgentCount   int                       `json:"today_agent_count,omitempty"`
	LastHeartbeatAt   *int64                    `json:"last_heartbeat_at,omitempty"`
	LastActiveAt      *int64                    `json:"last_active_at,omitempty"`
	Version           string                    `json:"version,omitempty"`
	CreatedAt         int64                     `json:"created_at"`
}

type Task struct {
	ID              string                         `json:"id"`
	Title           string                         `json:"title"`
	CleanTitle      string                         `json:"clean_title,omitempty"`
	ProjectID       string                         `json:"project_id,omitempty"`
	ProjectName     string                         `json:"project_name,omitempty"`
	ProjectPath     string                         `json:"project_path,omitempty"`
	LinkedTaskID    string                         `json:"linked_task_id,omitempty"`
	SourceTodoID    string                         `json:"source_todo_id,omitempty"`
	Description     string                         `json:"description,omitempty"`
	Kind            string                         `json:"kind"`          // manual | single_agent | multi_split | multi_fanout
	ExecutorType    string                         `json:"executor_type"` // cli | shell | computer_use (empty for manual)
	AgentTool       string                         `json:"agent_tool,omitempty"`
	Status          string                         `json:"status"`
	DisplayState    string                         `json:"display_state,omitempty"` // running | idle | done | failed
	DisplaySummary  string                         `json:"display_summary,omitempty"`
	StepCount       int                            `json:"step_count,omitempty"`
	CurrentAction   string                         `json:"current_action,omitempty"`
	RequiresConfirm bool                           `json:"requires_confirm"`
	Blocked         bool                           `json:"blocked"`
	IsBlocked       bool                           `json:"is_blocked,omitempty"`
	BlockedType     string                         `json:"blocked_type,omitempty"`
	BlockedPriority string                         `json:"blocked_priority,omitempty"`
	BlockedReason   string                         `json:"blocked_reason,omitempty"`
	ActionRequired  string                         `json:"action_required,omitempty"`
	BlockedSince    *int64                         `json:"blocked_since,omitempty"`
	WaitingOn       string                         `json:"waiting_on,omitempty"`
	SourceLabel     string                         `json:"source_label,omitempty"`
	DueAt           *int64                         `json:"due_at,omitempty"`
	CreatedAt       int64                          `json:"created_at"`
	UpdatedAt       int64                          `json:"updated_at"`
	CompletedCount  int                            `json:"completed_count"`
	TotalCount      int                            `json:"total_count"`
	SessionReuse    *protocol.SessionReuseDecision `json:"session_reuse,omitempty"`
	SubTasks        []SubTask                      `json:"subtasks,omitempty"`
}

type Attachment struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	MimeType      string `json:"mime_type"`
	SizeBytes     int64  `json:"size_bytes"`
	URL           string `json:"url"`
	MetaURL       string `json:"meta_url,omitempty"`
	ContentURL    string `json:"content_url,omitempty"`
	RelPath       string `json:"-"`
	SourceKind    string `json:"source_kind,omitempty"`  // upload | run_artifact | workspace_file
	PreviewKind   string `json:"preview_kind,omitempty"` // markdown | code | text | image | pdf | binary
	TaskID        string `json:"task_id,omitempty"`
	SubTaskID     string `json:"subtask_id,omitempty"`
	RunID         string `json:"run_id,omitempty"`
	NodeID        string `json:"node_id,omitempty"`
	WorkspaceRoot string `json:"-"`
	CreatedAt     int64  `json:"created_at,omitempty"`
}

type AttachmentMeta struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	MimeType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	PreviewKind    string `json:"preview_kind"` // markdown | code | text | image | pdf | binary
	Language       string `json:"language,omitempty"`
	IsText         bool   `json:"is_text"`
	IsPreviewable  bool   `json:"is_previewable"`
	Truncated      bool   `json:"truncated"`
	MaxTextBytes   int64  `json:"max_text_bytes"`
	MaxBinaryBytes int64  `json:"max_binary_bytes"`
	TooLarge       bool   `json:"too_large"`
	ETag           string `json:"etag,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	SourceKind     string `json:"source_kind,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	SubTaskID      string `json:"subtask_id,omitempty"`
	RunID          string `json:"run_id,omitempty"`
	NodeID         string `json:"node_id,omitempty"`
	URL            string `json:"url,omitempty"`
	ContentURL     string `json:"content_url"`
	SupportsRange  bool   `json:"supports_range"`
	CreatedAt      int64  `json:"created_at,omitempty"`
}

type AttachmentTextContent struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	MimeType            string `json:"mime_type"`
	PreviewKind         string `json:"preview_kind"`
	Language            string `json:"language,omitempty"`
	SizeBytes           int64  `json:"size_bytes"`
	Offset              int64  `json:"offset"`
	Limit               int64  `json:"limit"`
	ReturnedBytes       int64  `json:"returned_bytes"`
	Truncated           bool   `json:"truncated"`
	HasMore             bool   `json:"has_more"`
	NextOffset          int64  `json:"next_offset"`
	InvalidUTF8Replaced bool   `json:"invalid_utf8_replaced"`
	Content             string `json:"content"`
}

type SubTask struct {
	ID              string                         `json:"id"`
	TaskID          string                         `json:"task_id"`
	NodeID          string                         `json:"node_id"`
	NodeName        string                         `json:"node_name,omitempty"`
	NodeRoleTag     string                         `json:"node_role_tag,omitempty"`
	Title           string                         `json:"title"`
	Prompt          string                         `json:"prompt"`
	ExecutorType    string                         `json:"executor_type"`
	AgentTool       string                         `json:"agent_tool,omitempty"`
	TargetApp       string                         `json:"target_app,omitempty"`
	ProjectID       string                         `json:"project_id,omitempty"`
	ConversationID  string                         `json:"conversation_id,omitempty"`
	ForceNewSession bool                           `json:"force_new_session,omitempty"`
	SessionReuse    *protocol.SessionReuseDecision `json:"session_reuse,omitempty"`
	WorkingDir      string                         `json:"working_dir,omitempty"`
	UseWorktree     bool                           `json:"use_worktree,omitempty"`
	Attachments     []Attachment                   `json:"attachments,omitempty"`
	Status          string                         `json:"status"`
	DisplayState    string                         `json:"display_state,omitempty"` // running | idle | done | failed
	Blocked         bool                           `json:"blocked"`
	IsBlocked       bool                           `json:"is_blocked,omitempty"`
	BlockedType     string                         `json:"blocked_type,omitempty"`
	BlockedPriority string                         `json:"blocked_priority,omitempty"`
	BlockedReason   string                         `json:"blocked_reason,omitempty"`
	ActionRequired  string                         `json:"action_required,omitempty"`
	BlockedSince    *int64                         `json:"blocked_since,omitempty"`
	WaitingOn       string                         `json:"waiting_on,omitempty"`
	AttemptCount    int                            `json:"attempt_count,omitempty"`
	Summary         string                         `json:"summary,omitempty"`
	DisplaySummary  string                         `json:"display_summary,omitempty"`
	LiveActivity    string                         `json:"live_activity,omitempty"`
	LiveStepCount   int                            `json:"live_step_count,omitempty"`
	LiveUpdatedAt   int64                          `json:"live_updated_at,omitempty"`
	StepCount       int                            `json:"step_count,omitempty"`
	CurrentAction   string                         `json:"current_action,omitempty"`
	StartedAt       int64                          `json:"started_at,omitempty"`
	LatestRunID     string                         `json:"latest_run_id,omitempty"`
	MessageCount    int                            `json:"message_count"`
	CreatedAt       int64                          `json:"created_at"`
	UpdatedAt       int64                          `json:"updated_at"`
}

type Run struct {
	ID                 string                         `json:"id"`
	SubTaskID          string                         `json:"subtask_id"`
	NodeID             string                         `json:"node_id"`
	Attempt            int                            `json:"attempt"`
	ExecutorType       string                         `json:"executor_type,omitempty"`
	Status             string                         `json:"status"`
	ExitCode           int                            `json:"exit_code"`
	LogText            string                         `json:"log_text"`
	Artifacts          []Artifact                     `json:"artifacts"`
	ScreenshotPolicy   *protocol.ScreenshotPolicyRule `json:"screenshot_policy,omitempty"`
	MemoryPack         *protocol.MemoryPackReport     `json:"memory_pack,omitempty"`
	Story              *protocol.RunStorySummary      `json:"story,omitempty"`
	NoScreenshotReason string                         `json:"no_screenshot_reason,omitempty"`
	Summary            string                         `json:"summary,omitempty"`
	ResultText         string                         `json:"result_text,omitempty"`
	StepLogs           []string                       `json:"step_logs,omitempty"`
	ArtifactPaths      []string                       `json:"artifact_paths,omitempty"`
	ErrorMessage       string                         `json:"error_message,omitempty"`
	StepCount          int                            `json:"step_count,omitempty"`
	CurrentAction      string                         `json:"current_action,omitempty"`
	Steps              []protocol.ProgressStep        `json:"steps,omitempty"`
	StartedAt          int64                          `json:"started_at"`
	FinishedAt         *int64                         `json:"finished_at,omitempty"`
}

type Artifact struct {
	AttachmentID string `json:"attachment_id,omitempty"`
	Name         string `json:"name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
	URL          string `json:"url"`
	Kind         string `json:"kind,omitempty"`  // screenshot | terminal_snapshot | file
	Stage        string `json:"stage,omitempty"` // submitted | step | progress | approval | error | final
	Step         int    `json:"step,omitempty"`
	CapturedAt   int64  `json:"captured_at,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	Expired      bool   `json:"expired,omitempty"`
}

type TaskConversationResolution struct {
	TaskID         string                   `json:"task_id"`
	SubTaskID      string                   `json:"subtask_id,omitempty"`
	NodeID         string                   `json:"node_id,omitempty"`
	NodeName       string                   `json:"node_name,omitempty"`
	Available      bool                     `json:"available"`
	State          string                   `json:"state"`      // available_running | available_idle | ended | not_found | node_offline | not_applicable | not_started
	MatchType      string                   `json:"match_type"` // exact | fuzzy | none
	Reason         string                   `json:"reason,omitempty"`
	FallbackHint   string                   `json:"fallback_hint,omitempty"`
	ProjectID      string                   `json:"project_id,omitempty"`
	ConversationID string                   `json:"conversation_id,omitempty"`
	Conversation   *protocol.LocalAgentTask `json:"conversation,omitempty"`
}

type ThreadMessage struct {
	ID           string       `json:"id"`
	TaskID       string       `json:"task_id,omitempty"`
	SubTaskID    string       `json:"subtask_id,omitempty"`
	NodeID       string       `json:"node_id"`
	NodeName     string       `json:"node_name,omitempty"`
	Sender       string       `json:"sender"`   // controller | node | system
	MsgType      string       `json:"msg_type"` // text | log | artifact | action
	Content      string       `json:"content"`
	AttachmentID string       `json:"attachment_id,omitempty"`
	Attachments  []Attachment `json:"attachments,omitempty"`
	CreatedAt    int64        `json:"created_at"`
}

type PairCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	Used      bool   `json:"used"`
}

// API request payloads

type CreateSubTaskInput struct {
	NodeID          string                         `json:"node_id"`
	Title           string                         `json:"title,omitempty"`
	Prompt          string                         `json:"prompt,omitempty"`
	ExecutorType    string                         `json:"executor_type,omitempty"`
	AgentTool       string                         `json:"agent_tool,omitempty"`
	TargetApp       string                         `json:"target_app,omitempty"`
	ProjectID       string                         `json:"project_id,omitempty"`
	ConversationID  string                         `json:"conversation_id,omitempty"`
	ForceNewSession bool                           `json:"force_new_session,omitempty"`
	SessionReuse    *protocol.SessionReuseDecision `json:"session_reuse,omitempty"`
	WorkingDir      string                         `json:"working_dir,omitempty"`
	UseWorktree     bool                           `json:"use_worktree,omitempty"`
	Attachments     []Attachment                   `json:"attachments,omitempty"`
}

type CreateTaskRequest struct {
	Model                 string                         `json:"model,omitempty"`
	Effort                string                         `json:"effort,omitempty"`
	Mode                  string                         `json:"mode,omitempty"`
	Title                 string                         `json:"title"`
	Description           string                         `json:"description,omitempty"`
	Kind                  string                         `json:"kind"` // manual | single_agent | multi_split | multi_fanout
	ExecutorType          string                         `json:"executor_type,omitempty"`
	AgentTool             string                         `json:"agent_tool,omitempty"`
	TargetApp             string                         `json:"target_app,omitempty"`
	ProjectID             string                         `json:"project_id,omitempty"`
	ProjectName           string                         `json:"project_name,omitempty"`
	ProjectPath           string                         `json:"project_path,omitempty"`
	SourceTodoID          string                         `json:"source_todo_id,omitempty"`
	ConversationID        string                         `json:"conversation_id,omitempty"`
	ForceNewSession       bool                           `json:"force_new_session,omitempty"`
	SessionReuse          *protocol.SessionReuseDecision `json:"session_reuse,omitempty"`
	PreInjectedMemoryPack string                         `json:"pre_injected_memory_pack,omitempty"`
	PreInjectedMemoryMeta *protocol.MemoryPackReport     `json:"pre_injected_memory_meta,omitempty"`
	WorkingDir            string                         `json:"working_dir,omitempty"`
	UseWorktree           bool                           `json:"use_worktree,omitempty"`
	RequiresConfirm       bool                           `json:"requires_confirm"`
	SourceLabel           string                         `json:"source_label,omitempty"`
	DueAt                 *int64                         `json:"due_at,omitempty"`
	NodeIDs               []string                       `json:"node_ids,omitempty"`       // For single_agent or multi_fanout
	CapabilityTag         string                         `json:"capability_tag,omitempty"` // Optional tag-based fanout
	AttachmentIDs         []string                       `json:"attachment_ids,omitempty"`
	Attachments           []Attachment                   `json:"attachments,omitempty"`
	SubTasks              []CreateSubTaskInput           `json:"subtasks,omitempty"` // For multi_split
}

type Approval struct {
	ID             string `json:"id"`
	TaskID         string `json:"task_id"`
	SubTaskID      string `json:"subtask_id"`
	RunID          string `json:"run_id"`
	NodeID         string `json:"node_id"`
	NodeName       string `json:"node_name,omitempty"`
	ToolName       string `json:"tool_name"`
	Description    string `json:"description"`
	CommandPreview string `json:"command_preview"`
	Status         string `json:"status"` // pending | approved | denied
	Comment        string `json:"comment,omitempty"`
	CreatedAt      int64  `json:"created_at"`
	DecidedAt      *int64 `json:"decided_at,omitempty"`
}

type DecideApprovalRequest struct {
	Decision string `json:"decision"` // approve | deny
	Comment  string `json:"comment,omitempty"`
}

type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type VoiceTurn struct {
	Role string `json:"role"` // user | assistant
	Text string `json:"text"`
}

type ControllerCommandRequest struct {
	Model                 string                     `json:"model,omitempty"`
	Effort                string                     `json:"effort,omitempty"`
	Mode                  string                     `json:"mode,omitempty"`
	Command               string                     `json:"command"`
	PreferredTool         string                     `json:"preferred_tool,omitempty"`     // auto | antigravity | codex | claude | muse | shell
	PreferredExecutor     string                     `json:"preferred_executor,omitempty"` // auto | cli | desktop | computer_use | shell
	TargetNodeIDs         []string                   `json:"target_node_ids,omitempty"`
	ProjectID             string                     `json:"project_id,omitempty"`
	ProjectName           string                     `json:"project_name,omitempty"`
	WorkingDir            string                     `json:"working_dir,omitempty"`
	ForceNewSession       bool                       `json:"force_new_session,omitempty"`
	DirectDispatch        bool                       `json:"direct_dispatch,omitempty"`
	SourceTodoID          string                     `json:"source_todo_id,omitempty"`
	PreInjectedMemoryPack string                     `json:"pre_injected_memory_pack,omitempty"`
	PreInjectedMemoryMeta *protocol.MemoryPackReport `json:"pre_injected_memory_meta,omitempty"`
	RequiresConfirm       bool                       `json:"requires_confirm"`
	VoiceMode             bool                       `json:"voice_mode,omitempty"`
	FromRemote            bool                       `json:"from_remote,omitempty"`
	ActiveDisplay         int                        `json:"active_display,omitempty"`
	PointerX              float64                    `json:"pointer_x,omitempty"`
	PointerY              float64                    `json:"pointer_y,omitempty"`
	AttachmentIDs         []string                   `json:"attachment_ids,omitempty"`
	Attachments           []Attachment               `json:"attachments,omitempty"`
	History               []VoiceTurn                `json:"history,omitempty"`
}

type OptimizePromptRequest struct {
	Command           string `json:"command"`
	PreferredTool     string `json:"preferred_tool,omitempty"`
	PreferredExecutor string `json:"preferred_executor,omitempty"`
	ProjectID         string `json:"project_id,omitempty"`
	ProjectName       string `json:"project_name,omitempty"`
	WorkingDir        string `json:"working_dir,omitempty"`
}

type OptimizePromptResponse struct {
	OriginalPrompt  string `json:"original_prompt"`
	OptimizedPrompt string `json:"optimized_prompt"`
	SuggestedTitle  string `json:"suggested_title,omitempty"`
	Reason          string `json:"reason,omitempty"`
	Model           string `json:"model,omitempty"`
	LatencyMS       int64  `json:"latency_ms,omitempty"`
}

type NodeTaskBrief struct {
	SubTaskID string `json:"subtask_id"`
	TaskID    string `json:"task_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Summary   string `json:"summary,omitempty"`
	IsBugFix  bool   `json:"is_bug_fix,omitempty"`
	UpdatedAt int64  `json:"updated_at"`
}

type NodeTaskReport struct {
	NodeID             string          `json:"node_id"`
	NodeName           string          `json:"node_name"`
	RoleTag            string          `json:"role_tag"`
	Status             string          `json:"status"` // idle | busy | offline
	CPUPercent         float64         `json:"cpu_percent"`
	MemPercent         float64         `json:"mem_percent"`
	CurrentSummary     string          `json:"current_summary,omitempty"`
	TotalTasks         int             `json:"total_tasks"`
	DoneCount          int             `json:"done_count"`
	BugDoneCount       int             `json:"bug_done_count"`
	PendingReviewCount int             `json:"pending_review_count"`
	RunningCount       int             `json:"running_count"`
	FailedCount        int             `json:"failed_count"`
	QueuedCount        int             `json:"queued_count"`
	RecentTasks        []NodeTaskBrief `json:"recent_tasks,omitempty"`
}

type FleetReport struct {
	Period             string           `json:"period"`       // today | 7d | all
	PeriodLabel        string           `json:"period_label"` // 今日 | 近7天 | 累计
	GeneratedAt        int64            `json:"generated_at"`
	TotalNodes         int              `json:"total_nodes"`
	OnlineNodes        int              `json:"online_nodes"`
	TotalTasks         int              `json:"total_tasks"`
	TotalDone          int              `json:"total_done"`
	TotalBugDone       int              `json:"total_bug_done"`
	TotalPendingReview int              `json:"total_pending_review"`
	TotalRunning       int              `json:"total_running"`
	TotalFailed        int              `json:"total_failed"`
	Nodes              []NodeTaskReport `json:"nodes"`
	SummaryText        string           `json:"summary_text"`
}

type BrainSettings struct {
	BaseURL            string `json:"base_url"`
	APIKey             string `json:"api_key,omitempty"`
	HasAPIKey          bool   `json:"has_api_key"`
	Model              string `json:"model"`
	VisionModel        string `json:"vision_model"`
	VisionProvider     string `json:"vision_provider,omitempty"` // auto | gemini_cu | gemini | openai
	VisionBaseURL      string `json:"vision_base_url,omitempty"`
	VisionAPIKey       string `json:"vision_api_key,omitempty"`
	HasVisionAPIKey    bool   `json:"has_vision_api_key"`
	VisionMaxSteps     int    `json:"vision_max_steps,omitempty"`
	ClearVisionBaseURL bool   `json:"clear_vision_base_url,omitempty"`
	ClearVisionAPIKey  bool   `json:"clear_vision_api_key,omitempty"`
}

// EffectiveVisionProvider returns the normalized provider mode ("auto", "gemini_cu", "gemini", or "openai").
func (b BrainSettings) EffectiveVisionProvider() string {
	switch b.VisionProvider {
	case "gemini_cu", "gemini", "openai", "auto":
		return b.VisionProvider
	default:
		return "auto"
	}
}

// EffectiveVision resolves the active Computer Use vision endpoint, key, model and step cap,
// preferring dedicated vision credentials when configured and falling back to the main controller LLM.
func (b BrainSettings) EffectiveVision() (baseURL, apiKey, modelName string, maxSteps int, dedicated bool) {
	baseURL = b.VisionBaseURL
	if baseURL == "" {
		if b.VisionProvider == "gemini_cu" || b.VisionProvider == "gemini" {
			baseURL = "https://generativelanguage.googleapis.com"
			dedicated = true
		} else {
			baseURL = b.BaseURL
		}
	}
	apiKey = b.VisionAPIKey
	if apiKey != "" {
		dedicated = true
	} else {
		apiKey = b.APIKey
	}
	if b.VisionBaseURL != "" {
		dedicated = true
	}
	modelName = b.VisionModel
	if modelName == "" {
		if b.VisionProvider == "gemini_cu" {
			modelName = "gemini-4-hydrogen"
		} else if b.VisionProvider == "gemini" {
			modelName = "gemini-3.8-flash"
		} else {
			modelName = b.Model
		}
	}
	maxSteps = b.VisionMaxSteps
	if maxSteps <= 0 {
		maxSteps = 16
	}
	if maxSteps > 30 {
		maxSteps = 30
	}
	return baseURL, apiKey, modelName, maxSteps, dedicated
}

type PairNodeRequest struct {
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	GroupName    string   `json:"group_name"`
	RoleTag      string   `json:"role_tag"`
	OS           string   `json:"os"`
	Arch         string   `json:"arch"`
	Hostname     string   `json:"hostname"`
	Capabilities []string `json:"capabilities"`
	Executors    []string `json:"executors"`
	SandboxRoot  string   `json:"sandbox_root"`
}

type PairNodeResponse struct {
	NodeID string `json:"node_id"`
	Token  string `json:"token"`
	Node   Node   `json:"node"`
}

type ReviewRequest struct {
	Action  string `json:"action"` // approve | reject
	Comment string `json:"comment,omitempty"`
}

type UpdateManualTaskRequest struct {
	Status       string  `json:"status,omitempty"`
	Title        string  `json:"title,omitempty"`
	Description  *string `json:"description,omitempty"`
	DueAt        *int64  `json:"due_at,omitempty"`
	ProjectID    *string `json:"project_id,omitempty"`
	ProjectName  *string `json:"project_name,omitempty"`
	ProjectPath  *string `json:"project_path,omitempty"`
	ClearProject bool    `json:"clear_project,omitempty"`
}

type ExecuteTodoRequest struct {
	NodeID       string `json:"node_id,omitempty"`
	AgentTool    string `json:"agent_tool,omitempty"`
	ExecutorType string `json:"executor_type,omitempty"`
}

type SendMessageRequest struct {
	TaskID        string       `json:"task_id,omitempty"`
	SubTaskID     string       `json:"subtask_id,omitempty"`
	Content       string       `json:"content"`
	MsgType       string       `json:"msg_type,omitempty"`
	AttachmentIDs []string     `json:"attachment_ids,omitempty"`
	Attachments   []Attachment `json:"attachments,omitempty"`
}

// BlockerItem represents one unresolved blocked task, subtask, or local agent session awaiting user action.
type BlockerItem struct {
	ID                     string `json:"id"`
	Kind                   string `json:"kind"` // subtask | task | local_session
	TaskID                 string `json:"task_id,omitempty"`
	SubTaskID              string `json:"subtask_id,omitempty"`
	NodeID                 string `json:"node_id,omitempty"`
	NodeName               string `json:"node_name,omitempty"`
	ConversationID         string `json:"conversation_id,omitempty"`
	AgentTool              string `json:"agent_tool,omitempty"`
	ApprovalID             string `json:"approval_id,omitempty"`
	ProjectName            string `json:"project_name"`
	ProjectPath            string `json:"project_path,omitempty"`
	SessionTitle           string `json:"session_title"`
	Status                 string `json:"status"`
	Blocked                bool   `json:"blocked"`
	BlockedReason          string `json:"blocked_reason"`
	BlockedSince           int64  `json:"blocked_since"`
	BlockedDurationSeconds int64  `json:"blocked_duration_seconds"`
	BlockedDurationText    string `json:"blocked_duration_text"`
	WaitingOn              string `json:"waiting_on"`
	WaitingOnLabel         string `json:"waiting_on_label"`
	LastStepSummary        string `json:"last_step_summary"`
	UpdatedAt              int64  `json:"updated_at"`
}

type BlockerListResponse struct {
	Blockers    []BlockerItem `json:"blockers"`
	Count       int           `json:"count"`
	GeneratedAt int64         `json:"generated_at"`
}

type ResolveBlockerRequest struct {
	Note string `json:"note,omitempty"`
}

type ResolveBlockerResponse struct {
	OK         bool   `json:"ok"`
	Resolved   bool   `json:"resolved"`
	ID         string `json:"id"`
	Kind       string `json:"kind,omitempty"`
	ResolvedAt int64  `json:"resolved_at"`
}

type NotificationSettings struct {
	Enabled               bool `json:"enabled"`
	CooldownMinutes       int  `json:"cooldown_minutes"`
	ServerNativeAvailable bool `json:"server_native_available,omitempty"`
}

func NowUnix() int64 {
	return time.Now().Unix()
}
