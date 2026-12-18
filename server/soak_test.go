package main

// A soak test: many players connect, play and leave for a long time, and the server's goroutines, file descriptors and heap
// must stay bounded while it runs and return to where they started when everyone has gone. It is skipped unless
// OPEN_NET_SOAK is set to a duration ("10m"; a Go duration), so it never slows the normal test run:
//
//	OPEN_NET_SOAK=10m OPEN_NET_SOAK_LOG=/some/file.csv go test -count=1 -timeout 30m -run '^TestSoak$' ./server
//
// OPEN_NET_SOAK_WORKERS sets the number of players at a time (default 40). OPEN_NET_SOAK_RELAY sets the number of pairs
// that run relay streams (default 4; the server runs with -relay-force). OPEN_NET_SOAK_STORE=file keeps the scores in a file
// backend in a temporary folder and, at the end, closes it, opens the file again and compares the boards. Run it under a
// memory cap, for example systemd-run --user --scope -p MemoryMax=8G.

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sp00nznet/psnr/server/store"
)

// sk is a minimal client for the soak: unlike tc it never calls t.Fatal, so it can run on any goroutine.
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
		if rt >= 0xA0 && rt < 0xB0 { // a push: nothing to remember
			continue
		}
		r := &reader{b: p}
		if id := r.u32(); id != c.req {
			return 0, nil, fmt.Errorf("reply for request %d, want %d", id, c.req)
		}
		return rt, r, nil
	}
}

func skRoomBody(max uint8) []byte {
	w := &writer{}
	w.u8(max)
	w.u32(0)
	w.blob([]byte("ext"))
	w.blob([]byte("int"))
	w.blob([]byte("mine"))
	return w.b
}

func skLeaveBody(room uint64) []byte {
	w := &writer{}
	w.u64(room)
	return w.b
}

func openFDs() int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1 // not Linux: the fd checks are skipped
	}
	return len(ents)
}

type soakSample struct {
	at                    time.Duration
	goroutines, fds       int
	heapKB                uint64
	clients, rooms        int
	streams               int
	ops, errs, reconnects int64
}

func TestSoak(t *testing.T) {
	spec := os.Getenv("OPEN_NET_SOAK")
	if spec == "" {
		t.Skip("set OPEN_NET_SOAK to a duration (for example 10m) to run the soak")
	}
	dur, err := time.ParseDuration(spec)
	if err != nil || dur < 10*time.Second {
		t.Fatalf("OPEN_NET_SOAK %q: want a Go duration of at least 10s", spec)
	}
	workers := 40
	if v := os.Getenv("OPEN_NET_SOAK_WORKERS"); v != "" {
		fmt.Sscan(v, &workers)
	}

	s := NewServer(5000, false)
	s.log = newLogger(io.Discard, levelFor(false), "text")
	s.maxPerAddr, s.maxConns = 5000, 5000
	s.relay, s.relayForce = true, true
	relayPairs := 4
	if v := os.Getenv("OPEN_NET_SOAK_RELAY"); v != "" {
		fmt.Sscan(v, &relayPairs)
	}
	var fileStore store.Persistent
	scorePath := filepath.Join(t.TempDir(), "scores.json")
	if os.Getenv("OPEN_NET_SOAK_STORE") == "file" {
		if fileStore, err = store.OpenFile(scorePath); err != nil {
			t.Fatal(err)
		}
		s.scores = fileStore
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(ln)
	addr := ln.Addr().String()
	time.Sleep(200 * time.Millisecond)
	runtime.GC()
	baseG, baseFD := runtime.NumGoroutine(), openFDs()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	baseHeap := ms.HeapInuse

	var ops, errs, reconnects atomic.Int64
	var firstErrs sync.Map // a few distinct unexpected errors, for the report
	noteErr := func(what string, err error) {
		errs.Add(1)
		firstErrs.LoadOrStore(what+": "+err.Error(), true)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(w) + 1))
			name := fmt.Sprintf("soak%03d", w)
			title := fmt.Sprintf("NPWR%05d_00", 1+w%3) // three titles
			for {
				select {
				case <-stop:
					return
				default:
				}
				conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
				if err != nil {
					noteErr("dial", err)
					time.Sleep(100 * time.Millisecond)
					continue
				}
				reconnects.Add(1)
				c := &sk{conn: conn}
				hw := &writer{}
				hw.str(title, 12)
				hw.str(name, 16)
				hw.u16(uint16(4000 + w))
				if rt, _, err := c.call(msgHello, hw.b); err != nil || rt != msgHelloAck {
					if err == nil {
						err = fmt.Errorf("type 0x%02X", rt)
					}
					noteErr("hello", err)
					conn.Close()
					time.Sleep(50 * time.Millisecond)
					continue
				}
				var mine []uint64
				session := time.Now().Add(time.Duration(1+rng.Intn(6)) * time.Second)
				for time.Now().Before(session) {
					select {
					case <-stop:
					default:
					}
					var typ byte
					var body []byte
					switch rng.Intn(10) {
					case 0, 1: // make a room
						typ, body = msgCreateRoom, skRoomBody(uint8(2+rng.Intn(6)))
					case 2: // search
						typ, body = msgSearchRooms, searchBody(0, 20)
					case 3: // join one found by an earlier search, or a made-up id
						id := uint64(rng.Int63n(1 << 40))
						if len(mine) > 0 {
							id = mine[rng.Intn(len(mine))]
						}
						typ, body = msgJoinRoom, capJoinBody(id, []byte("m"))
					case 4: // leave
						id := uint64(rng.Int63n(1 << 40))
						if len(mine) > 0 {
							id = mine[rng.Intn(len(mine))]
						}
						typ, body = msgLeaveRoom, skLeaveBody(id)
					case 5: // room data and a message into a room
						id := uint64(0)
						if len(mine) > 0 {
							id = mine[rng.Intn(len(mine))]
						}
						dw := &writer{}
						dw.u64(id)
						dw.u8(0)
						dw.blob([]byte(strings.Repeat("d", rng.Intn(200))))
						typ, body = msgSetRoomData, dw.b
					case 6:
						mw := &writer{}
						mw.u64(0)
						mw.u16(0)
						mw.blob([]byte("hello"))
						typ, body = msgRoomMessage, mw.b
					case 7: // a score and a ranking
						sw := &writer{}
						sw.u32(uint32(rng.Intn(3)))
						sw.u8(0)
						sw.u64(uint64(rng.Intn(100000)))
						sw.blob([]byte("c"))
						typ, body = msgRecordScore, sw.b
					case 8:
						rw := &writer{}
						rw.u32(uint32(rng.Intn(3)))
						rw.u32(1)
						rw.u16(10)
						typ, body = msgGetRanking, rw.b
					default: // who is around
						uw := &writer{}
						uw.u8(3)
						for i := 0; i < 3; i++ {
							uw.str(fmt.Sprintf("soak%03d", rng.Intn(workers)), 16)
						}
						typ, body = msgGetUsers, uw.b
					}
					rt, r, err := c.call(typ, body)
					if err != nil {
						select {
						case <-stop: // shutting down
						default:
							noteErr(fmt.Sprintf("request 0x%02X", typ), err)
						}
						break
					}
					ops.Add(1)
					if typ == msgCreateRoom && rt == msgRoomJoined {
						mine = append(mine, r.u64())
						if len(mine) > 6 {
							mine = mine[1:]
						}
					}
					time.Sleep(time.Duration(5+rng.Intn(25)) * time.Millisecond)
				}
				if rng.Intn(3) == 0 { // an abrupt end: a reset, as a crashed or unplugged player
					if tc, ok := conn.(*net.TCPConn); ok {
						tc.SetLinger(0)
					}
				}
				conn.Close()
			}
		}(w)
	}

	var relayRuns, relayBytes atomic.Int64
	for p := 0; p < relayPairs; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(1000 + p)))
			for {
				select {
				case <-stop:
					return
				default:
				}
				n, err := relayRound(addr, p, rng, stop)
				relayBytes.Add(n)
				if err != nil {
					select {
					case <-stop:
					default:
						noteErr("relay", err)
					}
					time.Sleep(50 * time.Millisecond)
					continue
				}
				relayRuns.Add(1)
				time.Sleep(time.Duration(100+rng.Intn(300)) * time.Millisecond)
			}
		}(p)
	}

	var samples []soakSample
	begin := time.Now()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	take := func() soakSample {
		runtime.GC()
		runtime.ReadMemStats(&ms)
		s.mu.Lock()
		cl, rm, st := len(s.clients), len(s.rooms), len(s.live)
		s.mu.Unlock()
		return soakSample{time.Since(begin).Round(time.Second), runtime.NumGoroutine(), openFDs(), ms.HeapInuse / 1024, cl, rm, st, ops.Load(), errs.Load(), reconnects.Load()}
	}
	for time.Since(begin) < dur {
		<-tick.C
		samples = append(samples, take())
	}
	close(stop)
	wg.Wait()

	// everyone has gone: the server must notice every closed connection and let go of every room
	var final soakSample
	for i := 0; i < 60; i++ {
		final = take()
		if final.clients == 0 && final.rooms == 0 && final.streams == 0 {
			break
		}
		time.Sleep(time.Second)
	}
	samples = append(samples, final)

	if path := os.Getenv("OPEN_NET_SOAK_LOG"); path != "" {
		var b strings.Builder
		b.WriteString("seconds,goroutines,fds,heap_kb,clients,rooms,streams,ops,errors,connects\n")
		for _, x := range samples {
			fmt.Fprintf(&b, "%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", int(x.at.Seconds()), x.goroutines, x.fds, x.heapKB, x.clients, x.rooms, x.streams, x.ops, x.errs, x.reconnects)
		}
		os.WriteFile(path, []byte(b.String()), 0o600)
	}
	t.Logf("soak %v, %d workers, %d relay pairs: %d relayed streams, %d MB relayed; %d requests, %d connects, %d unexpected errors; start %d goroutines, %d fds, %d KB heap; end %d, %d, %d KB",
		dur, workers, relayPairs, relayRuns.Load(), relayBytes.Load()>>20, final.ops, final.reconnects, final.errs, baseG, baseFD, baseHeap/1024, final.goroutines, final.fds, final.heapKB)
	firstErrs.Range(func(k, _ any) bool { t.Errorf("unexpected error: %v", k); return true })

	// while running: bounded per connection (the server and a few helpers per player), never growing past the population
	for _, x := range samples[:len(samples)-1] {
		if limit := baseG + 8*(x.clients+1) + 12*relayPairs + 4*x.streams; x.goroutines > limit {
			t.Errorf("at %v: %d goroutines for %d connections (limit %d)", x.at, x.goroutines, x.clients, limit)
		}
		if x.fds >= 0 && x.fds > baseFD+3*(x.clients+workers)+8*relayPairs+4*x.streams {
			t.Errorf("at %v: %d open fds for %d connections", x.at, x.fds, x.clients)
		}
		// a stream offered and never accepted (or accepted with the wrong token) stays registered, with its leg's goroutine and
		// descriptor, for the whole accept timeout even when the connecting side has already closed, so the count scales with it
		if limit := 20 * relayPairs; x.streams > limit {
			t.Errorf("at %v: %d streams for %d relay pairs (limit %d)", x.at, x.streams, relayPairs, limit)
		}
		if x.rooms > 8*workers+relayPairs {
			t.Errorf("at %v: %d rooms for %d players", x.at, x.rooms, workers)
		}
	}
	// after: back to the start
	if final.clients != 0 || final.rooms != 0 || final.streams != 0 {
		t.Errorf("after everyone left: %d clients, %d rooms and %d streams remain", final.clients, final.rooms, final.streams)
	}
	if final.goroutines > baseG+5 {
		t.Errorf("goroutines %d at the end, %d at the start", final.goroutines, baseG)
	}
	if final.fds >= 0 && final.fds > baseFD+5 {
		t.Errorf("open fds %d at the end, %d at the start", final.fds, baseFD)
	}
	if final.heapKB > baseHeap/1024+16*1024 {
		t.Errorf("heap %d KB at the end, %d KB at the start (limit +16 MB)", final.heapKB, baseHeap/1024)
	}
	// and no slow climb: the heap in the last quarter of the run must not exceed the second quarter's by more than 16 MB
	if n := len(samples); n >= 12 {
		peak := func(a []soakSample) (m uint64) {
			for _, x := range a {
				if x.heapKB > m {
					m = x.heapKB
				}
			}
			return
		}
		early, late := peak(samples[n/4:n/2]), peak(samples[3*n/4:n-1])
		if late > early+16*1024 {
			t.Errorf("heap climbs: peak %d KB in the second quarter, %d KB in the last", early, late)
		}
	}

	// the file backend: close it, read the file back and compare every board
	if fileStore != nil {
		before, err := fileStore.Boards(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if c, ok := fileStore.(io.Closer); ok {
			if err := c.Close(); err != nil {
				t.Fatalf("closing the score file: %v", err)
			}
		} else if sv, ok := fileStore.(interface{ Save() error }); ok {
			if err := sv.Save(); err != nil {
				t.Fatalf("saving the score file: %v", err)
			}
		}
		again, err := store.OpenFile(scorePath)
		if err != nil {
			t.Fatalf("opening the score file again: %v", err)
		}
		after, err := again.Boards(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(before) == 0 || len(before) != len(after) {
			t.Errorf("score boards: %d before the restart, %d after", len(before), len(after))
		}
		kept := map[store.Key]store.Board{}
		for _, b := range after {
			kept[b.Key] = b
		}
		for _, b := range before {
			if a, ok := kept[b.Key]; !ok || a.Entries != b.Entries || a.Leader.OnlineID != b.Leader.OnlineID || a.Leader.Score != b.Leader.Score || string(a.Leader.Comment) != string(b.Leader.Comment) {
				t.Errorf("score board %+v: %+v before the restart, %+v after", b.Key, b, a)
			}
		}
		if c, ok := again.(io.Closer); ok {
			c.Close()
		}
	}
}

// relayRound runs one relay scenario between a pair of players: sign in both, a room, then a stream in one of several ways
// (carried both ways and closed cleanly or by a reset, never accepted, accepted with the wrong token, or cut by the room or by
// a dropped control connection). It returns the bytes carried and an error only for something that should have worked.
func relayRound(addr string, pair int, rng *rand.Rand, stop <-chan struct{}) (carried int64, err error) {
	var conns []net.Conn
	defer func() {
		for _, c := range conns {
			if rng.Intn(3) == 0 {
				if tc, ok := c.(*net.TCPConn); ok {
					tc.SetLinger(0)
				}
			}
			c.Close()
		}
	}()
	open := func() (net.Conn, error) {
		c, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err == nil {
			conns = append(conns, c)
		}
		return c, err
	}
	signIn := func(name string) (*sk, uint32, uint32, error) {
		nc, err := open()
		if err != nil {
			return nil, 0, 0, err
		}
		c := &sk{conn: nc}
		hw := &writer{}
		hw.str("NPWR00001_00", 12)
		hw.str(name, 16)
		hw.u16(3658)
		rt, r, err := c.call(msgHello, hw.b)
		if err != nil || rt != msgHelloAck {
			return nil, 0, 0, fmt.Errorf("hello: type 0x%02X, %v", rt, err)
		}
		id := r.u32()
		r.take(4)
		return c, id, r.u32(), nil
	}
	a, aid, atok, err := signIn(fmt.Sprintf("ra%02d", pair))
	if err != nil {
		return 0, err
	}
	b, bid, btok, err := signIn(fmt.Sprintf("rb%02d", pair))
	if err != nil {
		return 0, err
	}
	rt, r, err := a.call(msgCreateRoom, skRoomBody(4))
	if err != nil || rt != msgRoomJoined {
		return 0, fmt.Errorf("create: type 0x%02X, %v", rt, err)
	}
	room := r.u64()
	jw := &writer{}
	jw.u64(room)
	jw.blob(nil)
	if rt, _, err = b.call(msgJoinRoom, jw.b); err != nil || rt != msgRoomJoined {
		return 0, fmt.Errorf("join: type 0x%02X, %v", rt, err)
	}

	// a's leg: STREAM_CONNECT, answered with STREAM_READY once b has accepted
	type legResult struct {
		conn net.Conn
		rt   byte
		err  error
	}
	la, err := open()
	if err != nil {
		return 0, err
	}
	connected := make(chan legResult, 1)
	go func() {
		w := &writer{}
		w.u32(1)
		w.u32(aid)
		w.u32(atok)
		w.u32(bid)
		w.u16(3658)
		writePacket(la, msgStreamConnect, w.b)
		la.SetReadDeadline(time.Now().Add(15 * time.Second))
		rt, _, err := readPacket(la)
		la.SetReadDeadline(time.Time{})
		connected <- legResult{la, rt, err}
	}()

	mode := rng.Intn(6)
	if mode == 1 { // never accepted: a gives up
		time.Sleep(time.Duration(100+rng.Intn(400)) * time.Millisecond)
		return 0, nil
	}
	// b waits for the offer
	var offerID uint32
	b.conn.SetDeadline(time.Now().Add(10 * time.Second))
	for offerID == 0 {
		pt, p, err := readPacket(b.conn)
		if err != nil {
			return 0, fmt.Errorf("waiting for the offer: %v", err)
		}
		if pt == msgStreamOffer {
			offerID = (&reader{b: p}).u32()
		}
	}
	b.conn.SetDeadline(time.Time{})
	switch mode {
	case 2: // wrong token
		nc, err := open()
		if err != nil {
			return 0, err
		}
		w := &writer{}
		w.u32(1)
		w.u32(bid)
		w.u32(btok + 1)
		w.u32(offerID)
		writePacket(nc, msgStreamAccept, w.b)
		nc.SetReadDeadline(time.Now().Add(5 * time.Second))
		if rt, _, err := readPacket(nc); err != nil || rt != msgError {
			return 0, fmt.Errorf("accept with a wrong token: type 0x%02X, %v", rt, err)
		}
		return 0, nil
	case 3: // b leaves the room, then accepts
		b.call(msgLeaveRoom, skLeaveBody(room))
	}
	nb, err := open()
	if err != nil {
		return 0, err
	}
	w := &writer{}
	w.u32(1)
	w.u32(bid)
	w.u32(btok)
	w.u32(offerID)
	writePacket(nb, msgStreamAccept, w.b)
	nb.SetReadDeadline(time.Now().Add(10 * time.Second))
	brt, _, berr := readPacket(nb)
	nb.SetReadDeadline(time.Time{})
	if mode == 3 { // whatever the server decided, the legs are closed by the deferred calls
		return 0, nil
	}
	if berr != nil || brt != msgStreamReady {
		return 0, fmt.Errorf("accept: type 0x%02X, %v", brt, berr)
	}
	var l legResult
	select {
	case l = <-connected:
	case <-time.After(15 * time.Second):
		return 0, fmt.Errorf("connect leg: no answer after the accept")
	}
	if l.err != nil || l.rt != msgStreamReady {
		return 0, fmt.Errorf("connect: type 0x%02X, %v", l.rt, l.err)
	}

	// carry some bytes both ways and check them
	size := 1 + rng.Intn(512*1024)
	out, back := make([]byte, size), make([]byte, size)
	rng.Read(out)
	rng.Read(back)
	if mode == 5 { // a's control connection drops in the middle: the stream may be cut
		a.conn.Close()
		return 0, nil
	}
	errc := make(chan error, 2)
	go func() {
		l.conn.SetDeadline(time.Now().Add(20 * time.Second))
		if _, err := l.conn.Write(out); err != nil {
			errc <- err
			return
		}
		got := make([]byte, size)
		if _, err := io.ReadFull(l.conn, got); err != nil {
			errc <- err
			return
		}
		if string(got) != string(back) {
			err = fmt.Errorf("a received bytes that b did not send")
		}
		errc <- err
	}()
	go func() {
		nb.SetDeadline(time.Now().Add(20 * time.Second))
		got := make([]byte, size)
		if _, err := io.ReadFull(nb, got); err != nil {
			errc <- err
			return
		}
		if string(got) != string(out) {
			errc <- fmt.Errorf("b received bytes that a did not send")
			return
		}
		_, err := nb.Write(back)
		errc <- err
	}()
	for i := 0; i < 2; i++ {
		if err := <-errc; err != nil {
			select {
			case <-stop:
				return 0, nil
			default:
			}
			return 0, fmt.Errorf("stream: %v", err)
		}
	}
	return int64(2 * size), nil
}
