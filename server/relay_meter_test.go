package main

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// meterRoom opens a room in s the way createRoom does (roomAdded) and returns it.
func meterRoom(s *Server, id uint64, title string) *room {
	r := &room{id: id, seq: id, commID: title}
	s.mu.Lock()
	s.roomAdded(r)
	s.mu.Unlock()
	return r
}

// inRooms is a client that is a member of rs.
func inRooms(rs ...*room) *client {
	c := &client{rooms: map[uint64]*room{}}
	for _, r := range rs {
		c.rooms[r.id] = r
	}
	return c
}

// roomBytes is what the relay has counted for the open room id.
func roomBytes(s *Server, id uint64) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.rooms[id]; r != nil {
		return r.meter.bytes.Load()
	}
	return 0
}

// splicedMeter starts a splice on s counted under m and returns the players' ends.
func splicedMeter(t *testing.T, s *Server, m *roomMeter) (net.Conn, net.Conn) {
	ca, sa := tcpPair(t)
	cb, sb := tcpPair(t)
	go s.splice(sa, sb, nil, m)
	return ca, cb
}

// A relayed packet is counted under the room both players are in (the oldest, if they share several), and under
// outside rooms when they share none.
func TestRelayRoomMeterAttribution(t *testing.T) {
	s := NewServer(10, false)
	r1, r2 := meterRoom(s, 1, "NPWR00001_00"), meterRoom(s, 2, "NPWR00001_00")
	a, b, c, loner := inRooms(r1, r2), inRooms(r1, r2), inRooms(r2), inRooms()
	s.mu.Lock()
	both, onlyR2, none := s.relayRoomMeter(a, b), s.relayRoomMeter(a, c), s.relayRoomMeter(a, loner)
	s.mu.Unlock()
	if both != r1.meter {
		t.Fatal("two players in two rooms together were not counted under the older room")
	}
	if onlyR2 != r2.meter {
		t.Fatal("two players sharing one room were not counted under it")
	}
	if none != &s.meters.outside {
		t.Fatal("two players sharing no room were not counted outside rooms")
	}
	s.countRelayed(both, 100)
	s.countRelayed(onlyR2, 20)
	s.countRelayed(none, 3)
	s.countRelayed(nil, 4) // no meter: outside rooms too
	s.countRelayed(both, 0)
	s.countRelayed(both, -5)
	if r1.meter.bytes.Load() != 100 || r2.meter.bytes.Load() != 20 || s.meters.outside.bytes.Load() != 7 {
		t.Fatalf("counted %d, %d and %d outside; want 100, 20 and 7", r1.meter.bytes.Load(), r2.meter.bytes.Load(), s.meters.outside.bytes.Load())
	}
	if got := s.relayed; got != 127 {
		t.Fatalf("relay total %d, want 127: every counted byte is in it once", got)
	}
}

// The counter goes with the room. Bytes of a stream that outlives its room count outside rooms, and a room that closed
// no longer shows in the rates.
func TestRelayRoomMeterEndsWithRoom(t *testing.T) {
	s := NewServer(10, false)
	r := meterRoom(s, 5, "NPWR00001_00")
	m := r.meter
	s.countRelayed(m, 50)
	s.meters.sample(50)
	if l := s.relayLoad(); len(l.TopRooms) != 1 || l.roomsActive != 1 {
		t.Fatalf("an open room with traffic: %+v", l)
	}
	s.mu.Lock()
	s.roomRemoved(r)
	s.mu.Unlock()
	s.meters.mu.Lock()
	open := len(s.meters.rooms)
	s.meters.mu.Unlock()
	if open != 0 {
		t.Fatalf("%d room meters kept after the room closed", open)
	}
	s.countRelayed(m, 10) // a stream still holding the room's meter
	if m.bytes.Load() != 50 || s.meters.outside.bytes.Load() != 10 || s.relayed != 60 {
		t.Fatalf("room %d, outside %d, total %d; want 50, 10, 60", m.bytes.Load(), s.meters.outside.bytes.Load(), s.relayed)
	}
	s.meters.sample(60)
	if l := s.relayLoad(); len(l.TopRooms) != 0 || l.roomsActive != 0 {
		t.Fatalf("a closed room still listed: %+v", l)
	}
}

// Through the server: a relayed datagram is counted under its room, and the counter is gone when the last player leaves.
func TestRelayCountsPerRoomAndEnds(t *testing.T) {
	s, addr := startRelay(t, true)
	srv, _ := net.ResolveUDPAddr("udp", addr)
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	room := meet(t, a, b)
	ua, ub := udpSock(t), udpSock(t)
	probeFrom(t, ub, addr, b)
	ua.WriteTo(relayPkt(a, a.token, b.id, strings.Repeat("p", 60)), srv)
	if recvWithin(ub, time.Second) == nil {
		t.Fatal("the datagram did not arrive")
	}
	waitFor(t, "the room's count to reach 60", func() bool { return roomBytes(s, room) == 60 })
	if n := s.meters.outside.bytes.Load(); n != 0 {
		t.Fatalf("%d bytes counted outside rooms for traffic inside one", n)
	}
	if _, code := setAccess(a.c, room, accessCode).access(t); code == "" {
		t.Fatal("no room code")
	}
	s.mu.Lock()
	private := s.rooms[room].meter.private.Load()
	s.mu.Unlock()
	if !private {
		t.Fatal("an invite-only room's meter is not marked private")
	}
	for _, p := range []player{a, b} {
		w := &writer{}
		w.u64(room)
		if rt, _ := p.c.call(msgLeaveRoom, w.b); rt != msgOK {
			t.Fatalf("leave: 0x%02X", rt)
		}
	}
	waitFor(t, "the room's meter to be dropped", func() bool {
		s.meters.mu.Lock()
		defer s.meters.mu.Unlock()
		return len(s.meters.rooms) == 0
	})
}

// Stream bytes are counted too: under the open room the stream was offered in, and outside rooms once that room has
// closed, or when there is none.
func TestSpliceCountsOutsideRooms(t *testing.T) {
	s := NewServer(10, false)
	s.setRelayRates(0, 0)
	ca, cb, _ := splicedOn(t, s, nil) // no meter
	sendThrough(t, ca, cb, 1000)
	waitFor(t, "outside rooms to reach 1000", func() bool { return s.meters.outside.bytes.Load() == 1000 })

	closed := meterRoom(s, 9, "NPWR00001_00")
	s.mu.Lock()
	s.roomRemoved(closed)
	s.mu.Unlock()
	ca, cb = splicedMeter(t, s, closed.meter)
	sendThrough(t, ca, cb, 500)
	waitFor(t, "outside rooms to reach 1500", func() bool { return s.meters.outside.bytes.Load() == 1500 })
	if n := closed.meter.bytes.Load(); n != 0 {
		t.Fatalf("a closed room counted %d bytes", n)
	}

	open := meterRoom(s, 10, "NPWR00001_00")
	ca, cb = splicedMeter(t, s, open.meter)
	sendThrough(t, ca, cb, 700)
	waitFor(t, "the open room to reach 700", func() bool { return open.meter.bytes.Load() == 700 })
	if n := s.meters.outside.bytes.Load(); n != 1500 {
		t.Fatalf("outside rooms %d after traffic in an open room, want 1500", n)
	}
	waitFor(t, "the relay total to reach 2200", func() bool { return atomic.LoadUint64(&s.relayed) == 2200 })
}

// The moving rates follow a fake clock: one direct sample call is one second. A rate is the bytes of the window over the
// window, so the start counts the seconds not yet lived as quiet.
func TestRelayMeterRates(t *testing.T) {
	s := NewServer(10, false)
	r := meterRoom(s, 1, "NPWR00001_00")
	var total uint64
	tick := func(n, perSecond int) {
		for i := 0; i < n; i++ {
			s.countRelayed(r.meter, perSecond)
			total += uint64(perSecond)
			s.meters.sample(total)
		}
	}
	check := func(what string, rate10, rate60 float64) {
		t.Helper()
		l := s.relayLoad()
		if l.Rate10s != rate10 || l.Rate60s != rate60 {
			t.Fatalf("%s: rates %v and %v, want %v and %v", what, l.Rate10s, l.Rate60s, rate10, rate60)
		}
		if len(l.TopRooms) == 1 && l.TopRooms[0].Rate60s != rate60 {
			t.Fatalf("%s: the room's rate %v, want the total's %v (it is the only room)", what, l.TopRooms[0].Rate60s, rate60)
		}
	}
	check("before any sample", 0, 0)
	tick(5, 1000)
	check("5 s of 1000 B/s", 500, 83.3)
	tick(55, 1000)
	check("a minute of 1000 B/s", 1000, 1000)
	tick(10, 3000)
	check("then 10 s of 3000 B/s", 3000, 1333.3)
	tick(10, 0)
	check("then 10 s quiet", 0, 1166.7)
	tick(100, 1000) // the ring goes round
	check("steady again", 1000, 1000)
	tick(60, 0)
	check("a quiet minute", 0, 0)
	if l := s.relayLoad(); l.roomsActive != 0 || len(l.TopRooms) != 0 {
		t.Fatalf("a quiet room is still active: %+v", l)
	}
}

// headroom_pct is 100 × (1 − rate_60s / cap), and null without a cap.
func TestRelayLoadHeadroom(t *testing.T) {
	s := NewServer(10, false)
	var total uint64
	for i := 0; i < 60; i++ {
		total += 250
		s.meters.sample(total)
	}
	if l := s.relayLoad(); l.Cap != 0 || l.HeadroomPct != nil {
		t.Fatalf("no cap: cap %d, headroom %v", l.Cap, l.HeadroomPct)
	}
	b, err := json.Marshal(s.snapshot())
	if err != nil || !strings.Contains(string(b), `"headroom_pct":null`) {
		t.Fatalf("no cap: headroom is not null in %s (%v)", b, err)
	}
	s.setRelayRates(0, 1000)
	l := s.relayLoad()
	if l.Cap != 1000 || l.HeadroomPct == nil || *l.HeadroomPct != 75 {
		t.Fatalf("250 B/s under a 1000 B/s cap: %+v, want cap 1000 and headroom 75", l)
	}
	s.setRelayRates(0, 250)
	if l := s.relayLoad(); l.HeadroomPct == nil || *l.HeadroomPct != 0 {
		t.Fatalf("at the cap: headroom %v, want 0", l.HeadroomPct)
	}
	var got struct {
		Load struct {
			Rate10s     float64  `json:"rate_10s"`
			Rate60s     float64  `json:"rate_60s"`
			Cap         int      `json:"cap"`
			HeadroomPct *float64 `json:"headroom_pct"`
			TopRooms    []any    `json:"top_rooms"`
		} `json:"relay_load"`
	}
	b, _ = json.Marshal(s.snapshot())
	if err := json.Unmarshal(b, &got); err != nil || got.Load.Rate60s != 250 || got.Load.Cap != 250 || got.Load.TopRooms == nil || len(got.Load.TopRooms) != 0 {
		t.Fatalf("relay_load in the stats: %s (%v)", b, err)
	}
}

// top_rooms lists at most 5 rooms, highest 60 s rate first, equal rates by room id; idle rooms are not listed or counted.
func TestRelayLoadTopRooms(t *testing.T) {
	s := NewServer(10, false)
	per := []int{600, 100, 300, 300, 0, 700, 200} // bytes per second of the rooms 10 to 16
	rooms := make([]*room, len(per))
	for i := range rooms {
		rooms[i] = meterRoom(s, uint64(10+i), fmt.Sprintf("NPWR0000%d_00", i))
	}
	var total uint64
	for tick := 0; tick < 60; tick++ {
		for i, r := range rooms {
			s.countRelayed(r.meter, per[i])
			total += uint64(per[i])
		}
		s.meters.sample(total)
	}
	l := s.relayLoad()
	var ids []uint64
	for _, r := range l.TopRooms {
		ids = append(ids, r.ID)
	}
	if fmt.Sprint(ids) != "[15 10 12 13 16]" {
		t.Fatalf("top rooms %v, want [15 10 12 13 16]", ids)
	}
	if top := l.TopRooms[0]; top.Rate60s != 700 || top.Title != "NPWR00005_00" {
		t.Fatalf("first room %+v, want rate 700 and its title", top)
	}
	if l.roomsActive != 6 {
		t.Fatalf("%d rooms active, want the 6 that carried bytes", l.roomsActive)
	}
	if l.Rate60s != 2200 {
		t.Fatalf("total rate %v, want 2200", l.Rate60s)
	}
	// an invite-only room is not listed (/api/stats does not list it either), but it still counts in the totals
	rooms[5].meter.private.Store(true)
	for tick := 0; tick < 60; tick++ {
		for i, r := range rooms {
			s.countRelayed(r.meter, per[i])
			total += uint64(per[i])
		}
		s.meters.sample(total)
	}
	l = s.relayLoad()
	ids = nil
	for _, r := range l.TopRooms {
		ids = append(ids, r.ID)
	}
	if fmt.Sprint(ids) != "[10 12 13 16 11]" || l.roomsActive != 6 || l.Rate60s != 2200 {
		t.Fatalf("with the busiest room invite-only: top rooms %v, %d active, rate %v; want [10 12 13 16 11], 6, 2200", ids, l.roomsActive, l.Rate60s)
	}
	// fewer than five: all of them, and an empty list is [], not null
	s2 := NewServer(10, false)
	if b, _ := json.Marshal(s2.relayLoad()); !strings.Contains(string(b), `"top_rooms":[]`) {
		t.Fatalf("no rooms: %s", b)
	}
}

// /metrics carries the rates, the cap and the number of active rooms, and no room: not its id, not its title, not as a label.
func TestMetricsRelayLoad(t *testing.T) {
	s := NewServer(10, false)
	s.setRelayRates(0, 5000)
	const id = 424242424242
	r := meterRoom(s, id, "NPWR12345_00")
	var total uint64
	for i := 0; i < 60; i++ {
		s.countRelayed(r.meter, 600)
		total += 600
		s.meters.sample(total)
	}
	got := metricValues(t, s)
	for k, v := range map[string]uint64{
		"open_net_relay_rate_bytes{window=10s}": 600, "open_net_relay_rate_bytes{window=60s}": 600,
		"open_net_relay_cap_bytes": 5000, "open_net_relay_rooms_active": 1,
	} {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %d (present %v), want %d", k, g, ok, v)
		}
	}
	body := string(metricsText(s.snapshot()))
	for _, bad := range []string{"424242424242", "NPWR12345", "room="} {
		if strings.Contains(body, bad) {
			t.Errorf("/metrics holds %q:\n%s", bad, body)
		}
	}
	samples, _ := parseMetrics(t, body)
	for _, sm := range samples {
		if sm.name == "open_net_relay_rate_bytes" && (len(sm.labels) != 1 || sm.labels["window"] == "") {
			t.Errorf("%s has labels %v, want only window", sm.name, sm.labels)
		}
		if sm.name == "open_net_relay_cap_bytes" || sm.name == "open_net_relay_rooms_active" {
			if len(sm.labels) != 0 {
				t.Errorf("%s has labels %v, want none", sm.name, sm.labels)
			}
		}
	}
}
