package stream

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSkyEngine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, e := range []string{"mini", "openai"} {
		if selectEngine(e) != nil || defaultEngine() != e {
			t.Fatal(e)
		}
		for _, verb := range []string{"TEXT", "TEXT@" + e} {
			op, target, text := parseSky(verb+" 帮我打开 Terminal 🧪", defaultEngine())
			if op != "TEXT" || target != e || text != "帮我打开 Terminal 🧪" {
				t.Fatal(verb)
			}
		}
	}
	for _, target := range []string{"mini", "openai"} {
		ack, act := skydiveCommand("TEXT@"+target+" 帮我打开终端查一下端口占用", false)
		if ack != "SKYDIVE_ACK TEXT" || len(act.Keys) != 1 || act.Keys[0] != "skydive_"+target || act.Text != "帮我打开终端查一下端口占用" {
			t.Fatal("wrong route")
		}
	}
	for _, bad := range []string{"TEXT@other a", "ENGINE other", "TEXT@mini ", "TEXT hello\nSTOP", "START@", "TOGGLE x"} {
		if op, _, _ := parseSky(bad, "openai"); op != "" {
			t.Fatal(bad)
		}
	}
	s := new(UDPServer)
	for _, raw := range []string{"#a ENGINE mini", "#b ENGINE openai", "#a ENGINE mini"} {
		s.handleSky(raw, func(reply string) {
			if reply == "" {
				t.Fatal(raw)
			}
		}, nil)
	}
	if defaultEngine() != "openai" {
		t.Fatal("duplicate applied")
	}
}

func TestSkyMenuAndStreamSync(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := newTransferHandler(TransferOptions{}, 18914)
	request := func(method, host, body string, authorized bool, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/local/skydive", strings.NewReader(body))
		req.RemoteAddr = host + ":1234"
		if authorized {
			req.Header.Set("X-Visor-Token", server.token)
		}
		rr := httptest.NewRecorder()
		server.srv.Handler.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatal(rr.Code)
		}
		return rr.Body.String()
	}
	request("POST", "127.0.0.1", `{"engine":"mini"}`, false, 401)
	request("POST", "192.0.2.10", `{"engine":"mini"}`, true, 403)
	request("POST", "127.0.0.1", `{"engine":"invalid"}`, true, 400)
	request("POST", "127.0.0.1", `{"engine":"mini"}`, true, 200)
	s := new(UDPServer)
	var reply string
	s.handleSky("QUERY", func(r string) { reply = r }, nil)
	if reply != "SKYDIVE_ACK ENGINE mini" {
		t.Fatal(reply)
	}
	s.handleSky("#1 ENGINE openai", func(r string) { reply = r }, nil)
	if reply != "SKYDIVE_ACK ENGINE openai #1" || !strings.Contains(request("GET", "127.0.0.1", "", true, 200), `"openai"`) {
		t.Fatal("selection not shared")
	}
}

func TestSkyUnicodeCommandBoundaries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, engine := range []string{"mini", "openai"} {
		// Put a non-BMP scalar across the first 16 UTF-16 units.
		text := strings.Repeat("A", 15) + "🧪帮我打开终端查一下端口占用 e\u0301"
		text += strings.Repeat("x", 8000-len(text))
		cmd := "TEXT@" + engine + " " + text
		ack, act := skydiveCommand(cmd, false)
		if ack != "SKYDIVE_ACK TEXT" || act.Text != text {
			t.Fatal("Unicode text changed in transit")
		}
		if ack, _ := skydiveCommand(cmd+"x", false); ack != "" {
			t.Fatal("oversize text accepted")
		}
	}
}
