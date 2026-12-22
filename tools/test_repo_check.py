"""Focused, offline repo-check tests using real temporary Git indexes.

Run: python3 -m unittest -v tools.test_repo_check
"""
import contextlib
import io
import json
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import unittest

from tools import repo_check


class RepoCheckTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name) / "repo"
        self.root.mkdir()
        self.git("init", "--quiet")
        self.write("README.md", "# Fixture\n")
        self.write("docs/guide.md", "# Guide\n")
        self.write("scripts/check.sh", "#!/bin/sh\n")
        self.write("app/go.mod", "module example.org/app\n")
        self.write("tools/check.py", "pass\n")
        self.write(repo_check.POLICY, Path(repo_check.__file__).with_name("repo_layout.json").read_text(encoding="utf-8"))
        self.track()

    def git(self, *args):
        return subprocess.run(["git", "-C", str(self.root), *args], check=True, capture_output=True)

    def write(self, name, text):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")
        return path

    def track(self):
        self.git("add", "--all")

    def check(self, root=None):
        err, out = io.StringIO(), io.StringIO()
        with contextlib.redirect_stderr(err), contextlib.redirect_stdout(out):
            code = repo_check.main(["--root", str(root or self.root)])
        return code, err.getvalue(), out.getvalue()

    def good(self):
        code, err, _ = self.check()
        self.assertEqual(code, 0, err)
        self.assertEqual(err, "")

    def bad(self, needle):
        code, err, _ = self.check()
        self.assertEqual(code, 1, err)
        self.assertIn(needle, err)
        return err

    def test_valid_inline_and_reference_links(self):
        self.write("README.md", """# Fixture
[guide](docs/guide.md#guide "title") ![image](docs/image.png)
[ref][guide] [guide][] [guide]
[guide]: <docs/guide.md#guide> 'title'
[empty]() [self](#fixture) [query](?plain=1#fixture)
[dir](scripts/) [root](/docs/guide.md)
[paren](docs/a(b).md) [escaped](docs/a\\(b\\).md)
[space](<docs/a b.md>) [encoded](docs/a%20b.md)
""")
        self.write("docs/image.png", "fake fixture image")
        self.write("docs/a(b).md", "# Parenthesis\n")
        self.write("docs/a b.md", "# Space\n")
        self.track()
        self.good()

    def test_docs_index_must_link_every_docs_page(self):
        self.write("docs/README.md", "# Docs\n[other](guide.md#guide)\n")
        self.track()
        self.good()
        self.write("docs/extra.md", "# Extra\n")
        self.track()
        err = self.bad("docs/README.md:1: docs index does not link docs/extra.md")
        self.assertNotIn("docs/guide.md", err)
        self.write("docs/README.md", "# Docs\n[a](guide.md) [b](./extra.md) [site](https://example.org/x.md)\n")
        self.track()
        self.good()

    # The tested-scope rule: "What has been tested" in docs/connecting.md limits each result, and title rows give a path.

    def write_tested_page(self, intro, row):
        self.write("docs/connecting.md", "# Connecting\n\n## What has been tested\n\n" + intro + "\n\n"
                   "| Claim | How it is known |\n|---|---|\n| A probe gets a reply | `TestProbe` |\n" + row + "\n\n## Next\n\n"
                   "| Claim | How it is known |\n|---|---|\n| The port of B joins | a run |\n")
        self.track()

    SCOPE = "Each result covers only its own build, mode and network, as its row names them."

    def test_tested_scope_and_title_path_pass(self):
        self.write_tested_page(self.SCOPE, "| The port of A (US build) joins a room | a run. Network path: not measured |")
        self.good()
        self.write_tested_page(self.SCOPE, "| The port of A joins a room | a run. Network path: loopback on one PC |")
        self.good()

    def test_tested_scope_line_missing_fails(self):
        self.write_tested_page("The table lists what has been run.", "| The port of A joins a room | a run. Network path: LAN |")
        self.bad("docs/connecting.md:3: tested-scope: the section does not say 'Each result covers only its own build, mode and network'")

    def test_title_row_without_path_fails(self):
        self.write_tested_page(self.SCOPE, "| The port of A joins a room | a run, with the server log |")
        err = self.bad("docs/connecting.md:10: tested-scope: a title row states no \"Network path:\"")
        self.assertEqual(len(err.splitlines()), 1, "rows outside the section and plain claims are not title rows")

    def test_tested_section_must_stay(self):
        self.write("docs/connecting.md", "# Connecting\n\n## Tests\n")
        self.track()
        self.bad("docs/connecting.md:1: tested-scope: no '## What has been tested' section")

    def test_changelog_entry_repeated_under_one_version(self):
        self.write("CHANGELOG.md", """# Changelog

## [Unreleased]

- Server: a new flag.
- Server: a fix that spans
  two lines.
- Server: a fix that spans
  three lines.

## [1.0.0] - 2026-01-01

- Server: a new flag.
""")
        self.track()
        self.good()  # same first line with other text, and the same entry under another version
        self.write("CHANGELOG.md", """## [Unreleased]

- Server: a new flag.
- App: something else.

- Server: a new   flag.
""")
        self.track()
        self.bad("CHANGELOG.md:6: entry repeats line 3 under [Unreleased]; keep one")

    def test_changelog_entry_repeated_under_another_label(self):
        self.write("CHANGELOG.md", """## [Unreleased]

- **Fixed (Go client library): a reply could be lost.** A call now takes it
  first.
- Client (Go), fix: **a reply could be lost.** A call now takes it first.
""")
        self.track()
        err = self.bad("CHANGELOG.md:5: entry repeats line 3 under [Unreleased]; keep one")
        self.assertEqual(err.count("entry repeats"), 1)

    def test_docs_index_ignores_subfolders_and_is_optional(self):
        self.write("docs/sub/page.md", "# Sub\n")
        self.track()
        self.good()
        self.write("docs/README.md", "# Docs\n[a](guide.md)\n")
        self.track()
        self.good()

    def test_linked_image_target_is_checked(self):
        self.write("README.md", "[![image](docs/missing.png)](https://example.invalid/)\n")
        self.bad("missing tracked target: 'docs/missing.png'")
        self.write("docs/missing.png", "fixture image")
        self.track()
        self.good()
        self.write("README.md", "[![image][img]](docs/guide.md)\n[img]: docs/nope.png\n")
        self.bad("missing tracked target: 'docs/nope.png'")

    def test_multiline_reference_definition_fails_explicitly(self):
        self.write("README.md", "[ref]:\n  docs/missing.md\n[ref]\n")
        self.bad("unsupported multiline/empty Markdown reference definition")

    def test_missing_link_and_untracked_target(self):
        self.write("README.md", "[missing](docs/missing.md)\n")
        self.write("docs/missing.md", "# Present but not tracked\n")
        self.bad("README.md:1: missing tracked target: 'docs/missing.md'")
        self.track()
        self.good()
        (self.root / "docs/missing.md").unlink()
        self.bad("missing tracked target")

    def test_bad_anchor(self):
        self.write("README.md", "[bad](docs/guide.md#no-such-heading)\n")
        self.bad("missing Markdown anchor")

    def test_duplicate_unicode_and_explicit_anchors(self):
        self.write("docs/guide.md", """# Repeat
# Repeat
# Repeat-1
# Repeat
Setext heading
--------------
## Hello, *World*! `x_y` &amp; café
## _Emphasis_ and `_literal_`
<a id="chosen"></a><a name='legacy'></a>
""")
        fragments = ("repeat", "repeat-1", "repeat-1-1", "repeat-2", "setext-heading", "hello-world-x_y--café", "emphasis-and-_literal_", "chosen", "legacy")
        self.write("README.md", "\n".join(f"[link](docs/guide.md#{fragment})" for fragment in fragments))
        self.good()
        self.write("README.md", "[bad](docs/guide.md#repeat-3)\n")
        self.bad("missing Markdown anchor")

    def test_heading_links_use_rendered_text_for_slugs(self):
        self.write("docs/a(b).md", "# Parenthesis\n")
        self.write("README.md", """# [Fixture][guide]
# [Fixture](docs/a(b).md)
# [Fixture][]
# [Fixture]
[guide]: docs/guide.md
[Fixture]: docs/a(b).md
[first](#fixture) [second](#fixture-1) [third](#fixture-2) [fourth](#fixture-3)
""")
        self.track()
        self.good()
        self.write("README.md", "# [Fixture][guide]\n[guide]: docs/guide.md\n[bad](#fixtureguide)\n")
        self.bad("missing Markdown anchor")

    def test_heading_inline_code_is_text_but_not_an_explicit_anchor(self):
        self.write("README.md", '# `<a id="fake"></a>` code\n[ok](#-code)\n[bad](#fake)\n')
        self.bad("README.md:3: missing Markdown anchor")

    def test_fenced_inline_code_and_comments_are_ignored(self):
        self.write("README.md", """# Fixture
`[bad](missing.md)` ``[also bad](absent.md)``
```markdown
[bad](missing.md)
# Phantom
````
~~~
[bad][missing]
~~~
> ```
> [bad](missing.md)
> ```
<!-- [bad](missing.md) -->
[real](docs/guide.md)
""")
        self.good()
        self.write("README.md", self.root.joinpath("README.md").read_text() + "[bad](#phantom)\n")
        self.bad("missing Markdown anchor")

    def test_undefined_reference_and_broken_reference_definition(self):
        self.write("README.md", "[label][unknown]\n")
        self.bad("undefined Markdown reference 'unknown'")
        self.write("README.md", "[label][broken]\n[broken]: docs/nope.md\n")
        self.bad("missing tracked target")

    def test_malformed_real_link_is_diagnosed(self):
        self.write("README.md", "[bad](docs/guide.md \"unterminated)\n")
        self.bad("unsupported Markdown link/title syntax")

    def test_external_links_are_not_fetched(self):
        self.write("README.md", """[http](https://example.invalid/docs/missing.md#nothing)
[scheme](custom:docs/nope) [mail](mailto:?subject=fixture)
[protocol relative](//example.invalid/docs/nope)
""")
        self.good()

    def test_path_traversal_is_rejected(self):
        self.write("README.md", "[bad](../outside.md)\n[encoded](%2e%2e/outside.md)\n")
        self.bad("path escapes repository")

    def test_symlink_target_and_source_containment(self):
        outside = Path(self.tmp.name) / "outside.md"
        outside.write_text("# Outside\n")
        try:
            (self.root / "docs/link.md").symlink_to(outside)
        except OSError as exc:
            self.skipTest(f"symlinks unavailable: {exc}")
        self.write("README.md", "[bad](docs/link.md)\n")
        self.bad("path escapes repository")
        self.track()
        self.bad("tracked path escapes repository")

    def test_tracked_symlink_to_untracked_input_is_rejected(self):
        self.write("docs/private.md", "# Private\n[do not read](secret.md)\n")
        try:
            (self.root / "docs/link.md").symlink_to("private.md")
        except OSError as exc:
            self.skipTest(f"symlinks unavailable: {exc}")
        self.git("add", "docs/link.md")
        self.write("README.md", "[bad](docs/link.md#private)\n")
        err = self.bad("resolved file is not tracked")
        self.assertNotIn("secret.md", err)
        (self.root / "docs/link.md").unlink()
        (self.root / "docs/link.md").symlink_to("guide.md")
        self.write("README.md", "[good](docs/link.md#guide)\n")
        self.good()

    def test_policy_symlink_is_validated_before_read(self):
        outside = Path(self.tmp.name) / "outside.json"
        outside.write_text("not JSON; must never be parsed")
        policy = self.root / repo_check.POLICY
        policy.unlink()
        try:
            policy.symlink_to(outside)
        except OSError as exc:
            self.skipTest(f"symlinks unavailable: {exc}")
        self.git("add", repo_check.POLICY)
        self.bad("tracked path escapes repository")
        policy.unlink()
        self.write("tools/untracked.json", "also not JSON")
        policy.symlink_to("untracked.json")
        self.bad("resolved file is not tracked")

    def test_policy_schema_is_validated_without_traceback(self):
        for value in ([], {}, {"root_files": "README.md", "top_directories": ["tools"]}, {"root_files": [1], "top_directories": ["tools"]}):
            with self.subTest(value=value):
                self.write(repo_check.POLICY, json.dumps(value))
                err = self.bad("layout policy")
                self.assertNotIn("Traceback", err)

    def test_policy_must_be_a_tracked_input(self):
        self.git("rm", "--cached", repo_check.POLICY)
        self.bad("missing tracked input: 'tools/repo_layout.json'")

    def test_symlink_parent_traversal_is_not_normalized_away(self):
        outside = Path(self.tmp.name) / "other" / "child"
        outside.mkdir(parents=True)
        try:
            (self.root / "docs/link").symlink_to(outside, target_is_directory=True)
        except OSError as exc:
            self.skipTest(f"symlinks unavailable: {exc}")
        self.write("README.md", "[bad](docs/link/../guide.md)\n")
        self.bad("path escapes repository")

    def test_unexpected_tracked_layout_only(self):
        self.write("new.md", "# Untracked\n")
        self.write("assets/image.png", "untracked")
        self.good()
        self.track()
        err = self.bad("unexpected root filename")
        self.assertIn("assets/image.png:1: unexpected top-level directory", err)

    def workflow(self, text):
        self.write(".github/workflows/test.yml", text)
        self.track()

    def test_missing_static_workflow_paths(self):
        self.workflow("""jobs:
  test:
    steps:
      - run: sh scripts/missing.sh
      - run: python3 ./missing.py
      - uses: ./missing-action
      - uses: docker/build-push-action@abc
        with:
          file: docker/Missingfile
""")
        err = self.bad("scripts/missing.sh")
        for value in ("./missing.py", "./missing-action", "docker/Missingfile"):
            self.assertIn(f"missing tracked target: '{value}'", err)

    def test_workflow_quoted_paths_retain_spaces(self):
        self.write("scripts/space name.sh", "#!/bin/sh\n")
        self.workflow("""jobs:
  test:
    steps:
      - run: sh "scripts/space name.sh"
      - run: 'sh "scripts/space name.sh"'
      - run: sh 'scripts/space name.sh'
""")
        self.good()
        self.workflow('jobs:\n  test:\n    steps:\n      - run: sh "scripts/missing space.sh"\n')
        err = self.bad("missing tracked target: 'scripts/missing space.sh'")
        self.assertNotIn("target: 'scripts/missing'", err)

    def test_declared_venv_output_is_scoped_to_run_and_job(self):
        self.workflow("""jobs:
  test:
    steps:
      - run: |
          python3 -m venv tools/venv
          tools/venv/bin/python tools/check.py
      - run: tools/venv/bin/python tools/check.py
""")
        self.good()
        with (self.root / ".github/workflows/test.yml").open("a") as f:
            f.write("""      - uses: actions/upload-artifact@abc
        with:
          path: tools/venv/output.txt
  other:
    steps:
      - run: tools/venv/bin/python tools/check.py
""")
        err = self.bad("missing tracked target: 'tools/venv/output.txt'")
        self.assertIn("missing tracked target: 'tools/venv/bin/python'", err)
        self.write("README.md", "[source link](tools/venv/source.md)\n")
        self.bad("missing tracked target: 'tools/venv/source.md'")

    def test_undeclared_generated_looking_source_still_fails(self):
        self.workflow("jobs:\n  test:\n    steps:\n      - run: python tools/venv/check.py\n")
        self.bad("missing tracked target: 'tools/venv/check.py'")

    def test_venv_declaration_cannot_hide_tracked_sources(self):
        self.workflow("""jobs:
  test:
    steps:
      - run: |
          python3 -m venv tools
          python tools/missing.py
""")
        err = self.bad("generated venv overlaps tracked files")
        self.assertIn("missing tracked target: 'tools/missing.py'", err)

    def test_workflow_cwd_defaults_override_and_root_action_input(self):
        self.workflow("""defaults:
  run:
    working-directory: docs
jobs:
  test:
    defaults:
      run:
        working-directory: app
    steps:
      - run: python3 ../tools/check.py
      - uses: actions/setup-go@abc
        with:
          cache-dependency-path: app/go.mod
      - working-directory: .
        run: sh scripts/check.sh
      - run: sh scripts/missing.sh
        working-directory: .
  other:
    steps:
      - run: cat ../README.md
""")
        err = self.bad("scripts/missing.sh")
        self.assertEqual(len(err.splitlines()), 1, err)
        self.write("scripts/missing.sh", "#!/bin/sh\n")
        self.track()
        self.good()

    def test_workflow_dynamic_external_generated_and_go_paths(self):
        self.workflow("""jobs:
  test:
    steps:
      - run: |
          python tools/${{ matrix.file }}.py
          sh scripts/$SCRIPT
          curl https://example.invalid/scripts/missing.sh
          ./gitleaks git .
          go test ./...
          # scripts/obsolete.sh is only a comment.
          cat dist/output.txt
          python "$RUNNER_TEMP/tools/test.py"
      - uses: docker/build-push-action@abc
        with:
          file: ${{ matrix.dockerfile }}
          context: https://example.invalid/missing
      - uses: actions/upload-artifact@abc
        with:
          path: dist/
""")
        self.good()

    def test_workflow_globs(self):
        self.workflow("on:\n  push:\n    paths: ['docs/**']\n")
        self.good()
        self.workflow("on:\n  push:\n    paths: ['docs/**/*.md']\n")
        self.good()
        self.workflow("on:\n  push:\n    paths: ['docs/missing/**']\n")
        self.bad("missing tracked target")

    def test_workflow_path_field_unsupported_alias_is_error(self):
        self.workflow("jobs:\n  test:\n    steps:\n      - working-directory: *cwd\n        run: echo hi\n")
        self.bad("unsupported path syntax")

    def test_globs_keep_single_star_within_path_segments(self):
        self.write("scripts/nested/input.txt", "fixture\n")
        self.workflow("on:\n  push:\n    paths: ['scripts/*.txt']\n")
        self.bad("missing tracked target")
        self.workflow("on:\n  push:\n    paths: ['scripts/**/*.txt']\n")
        self.good()
        self.workflow("on:\n  push:\n    paths: ['scripts/nested/*.txt']\n")
        self.good()
        self.write("scripts/direct.txt", "fixture\n")
        self.workflow("on:\n  push:\n    paths: ['scripts/**/*.txt']\n")
        self.good()

    def test_dependabot_flow_and_block_lists(self):
        self.write(".github/dependabot.yml", """version: 2
updates:
  - package-ecosystem: gomod
    directory: /
  - package-ecosystem: docker
    directories: ['/app', /docs]
  - package-ecosystem: docker
    directories:
      - /scripts
      - '/tools'
""")
        self.track()
        self.good()
        with (self.root / ".github/dependabot.yml").open("a") as f:
            f.write("      - /missing\n")
        self.bad("missing tracked target: '/missing'")

    def test_dependabot_unsupported_path_syntax(self):
        self.write(".github/dependabot.yml", "updates:\n  - directories: *dirs\n")
        self.track()
        self.bad("unsupported path syntax")

    def test_workflow_unsupported_yaml_merge(self):
        self.workflow("jobs:\n  test:\n    <<: *defaults\n    steps:\n      - run: echo hi\n")
        self.bad("unsupported YAML merge")

    def test_config_traversal(self):
        self.workflow("jobs:\n  test:\n    steps:\n      - working-directory: ../outside\n        run: echo hi\n")
        self.bad("path escapes repository")

    def test_diagnostics_are_sorted_and_repeatable(self):
        self.write("README.md", "[z](docs/z.md)\n[a](docs/a.md)\n")
        err = self.bad("missing tracked target")
        self.assertEqual(err, self.check()[1])
        self.assertEqual(err.splitlines(), sorted(err.splitlines()))

    def test_unversioned_subdirectory_cannot_use_ancestor_index(self):
        child = self.root / "export"
        child.mkdir()
        code, err, _ = self.check(child)
        self.assertEqual(code, 1)
        self.assertIn("--root must be the Git repository root", err)

    def test_empty_index_is_error(self):
        self.git("rm", "--cached", "-r", ".")
        self.bad("repository has no tracked files")

    # The release note rule: the README's "Release archives" note follows VERSION through a version span.

    RELEASE_URL = "https://example.invalid/r/releases/tag/"

    def release_tree(self, note, steps="Replace every `vX.Y.Z` below with one tag.\nUse the name its installer prints.\n"):
        self.write("VERSION", "0.4.0\n")
        self.write("README.md", "# Fixture\n\n#### Release archives\n\n> [!NOTE]\n> " + note + " is a pre-release.\n")
        self.write("docs/installing.md", "# Installing\n\n## Install, step by step\n\n" + steps + "\n1. Download v0.1.0.\n")
        self.track()

    def test_release_note_in_a_current_span_passes(self):
        self.release_tree(f"<!-- version -->[v0.4.0]({self.RELEASE_URL}v0.4.0)<!-- /version -->")
        self.good()

    def test_release_note_outside_a_span_fails(self):
        self.release_tree(f"[v0.3.0]({self.RELEASE_URL}v0.3.0)")
        err = self.bad("README.md:6: release-note: the \"Release archives\" note has no <!-- version --> span")
        self.assertIn("README.md:6: release-note: the \"Release archives\" note names v0.3.0 outside a <!-- version --> span; VERSION says 0.4.0", err)

    def test_release_note_with_an_old_span_fails(self):
        self.release_tree(f"<!-- version -->[v0.3.0]({self.RELEASE_URL}v0.3.0)<!-- /version -->")
        self.bad("README.md:6: release-note: the \"Release archives\" note names v0.3.0, VERSION says 0.4.0")

    def test_release_note_half_in_a_span_fails(self):
        self.release_tree(f"<!-- version -->[v0.4.0]<!-- /version -->({self.RELEASE_URL}v0.3.0)")
        self.bad("names v0.3.0 outside a <!-- version --> span")

    def test_release_note_heading_must_stay(self):
        self.release_tree("<!-- version -->v0.4.0<!-- /version -->")
        self.write("README.md", "# Fixture\n\n#### Archives\n\n> [!NOTE]\n> v0.3.0 is a pre-release.\n")
        self.track()
        self.bad("README.md:1: release-note: no '#### Release archives' heading")

    def test_install_steps_name_no_fixed_release(self):
        self.release_tree("<!-- version -->v0.4.0<!-- /version -->",
                          "Replace every `vX.Y.Z` below with one tag.\nFor example, use `v0.3.0` throughout.\n")
        err = self.bad("docs/installing.md:6: release-note: the install steps name v0.3.0; name no fixed release")
        self.assertNotIn("v0.1.0", err, "only the first paragraph of the steps is checked")

    def test_release_note_needs_version(self):
        self.write("README.md", "# Fixture\n\n#### Release archives\n\n> [!NOTE]\n> v0.3.0 is a pre-release.\n")
        self.track()
        self.good()

    # The old-name rule: re-psn, re_psn, RE_PSN and re:psn stay out of tracked text except where the allowlist says.

    def test_old_name_in_a_new_docs_file_fails(self):
        self.write("docs/new.md", "# New page\n\nRun re-psn to start it.\n")
        self.track()
        err = self.bad("docs/new.md:3: old name 're-psn'")
        self.assertIn("OLD_NAME_ALLOWED", err)
        self.assertEqual(len(err.splitlines()), 1)

    def test_every_old_spelling_is_reported_with_its_line(self):
        self.write("docs/new.md", "# New\nre-psn\nre_psn_rooms\nset RE_PSN_HTTP=1\nre:psn://add\nopen-net is fine\n")
        self.track()
        err = self.bad("docs/new.md:2: old name 're-psn'")
        for needle in ("docs/new.md:3: old name 're_psn'", "docs/new.md:4: old name 'RE_PSN'", "docs/new.md:5: old name 're:psn'"):
            self.assertIn(needle, err)
        self.assertEqual(len(err.splitlines()), 4)

    def test_other_names_are_not_old_names(self):
        self.write("docs/new.md", "# New\nopen-net, open_net_rooms, OPEN_NET_HTTP, PSNR_ADDR, psnr.c, RePSN, repsn.org\n")
        self.track()
        self.good()

    def test_old_name_in_any_text_file_type_fails(self):
        self.write("scripts/run.sh", "#!/bin/sh\nsystemctl restart re-psn\n")
        self.write("tools/gen.py", "NAME = 're_psn'\n")
        self.track()
        err = self.bad("scripts/run.sh:2: old name 're-psn'")
        self.assertIn("tools/gen.py:1: old name 're_psn'", err)

    def test_allowlisted_line_passes(self):
        self.write("docs/guide.md", "# Guide\nSee [open-net official](https://open-net.undecuple.com/).\nopen-net began as a fork.\n"
                   "Old header: re-psn-app-grant-v1\nSee [Renamed from re-psn](renamed.md).\n")
        self.write("docs/renamed.md", "# Renamed from re-psn\n")
        self.track()
        self.good()

    def test_allowed_text_does_not_hide_another_old_name_on_its_line(self):
        self.write("docs/guide.md", "# Guide\nre-psn-app-grant-v1 is fine, but re-psn alone is not.\n")
        self.track()
        self.bad("docs/guide.md:2: old name 're-psn'")

    def test_allowlisted_files_and_directories_pass_whole(self):
        self.write("CHANGELOG.md", "# Changelog\n- re-psn 0.17.0, RE_PSN_HTTP and re_psn_players\n")
        self.write("docs/renamed.md", "# Renamed from re-psn\nre-psn:// links\n")
        self.write("server/config.go", "package main\n// RE_PSN_ is read as an alias\n")
        self.write("app/internal/addlink/addlink.go", 'package addlink\nconst OldScheme = "re-psn"\n')
        self.track()
        self.good()

    def test_retired_name_stays_out_of_active_intros(self):
        self.write("README.md", "# Fixture\nopen-net (formerly re-psn) serves games.\n")
        self.write("docs/guide.md", "# Guide\n> **open-net was called re-psn** in older builds.\n")
        self.track()
        error = self.bad("README.md:2: old name 're-psn'")
        self.assertIn("docs/guide.md:2: old name 're-psn'", error)

    def test_binary_and_non_utf8_files_are_skipped(self):
        (self.root / "docs").mkdir(exist_ok=True)
        (self.root / "docs" / "blob.bin").write_bytes(b"re-psn\0\xff\xfe")
        (self.root / "docs" / "latin1.txt").write_bytes("re-psn caf\xe9\n".encode("latin-1"))
        self.track()
        self.good()

    def test_allowlist_entries_have_a_one_line_reason(self):
        self.assertGreater(len(repo_check.OLD_NAME_ALLOWED), 10)
        for where, pattern, reason in repo_check.OLD_NAME_ALLOWED:
            with self.subTest(where=where, pattern=pattern):
                self.assertTrue(where is None or (isinstance(where, str) and where))
                self.assertTrue(pattern is None or re.compile(pattern))
                self.assertTrue(reason.strip(), "an allowlist entry needs a reason")
                self.assertNotIn("\n", reason)
                self.assertTrue(where is not None or pattern is not None, "an entry for every file and every text would allow everything")

    # The C client files rule: the core is psnr.c and psnr.h, so no feature row or guide calls it one file.

    def test_c_client_one_file_claims_fail(self):
        self.write("docs/features.tsv", "id\tarea\tfeature\tdetail\nclient-c\tClient\tC client\tOne file with no threads.\n")
        self.write("docs/guides/port.md", "# Port\n\n| The C client: one file, no threads | `client-c` | available |\n")
        self.write("ROADMAP.md", "# Roadmap\n- [client-c] A one-file C client with no dependencies.\n")
        self.write("docs/guide.md", "# Guide\nThe C client is a single file.\n")
        self.track()
        err = self.bad("docs/features.tsv:2: c-client-files: the C client is two files, psnr.c and psnr.h")
        for needle in ("docs/guides/port.md:3: c-client-files", "ROADMAP.md:2: c-client-files", "docs/guide.md:2: c-client-files"):
            self.assertIn(needle, err)
        self.assertEqual(len(err.splitlines()), 4)

    def test_c_client_two_files_and_other_one_file_text_pass(self):
        self.write("docs/features.tsv", "id\tarea\tfeature\tdetail\nclient-c\tClient\tC client\tTwo files, `psnr.c` and `psnr.h`.\n"
                   "client-connect-policy\tClient\tPolicy\tOne file of rules.\n")
        self.write("docs/guides/port.md", "# Port\n\n| The C client: two files (`psnr.c`, `psnr.h`) | `client-c` | available |\n"
                   "| Vendor one file: `psnr_single.h` holds `psnr.h` and `psnr.c` | `client-c` | available |\n")
        self.write("docs/guide.md", "# Guide\nBuild the C client, or use the single-file Python client.\n"
                   "Tests sit one file per behaviour. The C client's tests are C programs.\n")
        self.write("CHANGELOG.md", "# Changelog\n- [client-c] A one-file C client.\n")
        self.write("site/index.html", "<p>C client: one file</p>\n")
        self.write("site/notes.md", "The C client: one file\n")
        self.track()
        self.good()


class RealTreeTest(unittest.TestCase):
    """The old-name rule against this repository's own tracked files."""

    ROOT = Path(repo_check.__file__).resolve().parent.parent

    def tracked(self):
        try:
            out = subprocess.run(["git", "-C", str(self.ROOT), "ls-files", "-z"], check=True, capture_output=True).stdout
        except (OSError, subprocess.CalledProcessError):
            self.skipTest("not a Git checkout")
        return out.decode("utf-8").split("\0")[:-1]

    def old_name_errors(self, root):
        err = io.StringIO()
        with contextlib.redirect_stderr(err), contextlib.redirect_stdout(io.StringIO()):
            repo_check.main(["--root", str(root)])
        return [line for line in err.getvalue().splitlines() if ": old name " in line]

    def test_this_tree_has_no_unallowed_old_names(self):
        self.tracked()
        self.assertEqual(self.old_name_errors(self.ROOT), [])

    # main before the rename (#386): the tree the rule has to refuse.
    BEFORE_RENAME = "d6b38606b67c"

    def test_rule_fails_on_the_tree_before_the_rename(self):
        self.tracked()
        have = subprocess.run(["git", "-C", str(self.ROOT), "cat-file", "-e", self.BEFORE_RENAME + "^{commit}"], capture_output=True)
        if have.returncode:
            self.skipTest(f"{self.BEFORE_RENAME} is not in this clone (a shallow clone has no history)")
        with tempfile.TemporaryDirectory() as tmp:
            old = Path(tmp) / "old"
            old.mkdir()
            archive = subprocess.run(["git", "-C", str(self.ROOT), "archive", "--format=tar", self.BEFORE_RENAME], check=True, capture_output=True).stdout
            with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
                tar.extractall(old, filter="data") if hasattr(tarfile, "data_filter") else tar.extractall(old)
            for args in (("init", "--quiet"), ("add", "--all")):
                subprocess.run(["git", "-C", str(old), *args], check=True, capture_output=True)
            errors = self.old_name_errors(old)
        self.assertGreater(len(errors), 50, "the tree before the rename is full of the old name")
        self.assertTrue(any(e.startswith("README.md:") for e in errors))
        self.assertTrue(any(e.startswith("server/") for e in errors))

    # tools/repo_check.py and its tests spell every unscoped entry themselves, so they cannot count as the place an
    # unscoped (None) entry is used.
    OWN_FILES = ("tools/repo_check.py", "tools/test_repo_check.py")

    def texts(self):
        texts = {}
        for name in self.tracked():
            try:
                texts[name] = (self.ROOT / name).read_bytes().decode("utf-8")
            except (OSError, UnicodeDecodeError):
                pass
        return texts

    def dead_entries(self, entries, texts):
        """Entries that match no tracked file, or no text in the files they cover."""
        dead = []
        for where, pattern, reason in entries:
            scope = [n for n in texts if where is None or n == where or (where.endswith("/") and n.startswith(where))]
            if where is None:
                scope = [n for n in scope if n not in self.OWN_FILES]
            if not scope:
                dead.append(f"no tracked file matches {where!r} ({reason})")
            elif pattern is not None and not any(re.search(pattern, texts[n]) for n in scope):
                dead.append(f"{pattern!r} matches nothing in {where!r} ({reason})")
        return dead

    def test_no_allowlist_entry_is_dead(self):
        self.assertEqual(self.dead_entries(repo_check.OLD_NAME_ALLOWED, self.texts()), [])

    def test_a_planted_dead_entry_is_caught(self):
        texts = self.texts()
        planted = [
            (None, re.escape("zzzz-nomatch"), "an unscoped literal nothing uses"),
            ("README.md", re.escape("zzzz-nomatch"), "a line pattern nothing uses"),
            ("docs/no-such-page.md", None, "a file that is not tracked"),
        ]
        for entry in planted:
            with self.subTest(entry=entry):
                self.assertEqual(len(self.dead_entries(list(repo_check.OLD_NAME_ALLOWED) + [entry], texts)), 1)


if __name__ == "__main__":
    unittest.main()
