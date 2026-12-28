package stream

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	DefaultUDPPort = 18912
)

// FindCaptureBinary locates the bundled capture helper.
func FindCaptureBinary() string {
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), captureName)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	for _, cand := range captureFallbacks {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

type boundedTailWriter struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (w *boundedTailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.max <= 0 {
		return len(p), nil
	}
	if len(p) >= w.max {
		w.buf = append(w.buf[:0], p[len(p)-w.max:]...)
		return len(p), nil
	}
	if len(w.buf)+len(p) > w.max {
		drop := len(w.buf) + len(p) - w.max
		w.buf = append(w.buf[drop:], p...)
	} else {
		w.buf = append(w.buf, p...)
	}
	return len(p), nil
}

func (w *boundedTailWriter) TailString() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.TrimSpace(string(w.buf))
}

// RunH264Capture spawns visor-capture and streams Annex-B H.264 access units to onFrame until ctx is cancelled.
func RunH264Capture(
	ctx context.Context,
	display, fps, bitrateKbps, maxWidth int,
	keyFrameCh <-chan struct{},
	onFrame func(au []byte, keyFrame bool) bool,
) (captureErr error) {
	return runCapture(ctx, display, fps, bitrateKbps, maxWidth, streamOptions{}, nil, keyFrameCh, nil, nil, nil, func(au []byte, flags byte) bool {
		return flags == 0x80 || onFrame(au, flags&1 != 0)
	})
}

func runCapture(ctx context.Context, display, fps, bitrateKbps, maxWidth int, opts streamOptions, curtain *capturePipe, keyFrameCh <-chan struct{}, bitrateCh <-chan int, onDisplay func(bool, int, int, int), onApp func(string, string), onFrame func([]byte, byte) bool) (captureErr error) {
	bin := FindCaptureBinary()
	if bin == "" {
		return fmt.Errorf("visor-capture binary not found")
	}
	if display <= 0 {
		display = 1
	}
	if fps <= 0 {
		fps = 24
	}
	if bitrateKbps <= 0 {
		bitrateKbps = 900
	}
	if maxWidth <= 0 {
		maxWidth = 1280
	}

	abr := newStreamRate(bitrateKbps, time.Now())
	if opts.abr {
		bitrateKbps = abr.current
		if curtain != nil {
			curtain.rate.Store(int32(bitrateKbps))
		}
	}
	cmd := exec.CommandContext(ctx, bin,
		"-d", strconv.Itoa(display),
		"-f", strconv.Itoa(fps),
		"-b", strconv.Itoa(bitrateKbps),
		"-w", strconv.Itoa(maxWidth),
	)
	if opts.v2 {
		cmd.Args = append(cmd.Args, "--codec", opts.codec)
	}
	if opts.audio {
		cmd.Args = append(cmd.Args, "--audio")
		if opts.opus {
			cmd.Args = append(cmd.Args, "--opus")
		}
	}
	if opts.vd != "" {
		cmd.Args = append(cmd.Args, "--virtual-display", opts.vd)
	}
	configureCapture(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = stdout.Close()
		return err
	}
	stderrTail := &boundedTailWriter{max: 2048}
	cmd.Stderr = stderrTail
	if onDisplay != nil || onApp != nil {
		wantsVD := opts.vd != "" && opts.vd != "off" && opts.vd != "scale4k"
		cmd.Stderr = io.MultiWriter(stderrTail, &displayReporter{wantsVD: wantsVD, report: onDisplay, curtain: curtain, reportApp: onApp})
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	stopKeyWriter := make(chan struct{})
	var keyWriter sync.WaitGroup
	defer func() {
		close(stopKeyWriter)
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		keyWriter.Wait()
		// Wait drains stderr so EOF includes the final ScreenCaptureKit error.
		if captureErr != nil {
			if tail := stderrTail.TailString(); tail != "" {
				captureErr = fmt.Errorf("%w (stderr: %s)", captureErr, tail)
			}
		}
	}()

	// Serialize PLI and bitrate commands on one stdin writer.
	if keyFrameCh != nil || bitrateCh != nil {
		var pressure, activity <-chan struct{}
		var commands <-chan string
		if curtain != nil {
			commands = curtain.commands
			pressure, activity = curtain.pressure, curtain.activity
		}
		keyWriter.Go(func() {
			var tick <-chan time.Time
			if opts.abr {
				ticker := time.NewTicker(100 * time.Millisecond)
				defer ticker.Stop()
				tick = ticker.C
			}
			change := func(target int, slow, pli bool) error {
				rate := target
				if opts.abr {
					rate = abr.step(time.Now(), target, slow, pli)
					if rate == bitrateKbps {
						return nil
					}
				} else if target == 0 {
					return nil
				}
				_, err := fmt.Fprintf(stdin, "B %d\n", rate)
				if err == nil && opts.abr {
					bitrateKbps = rate
					if curtain != nil {
						curtain.rate.Store(int32(rate))
						if curtain.report != nil {
							curtain.report(fmt.Sprintf("RATE %d", rate))
						}
					}
				}
				return err
			}
			for {
				select {
				case <-ctx.Done():
					return
				case <-stopKeyWriter:
					return
				case command := <-commands:
					if _, err := fmt.Fprintln(stdin, "C "+command); err != nil {
						return
					}
				case <-activity:
					if _, err := io.WriteString(stdin, "I\n"); err != nil {
						return
					}
				case <-pressure:
					if change(0, true, false) != nil {
						return
					}
				case <-tick:
					if change(0, false, false) != nil {
						return
					}
				case rate := <-bitrateCh:
					if change(rate, false, false) != nil {
						return
					}
				case _, ok := <-keyFrameCh:
					if !ok {
						return
					}
					if change(0, false, true) != nil {
						return
					}
					if _, err := stdin.Write([]byte("K\n")); err != nil {
						return
					}
				}
			}
		})
	}

	reader := bufio.NewReaderSize(stdout, 256*1024)
	var hdr [5]byte
	for {
		if _, err := io.ReadFull(reader, hdr[:]); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		frameLen := binary.BigEndian.Uint32(hdr[0:4])
		flags := hdr[4]
		if frameLen == 0 || frameLen > 8*1024*1024 {
			return fmt.Errorf("invalid capture frame length: %d", frameLen)
		}
		au := make([]byte, frameLen)
		if _, err := io.ReadFull(reader, au); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if !onFrame(au, flags) {
			return nil
		}
	}
}

// RunH264CaptureWithRetry restarts failed captures while the viewer's stream context is active.
// onRestart runs just before launching a replacement capture.
func RunH264CaptureWithRetry(
	ctx context.Context,
	label string,
	display, fps, bitrateKbps, maxWidth int,
	keyFrameCh <-chan struct{},
	onRestart func(),
	onFrame func(au []byte, keyFrame bool) bool,
) {
	retryH264Capture(ctx, label, onRestart, func() error {
		return RunH264Capture(ctx, display, fps, bitrateKbps, maxWidth, keyFrameCh, onFrame)
	})
}

func retryH264Capture(ctx context.Context, label string, onRestart func(), run func() error) {
	delays := [...]time.Duration{700 * time.Millisecond, 1500 * time.Millisecond, 3 * time.Second}
	delayIndex := 0
	var lastLog time.Time
	for ctx.Err() == nil {
		started := time.Now()
		err := run()
		if err == nil || ctx.Err() != nil {
			return
		}

		now := time.Now()
		healthyRun := now.Sub(started) >= 5*time.Second
		if healthyRun {
			delayIndex = 0
		}
		delay := delays[delayIndex]
		if healthyRun || lastLog.IsZero() || now.Sub(lastLog) >= 10*time.Second {
			log.Printf("[%s] capture failed; retrying in %s: %s", label, delay, strings.Join(strings.Fields(err.Error()), " "))
			lastLog = now
		}
		delayIndex = min(delayIndex+1, len(delays)-1)

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if ctx.Err() == nil && onRestart != nil {
			onRestart()
		}
	}
}

// UDPServer handles direct UDP LAN & UDP P2P H.264 video streaming + instant remote input (0 cloud server traffic!).
type UDPServer struct {
	sky         skyReplies
	conn        *net.UDPConn
	port        int
	lanToken    string
	wire        atomic.Pointer[wireSession]
	pendingWire map[netip.AddrPort]*wireSession
	lanAddrs    []string

	mu                 sync.Mutex
	activePeer         *net.UDPAddr
	lastPing           time.Time
	streamCancel       context.CancelFunc
	curtain            *capturePipe
	relayPipe          *capturePipe
	keyFrameCh         chan struct{}
	bitrateCh          chan int
	activeDisplay      int
	activeFPS          int
	activeBitrate      int
	activeWidth        int
	frameSeq           uint32
	audioSeq           uint32
	options            streamOptions
	ack                string
	wireDisplay        int
	wireWidth          int
	wireHeight         int
	wireVD             bool
	frontApp           string
	transferPort       int
	hostStateWriteMu   sync.Mutex
	hostStateVersion   uint64
	hostStatePath      string
	lastHostStateWrite time.Time
	relayCancel        context.CancelFunc
	relayGeneration    uint64
	relayActive        bool
	mic                *micBridge
	micPeer            string
	micCancel          context.CancelFunc
	micGeneration      uint64

	stunMu   sync.Mutex
	stunWait chan string

	discreteMu      sync.Mutex
	discretePeer    string
	seenDiscreteSeq map[uint64]time.Time

	errLogMu        sync.Mutex
	lastInputErrKey string
	lastInputErrAt  time.Time
	inputErrRepeat  int

	onInputErr func(action string, err error)
}

func (s *UDPServer) logInputErrorThrottled(actionName string, err error) {
	if err == nil {
		return
	}
	errStr := err.Error()
	key := actionName + "|" + errStr
	if strings.Contains(errStr, "NEED_ACCESSIBILITY") {
		key = "NEED_ACCESSIBILITY"
	}
	now := time.Now()
	s.errLogMu.Lock()
	shouldLog := key != s.lastInputErrKey || now.Sub(s.lastInputErrAt) >= 60*time.Second
	repeat := s.inputErrRepeat
	if shouldLog {
		s.lastInputErrKey = key
		s.lastInputErrAt = now
		s.inputErrRepeat = 0
	} else {
		s.inputErrRepeat++
	}
	s.errLogMu.Unlock()
	if shouldLog {
		if repeat > 0 {
			log.Printf("[udp] input %s failed (repeated %dx in last 60s): %v", actionName, repeat, err)
		} else {
			log.Printf("[udp] input %s failed: %v", actionName, err)
		}
	}
}

func isDiscreteUDPAction(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "move", "mouse_drag", "scroll":
		return false
	default:
		return true
	}
}

// markDiscreteSeqSeen returns true if this (peer, seq) was already processed within the last 2s.
func (s *UDPServer) markDiscreteSeqSeen(peerKey string, seq uint64, now time.Time) bool {
	if seq == 0 {
		return false
	}
	s.discreteMu.Lock()
	defer s.discreteMu.Unlock()
	if s.seenDiscreteSeq == nil || s.discretePeer != peerKey {
		s.discretePeer = peerKey
		s.seenDiscreteSeq = make(map[uint64]time.Time, 32)
	}
	if prev, ok := s.seenDiscreteSeq[seq]; ok && now.Sub(prev) < 2*time.Second {
		return true
	}
	if len(s.seenDiscreteSeq) >= 64 {
		for k, ts := range s.seenDiscreteSeq {
			if now.Sub(ts) >= 2*time.Second {
				delete(s.seenDiscreteSeq, k)
			}
		}
	}
	s.seenDiscreteSeq[seq] = now
	return false
}

func (s *UDPServer) resetDiscreteDedup(peerKey string) {
	s.discreteMu.Lock()
	s.discretePeer = peerKey
	s.seenDiscreteSeq = make(map[uint64]time.Time, 32)
	s.discreteMu.Unlock()
}

func NewUDPServer() (*UDPServer, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: DefaultUDPPort})
	if err != nil {
		conn, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if err != nil {
			return nil, err
		}
	}
	_ = conn.SetWriteBuffer(8 * 1024 * 1024)
	_ = conn.SetReadBuffer(4 * 1024 * 1024)

	port := conn.LocalAddr().(*net.UDPAddr).Port
	tokBytes := make([]byte, 32)
	_, _ = rand.Read(tokBytes)

	s := &UDPServer{
		conn:          conn,
		port:          port,
		lanToken:      hex.EncodeToString(tokBytes),
		lanAddrs:      discoverLANAddrs(port),
		hostStatePath: hostStateFilePath(),
	}
	s.mu.Lock()
	s.publishHostStateLocked(true)
	s.mu.Unlock()
	return s, nil
}

func (s *UDPServer) Port() int { return s.port }

func (s *UDPServer) TransferToken() string {
	return hex.EncodeToString(wireKey(s.lanToken, "transfer", nil))
}

func (s *UDPServer) Token() string { return s.lanToken }

func (s *UDPServer) LANAddrs() []string { return discoverLANAddrs(s.port) }

// SetInputErrorHandler registers a callback invoked when an async UDP remote input fails on macOS.
func (s *UDPServer) SetInputErrorHandler(fn func(action string, err error)) {
	s.mu.Lock()
	s.onInputErr = fn
	s.mu.Unlock()
}

// IsStreaming reports whether a direct UDP H.264 stream is currently active.
func (s *UDPServer) IsStreaming() bool {
	s.mu.Lock()
	active := s.streamCancel != nil
	s.mu.Unlock()
	return active
}

func (s *UDPServer) Start(ctx context.Context) {
	macos.SetTextFocusHandler(func(focused bool) {
		s.mu.Lock()
		peer := s.activePeer
		active := s.streamCancel != nil && peer != nil
		s.mu.Unlock()
		if !active {
			return
		}
		if focused {
			s.writeSecure([]byte("FOCUS TEXT"), peer)
		} else {
			s.writeSecure([]byte("FOCUS NONE"), peer)
		}
	})
	_ = s.conn.SetWriteBuffer(4 * 1024 * 1024)
	_ = s.conn.SetReadBuffer(2 * 1024 * 1024)
	go s.readLoop(ctx)
	go s.watchdogLoop(ctx)
	log.Printf("[udp] direct video server listening on :%d (LAN: %v)", s.port, s.lanAddrs)
}

// DiscoverPublicAddr sends a standard RFC 5389 STUN Binding Request on our UDP socket to learn public IP:Port for P2P hole-punching.
func (s *UDPServer) DiscoverPublicAddr() string {
	s.stunMu.Lock()
	ch := make(chan string, 1)
	s.stunWait = ch
	s.stunMu.Unlock()
	defer func() {
		s.stunMu.Lock()
		s.stunWait = nil
		s.stunMu.Unlock()
	}()

	// RFC 5389 STUN Binding Request (20 bytes)
	var req [20]byte
	binary.BigEndian.PutUint16(req[0:2], 0x0001)     // Binding Request
	binary.BigEndian.PutUint16(req[2:4], 0x0000)     // Length 0
	binary.BigEndian.PutUint32(req[4:8], 0x2112A442) // Magic Cookie
	_, _ = rand.Read(req[8:20])

	for _, host := range []string{"stun.miwifi.com:3478", "stun.l.google.com:19302"} {
		if addr, err := net.ResolveUDPAddr("udp4", host); err == nil {
			_, _ = s.conn.WriteToUDP(req[:], addr)
		}
	}

	select {
	case mapped := <-ch:
		return mapped
	case <-time.After(1500 * time.Millisecond):
		return ""
	}
}

// PunchTo sends lightweight UDP NAT hole-punch probes toward a remote peer's public IP:Port.
func (s *UDPServer) PunchTo(peerAddrStr string) {
	addr, err := net.ResolveUDPAddr("udp4", strings.TrimSpace(peerAddrStr))
	if err != nil {
		return
	}
	go func() {
		for i := 0; i < 6; i++ {
			_, _ = s.conn.WriteToUDP([]byte("PUNCH"), addr)
			time.Sleep(120 * time.Millisecond)
		}
	}()
}

func (s *UDPServer) readLoop(ctx context.Context) {
	buf := make([]byte, 8240)
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, peer, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				s.stopStream()
				_ = s.conn.Close()
				return
			}
			continue
		}
		if n < 4 || n > 8237 {
			continue
		}
		// Check for STUN Binding Response (first 2 bytes = 0x0101, magic cookie at [4:8])
		if n >= 20 && buf[0] == 0x01 && buf[1] == 0x01 && binary.BigEndian.Uint32(buf[4:8]) == 0x2112A442 {
			if mapped := parseSTUNXorMapped(buf[:n]); mapped != "" {
				s.stunMu.Lock()
				if s.stunWait != nil {
					select {
					case s.stunWait <- mapped:
					default:
					}
				}
				s.stunMu.Unlock()
			}
			continue
		}

		if string(buf[:n]) == "PUNCH" {
			_, _ = s.conn.WriteToUDP([]byte("PUNCH_ACK"), peer)
			continue
		}
		plain := s.readSecure(buf[:n], peer)
		if len(plain) < 4 {
			continue
		}
		n = copy(buf, plain)
		if string(buf[:4]) == "IMIC" {
			s.receiveMic(peer, buf[:n])
			continue
		}
		msg := strings.TrimSpace(string(buf[:n]))

		fields := strings.SplitN(msg, " ", 3)
		if len(fields) < 2 || fields[1] != s.lanToken {
			continue
		}

		switch fields[0] {
		case "HELLO":
			disp, fps, bitrate, width, opts := parseHello(strings.Fields(msg))
			opts = platformOptions(opts)
			s.startOrUpdateStream(ctx, peer, disp, fps, bitrate, width, opts)
		case "SKYDIVE":
			if len(fields) == 3 {
				s.skydive(ctx, peer, fields[2])
			}
		case "BITRATE":
			if len(fields) == 3 {
				if rate, err := strconv.Atoi(fields[2]); err == nil {
					s.mu.Lock()
					if s.streamCancel != nil && s.activePeer != nil && s.activePeer.AddrPort() == peer.AddrPort() {
						s.updateBitrateLocked(rate)
					}
					s.mu.Unlock()
				}
			}
		case "CURTAIN":
			if len(fields) == 3 {
				s.mu.Lock()
				s.curtain.send(fields[2])
				s.mu.Unlock()
			}
		case "PING":
			s.mu.Lock()
			if s.activePeer != nil && s.activePeer.String() == peer.String() {
				s.lastPing = time.Now()
				s.curtain.send("?")
				s.publishHostStateLocked(false)
			}
			s.mu.Unlock()
			s.writeSecure([]byte(pong(fields)), peer)

		case "SLOW":
			s.mu.Lock()
			if s.activePeer != nil && s.activePeer.AddrPort() == peer.AddrPort() {
				s.curtain.signal(true)
			}
			s.mu.Unlock()
		case "PLI":
			s.mu.Lock()
			ch := s.keyFrameCh
			s.mu.Unlock()
			if ch != nil {
				select {
				case ch <- struct{}{}:
				default:
				}
			}

		case "STOP":
			s.stopStream()

		case "INPUT":
			if len(fields) >= 3 {
				var act protocol.ComputerUseAction
				if err := json.Unmarshal([]byte(fields[2]), &act); err != nil {
					log.Printf("[udp] input json error: %v", err)
					continue
				}
				if isDiscreteUDPAction(act.Action) && act.Seq > 0 {
					// Immediately acknowledge discrete inputs (click/double_click/right_click/mouse_down/mouse_up)
					// and deduplicate retries so Wi-Fi video bursts never lose a tap or double-click.
					s.writeSecure([]byte(fmt.Sprintf("INACK %d", act.Seq)), peer)
					if s.markDiscreteSeqSeen(peer.String(), act.Seq, time.Now()) {
						continue
					}
				}
				// Route UDP inputs from the active viewer directly to the currently streamed display
				// (essential when streaming a macOS virtual extended display where wireDisplay >= 2).
				s.mu.Lock()
				wireDisp := s.wireDisplay
				isActivePeer := s.activePeer != nil && s.activePeer.String() == peer.String()
				if isActivePeer {
					s.curtain.signal(false)
				}
				s.mu.Unlock()
				if isActivePeer && wireDisp > 0 {
					act.Display = wireDisp
				}
				// Enqueue synchronously in arrival order into the single ordered coalescing worker
				// (avoids per-packet goroutine races where mouse_drag overtakes mouse_down or mouse_up).
				actionName := act.Action
				macos.EnqueueGUIAction(act, func(err error) {
					s.logInputErrorThrottled(actionName, err)
					if macos.IsKeyboardInput(actionName) {
						s.writeSecure([]byte("KEYBOARD_ERROR"), peer)
					}
					s.mu.Lock()
					cb := s.onInputErr
					s.mu.Unlock()
					if cb != nil {
						cb(actionName, err)
					}
				})
			}
		}
	}
}

func (s *UDPServer) watchdogLoop(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			expired := s.streamCancel != nil && time.Since(s.lastPing) > 12*time.Second
			if expired {
				log.Printf("[udp] viewer keepalive expired; stopping video stream")
				s.stopStreamLocked()
			}
			s.mu.Unlock()
		}
	}
}

func (s *UDPServer) stopStream() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopStreamLocked()
}

func (s *UDPServer) stopStreamLocked() {
	s.wire.Store(nil)
	if s.streamCancel != nil {
		s.streamCancel()
		s.streamCancel = nil
	}
	s.closeMicLocked()
	s.activePeer = nil
	s.curtain = nil
	s.keyFrameCh = nil
	s.bitrateCh = nil
	s.wireVD = false
	s.frontApp = ""
	s.publishHostStateLocked(true)
}

// Only the latest target matters when the encoder is busy. The receiver can
// drain concurrently, but producers are serialized by s.mu.
func (s *UDPServer) updateBitrateLocked(rate int) {
	rate = min(relayMaxBitrateKbps, max(relayMinBitrateKbps, rate))
	if s.bitrateCh == nil || rate == s.activeBitrate {
		return
	}
	s.activeBitrate = rate
	select {
	case <-s.bitrateCh:
	default:
	}
	s.bitrateCh <- rate
	s.publishHostStateLocked(true)
}

func (s *UDPServer) startOrUpdateStream(parentCtx context.Context, peer *net.UDPAddr, disp, fps, bitrate, width int, opts streamOptions) {
	s.mu.Lock()
	same := s.streamCancel != nil &&
		s.activePeer != nil && s.activePeer.String() == peer.String() &&
		s.activeDisplay == disp && s.activeFPS == fps &&
		s.activeWidth == width && s.options == opts
	if same {
		s.lastPing = time.Now()
		ch := s.keyFrameCh
		if bitrate != s.activeBitrate {
			s.updateBitrateLocked(bitrate)
			ch = nil // A rate change needs no IDR.
		}
		ack := s.ack
		s.mu.Unlock()
		if ack != "" {
			s.writeSecure([]byte(ack), peer)
		}
		if ch != nil {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		return
	}
	if s.streamCancel != nil {
		s.streamCancel()
	}
	streamCtx, cancel := context.WithCancel(parentCtx)
	kfCh := make(chan struct{}, 2)
	s.streamCancel = cancel
	s.activePeer = peer
	s.lastPing = time.Now()
	s.keyFrameCh = kfCh
	curtain := newCapturePipe(func(line string) {
		if streamCtx.Err() == nil {
			s.writeSecure([]byte(line), peer)
		}
	})
	s.curtain = curtain
	rates := make(chan int, 1)
	s.bitrateCh = rates
	s.activeDisplay = disp
	s.activeFPS = fps
	s.activeBitrate = bitrate
	s.activeWidth = width
	s.options = opts
	s.ack = ""
	s.wireDisplay = disp
	if s.micPeer != "" && s.micPeer != peer.String() {
		s.closeMicLocked()
	}
	s.mu.Unlock()

	log.Printf("[udp] starting %s stream -> %s (display=%d %dpx@%dfps %dkbps)", opts.codec, peer.String(), disp, width, fps, bitrate)
	diag.Record("udp", "stream_start", map[string]any{
		"peer": peer.String(), "disp": disp, "width": width, "fps": fps, "kbps": bitrate,
	})
	go func() {
		defer cancel()
		mic := opts.v2 && micAvailable(FindCaptureBinary())
		respond := func(vd bool, w, h, vdDisp int) {
			d := disp
			if vd && vdDisp >= 1 {
				d = vdDisp
			} else if opts.vd != "" && !vd {
				d = 1
			}
			ack := helloAck(d, w, h, opts, mic, vd)
			s.mu.Lock()
			defer s.mu.Unlock()
			if streamCtx.Err() == nil && s.keyFrameCh == kfCh {
				s.ack = ack
				s.wireDisplay = d
				s.wireWidth = w
				s.wireHeight = h
				s.wireVD = vd
				s.lanAddrs = discoverLANAddrs(s.port)
				s.publishHostStateLocked(true)
				s.writeSecure([]byte(ack), peer)
			}
		}
		var report func(bool, int, int, int)
		if opts.v2 {
			report = respond
		} else {
			w, h := 1920, 1080
			for _, d := range macos.ListDisplays() {
				if d.Index == disp {
					w, h = int(d.Width), int(d.Height)
					break
				}
			}
			respond(false, w, h, disp)
		}
		type txItem struct {
			au    []byte
			seq   uint32
			disp  int
			flags byte
		}
		txCh := make(chan txItem, 4)
		go func() {
			for {
				select {
				case <-streamCtx.Done():
					return
				case item := <-txCh:
					watch := time.AfterFunc(100*time.Millisecond, func() { curtain.signal(true) })
					burstPkts, pause := udpFramePace(len(item.au), fps)
					sentPkts := 0
					isKey := item.flags&0x01 != 0
					packetize(item.au, item.seq, item.disp, item.flags, opts.v2, opts.fec, func(pkt []byte) {
						if streamCtx.Err() == nil {
							if !s.writeSecure(pkt, peer) {
								curtain.signal(true)
							}
							sentPkts++
							if burstPkts > 0 && sentPkts%burstPkts == 0 && (isKey || len(txCh) == 0) {
								time.Sleep(pause)
							}
						}
					})
					watch.Stop()
				}
			}
		}()
		var video relayVideoQueue
		retryH264Capture(streamCtx, "udp", nil, func() error {
			s.mu.Lock()
			if streamCtx.Err() != nil || s.keyFrameCh != kfCh {
				s.mu.Unlock()
				return nil
			}
			target := s.activeBitrate
			s.mu.Unlock()
			onApp := func(bundleID, appName string) {
				if streamCtx.Err() == nil && opts.v2 {
					s.mu.Lock()
					s.frontApp = appName
					s.publishHostStateLocked(false)
					s.mu.Unlock()
					s.writeSecure([]byte("APP "+bundleID+"|"+appName), peer)
				}
			}
			return runCapture(streamCtx, disp, fps, target, width, opts, curtain, kfCh, rates, report, onApp, func(au []byte, flags byte) bool {
				if streamCtx.Err() != nil {
					return false
				}
				if flags&0x80 != 0 {
					if opts.validAudio(flags, au) {
						s.mu.Lock()
						s.audioSeq++
						seq := s.audioSeq
						s.mu.Unlock()
						s.writeSecure(captureAudioPacket(flags, seq, au, false), peer)
					}
					return true
				}
				s.mu.Lock()
				s.frameSeq++
				seq := s.frameSeq
				wireDisplay := s.wireDisplay
				s.mu.Unlock()
				item := txItem{au: au, seq: seq, disp: wireDisplay, flags: flags}
				if enqueueVideo(&video, txCh, kfCh, item, flags&1 != 0, time.Now()) {
					curtain.signal(true)
				}
				return true
			})
		})
	}()
}

// udpFramePace computes micro-burst pacing for medium/large 4K video frames so high-bitrate
// bursts (e.g. 36Mbps cinema I-frames) don't saturate Wi-Fi AP queues and cause 40-70ms
// latency spikes or audio stutter, while staying well within a single frame interval.
func udpFramePace(frameBytes int, fps int) (burstPkts int, pause time.Duration) {
	if frameBytes <= 18000 {
		return 0, 0
	}
	if fps <= 0 {
		fps = 60
	}
	estPkts := (frameBytes + MaxUDPFragSize - 1) / MaxUDPFragSize
	estPkts += (estPkts + 3) / 4 // one parity per group, including the tail
	if frameBytes > 64000 {
		burstPkts = 6
		pause = 200 * time.Microsecond
	} else {
		burstPkts = 8
		pause = 140 * time.Microsecond
	}
	maxTotal := time.Second / time.Duration(fps) * 35 / 100
	if sleeps := estPkts / burstPkts; sleeps > 0 && time.Duration(sleeps)*pause > maxTotal {
		pause = maxTotal / time.Duration(sleeps)
		if pause < 40*time.Microsecond {
			pause = 40 * time.Microsecond
			// Fewer wakeups on large IDRs. macOS may oversleep each short pause.
			maxSleeps := max(1, int(maxTotal/pause))
			burstPkts = (estPkts + maxSleeps - 1) / maxSleeps
		}
	}
	return burstPkts, pause
}

type capturePipe struct {
	commands           chan string
	pressure, activity chan struct{}
	rate               atomic.Int32
	report             func(string)
}

func newCapturePipe(report func(string)) *capturePipe {
	return &capturePipe{commands: make(chan string, 4), pressure: make(chan struct{}, 1),
		activity: make(chan struct{}, 1), report: report}
}

func (c *capturePipe) send(command string) {
	if c == nil || (command != "1" && command != "0" && command != "?") {
		return
	}
	select {
	case c.commands <- command:
	default:
	}
}

type displayReporter struct {
	curtain   *capturePipe
	pending   string
	wantsVD   bool
	report    func(bool, int, int, int)
	reportApp func(string, string)
}

func (r *displayReporter) Write(p []byte) (int, error) {
	r.pending += string(p)
	for {
		line, rest, ok := strings.Cut(r.pending, "\n")
		if !ok {
			if len(r.pending) > 2048 {
				r.pending = ""
			}
			break
		}
		r.pending = rest
		trimmed := strings.TrimSpace(line)
		if r.curtain != nil && r.curtain.report != nil && (trimmed == "CURTAIN 1" || trimmed == "CURTAIN 0") {
			r.curtain.report(trimmed)
			continue
		}
		if r.reportApp != nil && strings.HasPrefix(trimmed, "APP_ACTIVE ") {
			payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "APP_ACTIVE "))
			bid, name, _ := strings.Cut(payload, "|")
			if bid != "" {
				r.reportApp(bid, name)
			}
			continue
		}
		if r.report == nil {
			continue
		}
		var vd, w, h, dispIdx int
		n, _ := fmt.Sscanf(trimmed, "VD_READY %d %d %d %d", &vd, &w, &h, &dispIdx)
		if n >= 3 && w > 0 && h > 0 {
			if vd == 0 && r.wantsVD {
				log.Print("[udp] virtual display unavailable, using display 1")
			} else if vd == 1 {
				log.Printf("[udp] virtual extended display active (display=%d %dx%d)", dispIdx, w, h)
			}
			r.report(vd == 1, w, h, dispIdx)
		}
	}
	return len(p), nil
}

type streamOptions struct {
	v2, audio, fec, abr, opus bool
	codec, vd                 string
}

func parseHello(parts []string) (int, int, int, int, streamOptions) {
	values := [4]int{1, 60, 5000, 1920}
	for i := range values {
		if len(parts) > i+2 {
			if v, e := strconv.Atoi(parts[i+2]); e == nil && v > 0 {
				values[i] = v
			}
		}
	}
	opts := streamOptions{codec: "h264"}
	for _, field := range parts[min(6, len(parts)):] {
		k, v, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch k {
		case "codec":
			if v == "hevc" || v == "h264" {
				opts.codec = v
			}
		case "abr":
			opts.abr = v == "1"
		case "opus":
			opts.opus = v == "1"
		case "audio":
			opts.audio = v == "1"
		case "fec":
			opts.fec = v == "1"
		case "vd":
			if v == "scale4k" {
				opts.vd = "scale4k"
				break
			}
			var w, h, scale int
			if n, _ := fmt.Sscanf(v, "%dx%d@%d", &w, &h, &scale); n == 3 && w >= 320 && w <= 3840 && h >= 320 && h <= 3840 && (scale == 1 || scale == 2) && w%scale == 0 && h%scale == 0 && fmt.Sprintf("%dx%d@%d", w, h, scale) == v {
				opts.vd = v
			} else {
				opts.vd = ""
			}
		default:
			continue
		}
		opts.v2 = true
	}
	if opts.v2 {
		values[2] = max(relayMinBitrateKbps, values[2])
	}
	return values[0], min(values[1], 120), min(values[2], relayMaxBitrateKbps), min(values[3], 3840), opts
}

func bit(v bool) int {
	if v {
		return 1
	}
	return 0
}

func helloAck(d, w, h int, o streamOptions, mic, vd bool) string {
	ack := fmt.Sprintf("ACK %d %d %d INACK", d, w, h)
	if o.v2 {
		ack += fmt.Sprintf(" V2 CODEC=%s AUDIO=%d FEC=%d MIC=%d VD=%d", o.codec, bit(o.audio), bit(o.fec), bit(mic), bit(vd))
		if o.abr {
			ack += fmt.Sprintf(" ABR=1 OPUS=%d", bit(o.audio && o.opus))
		}
	}
	return ack
}

func pong(fields []string) string {
	if len(fields) == 3 {
		if _, err := strconv.ParseUint(fields[2], 10, 64); err == nil {
			return "PONG " + fields[2]
		}
	}
	return "PONG"
}

func (s *UDPServer) receiveMic(peer *net.UDPAddr, p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mic == nil || s.micPeer != peer.String() {
		return
	}
	select {
	case <-s.mic.done:
		s.closeMicLocked()
	default:
		s.mic.accept(p, s.lanToken)
	}
}

func (s *UDPServer) closeMicLocked() {
	if s.micCancel != nil {
		s.micCancel()
	}
	s.micGeneration++
	s.micCancel = nil
	s.mic = nil
	s.micPeer = ""
}

func (s *UDPServer) skydive(ctx context.Context, peer *net.UDPAddr, action string) {
	s.handleSky(action, func(line string) { s.writeSecure([]byte(line), peer) }, func(start bool, done func(bool)) {
		s.mu.Lock()
		s.closeMicLocked()
		if !start {
			s.mu.Unlock()
			done(false)
			return
		}
		micCtx, cancel := context.WithCancel(ctx)
		s.micCancel = cancel
		s.micPeer = peer.String()
		generation := s.micGeneration
		s.mu.Unlock()
		go func() {
			m := startMic(micCtx, FindCaptureBinary())
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.micGeneration != generation || micCtx.Err() != nil {
				return
			}
			s.mic = m
			if m == nil {
				s.closeMicLocked()
			}
			done(m != nil)
		}()
	})
}

func parseSTUNXorMapped(data []byte) string {
	// Parse STUN attributes starting at offset 20
	pos := 20
	for pos+4 <= len(data) {
		attrType := binary.BigEndian.Uint16(data[pos : pos+2])
		attrLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		pos += 4
		if pos+attrLen > len(data) {
			break
		}
		if attrType == 0x0020 && attrLen >= 8 && data[pos+1] == 0x01 { // XOR-MAPPED-ADDRESS IPv4
			xPort := binary.BigEndian.Uint16(data[pos+2:pos+4]) ^ 0x2112
			ip := net.IPv4(
				data[pos+4]^0x21,
				data[pos+5]^0x12,
				data[pos+6]^0xA4,
				data[pos+7]^0x42,
			)
			return fmt.Sprintf("%s:%d", ip.String(), xPort)
		}
		pos += (attrLen + 3) &^ 3
	}
	return ""
}

// isUsableLANIPv4 excludes loopback, link-local, and RFC 2544 benchmark/proxy Fake-IP TUN ranges (198.18.0.0/15).
func isUsableLANIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() {
		return false
	}
	// Exclude 198.18.0.0/15 (Clash/Surge/mihomo TUN Fake-IP interface such as 198.18.0.1)
	if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
		return false
	}
	return true
}

func discoverLANAddrs(port int) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			ips = append(ips, ip4)
		}
	}
	return orderedLANAddrs(ips, port)
}

func isTailscale(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
}

func lanRank(ip net.IP) int {
	if isTailscale(ip) {
		return 2
	}
	if ip.IsPrivate() {
		return 0
	}
	return 1
}

func orderedLANAddrs(ips []net.IP, port int) []string {
	sort.SliceStable(ips, func(i, j int) bool { return lanRank(ips[i]) < lanRank(ips[j]) })
	var out []string
	for _, ip := range ips {
		if isUsableLANIPv4(ip) {
			out = append(out, net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		}
	}
	return out
}
