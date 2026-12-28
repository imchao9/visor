package stream

import "encoding/binary"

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

// Version 1 is stereo IMA (10 ms). Version 2 is one 5 ms Opus packet,
// negotiated explicitly. A legacy capture helper can still emit IMA.
func (o streamOptions) validAudio(flags byte, au []byte) bool {
	return o.audio && ((flags == 0x80 && len(au) == 487) ||
		(o.opus && flags == 0x81 && len(au) > 0 && len(au) <= MaxUDPFragSize))
}

func captureAudioPacket(flags byte, seq uint32, au []byte, relay bool) []byte {
	if flags == 0x80 {
		if !relay {
			return audioPacket(seq, au)
		}
		p := make([]byte, 5+len(au))
		p[0] = relayTypeAudio
		binary.BigEndian.PutUint32(p[1:], seq)
		copy(p[5:], au)
		return p
	}
	// Keep IAUD intact on the new relay type, including the sample count and version.
	offset := bit(relay)
	p := make([]byte, offset+12+len(au))
	if relay {
		p[0] = relayTypeOpus
	}
	h := p[offset:]
	copy(h, "IAUD")
	binary.BigEndian.PutUint32(h[4:], seq)
	binary.BigEndian.PutUint16(h[8:], 240)
	h[10], h[11] = 2, 2
	copy(h[12:], au)
	return p
}
