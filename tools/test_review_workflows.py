"""Check the repository's block-style event filters without a YAML dependency."""
from pathlib import Path
import re
import unittest


WORKFLOWS = Path(__file__).resolve().parents[1] / ".github" / "workflows"
# The workflows whose checks are required on nightly (and so must run on its merge queue).
REQUIRED = ("ci", "codeql", "nightly-ui", "nightly-desktop-check")
DROP_MICROSOFT = ("sudo rm -f /etc/apt/sources.list.d/microsoft-prod.list "
                  "/etc/apt/sources.list.d/microsoft-prod.sources")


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

    def test_required_checks_run_on_the_merge_queue(self):
        # The merge queue for nightly waits for every required check on its temporary branch; a workflow with a required
        # check that does not run on merge_group leaves queued pull requests waiting forever.
        for name in REQUIRED:
            with self.subTest(name=name):
                self.assertEqual((event(name, "merge_group") or "").strip(), "types: [checks_requested]")
                # pull_request data is empty on merge_group: each use needs a merge_group value beside it.
                for line in workflow(name).splitlines():
                    if "github.event.pull_request." in line:
                        self.assertIn("github.event.merge_group.", line)
                    self.assertNotRegex(line, r"github\.(base_ref|head_ref)\b")
        self.assertIsNone(event("site-regenerate", "merge_group"))

    def test_apt_never_reads_the_microsoft_source(self):
        # packages.microsoft.com is preset on the Ubuntu runners and nothing is installed from it; its 403s fail apt-get update.
        updates = 0
        for path in sorted(WORKFLOWS.glob("*.yml")):
            lines = path.read_text(encoding="utf-8").splitlines()
            for i, line in enumerate(lines):
                if "apt-get update" not in line or line.lstrip().startswith("#"):
                    continue
                updates += 1
                with self.subTest(workflow=path.name, line=i + 1):
                    block = []
                    for before in reversed(lines[:i]):
                        if re.match(r" *(- )?run: *[|>]", before):
                            break
                        block.append(before.strip())
                    self.assertIn(DROP_MICROSOFT, block)
        self.assertGreater(updates, 0)

    def test_desktop_checks_always_report(self):
        self.assertNotIn("paths:", event("nightly-desktop-check", "pull_request"))
        for job in ("desktop", "windows"):
            with self.subTest(job=job):
                self.assertRegex(workflow("nightly-desktop-check"),
                                 rf"(?m)^  {job}:\n    needs: changes\n    if: needs.changes.outputs.relevant == 'true'\n")
