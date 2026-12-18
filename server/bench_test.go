package main

// A throughput and latency baseline: create, join, search, room message and score at 1, 10 and 100 clients, against
// an in-process server on loopback. It is a benchmark, so `go test` does not run it. Run it, with a fixed count so a
// run repeats:
//
//	systemd-run --user --scope -p MemoryMax=8G -p MemorySwapMax=2G \
//	  go test -run '^$' -bench '^BenchmarkServer$' -benchtime 5000x -count 3 ./server
//
// Each sub-benchmark starts a fresh server, connects its clients (not timed), and then every client sends requests one
// after the other, as fast as the server answers, until b.N requests have been timed. It reports ops/s (timed
// requests per second of wall time) and the p50 and p99 of the time from the request being written to its reply being
// read, in microseconds. The numbers are for comparing one build with another on one machine (docs/testing.md,
// "Throughput and latency baseline"); they are not a promise about any other machine.
//
// The request-rate limit (200 a second per connection by default) is off: it would close a connection that works at the
// speed of the server, which a real player never does.
//
//   - create: one CREATE_ROOM. The client then leaves the room, untimed, so the player-room limit is not reached;
//     that LEAVE_ROOM is in the wall time, so ops/s is for a create-and-leave pair, and the latency is the create's.
//   - join: JOIN_ROOM into one room of 255 seats, the clients all into the same room. Each then leaves, untimed, as above.
//   - search: SEARCH_ROOMS for the first 20 of 200 public rooms.
//   - message: ROOM_MESSAGE of 64 bytes to the other member of the client's own room of two, whose connection reads and
//     discards what it gets.
//   - score: RECORD_SCORE of a random value on one board, from every client.

import (
	"fmt"
	"io"
	"math/rand"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type benchConn struct {
	*sk
	room uint64
}

func (c *benchConn) must(b *testing.B, typ byte, body []byte, want byte) *reader {
	b.Helper()
	rt, r, err := c.call(typ, body)
	if err != nil || rt != want {
		b.Fatalf("request 0x%02X: type 0x%02X, error %v, want type 0x%02X", typ, rt, err, want)
	}
	return r
}

func benchConnect(b *testing.B, addr string, name string, port int) *benchConn {
	b.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { conn.Close() })
	c := &benchConn{sk: &sk{conn: conn}}
	hw := &writer{}
	hw.str("OPENNET-BENCH", 12)
	hw.str(name, 16)
	hw.u16(uint16(port))
	c.must(b, msgHello, hw.b, msgHelloAck)
	return c
}

// drain reads and throws away everything a connection is sent, until it closes.
func benchDrain(c net.Conn) { io.Copy(io.Discard, c) }

type benchOp struct {
	name string
	// setup runs untimed with the connected clients and returns the timed step. A step sends one request, returns its
	// latency, and may send untimed requests after it.
	setup func(b *testing.B, addr string, cs []*benchConn) func(c *benchConn, rng *rand.Rand) (time.Duration, error)
}

func timed(c *benchConn, typ byte, body []byte, want byte) (time.Duration, error) {
	start := time.Now()
	rt, _, err := c.call(typ, body)
	d := time.Since(start)
	if err == nil && rt != want {
		err = fmt.Errorf("request 0x%02X answered type 0x%02X, want 0x%02X", typ, rt, want)
	}
	return d, err
}

func benchRoom(max uint8) []byte {
	w := &writer{}
	w.u8(max)
	w.u32(0)
	w.blob([]byte("ext"))
	w.blob([]byte("int"))
	w.blob([]byte("mine"))
	return w.b
}

var benchOps = []benchOp{
	{"create", func(b *testing.B, addr string, cs []*benchConn) func(*benchConn, *rand.Rand) (time.Duration, error) {
		body := benchRoom(4)
		return func(c *benchConn, rng *rand.Rand) (time.Duration, error) {
			start := time.Now()
			rt, r, err := c.call(msgCreateRoom, body)
			d := time.Since(start)
			if err != nil || rt != msgRoomJoined {
				return d, fmt.Errorf("create: type 0x%02X, %v", rt, err)
			}
			room := r.u64()
			if rt, _, err = c.call(msgLeaveRoom, skLeaveBody(room)); err != nil || rt != msgOK {
				return d, fmt.Errorf("leave: type 0x%02X, %v", rt, err)
			}
			return d, nil
		}
	}},
	{"join", func(b *testing.B, addr string, cs []*benchConn) func(*benchConn, *rand.Rand) (time.Duration, error) {
		host := benchConnect(b, addr, "bench-host", 3000)
		room := host.must(b, msgCreateRoom, benchRoom(255), msgRoomJoined).u64()
		join := capJoinBody(room, []byte("m"))
		return func(c *benchConn, rng *rand.Rand) (time.Duration, error) {
			d, err := timed(c, msgJoinRoom, join, msgRoomJoined)
			if err != nil {
				return d, err
			}
			if rt, _, err := c.call(msgLeaveRoom, skLeaveBody(room)); err != nil || rt != msgOK {
				return d, fmt.Errorf("leave: type 0x%02X, %v", rt, err)
			}
			return d, nil
		}
	}},
	{"search", func(b *testing.B, addr string, cs []*benchConn) func(*benchConn, *rand.Rand) (time.Duration, error) {
		for h := 0; h < 25; h++ { // 25 hosts, 8 rooms each, which is the player-room limit
			host := benchConnect(b, addr, fmt.Sprintf("bench-h%02d", h), 3000)
			for i := 0; i < 8; i++ {
				host.must(b, msgCreateRoom, benchRoom(4), msgRoomJoined)
			}
		}
		body := searchBody(0, 20)
		return func(c *benchConn, rng *rand.Rand) (time.Duration, error) {
			return timed(c, msgSearchRooms, body, msgRoomList)
		}
	}},
	{"message", func(b *testing.B, addr string, cs []*benchConn) func(*benchConn, *rand.Rand) (time.Duration, error) {
		for i, c := range cs {
			c.room = c.must(b, msgCreateRoom, benchRoom(2), msgRoomJoined).u64()
			peer := benchConnect(b, addr, fmt.Sprintf("bench-p%03d", i), 3000)
			peer.must(b, msgJoinRoom, capJoinBody(c.room, []byte("p")), msgRoomJoined)
			go benchDrain(peer.conn) // the peer's replies are read by drain from now on; it sends nothing more
		}
		data := make([]byte, 64)
		return func(c *benchConn, rng *rand.Rand) (time.Duration, error) {
			w := &writer{}
			w.u64(c.room)
			w.u16(0)
			w.blob(data)
			return timed(c, msgRoomMessage, w.b, msgOK)
		}
	}},
	{"score", func(b *testing.B, addr string, cs []*benchConn) func(*benchConn, *rand.Rand) (time.Duration, error) {
		return func(c *benchConn, rng *rand.Rand) (time.Duration, error) {
			w := &writer{}
			w.u32(1)
			w.u8(0)
			w.u64(uint64(rng.Intn(1_000_000)))
			w.blob([]byte("c"))
			return timed(c, msgRecordScore, w.b, msgScoreRecorded)
		}
	}},
}

func BenchmarkServer(b *testing.B) {
	for _, op := range benchOps {
		for _, n := range []int{1, 10, 100} {
			b.Run(fmt.Sprintf("%s/clients=%d", op.name, n), func(b *testing.B) {
				s := NewServer(100000, false)
				s.log = newLogger(io.Discard, levelFor(false), "text")
				s.maxPerAddr, s.maxConns, s.maxReqRate = 5000, 5000, 0
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					b.Fatal(err)
				}
				go s.Serve(ln)
				b.Cleanup(func() { ln.Close() })
				addr := ln.Addr().String()

				cs := make([]*benchConn, n)
				for i := range cs {
					cs[i] = benchConnect(b, addr, fmt.Sprintf("bench-c%03d", i), 4000+i)
				}
				step := op.setup(b, addr, cs)

				var next atomic.Int64
				lats := make([][]time.Duration, n)
				var wg sync.WaitGroup
				var firstErr atomic.Value
				b.ResetTimer()
				begin := time.Now()
				for i, c := range cs {
					wg.Add(1)
					go func(i int, c *benchConn) {
						defer wg.Done()
						rng := rand.New(rand.NewSource(int64(i)))
						for next.Add(1) <= int64(b.N) {
							d, err := step(c, rng)
							if err != nil {
								firstErr.CompareAndSwap(nil, err)
								return
							}
							lats[i] = append(lats[i], d)
						}
					}(i, c)
				}
				wg.Wait()
				wall := time.Since(begin)
				b.StopTimer()
				if err, _ := firstErr.Load().(error); err != nil {
					b.Fatal(err)
				}
				var all []time.Duration
				for _, l := range lats {
					all = append(all, l...)
				}
				sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
				at := func(q float64) float64 { return float64(all[int(q*float64(len(all)-1))]) / 1e3 }
				b.ReportMetric(float64(len(all))/wall.Seconds(), "ops/s")
				b.ReportMetric(at(0.50), "p50-µs")
				b.ReportMetric(at(0.99), "p99-µs")
			})
		}
	}
}
