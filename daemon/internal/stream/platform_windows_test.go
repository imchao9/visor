//go:build windows

package stream

import (
	"strings"
	"testing"
)

func TestWindowsNegotiation(t *testing.T) {
	_, _, _, _, o := parseHello(strings.Fields("HELLO x 1 60 5000 1920 codec=hevc audio=1 fec=1 vd=1440x3200@2"))
	got := helloAck(1, 1920, 1080, platformOptions(o), false, false)
	if got != "ACK 1 1920 1080 INACK V2 CODEC=h264 AUDIO=0 FEC=1 MIC=0 VD=0" {
		t.Fatal(got)
	}
}
