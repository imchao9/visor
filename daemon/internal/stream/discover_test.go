package stream

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoveryAndPairing(t *testing.T) {
	for _, mode := range []string{"allow", "empty-key", "deny", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			key := "test-value"
			if mode == "empty-key" {
				key = ""
			}
			t.Setenv("VISOR_API_KEY", key)
			peer := &net.UDPAddr{IP: net.ParseIP("192.168.1.10"), Port: 40001}
			replies := make(chan string, 10)
			release := make(chan struct{})
			started := make(chan string, 2)
			var calls atomic.Int32
			d := discoveryService{server: &UDPServer{port: 18912, lanToken: "fixture"}, nodeID: "node", name: "Mac", serverURL: "local-test", reply: func(to *net.UDPAddr, msg string) {
				if to.String() != peer.String() {
					t.Error("wrong destination")
				}
				replies <- msg
			}, confirm: func(ctx context.Context, name, ip string) bool {
				calls.Add(1)
				started <- name
				select {
				case <-release:
					return mode == "allow" || mode == "empty-key"
				case <-ctx.Done():
					return false
				}
			}}
			receive := func(ch <-chan string) string {
				t.Helper()
				select {
				case msg := <-ch:
					return msg
				case <-time.After(2 * time.Second):
					t.Fatal("missing response")
					return ""
				}
			}
			if mode == "timeout" {
				d.approvalTimeout = 150 * time.Millisecond
			}
			ctx := t.Context()
			d.handle(ctx, peer, "VISOR_DISCOVER_V2")
			msg := receive(replies)
			var fields map[string]json.RawMessage
			if !strings.HasPrefix(msg, "VISOR_HERE ") || json.Unmarshal([]byte(strings.TrimPrefix(msg, "VISOR_HERE ")), &fields) != nil || len(fields) != 5 {
				t.Fatal("discovery schema")
			}
			for _, k := range []string{"node_id", "name", "udp_port", "lan_addrs"} {
				if fields[k] == nil {
					t.Fatal(k)
				}
			}
			if strings.Contains(msg, "fixture") || strings.Contains(msg, "test-value") || strings.Contains(msg, "local-test") {
				t.Fatal("credential exposed")
			}
			keyPair, _ := ecdh.P256().GenerateKey(rand.Reader)
			der, _ := x509.MarshalPKIXPublicKey(keyPair.PublicKey())
			nonce := base64.RawURLEncoding.EncodeToString(der)
			req := "PAIR_REQ " + nonce + " 手机 \";\n$()\\😀"
			d.handle(ctx, peer, req)
			if receive(replies) != "PAIR_WAIT "+nonce || receive(started) != "手机 ()" {
				t.Fatal("unsafe device or WAIT missing")
			}
			d.handle(ctx, peer, req)
			if receive(replies) != "PAIR_WAIT "+nonce || calls.Load() != 1 {
				t.Fatal("duplicate prompt")
			}
			otherKey, _ := ecdh.P256().GenerateKey(rand.Reader)
			der, _ = x509.MarshalPKIXPublicKey(otherKey.PublicKey())
			other := base64.RawURLEncoding.EncodeToString(der)
			d.handle(ctx, peer, "PAIR_REQ "+other+" New")
			if receive(replies) != "PAIR_DENIED "+other {
				t.Fatal("nonce changed while pending")
			}
			if mode != "timeout" {
				close(release)
			}
			reply := receive(replies)
			if mode == "deny" || mode == "timeout" {
				if reply != "PAIR_DENIED "+nonce {
					t.Fatal("not denied")
				}
				return
			}
			var paired pairingInfo
			pub, body, ok := strings.Cut(strings.TrimPrefix(reply, "PAIR_OK "+nonce+" "), ".")
			if !ok || strings.Contains(reply, "fixture") {
				t.Fatal("unprotected pairing")
			}
			remote, err := pairPublic(pub)
			if err != nil {
				t.Fatal(err)
			}
			box, err := pairBox(keyPair, remote, nonce)
			if err != nil {
				t.Fatal(err)
			}
			data, err := base64.RawURLEncoding.DecodeString(body)
			if err != nil || len(data) < 28 {
				t.Fatal("invalid reply")
			}
			plain, err := box.Open(nil, data[:12], data[12:], []byte(nonce))
			if err != nil || json.Unmarshal(plain, &paired) != nil || paired.NodeID != "node" || paired.Name != "Mac" || paired.UDPPort != 18912 || paired.LANAddrs == nil || paired.APIKey != "" || paired.LANToken != "fixture" || paired.ServerURL != "local-test" || !strings.Contains(string(plain), `"api_key":`) {
				t.Fatal("invalid approved response")
			}
		})
	}
}

func TestDiscoveryRejectsUnsafeRequests(t *testing.T) {
	got := discoveryAddrs([]string{"192.168.1.2:9", "100.64.0.1:9", "8.8.8.8:9", "127.0.0.1:9", "[::1]:9", "198.18.0.1:9", "100.128.1.2:9", "bad"})
	if !slices.Equal(got, []string{"192.168.1.2:9", "100.64.0.1:9"}) {
		t.Fatal("wrong address filter")
	}
	if len([]rune(safeDeviceName(strings.Repeat("中", 100)))) != 64 || safeDeviceName("\n\r\t\u202e\\\"") != "未知设备" {
		t.Fatal("unsafe device name")
	}
	d := discoveryService{reply: func(*net.UDPAddr, string) { t.Error("unexpected reply") }, confirm: func(context.Context, string, string) bool { t.Error("unexpected prompt"); return false }}
	d.handle(t.Context(), &net.UDPAddr{IP: net.ParseIP("8.8.8.8")}, "VISOR_DISCOVER_V2")
	for _, msg := range []string{"PAIR_REQ", "PAIR_REQ n", "PAIR_REQ a\nb abc", "PAIR_REQ x;bad x", "PAIR_REQ  invalid", "PAIR_REQ ok   ", "VISOR_DISCOVER_V2 extra"} {
		d.handle(t.Context(), &net.UDPAddr{IP: net.ParseIP("10.0.0.1")}, msg)
	}
}
