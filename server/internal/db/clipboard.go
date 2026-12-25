package db

import (
	"database/sql"
	"errors"

	"github.com/imchao9/visor/shared/protocol"
)

const clipboardColumns = `id, kind, text_content, preview, mime_type, image_rel_path, width, height,
	size_bytes, sha256, source_device, source_node_id, source_name, target_node_id, auto_sync, created_at`
const clipboardOrder = " ORDER BY created_at DESC, rowid DESC"

func (s *Store) SaveClipboardItem(item protocol.ClipboardItem, imageRelPath string, maxKeep int) ([]string, error) {
	if maxKeep <= 0 {
		maxKeep = protocol.MaxClipboardHistoryItems
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO clipboard_items (`+clipboardColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.Kind, item.Text, item.Preview, item.MimeType, imageRelPath, item.Width, item.Height,
		item.SizeBytes, item.SHA256, item.SourceDevice, item.SourceNodeID, item.SourceName, item.TargetNodeID,
		item.AutoSync, item.CreatedAt)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`DELETE FROM clipboard_items WHERE rowid IN (
		SELECT rowid FROM clipboard_items`+clipboardOrder+` LIMIT -1 OFFSET ?
	) RETURNING image_rel_path`, maxKeep)
	paths, err := clipboardImagePaths(rows, err)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return paths, nil
}

func scanClipboardItem(row interface{ Scan(...any) error }) (item protocol.ClipboardItem, relPath string, err error) {
	err = row.Scan(&item.ID, &item.Kind, &item.Text, &item.Preview, &item.MimeType, &relPath,
		&item.Width, &item.Height, &item.SizeBytes, &item.SHA256, &item.SourceDevice, &item.SourceNodeID,
		&item.SourceName, &item.TargetNodeID, &item.AutoSync, &item.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err == nil && relPath != "" {
		item.ImageURL = "/artifacts/" + relPath
		item.NodeImageURL = "/api/v1/node/clipboard/" + item.ID + "/image"
	}
	return
}

func (s *Store) ListClipboardItems(limit int) ([]protocol.ClipboardItem, error) {
	if limit <= 0 || limit > protocol.MaxClipboardHistoryItems {
		limit = protocol.MaxClipboardHistoryItems
	}
	rows, err := s.db.Query("SELECT "+clipboardColumns+" FROM clipboard_items"+clipboardOrder+" LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]protocol.ClipboardItem, 0, limit)
	for rows.Next() {
		item, _, err := scanClipboardItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) GetClipboardItem(id string) (protocol.ClipboardItem, string, error) {
	return scanClipboardItem(s.db.QueryRow("SELECT "+clipboardColumns+" FROM clipboard_items WHERE id = ?", id))
}

func (s *Store) LatestClipboardItem() (protocol.ClipboardItem, bool, error) {
	item, _, err := scanClipboardItem(s.db.QueryRow("SELECT " + clipboardColumns + " FROM clipboard_items" + clipboardOrder + " LIMIT 1"))
	if errors.Is(err, ErrNotFound) {
		return item, false, nil
	}
	return item, err == nil, err
}

func (s *Store) DeleteClipboardItem(id string) (string, error) {
	var path string
	err := s.db.QueryRow("DELETE FROM clipboard_items WHERE id = ? RETURNING image_rel_path", id).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return path, err
}

func (s *Store) ClearClipboardItems() ([]string, error) {
	return clipboardImagePaths(s.db.Query("DELETE FROM clipboard_items RETURNING image_rel_path"))
}

func clipboardImagePaths(rows *sql.Rows, err error) ([]string, error) {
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
