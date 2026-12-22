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

// TestCClientPairCore runs client/test_pair_core.c: the pair kit's timing helpers and hello rules with no network. A time stamped after the
// caller read the clock counts as no time passed, never as a wrapped huge value. On a simulated clock, the pings after READY
// follow their schedule: one at READY, early ones 100, 300 and 700 ms after it until a round trip is measured, then one a
// second; a lost first ping or answer is measured from an early ping, and a pong counts only for one of the last four pings.
// Through on_datagram (hello_trust): only a hello naming the peer teaches its port, the port the server listed comes first,
// a refusal, another version or another key counts only from the listed port (or the relay), and a hello from the
// learned port must name the peer, while a relayed one is the peer's by user id. How a pair ends: direct only with no
// answer fails with E_PUNCH at fallback_ms, each state gets its own error at the overall timeout, server errors map to the
// pair's and every error has its own text; and, against stand-in servers, a taken name ends both kits with E_NAME_TAKEN
// (kitNameTaken), and a server that never answers HELLO leaves a short psnr_*_wait still connecting, to retry on the next
// one, until the overall timeout (kitConnectWait).
func TestCClientPairCore(t *testing.T) {
	cc := nativeCC(t, "client/test_pair_core.c")
	exe := filepath.Join(t.TempDir(), "test_pair_core")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/test_pair_core.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native pair core test: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native pair core passed") {
		t.Fatalf("native pair core: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	t.Run("name taken at connect", kitNameTaken)
	t.Run("connect wait on a silent server", kitConnectWait)
}

// TestCClientPair runs client/test_pair.c: two pair-kit handles on threads of one native process, against this
// in-process server with its relay on. It checks the three relay modes (direct on loopback, relay only, direct only), 100
// datagrams each way in each with an invite-only room joined by its code (typed in lower case), the same with a public room
// (public_room) joined by its numeric ID, a compat key mismatch refused on both sides, and a guest joining a room that is not
// there. While an invite-only room is open a third client's SEARCH_ROOMS does not list it (the public room is the control:
// it is listed), its numeric ID does not open it and a wrong code gives the room-not-found error. It also runs the
// psnr_pair_parse_room checks (case, O/0, I/L, length, digits).
func TestCClientPair(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the native pair fixture uses POSIX threads")
	}
	cc := cCompiler(t, "client/test_pair.c")
	exe := filepath.Join(t.TempDir(), "test_pair")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-pthread", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c", "../client/test_pair.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native pair test: %v\n%s", err, out)
	}
	// The relay is switched on before serving starts: startRelay sets it afterwards, which races with the native
	// client's HELLO (the Go-client tests get an ordering edge the separate process does not give).
	s, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native pair passed") {
		t.Fatalf("native pair: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	for _, want := range []string{
		"fallback: ready, path direct, 100 datagrams each way, joined by code",
		"relay only: ready, path relay, 100 datagrams each way, joined by code",
		"direct only: ready, path direct, 100 datagrams each way, joined by code",
		"public room: ready, path direct, 100 datagrams each way, joined by room ID",
		"invite-only room: not listed by SEARCH_ROOMS",
		"public room: listed by SEARCH_ROOMS, no code",
		"wrong code: the room was not found",
		"incompatible: both sides refused",
		"missing room:",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Closing a pair leaves its room, and the process exit closes the rest: nothing may remain on the server.
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		clean := len(s.clients) == 0 && len(s.rooms) == 0
		s.mu.Unlock()
		if clean {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native pair clients or rooms remained on the server after the test process exited")
		}
		time.Sleep(time.Millisecond)
	}
}
