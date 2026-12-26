// Package winhost translates Visor actions to Windows x64 INPUT records.
// The wire-to-native mapping can also be tested without a Windows desktop.
package winhost

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/imchao9/visor/shared/protocol"
)

// INPUT has an 8-byte header and a 32-byte union on x64. For KEYBDINPUT,
// X packs wVk/wScan, Y is dwFlags, and all remaining fields are zero.
type Input struct {
	Kind, Pad                   uint32
	X, Y                        int32
	Data, Flags, Time, Reserved uint32
	Extra                       uint64
}

func key(vk, scan uint16, flags int32) Input {
	return Input{Kind: 1, X: int32(vk) | int32(scan)<<16, Y: flags}
}

var codes = map[string]uint16{
	"cmd": 17, "command": 17, "ctrl": 17, "control": 17, "option": 18, "alt": 18, "shift": 16, "win": 91, "meta": 91,
	"left": 37, "up": 38, "right": 39, "down": 40, "home": 36, "end": 35, "pageup": 33, "pagedown": 34,
	"enter": 13, "return": 13, "backspace": 8, "delete": 46, "tab": 9, "space": 32, "esc": 27, "escape": 27,
	"[": 219, "]": 221, "-": 189, "=": 187, "/": 191, ".": 190, ",": 188, "\u0060": 192,
}

func chord(keys []string) ([]Input, error) {
	if len(keys) == 0 {
		return nil, fmt.Errorf("empty shortcut")
	}
	switch strings.ToLower(strings.Join(keys, "+")) {
	case "cmd+tab":
		keys = []string{"alt", "tab"}
	case "cmd+space":
		keys = []string{"win", "s"}
	case "cmd+[":
		keys = []string{"alt", "left"}
	case "cmd+]":
		keys = []string{"alt", "right"}
	}
	var events []Input
	for _, k := range keys {
		k = strings.ToLower(strings.TrimSpace(k))
		v := codes[k]
		if len(k) == 1 && (k[0] >= 'a' && k[0] <= 'z' || k[0] >= '0' && k[0] <= '9') {
			v = uint16(strings.ToUpper(k)[0])
		}
		if v == 0 {
			return nil, fmt.Errorf("unknown shortcut key")
		}
		var flags int32
		if v >= 33 && v <= 46 || v == 91 {
			flags = 1
		}
		events = append(events, key(v, 0, flags))
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		e.Y |= 2
		events = append(events, e)
	}
	return events, nil
}
func Events(a protocol.ComputerUseAction) ([]Input, error) {
	var events []Input
	mouse := func(flags uint32) { events = append(events, Input{Flags: flags}) }
	move := func(x, y float64) {
		events = append(events, Input{Flags: 0x8001, X: int32(max(0, min(1, x))*65535 + .5), Y: int32(max(0, min(1, y))*65535 + .5)})
	}
	click := func() { mouse(2); mouse(4) }
	shortcut := func(keys ...string) { e, _ := chord(keys); events = append(events, e...) }
	kind := strings.ToLower(a.Action)
	switch kind {
	case "hotkey", "press_key":
		if len(a.Keys) == 1 && (a.Keys[0] == "skydive_mini" || a.Keys[0] == "skydive_openai") {
			if a.Text == "" {
				return nil, fmt.Errorf("voice unavailable")
			}
			kind = "type"
		} else {
			if len(a.Keys) == 0 {
				a.Keys = strings.Split(a.Text, "+")
			}
			return chord(a.Keys)
		}
	case "mission_control":
		return chord([]string{"win", "tab"})
	}
	switch kind {
	case "type", "type_enter", "click_and_type", "click_and_type_enter", "replace_input", "replace_input_enter", "clear_input":
		if kind != "type" && kind != "type_enter" && (a.XNorm > 0 || a.YNorm > 0) {
			move(a.XNorm, a.YNorm)
			click()
		}
		if strings.HasPrefix(kind, "replace") || kind == "clear_input" {
			shortcut("ctrl", "a")
			shortcut("backspace")
		}
		if kind != "clear_input" {
			for _, unit := range utf16.Encode([]rune(strings.ReplaceAll(a.Text, "\r\n", "\n"))) {
				if unit == '\n' || unit == '\r' {
					shortcut("enter")
					continue
				}
				events = append(events, key(0, unit, 4), key(0, unit, 6))
			}
		}
		if strings.HasSuffix(kind, "_enter") {
			shortcut("enter")
		}
	case "scroll":
		move(a.XNorm, a.YNorm)
		// Mac uses six pixels per protocol unit. Approximate a 60 px notch
		// with ten units, preserving fractional WHEEL_DELTA for precision input.
		const step = 120 / 10
		for _, axis := range []struct {
			delta     int
			flag      uint32
			direction int
		}{{a.DeltaY, 0x800, 1}, {a.DeltaX, 0x1000, -1}} {
			if axis.delta != 0 {
				events = append(events, Input{Flags: axis.flag, Data: uint32(max(-120, min(120, axis.delta)) * step * axis.direction)})
			}
		}
	default:
		move(a.XNorm, a.YNorm)
		switch kind {
		case "move", "mouse_drag":
		case "mouse_down":
			mouse(2)
		case "mouse_up":
			mouse(4)
		case "drag":
			mouse(2)
			move(a.EndXNorm, a.EndYNorm)
			mouse(4)
		case "click":
			click()
		case "double_click":
			click()
			click()
		case "triple_click":
			click()
			click()
			click()
		case "right_click":
			mouse(8)
			mouse(16)
		case "middle_click":
			mouse(32)
			mouse(64)
		default:
			return nil, fmt.Errorf("unsupported input action")
		}
	}
	return events, nil
}
