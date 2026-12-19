package launch

import (
	"context"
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
