"""Check the repository's block-style event filters without a YAML dependency."""
from pathlib import Path
import re
import unittest


WORKFLOWS = Path(__file__).resolve().parents[1] / ".github" / "workflows"


def workflow(name):
    return (WORKFLOWS / (name + ".yml")).read_text(encoding="utf-8")


def event(name, trigger):
    events = workflow(name).split("\non:\n", 1)[1].split("\npermissions:", 1)[0] + "\n"
    match = re.search(rf"^  {trigger}: *\n((?:    .*\n?)*)", events, re.M)
    return match[1] if match else None


class ReviewWorkflows(unittest.TestCase):
    def test_full_checks_for_both_bases(self):
        for name in ("ci", "codeql"):
            with self.subTest(name=name):
                self.assertEqual(event(name, "pull_request").strip(), "branches: [main, nightly]")
                self.assertEqual(event(name, "push").strip(), "branches: [main]")
        self.assertIn("bash .github/actions/server/test.sh", workflow("ci"))

    def test_review_does_not_publish(self):
        for name in ("pages", "release", "release-check", "container", "release-notify"):
            with self.subTest(name=name):
                self.assertNotRegex(workflow(name), r"(?m)^  pull_request(_target)?:")

    def test_required_checks_can_be_dispatched(self):
        # Pushes made with GITHUB_TOKEN start no pull_request workflows, so site-regenerate.yml starts these on its branch.
        dispatched = re.search(r"(?m)^ +DISPATCH: (.*)$", workflow("site-regenerate"))[1].split()
        self.assertEqual(sorted(dispatched), ["ci.yml", "codeql.yml", "nightly-desktop-check.yml", "nightly-ui.yml"])
        for name in dispatched:
            with self.subTest(name=name):
                self.assertIsNotNone(event(name.removesuffix(".yml"), "workflow_dispatch"))

    def test_site_regenerate_commits_site_only_to_its_branch(self):
        text = workflow("site-regenerate")
        self.assertEqual(event("site-regenerate", "push").strip(), "branches: [nightly]")
        self.assertIn("\n          branch=site/regenerate\n", text)
        self.assertEqual(re.findall(r"git push[^\n]*", text), ['git push --force origin "HEAD:refs/heads/$branch"'])
        self.assertEqual(re.findall(r"git add[^\n]*", text), ["git add -- site"])
        self.assertIn("cancel-in-progress: false", text)

    def test_desktop_checks_always_report(self):
        self.assertNotIn("paths:", event("nightly-desktop-check", "pull_request"))
        for job in ("desktop", "windows"):
            with self.subTest(job=job):
                self.assertRegex(workflow("nightly-desktop-check"),
                                 rf"(?m)^  {job}:\n    needs: changes\n    if: needs.changes.outputs.relevant == 'true'\n")
