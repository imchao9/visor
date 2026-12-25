package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	ClipboardKindText        = "text"
	ClipboardKindImage       = "image"
	MaxClipboardTextBytes    = 256 * 1024
	MaxClipboardImageBytes   = 5 * 1024 * 1024
	MaxClipboardHistoryItems = 30
)

type ClipboardItem struct {
	OpenURL      string `json:"open_url,omitempty"`
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Text         string `json:"text,omitempty"`
	Preview      string `json:"preview,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	ImageURL     string `json:"image_url,omitempty"`
	NodeImageURL string `json:"node_image_url,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	SourceDevice string `json:"source_device"`
	SourceNodeID string `json:"source_node_id,omitempty"`
	SourceName   string `json:"source_name,omitempty"`
	TargetNodeID string `json:"target_node_id,omitempty"`
	AutoSync     bool   `json:"auto_sync"`
	CreatedAt    int64  `json:"created_at"`
}

type ClipboardPushPayload struct {
	OpenURL      string `json:"open_url,omitempty"`
	Kind         string `json:"kind"`
	Text         string `json:"text,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	ImageB64     string `json:"image_b64,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	SourceDevice string `json:"source_device,omitempty"`
	SourceNodeID string `json:"source_node_id,omitempty"`
	SourceName   string `json:"source_name,omitempty"`
	TargetNodeID string `json:"target_node_id,omitempty"`
	AutoSync     bool   `json:"auto_sync,omitempty"`
	AlsoPaste    bool   `json:"also_paste,omitempty"`
}

type ClipboardSyncPayload struct {
	OpenURL   string        `json:"open_url,omitempty"`
	Item      ClipboardItem `json:"item"`
	AlsoPaste bool          `json:"also_paste,omitempty"`
}

type ClipboardPullReqPayload struct {
	IncludeImage bool `json:"include_image,omitempty"`
}

type ClipboardPullRespPayload struct {
	Empty    bool   `json:"empty,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	ImageB64 string `json:"image_b64,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	Error    string `json:"error,omitempty"`
}

type ClipboardListResp struct {
	Items []ClipboardItem `json:"items"`
	Limit int             `json:"limit"`
}

type ClipboardClearedEvent struct {
	DeletedID string `json:"deleted_id,omitempty"`
}

func ClipboardTextPreview(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	preview := strings.Join(strings.Fields(text), " ")
	runes := 0
	for i := range preview {
		if runes == maxRunes {
			return strings.TrimSpace(preview[:i])
		}
		runes++
	}
	return preview
}

func ClipboardSHA256(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func IsSafeClipboardID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
