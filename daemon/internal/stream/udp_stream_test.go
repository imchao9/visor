package stream

import (
	"net"
	"testing"
	"time"

	"github.com/imchao9/visor/daemon/internal/macos"
)

func TestKeyboardInputsAreDiscrete(t *testing.T) {
	for _, action := range []string{"wake_screen", "type", "type_enter", "hotkey", "press_key"} {
		if !macos.IsKeyboardInput(action) || !isDiscreteUDPAction(action) {
			t.Fatalf("keyboard action %q needs delivery confirmation and error reporting", action)
		}
	}
	if macos.IsKeyboardInput("click") || macos.IsKeyboardInput("scroll") {
		t.Fatal("pointer input must not report keyboard failure")
	}
}

func TestDiscreteUDPActionAndDedup(t *testing.T) {
	if isDiscreteUDPAction("move") || isDiscreteUDPAction("mouse_drag") || isDiscreteUDPAction("scroll") {
		t.Fatalf("continuous actions should not be marked discrete")
	}
	for _, act := range []string{"click", "double_click", "right_click", "mouse_down", "mouse_up", "hotkey", "type"} {
		if !isDiscreteUDPAction(act) {
			t.Fatalf("expected %s to be discrete", act)
		}
	}

	srv := &UDPServer{}
	now := time.Now()
	if srv.markDiscreteSeqSeen("10.0.0.2:1234", 1, now) {
		t.Fatalf("first seq=1 should not be duplicate")
	}
	if !srv.markDiscreteSeqSeen("10.0.0.2:1234", 1, now.Add(40*time.Millisecond)) {
		t.Fatalf("retry seq=1 within 2s should be deduplicated")
	}
	if srv.markDiscreteSeqSeen("10.0.0.2:1234", 1, now.Add(3*time.Second)) {
		t.Fatalf("seq=1 after 2s window should expire and be accepted")
	}
	srv.resetDiscreteDedup("10.0.0.2:1234")
	if srv.markDiscreteSeqSeen("10.0.0.2:1234", 1, now.Add(3*time.Second)) {
		t.Fatalf("seq=1 after HELLO reset should be accepted")
	}
}

func TestIsUsableLANIPv4FiltersProxyTUN(t *testing.T) {
	rejected := []string{"127.0.0.1", "169.254.10.20", "198.18.0.1", "198.19.12.34"}
	for _, raw := range rejected {
		if isUsableLANIPv4(net.ParseIP(raw)) {
			t.Fatalf("expected %s to be rejected from LAN addrs", raw)
		}
	}
	accepted := []string{"10.20.30.232", "192.168.1.88", "172.16.5.9"}
	for _, raw := range accepted {
		if !isUsableLANIPv4(net.ParseIP(raw)) {
			t.Fatalf("expected %s to be accepted as LAN addr", raw)
		}
	}
}

func TestBoundedTailWriter(t *testing.T) {
	w := &boundedTailWriter{max: 10}
	_, _ = w.Write([]byte("123456"))
	_, _ = w.Write([]byte("7890abcd\n"))
	if got := w.TailString(); got != "67890abcd" {
		t.Fatalf("expected tail '67890abcd', got %q", got)
	}
}
