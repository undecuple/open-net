"""Tests for tools/site.py: escaping, deterministic output, --check on a stale or missing file, the stylesheet tokens.

    python3 -m unittest            # from the repository root

The tests of the real site read a build of this checkout made in memory (real_outputs), not the committed files in site/:
pull requests do not regenerate site/; after a merge the site: regenerate pull request does (docs/website.md).

The module is loaded by path under another name because "site" is also a standard library module.
"""
import contextlib
import functools
import html
import importlib.util
import io
import json
import pathlib
import re
import subprocess
import sys
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
_spec = importlib.util.spec_from_file_location("open_net_site", HERE / "site.py")
sitegen = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(sitegen)
import docs_index  # noqa: E402
import features  # noqa: E402
import site_action  # noqa: E402



@functools.lru_cache(maxsize=None)
def real_build():
    """(data, outputs) of tools/site.py for this checkout, built in memory; outputs maps each generated path to its text."""
    return sitegen.generate(ROOT)


def real_outputs():
    """The generated files of this checkout as bytes, as tools/site.py would write them."""
    return {rel: text.encode("utf-8") for rel, text in real_build()[1].items()}


HEAD = "\t".join(features.COLUMNS)
ROWS = [
    "rooms-basic\tRooms\tRooms <b>&\tCreate and join rooms, see `x<y>` and [the roadmap](ROADMAP.md).\tavailable\t0.1.0\tserver/rooms.go\tNote 'q'",
    "rooms-private\tRooms\tPrivate rooms\tPasswords.\tplanned\t\t\t",
    "net-relay\tNetwork\tRelay\tThrough the server.\tunverified\tmain\tserver/relay.go\t",
]
SETTINGS = """# t

| Flag | Variable | Default | What it does |
|---|---|---|---|
| `-addr` | `OPEN_NET_ADDR` | `:36100` | TCP and UDP address <script> |
| `-http` | `OPEN_NET_HTTP` | `127.0.0.1:36101` | Status page |

after the table
"""
CHANGELOG = """# Changelog

## [Unreleased]

### Added
- A thing. More words.

## [0.1.0] - 2026-01-02

### Added
- First.
"""
CSS = """/* palette:dark */
:root { --bg0: #000000; --bg1: #111111; --fg0: #ffffff; --fg1: #eeeeee; --grey1: #777777; --green: #00ff00; }
/* /palette */
"""
ICON = ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><title>t</title>'
        '<rect width="8" height="8" fill="#000000"/><rect width="2" height="2" fill="#ffffff"/></svg>')
PALETTE = {"modes": {"dark": {"bg0": "#000000", "bg1": "#111111", "fg0": "#ffffff", "fg1": "#eeeeee", "grey1": "#777777", "green": "#00ff00"}}}


class Fixture:
    def __init__(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self.tmp.name)
        for d in ("docs/art", "site", "server"):
            (self.root / d).mkdir(parents=True)
        for path, _, _ in sitegen.DOCS:
            p = self.root / path
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_text("x\n")
        (self.root / "server" / "rooms.go").write_text("package main\n")
        (self.root / "server" / "relay.go").write_text("package main\n")
        (self.root / features.DATA).write_text("\n".join([HEAD] + ROWS) + "\n", encoding="utf-8")
        (self.root / "VERSION").write_text("0.1.0\n")
        (self.root / "docs/running.md").write_text(SETTINGS)
        (self.root / "CHANGELOG.md").write_text(CHANGELOG)
        (self.root / "go.mod").write_text("module x\n\ngo 1.22\n")
        (self.root / "docs/art/palette.json").write_text(json.dumps(PALETTE))
        (self.root / "site/style.css").write_text(CSS)
        (self.root / "site/terminal.js").write_text("// stub\n")
        (self.root / "site/discuss.js").write_text("// stub\n")
        (self.root / "site/nav.js").write_text("// stub\n")
        (self.root / "site/favicon.svg").write_text(ICON)
        for path, _, _ in sitegen.DOCS:
            p = self.root / path
            p.parent.mkdir(parents=True, exist_ok=True)
            if not p.exists():
                p.write_text("x\n")
        # The docs search page: the public C headers (scanned, as the real build does) and a guide with headings. Git must track a
        # guide for it to be listed.
        (self.root / "client").mkdir()
        for header in docs_index.HEADERS:
            (self.root / header).write_bytes((ROOT / header).read_bytes())
        (self.root / "docs/guide.md").write_text("# A guide\n\n## Rooms and codes\n\nText.\n", encoding="utf-8")
        subprocess.run(["git", "-C", str(self.root), "init", "-q"], check=True)
        subprocess.run(["git", "-C", str(self.root), "add", "docs", "client"], check=True)

    def run(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = sitegen.main(["--root", str(self.root), *args])
        return code, out.getvalue(), err.getvalue()

    def read(self, rel):
        return (self.root / rel).read_bytes()


class SiteTest(unittest.TestCase):
    def setUp(self):
        self.f = Fixture()
        self.addCleanup(self.f.tmp.cleanup)

    def test_writes_then_check_passes(self):
        self.assertEqual(self.f.run()[0], 0)
        code, out, err = self.f.run("--check")
        self.assertEqual((code, err), (0, ""), out)

    def test_output_is_deterministic(self):
        self.f.run()
        first = (self.f.read("site/index.html"), self.f.read("site/data.json"))
        self.f.run()
        self.assertEqual(first, (self.f.read("site/index.html"), self.f.read("site/data.json")))

    def test_escaping(self):
        self.f.run()
        page = self.f.read("site/index.html").decode()
        self.assertIn("Rooms &lt;b&gt;&amp;", page)
        self.assertNotIn("<b>", page)
        self.assertIn("<code>x&lt;y&gt;</code>", page)
        self.assertNotIn("<script>", page)
        self.assertIn("TCP and UDP address &lt;script&gt;", page)

    def test_repository_links_and_csp(self):
        self.f.run()
        page = self.f.read("site/index.html").decode()
        self.assertIn(f'<a href="{features.REPO_URL}/blob/main/ROADMAP.md">the roadmap</a>', page)
        self.assertIn("script-src &#x27;self&#x27;; style-src &#x27;self&#x27;;", page)
        self.assertIn("connect-src &#x27;self&#x27;", page)
        self.assertNotIn("&#x27;unsafe", page)
        self.assertEqual(page.count("<title>"), 1)
        self.assertEqual(page.count("<h1"), 1)

    def test_only_the_one_local_script_and_no_outside_load(self):
        self.f.run()
        page = self.f.read("site/index.html").decode()
        scripts = re.findall(r"<script\b[^>]*>", page)
        self.assertEqual(scripts, ['<script src="terminal.js" defer>'])
        self.assertNotIn("</script>", page.replace('<script src="terminal.js" defer></script>', ""))
        self.assertIsNone(re.search(r"\sstyle=|\son[a-z]+=|<style|<iframe|<img|<object|<embed|<form", re.sub(r'<img src="discord-badge.svg"[^>]*>', "", page)))  # the badge is the one image, from the site itself
        for tagtext in re.findall(r"<(?:link|script)\b[^>]*>", page):
            self.assertIsNone(re.search(r'(?:src|href)="(?:[a-z]+:)?//|(?:src|href)="https?:', tagtext), tagtext)
        self.assertIn('<link rel="icon" href="favicon.svg" type="image/svg+xml">', page)

    def test_icon_checks(self):
        self.assertEqual(self.f.run("--check")[0], 1)  # generated files missing, but the icon itself is fine
        self.f.run()
        for bad, word in ((ICON.replace("#ffffff", "#123456"), "not in docs/art/palette.json"),
                          (ICON.replace("</svg>", "<script>x</script></svg>"), "<script>"),
                          (ICON.replace("</svg>", '<use href="x.svg"/></svg>'), "not allowed"),
                          ("<svg", "favicon.svg")):
            (self.f.root / "site/favicon.svg").write_text(bad)
            code, _, err = self.f.run("--check")
            self.assertEqual(code, 1)
            self.assertIn(word, err)
        (self.f.root / "site/favicon.svg").unlink()
        self.assertIn("favicon.svg", self.f.run("--check")[2])

    def test_missing_script_file(self):
        self.f.run()
        (self.f.root / "site/terminal.js").unlink()
        self.assertIn("site/terminal.js is missing", self.f.run("--check")[2])

    def test_real_script_is_safe(self):
        js = (ROOT / "site/terminal.js").read_text(encoding="utf-8")
        for bad in ("eval(", "new Function", "innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "XMLHttpRequest",
                    "WebSocket", "sendBeacon", "document.cookie", "sessionStorage", "indexedDB", "import("):
            self.assertNotIn(bad, js)
        self.assertEqual(js.count("fetch("), 1)
        self.assertIn("fetch('data.json'", js)
        # Every address in the script is github.com; nothing else is named.
        for url in re.findall(r"https?://[^\s'\"`)]+", js):
            self.assertTrue(url.startswith("https://github.com/"), url)

    def test_real_favicon_is_the_package_mark(self):
        dark = json.loads((ROOT / "docs/art/palette.json").read_text(encoding="utf-8"))["modes"]["dark"]
        self.assertEqual(real_build()[1][sitegen.ICON], sitegen.mark(dark, 32) + "\n")

    def test_real_icon_is_valid(self):
        problems = []
        sitegen.check_icon(ROOT, problems)
        sitegen.check_icon(ROOT, problems, sitegen.ICON, real_build()[1][sitegen.ICON])
        self.assertEqual(problems, [])

    def test_data_comes_from_sources(self):
        self.f.run()
        d = json.loads(self.f.read("site/data.json"))
        self.assertEqual(d["version"], "0.1.0")
        self.assertEqual(d["status_counts"]["available"], 1)
        self.assertEqual([s["flag"] for s in d["settings"]], ["-addr", "-http"])
        self.assertEqual(d["roadmap"]["In source"], ["rooms-basic", "net-relay"])
        self.assertEqual(d["changelog"]["unreleased"]["sections"]["Added"], ["A thing."])
        self.assertEqual(d["changelog"]["latest"]["version"], "0.1.0")

    def test_container_commands_require_a_version(self):
        (self.f.root / "CHANGELOG.md").write_text(CHANGELOG.replace("0.1.0", "latest"))
        code, _, err = self.f.run()
        self.assertNotEqual(code, 0)
        self.assertIn("CHANGELOG.md: expected a release heading with X.Y.Z", err)

    def test_container_examples_follow_the_release_rename(self):
        for version in ("0.17.0", "0.18.0", "1.0.0"):
            with self.subTest(version=version):
                (self.f.root / "CHANGELOG.md").write_text(CHANGELOG.replace("0.1.0", version))
                (self.f.root / "VERSION").write_text(version + "\n")
                self.assertEqual(self.f.run()[0], 0)
                install = json.loads(self.f.read("site/data.json"))["install"]
                page = self.f.read("site/index.html").decode("utf-8")
                if version == "0.17.0":
                    self.assertIn("docker build -f docker/Dockerfile", install["container"][0])
                    self.assertIn("docs/renamed.md#container-tags", install["container_note"])
                    self.assertNotIn("ghcr.io/undecuple/open-net:0.17.0", page)
                else:
                    image = f"ghcr.io/undecuple/open-net:{version}"
                    self.assertEqual(install["container"][0], f"docker pull {image}")
                    self.assertTrue(install["container"][1].endswith(image))
                    self.assertIn(f"docker pull {image}", page)

    def test_check_fails_on_stale_file(self):
        self.f.run()
        (self.f.root / "VERSION").write_text("0.2.0\n")
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("site/index.html is not what the sources generate", err)
        self.assertIn("site/data.json is not what the sources generate", err)

    def test_check_fails_on_hand_edit(self):
        self.f.run()
        p = self.f.root / "site/index.html"
        p.write_bytes(p.read_bytes() + b"<!-- x -->\n")
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("site/index.html is not what", err)

    def test_check_fails_on_missing_file(self):
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("site/index.html is missing", err)

    def test_check_writes_nothing(self):
        self.f.run("--check")
        self.assertFalse((self.f.root / "site/index.html").exists())

    def test_css_token_mismatch(self):
        (self.f.root / "site/style.css").write_text(CSS.replace("--fg0: #ffffff;", "--fg0: #fffffe;"))
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("--fg0 in the dark block", err)

    def test_css_must_not_load_remote(self):
        (self.f.root / "site/style.css").write_text(CSS + "@import url(https://x.example/a.css);\n")
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("another site", err)

    def test_forbidden_word_stops_the_build(self):
        rows = ROWS + ["ha-x\tRooms\tHandled by AI\tText.\tplanned\t\t\t"]
        (self.f.root / features.DATA).write_text("\n".join([HEAD] + rows) + "\n", encoding="utf-8")
        code, _, err = self.f.run()
        self.assertEqual(code, 1)
        self.assertIn("'AI'", err)
        self.assertFalse((self.f.root / "site/index.html").exists())

    def test_each_server_flag_has_one_reference_row_and_example(self):
        # The server registers string flags directly and int/bool flags via num and toggle.
        source = (ROOT / "server/main.go").read_text(encoding="utf-8")
        flags = re.findall(r'\b(?:flag\.\w+|num|toggle)\("([\w-]+)"', source)
        self.assertTrue(flags)
        settings = sitegen.read_settings(ROOT)
        self.assertCountEqual(["-" + name for name in flags], [row["flag"] for row in settings])
        for row in settings:
            self.assertEqual(row["variable"], "OPEN_NET_" + row["flag"][1:].upper().replace("-", "_"))
        example = (ROOT / "deploy/open-net.env.example").read_text(encoding="utf-8")
        self.assertCountEqual(re.findall(r"^#?(OPEN_NET_[A-Z0-9_]+)=", example, re.M),
                              [row["variable"] for row in settings])

    def test_settings_links_resolve_from_repository_root(self):
        rows = {row["flag"]: row["description"] for row in sitegen.read_settings(ROOT)}
        self.assertIn("](docs/xlive.md)", rows["-xlive"])
        self.assertIn("](docs/api.md#sign-in-passes)", rows["-pass-key-file"])

    def test_missing_settings_table(self):
        (self.f.root / "docs/running.md").write_text("# t\n")
        code, _, err = self.f.run()
        self.assertEqual(code, 1)
        self.assertIn("no settings table", err)

    def test_real_repository_builds(self):
        # CI runs python3 tools/site.py on every pull request as a build check; it does not compare the result with the
        # committed site/, which the site: regenerate pull request brings up to date after a merge.
        data, outputs = real_build()
        self.assertEqual(sitegen.check_sources(ROOT, outputs), [])
        self.assertEqual(set(outputs), {sitegen.OUT_HTML, sitegen.OUT_JSON, sitegen.OUT_ACTION, sitegen.OUT_DISCUSS,
                                        sitegen.OUT_BADGE, sitegen.ICON, sitegen.OUT_DOCS, sitegen.OUT_DOCS_JSON,
                                        sitegen.OUT_DOCS_JS})
        self.assertTrue(data["features"])


# ---------------------------------------------------------------- colour contrast (WCAG 2.x) from docs/art/palette.json and site/style.css

def _lum(hexcolour):
    chans = [int(hexcolour[i:i + 2], 16) / 255 for i in (1, 3, 5)]
    lin = [c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4 for c in chans]
    return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2]


def contrast(a, b):
    la, lb = sorted((_lum(a), _lum(b)), reverse=True)
    return (la + 0.05) / (lb + 0.05)


# Every pair a text colour is drawn in: (text role, background role). A role is a CSS variable of site/style.css.
TAGS = ("ok", "warn", "unv", "info", "plan", "dim", "bad")
TEXT_PAIRS = (
    [("text", "page"), ("text", "panel"), ("text", "hover"), ("text", "raised")]
    + [("strong", bg) for bg in ("page", "panel", "raised", "select", "hover")]
    + [("muted", bg) for bg in ("page", "panel", "raised")]
    + [("c-cmd", "panel")]
    + [("link", "page"), ("c-h1", "page"), ("c-h1", "raised"), ("c-h2", "page"), ("c-h3", "page"), ("c-cmd", "page"),
       ("c-prompt", "page"), ("c-code", "panel"), ("c-id", "page"), ("c-err", "page"), ("c-key", "raised"), ("page", "strong")]
    + [("tt-" + t, "page") for t in TAGS]
    # the numbered output: syntax colours, gutter numbers, header
    + [("c-num", "page"), ("c-opt", "page"), ("c-env", "page"), ("c-label", "page")]
)

# Non-text UI (WCAG 1.4.11, 3:1): (the role drawn, the background beside it). The file frame and the gutter rule are `line` on the
# page; the focus ring is `strong` on every background a focusable sits on.
NONTEXT_PAIRS = (
    [("line", "page")]
    + [("strong", bg) for bg in ("page", "panel", "raised", "hover")]
)


def _css_roles(css, mode):
    """The role -> palette slot map of one mode; the copies of a mode must agree."""
    blocks = re.findall(r"/\* roles:%s \*/(.*?)/\* /roles \*/" % mode, css, re.S)
    maps = [dict(re.findall(r"--([a-z0-9-]+):\s*var\(--([a-z0-9]+)\)", b)) for b in blocks]
    return blocks, maps


class DiscordBadgeTest(unittest.TestCase):
    """site/discord-badge.svg: generated in the palette's colours, safe, linked from the home page, and legible."""

    def setUp(self):
        self.f = Fixture()
        self.addCleanup(self.f.tmp.cleanup)

    def test_badge_is_written_in_the_palette_colours_and_checked(self):
        self.assertEqual(self.f.run()[0], 0)
        svg = self.f.read("site/discord-badge.svg").decode()
        self.assertEqual({m.lower() for m in re.findall(r'fill="(#[0-9a-fA-F]{6})"', svg)}, {"#777777", "#111111", "#00ff00", "#eeeeee", "#000000"})
        self.assertEqual(sitegen.badge_svg({t: PALETTE["modes"]["dark"][t] for t in sitegen.BADGE_TOKENS})[0], svg)
        self.assertEqual(self.f.run("--check")[0], 0)
        (self.f.root / "site/discord-badge.svg").write_text(svg.replace("#777777", "#778888"))
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("site/discord-badge.svg is not what the sources generate", err)
        (self.f.root / "site/discord-badge.svg").unlink()
        self.assertIn("site/discord-badge.svg is missing", self.f.run("--check")[2])

    def test_unsafe_badge_text_is_refused(self):
        for bad, word in ((sitegen.badge_svg({t: "#000000" for t in sitegen.BADGE_TOKENS})[0].replace("</svg>", "<script>x</script></svg>"), "<script>"),
                          ('<svg xmlns="http://www.w3.org/2000/svg"><image href="https://x.example/a.png"/></svg>', "not allowed"),
                          ('<svg xmlns="http://www.w3.org/2000/svg"><rect fill="#123456"/></svg>', "not in docs/art/palette.json")):
            problems = []
            sitegen.check_icon(self.f.root, problems, sitegen.OUT_BADGE, bad)
            self.assertTrue(any(word in p for p in problems), (word, problems))

    def test_a_palette_without_the_tokens_is_a_clear_error(self):
        (self.f.root / "docs/art/palette.json").write_text(json.dumps({"modes": {"dark": {"bg0": "#000000", "fg0": "#ffffff"}}}))
        code, _, err = self.f.run()
        self.assertEqual(code, 1)
        self.assertIn("needs bg0, bg1, fg1, grey1, green for the Discord badge", err)

    def test_home_page_links_the_badge_and_loads_nothing_outside(self):
        self.f.run()
        page = self.f.read("site/index.html").decode()
        m = re.search(r'<p class="discord"><a href="([^"]+)"><img src="([^"]+)" width="(\d+)" height="(\d+)" alt="([^"]+)"></a> <span>([^<]+)</span></p>', page)
        self.assertIsNotNone(m, "the footer has no badge link")
        href, src, w, h, alt, text = m.groups()
        self.assertEqual((href, src), (sitegen.DISCORD_URL, "discord-badge.svg"))
        self.assertTrue(alt.startswith("Join the open-net Discord"))
        self.assertIn("unofficial", text)
        bw, bh = sitegen.badge_svg({t: "#000000" for t in sitegen.BADGE_TOKENS})[1]
        self.assertEqual((int(w), int(h)), (2 * bw, 2 * bh))
        self.assertIn(html.escape("img-src 'self' data:"), page)  # the policy still allows no image from another site
        self.assertEqual([u for u in re.findall(r'<img[^>]+src="([^"]+)"', page) if "//" in u], [])

    def test_other_pages_do_not_carry_the_badge(self):
        self.f.run()
        for rel in ("site/action.html", "site/discuss.html"):
            self.assertNotIn("discord-badge", self.f.read(rel).decode(), rel)

    def test_real_badge_is_current_safe_and_legible(self):
        problems = []
        text = sitegen.render_badge(ROOT)
        sitegen.check_icon(ROOT, problems, sitegen.OUT_BADGE, text)
        self.assertEqual(problems, [])
        dark = json.loads((ROOT / "docs/art/palette.json").read_text(encoding="utf-8"))["modes"]["dark"]
        self.assertGreaterEqual(contrast(dark["fg1"], dark["bg1"]), 4.5)   # DISCORD
        self.assertGreaterEqual(contrast(dark["bg0"], dark["green"]), 4.5)  # JOIN
        self.assertGreaterEqual(contrast(dark["grey1"], dark["bg0"]), 3.0)  # the frame against the page
        self.assertEqual(sitegen.DISCORD_URL, "https://discord.gg/W8fMT78Q7k")
        self.assertIn(sitegen.DISCORD_URL, (ROOT / "README.md").read_text(encoding="utf-8"))  # the README gives the same invite


class ContrastTest(unittest.TestCase):
    css = (ROOT / "site/style.css").read_text(encoding="utf-8")
    modes = json.loads((ROOT / "docs/art/palette.json").read_text(encoding="utf-8"))["modes"]

    def resolve(self, mode):
        """Map every role to a hex colour for a mode (palette slots, shared roles, mode roles)."""
        start = self.css.index("/* Roles that do not change")
        shared = dict(re.findall(r"--([a-z0-9-]+):\s*var\(--([a-z0-9]+)\)", self.css[start:self.css.index("/* Text roles.")]))
        blocks, maps = _css_roles(self.css, mode)
        self.assertEqual(len(blocks), 1, mode)
        roles = dict(shared, **maps[0])
        palette = self.modes[mode]
        return {r: palette[slot] for r, slot in roles.items() if slot in palette}

    def test_every_text_pair_is_at_least_4_5(self):
        for mode in ("dark",):
            r = self.resolve(mode)
            for fg, bg in TEXT_PAIRS:
                self.assertIn(fg, r, f"{mode}: no role {fg}")
                self.assertIn(bg, r, f"{mode}: no role {bg}")
                ratio = contrast(r[fg], r[bg])
                self.assertGreaterEqual(ratio, 4.5, f"{mode}: {fg} {r[fg]} on {bg} {r[bg]} is {ratio:.2f}:1")

    def test_every_non_text_pair_is_at_least_3(self):
        for mode in ("dark",):
            r = self.resolve(mode)
            for fg, bg in NONTEXT_PAIRS:
                ratio = contrast(r[fg], r[bg])
                self.assertGreaterEqual(ratio, 3.0, f"{mode}: {fg} {r[fg]} beside {bg} {r[bg]} is {ratio:.2f}:1")

    def test_output_frame_uses_the_checked_roles(self):
        # The frame and the gutter rule are drawn in `line`; the gutter numbers are `muted` text.
        for rule in (".tui-out .file {", ".tui-out .file-head {", ".tui-out .gut {"):
            block = self.css[self.css.index(rule):].split("}", 1)[0]
            self.assertRegex(block, r"border-(?:top|bottom|right): 1px solid var\(--line\)", rule)
        gut = self.css[self.css.index(".tui-out .gut {"):].split("}", 1)[0]
        self.assertIn("color: var(--muted)", gut)
        self.assertIn("user-select: none", gut)
        self.assertIn(".tui-out .gut::before { content: attr(data-n); }", self.css)
        self.assertIn("border: 1px solid var(--line)", self.css[self.css.index(".tui .chip {"):].split("}", 1)[0])

    def test_stylesheet_text_colours_are_all_covered(self):
        # Every `color: var(--x)` in the stylesheet (not border-color and so on) must be a role in the pair table above.
        covered = {fg for fg, _ in TEXT_PAIRS}
        used = set(re.findall(r"(?<![-\w])color:\s*var\(--([a-z0-9-]+)\)", self.css))
        self.assertEqual(used - covered, set(), "text colour roles with no contrast pair")
        self.assertIsNone(re.search(r"(?<![-\w])color:[ ]*(?![ ]|var\(|inherit|transparent)", self.css.split("@media print")[0]), "a literal text colour")

    def test_every_palette_slot_is_used(self):
        outside = re.sub(r"/\* palette:\w+ \*/.*?/\* /palette \*/", "", self.css, flags=re.S)
        for slot in self.modes["dark"]:
            self.assertIn(f"var(--{slot})", outside, f"--{slot} has no job in site/style.css")



class BannerTest(unittest.TestCase):
    def test_banner_is_decorative_and_has_no_theme_switch(self):
        f = Fixture()
        self.addCleanup(f.tmp.cleanup)
        f.run()
        page = f.read("site/index.html").decode()
        self.assertIn('<svg class="banner"', page)
        self.assertIn('aria-hidden="true"', page.split('<svg class="banner"', 1)[1].split(">", 1)[0])
        for cls in ("bn-frame", "bn-name", "banner-side"):
            self.assertIn(cls, page)
        side = page.split('<svg class="banner-side"', 1)[1].split("</svg>", 1)[0]
        self.assertIn('aria-hidden="true"', side)
        # the name is drawn as paths (no text, so no font to cut it off), and there is no caption
        for svg in (page.split('<svg class="banner"', 1)[1].split("</svg>", 1)[0], side):
            self.assertNotIn("<text", svg)
            self.assertNotIn("letter-spacing", svg)
        self.assertNotIn("theme", page.lower().replace("color-scheme", ""))
        self.assertIsNone(re.search(r"\sstyle=|<script>|\son[a-z]+=", page))


class ActionPageTest(unittest.TestCase):
    """site/action.html: four scripted scenarios, drawn from tools/site_action.py, safe for the page's CSP and true to docs/api.md."""

    def page(self):
        f = Fixture()
        self.addCleanup(f.tmp.cleanup)
        f.run()
        return f.read("site/action.html").decode()

    def test_four_scenarios_each_with_a_diagram_and_numbered_steps(self):
        page = self.page()
        for sid in ("direct", "punch", "relayed", "blocked"):
            sec = page.split(f'<section id="{sid}">', 1)[1].split("</section>", 1)[0]
            self.assertIn('<svg class="action-diagram"', sec)
            self.assertIn('role="img"', sec)
            self.assertIn('<ol class="steps">', sec)
            self.assertGreaterEqual(sec.count("<li>"), 8)
        self.assertEqual(page.count("<section "), 5)

    def test_one_same_origin_script_no_inline_style_no_remote_load(self):
        page = self.page()
        self.assertEqual(re.findall(r"<script\b[^>]*>", page), ['<script src="action.js" defer>', '<script src="nav.js" defer>'])
        self.assertIn("script-src &#x27;self&#x27;", page)
        self.assertIsNone(re.search(r"\sstyle=|\son[a-z]+=", page))
        self.assertIsNone(re.search(r"(?:src|href)=\"https?://(?!github\.com/)", page))

    def test_only_documentation_addresses(self):
        text = "\n".join(str(v) for s in site_action.SCENARIOS for v in (s["summary"],)) + site_action.SERVER + site_action.PLAYER_A + site_action.PLAYER_B
        for ip in re.findall(r"\b\d{1,3}(?:\.\d{1,3}){3}\b", self.page() + text):
            self.assertRegex(ip, r"^(192\.0\.2|198\.51\.100|203\.0\.113)\.\d{1,3}$", ip)

    def test_every_message_name_is_in_the_api_doc(self):
        api = (ROOT / "docs/api.md").read_text(encoding="utf-8")
        names = {m for s in site_action.SCENARIOS for (_, _, m, _) in s["steps"] if m}
        self.assertTrue(names)
        for name in sorted(names):
            self.assertRegex(api, r"\b%s\b" % re.escape(name), f"{name} is not in docs/api.md")

    def test_steps_name_known_parties_and_have_captions(self):
        for s in site_action.SCENARIOS:
            for src, dst, msg, caption in s["steps"]:
                self.assertIn(src, site_action.WHO)
                self.assertIn(dst, site_action.WHO)
                self.assertTrue(caption.strip(), s["id"])
                self.assertRegex(msg, r"^([A-Z][A-Z_]*)?$")
            for key in s["edges"]:
                self.assertIn(key, site_action.EDGES)

    def test_script_data_is_complete_and_inside_the_diagram(self):
        f = Fixture()
        self.addCleanup(f.tmp.cleanup)
        f.run()
        scenarios = json.loads(f.read("site/data.json"))["action"]["scenarios"]
        self.assertEqual([s["id"] for s in scenarios], [s["id"] for s in site_action.SCENARIOS])
        for s in scenarios:
            for st in s["steps"]:
                self.assertIn(st["kind"], ("tcp", "udp", "direct", "relay", "note"), s["id"])
                self.assertEqual(len(st["path"]) == 0, st["kind"] == "note", f"{s['id']}: {st['message']}")
                for x, y in st["path"]:
                    self.assertTrue(0 <= x <= 660 and 0 <= y <= 260, f"{s['id']}: {st['message']} leaves the diagram")
                if st["lost"]:
                    self.assertEqual(st["message"], "PUNCH")
        lost = [(s["id"], st["message"]) for s in scenarios for st in s["steps"] if st["lost"]]
        self.assertEqual(lost, [("relayed", "PUNCH"), ("blocked", "PUNCH")])

    def test_script_has_no_dynamic_code_or_style_writes(self):
        js = (ROOT / "site/action.js").read_text(encoding="utf-8")
        for bad in ("eval(", "new Function", "innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "XMLHttpRequest", "WebSocket",
                    "sendBeacon", "document.cookie", "localStorage", "sessionStorage", "indexedDB", "import(", "setAttribute('style'", ".style."):
            self.assertNotIn(bad, js)
        self.assertEqual(js.count("fetch("), 1)
        self.assertIn("fetch('data.json'", js)
        # a hash such as #constructor must not find a scenario in an object's prototype
        self.assertIn("views = Object.create(null)", js)
        self.assertIn("tabBtns = Object.create(null)", js)

    def test_home_page_links_to_it(self):
        f = Fixture()
        self.addCleanup(f.tmp.cleanup)
        f.run()
        self.assertIn('<a href="action.html">in action</a>', f.read("site/index.html").decode())


class FileFrameCssTest(unittest.TestCase):
    """The newest answer of the terminal view fills the pane and its gutter rule runs to the bottom, like a file open in a viewer."""

    css = (ROOT / "site/style.css").read_text(encoding="utf-8")

    def test_last_file_fills_the_pane_and_the_gutter_rule_reaches_the_bottom(self):
        self.assertIn(".tui-out .file:last-child { flex: 1 0 auto;", self.css)
        self.assertIn(".tui-out .file:last-child .file-body { flex: 1; }", self.css)
        body = self.css.split(".tui-out .file-body {", 1)[1].split("}", 1)[0]
        self.assertIn("var(--line)", body)
        self.assertIn("calc(var(--gw) - 1px)", body)
        self.assertIn("1px 100% no-repeat", body)
        out = self.css.split(".tui-out {", 1)[1].split("}", 1)[0]
        self.assertIn("display: flex", out)


class DiscussPageTest(unittest.TestCase):
    """site/discuss.html is the one page that may load from another site (giscus.app), after a click; no other page may."""

    def setUp(self):
        f = Fixture()
        self.addCleanup(f.tmp.cleanup)
        f.run()
        self.f = f
        self.page = f.read("site/discuss.html").decode()

    def csp(self, page):
        return html.unescape(re.search(r'http-equiv="Content-Security-Policy" content="([^"]*)"', page).group(1))

    def test_csp_is_the_strict_one_plus_giscus_for_script_style_and_frame(self):
        strict = sitegen.CSP
        self.assertEqual(self.csp(self.page), sitegen.CSP_DISCUSS)
        directives = dict(d.strip().split(" ", 1) for d in sitegen.CSP_DISCUSS.split(";"))
        self.assertEqual(directives["script-src"], "'self' https://giscus.app")
        self.assertEqual(directives["style-src"], "'self' https://giscus.app")
        self.assertEqual(directives["frame-src"], "https://giscus.app")
        for name in ("default-src", "img-src", "connect-src"):
            self.assertEqual(directives[name], dict(d.strip().split(" ", 1) for d in strict.split(";"))[name])
        self.assertNotIn("unsafe", sitegen.CSP_DISCUSS)
        self.assertEqual(len(directives), 6)

    def test_other_pages_keep_the_strict_csp_and_never_name_giscus(self):
        for rel in ("site/index.html", "site/action.html"):
            page = self.f.read(rel).decode()
            self.assertEqual(self.csp(page), sitegen.CSP, rel)
            self.assertNotIn("giscus.app", self.csp(page), rel)
            self.assertNotIn("giscus", page.replace("discuss.html", ""), rel)

    def test_no_script_tag_names_another_site_and_nothing_loads_before_the_click(self):
        scripts = re.findall(r"<script\b[^>]*>", self.page)
        self.assertEqual(scripts, ['<script src="discuss.js" defer>', '<script src="nav.js" defer>'])
        self.assertNotIn("<iframe", self.page)
        self.assertIsNone(re.search(r"\sstyle=|\son[a-z]+=|<style|<img|<object|<embed|<form", self.page))
        for tagtext in re.findall(r"<(?:link|script)\b[^>]*>", self.page):
            self.assertIsNone(re.search(r'(?:src|href)="(?:[a-z]+:)?//|(?:src|href)="https?:', tagtext), tagtext)
        self.assertIsNone(re.search(r'(?:src|href)="https?://(?!github\.com/|giscus\.app/)', self.page))

    def test_button_carries_the_settings_and_the_page_says_what_loads(self):
        self.assertIn('id="discuss-load"', self.page)
        for k, v in sitegen.GISCUS.items():
            self.assertIn(f'data-giscus-{k}="{v}"', self.page)
        self.assertIn("Nothing is requested from giscus.app or GitHub until you press the button", self.page)
        self.assertIn(sitegen.DISCUSSIONS_URL, self.page)
        self.assertEqual(self.page.count("<h1"), 1)

    def test_home_page_links_to_it(self):
        self.assertIn('<a href="discuss.html">discuss</a>', self.f.read("site/index.html").decode())

    def test_missing_script_is_reported(self):
        (self.f.root / "site/discuss.js").unlink()
        self.assertIn("site/discuss.js is missing", self.f.run("--check")[2])


class DocsPageTest(unittest.TestCase):
    """site/docs/: the docs search of tools/docs_index.py as a page of this site. Generated from tracked files only, the same on every
    run, stamped with the version, under the site's content policy, with no proposal and no path outside the repository."""

    OUT = (sitegen.OUT_DOCS, sitegen.OUT_DOCS_JSON, sitegen.OUT_DOCS_JS)

    def setUp(self):
        self.f = Fixture()
        self.addCleanup(self.f.tmp.cleanup)
        code, out, err = self.f.run()
        self.assertEqual(code, 0, err)

    def outputs(self):
        return {rel: self.f.read(rel) for rel in self.OUT}

    def test_generated_and_checked(self):
        page = self.f.read(sitegen.OUT_DOCS).decode()
        catalog = json.loads(self.f.read(sitegen.OUT_DOCS_JSON))
        self.assertEqual(self.f.read(sitegen.OUT_DOCS_JS), (HERE / "docs_index.js").read_bytes())
        # The catalog is published once, as catalog.json, which search.js loads; the page lists the guides for readers without script.
        self.assertNotIn('id="catalog"', page)
        self.assertLess(len(page), 64 * 1024)
        self.assertIn('<li><a href="https://github.com/undecuple/open-net/blob/main/docs/guide.md">A guide</a>', page)
        kinds = {r["kind"] for r in catalog["records"]}
        self.assertEqual(kinds, {"api", "guide", "feature"})
        heading = [r for r in catalog["records"] if r.get("heading") == "Rooms and codes"]
        self.assertEqual([(r["path"], r["anchor"]) for r in heading], [("docs/guide.md", "rooms-and-codes")])
        # A header change (a line moves) makes --check fail until the site is regenerated.
        header = self.f.root / "client/psnr_room.h"
        header.write_bytes(b"\n" + header.read_bytes())
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn(f"{sitegen.OUT_DOCS_JSON} is not what the sources generate", err)
        self.assertNotIn(sitegen.OUT_DOCS + " ", err)  # the page holds no line numbers, only the guide list
        self.assertEqual(self.f.run()[0], 0)
        self.assertEqual(self.f.run("--check")[0], 0)
        (self.f.root / sitegen.OUT_DOCS_JS).unlink()
        self.assertIn(f"{sitegen.OUT_DOCS_JS} is missing", self.f.run("--check")[2])

    def test_deterministic_and_stamped_with_the_version(self):
        first = self.outputs()
        self.f.run()
        self.assertEqual(first, self.outputs())
        catalog = json.loads(first[sitegen.OUT_DOCS_JSON])
        self.assertEqual(catalog["revision"], "0.1.0")  # VERSION, not a commit
        text = b"".join(first.values()).decode()
        self.assertIsNone(re.search(r"\b20[0-9]{2}-[0-9]{2}-[0-9]{2}\b|\b[0-9]{2}:[0-9]{2}:[0-9]{2}\b", text))
        self.assertIsNone(re.search(r"\b[0-9a-f]{7,40}\b", catalog["revision"]))

    def test_only_tracked_docs_and_no_proposal(self):
        first = self.outputs()
        (self.f.root / "docs/private-draft.md").write_text("# Private draft\n", encoding="utf-8")
        (self.f.root / "docs/sub").mkdir()
        (self.f.root / "docs/sub/private-draft.md").write_text("# Private draft\n", encoding="utf-8")
        self.assertEqual(self.f.run()[0], 0)
        self.assertEqual(first, self.outputs())
        for rel, data in first.items():
            self.assertNotIn("Private draft", data.decode(), rel)
        for root, files in ((self.f.root, first), (ROOT, {rel: real_outputs()[rel] for rel in self.OUT})):
            records = json.loads(files[sitegen.OUT_DOCS_JSON])["records"]
            self.assertFalse([r for r in records if r["kind"] == "proposal" or "label" in r], root)
            self.assertNotIn(docs_index.PROPOSAL, files[sitegen.OUT_DOCS].decode(), root)
            self.assertNotIn('<button value="proposal"', files[sitegen.OUT_DOCS].decode(), root)

    def test_refuses_to_build_outside_a_git_checkout(self):
        import shutil
        shutil.rmtree(self.f.root / ".git")
        code, _, err = self.f.run("--check")
        self.assertEqual(code, 1)
        self.assertIn("Git checkout", err)

    def test_no_absolute_paths(self):
        for root, files in ((self.f.root, self.outputs()), (ROOT, {rel: real_outputs()[rel] for rel in self.OUT})):
            text = b"".join(files.values()).decode()
            for private in (str(root), str(ROOT), "file:"):
                self.assertNotIn(private, text, private)
            # no catalog value is an absolute path (POSIX or Windows)
            self.assertIsNone(re.search(r'":"(?:/|[A-Za-z]:)', files[sitegen.OUT_DOCS_JSON].decode()))
            for row in json.loads(files[sitegen.OUT_DOCS_JSON])["records"]:
                path = row["path"]
                self.assertFalse(path.startswith("/") or "\\" in path or ".." in path.split("/"), path)
                self.assertTrue((root / path).is_file(), path)

    def test_csp_scripts_and_no_inline_code(self):
        page = self.f.read(sitegen.OUT_DOCS).decode()
        self.assertIn(f'<meta http-equiv="Content-Security-Policy" content="{html.escape(sitegen.CSP)}">', page)
        self.assertNotIn("&#x27;unsafe", page)
        self.assertNotIn("giscus", page)
        self.assertEqual(re.findall(r"<script\b[^>]*>", page),
                         ['<script src="search.js" defer>', '<script src="../nav.js" defer>'])
        self.assertIsNone(re.search(r"\sstyle=|<style|\son[a-z]+=", page))
        self.assertEqual(page.count("<h1"), 1)
        self.assertEqual(page.count('<nav class="pagenav"'), 2)
        self.assertEqual(page.count('<a class="pn" href="../index.html">&larr; Main page</a>'), 2)

    def test_links_are_relative_or_to_the_public_repository(self):
        page = self.f.read(sitegen.OUT_DOCS).decode()
        catalog = json.loads(self.f.read(sitegen.OUT_DOCS_JSON))
        guides = 0
        for attr, url in re.findall(r'\s(href|src)="([^"]*)"', page):
            if url.startswith(catalog["source_base"] + "/docs/"):  # the guide list for readers without script
                guides += 1
                self.assertTrue((self.f.root / url.removeprefix(catalog["source_base"] + "/")).is_file(), url)
                continue
            self.assertFalse(re.match(r"[a-z][a-z0-9+.-]*:|//", url, re.I), url)
            self.assertTrue((self.f.root / "site/docs" / url.split("#")[0]).exists() or url.startswith("#"), url)
        self.assertEqual(guides, len([r for r in catalog["records"] if r["kind"] == "guide" and "sections" in r]))
        self.assertEqual(catalog["source_base"], features.REPO_URL + "/blob/main")
        self.assertEqual(features.REPO_URL, "https://github.com/undecuple/open-net")

    def test_the_other_pages_link_to_it(self):
        index = self.f.read("site/index.html").decode()
        quick = index.split('<nav class="quick"', 1)[1].split("</nav>", 1)[0]
        self.assertIn('<a href="docs/index.html">docs search</a>', quick)
        docs = index.split('<section id="docs">', 1)[1].split("</section>", 1)[0]
        self.assertIn('<a href="docs/index.html">Search the docs</a>', docs)
        for rel in ("site/action.html", "site/discuss.html"):
            self.assertIn('<a href="docs/index.html">docs search</a>', self.f.read(rel).decode(), rel)

    def test_the_command_line_writer_is_not_used_and_still_refuses_the_checkout(self):
        from unittest import mock
        with mock.patch.object(docs_index, "build", side_effect=AssertionError("site.py must not call the CLI writer")):
            self.assertEqual(self.f.run()[0], 0)
        for out in (ROOT / "site/docs", ROOT / "site/docs-test"):
            err = io.StringIO()
            with mock.patch.object(docs_index, "catalog", side_effect=AssertionError("accepted in-tree output")), \
                    contextlib.redirect_stderr(err), self.assertRaises(SystemExit) as exit_status:
                docs_index.main(["--no-doxygen", "--out", str(out)])
            self.assertEqual(exit_status.exception.code, 2)
            self.assertIn("outside the repository", err.getvalue())
        self.assertFalse((ROOT / "site/docs-test").exists())

    def test_real_page_script_is_safe(self):
        js = real_build()[1][sitegen.OUT_DOCS_JS]
        for bad in ("innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "new Function", "document.write",
                    "XMLHttpRequest", "localStorage", "sessionStorage", "document.cookie", "sendBeacon", ".style.", "import("):
            self.assertNotIn(bad, js, bad)
        # The one request: the catalog beside the page, on the same origin.
        self.assertEqual(re.findall(r"\bfetch\([^)]*\)", js), ["fetch('catalog.json', {credentials: 'same-origin'})"])

    def test_feature_tags_match_the_main_page(self):
        js = real_build()[1][sitegen.OUT_DOCS_JS]
        table = re.search(r"const STATUS_TAG = \{(.*?)\};", js, re.S)[1]
        self.assertEqual(dict(re.findall(r"'?([a-z-]+)'?: '([a-z]+)'", table)), sitegen.TAG_CLASS)
        self.assertEqual(set(sitegen.TAG_CLASS), set(features.STATUS))

    def test_stylesheet_has_the_search_rules(self):
        css = (ROOT / "site/style.css").read_text(encoding="utf-8")
        for sel in (".dsearch input {", ".dsearch button {", '.dsearch .filters button[aria-pressed="true"] {',
                    ".dsearch #results li {", ".dsearch #results mark {", ".dsearch select {", ".dsearch .more {", ".dsearch .nothing {",
                    ".dsearch button:focus-visible {", ".dsearch select:focus-visible {", ".dsearch input:focus-visible {"):
            self.assertIn(sel, css)
        button = css.split(".dsearch button {", 1)[1].split("}", 1)[0]
        self.assertIn("border: 1px solid var(--line)", button)


class PlainLayoutTest(unittest.TestCase):
    """The plain pages follow the undecuple page: one block of key and value rows and one of links under the banner, no sticky bar;
    the terminal view hides that block and keeps outlined buttons and tabs."""

    def setUp(self):
        f = Fixture()
        self.addCleanup(f.tmp.cleanup)
        f.run()
        self.pages = {rel: f.read(rel).decode() for rel in ("site/index.html", "site/action.html", "site/discuss.html",
                                                             "site/docs/index.html")}
        self.css = (ROOT / "site/style.css").read_text(encoding="utf-8")

    def test_every_page_has_one_hidden_h1_a_key_box_and_a_link_box_and_no_title_bar(self):
        for rel, page in self.pages.items():
            self.assertEqual(page.count("<h1"), 1, rel)
            self.assertIn('<h1 class="sr">', page, rel)
            self.assertEqual(page.count('<div class="top">'), 1, rel)
            self.assertEqual(page.count('<nav class="nfo"'), 1, rel)
            self.assertEqual(page.count('<nav class="quick"'), 1, rel)
            self.assertIn('<span class="k">version</span>', page, rel)
            self.assertNotIn('class="bar', page, rel)
            self.assertNotIn("sticky", page, rel)
            # the banner stays a direct child of the body, so the terminal view can be put right after it
            self.assertLess(page.index('<svg class="banner"'), page.index('<div class="top">'), rel)

    def test_index_links_every_section_and_the_other_pages(self):
        page = self.pages["site/index.html"]
        quick = page.split('<nav class="quick"', 1)[1].split("</nav>", 1)[0]
        for slug in re.findall(r'<section id="([a-z]+)">', page):
            self.assertIn(f'<a href="#{slug}">', quick, slug)
        self.assertIn('<a href="action.html">in action</a>', quick)
        self.assertIn('<a href="discuss.html">discuss</a>', quick)

    def test_detached_pages_offer_the_main_page_and_a_hidden_previous_page_button(self):
        for rel in ("site/action.html", "site/discuss.html"):
            page = self.pages[rel]
            self.assertEqual(page.count('<nav class="pagenav"'), 2, rel)  # above and below the content
            self.assertEqual(page.count('<a class="pn" href="index.html">&larr; Main page</a>'), 2, rel)
            self.assertEqual(page.count('<button type="button" class="pn prev-page" hidden>'), 2, rel)
        index = self.pages["site/index.html"]
        self.assertNotIn("pagenav", index)
        self.assertNotIn("nav.js", index)
        self.assertEqual(re.findall(r"<script\b[^>]*>", index), ['<script src="terminal.js" defer>'])

    def test_action_legend_entries_are_outlined_boxes(self):
        legend = self.css.split(".legend .lg {", 1)[1].split("}", 1)[0]
        self.assertIn("border: 1px solid var(--line)", legend)
        for kind in ("tcp", "direct", "blocked", "relay"):
            rule = self.css.split(f".legend .lg-{kind} {{", 1)[1].split("}", 1)[0]
            self.assertIn("border-color: var(--t-", rule, kind)

    def test_terminal_view_hides_the_block_and_has_outlined_buttons_and_tabs(self):
        self.assertIn("html.tui-on:not(.plain) :is(.top, main, .skip, .totop) { display: none; }", self.css)
        for sel in (".tui .fk", ".tui-menu .mi", ".tui .tui-plain", ".tui .chip"):
            rule = re.search(re.escape(sel) + r"(?:, [^{]*)? \{([^}]*)\}", self.css)
            self.assertIsNotNone(rule, sel)
        for sel in (".tui .fk {", ".tui-menu .mi {", ".tui-plain, .tui .tui-plain {", ".tui .chip {"):
            body = self.css.split(sel, 1)[1].split("}", 1)[0]
            self.assertIn("border: 1px solid var(--line)", body, sel)


class AutocompleteMarkupTest(unittest.TestCase):
    def test_listbox_is_made_by_script_only(self):
        page = real_build()[1][sitegen.OUT_HTML]
        for needle in ("combobox", "listbox", "tui-list", "tui-input", "aria-activedescendant"):
            self.assertNotIn(needle, page)
        js = (ROOT / "site/terminal.js").read_text(encoding="utf-8")
        for needle in ("'combobox'", "'listbox'", "'option'", "aria-activedescendant"):
            self.assertIn(needle, js)
        css = (ROOT / "site/style.css").read_text(encoding="utf-8")
        self.assertIn(".tui-list", css)
        self.assertNotIn("transition", css)


if __name__ == "__main__":
    unittest.main()
