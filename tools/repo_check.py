#!/usr/bin/env python3
"""Offline checks for tracked repository layout, Markdown links and config paths.

Run: python3 tools/repo_check.py [--root DIR]

The layout policy is the target repository's tracked tools/repo_layout.json.
Inventory comes from git ls-files; every input read must resolve to a tracked file
inside the checkout, and untracked files cannot satisfy links or config references.
Markdown supports inline/image links (balanced destination parentheses, optional
single-line titles), full/collapsed/defined shortcut references with single-line
definitions, ATX/setext
headings, HTML id/name anchors and GitHub duplicate heading suffixes. Fenced and
inline code and HTML comments are excluded. Bare code spans are examples, not
links. HTML href, raw HTML headings, MDX and Markdown extensions are out of scope.
Fragments are checked for Markdown targets only; other file types check existence.

Tested-scope rule: when docs/connecting.md is tracked, its "What has been tested" section says that each result covers
only its own build, mode and network (TESTED_SCOPE), and every table row about a game's port (its claim says "port of")
states "Network path:" with the path its traffic took, or "Network path: not measured".

Config checking is deliberately lexical, not a YAML or shell interpreter. It
checks literal paths beginning with an allowed repository directory in workflow
scalars/run blocks, explicit ./ or ../ file paths with suffixes, working-directory, local uses,
Dockerfile file/context, and Dependabot directory/directories (plain or quoted
scalars, flow lists or block lists). Globs must match tracked paths. Expressions,
variables, URLs and generated artifact paths such as dist/ are excluded. Simple
quoted literal arguments retain spaces. A standalone `python -m venv LITERAL_PATH`
line declares an output subtree for run references in that job only; declarations
must not overlap tracked files. Undeclared paths under tools/ still require tracked
targets. Shell
cwd changes and computed paths cannot be resolved (literal workflow/job run
defaults and step working-directory overrides are supported); YAML aliases/merges
are not supported; unsupported
syntax in a recognized path field fails with a diagnostic. No commands in a
workflow are executed and no external links are fetched.

Old-name rule: no tracked text file may contain re-psn, re_psn, RE_PSN or re:psn (the name before the open-net rename,
docs/renamed.md) except where OLD_NAME_ALLOWED says so. Each allowlist entry names a file, a directory or a pattern
inside a file, and carries a one-line reason. Matches are reported as file:line. Files that are not UTF-8 text are skipped.

C client files rule: the C client's core is two files, client/psnr.c and client/psnr.h. In tracked Markdown and TSV files
outside site/ (generated) and CHANGELOG.md (history), a line about the C client (one that names the `client-c` feature,
or says "C client: one file" or "one-file C client") may not call it one file or a single file unless it names psnr.h.

Changelog rule: under one version heading of CHANGELOG.md, no entry may say the same as an earlier one. Entries are
compared without their leading label ("Server:", "App, fix:", "**Fixed (C client):**"), bold markers, case and line
breaks, so a copy that a rebase carried back in under another label is caught too.

Release note rule (when VERSION is tracked): the first line of the note under README.md's "Release archives" heading
names the release only inside a <!-- version -->...<!-- /version --> span, and that span says VERSION, so
scripts/bump-version.sh keeps it current. The first paragraph of docs/installing.md's "Install, step by step" section
names no fixed release, since nothing updates it at a bump.
"""

import argparse
from collections import Counter
import fnmatch
from functools import lru_cache
import html
import json
from pathlib import Path
import posixpath
import re
import subprocess
import sys
import unicodedata
from urllib.parse import unquote, urlsplit

POLICY = "tools/repo_layout.json"
DOCS_INDEX = "docs/README.md"
CHANGELOG = "CHANGELOG.md"
CHANGELOG_LABEL = re.compile(r"[^:.]{0,40}:\s+")
CONNECTING = "docs/connecting.md"
TESTED_HEADING = "## What has been tested"
TESTED_SCOPE = "Each result covers only its own build, mode and network"
TITLE_ROW = re.compile(r"\bport of\b", re.IGNORECASE)
NETWORK_PATH = re.compile(r"\bNetwork path: \S")
LABEL = re.compile(r"(?<!\\)\[((?:\\.|[^\[\]\\]|\[[^\[\]]*\])*)\]")
DEFINITION = re.compile(r"^ {0,3}\[([^\]]+)\]:[ \t]*(.*)$", re.MULTILINE)
LINK_TAIL = re.compile(r'''\s*(?:(?:"[^"\n]*"|'[^'\n]*'|\([^\n]*\))\s*)?\)''')
EXTERNAL = re.compile(r"^(?:[a-zA-Z][a-zA-Z0-9+.-]*:|//)")

# The release named in the README's "Release archives" note and the install guide's example (see the module docstring).
VERSION_FILE = "VERSION"
README = "README.md"
INSTALLING = "docs/installing.md"
RELEASE_HEADING = "#### Release archives"
INSTALL_HEADING = "## Install, step by step"
VERSION_SPAN = re.compile(r"<!-- version -->(.*?)<!-- /version -->")
RELEASE_NUMBER = re.compile(r"(?<![\w.])v?[0-9]+\.[0-9]+\.[0-9]+(?!\w|\.[0-9])")

# The name before the open-net rename, in the four spellings the rename used (case-sensitive, as written).
OLD_NAME = re.compile(r"re-psn|re_psn|RE_PSN|re:psn")

# Where the old name may still appear. Each entry is (where, pattern, reason):
#   where    a tracked path ("docs/renamed.md"), a directory prefix ending in "/", or None for every file;
#   pattern  None allows the whole file or directory; a regular expression allows only the text it matches, so another
#            old name on the same line, or elsewhere in the file, still fails;
#   reason   one line saying why the old name has to stay there; a test requires one for every entry.
# Adding an entry is a decision about the rename: say why the old name has to stay.
OLD_NAME_ALLOWED = [
    # whole files
    ("CHANGELOG.md", None, "release history stays as it was written, under the names of the time"),
    ("docs/renamed.md", None, "the rename page: it lists the old names that still work and until when"),
    ("tools/rename_open_net.py", None, "the script that applied the rename; it names what it replaced"),
    ("tools/repo_check.py", None, "this rule and its allowlist have to spell the old names to look for them"),
    ("tools/test_repo_check.py", None, "the rule's tests plant old names to show that it fails on them"),
    ("server/config.go", None, "reads the old RE_PSN_ and PSNR_ settings as aliases until 1.0"),
    ("server/config_test.go", None, "tests the old-setting aliases"),
    ("server/metrics.go", None, "serves the re_psn_ metric names beside open_net_ for 0.18.x"),
    ("server/metrics_test.go", None, "tests the legacy metric names"),
    ("app/internal/addlink/", None, "still reads re-psn:// links until 1.0 (code and tests)"),
    ("app/internal/config/", None, "moves the old re-psn settings folder and re-psn.ini to open-net on first start (code and tests)"),
    # one literal, anywhere
    (None, re.escape("re-psn-app-grant-v1"), "header of the app grant file: a file format, so older games keep working"),
    (None, re.escape("re-psn sign-in pass test vectors") + "|" + re.escape("re-psn sign-in pass vectors 1"),
     "the seed text derives the pass test vectors' key and the format label names that file; renaming either changes published test data"),
    (None, re.escape("Renamed from re-psn"), "title of docs/renamed.md, in the links that point at it"),
    ("site/docs/", re.escape("renamed-from-re-psn"), "the heading anchor of that title, which the docs search page links to"),
    (None, re.escape("RE_PSN_<FLAG>") + "|" + re.escape("RE_PSN_&lt;FLAG&gt;"),
     "the documented old setting-name pattern, which the server still reads (also as the site's HTML writes it)"),
    (None, re.escape('"RE_PSN_"') + "|" + re.escape("`RE_PSN_*`") + "|" + re.escape('"RE_PSN_DB"'),
     "test and tool children drop the old setting names too, since the server still reads them until 1.0"),
    ("app/internal/host/host_test.go", re.escape('"RE_PSN_MAX_CONNS"'),
     "checks that a setting under the old name does not reach the server the app starts"),
    # named lines
    (".github/workflows/release-check.yml", re.escape("s/open-net-/re-psn-/g"), "checks the original archive names on already-published tags"),
    ("server/release_scripts_test.go", re.escape('strings.Replace(name, "open-net-", "re-psn-", 1)'), "recreates the archived asset names in the release metadata fixture"),
    (".github/workflows/container.yml", r"ghcr\.io/\S*re-psn", "keeps tagging the old container image name while people move"),
    ("scripts/install.sh", r"x-scheme-handler/re-psn", "registers the old re-psn:// link scheme beside open-net://"),
    ("scripts/install.sh", r"old re-psn file names", "tells people on pre-0.18 releases which installer to use"),
    ("scripts/test-install.sh", r"x-scheme-handler/re-psn", "checks the desktop entry still handles the old re-psn:// scheme"),
    ("scripts/install.ps1", r"Software\\Classes\\re-psn", "registry key of the old re-psn:// link scheme, still registered and removed"),
    ("scripts/install.ps1", r"old re-psn file names", "tells people on pre-0.18 releases which installer to use"),
    ("app/share/applications/open-net.desktop", r"x-scheme-handler/re-psn", "the desktop entry still handles the old re-psn:// scheme"),
    ("CONTRIBUTING.md", re.escape("(`re-psn`, `re_psn`, `RE_PSN`, `re:psn`)"), "tells contributors which spellings the old-name rule looks for"),
    # old settings files and names kept by #387 (the rename compat fix)
    (".gitignore", None, "keeps ignoring the old settings files (re-psn.env holds the status token) and old build outputs"),
    ("docker/Dockerfile.dockerignore", re.escape("re-psn.env"), "keeps an old settings file out of the image build context"),
    ("deploy/open-net.service", re.escape("/etc/re-psn/re-psn.env") + "|" + re.escape("re-psn.service") + "|" + re.escape("disable --now re-psn"),
     "the unit still reads the old env file, and its header says how to move from the old unit"),
    ("deploy/README.md", re.escape("/etc/re-psn/re-psn.env"), "describes the old env file the unit still reads"),
    ("docs/running.md", re.escape("/etc/re-psn/re-psn.env"), "describes the old env file the unit still reads"),
    ("scripts/check-deploy.sh", re.escape("/etc/re-psn/re-psn.env"), "checks the unit still reads the old env file"),
    ("scripts/install.sh", re.escape("RE_PSN_VERSION"), "the installer still reads the old version variable until 1.0"),
    ("scripts/install.ps1", re.escape("RE_PSN_VERSION"), "the installer still reads the old version variable until 1.0"),
    # the CI composite action keeps the old setting names out of the server's environment
    (".github/actions/server/start.sh", re.escape("RE_PSN_"), "the action removes the old setting names, which the server still reads, from the server's environment"),
    (".github/actions/server/test.sh", re.escape("RE_PSN_RELAY"), "the action's test plants an old setting name to show it is removed"),
    ("docs/ci-action.md", re.escape("RE_PSN_") + "|" + re.escape("uses the re-psn names"), "says the action removes the old setting names, and that the newest release still uses the old file names"),
]
OLD_NAME_COMPILED = [(where, None if pattern is None else re.compile(pattern), reason) for where, pattern, reason in OLD_NAME_ALLOWED]

# The C client files rule (see the module docstring).
CLIENT_C_ID = re.compile(r"(?<![\w-])client-c(?![\w-])")
CLIENT_C_DIRECT = re.compile(r"\bC client(?::| is)? (?:an? )?(?:one|single)[ -]file\b|\b(?:one|single)[ -]file C client\b", re.IGNORECASE)
ONE_FILE = re.compile(r"\b(?:one|single)[ -]file\b", re.IGNORECASE)
CLIENT_C_SKIP = ("site/", "CHANGELOG.md")


def blank(text):
    return re.sub(r"[^\n]", " ", text)


def prose(text, inline=False):
    """Mask code/comments without changing line numbers or match offsets."""
    text = re.sub(r"<!--[\s\S]*?-->", lambda m: blank(m[0]), text)
    lines = text.splitlines(keepends=True)
    fence = None
    for i, line in enumerate(lines):
        match = re.match(r"^ {0,3}(?:> ?)* {0,3}(`{3,}|~{3,})(.*)$", line)
        if fence:
            lines[i] = blank(line)
            if match and match[1][0] == fence[0] and len(match[1]) >= len(fence) and not match[2].strip():
                fence = None
        elif match:
            fence = match[1]
            lines[i] = blank(line)
    text = "".join(lines)
    if inline:
        text = re.sub(r"(?<!`)(`+)(?!`)([\s\S]*?)(?<!`)\1(?!`)", lambda m: blank(m[0]), text)
    return text


def destination(text, start=0):
    """Read a CommonMark-style destination, returning (URL, end offset)."""
    i = start
    while i < len(text) and text[i].isspace():
        i += 1
    if i < len(text) and text[i] == "<":
        end = text.find(">", i + 1)
        if end < 0 or "\n" in text[i:end]:
            raise ValueError("unsupported Markdown destination")
        return text[i + 1:end], end + 1
    begin, depth = i, 0
    while i < len(text):
        char = text[i]
        if char == "\\" and i + 1 < len(text):
            i += 2
            continue
        if char.isspace() or (char == ")" and depth == 0):
            break
        if char == "(":
            depth += 1
        elif char == ")":
            depth -= 1
        i += 1
    if depth:
        raise ValueError("unbalanced Markdown destination")
    return text[begin:i], i


def reference_id(label):
    return " ".join(label.split()).casefold()


def links(text, inherited=None):
    """Yield (line, destination, error); undefined explicit references fail."""
    text = prose(text, inline=True)
    definitions = dict(inherited or {})
    for match in DEFINITION.finditer(text):
        line = text.count("\n", 0, match.start()) + 1
        try:
            value, _ = destination(match[2])
            if not value:
                raise ValueError("unsupported multiline/empty Markdown reference definition")
            definitions.setdefault(reference_id(match[1]), value)
            yield line, value, None
        except ValueError as exc:
            yield line, None, str(exc)
    text = DEFINITION.sub(lambda m: blank(m[0]), text)
    consumed = 0
    for match in LABEL.finditer(text):
        if match.start() < consumed:
            continue
        line = text.count("\n", 0, match.start()) + 1
        if "[" in match[1]:
            for nested_line, value, error in links(match[1], definitions):
                yield line + nested_line - 1, value, error
        end = match.end()
        if end < len(text) and text[end] == "(":
            try:
                value, stop = destination(text, end + 1)
                # A title is optional; anything else is unsupported, not ignored.
                tail = LINK_TAIL.match(text[stop:])
                if not tail:
                    raise ValueError("unsupported Markdown link/title syntax")
                consumed = stop + tail.end()
                yield line, value, None
            except ValueError as exc:
                yield line, None, str(exc)
        elif end < len(text) and text[end] == "[":
            ref = re.match(r"\[([^\]\n]*)\]", text[end:])
            if ref:
                consumed = end + ref.end()
                key = reference_id(ref[1] or match[1])
                if key not in definitions:
                    yield line, None, f"undefined Markdown reference {key!r}"
                else:
                    yield line, definitions[key], None
        elif reference_id(match[1]) in definitions:
            yield line, definitions[reference_id(match[1])], None


def heading_link_text(text, definitions):
    """Render the text of supported links, sharing their destination parser."""
    masked = prose(text, inline=True)
    result, consumed = [], 0
    for match in LABEL.finditer(masked):
        if match.start() < consumed:
            continue
        end = match.end()
        label = text[match.start(1):match.end(1)]
        if end < len(text) and text[end] == "(":
            try:
                _, stop = destination(text, end + 1)
                tail = LINK_TAIL.match(text[stop:])
                if not tail:
                    continue  # links() reports malformed syntax separately.
                end = stop + tail.end()
            except ValueError:
                continue
        elif end < len(text) and text[end] == "[":
            ref = re.match(r"\[([^\]\n]*)\]", text[end:])
            if not ref or reference_id(ref[1] or label) not in definitions:
                continue
            end += ref.end()
        elif reference_id(label) not in definitions:
            continue
        result.append(text[consumed:match.start()])
        result.append(heading_link_text(label, definitions))
        consumed = end
    result.append(text[consumed:])
    return "".join(result)


def heading_slug(text, definitions):
    text = heading_link_text(text, definitions)
    text = re.sub(r"<[^>]*>", "", text)
    # Emphasis delimiters disappear in rendered headings; code contents do not.
    parts = re.split(r"(`+[^`]*`+)", text)
    for i in range(0, len(parts), 2):
        parts[i] = re.sub(r"(?<![\w\\])(_{1,2})(\S(?:.*?\S)?)\1(?!\w)", r"\2", parts[i])
    text = html.unescape("".join(parts)).lower().replace("`", "")
    text = re.sub(r"\\([!\"#$%&'()*+,\-./:;<=>?@\[\]^_`{|}~])", r"\1", text)
    return "".join(c for c in text if c in " -_" or unicodedata.category(c)[0] in "LNM").replace(" ", "-")


def anchors(text):
    result = {slug for _, slug in markdown_headings(text)}
    for tag in re.finditer(r"<[a-zA-Z][^>]*>", prose(text, inline=True)):
        for match in re.finditer(r'''\b(?:id|name)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))''', tag[0], re.I):
            result.add(html.unescape(next(v for v in match.groups() if v is not None)))
    return result


def markdown_headings(text):
    """Yield Markdown headings and their unique fragments in source order."""
    text = prose(text)
    definitions = {reference_id(match[1]) for match in DEFINITION.finditer(prose(text, inline=True))}
    seen = Counter()
    lines = text.splitlines()
    for i, line in enumerate(lines):
        match = re.match(r"^ {0,3}#{1,6}(?:\s+(.*?)\s*|\s*)$", line)
        heading = None
        if match:
            heading = re.sub(r"\s+#+\s*$", "", match[1] or "")
        elif i + 1 < len(lines) and line.strip() and re.fullmatch(r" {0,3}(?:=+|-+)\s*", lines[i + 1]):
            heading = line.strip()
        if heading is not None:
            base = heading_slug(heading, definitions)
            slug = base
            while slug in seen:
                seen[base] += 1
                slug = f"{base}-{seen[base]}"
            seen[slug] += 0
            yield heading, slug


def scalar(value):
    value = value.strip()
    if value.startswith(('"', "'")):
        quote = value[0]
        end = value.find(quote, 1)
        if end < 0 or value[end + 1:].strip():
            raise ValueError("unsupported quoted path scalar")
        return value[1:end]
    if not value or value[0] in "&*!{|>[":
        raise ValueError("unsupported path syntax (use literal scalars/lists)")
    return value


def config_literals(line):
    """Keep simple quoted path arguments whole, without shell execution."""
    line = re.sub(r"(\"[^\"\n]*\"|'[^'\n]*')|(?:^|\s+)#.*$", lambda m: m[1] or "", line)
    line = re.sub(r"\$\{\{.*?\}\}", "DYNAMIC", line)
    token = re.compile(r"\"(?:\\.|[^\"\\])*\"|'[^']*'|[^\s\"'`<>,;|(){}\[\]\\]+")
    for match in token.finditer(line):
        value = match[0]
        if value.startswith(("\"", "'")):
            value = value[1:-1]
        yield value.rstrip(":")


def config_paths(text, directories, dependabot=False, files=()):
    """Yield (line, path, base, error) for a small static YAML/shell subset.

    Mapping indentation identifies workflow/job defaults and step overrides;
    block scalar bodies are opaque strings, never parsed as YAML mappings.
    """
    prefixes = "|".join(re.escape(name) for name in sorted(directories))
    lines = text.splitlines()
    stack, fields = [], []
    step = 0
    i = 0
    while i < len(lines):
        lineno, raw = i + 1, lines[i]
        i += 1
        # A comment starts at # outside quoted scalars; shell quoting is lexical.
        clean = re.sub(r"(\"[^\"\n]*\"|'[^'\n]*')|(?:^|\s+)#.*$", lambda m: m[1] or "", raw)
        if re.match(r"\s*(?:-\s+)?<<:", clean):
            yield lineno, None, "", "unsupported YAML merge; use literal path configuration"
            continue
        field = re.match(r"(\s*)(?:-\s+)?([\w-]+):\s*(.*?)\s*$", clean)
        if not field:
            continue
        column = field.start(2)
        while stack and stack[-1][0] >= column:
            stack.pop()
        if raw.lstrip().startswith("- ") and any(key == "steps" for _, key in stack):
            step += 1
        path = tuple(key for _, key in stack) + (field[2],)
        stack.append((column, field[2]))
        value = field[3]
        if value.startswith(("&", "*")):
            yield lineno, None, "", "unsupported path syntax (YAML anchors/aliases)"
            continue
        if re.fullmatch(r"[|>][+-]?", value):
            body = []
            while i < len(lines) and (not lines[i].strip() or len(lines[i]) - len(lines[i].lstrip()) > column):
                body.append(lines[i])
                i += 1
            value = "\n".join(body)
            lineno += 1
        elif dependabot and field[2] == "directories" and not value:
            body = []
            while i < len(lines) and (not lines[i].strip() or len(lines[i]) - len(lines[i].lstrip()) > column):
                if lines[i].strip():
                    body.append((i + 1, lines[i].strip()))
                i += 1
            for line, item in body:
                try:
                    if not item.startswith("- "):
                        raise ValueError("unsupported Dependabot directory list")
                    yield line, scalar(item[2:]), "", None
                except ValueError as exc:
                    yield line, None, "", str(exc)
            continue
        if field[2] == "run" and "\n" not in value and value.startswith(("\"", "'")):
            try:
                value = scalar(value)
            except ValueError as exc:
                yield lineno, None, "", str(exc)
                continue
        fields.append((lineno, path, step, value))

    defaults, overrides = {}, {}
    for lineno, path, step, value in fields:
        if path[-1] == "working-directory":
            try:
                value = scalar(value)
                job = path[1] if len(path) > 1 and path[0] == "jobs" else None
                if "steps" in path:
                    overrides[step] = value
                elif path[-3:] == ("defaults", "run", "working-directory"):
                    defaults[job] = value
                else:
                    raise ValueError("unsupported working-directory location")
                if not any(c in value for c in "$`"):
                    yield lineno, value, "", None
            except ValueError as exc:
                yield lineno, None, "", str(exc)

    def run_base(path, step):
        job = path[1] if len(path) > 1 and path[0] == "jobs" else None
        return overrides.get(step, defaults.get(job, defaults.get(None, "")))

    generated = {}
    for lineno, path, step, value in fields:
        if path[-1] != "run" or "defaults" in path:
            continue
        job = path[1] if len(path) > 1 and path[0] == "jobs" else None
        base = run_base(path, step)
        for offset, line in enumerate(value.splitlines()):
            words = list(config_literals(line))
            if len(words) < 3 or not re.fullmatch(r"python(?:3(?:\.\d+)?)?", words[0]) or words[1:3] != ["-m", "venv"]:
                continue
            if len(words) != 4 or "*" in words[-1]:
                yield lineno + offset, None, "", "unsupported venv declaration; use python -m venv LITERAL_PATH on its own line"
                continue
            if any(c in base + words[-1] for c in "$`"):
                continue  # Dynamic outputs were already outside static path scope.
            output = posixpath.normpath(posixpath.join(base, words[3]))
            if output.startswith(("../", "/")) or output in (".", ".."):
                yield lineno + offset, None, "", "generated venv must stay inside the repository"
            elif any(name == output or name.startswith(output + "/") for name in files):
                yield lineno + offset, None, "", "generated venv overlaps tracked files"
            else:
                generated.setdefault(job, set()).add(output)

    for lineno, path, step, value in fields:
        key = path[-1]
        if dependabot:
            if key not in ("directory", "directories"):
                continue
            items = value[1:-1].split(",") if value.startswith("[") and value.endswith("]") else [value]
            for item in items:
                try:
                    yield lineno, scalar(item), "", None
                except ValueError as exc:
                    yield lineno, None, "", str(exc)
            continue
        if key in ("name", "description", "working-directory"):
            continue
        if key == "uses":
            if value.strip("\"'").startswith("./"):
                yield lineno, value.strip("\"'"), "", None
            continue  # owner/action@ref and docker:// refs are external
        if key in ("file", "context"):
            try:
                literal = scalar(value)
                if not EXTERNAL.match(literal) and not any(c in literal for c in "$`"):
                    yield lineno, literal, "", None
            except ValueError as exc:
                yield lineno, None, "", str(exc)
        job = path[1] if len(path) > 1 and path[0] == "jobs" else None
        base = run_base(path, step) if key == "run" and "defaults" not in path else ""
        if any(c in base for c in "$`"):
            continue  # A computed cwd makes relative run paths indeterminate.
        for offset, line in enumerate(value.splitlines()):
            for literal in config_literals(line):
                if any(c in literal for c in "$`=") or "DYNAMIC" in literal or EXTERNAL.match(literal):
                    continue
                # ./... is a Go package pattern. A bare ./program may have
                # been downloaded/built; require a suffix or a repo prefix.
                relative_file = re.match(r"^\.\.?/(?!\.\.\.$).+\.[a-zA-Z0-9]+$", literal)
                if key == "run":
                    relative = posixpath.normpath(posixpath.join(base, literal))
                    if any(relative == output or relative.startswith(output + "/") for output in generated.get(job, ())):
                        continue
                if re.match(rf"^(?:\.\.?/)*(?:{prefixes})/", literal) or relative_file:
                    yield lineno + offset, literal, base, None


def glob_matches(path, pattern):
    """Match path segments; only ** can cross directory boundaries."""
    parts, patterns = path.split("/"), pattern.split("/")

    @lru_cache(maxsize=None)
    def match(i, j):
        if j == len(patterns):
            return i == len(parts)
        if patterns[j] == "**":
            return match(i, j + 1) or (i < len(parts) and match(i + 1, j))
        return i < len(parts) and fnmatch.fnmatchcase(parts[i], patterns[j]) and match(i + 1, j + 1)

    return match(0, 0)


def tracked_file(root, files, path):
    """Resolve an input only after validating both index membership and bounds."""
    relative = path.relative_to(root).as_posix()
    if relative not in files:
        raise ValueError(f"missing tracked input: {relative!r}")
    resolved = path.resolve()
    if not resolved.is_relative_to(root):
        raise ValueError("tracked path escapes repository")
    if resolved.relative_to(root).as_posix() not in files:
        raise ValueError("resolved file is not tracked")
    if not resolved.is_file():
        raise ValueError("tracked file missing from checkout")
    return resolved


def layout_policy(root, files):
    policy = json.loads(tracked_file(root, files, root / POLICY).read_text(encoding="utf-8"))
    if not isinstance(policy, dict):
        raise ValueError("layout policy must be an object")
    for key in ("root_files", "top_directories"):
        values = policy.get(key)
        if not isinstance(values, list) or not values or any(not isinstance(value, str) or not value or "/" in value or value in (".", "..") for value in values):
            raise ValueError(f"layout policy {key!r} must be a nonempty list of top-level names")
    return policy


class Checker:
    def __init__(self, root, files, policy):
        self.root = root.resolve()
        self.files = set(files)
        self.policy = policy
        self.errors = set()
        self.anchor_cache = {}

    def error(self, source, line, message):
        self.errors.add(f"{source}:{line}: {message}")

    def target(self, source, line, value, base="", glob=False):
        value = html.unescape(re.sub(r"\\([\W_])", r"\1", value))
        if EXTERNAL.match(value):
            return None
        try:
            url = urlsplit(value)
            path = unquote(url.path)
            fragment = unquote(url.fragment)
            candidate = posixpath.join(base, path) if not path.startswith("/") else path.lstrip("/")
            relative = posixpath.normpath(candidate)
            resolved = (self.root / candidate).resolve()
            if not resolved.is_relative_to(self.root):
                raise ValueError("path escapes repository")
            present = relative == "." or relative in self.files or any(p.startswith(relative.rstrip("/") + "/") for p in self.files)
            if glob and any(c in relative for c in "*?["):
                present = any(glob_matches(p, relative) for p in self.files)
            elif not resolved.exists():
                present = False
            elif present and resolved.is_file() and resolved.relative_to(self.root).as_posix() not in self.files:
                raise ValueError("resolved file is not tracked")
            if not present:
                raise ValueError("missing tracked target")
            return relative, resolved, fragment
        except (ValueError, OSError, RuntimeError) as exc:
            self.error(source, line, f"{exc}: {value!r}")
            return None

    def run(self):
        for name in sorted(self.files):
            top, sep, _ = name.partition("/")
            allowed = self.policy["top_directories"] if sep else self.policy["root_files"]
            if top not in allowed:
                self.error(name, 1, "unexpected top-level directory" if sep else "unexpected root filename")
            try:
                input_path = tracked_file(self.root, self.files, self.root / name)
            except (ValueError, OSError, RuntimeError) as exc:
                self.error(name, 1, str(exc))
                continue
            self.old_name(name, input_path)
            if name.endswith(".md"):
                text = input_path.read_text(encoding="utf-8")
                for line, value, error in links(text):
                    if error:
                        self.error(name, line, error)
                        continue
                    target = self.target(name, line, name + (value or "")) if not value or value.startswith(("#", "?")) else self.target(name, line, value, posixpath.dirname(name))
                    if target and target[2] and target[0].endswith(".md"):
                        key, path, fragment = target
                        if key not in self.anchor_cache:
                            self.anchor_cache[key] = anchors(path.read_text(encoding="utf-8"))
                        if fragment not in self.anchor_cache[key]:
                            self.error(name, line, f"missing Markdown anchor: {value!r}")
            if (name.startswith(".github/workflows/") or name in (".github/dependabot.yml", ".github/dependabot.yaml")) and name.endswith((".yml", ".yaml")):
                text = input_path.read_text(encoding="utf-8")
                for line, value, base, error in config_paths(text, self.policy["top_directories"], "dependabot" in name, self.files):
                    if error:
                        self.error(name, line, error)
                    else:
                        self.target(name, line, value, base=base, glob=True)
        self.release_note()
        self.docs_index()
        self.c_client_files()
        self.changelog()
        self.tested_scope()
        return sorted(self.errors)

    def c_client_files(self):
        """Report a line that calls the C client one file without naming psnr.h, its second file."""
        for name in sorted(self.files):
            if not name.endswith((".md", ".tsv")) or name.startswith(CLIENT_C_SKIP):
                continue
            try:
                text = tracked_file(self.root, self.files, self.root / name).read_text(encoding="utf-8")
            except (ValueError, OSError, RuntimeError, UnicodeDecodeError):
                continue  # run() reports a tracked file it cannot read
            for number, line in enumerate(text.splitlines(), 1):
                about = CLIENT_C_DIRECT.search(line) or (CLIENT_C_ID.search(line) and ONE_FILE.search(line))
                if about and "psnr.h" not in line:
                    self.error(name, number, "c-client-files: the C client is two files, psnr.c and psnr.h; this line calls it "
                                             "one file without naming psnr.h")

    def old_name(self, name, path):
        """Report each line of a tracked text file that still says re-psn, re_psn, RE_PSN or re:psn.

        Text the allowlist covers is blanked first, so an allowed phrase never hides another old name on its line.
        Files that are not UTF-8 text (a NUL byte, or bytes that do not decode) are skipped.
        """
        patterns = []
        for where, pattern, _ in OLD_NAME_COMPILED:
            if where is not None and name != where and not (where.endswith("/") and name.startswith(where)):
                continue
            if pattern is None:
                return
            patterns.append(pattern)
        try:
            data = path.read_bytes()
            if b"\0" in data:
                return
            text = data.decode("utf-8")
        except (OSError, UnicodeDecodeError):
            return
        if not OLD_NAME.search(text):
            return
        for number, line in enumerate(text.splitlines(), 1):
            for pattern in patterns:
                line = pattern.sub(lambda m: " " * len(m[0]), line)
            found = OLD_NAME.search(line)
            if found:
                self.error(name, number, f"old name {found[0]!r}: the project is open-net (see docs/renamed.md); "
                                         "allow it only in OLD_NAME_ALLOWED in tools/repo_check.py, with a reason")

    def docs_index(self):
        """When docs/README.md exists, every other docs/*.md page must be linked from it."""
        if DOCS_INDEX not in self.files:
            return
        text = (self.root / DOCS_INDEX).read_text(encoding="utf-8")
        linked = set()
        for _, value, error in links(text):
            if error or not value or EXTERNAL.match(value):
                continue
            path = unquote(urlsplit(value).path)
            if path:
                linked.add(posixpath.normpath(posixpath.join("docs", path)))
        for name in sorted(self.files):
            if posixpath.dirname(name) == "docs" and name.endswith(".md") and name != DOCS_INDEX and name not in linked:
                self.error(DOCS_INDEX, 1, f"docs index does not link {name}; add it under the section for its readers")

    def release_note(self):
        """The README's "Release archives" note names VERSION in a version span; the install guide names no fixed release."""
        def read(name):
            try:
                return tracked_file(self.root, self.files, self.root / name).read_text(encoding="utf-8").splitlines()
            except (ValueError, OSError, RuntimeError, UnicodeDecodeError):
                return None  # run() reports a tracked file it cannot read

        if VERSION_FILE not in self.files or README not in self.files:
            return
        version, lines = read(VERSION_FILE), read(README)
        if not version or lines is None:
            return
        version = version[0].strip()
        start = next((i for i, line in enumerate(lines) if line.strip() == RELEASE_HEADING), None)
        if start is None:
            self.error(README, 1, f"release-note: no {RELEASE_HEADING!r} heading; the release note check needs it")
            return
        note = next((i for i in range(start + 1, len(lines)) if lines[i].startswith(">") and lines[i].strip() != "> [!NOTE]"), None)
        if note is None or any(lines[i].startswith("#") for i in range(start + 1, note)):
            self.error(README, start + 1, "release-note: the \"Release archives\" section has no note")
            return
        line = lines[note]
        spans = [m[1] for m in VERSION_SPAN.finditer(line)]
        outside = RELEASE_NUMBER.findall(VERSION_SPAN.sub(" ", line))
        if not spans:
            self.error(README, note + 1, "release-note: the \"Release archives\" note has no <!-- version --> span; "
                                         "put its release in one so scripts/bump-version.sh keeps it current")
        for found in outside:
            self.error(README, note + 1, f"release-note: the \"Release archives\" note names {found} outside a "
                                         f"<!-- version --> span; VERSION says {version}")
        for span in spans:
            for found in RELEASE_NUMBER.findall(span):
                if found.lstrip("v") != version:
                    self.error(README, note + 1, f"release-note: the \"Release archives\" note names {found}, VERSION says {version}")
        guide = read(INSTALLING) if INSTALLING in self.files else None
        if guide is None:
            return
        start = next((i for i, line in enumerate(guide) if line.strip() == INSTALL_HEADING), None)
        if start is None:
            self.error(INSTALLING, 1, f"release-note: no {INSTALL_HEADING!r} heading; the release note check needs it")
            return
        i = start + 1
        while i < len(guide) and not guide[i].strip():
            i += 1
        while i < len(guide) and guide[i].strip():
            for found in RELEASE_NUMBER.findall(guide[i]):
                self.error(INSTALLING, i + 1, f"release-note: the install steps name {found}; name no fixed release "
                                              "there (a bump does not update it), point to the README's release note")
            i += 1


    def changelog(self):
        """Report a CHANGELOG.md entry that repeats an earlier entry under the same version heading."""
        if CHANGELOG not in self.files:
            return
        heading, entry, seen = None, None, {}

        def close():
            if entry:
                line, parts = entry
                text = " ".join(part.strip() for part in parts)[2:].replace("**", "")
                label = CHANGELOG_LABEL.match(text)
                key = re.sub(r"\s+", " ", text[label.end():] if label else text).strip().lower()
                if key in seen:
                    self.error(CHANGELOG, line, f"entry repeats line {seen[key]} under {heading or 'the top'}; keep one")
                else:
                    seen[key] = line

        for number, line in enumerate((self.root / CHANGELOG).read_text(encoding="utf-8").splitlines(), 1):
            if line.startswith("- "):
                close()
                entry = (number, [line])
            elif line.startswith("  ") and entry:
                entry[1].append(line)
            else:
                close()
                entry = None
                if line.startswith("## "):
                    heading, seen = line[3:].strip(), {}
        close()

    def tested_scope(self):
        """docs/connecting.md's "What has been tested" states its scope, and each title row its network path."""
        if CONNECTING not in self.files:
            return
        try:
            lines = tracked_file(self.root, self.files, self.root / CONNECTING).read_text(encoding="utf-8").splitlines()
        except (ValueError, OSError, RuntimeError, UnicodeDecodeError):
            return  # run() reports a tracked file it cannot read
        start = next((i for i, line in enumerate(lines) if line.strip() == TESTED_HEADING), None)
        if start is None:
            self.error(CONNECTING, 1, f"tested-scope: no {TESTED_HEADING!r} section")
            return
        end = next((i for i in range(start + 1, len(lines)) if lines[i].startswith(("# ", "## "))), len(lines))
        section = lines[start + 1:end]
        if not any(TESTED_SCOPE in line for line in section):
            self.error(CONNECTING, start + 1, f"tested-scope: the section does not say {TESTED_SCOPE!r}")
        for number, line in enumerate(section, start + 2):
            cells = [cell.strip() for cell in line.strip().strip("|").split("|")] if line.lstrip().startswith("|") else []
            if len(cells) < 2 or set(cells[0]) <= set("-: ") or cells[0] == "Claim":
                continue
            if TITLE_ROW.search(cells[0]) and not NETWORK_PATH.search(line):
                self.error(CONNECTING, number, "tested-scope: a title row states no \"Network path:\"; name the path its "
                                               "traffic took (loopback, LAN, direct internet or relay) or \"not measured\"")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parent.parent)
    args = parser.parse_args(argv)
    try:
        root = args.root.resolve()
        top = subprocess.run(["git", "-C", str(root), "rev-parse", "--show-toplevel"], check=True, capture_output=True, text=True)
        if Path(top.stdout.strip()).resolve() != root:
            raise ValueError("--root must be the Git repository root")
        inventory = subprocess.run(["git", "-C", str(root), "ls-files", "-z"], check=True, capture_output=True)
        files = inventory.stdout.decode("utf-8").split("\0")[:-1]
        if not files:
            raise ValueError("repository has no tracked files")
        policy = layout_policy(root, set(files))
        errors = Checker(root, files, policy).run()
    except (OSError, ValueError, RuntimeError, subprocess.CalledProcessError) as exc:
        print(f"repo-check: {exc}", file=sys.stderr)
        return 1
    if errors:
        for error in errors:
            print(error, file=sys.stderr)
        return 1
    print(f"repo-check: OK ({len(files)} tracked files)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
