package hub

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRelaySessionEarlyBufferAndKeyframeEviction(t *testing.T) {
	viewer := newRelayPeer(nil)
	host := newRelayPeer(nil)
	sess := &relaySession{
		id:     "sess-1",
		nodeID: "node-1",
		viewer: viewer,
	}

	// Early HELLO sent by viewer before host attaches must be buffered and flushed on attach
	sess.forwardViewerToHost(websocket.TextMessage, []byte("HELLO tok 1 30 2400 3840 codec=hevc audio=1 fec=0 vd=off"))
	if !sess.attachHost(host) {
		t.Fatal("attachHost returned false")
	}
	select {
	case msg := <-host.ctrlCh:
		if string(msg.data) != "HELLO tok 1 30 2400 3840 codec=hevc audio=1 fec=0 vd=off" {
			t.Fatalf("unexpected buffered msg: %q", string(msg.data))
		}
	case <-time.After(time.Second):
		t.Fatal("expected buffered HELLO on host ctrlCh")
	}

	// Fill viewer videoCh with 3 P-frames, 4th P-frame must drop and trigger PLI to host
	pFrame := []byte{relayMsgTypeVideo, 0, 0, 0, 1, 0x00, 0xaa, 0xbb}
	for i := 0; i < relayVideoQueueCap+1; i++ {
		sess.forwardHostToViewer(websocket.BinaryMessage, pFrame)
	}
	select {
	case pli := <-host.ctrlCh:
		if string(pli.data) != "PLI relay" {
			t.Fatalf("expected PLI relay, got %q", string(pli.data))
		}
	case <-time.After(time.Second):
		t.Fatal("expected throttled PLI when P-frame queue saturated")
	}

	<-viewer.videoCh
	sess.lastPLIAt = time.Now()
	sess.forwardHostToViewer(websocket.BinaryMessage, pFrame)
	if len(viewer.videoCh) != relayVideoQueueCap-1 || len(host.ctrlCh) != 0 {
		t.Fatal("orphan frame or premature PLI after overflow")
	}
	sess.lastPLIAt = time.Now().Add(-151 * time.Millisecond)
	sess.forwardHostToViewer(websocket.BinaryMessage, pFrame)
	if len(host.ctrlCh) != 1 {
		t.Fatal("missing retry PLI")
	}

	// Keyframe must immediately evict stale frames.
	kFrame := []byte{relayMsgTypeVideo, 0, 0, 0, 9, 0x01, 0xff}
	sess.forwardHostToViewer(websocket.BinaryMessage, kFrame)
	if len(viewer.videoCh) != 1 {
		t.Fatalf("expected keyframe to evict stale P-frames, got len=%d", len(viewer.videoCh))
	}
	got := <-viewer.videoCh
	if got.data[5] != 0x01 {
		t.Fatalf("expected keyframe flags 0x01, got 0x%02x", got.data[5])
	}

	if sent, dropped := viewer.sendVideo(pFrame, false); !sent || dropped {
		t.Fatal("chain did not resume")
	}

	// Audio frames cannot consume capacity reserved for control.
	aFrame := []byte{relayMsgTypeAudio, 0, 0, 0, 1, 0x11, 0x22}
	sess.forwardHostToViewer(websocket.BinaryMessage, aFrame)
	select {
	case audio := <-viewer.audioCh:
		if audio.data[0] != relayMsgTypeAudio {
			t.Fatalf("expected audio frame on audioCh")
		}
	default:
		t.Fatal("expected audio frame delivered immediately to audioCh")
	}
}

func TestRelayLargeIDRAndSlowFeedback(t *testing.T) {
	if relayHostReadLimit < (8<<20)+6 {
		t.Fatal("missing envelope overhead")
	}
	upgraded := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			upgraded <- conn
		}
	}))
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	in := <-upgraded
	defer in.Close()
	in.SetReadLimit(relayHostReadLimit)
	data := bytes.Repeat([]byte{0xa5}, (2<<20)+6)
	data[0], data[5] = relayMsgTypeVideo, 1
	done := make(chan error, 1)
	go func() { done <- ws.WriteMessage(websocket.BinaryMessage, data) }()
	in.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, body, err := in.ReadMessage()
	if err != nil || !bytes.Equal(body, data) {
		t.Fatal("IDR read", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	host, viewer := newRelayPeer(nil), newRelayPeer(nil)
	sess := &relaySession{viewer: viewer, host: host}
	sess.forwardHostToViewer(kind, body)
	if !bytes.Equal((<-viewer.videoCh).data, data) {
		t.Fatal("IDR forward")
	}
	sess.slow()
	sess.slow()
	if len(host.ctrlCh) != 1 || string((<-host.ctrlCh).data) != "SLOW relay" {
		t.Fatal("slow feedback debounce")
	}
}

func TestRelayAudioCannotDisplaceControls(t *testing.T) {
	viewer, host := newRelayPeer(nil), newRelayPeer(nil)
	sess := &relaySession{viewer: viewer}
	mic := []byte{relayMsgTypeMic, 1}
	for i := 0; i < 200; i++ {
		sess.forwardViewerToHost(websocket.BinaryMessage, mic)
	}
	sess.forwardViewerToHost(websocket.TextMessage, []byte("HELLO"))
	if !sess.attachHost(host) || len(host.ctrlCh) != 1 || string((<-host.ctrlCh).data) != "HELLO" {
		t.Fatal("lost early HELLO")
	}
	for i := 0; i < 200; i++ {
		sess.forwardHostToViewer(websocket.BinaryMessage, []byte{relayMsgTypeAudio, 1})
		sess.forwardViewerToHost(websocket.BinaryMessage, mic)
	}
	sess.forwardViewerToHost(websocket.TextMessage, []byte("INPUT"))
	sess.forwardHostToViewer(websocket.TextMessage, []byte("INACK 42"))
	sess.forwardHostToViewer(websocket.TextMessage, []byte("KEYBOARD_ERROR"))
	if len(host.ctrlCh) != 1 || len(viewer.ctrlCh) != 2 || string((<-host.ctrlCh).data) != "INPUT" ||
		string((<-viewer.ctrlCh).data) != "INACK 42" || string((<-viewer.ctrlCh).data) != "KEYBOARD_ERROR" {
		t.Fatal("audio or mic displaced text controls")
	}
}
