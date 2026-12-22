package main

// Helpers shared by the tests of this package, kept in one place so each test file does not grow its own copy. The test
// client tc and the in-process server (start, startServer, dial) are in server_test.go.

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"sync"
	"testing"
	"time"
)

// syncBuf is a bytes.Buffer safe for the server goroutines and the test.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// cCompiler returns the first C compiler on PATH (cc, gcc, clang). When there is none it skips the test, saying that what
// (such as "client/test_call.c") was not run.
func cCompiler(t testing.TB, what string) string {
	t.Helper()
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	t.Skipf("no C compiler on PATH; %s not run", what)
	return ""
}

// isPushType reports whether a frame of type t is a push (0xA0-0xAF), which carries no request id.
func isPushType(t byte) bool { return t >= 0xA0 && t < 0xB0 }

// pushesUntilReply makes a round trip on c with SEARCH_ROOMS, a request that brings no push of its own, and returns the
// pushes c got before its reply: those already stashed in c.pushes and those read now. The stash is cleared. Each
// connection's frames go out in order, so anything the server sent c before the round trip has arrived by the time the
// reply has: an empty result means nothing was sent, not that nothing came within a wait. It fails, by name, if the
// connection ends or a read fails, if no reply comes within 2 seconds, or if the first frame that is not a push is not
// this request's ROOM_LIST (a reply to an earlier frame, which should have had none, included).
func pushesUntilReply(t *testing.T, c *tc) []pkt {
	t.Helper()
	c.req++
	id := c.req
	w := &writer{}
	w.u32(id)
	w.u16(0) // start
	w.u16(1) // count
	if err := writePacket(c.conn, msgSearchRooms, w.b); err != nil {
		t.Fatalf("round trip: SEARCH_ROOMS could not be sent: %v", err)
	}
	out := c.pushes
	c.pushes = nil
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		rt, p, err := readPacket(c.conn)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				t.Fatalf("round trip: no reply to SEARCH_ROOMS within 2 s (%d pushes before it)", len(out))
			}
			t.Fatalf("round trip: the connection ended or failed before the reply to SEARCH_ROOMS: %v", err)
		}
		if isPushType(rt) {
			out = append(out, pkt{rt, p})
			continue
		}
		r := &reader{b: p}
		if got := r.u32(); rt != msgRoomList || r.err != nil || got != id {
			t.Fatalf("round trip: the first reply was 0x%02X for request %d, want ROOM_LIST (0x%02X) for request %d", rt, got, msgRoomList, id)
		}
		return out
	}
}

// noPush checks, with a round trip (pushesUntilReply), that nothing was pushed to c and that no reply came to a frame
// sent before it.
func noPush(t *testing.T, c *tc) {
	t.Helper()
	if ps := pushesUntilReply(t, c); len(ps) != 0 {
		t.Fatalf("unexpected pushes: %+v", ps)
	}
}

// roomBody is CREATE_ROOM's request for a public room of max seats, with short external, internal and member data.
func roomBody(max uint8) []byte {
	w := &writer{}
	w.u8(max)
	w.u32(0)
	w.blob([]byte("ext"))
	w.blob([]byte("int"))
	w.blob([]byte("mine"))
	return w.b
}

// joinBody is JOIN_ROOM's request: room u64 | member data blob.
func joinBody(room uint64, member []byte) []byte {
	w := &writer{}
	w.u64(room)
	w.blob(member)
	return w.b
}

// leaveBody is LEAVE_ROOM's request: room u64.
func leaveBody(room uint64) []byte {
	w := &writer{}
	w.u64(room)
	return w.b
}

// sk is a minimal client for the soak test and the benchmark: unlike tc it never calls t.Fatal, so it can run on any
// goroutine. Pushes are read and dropped.
type sk struct {
	conn net.Conn
	req  uint32
}

func (c *sk) call(typ byte, body []byte) (byte, *reader, error) {
	c.req++
	w := &writer{}
	w.u32(c.req)
	w.bytes(body)
	c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := writePacket(c.conn, typ, w.b); err != nil {
		return 0, nil, err
	}
	for {
		rt, p, err := readPacket(c.conn)
		if err != nil {
			return 0, nil, err
		}
		if isPushType(rt) { // nothing to remember
			continue
		}
		r := &reader{b: p}
		if id := r.u32(); id != c.req {
			return 0, nil, fmt.Errorf("reply for request %d, want %d", id, c.req)
		}
		return rt, r, nil
	}
}
