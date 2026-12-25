package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type transferFixture struct {
	*testing.T
	server *Server
	client string
}

func newTransferFixture(t *testing.T) transferFixture {
	s, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, id := range []string{"a", "b"} {
		if _, err = s.CreateNodeDirect(model.Node{ID: id, Name: "Mac" + id}, "test-"+id); err != nil {
			t.Fatal(err)
		}
	}
	code, err := s.CreateClientBindCode("a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	bind, err := s.RedeemClientBindCode(code.Code, "android", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := hub.New(s, dir)
	t.Cleanup(h.Close)
	return transferFixture{t, NewServerWithAuth(s, h, dir, "admin"), bind.ClientToken}
}

func (f transferFixture) call(method, path, token, typ, body string, want int) *httptest.ResponseRecorder {
	f.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if typ == "range" {
		r.Header.Set("Range", "bytes=1-3")
	} else {
		r.Header.Set("Content-Type", typ)
	}
	w := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(w, r)
	if w.Code != want {
		f.Fatalf("%s status %d expected %d: %.120s", method, w.Code, want, w.Body.String())
	}
	return w
}

func TestTransferHTTP(t *testing.T) {
	f := newTransferFixture(t)
	f.server.transferLimit = 5
	const app = "/api/v1/transfers"
	const node = "/api/v1/node/transfers"
	f.call("POST", app+"?node_id=b", f.client, "", "file", 403)
	f.call("GET", app+"?node_id=b", f.client, "", "", 403)
	f.call("POST", app+"?node_id=a", f.client, "", "123456", 413)
	f.call("POST", node, "admin", "", "bad", 401)
	f.call("GET", "/api/v1/node/clipboard", "", "", "", 401)
	entries, err := os.ReadDir(f.server.transferDir())
	if err != nil || len(entries) != 0 {
		t.Fatal("partial file left", err)
	}
	var buf bytes.Buffer
	m := multipart.NewWriter(&buf)
	part, _ := m.CreateFormFile("file", "abc.mov")
	io.WriteString(part, "12345")
	m.WriteField("node_id", "a")
	m.WriteField("filename", "../视频.mov")
	m.WriteField("mime_type", "video/quicktime")
	m.Close()
	w := f.call("POST", app, f.client, m.FormDataContentType(), buf.String(), 200)
	var item protocol.TransferItem
	if json.Unmarshal(w.Body.Bytes(), &item) != nil || item.Filename != "视频.mov" || item.SHA256 != protocol.ClipboardSHA256([]byte("12345")) || item.ExpiresAt-item.CreatedAt != protocol.TransferTTL.Milliseconds() {
		t.Fatal(w.Body)
	}
	w = f.call("GET", item.DownloadURL, f.client, "range", "", 206)
	if w.Body.String() != "234" || w.Header().Get("Content-Type") != "video/quicktime" || w.Header().Get("Content-Range") != "bytes 1-3/5" {
		t.Fatal(w.Header())
	}
	f.call("GET", "/artifacts/transfers/"+item.ID+".mov", f.client, "", "", 404)
	f.call("GET", node+"/"+item.ID+"/download", "test-b", "", "", 403)
	f.call("DELETE", node+"/"+item.ID, "test-b", "", "", 403)
	f.call("POST", node, "test-b", "application/json", `{"id":"lan-b","node_id":"a","filename":"x.png","lan_path":"/lan/transfer/files/lan-b","cloud_ready":true,"download_url":"bad"}`, 200)
	f.call("GET", app+"/lan-b/download", f.client, "", "", 403)
	f.call("DELETE", app+"/lan-b", f.client, "", "", 403)
	f.call("GET", node+"/lan-b/download", "test-b", "", "", 404)
	f.call("POST", node+"?transfer_id=lan-b", "test-a", "", "123", 403)
	f.call("POST", node+"?transfer_id=lan-b", "test-b", "application/octet-stream", "123", 200)
	f.call("POST", node+"?transfer_id=lan-b", "test-b", "", "456", 409)
	if w = f.call("GET", node+"/lan-b/download?token=test-b", "", "", "", 200); w.Body.String() != "123" {
		t.Fatal(w.Body)
	}
	if w = f.call("GET", app+"?limit=1", f.client, "", "", 200); !strings.Contains(w.Body.String(), item.ID) || strings.Contains(w.Body.String(), "lan-b") {
		t.Fatal(w.Body)
	}
	f.call("DELETE", node+"/lan-b", "test-b", "", "", 200)
	f.call("DELETE", app+"/"+item.ID, f.client, "", "", 200)
	entries, err = os.ReadDir(f.server.transferDir())
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	f.call("POST", "/api/v1/node/clipboard", "test-a", "application/json", `{"kind":"text","text":"hello","source_node_id":"b","source_device":"android"}`, 200)
	w = f.call("GET", "/api/v1/node/clipboard?token=test-a", "", "", "", 200)
	var result protocol.ClipboardListResp
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != 1 || result.Items[0].SourceDevice != "mac" || result.Items[0].SourceNodeID != "a" || result.Items[0].SourceName != "Maca" {
		t.Fatal(w.Body)
	}
}

func TestTransferCleanup(t *testing.T) {
	s, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := t.TempDir()
	if err = os.Mkdir(filepath.Join(dir, "transfers"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "transfers", "expired")
	if err = os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.CreateFileTransfer(protocol.TransferItem{ID: "expired", ExpiresAt: 1}, path); err != nil {
		t.Fatal(err)
	}
	h := hub.New(s, dir)
	defer h.Close()
	NewServer(s, h, dir)
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// Exercise the real Gorilla upgrade, authentication and frame pumps without a TCP port.
type transferPipeWriter struct {
	*httptest.ResponseRecorder
	conn net.Conn
	rw   *bufio.ReadWriter
}

func (w transferPipeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.conn, w.rw, nil }

func (f transferFixture) socket(path, token string) *websocket.Conn {
	f.Helper()
	done := make(chan struct{})
	d := websocket.Dialer{HandshakeTimeout: 3 * time.Second, NetDialContext: func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer close(done)
			defer b.Close()
			rw := bufio.NewReadWriter(bufio.NewReader(b), bufio.NewWriter(b))
			r, err := http.ReadRequest(rw.Reader)
			if err != nil {
				return
			}
			f.server.Handler().ServeHTTP(transferPipeWriter{httptest.NewRecorder(), b, rw}, r)
		}()
		return a, nil
	}}
	conn, _, err := d.Dial("ws://visor.test"+path, http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { conn.Close(); <-done })
	// net.Pipe completes this write only once the hub has registered the connection and started reading.
	if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(3*time.Second)); err != nil {
		f.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	return conn
}

func TestTransferWebSocket(t *testing.T) {
	f := newTransferFixture(t)
	app := f.socket("/ws/app", f.client)
	node := f.socket("/ws/node", "test-a")
	var event protocol.WSEnvelope
	if err := app.ReadJSON(&event); err != nil || event.Type != protocol.EventNodeUpdated {
		t.Fatal(event.Type, err)
	}
	f.call("POST", "/api/v1/transfers?node_id=b", "admin", "", "hidden", 200)
	w := f.call("POST", "/api/v1/transfers?node_id=a&filename=x.txt", f.client, "application/octet-stream", "abc", 200)
	var item protocol.TransferItem
	if json.Unmarshal(w.Body.Bytes(), &item) != nil {
		t.Fatal(w.Body)
	}
	for conn, typ := range map[*websocket.Conn]string{app: protocol.EventTransferCreated, node: protocol.MsgTransferIncoming} {
		if err := conn.ReadJSON(&event); err != nil || event.Type != typ || event.NodeID != "a" || !bytes.Contains(event.Payload, []byte(item.ID)) {
			t.Fatal(event.Type, err)
		}
	}
	f.call("DELETE", "/api/v1/transfers/"+item.ID, f.client, "", "", 200)
	if err := app.ReadJSON(&event); err != nil || event.Type != protocol.EventTransferDeleted {
		t.Fatal(event.Type, err)
	}

	f.call("POST", "/api/v1/node/transfers", "test-a", "application/json", `{"id":"direct","filename":"photo.png","lan_path":"/lan/transfer/files/direct"}`, 200)
	f.call("POST", "/api/v1/node/transfers?transfer_id=direct", "test-a", "application/octet-stream", "abc", 200)
	for _, ready := range []bool{false, true} {
		var update protocol.TransferItem
		if err := app.ReadJSON(&event); err != nil || event.Type != protocol.EventTransferCreated || json.Unmarshal(event.Payload, &update) != nil || update.ID != "direct" || update.CloudReady != ready || update.LANPath != "/lan/transfer/files/direct" {
			t.Fatal("bad LAN/cloud transition", err)
		}
	}
}
