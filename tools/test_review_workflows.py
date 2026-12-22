"""Check the repository's block-style event filters without a YAML dependency."""
from pathlib import Path
import json
import os
import re
import shutil
import subprocess
import tempfile
import unittest


WORKFLOWS = Path(__file__).resolve().parents[1] / ".github" / "workflows"
# The workflows whose checks are required on nightly (and so must run on its merge queue).
REQUIRED = ("ci", "codeql", "nightly-ui", "nightly-desktop-check")
DROP_MICROSOFT = ("sudo rm -f /etc/apt/sources.list.d/microsoft-prod.list "
                  "/etc/apt/sources.list.d/microsoft-prod.sources")


def workflow(name):
    return (WORKFLOWS / (name + ".yml")).read_text(encoding="utf-8")


# Tags a published release can have that are not a vX.Y.Z release: the rolling nightly build and suffixed tags.
NOT_RELEASES = ("nightly-build", "v0.5.0-rc1", "v0.18.0-nightly.20261221")
# The job-level guard both release workflows use; the expression language has no regex, so it rejects any "-".
RELEASE_TAG_GUARD = "startsWith(github.event.release.tag_name, 'v') && !contains(github.event.release.tag_name, '-')"


def run_block(name, step):
    """The shell text of one step's `run: |` block, dedented."""
    text = workflow(name)
    start = text.index(f"- name: {step}\n")
    body = text[start:].split("        run: |\n", 1)[1]
    lines = []
    for line in body.splitlines():
        if line and not line.startswith("          "):
            break
        lines.append(line[10:])
    return "\n".join(lines) + "\n"


def guard_allows(tag):
    """GUARD evaluated in Python, the way GitHub evaluates it."""
    return tag.startswith("v") and "-" not in tag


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
        for name in ("pages", "release", "release-check", "container", "release-notify", "nightly-build"):
            with self.subTest(name=name):
                self.assertNotRegex(workflow(name), r"(?m)^  pull_request(_target)?:")

    def test_required_checks_can_be_dispatched(self):
        # Pushes made with GITHUB_TOKEN start no pull_request workflows, so site-regenerate.yml starts these on its branch.
        # Every workflow that runs on each pull request to nightly (no paths: filter) can carry a required check, so each
        # one is dispatched; a path-filtered one (godot-addon, room-overlay) cannot be required and is not.
        dispatched = re.search(r"(?m)^ +DISPATCH: (.*)$", workflow("site-regenerate"))[1].split()
        every_pr = sorted(
            path.name for path in WORKFLOWS.glob("*.yml")
            if (on_pr := event(path.stem, "pull_request")) is not None
            and re.search(r"(?m)^    branches: \[.*\bnightly\b.*\]", on_pr) and "paths:" not in on_pr)
        self.assertEqual(sorted(dispatched), every_pr)
        self.assertEqual(every_pr, ["ci.yml", "codeql.yml", "nightly-desktop-check.yml", "nightly-ui.yml", "privacy-scan.yml"])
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

    def test_every_c_client_test_is_required(self):
        # The C client tests skip where no C compiler is on PATH. On the Linux runner each must run, so ci.yml lists every
        # one with --require: a new test left off that list could start skipping there and nobody would see it.
        server = WORKFLOWS.parents[1] / "server"
        defined = set()
        for path in server.glob("*_test.go"):
            defined.update(re.findall(r"^func (TestCClient\w*)\(t \*testing\.T\)", path.read_text(encoding="utf-8"), re.M))
        self.assertGreater(len(defined), 30)
        required = set(re.findall(r"--require github\.com/sp00nznet/psnr/server:(TestCClient\w*)", workflow("ci")))
        self.assertEqual(sorted(defined - required), [], "TestCClient* tests missing from ci.yml's --require list")
        self.assertEqual(sorted(required - defined), [], "ci.yml requires TestCClient* tests that do not exist")

    def test_desktop_checks_always_report(self):
        self.assertNotIn("paths:", event("nightly-desktop-check", "pull_request"))
        for job in ("desktop", "windows"):
            with self.subTest(job=job):
                self.assertRegex(workflow("nightly-desktop-check"),
                                 rf"(?m)^  {job}:\n    needs: changes\n    if: needs.changes.outputs.relevant == 'true'\n")

    def test_nightly_builds_are_not_announced_or_checked_as_releases(self):
        self.assertIn(f"    if: {RELEASE_TAG_GUARD}\n", workflow("release-notify"))
        self.assertIn(f"    if: github.event_name != 'release' || ({RELEASE_TAG_GUARD})\n", workflow("release-check"))
        for tag in NOT_RELEASES:
            self.assertFalse(guard_allows(tag), tag)
        self.assertTrue(guard_allows("v0.18.0"))

    @unittest.skipUnless(shutil.which("bash") and shutil.which("grep"), "needs bash and grep")
    def test_release_notify_step_posts_only_vxyz_tags(self):
        # Runs the real step with fake jq and curl that only record that they ran; no network.
        script = run_block("release-notify", "Post the release to Discord")
        with tempfile.TemporaryDirectory() as d:
            fake = Path(d, "bin"); fake.mkdir()
            for tool in ("jq", "curl"):
                (fake / tool).write_text(f"#!/bin/sh\necho {tool} >> \"$CALLS\"\n", encoding="utf-8")
                (fake / tool).chmod(0o755)
            for tag, posts in [(t, False) for t in NOT_RELEASES] + [("v0.18.0", True)]:
                with self.subTest(tag=tag):
                    calls = Path(d, "calls"); calls.write_text("", encoding="utf-8")
                    env = dict(os.environ, PATH=f"{fake}{os.pathsep}{os.environ.get('PATH', '')}", CALLS=str(calls),
                               WEBHOOK="https://discord.invalid/hook", TAG=tag, URL="https://example.invalid/r",
                               PRERELEASE="true", BODY="notes", ROLE="1")
                    out = subprocess.run(["bash", "-c", script], cwd=d, env=env, capture_output=True, text=True)
                    self.assertEqual(out.returncode, 0, out.stderr)
                    self.assertEqual("curl" in calls.read_text(encoding="utf-8"), posts)

    def test_nightly_build_publishes_only_from_its_publish_job(self):
        text = workflow("nightly-build")
        jobs = re.split(r"(?m)^  (?=[a-z-]+:\n)", text.split("\njobs:\n", 1)[1])
        writers = [j.split(":", 1)[0] for j in jobs if "contents: write" in j]
        self.assertEqual(writers, ["publish"])
        self.assertIn("  publish:\n    needs: [gate, release, attest-addon]\n    if: needs.gate.outputs.publish == 'true'\n", text)
        self.assertEqual(re.findall(r"gh release (?:create|delete) [^ ]+", text),
                         ["gh release delete nightly-build", "gh release create nightly-build"])
        self.assertIn("--prerelease --latest=false", text)
        # The add-on build never writes.
        self.assertNotRegex(workflow("godot-addon"), r": write\b")

    def test_nightly_build_runs_nightly_code_only_on_nightly(self):
        # The schedule runs on main; its one job asks for a run on nightly and runs nothing from the repository, so
        # nightly's code never runs in main's context or cache scope. Nothing checks out a ref given as an input.
        text = workflow("nightly-build")
        jobs = dict((j.split(":", 1)[0], j) for j in re.split(r"(?m)^  (?=[a-z-]+:\n)", text.split("\njobs:\n", 1)[1]) if re.match(r"[a-z-]+:\n", j))
        start = jobs["start"]
        self.assertIn("    if: github.event_name == 'schedule'\n", start)
        self.assertNotIn("uses:", start)
        self.assertEqual(re.findall(r"(?m)^\s+run: (.*)$", start),
                         ['gh workflow run nightly-build.yml --repo "$GITHUB_REPOSITORY" --ref nightly -f scheduled=true'])
        self.assertEqual([n for n, j in jobs.items() if "actions: write" in j], ["start"])
        self.assertIn("    if: github.event_name == 'workflow_dispatch'\n", jobs["gate"])
        for name, job in jobs.items():
            if name not in ("start", "gate"):
                self.assertRegex(job, r"\n    needs: ", name)
        for name in ("nightly-build", "release", "godot-addon"):
            self.assertNotIn("inputs.ref", workflow(name), name)
            self.assertNotRegex(workflow(name), r"(?m)^\s+ref: ", name)

    def test_weekly_race_runs_nightly_code_only_on_nightly(self):
        # The weekly race run follows nightly-build's pattern: the schedule (which GitHub runs on main) only asks for a
        # run on nightly, so nightly's code runs only in its own context. The run reports results and publishes nothing.
        text = workflow("weekly-race")
        self.assertIn("\npermissions:\n  contents: read\n", text)
        self.assertRegex(event("weekly-race", "schedule"), r"cron: '\d+ \d+ \* \* 0'")
        self.assertIsNotNone(event("weekly-race", "workflow_dispatch"))
        for trigger in ("push", "pull_request", "merge_group", "release"):
            self.assertIsNone(event("weekly-race", trigger), trigger)
        jobs = dict((j.split(":", 1)[0], j) for j in re.split(r"(?m)^  (?=[a-z-]+:\n)", text.split("\njobs:\n", 1)[1]) if re.match(r"[a-z-]+:\n", j))
        start = jobs.pop("start")
        self.assertIn("    if: github.event_name == 'schedule'\n", start)
        self.assertNotIn("uses:", start)
        self.assertEqual(re.findall(r"(?m)^\s+run: (.*)$", start),
                         ['gh workflow run weekly-race.yml --repo "$GITHUB_REPOSITORY" --ref nightly'])
        self.assertIn("actions: write", start)
        self.assertEqual(sorted(jobs), ["app", "server"])
        for name, job in jobs.items():
            self.assertIn("    if: github.event_name == 'workflow_dispatch'\n", job, name)
            self.assertNotIn("actions: write", job, name)
            self.assertRegex(job, r"go test [^\n]*-race -count=3 -timeout \d+m", name)
            self.assertIn("persist-credentials: false", job, name)
        self.assertNotIn("inputs.ref", text)
        self.assertNotRegex(text, r"(?m)^\s+ref: ")
        for word in ("contents: write", "gh release", "gh issue", "gh pr", "secrets."):
            self.assertNotIn(word, text, word)

    def test_release_workflow_builds_the_nightly_without_a_draft(self):
        text = workflow("release")
        self.assertIsNotNone(event("release", "workflow_call"))
        self.assertIn("  draft:\n    if: github.event_name == 'push' && github.ref_type == 'tag'\n", text)
        self.assertIn("if: env.TAG != 'nightly'", text)

    @unittest.skipUnless(shutil.which("bash") and shutil.which("git"), "needs bash and git")
    def test_nightly_build_gate(self):
        # The real gate step in a scratch repository with a fake gh that answers the two API reads.
        script = run_block("nightly-build", "What to build, and whether to publish")
        with tempfile.TemporaryDirectory() as d:
            repo = Path(d, "repo"); repo.mkdir()
            Path(repo, "VERSION").write_text("0.18.0\n", encoding="utf-8")
            git = ["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"]
            subprocess.run(["git", "init", "-q"], cwd=repo, check=True)
            subprocess.run(git + ["add", "VERSION"], cwd=repo, check=True)
            env0 = dict(os.environ, GIT_COMMITTER_DATE="2026-12-21T05:00:00Z", GIT_AUTHOR_DATE="2026-12-21T05:00:00Z")
            subprocess.run(git + ["commit", "-q", "-m", "v"], cwd=repo, check=True, env=env0)
            sha = subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo, check=True, capture_output=True, text=True).stdout.strip()
            fake = Path(d, "bin"); fake.mkdir()
            (fake / "gh").write_text(
                "#!/bin/sh\ncase \"$2\" in\n  */git/ref/tags/nightly-build) [ -n \"$PUBLISHED\" ] || exit 1; echo \"$PUBLISHED\" ;;\n"
                "  */releases*) echo \"$NEWEST\" ;;\nesac\n", encoding="utf-8")
            (fake / "gh").chmod(0o755)
            cases = [
                # scheduled input, publish input, published sha, newest release -> build, publish
                ("true", "false", "", "v0.18.0", "true", "true"),
                ("true", "false", sha, "v0.18.0", "false", "true"),
                ("true", "false", "0" * 40, "v0.18.1", "true", "true"),
                ("true", "false", "", "v0.17.0", "true", "false"),
                ("true", "false", "", "v0.9.0", "true", "false"),
                ("true", "false", "", "", "true", "false"),
                ("true", "false", "", "v1.0.0", "true", "true"),
                ("false", "false", sha, "v0.18.0", "true", "false"),
                ("false", "true", "", "v0.18.0", "true", "true"),
                ("false", "true", "", "v0.17.0", "true", "false"),
            ]
            def gate(scheduled, publish_input, published, newest, ref="refs/heads/nightly"):
                out_file = Path(d, "out"); out_file.write_text("", encoding="utf-8")
                env = dict(os.environ, PATH=f"{fake}{os.pathsep}{os.environ.get('PATH', '')}", SCHEDULED=scheduled,
                           PUBLISH_INPUT=publish_input, PUBLISHED=published, NEWEST=newest, GITHUB_REF=ref,
                           GITHUB_OUTPUT=str(out_file), GITHUB_REPOSITORY="o/r")
                run = subprocess.run(["bash", "-c", script], cwd=repo, env=env, capture_output=True, text=True)
                return run, out_file
            for ref in ("refs/heads/main", "refs/heads/feature", "refs/tags/v0.18.0"):
                with self.subTest(ref=ref):
                    run, out_file = gate("true", "true", "", "v0.18.0", ref)
                    self.assertNotEqual(run.returncode, 0)
                    self.assertEqual(out_file.read_text(encoding="utf-8"), "")
                    # Refused by the branch check itself, not by a later step that happened to fail.
                    self.assertIn(f"::error::the nightly build runs only on the nightly branch, not {ref} ", run.stdout)
            for scheduled, publish_input, published, newest, build, publish in cases:
                with self.subTest(scheduled=scheduled, input=publish_input, published=bool(published), newest=newest):
                    run, out_file = gate(scheduled, publish_input, published, newest)
                    self.assertEqual(run.returncode, 0, run.stderr)
                    got = dict(line.split("=", 1) for line in out_file.read_text(encoding="utf-8").splitlines())
                    self.assertEqual((got["build"], got["publish"]), (build, publish))
                    self.assertEqual(got["sha"], sha)
                    self.assertEqual(got["version"], "0.18.0+nightly.20261221." + sha[:12])

    @unittest.skipUnless(shutil.which("jq"), "needs jq")
    def test_nightly_build_gate_reads_the_newest_vxyz_release(self):
        # The gate's filter over GitHub's release list (newest first): drafts and other tags are skipped.
        jq_filter = re.search(r"--jq '(\[\.\[\] \| select\(\.draft[^']*)'", workflow("nightly-build"))[1]
        releases = [{"tag_name": "v0.19.0", "draft": True}, {"tag_name": "nightly-build", "draft": False},
                    {"tag_name": "v0.18.1-rc1", "draft": False}, {"tag_name": "v0.18.0", "draft": False},
                    {"tag_name": "v0.17.0", "draft": False}]
        for given, want in [(releases, "v0.18.0"), (releases[:3], ""), ([], "")]:
            with self.subTest(want=want):
                out = subprocess.run(["jq", "-r", jq_filter], input=json.dumps(given), capture_output=True, text=True)
                self.assertEqual(out.returncode, 0, out.stderr)
                self.assertEqual(out.stdout.strip(), want)
