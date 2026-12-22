package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"sync/atomic"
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

// readCounter is a listener whose connections count the bytes the server has read from them, by the client's address.
type readCounter struct {
	net.Listener
	mu   sync.Mutex
	read map[string]int
}

type countedConn struct {
	net.Conn
	rc *readCounter
}

func (l *readCounter) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &countedConn{conn, l}, nil
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.rc.mu.Lock()
	c.rc.read[c.RemoteAddr().String()] += n
	c.rc.mu.Unlock()
	return n, err
}

// from is how many bytes the server has read from the client end conn.
func (l *readCounter) from(conn net.Conn) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.read[conn.LocalAddr().String()]
}

// Bytes the connecting side sends before READY are not lost: they reach the accepting side first, in order and once, ahead
// of what is sent after READY, and the relay counts them like the rest. The accept is sent only after the server has read
// every early byte from the leg, so none of them can have been left for the splice to read.
func TestBytesSentBeforeReadyAreCarried(t *testing.T) {
	s := NewServer(10, false)
	s.relay = true
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { inner.Close() })
	ln := &readCounter{Listener: inner, read: map[string]int{}}
	go s.Serve(ln)
	addr := ln.Addr().String()
	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	room := meet(t, a, b)

	// Every four bytes are their own position, so a missing, repeated or moved piece shows. The early part takes the
	// server several reads.
	const nEarly, nLater = 12000, 4000
	var sent []byte
	for len(sent) < nEarly+nLater {
		sent = binary.BigEndian.AppendUint32(sent, uint32(len(sent)))
	}
	leg := connectLeg(t, addr, a, b)
	if _, err := leg.Write(sent[:nEarly]); err != nil {
		t.Fatal(err)
	}
	id := offerID(t, b)
	const connectFrame = 3 + 18 // STREAM_CONNECT with its header
	waitFor(t, "the server to read the early bytes", func() bool { return ln.from(leg) == connectFrame+nEarly })
	if waiting, _ := streamsHeld(s); waiting != 1 {
		t.Fatalf("%d streams wait for an accept once the early bytes were read, want 1", waiting)
	}

	bc, rt := streamLeg(t, addr, msgStreamAccept, acceptBody(b, id))
	if rt != msgStreamReady {
		t.Fatalf("accept: type 0x%02X, want READY", rt)
	}
	leg.SetReadDeadline(time.Now().Add(3 * time.Second))
	if rt, _, err := readPacket(leg); err != nil || rt != msgStreamReady {
		t.Fatalf("connect leg: type 0x%02X, %v, want READY", rt, err)
	}
	if _, err := leg.Write(sent[nEarly:]); err != nil {
		t.Fatal(err)
	}
	leg.Close() // ends the stream, so the accepting side reads all there is
	bc.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, err := io.ReadAll(bc)
	if err != nil {
		t.Fatalf("the accepting side read %d bytes and then %v, want %d and the end of the stream", len(got), err, len(sent))
	}
	if !bytes.Equal(got, sent) {
		same := 0
		for same < len(got) && same < len(sent) && got[same] == sent[same] {
			same++
		}
		t.Fatalf("the accepting side read %d bytes, want the %d early and then the %d later ones; the first difference is at byte %d", len(got), nEarly, nLater, same)
	}
	if waiting, live := waitStreams(s, 3*time.Second); waiting != 0 || live != 0 { // over: nothing more is counted
		t.Fatalf("%d waiting and %d live streams remain after the stream ended", waiting, live)
	}
	if n := roomBytes(s, room); n != uint64(len(sent)) {
		t.Fatalf("the room's meter counted %d bytes, want %d early and %d later", n, nEarly, nLater)
	}
	if n := atomic.LoadUint64(&s.relayed); n != uint64(len(sent)) {
		t.Fatalf("the server's relayed total is %d bytes, want %d early and %d later", n, nEarly, nLater)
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
