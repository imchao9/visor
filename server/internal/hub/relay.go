package hub

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	relayMsgTypeVideo = 0x01
	relayMsgTypeAudio = 0x02
	relayMsgTypeMic   = 0x03

	relayHostReadLimit = (8 << 20) + 6 // capture AU plus relay type, sequence and flags
	relayVideoQueueCap = 3
	relayCtrlQueueCap  = 64
)

type relayFrame struct {
	msgType int
	data    []byte
}

type relayPeer struct {
	conn         *websocket.Conn
	ctrlCh       chan relayFrame
	audioCh      chan relayFrame
	videoCh      chan relayFrame
	done         chan struct{}
	closeOnce    sync.Once
	mu           sync.Mutex
	closed       bool
	dropUntilKey bool
	onSlow       func()
}

func newRelayPeer(conn *websocket.Conn) *relayPeer {
	return &relayPeer{
		conn:    conn,
		ctrlCh:  make(chan relayFrame, relayCtrlQueueCap),
		audioCh: make(chan relayFrame, 16),
		videoCh: make(chan relayFrame, relayVideoQueueCap),
		done:    make(chan struct{}),
	}
}

func (p *relayPeer) close() {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.done)
		_ = p.conn.Close()
	})
}

func (p *relayPeer) sendCtrl(msgType int, data []byte) bool {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false
	}
	p.mu.Unlock()
	frame := relayFrame{msgType: msgType, data: data}
	if msgType == websocket.BinaryMessage {
		// Video has its own queue. Audio and mic packets are disposable under pressure.
		select {
		case p.audioCh <- frame:
			return true
		default:
			return false
		}
	}
	// Backpressure text until the writer drains or its write deadline closes the peer.
	select {
	case p.ctrlCh <- frame:
		return true
	case <-p.done:
		return false
	}
}

// sendVideo pushes a raw binary video AU with strict zero-backlog eviction:
// keyframes drain stale queued frames; full P-frame queues drop cleanly and signal dropped=true.
func (p *relayPeer) sendVideo(data []byte, isKey bool) (sent bool, dropped bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false, false
	}
	if !isKey && p.dropUntilKey {
		return false, true
	}
	if isKey {
		for {
			select {
			case <-p.videoCh:
			default:
				goto pushKey
			}
		}
	pushKey:
		select {
		case p.videoCh <- relayFrame{msgType: websocket.BinaryMessage, data: data}:
			p.dropUntilKey = false
			return true, false
		case <-p.done:
			return false, false
		default:
			return false, false
		}
	}
	select {
	case p.videoCh <- relayFrame{msgType: websocket.BinaryMessage, data: data}:
		return true, false
	case <-p.done:
		return false, false
	default:
		p.dropUntilKey = true
		return false, true
	}
}

func (p *relayPeer) writePump() {
	ticker := time.NewTicker(20 * time.Second)
	defer func() {
		ticker.Stop()
		p.close()
	}()
	for {
		// Drain pending control before accepting more audio or video.
		select {
		case <-p.done:
			return
		case f := <-p.ctrlCh:
			_ = p.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if err := p.conn.WriteMessage(f.msgType, f.data); err != nil {
				return
			}
			continue
		default:
		}
		select {
		case <-p.done:
			return
		case f := <-p.ctrlCh:
			_ = p.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if err := p.conn.WriteMessage(f.msgType, f.data); err != nil {
				return
			}
		case f := <-p.audioCh:
			_ = p.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if err := p.conn.WriteMessage(f.msgType, f.data); err != nil {
				return
			}
		case f := <-p.videoCh:
			var watch *time.Timer
			if p.onSlow != nil {
				watch = time.AfterFunc(100*time.Millisecond, p.onSlow)
			}
			_ = p.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
			err := p.conn.WriteMessage(f.msgType, f.data)
			if watch != nil {
				watch.Stop()
			}
			if err != nil {
				return
			}
		case <-ticker.C:
			_ = p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := p.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

type relaySession struct {
	id          string
	nodeID      string
	mu          sync.Mutex
	viewer      *relayPeer
	host        *relayPeer
	earlyToHost []relayFrame
	lastPLIAt   time.Time
	lastSlowAt  time.Time
	closed      bool
}

func (s *relaySession) closeAll() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	v := s.viewer
	h := s.host
	s.viewer = nil
	s.host = nil
	s.earlyToHost = nil
	s.mu.Unlock()
	if v != nil {
		v.close()
	}
	if h != nil {
		h.close()
	}
}

func (s *relaySession) forwardViewerToHost(msgType int, data []byte) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	h := s.host
	if h == nil {
		if msgType == websocket.TextMessage && len(s.earlyToHost) < 12 {
			cp := make([]byte, len(data))
			copy(cp, data)
			s.earlyToHost = append(s.earlyToHost, relayFrame{msgType: msgType, data: cp})
		}
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	h.sendCtrl(msgType, data)
}

func (s *relaySession) attachHost(host *relayPeer) bool {
	s.mu.Lock()
	if s.closed || s.viewer == nil {
		s.mu.Unlock()
		return false
	}
	old := s.host
	// Flush the bounded pre-connect backlog before exposing the host to new inputs.
	for _, f := range s.earlyToHost {
		host.sendCtrl(f.msgType, f.data)
	}
	s.host = host
	s.earlyToHost = nil
	s.mu.Unlock()
	if old != nil {
		old.close()
	}
	return true
}

func (s *relaySession) slow() {
	s.mu.Lock()
	h := s.host
	if h == nil || time.Since(s.lastSlowAt) < 150*time.Millisecond {
		s.mu.Unlock()
		return
	}
	s.lastSlowAt = time.Now()
	s.mu.Unlock()
	h.sendCtrl(websocket.TextMessage, []byte("SLOW relay"))
}

func (s *relaySession) forwardHostToViewer(msgType int, data []byte) {
	s.mu.Lock()
	v := s.viewer
	h := s.host
	s.mu.Unlock()
	if v == nil {
		return
	}
	if msgType == websocket.BinaryMessage && len(data) >= 6 && data[0] == relayMsgTypeVideo {
		isKey := (data[5] & 0x01) != 0
		backlog := isKey && len(v.videoCh) > 0
		_, dropped := v.sendVideo(data, isKey)
		if backlog {
			s.slow()
		}
		if dropped && h != nil {
			s.mu.Lock()
			now := time.Now()
			shouldPLI := now.Sub(s.lastPLIAt) >= 150*time.Millisecond
			if shouldPLI {
				s.lastPLIAt = now
			}
			s.mu.Unlock()
			if shouldPLI {
				h.sendCtrl(websocket.TextMessage, []byte("PLI relay"))
			}
		}
		return
	}
	v.sendCtrl(msgType, data)
}

// ServeRelayViewerWS upgrades an authenticated mobile/desktop viewer WebSocket to
// stream zero-Base64 binary 4K HEVC frames & controls through the center server.
func (h *Hub) ServeRelayViewerWS(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	if nodeID == "" {
		http.Error(w, "missing node_id", http.StatusBadRequest)
		return
	}
	if !h.IsNodeOnline(nodeID) {
		http.Error(w, "target node offline", http.StatusServiceUnavailable)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(4 * 1024 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		return nil
	})

	viewer := newRelayPeer(conn)
	sess := &relaySession{
		id:     uuid.NewString(),
		nodeID: nodeID,
		viewer: viewer,
	}

	viewer.onSlow = sess.slow
	h.relayMu.Lock()
	if h.relays == nil {
		h.relays = make(map[string]*relaySession)
	}
	old := h.relays[nodeID]
	h.relays[nodeID] = sess
	h.relayMu.Unlock()
	if old != nil {
		old.closeAll()
	}

	// Wake the Mac host daemon immediately over its persistent /ws/node control socket.
	wakePayload, _ := json.Marshal(map[string]string{
		"session_id": sess.id,
	})
	if err := h.SendToNode(nodeID, protocol.WSEnvelope{
		Type:    "remote.relay_open",
		NodeID:  nodeID,
		Payload: wakePayload,
	}); err != nil {
		sess.closeAll()
		return
	}
	log.Printf("[relay] viewer connected for node=%s session=%s", nodeID, sess.id[:8])

	safeGo("relay_viewer_write", viewer.writePump)
	defer func() {
		h.relayMu.Lock()
		if h.relays[nodeID] == sess {
			delete(h.relays, nodeID)
		}
		h.relayMu.Unlock()
		sess.closeAll()
		log.Printf("[relay] viewer disconnected for node=%s session=%s", nodeID, sess.id[:8])
	}()

	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		sess.forwardViewerToHost(mt, data)
	}
}

// ServeRelayHostWS upgrades an authenticated Mac daemon binary relay WebSocket
// and attaches it to the waiting viewer session for that node.
func (h *Hub) ServeRelayHostWS(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		token = strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	}
	node, err := h.store.AuthenticateNode(token)
	if err != nil {
		http.Error(w, "unauthorized node token", http.StatusUnauthorized)
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))

	h.relayMu.Lock()
	sess := h.relays[node.ID]
	h.relayMu.Unlock()
	if sess == nil || (sessionID != "" && sess.id != sessionID) {
		http.Error(w, "no active relay viewer session", http.StatusGone)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(relayHostReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		return nil
	})

	host := newRelayPeer(conn)
	if !sess.attachHost(host) {
		host.close()
		return
	}
	log.Printf("[relay] host attached for node=%s session=%s", node.ID, sess.id[:8])

	safeGo("relay_host_write", host.writePump)
	defer func() {
		sess.closeAll()
		log.Printf("[relay] host disconnected for node=%s session=%s", node.ID, sess.id[:8])
	}()

	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		sess.forwardHostToViewer(mt, data)
	}
}
