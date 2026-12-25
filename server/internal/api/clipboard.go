package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/shared/protocol"
)

func (s *Server) handleListClipboard(w http.ResponseWriter, r *http.Request) {
	limit := protocol.MaxClipboardHistoryItems
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = min(n, limit)
		}
	}
	items, err := s.store.ListClipboardItems(limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "clipboard history unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, protocol.ClipboardListResp{Items: items, Limit: limit})
}

func (s *Server) handlePushClipboard(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024*1024)
	var push protocol.ClipboardPushPayload
	if !decodeClipboardRequest(w, r, &push, false) {
		return
	}
	if push.OpenURL != "" && !principalFromRequest(r).canAccessNode(push.TargetNodeID) {
		writeErr(w, 403, "node unavailable")
		return
	}
	item, deduped, err := s.hub.IngestClipboard(push)
	if err != nil {
		writeClipboardIngestError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"item": item, "deduped": deduped})
}

func decodeClipboardRequest(w http.ResponseWriter, r *http.Request, target any, allowEmpty bool) bool {
	decoder := json.NewDecoder(r.Body)
	err := decoder.Decode(target)
	if allowEmpty && errors.Is(err, io.EOF) {
		return true
	}
	if err == nil {
		err = decoder.Decode(new(json.RawMessage))
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeErr(w, http.StatusRequestEntityTooLarge, "clipboard request body exceeds limit")
	} else {
		writeErr(w, http.StatusBadRequest, "invalid clipboard request body")
	}
	return false
}

func writeClipboardIngestError(w http.ResponseWriter, err error) {
	if errors.Is(err, hub.ErrInvalidClipboard) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeErr(w, http.StatusInternalServerError, "clipboard item could not be stored")
}

func (s *Server) handleDeleteClipboardItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !protocol.IsSafeClipboardID(id) {
		writeErr(w, http.StatusBadRequest, "invalid clipboard id")
		return
	}
	if err := s.hub.DeleteClipboardItem(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "clipboard item not found")
		} else {
			writeErr(w, http.StatusInternalServerError, "clipboard item could not be deleted")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleClearClipboard(w http.ResponseWriter, r *http.Request) {
	if err := s.hub.ClearClipboardItems(); err != nil {
		writeErr(w, http.StatusInternalServerError, "clipboard history could not be cleared")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePullNodeClipboard(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req protocol.ClipboardPullReqPayload
	if !decodeClipboardRequest(w, r, &req, true) {
		return
	}
	nodeID := r.PathValue("id")
	resp, err := s.hub.PullNodeClipboard(r.Context(), nodeID, req.IncludeImage)
	if err != nil {
		switch {
		case errors.Is(err, hub.ErrNodeOffline):
			writeErr(w, http.StatusServiceUnavailable, "clipboard node is offline")
		case errors.Is(err, context.DeadlineExceeded):
			writeErr(w, http.StatusGatewayTimeout, "clipboard pull timed out")
		default:
			writeErr(w, http.StatusBadGateway, "clipboard read failed")
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if resp.Empty {
		writeJSON(w, http.StatusOK, map[string]any{"empty": true, "item": nil})
		return
	}
	if !req.IncludeImage && resp.Kind == protocol.ClipboardKindImage {
		writeErr(w, http.StatusBadGateway, "node returned an image for a text-only clipboard pull")
		return
	}
	push := protocol.ClipboardPushPayload{
		Kind: resp.Kind, Text: resp.Text, MimeType: resp.MimeType, ImageB64: resp.ImageB64,
		Width: resp.Width, Height: resp.Height, SHA256: resp.SHA256,
		SourceDevice: "mac", SourceNodeID: nodeID,
	}
	if node, err := s.store.GetNode(nodeID); err == nil {
		push.SourceName = node.Name
	}
	item, _, err := s.hub.IngestClipboard(push)
	if err != nil {
		writeClipboardIngestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"empty": false, "item": item})
}

func (s *Server) handleNodeDownloadClipboardImage(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if _, err := s.store.AuthenticateNode(token); err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized node token")
		return
	}
	s.serveClipboardImage(w, r, r.PathValue("id"), "")
}

func (s *Server) handleAppDownloadClipboardImage(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id := strings.TrimSuffix(file, filepath.Ext(file))
	s.serveClipboardImage(w, r, id, file)
}

func (s *Server) serveClipboardImage(w http.ResponseWriter, r *http.Request, id, requestedFile string) {
	if !protocol.IsSafeClipboardID(id) {
		writeErr(w, http.StatusBadRequest, "invalid clipboard id")
		return
	}
	item, relPath, err := s.store.GetClipboardItem(id)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "clipboard image not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "clipboard image unavailable")
		return
	}
	if item.Kind != protocol.ClipboardKindImage || relPath == "" ||
		(requestedFile != "" && "clipboard/"+requestedFile != relPath) {
		writeErr(w, http.StatusNotFound, "clipboard image not found")
		return
	}
	fullPath, _, err := protocol.ResolveContainedFile(s.artifactsDir, relPath)
	if err != nil {
		if errors.Is(err, protocol.ErrPathNotFound) {
			writeErr(w, http.StatusNotFound, "clipboard image file not found")
		} else {
			writeErr(w, http.StatusForbidden, "invalid clipboard image path")
		}
		return
	}
	w.Header().Set("Content-Type", item.MimeType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, fullPath)
}
