# Sourced by capture-app.sh and capture-status.sh (not run on its own). Starts a headless Chromium on DEBUG_PORT for a
# screenshot that comes out the same on every run: Chromium, Node, Pillow and the fonts all come from pinned nixpkgs
# revisions, and Chromium sees only those fonts (a generated fonts.conf), never the fonts installed on this machine.
# Needs RUN (a scratch directory) and DEBUG_PORT; sets chromium, node, python and CH (the Chromium process). Source it
# before starting the loopback servers and natcheck (a natcheck host gives up after 30 s without a join), and with the
# user's own HOME, so nix finds its usual settings and cache.
NIXPKGS=github:NixOS/nixpkgs/1d060086d60cb76a40cf37109f979d88a5bd6396
# Python and Pillow (the PNG crop and encode) come from a later revision with Pillow 13.0.0; Chromium, Node and the fonts
# stay on NIXPKGS above, so the browser's rendering does not move with the Pillow bump.
PYPKGS=github:NixOS/nixpkgs/0067d0dd3efca4bf277a49ca91bafccd7c6a4127
# Opt in to the local browser for smoke tests on hosts without Nix. System fonts
# and browser versions can change the rendering, so these captures may differ.
if [ "${ART_SYSTEM_BROWSER:-}" = 1 ]; then
  chromium=$(command -v google-chrome || command -v chromium)
  node=$(command -v node)
  python=$(command -v python3)
  "$python" -c 'import PIL'
elif [ -n "${ART_PREBUILT_PINS:-}" ]; then
  # A capture host with no nix or network at run time (a build container) builds the same packages from the same two
  # revisions ahead of time and names them: ART_CHROMIUM, ART_NODE, ART_PYTHON (bin paths), ART_SANS, ART_DEJAVU (font
  # dirs). It must say which revisions they came from; anything else than the two above is refused.
  [ "$ART_PREBUILT_PINS" = "$NIXPKGS $PYPKGS" ] || {
    echo "capture: the prebuilt tools are from '$ART_PREBUILT_PINS', not '$NIXPKGS $PYPKGS'" >&2; exit 1; }
  chromium=$ART_CHROMIUM node=$ART_NODE python=$ART_PYTHON sans=${ART_SANS:-$ART_PCFONTS} dejavu=$ART_DEJAVU
else
  nix build --no-link "$NIXPKGS#chromium" "$NIXPKGS#nodejs_24" "$NIXPKGS#liberation_ttf" "$NIXPKGS#dejavu_fonts"
  chromium=$(nix build --no-link --print-out-paths "$NIXPKGS#chromium")/bin/chromium
  node=$(nix build --no-link --print-out-paths "$NIXPKGS#nodejs_24")/bin/node
  python=$(nix build --no-link --print-out-paths --impure --expr \
    "(builtins.getFlake \"$PYPKGS\").legacyPackages.\${builtins.currentSystem}.python3.withPackages (p: [p.pillow])")/bin/python3
  # A stable Arial substitute plus DejaVu for monospace text and symbols.
  sans=$(nix build --no-link --print-out-paths "$NIXPKGS#liberation_ttf")/share/fonts
  dejavu=$(nix build --no-link --print-out-paths "$NIXPKGS#dejavu_fonts")/share/fonts
fi
if [ "${ART_SYSTEM_BROWSER:-}" != 1 ]; then
  capture_fonts="$RUN/fonts.conf"
  cat >"$RUN/fonts.conf" <<EOF
<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "fonts.dtd">
<fontconfig>
  <dir>$sans</dir>
  <dir>$dejavu</dir>
  <alias><family>Arial</family><prefer><family>Liberation Sans</family></prefer></alias>
  <alias><family>sans-serif</family><prefer><family>Liberation Sans</family></prefer></alias>
  <alias><family>monospace</family><prefer><family>DejaVu Sans Mono</family></prefer></alias>
  <cachedir>$RUN/fontcache</cachedir>
  <config><rescan><int>0</int></rescan></config>
</fontconfig>
EOF
fi
FONTCONFIG_FILE="${capture_fonts:-${FONTCONFIG_FILE:-/etc/fonts/fonts.conf}}" TZ=UTC LANG=en_US.UTF-8 "$chromium" --headless=new --no-sandbox --disable-gpu \
  --disable-skia-runtime-opts --disable-lcd-text --hide-scrollbars --font-render-hinting=none --disable-font-subpixel-positioning --force-color-profile=srgb \
  --disable-background-networking --remote-debugging-address=127.0.0.1 --remote-debugging-port="$DEBUG_PORT" --user-data-dir="$RUN/chrome" about:blank >"$RUN/chrome.log" 2>&1 &
CH=$!
i=0; while ! curl -sf "http://127.0.0.1:$DEBUG_PORT/json/version" >/dev/null 2>&1 && [ $i -lt 300 ]; do sleep 0.2; i=$((i + 1)); done
curl -sf "http://127.0.0.1:$DEBUG_PORT/json/version" >/dev/null 2>&1 || { echo "capture: Chromium did not start" >&2; exit 1; }

# shrink SRC DEST COLOURS: the screenshot as an indexed PNG (smaller in the repository; the same input gives the same bytes).
shrink() {
  "$python" - "$1" "$2" "$3" <<'PY'
import sys
from PIL import Image
im = Image.open(sys.argv[1]).convert("RGB")
im.quantize(int(sys.argv[3]), method=Image.Quantize.MEDIANCUT, dither=Image.Dither.NONE).save(sys.argv[2], optimize=True)
PY
}

# Wait for our loopback process and, after natcheck starts, its one public
# room. Polling the HTTP endpoints leaves the game connection counters alone.
wait_for_capture_fixture() {
  "$python" - "$@" <<'PY'
import http.client, json, os, sys, time

pid, host, *member = sys.argv[1:]
deadline = time.monotonic() + 10
path = "/api/stats" if member else "/healthz"
while time.monotonic() < deadline:
    os.kill(int(pid), 0)
    conn = http.client.HTTPConnection(host, 36101, timeout=1)
    try:
        conn.request("GET", path)
        response = conn.getresponse()
        body = response.read()
        if response.status == 200:
            if member:
                state = json.loads(body)
                rooms = state["rooms"] or []
                if state["clients"] == state["verified_players"] == 1 and len(rooms) == 1 and rooms[0]["members"] == member:
                    break
            elif body.strip() == b"ok":
                break
    except (OSError, http.client.HTTPException):
        pass
    finally:
        conn.close()
    time.sleep(0.1)
else:
    sys.exit(f"Capture fixture did not become ready on {host}{path}")
PY
}
