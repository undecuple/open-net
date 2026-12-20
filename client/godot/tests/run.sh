#!/usr/bin/env bash
# SPDX-License-Identifier: MIT (see LICENSE)
# Builds the open-net GDExtension and runs its headless tests against servers built from this checkout, on loopback only.
#
# usage: client/godot/tests/run.sh [--no-build]        from anywhere in the repository
#
# Needs godot (4.3 or later; GODOT=/path/to/godot to choose one), scons, a C and C++ compiler, Go and python3 on PATH,
# and godot-cpp fetched (client/godot/fetch-godot-cpp.sh). On NixOS:
#
#   nix shell nixpkgs#godot_4 nixpkgs#scons -c client/godot/tests/run.sh
#
# What it runs, each Godot process under a time limit:
#   lobby    two OpenNetClients in one process (test_lobby.gd) against `open-net dev`
#   signin   test_signin.gd against a server with -require-pass connect and throwaway keys (tests/passgen)
#   direct   two processes, a room kit host and a joiner (test_room_peer.gd), 100 datagrams each way on the direct path
#   relay    the same with the kit's relay-only setting: the path must be the relay
#   errors   test_errors.gd: a wrong code, no server, a silent server, a server stopped mid-session, oversize datagrams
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
mkdir -p "$work"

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
mkdir -p "$work/pass"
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
    mkdir -p "$dir"
    godot_run "$dir/host.log" test_room_peer.gd host "$dev" "$dir" "$1" "$2" &
    host=$!
    godot_run "$dir/join.log" test_room_peer.gd join "$dev" "$dir" "$1" "$2"
    join=$?
    wait "$host"
    host_rc=$?
    record "$2 (host)" "$host_rc"
    record "$2 (joiner)" "$join"
done

start_server doomed "$work/doomed-server.log" dev -port "$(free_port)"
doomed_pid=$last_pid
mkdir -p "$work/errors"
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
set -e

printf '%s\n' "${results[@]}"
if [ "$failed" -ne 0 ]; then
    echo "logs: $work"
    exit 1
fi
if [ -z "${GODOT_TEST_WORK:-}" ]; then rm -rf "$work"; fi
echo "all passed"
