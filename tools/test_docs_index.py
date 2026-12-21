"""Offline tests for tools/docs_index.py. Run with python3 -m unittest tools.test_docs_index."""

from contextlib import redirect_stderr
import io
import json
from pathlib import Path
import re
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from tools import docs_index as index

ROOT = index.ROOT
XML = ROOT / "tools/testdata/doxygen"


class DocsIndexTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)
        self.out = self.tmp / "out"

    def test_task_index_covers_all_tracked_guides_once(self):
        topics = index.guide_topics((ROOT / "docs/README.md").read_text(encoding="utf-8"))
        tracked = index.tracked_docs(ROOT)
        if tracked is None:
            self.skipTest("requires a git checkout")
        self.assertEqual(set(topics), {p for p in tracked if p.endswith(".md")})
        guides = [r for r in index.documents(ROOT, [], tracked) if "sections" in r]
        self.assertEqual({r["path"]: r.get("topic") for r in guides}, topics)
        self.assertEqual(topics["docs/integrations.md"], "Play and connect")
        self.assertEqual(topics["docs/guides/pc-ports.md"], "Add online play to a port")
        self.assertEqual(topics["docs/hubs.md"], "Designs and research")

    def test_repeated_primary_guide_or_missing_topic_is_an_error(self):
        link = "- [One](one.md)"
        for data in (link, "## Play\n" + link + "\n## More\n" + link):
            with self.assertRaisesRegex(ValueError, "one topic"):
                index.guide_topics(data)

    def test_topic_labels_are_escaped_and_untracked_guides_stay_private(self):
        docs = self.tmp / "docs"
        docs.mkdir()
        (docs / "README.md").write_text("## A & <B>\n- [One](one.md)\n## Hidden\n- [Two](two.md)")
        (docs / "one.md").write_text("# One\n## Detail")
        (docs / "two.md").write_text("# Two")
        records = list(index.documents(self.tmp, [], {"docs/README.md", "docs/one.md"}))
        markup = index.search_html(json.dumps({"records": records}))
        self.assertIn("<option>A &amp; &lt;B&gt;</option>", markup)
        self.assertNotIn("<option>Hidden</option>", markup)  # The heading itself belongs to the tracked README.
        self.assertNotIn("two.md", markup)
        self.assertNotIn("topic", next(r for r in records if r["heading"] == "Detail"))
        private_index = list(index.documents(self.tmp, [], {"docs/one.md"}))
        self.assertFalse(any("topic" in r for r in private_index))

    def test_search_markup_embeds_the_catalog_only_when_asked_and_lists_guides_without_script(self):
        records = [dict(kind="guide", path="docs/a b.md", title="A <b> & c", heading="A <b> & c", anchor="a-b--c", sections=1),
                   dict(kind="guide", path="docs/a b.md", title="A <b> & c", heading="Part", anchor="part"),
                   dict(kind="api", symbol="define", name="PSNR_X", path="client/psnr.h", line=3, signature="</script>")]
        text = index.serialize(dict(schema_version=1, revision="r", source_base="https://example.org/p/blob/main",
                                    records=records))
        local = index.search_html(text)
        self.assertEqual(local.count('<script id="catalog" type="application/json">'), 1)
        self.assertNotIn("</script>\"", local)  # the closing tag inside the data is escaped
        site = index.search_html(text, embed=False)
        self.assertNotIn("<script", site)
        guides = site.split("<noscript>", 1)[1].split("</noscript>", 1)[0]
        self.assertEqual(guides.count("<li>"), 1)  # one entry per guide, not per section
        self.assertIn('<a href="https://example.org/p/blob/main/docs/a%20b.md">A &lt;b&gt; &amp; c</a>', guides)
        for needed in ('id="query"', 'id="count" role="status"', 'id="results"', 'id="more"', 'id="nothing"', 'id="widen"'):
            self.assertIn(needed, site)

    def test_xml_config(self):
        config = (ROOT / "docs/Doxyfile.xml").read_text(encoding="utf-8")
        settings = dict(re.findall(r"^(@?\w+)\s*=\s*(.+)$", config, re.M))
        self.assertEqual(settings["@INCLUDE"], "docs/Doxyfile")
        self.assertEqual(set(settings["INPUT"].split()), set(index.HEADERS))
        self.assertEqual(settings["GENERATE_XML"], "YES")
        self.assertEqual(settings["GENERATE_HTML"], "NO")
        self.assertNotIn("OUTPUT_DIRECTORY", settings)

    def test_xml(self):
        index.main(["--doxygen-xml", str(XML), "--out", str(self.out)])
        catalog = json.loads((self.out / "catalog.json").read_text(encoding="utf-8"))
        self.assertEqual(catalog["revision"], "unknown")
        api = {r["name"]: r for r in catalog["records"] if r["kind"] == "api"}
        self.assertEqual({r["path"] for r in api.values()}, set(index.HEADERS))
        broadcast = api["psnr_room_broadcast"]
        self.assertEqual((broadcast["path"], broadcast["line"]), ("client/psnr_room.h", 300))
        self.assertEqual(broadcast["signature"], "int psnr_room_broadcast(psnr_room_kit *r, const void *data, size_t len)")
        self.assertEqual(broadcast["description"], "Send to every linked member. Returns the number of recipients.")
        self.assertEqual(api["PSNR_ROOM_RELAY_ONLY"]["line"], 99)
        self.assertNotIn("@0", api)
        self.assertEqual(api["psnr_dead_reason"]["symbol"], "enum")
        self.assertEqual(api["PSNR_LS_MAX_DELAY"]["symbol"], "define")
        self.assertEqual(api["psnr_pair"]["symbol"], "typedef")
        self.assertEqual(api["psnr_app_status"]["symbol"], "function")

    def test_xml_scope_and_deduplication(self):
        with self.assertRaisesRegex(ValueError, "no Doxygen members"):
            index.build(self.out, self.tmp)
        for source in XML.glob("*.xml"):
            (self.tmp / source.name).write_bytes(source.read_bytes())
        room = (XML / "room.xml").read_text(encoding="utf-8")
        (self.tmp / "group.xml").write_text(room, encoding="utf-8")
        (self.tmp / "extra.xml").write_text(room.replace("psnr_room", "psnr_peer_internal"), encoding="utf-8")
        names = [r["name"] for r in index.doxygen_records(ROOT, self.tmp)]
        self.assertEqual(names.count("psnr_room_broadcast"), 1)
        self.assertNotIn("psnr_peer_internal_broadcast", names)

    def test_catalog_paths_are_repository_relative(self):
        # Doxygen writes absolute locations when it cannot strip the build directory.
        xml = self.tmp / "xml"
        xml.mkdir()
        build = "/build/checkout-" + self.tmp.name
        for source in XML.glob("*.xml"):
            text = source.read_text(encoding="utf-8").replace('file="client/', f'file="{build}/client/')
            (xml / source.name).write_text(text, encoding="utf-8")
        draft = self.tmp / "draft.md"
        draft.write_text("# Draft", encoding="utf-8")
        index.main(["--doxygen-xml", str(xml), "--out", str(self.out), "--proposal", str(draft)])
        text = (self.out / "catalog.json").read_text(encoding="utf-8")
        for private in (build, str(self.tmp), str(ROOT)):
            self.assertNotIn(private, text)
        catalog = json.loads(text)
        api = {r["name"]: r for r in catalog["records"] if r["kind"] == "api"}
        self.assertEqual(api["psnr_room_broadcast"]["path"], "client/psnr_room.h")
        for row in catalog["records"]:
            path = row["path"]
            self.assertFalse(path.startswith("/") or "\\" in path or ".." in path.split("/"), path)
            if row["kind"] != "proposal":
                self.assertTrue((ROOT / path).is_file(), path)

    def test_header_scan(self):
        api = {r["name"]: r for r in index.scan_headers(ROOT)}
        self.assertEqual({r["path"] for r in api.values()}, set(index.HEADERS))
        # The expected line is found in the header itself (the first line, outside comments, that declares the name),
        # so a comment added above a declaration does not break this test, while a scanner that reports another line does.
        patterns = {"define": r"^\s*#\s*define\s+{}\b", "enum": r"^\s*{}\b", "function": r"\b{}\s*\("}
        for name, header, kind in [
            ("psnr_room_broadcast", "psnr_room.h", "function"),
            ("PSNR_ROOM_RELAY_ONLY", "psnr_room.h", "enum"),
            ("PSNR_LS_MAX_DELAY", "psnr_lockstep.h", "define"),
            ("PSNR_MAX_QUEUED_MSGS", "psnr.h", "define"),
            ("psnr_connect", "psnr.h", "function"),
        ]:
            lines = (ROOT / "client" / header).read_text(encoding="utf-8").splitlines()
            pattern = re.compile(patterns[kind].format(re.escape(name)))
            line = next(i + 1 for i, text in enumerate(lines)
                        if pattern.search(text) and not text.lstrip().startswith(("*", "//", "/*")))
            row = api[name]
            self.assertEqual((row["path"], row["line"], row["symbol"]), ("client/" + header, line, kind))
            self.assertIn(name, (ROOT / row["path"]).read_text(encoding="utf-8").splitlines()[line - 1])
        self.assertIn("out_public_ip[4]", api["psnr_connect"]["signature"])
        self.assertNotIn("PSNR_ROOM_H", api)

    def test_headings(self):
        docs = self.tmp / "docs"
        (docs / "one/two").mkdir(parents=True)
        text = ("# Guide\n## [Join](other.md) `a_b`!\n<!-- # Hidden -->\n~~~\n# Hidden\n~~~\n"
                "## Join a_b ###\n## Join a_b-1\nCafé &amp; tea\n---\n")
        (docs / "one/page.md").write_text(text, encoding="utf-8")
        (docs / "one/two/deep.md").write_text("# Too deep", encoding="utf-8")
        (docs / "top.md").write_text("# Top", encoding="utf-8")
        records = list(index.documents(self.tmp, []))
        self.assertEqual({r["path"] for r in records}, {"docs/one/page.md", "docs/top.md"})
        page = [r for r in records if r["title"] == "Guide"]
        self.assertEqual([r["anchor"] for r in page], ["guide", "join-a_b", "join-a_b-1", "join-a_b-1-1", "café--tea"])
        self.assertEqual(page[2]["heading"], "Join a_b")

    def test_untracked_docs_are_left_out(self):
        root = self.tmp / "repo"
        (root / "docs/sub").mkdir(parents=True)
        for name in ("kept.md", "sub/kept.md", "private-draft.md", "sub/private-draft.md"):
            (root / "docs" / name).write_text(f"# {name}\n", encoding="utf-8")
        git = ["git", "-C", str(root)]
        subprocess.run([*git, "init", "-q"], check=True)
        subprocess.run([*git, "add", "docs/kept.md", "docs/sub/kept.md"], check=True)
        tracked = index.tracked_docs(root)
        self.assertEqual(tracked, {"docs/kept.md", "docs/sub/kept.md"})
        self.assertIsNone(index.tracked_docs(self.tmp / "not-a-checkout"))
        paths = {r["path"] for r in index.documents(root, [], tracked)}
        self.assertEqual(paths, {"docs/kept.md", "docs/sub/kept.md"})
        # Naming an untracked file explicitly still adds it, as a labelled proposal.
        rows = list(index.documents(root, [root / "docs/private-draft.md"], tracked))
        draft = [r for r in rows if r["path"] == "docs/private-draft.md"]
        self.assertEqual([r["kind"] for r in draft], ["proposal"])

    def test_features(self):
        rows = index.feature_records(ROOT)
        row = next(r for r in rows if r["id"] == "rooms-basic")
        self.assertEqual((row["area"], row["title"], row["status"]),
                         ("Rooms and matchmaking", "Rooms and search", "available"))
        self.assertIn("TestRooms", row["evidence"])
        self.assertEqual(len(rows), len({r["id"] for r in rows}))

    def test_bad_tsv(self):
        root = self.tmp / "repo"
        (root / "docs").mkdir(parents=True)
        data = root / "docs/features.tsv"
        header = "\t".join(index.features.COLUMNS) + "\n"
        with patch.object(index, "ROOT", root), patch.object(index, "scan_headers", return_value=[]):
            for status, error in (("fiction", "status 'fiction'"), ("available", "evidence path")):
                data.write_text(header + f"fake-id\tArea\tExample\t\t{status}\t\tmissing.md\t\n", encoding="utf-8")
                with self.assertRaisesRegex(ValueError, error):
                    index.build(self.out)
                self.assertFalse(self.out.exists())

    def test_proposals(self):
        (self.tmp / "docs").mkdir()
        draft = self.tmp / "docs/draft.md"
        draft.write_text("# Maybe\n## Later", encoding="utf-8")
        other = self.tmp / "other.md"
        other.write_text("No headings", encoding="utf-8")
        rows = list(index.documents(self.tmp, [draft, other]))
        self.assertEqual({r["heading"] for r in rows}, {"Maybe", "Later", "other"})
        for row in rows:
            self.assertEqual(row["kind"], "proposal")
            self.assertEqual(row["label"], "proposal, not released")

    def test_output_guard(self):
        (self.tmp / "repo").symlink_to(ROOT, target_is_directory=True)
        for path in (ROOT, ROOT / "docs/index-test", self.tmp / "repo/docs/index-test"):
            errors = io.StringIO()
            # Even a broken guard must never let this test write to the checkout.
            with patch.object(index, "feature_records", side_effect=AssertionError("accepted in-tree output")), \
                    redirect_stderr(errors), self.assertRaises(SystemExit) as exit_status:
                index.main(["--no-doxygen", "--out", str(path)])
            self.assertEqual(exit_status.exception.code, 2)
            self.assertIn("outside the repository", errors.getvalue())
        self.assertFalse((ROOT / "docs/index-test").exists())

    def test_output_file_symlink(self):
        target = self.tmp / "keep"
        target.write_text("unchanged", encoding="utf-8")
        self.out.mkdir()
        (self.out / "index.html").symlink_to(target)
        index.build(self.out)
        self.assertEqual(target.read_text(encoding="utf-8"), "unchanged")
        self.assertFalse((self.out / "index.html").is_symlink())

    def test_source_base(self):
        with self.assertRaisesRegex(ValueError, "--source-base"):
            index.build(self.out, source_base="javascript:alert(1)")

    def test_reproducible(self):
        first = self.tmp / "first.md"
        first.write_text("# </script><script>bad()</script>", encoding="utf-8")
        second = self.tmp / "second.md"
        second.write_text("# Other draft", encoding="utf-8")
        other = self.tmp / "second-build"
        for out, proposals in [(self.out, [first, second]), (other, [second, first])]:
            index.main(["--no-doxygen", "--out", str(out), "--revision", "demo", "--proposal", *map(str, proposals)])
        for name in ("catalog.json", "index.html"):
            self.assertEqual((self.out / name).read_bytes(), (other / name).read_bytes(), name)
        html = (self.out / "index.html").read_text(encoding="utf-8")
        self.assertNotIn("<script>bad()", html)
        embedded = re.search(r'<script id="catalog" type="application/json">(.*?)</script>', html, re.S)
        catalog = json.loads((self.out / "catalog.json").read_text(encoding="utf-8"))
        self.assertEqual(json.loads(embedded[1]), catalog)
        self.assertEqual(catalog["schema_version"], 1)
        self.assertEqual(catalog["revision"], "demo")
        self.assertEqual(catalog["source_base"], "")
        drafts = [r for r in catalog["records"] if r["kind"] == "proposal"]
        self.assertEqual({r["path"] for r in drafts}, {"first.md", "second.md"})
        self.assertEqual({r["label"] for r in drafts}, {"proposal, not released"})


if __name__ == "__main__":
    unittest.main()
