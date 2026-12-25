package db

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidCode  = errors.New("invalid or expired pair code")
	ErrUnauthorized = errors.New("unauthorized")
)

type Store struct {
	db        *sql.DB
	done      chan struct{}
	closeOnce sync.Once
}

func Open(path string) (*Store, error) {
	dsn := path
	if path != ":memory:" && !strings.Contains(path, "?") {
		dsn = path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1) // SQLite serial writer safety
	s := &Store{db: conn, done: make(chan struct{})}
	if err := s.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.closeOnce.Do(func() { close(s.done) })
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	group_name TEXT NOT NULL DEFAULT '默认节点',
	role_tag TEXT NOT NULL DEFAULT '技术',
	os TEXT NOT NULL DEFAULT 'macos',
	arch TEXT NOT NULL DEFAULT 'arm64',
	hostname TEXT NOT NULL DEFAULT '',
	capabilities_json TEXT NOT NULL DEFAULT '[]',
	omp_models_json TEXT NOT NULL DEFAULT '[]',
	executors_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'offline',
	cpu_percent REAL NOT NULL DEFAULT 0,
	mem_percent REAL NOT NULL DEFAULT 0,
	current_subtask_id TEXT NOT NULL DEFAULT '',
	current_summary TEXT NOT NULL DEFAULT '',
	sandbox_root TEXT NOT NULL DEFAULT '',
	screen_width INTEGER NOT NULL DEFAULT 0,
	screen_height INTEGER NOT NULL DEFAULT 0,
	displays_json TEXT NOT NULL DEFAULT '[]',
	preview_url TEXT NOT NULL DEFAULT '',
	token_hash TEXT NOT NULL UNIQUE,
	last_heartbeat_at INTEGER,
	last_active_at INTEGER,
	version TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS clipboard_items (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	text_content TEXT NOT NULL DEFAULT '',
	preview TEXT NOT NULL DEFAULT '',
	mime_type TEXT NOT NULL DEFAULT '',
	image_rel_path TEXT NOT NULL DEFAULT '',
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	source_device TEXT NOT NULL DEFAULT '',
	source_node_id TEXT NOT NULL DEFAULT '',
	source_name TEXT NOT NULL DEFAULT '',
	target_node_id TEXT NOT NULL DEFAULT '',
	auto_sync INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_clipboard_created_at ON clipboard_items (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_clipboard_sha256 ON clipboard_items (sha256);

CREATE TABLE IF NOT EXISTS pair_codes (
	code TEXT PRIMARY KEY,
	expires_at INTEGER NOT NULL,
	used_by_node_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	clean_title TEXT NOT NULL DEFAULT '',
	project_id TEXT NOT NULL DEFAULT '',
	project_name TEXT NOT NULL DEFAULT '',
	project_path TEXT NOT NULL DEFAULT '',
	linked_task_id TEXT NOT NULL DEFAULT '',
	source_todo_id TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	executor_type TEXT NOT NULL DEFAULT '',
	agent_tool TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	requires_confirm INTEGER NOT NULL DEFAULT 0,
	source_label TEXT NOT NULL DEFAULT '',
	due_at INTEGER,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS subtasks (
	id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
	node_id TEXT NOT NULL REFERENCES nodes(id),
	title TEXT NOT NULL,
	prompt TEXT NOT NULL,
	executor_type TEXT NOT NULL DEFAULT 'cli',
	agent_tool TEXT NOT NULL DEFAULT '',
	target_app TEXT NOT NULL DEFAULT '',
	use_worktree INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	latest_run_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS approvals (
	id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL DEFAULT '',
	subtask_id TEXT NOT NULL DEFAULT '',
	run_id TEXT NOT NULL DEFAULT '',
	node_id TEXT NOT NULL,
	tool_name TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	command_preview TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	comment TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	decided_at INTEGER
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY,
	subtask_id TEXT NOT NULL REFERENCES subtasks(id) ON DELETE CASCADE,
	node_id TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	status TEXT NOT NULL,
	exit_code INTEGER NOT NULL DEFAULT 0,
	log_text TEXT NOT NULL DEFAULT '',
	artifacts_json TEXT NOT NULL DEFAULT '[]',
	summary TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL,
	finished_at INTEGER
);

CREATE TABLE IF NOT EXISTS thread_messages (
	id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL DEFAULT '',
	subtask_id TEXT NOT NULL DEFAULT '',
	node_id TEXT NOT NULL,
	sender TEXT NOT NULL,
	msg_type TEXT NOT NULL DEFAULT 'text',
	content TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS attachments (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	rel_path TEXT NOT NULL,
	url TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS companion_sessions (
	id TEXT PRIMARY KEY,
	role TEXT NOT NULL,
	title TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	topic_tag TEXT NOT NULL DEFAULT '',
	pinned INTEGER NOT NULL DEFAULT 0,
	unread_count INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS companion_messages (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL REFERENCES companion_sessions(id) ON DELETE CASCADE,
	role TEXT NOT NULL,
	content TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'sent',
	suggestions_json TEXT NOT NULL DEFAULT '[]',
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS growth_goals (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '能力跃迁',
	progress INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'active',
	target_date INTEGER,
	notes TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS remote_usage_stats (
	day_key TEXT NOT NULL,
	action_key TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT 'button',
	label TEXT NOT NULL DEFAULT '',
	count INTEGER NOT NULL DEFAULT 0,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day_key, action_key, source)
);

CREATE TABLE IF NOT EXISTS project_todo_runners (
	project_key TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT '',
	project_name TEXT NOT NULL DEFAULT '',
	project_path TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'stopped',
	node_id TEXT NOT NULL DEFAULT '',
	agent_tool TEXT NOT NULL DEFAULT 'auto',
	executor_type TEXT NOT NULL DEFAULT 'auto',
	auto_advance INTEGER NOT NULL DEFAULT 1,
	keep_watching INTEGER NOT NULL DEFAULT 1,
	stop_on_error INTEGER NOT NULL DEFAULT 1,
	current_todo_id TEXT NOT NULL DEFAULT '',
	current_todo_title TEXT NOT NULL DEFAULT '',
	current_task_id TEXT NOT NULL DEFAULT '',
	completed_count INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	last_message TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS local_agent_status_overrides (
	node_id TEXT NOT NULL,
	conv_id TEXT NOT NULL,
	status TEXT NOT NULL,
	base_step_count INTEGER NOT NULL DEFAULT 0,
	base_updated_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (node_id, conv_id)
);

CREATE INDEX IF NOT EXISTS idx_subtasks_task_id ON subtasks(task_id);
CREATE INDEX IF NOT EXISTS idx_subtasks_node_id ON subtasks(node_id);
CREATE INDEX IF NOT EXISTS idx_runs_subtask_id ON runs(subtask_id);
CREATE INDEX IF NOT EXISTS idx_thread_node_task ON thread_messages(node_id, task_id, created_at);
CREATE INDEX IF NOT EXISTS idx_attachments_created_at ON attachments(created_at);
CREATE INDEX IF NOT EXISTS idx_companion_sessions_role_updated ON companion_sessions(role, pinned DESC, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_companion_messages_session_created ON companion_messages(session_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_growth_goals_status_updated ON growth_goals(status, updated_at DESC);
`
	_, err := s.db.Exec(schema + transferSchema)
	if err != nil {
		return err
	}
	if _, err = s.db.Exec(`ALTER TABLE nodes ADD COLUMN transfer_port INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
		return err
	}
	// Backfill columns on existing databases (ignore duplicate column errors)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN target_app TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN project_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN conversation_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN force_new_session INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN session_reuse_json TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN working_dir TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN use_worktree INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE subtasks ADD COLUMN attachments_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN omp_models_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN displays_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN wake_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN lan_addrs_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN udp_port INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN lan_token TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE tasks ADD COLUMN clean_title TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE tasks ADD COLUMN project_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE tasks ADD COLUMN project_name TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE tasks ADD COLUMN project_path TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE tasks ADD COLUMN linked_task_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE tasks ADD COLUMN source_todo_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN executor_type TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN screenshot_policy_json TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN result_text TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN step_logs_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN artifact_paths_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN error_message TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE attachments ADD COLUMN source_kind TEXT NOT NULL DEFAULT 'upload'`)
	_, _ = s.db.Exec(`ALTER TABLE attachments ADD COLUMN task_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE attachments ADD COLUMN subtask_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE attachments ADD COLUMN run_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE attachments ADD COLUMN node_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE attachments ADD COLUMN workspace_root TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE thread_messages ADD COLUMN attachment_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE thread_messages ADD COLUMN attachments_json TEXT NOT NULL DEFAULT '[]'`)
	if err := s.migrateBlockers(); err != nil {
		return err
	}
	if err := s.migrateClientBindings(); err != nil {
		return err
	}
	return nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func generateRandomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "inst_" + hex.EncodeToString(b), nil
}

func generateSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()+100000), nil
}

// --- Pair Codes & Nodes ---

func (s *Store) CreatePairCode(ttl time.Duration) (model.PairCode, error) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	code, err := generateSixDigitCode()
	if err != nil {
		return model.PairCode{}, err
	}
	now := model.NowUnix()
	exp := now + int64(ttl.Seconds())
	_, err = s.db.Exec(
		`INSERT INTO pair_codes (code, expires_at, used_by_node_id, created_at) VALUES (?, ?, '', ?)`,
		code, exp, now,
	)
	if err != nil {
		return model.PairCode{}, err
	}
	return model.PairCode{Code: code, ExpiresAt: exp, Used: false}, nil
}

func (s *Store) RedeemPairCode(req model.PairNodeRequest) (model.PairNodeResponse, error) {
	now := model.NowUnix()
	var expiresAt int64
	var usedBy string
	err := s.db.QueryRow(`SELECT expires_at, used_by_node_id FROM pair_codes WHERE code = ?`, req.Code).Scan(&expiresAt, &usedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return model.PairNodeResponse{}, ErrInvalidCode
	}
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	if usedBy != "" || now > expiresAt {
		return model.PairNodeResponse{}, ErrInvalidCode
	}

	rawToken, err := generateRandomToken()
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	nodeID := "node_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = req.Hostname
	}
	if name == "" {
		name = "Mac 节点"
	}
	groupName := strings.TrimSpace(req.GroupName)
	if groupName == "" {
		groupName = name
	}
	roleTag := strings.TrimSpace(req.RoleTag)
	if roleTag == "" {
		roleTag = "技术"
	}
	if req.OS == "" {
		req.OS = "macos"
	}
	if req.Arch == "" {
		req.Arch = "arm64"
	}
	capsJSON, _ := json.Marshal(nonNilSlice(req.Capabilities))
	execsJSON, _ := json.Marshal(nonNilSlice(req.Executors))

	tx, err := s.db.Begin()
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		INSERT INTO nodes (id, name, group_name, role_tag, os, arch, hostname, capabilities_json, executors_json, status, sandbox_root, token_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nodeID, name, groupName, roleTag, req.OS, req.Arch, req.Hostname,
		string(capsJSON), string(execsJSON), protocol.NodeStatusOffline, req.SandboxRoot, HashToken(rawToken), now,
	)
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	_, err = tx.Exec(`UPDATE pair_codes SET used_by_node_id = ? WHERE code = ?`, nodeID, req.Code)
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.PairNodeResponse{}, err
	}

	node, err := s.GetNode(nodeID)
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	return model.PairNodeResponse{
		NodeID: nodeID,
		Token:  rawToken,
		Node:   node,
	}, nil
}

// CreateNodeDirect is used for seeding demo/local nodes and tests.
func (s *Store) CreateNodeDirect(n model.Node, rawToken string) (model.Node, error) {
	if n.ID == "" {
		n.ID = "node_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}
	if n.CreatedAt == 0 {
		n.CreatedAt = model.NowUnix()
	}
	if n.Status == "" {
		n.Status = protocol.NodeStatusOffline
	}
	capsJSON, _ := json.Marshal(nonNilSlice(n.Capabilities))
	execsJSON, _ := json.Marshal(nonNilSlice(n.Executors))
	_, err := s.db.Exec(`
		INSERT INTO nodes (id, name, group_name, role_tag, os, arch, hostname, capabilities_json, executors_json, status, current_summary, sandbox_root, preview_url, token_hash, last_heartbeat_at, last_active_at, version, created_at, transfer_port)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Name, n.GroupName, n.RoleTag, n.OS, n.Arch, n.Hostname,
		string(capsJSON), string(execsJSON), n.Status, n.CurrentSummary, n.SandboxRoot, n.PreviewURL,
		HashToken(rawToken), n.LastHeartbeatAt, n.LastActiveAt, n.Version, n.CreatedAt, n.TransferPort,
	)
	if err != nil {
		return model.Node{}, err
	}
	return s.GetNode(n.ID)
}

func (s *Store) AuthenticateNode(rawToken string) (model.Node, error) {
	if rawToken == "" {
		return model.Node{}, ErrUnauthorized
	}
	row := s.db.QueryRow(nodeSelectCols+` WHERE token_hash = ?`, HashToken(rawToken))
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Node{}, ErrUnauthorized
	}
	return n, err
}

func (s *Store) GetNode(id string) (model.Node, error) {
	row := s.db.QueryRow(nodeSelectCols+` WHERE id = ?`, id)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Node{}, ErrNotFound
	}
	return n, err
}

func (s *Store) ListNodes() ([]model.Node, error) {
	rows, err := s.db.Query(nodeSelectCols + ` ORDER BY group_name ASC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Node, 0)
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) ListNodesByCapability(tag string) ([]model.Node, error) {
	all, err := s.ListNodes()
	if err != nil {
		return nil, err
	}
	tag = strings.ToLower(strings.TrimSpace(tag))
	out := make([]model.Node, 0)
	for _, n := range all {
		for _, c := range n.Capabilities {
			if strings.ToLower(c) == tag {
				out = append(out, n)
				break
			}
		}
	}
	return out, nil
}

func (s *Store) UpdateNodeRegistration(nodeID string, reg protocol.NodeRegisterPayload) (model.Node, error) {
	now := model.NowUnix()
	capsJSON, _ := json.Marshal(nonNilSlice(reg.Capabilities))
	ompModels, _ := json.Marshal(nonNilSlice(reg.OMPModels))
	execsJSON, _ := json.Marshal(nonNilSlice(reg.Executors))
	displaysJSON := "[]"
	if len(reg.Displays) > 0 {
		if b, err := json.Marshal(reg.Displays); err == nil {
			displaysJSON = string(b)
		}
	}
	wakeJSON, _ := json.Marshal(reg.WakeTargets)
	lanAddrsJSON := "[]"
	if len(reg.LANAddrs) > 0 {
		if b, err := json.Marshal(reg.LANAddrs); err == nil {
			lanAddrsJSON = string(b)
		}
	}
	_, err := s.db.Exec(`
		UPDATE nodes SET
			name = COALESCE(NULLIF(?, ''), name),
			group_name = COALESCE(NULLIF(?, ''), group_name),
			role_tag = COALESCE(NULLIF(?, ''), role_tag),
			os = COALESCE(NULLIF(?, ''), os),
			arch = COALESCE(NULLIF(?, ''), arch),
			hostname = COALESCE(NULLIF(?, ''), hostname),
			capabilities_json = ?,
			omp_models_json = ?,
			executors_json = ?,
			sandbox_root = COALESCE(NULLIF(?, ''), sandbox_root),
			screen_width = CASE WHEN ? > 0 THEN ? ELSE screen_width END,
			screen_height = CASE WHEN ? > 0 THEN ? ELSE screen_height END,
			displays_json = CASE WHEN ? != '[]' THEN ? ELSE displays_json END,
			wake_json = CASE WHEN ? > 0 THEN ? ELSE wake_json END, lan_addrs_json = ?,
			udp_port = ?, transfer_port = ?,
			lan_token = COALESCE(NULLIF(?, ''), lan_token),
			version = COALESCE(NULLIF(?, ''), version),
			status = ?,
			last_heartbeat_at = ?
		WHERE id = ?`,
		reg.Name, reg.GroupName, reg.RoleTag, reg.OS, reg.Arch, reg.Hostname,
		string(capsJSON), string(ompModels), string(execsJSON), reg.SandboxRoot,
		reg.ScreenWidth, reg.ScreenWidth, reg.ScreenHeight, reg.ScreenHeight,
		displaysJSON, displaysJSON,
		len(reg.WakeTargets), string(wakeJSON), lanAddrsJSON, reg.UDPPort, reg.TransferPort, reg.LANToken,
		reg.Version, protocol.NodeStatusIdle, now, nodeID,
	)
	if err != nil {
		return model.Node{}, err
	}
	return s.GetNode(nodeID)
}

func (s *Store) UpdateNodeHeartbeat(nodeID string, hb protocol.NodeHeartbeatPayload, previewURL string) (model.Node, error) {
	var ompModels any
	if hb.OMPModels != nil {
		encoded, _ := json.Marshal(nonNilSlice(*hb.OMPModels))
		ompModels = string(encoded)
	}
	now := model.NowUnix()
	status := hb.Status
	if status == "" {
		status = protocol.NodeStatusIdle
	}
	var activeUpdate any = nil
	if status == protocol.NodeStatusBusy {
		activeUpdate = now
	}
	_, err := s.db.Exec(`
		UPDATE nodes SET
			status = ?,
			cpu_percent = ?,
			mem_percent = ?,
			omp_models_json = COALESCE(?, omp_models_json),
			current_subtask_id = ?,
			current_summary = ?,
			preview_url = CASE WHEN ? != '' THEN ? ELSE preview_url END,
			last_heartbeat_at = ?,
			last_active_at = COALESCE(?, last_active_at)
		WHERE id = ?`,
		status, hb.CPUPercent, hb.MemPercent, ompModels, hb.CurrentSubTaskID, hb.CurrentSummary,
		previewURL, previewURL, now, activeUpdate, nodeID,
	)
	if err != nil {
		return model.Node{}, err
	}
	return s.GetNode(nodeID)
}

func (s *Store) SetNodePreviewURL(nodeID, previewURL string) (model.Node, error) {
	_, err := s.db.Exec(`UPDATE nodes SET preview_url = ? WHERE id = ?`, previewURL, nodeID)
	if err != nil {
		return model.Node{}, err
	}
	return s.GetNode(nodeID)
}

func (s *Store) SetNodeStatus(nodeID, status, currentSubTaskID, currentSummary string) (model.Node, error) {
	now := model.NowUnix()
	var activeUpdate any = nil
	if status == protocol.NodeStatusBusy {
		activeUpdate = now
	}
	_, err := s.db.Exec(`
		UPDATE nodes SET
			status = ?,
			current_subtask_id = ?,
			current_summary = ?,
			last_active_at = COALESCE(?, last_active_at)
		WHERE id = ?`,
		status, currentSubTaskID, currentSummary, activeUpdate, nodeID,
	)
	if err != nil {
		return model.Node{}, err
	}
	return s.GetNode(nodeID)
}

func (s *Store) MarkStaleNodesOffline(staleBeforeUnix int64) ([]model.Node, error) {
	rows, err := s.db.Query(nodeSelectCols+` WHERE status != ? AND (last_heartbeat_at IS NULL OR last_heartbeat_at < ?)`,
		protocol.NodeStatusOffline, staleBeforeUnix,
	)
	if err != nil {
		return nil, err
	}
	var stale []model.Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		stale = append(stale, n)
	}
	rows.Close()

	for i := range stale {
		_, err := s.db.Exec(`UPDATE nodes SET status = ? WHERE id = ?`, protocol.NodeStatusOffline, stale[i].ID)
		if err != nil {
			return nil, err
		}
		stale[i].Status = protocol.NodeStatusOffline
	}
	return stale, nil
}

// --- Tasks, SubTasks, Runs ---

func (s *Store) CreateTask(req model.CreateTaskRequest) (model.Task, error) {
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	// Allow zero-friction task creation: auto-derive title from description or attachments.
	if req.Title == "" {
		if req.Description != "" {
			req.Title = protocol.CleanTaskTitle(req.Description, req.Description, "", req.WorkingDir).CleanTitle
		} else if len(req.Attachments) > 0 {
			req.Title = fmt.Sprintf("图片分析（%d 张）", len(req.Attachments))
			req.Description = fmt.Sprintf("请查看并分析附带的 %d 张图片，给出排查结论或处理建议", len(req.Attachments))
		}
	}
	if req.Title == "" {
		return model.Task{}, errors.New("title or description is required")
	}
	if req.Kind == "" {
		if len(req.SubTasks) > 0 {
			if len(req.SubTasks) > 1 {
				req.Kind = protocol.TaskKindMultiSplit
			} else {
				req.Kind = protocol.TaskKindSingleAgent
			}
		} else if len(req.NodeIDs) > 1 || strings.TrimSpace(req.CapabilityTag) != "" {
			req.Kind = protocol.TaskKindMultiFanout
		} else if len(req.NodeIDs) == 1 || strings.TrimSpace(req.ExecutorType) != "" || strings.TrimSpace(req.AgentTool) != "" || len(req.Attachments) > 0 {
			req.Kind = protocol.TaskKindSingleAgent
		} else {
			req.Kind = protocol.TaskKindManual
		}
	}
	now := model.NowUnix()
	taskID := "task_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	sourceLabel := req.SourceLabel
	if sourceLabel == "" {
		sourceLabel = "灵镜 · 主控"
	}

	var initialStatus string
	if req.Kind == protocol.TaskKindManual {
		initialStatus = protocol.StatusTodo
		req.ExecutorType = ""
		req.RequiresConfirm = false
	} else {
		if req.ExecutorType == "" {
			req.ExecutorType = protocol.ExecutorCLI
		}
		if req.RequiresConfirm {
			initialStatus = protocol.StatusPendingConfirm
		} else {
			initialStatus = protocol.StatusQueued
		}
	}

	// Resolve subtasks for non-manual tasks
	var subInputs []model.CreateSubTaskInput
	if req.Kind != protocol.TaskKindManual {
		if len(req.SubTasks) > 0 {
			subInputs = req.SubTasks
		} else {
			nodeIDs := req.NodeIDs
			if len(nodeIDs) == 0 && req.CapabilityTag != "" {
				matched, err := s.ListNodesByCapability(req.CapabilityTag)
				if err != nil {
					return model.Task{}, err
				}
				for _, n := range matched {
					nodeIDs = append(nodeIDs, n.ID)
				}
			}
			for _, nid := range nodeIDs {
				subInputs = append(subInputs, model.CreateSubTaskInput{
					NodeID:          nid,
					Title:           req.Title,
					Prompt:          firstNonEmpty(req.Description, req.Title),
					ExecutorType:    req.ExecutorType,
					AgentTool:       req.AgentTool,
					TargetApp:       req.TargetApp,
					ProjectID:       req.ProjectID,
					ForceNewSession: req.ForceNewSession,
					SessionReuse:    req.SessionReuse,
					WorkingDir:      req.WorkingDir,
					UseWorktree:     req.UseWorktree,
				})
			}
		}
		if len(subInputs) == 0 {
			return model.Task{}, errors.New("agent task requires at least one target node")
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return model.Task{}, err
	}
	defer tx.Rollback()

	reqConfirmInt := 0
	initBlockedInt := 0
	initBlockedReason := ""
	var initBlockedSince any = nil
	initWaitingOn := ""
	if req.RequiresConfirm {
		reqConfirmInt = 1
	}
	if initialStatus == protocol.StatusPendingConfirm {
		initBlockedInt = 1
		initBlockedReason = "任务已规划完成，等待用户确认后派发执行"
		initBlockedSince = now
		initWaitingOn = protocol.WaitingOnUserConfirm
	}
	workingDir := strings.TrimSpace(firstNonEmpty(req.ProjectPath, req.WorkingDir))
	if workingDir == "" && len(subInputs) > 0 {
		workingDir = strings.TrimSpace(subInputs[0].WorkingDir)
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" && len(subInputs) > 0 {
		projectID = strings.TrimSpace(subInputs[0].ProjectID)
	}
	projectName := strings.TrimSpace(req.ProjectName)
	if projectName == "" && workingDir != "" {
		projectName = protocol.ProjectNameFromPath(workingDir)
	}
	sourceTodoID := strings.TrimSpace(req.SourceTodoID)
	cleanTitle := protocol.CleanTaskTitle(req.Title, req.Description, projectName, workingDir).CleanTitle
	_, err = tx.Exec(`
		INSERT INTO tasks (id, title, clean_title, project_id, project_name, project_path, linked_task_id, source_todo_id, description, kind, executor_type, agent_tool, status, requires_confirm, blocked, blocked_reason, blocked_since, waiting_on, source_label, due_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		taskID, req.Title, cleanTitle, projectID, projectName, workingDir, sourceTodoID, req.Description, req.Kind, req.ExecutorType, req.AgentTool,
		initialStatus, reqConfirmInt, initBlockedInt, initBlockedReason, initBlockedSince, initWaitingOn, sourceLabel, req.DueAt, now, now,
	)
	if err != nil {
		return model.Task{}, err
	}

	for _, si := range subInputs {
		subID := "sub_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		subTitle := firstNonEmpty(si.Title, req.Title)
		subPrompt := firstNonEmpty(si.Prompt, req.Description, req.Title)
		subExec := firstNonEmpty(si.ExecutorType, req.ExecutorType, protocol.ExecutorCLI)
		subTool := firstNonEmpty(si.AgentTool, req.AgentTool)
		subApp := firstNonEmpty(si.TargetApp, req.TargetApp)
		subProjID := firstNonEmpty(si.ProjectID, req.ProjectID)
		subWorkDir := firstNonEmpty(si.WorkingDir, req.WorkingDir)
		forceNewInt := 0
		if si.ForceNewSession || req.ForceNewSession {
			forceNewInt = 1
		}
		reuseDec := si.SessionReuse
		if reuseDec == nil && len(subInputs) == 1 {
			reuseDec = req.SessionReuse
		}
		subConvID := si.ConversationID
		switch {
		case forceNewInt != 0 || (reuseDec != nil && !reuseDec.Reused):
			subConvID = ""
		case reuseDec != nil:
			subConvID = firstNonEmpty(subConvID, reuseDec.SessionID)
		case subConvID == "":
			subConvID = req.ConversationID
		}
		reuseJSON := ""
		if reuseDec != nil {
			if raw, mErr := json.Marshal(reuseDec); mErr == nil {
				reuseJSON = string(raw)
			}
		}
		wtInt := 0
		if si.UseWorktree || req.UseWorktree {
			wtInt = 1
		}
		subAtts := si.Attachments
		if len(subAtts) == 0 && len(req.Attachments) > 0 {
			subAtts = req.Attachments
		}
		attsJSON := "[]"
		if len(subAtts) > 0 {
			if raw, mErr := json.Marshal(subAtts); mErr == nil {
				attsJSON = string(raw)
			}
		}

		_, err = tx.Exec(`
			INSERT INTO subtasks (id, task_id, node_id, title, prompt, executor_type, agent_tool, target_app, project_id, conversation_id, force_new_session, session_reuse_json, working_dir, use_worktree, attachments_json, status, blocked, blocked_reason, blocked_since, waiting_on, last_progress_at, summary, latest_run_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?, ?)`,
			subID, taskID, si.NodeID, subTitle, subPrompt, subExec, subTool, subApp, subProjID, subConvID, forceNewInt, reuseJSON, subWorkDir, wtInt, attsJSON, initialStatus, initBlockedInt, initBlockedReason, initBlockedSince, initWaitingOn, now, now, now,
		)
		if err != nil {
			return model.Task{}, err
		}

		// Record initial controller instruction in the dedicated sub-thread
		msgID := "msg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		_, err = tx.Exec(`
			INSERT INTO thread_messages (id, task_id, subtask_id, node_id, sender, msg_type, content, created_at)
			VALUES (?, ?, ?, ?, 'controller', 'text', ?, ?)`,
			msgID, taskID, subID, si.NodeID, subPrompt, now,
		)
		if err != nil {
			return model.Task{}, err
		}
		for _, att := range subAtts {
			if att.URL == "" {
				continue
			}
			attCopy := att
			enrichAttachmentModel(&attCopy)
			singleAttJSON, _ := json.Marshal([]model.Attachment{attCopy})
			aMsgID := "msg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
			_, err = tx.Exec(`
				INSERT INTO thread_messages (id, task_id, subtask_id, node_id, sender, msg_type, content, attachment_id, attachments_json, created_at)
				VALUES (?, ?, ?, ?, 'controller', 'artifact', ?, ?, ?, ?)`,
				aMsgID, taskID, subID, si.NodeID, fmt.Sprintf("%s|%s", attCopy.Name, attCopy.URL), attCopy.ID, string(singleAttJSON), now,
			)
			if err != nil {
				return model.Task{}, err
			}
			if attCopy.ID != "" {
				_, _ = tx.Exec(
					`UPDATE attachments
					 SET task_id = CASE WHEN task_id = '' THEN ? ELSE task_id END,
					     subtask_id = CASE WHEN subtask_id = '' THEN ? ELSE subtask_id END,
					     node_id = CASE WHEN node_id = '' THEN ? ELSE node_id END
					 WHERE id = ?`,
					taskID, subID, si.NodeID, attCopy.ID,
				)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return model.Task{}, err
	}
	return s.GetTask(taskID)
}

func hydrateTaskDisplayFields(t *model.Task) {
	if t == nil {
		return
	}
	projID := strings.TrimSpace(t.ProjectID)
	if projID == "" {
		for _, st := range t.SubTasks {
			if pid := strings.TrimSpace(st.ProjectID); pid != "" {
				projID = pid
				break
			}
		}
	}
	projPath := strings.TrimSpace(t.ProjectPath)
	if projPath == "" {
		for _, st := range t.SubTasks {
			if wd := strings.TrimSpace(st.WorkingDir); wd != "" {
				projPath = wd
				break
			}
		}
	}
	projName := strings.TrimSpace(t.ProjectName)
	if projName == "" && projPath != "" {
		projName = protocol.ProjectNameFromPath(projPath)
	}
	cleaned := protocol.CleanTaskTitle(t.Title, t.Description, projName, projPath)
	if strings.TrimSpace(t.CleanTitle) == "" {
		t.CleanTitle = cleaned.CleanTitle
	}
	if t.Kind != protocol.TaskKindManual {
		if projName == "" && cleaned.ExtractedProject != "" {
			projName = cleaned.ExtractedProject
		}
		if projPath == "" && cleaned.ExtractedPath != "" {
			projPath = cleaned.ExtractedPath
		}
	}
	t.ProjectID = projID
	t.ProjectName = projName
	t.ProjectPath = projPath
	t.DisplayState = protocol.DisplayStateForStatus(t.Status)

	titleForSummary := firstNonEmpty(t.CleanTitle, t.Title)
	var firstSubSummary string
	for i := range t.SubTasks {
		st := &t.SubTasks[i]
		st.DisplayState = protocol.DisplayStateForStatus(st.Status)
		stSum := protocol.CleanTaskSummary(st.Summary, titleForSummary, projName, firstNonEmpty(st.WorkingDir, projPath), 120)
		st.DisplaySummary = stSum
		if firstSubSummary == "" && stSum != "" {
			firstSubSummary = stSum
		}
		if t.SessionReuse == nil && st.SessionReuse != nil {
			cp := *st.SessionReuse
			t.SessionReuse = &cp
		}
	}
	if t.Kind == protocol.TaskKindManual {
		t.DisplaySummary = protocol.CleanTaskSummary(t.Description, titleForSummary, projName, projPath, 100)
	} else {
		t.DisplaySummary = firstSubSummary
	}
}

func (s *Store) GetTask(id string) (model.Task, error) {
	row := s.db.QueryRow(`
		SELECT id, title, clean_title, COALESCE(project_id, ''), COALESCE(project_name, ''), COALESCE(project_path, ''),
		       COALESCE(linked_task_id, ''), COALESCE(source_todo_id, ''),
		       description, kind, executor_type, agent_tool, status, requires_confirm,
		       COALESCE(blocked, 0), COALESCE(blocked_reason, ''), blocked_since, COALESCE(waiting_on, ''),
		       source_label, due_at, created_at, updated_at
		FROM tasks WHERE id = ?`, id)
	var t model.Task
	var reqConfirm, blockedInt int
	err := row.Scan(&t.ID, &t.Title, &t.CleanTitle, &t.ProjectID, &t.ProjectName, &t.ProjectPath,
		&t.LinkedTaskID, &t.SourceTodoID,
		&t.Description, &t.Kind, &t.ExecutorType, &t.AgentTool, &t.Status, &reqConfirm,
		&blockedInt, &t.BlockedReason, &t.BlockedSince, &t.WaitingOn,
		&t.SourceLabel, &t.DueAt, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Task{}, ErrNotFound
	}
	if err != nil {
		return model.Task{}, err
	}
	t.RequiresConfirm = reqConfirm == 1
	t.Blocked = blockedInt == 1

	subs, err := s.ListSubTasksByTask(t.ID)
	if err != nil {
		return model.Task{}, err
	}
	t.SubTasks = subs
	t.TotalCount = len(subs)
	for _, st := range subs {
		if st.Status == protocol.StatusDone {
			t.CompletedCount++
		}
	}
	hydrateTaskDisplayFields(&t)
	return t, nil
}

func (s *Store) ListTasks(kindFilter, statusFilter string) ([]model.Task, error) {
	query := `SELECT id, title, clean_title, COALESCE(project_id, ''), COALESCE(project_name, ''), COALESCE(project_path, ''),
	                 COALESCE(linked_task_id, ''), COALESCE(source_todo_id, ''),
	                 description, kind, executor_type, agent_tool, status, requires_confirm,
	                 COALESCE(blocked, 0), COALESCE(blocked_reason, ''), blocked_since, COALESCE(waiting_on, ''),
	                 source_label, due_at, created_at, updated_at FROM tasks WHERE 1=1`
	var args []any
	if kindFilter != "" && kindFilter != "all" {
		if kindFilter == "agent" {
			query += ` AND kind != 'manual'`
		} else {
			query += ` AND kind = ?`
			args = append(args, kindFilter)
		}
	}
	if statusFilter != "" && statusFilter != "all" {
		query += ` AND status = ?`
		args = append(args, statusFilter)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	var tasks []model.Task
	for rows.Next() {
		var t model.Task
		var reqConfirm, blockedInt int
		if err := rows.Scan(&t.ID, &t.Title, &t.CleanTitle, &t.ProjectID, &t.ProjectName, &t.ProjectPath,
			&t.LinkedTaskID, &t.SourceTodoID,
			&t.Description, &t.Kind, &t.ExecutorType, &t.AgentTool, &t.Status, &reqConfirm,
			&blockedInt, &t.BlockedReason, &t.BlockedSince, &t.WaitingOn,
			&t.SourceLabel, &t.DueAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		t.RequiresConfirm = reqConfirm == 1
		t.Blocked = blockedInt == 1
		tasks = append(tasks, t)
	}
	rows.Close()

	for i := range tasks {
		subs, err := s.ListSubTasksByTask(tasks[i].ID)
		if err != nil {
			return nil, err
		}
		tasks[i].SubTasks = subs
		tasks[i].TotalCount = len(subs)
		for _, st := range subs {
			if st.Status == protocol.StatusDone {
				tasks[i].CompletedCount++
			}
		}
		hydrateTaskDisplayFields(&tasks[i])
	}
	if tasks == nil {
		tasks = make([]model.Task, 0)
	}
	return tasks, nil
}

func (s *Store) UpdateManualTask(taskID string, req model.UpdateManualTaskRequest) (model.Task, error) {
	t, err := s.GetTask(taskID)
	if err != nil {
		return model.Task{}, err
	}
	now := model.NowUnix()
	title := firstNonEmpty(req.Title, t.Title)
	desc := t.Description
	if req.Description != nil {
		desc = *req.Description
	}
	status := firstNonEmpty(req.Status, t.Status)
	dueAt := t.DueAt
	if req.DueAt != nil {
		dueAt = req.DueAt
	}
	projID := t.ProjectID
	projName := t.ProjectName
	projPath := t.ProjectPath
	if req.ClearProject {
		projID = ""
		projName = ""
		projPath = ""
	} else {
		if req.ProjectID != nil {
			projID = strings.TrimSpace(*req.ProjectID)
		}
		if req.ProjectPath != nil {
			projPath = strings.TrimSpace(*req.ProjectPath)
		}
		if req.ProjectName != nil {
			projName = strings.TrimSpace(*req.ProjectName)
		}
		if projName == "" && projPath != "" {
			projName = protocol.ProjectNameFromPath(projPath)
		}
	}
	cleanTitle := protocol.CleanTaskTitle(title, desc, projName, projPath).CleanTitle
	_, err = s.db.Exec(`UPDATE tasks SET title = ?, clean_title = ?, project_id = ?, project_name = ?, project_path = ?, description = ?, status = ?, due_at = ?, updated_at = ? WHERE id = ?`,
		title, cleanTitle, projID, projName, projPath, desc, status, dueAt, now, taskID,
	)
	if err != nil {
		return model.Task{}, err
	}
	return s.GetTask(taskID)
}

func (s *Store) SetTodoLinkedTask(todoID, linkedTaskID string) error {
	now := model.NowUnix()
	_, err := s.db.Exec(`UPDATE tasks SET linked_task_id = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(linkedTaskID), now, todoID)
	return err
}

func (s *Store) ConfirmTaskDispatch(taskID string) (model.Task, error) {
	now := model.NowUnix()
	tx, err := s.db.Begin()
	if err != nil {
		return model.Task{}, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`UPDATE tasks SET status = ?, requires_confirm = 0, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ? WHERE id = ?`,
		protocol.StatusQueued, now, taskID)
	if err != nil {
		return model.Task{}, err
	}
	_, err = tx.Exec(`UPDATE subtasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ? WHERE task_id = ? AND status = ?`,
		protocol.StatusQueued, now, taskID, protocol.StatusPendingConfirm)
	if err != nil {
		return model.Task{}, err
	}
	_, _ = tx.Exec(`DELETE FROM blocker_notifications WHERE blocker_id = ? OR blocker_id IN (SELECT id FROM subtasks WHERE task_id = ?)`, taskID, taskID)
	if err := tx.Commit(); err != nil {
		return model.Task{}, err
	}
	return s.GetTask(taskID)
}

func (s *Store) CancelTask(taskID string) (model.Task, error) {
	now := model.NowUnix()
	tx, err := s.db.Begin()
	if err != nil {
		return model.Task{}, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`UPDATE tasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ? WHERE id = ?`, protocol.StatusCancelled, now, taskID)
	if err != nil {
		return model.Task{}, err
	}
	_, err = tx.Exec(`UPDATE subtasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ? WHERE task_id = ? AND status NOT IN ('done', 'cancelled')`,
		protocol.StatusCancelled, now, taskID)
	if err != nil {
		return model.Task{}, err
	}
	_, _ = tx.Exec(`DELETE FROM blocker_notifications WHERE blocker_id = ? OR blocker_id IN (SELECT id FROM subtasks WHERE task_id = ?)`, taskID, taskID)
	if err := tx.Commit(); err != nil {
		return model.Task{}, err
	}
	return s.GetTask(taskID)
}

func (s *Store) DeleteTask(taskID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, _ = tx.Exec(`DELETE FROM blocker_notifications WHERE blocker_id = ? OR blocker_id IN (SELECT id FROM subtasks WHERE task_id = ?)`, taskID, taskID)
	_, _ = tx.Exec(`DELETE FROM runs WHERE subtask_id IN (SELECT id FROM subtasks WHERE task_id = ?)`, taskID)
	_, _ = tx.Exec(`DELETE FROM approvals WHERE task_id = ?`, taskID)
	_, _ = tx.Exec(`DELETE FROM thread_messages WHERE task_id = ?`, taskID)
	_, _ = tx.Exec(`DELETE FROM subtasks WHERE task_id = ?`, taskID)
	res, err := tx.Exec(`DELETE FROM tasks WHERE id = ?`, taskID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) CleanupStaleTasks() (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	_, _ = tx.Exec(`DELETE FROM blocker_notifications WHERE blocker_id IN (SELECT id FROM tasks WHERE status IN ('pending_confirm', 'cancelled')) OR blocker_id IN (SELECT id FROM subtasks WHERE task_id IN (SELECT id FROM tasks WHERE status IN ('pending_confirm', 'cancelled')))`)
	_, _ = tx.Exec(`DELETE FROM runs WHERE subtask_id IN (SELECT id FROM subtasks WHERE task_id IN (SELECT id FROM tasks WHERE status IN ('pending_confirm', 'cancelled')))`)
	_, _ = tx.Exec(`DELETE FROM approvals WHERE task_id IN (SELECT id FROM tasks WHERE status IN ('pending_confirm', 'cancelled'))`)
	_, _ = tx.Exec(`DELETE FROM thread_messages WHERE task_id IN (SELECT id FROM tasks WHERE status IN ('pending_confirm', 'cancelled'))`)
	_, _ = tx.Exec(`DELETE FROM subtasks WHERE task_id IN (SELECT id FROM tasks WHERE status IN ('pending_confirm', 'cancelled'))`)
	res, err := tx.Exec(`DELETE FROM tasks WHERE status IN ('pending_confirm', 'cancelled')`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) ListSubTasksByTask(taskID string) ([]model.SubTask, error) {
	rows, err := s.db.Query(`
		SELECT st.id, st.task_id, st.node_id, COALESCE(n.name, st.node_id), COALESCE(n.role_tag, ''),
		       st.title, st.prompt, st.executor_type, st.agent_tool, st.target_app, st.project_id, COALESCE(st.conversation_id, ''), COALESCE(st.force_new_session, 0), COALESCE(st.session_reuse_json, ''), st.working_dir, st.use_worktree, COALESCE(st.attachments_json, '[]'),
		       st.status, COALESCE(st.blocked, 0), COALESCE(st.blocked_reason, ''), st.blocked_since, COALESCE(st.waiting_on, ''),
		       st.summary, st.latest_run_id,
		       (SELECT COUNT(1) FROM runs r WHERE r.subtask_id = st.id),
		       (SELECT COUNT(1) FROM thread_messages tm WHERE tm.subtask_id = st.id),
		       st.created_at, st.updated_at
		FROM subtasks st
		LEFT JOIN nodes n ON n.id = st.node_id
		WHERE st.task_id = ?
		ORDER BY st.created_at ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.SubTask, 0)
	for rows.Next() {
		var st model.SubTask
		var wt, blockedInt, forceNewInt int
		var attsJSON, reuseJSON string
		if err := rows.Scan(
			&st.ID, &st.TaskID, &st.NodeID, &st.NodeName, &st.NodeRoleTag,
			&st.Title, &st.Prompt, &st.ExecutorType, &st.AgentTool, &st.TargetApp, &st.ProjectID, &st.ConversationID, &forceNewInt, &reuseJSON, &st.WorkingDir, &wt, &attsJSON,
			&st.Status, &blockedInt, &st.BlockedReason, &st.BlockedSince, &st.WaitingOn,
			&st.Summary, &st.LatestRunID,
			&st.AttemptCount, &st.MessageCount, &st.CreatedAt, &st.UpdatedAt,
		); err != nil {
			return nil, err
		}
		st.ForceNewSession = forceNewInt == 1
		if strings.TrimSpace(reuseJSON) != "" {
			var dec protocol.SessionReuseDecision
			if json.Unmarshal([]byte(reuseJSON), &dec) == nil {
				st.SessionReuse = &dec
			}
		}
		st.UseWorktree = wt == 1
		st.Blocked = blockedInt == 1
		if attsJSON != "" && attsJSON != "[]" {
			_ = json.Unmarshal([]byte(attsJSON), &st.Attachments)
			for i := range st.Attachments {
				enrichAttachmentModel(&st.Attachments[i])
			}
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) GetSubTask(subTaskID string) (model.SubTask, error) {
	row := s.db.QueryRow(`
		SELECT st.id, st.task_id, st.node_id, COALESCE(n.name, st.node_id), COALESCE(n.role_tag, ''),
		       st.title, st.prompt, st.executor_type, st.agent_tool, st.target_app, st.project_id, COALESCE(st.conversation_id, ''), COALESCE(st.force_new_session, 0), COALESCE(st.session_reuse_json, ''), st.working_dir, st.use_worktree, COALESCE(st.attachments_json, '[]'),
		       st.status, COALESCE(st.blocked, 0), COALESCE(st.blocked_reason, ''), st.blocked_since, COALESCE(st.waiting_on, ''),
		       st.summary, st.latest_run_id,
		       (SELECT COUNT(1) FROM runs r WHERE r.subtask_id = st.id),
		       (SELECT COUNT(1) FROM thread_messages tm WHERE tm.subtask_id = st.id),
		       st.created_at, st.updated_at
		FROM subtasks st
		LEFT JOIN nodes n ON n.id = st.node_id
		WHERE st.id = ?`, subTaskID)
	var st model.SubTask
	var wt, blockedInt, forceNewInt int
	var attsJSON, reuseJSON string
	err := row.Scan(
		&st.ID, &st.TaskID, &st.NodeID, &st.NodeName, &st.NodeRoleTag,
		&st.Title, &st.Prompt, &st.ExecutorType, &st.AgentTool, &st.TargetApp, &st.ProjectID, &st.ConversationID, &forceNewInt, &reuseJSON, &st.WorkingDir, &wt, &attsJSON,
		&st.Status, &blockedInt, &st.BlockedReason, &st.BlockedSince, &st.WaitingOn,
		&st.Summary, &st.LatestRunID,
		&st.AttemptCount, &st.MessageCount, &st.CreatedAt, &st.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.SubTask{}, ErrNotFound
	}
	st.ForceNewSession = forceNewInt == 1
	if strings.TrimSpace(reuseJSON) != "" {
		var dec protocol.SessionReuseDecision
		if json.Unmarshal([]byte(reuseJSON), &dec) == nil {
			st.SessionReuse = &dec
		}
	}
	st.UseWorktree = wt == 1
	st.Blocked = blockedInt == 1
	if attsJSON != "" && attsJSON != "[]" {
		_ = json.Unmarshal([]byte(attsJSON), &st.Attachments)
		for i := range st.Attachments {
			enrichAttachmentModel(&st.Attachments[i])
		}
	}
	return st, err
}

// CreateRun creates a new Run record for a subtask (preserving previous attempts) and marks subtask dispatched.
func (s *Store) CreateRun(subTaskID string) (model.Run, model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	rule := s.GetScreenshotPolicy().ResolveRule(st.ExecutorType)
	return s.CreateRunWithPolicy(subTaskID, st.ExecutorType, &rule)
}

// CreateRunWithPolicy creates a new Run record and snapshots the effective executor_type and screenshot policy rule.
func (s *Store) CreateRunWithPolicy(subTaskID, executorType string, rule *protocol.ScreenshotPolicyRule) (model.Run, model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	if strings.TrimSpace(executorType) == "" {
		executorType = st.ExecutorType
	}
	var maxAttempt int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(attempt), 0) FROM runs WHERE subtask_id = ?`, subTaskID).Scan(&maxAttempt)

	now := model.NowUnix()
	runID := "run_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	attempt := maxAttempt + 1

	var ruleCopy *protocol.ScreenshotPolicyRule
	policyJSON := ""
	if rule != nil {
		norm := protocol.NormalizeScreenshotRule(executorType, *rule)
		ruleCopy = &norm
		if b, mErr := json.Marshal(norm); mErr == nil {
			policyJSON = string(b)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		INSERT INTO runs (id, subtask_id, node_id, attempt, executor_type, screenshot_policy_json, status, exit_code, log_text, artifacts_json, summary, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, '', '[]', '', ?)`,
		runID, subTaskID, st.NodeID, attempt, executorType, policyJSON, protocol.StatusDispatched, now,
	)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	_, err = tx.Exec(`UPDATE subtasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', last_progress_at = ?, summary = '', latest_run_id = ?, updated_at = ? WHERE id = ?`,
		protocol.StatusDispatched, now, runID, now, subTaskID)
	if err != nil {
		return model.Run{}, model.SubTask{}, err
	}
	_, _ = tx.Exec(`DELETE FROM blocker_notifications WHERE blocker_id = ?`, subTaskID)
	if err := tx.Commit(); err != nil {
		return model.Run{}, model.SubTask{}, err
	}

	_ = s.recomputeTaskStatus(st.TaskID)
	updatedSub, _ := s.GetSubTask(subTaskID)
	return model.Run{
		ID:               runID,
		SubTaskID:        subTaskID,
		NodeID:           st.NodeID,
		Attempt:          attempt,
		ExecutorType:     executorType,
		Status:           protocol.StatusDispatched,
		Artifacts:        []model.Artifact{},
		ScreenshotPolicy: ruleCopy,
		StartedAt:        now,
	}, updatedSub, nil
}

func (s *Store) MarkRunStarted(runID, subTaskID string) (model.SubTask, error) {
	now := model.NowUnix()
	_, err := s.db.Exec(`UPDATE runs SET status = ? WHERE id = ?`, protocol.StatusRunning, runID)
	if err != nil {
		return model.SubTask{}, err
	}
	_, err = s.db.Exec(`UPDATE subtasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', last_progress_at = ?, updated_at = ? WHERE id = ?`, protocol.StatusRunning, now, now, subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.ClearBlockerNotificationState(subTaskID)
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.recomputeTaskStatus(st.TaskID)
	return st, nil
}

// ReconcileOrphanedRuns marks any running/dispatched subtasks on a node as failed when the node
// reconnects and reports that those runIDs are no longer active locally (e.g. after daemon restart/crash).
func (s *Store) ReconcileOrphanedRuns(nodeID string, activeRunIDs []string, startedBeforeUnix int64) ([]model.SubTask, error) {
	activeSet := make(map[string]bool, len(activeRunIDs))
	for _, id := range activeRunIDs {
		if strings.TrimSpace(id) != "" {
			activeSet[strings.TrimSpace(id)] = true
		}
	}

	rows, err := s.db.Query(`
		SELECT st.id, st.task_id, st.latest_run_id, COALESCE(r.started_at, st.updated_at)
		FROM subtasks st
		LEFT JOIN runs r ON r.id = st.latest_run_id
		WHERE st.node_id = ? AND st.status IN ('running', 'dispatched')`, nodeID)
	if err != nil {
		return nil, err
	}
	type orphan struct {
		subID   string
		taskID  string
		runID   string
		started int64
	}
	var orphans []orphan
	for rows.Next() {
		var o orphan
		if err := rows.Scan(&o.subID, &o.taskID, &o.runID, &o.started); err == nil {
			if o.started <= startedBeforeUnix && !activeSet[o.runID] {
				orphans = append(orphans, o)
			}
		}
	}
	rows.Close()

	if len(orphans) == 0 {
		return nil, nil
	}

	now := model.NowUnix()
	reason := "节点已重启或连接中断，上次执行已中止（可点击重派）"
	updated := make([]model.SubTask, 0, len(orphans))
	for _, o := range orphans {
		if o.runID != "" {
			_, _ = s.db.Exec(`UPDATE runs SET status = ?, exit_code = 1, summary = ?, finished_at = ? WHERE id = ?`,
				protocol.StatusFailed, reason, now, o.runID)
		}
		_, _ = s.db.Exec(`UPDATE subtasks SET status = ?, blocked = 1, blocked_reason = ?, blocked_since = COALESCE(blocked_since, ?), waiting_on = ?, blocker_resolved_at = NULL, summary = ?, updated_at = ? WHERE id = ?`,
			protocol.StatusFailed, reason, now, protocol.WaitingOnHeartbeatTimeout, reason, now, o.subID)
		_ = s.recomputeTaskStatus(o.taskID)
		if st, gErr := s.GetSubTask(o.subID); gErr == nil {
			updated = append(updated, st)
		}
	}
	return updated, nil
}

// CountActiveRunsByNode returns how many subtasks are still running/dispatched on nodeID,
// along with one active subtask's ID and title (if any) for accurate node busy status.
func (s *Store) CountActiveRunsByNode(nodeID string) (int, string, string) {
	var cnt int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM subtasks WHERE node_id = ? AND status IN ('running', 'dispatched')`, nodeID).Scan(&cnt)
	if cnt <= 0 {
		return 0, "", ""
	}
	var subID, title string
	_ = s.db.QueryRow(`
		SELECT id, title FROM subtasks
		WHERE node_id = ? AND status IN ('running', 'dispatched')
		ORDER BY updated_at DESC LIMIT 1`, nodeID).Scan(&subID, &title)
	return cnt, subID, title
}

// RequeueStaleDispatchedSubTasks resets subtasks that stayed in 'dispatched' (never got run.started)
// for longer than olderThanUnix back to 'queued' so they can be cleanly re-dispatched when node is online.
func (s *Store) RequeueStaleDispatchedSubTasks(olderThanUnix int64) ([]model.SubTask, error) {
	rows, err := s.db.Query(`
		SELECT id, task_id, latest_run_id FROM subtasks
		WHERE status = 'dispatched' AND updated_at <= ?`, olderThanUnix)
	if err != nil {
		return nil, err
	}
	type stale struct {
		subID  string
		taskID string
		runID  string
	}
	var list []stale
	for rows.Next() {
		var st stale
		if err := rows.Scan(&st.subID, &st.taskID, &st.runID); err == nil {
			list = append(list, st)
		}
	}
	rows.Close()
	if len(list) == 0 {
		return nil, nil
	}
	now := model.NowUnix()
	updated := make([]model.SubTask, 0, len(list))
	for _, item := range list {
		if item.runID != "" {
			_, _ = s.db.Exec(`UPDATE runs SET status = ?, exit_code = 1, summary = ?, finished_at = ? WHERE id = ? AND status = 'dispatched'`,
				protocol.StatusFailed, "节点未确认启动，已自动重新排队", now, item.runID)
		}
		_, _ = s.db.Exec(`UPDATE subtasks SET status = ?, updated_at = ? WHERE id = ?`,
			protocol.StatusQueued, now, item.subID)
		_ = s.recomputeTaskStatus(item.taskID)
		if st, gErr := s.GetSubTask(item.subID); gErr == nil {
			updated = append(updated, st)
		}
	}
	return updated, nil
}

func (s *Store) AppendRunLog(runID, chunk string) error {
	_, err := s.db.Exec(`UPDATE runs SET log_text = log_text || ? WHERE id = ?`, chunk, runID)
	return err
}

func (s *Store) AddRunArtifact(runID string, art model.Artifact) error {
	var raw string
	err := s.db.QueryRow(`SELECT artifacts_json FROM runs WHERE id = ?`, runID).Scan(&raw)
	if err != nil {
		return err
	}
	var list []model.Artifact
	_ = json.Unmarshal([]byte(raw), &list)
	list = append(list, art)
	updated, _ := json.Marshal(list)
	_, err = s.db.Exec(`UPDATE runs SET artifacts_json = ? WHERE id = ?`, string(updated), runID)
	return err
}

func (s *Store) CompleteRun(runID, subTaskID string, status string, exitCode int, summary string) (model.SubTask, error) {
	return s.CompleteRunWithResult(runID, subTaskID, protocol.RunCompletedPayload{
		Status:   status,
		ExitCode: exitCode,
		Summary:  summary,
	})
}

func (s *Store) CompleteRunWithResult(runID, subTaskID string, cp protocol.RunCompletedPayload) (model.SubTask, error) {
	status := cp.Status
	if status == "" {
		status = protocol.StatusPendingReview
	}
	exitCode := cp.ExitCode
	summary := cp.Summary
	resultText := strings.TrimSpace(cp.ResultText)
	if resultText == "" {
		resultText = strings.TrimSpace(summary)
	}
	stepLogsJSON := "[]"
	if len(cp.StepLogs) > 0 {
		if raw, mErr := json.Marshal(cp.StepLogs); mErr == nil {
			stepLogsJSON = string(raw)
		}
	}
	artPathsJSON := "[]"
	if len(cp.ArtifactPaths) > 0 {
		if raw, mErr := json.Marshal(cp.ArtifactPaths); mErr == nil {
			artPathsJSON = string(raw)
		}
	}
	errMsg := strings.TrimSpace(cp.ErrorMessage)
	now := model.NowUnix()
	_, err := s.db.Exec(`
		UPDATE runs
		SET status = ?, exit_code = ?, summary = ?, result_text = ?, step_logs_json = ?, artifact_paths_json = ?, error_message = ?, finished_at = ?
		WHERE id = ?`,
		status, exitCode, summary, resultText, stepLogsJSON, artPathsJSON, errMsg, now, runID)
	if err != nil {
		return model.SubTask{}, err
	}
	switch status {
	case protocol.StatusDone, protocol.StatusPendingReview, protocol.StatusCancelled:
		_, err = s.db.Exec(`UPDATE subtasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', summary = ?, updated_at = ? WHERE id = ?`,
			status, summary, now, subTaskID)
		_ = s.ClearBlockerNotificationState(subTaskID)
	case protocol.StatusBlocked:
		reason := firstNonEmpty(strings.TrimSpace(cp.BlockedReason), errMsg, strings.TrimSpace(summary), "任务执行受阻，等待处理")
		_, err = s.db.Exec(`UPDATE subtasks SET status = ?, blocked = 1, blocked_reason = ?, blocked_since = COALESCE(blocked_since, ?), waiting_on = CASE WHEN waiting_on != '' THEN waiting_on ELSE ? END, blocker_resolved_at = NULL, summary = ?, updated_at = ? WHERE id = ?`,
			status, reason, now, protocol.WaitingOnExternalDependency, summary, now, subTaskID)
	default:
		_, err = s.db.Exec(`UPDATE subtasks SET status = ?, summary = ?, updated_at = ? WHERE id = ?`,
			status, summary, now, subTaskID)
	}
	if err != nil {
		return model.SubTask{}, err
	}
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.recomputeTaskStatus(st.TaskID)
	return st, nil
}

func (s *Store) ReviewSubTask(subTaskID, action, comment string) (model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	now := model.NowUnix()
	var nextStatus string
	switch action {
	case "approve":
		nextStatus = protocol.StatusDone
	case "reject":
		nextStatus = protocol.StatusQueued
	default:
		return model.SubTask{}, errors.New("action must be approve or reject")
	}

	_, err = s.db.Exec(`UPDATE subtasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ? WHERE id = ?`, nextStatus, now, subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.ClearBlockerNotificationState(subTaskID)
	if st.LatestRunID != "" && action == "approve" {
		_, _ = s.db.Exec(`UPDATE runs SET status = ? WHERE id = ?`, protocol.StatusDone, st.LatestRunID)
	}
	msgText := "验收通过"
	if action == "reject" {
		msgText = "验收打回，准备重派"
	}
	if strings.TrimSpace(comment) != "" {
		msgText += "：" + strings.TrimSpace(comment)
	}
	_, _ = s.AddThreadMessage(model.ThreadMessage{
		TaskID:    st.TaskID,
		SubTaskID: st.ID,
		NodeID:    st.NodeID,
		Sender:    "controller",
		MsgType:   "action",
		Content:   msgText,
	})

	_ = s.recomputeTaskStatus(st.TaskID)
	return s.GetSubTask(subTaskID)
}

func (s *Store) GetRun(runID string) (model.Run, error) {
	var r model.Run
	var artsRaw, policyRaw, stepLogsRaw, artPathsRaw string
	err := s.db.QueryRow(`
		SELECT id, subtask_id, node_id, attempt, COALESCE(executor_type, ''), COALESCE(screenshot_policy_json, ''), status, exit_code, log_text, artifacts_json, summary, COALESCE(result_text, ''), COALESCE(step_logs_json, '[]'), COALESCE(artifact_paths_json, '[]'), COALESCE(error_message, ''), started_at, finished_at
		FROM runs WHERE id = ?`, runID).Scan(
		&r.ID, &r.SubTaskID, &r.NodeID, &r.Attempt, &r.ExecutorType, &policyRaw, &r.Status, &r.ExitCode, &r.LogText, &artsRaw, &r.Summary, &r.ResultText, &stepLogsRaw, &artPathsRaw, &r.ErrorMessage, &r.StartedAt, &r.FinishedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Run{}, ErrNotFound
	}
	if err != nil {
		return model.Run{}, err
	}
	_ = json.Unmarshal([]byte(artsRaw), &r.Artifacts)
	if r.Artifacts == nil {
		r.Artifacts = []model.Artifact{}
	}
	_ = json.Unmarshal([]byte(stepLogsRaw), &r.StepLogs)
	_ = json.Unmarshal([]byte(artPathsRaw), &r.ArtifactPaths)
	if strings.TrimSpace(policyRaw) != "" {
		var rule protocol.ScreenshotPolicyRule
		if json.Unmarshal([]byte(policyRaw), &rule) == nil {
			norm := protocol.NormalizeScreenshotRule(r.ExecutorType, rule)
			r.ScreenshotPolicy = &norm
		}
	}
	if r.LogText != "" {
		r.MemoryPack = protocol.ExtractMemoryPackReportFromLog(r.LogText)
		r.Story = protocol.ExtractStoryFromLog(r.LogText)
	}
	return r, nil
}

func (s *Store) ListRunsBySubTask(subTaskID string) ([]model.Run, error) {
	subExecType := ""
	if st, err := s.GetSubTask(subTaskID); err == nil {
		subExecType = st.ExecutorType
	}
	currentPolicy := s.GetScreenshotPolicy()

	rows, err := s.db.Query(`
		SELECT id, subtask_id, node_id, attempt, COALESCE(executor_type, ''), COALESCE(screenshot_policy_json, ''), status, exit_code, log_text, artifacts_json, summary, COALESCE(result_text, ''), COALESCE(step_logs_json, '[]'), COALESCE(artifact_paths_json, '[]'), COALESCE(error_message, ''), started_at, finished_at
		FROM runs WHERE subtask_id = ? ORDER BY attempt DESC`, subTaskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Run, 0)
	for rows.Next() {
		var r model.Run
		var artsRaw, policyRaw, stepLogsRaw, artPathsRaw string
		if err := rows.Scan(&r.ID, &r.SubTaskID, &r.NodeID, &r.Attempt, &r.ExecutorType, &policyRaw, &r.Status, &r.ExitCode, &r.LogText, &artsRaw, &r.Summary, &r.ResultText, &stepLogsRaw, &artPathsRaw, &r.ErrorMessage, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		if strings.TrimSpace(r.ExecutorType) == "" {
			r.ExecutorType = subExecType
		}
		_ = json.Unmarshal([]byte(artsRaw), &r.Artifacts)
		if r.Artifacts == nil {
			r.Artifacts = []model.Artifact{}
		}
		_ = json.Unmarshal([]byte(stepLogsRaw), &r.StepLogs)
		_ = json.Unmarshal([]byte(artPathsRaw), &r.ArtifactPaths)
		if strings.TrimSpace(policyRaw) != "" {
			var rule protocol.ScreenshotPolicyRule
			if json.Unmarshal([]byte(policyRaw), &rule) == nil {
				norm := protocol.NormalizeScreenshotRule(r.ExecutorType, rule)
				r.ScreenshotPolicy = &norm
			}
		}
		if r.ScreenshotPolicy == nil {
			resolved := currentPolicy.ResolveRule(r.ExecutorType)
			r.ScreenshotPolicy = &resolved
		}
		activeArtifacts := 0
		expiredArtifacts := 0
		for _, a := range r.Artifacts {
			if a.Expired {
				expiredArtifacts++
			} else {
				activeArtifacts++
			}
		}
		if activeArtifacts == 0 {
			r.NoScreenshotReason = protocol.DescribeNoScreenshotReason(r.ExecutorType, r.ScreenshotPolicy, r.Status, expiredArtifacts)
		}
		if r.LogText != "" {
			r.MemoryPack = protocol.ExtractMemoryPackReportFromLog(r.LogText)
			r.Story = protocol.ExtractStoryFromLog(r.LogText)
			prog := protocol.ParseRunProgress(r.LogText)
			r.StepCount = prog.StepCount
			r.CurrentAction = prog.CurrentAction
			r.Steps = prog.Steps
		}
		if strings.TrimSpace(r.ResultText) == "" {
			if r.Story != nil && strings.TrimSpace(r.Story.Conclusion) != "" {
				r.ResultText = r.Story.Conclusion
			} else if strings.TrimSpace(r.Summary) != "" {
				r.ResultText = r.Summary
			}
		}
		if len(r.ArtifactPaths) == 0 && r.Story != nil && len(r.Story.ChangedFiles) > 0 {
			for _, f := range r.Story.ChangedFiles {
				if p := strings.TrimSpace(f.Path); p != "" {
					r.ArtifactPaths = append(r.ArtifactPaths, p)
				}
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateSubTaskSession persists the discovered Antigravity project_id and conversation_id onto a subtask.
func (s *Store) UpdateSubTaskSession(subTaskID, projectID, conversationID string) (model.SubTask, error) {
	projectID = strings.TrimSpace(projectID)
	if strings.EqualFold(projectID, "default-cli-project") {
		projectID = ""
	}
	conversationID = strings.TrimSpace(conversationID)
	// Enforce ownership in the same write that binds the conversation. An event from
	// another project must not introduce either its project ID or its conversation ID.
	if _, err := s.db.Exec(`
		UPDATE subtasks SET project_id = COALESCE(NULLIF(?, ''), project_id),
			conversation_id = COALESCE(NULLIF(?, ''), conversation_id), updated_at = ?
		WHERE id = ?
			AND (? = '' OR lower(trim(project_id)) IN ('', 'default-cli-project') OR project_id = ?)
			AND ((? <> '' AND project_id <> ?) OR (? <> '' AND conversation_id <> ?))`,
		projectID, conversationID, model.NowUnix(), subTaskID, projectID, projectID,
		projectID, projectID, conversationID, conversationID); err != nil {
		return model.SubTask{}, err
	}
	return s.GetSubTask(subTaskID)
}

func (s *Store) SetSubTaskStatus(subTaskID, status string) (model.SubTask, error) {
	now := model.NowUnix()
	_, err := s.db.Exec(`UPDATE subtasks SET status = ?, updated_at = ? WHERE id = ?`, status, now, subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.recomputeTaskStatus(st.TaskID)
	return st, nil
}

func (s *Store) UpdateSubTaskForFollowUp(subTaskID, newPrompt, newExecType, newAgentTool string) (model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	if strings.TrimSpace(newPrompt) == "" {
		newPrompt = st.Prompt
	}
	if strings.TrimSpace(newExecType) == "" {
		newExecType = st.ExecutorType
	}
	if strings.TrimSpace(newAgentTool) == "" {
		newAgentTool = st.AgentTool
	}
	now := model.NowUnix()
	_, err = s.db.Exec(`UPDATE subtasks SET prompt = ?, executor_type = ?, agent_tool = ?, status = ?, updated_at = ? WHERE id = ?`,
		newPrompt, newExecType, newAgentTool, protocol.StatusQueued, now, subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.recomputeTaskStatus(st.TaskID)
	return s.GetSubTask(subTaskID)
}

func (s *Store) UpdateSubTaskTool(subTaskID, agentTool, executorType string) (model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	nextTool := firstNonEmpty(strings.TrimSpace(agentTool), st.AgentTool)
	nextExec := firstNonEmpty(strings.TrimSpace(executorType), st.ExecutorType)
	if nextTool != "" && nextTool != protocol.ToolShell && nextExec == protocol.ExecutorShell {
		nextExec = protocol.ExecutorCLI
	}
	now := model.NowUnix()
	_, err = s.db.Exec(`UPDATE subtasks SET agent_tool = ?, executor_type = ?, updated_at = ? WHERE id = ?`,
		nextTool, nextExec, now, subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	return s.GetSubTask(subTaskID)
}

func (s *Store) recomputeTaskStatus(taskID string) error {
	subs, err := s.ListSubTasksByTask(taskID)
	if err != nil || len(subs) == 0 {
		return err
	}
	var done, running, waitingApproval, pendingReview, failed, blocked, queued, pendingConfirm, cancelled int
	for _, st := range subs {
		switch st.Status {
		case protocol.StatusDone:
			done++
		case protocol.StatusWaitingApproval:
			waitingApproval++
		case protocol.StatusRunning, protocol.StatusDispatched:
			running++
		case protocol.StatusPendingReview:
			pendingReview++
		case protocol.StatusFailed:
			failed++
		case protocol.StatusBlocked:
			blocked++
		case protocol.StatusQueued:
			queued++
		case protocol.StatusPendingConfirm:
			pendingConfirm++
		case protocol.StatusCancelled:
			cancelled++
		}
	}
	var agg string
	total := len(subs)
	switch {
	case done == total:
		agg = protocol.StatusDone
	case cancelled == total:
		agg = protocol.StatusCancelled
	case pendingConfirm == total:
		agg = protocol.StatusPendingConfirm
	case waitingApproval > 0:
		agg = protocol.StatusWaitingApproval
	case running > 0:
		agg = protocol.StatusRunning
	case pendingReview > 0 && queued == 0:
		agg = protocol.StatusPendingReview
	case failed > 0 && queued == 0:
		agg = protocol.StatusFailed
	case blocked > 0 && queued == 0:
		agg = protocol.StatusBlocked
	default:
		agg = protocol.StatusQueued
	}
	var aggBlocked int
	var aggBlockedReason, aggWaitingOn string
	var aggBlockedSince *int64
	for _, st := range subs {
		if !st.Blocked || st.Status == protocol.StatusDone || st.Status == protocol.StatusCancelled {
			continue
		}
		since := st.UpdatedAt
		if st.BlockedSince != nil && *st.BlockedSince > 0 {
			since = *st.BlockedSince
		}
		if aggBlocked == 0 || (aggBlockedSince != nil && since < *aggBlockedSince) {
			aggBlocked = 1
			aggBlockedReason = st.BlockedReason
			aggWaitingOn = st.WaitingOn
			sCopy := since
			aggBlockedSince = &sCopy
		}
	}

	if aggBlocked == 1 {
		_, err = s.db.Exec(`UPDATE tasks SET status = ?, blocked = 1, blocked_reason = ?, blocked_since = ?, waiting_on = ?, updated_at = ? WHERE id = ?`,
			agg, aggBlockedReason, aggBlockedSince, aggWaitingOn, model.NowUnix(), taskID)
	} else {
		_, err = s.db.Exec(`UPDATE tasks SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ? WHERE id = ?`,
			agg, model.NowUnix(), taskID)
	}
	return err
}

// --- Thread Messages ---

func (s *Store) AddThreadMessage(m model.ThreadMessage) (model.ThreadMessage, error) {
	if m.ID == "" {
		m.ID = "msg_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}
	if m.MsgType == "" {
		m.MsgType = "text"
	}
	if m.CreatedAt == 0 {
		m.CreatedAt = model.NowUnix()
	}
	for i := range m.Attachments {
		enrichAttachmentModel(&m.Attachments[i])
	}
	if m.AttachmentID == "" && len(m.Attachments) > 0 {
		m.AttachmentID = m.Attachments[0].ID
	}
	attJSON := "[]"
	if len(m.Attachments) > 0 {
		if raw, err := json.Marshal(m.Attachments); err == nil {
			attJSON = string(raw)
		}
	}
	_, err := s.db.Exec(`
		INSERT INTO thread_messages (id, task_id, subtask_id, node_id, sender, msg_type, content, attachment_id, attachments_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.TaskID, m.SubTaskID, m.NodeID, m.Sender, m.MsgType, m.Content, m.AttachmentID, attJSON, m.CreatedAt,
	)
	if err != nil {
		return model.ThreadMessage{}, err
	}
	if n, err := s.GetNode(m.NodeID); err == nil {
		m.NodeName = n.Name
	}
	return m, nil
}

func (s *Store) ListThreadMessages(nodeID, taskID, subTaskID string, limit int) ([]model.ThreadMessage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	query := `
		SELECT tm.id, tm.task_id, tm.subtask_id, tm.node_id, COALESCE(n.name, tm.node_id),
		       tm.sender, tm.msg_type, tm.content, COALESCE(tm.attachment_id, ''), COALESCE(tm.attachments_json, '[]'), tm.created_at
		FROM thread_messages tm
		LEFT JOIN nodes n ON n.id = tm.node_id
		WHERE 1=1`
	var args []any
	if nodeID != "" {
		query += ` AND tm.node_id = ?`
		args = append(args, nodeID)
	}
	if taskID != "" {
		query += ` AND tm.task_id = ?`
		args = append(args, taskID)
	}
	if subTaskID != "" {
		query += ` AND tm.subtask_id = ?`
		args = append(args, subTaskID)
	}
	query += ` ORDER BY tm.created_at ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ThreadMessage, 0)
	for rows.Next() {
		var m model.ThreadMessage
		var attRaw string
		if err := rows.Scan(&m.ID, &m.TaskID, &m.SubTaskID, &m.NodeID, &m.NodeName, &m.Sender, &m.MsgType, &m.Content, &m.AttachmentID, &attRaw, &m.CreatedAt); err != nil {
			return nil, err
		}
		if strings.TrimSpace(attRaw) != "" && attRaw != "[]" {
			var atts []model.Attachment
			if json.Unmarshal([]byte(attRaw), &atts) == nil && len(atts) > 0 {
				for i := range atts {
					enrichAttachmentModel(&atts[i])
				}
				m.Attachments = atts
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ThreadMessageMetric holds lightweight fields for project activity & message density aggregation.
type ThreadMessageMetric struct {
	TaskID    string
	Sender    string
	CreatedAt int64
}

func (s *Store) CountThreadMessagesByTask() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT task_id, COUNT(1) FROM thread_messages WHERE task_id != '' GROUP BY task_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var tid string
		var cnt int
		if err := rows.Scan(&tid, &cnt); err != nil {
			return nil, err
		}
		out[tid] = cnt
	}
	return out, rows.Err()
}

func (s *Store) ListThreadMessageMetricsSince(sinceUnix int64) ([]ThreadMessageMetric, error) {
	rows, err := s.db.Query(`
		SELECT task_id, sender, created_at
		FROM thread_messages
		WHERE task_id != '' AND created_at >= ?
		ORDER BY created_at ASC`, sinceUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ThreadMessageMetric, 0)
	for rows.Next() {
		var m ThreadMessageMetric
		if err := rows.Scan(&m.TaskID, &m.Sender, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ListThreadMessagesByTaskIDs(taskIDs []string, limit int) ([]model.ThreadMessage, error) {
	if len(taskIDs) == 0 {
		return []model.ThreadMessage{}, nil
	}
	if limit <= 0 || limit > 300 {
		limit = 200
	}
	placeholders := make([]string, len(taskIDs))
	args := make([]any, 0, len(taskIDs)+1)
	for i, id := range taskIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, limit)
	query := `
		SELECT tm.id, tm.task_id, tm.subtask_id, tm.node_id, COALESCE(n.name, tm.node_id),
		       tm.sender, tm.msg_type, tm.content, COALESCE(tm.attachment_id, ''), COALESCE(tm.attachments_json, '[]'), tm.created_at
		FROM thread_messages tm
		LEFT JOIN nodes n ON n.id = tm.node_id
		WHERE tm.task_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY tm.created_at DESC
		LIMIT ?`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ThreadMessage, 0)
	for rows.Next() {
		var m model.ThreadMessage
		var attRaw string
		if err := rows.Scan(&m.ID, &m.TaskID, &m.SubTaskID, &m.NodeID, &m.NodeName, &m.Sender, &m.MsgType, &m.Content, &m.AttachmentID, &attRaw, &m.CreatedAt); err != nil {
			return nil, err
		}
		if strings.TrimSpace(attRaw) != "" && attRaw != "[]" {
			var atts []model.Attachment
			if json.Unmarshal([]byte(attRaw), &atts) == nil && len(atts) > 0 {
				for i := range atts {
					enrichAttachmentModel(&atts[i])
				}
				m.Attachments = atts
			}
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse to chronological ascending order
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// --- Helpers ---

const nodeSelectCols = `
SELECT id, name, group_name, role_tag, os, arch, hostname,
       capabilities_json, omp_models_json, executors_json, status, cpu_percent, mem_percent,
       current_subtask_id, current_summary, sandbox_root, screen_width, screen_height,
       displays_json, wake_json, lan_addrs_json, udp_port, transfer_port, lan_token, preview_url, last_heartbeat_at, last_active_at, version, created_at
FROM nodes`

type scanner interface {
	Scan(dest ...any) error
}

func scanNode(sc scanner) (model.Node, error) {
	var n model.Node
	var capsRaw, ompModelsRaw, execsRaw, displaysRaw, wakeRaw, lanAddrsRaw string
	err := sc.Scan(
		&n.ID, &n.Name, &n.GroupName, &n.RoleTag, &n.OS, &n.Arch, &n.Hostname,
		&capsRaw, &ompModelsRaw, &execsRaw, &n.Status, &n.CPUPercent, &n.MemPercent,
		&n.CurrentSubTaskID, &n.CurrentSummary, &n.SandboxRoot, &n.ScreenWidth, &n.ScreenHeight,
		&displaysRaw, &wakeRaw, &lanAddrsRaw, &n.UDPPort, &n.TransferPort, &n.LANToken, &n.PreviewURL, &n.LastHeartbeatAt, &n.LastActiveAt, &n.Version, &n.CreatedAt,
	)
	if err != nil {
		return model.Node{}, err
	}
	_ = json.Unmarshal([]byte(capsRaw), &n.Capabilities)
	_ = json.Unmarshal([]byte(ompModelsRaw), &n.OMPModels)
	_ = json.Unmarshal([]byte(execsRaw), &n.Executors)
	_ = json.Unmarshal([]byte(displaysRaw), &n.Displays)
	_ = json.Unmarshal([]byte(wakeRaw), &n.WakeTargets)
	_ = json.Unmarshal([]byte(lanAddrsRaw), &n.LANAddrs)
	if n.Capabilities == nil {
		n.Capabilities = []string{}
	}
	if n.Executors == nil {
		n.Executors = []string{}
	}
	if n.Displays == nil {
		n.Displays = []protocol.DisplayInfo{}
	}
	if n.LANAddrs == nil {
		n.LANAddrs = []string{}
	}
	return n, nil
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// --- Settings (Master Controller AI / Vision LLM Config) ---

func (s *Store) GetBrainSettings() model.BrainSettings {
	defaultMaxSteps := 16
	if rawSteps := strings.TrimSpace(os.Getenv("VISOR_VISION_MAX_STEPS")); rawSteps != "" {
		if parsed, err := strconv.Atoi(rawSteps); err == nil && parsed > 0 {
			if parsed > 30 {
				parsed = 30
			}
			defaultMaxSteps = parsed
		}
	}
	cfg := model.BrainSettings{
		BaseURL:        firstNonEmpty(os.Getenv("VISOR_LLM_BASE_URL"), "https://api.openai.com/v1"),
		APIKey:         os.Getenv("VISOR_LLM_API_KEY"),
		Model:          firstNonEmpty(os.Getenv("VISOR_LLM_MODEL"), "gpt-4o-mini"),
		VisionModel:    firstNonEmpty(os.Getenv("VISOR_VISION_MODEL"), "gemini-4-hydrogen"),
		VisionProvider: firstNonEmpty(strings.TrimSpace(os.Getenv("VISOR_VISION_PROVIDER")), "auto"),
		VisionBaseURL:  strings.TrimSpace(os.Getenv("VISOR_VISION_BASE_URL")),
		VisionAPIKey:   strings.TrimSpace(os.Getenv("VISOR_VISION_API_KEY")),
		VisionMaxSteps: defaultMaxSteps,
	}
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'brain_config'`).Scan(&raw); err == nil && raw != "" {
		var saved model.BrainSettings
		if json.Unmarshal([]byte(raw), &saved) == nil {
			if saved.BaseURL != "" {
				cfg.BaseURL = saved.BaseURL
			}
			if saved.APIKey != "" {
				cfg.APIKey = saved.APIKey
			}
			if saved.Model != "" {
				cfg.Model = saved.Model
			}
			if saved.VisionModel != "" {
				cfg.VisionModel = saved.VisionModel
			}
			if saved.VisionProvider != "" {
				cfg.VisionProvider = saved.VisionProvider
			}
			if saved.VisionBaseURL != "" {
				cfg.VisionBaseURL = saved.VisionBaseURL
			}
			if saved.VisionAPIKey != "" {
				cfg.VisionAPIKey = saved.VisionAPIKey
			}
			if saved.VisionMaxSteps > 0 {
				if saved.VisionMaxSteps > 30 {
					saved.VisionMaxSteps = 30
				}
				cfg.VisionMaxSteps = saved.VisionMaxSteps
			}
		}
	}
	cfg.HasAPIKey = strings.TrimSpace(cfg.APIKey) != ""
	cfg.HasVisionAPIKey = strings.TrimSpace(cfg.VisionAPIKey) != ""
	return cfg
}

func (s *Store) SaveBrainSettings(in model.BrainSettings) (model.BrainSettings, error) {
	existing := s.GetBrainSettings()
	next := model.BrainSettings{
		BaseURL:        firstNonEmpty(strings.TrimSpace(in.BaseURL), existing.BaseURL),
		APIKey:         existing.APIKey,
		Model:          firstNonEmpty(strings.TrimSpace(in.Model), existing.Model),
		VisionModel:    firstNonEmpty(strings.TrimSpace(in.VisionModel), existing.VisionModel),
		VisionProvider: existing.VisionProvider,
		VisionBaseURL:  existing.VisionBaseURL,
		VisionAPIKey:   existing.VisionAPIKey,
		VisionMaxSteps: existing.VisionMaxSteps,
	}
	if p := strings.ToLower(strings.TrimSpace(in.VisionProvider)); p == "auto" || p == "gemini_cu" || p == "gemini" || p == "openai" {
		next.VisionProvider = p
	} else if next.VisionProvider == "" {
		next.VisionProvider = "auto"
	}
	if strings.TrimSpace(in.APIKey) != "" {
		next.APIKey = strings.TrimSpace(in.APIKey)
	}
	if in.ClearVisionBaseURL {
		next.VisionBaseURL = ""
	} else if strings.TrimSpace(in.VisionBaseURL) != "" {
		next.VisionBaseURL = strings.TrimSpace(in.VisionBaseURL)
	}
	if in.ClearVisionAPIKey {
		next.VisionAPIKey = ""
	} else if strings.TrimSpace(in.VisionAPIKey) != "" {
		next.VisionAPIKey = strings.TrimSpace(in.VisionAPIKey)
	}
	if in.VisionMaxSteps > 0 {
		steps := in.VisionMaxSteps
		if steps > 30 {
			steps = 30
		}
		next.VisionMaxSteps = steps
	} else if next.VisionMaxSteps <= 0 {
		next.VisionMaxSteps = 16
	}
	next.HasAPIKey = next.APIKey != ""
	next.HasVisionAPIKey = next.VisionAPIKey != ""
	raw, _ := json.Marshal(next)
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES ('brain_config', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	if err != nil {
		return model.BrainSettings{}, err
	}
	return next, nil
}

// --- Tool Permission Approvals (DeskFleet-inspired) ---

func (s *Store) CreateApproval(a model.Approval) (model.Approval, error) {
	if a.ID == "" {
		a.ID = "apr_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}
	if a.Status == "" {
		a.Status = "pending"
	}
	if a.CreatedAt == 0 {
		a.CreatedAt = model.NowUnix()
	}
	_, err := s.db.Exec(`
		INSERT INTO approvals (id, task_id, subtask_id, run_id, node_id, tool_name, description, command_preview, status, comment, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
		a.ID, a.TaskID, a.SubTaskID, a.RunID, a.NodeID, a.ToolName, a.Description, a.CommandPreview, a.Status, a.CreatedAt,
	)
	if err != nil {
		return model.Approval{}, err
	}
	if n, err := s.GetNode(a.NodeID); err == nil {
		a.NodeName = n.Name
	}
	return a, nil
}

func (s *Store) ListApprovals(statusFilter string) ([]model.Approval, error) {
	q := `
		SELECT a.id, a.task_id, a.subtask_id, a.run_id, a.node_id, COALESCE(n.name, a.node_id),
		       a.tool_name, a.description, a.command_preview, a.status, a.comment, a.created_at, a.decided_at
		FROM approvals a
		LEFT JOIN nodes n ON n.id = a.node_id
		WHERE 1=1`
	var args []any
	if statusFilter != "" && statusFilter != "all" {
		q += ` AND a.status = ?`
		args = append(args, statusFilter)
	}
	q += ` ORDER BY a.created_at DESC LIMIT 50`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Approval, 0)
	for rows.Next() {
		var a model.Approval
		if err := rows.Scan(&a.ID, &a.TaskID, &a.SubTaskID, &a.RunID, &a.NodeID, &a.NodeName,
			&a.ToolName, &a.Description, &a.CommandPreview, &a.Status, &a.Comment, &a.CreatedAt, &a.DecidedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListPendingApprovalsByTask(taskID string) ([]model.Approval, error) {
	rows, err := s.db.Query(`
		SELECT a.id, a.task_id, a.subtask_id, a.run_id, a.node_id, COALESCE(n.name, a.node_id),
		       a.tool_name, a.description, a.command_preview, a.status, a.comment, a.created_at, a.decided_at
		FROM approvals a
		LEFT JOIN nodes n ON n.id = a.node_id
		WHERE a.task_id = ? AND a.status = 'pending'`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Approval, 0)
	for rows.Next() {
		var a model.Approval
		if err := rows.Scan(&a.ID, &a.TaskID, &a.SubTaskID, &a.RunID, &a.NodeID, &a.NodeName,
			&a.ToolName, &a.Description, &a.CommandPreview, &a.Status, &a.Comment, &a.CreatedAt, &a.DecidedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) DecideApproval(id, decision, comment string) (model.Approval, error) {
	status := "denied"
	if decision == "approve" {
		status = "approved"
	} else if decision != "deny" {
		return model.Approval{}, errors.New("decision must be approve or deny")
	}
	now := model.NowUnix()
	res, err := s.db.Exec(`UPDATE approvals SET status = ?, comment = ?, decided_at = ? WHERE id = ?`, status, comment, now, id)
	if err != nil {
		return model.Approval{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.Approval{}, ErrNotFound
	}
	row := s.db.QueryRow(`
		SELECT a.id, a.task_id, a.subtask_id, a.run_id, a.node_id, COALESCE(n.name, a.node_id),
		       a.tool_name, a.description, a.command_preview, a.status, a.comment, a.created_at, a.decided_at
		FROM approvals a
		LEFT JOIN nodes n ON n.id = a.node_id
		WHERE a.id = ?`, id)
	var a model.Approval
	if err := row.Scan(&a.ID, &a.TaskID, &a.SubTaskID, &a.RunID, &a.NodeID, &a.NodeName,
		&a.ToolName, &a.Description, &a.CommandPreview, &a.Status, &a.Comment, &a.CreatedAt, &a.DecidedAt); err != nil {
		return model.Approval{}, err
	}
	return a, nil
}

// BuildFleetReport aggregates real task/subtask execution status per machine (including bug-fix tasks).
func (s *Store) BuildFleetReport(period string, filterNodeIDs []string) (model.FleetReport, error) {
	period = strings.ToLower(strings.TrimSpace(period))
	now := time.Now()
	var sinceUnix int64
	periodLabel := "累计"
	switch period {
	case "today":
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		sinceUnix = startOfDay.Unix()
		periodLabel = "今日"
	case "7d":
		sinceUnix = now.AddDate(0, 0, -7).Unix()
		periodLabel = "近7天"
	default:
		period = "all"
		sinceUnix = 0
		periodLabel = "累计"
	}

	nodes, err := s.ListNodes()
	if err != nil {
		return model.FleetReport{}, err
	}

	filterSet := map[string]bool{}
	for _, id := range filterNodeIDs {
		if strings.TrimSpace(id) != "" {
			filterSet[strings.TrimSpace(id)] = true
		}
	}

	report := model.FleetReport{
		Period:      period,
		PeriodLabel: periodLabel,
		GeneratedAt: now.Unix(),
		Nodes:       make([]model.NodeTaskReport, 0, len(nodes)),
	}

	idxByID := map[string]int{}
	for _, n := range nodes {
		if len(filterSet) > 0 && !filterSet[n.ID] {
			continue
		}
		report.TotalNodes++
		if n.Status != protocol.NodeStatusOffline {
			report.OnlineNodes++
		}
		idxByID[n.ID] = len(report.Nodes)
		report.Nodes = append(report.Nodes, model.NodeTaskReport{
			NodeID:         n.ID,
			NodeName:       n.Name,
			RoleTag:        n.RoleTag,
			Status:         n.Status,
			CPUPercent:     n.CPUPercent,
			MemPercent:     n.MemPercent,
			CurrentSummary: n.CurrentSummary,
			RecentTasks:    make([]model.NodeTaskBrief, 0),
		})
	}

	rows, err := s.db.Query(`
		SELECT st.id, st.task_id, st.node_id, COALESCE(NULLIF(st.title, ''), t.title), st.prompt, st.status, st.summary, st.updated_at
		FROM subtasks st
		LEFT JOIN tasks t ON t.id = st.task_id
		WHERE st.created_at >= ?
		ORDER BY st.updated_at DESC`, sinceUnix)
	if err != nil {
		return model.FleetReport{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var subID, taskID, nodeID, title, prompt, status, summary string
		var updatedAt int64
		if err := rows.Scan(&subID, &taskID, &nodeID, &title, &prompt, &status, &summary, &updatedAt); err != nil {
			return model.FleetReport{}, err
		}
		idx, ok := idxByID[nodeID]
		if !ok {
			continue
		}
		nr := &report.Nodes[idx]
		nr.TotalTasks++
		report.TotalTasks++

		isBug := looksLikeBugTask(title + " " + prompt + " " + summary)
		switch status {
		case protocol.StatusDone:
			nr.DoneCount++
			report.TotalDone++
			if isBug {
				nr.BugDoneCount++
				report.TotalBugDone++
			}
		case protocol.StatusPendingReview:
			nr.PendingReviewCount++
			report.TotalPendingReview++
		case protocol.StatusRunning, protocol.StatusDispatched, protocol.StatusWaitingApproval:
			nr.RunningCount++
			report.TotalRunning++
		case protocol.StatusFailed, protocol.StatusBlocked:
			nr.FailedCount++
			report.TotalFailed++
		case protocol.StatusQueued, protocol.StatusPendingConfirm:
			nr.QueuedCount++
		}

		if len(nr.RecentTasks) < 6 {
			nr.RecentTasks = append(nr.RecentTasks, model.NodeTaskBrief{
				SubTaskID: subID,
				TaskID:    taskID,
				Title:     title,
				Status:    status,
				Summary:   summary,
				IsBugFix:  isBug,
				UpdatedAt: updatedAt,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return model.FleetReport{}, err
	}

	// Build concise Chinese spoken summary
	if len(report.Nodes) == 0 {
		report.SummaryText = "当前还没有已接入的机器。"
		return report, nil
	}
	parts := make([]string, 0, len(report.Nodes))
	for _, nr := range report.Nodes {
		stText := "离线"
		if nr.Status == protocol.NodeStatusIdle {
			stText = "空闲"
		} else if nr.Status == protocol.NodeStatusBusy {
			stText = "忙碌"
		}
		if nr.TotalTasks == 0 {
			parts = append(parts, fmt.Sprintf("%s（%s）暂无任务记录", nr.NodeName, stText))
		} else {
			bugNote := ""
			if nr.BugDoneCount > 0 {
				bugNote = fmt.Sprintf("，其中修Bug %d个", nr.BugDoneCount)
			}
			extra := make([]string, 0, 3)
			if nr.PendingReviewCount > 0 {
				extra = append(extra, fmt.Sprintf("待验收%d个", nr.PendingReviewCount))
			}
			if nr.RunningCount > 0 {
				extra = append(extra, fmt.Sprintf("进行中%d个", nr.RunningCount))
			}
			if nr.FailedCount > 0 {
				extra = append(extra, fmt.Sprintf("失败%d个", nr.FailedCount))
			}
			tail := ""
			if len(extra) > 0 {
				tail = "，" + strings.Join(extra, "、")
			}
			parts = append(parts, fmt.Sprintf("%s已完成%d个%s%s", nr.NodeName, nr.DoneCount, bugNote, tail))
		}
	}
	report.SummaryText = fmt.Sprintf("%s任务战报（在线 %d/%d 台）：%s。",
		periodLabel, report.OnlineNodes, report.TotalNodes, strings.Join(parts, "；"))
	return report, nil
}

func looksLikeBugTask(s string) bool {
	lower := strings.ToLower(s)
	for _, kw := range []string{"bug", "修复", "修了", "修正", "修好", "报错", "异常", "崩溃", "crash", "fix", "问题", "卡顿", "遮挡", "闪退"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func (s *Store) ListQueuedSubTaskIDsByNode(nodeID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM subtasks WHERE node_id = ? AND status = ? ORDER BY created_at ASC LIMIT 20`, nodeID, protocol.StatusQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// --- Attachments ---

func enrichAttachmentModel(att *model.Attachment) {
	if att == nil {
		return
	}
	if att.SourceKind == "" {
		att.SourceKind = protocol.AttachmentSourceUpload
	}
	if att.PreviewKind == "" {
		cls := protocol.ClassifyAttachment(att.Name, att.MimeType, nil)
		att.PreviewKind = cls.PreviewKind
		if att.MimeType == "" {
			att.MimeType = cls.MimeType
		}
	}
	if att.ID != "" {
		att.MetaURL = "/api/v1/attachments/" + att.ID + "/meta"
		att.ContentURL = "/api/v1/attachments/" + att.ID + "/content"
	}
}

func (s *Store) SaveAttachment(att model.Attachment) (model.Attachment, error) {
	if att.CreatedAt == 0 {
		att.CreatedAt = model.NowUnix()
	}
	if att.SourceKind == "" {
		att.SourceKind = protocol.AttachmentSourceUpload
	}
	enrichAttachmentModel(&att)
	_, err := s.db.Exec(
		`INSERT INTO attachments (id, name, mime_type, size_bytes, rel_path, url, source_kind, task_id, subtask_id, run_id, node_id, workspace_root, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		att.ID, att.Name, att.MimeType, att.SizeBytes, att.RelPath, att.URL,
		att.SourceKind, att.TaskID, att.SubTaskID, att.RunID, att.NodeID, att.WorkspaceRoot, att.CreatedAt,
	)
	if err != nil {
		return model.Attachment{}, err
	}
	return att, nil
}

func (s *Store) GetAttachment(id string) (model.Attachment, error) {
	var att model.Attachment
	err := s.db.QueryRow(
		`SELECT id, name, mime_type, size_bytes, rel_path, url,
		        COALESCE(source_kind, 'upload'), COALESCE(task_id, ''), COALESCE(subtask_id, ''),
		        COALESCE(run_id, ''), COALESCE(node_id, ''), COALESCE(workspace_root, ''), created_at
		 FROM attachments WHERE id = ?`, id,
	).Scan(
		&att.ID, &att.Name, &att.MimeType, &att.SizeBytes, &att.RelPath, &att.URL,
		&att.SourceKind, &att.TaskID, &att.SubTaskID, &att.RunID, &att.NodeID, &att.WorkspaceRoot, &att.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Attachment{}, ErrNotFound
	}
	if err == nil {
		enrichAttachmentModel(&att)
	}
	return att, err
}

func (s *Store) GetAttachmentByURL(urlStr string) (model.Attachment, error) {
	var att model.Attachment
	err := s.db.QueryRow(
		`SELECT id, name, mime_type, size_bytes, rel_path, url,
		        COALESCE(source_kind, 'upload'), COALESCE(task_id, ''), COALESCE(subtask_id, ''),
		        COALESCE(run_id, ''), COALESCE(node_id, ''), COALESCE(workspace_root, ''), created_at
		 FROM attachments WHERE url = ? ORDER BY created_at DESC LIMIT 1`, urlStr,
	).Scan(
		&att.ID, &att.Name, &att.MimeType, &att.SizeBytes, &att.RelPath, &att.URL,
		&att.SourceKind, &att.TaskID, &att.SubTaskID, &att.RunID, &att.NodeID, &att.WorkspaceRoot, &att.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Attachment{}, ErrNotFound
	}
	if err == nil {
		enrichAttachmentModel(&att)
	}
	return att, err
}

func (s *Store) FindWorkspaceAttachment(nodeID, taskID, subTaskID, workspaceRoot, relPath string) (model.Attachment, error) {
	var att model.Attachment
	err := s.db.QueryRow(
		`SELECT id, name, mime_type, size_bytes, rel_path, url,
		        COALESCE(source_kind, 'upload'), COALESCE(task_id, ''), COALESCE(subtask_id, ''),
		        COALESCE(run_id, ''), COALESCE(node_id, ''), COALESCE(workspace_root, ''), created_at
		 FROM attachments
		 WHERE source_kind = ? AND node_id = ? AND task_id = ? AND subtask_id = ? AND workspace_root = ? AND rel_path = ?
		 ORDER BY created_at DESC LIMIT 1`,
		protocol.AttachmentSourceWorkspaceFile, nodeID, taskID, subTaskID, workspaceRoot, relPath,
	).Scan(
		&att.ID, &att.Name, &att.MimeType, &att.SizeBytes, &att.RelPath, &att.URL,
		&att.SourceKind, &att.TaskID, &att.SubTaskID, &att.RunID, &att.NodeID, &att.WorkspaceRoot, &att.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Attachment{}, ErrNotFound
	}
	if err == nil {
		enrichAttachmentModel(&att)
	}
	return att, err
}

func (s *Store) BindAttachmentScope(attID, taskID, subTaskID, runID, nodeID string) {
	if strings.TrimSpace(attID) == "" {
		return
	}
	_, _ = s.db.Exec(
		`UPDATE attachments
		 SET task_id = CASE WHEN task_id = '' THEN ? ELSE task_id END,
		     subtask_id = CASE WHEN subtask_id = '' THEN ? ELSE subtask_id END,
		     run_id = CASE WHEN run_id = '' THEN ? ELSE run_id END,
		     node_id = CASE WHEN node_id = '' THEN ? ELSE node_id END
		 WHERE id = ?`,
		taskID, subTaskID, runID, nodeID, attID,
	)
}

func (s *Store) ListAttachmentsByIDs(ids []string) ([]model.Attachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	out := make([]model.Attachment, 0, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		att, err := s.GetAttachment(id)
		if err == nil {
			out = append(out, att)
		}
	}
	return out, nil
}

func (s *Store) DeleteExpiredAttachments(beforeUnix int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT rel_path FROM attachments WHERE created_at < ? AND COALESCE(source_kind, 'upload') = 'upload'`, beforeUnix)
	if err != nil {
		return nil, err
	}
	var paths []string
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil && p != "" {
			paths = append(paths, p)
		}
	}
	rows.Close()
	_, err = s.db.Exec(`DELETE FROM attachments WHERE created_at < ? AND COALESCE(source_kind, 'upload') = 'upload'`, beforeUnix)
	return paths, err
}

func (s *Store) AppendSubTaskAttachments(subTaskID string, extra []model.Attachment) (model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	if len(extra) == 0 {
		return st, nil
	}
	seen := map[string]bool{}
	merged := make([]model.Attachment, 0, len(st.Attachments)+len(extra))
	for _, a := range st.Attachments {
		if a.ID != "" {
			seen[a.ID] = true
		}
		merged = append(merged, a)
	}
	for _, a := range extra {
		if a.ID != "" && seen[a.ID] {
			continue
		}
		if a.ID != "" {
			seen[a.ID] = true
		}
		merged = append(merged, a)
	}
	raw, _ := json.Marshal(merged)
	_, err = s.db.Exec(`UPDATE subtasks SET attachments_json = ?, updated_at = ? WHERE id = ?`,
		string(raw), model.NowUnix(), subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	return s.GetSubTask(subTaskID)
}

// --- Screenshot Policy & Retention Cleanup ---

func (s *Store) GetScreenshotPolicy() protocol.ScreenshotPolicyConfig {
	cfg := protocol.DefaultScreenshotPolicy()
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'screenshot_policy'`).Scan(&raw); err == nil && strings.TrimSpace(raw) != "" {
		var saved protocol.ScreenshotPolicyConfig
		if json.Unmarshal([]byte(raw), &saved) == nil {
			cfg = saved.Normalize()
			// Upgrade untouched v1 legacy desktop rule (key_steps/3/12s/6) to v2 default auto-screenshot OFF.
			if saved.Version < 2 {
				if deskRule, ok := cfg.Rules[protocol.ExecutorDesktop]; ok && protocol.IsLegacyDefaultDesktopRule(deskRule) {
					cfg.Rules[protocol.ExecutorDesktop] = protocol.DefaultScreenshotPolicy().Rules[protocol.ExecutorDesktop]
				}
				cfg.Version = 2
			}
		}
	}
	return cfg.Normalize()
}

func (s *Store) SaveScreenshotPolicy(in protocol.ScreenshotPolicyConfig) (protocol.ScreenshotPolicyConfig, error) {
	cur := s.GetScreenshotPolicy()
	if in.Version <= cur.Version {
		in.Version = cur.Version + 1
	}
	in.UpdatedAt = model.NowUnix()
	norm := in.Normalize()
	raw, err := json.Marshal(norm)
	if err != nil {
		return protocol.ScreenshotPolicyConfig{}, err
	}
	_, err = s.db.Exec(
		`INSERT INTO settings (key, value) VALUES ('screenshot_policy', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	if err != nil {
		return protocol.ScreenshotPolicyConfig{}, err
	}
	return norm, nil
}

// CleanupExpiredRunArtifacts removes expired run screenshot files from disk and marks their DB metadata
// as Expired=true so UIs can show a clean retention notice instead of broken images.
// Legacy artifacts with ExpiresAt==0 are never deleted.
func (s *Store) CleanupExpiredRunArtifacts(artifactsDir string, nowUnix int64) (int, error) {
	if nowUnix <= 0 {
		nowUnix = model.NowUnix()
	}
	rows, err := s.db.Query(`SELECT id, artifacts_json FROM runs WHERE artifacts_json != '[]' AND artifacts_json != ''`)
	if err != nil {
		return 0, err
	}
	type runArtRow struct {
		id  string
		raw string
	}
	var list []runArtRow
	for rows.Next() {
		var item runArtRow
		if rows.Scan(&item.id, &item.raw) == nil {
			list = append(list, item)
		}
	}
	rows.Close()

	runsRoot := filepath.Clean(filepath.Join(artifactsDir, "runs"))
	cleaned := 0
	for _, item := range list {
		var arts []model.Artifact
		if json.Unmarshal([]byte(item.raw), &arts) != nil || len(arts) == 0 {
			continue
		}
		changed := false
		for i := range arts {
			a := &arts[i]
			if a.Expired || a.ExpiresAt <= 0 || a.ExpiresAt > nowUnix {
				continue
			}
			if strings.HasPrefix(a.URL, "/artifacts/runs/") && artifactsDir != "" {
				rel := strings.TrimPrefix(a.URL, "/artifacts/")
				full := filepath.Clean(filepath.Join(artifactsDir, filepath.FromSlash(rel)))
				if strings.HasPrefix(full, runsRoot+string(filepath.Separator)) {
					_ = os.Remove(full)
				}
			}
			a.Expired = true
			a.URL = ""
			changed = true
			cleaned++
		}
		if changed {
			if updated, mErr := json.Marshal(arts); mErr == nil {
				_, _ = s.db.Exec(`UPDATE runs SET artifacts_json = ? WHERE id = ?`, string(updated), item.id)
			}
		}
	}
	return cleaned, nil
}
