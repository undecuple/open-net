#!/usr/bin/env bash
# Tests for .github/actions/server/start.sh, with no network. A stub curl on PATH serves a fake release from a temporary
# directory: it maps https://github.com/undecuple/open-net/releases/download/TAG/NAME to a file, refuses any other
# https URL and any https call without --proto =https and --tlsv1.2, and hands http://127.0.0.1 URLs (the health
# probe) to the real curl. The fake releases carry a real open-net binary, built from this checkout unless one is given,
# and two stand-ins: one that exits at once and one that never becomes healthy. A stub uname plays a macOS runner.
#
# usage: bash .github/actions/server/test.sh [OPEN_NET_BINARY]
# Needs bash, curl, sha256sum, tar and, without OPEN_NET_BINARY, Go. It starts servers on 127.0.0.1 only and stops
# every process it started before it exits.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
script="$here/start.sh"
T="$(mktemp -d)"
started=()
cleanup() {
  local p
  for p in "${started[@]}"; do kill "$p" 2>/dev/null || true; done
  rm -rf "$T"
}
trap cleanup EXIT

pass=0
fail=0
ok() { pass=$((pass + 1)); printf 'ok   %s\n' "$1"; }
bad() { fail=$((fail + 1)); printf 'FAIL %s\n' "$1"; [ ! -f "$T/run.log" ] || sed 's/^/     | /' "$T/run.log"; }

# The server binary.
if [ "$#" -ge 1 ]; then
  server_bin="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
else
  (cd "$root" && CGO_ENABLED=0 go build -o "$T/open-net" ./server)
  server_bin="$T/open-net"
fi
[ -x "$server_bin" ] || { echo "no open-net binary at $server_bin" >&2; exit 2; }

case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) echo "unsupported CPU" >&2; exit 2 ;; esac

# The fake releases. v0.18.0: the real server. v0.19.0: a server that exits at once. v0.20.0: one that never answers.
# v0.21.0: SHA256SUMS has a wrong hash. v0.22.0: SHA256SUMS has no line for the archive.
F="$T/fake"
make_release() { # TAG BINARY
  local n="open-net-$1-linux-$arch"
  mkdir -p "$T/build/$n" "$F/$1"
  cp "$2" "$T/build/$n/open-net"
  echo license > "$T/build/$n/LICENSE"
  tar -C "$T/build" -czf "$F/$1/$n.tar.gz" "$n"
  (cd "$F/$1" && sha256sum ./*.tar.gz | sed 's# \./# #' > SHA256SUMS)
}
printf '#!/bin/sh\necho "fake server: bad flag" >&2\nexit 3\n' > "$T/exits"
printf '#!/bin/sh\nexec sleep 60\n' > "$T/hangs"
chmod 0755 "$T/exits" "$T/hangs"
make_release v0.18.0 "$server_bin"
make_release v0.19.0 "$T/exits"
make_release v0.20.0 "$T/hangs"
make_release v0.21.0 "$server_bin"
sed 's/^[0-9a-f]\{8\}/00000000/' "$F/v0.21.0/SHA256SUMS" > "$T/s" && mv "$T/s" "$F/v0.21.0/SHA256SUMS"
make_release v0.22.0 "$server_bin"
: > "$F/v0.22.0/SHA256SUMS"

# The stub curl.
mkdir -p "$T/bin" "$T/bin-mac"
real_curl="$(command -v curl)"
cat > "$T/bin/curl" <<EOF
#!/usr/bin/env bash
set -eu
url="" out="" proto=0 tls=0
while [ "\$#" -gt 0 ]; do
  case "\$1" in
    -o) out="\$2"; shift 2 ;;
    --proto) [ "\$2" = '=https' ] && proto=1; shift 2 ;;
    --tlsv1.2) tls=1; shift ;;
    --proto-redir|--retry|--retry-delay|--max-time|--noproxy) shift 2 ;;
    -*) shift ;;
    *) url="\$1"; shift ;;
  esac
done
echo "\$url" >> "$T/urls"
case "\$url" in
  http://127.0.0.1:*) exec "$real_curl" "\$@" --noproxy '*' -fsS -o /dev/null --max-time 2 "\$url" ;;
  https://github.com/undecuple/open-net/releases/download/*/*)
    [ "\$proto" = 1 ] && [ "\$tls" = 1 ] || { echo "stub curl: https download without --proto =https --tlsv1.2" >&2; exit 2; }
    rest="\${url#https://github.com/undecuple/open-net/releases/download/}"
    [ -f "$F/\$rest" ] || { echo "stub curl: 404 \$url" >&2; exit 22; }
    cp "$F/\$rest" "\$out" ;;
  *) echo "stub curl: refused \$url" >&2; exit 2 ;;
esac
EOF
chmod 0755 "$T/bin/curl"
cp "$T/bin/curl" "$T/bin-mac/curl"
# shellcheck disable=SC2016  # the stub's own $1 must stay unexpanded
printf '#!/bin/sh\ncase "$1" in -s) echo Darwin ;; *) echo arm64 ;; esac\n' > "$T/bin-mac/uname"
chmod 0755 "$T/bin-mac/uname"

# Ports from this process ID, so two test runs on one machine are unlikely to meet. They stay between 20000 and 32003, below
# Linux's usual ephemeral range (32768 and up), where another program may hold the UDP port the TCP check cannot see.
base=$((20000 + ($$ % 6000) * 2))

n=0
# run BINDIR [VAR=VALUE...]: runs start.sh with BINDIR first on PATH and the given inputs; sets $status and $out.
run() {
  local bindir="$1"; shift
  n=$((n + 1))
  out="$T/out.$n"
  : > "$out"
  mkdir -p "$T/runner.$n"
  status=0
  env PATH="$bindir:$PATH" GITHUB_OUTPUT="$out" RUNNER_TEMP="$T/runner.$n" "$@" bash "$script" > "$T/run.log" 2>&1 || status=$?
  track
}
output() { sed -n "s/^$1=//p" "$out"; }
logfile() { local l; l="$(output log)"; printf '%s' "${l:-/dev/null}"; }
# Every server a run reports goes on the list that cleanup stops, also one from a run that should have failed.
track() { local p; p="$(output pid)"; [ -z "$p" ] || started+=("$p"); }
fails_with() { # NAME TEXT
  if [ "$status" != 0 ] && [ ! -s "$out" ] && grep -q -- "$2" "$T/run.log"; then ok "$1"; else bad "$1 (status $status)"; fi
}
health() { curl --noproxy '*' -fsS --max-time 2 "http://127.0.0.1:$1/healthz"; }

# A good start with the defaults for relay and dev-titles, and junk OPEN_NET_/PSNR_ settings in the job's environment
# that would stop the server if they reached it.
p=$base
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=$p OPEN_NET_MAX_ROOMS=junk PSNR_MAX_CONNS=junk RE_PSN_RELAY=junk
if [ "$status" = 0 ] && [ "$(output address)" = "127.0.0.1:$p" ] && [ "$(output status-url)" = "http://127.0.0.1:$((p + 1))/" ] \
   && kill -0 "$(output pid)" && [ "$(health $((p + 1)))" = ok ]; then ok "starts, healthy, outputs"; else bad "starts, healthy, outputs"; fi
if grep -q 'relay=true' "$(logfile)" && ! grep -q 'dev-titles' "$(logfile)"; then ok "relay on, dev titles off by default"
else bad "relay on, dev titles off by default"; fi
first_pid="$(output pid)"

# The same ports again while the first server runs.
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=$p
fails_with "refuses a port in use" "already listens on 127.0.0.1:$p"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=$((p + 10)) INPUT_HTTP_PORT=$((p + 1))
fails_with "refuses an http-port in use" "already listens on 127.0.0.1:$((p + 1))"
kill "$first_pid" 2>/dev/null || true

# relay false, dev-titles true, an explicit http-port, the version without its v, and a matching sha256 pin (upper case).
p=$((base + 2))
pin="$(sha256sum "$F/v0.18.0/open-net-v0.18.0-linux-$arch.tar.gz" | cut -d ' ' -f 1 | tr 'a-f' 'A-F')"
run "$T/bin" INPUT_VERSION=0.18.0 INPUT_PORT=$p INPUT_HTTP_PORT=$((p + 7)) INPUT_RELAY=false INPUT_DEV_TITLES=true INPUT_SHA256="$pin"
if [ "$status" = 0 ] && [ "$(health $((p + 7)))" = ok ] && grep -q 'relay=false' "$(logfile)" && grep -q 'dev-titles' "$(logfile)"
then ok "relay off, dev titles on, http-port, pin"; else bad "relay off, dev titles on, http-port, pin"; fi
kill "$(output pid)" 2>/dev/null || true

# Downloads that must not start anything.
p=$((base + 4))
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=$p INPUT_SHA256="$(printf '%064d' 0)"
fails_with "refuses a download that does not match the pin" "does not match the sha256 input"
run "$T/bin" INPUT_VERSION=v0.21.0 INPUT_PORT=$p
fails_with "refuses a checksum mismatch" "checksum mismatch"
run "$T/bin" INPUT_VERSION=v0.22.0 INPUT_PORT=$p
fails_with "refuses an archive missing from SHA256SUMS" "SHA256SUMS has no line"
run "$T/bin" INPUT_VERSION=v0.99.0 INPUT_PORT=$p
fails_with "fails on a release that does not exist" "could not download SHA256SUMS"

# A server that exits, and one that never becomes healthy.
run "$T/bin" INPUT_VERSION=v0.19.0 INPUT_PORT=$p
fails_with "fails when the server exits, with its log" "fake server: bad flag"
run "$T/bin" INPUT_VERSION=v0.20.0 INPUT_PORT=$p INPUT_HEALTH_TIMEOUT=2
fails_with "fails after the health timeout" "did not answer 200 within 2 s"
hung="$(sed -n 's/^open-net server: started, pid \([0-9]*\)$/\1/p' "$T/run.log")"
[ -z "$hung" ] || started+=("$hung")
sleep 0.5
if [ -n "$hung" ] && ! kill -0 "$hung" 2>/dev/null; then ok "stops a server that never became healthy"
else bad "stops a server that never became healthy"; fi

# Bad inputs and an unsupported runner; none of these may download anything.
: > "$T/urls"
run "$T/bin"
fails_with "needs a version" "input version is required"
run "$T/bin" INPUT_VERSION=latest
fails_with "refuses latest" "is not a release tag"
run "$T/bin" INPUT_VERSION=v0.17.0
fails_with "refuses a release before v0.18.0" "too old"
run "$T/bin" INPUT_VERSION=v0.18.0.1
fails_with "refuses a four-part version" "is not a release tag"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=0
fails_with "refuses port 0" "is not a port number"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=70000
fails_with "refuses port 70000" "is not a port number"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=65535
fails_with "needs http-port with port 65535" "no next port"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_PORT=$p INPUT_HTTP_PORT=$p
fails_with "refuses http-port equal to port" "must differ"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_RELAY=yes
fails_with "refuses relay=yes" "relay must be true or false"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_DEV_TITLES=1
fails_with "refuses dev-titles=1" "dev-titles must be true or false"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_HEALTH_TIMEOUT=0
fails_with "refuses health-timeout 0" "health-timeout must be"
run "$T/bin" INPUT_VERSION=v0.18.0 INPUT_SHA256=abc
fails_with "refuses a short sha256" "sha256 must be 64"
run "$T/bin-mac" INPUT_VERSION=v0.18.0
fails_with "refuses a macOS runner" "Linux runners only"
if [ ! -s "$T/urls" ]; then ok "bad inputs download nothing"; else bad "bad inputs download nothing"; fi

# A message with a line break cannot inject a workflow command.
run "$T/bin" INPUT_VERSION=$'v1\n::set-output name=x::y'
if [ "$status" != 0 ] && ! grep -q '^::set-output' "$T/run.log"; then ok "escapes workflow commands"; else bad "escapes workflow commands"; fi

printf '%d passed, %d failed\n' "$pass" "$fail"
[ "$fail" = 0 ]
