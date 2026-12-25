package stream

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/shared/protocol"
)

const DefaultTransferPort = 18914

type ReceivedFileInfo struct {
	protocol.TransferItem
	SavedPath string `json:"saved_path"`
}

type TransferOptions struct {
	NodeID         string
	Token          string
	Directory      string
	OnFileReceived func(ReceivedFileInfo)
	Handoff        func(*TransferServer) error
	OnLocalSend    func(protocol.TransferItem, string) error
	Proxy          http.Handler
}

type sharedLocalFile struct {
	item protocol.TransferItem
	path string
	info os.FileInfo
}

type TransferServer struct {
	opts  TransferOptions
	port  int
	token string
	srv   *http.Server
	mu    sync.Mutex
	files map[string]sharedLocalFile
	order []string
}

func NewTransferServer(opts TransferOptions) (*TransferServer, error) {
	if opts.Directory == "" {
		dir, err := ReceiveDirectory()
		if err != nil {
			return nil, err
		}
		opts.Directory = dir
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", DefaultTransferPort))
	if err != nil {
		ln, err = net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			return nil, err
		}
	}
	s := newTransferHandler(opts, ln.Addr().(*net.TCPAddr).Port)
	go s.srv.Serve(ln)
	return s, nil
}

func (s *TransferServer) Port() int { return s.port }

func (s *TransferServer) Token() string { return s.token }

func (s *TransferServer) Close() error { return s.srv.Close() }

func newTransferHandler(opts TransferOptions, port int) *TransferServer {
	if opts.Token == "" {
		opts.Token = rand.Text()
	}
	s := &TransferServer{opts: opts, port: port, token: opts.Token, files: make(map[string]sharedLocalFile)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lan/transfer/ping", func(w http.ResponseWriter, r *http.Request) {
		transferJSON(w, map[string]any{"ok": true, "port": s.port})
	})
	mux.HandleFunc("POST /lan/transfer/upload", s.upload)
	mux.HandleFunc("GET /lan/transfer/files/{id}", s.download)
	mux.HandleFunc("POST /local/send", s.send)
	mux.HandleFunc("GET /local/skydive", func(w http.ResponseWriter, r *http.Request) {
		transferJSON(w, map[string]string{"engine": defaultEngine()})
	})
	mux.HandleFunc("POST /local/skydive", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Engine string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&req) != nil || selectEngine(req.Engine) != nil {
			http.Error(w, "engine unavailable", 400)
			return
		}
		transferJSON(w, map[string]string{"engine": req.Engine})
	})
	if opts.Handoff != nil {
		mux.HandleFunc("POST /local/handoff-to-phone", func(w http.ResponseWriter, r *http.Request) {
			if opts.Handoff(s) != nil {
				http.Error(w, "handoff failed", 502)
				return
			}
			transferJSON(w, map[string]bool{"ok": true})
		})
	}
	for _, route := range []string{"GET /local/transfers", "GET /local/clipboard", "POST /local/clipboard"} {
		if opts.Proxy != nil {
			mux.Handle(route, opts.Proxy)
		}
	}
	s.srv = &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Minute, WriteTimeout: 31 * time.Minute, IdleTimeout: 60 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Visor-Token")
		if token == "" {
			token = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/lan/transfer/") {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil || !net.ParseIP(host).IsLoopback() {
				http.Error(w, "localhost only", 403)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})}
	return s
}

func transferJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func ReceiveDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Downloads", "Visor"), nil
}

// Publish only complete files. A hard link is atomic and never overwrites a collision.
func saveReceived(dir string, write func(io.Writer) (protocol.TransferItem, error)) (ReceivedFileInfo, error) {
	var result ReceivedFileInfo
	if err := os.MkdirAll(dir, 0700); err != nil {
		return result, err
	}
	f, err := os.CreateTemp(dir, ".visor-*.part")
	if err != nil {
		return result, err
	}
	defer os.Remove(f.Name())
	item, err := write(f)
	closeErr := f.Close()
	if err != nil {
		return result, err
	}
	if closeErr != nil {
		return result, closeErr
	}
	name := protocol.TransferFilename(item.Filename)
	ext := filepath.Ext(name)
	for i := 0; i < 10000; i++ {
		candidate := name
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		path := filepath.Join(dir, candidate)
		if err = os.Link(f.Name(), path); os.IsExist(err) {
			continue
		}
		if err != nil {
			return result, err
		}
		item.Filename = candidate
		return ReceivedFileInfo{item, path}, nil
	}
	return result, errors.New("too many filename collisions")
}

func SaveCloudTransfer(dir string, item protocol.TransferItem, src io.Reader) (ReceivedFileInfo, error) {
	return saveReceived(dir, func(dst io.Writer) (protocol.TransferItem, error) {
		size, hash, err := protocol.CopyTransfer(dst, src, protocol.MaxTransferFileBytes)
		if err != nil {
			return item, err
		}
		if size != item.SizeBytes || item.SHA256 != "" && !strings.EqualFold(hash, item.SHA256) {
			return item, errors.New("transfer integrity check failed")
		}
		item.SHA256 = hash
		return item, nil
	})
}

func (s *TransferServer) upload(w http.ResponseWriter, r *http.Request) {
	info, err := saveReceived(s.opts.Directory, func(dst io.Writer) (protocol.TransferItem, error) {
		u, err := protocol.ReadTransferUpload(w, r, dst, protocol.MaxTransferFileBytes)
		if err != nil {
			return protocol.TransferItem{}, err
		}
		n := protocol.TransferFilename(u.Fields["filename"])
		count, _ := strconv.Atoi(u.Fields["batch_count"])
		now := time.Now()
		return protocol.TransferItem{ID: uuid.NewString(), NodeID: s.opts.NodeID, Direction: protocol.TransferDirectionPhoneToMac, Filename: n, MimeType: protocol.TransferMIME(n, u.Fields["mime_type"]), SizeBytes: u.Size, SHA256: u.Hash, SourceDevice: "android", BatchCount: count, CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(protocol.TransferTTL).UnixMilli()}, nil
	})
	if err != nil {
		http.Error(w, "upload failed", protocol.TransferErrorStatus(err))
		return
	}
	if s.opts.OnFileReceived != nil {
		s.opts.OnFileReceived(info)
	}
	transferJSON(w, info)
}

func (s *TransferServer) remember(file sharedLocalFile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.order) > 0 && (len(s.order) >= 100 || s.files[s.order[0]].item.ExpiresAt <= time.Now().UnixMilli()) {
		delete(s.files, s.order[0])
		s.order = s.order[1:]
	}
	s.files[file.item.ID] = file
	s.order = append(s.order, file.item.ID)
}

func (s *TransferServer) download(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	file, ok := s.files[r.PathValue("id")]
	s.mu.Unlock()
	if !ok || file.item.ExpiresAt <= time.Now().UnixMilli() {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file.path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(st, file.info) || st.Size() != file.item.SizeBytes || !st.ModTime().Equal(file.info.ModTime()) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(file.item.Filename))
	w.Header().Set("Content-Type", file.item.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Serve the verified descriptor so a path swap can't redirect the download.
	http.ServeContent(w, r, file.item.Filename, st.ModTime(), f)
}

func (s *TransferServer) share(path string) (protocol.TransferItem, error) {
	var item protocol.TransferItem
	if !filepath.IsAbs(path) {
		return item, errors.New("需要绝对路径")
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return item, errors.New("文件不存在或不是普通文件，请先压缩文件夹")
	}
	if st.Size() > protocol.MaxTransferFileBytes {
		return item, errors.New("文件超过 200 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return item, errors.New("无法打开文件")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return item, errors.New("文件已变化")
	}
	var head [512]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return item, errors.New("无法读取文件")
	}
	name := filepath.Base(path)
	typ := protocol.TransferMIME(name, "")
	if typ == "application/octet-stream" && n > 0 {
		typ = http.DetectContentType(head[:n])
	}
	now := time.Now()
	id := uuid.NewString()
	item = protocol.TransferItem{ID: id, NodeID: s.opts.NodeID, Direction: protocol.TransferDirectionMacToPhone, Filename: name, MimeType: typ, SizeBytes: st.Size(), SourceDevice: "mac", LANPath: "/lan/transfer/files/" + id, CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(protocol.TransferTTL).UnixMilli()}
	s.remember(sharedLocalFile{item, path, st})
	if s.opts.OnLocalSend != nil {
		return item, s.opts.OnLocalSend(item, path)
	}
	return item, nil
}

func (s *TransferServer) send(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req) != nil || len(req.Paths) == 0 || len(req.Paths) > 100 {
		http.Error(w, "请选择 1 至 100 个文件", 400)
		return
	}
	items := []protocol.TransferItem{}
	errs := []string{}
	for _, p := range req.Paths {
		item, err := s.share(p)
		if err != nil {
			errs = append(errs, filepath.Base(p)+" · "+err.Error())
			continue
		}
		items = append(items, item)
	}
	transferJSON(w, map[string]any{"items": items, "errors": errs})
}

func (s *TransferServer) ShareSelection(paths []string) error {
	if len(paths) > 100 {
		return errors.New("too many files")
	}
	var result error
	for _, path := range paths {
		if _, err := s.share(path); err != nil {
			result = err
		}
	}
	return result
}
