package db

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/imchao9/visor/server/internal/model"
)

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func scanProjectTodoRunner(scan func(dest ...any) error) (model.ProjectTodoRunner, error) {
	var r model.ProjectTodoRunner
	var autoAdv, keepWatch, stopErr int
	err := scan(
		&r.ProjectKey, &r.ProjectID, &r.ProjectName, &r.ProjectPath,
		&r.Status, &r.NodeID, &r.AgentTool, &r.ExecutorType,
		&autoAdv, &keepWatch, &stopErr,
		&r.CurrentTodoID, &r.CurrentTodoTitle, &r.CurrentTaskID,
		&r.CompletedCount, &r.LastError, &r.LastMessage,
		&r.StartedAt, &r.UpdatedAt,
	)
	if err != nil {
		return model.ProjectTodoRunner{}, err
	}
	r.AutoAdvance = autoAdv == 1
	r.KeepWatching = keepWatch == 1
	r.StopOnError = stopErr == 1
	return r, nil
}

const projectTodoRunnerSelectCols = `
	project_key, project_id, project_name, project_path,
	status, node_id, agent_tool, executor_type,
	auto_advance, keep_watching, stop_on_error,
	current_todo_id, current_todo_title, current_task_id,
	completed_count, last_error, last_message,
	started_at, updated_at`

func (s *Store) UpsertProjectTodoRunner(r model.ProjectTodoRunner) (model.ProjectTodoRunner, error) {
	r.ProjectKey = strings.TrimSpace(r.ProjectKey)
	if r.ProjectKey == "" {
		return model.ProjectTodoRunner{}, errors.New("project_key is required")
	}
	if r.UpdatedAt == 0 {
		r.UpdatedAt = model.NowUnix()
	}
	if r.Status == "" {
		r.Status = "stopped"
	}
	if r.AgentTool == "" {
		r.AgentTool = "auto"
	}
	if r.ExecutorType == "" {
		r.ExecutorType = "auto"
	}
	_, err := s.db.Exec(`
		INSERT INTO project_todo_runners (
			project_key, project_id, project_name, project_path,
			status, node_id, agent_tool, executor_type,
			auto_advance, keep_watching, stop_on_error,
			current_todo_id, current_todo_title, current_task_id,
			completed_count, last_error, last_message,
			started_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_key) DO UPDATE SET
			project_id = excluded.project_id,
			project_name = excluded.project_name,
			project_path = excluded.project_path,
			status = excluded.status,
			node_id = excluded.node_id,
			agent_tool = excluded.agent_tool,
			executor_type = excluded.executor_type,
			auto_advance = excluded.auto_advance,
			keep_watching = excluded.keep_watching,
			stop_on_error = excluded.stop_on_error,
			current_todo_id = excluded.current_todo_id,
			current_todo_title = excluded.current_todo_title,
			current_task_id = excluded.current_task_id,
			completed_count = excluded.completed_count,
			last_error = excluded.last_error,
			last_message = excluded.last_message,
			started_at = excluded.started_at,
			updated_at = excluded.updated_at`,
		r.ProjectKey, strings.TrimSpace(r.ProjectID), strings.TrimSpace(r.ProjectName), strings.TrimSpace(r.ProjectPath),
		r.Status, strings.TrimSpace(r.NodeID), strings.TrimSpace(r.AgentTool), strings.TrimSpace(r.ExecutorType),
		boolToInt(r.AutoAdvance), boolToInt(r.KeepWatching), boolToInt(r.StopOnError),
		strings.TrimSpace(r.CurrentTodoID), strings.TrimSpace(r.CurrentTodoTitle), strings.TrimSpace(r.CurrentTaskID),
		r.CompletedCount, strings.TrimSpace(r.LastError), strings.TrimSpace(r.LastMessage),
		r.StartedAt, r.UpdatedAt,
	)
	if err != nil {
		return model.ProjectTodoRunner{}, err
	}
	return s.GetProjectTodoRunner(r.ProjectKey)
}

func (s *Store) GetProjectTodoRunner(projectKey string) (model.ProjectTodoRunner, error) {
	row := s.db.QueryRow(`SELECT `+projectTodoRunnerSelectCols+` FROM project_todo_runners WHERE project_key = ?`, strings.TrimSpace(projectKey))
	r, err := scanProjectTodoRunner(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ProjectTodoRunner{}, ErrNotFound
	}
	return r, err
}

func (s *Store) ListProjectTodoRunners() ([]model.ProjectTodoRunner, error) {
	rows, err := s.db.Query(`SELECT ` + projectTodoRunnerSelectCols + ` FROM project_todo_runners ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.ProjectTodoRunner
	for rows.Next() {
		r, err := scanProjectTodoRunner(rows.Scan)
		if err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	if list == nil {
		list = make([]model.ProjectTodoRunner, 0)
	}
	return list, nil
}
