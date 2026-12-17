package main

import (
	"context"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// nativeCC returns a C compiler on PATH, or skips the test.
func nativeCC(t *testing.T, what string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the native lockstep fixtures use POSIX threads")
	}
	for _, name := range []string{"cc", "gcc", "clang"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skipf("no C compiler on PATH; %s not run", what)
	return ""
}

// TestCClientLockstepCore runs client/test_lockstep_core.c: the lockstep kit's pure core with no network (the input ring and
// delay, acks and resend selection, the hash schedule and comparison, parsing, the RTT-to-delay table).
func TestCClientLockstepCore(t *testing.T) {
	cc := nativeCC(t, "client/test_lockstep_core.c")
	exe := filepath.Join(t.TempDir(), "test_lockstep_core")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c", "../client/test_lockstep_core.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native lockstep core test: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native lockstep core passed") {
		t.Fatalf("native lockstep core: %v (context %v)\n%s", err, ctx.Err(), out)
	}
}

// TestCClientLockstep runs client/test_lockstep.c: two lockstep kits on two pair handles of one native process, against
// this in-process server with its relay on. Direct and relay-only play 600 frames with identical inputs on both sides and
// no desync; a forced state difference from frame 300 is reported by both sides at the first hash frame at or after it;
// 20% of one side's datagrams dropped still completes; a peer that goes silent gives PEER_TIMEOUT within the wait timeout and
// one that says goodbye gives PEER_LEFT.
func TestCClientLockstep(t *testing.T) {
	cc := nativeCC(t, "client/test_lockstep.c")
	exe := filepath.Join(t.TempDir(), "test_lockstep")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-pthread", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c", "../client/test_lockstep.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native lockstep test: %v\n%s", err, out)
	}
	// The relay is switched on before serving starts, as in TestCClientPair.
	s, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native lockstep passed") {
		t.Fatalf("native lockstep: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	for _, want := range []string{
		"direct: 600 frames, identical inputs",
		"relay only: 600 frames, identical inputs",
		"desync: both sides report frame 320, once, and play on to frame 600",
		"loss: 600 frames with ",
		"timeout: PEER_TIMEOUT after ",
		"peer left: PEER_LEFT through the goodbye",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		clean := len(s.clients) == 0 && len(s.rooms) == 0
		s.mu.Unlock()
		if clean {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native lockstep clients or rooms remained on the server after the test process exited")
		}
		time.Sleep(time.Millisecond)
	}
}
