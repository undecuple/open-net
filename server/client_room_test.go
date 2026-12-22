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

// TestCClientRoomCore runs client/test_room_core.c: the room kit's timing helpers with no network. A time stamped after the
// caller read the clock counts as no time passed, never as a wrapped huge value; and each link's pings, on a simulated clock,
// go out when it comes up and 100, 300 and 700 ms later until a round trip is measured, then once a second. Through
// on_datagram, which hellos teach a member's port: the first hello from a new source port is learned only under the member
// it names at that IP, so a member not yet in the roster cannot take another member's entry; a hello from the port the
// server listed comes first; a refusal, another version or another key counts only from the listed port (or the
// relay); a hello from a learned port must name its member, while a relayed one is the member's by user id. A KICKED push
// for the room ends it with E_KICKED and one ROOM_CLOSED event (one for another room changes nothing), server errors map
// to the kit's and every error has its own text.
func TestCClientRoomCore(t *testing.T) {
	cc := nativeCC(t, "client/test_room_core.c")
	exe := filepath.Join(t.TempDir(), "test_room_core")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/test_room_core.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native room core test: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native room core passed") {
		t.Fatalf("native room core: %v (context %v)\n%s", err, ctx.Err(), out)
	}
}

// TestCClientRoomSends runs client/test_room_sends.c: the room kit with a room and members made by hand and every datagram it
// sends recorded instead of sent, with no network. In relay-only mode nothing goes to a member's address (no PUNCH, hello, ping or
// game datagram), a direct hello is ignored, and the probe to the server carries no local address; a member entry whose address
// and port are withheld (zero) gets nothing sent to 0.0.0.0 in any mode and is relayed at once; a datagram of
// PSNR_ROOMKIT_MAX_PAYLOAD bytes goes out whole on both paths and one byte more is refused.
func TestCClientRoomSends(t *testing.T) {
	cc := nativeCC(t, "client/test_room_sends.c")
	exe := filepath.Join(t.TempDir(), "test_room_sends")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/test_room_sends.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native room paths test: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native room paths passed") {
		t.Fatalf("native room paths: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	for _, want := range []string{
		"relay only: no datagram to a member's address, no PUNCH, no local address in the probe",
		"withheld addresses: nothing sent to 0.0.0.0, relayed at once, direct only sends nothing",
		"size: 65489 bytes sent on both paths, one more refused",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// TestCClientRoom runs client/test_room.c: four room-kit handles on threads of one native process, against this in-process
// server with its relay on, in two modes (fallback, which is direct on loopback, and relay only). Per mode it checks that one
// member hosts and three join by the invite code, that all 12 directed links come up on the expected path, that every member
// sends 50 datagrams to each other member and one broadcast and all arrive intact, that a fifth member with another compat
// key is MEMBER_INCOMPATIBLE to the four and linked with none, that a member leaving gives the others MEMBER_LEFT while the
// rest keep working, and that the owner leaving gives OWNER_CHANGED. It also runs the parsing, environment and argument
// checks, and a join to a room that is not there. With kits stepped in turn it checks the server key (psnr_room_config's
// server_key): a joiner with another key or none is refused with PSNR_ROOM_E_INCOMPATIBLE before it takes a seat, by code and by
// ID, a search with another key does not list the room, and the same key joins; and a datagram of PSNR_ROOMKIT_MAX_PAYLOAD
// bytes crosses intact direct and relayed while one byte more is refused. Nothing may remain on the server when the process
// has exited.
func TestCClientRoom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the native room fixture uses POSIX threads")
	}
	cc := cCompiler(t, "client/test_room.c")
	exe := filepath.Join(t.TempDir(), "test_room")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-pthread", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_room.c", "../client/test_room.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native room test: %v\n%s", err, out)
	}
	// The relay is switched on before serving starts, as in TestCClientPair: startRelay sets it afterwards, which races
	// with the native client's HELLO.
	s, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native room passed") {
		t.Fatalf("native room: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	for _, want := range []string{
		"room kit: parsing, environment and argument checks",
		"missing room: the room was not found",
		"server key: another key or none is refused before taking a seat (by code, by ID, in a search); the same key joins",
		"size, direct: 65489 bytes crossed intact both ways, one byte more refused",
		"size, relay: 65489 bytes crossed intact both ways, one byte more refused",
		"fallback: 4 members, 12 links direct",
		"fallback: 50 datagrams to each member and one broadcast, all intact",
		"fallback: the member with another compat key is incompatible to all four and linked with none",
		"fallback: one member left, MEMBER_LEFT reached the others, the rest keep working",
		"fallback: the owner left, OWNER_CHANGED reached the others, the last two keep working",
		"relay only: 4 members, 12 links relay",
		"relay only: 50 datagrams to each member and one broadcast, all intact",
		"relay only: the member with another compat key is incompatible to all four and linked with none",
		"relay only: one member left, MEMBER_LEFT reached the others, the rest keep working",
		"relay only: the owner left, OWNER_CHANGED reached the others, the last two keep working",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Closing a room leaves it, and the process exit closes the rest: nothing may remain on the server.
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		clean := len(s.clients) == 0 && len(s.rooms) == 0
		s.mu.Unlock()
		if clean {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native room clients or rooms remained on the server after the test process exited")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestCClientRoomSnapshot keeps the optional C++ menu example on the same C ABI
// as games. Only this example needs a C++ compiler.
func TestCClientRoomSnapshot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the example test uses POSIX compiler flags")
	}
	cc := nativeCC(t, "client/test_room_snapshot.cpp")
	cxx, err := exec.LookPath("c++")
	if err != nil {
		t.Skip("no C++ compiler for the optional room snapshot example")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	exe := filepath.Join(dir, "test_room_snapshot")
	args := []string{"-std=c++17", "-Wall", "-Wextra", "-pthread", "-I../client", "../client/test_room_snapshot.cpp"}
	for _, src := range []string{"psnr", "psnr_peer", "psnr_room"} {
		obj := filepath.Join(dir, src+".o")
		cmd := exec.CommandContext(ctx, cc, "-std=gnu11", "-c", "../client/"+src+".c", "-o", obj)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compile %s: %v\n%s", src, err, out)
		}
		args = append(args, obj)
	}
	if out, err := exec.CommandContext(ctx, cxx, append(args, "-o", exe)...).CombinedOutput(); err != nil {
		t.Fatalf("build room snapshot test: %v\n%s", err, out)
	}
	_, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "direct snapshot passed") || !strings.Contains(string(out), "relay snapshot passed") {
		t.Fatalf("room snapshot: %v (context %v)\n%s", err, ctx.Err(), out)
	}
}
