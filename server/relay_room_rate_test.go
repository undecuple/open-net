package main

import (
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A datagram over -relay-rate-room is dropped and counted as relay_rate, while another room, with a bucket of its own,
// still passes.
func TestUDPRelayRateRoom(t *testing.T) {
	s, addr := startRelay(t, true)
	s.setRelayRateRoom(100)
	srv, _ := net.ResolveUDPAddr("udp", addr)
	a, b, c, d := join(t, addr, "alice"), join(t, addr, "bob"), join(t, addr, "carol"), join(t, addr, "dave")
	room1, room2 := meet(t, a, b), meet(t, c, d)
	ua, ub, uc, ud := udpSock(t), udpSock(t), udpSock(t), udpSock(t)
	probeFrom(t, ub, addr, b)
	probeFrom(t, ud, addr, d)
	payload := strings.Repeat("p", 60)

	ua.WriteTo(relayPkt(a, a.token, b.id, payload), srv)
	if recvWithin(ub, time.Second) == nil {
		t.Fatal("the first datagram, under the room's cap, did not arrive")
	}
	ua.WriteTo(relayPkt(a, a.token, b.id, payload), srv) // 40 bytes left of the room's 100: over
	if got := recvWithin(ub, 300*time.Millisecond); got != nil {
		t.Fatalf("a datagram over the room's cap was relayed: %q", got)
	}
	uc.WriteTo(relayPkt(c, c.token, d.id, payload), srv) // the other room has its own bucket
	if recvWithin(ud, time.Second) == nil {
		t.Fatal("a datagram in another room was dropped by the first room's cap")
	}
	waitFor(t, "both rooms to count their datagram", func() bool { return roomBytes(s, room1) == 60 && roomBytes(s, room2) == 60 })
	st := s.snapshot()
	if st.UDPDrops.RelayRate != 1 || st.RelayDroppedBytes != 60 || st.RelayBytes != 120 {
		t.Fatalf("relay_rate drops %d, dropped bytes %d, relay bytes %d; want 1, 60, 120", st.UDPDrops.RelayRate, st.RelayDroppedBytes, st.RelayBytes)
	}
	if st.Limits.RelayRateRoom != 100 {
		t.Fatalf("limits show a room rate of %d, want 100", st.Limits.RelayRateRoom)
	}
}

// The room's bucket is charged before the total: a room over its cap takes nothing from the total, and bytes the total
// refuses are given back to the room.
func TestRelayAllowDatagramRoom(t *testing.T) {
	s := NewServer(10, false)
	s.setRelayRates(0, 1000)
	room := newByteBucket(100)
	if !s.relayAllowDatagram(nil, room, 60) {
		t.Fatal("a datagram under the room's cap was refused")
	}
	total := func() float64 {
		s.relayTotal.mu.Lock()
		defer s.relayTotal.mu.Unlock()
		return s.relayTotal.tokens
	}
	before := total()
	if s.relayAllowDatagram(nil, room, 60) {
		t.Fatal("a datagram over the room's cap passed")
	}
	if after := total(); after < before { // a refill can only add
		t.Fatalf("the total went from %.0f to %.0f for a datagram the room refused", before, after)
	}
	if !s.relayAllowDatagram(nil, nil, 60) {
		t.Fatal("a datagram in no room was refused by a room's cap")
	}

	s = NewServer(10, false)
	s.setRelayRates(0, 100) // the datagram share is 50, the total 100
	room = newByteBucket(1000)
	if !s.relayAllowDatagram(nil, room, 80) { // over the share, passes on the free bytes of the total
		t.Fatal("the first datagram was refused")
	}
	if s.relayAllowDatagram(nil, room, 80) { // 20 left in the total
		t.Fatal("a datagram over what the total had left passed")
	}
	room.mu.Lock()
	tokens := room.tokens
	room.mu.Unlock()
	if tokens < 919 { // 1000 less the one datagram that passed; without the refund 840
		t.Fatalf("room bucket at %.0f: the datagram the total refused was not given back", tokens)
	}
}

// A room's streams share its bucket: they are slowed together, while a stream of another room (its own bucket) is not.
func TestSpliceRelayRateRoom(t *testing.T) {
	s := NewServer(10, false)
	s.setRelayRates(0, 0)
	s.setRelayRateRoom(40000)
	capped, other := meterRoom(s, 1, "NPWR00001_00"), meterRoom(s, 2, "NPWR00001_00")
	ca1, cb1 := splicedMeter(t, s, capped.meter)
	ca2, cb2 := splicedMeter(t, s, capped.meter)
	ca3, cb3 := splicedMeter(t, s, other.meter)
	start := time.Now()
	var wg sync.WaitGroup
	for _, p := range [][2]net.Conn{{ca1, cb1}, {ca2, cb2}} {
		wg.Add(1)
		go func(from, to net.Conn) {
			defer wg.Done()
			sendThrough(t, from, to, 30000) // alone, under the 40000 burst
		}(p[0], p[1])
	}
	if d := sendThrough(t, ca3, cb3, 30000); d > 300*time.Millisecond {
		t.Fatalf("a stream in a room under its cap took %v while another room was held back", d)
	}
	wg.Wait()
	if d := time.Since(start); d < 350*time.Millisecond { // 60000 against 40000 at once and 40000 B/s: 0.5 s
		t.Fatalf("two 30000-byte streams in one room under a 40000 B/s room cap took %v, want about 500ms", d)
	}
	if atomic.LoadUint64(&s.relayThrottled) == 0 {
		t.Fatal("nothing counted as throttled")
	}
	waitFor(t, "each room to count its bytes", func() bool { return capped.meter.bytes.Load() == 60000 && other.meter.bytes.Load() == 30000 })
}

// -relay-rate-room is off by default, and a room made without it has no bucket.
func TestRelayRateRoomDefaultOff(t *testing.T) {
	s := NewServer(10, false)
	if s.relayRateRoom != 0 {
		t.Fatalf("default room rate %d", s.relayRateRoom)
	}
	if r := meterRoom(s, 1, "NPWR00001_00"); r.meter.bucket != nil {
		t.Fatal("a room has a bucket with no -relay-rate-room")
	}
	s.setRelayRateRoom(5000)
	if r := meterRoom(s, 2, "NPWR00001_00"); r.meter.bucket == nil {
		t.Fatal("a room has no bucket with -relay-rate-room set")
	}
	if n := s.relayChunk(32 * 1024); n != 5000 {
		t.Fatalf("chunk %d under a 5000 B/s room cap, want 5000", n)
	}
}

// A negative value is refused, as for the other relay rates.
func TestCheckRelayRates(t *testing.T) {
	for _, c := range []struct {
		perStream, total, room int
		want                   string
	}{
		{0, 0, 0, ""},
		{1 << 20, 5000, 700, ""},
		{-1, 0, 0, "-relay-rate must not be negative"},
		{0, -1, 0, "-relay-rate-total must not be negative"},
		{0, 0, -1, "-relay-rate-room must not be negative"},
	} {
		err := checkRelayRates(c.perStream, c.total, c.room)
		if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want) {
			t.Errorf("checkRelayRates(%d, %d, %d) = %v, want %q", c.perStream, c.total, c.room, err, c.want)
		}
	}
}
