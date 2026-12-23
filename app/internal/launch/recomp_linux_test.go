package launch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecompLauncherPresets(t *testing.T) {
	const native = "com.recomplauncher.app.SingleInstance"
	for _, tc := range []struct {
		path    string
		args    []string
		service string
	}{
		{"/games/RecompLauncher.AppImage", []string{"--play", "demo"}, native},
		{"/games/recomp-launcher", []string{"--play", "demo-2"}, native},
		{"/usr/bin/flatpak", []string{"run", flatpakID, "--play", "demo"}, flatpakID + ".SingleInstance"},
		{"/games/game", []string{"--play", "demo"}, ""},
		{"/games/recomplauncher", []string{"--play", "--quit"}, ""},
		{"/games/recomplauncher", []string{"--play", "demo", "other"}, ""},
		{"/games/recomplauncher", []string{"--play", "path/demo"}, ""},
		{"/games/recomplauncher", nil, ""},
		{"/usr/bin/flatpak", []string{"run", "another.id", "--play", "demo"}, ""},
	} {
		if got := RecompService(tc.path, tc.args); got != tc.service {
			t.Fatalf("%s %v: %q", tc.path, tc.args, got)
		}
	}
}

func TestLauncherWithoutDesktopSession(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if owner, err := LauncherOwner(context.Background(), "com.recomplauncher.app.SingleInstance"); owner != "" || err != nil {
		t.Fatalf("no desktop: %q %v", owner, err)
	}
}

// fakeDBusSend writes a dbus-send that notes its arguments in args.txt beside it and then runs script.
func fakeDBusSend(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dbus-send")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"${0%/*}/args.txt\"\n" + script + "\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// useDBusSend makes paths the places LauncherOwner looks for dbus-send, on a desktop with a session bus.
func useDBusSend(t *testing.T, paths ...string) {
	t.Helper()
	old := dbusSend
	t.Cleanup(func() { dbusSend = old })
	dbusSend = paths
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/bus")
}

// TestLauncherOwnerAnswers: only a reply that names an owner, or the bus's own "no owner" error, is an answer. Anything else
// is an error, never "not running": the app would then start the game without offering to restart RecompLauncher.
func TestLauncherOwnerAnswers(t *testing.T) {
	const service = "com.recomplauncher.app.SingleInstance"
	for _, tc := range []struct {
		name, script, owner, err string
	}{
		{"running", "echo '   :1.42'", ":1.42", ""},
		{"not running", "echo 'Error org.freedesktop.DBus.Error.NameHasNoOwner: Could not get owner of name' >&2; exit 1", "", ""},
		{"another error", "echo 'Error org.freedesktop.DBus.Error.NoReply: no reply' >&2; exit 1", "", "Could not check the desktop session"},
		{"an owner but a failure", "echo ':1.42'; exit 1", "", "Could not check the desktop session"},
		{"no owner in the reply", "echo 'hello'", "", "Could not check the desktop session"},
		{"an empty reply", "exit 0", "", "Could not check the desktop session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := fakeDBusSend(t, tc.script)
			useDBusSend(t, path)
			owner, err := LauncherOwner(context.Background(), service)
			if owner != tc.owner || (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("owner %q, error %v; want %q, %q", owner, err, tc.owner, tc.err)
			}
			args, err := os.ReadFile(filepath.Join(filepath.Dir(path), "args.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if got := string(args); !strings.HasPrefix(got, "--session\n") || !strings.HasSuffix(got, "org.freedesktop.DBus.GetNameOwner\nstring:"+service+"\n") {
				t.Fatalf("dbus-send was asked:\n%s", got)
			}
		})
	}
}

// TestLauncherOwnerFindsDBusSend: the first place that has dbus-send is used, one that is only on PATH is not, and with none
// the error says what to install.
func TestLauncherOwnerFindsDBusSend(t *testing.T) {
	const service = "com.recomplauncher.app.SingleInstance"
	missing := filepath.Join(t.TempDir(), "dbus-send")
	first, second := fakeDBusSend(t, "echo :1.1"), fakeDBusSend(t, "echo :1.2")
	useDBusSend(t, missing, first, second)
	if owner, err := LauncherOwner(context.Background(), service); owner != ":1.1" || err != nil {
		t.Fatalf("first of two: %q, %v", owner, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(second), "args.txt")); !os.IsNotExist(err) {
		t.Fatalf("the second dbus-send ran too: %v", err)
	}

	t.Setenv("PATH", filepath.Dir(second)+":"+os.Getenv("PATH"))
	useDBusSend(t, missing)
	owner, err := LauncherOwner(context.Background(), service)
	if owner != "" || err == nil || !strings.Contains(err.Error(), "Install dbus-send") {
		t.Fatalf("none installed: %q, %v", owner, err)
	}
}

// TestLauncherOwnerUsesTheRuntimeBus: with no DBUS_SESSION_BUS_ADDRESS, a bus in XDG_RUNTIME_DIR is still asked.
func TestLauncherOwnerUsesTheRuntimeBus(t *testing.T) {
	useDBusSend(t, fakeDBusSend(t, "echo :1.7"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bus"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if owner, err := LauncherOwner(context.Background(), "com.recomplauncher.app.SingleInstance"); owner != ":1.7" || err != nil {
		t.Fatalf("%q, %v", owner, err)
	}
}
