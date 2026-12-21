package client

// A soak of this client against the real server binary, skipped unless OPEN_NET_SOAK holds a duration (see
// docs/testing.md). Players dial, say hello, make random room, score and ranking requests, and close, some with a pending
// request cancelled and some without reading their events. The test process's goroutines and descriptors and the server
// process's descriptors, threads and resident memory (Linux, through /proc) are sampled every 5 s. At the end everyone is gone:
// both processes must be back near where they started, the server is stopped with SIGINT, started again on the same score
// file, and the boards it ranks must be the ones it ranked before.
//
//	OPEN_NET_SOAK=10m OPEN_NET_SOAK_LOG=/some/file.csv go -C app test -count=1 -timeout 30m -run '^TestSoakClient$' ./internal/client
//
// (from the repository root; app is its own module, so a plain go test ./app/... there finds no package)

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func procFDs(pid int) int {
	ents, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if err != nil {
		return -1
	}
	return len(ents)
}

// procStatus returns the VmRSS in KB and the thread count of pid, or -1 for each when /proc has no such file.
func procStatus(pid int) (rssKB, threads int) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return -1, -1
	}
	rssKB, threads = -1, -1
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "VmRSS:" {
			rssKB, _ = strconv.Atoi(f[1])
		}
		if len(f) >= 2 && f[0] == "Threads:" {
			threads, _ = strconv.Atoi(f[1])
		}
	}
	return
}

// soakServer starts the server binary on a free port with args and returns its address, process and a stop function that
// sends SIGINT and waits.
func soakServer(t *testing.T, args ...string) (addr string, cmd *exec.Cmd, stop func()) {
	t.Helper()
	for try := 0; try < startAttempts; try++ {
		addr = freePort(t)
		var log bytes.Buffer
		cmd = exec.Command(serverBin, append([]string{"-addr", addr, "-http", ""}, args...)...)
		cmd.Env = cleanEnv()
		cmd.Stdout, cmd.Stderr = &log, &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		exited := make(chan struct{})
		go func() { cmd.Wait(); close(exited) }()
		up := false
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && !up; {
			select {
			case <-exited:
				deadline = time.Time{}
			case <-time.After(30 * time.Millisecond):
				if nc, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
					nc.Close()
					up = true
				}
			}
		}
		if up {
			select {
			case <-exited:
				t.Logf("server exited at start:\n%s", log.String())
				continue
			case <-time.After(250 * time.Millisecond):
			}
			var once sync.Once
			stop = func() {
				once.Do(func() {
					cmd.Process.Signal(syscall.SIGINT)
					select {
					case <-exited:
					case <-time.After(15 * time.Second):
						cmd.Process.Kill()
						<-exited
						t.Errorf("the server did not stop on SIGINT within 15s")
					}
					if t.Failed() {
						t.Logf("server log:\n%s", log.String())
					}
				})
			}
			t.Cleanup(stop)
			return addr, cmd, stop
		}
		cmd.Process.Kill()
		<-exited
	}
	t.Fatalf("the server did not start on any of %d ports", startAttempts)
	return
}

type soakRow struct {
	at                             time.Duration
	cliG, cliFD, srvFD, srvTh, rss int
	ops, errs, dials               int64
}

func TestSoakClient(t *testing.T) {
	spec := os.Getenv("OPEN_NET_SOAK")
	if spec == "" {
		t.Skip("set OPEN_NET_SOAK to a duration (for example 10m) to run the soak")
	}
	if serverSkip != "" {
		t.Skip("server not built: " + serverSkip)
	}
	if runtime.GOOS != "linux" {
		t.Skip("the process counters come from /proc")
	}
	dur, err := time.ParseDuration(spec)
	if err != nil || dur < 10*time.Second {
		t.Fatalf("OPEN_NET_SOAK %q: want a Go duration of at least 10s", spec)
	}
	const players = 24 // under the server's 32 connections per address
	scores := filepath.Join(t.TempDir(), "scores.json")
	addr, cmd, stopServer := soakServer(t, "-db", "file:"+scores, "-max-rooms", "1000")
	pid := cmd.Process.Pid
	time.Sleep(200 * time.Millisecond)
	baseCliG, baseCliFD, baseSrvFD := runtime.NumGoroutine(), procFDs(os.Getpid()), procFDs(pid)
	baseRSS, baseTh := procStatus(pid)

	var ops, errs, dials atomic.Int64
	var firstErrs sync.Map
	noteErr := func(what string, err error) {
		errs.Add(1)
		firstErrs.LoadOrStore(what+": "+err.Error(), true)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := 0; w < players; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(w) + 7))
			name := fmt.Sprintf("cs%03d", w)
			for {
				select {
				case <-stop:
					return
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				c, err := Dial(ctx, addr)
				if err != nil {
					cancel()
					noteErr("dial", err)
					time.Sleep(100 * time.Millisecond)
					continue
				}
				dials.Add(1)
				if rng.Intn(2) == 0 { // half of the players read their events, the others leave them queued
					go func() {
						for range c.Events() {
						}
					}()
				}
				if _, err := c.Hello(ctx, Hello{CommID: fmt.Sprintf("NPWR%05d_00", 1+w%3), OnlineID: name, P2PPort: uint16(5000 + w)}); err != nil {
					noteErr("hello", err)
					c.Close()
					cancel()
					continue
				}
				var rooms []uint64
				for end := time.Now().Add(time.Duration(1+rng.Intn(5)) * time.Second); time.Now().Before(end); {
					rctx := ctx
					cancelThis := func() {}
					if rng.Intn(12) == 0 { // a request given up on as it is sent
						rctx, cancelThis = context.WithTimeout(ctx, time.Duration(rng.Intn(3))*time.Millisecond)
					}
					var err error
					operation := rng.Intn(8)
					switch operation {
					case 0, 1:
						var r Room
						if r, err = c.CreateRoom(rctx, CreateRoom{Max: uint8(2 + rng.Intn(5)), External: []byte("e"), Internal: []byte("i")}); err == nil {
							rooms = append(rooms, r.ID)
							if len(rooms) > 5 {
								rooms = rooms[1:]
							}
						}
					case 2:
						_, err = c.SearchRooms(rctx, 0, 20)
					case 3:
						if len(rooms) > 0 {
							_, err = c.JoinRoom(rctx, rooms[rng.Intn(len(rooms))], []byte("m"))
						}
					case 4:
						if len(rooms) > 0 {
							err = c.LeaveRoom(rctx, rooms[rng.Intn(len(rooms))])
						}
					case 5:
						_, err = c.RecordScore(rctx, Score{Board: uint32(rng.Intn(3)), Value: int64(rng.Intn(100000)), Comment: []byte("c")})
					case 6:
						_, err = c.Ranking(rctx, uint32(rng.Intn(3)), 1, 10)
					default:
						err = c.Heartbeat(rctx)
					}
					// A socket deadline can fire before the context timer runs. Only a timeout
					// from an intentionally shortened request is an expected end to this round.
					timedOut := soakShortTimeout(ctx, rctx, err, time.Now())
					cancelThis()
					ops.Add(1)
					if timedOut {
						break // a partial write closes this connection
					}
					// A score-store failure uses the same code as a room limit.
					if err != nil && !soakExpectedRefusal(operation, err) {
						noteErr("request", err)
						break
					}
					time.Sleep(time.Duration(5+rng.Intn(25)) * time.Millisecond)
				}
				c.Close()
				cancel()
			}
		}(w)
	}

	var rows []soakRow
	begin := time.Now()
	take := func() soakRow {
		runtime.GC()
		rss, th := procStatus(pid)
		return soakRow{time.Since(begin).Round(time.Second), runtime.NumGoroutine(), procFDs(os.Getpid()), procFDs(pid), th, rss, ops.Load(), errs.Load(), dials.Load()}
	}
	for tick := time.NewTicker(5 * time.Second); time.Since(begin) < dur; {
		<-tick.C
		rows = append(rows, take())
	}
	close(stop)
	wg.Wait()
	var final soakRow
	for i := 0; i < 30; i++ { // the server notices the closed connections
		final = take()
		if final.srvFD <= baseSrvFD+2 && final.cliG <= baseCliG+5 {
			break
		}
		time.Sleep(time.Second)
	}
	rows = append(rows, final)
	if path := os.Getenv("OPEN_NET_SOAK_LOG"); path != "" {
		var b strings.Builder
		b.WriteString("seconds,client_goroutines,client_fds,server_fds,server_threads,server_rss_kb,ops,errors,dials\n")
		for _, x := range rows {
			fmt.Fprintf(&b, "%d,%d,%d,%d,%d,%d,%d,%d,%d\n", int(x.at.Seconds()), x.cliG, x.cliFD, x.srvFD, x.srvTh, x.rss, x.ops, x.errs, x.dials)
		}
		os.WriteFile(path, []byte(b.String()), 0o600)
	}
	t.Logf("client soak %v, %d players: %d requests, %d dials, %d unexpected errors; server fds %d to %d, threads %d to %d, rss %d to %d KB; client goroutines %d to %d, fds %d to %d",
		dur, players, final.ops, final.dials, final.errs, baseSrvFD, final.srvFD, baseTh, final.srvTh, baseRSS, final.rss, baseCliG, final.cliG, baseCliFD, final.cliFD)
	firstErrs.Range(func(k, _ any) bool { t.Errorf("unexpected error: %v", k); return true })

	for _, x := range rows[:len(rows)-1] {
		if x.srvFD > baseSrvFD+3*(players+1) {
			t.Errorf("at %v: the server holds %d descriptors for %d players", x.at, x.srvFD, players)
		}
		if x.cliG > baseCliG+8*(players+1) {
			t.Errorf("at %v: %d client goroutines for %d players", x.at, x.cliG, players)
		}
	}
	if final.srvFD > baseSrvFD+2 {
		t.Errorf("the server holds %d descriptors after everyone left, %d at the start", final.srvFD, baseSrvFD)
	}
	if final.cliG > baseCliG+5 {
		t.Errorf("%d client goroutines after every connection closed, %d at the start", final.cliG, baseCliG)
	}
	if final.cliFD > baseCliFD+5 {
		t.Errorf("%d client descriptors after every connection closed, %d at the start", final.cliFD, baseCliFD)
	}
	if final.srvTh > baseTh+64 {
		t.Errorf("the server has %d threads, %d at the start", final.srvTh, baseTh)
	}
	if n := len(rows); n >= 12 && baseRSS > 0 {
		peak := func(a []soakRow) (m int) {
			for _, x := range a {
				if x.rss > m {
					m = x.rss
				}
			}
			return
		}
		if early, late := peak(rows[n/4:n/2]), peak(rows[3*n/4:n-1]); late > early+32*1024 {
			t.Errorf("the server's resident memory climbs: peak %d KB in the second quarter, %d KB in the last", early, late)
		}
	}

	// the score file: what the server ranks must survive a stop and a start
	ranks := func(addr string) map[uint32]Ranking {
		out := map[uint32]Ranking{}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for title := 1; title <= 3; title++ {
			c, err := Dial(ctx, addr)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Hello(ctx, Hello{CommID: fmt.Sprintf("NPWR%05d_00", title), OnlineID: "checker"}); err != nil {
				t.Fatal(err)
			}
			for b := uint32(0); b < 3; b++ {
				r, err := c.Ranking(ctx, b, 1, 100)
				if err != nil {
					t.Fatal(err)
				}
				out[uint32(title)<<8|b] = r
			}
			c.Close()
		}
		return out
	}
	before := ranks(addr)
	stopServer()
	addr2, _, _ := soakServer(t, "-db", "file:"+scores, "-max-rooms", "1000")
	after := ranks(addr2)
	total := 0
	for k, b := range before {
		a := after[k]
		total += len(b.Rows)
		if a.Total != b.Total || len(a.Rows) != len(b.Rows) {
			t.Errorf("board %#x: %d players (%d rows) before the restart, %d (%d) after", k, b.Total, len(b.Rows), a.Total, len(a.Rows))
			continue
		}
		for i := range b.Rows {
			if a.Rows[i].OnlineID != b.Rows[i].OnlineID || a.Rows[i].Score != b.Rows[i].Score {
				t.Errorf("board %#x row %d: %+v before the restart, %+v after", k, i, b.Rows[i], a.Rows[i])
				break
			}
		}
	}
	if total == 0 {
		t.Errorf("no scores were ranked before the restart: the check proved nothing")
	}
}

// Check the reported error before the caller cancels the child for cleanup.
func soakShortTimeout(parent, request context.Context, err error, now time.Time) bool {
	if request == parent || parent.Err() != nil || err == nil {
		return false
	}
	end, ok := request.Deadline()
	outer, bounded := parent.Deadline()
	if !ok || now.Before(end) || (bounded && !now.Before(outer)) {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded)
}

func TestSoakShortTimeout(t *testing.T) {
	parent, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	short, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	end, _ := short.Deadline()
	outer, _ := parent.Deadline()
	writeTimeout := fmt.Errorf("create room: send: %w", &net.OpError{Op: "write", Err: os.ErrDeadlineExceeded})
	for _, tc := range []struct {
		name string
		ctx  context.Context
		at   time.Time
		err  error
		want bool
	}{
		{"write deadline before context timer", short, end, writeTimeout, true},
		{"context deadline", short, end, fmt.Errorf("wait: %w", context.DeadlineExceeded), true},
		{"earlier timeout", short, end.Add(-time.Millisecond), os.ErrDeadlineExceeded, false},
		{"normal request", parent, end, os.ErrDeadlineExceeded, false},
		{"lost connection", short, end, fmt.Errorf("connection ended: %w", net.ErrClosed), false},
		{"closed client", short, end, ErrClosed, false},
		{"cancellation", short, end, context.Canceled, false},
		{"server refusal", short, end, &ServerError{Code: ErrRoomFull}, false},
		{"other error", short, end, errors.New("unexpected reply"), false},
		{"success", short, end, nil, false},
		{"outer deadline", short, outer, writeTimeout, false},
		{"after outer deadline", short, outer.Add(time.Millisecond), context.DeadlineExceeded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := soakShortTimeout(parent, tc.ctx, tc.err, tc.at); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	stop()
	if soakShortTimeout(parent, short, writeTimeout, end) {
		t.Fatal("a cancelled parent masked a write timeout")
	}
}

// Each player only revisits its own room IDs, including IDs retained after leaving.
func soakExpectedRefusal(operation int, err error) bool {
	refusal, ok := err.(*ServerError)
	if !ok {
		return false
	}
	switch operation {
	case 0, 1: // create
		return refusal.Code == ErrLimitReached
	case 3: // join a room that may already have been deleted
		return refusal.Code == ErrNotFound
	case 4: // leave the same room twice
		return refusal.Code == ErrNotInRoom
	}
	return false
}

func TestSoakExpectedRefusal(t *testing.T) {
	for op := 0; op < 8; op++ {
		for code := ErrBadRequest; code <= ErrIncompatible+1; code++ {
			want := (op < 2 && code == ErrLimitReached) ||
				(op == 3 && code == ErrNotFound) || (op == 4 && code == ErrNotInRoom)
			if soakExpectedRefusal(op, &ServerError{Code: code}) != want {
				t.Errorf("operation %d, code %d: expected refusal = %t", op, code, want)
			}
		}
		if soakExpectedRefusal(op, net.ErrClosed) || soakExpectedRefusal(op, context.DeadlineExceeded) {
			t.Errorf("operation %d treated a transport failure as a refusal", op)
		}
	}
}
