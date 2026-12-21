package client

import (
	"sync"
	"time"
)

// The round trip a player reports to the server. The connection times every call, from the send to the reply (the
// server's own work is included, so it is an upper bound on the network round trip), and keeps the smallest of the
// last rttSamples still within rttMaxAge. Heartbeat carries it when ReportRTT(true) has been called. The server only displays it, and
// nobody checks it.
const (
	rttSamples = 8
	rttMaxAge  = 60 * time.Second
	unknownRTT = 0xFFFF
	maxRTT     = 60000 * time.Millisecond // the server ignores more; so does the client
)

type rttTracker struct {
	mu   sync.Mutex
	ms   [rttSamples]uint16
	at   [rttSamples]time.Time
	n    int
	next int
}

func (r *rttTracker) note(d time.Duration) {
	if d < 0 || d > maxRTT {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ms[r.next] = uint16(d / time.Millisecond)
	r.at[r.next] = time.Now()
	r.next = (r.next + 1) % rttSamples
	if r.n < rttSamples {
		r.n++
	}
}

// report omits the field before the first sample. Once all samples expire,
// send unknownRTT to clear the server's last report.
func (r *rttTracker) report() (uint16, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n == 0 {
		return 0, false
	}
	now, best := time.Now(), uint16(unknownRTT)
	for i, v := range r.ms[:r.n] {
		if v < best && now.Sub(r.at[i]) <= rttMaxAge {
			best = v
		}
	}
	return best, true
}

// RTT is the smallest of the last eight round trips measured in the last 60 seconds.
// It reports false if none is that recent.
func (c *Conn) RTT() (time.Duration, bool) {
	ms, ok := c.rtt.report()
	if ms == unknownRTT {
		return 0, false
	}
	return time.Duration(ms) * time.Millisecond, ok
}

// ReportRTT chooses whether Heartbeat carries RTT, which the server shows next to the player's name as reported by
// the player. It is off until this is called with true, which is recommended.
func (c *Conn) ReportRTT(on bool) { c.reportRTT.Store(on) }
