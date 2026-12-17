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

// TestCClientMatching2 builds client/test_matching2.c and runs it against a live server: the decoders for MEMBER_DATA,
// ROOMS_EXTERNAL and USERS, then SET_MEMBER_DATA, GET_ROOMS_EXTERNAL and GET_USERS through psnr_call.
func TestCClientMatching2(t *testing.T) {
	cc := ""
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		t.Skip("no C compiler on PATH; client/test_matching2.c not run")
	}
	exe := filepath.Join(t.TempDir(), "test_matching2")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", "-I../client", "../client/psnr.c", "../client/test_matching2.c", "-o", exe}
	if runtime.GOOS == "windows" {
		args = append(args, "-lws2_32")
	}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build matching2 client: %v\n%s", err, out)
	}

	_, addr := startTCPUDP(t)
	_, port, _ := net.SplitHostPort(addr)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "matching2 test passed") {
		t.Fatalf("test_matching2: %v\n%s", err, out)
	}
}
