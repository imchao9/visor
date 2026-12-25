package stream

import (
	"encoding/binary"
	"time"
)

const MaxUDPFragSize = 1180

// emit consumes the datagram synchronously. Both buffers are reused within an AU.
// v1 IH: magic, sequence, index, count, flags, display16.
// v2 INST: magic, sequence, index, count, flags, display8.
func packetize(au []byte, seq uint32, display int, flags byte, v2, fec bool, emit func([]byte)) {
	count := (len(au) + MaxUDPFragSize - 1) / MaxUDPFragSize
	if count == 0 || count > 65535 {
		return
	}
	be := binary.BigEndian
	pkt := make([]byte, 14+MaxUDPFragSize)
	var parity []byte
	head, offset := 13, 2
	if v2 {
		head, offset = 14, 4
		copy(pkt, "INST")
		pkt[12], pkt[13] = flags&3, byte(display)
		if fec {
			parity = make([]byte, 14+MaxUDPFragSize)
			copy(parity, "IFEC")
			be.PutUint32(parity[4:], seq)
			parity[11] = pkt[12]
		}
	} else {
		copy(pkt, "IH")
		pkt[10] = flags & 1
		be.PutUint16(pkt[11:], uint16(display))
	}
	be.PutUint32(pkt[offset:], seq)
	be.PutUint16(pkt[offset+6:], uint16(count))
	for start := 0; start < count; start += 4 {
		end := min(start+4, count)
		var xorLen, longest int
		if parity != nil {
			clear(parity[14:])
		}
		for i := start; i < end; i++ {
			frag := au[i*MaxUDPFragSize : min((i+1)*MaxUDPFragSize, len(au))]
			be.PutUint16(pkt[offset+4:], uint16(i))
			copy(pkt[head:], frag)
			emit(pkt[:head+len(frag)])
			if parity != nil {
				xorLen ^= len(frag)
				longest = max(longest, len(frag))
				for j, b := range frag {
					parity[14+j] ^= b
				}
			}
			if count > 18 && i > 0 && i%12 == 0 {
				time.Sleep(120 * time.Microsecond)
			}
		}
		if parity != nil {
			be.PutUint16(parity[8:], uint16(start))
			parity[10] = byte(end - start)
			be.PutUint16(parity[12:], uint16(xorLen))
			emit(parity[:14+longest])
		}
	}
}

func audioPacket(seq uint32, payload []byte) []byte {
	if len(payload) != 487 {
		return nil
	}
	p := make([]byte, 12+len(payload))
	copy(p, "IAUD")
	binary.BigEndian.PutUint32(p[4:], seq)
	binary.BigEndian.PutUint16(p[8:], 480)
	p[10], p[11] = 2, 1
	copy(p[12:], payload)
	return p
}
