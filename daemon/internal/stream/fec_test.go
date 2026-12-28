package stream

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestGroupedXORRecovery(t *testing.T) {
	be := binary.BigEndian
	for _, size := range []int{1, 1180, 1181, 3 * 1180, 4 * 1180, 4*1180 + 19, 7*1180 + 37, 10*1180 + 1, 2 << 20} {
		au := make([]byte, size)
		for i := range au {
			au[i] = byte(i*43 + i/17)
		}
		var data, parity [][]byte
		count := (size + 1179) / 1180
		tx, rx := newWire("fixture", make([]byte, 32), false), newWire("fixture", make([]byte, 32), true)
		packetize(au, 0x01020304, 2, 3, true, true, func(p []byte) {
			p = rx.open(tx.seal(p))
			if p == nil {
				t.Fatal("unauthenticated fragment")
			}
			if len(p) > 1194 || be.Uint32(p[4:]) != 0x01020304 {
				t.Fatal("size or frame id")
			}
			switch string(p[:4]) {
			case "INST":
				if int(be.Uint16(p[8:])) != len(data) || int(be.Uint16(p[10:])) != count || p[12] != 3 || p[13] != 2 {
					t.Fatal("INST header")
				}
				data = append(data, bytes.Clone(p[14:]))
			case "IFEC":
				parity = append(parity, bytes.Clone(p))
			default:
				t.Fatal("magic")
			}
		})
		if len(data) != count || len(parity) != (count+3)/4 || !bytes.Equal(bytes.Join(data, nil), au) {
			t.Fatal("packet counts or reassembly")
		}
		for g, p := range parity {
			start := int(be.Uint16(p[8:]))
			n := int(p[10])
			if start != g*4 || n != min(4, count-start) || p[11] != 3 || len(p) != 14+len(data[start]) {
				t.Fatal("IFEC header")
			}
			for lost := start; lost < start+n; lost++ {
				recovered := bytes.Clone(p[14:])
				length := int(be.Uint16(p[12:]))
				for i := start; i < start+n; i++ {
					if i == lost {
						continue
					}
					length ^= len(data[i])
					for j, v := range data[i] {
						recovered[j] ^= v
					}
				}
				if length != len(data[lost]) || !bytes.Equal(recovered[:length], data[lost]) {
					t.Fatalf("size %d lost %d", size, lost)
				}
			}
		}
	}
}

func TestLegacyIHAndIAUD(t *testing.T) {
	var packets [][]byte
	packetize([]byte{42}, 9, 258, 3, false, true, func(p []byte) { packets = append(packets, bytes.Clone(p)) })
	if len(packets) != 1 || !bytes.Equal(packets[0], []byte{'I', 'H', 0, 0, 0, 9, 0, 0, 0, 1, 1, 1, 2, 42}) {
		t.Fatal("legacy wire")
	}
	payload := bytes.Repeat([]byte{42}, 487)
	p := audioPacket(5, payload)
	if !bytes.Equal(p[:12], []byte{'I', 'A', 'U', 'D', 0, 0, 0, 5, 1, 224, 2, 1}) || !bytes.Equal(p[12:], payload) || audioPacket(1, nil) != nil {
		t.Fatal("audio framing")
	}
}
