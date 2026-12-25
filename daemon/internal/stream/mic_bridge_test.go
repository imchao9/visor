package stream

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"testing"
)

func TestIMICIMA(t *testing.T) {
	p := make([]byte, 18)
	copy(p, "IMIC")
	hash := sha256.Sum256([]byte("fixture"))
	copy(p[4:8], hash[:4])
	p[11], p[12] = 3, 1
	// Standard IMA vector from predictor 0: low nibble first, then negative sign.
	p = append(p, 0x77, 0x8f)
	seq, pcm := decodeIMIC(p, "fixture")
	if seq != 3 || !bytes.Equal(pcm, []byte{10, 0, 0, 0, 11, 0, 41, 0, 234, 255, 225, 255}) {
		t.Fatalf("IMA %v", pcm)
	}
	m := micBridge{frames: make(chan []byte, 2)}
	m.accept(p, "fixture")
	m.accept(p, "fixture")
	m.accept(p, "wrong")
	if len(m.frames) != 1 {
		t.Fatal("hash or duplicate")
	}
	for _, i := range []int{0, 4, 12, 16, 17} {
		bad := bytes.Clone(p)
		bad[i] = 255
		if _, v := decodeIMIC(bad, "fixture"); v != nil {
			t.Fatal(i)
		}
	}
	if _, v := decodeIMIC(p[:17], "fixture"); v != nil {
		t.Fatal("short")
	}
}

// Encode one mono block with an independent greedy IMA quantizer. This tests
// both signs, saturation, index adaptation, low-first packing and seq wrap.
func TestIMICRoundTrip(t *testing.T) {
	samples := []int{-1234, -1230, -1240, -1250, -1220, -1190, -1130, -1000, -980}
	p := make([]byte, 18)
	copy(p, "IMIC")
	hash := sha256.Sum256([]byte("fixture"))
	copy(p[4:], hash[:4])
	p[12] = 1
	pred, idx := samples[0], 0
	binary.LittleEndian.PutUint16(p[14:], uint16(pred))
	for i, x := range samples[1:] {
		code := byte(0)
		sign := 1
		if x < pred {
			code = 8
			sign = -1
		}
		step := imaSteps[idx]
		diff := (x - pred) * sign
		change := step / 8
		for mask := byte(4); mask != 0; mask >>= 1 {
			if diff >= step {
				code |= mask
				diff -= step
				change += step
			}
			step /= 2
		}
		pred = min(32767, max(-32768, pred+change*sign))
		idx = min(88, max(0, idx+imaIndex[code&7]))
		if i%2 == 0 {
			p = append(p, code)
		} else {
			p[len(p)-1] |= code << 4
		}
	}
	_, pcm := decodeIMIC(p, "fixture")
	if int(binary.LittleEndian.Uint16(pcm)) != 2*len(samples) {
		t.Fatal("PCM length")
	}
	for i, x := range samples {
		got := int(int16(binary.LittleEndian.Uint16(pcm[2+2*i:])))
		if got-x > 16 || x-got > 16 {
			t.Fatalf("sample %d got %d want near %d", i, got, x)
		}
	}
	m := micBridge{frames: make(chan []byte, 2), last: ^uint32(0), seen: true}
	m.accept(p, "fixture")
	if len(m.frames) != 1 {
		t.Fatal("sequence wrap")
	}
	p[16] = 88
	binary.LittleEndian.PutUint16(p[14:], 32767)
	p[18] = 0xf7
	_, pcm = decodeIMIC(p, "fixture")
	if binary.LittleEndian.Uint16(pcm[4:]) != 32767 {
		t.Fatal("predictor overflow")
	}
}
