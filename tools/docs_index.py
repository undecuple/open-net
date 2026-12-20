#!/usr/bin/env python3
"""Build the local open-net documentation index. See docs/docs-index.md."""

import argparse
import html
import json
from pathlib import Path
import re
import subprocess
import tempfile
from urllib.parse import quote, urlsplit
import xml.etree.ElementTree as ET

if __package__:
    from . import features, repo_check
else:
    import features
    import repo_check

ROOT = Path(__file__).resolve().parents[1]
HEADERS = ("client/psnr.h", "client/psnr_app.h", "client/psnr_room.h",
           "client/psnr_pair.h", "client/psnr_lockstep.h")
PROPOSAL = "proposal, not released"


def feature_records(root):
    problems = []
    rows = features.read_rows(root, problems)
    # render checks evidence against the files and Go tests, and links in detail/note.
    features.render(rows, root, problems)
    features.check_roadmap(rows, root, problems)
    if problems:
        raise ValueError("\n".join(problems))
    return [dict(kind="feature", id=r["id"], area=r["area"], title=r["feature"],
                 status=r["status"], evidence=r["evidence"], path=features.DATA, line=r["line"])
            for r in rows]


def tracked_docs(root):
    """Paths Git tracks under docs/, or None outside a Git checkout."""
    try:
        result = subprocess.run(["git", "-C", str(root), "ls-files", "-z", "--", "docs"],
                                check=True, capture_output=True)
    except (OSError, subprocess.CalledProcessError):
        return None
    return set(result.stdout.decode("utf-8").split("\0")[:-1])


def guide_topics(index):
    """Read the primary guide links under the task headings in docs/README.md."""
    topics = {"docs/README.md": "Where to start"}
    topic = ""
    for line in index.splitlines():
        if line.startswith("## "):
            topic = line[3:].strip()
        match = re.match(r"^- \[[^]]+\]\(([\w/-]+\.md)\)", line)
        if not match:
            continue
        path = "docs/" + match[1]
        if path in topics or not topic:
            raise ValueError(f"docs/README.md: expected one topic for {path}")
        topics[path] = topic
    return topics


def documents(root, proposals, tracked=None):
    # Untracked files in docs/ may be private drafts; only an explicit --proposal adds one.
    drafts = {p.resolve() for p in proposals}
    docs = root / "docs"
    guides = {p for pattern in ("*.md", "*/*.md") for p in docs.glob(pattern)
              if p.resolve() not in drafts
              and (tracked is None or p.relative_to(root).as_posix() in tracked)}
    index = docs / "README.md"
    topics = guide_topics(index.read_text(encoding="utf-8")) if index in guides else {}
    for path in sorted(guides | drafts):
        proposal = path in drafts
        if path.suffix.lower() != ".md":
            raise ValueError(f"expected a Markdown proposal: {path.name}")
        rel = path.relative_to(root).as_posix() if path.is_relative_to(root) else path.name
        text = path.read_text(encoding="utf-8")
        headings = list(repo_check.markdown_headings(text)) or [(path.stem, "")]
        title = headings[0][0] or path.stem
        for i, (heading, anchor) in enumerate(headings):
            record = dict(kind="proposal" if proposal else "guide", path=rel,
                          title=title, heading=heading or title, anchor=anchor)
            if i == 0:
                record["sections"] = len(headings) - 1
                if not proposal and rel in topics:
                    record["topic"] = topics[rel]
            if proposal:
                record["label"] = PROPOSAL
            yield record


def symbol(path, line, kind, name, signature, description=""):
    return dict(kind="api", symbol=kind, name=name, path=path, line=line,
                signature=signature, description=description)


def header_lines(root, path):
    # Preserve line numbers while removing examples and declarations in comments.
    text = (root / path).read_text(encoding="utf-8")
    return re.sub(r"/\*.*?\*/|//[^\n]*", lambda m: repo_check.blank(m[0]), text, flags=re.S).splitlines()


def enum_constants(lines, path, start, description=""):
    # These headers put one enumerator on each line.
    for number in range(start + 1, len(lines) + 1):
        line = lines[number - 1].strip()
        if "}" in line:
            break
        match = re.match(r"(PSNR_\w+)\b", line)
        if match:
            yield symbol(path, number, "enum", match[1], line.rstrip(","), description)


def scan_headers(root):
    for path in HEADERS:
        lines = header_lines(root, path)
        for number, line in enumerate(lines, 1):
            if re.match(r"^enum(?:\s+\w+)?\s*\{", line):
                yield from enum_constants(lines, path, number)
            # Require a value, excluding header guards.
            elif match := re.match(r"^#\s*define\s+(PSNR_\w+)\s+\S", line):
                yield symbol(path, number, "define", match[1], " ".join(line.split()))
            elif match := re.match(r"^(?:static inline )?(?:const )?\w+\*?\s+(psnr_\w+)\s*\(", line):
                signature = line
                end = number
                while ")" not in signature and end < len(lines):
                    signature += " " + lines[end].strip()
                    end += 1
                signature = " ".join(signature.partition(")")[0].split()) + ")"
                yield symbol(path, number, "function", match[1], signature)


def xml_text(member, tag):
    node = member.find(tag)
    return " ".join("".join(node.itertext()).split()) if node is not None else ""


def doxygen_records(root, directory):
    # A declaration can occur in both the file and a Doxygen group.
    records = {}
    lines = {path: header_lines(root, path) for path in HEADERS}
    for file in sorted(directory.glob("*.xml")):
        try:
            tree = ET.parse(file)
        except ET.ParseError as error:
            raise ValueError(f"{file.name}: {error}") from error
        for member in tree.findall("./compounddef/sectiondef/memberdef"):
            kind = member.get("kind")
            location = member.find("location")
            if kind not in ("function", "define", "enum", "typedef") or location is None:
                continue
            source = location.get("file", "").replace("\\", "/")
            path = next((p for p in HEADERS if source == Path(p).name or ("/" + source).endswith("/" + p)), None)
            if not path:
                continue
            line = int(location.get("line", "0"))
            if line < 1:
                raise ValueError(f"{file.name}: missing source line for {path}")
            name = xml_text(member, "name")
            description = " ".join(filter(None, (xml_text(member, "briefdescription"),
                                                 xml_text(member, "detaileddescription"))))
            if kind == "enum" and line <= len(lines[path]) and "{" in lines[path][line - 1]:
                # Doxygen gives the enum's location. Use the source for the individual constant lines.
                for record in enum_constants(lines[path], path, line, description):
                    records[path, record["line"], kind, record["name"]] = record
            if not name or name.startswith("@"):
                continue
            signature = (xml_text(member, "definition") or name) + xml_text(member, "argsstring")
            records[path, line, kind, name] = symbol(path, line, kind, name, signature, description)
    missing = sorted(set(HEADERS) - {r["path"] for r in records.values()})
    if missing:
        raise ValueError(f"{directory}: no Doxygen members for {', '.join(missing)}")
    return records.values()


def serialize(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def catalog(root, xml=None, proposals=(), revision="unknown", source_base="", tracked=None):
    """The catalog as JSON text, one record per line so a diff shows which records changed. Writes nothing."""
    if source_base:
        url = urlsplit(source_base)
        if url.scheme not in ("http", "https") or not url.hostname or url.query or url.fragment:
            raise ValueError("--source-base must be an HTTP(S) repository URL without a query or fragment")
    records = feature_records(root)
    records.extend(documents(root, proposals, tracked))
    records.extend(scan_headers(root) if xml is None else doxygen_records(root, xml))
    records.sort(key=lambda r: (r["kind"], (r.get("name") or r.get("heading") or r["title"]).casefold(),
                                r["path"], r.get("line", 0), serialize(r)))
    head = serialize(dict(schema_version=1, revision=revision, source_base=source_base.rstrip("/")))
    return head[:-1] + ',"records":[\n' + ",\n".join(map(serialize, records)) + "\n]}"


FILTERS = (("all", "All"), ("api", "API"), ("guide", "Guides"), ("feature", "Features"), ("proposal", "Proposals"))


def search_html(catalog_text, embed=True):
    """The search box, the filters and the topic list, the status line, the results and the help shown when nothing
    matches: the part of a page that the script drives. The local page and the website (tools/site.py) both use it. A
    filter is offered only for a kind present, the topic list only when guides have topics. embed puts the catalog in the
    page as data (the local page, which must work from a file); the website leaves it out and the script loads
    catalog.json beside the page. Without script, the page lists the guides."""
    catalog = json.loads(catalog_text)
    records = catalog["records"]
    kinds = {r["kind"] for r in records}
    topics = sorted({r["topic"] for r in records if r.get("topic")}, key=str.casefold)
    options = "".join(f'<option>{html.escape(topic)}</option>' for topic in topics)
    selector = ('    <span class="topic"><label for="topic">Guide topic</label>\n'
                '    <select id="topic" aria-controls="results"><option value="">All topics</option>'
                f'{options}</select></span>\n') if topics else ""
    buttons = "".join(f'      <button value="{value}" type="button" aria-pressed="{str(value == "all").lower()}">{label}</button>\n'
                      for value, label in FILTERS if value == "all" or value in kinds)
    base = catalog.get("source_base", "")
    guides = []
    for r in records:
        if r["kind"] == "guide" and "sections" in r:
            text = html.escape(r["title"])
            if base:
                text = f'<a href="{html.escape(base + "/" + quote(r["path"]))}">{text}</a>'
            guides.append(f'      <li>{text} <span class="note">{html.escape(r["path"])}</span></li>\n')
    out = ['<div class="dsearch">\n'
           '  <div class="line">\n'
           '    <label for="query">Search the documentation</label>\n'
           '    <small class="keys"><kbd>/</kbd> focus &nbsp; <kbd>Esc</kbd> clear &nbsp; <kbd>&darr;</kbd> results</small>\n'
           '  </div>\n'
           '  <input type="search" id="query" autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="search"\n'
           '    placeholder="room, relay, psnr_room_broadcast …" aria-controls="results" aria-describedby="count">\n'
           '  <div class="controls">\n'
           '    <div class="filters" role="group" aria-label="Show only">\n'
           f'{buttons}'
           '    </div>\n'
           f'{selector}'
           '  </div>\n'
           '  <p id="count" role="status" aria-live="polite"></p>\n'
           '  <ul id="results" aria-label="Results"></ul>\n'
           '  <button type="button" id="more" class="more" hidden></button>\n'
           '  <div id="nothing" class="nothing" hidden>\n'
           '    <p>Every word must appear in a name, a heading, a title or a summary. Try fewer or shorter words, or check the '
           'spelling; C API names start with <code>psnr_</code> or <code>PSNR_</code>.</p>\n'
           '    <p><button type="button" id="widen" hidden>Search everything</button></p>\n'
           '  </div>\n'
           '  <noscript>\n'
           '    <p class="notice">The search needs script. The guides:</p>\n'
           '    <ul class="docs">\n', *guides,
           '    </ul>\n'
           '  </noscript>\n']
    if embed:
        # Keep literal closing script tags in source text out of the HTML parser.
        embedded = catalog_text.replace("<", r"\u003c")
        out.append(f'<script id="catalog" type="application/json">{embedded}</script>\n')
    out.append('</div>\n')
    return "".join(out)


def script():
    """The search script (tools/docs_index.js)."""
    text = Path(__file__).with_suffix(".js").read_text(encoding="utf-8")
    if "</script" in text.lower():
        raise ValueError("tools/docs_index.js must not contain a closing script tag")
    return text


def page(catalog_text, revision):
    """The local page: one self-contained file with the style and the script inline."""
    template = Path(__file__).with_suffix(".html").read_text(encoding="utf-8")
    parts = {"REVISION": html.escape(revision), "SEARCH": search_html(catalog_text), "SCRIPT": script()}
    return re.sub(r"\{\{(REVISION|SEARCH|SCRIPT)\}\}", lambda m: parts[m[1]], template)


def build(output, xml=None, proposals=(), revision="unknown", source_base=""):
    """The command line's build: writes index.html and catalog.json to a directory outside the checkout. The website
    does not use this; tools/site.py calls catalog, search_html and script and writes site/docs/ itself."""
    output = output.resolve()
    if output.is_relative_to(ROOT):
        raise ValueError("output directory must be outside the repository checkout")
    text = catalog(ROOT, xml, proposals, revision, source_base, tracked_docs(ROOT))
    output.mkdir(parents=True, exist_ok=True)
    # Replace files instead of following any existing links back into the checkout.
    with tempfile.TemporaryDirectory(dir=output) as staging:
        for name, content in (("catalog.json", text + "\n"), ("index.html", page(text, revision))):
            temp = Path(staging) / name
            temp.write_bytes(content.encode("utf-8"))
            temp.replace(output / name)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--doxygen-xml", type=Path, metavar="DIR", help="XML from docs/Doxyfile.xml")
    mode.add_argument("--no-doxygen", action="store_true", help="scan the five C headers instead")
    parser.add_argument("--out", "--output", type=Path, required=True, metavar="DIR", help="outside the checkout")
    parser.add_argument("--proposal", type=Path, action="extend", nargs="+", default=[], metavar="FILE.md")
    parser.add_argument("--revision", default="unknown")
    parser.add_argument("--source-base", default="", metavar="URL", help="repository file URL prefix for source links")
    args = parser.parse_args(argv)
    try:
        build(args.out, args.doxygen_xml, args.proposal, args.revision, args.source_base)
    except (OSError, ValueError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
