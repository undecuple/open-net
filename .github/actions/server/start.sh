#!/usr/bin/env bash
# Start an open-net server on loopback for a CI job: the shell behind .github/actions/server/action.yml.
#
# action.yml passes the inputs as environment variables, so no input is ever pasted into shell code:
#   INPUT_VERSION         release tag, vMAJOR.MINOR.PATCH (required; v0.18.0 or later)
#   INPUT_PORT            TCP and UDP port for game clients on 127.0.0.1 (default 36100)
#   INPUT_HTTP_PORT       port of the status listener and /healthz on 127.0.0.1 (default: INPUT_PORT + 1)
#   INPUT_RELAY           true or false (default true): -relay
#   INPUT_DEV_TITLES      true or false (default false): -dev-titles
#   INPUT_SHA256          optional SHA-256 of the Linux archive for the runner's CPU, checked as well as SHA256SUMS
#   INPUT_HEALTH_TIMEOUT  seconds to wait for /healthz to answer 200 (default 30, at most 600)
#
# What it does, in order:
#   1. Checks the inputs and the runner (Linux on amd64 or arm64), and that nothing already answers on the two TCP ports.
#   2. Downloads open-net-vX.Y.Z-linux-<arch>.tar.gz and SHA256SUMS from
#      https://github.com/undecuple/open-net/releases/download/vX.Y.Z/ into a new folder under RUNNER_TEMP, with curl
#      (HTTPS and TLS 1.2 only, redirects too). No other host is named here.
#   3. Checks the archive against its one line in SHA256SUMS (and against INPUT_SHA256 when set), as scripts/install.sh
#      does, before it is unpacked.
#   4. Starts the server in the background with -addr 127.0.0.1:PORT and -http 127.0.0.1:HTTP_PORT, with every
#      OPEN_NET_, RE_PSN_ and PSNR_ variable removed from its environment, so the job's variables cannot change its
#      settings. Its output goes to a log file.
#   5. Waits for GET /healthz to answer 200, and fails with the log if the server exits or the time runs out.
#   6. Writes the outputs address, status-url, pid and log to GITHUB_OUTPUT.
#
# The server keeps running after this step; the runner stops it when the job ends. .github/actions/server/test.sh
# tests this script with a stub curl on PATH and a locally built server; the script has no test switch of its own.
set -euo pipefail

repo=undecuple/open-net
dl="https://github.com/$repo/releases/download"

# A workflow command takes its message after "::"; percent signs and line breaks in it must be escaped.
escape() {
  local m="$1"
  m="${m//%/%25}"
  m="${m//$'\r'/%0D}"
  m="${m//$'\n'/%0A}"
  printf '%s' "$m"
}
die() { printf '::error title=open-net server::%s\n' "$(escape "$*")"; exit 1; }
say() { printf 'open-net server: %s\n' "$*"; }

# Print a file without letting a line in it act as a workflow command.
show() {
  local token
  token="open-net-log-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
  printf '::stop-commands::%s\n' "$token"
  cat -- "$1" || true
  printf '::%s::\n' "$token"
}

: "${GITHUB_OUTPUT:?GITHUB_OUTPUT is not set: run this from the action}"

# 1. The inputs and the runner.
version="${INPUT_VERSION:-}"
port="${INPUT_PORT:-36100}"
http_port="${INPUT_HTTP_PORT:-}"
relay="${INPUT_RELAY:-true}"
dev_titles="${INPUT_DEV_TITLES:-false}"
pin="${INPUT_SHA256:-}"
wait_s="${INPUT_HEALTH_TIMEOUT:-30}"

[ -n "$version" ] || die "the input version is required: a release tag such as v0.18.0 (not latest)."
case "$version" in v*) ;; *) version="v$version" ;; esac
case "$version" in v[0-9]*.[0-9]*.[0-9]*) ;; *) die "version '$version' is not a release tag vMAJOR.MINOR.PATCH" ;; esac
case "$version" in *[!0-9v.]*|v*v*|*..*|*.|*.*.*.*) die "version '$version' is not a release tag vMAJOR.MINOR.PATCH" ;; esac
IFS=. read -r major minor _ <<<"${version#v}"
if [ "$((10#$major))" = 0 ] && [ "$((10#$minor))" -lt 18 ]; then
  die "version $version is too old: the release files have the open-net names from v0.18.0 on."
fi

is_port() { case "$1" in ''|*[!0-9]*|0*) return 1 ;; esac; [ "${#1}" -le 5 ] && [ "$1" -ge 1 ] && [ "$1" -le 65535 ]; }
is_port "$port" || die "port '$port' is not a port number from 1 to 65535."
if [ -z "$http_port" ]; then
  [ "$port" -lt 65535 ] || die "port 65535 leaves no next port for the status listener: set http-port."
  http_port=$((port + 1))
fi
is_port "$http_port" || die "http-port '$http_port' is not a port number from 1 to 65535."
[ "$http_port" != "$port" ] || die "http-port must differ from port ($port)."
case "$relay" in true|false) ;; *) die "relay must be true or false, not '$relay'." ;; esac
case "$dev_titles" in true|false) ;; *) die "dev-titles must be true or false, not '$dev_titles'." ;; esac
case "$wait_s" in ''|*[!0-9]*|0*) die "health-timeout must be a whole number of seconds from 1 to 600." ;; esac
[ "${#wait_s}" -le 3 ] && [ "$wait_s" -le 600 ] || die "health-timeout must be a whole number of seconds from 1 to 600."
if [ -n "$pin" ]; then
  case "$pin" in *[!0-9a-fA-F]*) die "sha256 must be 64 hexadecimal digits." ;; esac
  [ "${#pin}" = 64 ] || die "sha256 must be 64 hexadecimal digits."
  pin="$(printf '%s' "$pin" | tr 'A-F' 'a-f')"
fi

os="$(uname -s)"
cpu="$(uname -m)"
[ "$os" = Linux ] || die "$os runners are not supported yet: this action runs on Linux runners only."
case "$cpu" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "CPU $cpu is not supported: the Linux builds are for amd64 (x86_64) and arm64 (aarch64) only." ;;
esac
for tool in curl sha256sum tar od; do
  command -v "$tool" >/dev/null 2>&1 || die "the runner has no $tool."
done

# A TCP connect to 127.0.0.1:PORT; true when something accepts it.
in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
in_use "$port" && die "something already listens on 127.0.0.1:$port: choose another port."
in_use "$http_port" && die "something already listens on 127.0.0.1:$http_port: choose another http-port."

# 2. The download.
tmp="$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/open-net-server.XXXXXX")"
asset="open-net-$version-linux-$arch.tar.gz"
fetch() { curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL --retry 3 --retry-delay 2 -o "$1" "$2"; }
say "release $version, downloading $dl/$version/$asset"
fetch "$tmp/SHA256SUMS" "$dl/$version/SHA256SUMS" || die "could not download SHA256SUMS for $version (is $version a published release?)"
fetch "$tmp/$asset" "$dl/$version/$asset" || die "could not download $asset (does release $version have Linux builds?)"

# 3. The check.
want="$(awk -v n="$asset" '$2 == n || $2 == "*" n { print $1 }' "$tmp/SHA256SUMS")"
case "$want" in
  '') die "SHA256SUMS has no line for $asset; the server was not started." ;;
  *[!0-9a-fA-F]*) die "SHA256SUMS has more than one line, or a malformed one, for $asset; the server was not started." ;;
esac
[ "${#want}" = 64 ] || die "SHA256SUMS has a malformed line for $asset; the server was not started."
want="$(printf '%s' "$want" | tr 'A-F' 'a-f')"
got="$(sha256sum "$tmp/$asset" | cut -d ' ' -f 1)"
[ "$got" = "$want" ] || die "checksum mismatch for $asset (SHA256SUMS says $want, the download is $got); the server was not started."
if [ -n "$pin" ] && [ "$got" != "$pin" ]; then
  die "$asset does not match the sha256 input (expected $pin, the download is $got); the server was not started."
fi
say "checksum OK: $got"

mkdir "$tmp/x"
tar -xzf "$tmp/$asset" -C "$tmp/x" --no-same-owner
bin="$tmp/x/open-net-$version-linux-$arch/open-net"
if [ ! -f "$bin" ] || [ -L "$bin" ]; then
  die "the archive has no open-net binary where expected; the server was not started."
fi
chmod 0755 "$bin"

# 4. The start.
args=(-addr "127.0.0.1:$port" -http "127.0.0.1:$http_port" "-relay=$relay")
[ "$dev_titles" = false ] || args+=(-dev-titles)
log="$tmp/server.log"
say "starting: open-net ${args[*]}"
(
  while IFS= read -r name; do
    case "$name" in OPEN_NET_*|RE_PSN_*|PSNR_*) unset "$name" ;; esac
  done < <(compgen -e)
  exec "$bin" "${args[@]}"
) </dev/null >"$log" 2>&1 &
pid=$!
say "started, pid $pid"

# 5. The wait.
url="http://127.0.0.1:$http_port/healthz"
deadline=$((SECONDS + wait_s))
until curl --noproxy '*' -fsS -o /dev/null --max-time 2 "$url" 2>/dev/null; do
  if ! kill -0 "$pid" 2>/dev/null; then
    status=0
    wait "$pid" || status=$?
    say "server log ($log):"
    show "$log"
    die "the server exited with status $status before it was ready; its log is above."
  fi
  if [ "$SECONDS" -ge "$deadline" ]; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
    say "server log ($log):"
    show "$log"
    die "$url did not answer 200 within $wait_s s; the server was stopped and its log is above."
  fi
  sleep 0.5
done
# The answer must have come from this server, not from one that was started meanwhile on the same port.
if ! kill -0 "$pid" 2>/dev/null; then
  say "server log ($log):"
  show "$log"
  die "the server exited while $url answered; another program may hold the port. Its log is above."
fi

# 6. The outputs.
{
  printf 'address=127.0.0.1:%s\n' "$port"
  printf 'status-url=http://127.0.0.1:%s/\n' "$http_port"
  printf 'pid=%s\n' "$pid"
  printf 'log=%s\n' "$log"
} >>"$GITHUB_OUTPUT"
say "ready at 127.0.0.1:$port (TCP and UDP), status page http://127.0.0.1:$http_port/, pid $pid, log $log"
