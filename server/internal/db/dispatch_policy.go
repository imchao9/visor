package db

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

// GetDispatchPolicy reads the persisted dispatch policy (memory pack + session reuse), falling back to defaults.
func (s *Store) GetDispatchPolicy() protocol.DispatchPolicyConfig {
	cfg := protocol.DefaultDispatchPolicy()
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'dispatch_policy'`).Scan(&raw); err == nil && strings.TrimSpace(raw) != "" {
		var saved protocol.DispatchPolicyConfig
		if json.Unmarshal([]byte(raw), &saved) == nil {
			cfg = saved.Normalize()
		}
	}
	return cfg.Normalize()
}

// SaveDispatchPolicy normalizes and persists the unified dispatch policy in SQLite settings.
func (s *Store) SaveDispatchPolicy(in protocol.DispatchPolicyConfig) (protocol.DispatchPolicyConfig, error) {
	cur := s.GetDispatchPolicy()
	if in.Version <= cur.Version {
		in.Version = cur.Version + 1
	}
	in.UpdatedAt = model.NowUnix()
	norm := in.Normalize()
	raw, err := json.Marshal(norm)
	if err != nil {
		return protocol.DispatchPolicyConfig{}, err
	}
	_, err = s.db.Exec(
		`INSERT INTO settings (key, value) VALUES ('dispatch_policy', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	if err != nil {
		return protocol.DispatchPolicyConfig{}, err
	}
	return norm, nil
}

// ListRecentProjectSessions returns recent Visor-dispatched sessions on a node that bound a concrete conversation_id,
// supplementing the daemon's live top-25 heartbeat agent list for session reuse matching.
func (s *Store) ListRecentProjectSessions(nodeID string, limit int) []protocol.LocalAgentTask {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil
	}
	rows, err := s.db.Query(`
		SELECT st.conversation_id, st.agent_tool, COALESCE(st.executor_type, ''), st.title, COALESCE(t.clean_title, ''), st.project_id, st.working_dir, st.summary, st.status, st.updated_at
		FROM subtasks st
		LEFT JOIN tasks t ON t.id = st.task_id
		WHERE st.node_id = ? AND COALESCE(st.conversation_id, '') != ''
		ORDER BY st.updated_at DESC
		LIMIT ?`, nodeID, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	seen := map[string]bool{}
	out := make([]protocol.LocalAgentTask, 0, limit)
	for rows.Next() {
		var convID, agentTool, executor, title, cleanTitle, projID, workDir, summary, status string
		var updatedAt int64
		if err := rows.Scan(&convID, &agentTool, &executor, &title, &cleanTitle, &projID, &workDir, &summary, &status, &updatedAt); err != nil {
			continue
		}
		convID = strings.TrimSpace(convID)
		if convID == "" || seen[convID] || strings.HasPrefix(convID, "cli_") {
			continue
		}
		seen[convID] = true

		agent := strings.ToLower(strings.TrimSpace(agentTool))
		if agent == "" || agent == protocol.ToolAuto {
			switch {
			case strings.HasPrefix(convID, "claude_"):
				agent = protocol.ToolClaude
			case strings.HasPrefix(convID, "codex_"):
				agent = protocol.ToolCodex
			case strings.HasPrefix(convID, protocol.OMPConversationPrefix):
				agent = protocol.ToolOMP
			case strings.HasPrefix(convID, "muse_"):
				agent = protocol.ToolMuse
			default:
				agent = protocol.ToolAntigravity
			}
		}
		stLabel := "idle"
		if status == protocol.StatusRunning || status == protocol.StatusDispatched || status == protocol.StatusWaitingApproval {
			stLabel = "running"
		}
		projName := ""
		if strings.TrimSpace(workDir) != "" {
			projName = filepath.Base(filepath.Clean(workDir))
		}
		effTitle := strings.TrimSpace(cleanTitle)
		if effTitle == "" {
			effTitle = strings.TrimSpace(title)
		}
		transport := ""
		if agent == protocol.ToolAntigravity && (executor == protocol.ExecutorCLI || executor == protocol.ExecutorDesktop) {
			transport = executor
		}
		out = append(out, protocol.LocalAgentTask{
			Transport:   transport,
			ID:          convID,
			Agent:       agent,
			Title:       effTitle,
			CleanTitle:  effTitle,
			RawTitle:    strings.TrimSpace(title),
			Project:     projName,
			ProjectID:   strings.TrimSpace(projID),
			ProjectPath: strings.TrimSpace(workDir),
			Summary:     strings.TrimSpace(summary),
			Status:      stLabel,
			UpdatedAt:   updatedAt,
		})
	}
	return out
}
