package main

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// connectLeg opens a connecting relay leg for a to b and sends its STREAM_CONNECT without waiting for any answer.
func connectLeg(t *testing.T, addr string, a, b player) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	w := &writer{}
	w.u32(1)
	w.u32(a.id)
	w.u32(a.token)
	w.u32(b.id)
	w.u16(3658)
	if err := writePacket(conn, msgStreamConnect, w.b); err != nil {
		t.Fatal(err)
	}
	return conn
}

func streamsHeld(s *Server) (waiting, live int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.streams), len(s.live)
}

// waitStreams polls until s holds no stream, for at most d.
func waitStreams(s *Server, d time.Duration) (waiting, live int) {
	deadline := time.Now().Add(d)
	for {
		waiting, live = streamsHeld(s)
		if (waiting == 0 && live == 0) || time.Now().After(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// offerID reads b's pushes until its STREAM_OFFER and returns the stream id.
func offerID(t *testing.T, b player) uint32 {
	t.Helper()
	for _, p := range b.c.pushes {
		if p.t == msgStreamOffer {
			return (&reader{b: p.p}).u32()
		}
	}
	for {
		pt, pp := b.c.read()
		if pt == msgStreamOffer {
			return (&reader{b: pp}).u32()
		}
	}
}

func acceptBody(b player, id uint32) []byte {
	w := &writer{}
	w.u32(b.id)
	w.u32(b.token)
	w.u32(id)
	return w.b
}

// A stream offered and not yet accepted is released as soon as the connecting side hangs up, not when the accept wait runs out
// (streamAcceptTimeout, 10 s): its table entry, its goroutine and its connection.
func TestAbandonedStreamIsReleasedAtOnce(t *testing.T) {
	s, addr := startRelay(t, true)
	s.relayForce = true
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	meet(t, a, b)
	leg := connectLeg(t, addr, a, b)
	id := offerID(t, b)
	if waiting, live := streamsHeld(s); waiting != 1 || live != 1 {
		t.Fatalf("before the hang-up: %d waiting and %d live streams, want 1 and 1", waiting, live)
	}
	leg.Close()
	if waiting, live := waitStreams(s, 2*time.Second); waiting != 0 || live != 0 {
		t.Fatalf("2 s after the connecting side hung up: %d waiting and %d live streams remain (the accept wait is %v)", waiting, live, streamAcceptTimeout)
	}
	// the target that accepts later is told the stream is gone
	conn, rt := streamLeg(t, addr, msgStreamAccept, acceptBody(b, id))
	conn.Close()
	if rt != msgError {
		t.Fatalf("accepting a released stream: type 0x%02X, want ERROR", rt)
	}
}

// The same when the legs were reset instead of closed, and with many at once: nothing is left behind.
func TestAbandonedStreamsAreAllReleased(t *testing.T) {
	s, addr := startRelay(t, true)
	s.relayForce = true
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	meet(t, a, b)
	const n = 20
	legs := make([]net.Conn, n)
	for i := range legs {
		legs[i] = connectLeg(t, addr, a, b)
	}
	for deadline := time.Now().Add(2 * time.Second); ; {
		if _, live := streamsHeld(s); live == n {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the streams were not all offered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for i, leg := range legs {
		if i%2 == 0 {
			leg.(*net.TCPConn).SetLinger(0)
		}
		leg.Close()
	}
	if waiting, live := waitStreams(s, 2*time.Second); waiting != 0 || live != 0 {
		t.Fatalf("2 s after %d legs hung up: %d waiting and %d live streams remain", n, waiting, live)
	}
}

// Bytes the connecting side sends before READY are not lost: they reach the accepting side first, in order.
func TestBytesSentBeforeReadyAreCarried(t *testing.T) {
	s, addr := startRelay(t, true)
	s.relayForce = true
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	meet(t, a, b)
	leg := connectLeg(t, addr, a, b)
	if _, err := leg.Write([]byte("early-bytes")); err != nil {
		t.Fatal(err)
	}
	id := offerID(t, b)
	time.Sleep(100 * time.Millisecond) // the server has read them by now
	bc, rt := streamLeg(t, addr, msgStreamAccept, acceptBody(b, id))
	if rt != msgStreamReady {
		t.Fatalf("accept: type 0x%02X", rt)
	}
	leg.SetReadDeadline(time.Now().Add(3 * time.Second))
	if rt, _, err := readPacket(leg); err != nil || rt != msgStreamReady {
		t.Fatalf("connect leg: type 0x%02X, %v", rt, err)
	}
	leg.Write([]byte("-and-later"))
	got := make([]byte, len("early-bytes-and-later"))
	bc.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(bc, got); err != nil || string(got) != "early-bytes-and-later" {
		t.Fatalf("accepting side read %q, %v", got, err)
	}
}

// A hang-up racing the accept, in both orders, never leaves a stream, a goroutine or a connection behind.
func TestHangUpRacingAcceptLeavesNothing(t *testing.T) {
	s, addr := startRelay(t, true)
	s.relayForce = true
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	meet(t, a, b)
	for i := 0; i < 60; i++ {
		leg := connectLeg(t, addr, a, b)
		id := offerID(t, b)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i%4) * time.Millisecond)
			leg.Close()
		}()
		go func() {
			defer wg.Done()
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				return
			}
			defer conn.Close()
			w := &writer{}
			w.u32(1)
			w.bytes(acceptBody(b, id))
			writePacket(conn, msgStreamAccept, w.b)
			conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			readPacket(conn)
		}()
		wg.Wait()
	}
	if waiting, live := waitStreams(s, 3*time.Second); waiting != 0 || live != 0 {
		t.Fatalf("%d waiting and %d live streams remain", waiting, live)
	}
}
