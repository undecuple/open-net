"""Check the repository's block-style event filters without a YAML dependency."""
from pathlib import Path
import re
import unittest


WORKFLOWS = Path(__file__).resolve().parents[1] / ".github" / "workflows"


def workflow(name):
    return (WORKFLOWS / (name + ".yml")).read_text(encoding="utf-8")


def event(name, trigger):
    events = workflow(name).split("\non:\n", 1)[1].split("\npermissions:", 1)[0]
    match = re.search(rf"^  {trigger}: *\n((?:    .*\n?)*)", events, re.M)
    return match[1] if match else None


class ReviewWorkflows(unittest.TestCase):
    def test_full_checks_for_both_bases(self):
        for name in ("ci", "codeql"):
            with self.subTest(name=name):
                self.assertEqual(event(name, "pull_request").strip(), "branches: [main, nightly]")
                self.assertEqual(event(name, "push").strip(), "branches: [main]")
        self.assertIn("bash .github/actions/server/test.sh", workflow("ci"))

    def test_desktop_uses_local_fixtures(self):
        text = workflow("nightly-desktop-check")
        self.assertIn("branches: [nightly]", event("nightly-desktop-check", "pull_request"))
        self.assertNotIn("github.event.before", text)
        self.assertNotIn("play.undecuple.com", text)
        for suite in ("status_browser_check.mjs", "client_browser_check.mjs"):
            self.assertIn(suite, text)
        linux, windows = text.split("  windows:\n", 1)
        manual = "github.event_name == 'workflow_dispatch'"
        self.assertIn(manual, windows.split("steps:")[0])
        for step in linux.split("      - name: ")[1:]:
            if "RecompLauncher/releases/download/" in step:
                self.assertIn(manual, step.split("run: |")[0])

    def test_review_does_not_publish(self):
        for name in ("pages", "release", "release-check", "container", "release-notify"):
            with self.subTest(name=name):
                self.assertNotRegex(workflow(name), r"(?m)^  pull_request(_target)?:")
