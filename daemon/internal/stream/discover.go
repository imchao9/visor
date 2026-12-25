package stream

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/imchao9/visor/shared/protocol"
)

const DiscoveryUDPPort = 18923

// Bound native prompts even if requests arrive from many source addresses.
const maxPairingPrompts = 4

// Keep the public response separate so new pairing credentials cannot leak
// through the unauthenticated discovery path.
type discoveryInfo struct {
	WakeTargets []protocol.WakeTarget `json:"wake_targets"`
	NodeID      string                `json:"node_id"`
	Name        string                `json:"name"`
	UDPPort     int                   `json:"udp_port"`
	LANAddrs    []string              `json:"lan_addrs"`
}

type pairingInfo struct {
	discoveryInfo
	LANToken  string `json:"lan_token"`
	ServerURL string `json:"server_url"`
	APIKey    string `json:"api_key"`
}

func discoveryIP(ip net.IP) bool {
	return isUsableLANIPv4(ip) && (ip.IsPrivate() || isTailscale(ip))
}

func discoveryAddrs(addrs []string) []string {
	out := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		host, _, err := net.SplitHostPort(addr)
		if err == nil && discoveryIP(net.ParseIP(host)) {
			out = append(out, addr)
		}
	}
	return out
}

var validNonce = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)

func safeDeviceName(raw string) string {
	var name []rune
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" ._-()", r) {
			name = append(name, r)
			if len(name) == 64 {
				break
			}
		}
	}
	if value := strings.TrimSpace(string(name)); value != "" {
		return value
	}
	return "未知设备"
}

// Device data is passed as argv, never interpolated into AppleScript.
const pairingDialog = `on run argv
 set promptText to "设备「" & (item 1 of argv) & "」请求连接此 Mac。" & return & "来源 IP " & (item 2 of argv) & return & return & "允许后，该设备可远程控制此 Mac，并通过 UDP 接收连接凭据和已配置的 API 密钥。请仅允许可信设备。"
 set answer to display dialog promptText buttons {"拒绝", "允许"} default button "允许" cancel button "拒绝" with title "Visor 连接请求" giving up after 30
 if gave up of answer then return "denied"
 if button returned of answer is "允许" then return "allowed"
 return "denied"
end run`

func confirmPairing(ctx context.Context, device, ip string) bool {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", pairingDialog, "--", device, ip)
	out, err := cmd.Output()
	return err == nil && ctx.Err() == nil && strings.TrimSpace(string(out)) == "allowed"
}

type discoveryService struct {
	approvalTimeout         time.Duration
	server                  *UDPServer
	nodeID, name, serverURL string
	confirm                 func(context.Context, string, string) bool
	reply                   func(*net.UDPAddr, string)
	mu                      sync.Mutex
	pending                 map[string]string
}

func (s *UDPServer) StartDiscovery(ctx context.Context, nodeID, name, serverURL string) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: DiscoveryUDPPort})
	if err != nil {
		log.Printf("[discovery] listen failed: %v", err)
		return
	}
	service := &discoveryService{server: s, nodeID: nodeID, name: name, serverURL: serverURL, confirm: confirmPairing,
		reply: func(peer *net.UDPAddr, msg string) { _, _ = conn.WriteToUDP([]byte(msg), peer) }}
	go func() {
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		defer stop()
		var buf [1025]byte
		for {
			n, peer, err := conn.ReadFromUDP(buf[:])
			if err != nil {
				return
			}
			if n < 1025 {
				service.handle(ctx, peer, strings.TrimSpace(string(buf[:n])))
			}
		}
	}()
}

func (d *discoveryService) info() discoveryInfo {
	return discoveryInfo{WakeTargets: WakeTargets(), NodeID: d.nodeID, Name: d.name, UDPPort: d.server.Port(), LANAddrs: discoveryAddrs(d.server.LANAddrs())}
}

func (d *discoveryService) handle(ctx context.Context, peer *net.UDPAddr, msg string) {
	if ctx.Err() != nil || !discoveryIP(peer.IP) {
		return
	}
	if msg == "VISOR_DISCOVER_V2" {
		data, err := json.Marshal(d.info())
		if err == nil {
			d.reply(peer, "VISOR_HERE "+string(data))
		}
		return
	}
	parts := strings.SplitN(msg, " ", 3)
	if len(parts) != 3 || parts[0] != "PAIR_REQ" || !validNonce.MatchString(parts[1]) || strings.TrimSpace(parts[2]) == "" {
		return
	}
	nonce, device := parts[1], safeDeviceName(parts[2])
	remote, err := pairPublic(nonce)
	if err != nil {
		return
	}
	ip := peer.IP.String()
	request := peer.String() + " " + nonce
	d.mu.Lock()
	if d.pending == nil {
		d.pending = make(map[string]string)
	}
	existing, busy := d.pending[ip]
	if !busy && len(d.pending) >= maxPairingPrompts {
		d.mu.Unlock()
		d.reply(peer, "PAIR_DENIED "+nonce)
		return
	}
	if !busy {
		d.pending[ip] = request
	}
	d.mu.Unlock()
	if busy && existing != request {
		d.reply(peer, "PAIR_DENIED "+nonce)
		return
	}
	d.reply(peer, "PAIR_WAIT "+nonce)
	if busy {
		return
	}
	go func() {
		defer func() { d.mu.Lock(); delete(d.pending, ip); d.mu.Unlock() }()
		limit := d.approvalTimeout
		if limit <= 0 {
			limit = 30 * time.Second
		}
		timeout, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		allowed := d.confirm(timeout, device, ip)
		if ctx.Err() != nil {
			return
		}
		if allowed && timeout.Err() == nil {
			data, err := json.Marshal(pairingInfo{discoveryInfo: d.info(), LANToken: d.server.Token(), ServerURL: d.serverURL})
			if err == nil && ctx.Err() == nil {
				if boxed, err := sealPair(remote, nonce, data); err == nil {
					d.reply(peer, "PAIR_OK "+nonce+" "+boxed)
					return
				}
			}
		}
		d.reply(peer, "PAIR_DENIED "+nonce)
	}()
}
