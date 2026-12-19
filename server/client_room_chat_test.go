package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// TestCClientRoomChat drives the two terminals in the room kit walkthrough.
// Only match output from the receiving process. Never log the disposable code.
func TestCClientRoomChat(t *testing.T) {
	cc := nativeCC(t, "client/examples/pair/room_chat.c")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	exe := filepath.Join(t.TempDir(), "room_chat")
	build := exec.CommandContext(ctx, cc, "-std=c11", "-Wall", "-Wextra", "-pedantic", "-D_POSIX_C_SOURCE=200112L",
		"-I../..", "room_chat.c", "../../psnr.c", "../../psnr_peer.c", "../../psnr_room.c", "-o", exe)
	build.Dir = "../client/examples/pair"
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build room_chat: %v\n%s", err, out)
	}

	s, addr := startTCPUDP(t)
	type terminal struct {
		cmd   *exec.Cmd
		in    io.WriteCloser
		lines *bufio.Scanner
		name  string
	}
	start := func(args ...string) *terminal {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = []string{"PSNR_SERVER=" + addr, "PSNR_PAIR_RELAY=direct"}
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				cmd.Process.Kill()
				cmd.Wait()
			}
		})
		return &terminal{cmd, in, bufio.NewScanner(out), fmt.Sprintf("chat%d", cmd.Process.Pid%100000)}
	}
	expect := func(p *terminal, pattern string) []string {
		t.Helper()
		re := regexp.MustCompile("^" + pattern + "$")
		for p.lines.Scan() {
			if match := re.FindStringSubmatch(p.lines.Text()); match != nil {
				return match
			}
		}
		t.Fatalf("room_chat %s missing %q (scan %v, context %v)", p.cmd.Args[1], pattern, p.lines.Err(), ctx.Err())
		return nil
	}
	send := func(p *terminal, line string) {
		t.Helper()
		if _, err := fmt.Fprintln(p.in, line); err != nil {
			t.Fatal(err)
		}
	}
	quit := func(p *terminal) {
		t.Helper()
		if err := p.in.Close(); err != nil {
			t.Fatal(err)
		}
		for p.lines.Scan() {
		}
		if err := p.lines.Err(); err != nil {
			t.Fatal(err)
		}
		if err := p.cmd.Wait(); err != nil {
			t.Fatalf("room_chat %s on EOF: %v", p.cmd.Args[1], err)
		}
	}

	host := start("host")
	fields := expect(host, `room code ([A-Z0-9]{8}) - run: room_chat join ([A-Z0-9]{8})`)
	s.mu.Lock()
	issued := s.byCode[fields[1]] != nil
	s.mu.Unlock()
	if !issued || fields[1] != fields[2] {
		t.Fatal("host did not display the issued invite consistently")
	}
	guest := start("join", fields[1])
	expect(host, `\* `+guest.name+` linked \(direct\)`)
	expect(guest, `\* `+host.name+` linked \(direct\)`)
	send(host, "/who")
	expect(host, `  `+guest.name+` +direct +(-1|[0-9]+) ms`)
	send(guest, "/who")
	expect(guest, `  `+host.name+` +direct +(-1|[0-9]+) ms  \(owner\)`)
	send(host, "alpha-17")
	expect(guest, `\[direct, (-1|[0-9]+) ms\] `+host.name+`: alpha-17`)
	send(guest, "bravo-28")
	expect(host, `\[direct, (-1|[0-9]+) ms\] `+guest.name+`: bravo-28`)
	quit(guest)
	expect(host, `\* `+guest.name+` left`)
	send(host, "/who")
	expect(host, "  nobody else is here yet")
	quit(host)
}
