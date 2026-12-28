package stream

import "time"

// One controller per capture. Only the stdin writer mutates it. Viewer requests
// set a ceiling, so a mode change cannot cancel a congestion backoff.
type streamRate struct {
	current, ceiling            int
	lastDrop, nextRise, lastPLI time.Time
}

func newStreamRate(target int, now time.Time) streamRate {
	target = clampRelayBitrate(target, false)
	return streamRate{current: min(target, 16000), ceiling: target, nextRise: now.Add(400 * time.Millisecond)}
}

func (r *streamRate) step(now time.Time, target int, pressure, pli bool) int {
	if target > 0 {
		r.ceiling = clampRelayBitrate(target, false)
		r.current = min(r.current, r.ceiling)
	}
	if pli {
		pressure = pressure || now.Sub(r.lastPLI) <= 400*time.Millisecond
		r.lastPLI = now
	}
	if pressure {
		r.nextRise = now.Add(time.Second)
		if now.Sub(r.lastDrop) >= 150*time.Millisecond {
			r.current = max(relayMinBitrateKbps, r.current*65/100)
			r.lastDrop = now
		}
	} else if !now.Before(r.nextRise) {
		r.current = min(r.ceiling, r.current+max(500, r.current/10))
		r.nextRise = now.Add(400 * time.Millisecond)
	}
	return r.current
}

func (c *capturePipe) signal(congestion bool) {
	if c == nil {
		return
	}
	ch := c.activity
	if congestion {
		ch = c.pressure
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}
