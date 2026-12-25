package macos

import (
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestClampNormToDisplayPoint(t *testing.T) {
	disp := protocol.DisplayInfo{
		Index:  1,
		Name:   "Built-in",
		X:      0,
		Y:      0,
		Width:  1512,
		Height: 982,
	}

	px, py := clampNormToDisplayPoint(disp, 0.5, 0.5)
	if px != 756 || py != 491 {
		t.Fatalf("expected center (756, 491), got (%.2f, %.2f)", px, py)
	}

	// Out-of-bounds negative & >1.0 must be clamped cleanly inside [X, X+Width-1] x [Y, Y+Height-1]
	px, py = clampNormToDisplayPoint(disp, -0.25, 1.35)
	if px != 0 || py != 981 {
		t.Fatalf("expected clamped (0, 981), got (%.2f, %.2f)", px, py)
	}

	// Secondary monitor with negative origin
	ext := protocol.DisplayInfo{
		Index:  2,
		Name:   "External",
		X:      -1920,
		Y:      0,
		Width:  1920,
		Height: 1080,
	}
	px, py = clampNormToDisplayPoint(ext, 1.0, 0.0)
	if px != -1 || py != 0 {
		t.Fatalf("expected secondary clamped (-1, 0), got (%.2f, %.2f)", px, py)
	}
}

func TestScrollActionDeltaXYRoundTrip(t *testing.T) {
	in := protocol.ComputerUseAction{
		Action:  "scroll",
		Display: 1,
		XNorm:   0.42,
		YNorm:   0.68,
		DeltaY:  -6,
		DeltaX:  3,
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out protocol.ComputerUseAction
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out.DeltaY != -6 || out.DeltaX != 3 || out.XNorm != 0.42 || out.YNorm != 0.68 {
		t.Fatalf("unexpected round-trip payload: %+v", out)
	}
}

func TestDragDeltaAndSeqRoundTrip(t *testing.T) {
	in := protocol.ComputerUseAction{
		Action:  "mouse_drag",
		Display: 1,
		XNorm:   0.612,
		YNorm:   0.488,
		DXNorm:  0.015,
		DYNorm:  -0.008,
		Seq:     42,
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out protocol.ComputerUseAction
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out.Action != "mouse_drag" || out.Seq != 42 ||
		math.Abs(out.DXNorm-0.015) > 1e-9 || math.Abs(out.DYNorm+0.008) > 1e-9 {
		t.Fatalf("unexpected round-trip payload: %+v", out)
	}
}

func TestInputQueueCoalescesDragAndPreservesExactMouseUpOrder(t *testing.T) {
	gate := make(chan struct{})
	firstEntered := make(chan struct{})

	var mu sync.Mutex
	var executed []protocol.ComputerUseAction

	q := NewInputQueue(64, func(act protocol.ComputerUseAction) error {
		if act.Action == "mouse_down" {
			close(firstEntered)
			<-gate
		}
		mu.Lock()
		executed = append(executed, act)
		mu.Unlock()
		return nil
	})
	defer q.Close()

	// Start a drag: mouse_down blocks worker while burst of mouse_drag + out-of-order seq + mouse_up arrive
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_down", Display: 1, XNorm: 0.20, YNorm: 0.20, Seq: 1}, nil)
	<-firstEntered

	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_drag", Display: 1, XNorm: 0.25, YNorm: 0.22, DXNorm: 0.05, DYNorm: 0.02, Seq: 2}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_drag", Display: 1, XNorm: 0.35, YNorm: 0.28, DXNorm: 0.10, DYNorm: 0.06, Seq: 3}, nil)
	// Stale out-of-order UDP packet (seq 2 <= 3) must be dropped!
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_drag", Display: 1, XNorm: 0.10, YNorm: 0.10, DXNorm: -0.25, DYNorm: -0.18, Seq: 2}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_drag", Display: 1, XNorm: 0.50, YNorm: 0.40, DXNorm: 0.15, DYNorm: 0.12, Seq: 4}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_up", Display: 1, XNorm: 0.50, YNorm: 0.40, Seq: 5}, nil)

	close(gate)

	// Barrier sync call guarantees all prior async items drained
	if err := q.ExecuteSync(protocol.ComputerUseAction{Action: "wait", Display: 1, WaitMs: 1}); err != nil {
		t.Fatalf("sync barrier failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(executed) != 4 { // mouse_down, 1 coalesced mouse_drag, mouse_up, wait
		t.Fatalf("expected 4 executed actions (coalesced drag), got %d: %+v", len(executed), executed)
	}
	if executed[0].Action != "mouse_down" || executed[1].Action != "mouse_drag" || executed[2].Action != "mouse_up" {
		t.Fatalf("broken order: %+v", executed)
	}
	drag := executed[1]
	if math.Abs(drag.XNorm-0.50) > 1e-6 || math.Abs(drag.YNorm-0.40) > 1e-6 {
		t.Fatalf("coalesced drag did not keep latest coords: %+v", drag)
	}
	if math.Abs(drag.DXNorm-0.30) > 1e-6 || math.Abs(drag.DYNorm-0.20) > 1e-6 {
		t.Fatalf("coalesced drag did not sum deltas (expected 0.30, 0.20): %+v", drag)
	}
	up := executed[2]
	if math.Abs(up.XNorm-0.50) > 1e-6 || math.Abs(up.YNorm-0.40) > 1e-6 {
		t.Fatalf("mouse_up final coordinate mismatch: %+v", up)
	}
}

func TestInputQueueDropsStaleMoveBeforeClickAndCoalescesScroll(t *testing.T) {
	gate := make(chan struct{})
	started := make(chan struct{})

	var mu sync.Mutex
	var executed []protocol.ComputerUseAction

	q := NewInputQueue(64, func(act protocol.ComputerUseAction) error {
		if act.Action == "hotkey" {
			close(started)
			<-gate
		}
		mu.Lock()
		executed = append(executed, act)
		mu.Unlock()
		return nil
	})
	defer q.Close()

	q.EnqueueAsync(protocol.ComputerUseAction{Action: "hotkey", Display: 1, Keys: []string{"esc"}}, nil)
	<-started

	// Stale move queued right before click should be dropped
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "move", Display: 1, XNorm: 0.1, YNorm: 0.1, Seq: 10}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "click", Display: 1, XNorm: 0.7, YNorm: 0.8, Seq: 11}, nil)
	// Consecutive scrolls coalesce deltas
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "scroll", Display: 1, XNorm: 0.7, YNorm: 0.8, DeltaY: -4, DeltaX: 1}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "scroll", Display: 1, XNorm: 0.7, YNorm: 0.8, DeltaY: -6, DeltaX: 2}, nil)

	close(gate)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(executed)
		mu.Unlock()
		if n >= 3 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(executed) != 3 { // hotkey, click, coalesced scroll
		t.Fatalf("expected 3 actions, got %d: %+v", len(executed), executed)
	}
	if executed[1].Action != "click" || executed[2].Action != "scroll" {
		t.Fatalf("unexpected sequence: %+v", executed)
	}
	if executed[2].DeltaY != -10 || executed[2].DeltaX != 3 {
		t.Fatalf("expected coalesced scroll (-10, 3), got (%d, %d)", executed[2].DeltaY, executed[2].DeltaX)
	}
}

func TestMissionControlOpenArgs(t *testing.T) {
	app := "/System/Applications/Mission Control.app"
	gotAll := missionControlOpenArgs(app, "")
	wantAll := []string{"-n", "-a", app}
	if len(gotAll) != len(wantAll) {
		t.Fatalf("mission_control args mismatch: got %v, want %v", gotAll, wantAll)
	}
	for i := range wantAll {
		if gotAll[i] != wantAll[i] {
			t.Fatalf("mission_control arg[%d]: got %q, want %q", i, gotAll[i], wantAll[i])
		}
	}

	gotDesk := missionControlOpenArgs(app, "1")
	wantDesk := []string{"-n", "-a", app, "--args", "1"}
	if len(gotDesk) != len(wantDesk) {
		t.Fatalf("show_desktop args mismatch: got %v, want %v", gotDesk, wantDesk)
	}
	for i := range wantDesk {
		if gotDesk[i] != wantDesk[i] {
			t.Fatalf("show_desktop arg[%d]: got %q, want %q", i, gotDesk[i], wantDesk[i])
		}
	}
}

func TestInputQueueResetsSeqCleanlyOnShortSessionReconnect(t *testing.T) {
	var mu sync.Mutex
	var executed []protocol.ComputerUseAction

	q := NewInputQueue(64, func(act protocol.ComputerUseAction) error {
		mu.Lock()
		executed = append(executed, act)
		mu.Unlock()
		return nil
	})
	defer q.Close()

	// Previous mobile session ended after only 10 events (between 5..16)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "move", Display: 1, XNorm: 0.4, YNorm: 0.4, Seq: 10}, nil)
	if err := q.ExecuteSync(protocol.ComputerUseAction{Action: "wait", Display: 1, WaitMs: 1}); err != nil {
		t.Fatalf("sync barrier 1 failed: %v", err)
	}

	// New mobile session reconnects and starts seq from 1 -> must NOT be dropped!
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_down", Display: 1, XNorm: 0.2, YNorm: 0.2, Seq: 1}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_drag", Display: 1, XNorm: 0.3, YNorm: 0.3, DXNorm: 0.1, DYNorm: 0.1, Seq: 2}, nil)
	q.EnqueueAsync(protocol.ComputerUseAction{Action: "mouse_up", Display: 1, XNorm: 0.3, YNorm: 0.3, Seq: 3}, nil)
	if err := q.ExecuteSync(protocol.ComputerUseAction{Action: "wait", Display: 1, WaitMs: 1}); err != nil {
		t.Fatalf("sync barrier 2 failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	var dragCount int
	for _, a := range executed {
		if a.Action == "mouse_drag" {
			dragCount++
		}
	}
	if dragCount != 1 {
		t.Fatalf("expected reconnected session mouse_drag to execute, got dragCount=%d, executed=%+v", dragCount, executed)
	}
}

func TestValidateOpenURL(t *testing.T) {
	if got, err := ValidateOpenURL("https://example.com/search?q=visor"); err != nil || got != "https://example.com/search?q=visor" {
		t.Fatalf("expected valid https url, got %q err=%v", got, err)
	}
	if got, err := ValidateOpenURL("http://localhost:8080"); err != nil || got != "http://localhost:8080" {
		t.Fatalf("expected valid http url, got %q err=%v", got, err)
	}
	for _, bad := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "-a Safari", "https://", "ftp://example.com"} {
		if _, err := ValidateOpenURL(bad); err == nil {
			t.Fatalf("expected error for unsafe open_url %q", bad)
		}
	}
}
