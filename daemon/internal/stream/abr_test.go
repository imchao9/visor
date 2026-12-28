package stream

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestABRFastDropAndSmoothRise(t *testing.T) {
	now := time.Now()
	r := newStreamRate(45000, now)
	step := func(ms int, pressure, pli bool) int {
		return r.step(now.Add(time.Duration(ms)*time.Millisecond), 0, pressure, pli)
	}
	if step(0, false, false) != 16000 || step(400, false, false) != 17600 || step(800, false, false) != 19360 {
		t.Fatal(r)
	}
	if step(805, true, false) != 12584 || step(900, true, false) != 12584 || step(955, true, false) != 8179 {
		t.Fatal(r)
	}
	for ms := 1105; ms <= 2005; ms += 150 {
		step(ms, true, false)
	}
	if step(3004, false, false) != 2000 || step(3005, false, false) != 2500 {
		t.Fatal(r)
	}
	for ms := 3405; ms <= 20000; ms += 400 {
		step(ms, false, false)
	}
	if r.current != 32000 || step(20100, false, true) != 32000 || step(20220, false, true) != 20800 {
		t.Fatal(r)
	}
	if r.step(now.Add(21*time.Second), 28000, false, false) != 20800 || r.step(now.Add(21*time.Second), 1000, false, false) != 2000 {
		t.Fatal(r)
	}
}

func TestOpusNegotiationAndLegacyAudio(t *testing.T) {
	_, _, rate, _, o := parseHello(strings.Fields("HELLO fixture 1 60 40000 3840 audio=1 opus=1 abr=1"))
	if !strings.Contains(helloAck(1, 3840, 2160, o, false, false), "OPUS=1") {
		t.Fatal("missing Opus ACK")
	}
	au := []byte{236, 1, 2, 3}
	if rate != 32000 || !o.abr || !o.validAudio(0x81, au) || o.validAudio(0x81, nil) || o.validAudio(0x81, make([]byte, 1181)) {
		t.Fatal(o)
	}
	udp := captureAudioPacket(0x81, 1, au, false)
	ws := captureAudioPacket(0x81, 1, au, true)
	if ws[0] != 4 || !bytes.Equal(ws[1:], udp) || !bytes.Equal(udp, append([]byte{'I', 'A', 'U', 'D', 0, 0, 0, 1, 0, 240, 2, 2}, au...)) {
		t.Fatal("opus envelope")
	}
	o.opus = false
	if !strings.Contains(helloAck(1, 3840, 2160, o, false, false), "OPUS=0") {
		t.Fatal("missing IMA ACK")
	}
	legacy := make([]byte, 487)
	if o.validAudio(0x81, au) || !o.validAudio(0x80, legacy) || len(captureAudioPacket(0x80, 1, legacy, true)) != 492 || len(captureAudioPacket(0x80, 1, legacy, false)) != 499 {
		t.Fatal("legacy")
	}
}

// A real subprocess and pipe, without screen capture permissions. A 2 MiB
// IDR must cross the 256 KiB bufio reader intact before feedback is applied.
func TestCaptureLargeIDRAndPressure(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("bin", 0700); err != nil {
		t.Fatal(err)
	}
	const helper = `#!/bin/sh
printf '\000\040\000\000\003'
dd if=/dev/zero bs=1048576 count=2 2>/dev/null
while IFS= read -r line; do
 if [ "$line" = "B 10400" ]; then printf '\000\000\000\001\000x'; fi
done
`
	if err := os.WriteFile("bin/visor-capture", []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	notices := make(chan string, 8)
	pipe := newCapturePipe(func(line string) { notices <- line })
	var sent time.Time
	var elapsed time.Duration
	err := runCapture(ctx, 1, 60, 16000, 3840, streamOptions{v2: true, abr: true, codec: "hevc"}, pipe, make(chan struct{}), nil, nil, nil, func(au []byte, flags byte) bool {
		if sent.IsZero() {
			if flags != 3 || len(au) != 2<<20 {
				t.Fatal("IDR truncated")
			}
			sent = time.Now()
			pipe.signal(true)
			return true
		}
		elapsed = time.Since(sent)
		return false
	})
	if err != nil || elapsed <= 0 || elapsed > 200*time.Millisecond || len(notices) == 0 || <-notices != "RATE 10400" {
		t.Fatalf("capture feedback: elapsed=%s err=%v", elapsed, err)
	}
	t.Logf("pressure to stdin and reply: %s", elapsed)
}

func TestLargeIDRPacingBudget(t *testing.T) {
	const size = 2 << 20
	n := (size + MaxUDPFragSize - 1) / MaxUDPFragSize
	n += (n + 3) / 4
	for _, fps := range []int{60, 90, 120} {
		burst, delay := udpFramePace(size, fps)
		budget := time.Second / time.Duration(fps) * 35 / 100
		if burst <= 6 || delay < 40*time.Microsecond || time.Duration(n/burst)*delay > budget {
			t.Errorf("fps=%d burst=%d delay=%s budget=%s", fps, burst, delay, budget)
		}
	}
}

func TestOldRelayCannotClearNewCapture(t *testing.T) {
	pipe := newCapturePipe(nil)
	s := &UDPServer{relayGeneration: 2, relayActive: true, relayPipe: pipe, wireVD: true, frontApp: "fixture", hostStatePath: t.TempDir() + "/state"}
	s.finishRelay(1)
	if !s.relayActive || s.relayPipe != pipe || !s.wireVD || s.frontApp != "fixture" {
		t.Fatal("new relay cleared")
	}
	s.finishRelay(2)
	if s.relayActive || s.relayPipe != nil || s.wireVD || s.frontApp != "" {
		t.Fatal("stale relay retained")
	}
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := os.Stat(s.hostStatePath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing final relay snapshot")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCaptureABRWithoutPipe(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("bin", 0700); err != nil {
		t.Fatal(err)
	}
	const helper = `#!/bin/sh
while IFS= read -r line; do
 if [ "$line" = "B 8000" ]; then printf '\000\000\000\001\000x'; fi
done
`
	if err := os.WriteFile("bin/visor-capture", []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	rates := make(chan int, 1)
	rates <- 8000
	got := false
	err := runCapture(ctx, 1, 60, 16000, 3840, streamOptions{v2: true, abr: true, codec: "hevc"}, nil, nil, rates, nil, nil, func(au []byte, flags byte) bool { got = string(au) == "x"; return false })
	if err != nil || !got {
		t.Fatal("nil control pipe interrupted ABR", err)
	}
}
