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

// kitPathsPending skips TestCClientPairPaths and TestCClientRoomPaths until the kits move a link to the relay when its direct
// path goes silent, and back when a round trip proves it again. The tests come first; the change that makes them pass removes
// this.
const kitPathsPending = true

// runKitPaths builds one of the kit path tests with the drop shim of client/test_path_shim.h (the GNU linker's --wrap of
// sendto and recvfrom) and runs it against this in-process server with its relay on. It returns the output.
func runKitPaths(t *testing.T, test string, kit []string, limit time.Duration) string {
	t.Helper()
	cc := nativeCC(t, "client/"+test+".c")
	if runtime.GOOS != "linux" {
		t.Skip("the drop shim needs the GNU linker's --wrap (Linux)")
	}
	exe := filepath.Join(t.TempDir(), test)
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-pthread", "-Wl,--wrap=sendto", "-Wl,--wrap=recvfrom"}
	for _, src := range append(kit, test) {
		args = append(args, "../client/"+src+".c")
	}
	if out, err := exec.Command(cc, append(args, "-o", exe)...).CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", test, err, out)
	}
	// The relay is switched on before serving starts, as in TestCClientPair.
	s, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v (context %v)\n%s", test, err, ctx.Err(), out)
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
			t.Fatalf("%s: clients or rooms remained on the server after the test process exited", test)
		}
		time.Sleep(time.Millisecond)
	}
	return string(out)
}

// TestCClientPairPaths runs client/test_pair_paths.c: two pair-kit handles that are READY on the direct path lose it, both
// ways for 6.5 s and then one way only; both must move to the relay within 5 s, keep datagrams flowing both ways, and be back
// on direct within 3 s of the path opening again. A direct path that works one way only from the start (the host's sends are
// lost, the guest's arrive) must never be reported or used by either side. Two lockstep kits whose direct path is cut for good
// at frame 150 must resume play over the relay and reach frame 600 with identical inputs and no PEER_TIMEOUT.
func TestCClientPairPaths(t *testing.T) {
	if kitPathsPending {
		t.Skip("expected to fail until the pair kit falls back from a silent direct path (tests first)")
	}
	out := runKitPaths(t, "test_pair_paths", []string{"psnr", "psnr_peer", "psnr_pair", "psnr_lockstep"}, 150*time.Second)
	for _, want := range []string{
		"both ways: relay after ",
		"both ways: the outage lasted ",
		"one way: relay after ",
		"one way from the start: relay on both sides while direct worked one way",
		"lockstep: direct cut at frame 150, play resumed on the relay, 600 frames with identical inputs",
		"native pair paths passed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	t.Log(out)
}

// TestCClientRoomPaths runs client/test_room_paths.c: three room-kit members with all six directed links up on direct. The
// host's direct path is cut both ways for 6.5 s and then its sends only; its four links must move to the relay within 5 s while
// the joiners' own link stays direct, datagrams must keep flowing on all six, and the host's links must be back on direct
// within 3 s of the path opening. A member whose direct sends are lost from the start must never report direct on its links.
func TestCClientRoomPaths(t *testing.T) {
	if kitPathsPending {
		t.Skip("expected to fail until the room kit falls back from a silent direct path (tests first)")
	}
	out := runKitPaths(t, "test_room_paths", []string{"psnr", "psnr_peer", "psnr_room"}, 150*time.Second)
	for _, want := range []string{
		"both ways: the host's 4 links on the relay after ",
		"one way: the host's 4 links on the relay after ",
		"one way from the start: member 2's links stayed on the relay while direct worked one way",
		"native room paths passed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	t.Log(out)
}
