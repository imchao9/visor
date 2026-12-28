package stream

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// HostStreamState is a tiny (~500B) state snapshot written ONLY on stream
// lifecycle transitions or throttled every >=2s on keepalive pings (never per frame)
// so the macOS Visor host console displays live telemetry with zero overhead.
type HostStreamState struct {
	TransferPort   int      `json:"transfer_port,omitempty"`
	LANToken       string   `json:"lan_token,omitempty"`
	UpdatedAt      int64    `json:"updated_at"`
	UDPPort        int      `json:"udp_port"`
	LANAddrs       []string `json:"lan_addrs"`
	Streaming      bool     `json:"streaming"`
	Peer           string   `json:"peer"`
	Codec          string   `json:"codec"`
	FPS            int      `json:"fps"`
	BitrateKbps    int      `json:"bitrate_kbps"`
	Width          int      `json:"width"`
	Height         int      `json:"height"`
	DisplayIndex   int      `json:"display_index"`
	VirtualDisplay bool     `json:"virtual_display"`
	AudioActive    bool     `json:"audio_active"`
	MicActive      bool     `json:"mic_active"`
	FrontApp       string   `json:"front_app"`
	LastPingAt     int64    `json:"last_ping_at"`
}

func hostStateFilePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".visor", "host_state.json")
}

func writeHostStateAtomic(path string, st HostStreamState) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".host-state-*") // private 0600, even if a legacy .tmp exists
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if tmp.Close() != nil || err != nil {
		return
	}
	_ = os.Rename(tmp.Name(), path)
}

func (s *UDPServer) snapshotHostStateLocked(now time.Time) HostStreamState {
	streaming := (s.streamCancel != nil && s.activePeer != nil) || s.relayActive
	peerStr := ""
	if s.relayActive {
		peerStr = "CLOUD 4K (5G中继)"
	} else if s.activePeer != nil {
		peerStr = s.activePeer.String()
	}
	lastPing := int64(0)
	if !s.lastPing.IsZero() {
		lastPing = s.lastPing.UnixMilli()
	}
	addrs := s.lanAddrs
	if addrs == nil {
		addrs = []string{}
	}
	st := HostStreamState{
		UpdatedAt: now.UnixMilli(), TransferPort: s.transferPort, LANToken: s.TransferToken(),
		UDPPort:    s.port,
		LANAddrs:   append([]string(nil), addrs...),
		Streaming:  streaming,
		LastPingAt: lastPing,
	}
	if streaming {
		st.Peer = peerStr
		st.Codec = s.options.codec
		st.FPS = s.activeFPS
		st.BitrateKbps = s.activeBitrate
		pipe := s.curtain
		if s.relayActive {
			pipe = s.relayPipe
		}
		if pipe != nil {
			if rate := pipe.rate.Load(); rate != 0 {
				st.BitrateKbps = int(rate)
			}
		}
		st.Width = s.wireWidth
		st.Height = s.wireHeight
		st.DisplayIndex = s.wireDisplay
		st.VirtualDisplay = s.wireVD
		st.AudioActive = s.options.audio
		st.MicActive = s.mic != nil
		st.FrontApp = s.frontApp
	}
	return st
}

// publishHostStateLocked writes host_state.json asynchronously (throttled when force == false).
func (s *UDPServer) publishHostStateLocked(force bool) {
	now := time.Now()
	if !force && now.Sub(s.lastHostStateWrite) < 2*time.Second {
		return
	}
	s.lastHostStateWrite = now
	path := s.hostStatePath
	if path == "" {
		path = hostStateFilePath()
	}
	if path == "" {
		return
	}
	st := s.snapshotHostStateLocked(now)
	s.hostStateVersion++
	version := s.hostStateVersion
	go func() {
		s.hostStateWriteMu.Lock()
		defer s.hostStateWriteMu.Unlock()
		s.mu.Lock()
		current := s.hostStateVersion == version
		s.mu.Unlock()
		if current {
			writeHostStateAtomic(path, st)
		}
	}()
}

func (s *UDPServer) SetTransferPort(port int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transferPort = port
	s.publishHostStateLocked(true)
}
func (s *TransferServer) LANAddrs() []string { return discoverLANAddrs(s.port) }

func (s *TransferServer) PublishStandaloneState() {
	writeHostStateAtomic(hostStateFilePath(), HostStreamState{UpdatedAt: time.Now().UnixMilli(), TransferPort: s.port, LANToken: s.token, LANAddrs: s.LANAddrs()})
}
