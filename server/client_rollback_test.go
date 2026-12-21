package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCClientRollbackCore runs client/test_rollback_core.c: the lockstep kit's rollback core with a simulated network (latency,
// jitter, loss, a slow side), no sockets. Both sides' confirmed states must match each other and a reference run frame by
// frame; it also covers the window, stalls, the idle hint, a late start, snapshot freeing, a planted desync and the API's
// refusals.
func TestCClientRollbackCore(t *testing.T) {
	cc := nativeCC(t, "client/test_rollback_core.c")
	exe := filepath.Join(t.TempDir(), "test_rollback_core")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c", "../client/test_rollback_core.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native rollback core test: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native rollback core passed") {
		t.Fatalf("native rollback core: %v (context %v)\n%s", err, ctx.Err(), out)
	}
}

// rollbackResult is one side's "result" line of client/test_rollback.c.
type rollbackResult map[string]string

func (r rollbackResult) num(t *testing.T, key string) int {
	t.Helper()
	v, ok := r[key]
	if !ok {
		t.Fatalf("result lacks %s: %v", key, r)
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		t.Fatalf("result %s=%q: %v", key, v, err)
	}
	return int(n)
}

func parseRollbackResult(t *testing.T, out []byte) rollbackResult {
	t.Helper()
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "result ") {
			continue
		}
		r := rollbackResult{}
		for _, f := range strings.Fields(line)[1:] {
			k, v, _ := strings.Cut(f, "=")
			r[k] = v
		}
		return r
	}
	t.Fatalf("no result line:\n%s", out)
	return nil
}

// rollbackPlayers runs the host and the guest of one scenario as two processes and returns their results. guestPort is the
// port the guest uses (the server's, or a netem proxy's in front of it).
func rollbackPlayers(t *testing.T, exe, scenario, port, guestPort string) (rollbackResult, rollbackResult, string) {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	type done struct {
		out []byte
		err error
	}
	run := func(role, p string, ch chan<- done) {
		cmd := exec.CommandContext(ctx, exe, p, role, scenario, dir)
		out, err := cmd.CombinedOutput()
		ch <- done{out, err}
	}
	hc, gc := make(chan done, 1), make(chan done, 1)
	go run("host", port, hc)
	go run("guest", guestPort, gc)
	h, g := <-hc, <-gc
	if h.err != nil || g.err != nil {
		t.Fatalf("%s: host %v, guest %v (context %v)\nhost:\n%s\nguest:\n%s", scenario, h.err, g.err, ctx.Err(), h.out, g.out)
	}
	t.Logf("%s host:  %s", scenario, firstResultLine(h.out))
	t.Logf("%s guest: %s", scenario, firstResultLine(g.out))
	return parseRollbackResult(t, h.out), parseRollbackResult(t, g.out), dir
}

func firstResultLine(out []byte) string {
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "result ") {
			return l
		}
	}
	return "(none)"
}

// compareRollbackHashes checks that both sides' confirmed frames agree line by line (state hash and inputs) for the first
// frames frames, and returns the first frame where they differ, or -1.
func compareRollbackHashes(t *testing.T, dir string, frames int) int {
	t.Helper()
	read := func(name string) []string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, l := range strings.Split(string(b), "\n") {
			if l != "" && !strings.HasPrefix(l, "#") {
				lines = append(lines, l)
			}
		}
		return lines
	}
	h, g := read("host.hashes"), read("guest.hashes")
	if len(h) < frames || len(g) < frames {
		t.Fatalf("confirmed frames: host %d, guest %d, want at least %d", len(h), len(g), frames)
	}
	for i := 0; i < frames; i++ {
		if !strings.HasPrefix(h[i], fmt.Sprintf("%d ", i)) {
			t.Fatalf("host line %d is %q", i, h[i])
		}
		if h[i] != g[i] {
			return i
		}
	}
	return -1
}

// checkRollbackPlay holds for every scenario that plays to the end: every frame played, the window never exceeded, a
// stall never longer than a second, no desync, no peer gone before the end, every snapshot accounted for, and the same
// confirmed frames on both sides.
func checkRollbackPlay(t *testing.T, scenario string, h, g rollbackResult, dir string, path int) {
	t.Helper()
	for _, r := range []rollbackResult{h, g} {
		role := r["role"]
		if r.num(t, "played") != 640 || r.num(t, "confirmed") < 600 || r.num(t, "gone_rc") != 0 {
			t.Errorf("%s %s: played %s, confirmed %s, gone_rc %s", scenario, role, r["played"], r["confirmed"], r["gone_rc"])
		}
		if r.num(t, "max_ahead") > 8 || r.num(t, "max_rollback") > 8 || r.num(t, "max_snapshots") > 10 {
			t.Errorf("%s %s: beyond the window: max_ahead %s, max_rollback %s, max_snapshots %s", scenario, role, r["max_ahead"], r["max_rollback"], r["max_snapshots"])
		}
		if r.num(t, "stall_ms_max") > 1000 || r.num(t, "timeout") != 0 || r.num(t, "left") != 0 {
			t.Errorf("%s %s: stall_ms_max %s, timeout %s, left %s", scenario, role, r["stall_ms_max"], r["timeout"], r["left"])
		}
		if r.num(t, "rollbacks") != r.num(t, "rollback_events") || r.num(t, "stalls") != r.num(t, "stalled_events") {
			t.Errorf("%s %s: stats and events disagree: %v", scenario, role, r)
		}
		if r.num(t, "path") != path {
			t.Errorf("%s %s: path %s, want %d", scenario, role, r["path"], path)
		}
		if scenario != "desync" && (r.num(t, "desync") != 0 || r.num(t, "hashes") < 15) {
			t.Errorf("%s %s: desync %s, hashes compared %s", scenario, role, r["desync"], r["hashes"])
		}
	}
	if scenario != "desync" {
		if i := compareRollbackHashes(t, dir, 600); i >= 0 {
			t.Errorf("%s: the two sides' confirmed frame %d differs", scenario, i)
		}
	}
}

// TestCClientRollback runs client/test_rollback.c as two processes, a host and a guest, against this in-process server: 640
// frames at 60 Hz of a deterministic game with inputs that change on about a third of the frames, in rollback mode. The
// first 600 confirmed frames must match on both sides (state hash and inputs), on the direct path, through the relay, and
// through the relay with the guest behind `open-net netem` (5% loss each way, 30 to 80 ms of delay each way), where
// rollbacks must happen. A difference planted in the guest's game at frame 300 must be reported by both sides as a desync of
// frame 300, and a delay-mode guest must be refused at once on both sides. Each scenario is a subtest, so one can be repeated:
// go test -run 'TestCClientRollback$/netem' -count=10.
func TestCClientRollback(t *testing.T) {
	cc := nativeCC(t, "client/test_rollback.c")
	exe := filepath.Join(t.TempDir(), "test_rollback")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c", "../client/psnr_lockstep.c", "../client/test_rollback.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native rollback test: %v\n%s", err, out)
	}
	server := func(t *testing.T) (*Server, string, string) {
		s, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			t.Fatal(err)
		}
		return s, addr, port
	}
	const direct, relay = 1, 2

	t.Run("direct", func(t *testing.T) {
		_, _, port := server(t)
		h, g, dir := rollbackPlayers(t, exe, "direct", port, port)
		checkRollbackPlay(t, "direct", h, g, dir, direct)
	})
	t.Run("relay", func(t *testing.T) {
		_, _, port := server(t)
		h, g, dir := rollbackPlayers(t, exe, "relay", port, port)
		checkRollbackPlay(t, "relay", h, g, dir, relay)
	})
	t.Run("netem", func(t *testing.T) {
		_, addr, port := server(t)
		target, err := net.ResolveUDPAddr("udp", addr)
		if err != nil {
			t.Fatal(err)
		}
		seed := uint64(time.Now().UnixNano())
		t.Logf("netem: 55ms ± 25ms each way, 5%% loss, seed %d", seed)
		p := startTestNetem(t, netemOptions{delay: 55 * time.Millisecond, jitter: 25 * time.Millisecond, loss: 5, seed: seed, tcp: true}, target)
		h, g, dir := rollbackPlayers(t, exe, "netem", port, strconv.Itoa(p.Addr().Port))
		checkRollbackPlay(t, "netem", h, g, dir, relay)
		for _, r := range []rollbackResult{h, g} {
			if r.num(t, "rollbacks") < 20 || r.num(t, "resimulated") < r.num(t, "rollbacks") || r.num(t, "max_rollback") < 2 {
				t.Errorf("netem %s: too few rollbacks: %v", r["role"], r)
			}
		}
	})
	t.Run("desync", func(t *testing.T) {
		_, _, port := server(t)
		h, g, dir := rollbackPlayers(t, exe, "desync", port, port)
		checkRollbackPlay(t, "desync", h, g, dir, direct)
		if h.num(t, "desync") != 1 || g.num(t, "desync") != 1 || h["desync_frame"] != "300" || g["desync_frame"] != "300" {
			t.Errorf("desync: host %s at %s, guest %s at %s; want one each at frame 300", h["desync"], h["desync_frame"], g["desync"], g["desync_frame"])
		}
		if h["desync_local"] != g["desync_remote"] || h["desync_remote"] != g["desync_local"] || h["desync_local"] == h["desync_remote"] {
			t.Errorf("desync hashes: host %s/%s, guest %s/%s", h["desync_local"], h["desync_remote"], g["desync_local"], g["desync_remote"])
		}
		if i := compareRollbackHashes(t, dir, 600); i != 300 {
			t.Errorf("desync: the logs first differ at frame %d, want 300", i)
		}
	})
	t.Run("mixed", func(t *testing.T) {
		_, _, port := server(t)
		h, g, _ := rollbackPlayers(t, exe, "mixed", port, port)
		if h["mode"] != "rollback" || g["mode"] != "delay" {
			t.Fatalf("mixed: modes %s and %s", h["mode"], g["mode"])
		}
		// PSNR_PAIR_E_INCOMPATIBLE is 5; PSNR_LS_E_PEER_GONE is -4.
		if h.num(t, "left") != 1 || h.num(t, "left_error") != 5 || h.num(t, "gone_rc") != -4 || h.num(t, "left_ms") > 3000 {
			t.Errorf("mixed host: %v", h)
		}
		if g.num(t, "left") != 1 || g.num(t, "left_error") != 0 || g.num(t, "gone_rc") != -4 || g.num(t, "left_ms") > 3000 || g.num(t, "timeout") != 0 {
			t.Errorf("mixed guest: %v", g)
		}
	})
}
