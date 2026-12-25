package stream

import (
	"bytes"
	"encoding/hex"
	"net"
	"testing"
)

func TestWireInterop(t *testing.T) {
	salt := make([]byte, 32)
	for i := range salt {
		salt[i] = byte(i)
	}
	if hex.EncodeToString(wireKey("fixture", "c2s", salt)) != "f070944149ca511f9d0d0c805134f71f8fb864a84d29f8624e0d2d5556d57086" {
		t.Fatal("KDF")
	}
	a, b := newWire("fixture", salt, true), newWire("fixture", salt, false)
	p := a.seal([]byte("INPUT 42"))
	if hex.EncodeToString(p) != "4947303149101112131415161718191a1b1c1d1e1f000000000000000172e47075079534eb170cbafde9420c7a5a7daab057b792e4" {
		t.Fatal("ciphertext")
	}
	if a.open(p) != nil {
		t.Fatal("reflection")
	}
	for i := range p {
		p[i] ^= 1
		if b.open(p) != nil {
			t.Fatal("modified", i)
		}
		p[i] ^= 1
	}
	if string(b.open(a.seal([]byte("second")))) != "second" || string(b.open(p)) != "INPUT 42" || b.open(p) != nil {
		t.Fatal("window")
	}
	old := a.seal([]byte("old"))
	for range 64 {
		if b.open(a.seal([]byte("new"))) == nil {
			t.Fatal("fresh")
		}
	}
	if b.open(old) != nil {
		t.Fatal("expired")
	}
}
func TestWakeTarget(t *testing.T) {
	mac, _ := net.ParseMAC("02:01:02:03:04:05")
	n := net.Interface{Name: "en0", Flags: net.FlagUp, HardwareAddr: mac}
	ip := &net.IPNet{IP: net.ParseIP("192.168.2.12"), Mask: net.CIDRMask(23, 32)}
	target, ok := wakeTarget(n, ip)
	if !ok || target.Broadcast != "192.168.3.255" || target.MAC != mac.String() {
		t.Fatal(target)
	}
	for _, name := range []string{"lo0", "utun1", "bridge0", "awdl0", "llw0", "vmenet1", "enx"} {
		n.Name = name
		if physicalNIC(n) {
			t.Fatal(name)
		}
	}
	n.Name = "en1"
	n.HardwareAddr[0] = 1
	if physicalNIC(n) {
		t.Fatal("multicast")
	}
}
func BenchmarkWireRoundTrip(b *testing.B) {
	salt := make([]byte, 32)
	a, c := newWire("fixture", salt, false), newWire("fixture", salt, true)
	data := make([]byte, 1194)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if !bytes.Equal(c.open(a.seal(data)), data) {
			b.Fatal("mismatch")
		}
	}
}
