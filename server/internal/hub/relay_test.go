package hub

import (
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRelaySessionEarlyBufferAndKeyframeEviction(t *testing.T) {
	viewer := &relayPeer{
		ctrlCh:  make(chan relayFrame, relayCtrlQueueCap),
		videoCh: make(chan relayFrame, relayVideoQueueCap),
		done:    make(chan struct{}),
	}
	host := &relayPeer{
		ctrlCh:  make(chan relayFrame, relayCtrlQueueCap),
		videoCh: make(chan relayFrame, relayVideoQueueCap),
		done:    make(chan struct{}),
	}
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

	// Audio frames must route to ctrlCh, never blocked by videoCh
	aFrame := []byte{relayMsgTypeAudio, 0, 0, 0, 1, 0x11, 0x22}
	sess.forwardHostToViewer(websocket.BinaryMessage, aFrame)
	select {
	case audio := <-viewer.ctrlCh:
		if audio.data[0] != relayMsgTypeAudio {
			t.Fatalf("expected audio frame on ctrlCh")
		}
	default:
		t.Fatal("expected audio frame delivered immediately to ctrlCh")
	}
}
