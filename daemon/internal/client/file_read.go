package client

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	daemonDefaultFileReadLimit = 512 * 1024      // 512 KB
	daemonMaxFileReadLimit     = 8 * 1024 * 1024 // 8 MB per WS message
)

func (d *Daemon) handleNodeFileRead(req protocol.NodeFileReadReqPayload) protocol.NodeFileReadRespPayload {
	var allowedRoots []string
	if d.runner != nil && strings.TrimSpace(d.runner.SandboxRoot) != "" {
		allowedRoots = append(allowedRoots, d.runner.SandboxRoot)
		for _, proj := range macos.ScanLocalProjects(d.runner.SandboxRoot) {
			if strings.TrimSpace(proj.Path) != "" {
				allowedRoots = append(allowedRoots, proj.Path)
			}
			allowedRoots = append(allowedRoots, proj.Paths...)
		}
	}
	return readNodeFileWithinRoots(req, allowedRoots)
}

func readNodeFileWithinRoots(req protocol.NodeFileReadReqPayload, allowedRoots []string) protocol.NodeFileReadRespPayload {
	wsRoot := strings.TrimSpace(req.WorkspaceRoot)
	if wsRoot == "" || len(allowedRoots) == 0 {
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusForbidden,
			Error:      "workspace root is not authorized on this node",
		}
	}
	realReqRoot, err := filepath.EvalSymlinks(filepath.Clean(wsRoot))
	if err != nil {
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusForbidden,
			Error:      "workspace root does not exist or is inaccessible",
		}
	}

	authorized := false
	for _, r := range allowedRoots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		realAllowed, aErr := filepath.EvalSymlinks(filepath.Clean(r))
		if aErr != nil {
			continue
		}
		if realReqRoot == realAllowed {
			authorized = true
			break
		}
		// Also permit subdirectories strictly contained inside an authorized root (e.g. git worktree or repo subfolder)
		if rel, rErr := filepath.Rel(realAllowed, realReqRoot); rErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			authorized = true
			break
		}
	}
	if !authorized {
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusForbidden,
			Error:      "workspace root is outside node authorized projects",
		}
	}

	realFile, info, err := protocol.ResolveContainedFile(realReqRoot, req.RelPath)
	if err != nil {
		if errors.Is(err, protocol.ErrPathNotFound) {
			return protocol.NodeFileReadRespPayload{
				StatusCode: http.StatusNotFound,
				Error:      "file not found",
			}
		}
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusForbidden,
			Error:      "path traversal or symlink escape blocked",
		}
	}

	f, err := os.Open(realFile)
	if err != nil {
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusNotFound,
			Error:      "unable to open file",
		}
	}
	defer f.Close()

	head := make([]byte, 512)
	headN, _ := f.Read(head)
	cls := protocol.ClassifyAttachment(filepath.Base(realFile), "", head[:headN])

	shaHex := ""
	if req.MetaOnly && info.Size() <= 4*1024*1024 {
		if _, sErr := f.Seek(0, io.SeekStart); sErr == nil {
			h := sha256.New()
			if _, cErr := io.Copy(h, f); cErr == nil {
				shaHex = hex.EncodeToString(h.Sum(nil))
			}
		}
	}

	resp := protocol.NodeFileReadRespPayload{
		Name:       filepath.Base(realFile),
		MimeType:   cls.MimeType,
		SizeBytes:  info.Size(),
		ModTime:    info.ModTime().Unix(),
		SHA256:     shaHex,
		StatusCode: http.StatusOK,
	}
	if req.MetaOnly {
		return resp
	}

	offset := req.Offset
	if offset < 0 {
		offset = 0
	}
	limit := req.Limit
	if limit <= 0 {
		limit = daemonDefaultFileReadLimit
	}
	if limit > daemonMaxFileReadLimit {
		limit = daemonMaxFileReadLimit
	}
	if offset >= info.Size() {
		resp.Offset = offset
		resp.NextOffset = info.Size()
		return resp
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusInternalServerError,
			Error:      "seek failed",
		}
	}
	buf, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return protocol.NodeFileReadRespPayload{
			StatusCode: http.StatusInternalServerError,
			Error:      "read failed",
		}
	}
	nextOff := offset + int64(len(buf))
	resp.Offset = offset
	resp.ReturnedBytes = int64(len(buf))
	resp.NextOffset = nextOff
	resp.HasMore = nextOff < info.Size()
	resp.Truncated = offset > 0 || resp.HasMore
	resp.DataB64 = base64.StdEncoding.EncodeToString(buf)
	return resp
}
