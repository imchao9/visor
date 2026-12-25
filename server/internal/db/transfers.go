package db

import (
	"database/sql"
	"errors"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const transferSchema = `
CREATE TABLE IF NOT EXISTS file_transfers (
 id TEXT PRIMARY KEY, node_id TEXT NOT NULL, direction TEXT NOT NULL, filename TEXT NOT NULL,
 mime_type TEXT NOT NULL DEFAULT 'application/octet-stream', size_bytes INTEGER NOT NULL DEFAULT 0,
 sha256 TEXT NOT NULL DEFAULT '', storage_path TEXT NOT NULL DEFAULT '', source_device TEXT NOT NULL DEFAULT '',
 lan_path TEXT NOT NULL DEFAULT '', cloud_ready INTEGER NOT NULL DEFAULT 0, local_path TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_file_transfers_node_created ON file_transfers(node_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_file_transfers_expires ON file_transfers(expires_at);
`
const transferColumns = "id,node_id,direction,filename,mime_type,size_bytes,sha256,storage_path,source_device,lan_path,cloud_ready,local_path,created_at,expires_at"

func (s *Store) Done() <-chan struct{} { return s.done }

func (s *Store) CreateFileTransfer(t protocol.TransferItem, path string) error {
	_, err := s.db.Exec("INSERT INTO file_transfers ("+transferColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)", t.ID, t.NodeID, t.Direction, t.Filename, t.MimeType, t.SizeBytes, t.SHA256, path, t.SourceDevice, t.LANPath, t.CloudReady, t.LocalPath, t.CreatedAt, t.ExpiresAt)
	return err
}

func (s *Store) MarkFileTransferCloudReady(id, path, hash string, size int64) error {
	result, err := s.db.Exec("UPDATE file_transfers SET storage_path=?,sha256=?,size_bytes=?,cloud_ready=1 WHERE id=? AND cloud_ready=0 AND expires_at>?", path, hash, size, id, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func scanTransfer(row scanner) (protocol.TransferItem, string, error) {
	var t protocol.TransferItem
	var path string
	err := row.Scan(&t.ID, &t.NodeID, &t.Direction, &t.Filename, &t.MimeType, &t.SizeBytes, &t.SHA256, &path, &t.SourceDevice, &t.LANPath, &t.CloudReady, &t.LocalPath, &t.CreatedAt, &t.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if t.CloudReady {
		t.DownloadURL = "/api/v1/transfers/" + t.ID + "/download"
	}
	return t, path, err
}

func (s *Store) GetFileTransfer(id string) (protocol.TransferItem, string, error) {
	return scanTransfer(s.db.QueryRow("SELECT "+transferColumns+" FROM file_transfers WHERE id=?", id))
}

func (s *Store) ListFileTransfers(nodeID string, limit int) ([]protocol.TransferItem, error) {
	var allowed map[string]bool
	if nodeID != "" {
		allowed = map[string]bool{nodeID: true}
	}
	return s.ListAllowedFileTransfers(allowed, limit)
}

// Apply authorization before LIMIT so other devices cannot crowd out visible history.
func (s *Store) ListAllowedFileTransfers(allowed map[string]bool, limit int) ([]protocol.TransferItem, error) {
	if limit <= 0 {
		limit = 30
	}
	args := []any{time.Now().UnixMilli()}
	q := "SELECT " + transferColumns + " FROM file_transfers WHERE expires_at>?"
	if allowed != nil {
		q += " AND node_id IN (NULL"
		for id, ok := range allowed {
			if ok {
				q += ",?"
				args = append(args, id)
			}
		}
		q += ")"
	}
	rows, err := s.db.Query(q+" ORDER BY created_at DESC,rowid DESC LIMIT ?", append(args, min(limit, 100))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []protocol.TransferItem{}
	for rows.Next() {
		t, _, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

func (s *Store) DeleteFileTransfer(id string) (string, error) {
	var path string
	err := s.db.QueryRow("DELETE FROM file_transfers WHERE id=? RETURNING storage_path", id).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return path, err
}

func (s *Store) PurgeExpiredFileTransfers(nowMs int64) ([]string, error) {
	rows, err := s.db.Query("DELETE FROM file_transfers WHERE expires_at<=? RETURNING storage_path", nowMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths, rows.Err()
}
