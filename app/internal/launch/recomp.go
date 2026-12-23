package launch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const flatpakID = "com.recomplauncher.RecompLauncher"

var (
	launcherName = regexp.MustCompile("(?i)^recomp[-_ ]?launcher([._ -].*)?$")
	catalogID    = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]{0,79}$")
)

// RecompService matches the two exact presets written by the game editor.
// Custom commands and unrelated --play programs must never get a quit command.
func RecompService(program string, args []string) string {
	if runtime.GOOS != "linux" {
		return ""
	}
	base := filepath.Base(program)
	id := "com.recomplauncher.app"
	if base == "flatpak" && len(args) == 4 && args[0] == "run" && args[1] == flatpakID {
		id, args = flatpakID, args[2:]
	} else if !launcherName.MatchString(base) {
		return ""
	}
	if len(args) != 2 || args[0] != "--play" || !catalogID.MatchString(args[1]) {
		return ""
	}
	return id + ".SingleInstance"
}

// The system's dbus-send, never a program from the game's directory or PATH. Tests replace the list.
var dbusSend = []string{"/usr/bin/dbus-send", "/run/current-system/sw/bin/dbus-send", "/bin/dbus-send"}

// LauncherOwner asks the login session about one Tauri single-instance name.
// Do not start a session bus, enumerate other applications or inspect processes.
func LauncherOwner(ctx context.Context, service string) (string, error) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" || !filepath.IsAbs(dir) {
			return "", nil
		}
		if _, err := os.Stat(filepath.Join(dir, "bus")); errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for _, path := range dbusSend {
		cmd := exec.CommandContext(ctx, path, "--session", "--print-reply=literal", "--reply-timeout=1200",
			"--dest=org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.GetNameOwner", "string:"+service)
		closeInherited()
		out, err := cmd.CombinedOutput()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		owner := strings.TrimSpace(string(out))
		if err == nil && strings.HasPrefix(owner, ":") {
			return owner, nil
		}
		if err != nil && strings.Contains(owner, "org.freedesktop.DBus.Error.NameHasNoOwner") {
			return "", nil
		}
		return "", errors.New("Could not check the desktop session for RecompLauncher. Check your session bus and try again")
	}
	return "", errors.New("Install dbus-send to check whether RecompLauncher is running on this desktop")
}
