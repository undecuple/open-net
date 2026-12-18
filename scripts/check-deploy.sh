#!/usr/bin/env bash
# Check that deploy/open-net.env.example and the server's flags agree: every flag has an OPEN_NET_<FLAG> line (commented is fine), every
# line names a real flag, and the deprecated-names comment block lists the old PSNR_<FLAG> name of every flag older than the
# rename and nothing else. Flags added after the rename have no PSNR_ name; they are listed in newonly below and must match
# newOnlyEnv in server/config.go (TestNewOnlyEnvLists).
# Also that no live deploy/open-net.env or deploy/psnr.env is in the tree, and that the example files exist and name no real host
# or secret, and that deploy/open-net.service starts /usr/local/bin/open-net and reads both env files (old first, new second).
# Run by release-build.sh and runnable on its own: scripts/check-deploy.sh
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root/server"
flags="$(go run . -h 2>&1 | sed -n 's/^  -\([a-z0-9-]*\).*/\1/p' | sort -u)"
[ -n "$flags" ] || { echo "no flags found in the server's usage" >&2; exit 1; }
example="$root/deploy/open-net.env.example"
[ -s "$example" ] || { echo "deploy/open-net.env.example is missing or empty" >&2; exit 1; }
suffixes="$(for f in $flags; do [ "$f" = h ] || [ "$f" = help ] || echo "$f" | tr a-z- A-Z_; done | sort -u)"
vars="$(sed -n 's/^#\?\(OPEN_NET_[A-Z0-9_]*\)=.*/\1/p' "$example" | sort -u)"
want="$(echo "$suffixes" | sed 's/^/OPEN_NET_/')"
if [ "$vars" != "$want" ]; then
  echo "deploy/open-net.env.example and the server's flags differ:" >&2
  diff <(echo "$want") <(echo "$vars") >&2 || true
  exit 1
fi
if grep -n '^#\?PSNR_[A-Z0-9_]*=' "$example" >&2; then
  echo "deploy/open-net.env.example has a PSNR_ setting line: old names belong in the deprecated-names comment only" >&2; exit 1
fi
old="$(sed -n '/^# --- deprecated names ---$/,/^# --- end of deprecated names ---$/p' "$example" | grep '^#   ' | grep -o 'PSNR_[A-Z0-9_]\+' | sort -u || true)"
newonly="TRUST_CF_CONNECTING_IP RELAY_RATE RELAY_RATE_TOTAL RELAY_RATE_ROOM METRICS XLIVE DEV_TITLES MAX_ROOM_MEMBERS HTTP_ADDR_FILE MAX_SCORES_PER_ADDR MAX_SCORES_PER_NAME MAX_ROOMS_PER_ADDR"
wantold="$(echo "$suffixes" | grep -vxF -f <(tr ' ' '\n' <<<"$newonly") | sed 's/^/PSNR_/')"
if [ "$old" != "$wantold" ]; then
  echo "the deprecated names in deploy/open-net.env.example and the server's flags differ:" >&2
  diff <(echo "$wantold") <(echo "$old") >&2 || true
  exit 1
fi
for live in open-net.env psnr.env; do
  [ ! -e "$root/deploy/$live" ] || { echo "deploy/$live is a live settings file: only open-net.env.example ships" >&2; exit 1; }
done
for f in open-net.env.example open-net.service README.md traefik/traefik.yml traefik/dynamic.yml nginx/psnr.conf haproxy/haproxy.cfg caddy/Caddyfile caddy/README.md; do
  [ -s "$root/deploy/$f" ] || { echo "deploy/$f is missing or empty" >&2; exit 1; }
done
[ ! -e "$root/deploy/psnr.service" ] || { echo "deploy/psnr.service is the old unit name: the unit is deploy/open-net.service" >&2; exit 1; }
unit="$root/deploy/open-net.service"
grep -qx 'ExecStart=/usr/local/bin/open-net' "$unit" || { echo "deploy/open-net.service does not start /usr/local/bin/open-net" >&2; exit 1; }
envfiles="$(sed -n 's/^EnvironmentFile=//p' "$unit" | tr '\n' ' ')"
[ "$envfiles" = "-/etc/psnr/psnr.env -/etc/re-psn/re-psn.env -/etc/open-net/open-net.env " ] || {
  echo "deploy/open-net.service must read -/etc/psnr/psnr.env, -/etc/re-psn/re-psn.env, then -/etc/open-net/open-net.env, got: $envfiles" >&2; exit 1; }
grep -qx 'LimitNOFILE=16384' "$unit" || { echo "deploy/open-net.service must set LimitNOFILE=16384 (default -max-conns is 4096, two sockets per relayed stream)" >&2; exit 1; }
if grep -rEn '([0-9]{1,3}\.){3}[0-9]{1,3}' "$root/deploy" | grep -Ev '127\.0\.0\.1|0\.0\.0\.0' ; then
  echo "deploy/ names an address other than localhost" >&2; exit 1
fi
if grep -rEin '(token|secret|password)=[^ ]' "$root/deploy"; then
  echo "deploy/ holds a value for a token or secret" >&2; exit 1
fi
if grep -rEin '[a-z]+://[^ /@]*:[^ /@]+@' "$root/deploy"; then
  echo "deploy/ holds a connection string with a password" >&2; exit 1
fi
echo "deploy examples ok: $(echo "$want" | wc -l) settings, $(echo "$old" | wc -l) deprecated names"
