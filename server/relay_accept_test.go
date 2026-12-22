package main

import (
	"net"
	"testing"
	"time"
)

// A stream's accepting side takes the stream out of s.streams, answers its player and then hands over the connection. If the
// connecting side's wait ran out in between, that connection must still be used, not left in the channel with nobody to close it.

func TestAwaitAcceptUsesLegClaimedAtTimeout(t *testing.T) {
	s := NewServer(10, false)
	st := &stream{id: 7, accept: make(chan net.Conn, 1)}
	// The stream is no longer in s.streams: the accepting side has claimed it.
	ca, sa := tcpPair(t)
	_ = ca
	go func() {
		time.Sleep(50 * time.Millisecond)
		st.accept <- sa
	}()
	if got := s.awaitAccept(st, time.Millisecond); got != sa {
		t.Fatalf("awaitAccept returned %v after the wait ran out, want the claimed leg", got)
	}
}

func TestAwaitAcceptClaimedThenFailed(t *testing.T) {
	s := NewServer(10, false)
	st := &stream{id: 8, accept: make(chan net.Conn, 1)}
	go func() {
		time.Sleep(20 * time.Millisecond)
		st.accept <- nil
	}()
	if got := s.awaitAccept(st, time.Millisecond); got != nil {
		t.Fatalf("awaitAccept returned %v, want nil when the accepting side failed", got)
	}
}

func TestAwaitAcceptTimesOutWhenUnclaimed(t *testing.T) {
	s := NewServer(10, false)
	st := &stream{id: 9, accept: make(chan net.Conn, 1)}
	s.streams[st.id] = st
	start := time.Now()
	if got := s.awaitAccept(st, 20*time.Millisecond); got != nil {
		t.Fatalf("awaitAccept returned %v with no accepting side", got)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("awaitAccept did not return after its wait")
	}
	if s.streams[st.id] != nil {
		t.Fatal("the unclaimed stream was left in s.streams")
	}
}

// wantNotFound reads the connecting leg's answer to request 1: ERROR 2, and then the server closes the connection.
func wantNotFound(t *testing.T, leg net.Conn) {
	t.Helper()
	leg.SetReadDeadline(time.Now().Add(3 * time.Second))
	rt, p, err := readPacket(leg)
	if err != nil || rt != msgError {
		t.Fatalf("the connecting side read type 0x%02X, %v, want ERROR %d", rt, err, errNotFound)
	}
	r := &reader{b: p}
	if req, code := r.u32(), r.u32(); r.err != nil || req != 1 || code != errNotFound {
		t.Fatalf("the connecting side was answered ERROR %d for request %d (%v), want ERROR %d for request 1", code, req, r.err, errNotFound)
	}
	if !closedByServer(t, leg) {
		t.Fatalf("the connecting leg was not closed after ERROR %d", errNotFound)
	}
}

// A STREAM_CONNECT whose target is not there, or whose target never gets a leg up, is answered ERROR 2 (not found).
func TestStreamConnectWithoutTargetIsNotFound(t *testing.T) {
	t.Run("no such player", func(t *testing.T) {
		_, addr := startRelay(t, true)
		a, b := join(t, addr, "alice"), join(t, addr, "bob")
		meet(t, a, b)
		b.id += 1000
		wantNotFound(t, connectLeg(t, addr, a, b))
	})
	t.Run("target left", func(t *testing.T) {
		s, addr := startRelay(t, true)
		a, b := join(t, addr, "alice"), join(t, addr, "bob")
		meet(t, a, b)
		b.c.conn.Close()
		waitFor(t, "the target to be gone", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.clients[b.id] == nil
		})
		wantNotFound(t, connectLeg(t, addr, a, b))
	})
	// The stream was offered and the wait ends with no leg. The wait running out does the same after streamAcceptTimeout
	// (TestAwaitAcceptTimesOutWhenUnclaimed has that part with a short wait); here the accepting connection is dead before
	// its READY, which ends the wait at once.
	t.Run("offered, no leg comes", func(t *testing.T) {
		s, addr := startRelay(t, true)
		a, b := join(t, addr, "alice"), join(t, addr, "bob")
		meet(t, a, b)
		leg := connectLeg(t, addr, a, b)
		w := &writer{}
		w.u32(1)
		w.bytes(acceptBody(b, offerID(t, b)))
		dead, peer := net.Pipe()
		dead.Close()
		peer.Close()
		if s.streamLeg(dead, msgStreamAccept, w.b) {
			t.Fatal("an accepting leg that could not be answered was used")
		}
		wantNotFound(t, leg)
		if waiting, live := waitStreams(s, 2*time.Second); waiting != 0 || live != 0 {
			t.Fatalf("%d waiting and %d live streams remain", waiting, live)
		}
	})
}

// When the wait ends because the server is stopping, the target is not reported as gone: the connecting leg is closed with
// no ERROR. Only the stop signal is given here; Shutdown also closes every connection itself, which would hide an answer.
func TestStreamConnectWaitingAtStopIsNotAnswered(t *testing.T) {
	s, addr := startRelay(t, true)
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	meet(t, a, b)
	leg := connectLeg(t, addr, a, b)
	offerID(t, b)
	close(s.stopped)
	if !closedByServer(t, leg) {
		t.Fatal("the connecting leg was answered or left open when the server stopped, want it closed with no ERROR")
	}
}
