"""Tests for tools/privacy_scan.py, each on a scratch git repository. The terms here are invented test words."""
import contextlib
import io
import os
import random
import re
import shutil
import string
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

TOOLS = Path(__file__).resolve().parent
TOOL = TOOLS / "privacy_scan.py"
WORKFLOW = TOOLS.parent / ".github" / "workflows" / "privacy-scan.yml"
sys.path.insert(0, str(TOOLS))
import privacy_scan  # noqa: E402

GOOD = ("undecuple", "125844332+undecuple@users.noreply.github.com")
BOT = ("github-actions[bot]", "41898282+github-actions[bot]@users.noreply.github.com")
STRANGER = ("Zebra Person", "zebra@example.invalid")
DEPENDABOT = ("dependabot[bot]", "49699333+dependabot[bot]@users.noreply.github.com")
WEB = ("GitHub", "noreply@github.com")  # the committer of Dependabot's commits on GitHub
TERMS = "# invented test words\nzebra-host\n\nexample-secret\nre:quokka[0-9]+\n"
# Every spelling of the terms above, and the lines that hold them, must stay out of the output.
SECRET_WORDS = ["zebra-host", "example-secret", "quokka", "quokka[0-9]+", "zebra(host"]
TRAILER = "Co-Authored" + "-By: Zebra Person <zebra@example.invalid>"
GENERATED = "Generated" + " with an example tool"
SIGNED_OFF = "Signed-off" + "-by: dependabot[bot] <support@github.com>"
BUMP = "deps: bump example-module from 1.0.0 to 1.0.1\n\nBumps example-module.\n\n---\n"


def clean_env(**extra):
    env = {k: v for k, v in os.environ.items() if k != privacy_scan.TERMS_ENV and not k.startswith("GIT_")}
    env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1", **extra)
    return env


class Scratch:
    def __init__(self, test):
        self.dir = Path(tempfile.mkdtemp(prefix="pscan-"))
        test.addCleanup(shutil.rmtree, self.dir, ignore_errors=True)
        self.git("init", "-q", "-b", "nightly")
        self.commit({"README.md": "base\n"}, "base")
        self.base = self.git("rev-parse", "HEAD").strip()

    def git(self, *args, author=GOOD, committer=GOOD):
        env = clean_env(GIT_AUTHOR_NAME=author[0], GIT_AUTHOR_EMAIL=author[1],
                        GIT_COMMITTER_NAME=committer[0], GIT_COMMITTER_EMAIL=committer[1])
        return subprocess.run(["git", "-c", "commit.gpgsign=false", "-C", str(self.dir), *args], env=env,
                              check=True, capture_output=True, text=True).stdout

    def commit(self, files, message, author=GOOD, committer=GOOD, remove=()):
        for name, text in files.items():
            path = self.dir / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text, encoding="utf-8")
            self.git("add", "--", name)
        for name in remove:
            self.git("rm", "-q", "--", name)
        self.git("commit", "-q", "--allow-empty", "-m", message, author=author, committer=committer)

    def scan(self, *args, terms=None, env=None):
        run_env = clean_env(**(env or {}))
        if terms is not None:
            run_env[privacy_scan.TERMS_ENV] = terms
        cmd = [sys.executable, str(TOOL), "--repo", str(self.dir), "--range", self.base + "..HEAD", *args]
        if "--gitleaks" not in args:
            cmd += ["--gitleaks", "off"]
        proc = subprocess.run(cmd, env=run_env, capture_output=True, text=True, timeout=120)
        return proc.returncode, proc.stdout, proc.stderr


class PrivacyScanTest(unittest.TestCase):
    def setUp(self):
        self.repo = Scratch(self)

    def assertNothingPrivate(self, out, err, *extra):
        text = (out + err).lower()
        for word in SECRET_WORDS + list(extra):
            self.assertNotIn(word.lower(), text)

    def test_clean_range_passes(self):
        self.repo.commit({"docs/a.md": "hello\n"}, "docs: a page")
        self.repo.commit({"site/index.html": "page\n"}, "site: regenerate", author=BOT, committer=BOT)
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 0, out + err)
        self.assertIn("result: clean", out)
        self.assertIn("2 commits", out)

    def test_wrong_author_fails(self):
        self.repo.commit({"a.txt": "a\n"}, "a", author=STRANGER)
        code, out, err = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertIn("the author of commit", out)
        self.assertNotIn("committer of commit", out)
        self.assertNothingPrivate(out, err, "zebra person", "zebra@example.invalid")

    def test_wrong_committer_fails(self):
        self.repo.commit({"a.txt": "a\n"}, "a", committer=STRANGER)
        code, out, err = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertIn("the committer of commit", out)
        self.assertNothingPrivate(out, err, "zebra person", "zebra@example.invalid")

    def test_co_authored_by_trailer_fails(self):
        self.repo.commit({"a.txt": "a\n"}, "a\n\nBody.\n\n" + TRAILER)
        code, out, err = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL attribution: commit [0-9a-f]{12} message line 5: attribution trailer")
        self.assertNothingPrivate(out, err, "zebra person", "zebra@example.invalid")

    def test_generated_with_line_fails(self):
        self.repo.commit({"a.txt": "a\n"}, "a\n\n" + GENERATED)
        code, out, _ = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertIn("generated-with line", out)

    def test_dependabot_signed_off_by_passes(self):
        self.repo.commit({"go.mod": "module example\n"}, BUMP + SIGNED_OFF, author=DEPENDABOT, committer=WEB)
        self.repo.commit({"go.sum": "example\n"}, BUMP + SIGNED_OFF, author=DEPENDABOT, committer=DEPENDABOT)
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 0, out + err)
        self.assertIn("result: clean", out)

    def test_signed_off_by_fails_for_other_authors(self):
        self.repo.commit({"a.txt": "a\n"}, BUMP + SIGNED_OFF)
        code, out, _ = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL attribution: commit [0-9a-f]{12} message line 6: signed-off-by trailer")
        # The dependabot name with another address is neither an allowed identity nor exempt.
        self.repo.commit({"b.txt": "b\n"}, BUMP + SIGNED_OFF, author=("dependabot[bot]", "zebra@example.invalid"))
        code, out, err = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertEqual(out.count("signed-off-by trailer"), 2)
        self.assertIn("FAIL identity: the author of commit", out)
        self.assertNothingPrivate(out, err, "zebra@example.invalid")

    def test_dependabot_other_attribution_still_fails(self):
        self.repo.commit({"go.mod": "module example\n"}, BUMP + SIGNED_OFF + "\n" + TRAILER, author=DEPENDABOT,
                         committer=WEB)
        code, out, _ = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL attribution: commit [0-9a-f]{12} message line 7: attribution trailer")
        self.assertNotIn("signed-off-by trailer", out)
        # The exemption covers commit messages only, not lines added to files.
        self.repo.commit({"notes.txt": SIGNED_OFF + "\n"}, BUMP + SIGNED_OFF, author=DEPENDABOT, committer=WEB)
        code, out, _ = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertIn("FAIL attribution: notes.txt:1", out)

    def test_attribution_in_added_line_fails(self):
        self.repo.commit({"docs/b.md": "text\n<!-- " + GENERATED + " -->\n"}, "b")
        code, out, _ = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL attribution: docs/b\.md:2 \(commit [0-9a-f]{12}\): generated-with line")

    def test_private_term_in_added_line(self):
        self.repo.commit({"docs/x.md": "one\ntwo\nthe example-secret is here\n"}, "x")
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL private term #2 at docs/x\.md:3 \(commit [0-9a-f]{12}\)")
        self.assertNothingPrivate(out, err, "is here")

    def test_private_term_in_message(self):
        self.repo.commit({"a.txt": "a\n"}, "fix\n\nSeen on Zebra-Host today")
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL private term #1 in commit [0-9a-f]{12} message line 3")
        self.assertNothingPrivate(out, err, "seen on", "today")

    def test_private_term_in_new_file_name(self):
        self.repo.commit({"notes/zebra-host.txt": "plain\n"}, "add notes")
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertRegex(out, r"FAIL private term #1 in the path of a file added or renamed by commit [0-9a-f]{12}")
        self.assertNothingPrivate(out, err, "notes/")

    def test_private_term_in_renamed_path_and_its_content_location(self):
        self.repo.commit({"notes/plain.txt": "plain words\n"}, "add notes")
        self.repo.git("mv", "notes/plain.txt", "notes/quokka42.txt")
        self.repo.commit({"notes/quokka42.txt": "plain words\nexample-secret\n"}, "rename")
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertIn("FAIL private term #3 in the path of a file added or renamed", out)
        self.assertIn("private term #2 at (a path that matches private term #3):2", out)
        self.assertNothingPrivate(out, err)

    def test_term_in_removed_or_context_line_passes(self):
        self.repo.commit({"docs/y.md": "keep\n"}, "y", author=GOOD)
        # The term enters before the range starts, then the range removes it and edits next to it.
        self.repo.commit({"docs/z.md": "zebra-host\nkeep\nexample-secret line\n"}, "z")
        self.repo.base = self.repo.git("rev-parse", "HEAD").strip()
        self.repo.commit({"docs/z.md": "keep\nexample-secret line\nnew line\n"}, "edit z")
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 0, out + err)

    def test_term_added_then_removed_in_range_still_fails(self):
        self.repo.commit({"docs/w.md": "example-secret\n"}, "w")
        self.repo.commit({"docs/w.md": "gone\n"}, "w again")
        code, out, _ = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertIn("private term #2 at docs/w.md:1", out)

    def test_regex_term(self):
        self.repo.commit({"a.txt": "QUOKKA7 here\n"}, "a")
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertIn("FAIL private term #3 at a.txt:1", out)
        self.assertNothingPrivate(out, err, "here")

    def test_merge_checks_only_new_lines(self):
        self.repo.git("checkout", "-q", "-b", "side")
        self.repo.commit({"side.txt": "side\n"}, "side")
        self.repo.git("checkout", "-q", "nightly")
        self.repo.commit({"main.txt": "example-secret from the base\n"}, "main")
        main_tip = self.repo.git("rev-parse", "HEAD").strip()
        self.repo.git("checkout", "-q", "side")
        self.repo.git("merge", "-q", "--no-commit", "nightly")
        (self.repo.dir / "side.txt").write_text("side\nzebra-host in the merge\n", encoding="utf-8")
        self.repo.git("add", "side.txt")
        self.repo.git("commit", "-q", "-m", "merge nightly")
        self.repo.base = main_tip
        code, out, err = self.repo.scan(terms=TERMS)
        self.assertEqual(code, 1)
        self.assertIn("private term #1 at side.txt:2", out)
        self.assertNotIn("main.txt", out)
        self.assertNothingPrivate(out, err)

    def test_no_list_skips_terms_but_checks_the_rest(self):
        self.repo.commit({"a.txt": "example-secret\n"}, "a\n\n" + TRAILER, author=STRANGER)
        code, out, err = self.repo.scan()
        self.assertEqual(code, 1)
        self.assertEqual(sum("private terms: skipped" in line for line in out.splitlines()), 1)
        self.assertIn("FAIL identity", out)
        self.assertIn("FAIL attribution", out)
        self.assertNotIn("FAIL private", out)

    def test_require_terms_without_list_exits_2(self):
        code, out, err = self.repo.scan("--require-terms")
        self.assertEqual(code, 2)
        self.assertIn("--require-terms", err)

    def test_terms_from_file_and_default_file(self):
        self.repo.commit({"a.txt": "zebra-host\n"}, "a")
        terms_file = self.repo.dir.parent / (self.repo.dir.name + ".terms")
        self.addCleanup(lambda: terms_file.unlink(missing_ok=True))
        terms_file.write_text(TERMS, encoding="utf-8")
        code, out, _ = self.repo.scan("--terms", str(terms_file))
        self.assertEqual(code, 1)
        self.assertIn("private term #1 at a.txt:1", out)
        (self.repo.dir / ".privacy-terms").write_text(TERMS, encoding="utf-8")
        code, out, _ = self.repo.scan("--require-terms")
        self.assertEqual(code, 1)
        self.assertIn("private terms: from .privacy-terms", out)

    def test_tracked_term_file_exits_2(self):
        (self.repo.dir / ".privacy-terms").write_text(TERMS, encoding="utf-8")
        self.repo.git("add", "-f", ".privacy-terms")
        code, out, err = self.repo.scan()
        self.assertEqual(code, 2)
        self.assertIn("tracked by git", err)
        self.assertNothingPrivate(out, err)

    def test_bad_range_exits_2(self):
        code, _, err = self.repo.scan("--range", "nightly")
        self.assertEqual(code, 2)
        self.assertIn("BASE..HEAD", err)

    def test_never_prints_a_term(self):
        """The never-print rule, over findings, the summary and the error paths."""
        self.repo.commit({"notes/zebra-host.md": "line with example-secret inside\nquokka99 again\n"},
                         "zebra-host message\n\nexample-secret body quokka5")
        runs = [self.repo.scan(terms=TERMS),
                self.repo.scan(terms=TERMS + "re:zebra(host\n"),  # malformed regex
                self.repo.scan(terms="re:\nzebra-host\n"),
                self.repo.scan(terms=TERMS, env={"PATH": ""}),  # git missing
                self.repo.scan("--range", "zebra-host..HEAD", terms=TERMS)]
        for code, out, err in runs:
            with self.subTest(code=code):
                self.assertIn(code, (1, 2))
                self.assertNothingPrivate(out, err, "line with", "again", "body")
        self.assertIn("private term #4 is not a valid regular expression", runs[1][2])
        self.assertIn("private term #1 is an empty regular expression", runs[2][2])

    def test_never_prints_a_term_from_an_unexpected_exception(self):
        out, err = io.StringIO(), io.StringIO()
        with mock.patch.object(privacy_scan, "scan_commits", side_effect=ValueError("zebra-host example-secret")), \
                mock.patch.dict(os.environ, {privacy_scan.TERMS_ENV: TERMS}), \
                contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = privacy_scan.main(["--repo", str(self.repo.dir), "--range", self.repo.base + "..HEAD",
                                      "--gitleaks", "off"])
        self.assertEqual(code, 2)
        self.assertIn("internal error (ValueError)", err.getvalue())
        self.assertNothingPrivate(out.getvalue(), err.getvalue())

    def test_terms_cannot_be_formatted(self):
        terms = privacy_scan.Terms(TERMS)
        self.assertEqual(terms.match("x ZEBRA-HOST y"), 1)
        self.assertEqual(terms.match("quokka1"), 3)
        self.assertIsNone(terms.match("plain"))
        self.assertNothingPrivate(repr(terms) + str(terms) + format(terms), "")
        with self.assertRaises(TypeError):
            privacy_scan.safe_format("{}", ["zebra-host"])

    @unittest.skipUnless(shutil.which("gitleaks"), "gitleaks is not on PATH")
    def test_gitleaks_finding_is_reported_without_the_secret(self):
        rnd = random.Random(7)  # built at run time, so the repository's own gitleaks scan never sees a token
        token = "ghp_" + "".join(rnd.choice(string.ascii_letters + string.digits) for _ in range(36))
        self.repo.commit({"config/app.env": "TOKEN=" + token + "\n"}, "config")
        code, out, err = self.repo.scan("--gitleaks", "require")
        self.assertEqual(code, 1, out + err)
        self.assertRegex(out, r"FAIL gitleaks: rule [\w.-]+ at config/app\.env:1 \(commit [0-9a-f]{12}\)")
        self.assertNotIn(token[4:], out + err)

    def test_gitleaks_required_but_missing_exits_2(self):
        bin_dir = Path(tempfile.mkdtemp(prefix="pscan-bin-"))
        self.addCleanup(shutil.rmtree, bin_dir, ignore_errors=True)
        (bin_dir / "git").symlink_to(shutil.which("git"))
        code, out, err = self.repo.scan("--gitleaks", "require", env={"PATH": str(bin_dir)})
        self.assertEqual(code, 2)
        self.assertIn("gitleaks is required", err)
        code, out, err = self.repo.scan("--gitleaks", "auto", env={"PATH": str(bin_dir)})
        self.assertEqual(code, 0, out + err)
        self.assertIn("gitleaks: not available", out)


class WorkflowTest(unittest.TestCase):
    def test_workflow(self):
        text = WORKFLOW.read_text(encoding="utf-8")
        events = text.split("\non:\n", 1)[1].split("\npermissions:", 1)[0]
        self.assertRegex(events, r"(?m)^  pull_request:\n    branches: \[main, nightly\]$")
        self.assertRegex(events, r"(?m)^  merge_group:$")
        self.assertRegex(events, r"(?m)^  workflow_dispatch:$")
        self.assertRegex(text, r"(?m)^permissions:\n  contents: read\n(?!  )")
        self.assertRegex(text, r"(?m)^  privacy-scan:$")
        self.assertIn("fetch-depth: 0", text)
        self.assertIn("${{ secrets.PRIVACY_TERMS }}", text)
        self.assertIn("--gitleaks require", text)
        self.assertNotIn("--verbose", text)  # gitleaks' verbose output names commit authors
        ci = (WORKFLOW.parent / "ci.yml").read_text(encoding="utf-8")
        secrets_job = re.search(r"(?ms)^  secrets:\n(.*?)(?=^  \S)", ci)[1]
        for key in ("VERSION", "SHA256"):
            pinned = re.findall(r"(?m)^ +%s: (\S+)$" % key, secrets_job)
            self.assertTrue(pinned)
            self.assertIn("%s: %s" % (key, pinned[0]), text, "use the gitleaks release that ci.yml pins")


if __name__ == "__main__":
    unittest.main()
