package main

// Helpers shared by the tests of this package, kept in one place so each test file does not grow its own copy. The test
// client tc and the in-process server (start, startServer, dial) are in server_test.go.

import (
	"bytes"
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
