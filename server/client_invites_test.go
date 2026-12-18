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

// TestCClientInvites builds client/test_invites.c and runs it against a live server: the INVITE decoder, then SEND_INVITE
// through psnr_send_invite, the push, the join of an invite-only room by id, and the refusals. DRAFT with the invites carrier.
func TestCClientInvites(t *testing.T) {
	cc := ""
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		t.Skip("no C compiler on PATH; client/test_invites.c not run")
	}
	exe := filepath.Join(t.TempDir(), "test_invites")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", "-I../client", "../client/psnr.c", "../client/test_invites.c", "-o", exe}
	if runtime.GOOS == "windows" {
		args = append(args, "-lws2_32")
	}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build invites client: %v\n%s", err, out)
	}

	_, addr := startTCPUDP(t)
	_, port, _ := net.SplitHostPort(addr)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "invites test passed") {
		t.Fatalf("test_invites: %v\n%s", err, out)
	}
}
