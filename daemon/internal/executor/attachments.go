package executor

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const daemonAttachmentTTL = 24 * time.Hour

// MaterializedAttachment represents an attachment written to the local node disk for an AI agent run.
type MaterializedAttachment struct {
	ID        string
	Name      string
	MimeType  string
	SizeBytes int64
	Path      string
	DataB64   string
}

func defaultAttachmentsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(os.TempDir(), "visor-attachments")
	}
	return filepath.Join(home, ".visor", "attachments")
}

func (r *Runner) attachmentsRoot() string {
	if strings.TrimSpace(r.AttachmentsRoot) != "" {
		return r.AttachmentsRoot
	}
	return defaultAttachmentsRoot()
}

// CleanupExpiredAttachments deletes local attachment directories older than daemonAttachmentTTL.
func (r *Runner) CleanupExpiredAttachments() {
	root := r.attachmentsRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-daemonAttachmentTTL)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

func sanitizeLocalAttName(name, mimeType string, idx int) string {
	ext := ".png"
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	case "image/gif":
		ext = ".gif"
	}
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		base = fmt.Sprintf("image_%02d%s", idx, ext)
	}
	var b strings.Builder
	for _, ch := range base {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
			b.WriteRune(ch)
		case ch == '.' || ch == '-' || ch == '_' || (ch >= 0x4e00 && ch <= 0x9fff):
			b.WriteRune(ch)
		default:
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), "._")
	if clean == "" {
		clean = fmt.Sprintf("image_%02d", idx)
	}
	if filepath.Ext(clean) == "" {
		clean += ext
	}
	return fmt.Sprintf("%02d_%s", idx, clean)
}

func formatBytesHuman(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
}

// MaterializeAttachments writes dispatched task image attachments into ~/.visor/attachments/<runID>/
// (outside git working trees so git status stays clean) and returns their local paths.
func (r *Runner) MaterializeAttachments(ctx context.Context, task protocol.TaskDispatchPayload) (string, []MaterializedAttachment, error) {
	if len(task.Attachments) == 0 {
		return "", nil, nil
	}
	r.CleanupExpiredAttachments()

	runFolder := strings.TrimSpace(task.RunID)
	if runFolder == "" {
		runFolder = fmt.Sprintf("run_%d", time.Now().UnixNano())
	}
	runFolder = filepath.Base(runFolder)
	dir := filepath.Join(r.attachmentsRoot(), runFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, fmt.Errorf("create attachment dir: %w", err)
	}

	out := make([]MaterializedAttachment, 0, len(task.Attachments))
	for i, att := range task.Attachments {
		raw, err := r.resolveAttachmentBytes(ctx, att)
		if err != nil || len(raw) == 0 {
			continue
		}
		mime := strings.TrimSpace(att.MimeType)
		if mime == "" {
			mime = http.DetectContentType(raw)
		}
		fileName := sanitizeLocalAttName(att.Name, mime, i+1)
		fullPath := filepath.Join(dir, fileName)
		if err := os.WriteFile(fullPath, raw, 0o600); err != nil {
			continue
		}
		b64 := att.DataB64
		if b64 == "" {
			b64 = base64.StdEncoding.EncodeToString(raw)
		}
		out = append(out, MaterializedAttachment{
			ID:        att.ID,
			Name:      att.Name,
			MimeType:  mime,
			SizeBytes: int64(len(raw)),
			Path:      fullPath,
			DataB64:   b64,
		})
	}
	if len(out) == 0 {
		return "", nil, nil
	}
	return dir, out, nil
}

func (r *Runner) resolveAttachmentBytes(ctx context.Context, att protocol.TaskAttachment) ([]byte, error) {
	if rawB64 := strings.TrimSpace(att.DataB64); rawB64 != "" {
		if idx := strings.Index(rawB64, ","); idx >= 0 && strings.HasPrefix(rawB64, "data:") {
			rawB64 = rawB64[idx+1:]
		}
		return base64.StdEncoding.DecodeString(rawB64)
	}
	if strings.TrimSpace(r.ServerURL) == "" || strings.TrimSpace(r.NodeToken) == "" || strings.TrimSpace(att.ID) == "" {
		return nil, fmt.Errorf("missing attachment data and server download config")
	}
	endpoint := strings.TrimRight(r.ServerURL, "/") + "/api/v1/node/attachments/" + att.ID
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.NodeToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download attachment %s: HTTP %d", att.ID, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 12*1024*1024))
}

// BuildPromptWithAttachments appends explicit local file paths so Antigravity / Claude / Codex
// read every attached screenshot/photo into multimodal context before answering or editing code.
func BuildPromptWithAttachments(prompt string, files []MaterializedAttachment) string {
	base := strings.TrimSpace(prompt)
	if len(files) == 0 {
		return base
	}
	var b strings.Builder
	if base != "" {
		b.WriteString(base)
		b.WriteString("\n\n")
	}
	b.WriteString(fmt.Sprintf("【用户附带的图片附件（共 %d 张，请务必使用文件/视觉读取工具逐一查看以下本地图片后再进行分析或修改）】\n", len(files)))
	for i, f := range files {
		label := f.Name
		if label == "" {
			label = filepath.Base(f.Path)
		}
		b.WriteString(fmt.Sprintf("%d. %s (%s, %s, %s)\n", i+1, f.Path, label, f.MimeType, formatBytesHuman(f.SizeBytes)))
	}
	return strings.TrimSpace(b.String())
}
