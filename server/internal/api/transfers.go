package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type nodeHandler func(http.ResponseWriter, *http.Request, model.Node)

func (s *Server) withTransferNode(fn nodeHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(r.Header.Get("Authorization"))
		if token == "" {
			token = r.URL.Query().Get("token")
		} else if !strings.HasPrefix(token, "Bearer ") {
			writeErr(w, 401, "invalid authorization")
			return
		} else {
			token = strings.TrimSpace(strings.TrimPrefix(token, "Bearer "))
		}
		node, err := s.store.AuthenticateNode(token)
		if err != nil {
			writeErr(w, 401, "unauthorized node")
			return
		}
		p := authPrincipal{allowedNodes: map[string]bool{node.ID: true}}
		fn(w, r.WithContext(withAuthPrincipal(r.Context(), p)), node)
	}
}

func (s *Server) registerTransferRoutes() {
	for _, pattern := range []string{"GET %s", "POST %s", "GET %s/{id}/download", "DELETE %s/{id}"} {
		s.mux.HandleFunc(strings.Replace(pattern, "%s", "/api/v1/transfers", 1), func(w http.ResponseWriter, r *http.Request) { s.transfer(w, r, model.Node{}) })
		s.mux.HandleFunc(strings.Replace(pattern, "%s", "/api/v1/node/transfers", 1), s.withTransferNode(s.transfer))
	}
	s.mux.HandleFunc("GET /api/v1/node/clipboard", s.withTransferNode(func(w http.ResponseWriter, r *http.Request, _ model.Node) { s.handleListClipboard(w, r) }))
	s.mux.HandleFunc("POST /api/v1/node/clipboard", s.withTransferNode(func(w http.ResponseWriter, r *http.Request, n model.Node) {
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		var push protocol.ClipboardPushPayload
		if !decodeClipboardRequest(w, r, &push, false) {
			return
		}
		push.SourceDevice, push.SourceNodeID, push.SourceName = "mac", n.ID, n.Name
		item, dedup, err := s.hub.IngestClipboard(push)
		if err != nil {
			writeClipboardIngestError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"item": item, "deduped": dedup})
	}))
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request, node model.Node) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "POST" {
		s.uploadTransfer(w, r, node.ID)
		return
	}
	p := principalFromRequest(r)
	id := r.PathValue("id")
	if id == "" {
		n := r.URL.Query().Get("node_id")
		if n != "" && !p.canAccessNode(n) {
			writeErr(w, 403, "forbidden")
			return
		}
		allowed := p.allowedNodes
		if n != "" {
			allowed = map[string]bool{n: true}
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		items, err := s.store.ListAllowedFileTransfers(allowed, limit)
		if err != nil {
			writeErr(w, 500, "history unavailable")
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
		return
	}
	if r.Method == "DELETE" {
		s.transferMu.Lock()
		defer s.transferMu.Unlock()
	}
	t, path, ok := s.lookupTransfer(w, r, id)
	if !ok {
		return
	}
	if r.Method == "DELETE" {
		path, err := s.store.DeleteFileTransfer(id)
		if err != nil {
			writeErr(w, 500, "delete failed")
			return
		}
		err = s.removeTransfer(path)
		if s.hub != nil {
			s.hub.BroadcastEvent(protocol.EventTransferDeleted, t.NodeID, "", "", "", map[string]string{"id": id, "node_id": t.NodeID})
		}
		if err != nil {
			writeErr(w, 500, "disk cleanup failed")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if !t.CloudReady || t.ExpiresAt <= time.Now().UnixMilli() || !s.safeTransfer(path) {
		http.NotFound(w, r)
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(t.Filename))
	w.Header().Set("Content-Type", t.MimeType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path)
}

func (s *Server) lookupTransfer(w http.ResponseWriter, r *http.Request, id string) (protocol.TransferItem, string, bool) {
	t, path, err := s.store.GetFileTransfer(id)
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "transfer not found")
	case err != nil:
		writeErr(w, 500, "transfer unavailable")
	case !principalFromRequest(r).canAccessNode(t.NodeID):
		writeErr(w, 403, "forbidden")
	default:
		return t, path, true
	}
	return t, "", false
}

func (s *Server) transferDir() string { return filepath.Join(s.artifactsDir, "transfers") }

func (s *Server) safeTransfer(path string) bool {
	info, err := os.Lstat(s.transferDir())
	return err == nil && info.IsDir() && filepath.Dir(path) == s.transferDir() && filepath.Clean(path) == path
}

func (s *Server) removeTransfer(path string) error {
	if path == "" {
		return nil
	}
	if !s.safeTransfer(path) {
		return errors.New("unsafe transfer path")
	}
	if err := os.Remove(path); !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Server) uploadTransfer(w http.ResponseWriter, r *http.Request, node string) {
	var t protocol.TransferItem
	var tmp *os.File
	var attach string
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if node != "" && typ == "application/json" {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		decoder := json.NewDecoder(r.Body)
		if decoder.Decode(&t) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF || t == (protocol.TransferItem{}) {
			writeErr(w, 400, "invalid metadata")
			return
		}
		t.NodeID = node
		t.CloudReady = false
		t.DownloadURL = ""
		if t.SizeBytes < 0 || t.SizeBytes > s.transferLimit {
			writeErr(w, 413, "invalid size")
			return
		}
	} else {
		dir := s.transferDir()
		if os.MkdirAll(dir, 0700) != nil || !s.safeTransfer(filepath.Join(dir, "check")) {
			writeErr(w, 500, "storage unavailable")
			return
		}
		var err error
		tmp, err = os.CreateTemp(dir, ".upload-*")
		if err != nil {
			writeErr(w, 500, "storage unavailable")
			return
		}
		defer os.Remove(tmp.Name())
		u, err := protocol.ReadTransferUpload(w, r, tmp, s.transferLimit)
		closeErr := tmp.Close()
		if err != nil {
			writeErr(w, protocol.TransferErrorStatus(err), "invalid or oversized upload")
			return
		}
		if closeErr != nil {
			writeErr(w, 500, "write failed")
			return
		}
		f := u.Fields
		t = protocol.TransferItem{NodeID: f["node_id"], Direction: f["direction"], Filename: f["filename"], MimeType: f["mime_type"], SourceDevice: f["source_device"], SizeBytes: u.Size, SHA256: u.Hash}
		t.BatchCount, _ = strconv.Atoi(f["batch_count"])
		if node != "" {
			t.NodeID = node
			attach = f["transfer_id"]
		}
	}
	s.transferMu.Lock()
	defer s.transferMu.Unlock()
	now := time.Now()
	if attach != "" {
		prev, _, ok := s.lookupTransfer(w, r, attach)
		if !ok {
			return
		}
		if prev.CloudReady || prev.ExpiresAt <= now.UnixMilli() || prev.SizeBytes > 0 && prev.SizeBytes != t.SizeBytes || prev.SHA256 != "" && prev.SHA256 != t.SHA256 {
			writeErr(w, 409, "transfer conflict")
			return
		}
		prev.SizeBytes, prev.SHA256 = t.SizeBytes, t.SHA256
		t = prev
	} else {
		if strings.TrimSpace(t.NodeID) == "" {
			writeErr(w, 400, "missing node_id")
			return
		}
		if !principalFromRequest(r).canAccessNode(t.NodeID) {
			writeErr(w, 403, "forbidden")
			return
		}
		if t.ID == "" {
			t.ID = uuid.NewString()
		}
		if t.Direction == "" {
			t.Direction = protocol.TransferDirectionPhoneToMac
			if node != "" {
				t.Direction = protocol.TransferDirectionMacToPhone
			}
		}
		if !protocol.ValidTransferID(t.ID) || (t.LANPath != "" && t.LANPath != "/lan/transfer/files/"+t.ID) || (t.Direction != protocol.TransferDirectionMacToPhone && t.Direction != protocol.TransferDirectionPhoneToMac) {
			writeErr(w, 400, "invalid transfer metadata")
			return
		}
		if t.SourceDevice == "" {
			t.SourceDevice = "android"
			if t.Direction == protocol.TransferDirectionMacToPhone {
				t.SourceDevice = "mac"
			}
		}
		t.Filename = protocol.TransferFilename(t.Filename)
		t.MimeType = protocol.TransferMIME(t.Filename, t.MimeType)
		t.CreatedAt, t.ExpiresAt = now.UnixMilli(), now.Add(protocol.TransferTTL).UnixMilli()
	}
	var path string
	if tmp != nil {
		ext := filepath.Ext(t.Filename)
		if len(ext) > 32 {
			ext = ""
		}
		path = filepath.Join(s.transferDir(), t.ID+ext)
		if err := os.Link(tmp.Name(), path); err != nil {
			if os.IsExist(err) {
				writeErr(w, 409, "file already exists")
			} else {
				writeErr(w, 500, "publish failed")
			}
			return
		}
		t.CloudReady = true
		t.DownloadURL = "/api/v1/transfers/" + t.ID + "/download"
	}
	var err error
	if attach != "" {
		err = s.store.MarkFileTransferCloudReady(t.ID, path, t.SHA256, t.SizeBytes)
	} else {
		err = s.store.CreateFileTransfer(t, path)
	}
	if err != nil {
		_ = s.removeTransfer(path)
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			writeErr(w, 409, "duplicate transfer")
		} else {
			writeErr(w, 500, "transfer persistence failed")
		}
		return
	}
	if s.hub != nil {
		s.hub.BroadcastEvent(protocol.EventTransferCreated, t.NodeID, "", "", "", t)
		if node == "" && t.Direction == protocol.TransferDirectionPhoneToMac {
			payload, _ := json.Marshal(t)
			_ = s.hub.SendToNode(t.NodeID, protocol.WSEnvelope{Type: protocol.MsgTransferIncoming, NodeID: t.NodeID, Payload: payload})
		}
	}
	writeJSON(w, 200, t)
}

func (s *Server) startTransferCleanup() {
	purge := func() {
		s.transferMu.Lock()
		defer s.transferMu.Unlock()
		paths, err := s.store.PurgeExpiredFileTransfers(time.Now().UnixMilli())
		if err != nil {
			log.Print("transfer purge failed")
			return
		}
		for _, path := range paths {
			if s.removeTransfer(path) != nil {
				log.Print("expired transfer removal failed")
			}
		}
	}
	purge()
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.store.Done():
				return
			case <-ticker.C:
				purge()
			}
		}
	}()
}
