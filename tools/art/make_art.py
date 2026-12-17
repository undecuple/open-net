#!/usr/bin/env python3
"""README art: the banner, the social preview and the terminal images in docs/img/, drawn in one palette.

    python3 tools/art/make_art.py --fetch-fonts   # download the pinned font release into work/art/fonts/ (network;
                                                  # refuses any file whose SHA-256 differs from the pin below)
    python3 tools/art/make_art.py                 # render docs/img/ and write tools/art/art.json
    python3 tools/art/make_art.py --check         # render again in memory; exit 1 when any byte differs

Inputs: the palette in docs/art/palette.json (gruvbox-material, dark, medium background; the light mode is kept there
for the apps and the site, the images use dark), the transcripts in docs/art/transcripts/ (recorded from a real run by
tools/art/capture.sh; this script only draws them and never adds output), and JetBrains Mono (SIL OFL 1.1), fetched
from the tagged release of the official repository and pinned by SHA-256. The fonts are not committed, only the images.

The banner and the social preview show the name, "Private Server Network", a short tagline and a small network: a
server, a room of three players, a direct link between two of them and a relay path for the third. Nothing in them is
specific to one console, and neither reads docs/features.tsv.

Outputs: docs/img/banner.svg (1280x320, the README banner): an SVG holding one palette PNG (the text, the network and the
panel, so the type is the pinned font everywhere) under a few animated packets that move slowly along the links and a
cursor that blinks. The motion is SMIL and CSS inside the SVG; under prefers-reduced-motion the moving packets and the
blink are hidden and still packets are shown instead. docs/img/banner.png is the same image, still, for places that
do not show SVG. docs/img/social.png (1280x640, larger type, everything inside SOCIAL_SAFE because sites crop the edges)
is for the repository's social preview, a still image: it is uploaded by hand in the repository settings (Settings,
General, Social preview) and is not used by any page. One docs/img/term-*.png per transcript.
Every PNG is palette-quantised and every image keeps its text and marks at least MARGIN px from the edge.
tools/art/art.json lists the fonts (source and SHA-256), the inputs, the outputs, and the Pillow, FreeType and zlib
versions. Deterministic: the same script, inputs, fonts and Pillow give the same bytes, which --check relies on. The
Pillow and FreeType versions must equal the manifest's; zlib may be any of ZLIB_ACCEPTED (1.3.1 provisionally, see there).
Needs Pillow (pinned in .github/workflows/ci.yml).

Adapted from Project Helghast (MIT, Copyright (c) 2026 undecuple): tools/release/installer_art.py (fitting text,
the font fetch with pins, the manifest and the byte-compare check) and tools/features.py (the command line).
"""
import argparse
import hashlib
import io
import json
import pathlib
import sys
import urllib.request
import zipfile

ROOT = pathlib.Path(__file__).resolve().parents[2]
PALETTE = "docs/art/palette.json"
TRANSCRIPTS = "docs/art/transcripts"
OUT = "docs/img"
MANIFEST = "tools/art/art.json"
# zlib versions --check accepts. The committed PNGs were made with 1.3; ubuntu-latest now maps to images whose system
# zlib is 1.3 or 1.3.1. 1.3.1 is listed provisionally: no run on it has shown the images come out byte for byte the same
# yet. The first CI run on it does (--check compares every byte); if that run fails on a PNG difference, 1.3.1 comes out
# of this list. The manifest records ZLIB_REFERENCE, the version the files were made with.
ZLIB_ACCEPTED = ("1.3", "1.3.1")
ZLIB_REFERENCE = "1.3"
FONTS = ROOT / "work" / "art" / "fonts"

FONT_RELEASE = {
    "name": "JetBrains Mono 2.304",
    "license": "SIL Open Font License 1.1",
    "url": "https://github.com/JetBrains/JetBrainsMono/releases/download/v2.304/JetBrainsMono-2.304.zip",
    "sha256": "6f6376c6ed2960ea8a963cd7387ec9d76e3f629125bc33d1fdcd7eb7012f7bbf",
}
# role -> (member of the release zip, SHA-256 of that member)
FONT_FILES = {
    "regular": ("fonts/ttf/JetBrainsMono-Regular.ttf", "a0bf60ef0f83c5ed4d7a75d45838548b1f6873372dfac88f71804491898d138f"),
    "bold": ("fonts/ttf/JetBrainsMono-Bold.ttf", "5590990c82e097397517f275f430af4546e1c45cff408bde4255dad142479dcb"),
    "license": ("OFL.txt", "30f0c136e3c88e422d0791acd97238870f9054a9729bc34cf2ff0d4ed8cac4ad"),
}

MODE = "dark"
MARGIN = 40          # no text or mark closer than this to an image edge
BANNER = (1280, 320)
SOCIAL = (1280, 640)
SOCIAL_SAFE = (96, 64)   # social.png keeps its content this far from the left/right and top/bottom edges
SS = 2               # the banner is drawn at twice the size and scaled down once
NAME = ("re-", "psn")
SUBTITLE = "Private Server Network"
TAGLINE = "rooms · matchmaking · leaderboards · relay"
REPO = "github.com/undecuple/open-net"

# transcript -> (image, title bar). The order is the order of the session.
TERMS = {
    "server.txt": ("term-server.png", "terminal 1: the server, debug log"),
    "alice.txt": ("term-alice.png", "terminal 2: alice hosts a room"),
    "bob.txt": ("term-bob.png", "terminal 3: the status page, then bob joins"),
    "client-test.txt": ("term-client-test.png", "terminal 3: the C client's test, then the leaderboard"),
}
COLS = 100           # terminal width; longer lines wrap as a terminal wraps them
TERM_PX = 16         # font size of the terminal images
TERM_COLOURS = 64
BANNER_COLOURS = 128


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def load_palette(root):
    data = json.loads((root / PALETTE).read_text(encoding="utf-8"))
    return {k: tuple(int(v[i:i + 2], 16) for i in (1, 3, 5)) for k, v in data["modes"][MODE].items()}


# ------------------------------------------------------------------------------------------------------- fonts
class Fonts:
    """The regular and bold faces from `fonts_dir`, or Pillow's built-in font when stand_in (tests only)."""

    def __init__(self, fonts_dir=FONTS, stand_in=False):
        from PIL import ImageFont
        self.IF, self.stand_in, self.paths = ImageFont, stand_in, {}
        if stand_in:
            return
        for role in ("regular", "bold"):
            member, want = FONT_FILES[role]
            p = pathlib.Path(fonts_dir) / pathlib.PurePosixPath(member).name
            if not p.is_file():
                raise FileNotFoundError(f"font {p.name} missing in {fonts_dir} (run --fetch-fonts)")
            if sha256(p.read_bytes()) != want:
                raise ValueError(f"font {p.name} differs from the pinned SHA-256 (run --fetch-fonts)")
            self.paths[role] = p

    def get(self, role, px):
        if self.stand_in:
            return self.IF.load_default(max(1, int(px)))
        return self.IF.truetype(str(self.paths[role]), max(1, int(px)), layout_engine=self.IF.Layout.BASIC)


def fetch_fonts(fonts_dir=FONTS, opener=urllib.request.urlopen):
    """Download the release zip, check it and the members against the pins, and write the members to fonts_dir."""
    with opener(FONT_RELEASE["url"], timeout=60) as r:
        data = r.read()
    if sha256(data) != FONT_RELEASE["sha256"]:
        raise ValueError(f"{FONT_RELEASE['url']}: SHA-256 {sha256(data)} is not the pinned {FONT_RELEASE['sha256']}")
    d = pathlib.Path(fonts_dir)
    d.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(io.BytesIO(data)) as z:
        for member, want in FONT_FILES.values():
            body = z.read(member)
            if sha256(body) != want:
                raise ValueError(f"{member}: SHA-256 {sha256(body)} is not the pinned {want}")
            (d / pathlib.PurePosixPath(member).name).write_bytes(body)
    return [pathlib.PurePosixPath(m).name for m, _ in FONT_FILES.values()]


# ----------------------------------------------------------------------------------------------------- drawing
def fit(fonts, role, text, max_w, max_h):
    """The largest font size at which `text` fits max_w wide with capitals at most max_h tall."""
    lo, hi = 1, max(2, int(max_h * 2))
    while lo < hi:
        mid = (lo + hi + 1) // 2
        f = fonts.get(role, mid)
        b = f.getbbox("H")
        if f.getlength(text) <= max_w and b[3] - b[1] <= max_h:
            lo = mid
        else:
            hi = mid - 1
    return fonts.get(role, lo)


def cap_top(font):
    """Offset from the drawing origin to the top of the capitals, so text can be placed by its cap line."""
    return font.getbbox("H")[1]


class Ink:
    """Draws text and shapes and keeps the bounding box of everything drawn, for the margin check."""

    def __init__(self, draw, scale=1):
        self.d, self.scale, self.box = draw, scale, None

    def _grow(self, b):
        b = tuple(v / self.scale for v in b)
        self.box = b if self.box is None else (min(self.box[0], b[0]), min(self.box[1], b[1]),
                                               max(self.box[2], b[2]), max(self.box[3], b[3]))

    def text(self, xy, s, font, fill):
        if not s.strip():
            return
        self.d.text(xy, s, font=font, fill=fill)
        self._grow(self.d.textbbox(xy, s, font=font))

    def rect(self, b, fill, radius=0):
        self.d.rounded_rectangle(b, radius=radius, fill=fill) if radius else self.d.rectangle(b, fill=fill)
        self._grow(b)

    def line(self, pts, fill, width):
        self.d.line(pts, fill=fill, width=width)
        xs, ys = [p[0] for p in pts], [p[1] for p in pts]
        self._grow((min(xs) - width / 2, min(ys) - width / 2, max(xs) + width / 2, max(ys) + width / 2))

    def ellipse(self, b, fill=None, outline=None, width=1):
        self.d.ellipse(b, fill=fill, outline=outline, width=width)
        self._grow(b)


def panel(size, pal, radius):
    """An opaque bg0 panel with a bg3 border and transparent rounded corners (RGBA)."""
    from PIL import Image, ImageDraw
    img = Image.new("RGBA", size, (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((0, 0, size[0] - 1, size[1] - 1), radius=radius, fill=pal["bg0"] + (255,),
                        outline=pal["bg3"] + (255,), width=max(1, radius // 8))
    return img


def quantise(img, colours):
    """A palette PNG; FASTOCTREE keeps the corners' alpha in the palette. No dithering, so the result is stable."""
    from PIL import Image
    return img.quantize(colors=colours, method=Image.Quantize.FASTOCTREE, dither=Image.Dither.NONE)


def png_bytes(img):
    buf = io.BytesIO()
    img.save(buf, format="PNG", optimize=True)
    return buf.getvalue()


# ------------------------------------------------------------------------------------------------- the network
# The network drawn in the banner and the social preview, in banner pixels (the social preview moves it, see place()):
# a server above a room of three players, the server's links to players 1 and 2, a direct link between them, and a
# relay path from player 3 (who cannot reach the others directly) through the server to player 2.
NET_SERVER = (988, 72)
NET_SERVER_HALF = 22
NET_PLAYERS = ((830, 214), (988, 232), (1146, 214))
NET_PLAYER_R = 14
NET_ROOM = (764, 140, 1212, 276)
SIGNAL = ((NET_SERVER, 0), (NET_SERVER, 1))                       # server -> player index
DIRECT = ((0, 1),)                                                 # player -> player
RELAY = (2, 1)                                                     # player 3 to player 2 through the server
# Packets: (path name, colour key, seconds for one loop, share of the loop spent moving, start offset in seconds).
PACKETS = (("direct-0-1", "green", 7, 0.30, 0.0), ("direct-1-0", "green", 7, 0.30, 3.5),
           ("relay", "fg1", 9, 0.50, 1.5), ("signal-0", "grey1", 11, 0.25, 6.0))
PACKET_R = 4
BLINK_S = 1.06       # the cursor's blink: on half the time, off half the time


def place(pt, origin=(0, 0)):
    return (pt[0] + origin[0], pt[1] + origin[1])


def edge(a, b, ra, rb):
    """The segment from a to b, shortened by ra at a and rb at b (so a packet starts and ends at a node's edge)."""
    dx, dy = b[0] - a[0], b[1] - a[1]
    n = (dx * dx + dy * dy) ** 0.5
    return ((a[0] + dx * ra / n, a[1] + dy * ra / n), (b[0] - dx * rb / n, b[1] - dy * rb / n))


def net_paths(origin=(0, 0)):
    """{name: [points]} for every link a packet can travel, in output pixels."""
    s = place(NET_SERVER, origin)
    pl = [place(p, origin) for p in NET_PLAYERS]
    sr, pr = NET_SERVER_HALF + 4, NET_PLAYER_R + 4
    out = {}
    for i, j in DIRECT:
        out[f"direct-{i}-{j}"] = list(edge(pl[i], pl[j], pr, pr))
        out[f"direct-{j}-{i}"] = list(edge(pl[j], pl[i], pr, pr))
    for _s, i in SIGNAL:
        out[f"signal-{i}"] = list(edge(s, pl[i], sr, pr))
    a, b = RELAY
    out["relay"] = [edge(pl[a], s, pr, sr)[0], s, edge(s, pl[b], sr, pr)[1]]
    return out


def dashed(ink, a, b, fill, width, dash, gap):
    dx, dy = b[0] - a[0], b[1] - a[1]
    n = (dx * dx + dy * dy) ** 0.5
    t = 0.0
    while t < n:
        e = min(n, t + dash)
        ink.line(((a[0] + dx * t / n, a[1] + dy * t / n), (a[0] + dx * e / n, a[1] + dy * e / n)), fill, width)
        t = e + gap


def network(ink, fonts, pal, k, origin=(0, 0), still_packets=False):
    """Draws the network at scale k (the supersampling factor) with its labels; still_packets adds each packet halfway
    along its path, for the still images."""
    def P(pt):
        return (pt[0] * k, pt[1] * k)
    s = P(place(NET_SERVER, origin))
    pl = [P(place(p, origin)) for p in NET_PLAYERS]
    x0, y0, x1, y1 = NET_ROOM
    r0, r1 = P(place((x0, y0), origin)), P(place((x1, y1), origin))
    # the room: a dashed outline and its name
    for a, b in ((r0, (r1[0], r0[1])), ((r1[0], r0[1]), r1), (r1, (r0[0], r1[1])), ((r0[0], r1[1]), r0)):
        dashed(ink, a, b, pal["grey0"], 2 * k, 8 * k, 6 * k)
    fl = fonts.get("regular", 14 * k)
    ink.text((r0[0] + 12 * k, r0[1] + 10 * k - cap_top(fl)), "room", fl, pal["grey1"])
    # links: signalling (thin, dim), direct (accent), the relay leg from player 3 to the server (dashed)
    for _s, i in SIGNAL:
        ink.line((s, pl[i]), pal["bg5"], 2 * k)
    for i, j in DIRECT:
        ink.line((pl[i], pl[j]), pal["green"], 2 * k)
    dashed(ink, pl[RELAY[0]], s, pal["grey1"], 2 * k, 6 * k, 6 * k)
    # nodes: the server as a rounded square, players as rings
    h = NET_SERVER_HALF * k
    ink.rect((s[0] - h, s[1] - h, s[0] + h, s[1] + h), pal["bg3"], radius=8 * k)
    ink.rect((s[0] - h + 3 * k, s[1] - h + 3 * k, s[0] + h - 3 * k, s[1] + h - 3 * k), pal["bg1"], radius=6 * k)
    for dy in (-8, 0, 8):
        ink.rect((s[0] - 10 * k, s[1] + (dy - 1.5) * k, s[0] + 10 * k, s[1] + (dy + 1.5) * k), pal["grey2"], radius=1 * k)
    pr = NET_PLAYER_R * k
    for p in pl:
        ink.ellipse((p[0] - pr, p[1] - pr, p[0] + pr, p[1] + pr), fill=pal["bg1"], outline=pal["green"], width=int(2 * k))
        ink.ellipse((p[0] - 4 * k, p[1] - 4 * k, p[0] + 4 * k, p[1] + 4 * k), fill=pal["green"])
    ink.text((s[0] + h + 12 * k, s[1] - (fl.getbbox("H")[3] - fl.getbbox("H")[1]) / 2 - cap_top(fl)), "server", fl,
             pal["grey1"])
    p3 = NET_PLAYERS[RELAY[0]]
    rl = P(place(((NET_SERVER[0] + p3[0]) / 2 + 22, (NET_SERVER[1] + p3[1]) / 2 - 44), origin))
    ink.text((rl[0], rl[1] - cap_top(fl)), "relay", fl, pal["grey1"])
    if still_packets:
        paths = net_paths(origin)
        for name, colour, *_ in PACKETS:
            pts = paths[name]
            a, b = (pts[0], pts[1]) if len(pts) == 2 else (pts[1], pts[2])
            c = P(((a[0] + b[0]) / 2, (a[1] + b[1]) / 2))
            ink.ellipse((c[0] - PACKET_R * k, c[1] - PACKET_R * k, c[0] + PACKET_R * k, c[1] + PACKET_R * k), fill=pal[colour])


def wordmark(ink, fonts, pal, m, y, cap, max_w, sub_cap, tag_cap, gap):
    """The name with a block cursor, then SUBTITLE and TAGLINE below it. -> (cursor box, y after the tagline)."""
    name = "".join(NAME)
    f = fit(fonts, "bold", name + "_", max_w, cap)
    x = m
    top = cap_top(f)
    ink.text((x, y - top), NAME[0], f, pal["grey2"])
    x += f.getlength(NAME[0])
    ink.text((x, y - top), NAME[1], f, pal["fg1"])
    x += f.getlength(NAME[1]) + cap * 0.18
    capb = f.getbbox("H")
    cur = (x, y, x + f.getlength("_") * 0.8, y + capb[3] - capb[1])
    ink.rect(cur, pal["green"])
    y += capb[3] - capb[1] + gap
    fs = fit(fonts, "regular", SUBTITLE, max_w, sub_cap)
    ink.text((m, y - cap_top(fs)), SUBTITLE, fs, pal["fg0"])
    y += sub_cap + gap * 0.9
    ft = fit(fonts, "regular", TAGLINE, max_w, tag_cap)
    ink.text((m, y - cap_top(ft)), TAGLINE, ft, pal["grey2"])
    return cur, y + tag_cap


def banner_image(fonts, pal, still_packets):
    """The banner as a palette image: the wordmark left, the network right, the repository bottom left. The result has
    a cursor_box attribute (output pixels), which the SVG's blink covers."""
    from PIL import Image, ImageDraw
    w, h = BANNER
    W, H = w * SS, h * SS
    img = panel((W, H), pal, 18 * SS)
    ink = Ink(ImageDraw.Draw(img), SS)
    m = 64 * SS
    cur, _y = wordmark(ink, fonts, pal, m, 48 * SS, 60 * SS, 560 * SS, 26 * SS, 17 * SS, 34 * SS)
    fr = fonts.get("regular", 15 * SS)
    ink.text((m, H - MARGIN * SS - 16 * SS - cap_top(fr)), REPO, fr, pal["grey1"])
    network(ink, fonts, pal, SS, still_packets=still_packets)
    out = quantise(img.resize((w, h), Image.Resampling.LANCZOS), BANNER_COLOURS)
    out.cursor_box = tuple(v / SS for v in cur)
    return out, ink.box


def social(fonts, pal):
    """The social preview, still: a large wordmark left, the network right with its packets halfway, the repository."""
    from PIL import Image, ImageDraw
    w, h = SOCIAL
    W, H = w * SS, h * SS
    img = panel((W, H), pal, 18 * SS)
    ink = Ink(ImageDraw.Draw(img), SS)
    m = SOCIAL_SAFE[0] * SS
    wordmark(ink, fonts, pal, m, 150 * SS, 96 * SS, 560 * SS, 34 * SS, 21 * SS, 52 * SS)
    fr = fonts.get("regular", 20 * SS)
    ink.text((m, H - SOCIAL_SAFE[1] * SS - 24 * SS - cap_top(fr)), REPO, fr, pal["grey1"])
    network(ink, fonts, pal, SS, origin=SOCIAL_NET_ORIGIN, still_packets=True)
    return quantise(img.resize((w, h), Image.Resampling.LANCZOS), BANNER_COLOURS), ink.box


SOCIAL_NET_ORIGIN = (-60, 168)    # the banner's network, moved down into the social preview's right half


def fmt(v, places=1):
    s = f"{v:.{places}f}".rstrip("0").rstrip(".")
    return "0" if s in ("-0", "") else s


def svg_banner(png, pal, cursor_box):
    """The animated banner: the still PNG (no packets) as the base, then the moving packets (SMIL) and the cursor's
    blink (CSS). Under prefers-reduced-motion the moving parts are hidden and still packets are shown."""
    import base64
    w, h = BANNER
    hexc = {k: "#%02x%02x%02x" % v for k, v in pal.items()}
    paths = net_paths()
    live, still = [], []
    for name, colour, dur, share, begin in PACKETS:
        pts = paths[name]
        d = "M" + " L".join(f"{fmt(x)} {fmt(y)}" for x, y in pts)
        times = ";".join(fmt(v, 3) for v in (0, share * 0.1, share * 0.9, share, 1))
        timing = f'dur="{dur}s" begin="{fmt(-begin, 3)}s" repeatCount="indefinite"'
        live.append(
            f'<circle r="{PACKET_R}" fill="{hexc[colour]}" opacity="0">'
            f'<animateMotion path="{d}" {timing} calcMode="linear" keyPoints="0;1;1" keyTimes="0;{fmt(share, 3)};1"/>'
            f'<animate attributeName="opacity" values="0;1;1;0;0" keyTimes="{times}" {timing}/></circle>')
        a, b = (pts[0], pts[1]) if len(pts) == 2 else (pts[1], pts[2])
        dot = f'<circle cx="{fmt((a[0] + b[0]) / 2)}" cy="{fmt((a[1] + b[1]) / 2)}" r="{PACKET_R}" fill="{hexc[colour]}"/>'
        if dot not in still:
            still.append(dot)
    x0, y0, x1, y1 = cursor_box
    data = base64.b64encode(png).decode("ascii")
    return "\n".join([
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}" role="img" '
        f'aria-label="open-net, Private Server Network: {TAGLINE}">',
        "<style>",
        ".still{display:none}",
        f".blink{{animation:blink {BLINK_S}s steps(1,end) infinite}}",
        "@keyframes blink{0%{opacity:0}50%{opacity:1}}",
        "@media (prefers-reduced-motion: reduce){.live{display:none}.still{display:inline}.blink{animation:none;opacity:0}}",
        "</style>",
        f'<image width="{w}" height="{h}" href="data:image/png;base64,{data}"/>',
        f'<rect class="blink" x="{fmt(x0 - 2)}" y="{fmt(y0 - 2)}" width="{fmt(x1 - x0 + 4)}" height="{fmt(y1 - y0 + 4)}" '
        f'fill="{hexc["bg0"]}"/>',
        '<g class="live">', *live, "</g>",
        '<g class="still">', *still, "</g>",
        "</svg>", ""]).encode("utf-8")


def spans(line, pal):
    """(text, colour, bold) runs for one transcript line. Colour only; the text is never changed."""
    if line.startswith("$ "):
        return [("$ ", pal["green"], True), (line[2:], pal["fg1"], True)]
    for word, colour in (("PASS ", pal["green"]), ("FAIL ", pal["red"])):
        if line.startswith(word):
            return [(word, colour, True), (line[len(word):], pal["fg0"], False)]
    if line.startswith("time="):
        out = []
        for tok in line.split(" "):
            colour = pal["fg0"]
            if tok.startswith("time="):
                colour = pal["grey0"]
            elif tok.startswith("level="):
                colour = {"level=DEBUG": pal["grey1"], "level=INFO": pal["blue"], "level=WARN": pal["yellow"],
                          "level=ERROR": pal["red"]}.get(tok, pal["fg0"])
            out.append((tok + " ", colour, False))
        out[-1] = (out[-1][0][:-1],) + out[-1][1:]
        return out
    return [(line, pal["fg0"], False)]


def terminal(fonts, pal, text, title):
    """A transcript drawn on a terminal-like panel: a title bar, then the lines, wrapped at COLS, one cell per char."""
    from PIL import ImageDraw
    reg, bold = fonts.get("regular", TERM_PX), fonts.get("bold", TERM_PX)
    cw = reg.getlength("M")
    lh = round(TERM_PX * 1.5)
    rows = []
    for line in text.rstrip("\n").split("\n"):
        runs = spans(line, pal)
        cells = [(c, colour, b) for s, colour, b in runs for c in s]
        for i in range(0, max(1, len(cells)), COLS):
            rows.append(cells[i:i + COLS])
    pad = MARGIN + 8
    ft = fonts.get("regular", 14)
    sep = pad + 24                   # the line under the title
    w = round(2 * pad + COLS * cw)
    h = round(sep + 22 + len(rows) * lh + pad - lh * 0.25)
    img = panel((w, h), pal, 12)
    d = ImageDraw.Draw(img)
    ink = Ink(d)
    ink.line(((pad, sep), (w - pad, sep)), pal["bg3"], 1)
    ink.text((pad, pad - cap_top(ft)), title, ft, pal["grey1"])
    y = sep + 22
    for row in rows:
        for i, (c, colour, b) in enumerate(row):
            ink.text((round(pad + i * cw), y), c, bold if b else reg, colour)
        y += lh
    return quantise(img, TERM_COLOURS), ink.box


def margin_problems(name, size, box):
    if box is None:
        return [f"{name}: nothing drawn"]
    x0, y0, x1, y1 = box
    w, h = size
    if x0 < MARGIN or y0 < MARGIN or x1 > w - MARGIN or y1 > h - MARGIN:
        return [f"{name}: a mark at {tuple(round(v) for v in box)} is inside the {MARGIN} px margin of {w}x{h}"]
    return []


def safe_problems(name, size, box, safe):
    """The stricter check for images that sites crop: content must stay inside `safe` (x, y) from the edges."""
    x0, y0, x1, y1 = box
    if x0 < safe[0] or y0 < safe[1] or x1 > size[0] - safe[0] or y1 > size[1] - safe[1]:
        return [f"{name}: a mark at {tuple(round(v) for v in box)} is outside the central area ({safe[0]}, {safe[1]} px in)"]
    return []


def render(fonts, root=ROOT):
    """-> ({image name: PNG bytes}, problems). Nothing is written."""
    pal = load_palette(root)
    files, probs = {}, []
    base, box = banner_image(fonts, pal, still_packets=False)
    files["banner.svg"] = svg_banner(png_bytes(base), pal, base.cursor_box)
    probs += margin_problems("banner.svg", base.size, box)
    img, box = banner_image(fonts, pal, still_packets=True)
    files["banner.png"] = png_bytes(img)
    probs += margin_problems("banner.png", img.size, box)
    img, box = social(fonts, pal)
    files["social.png"] = png_bytes(img)
    probs += margin_problems("social.png", img.size, box)
    probs += safe_problems("social.png", img.size, box, SOCIAL_SAFE) if box else []
    for src, (name, title) in TERMS.items():
        text = (root / TRANSCRIPTS / src).read_text(encoding="utf-8")
        img, box = terminal(fonts, pal, text, title)
        files[name] = png_bytes(img)
        probs += margin_problems(name, img.size, box)
    return files, probs


def versions():
    import PIL
    from PIL import features
    return {"pillow": PIL.__version__, "freetype": features.version("freetype2") or "-",
            "zlib": ZLIB_REFERENCE}


def zlib_version():
    from PIL import features
    return features.version("zlib") or "-"


def manifest(files, root=ROOT):
    from PIL import Image
    inputs = [PALETTE] + [f"{TRANSCRIPTS}/{n}" for n in TERMS]
    outs = {}
    for name, data in sorted(files.items()):
        if name.endswith(".svg"):
            size = list(BANNER)
        else:
            with Image.open(io.BytesIO(data)) as im:
                size = list(im.size)
        outs[f"{OUT}/{name}"] = {"size": size, "bytes": len(data), "sha256": sha256(data)}
    m = {
        "format": 1,
        "generator": "tools/art/make_art.py",
        "generator_sha256": sha256(pathlib.Path(__file__).read_bytes()),
        **versions(),
        "fonts": {
            "release": FONT_RELEASE,
            "files": {pathlib.PurePosixPath(mem).name: {"member": mem, "sha256": h} for mem, h in FONT_FILES.values()},
        },
        "inputs": {p: sha256((root / p).read_bytes()) for p in inputs},
        "outputs": outs,
    }
    return (json.dumps(m, indent=1) + "\n").encode("utf-8")


def check(fonts, root=ROOT):
    """-> problems: a fresh render (and its manifest) must equal the files on disk, byte for byte."""
    pinned = root / MANIFEST
    if pinned.is_file():
        old = json.loads(pinned.read_text(encoding="utf-8"))
        want = {k: old.get(k) for k in versions() if k != "zlib"}
        have = {k: v for k, v in versions().items() if k != "zlib"}
        if want != have:
            return [f"Pillow/FreeType {have} differ from {MANIFEST}'s {want}; install the pinned Pillow"]
        if zlib_version() not in ZLIB_ACCEPTED:
            return [f"zlib {zlib_version()} is not one of {', '.join(ZLIB_ACCEPTED)}, the versions the art is known to "
                    "render identically with"]
    files, probs = render(fonts, root)
    for name, data in files.items():
        p = root / OUT / name
        if not p.is_file():
            probs.append(f"{OUT}/{name} missing (run python3 tools/art/make_art.py)")
        elif p.read_bytes() != data:
            probs.append(f"{OUT}/{name} differs from a fresh render (run python3 tools/art/make_art.py)")
    extra = sorted(p.name for p in (root / OUT).glob("*.png") if p.name not in files and p.name.startswith("term-"))
    probs += [f"{OUT}/{n} is not made by the generator" for n in extra]
    if not pinned.is_file():
        probs.append(f"{MANIFEST} missing (run python3 tools/art/make_art.py)")
    elif pinned.read_bytes() != manifest(files, root):
        probs.append(f"{MANIFEST} is not what the generator writes (run python3 tools/art/make_art.py)")
    return probs


def main(argv=None):
    ap = argparse.ArgumentParser(description="Render the README art into docs/img/, or check it.")
    ap.add_argument("--check", action="store_true", help="write nothing; exit 1 when a fresh render differs")
    ap.add_argument("--fetch-fonts", action="store_true", help="download the pinned fonts into --fonts")
    ap.add_argument("--fonts", default=str(FONTS), help="font directory (default work/art/fonts)")
    a = ap.parse_args(argv)
    if a.fetch_fonts:
        try:
            got = fetch_fonts(a.fonts)
        except (OSError, ValueError, KeyError, zipfile.BadZipFile) as e:
            print(f"make_art: fetch failed: {e}", file=sys.stderr)
            return 1
        print(f"make_art: {', '.join(got)} in {a.fonts}, each matching its pinned SHA-256")
        return 0
    try:
        fonts = Fonts(a.fonts)
    except (OSError, ValueError, ImportError) as e:
        print(f"make_art: {e}", file=sys.stderr)
        return 1
    if a.check:
        probs = check(fonts)
        for p in probs:
            print("make_art: " + p, file=sys.stderr)
        if not probs:
            print(f"make_art: OK: {len(TERMS) + 3} images and {MANIFEST} match a fresh render")
        return 1 if probs else 0
    files, probs = render(fonts)
    if probs:
        print("make_art: " + "; ".join(probs), file=sys.stderr)
        return 1
    out = ROOT / OUT
    out.mkdir(parents=True, exist_ok=True)
    for name, data in files.items():
        (out / name).write_bytes(data)
    (ROOT / MANIFEST).write_bytes(manifest(files))
    print(f"make_art: wrote {', '.join(f'{n} ({len(b)} B)' for n, b in files.items())} and {MANIFEST}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
