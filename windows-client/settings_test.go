package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWindowsSettings(t *testing.T) {
	restart := 0
	h := settings{paths: locations(t.TempDir()), addr: "127.0.0.1:1234", route: "/settings", node: node{ID: "fixture", Name: "<b>test</b>"}, snapshot: func() (state, string) { return state{Addresses: []string{"192.168.0.2:18912"}}, "ready" }, restart: func() error { restart++; return nil }}
	for _, origin := range []string{"", "https://example.org", "http://" + h.addr} {
		req := httptest.NewRequest("POST", "http://"+h.addr+h.route, strings.NewReader("action=save&sync=on"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if (origin == "http://"+h.addr) != (w.Code == 200) {
			t.Fatal(w.Code)
		}
	}
	if restart != 1 || !h.node.Sync {
		t.Fatal("settings write")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+h.addr+h.route, nil))
	if !strings.Contains(w.Body.String(), "data:image/png;base64,iVBOR") || strings.Contains(w.Body.String(), "<b>test</b>") {
		t.Fatal("QR or escaping")
	}
}

type checkTransport func(*http.Request) (*http.Response, error)

func (f checkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWindowsSettingsNetworkUnlocked(t *testing.T) {
	h := settings{paths: locations(t.TempDir()), addr: "127.0.0.1:1234", route: "/settings", node: node{ID: "fixture", Relay: "https://relay.example.org"}, snapshot: func() (state, string) { return state{}, "ready" }}
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	calls := 0
	http.DefaultTransport = checkTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if !h.TryLock() {
			t.Fatal("network request holding settings lock")
		}
		h.Unlock()
		return nil, errors.New("offline")
	})
	for _, body := range []string{"action=pair", "action=save&relay=https://example.org"} {
		req := httptest.NewRequest("POST", "http://"+h.addr+h.route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://"+h.addr)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	if calls != 2 || h.saving {
		t.Fatalf("requests=%d saving=%v", calls, h.saving)
	}
}
