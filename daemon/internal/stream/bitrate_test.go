package stream

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func testSocket(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestLiveBitrateNoRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.Mkdir("bin", 0700); err != nil {
		t.Fatal(err)
	}
	// Real stdin pipe and UDP loop, with a recorder in place of ScreenCaptureKit.
	const helper = `#!/bin/sh
if [ "$1" = "--mic-probe" ]; then exit 2; fi
echo "start $$" >> events
echo "VD_READY 1 3840 2160" >&2
while IFS= read -r line; do
 echo "$line" >> events
 if [ "$line" = "C 1" ]; then echo "CURTAIN 1" >&2; fi
done
`
	if err := os.WriteFile("bin/visor-capture", []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	s := &UDPServer{conn: testSocket(t), lanToken: "fixture"}
	client, other := testSocket(t), testSocket(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.readLoop(ctx) }()
	defer func() {
		cancel()
		s.conn.Close()
		<-done
		s.mu.Lock()
		s.hostStateVersion++
		s.mu.Unlock()
		s.hostStateWriteMu.Lock()
		s.hostStateWriteMu.Unlock()
	}()
	dst := s.conn.LocalAddr().(*net.UDPAddr)
	client.SetReadDeadline(time.Now().Add(time.Second))
	client.WriteToUDP(append([]byte("IQ01"), make([]byte, 16)...), dst)
	var reply [36]byte
	if n, _, err := client.ReadFromUDP(reply[:]); err != nil || n != 36 {
		t.Fatal("challenge", err)
	}
	wire := newWire(s.lanToken, reply[4:], true)
	send := func(c *net.UDPConn, msg string) {
		t.Helper()
		if _, err := c.WriteToUDP(wire.seal([]byte(msg)), s.conn.LocalAddr().(*net.UDPAddr)); err != nil {
			t.Fatal(err)
		}
	}
	hello := func(rate string) {
		t.Helper()
		send(client, "HELLO fixture 1 60 "+rate+" 3840 codec=hevc audio=1 fec=1 vd=3840x2160@2")
		var b [256]byte
		client.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, _, err := client.ReadFromUDP(b[:])
		if err != nil || !strings.HasPrefix(string(wire.open(b[:n])), "ACK 1 3840 2160 INACK V2") {
			t.Fatalf("ACK failed: %v", err)
		}
	}
	hello("15000")
	s.mu.Lock()
	first := s.keyFrameCh
	s.mu.Unlock()
	hello("21000")
	s.mu.Lock()
	same := first == s.keyFrameCh
	s.mu.Unlock()
	if !same {
		t.Fatal("bitrate-only HELLO replaced capture session")
	}
	wait := func(line string) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for {
			b, _ := os.ReadFile("events")
			if strings.Contains(string(b), line+"\n") {
				return
			}
			if time.Now().After(until) {
				t.Fatalf("missing %s: %q", line, b)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("B 21000")
	send(other, "BITRATE fixture 17000")
	send(client, "BITRATE invalid 18000")
	send(client, "BITRATE fixture broken")
	// A PONG from the same socket is a barrier for prior datagrams. Check
	// rejected updates before a valid rate can coalesce them away.
	send(client, "PING fixture 77")
	var pong [128]byte
	client.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err := client.ReadFromUDP(pong[:])
	if err != nil || string(wire.open(pong[:n])) != "PONG 77" {
		t.Fatal("control barrier failed")
	}
	s.mu.Lock()
	target := s.activeBitrate
	s.mu.Unlock()
	if target != 21000 {
		t.Fatal("unauthorized bitrate accepted")
	}
	send(client, "CURTAIN fixture 1")
	client.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err = client.ReadFromUDP(pong[:])
	if err != nil || string(wire.open(pong[:n])) != "CURTAIN 1" {
		t.Fatal("missing authenticated curtain receipt", err)
	}
	send(client, "BITRATE fixture 99999")
	wait("B 45000")
	send(client, "BITRATE fixture 400")
	wait("B 1500")
	send(client, "PLI fixture")
	wait("K")
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := os.ReadFile("events")
	if s.activeBitrate != 1500 || first != s.keyFrameCh || strings.Count(string(b), "start ") != 1 || !strings.HasSuffix(string(b), "B 21000\nC ?\nC 1\nB 45000\nB 1500\nK\n") {
		t.Fatalf("unexpected capture history %q", b)
	}
}
