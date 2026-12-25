package db

import (
	"database/sql"
	"strings"
	"time"
)

// LocalAgentStatusOverride records a user's manual status override for a local IDE session.
type LocalAgentStatusOverride struct {
	NodeID        string `json:"node_id"`
	ConvID        string `json:"conv_id"`
	Status        string `json:"status"` // done | attention | archived
	BaseStepCount int    `json:"base_step_count"`
	BaseUpdatedAt int64  `json:"base_updated_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

// NormalizeLocalAgentManualStatus validates and normalizes user-selected local session status values.
// Returns ("", true) for auto/clear, or (normalized, true) for valid overrides.
func NormalizeLocalAgentManualStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto", "idle", "open", "reopen", "active":
		return "", true
	case "done", "completed":
		return "done", true
	case "attention", "pending_review", "todo", "followup":
		return "attention", true
	case "archived", "cancelled", "hidden":
		return "archived", true
	default:
		return "", false
	}
}

// ShouldAutoClear reports whether a done/archived override has become stale because the underlying
// local IDE session resumed execution or advanced to new steps.
func (o LocalAgentStatusOverride) ShouldAutoClear(liveStatus string, liveSteps int, liveUpdatedAt int64) bool {
	if o.Status != "done" && o.Status != "archived" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(liveStatus), "running") {
		return true
	}
	if o.BaseStepCount > 0 && liveSteps > o.BaseStepCount {
		return true
	}
	if o.BaseUpdatedAt > 0 && liveUpdatedAt > o.BaseUpdatedAt+15 {
		return true
	}
	return false
}

func (s *Store) SetLocalAgentStatusOverride(nodeID, convID, status string, baseStepCount int, baseUpdatedAt int64) error {
	nodeID = strings.TrimSpace(nodeID)
	convID = strings.TrimSpace(convID)
	if nodeID == "" || convID == "" {
		return nil
	}
	norm, ok := NormalizeLocalAgentManualStatus(status)
	if !ok || norm == "" {
		return s.DeleteLocalAgentStatusOverride(nodeID, convID)
	}
	now := time.Now().Unix()
	_, err := s.db.Exec(`
		INSERT INTO local_agent_status_overrides (node_id, conv_id, status, base_step_count, base_updated_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id, conv_id) DO UPDATE SET
			status = excluded.status,
			base_step_count = excluded.base_step_count,
			base_updated_at = excluded.base_updated_at,
			updated_at = excluded.updated_at`,
		nodeID, convID, norm, baseStepCount, baseUpdatedAt, now)
	return err
}

func (s *Store) DeleteLocalAgentStatusOverride(nodeID, convID string) error {
	_, err := s.db.Exec(`DELETE FROM local_agent_status_overrides WHERE node_id = ? AND conv_id = ?`,
		strings.TrimSpace(nodeID), strings.TrimSpace(convID))
	return err
}

func (s *Store) GetLocalAgentStatusOverride(nodeID, convID string) (LocalAgentStatusOverride, bool, error) {
	var o LocalAgentStatusOverride
	err := s.db.QueryRow(`
		SELECT node_id, conv_id, status, base_step_count, base_updated_at, updated_at
		FROM local_agent_status_overrides
		WHERE node_id = ? AND conv_id = ?`,
		strings.TrimSpace(nodeID), strings.TrimSpace(convID)).
		Scan(&o.NodeID, &o.ConvID, &o.Status, &o.BaseStepCount, &o.BaseUpdatedAt, &o.UpdatedAt)
	if err == sql.ErrNoRows {
		return LocalAgentStatusOverride{}, false, nil
	}
	if err != nil {
		return LocalAgentStatusOverride{}, false, err
	}
	return o, true, nil
}

func (s *Store) ListLocalAgentStatusOverridesByNode(nodeID string) (map[string]LocalAgentStatusOverride, error) {
	rows, err := s.db.Query(`
		SELECT node_id, conv_id, status, base_step_count, base_updated_at, updated_at
		FROM local_agent_status_overrides
		WHERE node_id = ?`, strings.TrimSpace(nodeID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]LocalAgentStatusOverride)
	for rows.Next() {
		var o LocalAgentStatusOverride
		if err := rows.Scan(&o.NodeID, &o.ConvID, &o.Status, &o.BaseStepCount, &o.BaseUpdatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out[o.ConvID] = o
	}
	return out, rows.Err()
}
