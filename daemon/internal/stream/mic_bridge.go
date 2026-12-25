package stream

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"log"
	"os/exec"
	"sync"
	"time"
)

var imaSteps = [...]int{7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767}
var imaIndex = [...]int{-1, -1, -1, -1, 2, 4, 6, 8}

// Return the complete length-prefixed stdin record, including sample zero.
func decodeIMIC(p []byte, token string) (uint32, []byte) {
	hash := sha256.Sum256([]byte(token))
	if len(p) < 18 || len(p) > 8192 || string(p[:4]) != "IMIC" || [4]byte(p[4:8]) != [4]byte(hash[:4]) || p[12] != 1 || p[16] > 88 || p[17] != 0 {
		return 0, nil
	}
	le := binary.LittleEndian
	predictor, index := int(int16(le.Uint16(p[14:]))), int(p[16])
	out := make([]byte, 4+4*(len(p)-18))
	le.PutUint16(out, uint16(len(out)-2))
	le.PutUint16(out[2:], uint16(predictor))
	pos := 4
	for _, pair := range p[18:] {
		for _, code := range [2]byte{pair & 15, pair >> 4} {
			step := imaSteps[index]
			delta := step >> 3
			if code&4 != 0 {
				delta += step
			}
			if code&2 != 0 {
				delta += step >> 1
			}
			if code&1 != 0 {
				delta += step >> 2
			}
			if code&8 != 0 {
				delta = -delta
			}
			predictor = min(32767, max(-32768, predictor+delta))
			index = min(88, max(0, index+imaIndex[code&7]))
			le.PutUint16(out[pos:], uint16(predictor))
			pos += 2
		}
	}
	return binary.BigEndian.Uint32(p[8:]), out
}

type micBridge struct {
	frames chan []byte
	done   chan struct{}
	last   uint32
	seen   bool
}

func (m *micBridge) accept(p []byte, token string) {
	seq, pcm := decodeIMIC(p, token)
	if pcm == nil || (m.seen && int32(seq-m.last) <= 0) {
		return
	}
	m.last, m.seen = seq, true
	select {
	case m.frames <- pcm:
	default:
	}
}

var micWarning sync.Once

func micAvailable(bin string) bool {
	if bin == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, "--mic-probe").Run() == nil
}

func startMic(parent context.Context, bin string) *micBridge {
	ctx, cancel := context.WithCancel(parent)
	m := &micBridge{frames: make(chan []byte, 6), done: make(chan struct{})}
	ready := make(chan bool, 1)
	go func() {
		defer close(m.done)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "--mic-sink")
		in, err := cmd.StdinPipe()
		if err != nil {
			return
		}
		defer in.Close()
		stderr, err := cmd.StderrPipe()
		if err != nil || cmd.Start() != nil {
			return
		}
		defer func() { cancel(); _ = cmd.Wait() }()
		scanner := bufio.NewScanner(stderr)
		if !scanner.Scan() || scanner.Text() != "MIC_READY" {
			return
		}
		ready <- true
		go func() { _, _ = io.Copy(io.Discard, stderr); cancel() }()
		for {
			select {
			case <-ctx.Done():
				return
			case pcm := <-m.frames:
				if _, err := in.Write(pcm); err != nil {
					return
				}
			}
		}
	}()
	select {
	case <-ready:
		return m
	case <-m.done:
	case <-time.After(time.Second):
	}
	cancel()
	micWarning.Do(func() {
		log.Print("[mic] loopback output unavailable; check BlackHole, Remote Buddy, UURemote or VB-Cable")
	})
	return nil
}
