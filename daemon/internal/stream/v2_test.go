package stream

import (
	"crypto/sha256"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHelloAckPingSkydive(t *testing.T) {
	d, f, b, w, o := parseHello(strings.Fields("HELLO x 2 60 45000 3840 codec=hevc audio=1 fec=1 vd=1440x3200@2"))
	if d != 2 || f != 60 || b != 32000 || w != 3840 || o.vd != "1440x3200@2" || helloAck(d, 1440, 3200, o, false, true) != "ACK 2 1440 3200 INACK V2 CODEC=hevc AUDIO=1 FEC=1 MIC=0 VD=1" {
		t.Fatal(o)
	}
	_, _, _, _, v1 := parseHello(strings.Fields("HELLO x 1 60 5000 1920"))
	if helloAck(1, 1920, 1080, v1, true, false) != "ACK 1 1920 1080 INACK" {
		t.Fatal("v1")
	}
	_, _, _, _, off := parseHello(strings.Fields("HELLO x 1 60 5000 1920 codec=h264 audio=0 fec=0 vd=off"))
	if helloAck(1, 1920, 1080, off, true, false) != "ACK 1 1920 1080 INACK V2 CODEC=h264 AUDIO=0 FEC=0 MIC=1 VD=0" {
		t.Fatal("off")
	}
	if pong(strings.Fields("PING x 123")) != "PONG 123" || pong(strings.Fields("PING x")) != "PONG" {
		t.Fatal("ping")
	}
	for op, want := range map[string]string{"START": "SKYDIVE_ACK START MIC=1", "STOP": "SKYDIVE_ACK STOP", "TOGGLE": "SKYDIVE_ACK TOGGLE", "TEXT hello": "SKYDIVE_ACK TEXT", "OTHER": ""} {
		ack, act := skydiveCommand(op, true)
		if ack != want {
			t.Fatal(ack)
		}
		if op == "START" || op == "TOGGLE" || op == "TEXT hello" {
			if act.Action != "hotkey" || strings.Join(act.Keys, "+") != "skydive_"+defaultEngine() {
				t.Fatal("hotkey")
			}
		} else if act.Action != "" {
			t.Fatal("unexpected action")
		}
	}
	if ack, _ := skydiveCommand("START", false); ack != "SKYDIVE_ACK START MIC=0" {
		t.Fatal(ack)
	}
}

func TestTailscaleDiscoveryOrder(t *testing.T) {
	ips := []net.IP{}
	for _, raw := range []string{"100.64.0.1", "198.18.0.1", "100.127.255.255", "192.168.1.2", "10.2.3.4", "127.0.0.1"} {
		ips = append(ips, net.ParseIP(raw))
	}
	if got := orderedLANAddrs(ips, 9); !slices.Equal(got, []string{"192.168.1.2:9", "10.2.3.4:9", "100.64.0.1:9", "100.127.255.255:9"}) {
		t.Fatal(got)
	}
	for _, ip := range []string{"100.63.255.255", "100.128.0.0"} {
		if lanRank(net.ParseIP(ip)) == 2 {
			t.Fatal(ip)
		}
	}
}

func TestVirtualDisplayStatus(t *testing.T) {
	var status []string
	var disps []int
	r := displayReporter{curtain: newCapturePipe(nil), report: func(v bool, w, h, d int) {
		disps = append(disps, d)
		resolved := 1
		if v && d >= 1 {
			resolved = d
		}
		status = append(status, helloAck(resolved, w, h, streamOptions{v2: true, codec: "hevc"}, false, v))
	}}
	// Curtain receipts without a callback must not interrupt display updates.
	for _, s := range []string{"CURTAIN 1\nunrelated\nVD_RE", "ADY 1 1440 3200 2\nCURTAIN 0\nVD_READY 0 1920", " 1080 1\n"} {
		_, _ = r.Write([]byte(s))
	}
	if len(status) != 2 || !strings.HasPrefix(status[0], "ACK 2 ") || !strings.HasSuffix(status[0], "VD=1") || !strings.HasSuffix(status[1], "VD=0") {
		t.Fatal(status, disps)
	}
}

func TestMicGate(t *testing.T) {
	peer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
	s := UDPServer{lanToken: "fixture"}
	p := make([]byte, 19)
	copy(p, "IMIC")
	hash := sha256.Sum256([]byte(s.lanToken))
	copy(p[4:], hash[:4])
	p[12] = 1
	s.receiveMic(peer, p)
	m := &micBridge{frames: make(chan []byte, 4), done: make(chan struct{})}
	s.mic, s.micPeer = m, peer.String()
	s.receiveMic(&net.UDPAddr{IP: peer.IP, Port: 2}, p)
	if len(m.frames) != 0 {
		t.Fatal("different peer opened gate")
	}
	s.receiveMic(peer, p)
	if len(m.frames) != 1 {
		t.Fatal("authorized packet dropped")
	}
	s.stopStream()
	p[11]++
	s.receiveMic(peer, p)
	if len(m.frames) != 1 || s.mic != nil {
		t.Fatal("mic remained open after stop")
	}
}

func TestUDPFramePaceBounds(t *testing.T) {
	if b, d := udpFramePace(12000, 60); b != 0 || d != 0 {
		t.Fatalf("small frame should not pace: got burst=%d pause=%v", b, d)
	}
	bMed, dMed := udpFramePace(40000, 60)
	if bMed != 8 || dMed <= 0 || dMed > 200*time.Microsecond {
		t.Fatalf("unexpected medium pacing: burst=%d pause=%v", bMed, dMed)
	}
	bLarge, dLarge := udpFramePace(300000, 60)
	if bLarge != 6 || dLarge < 40*time.Microsecond {
		t.Fatalf("unexpected large pacing: burst=%d pause=%v", bLarge, dLarge)
	}
	estPkts := (300000+1199)/1200 + ((300000+1199)/1200)/5
	total := time.Duration(estPkts/bLarge) * dLarge
	if total > 7*time.Millisecond {
		t.Fatalf("large frame total pacing exceeded budget: %v", total)
	}
}

func TestHostStateAtomicSnapshot(t *testing.T) {
	path := t.TempDir() + "/host_state.json"
	s := &UDPServer{
		port:          51234,
		lanAddrs:      []string{"10.0.0.2:51234"},
		hostStatePath: path,
		activeFPS:     60,
		activeBitrate: 22000,
		wireDisplay:   2,
		wireWidth:     2560,
		wireHeight:    1440,
		wireVD:        true,
		options:       streamOptions{v2: true, codec: "hevc", audio: true},
	}
	st := s.snapshotHostStateLocked(time.Now())
	writeHostStateAtomic(path, st)
	if st.UDPPort != 51234 || st.Streaming {
		t.Fatalf("unexpected standby host state: %+v", st)
	}
	s.streamCancel = func() {}
	s.activePeer = &net.UDPAddr{IP: net.IPv4(10, 0, 0, 9), Port: 40000}
	live := s.snapshotHostStateLocked(time.Now())
	if !live.Streaming || !live.VirtualDisplay || live.DisplayIndex != 2 || live.Codec != "hevc" || live.BitrateKbps != 22000 {
		t.Fatalf("unexpected live host state: %+v", live)
	}
}

func TestRelayHostURLAndBitrateClamp(t *testing.T) {
	u, err := buildRelayHostURL("https://relay.example.com/", "tok123", "sess-9")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "wss://relay.example.com/ws/node-relay?") || !strings.Contains(u, "token=tok123") || !strings.Contains(u, "session_id=sess-9") {
		t.Fatalf("unexpected relay host url: %s", u)
	}
	for _, tc := range []struct {
		req, want int
		audio     bool
	}{
		{0, 27600, true}, {0, 28000, false}, {12000, 12000, true}, {42000, 32000, false}, {400, 2000, true},
	} {
		if got := clampRelayBitrate(tc.req, tc.audio); got != tc.want {
			t.Errorf("rate %d got %d want %d", tc.req, got, tc.want)
		}
	}
	if got := clampRelayBitrate(400, true); got != relayMinBitrateKbps {
		t.Fatalf("expected min clamp %d, got %d", relayMinBitrateKbps, got)
	}
}

func TestRelayVideoQueueLossAndRecovery(t *testing.T) {
	var q relayVideoQueue
	ch := make(chan relayOutMsg, 4)
	kf := make(chan struct{}, 1)
	start := time.Now()
	send := func(ms int, key bool) {
		enqueueVideo(&q, ch, kf, relayOutMsg{data: []byte{byte(ms)}}, key, start.Add(time.Duration(ms)*time.Millisecond))
	}
	for i := 0; i < 5; i++ {
		send(0, false)
	}
	if len(kf) != 1 || !q.dropUntilKey {
		t.Fatal("no immediate local IDR request")
	}
	<-kf
	<-ch
	send(119, false)
	if len(ch) != 3 || len(kf) != 0 {
		t.Fatal("orphan or early retry")
	}
	send(120, false)
	if len(kf) != 1 {
		t.Fatal("missing retry")
	}
	send(240, false)
	send(241, true)
	send(242, false)
	if len(ch) != 2 || (<-ch).data[0] != 241 || (<-ch).data[0] != 242 {
		t.Fatal("bad IDR recovery")
	}
}
