package stream

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"net"
	"net/netip"
	"sync/atomic"
	"time"
)

// IQ01 client random -> IR01 both randoms. Only an authenticated HELLO
// promotes a challenge. Never recreate a consumed session from a wire header.
type wireSession struct {
	peer       netip.AddrPort
	salt       []byte
	expires    time.Time
	tx, rx     cipher.AEAD
	seq        atomic.Uint64
	high, seen uint64 // single reader
}

func wireKey(token, label string, salt []byte) []byte {
	h := hmac.New(sha256.New, []byte(token))
	h.Write([]byte("Visor/UDP/1/" + label))
	h.Write(salt)
	return h.Sum(nil)
}

func newWire(token string, salt []byte, client bool) *wireSession {
	makeGCM := func(label string) cipher.AEAD {
		b, err := aes.NewCipher(wireKey(token, label, salt))
		if err != nil {
			panic(err)
		}
		c, err := cipher.NewGCM(b)
		if err != nil {
			panic(err)
		}
		return c
	}
	w := &wireSession{salt: bytes.Clone(salt), tx: makeGCM("s2c"), rx: makeGCM("c2s")}
	if client {
		w.tx, w.rx = w.rx, w.tx
	}
	return w
}

// Header: magic, inner type byte, server random, big endian sequence.
// The entire inner fragment (including IFEC metadata) is encrypted.
func (w *wireSession) seal(p []byte) []byte {
	seq := w.seq.Add(1)
	if seq == 0 || seq > 1<<63-1 || len(p) == 0 {
		return nil
	}
	h := make([]byte, 29, 45+len(p))
	copy(h, "IG01")
	h[4] = p[0]
	copy(h[5:], w.salt[16:])
	binary.BigEndian.PutUint64(h[21:], seq)
	var nonce [12]byte
	copy(nonce[4:], h[21:])
	return w.tx.Seal(h, nonce[:], p, h)
}

func (w *wireSession) open(p []byte) []byte {
	if len(p) <= 45 || string(p[:4]) != "IG01" || !bytes.Equal(p[5:21], w.salt[16:]) {
		return nil
	}
	n := binary.BigEndian.Uint64(p[21:29])
	if n == 0 || n > 1<<63-1 || n <= w.high && (w.high-n >= 64 || w.seen&(1<<(w.high-n)) != 0) {
		return nil
	}
	var nonce [12]byte
	copy(nonce[4:], p[21:29])
	b, err := w.rx.Open(nil, nonce[:], p[29:], p[:29])
	if err != nil || b[0] != p[4] {
		return nil
	}
	if n > w.high {
		w.seen <<= n - w.high
		w.high = n
	}
	w.seen |= 1 << (w.high - n)
	return b
}

func (s *UDPServer) writeSecure(p []byte, peer *net.UDPAddr) bool {
	if w := s.wire.Load(); w != nil && w.peer == peer.AddrPort() && len(p) > 0 {
		_, err := s.conn.WriteToUDP(w.seal(p), peer)
		return err == nil
	}
	return false
}

func (s *UDPServer) readSecure(p []byte, peer *net.UDPAddr) []byte {
	addr := peer.AddrPort()
	if len(p) == 20 && string(p[:4]) == "IQ01" {
		now := time.Now()
		if s.pendingWire == nil {
			s.pendingWire = make(map[netip.AddrPort]*wireSession)
		}
		for k, v := range s.pendingWire {
			if now.After(v.expires) {
				delete(s.pendingWire, k)
			}
		}
		w := s.pendingWire[addr]
		if w == nil || !bytes.Equal(w.salt[:16], p[4:]) {
			if len(s.pendingWire) >= 64 {
				return nil
			}
			salt := make([]byte, 32)
			copy(salt, p[4:])
			rand.Read(salt[16:])
			w = newWire(s.lanToken, salt, false)
			w.peer = addr
			w.expires = now.Add(5 * time.Second)
			s.pendingWire[addr] = w
		}
		_, _ = s.conn.WriteToUDP(append([]byte("IR01"), w.salt...), peer)
		return nil
	}
	if w := s.wire.Load(); w != nil && w.peer == addr && len(p) >= 21 && bytes.Equal(p[5:21], w.salt[16:]) {
		return w.open(p)
	}
	if w := s.pendingWire[addr]; w != nil && time.Now().Before(w.expires) {
		b := w.open(p)
		if bytes.HasPrefix(b, []byte("HELLO "+s.lanToken+" ")) {
			s.stopStream()
			s.resetDiscreteDedup(peer.String())
			s.wire.Store(w)
			clear(s.pendingWire)
			return b
		}
	}
	return nil
}
