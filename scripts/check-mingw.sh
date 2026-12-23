#!/usr/bin/env bash
# Cross-compile the C client for Windows with MinGW-w64 and, if Wine is available, run its tests.
#
# usage: scripts/check-mingw.sh            from the repository root
#
# Needs x86_64-w64-mingw32-gcc on PATH. Wine (`wine` on PATH, or WINE=/path/to/wine) is optional: without it the script
# builds and says that nothing was run. On NixOS, from a shell that has Go and a C compiler:
#
#   nix shell nixpkgs#pkgsCross.mingwW64.stdenv.cc nixpkgs#wineWow64Packages.stable -c scripts/check-mingw.sh
#
# MINGW_LDFLAGS adds linker flags. The nixpkgs toolchain links libmcfgthread, which a static link needs on the library path;
# if a trial link fails and MINGW_LDFLAGS is not set, the script asks nix for that library
# (nixpkgs#pkgsCross.mingwW64.windows.mcfgthreads) and adds its -L itself, so the command above is all that is needed.
#
# What it does:
#   1. compiles psnr.c, psnr_app.c, psnr_peer.c, psnr_pair.c, psnr_lockstep.c and psnr_room.c with -Wall -Wextra -Werror at
#      -O0, -O1, -O2, -O3 and -Os, and the single header (strict c99) at -O0 and -O2;
#   2. links every test that does not use POSIX-only calls (fork, pthreads, mmap, sys/wait.h) into a static .exe;
#   3. with Wine: runs the tests that need no server, then the ones that talk to a loopback server (a Linux build of
#      ./server on 127.0.0.1): test_psnr, test_invites and test_matching2.
# Not covered, and why: the other tests are POSIX harnesses (fork, pthreads, mmap) or need a server that the Go test
# builds in process with special settings (test_auth, test_call, test_notice, test_stream); the examples under
# client/examples that use poll.h, arpa/inet.h or nanosleep; the libFuzzer harnesses.
set -u
cd "$(dirname "$0")/.."
CC=${MINGW_CC:-x86_64-w64-mingw32-gcc}
command -v "$CC" >/dev/null || { echo "check-mingw: $CC not found" >&2; exit 2; }
WINE=${WINE:-$(command -v wine || true)}
LDFLAGS=${MINGW_LDFLAGS:-}
TMP=$(mktemp -d)
SERVER_PID=
cleanup() { [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null; rm -rf -- "${TMP:?}"; }
trap cleanup EXIT
fail=0
bad() { echo "FAIL: $*"; fail=1; }

# a trial static link; the nixpkgs toolchain needs libmcfgthread on the library path
printf 'int main(void){return 0;}\n' >"$TMP/trial.c"
if ! "$CC" "$TMP/trial.c" -static $LDFLAGS -lws2_32 -o "$TMP/trial.exe" 2>"$TMP/trial.err"; then
  if [ -z "$LDFLAGS" ] && grep -q mcfgthread "$TMP/trial.err" && command -v nix >/dev/null; then
    m=$(nix build --no-link --print-out-paths nixpkgs#pkgsCross.mingwW64.windows.mcfgthreads 2>/dev/null | head -n1)
    [ -n "$m" ] && LDFLAGS="-L$m/lib"
    "$CC" "$TMP/trial.c" -static $LDFLAGS -lws2_32 -o "$TMP/trial.exe" 2>"$TMP/trial.err" || { cat "$TMP/trial.err" >&2; echo "check-mingw: a static link fails" >&2; exit 2; }
  else
    cat "$TMP/trial.err" >&2; echo "check-mingw: a static link fails; set MINGW_LDFLAGS" >&2; exit 2
  fi
fi

for opt in -O0 -O1 -O2 -O3 -Os; do
  for f in psnr psnr_app psnr_peer psnr_pair psnr_lockstep psnr_room; do
    "$CC" -std=gnu11 "$opt" -Wall -Wextra -Werror -c "client/$f.c" -o "$TMP/$f.o" || bad "$f.c at $opt"
  done
done
echo "libraries: compiled at five optimisation levels"

python3 tools/single_header.py --out "$TMP/psnr_single.h" || bad "single_header.py"
printf '#define PSNR_IMPLEMENTATION\n#include "psnr_single.h"\nint main(void){return 0;}\n' >"$TMP/one.c"
for opt in -O0 -O2; do
  "$CC" -std=c99 "$opt" -Wall -Wextra -Werror -I"$TMP" "$TMP/one.c" -static $LDFLAGS -lws2_32 -o "$TMP/one.exe" || bad "single header at $opt"
done
echo "single header: compiled as strict c99"

# test and the sources it needs besides itself
declare -A SRC=(
  [test_env]="psnr.c" [test_decoders]="psnr.c" [test_psnr]="psnr.c" [test_invites]="psnr.c" [test_matching2]="psnr.c"
  [test_lockstep_core]="psnr.c psnr_peer.c psnr_pair.c" [test_rollback_core]="psnr.c psnr_peer.c psnr_pair.c" [test_pair_core]="psnr.c psnr_peer.c" [test_room_core]="psnr.c psnr_peer.c"
)
for t in "${!SRC[@]}"; do
  srcs=""; for s in ${SRC[$t]}; do srcs="$srcs client/$s"; done
  # shellcheck disable=SC2086
  "$CC" -std=gnu11 -Wall -Wextra -Werror -Iclient "client/$t.c" $srcs -static $LDFLAGS -lws2_32 -o "$TMP/$t.exe" || bad "build $t"
done
echo "tests: built ${#SRC[@]} Windows executables"

if [ -z "$WINE" ]; then
  echo "wine: not found, so no test was run"
  exit $fail
fi
export WINEPREFIX="$TMP/prefix" WINEDEBUG=-all DISPLAY=
run() { # name, expected text, args...
  local name=$1 want=$2; shift 2
  out=$(timeout 200 "$WINE" "$TMP/$name.exe" "$@" 2>&1) && [[ $out == *"$want"* ]] && echo "wine $name: passed" || { bad "wine $name: ${out: -300}"; }
}
run test_env "environment helpers passed"
run test_decoders "test_decoders: passed"
run test_lockstep_core "native lockstep core passed"
run test_rollback_core "native rollback core passed"
run test_pair_core "native pair core passed"
run test_room_core "native room core passed"

go build -o "$TMP/server" ./server || { bad "go build ./server"; exit 1; }
PORT=$((40000 + RANDOM % 20000))
"$TMP/server" -addr "127.0.0.1:$PORT" -http "" -db memory >/dev/null 2>&1 &
SERVER_PID=$!
sleep 1
run test_psnr "all passed" 127.0.0.1 "$PORT"
run test_invites "invites test passed" "$PORT"
run test_matching2 "matching2 test passed" "$PORT"
exit $fail
