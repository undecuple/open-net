package host

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// ownTempDir makes the temporary directory a fresh one for the rest of the test and returns it.
func ownTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} { // TMPDIR on Unix, the others on Windows
		t.Setenv(name, dir)
	}
	if os.TempDir() != dir {
		t.Fatalf("the temporary directory is %s, not %s", os.TempDir(), dir)
	}
	return dir
}

// requireNothingStarted fails when a failed Start left a child, a status source or a file behind.
func requireNothingStarted(t *testing.T, m *Manager, temp string) {
	t.Helper()
	m.mu.Lock()
	child := m.cmd != nil
	m.mu.Unlock()
	if v := m.View(); child || v.Running || v.Address != "" {
		t.Fatalf("after a failed start: child %v, view %+v", child, v)
	}
	if origin, tokenFile := m.StatusSource(); origin != "" || tokenFile != "" {
		t.Fatalf("a failed start published the status source %q, %q", origin, tokenFile)
	}
	left, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("a failed start left %s in the temporary directory", left[0].Name())
	}
}

// startContext ends a Start that hangs, such as one waiting for a turn that never comes.
func startContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// goneServer is a Manager whose server program was there when the app looked and is gone when it starts.
func goneServer(t *testing.T) *Manager {
	t.Helper()
	path := filepath.Join(t.TempDir(), exeName("open-net-host"))
	if err := os.WriteFile(path, []byte("not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(path)
	if !m.View().Available {
		t.Fatal("the server program was not found")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestStartRefusesBadGameAddress: the game address must be a literal IP and a port from 1 to 65535.
func TestStartRefusesBadGameAddress(t *testing.T) {
	temp, m := ownTempDir(t), goneServer(t)
	defer m.Close()
	ctx := startContext(t)
	for _, address := range []string{"", "127.0.0.1", "127.0.0.1:", ":36100", "localhost:36100", "play.example.org:36100",
		"127.0.0.1:0", "127.0.0.1:-1", "127.0.0.1:65536", "127.0.0.1:game", "::1:36100"} {
		if err := m.Start(ctx, address, false); err == nil || err.Error() != "host address must be a literal IP and port" {
			t.Errorf("%q: %v", address, err)
		}
		requireNothingStarted(t, m, temp)
	}
}

// TestStartWithACancelledContext: nothing is started once the caller has given up.
func TestStartWithACancelledContext(t *testing.T) {
	temp, m := ownTempDir(t), goneServer(t)
	defer m.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 50 { // Start may see it at either of two checks: while it waits its turn, or after
		if err := m.Start(ctx, "127.0.0.1:36100", false); !errors.Is(err, context.Canceled) {
			t.Fatalf("Start: %v, want %v", err, context.Canceled)
		}
		requireNothingStarted(t, m, temp)
	}
}

// TestStartWithoutAServerProgram: a server program that cannot be started is an error that says so, its private folder is
// removed, and the next Start is not blocked by it.
func TestStartWithoutAServerProgram(t *testing.T) {
	temp, m := ownTempDir(t), goneServer(t)
	defer m.Close()
	ctx := startContext(t)
	for range 2 {
		if err := m.Start(ctx, "127.0.0.1:36100", false); err == nil || err.Error() != "server component could not start" {
			t.Fatalf("Start: %v", err)
		}
		requireNothingStarted(t, m, temp)
	}

	missing := New(filepath.Join(t.TempDir(), exeName("open-net-host")))
	defer missing.Close()
	if missing.View().Available {
		t.Fatal("a missing server program counts as available")
	}
	if err := missing.Start(ctx, "127.0.0.1:36100", false); err == nil || err.Error() != "host unavailable, already running or closed" {
		t.Fatalf("Start with no server program: %v", err)
	}
	requireNothingStarted(t, missing, temp)
}

// TestNewFindsTheServerBesideTheApp: with no path given, New takes open-net-host from the app's own folder, or open-net, its
// name in older packages, when only that is there.
func TestNewFindsTheServerBesideTheApp(t *testing.T) {
	self, err := os.ReadFile(selfBinary(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		beside []string
		want   string
	}{
		{"both", []string{"open-net-host", "open-net"}, exeName("open-net-host") + " true"},
		{"new name", []string{"open-net-host"}, exeName("open-net-host") + " true"},
		{"old name", []string{"open-net"}, exeName("open-net") + " true"},
		{"neither", nil, exeName("open-net") + " false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			app := filepath.Join(dir, exeName("app"))
			if err := os.WriteFile(app, self, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.beside {
				if err := os.WriteFile(filepath.Join(dir, exeName(name)), []byte("server"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(app)
			cmd.Env = append(os.Environ(), "HOSTTEST_PRINT_BINARY=1")
			out, err := cmd.Output()
			if err != nil || string(out) != tc.want {
				t.Fatalf("New chose %q (%v), want %q", out, err, tc.want)
			}
		})
	}
}
