package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	MaxAttachmentBytes       = 10 * 1024 * 1024 // 10 MB per image upload
	MaxTaskFileUploadBytes   = 20 * 1024 * 1024 // 20 MB per task/run file attachment
	MaxBinaryStreamBytes     = 50 * 1024 * 1024 // 50 MB hard ceiling for full streaming
	DefaultTextPreviewBytes  = 512 * 1024       // 512 KB default text preview slice
	MaxTextPreviewBytes      = 2 * 1024 * 1024  // 2 MB max text preview slice per request
	MaxRemoteNodeReadBytes   = 8 * 1024 * 1024  // 8 MB cap per WS node file read
	MaxAttachmentsSend       = 6                // Up to 6 images per message/task
	AttachmentTTL            = 7 * 24 * time.Hour
)

var allowedImageExtByMime = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

var (
	attCleanupMu   sync.Mutex
	lastAttCleanup time.Time
)

type uploadAttachmentJSON struct {
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	DataB64  string `json:"data_b64"`
}

func isSafeAttachmentID(id string) bool {
	if len(id) < 4 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func sanitizeAttachmentName(raw string, ext string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" {
		if ext == "" {
			return "attachment.bin"
		}
		return "image" + ext
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-' || r == '_' || (r >= 0x4e00 && r <= 0x9fff):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), "._")
	if clean == "" {
		clean = "attachment"
	}
	if len([]rune(clean)) > 80 {
		clean = string([]rune(clean)[:80])
	}
	if ext != "" {
		curExt := strings.ToLower(filepath.Ext(clean))
		if curExt != ext && !(curExt == ".jpeg" && ext == ".jpg") {
			clean = strings.TrimSuffix(clean, curExt) + ext
		}
	}
	return clean
}

func sanitizeGenericFileName(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" || base == ".." {
		return "attachment.bin"
	}
	ext := strings.ToLower(filepath.Ext(base))
	if len(ext) > 16 {
		ext = ""
	}
	return sanitizeAttachmentName(base, ext)
}

// handleUploadAttachment accepts either multipart/form-data (field "file") or JSON {name, mime_type, data_b64}.
// Preserves strict PNG/JPG/WebP/GIF validation for image-dispatch attachments.
func (s *Server) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	s.maybeCleanupExpiredAttachments()

	var (
		rawBytes []byte
		origName string
	)

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, MaxAttachmentBytes+512*1024)
		if err := r.ParseMultipartForm(MaxAttachmentBytes + 256*1024); err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "图片体积超过 10MB 限制，请压缩后再发送")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少图片文件字段 (file)")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, MaxAttachmentBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取图片数据失败")
			return
		}
		rawBytes = data
		if header != nil {
			origName = header.Filename
		}
	} else {
		// Base64 expands binary by ~4/3, so allow up to ~14MB JSON envelope
		r.Body = http.MaxBytesReader(w, r.Body, int64(MaxAttachmentBytes*4/3+512*1024))
		var req uploadAttachmentJSON
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "无效的上传请求格式")
			return
		}
		b64 := strings.TrimSpace(req.DataB64)
		if idx := strings.Index(b64, ","); idx >= 0 && strings.HasPrefix(b64, "data:") {
			b64 = b64[idx+1:]
		}
		if b64 == "" {
			writeErr(w, http.StatusBadRequest, "图片内容不能为空")
			return
		}
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "图片 Base64 解码失败")
			return
		}
		rawBytes = decoded
		origName = req.Name
	}

	if len(rawBytes) == 0 {
		writeErr(w, http.StatusBadRequest, "图片文件为空")
		return
	}
	if len(rawBytes) > MaxAttachmentBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "图片体积超过 10MB 限制，请压缩后再发送")
		return
	}

	detectedMime := http.DetectContentType(rawBytes)
	ext, ok := allowedImageExtByMime[detectedMime]
	if !ok {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("仅支持 PNG / JPG / WebP / GIF 图片格式（当前为 %s）", detectedMime))
		return
	}

	attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	safeName := sanitizeAttachmentName(origName, ext)
	relPath := filepath.ToSlash(filepath.Join("uploads", attID+ext))
	fullPath := filepath.Join(s.artifactsDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建附件存储目录失败")
		return
	}
	if err := os.WriteFile(fullPath, rawBytes, 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存图片附件失败")
		return
	}

	saved, err := s.store.SaveAttachment(model.Attachment{
		ID:          attID,
		Name:        safeName,
		MimeType:    detectedMime,
		SizeBytes:   int64(len(rawBytes)),
		RelPath:     relPath,
		URL:         "/artifacts/" + relPath,
		SourceKind:  protocol.AttachmentSourceUpload,
		PreviewKind: protocol.PreviewKindImage,
		CreatedAt:   model.NowUnix(),
	})
	if err != nil {
		_ = os.Remove(fullPath)
		writeErr(w, http.StatusInternalServerError, "记录图片元数据失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

// handleCreateTaskAttachment registers or uploads a general file attachment (Markdown, code, text, image, PDF, binary)
// scoped to a task/subtask/run, OR registers a workspace-relative file strictly within the task's authorized working_dir.
func (s *Server) handleCreateTaskAttachment(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.PathValue("id"))
	task, err := s.store.GetTask(taskID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var (
		subTaskID     string
		runID         string
		origName      string
		mimeHint      string
		rawBytes      []byte
		workspacePath string
		postMessage   = true
		isWorkspace   bool
	)

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, MaxTaskFileUploadBytes+512*1024)
		if err := r.ParseMultipartForm(MaxTaskFileUploadBytes + 256*1024); err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "附件体积超过 20MB 限制")
			return
		}
		subTaskID = strings.TrimSpace(r.FormValue("subtask_id"))
		runID = strings.TrimSpace(r.FormValue("run_id"))
		mimeHint = strings.TrimSpace(r.FormValue("mime_type"))
		if pm := strings.TrimSpace(r.FormValue("post_message")); pm == "0" || strings.EqualFold(pm, "false") {
			postMessage = false
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少附件文件字段 (file)")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, MaxTaskFileUploadBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取附件数据失败")
			return
		}
		rawBytes = data
		if header != nil {
			origName = header.Filename
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, int64(MaxTaskFileUploadBytes*4/3+512*1024))
		var req struct {
			SubTaskID     string `json:"subtask_id,omitempty"`
			RunID         string `json:"run_id,omitempty"`
			Name          string `json:"name,omitempty"`
			MimeType      string `json:"mime_type,omitempty"`
			DataB64       string `json:"data_b64,omitempty"`
			Content       string `json:"content,omitempty"`
			WorkspacePath string `json:"workspace_path,omitempty"`
			PostMessage   *bool  `json:"post_message,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "无效的 JSON 请求格式")
			return
		}
		subTaskID = strings.TrimSpace(req.SubTaskID)
		runID = strings.TrimSpace(req.RunID)
		origName = strings.TrimSpace(req.Name)
		mimeHint = strings.TrimSpace(req.MimeType)
		workspacePath = strings.TrimSpace(req.WorkspacePath)
		if req.PostMessage != nil {
			postMessage = *req.PostMessage
		}
		if workspacePath != "" {
			isWorkspace = true
		} else if strings.TrimSpace(req.DataB64) != "" {
			b64 := strings.TrimSpace(req.DataB64)
			if idx := strings.Index(b64, ","); idx >= 0 && strings.HasPrefix(b64, "data:") {
				b64 = b64[idx+1:]
			}
			decoded, dErr := base64.StdEncoding.DecodeString(b64)
			if dErr != nil {
				writeErr(w, http.StatusBadRequest, "附件 Base64 解码失败")
				return
			}
			rawBytes = decoded
		} else if req.Content != "" {
			rawBytes = []byte(req.Content)
		}
	}

	var targetSub *model.SubTask
	if subTaskID != "" {
		for i := range task.SubTasks {
			if task.SubTasks[i].ID == subTaskID {
				targetSub = &task.SubTasks[i]
				break
			}
		}
		if targetSub == nil {
			writeErr(w, http.StatusBadRequest, "subtask_id does not belong to task")
			return
		}
	} else if len(task.SubTasks) > 0 {
		targetSub = &task.SubTasks[0]
		subTaskID = targetSub.ID
	}

	nodeID := ""
	if targetSub != nil {
		nodeID = targetSub.NodeID
		if runID == "" {
			runID = targetSub.LatestRunID
		}
	}

	var saved model.Attachment
	if isWorkspace {
		cleanRel, vErr := protocol.ValidateCleanRelPath(workspacePath)
		if vErr != nil {
			writeErr(w, http.StatusForbidden, "不允许访问工作区外或非法路径")
			return
		}
		roots := s.authorizedWorkspaceRoots(taskID, subTaskID, nodeID)
		if len(roots) == 0 {
			writeErr(w, http.StatusForbidden, "当前任务未配置授权工作区目录")
			return
		}
		var (
			matchedRoot string
			fileSize    int64
			sample      []byte
			found       bool
		)
		for _, root := range roots {
			rf, info, rErr := protocol.ResolveContainedFile(root, cleanRel)
			if rErr == nil {
				canonRoot, _ := filepath.EvalSymlinks(filepath.Clean(root))
				if canonRoot == "" {
					canonRoot = filepath.Clean(root)
				}
				matchedRoot = canonRoot
				fileSize = info.Size()
				sample = readFileHead(rf, 512)
				found = true
				break
			}
			if errors.Is(rErr, protocol.ErrPathOutOfScope) || errors.Is(rErr, protocol.ErrPathNotRegular) {
				writeErr(w, http.StatusForbidden, "路径越界或非法文件类型，已拒绝访问")
				return
			}
		}
		if !found && nodeID != "" && s.hub.IsNodeOnline(nodeID) {
			for _, root := range roots {
				resp, rErr := s.hub.RequestNodeFileRead(nodeID, protocol.NodeFileReadReqPayload{
					WorkspaceRoot: root,
					RelPath:       cleanRel,
					MetaOnly:      true,
				}, 6*time.Second)
				if rErr == nil {
					matchedRoot = filepath.Clean(root)
					fileSize = resp.SizeBytes
					if mimeHint == "" {
						mimeHint = resp.MimeType
					}
					found = true
					break
				}
				if resp.StatusCode == http.StatusForbidden {
					writeErr(w, http.StatusForbidden, "路径越界或符号链接逃逸，已拒绝访问")
					return
				}
			}
		}
		if !found {
			writeErr(w, http.StatusNotFound, "授权工作区内未找到指定文件")
			return
		}
		if origName == "" {
			origName = filepath.Base(cleanRel)
		}
		cls := protocol.ClassifyAttachment(origName, mimeHint, sample)
		attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		saved, err = s.store.SaveAttachment(model.Attachment{
			ID:            attID,
			Name:          origName,
			MimeType:      cls.MimeType,
			SizeBytes:     fileSize,
			RelPath:       cleanRel,
			URL:           "/api/v1/attachments/" + attID + "/content",
			SourceKind:    protocol.AttachmentSourceWorkspaceFile,
			PreviewKind:   cls.PreviewKind,
			TaskID:        taskID,
			SubTaskID:     subTaskID,
			RunID:         runID,
			NodeID:        nodeID,
			WorkspaceRoot: matchedRoot,
			CreatedAt:     model.NowUnix(),
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "记录工作区附件失败: "+err.Error())
			return
		}
	} else {
		if len(rawBytes) == 0 {
			writeErr(w, http.StatusBadRequest, "附件内容不能为空")
			return
		}
		if len(rawBytes) > MaxTaskFileUploadBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, "附件体积超过 20MB 限制")
			return
		}
		safeName := sanitizeGenericFileName(origName)
		sample := rawBytes
		if len(sample) > 512 {
			sample = sample[:512]
		}
		cls := protocol.ClassifyAttachment(safeName, mimeHint, sample)
		attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		safeTaskDir := filepath.Base(taskID)
		relPath := filepath.ToSlash(filepath.Join("tasks", safeTaskDir, attID+"_"+safeName))
		fullPath := filepath.Join(s.artifactsDir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			writeErr(w, http.StatusInternalServerError, "创建附件存储目录失败")
			return
		}
		if err := os.WriteFile(fullPath, rawBytes, 0o644); err != nil {
			writeErr(w, http.StatusInternalServerError, "保存附件文件失败")
			return
		}
		saved, err = s.store.SaveAttachment(model.Attachment{
			ID:          attID,
			Name:        safeName,
			MimeType:    cls.MimeType,
			SizeBytes:   int64(len(rawBytes)),
			RelPath:     relPath,
			URL:         "/artifacts/" + relPath,
			SourceKind:  protocol.AttachmentSourceRunArtifact,
			PreviewKind: cls.PreviewKind,
			TaskID:      taskID,
			SubTaskID:   subTaskID,
			RunID:       runID,
			NodeID:      nodeID,
			CreatedAt:   model.NowUnix(),
		})
		if err != nil {
			_ = os.Remove(fullPath)
			writeErr(w, http.StatusInternalServerError, "记录附件元数据失败: "+err.Error())
			return
		}
	}

	if subTaskID != "" {
		_, _ = s.store.AppendSubTaskAttachments(subTaskID, []model.Attachment{saved})
	}
	if runID != "" {
		artKind := protocol.ArtifactKindFile
		if saved.PreviewKind == protocol.PreviewKindImage {
			artKind = protocol.ArtifactKindScreenshot
		}
		_ = s.store.AddRunArtifact(runID, model.Artifact{
			AttachmentID: saved.ID,
			Name:         saved.Name,
			MimeType:     saved.MimeType,
			SizeBytes:    saved.SizeBytes,
			URL:          saved.URL,
			Kind:         artKind,
			Stage:        "final",
			CapturedAt:   saved.CreatedAt,
		})
	}
	if postMessage && nodeID != "" {
		if msg, mErr := s.store.AddThreadMessage(model.ThreadMessage{
			TaskID:       taskID,
			SubTaskID:    subTaskID,
			NodeID:       nodeID,
			Sender:       "node",
			MsgType:      "artifact",
			Content:      fmt.Sprintf("%s|%s", saved.Name, saved.URL),
			AttachmentID: saved.ID,
			Attachments:  []model.Attachment{saved},
		}); mErr == nil {
			s.hub.BroadcastEvent(protocol.EventThreadMessage, nodeID, taskID, subTaskID, runID, msg)
		}
	}
	if updatedTask, tErr := s.store.GetTask(taskID); tErr == nil {
		s.hub.EnrichTask(&updatedTask)
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, nodeID, updatedTask.ID, "", "", updatedTask)
	}
	writeJSON(w, http.StatusCreated, saved)
}

// handleOpenWorkspaceAttachment resolves a workspace file reference (e.g. a Markdown file:// link inside a
// task or Antigravity session) strictly within the server-authorized workspace roots for that task/subtask/node,
// and registers/reuses a scoped Attachment ID so clients read it via GET /api/v1/attachments/{id}/meta & /content.
func (s *Server) handleOpenWorkspaceAttachment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskID    string `json:"task_id,omitempty"`
		SubTaskID string `json:"subtask_id,omitempty"`
		NodeID    string `json:"node_id,omitempty"`
		Path      string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}

	taskID := strings.TrimSpace(req.TaskID)
	subTaskID := strings.TrimSpace(req.SubTaskID)
	nodeID := strings.TrimSpace(req.NodeID)
	if subTaskID != "" && (taskID == "" || nodeID == "") {
		if st, err := s.store.GetSubTask(subTaskID); err == nil {
			if taskID == "" {
				taskID = st.TaskID
			}
			if nodeID == "" {
				nodeID = st.NodeID
			}
		}
	}

	roots := s.authorizedWorkspaceRoots(taskID, subTaskID, nodeID)
	if len(roots) == 0 {
		writeErr(w, http.StatusForbidden, "当前任务/会话没有授权的工作区目录，拒绝读取文件")
		return
	}

	// 1. Try local contained resolution first (when server runs on the same host as the workspace)
	canonRoot, relSlash, realFile, info, localErr := protocol.ResolveCandidateWithinRoots(rawPath, roots)
	if localErr == nil {
		if existing, fErr := s.store.FindWorkspaceAttachment(nodeID, taskID, subTaskID, canonRoot, relSlash); fErr == nil {
			writeJSON(w, http.StatusOK, existing)
			return
		}
		sample := readFileHead(realFile, 512)
		name := filepath.Base(relSlash)
		cls := protocol.ClassifyAttachment(name, "", sample)
		attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		saved, sErr := s.store.SaveAttachment(model.Attachment{
			ID:            attID,
			Name:          name,
			MimeType:      cls.MimeType,
			SizeBytes:     info.Size(),
			RelPath:       relSlash,
			URL:           "/api/v1/attachments/" + attID + "/content",
			SourceKind:    protocol.AttachmentSourceWorkspaceFile,
			PreviewKind:   cls.PreviewKind,
			TaskID:        taskID,
			SubTaskID:     subTaskID,
			NodeID:        nodeID,
			WorkspaceRoot: canonRoot,
			CreatedAt:     model.NowUnix(),
		})
		if sErr != nil {
			writeErr(w, http.StatusInternalServerError, sErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
		return
	}

	// 2. If not found locally and target node is online remotely, match against authorized roots lexically
	//    and let the daemon perform canonical EvalSymlinks containment validation on its disk.
	if nodeID != "" && s.hub.IsNodeOnline(nodeID) {
		matchedRoot, relCandidate, ok := matchLexicalWithinRoots(rawPath, roots)
		if !ok {
			writeErr(w, http.StatusForbidden, "禁止访问授权工作区以外的文件路径")
			return
		}
		resp, rErr := s.hub.RequestNodeFileRead(nodeID, protocol.NodeFileReadReqPayload{
			WorkspaceRoot: matchedRoot,
			RelPath:       relCandidate,
			MetaOnly:      true,
		}, 6*time.Second)
		if rErr != nil {
			code := resp.StatusCode
			if code == 0 {
				code = http.StatusBadGateway
			}
			writeErr(w, code, rErr.Error())
			return
		}
		if existing, fErr := s.store.FindWorkspaceAttachment(nodeID, taskID, subTaskID, matchedRoot, relCandidate); fErr == nil {
			writeJSON(w, http.StatusOK, existing)
			return
		}
		name := resp.Name
		if name == "" {
			name = filepath.Base(relCandidate)
		}
		cls := protocol.ClassifyAttachment(name, resp.MimeType, nil)
		attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
		saved, sErr := s.store.SaveAttachment(model.Attachment{
			ID:            attID,
			Name:          name,
			MimeType:      cls.MimeType,
			SizeBytes:     resp.SizeBytes,
			RelPath:       relCandidate,
			URL:           "/api/v1/attachments/" + attID + "/content",
			SourceKind:    protocol.AttachmentSourceWorkspaceFile,
			PreviewKind:   cls.PreviewKind,
			TaskID:        taskID,
			SubTaskID:     subTaskID,
			NodeID:        nodeID,
			WorkspaceRoot: matchedRoot,
			CreatedAt:     model.NowUnix(),
		})
		if sErr != nil {
			writeErr(w, http.StatusInternalServerError, sErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
		return
	}

	if errors.Is(localErr, protocol.ErrPathNotFound) {
		writeErr(w, http.StatusNotFound, "文件不存在")
		return
	}
	writeErr(w, http.StatusForbidden, "禁止访问授权工作区以外的文件路径")
}

// handleGetAttachmentMeta returns sanitized metadata for an attachment (mime, filename, size, preview_kind, truncation info).
func (s *Server) handleGetAttachmentMeta(w http.ResponseWriter, r *http.Request) {
	att, ok := s.loadAndAuthorizeAttachment(w, r)
	if !ok {
		return
	}
	res, ok := s.resolveAttachmentBacking(w, att, true)
	if !ok {
		return
	}

	cls := protocol.ClassifyAttachment(att.Name, res.mimeHint, res.sample)
	isText := cls.IsText
	truncated := isText && res.sizeBytes > DefaultTextPreviewBytes
	tooLarge := !isText && res.sizeBytes > MaxBinaryStreamBytes
	isPreviewable := cls.PreviewKind != protocol.PreviewKindBinary && !tooLarge

	meta := model.AttachmentMeta{
		ID:             att.ID,
		Name:           att.Name,
		MimeType:       cls.MimeType,
		SizeBytes:      res.sizeBytes,
		PreviewKind:    cls.PreviewKind,
		Language:       cls.Language,
		IsText:         isText,
		IsPreviewable:  isPreviewable,
		Truncated:      truncated,
		MaxTextBytes:   DefaultTextPreviewBytes,
		MaxBinaryBytes: MaxBinaryStreamBytes,
		TooLarge:       tooLarge,
		ETag:           res.etag,
		SHA256:         res.sha256Hex,
		SourceKind:     att.SourceKind,
		TaskID:         att.TaskID,
		SubTaskID:      att.SubTaskID,
		RunID:          att.RunID,
		NodeID:         att.NodeID,
		URL:            att.URL,
		ContentURL:     "/api/v1/attachments/" + att.ID + "/content",
		SupportsRange:  true,
		CreatedAt:      att.CreatedAt,
	}
	if meta.ETag != "" {
		w.Header().Set("ETag", meta.ETag)
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	writeJSON(w, http.StatusOK, meta)
}

// handleGetAttachmentContent serves attachment content either as:
// - Structured UTF-8 JSON envelope (?format=json&offset=0&limit=...) for Markdown/text/code with safe decoding & pagination
// - Raw stream with full HTTP Range support (http.ServeContent) for images, PDFs, downloads, and text files.
func (s *Server) handleGetAttachmentContent(w http.ResponseWriter, r *http.Request) {
	att, ok := s.loadAndAuthorizeAttachment(w, r)
	if !ok {
		return
	}
	res, ok := s.resolveAttachmentBacking(w, att, false)
	if !ok {
		return
	}

	cls := protocol.ClassifyAttachment(att.Name, res.mimeHint, res.sample)
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	download := r.URL.Query().Get("download") == "1" || strings.EqualFold(r.URL.Query().Get("download"), "true")
	wantJSON := format == "json"

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Attachment-Size", strconv.FormatInt(res.sizeBytes, 10))
	if res.etag != "" {
		w.Header().Set("ETag", res.etag)
	}

	if wantJSON {
		if !cls.IsText {
			writeErr(w, http.StatusBadRequest, "该附件为二进制文件，请使用流式接口读取")
			return
		}
		offset := parseNonNegInt64(r.URL.Query().Get("offset"), 0)
		limit := parseNonNegInt64(r.URL.Query().Get("limit"), DefaultTextPreviewBytes)
		if limit < 1024 {
			limit = 1024
		}
		if limit > MaxTextPreviewBytes {
			limit = MaxTextPreviewBytes
		}
		if offset >= res.sizeBytes {
			writeJSON(w, http.StatusOK, model.AttachmentTextContent{
				ID:          att.ID,
				Name:        att.Name,
				MimeType:    cls.MimeType,
				PreviewKind: cls.PreviewKind,
				Language:    cls.Language,
				SizeBytes:   res.sizeBytes,
				Offset:      offset,
				Limit:       limit,
				Truncated:   offset > 0,
				HasMore:     false,
				NextOffset:  res.sizeBytes,
				Content:     "",
			})
			return
		}
		rawChunk, rErr := s.readAttachmentRange(res, offset, limit)
		if rErr != nil {
			writeErr(w, http.StatusBadGateway, "读取附件内容失败: "+rErr.Error())
			return
		}
		hasMoreRaw := offset+int64(len(rawChunk)) < res.sizeBytes
		decoded, consumed, replaced := protocol.DecodeUTF8Safe(rawChunk, hasMoreRaw)
		nextOff := offset + int64(consumed)
		hasMore := nextOff < res.sizeBytes
		truncated := offset > 0 || hasMore

		w.Header().Set("Cache-Control", "private, max-age=300")
		writeJSON(w, http.StatusOK, model.AttachmentTextContent{
			ID:                  att.ID,
			Name:                att.Name,
			MimeType:            cls.MimeType,
			PreviewKind:         cls.PreviewKind,
			Language:            cls.Language,
			SizeBytes:           res.sizeBytes,
			Offset:              offset,
			Limit:               limit,
			ReturnedBytes:       int64(consumed),
			Truncated:           truncated,
			HasMore:             hasMore,
			NextOffset:          nextOff,
			InvalidUTF8Replaced: replaced,
			Content:             decoded,
		})
		return
	}

	// Raw / Range stream mode
	dispType := "inline"
	if download {
		dispType = "attachment"
	}
	safeHeaderName := sanitizeHeaderFilename(att.Name)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, dispType, safeHeaderName))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=300")

	rangeHdr := strings.TrimSpace(r.Header.Get("Range"))
	if res.sizeBytes > MaxBinaryStreamBytes && rangeHdr == "" {
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("附件体积（%d MB）超过直接流式上限（%d MB）", res.sizeBytes/(1024*1024), MaxBinaryStreamBytes/(1024*1024)))
		return
	}

	// Local disk file path (fast zero-buffer streaming + full RFC7233 Range via http.ServeContent)
	if res.localPath != "" {
		// For direct text preview without Range/download, cap text size and UTF-8 sanitize with X-Attachment-Truncated
		if cls.IsText && rangeHdr == "" && !download {
			limit := parseNonNegInt64(r.URL.Query().Get("limit"), DefaultTextPreviewBytes)
			if limit < 1024 {
				limit = 1024
			}
			if limit > MaxTextPreviewBytes {
				limit = MaxTextPreviewBytes
			}
			rawChunk, rErr := s.readAttachmentRange(res, 0, limit)
			if rErr != nil {
				writeErr(w, http.StatusInternalServerError, "读取文本附件失败")
				return
			}
			hasMoreRaw := int64(len(rawChunk)) < res.sizeBytes
			decoded, consumed, replaced := protocol.DecodeUTF8Safe(rawChunk, hasMoreRaw)
			truncated := int64(consumed) < res.sizeBytes
			w.Header().Set("Content-Type", cls.MimeType)
			w.Header().Set("X-Attachment-Truncated", strconv.FormatBool(truncated))
			if replaced {
				w.Header().Set("X-Attachment-Invalid-UTF8-Replaced", "true")
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, decoded)
			return
		}

		f, err := os.Open(res.localPath)
		if err != nil {
			writeErr(w, http.StatusNotFound, "attachment file missing")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", cls.MimeType)
		w.Header().Set("X-Attachment-Truncated", "false")
		http.ServeContent(w, r, safeHeaderName, res.modTime, f)
		return
	}

	// Remote node workspace file over WS RPC (bounded + Range aware)
	start := int64(0)
	end := res.sizeBytes - 1
	isPartial := false
	if rangeHdr != "" {
		sOff, eOff, okRange := parseSingleByteRange(rangeHdr, res.sizeBytes)
		if !okRange {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", res.sizeBytes))
			writeErr(w, http.StatusRequestedRangeNotSatisfiable, "invalid byte range")
			return
		}
		start, end, isPartial = sOff, eOff, true
	}
	wantLen := end - start + 1
	if wantLen < 0 {
		wantLen = 0
	}
	if cls.IsText && !isPartial && !download && wantLen > DefaultTextPreviewBytes {
		wantLen = DefaultTextPreviewBytes
	}
	if wantLen > MaxRemoteNodeReadBytes {
		if !isPartial {
			writeErr(w, http.StatusRequestEntityTooLarge, "远端节点单次流式传输超限，请使用 Range 分段读取")
			return
		}
		wantLen = MaxRemoteNodeReadBytes
		end = start + wantLen - 1
	}

	rawChunk, rErr := s.readAttachmentRange(res, start, wantLen)
	if rErr != nil {
		writeErr(w, http.StatusBadGateway, "从节点读取文件失败: "+rErr.Error())
		return
	}

	if cls.IsText && !isPartial && !download {
		hasMoreRaw := start+int64(len(rawChunk)) < res.sizeBytes
		decoded, consumed, replaced := protocol.DecodeUTF8Safe(rawChunk, hasMoreRaw)
		truncated := int64(consumed) < res.sizeBytes
		w.Header().Set("Content-Type", cls.MimeType)
		w.Header().Set("X-Attachment-Truncated", strconv.FormatBool(truncated))
		if replaced {
			w.Header().Set("X-Attachment-Invalid-UTF8-Replaced", "true")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, decoded)
		return
	}

	w.Header().Set("Content-Type", cls.MimeType)
	if isPartial {
		actualEnd := start + int64(len(rawChunk)) - 1
		if len(rawChunk) == 0 {
			actualEnd = start
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, actualEnd, res.sizeBytes))
		w.Header().Set("Content-Length", strconv.Itoa(len(rawChunk)))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(rawChunk)))
		w.WriteHeader(http.StatusOK)
	}
	_, _ = w.Write(rawChunk)
}

type attachmentBacking struct {
	att       model.Attachment
	localPath string
	remote    bool
	sizeBytes int64
	modTime   time.Time
	mimeHint  string
	sample    []byte
	etag      string
	sha256Hex string
}

func (s *Server) loadAndAuthorizeAttachment(w http.ResponseWriter, r *http.Request) (model.Attachment, bool) {
	attID := strings.TrimSpace(r.PathValue("id"))
	if !isSafeAttachmentID(attID) {
		writeErr(w, http.StatusBadRequest, "invalid attachment id")
		return model.Attachment{}, false
	}
	att, err := s.store.GetAttachment(attID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "attachment not found")
		return model.Attachment{}, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return model.Attachment{}, false
	}
	// Optional explicit scope guard: if caller asserts task_id/subtask_id and attachment belongs to another task, reject
	if qTask := strings.TrimSpace(r.URL.Query().Get("task_id")); qTask != "" && att.TaskID != "" && qTask != att.TaskID {
		writeErr(w, http.StatusForbidden, "attachment does not belong to requested task")
		return model.Attachment{}, false
	}
	if qSub := strings.TrimSpace(r.URL.Query().Get("subtask_id")); qSub != "" && att.SubTaskID != "" && qSub != att.SubTaskID {
		writeErr(w, http.StatusForbidden, "attachment does not belong to requested subtask")
		return model.Attachment{}, false
	}
	return att, true
}

func (s *Server) resolveAttachmentBacking(w http.ResponseWriter, att model.Attachment, computeHash bool) (attachmentBacking, bool) {
	if att.SourceKind == protocol.AttachmentSourceWorkspaceFile {
		// Re-verify workspace root is STILL authorized for this task/subtask/node
		roots := s.authorizedWorkspaceRoots(att.TaskID, att.SubTaskID, att.NodeID)
		if !isRootAuthorized(att.WorkspaceRoot, roots) {
			writeErr(w, http.StatusForbidden, "附件所属工作区不在当前任务/会话授权范围内")
			return attachmentBacking{}, false
		}
		rf, info, err := protocol.ResolveContainedFile(att.WorkspaceRoot, att.RelPath)
		if err == nil {
			sample := readFileHead(rf, 512)
			etag, hashHex := buildFileETag(rf, info, computeHash)
			return attachmentBacking{
				att:       att,
				localPath: rf,
				sizeBytes: info.Size(),
				modTime:   info.ModTime(),
				mimeHint:  att.MimeType,
				sample:    sample,
				etag:      etag,
				sha256Hex: hashHex,
			}, true
		}
		if errors.Is(err, protocol.ErrPathOutOfScope) || errors.Is(err, protocol.ErrPathNotRegular) {
			writeErr(w, http.StatusForbidden, "检测到路径越界或符号链接逃逸，已拦截访问")
			return attachmentBacking{}, false
		}
		// Fallback to remote online daemon if workspace lives on that node
		if att.NodeID != "" && s.hub.IsNodeOnline(att.NodeID) {
			resp, rErr := s.hub.RequestNodeFileRead(att.NodeID, protocol.NodeFileReadReqPayload{
				WorkspaceRoot: att.WorkspaceRoot,
				RelPath:       att.RelPath,
				MetaOnly:      true,
			}, 6*time.Second)
			if rErr != nil {
				code := resp.StatusCode
				if code == 0 {
					code = http.StatusBadGateway
				}
				writeErr(w, code, rErr.Error())
				return attachmentBacking{}, false
			}
			etag := fmt.Sprintf(`"%d-%d"`, resp.SizeBytes, resp.ModTime)
			if resp.SHA256 != "" {
				etag = `"` + resp.SHA256[:16] + `"`
			}
			return attachmentBacking{
				att:       att,
				remote:    true,
				sizeBytes: resp.SizeBytes,
				modTime:   time.Unix(resp.ModTime, 0),
				mimeHint:  firstNonEmptyStr(resp.MimeType, att.MimeType),
				etag:      etag,
				sha256Hex: resp.SHA256,
			}, true
		}
		if errors.Is(err, protocol.ErrPathNotFound) {
			writeErr(w, http.StatusNotFound, "attachment file not found")
			return attachmentBacking{}, false
		}
		writeErr(w, http.StatusConflict, "目标节点离线，暂无法读取工作区文件")
		return attachmentBacking{}, false
	}

	// Managed server storage (uploads/ or runs/ or tasks/) strictly contained inside s.artifactsDir
	rf, info, err := protocol.ResolveContainedFile(s.artifactsDir, att.RelPath)
	if err != nil {
		if errors.Is(err, protocol.ErrPathNotFound) {
			writeErr(w, http.StatusNotFound, "attachment file missing")
			return attachmentBacking{}, false
		}
		writeErr(w, http.StatusForbidden, "检测到非法附件路径或符号链接逃逸，已拦截访问")
		return attachmentBacking{}, false
	}
	sample := readFileHead(rf, 512)
	etag, hashHex := buildFileETag(rf, info, computeHash)
	return attachmentBacking{
		att:       att,
		localPath: rf,
		sizeBytes: info.Size(),
		modTime:   info.ModTime(),
		mimeHint:  att.MimeType,
		sample:    sample,
		etag:      etag,
		sha256Hex: hashHex,
	}, true
}

func (s *Server) readAttachmentRange(res attachmentBacking, offset, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, nil
	}
	if res.localPath != "" {
		f, err := os.Open(res.localPath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if offset > 0 {
			if _, err := f.Seek(offset, io.SeekStart); err != nil {
				return nil, err
			}
		}
		return io.ReadAll(io.LimitReader(f, limit))
	}
	resp, err := s.hub.RequestNodeFileRead(res.att.NodeID, protocol.NodeFileReadReqPayload{
		WorkspaceRoot: res.att.WorkspaceRoot,
		RelPath:       res.att.RelPath,
		MetaOnly:      false,
		Offset:        offset,
		Limit:         limit,
	}, 12*time.Second)
	if err != nil {
		return nil, err
	}
	if resp.DataB64 == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(resp.DataB64)
}

func (s *Server) authorizedWorkspaceRoots(taskID, subTaskID, nodeID string) []string {
	seen := map[string]bool{}
	var roots []string
	addRoot := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || p == "/" {
			return
		}
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}

	if subTaskID != "" {
		if st, err := s.store.GetSubTask(subTaskID); err == nil {
			addRoot(st.WorkingDir)
			if nodeID == "" {
				nodeID = st.NodeID
			}
			if taskID == "" {
				taskID = st.TaskID
			}
		}
	}
	if taskID != "" {
		if tk, err := s.store.GetTask(taskID); err == nil {
			addRoot(tk.ProjectPath)
			for _, st := range tk.SubTasks {
				addRoot(st.WorkingDir)
				if nodeID == "" && st.NodeID != "" {
					nodeID = st.NodeID
				}
			}
		}
	}
	if nodeID != "" {
		if n, err := s.store.GetNode(nodeID); err == nil {
			addRoot(n.SandboxRoot)
		}
		for _, proj := range s.hub.GetNodeProjects(nodeID) {
			addRoot(proj.Path)
			for _, pp := range proj.Paths {
				addRoot(pp)
			}
		}
	}
	return roots
}

func isRootAuthorized(root string, authorizedRoots []string) bool {
	root = strings.TrimSpace(root)
	if root == "" || len(authorizedRoots) == 0 {
		return false
	}
	cleanTarget := filepath.Clean(root)
	realTarget, _ := filepath.EvalSymlinks(cleanTarget)
	for _, ar := range authorizedRoots {
		cleanAr := filepath.Clean(ar)
		if cleanAr == cleanTarget {
			return true
		}
		if realTarget != "" {
			if realAr, err := filepath.EvalSymlinks(cleanAr); err == nil && realAr == realTarget {
				return true
			}
		}
	}
	return false
}

func matchLexicalWithinRoots(rawPath string, roots []string) (string, string, bool) {
	p := strings.TrimSpace(rawPath)
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		p = p[len("file://"):]
	}
	if idx := strings.Index(p, "#"); idx > 0 {
		p = p[:idx]
	}
	if p == "" {
		return "", "", false
	}
	for _, r := range roots {
		cleanRoot := filepath.Clean(r)
		if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
			rel, err := filepath.Rel(cleanRoot, filepath.Clean(p))
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				continue
			}
			validRel, vErr := protocol.ValidateCleanRelPath(filepath.ToSlash(rel))
			if vErr == nil {
				return cleanRoot, validRel, true
			}
		} else {
			validRel, vErr := protocol.ValidateCleanRelPath(p)
			if vErr == nil {
				return cleanRoot, validRel, true
			}
		}
	}
	return "", "", false
}

// ensureThreadMessageAttachments backfills attachment_id & structured attachment metadata for legacy artifact messages.
func (s *Server) ensureThreadMessageAttachments(msgs []model.ThreadMessage) {
	for i := range msgs {
		m := &msgs[i]
		if m.MsgType != "artifact" || !strings.Contains(m.Content, "|") {
			continue
		}
		if m.AttachmentID != "" && len(m.Attachments) > 0 {
			continue
		}
		parts := strings.SplitN(m.Content, "|", 2)
		name := strings.TrimSpace(parts[0])
		artURL := strings.TrimSpace(parts[1])
		if m.AttachmentID != "" {
			if att, err := s.store.GetAttachment(m.AttachmentID); err == nil {
				m.Attachments = []model.Attachment{att}
				continue
			}
		}
		if att, ok := s.ensureArtifactAttachment(artURL, name, "", m.TaskID, m.SubTaskID, "", m.NodeID, m.CreatedAt); ok {
			m.AttachmentID = att.ID
			m.Attachments = []model.Attachment{att}
		}
	}
}

// ensureRunArtifactAttachments backfills attachment_id & size_bytes for legacy run artifacts.
func (s *Server) ensureRunArtifactAttachments(runs []model.Run, taskID string) {
	for i := range runs {
		r := &runs[i]
		for j := range r.Artifacts {
			a := &r.Artifacts[j]
			if a.Expired || a.URL == "" {
				continue
			}
			if a.AttachmentID != "" && a.SizeBytes > 0 {
				continue
			}
			if a.AttachmentID != "" {
				if att, err := s.store.GetAttachment(a.AttachmentID); err == nil {
					a.SizeBytes = att.SizeBytes
					continue
				}
			}
			if att, ok := s.ensureArtifactAttachment(a.URL, a.Name, a.MimeType, taskID, r.SubTaskID, r.ID, r.NodeID, a.CapturedAt); ok {
				a.AttachmentID = att.ID
				if a.SizeBytes == 0 {
					a.SizeBytes = att.SizeBytes
				}
			}
		}
	}
}

func (s *Server) ensureArtifactAttachment(artURL, name, mimeHint, taskID, subTaskID, runID, nodeID string, createdAt int64) (model.Attachment, bool) {
	artURL = strings.TrimSpace(artURL)
	if artURL == "" {
		return model.Attachment{}, false
	}
	if existing, err := s.store.GetAttachmentByURL(artURL); err == nil {
		return existing, true
	}
	if !strings.HasPrefix(artURL, "/artifacts/") {
		return model.Attachment{}, false
	}
	relPath := strings.TrimPrefix(artURL, "/artifacts/")
	if idx := strings.Index(relPath, "?"); idx >= 0 {
		relPath = relPath[:idx]
	}
	cleanRel, err := protocol.ValidateCleanRelPath(relPath)
	if err != nil {
		return model.Attachment{}, false
	}
	rf, info, err := protocol.ResolveContainedFile(s.artifactsDir, cleanRel)
	if err != nil {
		return model.Attachment{}, false
	}
	if name == "" {
		name = filepath.Base(cleanRel)
	}
	cls := protocol.ClassifyAttachment(name, mimeHint, readFileHead(rf, 512))
	attID := "att_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	srcKind := protocol.AttachmentSourceRunArtifact
	if strings.HasPrefix(cleanRel, "uploads/") {
		srcKind = protocol.AttachmentSourceUpload
	}
	saved, err := s.store.SaveAttachment(model.Attachment{
		ID:          attID,
		Name:        name,
		MimeType:    cls.MimeType,
		SizeBytes:   info.Size(),
		RelPath:     cleanRel,
		URL:         "/artifacts/" + cleanRel,
		SourceKind:  srcKind,
		PreviewKind: cls.PreviewKind,
		TaskID:      taskID,
		SubTaskID:   subTaskID,
		RunID:       runID,
		NodeID:      nodeID,
		CreatedAt:   createdAt,
	})
	if err != nil {
		return model.Attachment{}, false
	}
	return saved, true
}

// handleNodeDownloadAttachment allows an authenticated daemon node (using its node token) to download an attachment.
func (s *Server) handleNodeDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if _, err := s.store.AuthenticateNode(token); err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized node token")
		return
	}
	attID := strings.TrimSpace(r.PathValue("id"))
	if !isSafeAttachmentID(attID) {
		writeErr(w, http.StatusBadRequest, "invalid attachment id")
		return
	}
	att, err := s.store.GetAttachment(attID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "attachment not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	fullPath, _, err := protocol.ResolveContainedFile(s.artifactsDir, att.RelPath)
	if err != nil {
		if errors.Is(err, protocol.ErrPathNotFound) {
			writeErr(w, http.StatusNotFound, "attachment file missing")
			return
		}
		writeErr(w, http.StatusForbidden, "invalid attachment path")
		return
	}
	w.Header().Set("Content-Type", att.MimeType)
	http.ServeFile(w, r, fullPath)
}

func (s *Server) resolveAttachments(ids []string, inline []model.Attachment) []model.Attachment {
	var out []model.Attachment
	seen := map[string]bool{}
	if len(ids) > 0 {
		if resolved, err := s.store.ListAttachmentsByIDs(ids); err == nil {
			for _, a := range resolved {
				if len(out) >= MaxAttachmentsSend {
					break
				}
				if !seen[a.ID] {
					seen[a.ID] = true
					out = append(out, a)
				}
			}
		}
	}
	for _, a := range inline {
		if len(out) >= MaxAttachmentsSend {
			break
		}
		if a.ID != "" {
			if seen[a.ID] {
				continue
			}
			if stored, err := s.store.GetAttachment(a.ID); err == nil {
				seen[stored.ID] = true
				out = append(out, stored)
				continue
			}
		}
		if a.URL != "" {
			if a.ID != "" {
				seen[a.ID] = true
			}
			out = append(out, a)
		}
	}
	return out
}

func (s *Server) maybeCleanupExpiredAttachments() {
	attCleanupMu.Lock()
	if time.Since(lastAttCleanup) < time.Hour {
		attCleanupMu.Unlock()
		return
	}
	lastAttCleanup = time.Now()
	attCleanupMu.Unlock()

	cutoff := time.Now().Add(-AttachmentTTL).Unix()
	if relPaths, err := s.store.DeleteExpiredAttachments(cutoff); err == nil {
		for _, rp := range relPaths {
			if full, _, err := protocol.ResolveContainedFile(s.artifactsDir, rp); err == nil {
				_ = os.Remove(full)
			}
		}
	}
}

func readFileHead(path string, n int) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, n)
	readN, _ := f.Read(buf)
	if readN <= 0 {
		return nil
	}
	return buf[:readN]
}

func buildFileETag(path string, info os.FileInfo, computeHash bool) (string, string) {
	if computeHash && info.Size() <= 4*1024*1024 {
		if f, err := os.Open(path); err == nil {
			defer f.Close()
			h := sha256.New()
			if _, cErr := io.Copy(h, f); cErr == nil {
				hexStr := hex.EncodeToString(h.Sum(nil))
				return `"` + hexStr[:16] + `"`, hexStr
			}
		}
	}
	return fmt.Sprintf(`"%d-%d"`, info.Size(), info.ModTime().UnixNano()), ""
}

func parseNonNegInt64(raw string, def int64) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return def
	}
	return v
}

func parseSingleByteRange(hdr string, total int64) (int64, int64, bool) {
	if total <= 0 || !strings.HasPrefix(hdr, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(hdr, "bytes="))
	if strings.Contains(spec, ",") {
		spec = strings.TrimSpace(strings.SplitN(spec, ",", 2)[0])
	}
	dash := strings.Index(spec, "-")
	if dash < 0 {
		return 0, 0, false
	}
	startStr := strings.TrimSpace(spec[:dash])
	endStr := strings.TrimSpace(spec[dash+1:])
	if startStr == "" {
		// Suffix range: bytes=-N
		suffixLen, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || suffixLen <= 0 {
			return 0, 0, false
		}
		if suffixLen > total {
			suffixLen = total
		}
		return total - suffixLen, total - 1, true
	}
	start, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false
	}
	if endStr == "" {
		return start, total - 1, true
	}
	end, err := strconv.ParseInt(endStr, 10, 64)
	if err != nil || end < start {
		return 0, 0, false
	}
	if end >= total {
		end = total - 1
	}
	return start, end, true
}

func sanitizeHeaderFilename(name string) string {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == "/" {
		return "attachment"
	}
	var b strings.Builder
	for _, r := range name {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
