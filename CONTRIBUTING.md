# Contributing

How to report a problem or send a change to open-net: the ground rules, what a pull request should hold, and which tests to run.
open-net began as a fork of [sp00nznet/psnr](https://github.com/sp00nznet/psnr), by sp00nz, and is now a repository of its own. Bug reports, fixes and ideas are welcome here, through
the issue forms (bug report, feature request, title request) or a pull request. The [developer guide](docs/developers.md) walks through setup and a change; [Requesting a title](docs/title-requests.md) says what to send for a game. Something that is also wrong in upstream may be worth
reporting there too.

## Ground rules

- **No game material, ever:** no disc or update files, decrypted or lifted game code, extracted assets, saves, keys or
  firmware, and no links to them. The server never carries game data; room blobs are capped at 4096 bytes.
- **No secrets or private logs:** remove user names and paths from anything you paste.
> [!IMPORTANT]
> Security problems: see [SECURITY.md](SECURITY.md), not an issue.

## Making a change

- Branch from `nightly` for development and target `nightly` in your pull request. Leave promotion to `main` to maintainers.
- One focused change per pull request, with tests in the same commit. Say what you ran and what you did not.
- For UI changes, follow the [interface review](docs/developers.md#interface-review). Reuse the shared controls and
  palette. Include the source and generator for new images, and check that repeated builds produce identical bytes.
- Licence: a change to `client/` is contributed under MIT ([client/LICENSE](client/LICENSE)); any other change under
  AGPL-3.0-or-later ([LICENSE](LICENSE)). [NOTICE.md](NOTICE.md) has the details.
- A change to the wire format updates [docs/api.md](docs/api.md) and [docs/protocol.md](docs/protocol.md) in the same commit, keeps old clients working where it can ([docs/protocol.md](docs/protocol.md) section 13), and says so in `CHANGELOG.md`.
- Do not commit the generated website files in `site/` (the pages, `data.json`, the badge, the favicon and `site/docs/`).
  After your pull request is merged into `nightly`, CI runs `tools/site.py` and opens or updates one pull request,
  "site: regenerate", that brings `site/` up to date; a maintainer merges it. Run `python3 tools/site.py` locally to
  preview the site, then restore the generated files before you commit (the command is in
  [docs/website.md](docs/website.md#how-site-is-updated)); CI checks that it builds. The hand-written files in `site/`
  (`style.css` and the `.js` files) are committed as usual.
- Commits: a plain subject line, then a short body saying what and why.
- The [pull request template](.github/pull_request_template.md) asks for Why, Change, Tests, Evidence and Overlap.
- Using an AI coding agent is fine; you remain responsible for what it submits, and the pull request should say so. [AGENTS.md](AGENTS.md) has the commands and rules for agents.

## Testing

What to run first (CI runs these and more: the full list is in [.github/workflows/ci.yml](.github/workflows/ci.yml), and
[AGENTS.md](AGENTS.md#before-you-commit) has the longer local list):

```sh
test -z "$(gofmt -l server)"
go vet ./...
go test -race ./...
python3 tools/repo_check.py
```

For changes under `app/`, also run `(cd app && test -z "$(gofmt -l .)" && go vet ./... && go test -mod=readonly -race ./...)`, and `cargo test --locked` in `app/shell/` for the window.

For changes to the native window’s dependencies, install cargo-audit and run
`cargo fetch --locked --manifest-path app/shell/Cargo.toml` followed by
`cargo audit --deny yanked --file app/shell/Cargo.lock` from the repository root. This includes registry withdrawals as well as the
RustSec advisory check. CI fails on either. Check other warnings before updating the lockfile. A version
can be withdrawn for reasons unrelated to security.

The repository check is offline and uses Python's standard library plus Git. It checks tracked root filenames and
top-level directories against `tools/repo_layout.json`, local Markdown links and heading/explicit anchors, and static
repository input paths in workflows and Dependabot. Stage new source files before checking so they appear in the
tracked inventory. Update the layout allowlist deliberately when adding a root file or top-level directory.
It also fails on the project's old name (`re-psn`, `re_psn`, `RE_PSN`, `re:psn`) anywhere it isn't kept on purpose. The kept
places are listed in `OLD_NAME_ALLOWED` in `tools/repo_check.py`, each with a reason (see `docs/renamed.md`).
It also fails when a `CHANGELOG.md` entry says the same as an earlier one under the same version, ignoring the leading
label (`Server:`, `App, fix:`, `**Fixed (C client):**`), bold, case and line breaks: a rebase that keeps both sides of a
CHANGELOG conflict can bring an old copy of an entry back.

It does not fetch external links or interpret arbitrary shell commands or GitHub expressions. Common artifact
directories such as `dist/` are outside the static input scan. A standalone `python -m venv PATH` declaration also
excludes that generated subtree from run references in the same job, unless it overlaps tracked files; undeclared
paths under source directories still require tracked targets. The checker and its tests document the supported
Markdown/config forms; it is not a general YAML validator.
Run it from any directory with `python3 /path/to/checkout/tools/repo_check.py`, or pass `--root /path/to/checkout`.

On Linux the tests also build `client/test_psnr.c` and run it against the server (they skip without a C compiler).
`nix develop` gives a shell with Go and gcc. CI also runs `govulncheck`, a secret scan and the NAT lab (`sh lab/run.sh`, needs Docker).

For a focused native C-client and Go app-client check against temporary loopback servers, run
`python3 tools/loopback.py` (optionally `--race`). It fails if a required test skips and cleans up its owned phase
processes. See [docs/testing.md](docs/testing.md) for prerequisites, deadlines and coverage limits.

CI uses `tools/check_conformance.py` with Go's JSON test output to require the native C-client test on Linux and the four
app client conformance tests, and the app's other required tests, on Linux and Windows to pass. A missing, skipped or failed required test fails that job,
even if the Go command otherwise succeeds. Unrelated platform-specific skips remain allowed. Local `go test` commands
keep their existing skip behavior when optional tooling or server source is unavailable. The wrapper forwards test
output and also fails if the Go command fails or its JSON output is invalid; run it from the same directory as `go test`:

```sh
python3 tools/check_conformance.py --require github.com/sp00nznet/psnr/server:TestCClient -- go test -race -json ./...
```

`--require-prefix PACKAGE:PREFIX:MIN` requires a whole family: every top-level test of the package whose name starts with the
prefix must pass (none failed or skipped, in any repetition) and at least MIN must have passed. The Linux app job uses it for the
`TestConformance` tests of the Go client (MIN 14), so a new conformance test is held to the rule without a new line in the
workflow; when you add one, raise MIN in the same commit.

## Privacy scan

Before pushing a branch, maintainers run the privacy scan over its commits:

```sh
python3 tools/privacy_scan.py                       # the range origin/nightly..HEAD
python3 tools/privacy_scan.py --range BASE..HEAD --require-terms
```

It checks every commit in the range: the author and committer are identities listed in
[tools/privacy_scan.json](tools/privacy_scan.json); no attribution trailer (such as `Co-Authored-By` or `Signed-off-by`)
or "Generated with" line is in a commit message or an added line; no private term is in a commit message, an added
line or the path of an added or renamed file; and, when `gitleaks` is on `PATH`, no secret (with
[.gitleaks.toml](.gitleaks.toml) and `--redact`). It exits 0 when clean, 1 on findings and 2 on a usage or
configuration error.
Dependabot's commits pass with their `Signed-off-by` line: `trailer_exempt_authors` in the same file exempts that one
pattern, in commit messages only, for commits whose author is exactly Dependabot's identity; every other check applies.

The private terms are never in the repository. Put them, one per line, in `.privacy-terms` at the top of your checkout
(git-ignored; the scan refuses a term file that git tracks), pass another file with `--terms FILE`, or set the
`PRIVACY_TERMS` environment variable. A term matches as a case-insensitive substring; a line starting with `re:` is a
regular expression. Blank lines and lines starting with `#` are ignored. Without a list the term check is skipped,
with one line saying so, and the other checks still run; `--require-terms` makes a missing list an error.

A finding names only the place (the commit, or the file and line) and the term's number in the list, counting terms
only, never the term or the matching text, so the output is safe to paste or to show in a public log.

CI runs the same scan on every pull request to `nightly` and `main`, in the merge queue and on demand
([.github/workflows/privacy-scan.yml](.github/workflows/privacy-scan.yml), job `privacy-scan`), over the pull request's
range, with gitleaks required. Its term list is the `PRIVACY_TERMS` repository secret; that secret is empty for pull
requests from forks, where the term check is skipped and the other checks still run.
