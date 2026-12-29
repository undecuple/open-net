package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCClientRoomServerLoss shuts the server down in the middle of a five-player room (client/test_room_server_loss.c): the
// four players linked directly keep the room and their datagrams, the relay-only player's room closes, and players who
// leave afterwards are dropped by the others when their direct path goes silent.
func TestCClientRoomServerLoss(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the native room fixture is POSIX only")
	}
	cc := cCompiler(t, "client/test_room_server_loss.c")
	exe := filepath.Join(t.TempDir(), "test_room_server_loss")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_room.c", "../client/test_room_server_loss.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native room server-loss test: %v\n%s", err, out)
	}
	s, addr := startTCPUDPWith(t, func(s *Server) { s.relay = true })
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, port)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	lines := bufio.NewScanner(stdout)
	linked := false
	for lines.Scan() {
		out.WriteString(lines.Text() + "\n")
		if lines.Text() == "LINKED" {
			linked = true
			break
		}
	}
	if !linked {
		cmd.Wait()
		t.Fatalf("the room never linked:\n%s\n%s", out.String(), stderr.String())
	}
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := s.Shutdown(sctx); err != nil {
		t.Errorf("shutdown: %v", err)
	}
	scancel()
	io.WriteString(stdin, "DOWN\n")
	stdin.Close()
	rest, _ := io.ReadAll(stdout)
	out.Write(rest)
	if err := cmd.Wait(); err != nil || !strings.Contains(out.String(), "room server loss passed") {
		t.Fatalf("native room server loss: %v (context %v)\n%s\n%s", err, ctx.Err(), out.String(), stderr.String())
	}
	for _, want := range []string{
		"before: 5 members, 12 links direct, 8 relayed",
		"server lost: the 4 direct players stay in the room with 12 direct links; the relayed player left them, its room closed",
		"after the loss: 50 datagrams from each direct player to each other one, all arrived",
		"a player left without a server: the other 3 dropped it after its direct path went silent, and kept the room",
		"two players left: they keep the room between them",
		"the last player alone: its room closed with PSNR_ROOM_E_SERVER",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}
