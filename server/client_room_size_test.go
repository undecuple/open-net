package main

import (
	"context"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCClientRoomSize runs client/test_room_size.c: rooms of 10 and of 16 room-kit members (PSNR_ROOMKIT_MAX_MEMBERS) on
// threads of one native process, against this in-process server with its relay on. Per case: one hosts an invite-only room
// of exactly that size and the rest join by its code; every directed link comes up (direct on loopback in fallback mode,
// relay in relay-only mode); one more player is refused with ROOM_FULL; a datagram from each member reaches every other
// member, and a broadcast from each reaches all; a member leaves and the rest keep every link and exchange again. It logs
// the join and link times and the server's relay and drop counts. Nothing may remain on the server when the process has
// exited. In the lowered case the host asks for 16 and the server, with -max-room-members 6, makes a room of 6: every member
// reads 6 from psnr_room_max_members (ROOM_JOINED's max) and a seventh is refused as full.
//
// Every member here sends from 127.0.0.1, so in the relay case all 16 share the server's default per-address limit
// (-max-udp-rate, 1000 datagrams a second), as players behind one router do: the kit's own relayed traffic in a full room is
// about 480 a second at idle (docs/room-kit.md, "Cost per member"), and the test's datagrams are paced. A drop over the
// limit only delays a link or a datagram, which the kit and the test both repeat.
func TestCClientRoomSize(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the native room fixture uses POSIX threads")
	}
	cc := nativeCC(t, "client/test_room_size.c")
	exe := filepath.Join(t.TempDir(), "test_room_size")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-pthread", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_room.c", "../client/test_room_size.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native room size test: %v\n%s", err, out)
	}
	for _, tc := range []struct {
		n, ask int // ask > n: the host asks for ask and the server's -max-room-members n lowers it
		mode   string
	}{
		{10, 10, "fallback"},
		{16, 16, "fallback"},
		{16, 16, "relay"},
		{6, 16, "fallback"},
	} {
		name := strconv.Itoa(tc.n) + "-" + tc.mode
		if tc.ask != tc.n {
			name = strconv.Itoa(tc.ask) + "-lowered-to-" + name
		}
		t.Run(name, func(t *testing.T) {
			runRoomSize(t, exe, tc.n, tc.ask, tc.mode)
		})
	}
}

func runRoomSize(t *testing.T, exe string, n, ask int, mode string) {
	// The relay is switched on before serving starts, as in TestCClientRoom. The room cap is the server's -max-room-members.
	s, addr := startTCPUDPWith(t, func(s *Server) {
		s.relay = true
		if ask != n {
			s.maxRoomMembers = n
		}
	})
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port, strconv.Itoa(n), mode, strconv.Itoa(ask)).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native room size passed") {
		t.Fatalf("native room size: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	label, path := "fallback", "direct"
	if mode == "relay" {
		label, path = "relay only", "relay"
	}
	for _, want := range []string{
		label + ": the host asked for " + strconv.Itoa(ask) + ", every member read the room's capacity " + strconv.Itoa(n),
		label + ": " + strconv.Itoa(n) + " members, " + strconv.Itoa(n*(n-1)) + " links " + path + ";",
		label + ": player " + strconv.Itoa(n+1) + " refused: the room is full; nobody saw it join",
		label + ": every member's datagram reached each other member, and every broadcast all " + strconv.Itoa(n-1) + " others, intact",
		label + ": one member left, MEMBER_LEFT reached the other " + strconv.Itoa(n-1) + ", their " + strconv.Itoa((n-1)*(n-2)) + " links stayed " + path,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.Contains(line, " ms") {
			t.Log(line)
		}
	}
	t.Logf("server: %d datagrams relayed; dropped: %d over the per-address rate, %d over a relay rate, %d write errors",
		s.relayedDatagrams.Load(), s.udpDrops.rateLimit.Load(), s.udpDrops.relayRate.Load(), s.udpDrops.writeError.Load())
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		clean := len(s.clients) == 0 && len(s.rooms) == 0
		s.mu.Unlock()
		if clean {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native room size: clients or rooms remained on the server after the test process exited")
		}
		time.Sleep(time.Millisecond)
	}
}
