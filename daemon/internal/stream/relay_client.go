package stream

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	relayTypeVideo = 0x01
	relayTypeAudio = 0x02
	relayTypeMic   = 0x03
	relayTypeOpus  = 0x04

	// Defaults apply only when the viewer does not specify a target.
	relayMinBitrateKbps        = 2000
	relayMaxBitrateKbps        = 32000
	relayDefaultBitrateAudio   = 27600
	relayDefaultBitrateNoAudio = 28000
	relayMaxFPS                = 60
)

type relayOutMsg struct {
	msgType int
	data    []byte
	pipe    *capturePipe
}

func buildRelayHostURL(serverURL, nodeToken, sessionID string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(serverURL), "/"))
	if err != nil {
		return "", err
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "wss", "ws":
	default:
		u.Scheme = "wss"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws/node-relay"
	q := u.Query()
	q.Set("token", nodeToken)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func clampRelayBitrate(requested int, audio bool) int {
	capRate := relayDefaultBitrateNoAudio
	if audio {
		capRate = relayDefaultBitrateAudio
	}
	if requested <= 0 {
		requested = capRate
	}
	if requested < relayMinBitrateKbps {
		return relayMinBitrateKbps
	}
	if requested > relayMaxBitrateKbps {
		return relayMaxBitrateKbps
	}
	return requested
}

func (s *UDPServer) finishRelay(generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relayGeneration != generation {
		return
	}
	s.relayCancel = nil
	if s.relayActive {
		s.relayActive = false
		s.relayPipe = nil
		s.wireVD = false
		s.frontApp = ""
		s.publishHostStateLocked(true)
	}
}

// StartCloudRelay opens a zero-Base64 binary WebSocket relay tunnel to the center server
// so 5G/WAN clients can stream crisp 4K HEVC even behind strict corporate NAT/firewalls.
func (s *UDPServer) StartCloudRelay(parentCtx context.Context, serverURL, nodeToken, sessionID string) {
	wsURL, err := buildRelayHostURL(serverURL, nodeToken, sessionID)
	if err != nil {
		log.Printf("[relay] invalid server url: %v", err)
		return
	}

	// Stop any previous relay session cleanly so only one active capture runs at a time.
	s.mu.Lock()
	if s.relayCancel != nil {
		s.relayCancel()
		s.relayCancel = nil
	}
	relayCtx, cancel := context.WithCancel(parentCtx)
	s.relayCancel = cancel
	s.relayGeneration++
	generation := s.relayGeneration
	s.mu.Unlock()

	go func() {
		defer s.finishRelay(generation)
		defer cancel()

		dialCtx, dialCancel := context.WithTimeout(relayCtx, 10*time.Second)
		conn, _, err := websocket.DefaultDialer.DialContext(dialCtx, wsURL, nil)
		dialCancel()
		if err != nil {
			log.Printf("[relay] dial failed: %v", err)
			return
		}
		defer conn.Close()
		conn.SetReadLimit(4 * 1024 * 1024)
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
			return nil
		})

		log.Printf("[relay] connected to cloud 4K relay session=%s", sessionID)

		ctrlCh := make(chan relayOutMsg, 64)
		audioCh := make(chan relayOutMsg, 16)
		videoCh := make(chan relayOutMsg, 4)
		var video relayVideoQueue
		done := make(chan struct{})
		var doneOnce sync.Once
		closeDone := func() {
			doneOnce.Do(func() {
				close(done)
				_ = conn.Close()
			})
		}
		defer closeDone()
		defer context.AfterFunc(relayCtx, closeDone)()

		sendCtrl := func(data []byte) {
			select {
			case ctrlCh <- relayOutMsg{msgType: websocket.TextMessage, data: data}:
			case <-done:
			}
		}
		// Drain pending text control before accepting audio or video.
		go func() {
			ticker := time.NewTicker(20 * time.Second)
			defer func() {
				ticker.Stop()
				closeDone()
			}()
			for {
				select {
				case <-done:
					return
				case m := <-ctrlCh:
					_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
					if err := conn.WriteMessage(m.msgType, m.data); err != nil {
						return
					}
					continue
				default:
				}
				select {
				case <-done:
					return
				case m := <-ctrlCh:
					_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
					if err := conn.WriteMessage(m.msgType, m.data); err != nil {
						return
					}
				case m := <-audioCh:
					_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
					if err := conn.WriteMessage(m.msgType, m.data); err != nil {
						return
					}
				case m := <-videoCh:
					watch := time.AfterFunc(100*time.Millisecond, func() { m.pipe.signal(true) })
					_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
					err := conn.WriteMessage(m.msgType, m.data)
					watch.Stop()
					if err != nil {
						return
					}
				case <-ticker.C:
					_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
					if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
						return
					}
				}
			}
		}()

		// Capture lifecycle state for this relay connection.
		var capMu sync.Mutex
		var curtain *capturePipe
		var capCancel context.CancelFunc
		var kfCh chan struct{}
		var bitrateCh chan int
		var wireDisplay = 1
		var activeFPS = relayMaxFPS
		var activeBitrate = relayDefaultBitrateAudio
		var activeCodec = "hevc"
		var activeAudio = true
		var seq uint32
		var audioSeq uint32
		var mic *micBridge
		var micCancel context.CancelFunc

		stopCap := func() {
			capMu.Lock()
			if capCancel != nil {
				capCancel()
				capCancel = nil
			}
			if micCancel != nil {
				micCancel()
				micCancel = nil
			}
			mic = nil
			kfCh = nil
			bitrateCh = nil
			capMu.Unlock()
		}
		defer stopCap()

		startCap := func(disp, fps, reqBitrate, width int, opts streamOptions) {
			if fps <= 0 || fps > relayMaxFPS {
				fps = relayMaxFPS
			}
			if width <= 0 || width > 3840 {
				width = 3840
			}
			opts.v2 = true
			opts.fec = false // Reliable WSS transport needs zero FEC overhead
			targetRate := clampRelayBitrate(reqBitrate, opts.audio)

			stopCap()
			cCtx, cCancel := context.WithCancel(relayCtx)
			kCh := make(chan struct{}, 2)
			bCh := make(chan int, 1)

			capMu.Lock()
			pipe := newCapturePipe(func(line string) {
				if cCtx.Err() == nil {
					sendCtrl([]byte(line))
				}
			})
			curtain = pipe
			capCancel = cCancel
			kfCh = kCh
			video = relayVideoQueue{}
			for len(videoCh) > 0 {
				select {
				case <-videoCh:
				default:
				}
			}
			bitrateCh = bCh
			wireDisplay = disp
			activeFPS = fps
			activeBitrate = targetRate
			activeCodec = opts.codec
			activeAudio = opts.audio
			capMu.Unlock()

			log.Printf("[relay] starting %s 4K stream (display=%d %dpx@%dfps %dkbps audio=%v vd=%q)",
				opts.codec, disp, width, fps, targetRate, opts.audio, opts.vd)

			micReady := micAvailable(FindCaptureBinary())
			onDisplay := func(vd bool, w, h, vdDisp int) {
				d := disp
				if vd && vdDisp >= 1 {
					d = vdDisp
				} else if opts.vd != "" && !vd {
					d = 1
				}
				capMu.Lock()
				if cCtx.Err() != nil || curtain != pipe {
					capMu.Unlock()
					return
				}
				wireDisplay = d
				capMu.Unlock()

				s.mu.Lock()
				if cCtx.Err() != nil || s.relayGeneration != generation {
					s.mu.Unlock()
					return
				}
				s.relayActive = true
				s.relayPipe = pipe
				s.activeFPS = fps
				s.activeBitrate = targetRate
				s.options = opts
				s.wireDisplay = d
				s.wireWidth = w
				s.wireHeight = h
				s.wireVD = vd
				s.publishHostStateLocked(true)
				s.mu.Unlock()

				ack := helloAck(d, w, h, opts, micReady, vd)
				sendCtrl([]byte(ack))
			}

			onApp := func(bundleID, appName string) {
				if cCtx.Err() == nil {
					s.mu.Lock()
					if cCtx.Err() != nil || s.relayGeneration != generation {
						s.mu.Unlock()
						return
					}
					s.frontApp = appName
					s.publishHostStateLocked(false)
					s.mu.Unlock()
					sendCtrl([]byte("APP " + bundleID + "|" + appName))
				}
			}

			go func() {
				defer cCancel()
				retryH264Capture(cCtx, "relay", nil, func() error {
					if cCtx.Err() != nil {
						return nil
					}
					capMu.Lock()
					curRate := activeBitrate
					capMu.Unlock()
					return runCapture(cCtx, disp, fps, curRate, width, opts, pipe, kCh, bCh, onDisplay, onApp, func(au []byte, flags byte) bool {
						capMu.Lock()
						defer capMu.Unlock()
						if cCtx.Err() != nil || kfCh != kCh {
							return false
						}
						if flags&0x80 != 0 {
							if opts.validAudio(flags, au) {
								audioSeq++
								select {
								case audioCh <- relayOutMsg{msgType: websocket.BinaryMessage, data: captureAudioPacket(flags, audioSeq, au, true)}:
								default: // Drop stale audio under pressure, never text control.
								}
							}
							return true
						}
						seq++
						pkt := make([]byte, 6+len(au))
						pkt[0] = relayTypeVideo
						binary.BigEndian.PutUint32(pkt[1:5], seq)
						pkt[5] = flags
						copy(pkt[6:], au)
						if enqueueVideo(&video, videoCh, kCh, relayOutMsg{msgType: websocket.BinaryMessage, data: pkt, pipe: pipe}, flags&1 != 0, time.Now()) {
							pipe.signal(true)
						}
						return true
					})
				})
			}()
		}

		// Register text focus callback while relay is active so phone auto-keyboard works over 5G too!

		macos.SetTextFocusHandler(func(focused bool) {
			if relayCtx.Err() == nil {
				if focused {
					sendCtrl([]byte("FOCUS TEXT"))
				} else {
					sendCtrl([]byte("FOCUS NONE"))
				}
			}
			// Preserve LAN UDP text focus behavior when LAN peer is active
			s.mu.Lock()
			peer := s.activePeer
			lanActive := peer != nil && s.streamCancel != nil
			s.mu.Unlock()
			if lanActive {
				if focused {
					s.writeSecure([]byte("FOCUS TEXT"), peer)
				} else {
					s.writeSecure([]byte("FOCUS NONE"), peer)
				}
			}
		})

		for {
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
			if mt == websocket.BinaryMessage {
				if len(data) > 1 && data[0] == relayTypeMic {
					capMu.Lock()
					m := mic
					capMu.Unlock()
					if m != nil && len(data) > 13 {
						m.accept(data[1:], s.lanToken)
					}
				}
				continue
			}

			msg := strings.TrimSpace(string(data))
			fields := strings.SplitN(msg, " ", 3)
			if len(fields) == 0 {
				continue
			}
			switch fields[0] {
			case "HELLO":
				disp, fps, bitrate, width, opts := parseHello(strings.Fields(msg))
				opts = platformOptions(opts)
				startCap(disp, fps, bitrate, width, opts)

			case "STOP":
				return
			case "CURTAIN":
				if len(fields) == 3 {
					curtain.send(fields[2])
				}
			case "PING":
				curtain.send("?")
				sendCtrl([]byte(pong(fields)))

			case "SLOW":
				curtain.signal(true)
			case "PLI":
				if len(fields) >= 2 && fields[1] == "relay" {
					curtain.signal(true)
				}
				capMu.Lock()
				ch := kfCh
				capMu.Unlock()
				if ch != nil {
					select {
					case ch <- struct{}{}:
					default:
					}
				}

			case "BITRATE":
				if len(fields) >= 3 {
					if r, err := strconv.Atoi(strings.TrimSpace(fields[2])); err == nil {
						capMu.Lock()
						clamped := clampRelayBitrate(r, activeAudio)
						if bitrateCh != nil && clamped != activeBitrate {
							activeBitrate = clamped
							select {
							case <-bitrateCh:
							default:
							}
							bitrateCh <- clamped
						}
						curCodec := activeCodec
						curFPS := activeFPS
						capMu.Unlock()
						s.mu.Lock()
						if s.relayGeneration != generation {
							s.mu.Unlock()
							return
						}
						s.activeBitrate = clamped
						s.activeFPS = curFPS
						s.options.codec = curCodec
						s.publishHostStateLocked(true)
						s.mu.Unlock()
					}
				}

			case "INPUT":
				if len(fields) >= 3 {
					var act protocol.ComputerUseAction
					if json.Unmarshal([]byte(fields[2]), &act) == nil {
						curtain.signal(false)
						if isDiscreteUDPAction(act.Action) && act.Seq > 0 {
							sendCtrl([]byte(fmt.Sprintf("INACK %d", act.Seq)))
						}
						capMu.Lock()
						d := wireDisplay
						capMu.Unlock()
						if d > 0 {
							act.Display = d
						}
						actionName := act.Action
						macos.EnqueueGUIAction(act, func(err error) {
							s.logInputErrorThrottled(actionName, err)
							if macos.IsKeyboardInput(actionName) {
								sendCtrl([]byte("KEYBOARD_ERROR"))
							}
						})
					}
				}

			case "SKYDIVE":
				if len(fields) == 3 {
					s.handleSky(fields[2], func(line string) { sendCtrl([]byte(line)) }, func(start bool, done func(bool)) {
						capMu.Lock()
						defer capMu.Unlock()
						if micCancel != nil {
							micCancel()
							micCancel = nil
						}
						mic = nil
						if start && relayCtx.Err() == nil {
							ctx, cancel := context.WithCancel(relayCtx)
							micCancel = cancel
							mic = startMic(ctx, FindCaptureBinary())
						}
						done(mic != nil)
					})
				}
			}
		}
	}()
}

// The capture lock serializes producers and session changes. The writer only drains ch.
type relayVideoQueue struct {
	dropUntilKey bool
	lastLocalKF  time.Time
}

// Return true on backlog eviction. Dropping a reference blocks all successors until an IDR.
func enqueueVideo[T any](q *relayVideoQueue, ch chan T, kf chan struct{}, msg T, key bool, now time.Time) bool {
	if key {
		evicted := false
		for {
			select {
			case <-ch:
				evicted = true
			default:
				ch <- msg
				q.dropUntilKey = false
				return evicted
			}
		}
	}
	if !q.dropUntilKey {
		select {
		case ch <- msg:
			return false
		default:
			q.dropUntilKey = true
		}
	} else if now.Sub(q.lastLocalKF) < 120*time.Millisecond {
		return false
	}
	q.lastLocalKF = now
	select {
	case kf <- struct{}{}:
	default:
	}
	return true
}
