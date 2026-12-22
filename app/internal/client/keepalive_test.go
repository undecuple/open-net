package client

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// KeepAlive's contract (requests.go): a HEARTBEAT every interval (HeartbeatEvery when the interval is 0) until ctx
// ends or the connection does, returning why it stopped. These tests run in a synctest bubble, so the intervals are
// exact and no test waits in real time.

// heartbeatPeer reads frames from the server side of a pipe and records each one with the bubble's time since start.
type heartbeatPeer struct {
	mu     sync.Mutex
	frames []seenFrame
	start  time.Time
}

type seenFrame struct {
	typ byte
	p   []byte
	at  time.Duration
}

func newHeartbeatPeer(peer net.Conn) *heartbeatPeer {
	h := &heartbeatPeer{start: time.Now()}
	go func() {
		for {
			typ, p, err := readFrame(peer)
			if err != nil {
				return
			}
			h.mu.Lock()
			h.frames = append(h.frames, seenFrame{typ, p, time.Since(h.start)})
			h.mu.Unlock()
		}
	}()
	return h
}

func (h *heartbeatPeer) seen() []seenFrame {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]seenFrame(nil), h.frames...)
}

// checkHeartbeats checks that the peer saw exactly n frames, each a well-formed HEARTBEAT (request id only: RTT
// reporting is off) with a fresh request id, the k-th arriving exactly k intervals after the start.
func checkHeartbeats(t *testing.T, h *heartbeatPeer, n int, every time.Duration) {
	t.Helper()
	got := h.seen()
	if len(got) != n {
		at := make([]time.Duration, len(got))
		for i, f := range got {
			at[i] = f.at
		}
		t.Fatalf("heartbeat count: %d frames at %v, want %d (one per %v)", len(got), at, n, every)
	}
	var last uint32
	for i, f := range got {
		if f.typ != typeHeartbeat {
			t.Errorf("frame %d: type 0x%02X, want HEARTBEAT 0x%02X", i, f.typ, typeHeartbeat)
		}
		if len(f.p) != 4 {
			t.Errorf("frame %d: payload %x, want a 4-byte request id only", i, f.p)
			continue
		}
		req := binary.BigEndian.Uint32(f.p)
		if i > 0 && req <= last {
			t.Errorf("frame %d: request id %d after %d, want a fresh, larger id", i, req, last)
		}
		last = req
		if want := time.Duration(i+1) * every; f.at != want {
			t.Errorf("heartbeat timing: frame %d at %v, want %v", i, f.at, want)
		}
	}
}

// awaitKeepAlive waits for KeepAlive's result, at most within, in bubble time. It reports what it waited for by name,
// so a KeepAlive that never returns fails here rather than by the test's timeout.
func awaitKeepAlive(t *testing.T, result <-chan error, within time.Duration, after string) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(within):
		t.Fatalf("KeepAlive did not return after %s (waited %v)", after, within)
		return nil
	}
}

func TestKeepAliveSendsOneHeartbeatPerInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nc, peer := net.Pipe()
		c := newConn(nc)
		defer peer.Close()
		defer c.Close()
		h := newHeartbeatPeer(peer)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const every = 5 * time.Second
		result := make(chan error, 1)
		go func() { result <- c.KeepAlive(ctx, every) }()

		time.Sleep(every - time.Millisecond)
		synctest.Wait()
		checkHeartbeats(t, h, 0, every) // nothing before the first interval
		time.Sleep(3*every + 2*time.Millisecond)
		synctest.Wait()
		checkHeartbeats(t, h, 4, every)
		select {
		case err := <-result:
			t.Fatalf("KeepAlive returned early: %v", err)
		default:
		}

		cancel()
		if err := awaitKeepAlive(t, result, every/2, "cancel"); !errors.Is(err, context.Canceled) {
			t.Fatalf("KeepAlive after cancel: %v, want context.Canceled", err)
		}
	})
}

func TestKeepAliveZeroIntervalUsesHeartbeatEvery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nc, peer := net.Pipe()
		c := newConn(nc)
		defer peer.Close()
		defer c.Close()
		h := newHeartbeatPeer(peer)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() { result <- c.KeepAlive(ctx, 0) }()

		time.Sleep(2*HeartbeatEvery + time.Millisecond)
		synctest.Wait()
		checkHeartbeats(t, h, 2, HeartbeatEvery)
		cancel()
		if err := awaitKeepAlive(t, result, HeartbeatEvery/2, "cancel"); !errors.Is(err, context.Canceled) {
			t.Fatalf("KeepAlive after cancel: %v, want context.Canceled", err)
		}
	})
}

// A cancel between ticks ends KeepAlive at once, with ctx's error, and nothing more is sent.
func TestKeepAliveStopsAtCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nc, peer := net.Pipe()
		c := newConn(nc)
		defer peer.Close()
		defer c.Close()
		h := newHeartbeatPeer(peer)
		ctx, cancel := context.WithCancel(t.Context())
		const every = 10 * time.Second
		result := make(chan error, 1)
		go func() { result <- c.KeepAlive(ctx, every) }()

		time.Sleep(every + every/2)
		synctest.Wait()
		checkHeartbeats(t, h, 1, every)
		cancel()
		err := awaitKeepAlive(t, result, every/4, "cancel")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("KeepAlive after cancel: %v, want context.Canceled", err)
		}
		time.Sleep(3 * every)
		synctest.Wait()
		checkHeartbeats(t, h, 1, every) // no heartbeat after the cancel
	})
}

// When the connection ends, KeepAlive returns why, before its next tick. What it returns is the connection's end
// error (endErr): ErrClosed after a local Close, but "connection ended: <cause>" wrapping the read error when the server
// hangs up. Whether that second error should also match ErrClosed (client.go's ErrClosed doc says requests on an ended
// connection return it) is left open: the test checks only the cause, which holds either way.
func TestKeepAliveStopsWhenTheConnectionEnds(t *testing.T) {
	const every = 10 * time.Second
	t.Run("local close", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			nc, peer := net.Pipe()
			c := newConn(nc)
			defer peer.Close()
			h := newHeartbeatPeer(peer)
			result := make(chan error, 1)
			go func() { result <- c.KeepAlive(t.Context(), every) }()

			time.Sleep(every + every/2)
			synctest.Wait()
			checkHeartbeats(t, h, 1, every)
			c.Close()
			err := awaitKeepAlive(t, result, every/4, "the connection closed")
			if !errors.Is(err, ErrClosed) {
				t.Fatalf("KeepAlive after Close: %v, want ErrClosed", err)
			}
		})
	})
	t.Run("server hangs up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			nc, peer := net.Pipe()
			c := newConn(nc)
			defer c.Close()
			h := newHeartbeatPeer(peer)
			result := make(chan error, 1)
			go func() { result <- c.KeepAlive(t.Context(), every) }()

			time.Sleep(every + every/2)
			synctest.Wait()
			checkHeartbeats(t, h, 1, every)
			peer.Close()
			err := awaitKeepAlive(t, result, every/4, "the server hung up")
			if !errors.Is(err, io.EOF) || !strings.HasPrefix(err.Error(), "connection ended: ") {
				t.Fatalf("KeepAlive after the server hung up: %v, want \"connection ended: \" wrapping io.EOF", err)
			}
		})
	})
}

var errHeartbeatWrite = errors.New("planted heartbeat write failure")

// failingWriteConn fails every Write after the first ok ones, without ending the read side by itself.
type failingWriteConn struct {
	net.Conn
	mu sync.Mutex
	ok int
}

func (c *failingWriteConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok == 0 {
		return 0, errHeartbeatWrite
	}
	c.ok--
	return c.Conn.Write(p)
}

// A HEARTBEAT that cannot be written ends KeepAlive with that write's error.
func TestKeepAliveReturnsTheWriteError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nc, peer := net.Pipe()
		c := newConn(&failingWriteConn{Conn: nc, ok: 2})
		defer peer.Close()
		defer c.Close()
		h := newHeartbeatPeer(peer)
		const every = 10 * time.Second
		result := make(chan error, 1)
		go func() { result <- c.KeepAlive(t.Context(), every) }()

		err := awaitKeepAlive(t, result, 3*every+every/2, "a failed heartbeat write")
		if !errors.Is(err, errHeartbeatWrite) {
			t.Fatalf("KeepAlive after a failed heartbeat write: %v, want the write error", err)
		}
		if !strings.HasPrefix(err.Error(), "heartbeat: ") {
			t.Errorf("KeepAlive after a failed heartbeat write: %q, want Heartbeat's \"heartbeat: \" prefix", err)
		}
		synctest.Wait()
		checkHeartbeats(t, h, 2, every)
	})
}
