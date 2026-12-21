"""Checks for the shared desktop, server, site and package UI resources."""
import io
import json
import re
import subprocess
import unittest

from tools import badges
from tools.art import ui

try:
    from PIL import Image
except ImportError:
    Image = None

ROOT = ui.ROOT


class UIChecks(unittest.TestCase):
    def test_every_image_has_a_generator(self):
        # A new illustration needs a source, a generator and a check in the same change.
        tracked = subprocess.check_output(["git", "ls-files", "-z"], cwd=ROOT).decode().split("\0")
        images = {name for name in tracked if re.search(r"\.(svg|png|ico|icns|jpe?g|webp|gif|avif|bmp|tiff?)$", name, re.I)}
        expected = {ui.LINUX, ui.APPIMAGE, ui.DIVIDER, ui.SHELL + "icon.ico", ui.SHELL + "icon.png",
                    "site/favicon.svg", "site/discord-badge.svg", "docs/project-facts.svg"}
        expected.update(json.loads((ROOT / "tools/art/art.json").read_text())["outputs"])
        expected.update(f"{badges.OUT_DIR}/{name}" for name in badges.build(ROOT))
        screens = (ROOT / "tools/art/screens.txt").read_text().splitlines()
        self.assertEqual(len(screens), len(set(screens)))
        for path in screens:
            self.assertRegex(path, r"^docs/(status|img/app-[a-z-]+)\.png$")
        self.assertEqual(images, expected.union(screens))
        remote = re.compile(r"""!\[[^\]]*\]\(\s*<?(?:https?:)?//|<img\b[^>]*?\bsrc\s*=\s*["']?(?:https?:)?//""", re.I)
        for name in tracked:
            if name.endswith((".md", ".html")):
                with self.subTest(path=name):
                    self.assertNotRegex((ROOT / name).read_text(encoding="utf-8"), remote)

    def test_sources_are_in_sync(self):
        for path, data in ui.render(with_raster=False).items():
            with self.subTest(path=path):
                self.assertEqual(data, (ROOT / path).read_bytes(), "Run python3 tools/art/ui.py")

    def test_header_and_navigation_symbols_are_generated(self):
        used = []
        for path in (ui.APP + 'index.html', 'server/status.html'):
            html = (ROOT / path).read_text()
            self.assertEqual(html.count(ui.mark()), 1)
            names = re.findall(r'<svg class="icon" data-icon="([a-z]+)"', html)
            self.assertEqual(html.count("<svg "), 1 + len(names))
            for name in names:
                self.assertIn(ui.icon(name), html)
            used.extend(names)
        self.assertCountEqual(used, ui.PATHS.keys())

    def test_favicon_matches_both_packages(self):
        # site/favicon.svg is written by tools/site.py and regenerated after a merge, so tools/test_site.py checks the
        # favicon that site.py builds against the same mark (test_real_favicon_is_the_package_mark).
        dark = json.loads((ROOT / "docs/art/palette.json").read_text())["modes"]["dark"]
        for name, size in ((ui.LINUX, 256), (ui.APPIMAGE, 256)):
            self.assertEqual((ROOT / name).read_text(), ui.mark(dark, size) + "\n")

    def test_shared_controls_and_palette(self):
        web, server = [(ROOT / p).read_text().split(ui.END) for p in ui.STYLES]
        self.assertEqual(web[0], server[0])
        for css, local in (web, server):
            self.assertIn(':focus-visible', css)
            self.assertIn('forced-colors: active', css)
            self.assertIn('--control-height: 2.75rem', css)
            self.assertNotRegex(local, r'#[a-fA-F0-9]{6}\b')
            self.assertNotRegex(local, r'--(page|text|surface|accent|control-height|frame|radius)\s*:')

    @unittest.skipUnless(Image, "Install the art toolchain for raster checks")
    def test_all_icon_sizes_are_drawn_from_the_same_source(self):
        dark = json.loads((ROOT / "docs/art/palette.json").read_text())["modes"]["dark"]
        files = ui.raster(dark)
        self.assertEqual(files, ui.raster(dark))
        png = Image.open(io.BytesIO(files[ui.SHELL + "icon.png"]))
        ico = Image.open(io.BytesIO(files[ui.SHELL + "icon.ico"]))
        self.assertEqual(ico.ico.sizes(), {(n, n) for n in (16, 24, 32, 48, 64, 128, 256)})
        self.assertEqual(ico.ico.getimage((256, 256)).tobytes(), png.tobytes())
        for size in ico.ico.sizes():
            frame = ico.ico.getimage(size)
            self.assertEqual(frame.mode, "RGBA")
            self.assertEqual(frame.getpixel((0, 0))[3], 0)
            self.assertEqual(frame.getpixel((size[0] // 2, size[1] // 2))[3], 255)
