package main

// Relay metering: how many bytes the relay carries now, in total and per room. Every relayed byte is counted once, in
// the room its two players share (see relayRoomMeter), with an atomic add on a counter the stream or the datagram
// already reaches: no lock is taken per packet. A sampler reads the counters once a second into a ring of the last
// minute, from which the 10 s and 60 s rates of /api/stats (relay_load) and /metrics come. A room's counter and ring
// live as long as the room: roomRemoved drops them.
//
// A rate is the bytes counted in the window divided by the window, so the first minute after the start (or after a room
// opens) counts the seconds that did not happen yet as quiet.

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	relayWindowShort = 10 // seconds
	relayWindowLong  = 60
	relayTopRooms    = 5 // rooms listed in relay_load.top_rooms
)

// rateRing holds the cumulative byte count at each of the last relayWindowLong+1 ticks, so the bytes of any window up to
// a minute are a difference of two entries. Entries before a counter's first tick are zero, which is what it counted.
type rateRing [relayWindowLong + 1]uint64

func (r *rateRing) put(tick int, v uint64) { r[tick%len(r)] = v }

// delta is the bytes counted in the w ticks up to tick.
func (r *rateRing) delta(tick, w int) uint64 {
	var before uint64
	if tick >= w {
		before = r[(tick-w)%len(r)]
	}
	return r[tick%len(r)] - before
}

// roomMeter counts the relayed bytes of one room.
//
// An invite-only room (private) is not listed by /api/stats, so top_rooms leaves it out too; it still counts in the rates
// and in the active rooms.
type roomMeter struct {
	id      uint64
	title   string
	bytes   atomic.Uint64
	closed  atomic.Bool // the room is gone: a stream that outlives it counts under "outside rooms" from then on
	private atomic.Bool // the room is invite-only (set by setRoomAccess)
	bucket  *byteBucket // -relay-rate-room, shared by the room's streams and datagrams; nil for no limit
	ring    *rateRing   // the sampler's; under relayMeters.mu; nil until the room has carried a byte
}

// roomBucket is the room's -relay-rate-room bucket; nil for no limit, and for a nil meter (outside rooms).
func (m *roomMeter) roomBucket() *byteBucket {
	if m == nil {
		return nil
	}
	return m.bucket
}

// roomRate is one room's average rate over the last minute.
type roomRate struct {
	id      uint64
	title   string
	rate60  float64 // bytes per second
	private bool    // invite-only: not listed
}

// relayMeters is the registry of open rooms' meters, the bucket for traffic that belongs to no open room, and the
// sampler's state. mu is taken by room open and close, the sampler and the stats, never by the relay's per-packet path.
type relayMeters struct {
	mu      sync.Mutex
	rooms   map[uint64]*roomMeter
	outside roomMeter // pairs that share no open room: a stream whose room has closed
	tick    int
	total   rateRing
	rate10  float64 // as of the last sample, bytes per second
	rate60  float64
	top     []roomRate // the busiest rooms of the last sample, highest first, at most relayTopRooms; replaced, never edited
	active  int        // rooms that carried bytes in the last minute
}

func newRelayMeters() *relayMeters {
	return &relayMeters{rooms: map[uint64]*roomMeter{}}
}

// add makes the meter of a room that has just opened. perRoom is -relay-rate-room.
func (m *relayMeters) add(id uint64, title string, perRoom int) *roomMeter {
	rm := &roomMeter{id: id, title: title, bucket: newByteBucket(perRoom)}
	m.mu.Lock()
	m.rooms[id] = rm
	m.mu.Unlock()
	return rm
}

// remove ends the meter of a room that has closed: it leaves the registry (and with it its ring), and later bytes of a
// stream still holding it count as outside rooms.
func (m *relayMeters) remove(rm *roomMeter) {
	rm.closed.Store(true)
	m.mu.Lock()
	if m.rooms[rm.id] == rm {
		delete(m.rooms, rm.id)
	}
	m.mu.Unlock()
}

// sample records one reading: total is the relay's cumulative byte count now. The sampler calls it once a second; a test
// calls it directly.
func (m *relayMeters) sample(total uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tick++
	t := m.tick
	m.total.put(t, total)
	m.rate10 = float64(m.total.delta(t, relayWindowShort)) / relayWindowShort
	m.rate60 = float64(m.total.delta(t, relayWindowLong)) / relayWindowLong
	var busy []roomRate
	for _, rm := range m.rooms {
		b := rm.bytes.Load()
		if rm.ring == nil {
			if b == 0 {
				continue // never carried a byte: nothing to keep
			}
			rm.ring = new(rateRing)
		}
		rm.ring.put(t, b)
		if d := rm.ring.delta(t, relayWindowLong); d > 0 {
			busy = append(busy, roomRate{rm.id, rm.title, float64(d) / relayWindowLong, rm.private.Load()})
		}
	}
	m.active = len(busy)
	slices.SortFunc(busy, func(a, b roomRate) int {
		switch {
		case a.rate60 > b.rate60:
			return -1
		case a.rate60 < b.rate60:
			return 1
		case a.id < b.id:
			return -1
		case a.id > b.id:
			return 1
		}
		return 0
	})
	top := make([]roomRate, 0, min(len(busy), relayTopRooms))
	for _, r := range busy {
		if len(top) == relayTopRooms {
			break
		}
		if !r.private {
			top = append(top, r)
		}
	}
	m.top = top
}

// relayRoomMeter is the meter a relayed packet between a and b is counted under: the room both are members of, the
// oldest if they share several, else the outside-rooms bucket. The caller holds s.mu.
func (s *Server) relayRoomMeter(a, b *client) *roomMeter {
	var best *room
	for id, r := range a.rooms {
		if b.rooms[id] != nil && r.meter != nil && (best == nil || roomBefore(r, best)) {
			best = r
		}
	}
	if best == nil {
		return &s.meters.outside
	}
	return best.meter
}

// countRelayed adds n relayed bytes to the relay's total and to meter m (nil, or a room that has closed since: outside
// rooms). It is the only place the total grows, and it takes no lock.
func (s *Server) countRelayed(m *roomMeter, n int) {
	if n <= 0 {
		return
	}
	atomic.AddUint64(&s.relayed, uint64(n))
	if m == nil || m.closed.Load() {
		m = &s.meters.outside
	}
	m.bytes.Add(uint64(n))
}

// runRelaySampler samples the relay once a second until the server stops.
func (s *Server) runRelaySampler() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			s.meters.sample(atomic.LoadUint64(&s.relayed))
		case <-s.stopped:
			return
		}
	}
}

// relayLoadJSON is the relay_load object of /api/stats: how fast the relay runs now and against what cap.
type relayLoadJSON struct {
	Rate10s float64 `json:"rate_10s"` // bytes per second over the last 10 s
	Rate60s float64 `json:"rate_60s"` // and over the last minute
	Cap     int     `json:"cap"`      // -relay-rate-total, 0 for none
	// HeadroomPct is 100 × (1 − rate_60s / cap), null without a cap.
	HeadroomPct *float64       `json:"headroom_pct"`
	TopRooms    []relayTopRoom `json:"top_rooms"`

	roomsActive int // rooms with relay traffic in the last minute, for /metrics only
}

type relayTopRoom struct {
	ID      uint64  `json:"id"`
	Title   string  `json:"title"`
	Rate60s float64 `json:"rate_60s"`
}

// round1 rounds to one decimal, so the JSON does not carry the float noise of a division.
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// relayLoad reads the last sample. It takes only the meters' lock, so it can run outside s.mu.
func (s *Server) relayLoad() relayLoadJSON {
	m := s.meters
	m.mu.Lock()
	rate10, rate60, top, active := m.rate10, m.rate60, m.top, m.active
	m.mu.Unlock()
	l := relayLoadJSON{Rate10s: round1(rate10), Rate60s: round1(rate60), Cap: s.relayRateTotal,
		TopRooms: make([]relayTopRoom, len(top)), roomsActive: active}
	for i, r := range top {
		l.TopRooms[i] = relayTopRoom{ID: r.id, Title: r.title, Rate60s: round1(r.rate60)}
	}
	if s.relayRateTotal > 0 {
		h := round1(100 * (1 - rate60/float64(s.relayRateTotal)))
		l.HeadroomPct = &h
	}
	return l
}
