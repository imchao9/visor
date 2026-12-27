package hub

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestScreenFrameQueueEvictionAndKeyframeRecovery(t *testing.T) {
	app := &wsClient{
		id:         "app_test",
		send:       make(chan []byte, 16),
		screenSend: make(chan []byte, screenQueueMaxPFrames+1),
	}
	node := &wsClient{
		id:   "node_1",
		send: make(chan []byte, 16),
	}

	h := &Hub{
		nodes:        map[string]*wsClient{"node_1": node},
		apps:         map[string]*wsClient{"app_test": app},
		lastKeyReqAt: make(map[string]time.Time),
	}
	app.subscribeScreen("node_1")

	// Control queue stays untouched while video queue fills up.
	app.enqueue([]byte(`{"type":"event.task_updated"}`))

	// Enqueue screenQueueMaxPFrames P-frames -> all accepted into screenSend.
	for i := 1; i <= screenQueueMaxPFrames; i++ {
		h.BroadcastScreenFrame(protocol.WSEnvelope{Type: protocol.EventRemoteScreen, NodeID: "node_1", Payload: json.RawMessage(`{"frame":1}`)}, false)
	}
	if got := len(app.screenSend); got != screenQueueMaxPFrames {
		t.Fatalf("expected %d queued P-frames, got %d", screenQueueMaxPFrames, got)
	}
	if got := len(node.send); got != 0 {
		t.Fatalf("expected no keyframe request yet, got %d", got)
	}

	// Next P-frames overflow tight cap -> dropped AND trigger single rate-limited remote.stream_keyframe to node!
	h.BroadcastScreenFrame(protocol.WSEnvelope{Type: protocol.EventRemoteScreen, NodeID: "node_1", Payload: json.RawMessage(`{"frame":4}`)}, false)
	h.BroadcastScreenFrame(protocol.WSEnvelope{Type: protocol.EventRemoteScreen, NodeID: "node_1", Payload: json.RawMessage(`{"frame":5}`)}, false)
	if got := len(app.screenSend); got != screenQueueMaxPFrames {
		t.Fatalf("expected screenSend capped at %d P-frames, got %d", screenQueueMaxPFrames, got)
	}
	if got := len(node.send); got != 1 {
		t.Fatalf("expected exactly 1 rate-limited keyframe request to node, got %d", got)
	}
	var kfEnv protocol.WSEnvelope
	if err := json.Unmarshal(<-node.send, &kfEnv); err != nil {
		t.Fatalf("unmarshal keyframe request: %v", err)
	}
	if kfEnv.Type != protocol.MsgRemoteStreamKeyframe {
		t.Fatalf("expected %s, got %s", protocol.MsgRemoteStreamKeyframe, kfEnv.Type)
	}

	<-app.screenSend
	if sent, dropped := app.enqueueScreenFrame(nil, false); sent || !dropped {
		t.Fatal("orphan accepted")
	}

	// Fresh IDR keyframe must evict all stale P-frames so viewer jumps straight to real-time.
	h.BroadcastScreenFrame(protocol.WSEnvelope{Type: protocol.EventRemoteScreen, NodeID: "node_1", Payload: json.RawMessage(`{"key_frame":true,"frame":6}`)}, true)
	if got := len(app.screenSend); got != 1 {
		t.Fatalf("expected keyframe to evict stale frames leaving len=1, got %d", got)
	}
	var latest protocol.WSEnvelope
	if err := json.Unmarshal(<-app.screenSend, &latest); err != nil {
		t.Fatalf("unmarshal latest keyframe: %v", err)
	}
	if string(latest.Payload) != `{"key_frame":true,"frame":6}` {
		t.Fatalf("unexpected latest frame payload: %s", string(latest.Payload))
	}

	if sent, dropped := app.enqueueScreenFrame(nil, false); !sent || dropped {
		t.Fatal("chain did not resume")
	}

	// Control queue still intact.
	if got := len(app.send); got != 1 {
		t.Fatalf("expected control queue untouched (len=1), got %d", got)
	}
}

func TestBroadcastScreenFrameSubscriptionIsolationAndStop(t *testing.T) {
	viewer1 := &wsClient{
		id:         "app_viewer1",
		send:       make(chan []byte, 16),
		screenSend: make(chan []byte, screenQueueMaxPFrames+1),
	}
	viewer2 := &wsClient{
		id:         "app_viewer2",
		send:       make(chan []byte, 16),
		screenSend: make(chan []byte, screenQueueMaxPFrames+1),
	}
	idleDesktop := &wsClient{
		id:         "app_desktop_idle",
		send:       make(chan []byte, 16),
		screenSend: make(chan []byte, screenQueueMaxPFrames+1),
	}
	node := &wsClient{
		id:   "node_1",
		send: make(chan []byte, 16),
	}

	h := &Hub{
		nodes:        map[string]*wsClient{"node_1": node},
		apps:         map[string]*wsClient{viewer1.id: viewer1, viewer2.id: viewer2, idleDesktop.id: idleDesktop},
		lastKeyReqAt: make(map[string]time.Time),
	}

	// viewer1 subscribes via remote.stream_start; idleDesktop never subscribes.
	h.handleAppMessage(viewer1, protocol.WSEnvelope{Type: protocol.MsgRemoteStreamStart, NodeID: "node_1"})
	<-node.send // consume forwarded stream_start

	h.BroadcastScreenFrame(protocol.WSEnvelope{Type: protocol.EventRemoteScreen, NodeID: "node_1", Payload: json.RawMessage(`{"frame":1}`)}, false)
	if got := len(viewer1.screenSend); got != 1 {
		t.Fatalf("expected subscribed viewer1 to receive 1 frame, got %d", got)
	}
	if got := len(idleDesktop.screenSend); got != 0 {
		t.Fatalf("expected unsubscribed idleDesktop to receive 0 frames, got %d", got)
	}
	if got := len(node.send); got != 0 {
		t.Fatalf("expected no false keyframe requests from unsubscribed client, got %d", got)
	}

	// viewer2 also subscribes; stopping viewer1 must NOT forward remote.stream_stop while viewer2 is still watching.
	h.handleAppMessage(viewer2, protocol.WSEnvelope{Type: protocol.MsgRemoteStreamStart, NodeID: "node_1"})
	<-node.send
	h.handleAppMessage(viewer1, protocol.WSEnvelope{Type: protocol.MsgRemoteStreamStop, NodeID: "node_1"})
	if got := len(node.send); got != 0 {
		t.Fatalf("expected stream_stop suppressed while viewer2 still subscribed, got %d msgs", got)
	}

	// Stopping the last active viewer forwards remote.stream_stop to node.
	h.handleAppMessage(viewer2, protocol.WSEnvelope{Type: protocol.MsgRemoteStreamStop, NodeID: "node_1"})
	if got := len(node.send); got != 1 {
		t.Fatalf("expected stream_stop forwarded after last subscriber left, got %d msgs", got)
	}
	var stopEnv protocol.WSEnvelope
	if err := json.Unmarshal(<-node.send, &stopEnv); err != nil {
		t.Fatalf("unmarshal stop env: %v", err)
	}
	if stopEnv.Type != protocol.MsgRemoteStreamStop {
		t.Fatalf("expected %s, got %s", protocol.MsgRemoteStreamStop, stopEnv.Type)
	}

	// One-shot REST screen capture (with ReqID) still reaches apps even when no stream subscriber exists.
	h.BroadcastScreenFrame(protocol.WSEnvelope{Type: protocol.EventRemoteScreen, ReqID: "scr_1234", NodeID: "node_1", Payload: json.RawMessage(`{"data_b64":"abc"}`)}, true)
	if got := len(idleDesktop.screenSend); got != 1 {
		t.Fatalf("expected one-shot ReqID capture to still deliver when no active subscriber, got %d", got)
	}
}
