package model

import "strings"

const (
	CompanionRoleAssistant = "assistant"
	CompanionRoleMentor    = "mentor"

	CompanionMsgRoleUser      = "user"
	CompanionMsgRoleAssistant = "assistant"
	CompanionMsgRoleSystem    = "system"

	CompanionMsgStatusSent  = "sent"
	CompanionMsgStatusError = "error"

	GrowthGoalStatusActive    = "active"
	GrowthGoalStatusCompleted = "completed"
	GrowthGoalStatusPaused    = "paused"
)

func NormalizeCompanionRole(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CompanionRoleAssistant:
		return CompanionRoleAssistant, true
	case CompanionRoleMentor:
		return CompanionRoleMentor, true
	default:
		return "", false
	}
}

func NormalizeGrowthGoalStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", GrowthGoalStatusActive:
		return GrowthGoalStatusActive, true
	case GrowthGoalStatusCompleted:
		return GrowthGoalStatusCompleted, true
	case GrowthGoalStatusPaused:
		return GrowthGoalStatusPaused, true
	default:
		return "", false
	}
}

type CompanionGuideCard struct {
	ID       string `json:"id"`
	Role     string `json:"role"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Prompt   string `json:"prompt"`
	Tag      string `json:"tag"`
	Grounded bool   `json:"grounded,omitempty"`
}

type CompanionMessage struct {
	ID          string            `json:"id"`
	SessionID   string            `json:"session_id"`
	Role        string            `json:"role"` // user | assistant | system
	Content     string            `json:"content"`
	CreatedAt   int64             `json:"created_at"`
	Status      string            `json:"status"` // sent | error
	Suggestions []string          `json:"suggestions"`
	Meta        map[string]string `json:"meta"`
}

type CompanionSession struct {
	ID           string             `json:"id"`
	Role         string             `json:"role"` // assistant | mentor
	Title        string             `json:"title"`
	Summary      string             `json:"summary"`
	TopicTag     string             `json:"topic_tag"`
	Pinned       bool               `json:"pinned"`
	UnreadCount  int                `json:"unread_count"`
	MessageCount int                `json:"message_count"`
	CreatedAt    int64              `json:"created_at"`
	UpdatedAt    int64              `json:"updated_at"`
	Messages     []CompanionMessage `json:"messages"`
}

type GrowthGoal struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Progress    int    `json:"progress"` // 0..100
	Status      string `json:"status"`   // active | completed | paused
	TargetDate  *int64 `json:"target_date,omitempty"`
	Notes       string `json:"notes"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

type CompanionContextMetrics struct {
	TasksTotal         int `json:"tasks_total"`
	TasksDone          int `json:"tasks_done"`
	TasksRunning       int `json:"tasks_running"`
	TasksFailed        int `json:"tasks_failed"`
	TasksPendingReview int `json:"tasks_pending_review"`
	PendingApprovals   int `json:"pending_approvals"`
	RunningLocalAgents int `json:"running_local_agents"`
	BugDone7d          int `json:"bug_done_7d"`
	TodosTotal         int `json:"todos_total"`
	TodosDone          int `json:"todos_done"`
	GoalsTotal         int `json:"goals_total"`
	GoalsCompleted     int `json:"goals_completed"`
	GoalsAvgProgress   int `json:"goals_avg_progress"`
	ActiveProjects     int `json:"active_projects"`
	OnlineNodes        int `json:"online_nodes"`
	CompanionSessions  int `json:"companion_sessions"`
}

type CompanionRecentTask struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	ProjectName string `json:"project_name,omitempty"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Summary     string `json:"summary,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

type CompanionContext struct {
	Role            string                  `json:"role"`
	ModelConfigured bool                    `json:"model_configured"`
	ModelName       string                  `json:"model_name"`
	GeneratedAt     int64                   `json:"generated_at"`
	Metrics         CompanionContextMetrics `json:"metrics"`
	Goals           []GrowthGoal            `json:"goals"`
	OpenTodos       []CompanionRecentTask   `json:"open_todos"`
	RecentTasks     []CompanionRecentTask   `json:"recent_tasks"`
	ActiveProjects  []string                `json:"active_projects"`
	GuideCards      []CompanionGuideCard    `json:"guide_cards"`
}

type CreateCompanionSessionRequest struct {
	Role     string `json:"role,omitempty"`
	Title    string `json:"title,omitempty"`
	TopicTag string `json:"topic_tag,omitempty"`
}

type SendCompanionMessageRequest struct {
	SessionID   string   `json:"session_id,omitempty"`
	Role        string   `json:"role,omitempty"`
	Content     string   `json:"content"`
	ContextTags []string `json:"context_tags,omitempty"`
}

type SendCompanionMessageResponse struct {
	UserMessage  CompanionMessage  `json:"user_message"`
	ReplyMessage CompanionMessage  `json:"reply_message"`
	Session      *CompanionSession `json:"session,omitempty"`
}

type CreateGrowthGoalRequest struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
	Progress    int    `json:"progress,omitempty"`
	TargetDate  *int64 `json:"target_date,omitempty"`
	Notes       string `json:"notes,omitempty"`
}

type UpdateGrowthGoalRequest struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Category    *string `json:"category,omitempty"`
	Progress    *int    `json:"progress,omitempty"`
	Status      *string `json:"status,omitempty"`
	TargetDate  *int64  `json:"target_date,omitempty"`
	Notes       *string `json:"notes,omitempty"`
}
