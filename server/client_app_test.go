package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCClientApp builds client/test_app.c with client/psnr_app.c and runs it. It needs no server: the test forks a fake
// desktop app that checks each 48-byte request byte for byte and answers with a scripted frame. It covers the grant file
// (what is accepted, and each way a file can be wrong) and the unlock and status calls (each status, each malformed
// frame, a silent app, an app that never closes, nothing listening).
func TestCClientApp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("client/test_app.c uses fork, mkfifo and symlink")
	}
	cc := ""
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		t.Skip("no C compiler on PATH; client/test_app.c not run")
	}
	exe := filepath.Join(t.TempDir(), "test_app")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", "-I../client", "../client/psnr_app.c", "../client/test_app.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build app sdk test: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(cmd.Environ(), "TMPDIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "app sdk test passed") {
		t.Fatalf("test_app: %v\n%s", err, out)
	}
}
