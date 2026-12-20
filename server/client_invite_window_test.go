package main

import (
	"context"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCClientInviteWindow runs client/test_invite_window.c, an expected failure kept strict: an invite-only host of either kit
// creates its room public and makes it invite-only with a second request, and a third client that searches between the two
// finds the room and joins it by ID (the host then fails with E_REFUSED rather than admit it). Closing the window needs the
// room created invite-only, behind a server capability bit (docs/pair-kit.md and docs/room-kit.md, "Known limits"). The test
// passes while the window is open and fails once it is closed, so that it is then turned into a plain check.
func TestCClientInviteWindow(t *testing.T) {
	cc := nativeCC(t, "client/test_invite_window.c")
	exe := filepath.Join(t.TempDir(), "test_invite_window")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c",
		"../client/psnr_room.c", "../client/test_invite_window.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build invite window test: %v\n%s", err, out)
	}
	_, addr := startTCPUDP(t)
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	out := string(raw)
	if err != nil || !strings.Contains(out, "native invite window done") {
		t.Fatalf("invite window: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	for _, kit := range []string{"pair kit", "room kit"} {
		switch {
		case strings.Contains(out, kit+": invite window open"):
			t.Logf("expected failure (known limit): %s", kit)
		case strings.Contains(out, kit+": invite window closed"):
			t.Errorf("%s: the invite window is closed now: make TestCClientInviteWindow a plain check and update \"Known limits\"", kit)
		default:
			t.Errorf("%s: no result in the output:\n%s", kit, out)
		}
	}
	t.Log(out)
}
