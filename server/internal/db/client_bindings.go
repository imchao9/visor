package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type ClientBindCode struct {
	Code       string `json:"code"`
	NodeID     string `json:"node_id"`
	ExpiresAt  int64  `json:"expires_at"`
	TTLSeconds int    `json:"ttl_seconds"`
}

type ClientBindingInfo struct {
	ID         string `json:"id"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	NodeID     string `json:"node_id"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
}

type ClientBindResult struct {
	ClientToken string     `json:"client_token"`
	BindingID   string     `json:"binding_id"`
	NodeID      string     `json:"node_id"`
	NodeName    string     `json:"node_name"`
	Node        model.Node `json:"node"`
}

func (s *Store) migrateClientBindings() error {
	schema := `
CREATE TABLE IF NOT EXISTS client_bind_codes (
	code TEXT PRIMARY KEY,
	node_id TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS client_node_bindings (
	id TEXT PRIMARY KEY,
	token_hash TEXT NOT NULL,
	client_id TEXT NOT NULL,
	client_name TEXT NOT NULL,
	node_id TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	revoked_at INTEGER NOT NULL DEFAULT 0,
	UNIQUE(token_hash, node_id)
);

CREATE INDEX IF NOT EXISTS idx_client_bind_codes_node ON client_bind_codes(node_id, expires_at);
CREATE INDEX IF NOT EXISTS idx_client_node_bindings_token ON client_node_bindings(token_hash, revoked_at);
CREATE INDEX IF NOT EXISTS idx_client_node_bindings_node ON client_node_bindings(node_id, revoked_at);
`
	_, err := s.db.Exec(schema)
	return err
}

func generateClientToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "visor_cli_" + hex.EncodeToString(b), nil
}

// RegisterNodeOpen allows a brand-new user's Mac host to self-register an isolated node
// without needing a pre-shared global admin key.
func (s *Store) RegisterNodeOpen(req model.PairNodeRequest) (model.PairNodeResponse, error) {
	now := model.NowUnix()
	rawToken, err := generateRandomToken()
	if err != nil {
		return model.PairNodeResponse{}, err
	}
	nodeID := "node_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(req.Hostname)
	}
	if name == "" {
		name = "Mac 宿主机"
	}
	groupName := strings.TrimSpace(req.GroupName)
	if groupName == "" {
		groupName = "个人设备"
	}
	roleTag := strings.TrimSpace(req.RoleTag)
	if roleTag == "" {
		roleTag = "宿主机"
	}
	osName := strings.TrimSpace(req.OS)
	if osName == "" {
		osName = "macos"
	}
	arch := strings.TrimSpace(req.Arch)
	if arch == "" {
		arch = "arm64"
	}
	capsJSON, _ := json.Marshal(nonNilSlice(req.Capabilities))
	execsJSON, _ := json.Marshal(nonNilSlice(req.Executors))

	_, err = s.db.Exec(`
		INSERT INTO nodes (id, name, group_name, role_tag, os, arch, hostname, capabilities_json, executors_json, status, sandbox_root, token_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nodeID, name, groupName, roleTag, osName, arch, req.Hostname,
		string(capsJSON), string(execsJSON), protocol.NodeStatusOffline, req.SandboxRoot, HashToken(rawToken), now,
	)
	if err != nil {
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

// CreateClientBindCode generates a short-lived 6-digit one-time code for a specific Mac node
// so a phone can bind to ONLY that Mac by scanning QR or typing 6 digits.
func (s *Store) CreateClientBindCode(nodeID string, ttl time.Duration) (ClientBindCode, error) {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	now := model.NowUnix()
	exp := now + int64(ttl.Seconds())

	// Opportunistically clean expired codes and retire older unused codes for this node.
	_, _ = s.db.Exec(`DELETE FROM client_bind_codes WHERE expires_at < ? OR (node_id = ? AND used_at = 0)`, now-60, nodeID)

	for attempt := 0; attempt < 5; attempt++ {
		code, err := generateSixDigitCode()
		if err != nil {
			return ClientBindCode{}, err
		}
		_, err = s.db.Exec(
			`INSERT INTO client_bind_codes (code, node_id, expires_at, used_at, created_at) VALUES (?, ?, ?, 0, ?)`,
			code, nodeID, exp, now,
		)
		if err == nil {
			return ClientBindCode{
				Code:       code,
				NodeID:     nodeID,
				ExpiresAt:  exp,
				TTLSeconds: int(ttl.Seconds()),
			}, nil
		}
	}
	return ClientBindCode{}, errors.New("failed to allocate unique bind code")
}

// RedeemClientBindCode consumes a 6-digit bind code and issues (or extends) a device-scoped
// client token (`visor_cli_...`) authorized ONLY for the node that created the code.
func (s *Store) RedeemClientBindCode(code, clientID, clientName, existingToken string) (ClientBindResult, error) {
	cleanCode := strings.TrimSpace(code)
	if len(cleanCode) != 6 {
		return ClientBindResult{}, ErrInvalidCode
	}
	now := model.NowUnix()

	tx, err := s.db.Begin()
	if err != nil {
		return ClientBindResult{}, err
	}
	defer tx.Rollback()

	var nodeID string
	var expiresAt, usedAt int64
	err = tx.QueryRow(`SELECT node_id, expires_at, used_at FROM client_bind_codes WHERE code = ?`, cleanCode).Scan(&nodeID, &expiresAt, &usedAt)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return ClientBindResult{}, ErrInvalidCode
	}
	if usedAt != 0 || now > expiresAt {
		return ClientBindResult{}, ErrInvalidCode
	}

	res, err := tx.Exec(`UPDATE client_bind_codes SET used_at = ? WHERE code = ? AND used_at = 0`, now, cleanCode)
	if err != nil {
		return ClientBindResult{}, err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return ClientBindResult{}, ErrInvalidCode
	}

	rawToken := strings.TrimSpace(existingToken)
	if !strings.HasPrefix(rawToken, "visor_cli_") || len(rawToken) < 24 {
		rawToken, err = generateClientToken()
		if err != nil {
			return ClientBindResult{}, err
		}
	}
	tokenHash := HashToken(rawToken)

	cid := strings.TrimSpace(clientID)
	if cid == "" {
		cid = "cli_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}
	cname := strings.TrimSpace(clientName)
	if cname == "" {
		cname = "手机设备"
	}
	if len([]rune(cname)) > 48 {
		cname = string([]rune(cname)[:48])
	}

	var bindingID string
	err = tx.QueryRow(`SELECT id FROM client_node_bindings WHERE token_hash = ? AND node_id = ?`, tokenHash, nodeID).Scan(&bindingID)
	if errors.Is(err, sql.ErrNoRows) {
		bindingID = "cb_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		_, err = tx.Exec(`
			INSERT INTO client_node_bindings (id, token_hash, client_id, client_name, node_id, created_at, last_seen_at, revoked_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
			bindingID, tokenHash, cid, cname, nodeID, now, now,
		)
	} else if err == nil {
		_, err = tx.Exec(`
			UPDATE client_node_bindings
			SET client_id = ?, client_name = ?, last_seen_at = ?, revoked_at = 0
			WHERE id = ?`,
			cid, cname, now, bindingID,
		)
	}
	if err != nil {
		return ClientBindResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return ClientBindResult{}, err
	}

	node, err := s.GetNode(nodeID)
	if err != nil {
		return ClientBindResult{}, err
	}
	return ClientBindResult{
		ClientToken: rawToken,
		BindingID:   bindingID,
		NodeID:      nodeID,
		NodeName:    node.Name,
		Node:        node,
	}, nil
}

// AllowedNodesForClientToken returns the set of active node IDs bound to a `visor_cli_*` token.
func (s *Store) AllowedNodesForClientToken(rawToken string) (map[string]bool, error) {
	if !strings.HasPrefix(rawToken, "visor_cli_") {
		return nil, nil
	}
	tokenHash := HashToken(rawToken)
	rows, err := s.db.Query(`SELECT node_id FROM client_node_bindings WHERE token_hash = ? AND revoked_at = 0`, tokenHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	allowed := make(map[string]bool)
	for rows.Next() {
		var nid string
		if err := rows.Scan(&nid); err == nil && nid != "" {
			allowed[nid] = true
		}
	}
	if len(allowed) > 0 {
		_, _ = s.db.Exec(`UPDATE client_node_bindings SET last_seen_at = ? WHERE token_hash = ? AND revoked_at = 0`, model.NowUnix(), tokenHash)
	}
	return allowed, nil
}

// ListNodeClients lists all active authorized mobile devices bound to a given Mac node.
func (s *Store) ListNodeClients(nodeID string) ([]ClientBindingInfo, error) {
	rows, err := s.db.Query(`
		SELECT id, client_id, client_name, node_id, created_at, last_seen_at
		FROM client_node_bindings
		WHERE node_id = ? AND revoked_at = 0
		ORDER BY last_seen_at DESC, created_at DESC`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ClientBindingInfo, 0)
	for rows.Next() {
		var item ClientBindingInfo
		if err := rows.Scan(&item.ID, &item.ClientID, &item.ClientName, &item.NodeID, &item.CreatedAt, &item.LastSeenAt); err == nil {
			out = append(out, item)
		}
	}
	return out, nil
}

// RevokeNodeClient revokes a specific mobile device's authorization on this Mac node.
func (s *Store) RevokeNodeClient(nodeID, bindingID string) (bool, error) {
	res, err := s.db.Exec(
		`UPDATE client_node_bindings SET revoked_at = ? WHERE id = ? AND node_id = ? AND revoked_at = 0`,
		model.NowUnix(), bindingID, nodeID,
	)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}
