#!/usr/bin/env python3
"""Generate the shared CSS, embedded symbols and packaged artwork. No network or system fonts."""
import argparse
import io
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[2]
APP = "app/internal/webui/assets/"
SHELL = "app/shell/icons/"
LINUX = "app/share/icons/hicolor/scalable/apps/open-net.svg"
APPIMAGE = "scripts/appimage/open-net.svg"
DIVIDER = "docs/img/divider.svg"
STYLES = (APP + "app.css", "server/status.css")
END = "/* End shared UI */\n"
NODES = ((18, 9), (10, 24), (26, 24))
TILE, CORNER, RING, STROKE = 36, 10, 3, 2.4
# One 24-unit grid and one pen for both sets of navigation buttons.
PATHS = {
    "home": "M3 10 12 3 21 10V21H15V14H9V21H3Z",
    "play": "M7 4 20 12 7 20Z",
    "host": "M3 4H21V10H3ZM3 14H21V20H3ZM7 7h1M7 17h1",
    "trophies": "M6 3H18V9A6 6 0 0 1 6 9ZM6 5H2Q2 12 7 12M18 5H22Q22 12 17 12M12 15V21M7 21H17",
    "friends": "M2 20v-1a6 6 0 0 1 12 0v1M8 4a3 3 0 1 0 .01 0M16 4a3 3 0 0 1 0 6m0 3a6 6 0 0 1 6 6v1",
    "profile": "M12 3a4 4 0 1 0 .01 0M4 21a8 8 0 0 1 16 0Z",
    "settings": "M3 7H6M12 7H21M3 17H12M18 17H21M9 4a3 3 0 1 0 .01 0M15 14a3 3 0 1 0 .01 0",
    "overview": "M3 3H10V10H3ZM14 3H21V10H14ZM3 14H10V21H3ZM14 14H21V21H14Z",
    "rooms": "M5 20V4H19V20M2 20H22M14 12H15",
    "boards": "M3 12H9V21H3ZM9 4H15V21H9ZM15 9H21V21H15Z",
    "refresh": "M20 10a8 8 0 1 0-1 7M20 4V10H14",
}

PATHS["metrics"] = PATHS["host"]


def mark(colours=None, size=TILE):
    """The same triangle and three rings in a themed header or a standalone SVG."""
    if colours is None:
        attrs = 'class="brand-mark" aria-hidden="true"'
        tile, pen, title = "currentColor", "var(--page)", ""
    else:
        attrs = 'xmlns="http://www.w3.org/2000/svg"'
        tile, pen, title = colours["green"], colours["bg0"], "<title>open-net</title>"
    path = " ".join(f"{x} {y}" for x, y in NODES)
    rings = "".join(f'<circle cx="{x}" cy="{y}" r="{RING}"></circle>' for x, y in NODES)
    return (f'<svg {attrs} width="{size}" height="{size}" viewBox="0 0 {TILE} {TILE}">{title}'
            f'<rect width="{TILE}" height="{TILE}" rx="{CORNER}" fill="{tile}"></rect>'
            f'<g stroke="{pen}" stroke-width="{STROKE}" fill="{tile}">'
            f'<path d="M{path}Z"></path>{rings}</g></svg>')


def icon(name):
    return (f'<svg class="icon" data-icon="{name}" aria-hidden="true" width="19" height="19" '
            'viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" '
            f'stroke-linejoin="round" stroke-width="1.9"><path d="{PATHS[name]}"></path></svg>')


def embedded(html):
    html, count = re.subn(r'<svg class="brand-mark".*?</svg>', mark(), html, flags=re.S)
    if count != 1:
        raise ValueError("Expected one brand mark")
    return re.sub(r'<svg class="icon" data-icon="([a-z]+)".*?</svg>', lambda m: icon(m[1]), html, flags=re.S)


def raster(dark):
    from PIL import Image, ImageDraw
    # Draw each size from the same coordinates. Supersampling avoids host SVG/font dependencies.
    def draw(size):
        scale = 8 * size / TILE
        background, ink = dark["green"], dark["bg0"]
        canvas = Image.new("RGBA", (size * 8, size * 8))
        brush = ImageDraw.Draw(canvas)
        brush.rounded_rectangle((0, 0, canvas.width - 1, canvas.height - 1), round(CORNER * scale), background)
        brush.line([(round(x * scale), round(y * scale)) for x, y in (*NODES, NODES[0])],
                   fill=ink, width=round(STROKE * scale))
        for x, y in NODES:
            for radius, colour in ((RING + STROKE / 2, ink), (RING - STROKE / 2, background)):
                brush.ellipse((round((x-radius)*scale), round((y-radius)*scale),
                               round((x+radius)*scale)-1, round((y+radius)*scale)-1), colour)
        return canvas.resize((size, size), Image.Resampling.BOX)

    sizes = (16, 24, 32, 48, 64, 128, 256)
    frames = [draw(n) for n in sizes]
    png, ico = io.BytesIO(), io.BytesIO()
    frames[-1].save(png, format="PNG")
    frames[-1].save(ico, format="ICO", sizes=[f.size for f in frames], append_images=frames[:-1])
    return {SHELL + "icon.png": png.getvalue(), SHELL + "icon.ico": ico.getvalue()}


def divider(dark):
    lines = ['<svg xmlns="http://www.w3.org/2000/svg" width="660" height="14" viewBox="0 0 660 14" role="img" aria-label="">',
             f'<rect width="660" height="14" fill="{dark["bg1"]}"/>']
    for y in (3, 10):
        lines.append(f'<rect x="0" y="{y}" width="660" height="1" fill="{dark["grey0"]}"/>')
    for x in range(0, 660, 8):
        lines.append(f'<rect x="{x}" y="6" width="2" height="2" fill="{dark["bg3"]}"/>')
    for i, opacity in enumerate((1, .8, .6, .4, .25, .15, .08)):
        colour = dark[("green", "blue", "purple")[min(i, 2)]]
        for x in (318-10*i, 334+10*i):
            lines.append(f'<rect x="{x}" y="4" width="8" height="6" fill="{colour}" fill-opacity="{opacity}"/>')
    return "\n".join([*lines, "</svg>", ""])


def shared_css(modes, controls):
    def tokens(selector, mode):
        rows = "\n".join(f"  --{key}: {value};" for key, value in modes[mode].items())
        return f"{selector} {{\n  color-scheme: {mode};\n{rows}\n}}\n"

    # The desktop sets data-theme=system. The status page removes the attribute for system.
    def light(selector):
        return tokens(selector, "light") + selector + """ {
  --hover: var(--bg4);
  --muted: var(--fg0);
  --accent: var(--fg1);
  --detail: var(--fg0);
  --good: #2f6b2a;
  --warn: #7a4f00;
  --bad: var(--fg1);
  --alert: #a12a1f;
}
"""
    return ("/* Generated by tools/art/ui.py from docs/art/palette.json and tools/art/controls.css. */\n"
            + tokens(":root", "dark") + controls + "@media (prefers-color-scheme: light) {\n"
            + light(':root:not([data-theme="dark"])') + "}\n" + light(':root[data-theme="light"]') + END)


def render(root=ROOT, with_raster=True):
    modes = json.loads((root / "docs/art/palette.json").read_text())["modes"]
    dark = modes["dark"]
    shared = shared_css(modes, (root / "tools/art/controls.css").read_text())
    svg = mark(dark, 256) + "\n"
    files = {LINUX: svg, APPIMAGE: svg, DIVIDER: divider(dark)}
    for path in STYLES:
        css = (root / path).read_text()
        if css.count(END) != 1:
            raise ValueError(f"{path} needs one boundary after the shared rules")
        files[path] = shared + css.split(END)[1]
    for path in (APP + "index.html", "server/status.html"):
        files[path] = embedded((root / path).read_text())
    output = {name: value.encode() for name, value in files.items()}
    if with_raster:
        output.update(raster(dark))
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail on drift without writing")
    args = parser.parse_args()
    stale = []
    for path, data in render().items():
        target = ROOT / path
        if not target.exists() or target.read_bytes() != data:
            stale.append(path)
            if not args.check:
                target.write_bytes(data)
    if stale and args.check:
        sys.exit("Run python3 tools/art/ui.py to refresh " + ", ".join(stale))
    if stale:
        print("Updated " + ", ".join(stale))


if __name__ == "__main__":
    main()
