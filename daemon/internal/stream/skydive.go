package stream

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

func enginePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".visor", "skydive-engine")
}

func validEngine(e string) bool { return e == "mini" || e == "openai" }

func defaultEngine() string {
	data, _ := os.ReadFile(enginePath())
	if e := strings.TrimSpace(string(data)); validEngine(e) {
		return e
	}
	if _, err := os.Stat("/Applications/MiniSkydive.app"); err == nil {
		return "mini"
	}
	return "openai"
}

func selectEngine(e string) error {
	if !validEngine(e) {
		return fmt.Errorf("invalid engine")
	}
	path := enginePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "sky-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(e)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func parseSky(raw, fallback string) (op, engine, text string) {
	verb, arg, _ := strings.Cut(raw, " ")
	op, engine, explicit := strings.Cut(verb, "@")
	if !explicit {
		engine = fallback
	}
	if !validEngine(engine) {
		return "", "", ""
	}
	switch op {
	case "ENGINE":
		if !explicit && validEngine(arg) {
			return op, arg, ""
		}
	case "TEXT":
		if strings.TrimSpace(arg) != "" && len(arg) <= 8000 && utf8.ValidString(arg) && !strings.ContainsAny(arg, "\r\n\x00") {
			return op, engine, arg
		}
	case "START", "STOP", "TOGGLE", "QUERY":
		if arg == "" {
			return op, engine, ""
		}
	}
	return "", "", ""
}

func skydiveCommand(action string, mic bool) (string, protocol.ComputerUseAction) {
	op, engine, body := parseSky(action, defaultEngine())
	return skyAction(op, engine, body, mic)
}

func skyAction(op, engine, body string, mic bool) (string, protocol.ComputerUseAction) {
	switch op {
	case "STOP":
		return "SKYDIVE_ACK STOP", protocol.ComputerUseAction{}
	case "TOGGLE", "TEXT", "START":
		ack := "SKYDIVE_ACK " + op
		if op == "START" {
			ack += fmt.Sprintf(" MIC=%d", bit(mic))
		}
		return ack, protocol.ComputerUseAction{Action: "hotkey", Keys: []string{"skydive_" + engine}, Text: body}
	}
	return "", protocol.ComputerUseAction{}
}

// One request id per logical command, shared by encrypted UDP retries and WSS.
type skyReplies struct {
	sync.Mutex
	entries map[string]string
	order   []string
}

func (r *skyReplies) begin(id string) (string, bool) {
	r.Lock()
	defer r.Unlock()
	if r.entries == nil {
		r.entries = make(map[string]string)
	}
	if result, ok := r.entries[id]; ok {
		return result, false
	}
	if len(r.order) >= 256 {
		delete(r.entries, r.order[0])
		r.order = r.order[1:]
	}
	r.order = append(r.order, id)
	r.entries[id] = ""
	return "", true
}

func (s *UDPServer) handleSky(raw string, reply func(string), microphone func(bool, func(bool))) {
	id := ""
	if strings.HasPrefix(raw, "#") {
		id, raw, _ = strings.Cut(raw, " ")
		if len(id) < 2 || len(id) > 48 {
			return
		}
		if previous, fresh := s.sky.begin(id); !fresh {
			if previous != "" {
				reply(previous)
			}
			return
		}
	}
	finish := func(result string) {
		if id != "" {
			result += " " + id
			s.sky.Lock()
			if _, ok := s.sky.entries[id]; ok {
				s.sky.entries[id] = result
			}
			s.sky.Unlock()
		}
		reply(result)
	}
	op, engine, body := parseSky(raw, defaultEngine())
	switch op {
	case "":
		finish("SKYDIVE_ACK ERROR")
		return
	case "ENGINE":
		if selectEngine(engine) != nil {
			finish("SKYDIVE_ACK ERROR")
			return
		}
		fallthrough
	case "QUERY":
		finish("SKYDIVE_ACK ENGINE " + engine)
		return
	case "STOP":
		microphone(false, func(bool) { finish("SKYDIVE_ACK STOP") })
		return
	}
	ack, act := skyAction(op, engine, body, false)
	go func() {
		if macos.ExecuteGUIAction(act) != nil {
			finish("SKYDIVE_ACK ERROR")
			return
		}
		if op == "START" {
			microphone(true, func(ok bool) { finish(fmt.Sprintf("SKYDIVE_ACK START MIC=%d", bit(ok))) })
		} else {
			finish(ack)
		}
	}()
}
