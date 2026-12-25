package model

import "github.com/imchao9/visor/shared/protocol"

// ProjectDailyBucket aggregates per-day task progress and message interactions for dashboard charts.
type ProjectDailyBucket struct {
	Date          string `json:"date"`  // YYYY-MM-DD
	Label         string `json:"label"` // MM-DD or 今天
	DoneCount     int    `json:"done_count"`
	ActiveCount   int    `json:"active_count"`
	MessageCount  int    `json:"message_count"`
	UserMsgCount  int    `json:"user_msg_count"`
	AgentMsgCount int    `json:"agent_msg_count"`
}

// ProjectLocalAgentItem wraps a discovered local IDE/CLI agent session with its host node identity.
type ProjectLocalAgentItem struct {
	NodeID   string `json:"node_id"`
	NodeName string `json:"node_name"`
	protocol.LocalAgentTask
}

// ProjectOverviewItem summarizes the health, progress, active work, and message volume of one project.
type ProjectOverviewItem struct {
	Key                    string               `json:"key"`
	ProjectID              string               `json:"project_id,omitempty"`
	Name                   string               `json:"name"`
	Path                   string               `json:"path,omitempty"`
	Source                 string               `json:"source,omitempty"`
	NodeIDs                []string             `json:"node_ids,omitempty"`
	NodeNames              []string             `json:"node_names,omitempty"`
	Health                 string               `json:"health"` // blocked | attention | running | healthy | idle
	ProgressPercent        int                  `json:"progress_percent"`
	RunningCount           int                  `json:"running_count"`
	WaitingApprovalCount   int                  `json:"waiting_approval_count"`
	FailedCount            int                  `json:"failed_count"`
	PendingReviewCount     int                  `json:"pending_review_count"`
	PendingConfirmCount    int                  `json:"pending_confirm_count"`
	QueuedCount            int                  `json:"queued_count"`
	DoneCount              int                  `json:"done_count"`
	CancelledCount         int                  `json:"cancelled_count"`
	TotalTaskCount         int                  `json:"total_task_count"`
	AttentionCount         int                  `json:"attention_count"`
	LocalAgentRunningCount int                  `json:"local_agent_running_count"`
	LocalAgentCount        int                  `json:"local_agent_count"`
	TodoOpenCount          int                  `json:"todo_open_count,omitempty"`
	TodoDoneCount          int                  `json:"todo_done_count,omitempty"`
	TodoRunner             *ProjectTodoRunner   `json:"todo_runner,omitempty"`
	MessageCount           int                  `json:"message_count"`
	ToolCounts             map[string]int       `json:"tool_counts,omitempty"`
	LatestTitle            string               `json:"latest_title,omitempty"`
	LatestActivity         string               `json:"latest_activity,omitempty"`
	LastActiveAt           int64                `json:"last_active_at"`
	DailyActivity          []ProjectDailyBucket `json:"daily_activity,omitempty"`
}

// ProjectOverviewSummary provides portfolio-level KPI counters across all projects.
type ProjectOverviewSummary struct {
	TotalProjects     int `json:"total_projects"`
	ActiveProjects    int `json:"active_projects"`
	AttentionProjects int `json:"attention_projects"`
	TotalRunning      int `json:"total_running"`
	TotalAttention    int `json:"total_attention"`
	TotalDoneToday    int `json:"total_done_today"`
	TotalDone         int `json:"total_done"`
	TotalMessages     int `json:"total_messages"`
}

// ProjectOverviewResponse is returned by GET /api/v1/projects/overview.
type ProjectOverviewResponse struct {
	Summary        ProjectOverviewSummary `json:"summary"`
	ActivitySeries []ProjectDailyBucket   `json:"activity_series"`
	Projects       []ProjectOverviewItem  `json:"projects"`
}

// ProjectMessageItem represents a unified entry in a project's detailed message & activity timeline.
type ProjectMessageItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`     // message | milestone | approval | agent_session
	Sender    string `json:"sender"`   // controller | node | system | agent
	MsgType   string `json:"msg_type"` // text | artifact | milestone
	Title     string `json:"title,omitempty"`
	Content   string `json:"content"`
	TaskID    string `json:"task_id,omitempty"`
	SubTaskID string `json:"subtask_id,omitempty"`
	ConvID    string `json:"conv_id,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
	NodeName  string `json:"node_name,omitempty"`
	AgentTool string `json:"agent_tool,omitempty"`
	Status    string `json:"status,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// ProjectTodoRunner tracks continuous sequential execution of a project's todos.
type ProjectTodoRunner struct {
	ProjectKey       string `json:"project_key"`
	ProjectID        string `json:"project_id,omitempty"`
	ProjectName      string `json:"project_name"`
	ProjectPath      string `json:"project_path,omitempty"`
	Status           string `json:"status"` // running | watching | paused | stopped
	NodeID           string `json:"node_id,omitempty"`
	AgentTool        string `json:"agent_tool,omitempty"`
	ExecutorType     string `json:"executor_type,omitempty"`
	AutoAdvance      bool   `json:"auto_advance"`
	KeepWatching     bool   `json:"keep_watching"`
	StopOnError      bool   `json:"stop_on_error"`
	CurrentTodoID    string `json:"current_todo_id,omitempty"`
	CurrentTodoTitle string `json:"current_todo_title,omitempty"`
	CurrentTaskID    string `json:"current_task_id,omitempty"`
	CompletedCount   int    `json:"completed_count"`
	OpenTodoCount    int    `json:"open_todo_count,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	LastMessage      string `json:"last_message,omitempty"`
	StartedAt        int64  `json:"started_at,omitempty"`
	UpdatedAt        int64  `json:"updated_at"`
}

type StartProjectTodoRunnerRequest struct {
	ProjectKey   string `json:"project_key,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`
	ProjectName  string `json:"project_name,omitempty"`
	ProjectPath  string `json:"project_path,omitempty"`
	NodeID       string `json:"node_id,omitempty"`
	AgentTool    string `json:"agent_tool,omitempty"`
	ExecutorType string `json:"executor_type,omitempty"`
	AutoAdvance  *bool  `json:"auto_advance,omitempty"`
	KeepWatching *bool  `json:"keep_watching,omitempty"`
	StopOnError  *bool  `json:"stop_on_error,omitempty"`
}

type StopProjectTodoRunnerRequest struct {
	ProjectKey    string `json:"project_key,omitempty"`
	ProjectID     string `json:"project_id,omitempty"`
	ProjectName   string `json:"project_name,omitempty"`
	ProjectPath   string `json:"project_path,omitempty"`
	CancelCurrent bool   `json:"cancel_current,omitempty"`
}

// ProjectDetailResponse is returned by GET /api/v1/projects/detail.
type ProjectDetailResponse struct {
	Project        ProjectOverviewItem     `json:"project"`
	Tasks          []Task                  `json:"tasks"`
	Todos          []Task                  `json:"todos"`
	TodoRunner     *ProjectTodoRunner      `json:"todo_runner,omitempty"`
	LocalAgents    []ProjectLocalAgentItem `json:"local_agents"`
	Approvals      []Approval              `json:"approvals"`
	Messages       []ProjectMessageItem    `json:"messages"`
	ActivitySeries []ProjectDailyBucket    `json:"activity_series"`
}
