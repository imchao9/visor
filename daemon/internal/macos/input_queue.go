package macos

import (
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type queuedGUIAction struct {
	act     protocol.ComputerUseAction
	done    chan error
	onError func(error)
}

// InputQueue serializes all remote GUI actions onto a single ordered consumer goroutine
// while coalescing redundant high-frequency pointer/drag/scroll events in-place so queues
// never build up latency and out-of-order UDP packets never cause cursor jumps.
type InputQueue struct {
	mu                sync.Mutex
	cond              *sync.Cond
	items             []queuedGUIAction
	maxQueue          int
	lastContinuousSeq uint64
	lastContinuousAt  time.Time
	started           bool
	closed            bool
	execFn            func(protocol.ComputerUseAction) error
}

func NewInputQueue(maxQueue int, execFn func(protocol.ComputerUseAction) error) *InputQueue {
	if maxQueue <= 0 {
		maxQueue = 128
	}
	q := &InputQueue{
		maxQueue: maxQueue,
		execFn:   execFn,
	}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *InputQueue) ensureStartedLocked() {
	if q.started || q.closed {
		return
	}
	q.started = true
	go q.loop()
}

func (q *InputQueue) loop() {
	for {
		q.mu.Lock()
		for len(q.items) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.items) == 0 && q.closed {
			q.mu.Unlock()
			return
		}
		item := q.items[0]
		// Avoid retaining references in backing array
		q.items[0] = queuedGUIAction{}
		q.items = q.items[1:]
		if len(q.items) == 0 {
			q.items = q.items[:0]
		}
		fn := q.execFn
		q.mu.Unlock()

		var err error
		if fn != nil {
			err = fn(item.act)
		}
		if item.done != nil {
			item.done <- err
		} else if err != nil && item.onError != nil {
			item.onError(err)
		}
	}
}

// Close drains remaining queued items and stops the consumer goroutine (used in tests).
func (q *InputQueue) Close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}

func isContinuousPointerAction(kind string) bool {
	return kind == "move" || kind == "mouse_drag"
}

func clampScrollDelta(v, limit int) int {
	if v > limit {
		return limit
	}
	if v < -limit {
		return -limit
	}
	return v
}

// EnqueueAsync submits a GUI action without blocking the caller (UDP/WS read loop).
// Continuous move/mouse_drag/scroll events coalesce in-place with an unconsumed tail of the
// same type & display; discrete events preserve strict arrival ordering.
func (q *InputQueue) EnqueueAsync(act protocol.ComputerUseAction, onError func(error)) {
	q.enqueueInternal(act, nil, onError)
}

// ExecuteSync submits a GUI action through the same ordered queue and waits for completion.
func (q *InputQueue) ExecuteSync(act protocol.ComputerUseAction) error {
	done := make(chan error, 1)
	if !q.enqueueInternal(act, done, nil) {
		return nil
	}
	return <-done
}

func (q *InputQueue) enqueueInternal(act protocol.ComputerUseAction, done chan error, onError func(error)) bool {
	kind := strings.ToLower(strings.TrimSpace(act.Action))

	q.mu.Lock()
	defer q.mu.Unlock()

	if q.closed {
		return false
	}

	// Sequence-based reorder protection for UDP continuous pointer packets.
	if act.Seq > 0 {
		now := time.Now()
		idleReset := !q.lastContinuousAt.IsZero() && now.Sub(q.lastContinuousAt) > 1500*time.Millisecond
		sessionRestart := idleReset || (act.Seq == 1 && q.lastContinuousSeq > 1) || (act.Seq <= 4 && q.lastContinuousSeq > 16)
		if isContinuousPointerAction(kind) {
			if q.lastContinuousSeq > 0 && act.Seq <= q.lastContinuousSeq {
				if sessionRestart {
					q.lastContinuousSeq = act.Seq
					q.lastContinuousAt = now
				} else {
					return false
				}
			} else {
				q.lastContinuousSeq = act.Seq
				q.lastContinuousAt = now
			}
		} else if kind == "mouse_down" || kind == "click" || kind == "double_click" || kind == "right_click" {
			if sessionRestart || act.Seq > q.lastContinuousSeq {
				q.lastContinuousSeq = act.Seq
				q.lastContinuousAt = now
			}
		}
	}

	// Drop stale unconsumed async move right before a discrete click/down so taps never lag behind stale moves.
	if kind == "click" || kind == "double_click" || kind == "right_click" || kind == "mouse_down" {
		if n := len(q.items); n > 0 && q.items[n-1].done == nil &&
			strings.EqualFold(q.items[n-1].act.Action, "move") {
			q.items = q.items[:n-1]
		}
	}

	// Coalesce consecutive async continuous events of the same action & display in-place.
	if done == nil && len(q.items) > 0 {
		tail := &q.items[len(q.items)-1]
		if tail.done == nil && tail.act.Display == act.Display && strings.EqualFold(tail.act.Action, kind) {
			if isContinuousPointerAction(kind) {
				tail.act.XNorm = act.XNorm
				tail.act.YNorm = act.YNorm
				tail.act.DXNorm += act.DXNorm
				tail.act.DYNorm += act.DYNorm
				if act.Seq > 0 {
					tail.act.Seq = act.Seq
				}
				return true
			}
			if kind == "scroll" {
				tail.act.XNorm = act.XNorm
				tail.act.YNorm = act.YNorm
				tail.act.DeltaX = clampScrollDelta(tail.act.DeltaX+act.DeltaX, 48)
				tail.act.DeltaY = clampScrollDelta(tail.act.DeltaY+act.DeltaY, 48)
				if act.Seq > 0 {
					tail.act.Seq = act.Seq
				}
				return true
			}
		}
	}

	// Bound queue depth under extreme bursts by shedding oldest async continuous event first.
	if len(q.items) >= q.maxQueue {
		dropped := false
		for i := 0; i < len(q.items); i++ {
			k := strings.ToLower(q.items[i].act.Action)
			if q.items[i].done == nil && (isContinuousPointerAction(k) || k == "scroll") {
				q.items = append(q.items[:i], q.items[i+1:]...)
				dropped = true
				break
			}
		}
		if !dropped && done == nil && isContinuousPointerAction(kind) {
			return false
		}
	}

	q.items = append(q.items, queuedGUIAction{
		act:     act,
		done:    done,
		onError: onError,
	})
	q.ensureStartedLocked()
	q.cond.Signal()
	return true
}

// IsKeyboardInput identifies actions that need no display coordinates.
func IsKeyboardInput(action string) bool {
	switch action {
	case "hotkey", "press_key", "type", "type_enter", "wake_screen":
		return true
	}
	return false
}
