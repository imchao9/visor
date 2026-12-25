package stream

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Exercise the actual relay reader, stdin command and stderr receipt without
// creating any windows on the developer's machine.
func TestRelayCurtainReceipt(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if err := os.Mkdir("bin", 0700); err != nil {
		t.Fatal(err)
	}
	const helper = `#!/bin/sh
if [ "$1" = "--mic-probe" ]; then exit 2; fi
echo "VD_READY 0 640 360 1" >&2
while IFS= read -r msg; do
 case "$msg" in
 "C 1") echo "CURTAIN 1" >&2;;
 "C 0") echo "CURTAIN 0" >&2;;
 esac
done
`
	if err := os.WriteFile("bin/visor-capture", []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err == nil {
			ch <- ws
		}
	}))
	defer srv.Close()
	s := &UDPServer{}
	s.StartCloudRelay(t.Context(), srv.URL, "fixture", "test")
	select {
	case ws := <-ch:
		defer ws.Close()
		ws.SetReadDeadline(time.Now().Add(4 * time.Second))
		for _, step := range [][2]string{{"HELLO relay 1 60 1000 640 codec=h264", "ACK "}, {"CURTAIN relay 1", "CURTAIN 1"}, {"CURTAIN relay 0", "CURTAIN 0"}} {
			if err := ws.WriteMessage(websocket.TextMessage, []byte(step[0])); err != nil {
				t.Fatal(err)
			}
			_, b, err := ws.ReadMessage()
			if err != nil || len(b) < len(step[1]) || string(b[:len(step[1])]) != step[1] {
				t.Fatal("missing", step[1], err)
			}
		}
		ws.Close()
		deadline := time.Now().Add(2 * time.Second)
		for {
			s.mu.Lock()
			active := s.relayActive
			s.mu.Unlock()
			if !active {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("relay still active")
			}
			time.Sleep(10 * time.Millisecond)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no relay connection")
	}
}
