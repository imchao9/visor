package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirect(t *testing.T) {
	home := t.TempDir()
	p := locations(home)
	if p.inbox != filepath.Join(home, "Downloads", "Visor") || p.status != filepath.Join(home, ".visor", "host_state.json") {
		t.Fatal(p)
	}
	n, err := configure(p.config, node{}, "", false)
	if err != nil || n.ID == "" || n.Token != "" {
		t.Fatal("direct config", err)
	}
	b, err := os.ReadFile(p.config)
	var cfg node
	if err != nil || json.Unmarshal(b, &cfg) != nil || cfg != n {
		t.Fatal("readback")
	}
	if _, err = n.pair(state{}); err == nil {
		t.Fatal("missing address")
	}
	addr := "192.168.0.2:18912"
	uri, err := n.pair(state{Addresses: []string{"127.0.0.1:80", addr}})
	if err != nil || !strings.HasSuffix(uri, "?direct="+n.ID+"&l="+addr) {
		t.Fatal("direct pairing")
	}
}
func TestOrigin(t *testing.T) {
	for _, raw := range []string{"http://example.org", "https://u@example.org", "https://example.org/a", "https://example.org?x=y", "file:///host"} {
		if _, e := origin(raw); e == nil {
			t.Fatal(raw)
		}
	}
	if base, e := origin(" https://relay.example.org/ "); e != nil || base != "https://relay.example.org" {
		t.Fatal(base, e)
	}
}
