package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/model"
)

// --- Companion Sessions & Messages (Mentor / Assistant real persistence) ---

func (s *Store) CreateCompanionSession(role, title, topicTag string) (model.CompanionSession, error) {
	normRole, ok := model.NormalizeCompanionRole(role)
	if !ok {
		return model.CompanionSession{}, errors.New("invalid companion role")
	}
	now := model.NowUnix()
	id := normRole + "_sess_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		if normRole == model.CompanionRoleMentor {
			cleanTitle = "新导师对谈"
		} else {
			cleanTitle = "新助理对话"
		}
	}
	cleanTag := strings.TrimSpace(topicTag)
	if cleanTag == "" {
		if normRole == model.CompanionRoleMentor {
			cleanTag = "深度思考"
		} else {
			cleanTag = "效率协作"
		}
	}

	_, err := s.db.Exec(`
		INSERT INTO companion_sessions (id, role, title, summary, topic_tag, pinned, unread_count, created_at, updated_at)
		VALUES (?, ?, ?, '', ?, 0, 0, ?, ?)`,
		id, normRole, cleanTitle, cleanTag, now, now,
	)
	if err != nil {
		return model.CompanionSession{}, err
	}
	return s.GetCompanionSession(id, false)
}

func (s *Store) GetCompanionSession(sessionID string, includeMessages bool) (model.CompanionSession, error) {
	var sess model.CompanionSession
	var pinnedInt int
	err := s.db.QueryRow(`
		SELECT s.id, s.role, s.title, s.summary, s.topic_tag, s.pinned, s.unread_count,
		       (SELECT COUNT(*) FROM companion_messages m WHERE m.session_id = s.id) AS msg_cnt,
		       s.created_at, s.updated_at
		FROM companion_sessions s
		WHERE s.id = ?`, strings.TrimSpace(sessionID),
	).Scan(
		&sess.ID, &sess.Role, &sess.Title, &sess.Summary, &sess.TopicTag,
		&pinnedInt, &sess.UnreadCount, &sess.MessageCount, &sess.CreatedAt, &sess.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.CompanionSession{}, ErrNotFound
	}
	if err != nil {
		return model.CompanionSession{}, err
	}
	sess.Pinned = pinnedInt == 1
	if includeMessages {
		msgs, err := s.ListCompanionMessages(sess.ID, 200)
		if err != nil {
			return model.CompanionSession{}, err
		}
		sess.Messages = msgs
		sess.MessageCount = len(msgs)
	} else {
		sess.Messages = make([]model.CompanionMessage, 0)
	}
	return sess, nil
}

func (s *Store) ListCompanionSessions(role string, limit int) ([]model.CompanionSession, error) {
	normRole, ok := model.NormalizeCompanionRole(role)
	if !ok {
		return nil, errors.New("invalid companion role")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT s.id, s.role, s.title, s.summary, s.topic_tag, s.pinned, s.unread_count,
		       (SELECT COUNT(*) FROM companion_messages m WHERE m.session_id = s.id) AS msg_cnt,
		       s.created_at, s.updated_at
		FROM companion_sessions s
		WHERE s.role = ?
		ORDER BY s.pinned DESC, s.updated_at DESC, s.rowid DESC
		LIMIT ?`, normRole, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.CompanionSession, 0)
	for rows.Next() {
		var sess model.CompanionSession
		var pinnedInt int
		if err := rows.Scan(
			&sess.ID, &sess.Role, &sess.Title, &sess.Summary, &sess.TopicTag,
			&pinnedInt, &sess.UnreadCount, &sess.MessageCount, &sess.CreatedAt, &sess.UpdatedAt,
		); err != nil {
			return nil, err
		}
		sess.Pinned = pinnedInt == 1
		sess.Messages = make([]model.CompanionMessage, 0)
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) DeleteCompanionSession(sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM companion_messages WHERE session_id = ?`, sid); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM companion_sessions WHERE id = ?`, sid)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) ListCompanionMessages(sessionID string, limit int) ([]model.CompanionMessage, error) {
	sid := strings.TrimSpace(sessionID)
	// Confirm session exists
	var exists int
	if err := s.db.QueryRow(`SELECT 1 FROM companion_sessions WHERE id = ?`, sid).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`
		SELECT id, session_id, role, content, status, suggestions_json, meta_json, created_at
		FROM companion_messages
		WHERE session_id = ?
		ORDER BY created_at ASC, rowid ASC
		LIMIT ?`, sid, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.CompanionMessage, 0)
	for rows.Next() {
		var m model.CompanionMessage
		var sugJSON, metaJSON string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &m.Status, &sugJSON, &metaJSON, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.Suggestions = make([]string, 0)
		if sugJSON != "" {
			_ = json.Unmarshal([]byte(sugJSON), &m.Suggestions)
			if m.Suggestions == nil {
				m.Suggestions = make([]string, 0)
			}
		}
		m.Meta = make(map[string]string)
		if metaJSON != "" {
			_ = json.Unmarshal([]byte(metaJSON), &m.Meta)
			if m.Meta == nil {
				m.Meta = make(map[string]string)
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type CompanionTurnInput struct {
	SessionID        string
	Role             string // mentor | assistant
	UserContent      string
	ReplyContent     string
	ReplySuggestions []string
	ReplyMeta        map[string]string
	SessionTitle     string
	SessionSummary   string
	TopicTag         string
}

// SaveCompanionTurn atomically creates (if needed) a companion session and persists both
// the user message and the real LLM reply message.
func (s *Store) SaveCompanionTurn(in CompanionTurnInput) (model.SendCompanionMessageResponse, error) {
	normRole, ok := model.NormalizeCompanionRole(in.Role)
	if !ok {
		return model.SendCompanionMessageResponse{}, errors.New("invalid companion role")
	}
	userText := strings.TrimSpace(in.UserContent)
	replyText := strings.TrimSpace(in.ReplyContent)
	if userText == "" || replyText == "" {
		return model.SendCompanionMessageResponse{}, errors.New("user content and reply content are required")
	}

	now := model.NowUnix()
	sid := strings.TrimSpace(in.SessionID)
	creating := sid == ""
	if creating {
		sid = normRole + "_sess_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}

	tx, err := s.db.Begin()
	if err != nil {
		return model.SendCompanionMessageResponse{}, err
	}
	defer tx.Rollback()

	defaultTitle := "新助理对话"
	defaultTag := "效率协作"
	if normRole == model.CompanionRoleMentor {
		defaultTitle = "新导师对谈"
		defaultTag = "深度思考"
	}

	title := strings.TrimSpace(in.SessionTitle)
	if title == "" {
		title = deriveCompactTitle(userText, 20)
	}
	tag := strings.TrimSpace(in.TopicTag)
	if tag == "" {
		tag = defaultTag
	}
	summary := strings.TrimSpace(in.SessionSummary)
	if summary == "" {
		summary = deriveCompactSummary(replyText, 44)
	}

	if creating {
		_, err = tx.Exec(`
			INSERT INTO companion_sessions (id, role, title, summary, topic_tag, pinned, unread_count, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 0, 0, ?, ?)`,
			sid, normRole, title, summary, tag, now, now,
		)
		if err != nil {
			return model.SendCompanionMessageResponse{}, err
		}
	} else {
		var existingRole, existingTitle, existingTag string
		err = tx.QueryRow(`SELECT role, title, topic_tag FROM companion_sessions WHERE id = ?`, sid).
			Scan(&existingRole, &existingTitle, &existingTag)
		if errors.Is(err, sql.ErrNoRows) {
			return model.SendCompanionMessageResponse{}, ErrNotFound
		}
		if err != nil {
			return model.SendCompanionMessageResponse{}, err
		}
		nextTitle := existingTitle
		if strings.TrimSpace(existingTitle) == "" || existingTitle == defaultTitle || existingTitle == "新导师对谈" || existingTitle == "新助理对话" {
			nextTitle = title
		}
		nextTag := existingTag
		if strings.TrimSpace(existingTag) == "" || existingTag == defaultTag || existingTag == "深度思考" || existingTag == "效率协作" {
			if strings.TrimSpace(in.TopicTag) != "" {
				nextTag = strings.TrimSpace(in.TopicTag)
			}
		}
		_, err = tx.Exec(`
			UPDATE companion_sessions
			SET title = ?, summary = ?, topic_tag = ?, unread_count = 0, updated_at = ?
			WHERE id = ?`,
			nextTitle, summary, nextTag, now, sid,
		)
		if err != nil {
			return model.SendCompanionMessageResponse{}, err
		}
	}

	userMsgID := "cmsg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	replyMsgID := "cmsg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	sugs := in.ReplySuggestions
	if sugs == nil {
		sugs = make([]string, 0)
	}
	sugsJSON, _ := json.Marshal(sugs)
	meta := in.ReplyMeta
	if meta == nil {
		meta = make(map[string]string)
	}
	metaJSON, _ := json.Marshal(meta)

	_, err = tx.Exec(`
		INSERT INTO companion_messages (id, session_id, role, content, status, suggestions_json, meta_json, created_at)
		VALUES (?, ?, ?, ?, ?, '[]', '{}', ?)`,
		userMsgID, sid, model.CompanionMsgRoleUser, userText, model.CompanionMsgStatusSent, now,
	)
	if err != nil {
		return model.SendCompanionMessageResponse{}, err
	}

	replyAt := now
	_, err = tx.Exec(`
		INSERT INTO companion_messages (id, session_id, role, content, status, suggestions_json, meta_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		replyMsgID, sid, model.CompanionMsgRoleAssistant, replyText, model.CompanionMsgStatusSent, string(sugsJSON), string(metaJSON), replyAt,
	)
	if err != nil {
		return model.SendCompanionMessageResponse{}, err
	}

	if err := tx.Commit(); err != nil {
		return model.SendCompanionMessageResponse{}, err
	}

	sess, err := s.GetCompanionSession(sid, true)
	if err != nil {
		return model.SendCompanionMessageResponse{}, err
	}

	userMsg := model.CompanionMessage{
		ID:          userMsgID,
		SessionID:   sid,
		Role:        model.CompanionMsgRoleUser,
		Content:     userText,
		CreatedAt:   now,
		Status:      model.CompanionMsgStatusSent,
		Suggestions: make([]string, 0),
		Meta:        make(map[string]string),
	}
	replyMsg := model.CompanionMessage{
		ID:          replyMsgID,
		SessionID:   sid,
		Role:        model.CompanionMsgRoleAssistant,
		Content:     replyText,
		CreatedAt:   replyAt,
		Status:      model.CompanionMsgStatusSent,
		Suggestions: sugs,
		Meta:        meta,
	}

	return model.SendCompanionMessageResponse{
		UserMessage:  userMsg,
		ReplyMessage: replyMsg,
		Session:      &sess,
	}, nil
}

// --- Growth Goals (Learning & capability progression persisted in SQLite) ---

func clampProgress(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func (s *Store) CreateGrowthGoal(req model.CreateGrowthGoalRequest) (model.GrowthGoal, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return model.GrowthGoal{}, errors.New("目标标题不能为空")
	}
	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		cat = "能力跃迁"
	}
	prog := clampProgress(req.Progress)
	status := model.GrowthGoalStatusActive
	if prog >= 100 {
		status = model.GrowthGoalStatusCompleted
	}
	now := model.NowUnix()
	id := "goal_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	_, err := s.db.Exec(`
		INSERT INTO growth_goals (id, title, description, category, progress, status, target_date, notes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, title, strings.TrimSpace(req.Description), cat, prog, status, req.TargetDate, strings.TrimSpace(req.Notes), now, now,
	)
	if err != nil {
		return model.GrowthGoal{}, err
	}
	return s.GetGrowthGoal(id)
}

func (s *Store) GetGrowthGoal(id string) (model.GrowthGoal, error) {
	var g model.GrowthGoal
	err := s.db.QueryRow(`
		SELECT id, title, description, category, progress, status, target_date, notes, created_at, updated_at
		FROM growth_goals
		WHERE id = ?`, strings.TrimSpace(id),
	).Scan(&g.ID, &g.Title, &g.Description, &g.Category, &g.Progress, &g.Status, &g.TargetDate, &g.Notes, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.GrowthGoal{}, ErrNotFound
	}
	return g, err
}

func (s *Store) ListGrowthGoals() ([]model.GrowthGoal, error) {
	rows, err := s.db.Query(`
		SELECT id, title, description, category, progress, status, target_date, notes, created_at, updated_at
		FROM growth_goals
		ORDER BY
			CASE status WHEN 'active' THEN 0 WHEN 'paused' THEN 1 ELSE 2 END ASC,
			updated_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.GrowthGoal, 0)
	for rows.Next() {
		var g model.GrowthGoal
		if err := rows.Scan(&g.ID, &g.Title, &g.Description, &g.Category, &g.Progress, &g.Status, &g.TargetDate, &g.Notes, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) UpdateGrowthGoal(id string, req model.UpdateGrowthGoalRequest) (model.GrowthGoal, error) {
	existing, err := s.GetGrowthGoal(id)
	if err != nil {
		return model.GrowthGoal{}, err
	}
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return model.GrowthGoal{}, errors.New("目标标题不能为空")
		}
		existing.Title = t
	}
	if req.Description != nil {
		existing.Description = strings.TrimSpace(*req.Description)
	}
	if req.Category != nil {
		if c := strings.TrimSpace(*req.Category); c != "" {
			existing.Category = c
		}
	}
	if req.Progress != nil {
		existing.Progress = clampProgress(*req.Progress)
		if req.Status == nil {
			if existing.Progress >= 100 {
				existing.Status = model.GrowthGoalStatusCompleted
			} else if existing.Status == model.GrowthGoalStatusCompleted {
				existing.Status = model.GrowthGoalStatusActive
			}
		}
	}
	if req.Status != nil {
		st, ok := model.NormalizeGrowthGoalStatus(*req.Status)
		if !ok {
			return model.GrowthGoal{}, errors.New("invalid goal status")
		}
		existing.Status = st
		if st == model.GrowthGoalStatusCompleted && req.Progress == nil {
			existing.Progress = 100
		}
	}
	if req.TargetDate != nil {
		existing.TargetDate = req.TargetDate
	}
	if req.Notes != nil {
		existing.Notes = strings.TrimSpace(*req.Notes)
	}
	existing.UpdatedAt = model.NowUnix()

	_, err = s.db.Exec(`
		UPDATE growth_goals
		SET title = ?, description = ?, category = ?, progress = ?, status = ?, target_date = ?, notes = ?, updated_at = ?
		WHERE id = ?`,
		existing.Title, existing.Description, existing.Category, existing.Progress,
		existing.Status, existing.TargetDate, existing.Notes, existing.UpdatedAt, existing.ID,
	)
	if err != nil {
		return model.GrowthGoal{}, err
	}
	return s.GetGrowthGoal(existing.ID)
}

func (s *Store) DeleteGrowthGoal(id string) error {
	res, err := s.db.Exec(`DELETE FROM growth_goals WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func deriveCompactTitle(text string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " ")), " ")
	rs := []rune(clean)
	if len(rs) <= maxRunes {
		return clean
	}
	return string(rs[:maxRunes]) + "…"
}

func deriveCompactSummary(text string, maxRunes int) string {
	r := strings.NewReplacer("#", "", "*", "", ">", "", "`", "", "\r", " ", "\n", " ")
	clean := strings.Join(strings.Fields(r.Replace(text)), " ")
	rs := []rune(clean)
	if len(rs) <= maxRunes {
		return clean
	}
	return string(rs[:maxRunes]) + "…"
}
