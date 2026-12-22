#!/usr/bin/env bash
# SPDX-License-Identifier: MIT (see LICENSE)
# Builds the open-net GDExtension and runs its headless tests against servers built from this checkout, on loopback only.
#
# usage: client/godot/tests/run.sh [--no-build]        from anywhere in the repository
#
# Needs godot (4.3 or later; GODOT=/path/to/godot to choose one), scons, a C and C++ compiler, make, Go and python3 on PATH,
# and godot-cpp fetched (client/godot/fetch-godot-cpp.sh). On NixOS:
#
#   nix shell nixpkgs#godot_4 nixpkgs#scons -c client/godot/tests/run.sh
#
# What it runs, each Godot process under a time limit:
#   lobby    two OpenNetClients in one process (test_lobby.gd) against `open-net dev`
#   signin   test_signin.gd against a server with -require-pass connect and throwaway keys (tests/passgen)
#   direct   two processes, a room kit host and a joiner (test_room_peer.gd), 100 datagrams each way on the direct path
#   relay    the same with the kit's relay-only setting: the path must be the relay
#   rollback two processes, OpenNetLockstep in rollback mode (test_lockstep_rollback.gd): a tiny deterministic game for 330
#            frames at 60 Hz whose first 300 confirmed frames must be identical on both sides, with rollbacks
#   failover two processes in a room-kit room with relay = fallback (test_failover.gd), the host under LD_PRELOAD of
#            client/tools/pathcut's libpathcut.so: cutting its direct UDP both ways, then not, then one way must move both
#            links to the relay and back while datagrams keep flowing; skipped off Linux or when the library does not build
#   errors   test_errors.gd: a wrong code, no server, a silent server, a server stopped mid-session, oversize datagrams
#   offline  test_offline.gd: the classes instanced and polled with online off fire nothing and open no socket
#            (counted in /proc/<pid>/fd against Godot without the extension); parse_server, DEFAULT_PORT, public_host
# It prints one line per test and exits 1 if any failed. Logs stay in the work folder (GODOT_TEST_WORK, or a new
# temporary folder) for a failure; it is removed when everything passed. (Not OPEN_NET_ names: `open-net dev`
# refuses to start when one is in the environment.)
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)     # client/godot
repo=$(cd "$here/../.." && pwd)
GODOT=${GODOT:-godot}
SCONS=${SCONS:-scons}
LIMIT=${GODOT_TEST_LIMIT:-120}           # seconds per Godot process
work=${GODOT_TEST_WORK:-$(mktemp -d "${TMPDIR:-/tmp}/open-net-godot.XXXXXX")}
mkdir -p -- "$work"
work=$(cd -- "$work" && pwd -P)     # absolute, with no symlinks or "..", so fresh can compare paths
case "$work" in
/?*) ;;
*) echo "run.sh: unusable work folder '$work'" >&2; exit 2 ;;
esac

# The tests hand over through files in their own folder (a room code, "ready", "-done" and "host-end" markers). In a
# reused GODOT_TEST_WORK such a file from an earlier run would be read as this run's, so each test's folder starts empty.
# fresh empties only a folder directly inside the work folder: the work folder must be an absolute path other than /,
# the argument must have no "." or ".." component, and its parent, resolved, must be the work folder.
fresh() {
    local parent
    case "$work" in
    /?*) ;;
    *) echo "run.sh: not emptying $1: the work folder '$work' is not an absolute path other than /" >&2; exit 2 ;;
    esac
    case "/$1/" in
    */../*|*/./*) echo "run.sh: not emptying $1: it has a . or .. component" >&2; exit 2 ;;
    esac
    case "$1" in
    "$work"/?*) ;;
    *) echo "run.sh: not emptying $1: it is not inside $work" >&2; exit 2 ;;
    esac
    parent=$(cd -- "${1%/*}" 2>/dev/null && pwd -P) || parent=
    if [ "$parent" != "$work" ]; then
        echo "run.sh: not emptying $1: it is not directly inside $work" >&2
        exit 2
    fi
    rm -rf -- "$1"
    mkdir -p -- "$1"
}

pids=()
last_pid=
cleanup() {
    local p
    for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
    for p in "${pids[@]}"; do wait "$p" 2>/dev/null || true; done
}
trap cleanup EXIT

if [ "${1:-}" != "--no-build" ]; then
    (cd "$here" && "$SCONS" -j"${JOBS:-4}" -Q)
fi
(cd "$repo" && go build -o "$work/open-net" ./server)
fresh "$work/pass"
(cd "$repo" && go run ./client/godot/tests/passgen "$work/pass")

# Godot loads an extension listed in .godot/extension_list.cfg. The editor writes that file when it imports a project;
# writing it here avoids running the editor at all.
mkdir -p "$here/tests/.godot"
echo "res://addons/open_net/open_net.gdextension" > "$here/tests/.godot/extension_list.cfg"
# Keep Godot's user data, logs and caches inside the work folder.
export XDG_DATA_HOME="$work/xdg/data" XDG_CONFIG_HOME="$work/xdg/config" XDG_CACHE_HOME="$work/xdg/cache"

free_port() {
    python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'
}

# start_server <variable> <log> <args...>: starts the server in the background (its PID in last_pid) and sets the
# variable to the port it took, read from its log. Not run in a subshell, so the PID stays in pids for cleanup.
start_server() {
    local var=$1 log=$2
    shift 2
    "$work/open-net" "$@" > "$log" 2>&1 &
    last_pid=$!
    pids+=("$last_pid")
    local i port
    for i in $(seq 1 100); do
        port=$(grep -o 'clients=127\.0\.0\.1:[0-9]*' "$log" 2>/dev/null | head -n 1 | cut -d: -f2 || true)
        if [ -n "$port" ]; then printf -v "$var" '%s' "$port"; return 0; fi
        sleep 0.1
    done
    echo "server did not start; see $log" >&2
    return 1
}

godot_run() {   # godot_run <log> <script> <args...>
    local log=$1 script=$2
    shift 2
    timeout "$LIMIT" "$GODOT" --headless --path "$here/tests" --script "res://$script" -- "$@" > "$log" 2>&1
}

results=()
failed=0
record() {   # record <name> <status>
    if [ "$2" -eq 0 ]; then results+=("PASS  $1"); else results+=("FAIL  $1 (exit $2)"); failed=1; fi
}
skip() {     # skip <name> <reason>
    results+=("SKIP  $1 ($2)")
}

start_server dev "$work/dev.log" dev -port "$(free_port)"

set +e
godot_run "$work/lobby.log" test_lobby.gd "$dev"
record lobby $?

start_server signin "$work/signin-server.log" -addr "127.0.0.1:$(free_port)" -dev-titles -pass-key-file "$work/pass/keys" \
    -pass-issuer login.test -pass-audience server.test -require-pass connect -pass-max-conns-per-sub 0
godot_run "$work/signin.log" test_signin.gd "$signin" "$work/pass/good" "$work/pass/bad"
record signin $?

for mode in "fallback direct" "only relay"; do
    set -- $mode
    dir="$work/room-$2"
    fresh "$dir"
    godot_run "$dir/host.log" test_room_peer.gd host "$dev" "$dir" "$1" "$2" &
    host=$!
    godot_run "$dir/join.log" test_room_peer.gd join "$dev" "$dir" "$1" "$2"
    join=$?
    wait "$host"
    host_rc=$?
    record "$2 (host)" "$host_rc"
    record "$2 (joiner)" "$join"
done

dir="$work/rollback"
fresh "$dir"
godot_run "$dir/host.log" test_lockstep_rollback.gd host "$dev" "$dir" &
host=$!
godot_run "$dir/join.log" test_lockstep_rollback.gd join "$dev" "$dir"
join=$?
wait "$host"
host_rc=$?
record "rollback (host)" "$host_rc"
record "rollback (joiner)" "$join"

# The host runs under libpathcut.so, built here from client/tools/pathcut (test-only, never part of the extension). Only
# Godot gets the preload (through env), not timeout. The library prints its dropped counts at exit: both must be above 0.
dir="$work/failover"
fresh "$dir"
if [ "$(uname -s)" != Linux ]; then
    skip failover "pathcut needs Linux"
elif ! make -s -C "$repo/client/tools/pathcut" LIB="$work/libpathcut.so" > "$dir/build.log" 2>&1; then
    skip failover "libpathcut.so did not build: $(tail -n 1 "$dir/build.log")"
else
    timeout "$LIMIT" env PATHCUT_SERVER_PORT="$dev" PATHCUT_CONTROL="$dir/control" LD_PRELOAD="$work/libpathcut.so" \
        "$GODOT" --headless --path "$here/tests" --script res://test_failover.gd -- host "$dev" "$dir" "$dir/control" \
        > "$dir/host.log" 2>&1 &
    host=$!
    godot_run "$dir/join.log" test_failover.gd join "$dev" "$dir"
    join=$?
    wait "$host"
    host_rc=$?
    record "failover (host)" "$host_rc"
    record "failover (joiner)" "$join"
    cuts=$(grep -o 'pathcut: dropped out=[0-9]* in=[0-9]*' "$dir/host.log" | tail -n 1)
    case "$cuts" in
    ""|*"out=0 "*|*"in=0") record "failover (no datagrams cut: ${cuts:-no pathcut line})" 1 ;;
    *) record "failover (${cuts#pathcut: })" 0 ;;
    esac
fi

start_server doomed "$work/doomed-server.log" dev -port "$(free_port)"
doomed_pid=$last_pid
fresh "$work/errors"
godot_run "$work/errors.log" test_errors.gd "$dev" "$(free_port)" "$doomed" "$work/errors" &
errors=$!
for i in $(seq 1 300); do
    [ -f "$work/errors/ready" ] && break
    kill -0 "$errors" 2>/dev/null || break
    sleep 0.1
done
kill "$doomed_pid" 2>/dev/null
wait "$errors"
record errors $?

# offline: online off must mean no network. test_offline.gd instances and polls the classes without a connect; three
# processes report their PIDs and wait while this counts the sockets in /proc/<pid>/fd: Godot without the extension,
# Godot with it loaded but the classes untouched, and with the classes in use. All three counts must match. Off Linux
# (no /proc) only the checks inside the script run.
dir="$work/offline"
fresh "$dir"
mkdir -p "$dir/noext"
if [ ! -d /proc/self/fd ]; then
    godot_run "$dir/classes.log" test_offline.gd classes -
    record "offline (sockets not counted: no /proc)" $?
else
    cp "$here/tests/project.godot" "$here/tests/test_offline.gd" "$dir/noext/"
    offline_counts=()
    for run in "noext $dir/noext" "bare $here/tests" "classes $here/tests"; do
        set -- $run
        timeout "$LIMIT" "$GODOT" --headless --path "$2" --script res://test_offline.gd -- "$1" "$dir/$1" > "$dir/$1.log" 2>&1 &
        runner=$!
        for i in $(seq 1 300); do
            [ -s "$dir/$1.pid" ] && break
            kill -0 "$runner" 2>/dev/null || break
            sleep 0.1
        done
        n=none
        pid=$(cat "$dir/$1.pid" 2>/dev/null || true)
        if [ -n "$pid" ] && [ -d "/proc/$pid/fd" ]; then
            n=0
            for fd in "/proc/$pid/fd"/*; do
                case "$(readlink "$fd" 2>/dev/null)" in socket:*) n=$((n + 1)) ;; esac
            done
        fi
        touch "$dir/$1.done"
        wait "$runner"
        record "offline $1" $?
        offline_counts+=("$n")
    done
    set -- "${offline_counts[@]}"
    if [ "$1" != none ] && [ "$1" = "$2" ] && [ "$1" = "$3" ]; then
        record "offline sockets (without the extension $1, loaded $2, classes in use $3)" 0
    else
        record "offline sockets (without the extension $1, loaded $2, classes in use $3: must match)" 1
    fi
fi
set -e

printf '%s\n' "${results[@]}"
if [ "$failed" -ne 0 ]; then
    echo "logs: $work"
    exit 1
fi
if [ -z "${GODOT_TEST_WORK:-}" ]; then rm -rf "$work"; fi
echo "all passed"
