#!/bin/sh
# Window behaviour of the desktop shell, on a virtual X display with a window manager. Run it under xvfb-run, with
# xdotool, wmctrl and openbox installed:
#   xvfb-run -a sh scripts/test-shell-window.sh DIR
# DIR holds the built open-net-shell and open-net-app (it adds a copy named open-net-window). It checks that the shell opens one window onto one app, that a
# second shell shares that app and closing it leaves the app running, that closing the first window stops the app
# and the shell, that an app that stops on its own closes its shell, and that open-net-app with no arguments opens the window program beside it. It uses a private HOME and never touches
# the real settings.
set -eu

dir="${1:?usage: test-shell-window.sh DIR}"
dir="$(cd "$dir" && pwd)"
for tool in xdotool wmctrl openbox pgrep; do
	command -v "$tool" >/dev/null 2>&1 || { echo "missing tool: $tool" >&2; exit 2; }
done
[ -x "$dir/open-net-shell" ] && [ -x "$dir/open-net-app" ] || { echo "open-net-shell and open-net-app must be in $dir" >&2; exit 2; }

work="$(mktemp -d)"
chmod 700 "$work"
HOME="$work/home"
XDG_CONFIG_HOME="$HOME/.config"
mkdir -p "$XDG_CONFIG_HOME"
chmod 700 "$HOME" "$XDG_CONFIG_HOME"
export HOME XDG_CONFIG_HOME GDK_BACKEND=x11 WEBKIT_DISABLE_DMABUF_RENDERER=1
unset WAYLAND_DISPLAY

pids=""
cleanup() {
	# shellcheck disable=SC2086
	[ -z "$pids" ] || kill $pids 2>/dev/null || true
	pkill -f "$dir/open-net-app ui" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT INT TERM

fail() { echo "FAIL: $*" >&2; exit 1; }
apps() { pgrep -f "$dir/open-net-app ui" | wc -l | tr -d ' '; }
windows() { xdotool search --name 'open-net' 2>/dev/null | wc -l | tr -d ' '; }
alive() { kill -0 "$1" 2>/dev/null; }
# Closing a window. wmctrl -c asks the window manager to close it, and under xvfb a close sent before the window
# manager has taken (mapped) the window can be lost. So close_window waits until wmctrl -l lists the window before it
# sends the close, and the next wait_for sends the close once more if the process it should end still runs after about
# 5 seconds.
close_pid=""
close_win=""
# listed WINDOW: wmctrl -l lists WINDOW, a window ID (0x...) or, as wmctrl -c matches a name, a title holding it in any case
listed() {
	wmctrl -l 2>/dev/null | awk -v w="$1" '
		BEGIN { w = tolower(w); found = 1 }
		w ~ /^0x/ { if (tolower($1) == w) found = 0; next }
		{ $1 = $2 = $3 = ""; if (index(tolower($0), w)) found = 0 }
		END { exit found }'
}
send_close() {
	case "$close_win" in
	0x*) wmctrl -i -c "$close_win" ;;
	*) wmctrl -c "$close_win" ;;
	esac
}
# close_window PID WINDOW: close WINDOW (an ID, or a name as wmctrl -c takes it) once the window manager lists it; PID is
# the process the close should end
close_window() {
	wait_for "the window manager to list $2" listed "$2"
	close_pid="$1"
	close_win="$2"
	send_close || true
}
# wait_for DESCRIPTION COMMAND...: poll for up to 20 seconds; right after close_window, send the close once more if
# COMMAND still fails after about 5 seconds and the process the close should end is still alive
wait_for() {
	desc="$1"
	shift
	n=0
	while ! "$@"; do
		n=$((n + 1))
		[ "$n" -le 100 ] || fail "timed out waiting for $desc"
		if [ "$n" -eq 25 ] && [ -n "$close_pid" ] && alive "$close_pid"; then
			send_close || true
		fi
		sleep 0.2
	done
	close_pid=""
}
# shell_window PID: the id (0x...) of an open-net window that process PID owns and the window manager manages, as wmctrl -lp
# lists it (the last one if it has several), empty if none yet. Not xdotool search --pid: that also finds the unmapped
# helper windows GTK and WebKit create with the same title, which the window manager never manages, so a close sent to
# one of them does nothing.
shell_window() {
	wmctrl -lp 2>/dev/null | awk -v p="$1" '$3 == p && tolower($0) ~ /open-net/ { id = $1 } END { if (id != "") print id }'
}
has_shell_window() { [ -n "$(shell_window "$1")" ]; }
has_window() { [ "$(windows)" -ge "$1" ]; }
two_windows() { has_window 2; }
one_window() { has_window 1; }
no_app() { [ "$(apps)" -eq 0 ]; }
one_app() { [ "$(apps)" -eq 1 ]; }
shell_gone() { ! alive "$1"; }

openbox >/dev/null 2>&1 &
pids="$!"
sleep 1

echo "1. one shell: one app, one window"
"$dir/open-net-shell" 2>/dev/null &
s1=$!
pids="$pids $s1"
wait_for "the first window" one_window
[ "$(apps)" -eq 1 ] || fail "expected one app, found $(apps)"

echo "2. second shell shares the app"
"$dir/open-net-shell" 2>/dev/null &
s2=$!
pids="$pids $s2"
wait_for "the second window" two_windows
# The second shell starts its own open-net-app, which hands the window to the running app, writes the link and exits.
# The window can appear before that process has exited, so wait for it to go instead of counting at once; a second app
# that keeps running still fails here.
wait_for "the second shell's app to hand over and exit (apps: $(apps))" one_app

echo "3. closing the second window leaves the app and the first shell"
# The window of the second shell itself: the last window the name search lists is not always the second shell's.
wait_for "the second shell's own window" has_shell_window "$s2"
w2="$(shell_window "$s2")"
close_window "$s2" "$w2"
wait_for "the second shell to end" shell_gone "$s2"
sleep 1
[ "$(apps)" -eq 1 ] || fail "closing the second window stopped the app"
alive "$s1" || fail "closing the second window ended the first shell"

echo "4. closing the first window stops the app and the shell"
close_window "$s1" 'open-net'
wait_for "the app to stop" no_app
wait_for "the first shell to end" shell_gone "$s1"

echo "5. an app that stops on its own closes its shell"
"$dir/open-net-shell" 2>/dev/null &
s3=$!
pids="$pids $s3"
wait_for "the app" one_app
wait_for "the window" one_window
pkill -TERM -f "$dir/open-net-app ui"
wait_for "the shell to end" shell_gone "$s3"

echo "6. open-net-app with no arguments opens the window program beside it, and closing the window ends both"
# open-net-app only hands over to a regular file named open-net-window in its own folder.
cp "$dir/open-net-shell" "$dir/open-net-window"
"$dir/open-net-app" >/dev/null 2>&1 &
a1=$!
pids="$pids $a1"
wait_for "the window" one_window
[ "$(apps)" -eq 1 ] || fail "expected one app, found $(apps)"
close_window "$a1" 'open-net'
wait_for "the app to stop" no_app
wait_for "open-net-app to end" shell_gone "$a1"

echo "ok"
