package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imchao9/visor/daemon/internal/stream"
	"github.com/imchao9/visor/shared/protocol"
)

type transferTransport func(*http.Request) (*http.Response, error)

func (fn transferTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func transferReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}

func TestTransferIncomingAndDedupe(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := &Daemon{cfg: Config{NodeID: "a", ServerURL: "https://center.test", Token: "sample"}}
	var requests, images atomic.Int32
	notified := make(chan stream.ReceivedFileInfo, 4)
	d.transfers.notify = func(info stream.ReceivedFileInfo) { notified <- info }
	d.transfers.writeImage = func(ctx context.Context, typ string, b []byte, hash string) error {
		if string(b) != "abc" || typ != "image/png" || hash != protocol.ClipboardSHA256(b) {
			t.Error("invalid image")
		}
		images.Add(1)
		return nil
	}
	d.transfers.transport = transferTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/node/transfers/one/download" || r.Header.Get("Authorization") != "Bearer sample" {
			t.Error("invalid download request")
		}
		requests.Add(1)
		return transferReply("abc"), nil
	})
	item := protocol.TransferItem{ID: "one", NodeID: "a", Direction: protocol.TransferDirectionPhoneToMac, CloudReady: true, Filename: "../photo.png", SizeBytes: 3, MimeType: "image/png", LocalPath: "/ignore", DownloadURL: "https://ignore.test"}
	data, _ := json.Marshal(item)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			d.handleEnvelope(context.Background(), protocol.WSEnvelope{Type: protocol.MsgTransferIncoming, Payload: data})
		})
	}
	wg.Wait()
	var info stream.ReceivedFileInfo
	select {
	case info = <-notified:
	case <-time.After(2 * time.Second):
		t.Fatal("missing notification")
	}
	dir, _ := stream.ReceiveDirectory()
	if info.SavedPath != filepath.Join(dir, "photo.png") || requests.Load() != 1 || images.Load() != 1 {
		t.Fatal(requests.Load(), images.Load())
	}
	info.BatchCount = 2
	d.afterReceive(t.Context(), info)
	info.BatchCount = 1
	info.MimeType = "video/mp4"
	d.afterReceive(t.Context(), info)
	info.MimeType = "image/png"
	info.SizeBytes = protocol.MaxAutoClipboardImageBytes + 1
	d.afterReceive(t.Context(), info)
	if images.Load() != 1 {
		t.Fatal("unexpected clipboard write")
	}
}

func TestTransferAsyncAndProxy(t *testing.T) {
	d := &Daemon{cfg: Config{NodeID: "a", ServerURL: "https://center.test", Token: "sample"}}
	path := filepath.Join(t.TempDir(), "x.txt")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	var metadata atomic.Bool
	release := make(chan struct{})
	finished := make(chan string, 1)
	d.transfers.transport = transferTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer sample" {
			t.Error("missing node authorization")
		}
		if r.URL.Path == "/api/v1/node/clipboard" || r.Method == "GET" {
			if r.URL.RawQuery != "limit=2" {
				t.Error("forwarded unsafe query")
			}
			return transferReply(`{"items":[]}`), nil
		}
		if r.Body == nil {
			t.Error("missing upload")
			return transferReply(""), nil
		}
		defer r.Body.Close()
		if r.Header.Get("Content-Type") == "application/json" {
			var meta protocol.TransferItem
			if json.NewDecoder(r.Body).Decode(&meta) != nil || meta.ID != "one" || meta.CloudReady || meta.LANPath == "" {
				t.Error("bad metadata")
			}
			if _, ok := r.Context().Deadline(); !ok {
				t.Error("no metadata timeout")
			}
			metadata.Store(true)
		} else {
			if !metadata.Load() || r.URL.Query().Get("transfer_id") != "one" {
				t.Error("upload before registration")
			}
			<-release
			b, _ := io.ReadAll(r.Body)
			finished <- string(b)
		}
		return transferReply("{}"), nil
	})
	sent := make(chan error, 1)
	go func() {
		sent <- d.sendTransfer(t.Context(), protocol.TransferItem{ID: "one", SizeBytes: 3, LANPath: "/lan/transfer/files/one"}, path)
	}()
	select {
	case err := <-sent:
		if err != nil || !metadata.Load() {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("WAN blocked send")
	}
	close(release)
	select {
	case data := <-finished:
		if data != "abc" {
			t.Fatal(data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing upload")
	}
	for _, p := range []string{"GET /local/transfers", "GET /local/clipboard", "POST /local/clipboard"} {
		method, path, _ := strings.Cut(p, " ")
		r := httptest.NewRequest(method, path+"?token=local&limit=2", strings.NewReader("{}"))
		w := httptest.NewRecorder()
		d.proxyLocal(w, r)
		if w.Code != 200 || w.Body.String() != `{"items":[]}` {
			t.Fatal(w.Code)
		}
	}
}

func TestDirectModeSkipsRelayTransport(t *testing.T) {
	d := &Daemon{}
	d.transfers.transport = transferTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("direct mode must not dispatch HTTP")
		return nil, nil
	})
	if _, err := d.nodeRequest(context.Background(), http.MethodGet, "clipboard", "", nil); err == nil {
		t.Fatal("expected unavailable relay")
	}
}
