package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/api"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	clipboardPath = "/api/v1/clipboard"
	testAppKey    = "clipboard-test-app"
)

type clipboardFixture struct {
	*httptest.Server
	listener  *clipboardPipeListener
	store     *db.Store
	hub       *hub.Hub
	artifacts string
}

func setupClipboard(t *testing.T) clipboardFixture {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	artifacts := t.TempDir()
	h := hub.New(store, artifacts)
	listener := &clipboardPipeListener{connections: make(chan net.Conn), done: make(chan struct{})}
	handler := api.NewServerWithAuth(store, h, artifacts, testAppKey).Handler()
	srv := &httptest.Server{Listener: listener, Config: &http.Server{Handler: handler}}
	srv.Start()
	srv.Client().Transport = &http.Transport{DialContext: listener.dial}
	srv.Client().Timeout = 5 * time.Second
	t.Cleanup(func() {
		srv.Close()
		h.Close()
		_ = store.Close()
	})
	return clipboardFixture{srv, listener, store, h, artifacts}
}

// Exercise the HTTP server and WebSocket handshake without binding to a TCP port.
type clipboardPipeListener struct {
	connections chan net.Conn
	done        chan struct{}
	closeOnce   sync.Once
}

func (l *clipboardPipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.connections:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *clipboardPipeListener) Close() error {
	l.closeOnce.Do(func() { close(l.done) })
	return nil
}

func (l *clipboardPipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
}

func (l *clipboardPipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.connections <- server:
		return client, nil
	case <-l.done:
		_ = client.Close()
		_ = server.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = client.Close()
		_ = server.Close()
		return nil, ctx.Err()
	}
}

type clipboardPushResult struct {
	Item    protocol.ClipboardItem `json:"item"`
	Deduped bool                   `json:"deduped"`
}

func clipboardRequest(t *testing.T, f clipboardFixture, method, path, token string, body []byte, wantStatus int) []byte {
	t.Helper()
	req, err := http.NewRequest(method, f.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := f.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status = %d, want %d (body %d bytes)", method, path, resp.StatusCode, wantStatus, len(raw))
	}
	return raw
}

func clipboardEncode(t *testing.T, payload any) []byte {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func clipboardDecode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func clipboardPush(t *testing.T, f clipboardFixture, push protocol.ClipboardPushPayload) clipboardPushResult {
	t.Helper()
	raw := clipboardRequest(t, f, http.MethodPost, clipboardPath, testAppKey, clipboardEncode(t, push), http.StatusOK)
	return clipboardDecode[clipboardPushResult](t, raw)
}

func clipboardPNG(t *testing.T, targetSize int) []byte {
	t.Helper()
	var pngFile bytes.Buffer
	if err := png.Encode(&pngFile, image.NewNRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	raw := pngFile.Bytes()
	if targetSize == 0 {
		return raw
	}
	// Insert an ancillary text chunk before IEND to exercise the precise raw-byte boundary.
	comment := append([]byte("Comment\x00"), bytes.Repeat([]byte("p"), targetSize-len(raw)-12-8)...)
	chunk := append([]byte("tEXt"), comment...)
	out := append([]byte(nil), raw[:len(raw)-12]...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(comment)))
	out = append(out, chunk...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
	return append(out, raw[len(raw)-12:]...)
}

func TestClipboardTextAndDedup(t *testing.T) {
	f := setupClipboard(t)
	push := protocol.ClipboardPushPayload{Kind: "text", Text: "你好\n  clipboard ", SourceDevice: "android",
		TargetNodeID: "node_target", SHA256: "ignored"}
	body := clipboardEncode(t, push)
	clipboardRequest(t, f, http.MethodPost, clipboardPath, "", body, http.StatusUnauthorized)
	first := clipboardPush(t, f, push)
	if first.Deduped || first.Item.Text != push.Text || first.Item.Preview != "你好 clipboard" ||
		first.Item.SizeBytes != int64(len(push.Text)) || first.Item.MimeType != "text/plain" ||
		first.Item.SHA256 != protocol.ClipboardSHA256([]byte(push.Text)) || first.Item.TargetNodeID != push.TargetNodeID ||
		!protocol.IsSafeClipboardID(first.Item.ID) || first.Item.CreatedAt == 0 {
		t.Fatalf("unexpected text response: %+v", first)
	}
	if result := clipboardPush(t, f, push); !result.Deduped || result.Item != first.Item {
		t.Fatalf("repeat text push should return the existing item: %+v", result)
	}
	push.AlsoPaste, push.AutoSync = true, true
	if result := clipboardPush(t, f, push); !result.Deduped || result.Item.ID != first.Item.ID {
		t.Fatalf("auto-sync with AlsoPaste should dedup: %+v", result)
	}
	push.AutoSync = false
	second := clipboardPush(t, f, push)
	if second.Deduped || second.Item.ID == first.Item.ID {
		t.Fatalf("manual AlsoPaste should re-sync: %+v", second)
	}
	list := clipboardDecode[protocol.ClipboardListResp](t,
		clipboardRequest(t, f, http.MethodGet, clipboardPath+"?limit=1", testAppKey, nil, http.StatusOK))
	if list.Limit != 1 || len(list.Items) != 1 || list.Items[0] != second.Item {
		t.Fatalf("incorrect limited history: %+v", list)
	}
	clipboardRequest(t, f, http.MethodDelete, clipboardPath, testAppKey, nil, http.StatusOK)
	older := first.Item
	older.CreatedAt -= 60
	if _, err := f.store.SaveClipboardItem(older, "", 30); err != nil {
		t.Fatal(err)
	}
	push.AlsoPaste, push.AutoSync = false, true
	if result := clipboardPush(t, f, push); !result.Deduped || result.Item.ID != older.ID {
		t.Fatal("auto-sync should dedup beyond five seconds")
	}
	push.AutoSync = false
	if result := clipboardPush(t, f, push); result.Deduped || result.Item.ID == older.ID {
		t.Fatal("manual re-push beyond five seconds should sync")
	}
	if result := clipboardPush(t, f, protocol.ClipboardPushPayload{Kind: "text", Text: " \n\t"}); result.Item.Text != " \n\t" {
		t.Fatal("whitespace-only text must be preserved")
	}
}

func TestClipboardImageAuthLimitsAndCleanup(t *testing.T) {
	f := setupClipboard(t)
	if _, err := f.store.CreateNodeDirect(model.Node{ID: "node_m", Name: "Mac"}, "clipboard-test-node"); err != nil {
		t.Fatal(err)
	}
	raw := clipboardPNG(t, protocol.MaxClipboardImageBytes)
	push := protocol.ClipboardPushPayload{Kind: "image", MimeType: "image/jpeg", ImageB64: "data:image/png;base64," +
		base64.RawStdEncoding.EncodeToString(raw), Width: 2, Height: 3, SourceDevice: "desktop"}
	item := clipboardPush(t, f, push).Item
	relPath := "clipboard/" + item.ID + ".png"
	if item.ImageURL != "/artifacts/"+relPath || item.NodeImageURL != "/api/v1/node/clipboard/"+item.ID+"/image" ||
		item.SizeBytes != int64(len(raw)) || item.MimeType != "image/png" || item.Preview != "[图片 2×3]" ||
		item.SHA256 != protocol.ClipboardSHA256(raw) {
		t.Fatalf("incorrect image metadata: %+v", item)
	}
	diskFile := filepath.Join(f.artifacts, relPath)
	if stored, err := os.ReadFile(diskFile); err != nil || !bytes.Equal(stored, raw) {
		t.Fatalf("image bytes not persisted: %v", err)
	}
	clipboardRequest(t, f, http.MethodGet, item.ImageURL, "", nil, http.StatusUnauthorized)
	clipboardRequest(t, f, http.MethodGet, item.NodeImageURL, "", nil, http.StatusUnauthorized)
	clipboardRequest(t, f, http.MethodGet, item.NodeImageURL, testAppKey, nil, http.StatusUnauthorized)
	clipboardRequest(t, f, http.MethodGet, "/artifacts/clipboard/", testAppKey, nil, http.StatusNotFound)
	for _, urlAndToken := range [][2]string{{item.ImageURL, testAppKey}, {item.NodeImageURL, "clipboard-test-node"}} {
		if received := clipboardRequest(t, f, http.MethodGet, urlAndToken[0], urlAndToken[1], nil, http.StatusOK); !bytes.Equal(received, raw) {
			t.Fatal("download differs from original bytes")
		}
	}
	if result := clipboardPush(t, f, push); !result.Deduped || result.Item.ID != item.ID {
		t.Fatal("duplicate image should reuse the original row and file")
	}
	for i := range protocol.MaxClipboardHistoryItems {
		clipboardPush(t, f, protocol.ClipboardPushPayload{Kind: "text", Text: fmt.Sprintf("history %02d", i)})
	}
	list := clipboardDecode[protocol.ClipboardListResp](t,
		clipboardRequest(t, f, http.MethodGet, clipboardPath, testAppKey, nil, http.StatusOK))
	if list.Limit != 30 || len(list.Items) != 30 || list.Items[0].Text != "history 29" || list.Items[29].Text != "history 00" {
		t.Fatalf("incorrect history limit/order: limit=%d, items=%d", list.Limit, len(list.Items))
	}
	if _, err := os.Stat(diskFile); !os.IsNotExist(err) {
		t.Fatalf("evicted image still on disk: %v", err)
	}
	clipboardRequest(t, f, http.MethodGet, item.NodeImageURL, "clipboard-test-node", nil, http.StatusNotFound)

	push.ImageB64 = base64.StdEncoding.EncodeToString(clipboardPNG(t, 0))
	toDelete := clipboardPush(t, f, push).Item
	push.AlsoPaste = true
	toClear := clipboardPush(t, f, push).Item
	clipboardRequest(t, f, http.MethodDelete, clipboardPath+"/"+toDelete.ID, testAppKey, nil, http.StatusOK)
	clipboardRequest(t, f, http.MethodDelete, clipboardPath+"/"+toDelete.ID, testAppKey, nil, http.StatusNotFound)
	clipboardRequest(t, f, http.MethodDelete, clipboardPath, testAppKey, nil, http.StatusOK)
	if files, err := os.ReadDir(filepath.Join(f.artifacts, "clipboard")); err != nil || len(files) != 0 {
		t.Fatalf("delete/clear left clipboard files: count=%d err=%v", len(files), err)
	}
	clipboardRequest(t, f, http.MethodGet, toClear.ImageURL, testAppKey, nil, http.StatusNotFound)
	if empty := clipboardRequest(t, f, http.MethodGet, clipboardPath, testAppKey, nil, http.StatusOK); !bytes.Contains(empty, []byte(`"items":[]`)) {
		t.Fatalf("empty history response = %s", empty)
	}
}

func TestClipboardRejectsInvalidPayloads(t *testing.T) {
	f := setupClipboard(t)
	for _, push := range []protocol.ClipboardPushPayload{
		{Kind: "file"},
		{Kind: "text"},
		{Kind: "text", Text: strings.Repeat("界", protocol.MaxClipboardTextBytes/3+1)},
		{Kind: "image"},
		{Kind: "image", ImageB64: "a?==="},
		{Kind: "image", ImageB64: base64.StdEncoding.EncodeToString([]byte("<svg/>"))},
		{Kind: "image", ImageB64: base64.StdEncoding.EncodeToString(clipboardPNG(t, protocol.MaxClipboardImageBytes+1))},
	} {
		clipboardRequest(t, f, http.MethodPost, clipboardPath, testAppKey, clipboardEncode(t, push), http.StatusBadRequest)
	}
	extra := append([]byte(`{"kind":"text","text":"valid"}`), bytes.Repeat([]byte(" "), 8*1024*1024)...)
	clipboardRequest(t, f, http.MethodPost, clipboardPath, testAppKey, extra, http.StatusRequestEntityTooLarge)
	if item := clipboardPush(t, f, protocol.ClipboardPushPayload{
		Kind: "text", Text: strings.Repeat("x", protocol.MaxClipboardTextBytes),
	}).Item; item.SizeBytes != protocol.MaxClipboardTextBytes {
		t.Fatal("text at the byte limit was rejected")
	}
}

func TestClipboardConcurrentAutoSyncDedup(t *testing.T) {
	f := setupClipboard(t)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			_, _, err := f.hub.IngestClipboard(protocol.ClipboardPushPayload{Kind: "text", Text: "same", AutoSync: true})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list, err := f.store.ListClipboardItems(30)
	if err != nil || len(list) != 1 {
		t.Fatalf("concurrent dedup = %d items, err=%v", len(list), err)
	}
}

func clipboardWS(t *testing.T, f clipboardFixture, path, token string) *websocket.Conn {
	t.Helper()
	headers := http.Header{"Authorization": {"Bearer " + token}}
	dialer := websocket.Dialer{NetDialContext: f.listener.dial, HandshakeTimeout: 3 * time.Second}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(f.URL, "http")+path, headers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func clipboardNode(t *testing.T, f clipboardFixture, id string) *websocket.Conn {
	t.Helper()
	token := "test-token-" + id
	if _, err := f.store.CreateNodeDirect(model.Node{ID: id, Name: "Mac " + id}, token); err != nil {
		t.Fatal(err)
	}
	conn := clipboardWS(t, f, "/ws/node", token)
	deadline := time.Now().Add(time.Second)
	for !f.hub.IsNodeOnline(id) {
		if time.Now().After(deadline) {
			t.Fatalf("node %q did not register", id)
		}
		time.Sleep(time.Millisecond)
	}
	return conn
}

func writeClipboardWS(t *testing.T, conn *websocket.Conn, kind, reqID string, payload any) {
	t.Helper()
	if err := conn.WriteJSON(protocol.WSEnvelope{Type: kind, ReqID: reqID, Payload: clipboardEncode(t, payload)}); err != nil {
		t.Fatal(err)
	}
}

func readClipboardWS(t *testing.T, conn *websocket.Conn, kind string) protocol.WSEnvelope {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var env protocol.WSEnvelope
		if err := conn.ReadJSON(&env); err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		if env.Type == kind {
			return env
		}
		if strings.HasPrefix(env.Type, "clipboard.") || strings.HasPrefix(env.Type, "event.clipboard_") {
			t.Fatalf("received unexpected clipboard event %q, wanted %q", env.Type, kind)
		}
	}
}

func TestClipboardWebSocketRoutingAndClearEvents(t *testing.T) {
	f := setupClipboard(t)
	app := clipboardWS(t, f, "/ws/app", testAppKey)
	writeClipboardWS(t, app, protocol.MsgClipboardPush, "", protocol.ClipboardPushPayload{Kind: "text", Text: "ready"})
	readClipboardWS(t, app, protocol.EventClipboardUpdated)
	a := clipboardNode(t, f, "node_a")
	b := clipboardNode(t, f, "node_b")

	push := protocol.ClipboardPushPayload{Kind: "text", Text: "from Mac", SourceNodeID: "forged", AutoSync: true}
	writeClipboardWS(t, a, protocol.MsgClipboardPush, "", push)
	macItem := clipboardDecode[protocol.ClipboardItem](t, readClipboardWS(t, app, protocol.EventClipboardUpdated).Payload)
	sync := clipboardDecode[protocol.ClipboardSyncPayload](t, readClipboardWS(t, b, protocol.MsgClipboardSync).Payload)
	if macItem.SourceNodeID != "node_a" || macItem.SourceDevice != "mac" || macItem.SourceName != "Mac node_a" ||
		sync.Item != macItem || sync.AlsoPaste {
		t.Fatalf("Mac push metadata/delivery mismatch: %+v / %+v", macItem, sync)
	}

	// A duplicate and an explicit no-paste push to its own node must leave no node echo.
	writeClipboardWS(t, a, protocol.MsgClipboardPush, "", push)
	push.Text, push.TargetNodeID = "self target", "node_a"
	writeClipboardWS(t, a, protocol.MsgClipboardPush, "", push)
	if item := clipboardDecode[protocol.ClipboardItem](t, readClipboardWS(t, app, protocol.EventClipboardUpdated).Payload); item.Text != push.Text {
		t.Fatal("duplicate emitted an extra history event")
	}
	phone := protocol.ClipboardPushPayload{Kind: "text", Text: "from phone", SourceDevice: "android", TargetNodeID: "node_a", AlsoPaste: true}
	writeClipboardWS(t, app, protocol.MsgClipboardPush, "", phone)
	phoneItem := clipboardDecode[protocol.ClipboardItem](t, readClipboardWS(t, app, protocol.EventClipboardUpdated).Payload)
	sync = clipboardDecode[protocol.ClipboardSyncPayload](t, readClipboardWS(t, a, protocol.MsgClipboardSync).Payload)
	if sync.Item != phoneItem || sync.Item.Text != phone.Text || !sync.AlsoPaste {
		t.Fatalf("unexpected sync to node A: %+v", sync)
	}

	// A later message exclusively for B proves that B received neither targeted update above.
	phone.Text, phone.TargetNodeID = "for node B", "node_b"
	last := clipboardPush(t, f, phone).Item
	sync = clipboardDecode[protocol.ClipboardSyncPayload](t, readClipboardWS(t, b, protocol.MsgClipboardSync).Payload)
	if sync.Item != last {
		t.Fatalf("targeted clipboard item leaked to node B: %+v", sync)
	}
	readClipboardWS(t, app, protocol.EventClipboardUpdated)

	clipboardRequest(t, f, http.MethodDelete, clipboardPath+"/"+last.ID, testAppKey, nil, http.StatusOK)
	deleted := clipboardDecode[protocol.ClipboardClearedEvent](t, readClipboardWS(t, app, protocol.EventClipboardCleared).Payload)
	if deleted.DeletedID != last.ID {
		t.Fatalf("incorrect item deletion event: %+v", deleted)
	}
	clipboardRequest(t, f, http.MethodDelete, clipboardPath, testAppKey, nil, http.StatusOK)
	cleared := readClipboardWS(t, app, protocol.EventClipboardCleared)
	if string(cleared.Payload) != "{}" {
		t.Fatalf("incorrect clear event: %s", cleared.Payload)
	}
}

func TestClipboardPullRPC(t *testing.T) {
	f := setupClipboard(t)
	a := clipboardNode(t, f, "node_a")
	b := clipboardNode(t, f, "node_b")
	path := "/api/v1/nodes/node_a/clipboard/pull"
	rawImage := clipboardPNG(t, 0)
	for _, test := range []struct {
		name         string
		includeImage bool
		reply        protocol.ClipboardPullRespPayload
	}{
		{"text", false, protocol.ClipboardPullRespPayload{Kind: "text", Text: "pulled from Mac"}},
		{"image", true, protocol.ClipboardPullRespPayload{Kind: "image", ImageB64: base64.StdEncoding.EncodeToString(rawImage), Width: 2, Height: 3}},
		{"empty", true, protocol.ClipboardPullRespPayload{Empty: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+path,
				bytes.NewReader(clipboardEncode(t, protocol.ClipboardPullReqPayload{IncludeImage: test.includeImage})))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+testAppKey)
			response := make(chan *http.Response, 1)
			httpErr := make(chan error, 1)
			go func() {
				resp, err := f.Client().Do(req)
				if err != nil {
					httpErr <- err
					return
				}
				response <- resp
			}()
			env := readClipboardWS(t, a, protocol.MsgClipboardPullReq)
			if env.ReqID == "" || env.NodeID != "node_a" ||
				clipboardDecode[protocol.ClipboardPullReqPayload](t, env.Payload).IncludeImage != test.includeImage {
				t.Fatalf("unexpected pull request: %+v", env)
			}
			writeClipboardWS(t, a, protocol.MsgUsageStatsResp, env.ReqID, map[string]any{"empty": true})
			writeClipboardWS(t, b, protocol.MsgClipboardPullResp, env.ReqID, protocol.ClipboardPullRespPayload{Error: "wrong node"})
			writeClipboardWS(t, a, protocol.MsgClipboardPullResp, env.ReqID, test.reply)
			select {
			case resp := <-response:
				defer resp.Body.Close()
				var out struct {
					Empty bool                    `json:"empty"`
					Item  *protocol.ClipboardItem `json:"item"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
					t.Fatalf("pull response = %d, decode error=%v", resp.StatusCode, err)
				}
				if out.Empty != test.reply.Empty || (out.Item == nil) != test.reply.Empty {
					t.Fatalf("incorrect empty/item fields: %+v", out)
				}
				if out.Item != nil {
					item := *out.Item
					sync := clipboardDecode[protocol.ClipboardSyncPayload](t, readClipboardWS(t, b, protocol.MsgClipboardSync).Payload)
					if item != sync.Item || item.SourceNodeID != "node_a" || item.SourceDevice != "mac" ||
						item.SourceName != "Mac node_a" || item.AutoSync || item.Kind != test.reply.Kind || item.Text != test.reply.Text {
						t.Fatalf("incorrect pulled item: %+v", item)
					}
				}
			case err := <-httpErr:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := f.hub.PullNodeClipboard(ctx, "node_a", false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pull ignored request deadline: %v", err)
	}
	clipboardRequest(t, f, http.MethodPost, "/api/v1/nodes/offline/clipboard/pull", testAppKey, nil, http.StatusServiceUnavailable)
}

func TestClipboardBrowserHandoff(t *testing.T) {
	f := setupClipboard(t)
	node := clipboardNode(t, f, "browser")
	push := protocol.ClipboardPushPayload{Kind: "text", SourceDevice: "android", TargetNodeID: "browser", Text: "完整标题 https://example.org/one。口令", OpenURL: "https://example.org/one"}
	for i := 0; i < 2; i++ {
		result := clipboardPush(t, f, push)
		sync := clipboardDecode[protocol.ClipboardSyncPayload](t, readClipboardWS(t, node, protocol.MsgClipboardSync).Payload)
		if result.Deduped || sync.OpenURL != push.OpenURL || sync.Item.Text != push.Text || sync.Item != result.Item {
			t.Fatal("handoff was altered or deduped")
		}
	}
	push.AutoSync = true
	clipboardRequest(t, f, http.MethodPost, clipboardPath, testAppKey, clipboardEncode(t, push), http.StatusBadRequest)
}
