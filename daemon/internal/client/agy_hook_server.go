package client

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/imchao9/visor/daemon/internal/macos"
)

func agyHookHandler(token string, record func(macos.AgyHookEvent) bool, changed func()) http.Handler {
	expected := []byte("Bearer " + token)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hook/antigravity", func(w http.ResponseWriter, req *http.Request) {
		host, _, _ := net.SplitHostPort(req.RemoteAddr)
		if !net.ParseIP(host).IsLoopback() || subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), expected) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ev, err := macos.ParseAgyHookEvent(req.Header.Get("X-Visor-Hook-Event"), body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if record(ev) && changed != nil {
			changed()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func startAgyHookServer(home string, changed func()) (func(), error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		listener.Close()
		return nil, err
	}
	token := hex.EncodeToString(secret[:])
	config := filepath.Join(home, ".gemini", "config", "hooks.json")
	base := filepath.Join(home, ".visor")
	endpoint := filepath.Join(base, "agy-hook-endpoint.env")
	script := filepath.Join(base, "hooks", "antigravity-hook.sh")
	if err := macos.InstallAgyHooks(config, script, endpoint); err != nil {
		listener.Close()
		return nil, err
	}
	data := fmt.Sprintf("VISOR_AGY_HOOK_PORT=%d\nVISOR_AGY_HOOK_TOKEN=%s\n", listener.Addr().(*net.TCPAddr).Port, token)
	if err := macos.WriteAgyPrivateFile(endpoint, []byte(data), 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	server := &http.Server{
		Handler:           agyHookHandler(token, macos.RecordAgyHookEvent, changed),
		ReadHeaderTimeout: time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: time.Second,
		MaxHeaderBytes: 8192,
	}
	go func() { _ = server.Serve(listener) }()
	return func() {
		_ = server.Close()
		_ = listener.Close()
		// A replacement daemon may already have published a new endpoint.
		if current, err := os.ReadFile(endpoint); err == nil && string(current) == data {
			_ = os.Remove(endpoint)
		}
	}, nil
}
