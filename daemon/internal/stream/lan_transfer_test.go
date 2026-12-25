package stream

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestTransferLAN(t *testing.T) {
	dir := t.TempDir()
	var got []ReceivedFileInfo
	var sent protocol.TransferItem
	s := newTransferHandler(TransferOptions{NodeID: "mac", Directory: dir, OnFileReceived: func(x ReceivedFileInfo) { got = append(got, x) }, OnLocalSend: func(item protocol.TransferItem, path string) error { sent = item; return nil }}, 18914)
	call := func(method, path, ip, token, typ, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = ip
		r.Header.Set("X-Visor-Token", token)
		r.Header.Set("Content-Type", typ)
		if typ == "range" {
			r.Header.Set("Range", "bytes=0-1")
		}
		w := httptest.NewRecorder()
		s.srv.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("status %d want %d: %s", w.Code, status, w.Body)
		}
		return w
	}
	const lan = "192.168.1.5:42"
	const local = "[::1]:80"
	call("GET", "/lan/transfer/ping", lan, "", "", "", 401)
	call("GET", "/local/clipboard", local, "bad", "", "", 401)
	call("POST", "/local/send", lan, s.Token(), "", "", 403)
	if w := call("GET", "/lan/transfer/ping?token="+s.Token(), lan, "", "", "", 200); !strings.Contains(w.Body.String(), "18914") {
		t.Fatal(w.Body)
	}
	call("POST", "/lan/transfer/upload?filename=../a.png", lan, s.Token(), "image/png", "abc", 200)
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	p, _ := m.CreateFormFile("file", "a.png")
	io.WriteString(p, "xyz")
	m.WriteField("batch_count", "2")
	m.Close()
	w := call("POST", "/lan/transfer/upload", lan, s.Token(), m.FormDataContentType(), b.String(), 200)
	if len(got) != 2 || got[1].Filename != "a (1).png" || got[1].BatchCount != 2 || !strings.Contains(w.Body.String(), "saved_path") {
		t.Fatal(got)
	}
	for i, want := range []string{"abc", "xyz"} {
		data, err := os.ReadFile(got[i].SavedPath)
		if err != nil || string(data) != want || got[i].SHA256 != protocol.ClipboardSHA256(data) {
			t.Fatal(i, err)
		}
	}
	data, _ := json.Marshal(map[string]any{"paths": []string{dir, got[0].SavedPath, "relative"}})
	w = call("POST", "/local/send", local, s.Token(), "application/json", string(data), 200)
	if sent.ID == "" || sent.CloudReady || sent.LANPath != "/lan/transfer/files/"+sent.ID || !strings.Contains(w.Body.String(), "绝对路径") {
		t.Fatal(w.Body)
	}
	if w = call("GET", sent.LANPath, lan, s.Token(), "range", "", 206); w.Body.String() != "ab" {
		t.Fatal(w.Body)
	}
	call("GET", "/lan/transfer/files/unknown", lan, s.Token(), "", "", 404)
	if err := os.WriteFile(got[0].SavedPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	call("GET", sent.LANPath, lan, s.Token(), "", "", 404)
	for i := 0; i < 101; i++ {
		if _, err := s.share(got[1].SavedPath); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.files) != 100 || len(s.order) != 100 {
		t.Fatal("unbounded share history")
	}
	old := s.files[sent.ID]
	old.item.ExpiresAt = time.Now().Add(-time.Second).UnixMilli()
	s.files[sent.ID] = old
	call("GET", sent.LANPath, lan, s.Token(), "", "", 404)
}

func TestTransferStateAndIntegrity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "host_state.json")
	s := UDPServer{transferPort: 18914, lanToken: "sample"}
	writeHostStateAtomic(path, s.snapshotHostStateLocked(time.Now()))
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	b, err := os.ReadFile(path)
	var st HostStreamState
	if err != nil || json.Unmarshal(b, &st) != nil || st.TransferPort != 18914 || st.LANToken != s.TransferToken() || st.LANToken == "sample" {
		t.Fatal("invalid host state")
	}
	if _, err = SaveCloudTransfer(dir, protocol.TransferItem{Filename: "bad", SizeBytes: 3, SHA256: "wrong"}, strings.NewReader("abc")); err == nil {
		t.Fatal("bad hash accepted")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("left partial files", err)
	}
}
