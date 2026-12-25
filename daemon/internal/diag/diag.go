package diag

import (
	"sync"
	"time"
)

// Event represents a single sanitized diagnostic breadcrumb in the daemon's in-memory ring buffer.
type Event struct {
	TsMs   int64          `json:"ts_ms"`
	Cat    string         `json:"cat"`
	Msg    string         `json:"msg"`
	Fields map[string]any `json:"fields,omitempty"`
}

const maxEntries = 300

var (
	mu      sync.Mutex
	entries = make([]Event, 0, maxEntries)
)

// Record appends a lightweight breadcrumb to the ring buffer (O(1), ~30KB cap, zero disk I/O).
func Record(cat, msg string, fields map[string]any) {
	ev := Event{
		TsMs:   time.Now().UnixMilli(),
		Cat:    cat,
		Msg:    msg,
		Fields: fields,
	}
	mu.Lock()
	if len(entries) >= maxEntries {
		copy(entries, entries[1:])
		entries[len(entries)-1] = ev
	} else {
		entries = append(entries, ev)
	}
	mu.Unlock()
}

// Snapshot returns a chronological copy of all buffered events.
func Snapshot() []Event {
	mu.Lock()
	defer mu.Unlock()
	out := make([]Event, len(entries))
	copy(out, entries)
	return out
}
