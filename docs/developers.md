# Developer guide

How to set up a checkout, find your way around it, and send a change. It is the long form of
[CONTRIBUTING.md](../CONTRIBUTING.md), which has the ground rules and wins if the two differ. To ask for a game title to be
checked, see [Requesting a title](title-requests.md).

## Contents

- [Set up in 10 minutes](#set-up-in-10-minutes)
- [Repository map](#repository-map)
- [Add a feature, start to end](#add-a-feature-start-to-end)
- [Generated files](#generated-files)
- [Tests to run](#tests-to-run)
- [A good pull request](#a-good-pull-request)
- [Good first changes](#good-first-changes)
- [What is refused](#what-is-refused)

## Set up in 10 minutes

You need Git, Go, Python 3 and a C compiler. The tools declare no Python minimum; use a current 3.x. The server module
needs Go 1.22 or newer; CI tests it with 1.22, the oldest it supports, and releases are built with 1.26. `app/` is a separate module that needs Go 1.26 (see `app/go.mod`), newer than many distro
packages; Go can download that toolchain, or install it yourself. On Linux, `nix develop` gives a shell with Go, gcc and make; otherwise install them yourself.

```sh
git clone --branch nightly https://github.com/undecuple/open-net.git
cd open-net
nix develop            # optional: Go, gcc and make
go test ./server       # the first run compiles everything and takes a few minutes
python3 tools/repo_check.py
```

For development, branch from `nightly` and open a pull request back to `nightly` using the template.
If you use a fork, fetch the upstream `nightly` branch first. Keep promotion to `main` separate.
CI and CodeQL check pull requests to both branches and pushes to `main`. A push to a topic branch
alone does not run these checks. The server uses the standard library. The first app build downloads its modules.

## Repository map

| Path | What is there |
|---|---|
| `server/` | The Go server (`package main`): protocol, rooms, scores, relay, status page. `server/store/` holds storage backends |
| `client/` | The C client (`psnr.c`, `psnr.h`), the app trophy SDK (`psnr_app.c`, `psnr_app.h`), the single-file Python client in `python/`, their tests and the examples in `examples/` |
| `app/` | The desktop app, a Go module of its own |
| `docs/` | Documentation. `features.tsv` is the data behind `features.md` |
| `tools/` | Checks and generators, each with a test: `repo_check.py`, `features.py`, `site.py`, `site_action.py`, `badges.py`, `project_facts.py`, `loopback.py`, `check_conformance.py`, `check_fail2ban.py`, `art/`, plus Node tests (`*.test.js`) and optional browser checks (`*_browser_check.mjs`) |
| `site/` | The project website; `index.html`, `action.html`, `discuss.html`, `data.json` and `discord-badge.svg` are generated |
| `deploy/`, `docker/`, `lab/` | Example settings and proxy configs; container files; the NAT lab |
| `scripts/` | Install, release and deploy-check scripts |

[Architecture](architecture.md) shows how the parts fit. [Protocol](api.md) lists every message. To find the file for
a job, use the [code map](code-map.md): it names the file and function for each area, the main request paths, and
which test covers what.

## Add a feature, start to end

1. **Say what it is.** Open a feature request, or find the row in [ROADMAP.md](../ROADMAP.md). Ask first if the change adds a flag, a message or a dependency, or touches more than one area; the answer comes on that issue. Small fixes need no ask.
2. **Write the server code** in `server/` and a test beside it. The test goes in the same commit.
3. **If the wire format changes,** follow [protocol.md section 13](protocol.md#13-versioning-and-compatibility): there is no protocol version number on the wire, so a change must stay compatible or come with a new capability bit or message type. Update [protocol.md](protocol.md) (the reference) and [api.md](api.md) in the same commit, then the C client (`client/`) and the Go client in `app/` so they still match.
4. **If you add a flag,** add its `OPEN_NET_` variable, a line in `deploy/open-net.env.example`, a single row in the [server settings table](running.md#flags). Never log a setting's value.
5. **Record the status.** Add or edit the row in `docs/features.tsv`. A row may say `available` only with evidence: a path, a test name or a pull request. Tag the item in `ROADMAP.md`.
6. **Regenerate** the generated files (next section) and commit them with the change, except `site/`: CI regenerates the
   website after the merge ([How site/ is updated](website.md#how-site-is-updated)).
7. **Add a line** under Unreleased in [CHANGELOG.md](../CHANGELOG.md).
8. **Run the tests** below, then open the pull request.

## Generated files

Edit the source, run the generator, commit both. Each generator has a `--check` mode that writes nothing and exits 1 on a
difference; CI runs it. The website is the exception: do not commit the `site/` outputs of `tools/site.py`. CI only checks
that it builds, and after the merge the site: regenerate pull request brings `site/` up to date
([How site/ is updated](website.md#how-site-is-updated)).

| Source | Generator | Output |
|---|---|---|
| `docs/features.tsv` (and `ROADMAP.md` tags) | `python3 tools/features.py` | `docs/features.md` |
| `docs/features.tsv` | `python3 tools/badges.py` | `docs/img/badges/*.svg`, status badges |
| features, `VERSION`, the server settings table in `docs/running.md`, `CHANGELOG.md`, `go.mod` | `python3 tools/site.py` | `site/index.html`, `site/action.html`, `site/discuss.html`, `site/data.json`, `site/discord-badge.svg` |
| the public C headers, headings of the tracked guides in `docs/`, features, `VERSION` | `python3 tools/site.py` | `site/docs/index.html`, `site/docs/catalog.json`, `site/docs/search.js` (the [docs search](docs-index.md#on-the-website)) |
| `docs/art/palette.json`, `tools/art/controls.css`, `tools/art/ui.py` | `python3 tools/art/ui.py` then `python3 tools/site.py` | Common styles and inline SVGs in the desktop and status pages, package icons, divider and site favicon |
| Desktop and status pages, local test servers | `sh tools/art/screens.sh --write` | `docs/img/app-*.png` and `docs/status.png` |
| `docs/art/palette.json`, `VERSION` | `python3 tools/project_facts.py` | `docs/project-facts.svg`, the README's Project Facts label |
| `docs/art/palette.json`, `docs/art/transcripts/` | `python3 tools/art/make_art.py` | `docs/img/banner.svg`, `banner.png`, `social.png`, `term-*.png`, `tools/art/art.json` |

Do not edit an output by hand. `site/style.css` and `site/terminal.js` are written by hand. The art script needs Pillow
and a pinned font that `--fetch-fonts` downloads, so run it only when you change the art inputs; CI checks the rest.
Stage new files before running `repo_check.py`: it reads the list of tracked files and checks local links, and every page
in `docs/` must be linked from [docs/README.md](README.md). It also fails on the old project name (the four spellings in
`OLD_NAME`, see [the rename page](renamed.md)) in any tracked text file, and reports each as `file:line`. The places where the old name has to
stay (the aliases, the rename page, the release history) are listed with a reason each in `OLD_NAME_ALLOWED` in
`tools/repo_check.py`; add an entry there only when the old name must stay, and say why.

### Interface review

Use the existing sidebar names for page headings. Give the main action visual priority. Keep its result beside
the control that triggered it. For a saved game, the player must be able to read the full destination before
pressing Play. Keep the server page read-only. A successful check means the server answered. The player still joins from the game.

Review the first run, a named game and its server at desktop and narrow widths. Try a long address, two identical
server names and an unreachable host. Tab through the controls, check that focus stays visible after a refresh
and read every state without relying on colour. Use the shared control height (44 pixels at default size).
These checks apply [Hick’s law](https://lawsofux.com/hicks-law/), [Fitts’s law](https://lawsofux.com/fittss-law/),
[proximity](https://lawsofux.com/law-of-proximity/) and [similarity](https://lawsofux.com/law-of-similarity/).

Edit the shared CSS in `tools/art/controls.css`. Page-specific rules follow the shared block in each stylesheet.
Edit symbol geometry in `tools/art/ui.py` and use `data-icon` for navigation symbols. Use Python 3.12 with
Pillow 13.0.0 for package icons. Run both generators in the table, then repeat with `--check`. Keep the code,
its inputs and its output together. New images need a generator and a repeatability check.

For documentation captures, use Linux x86-64, Nix with flakes, Go, gcc and curl. Close local test servers
on ports 36100, 36101, 37100, 3658, 3659, 9398 and 9399 first. The script starts isolated profiles, builds this checkout, runs two
sets of loopback clients and compares every PNG before writing. Each view must produce two consecutive
identical frames within six captures. The two independent sessions must then agree byte for byte.
Browser, renderer, fonts, examples, clock
and locale are fixed by `tools/art/browser-env.sh` and `tools/art/pin.mjs`. Run `sh tools/art/screens.sh --check`
to compare with the checkout without replacing images. Use system-browser captures only for local inspection.

The [nightly UI check](../.github/workflows/nightly-ui.yml) checks the image inventory, regenerates the artwork
and compares both screenshot runs with the committed files. If the comparison fails, review the `verified-screens`
artifact against the change. Check the selected theme and each status tab in light and dark modes. On the game and server
pages, press Enter on **Check server**. Focus should stay there unless you move it during the request.

## Tests to run

```sh
gofmt -l server                  # prints nothing when formatted
go vet ./...
go test -race ./...
python3 tools/repo_check.py
python3 tools/features.py --check && python3 tools/badges.py --check && python3 tools/site.py
python3 -m unittest
```

`tools/site.py` builds `site/` for the tests; restore the generated files before you commit
([the command](website.md#how-site-is-updated)).

CI runs these too, plus `tools/check_conformance.py`, `govulncheck`, a secret scan and the NAT lab; [CONTRIBUTING.md](../CONTRIBUTING.md#testing) says how to run the conformance wrapper. Also run `bash scripts/check-deploy.sh` when `deploy/` or a flag changed (`go test` runs it too), and the `app/` checks (`gofmt`, `go vet`,
`go test -race` inside `app/`) when `app/` changed. `python3 tools/loopback.py` runs the C client and the Go app client
against temporary loopback servers ([testing.md](testing.md)). The NAT lab needs Docker. Say in the pull request which of
these you did not run.

Pull requests into `nightly` merge through a merge queue: the required checks run again on the queue's temporary branch,
so every workflow with a required check (`ci.yml`, `codeql.yml`, `nightly-ui.yml`, `nightly-desktop-check.yml`) also runs
on `merge_group`, and a new required check needs that trigger too.

The native window has a separate [dependency check](../CONTRIBUTING.md#testing).
Run a locked Cargo fetch before checking the lockfile. The withdrawal check needs a populated registry
index, even with a local RustSec database. CI verifies the scanner checksum and records the advisory
database revision. Review [remaining warnings](../KNOWN_ISSUES.md#dependency-advisories) separately
from the exit status.

## A good pull request

- One focused change, with its tests and docs in the same commit.
- Fill in the [pull request template](../.github/pull_request_template.md): Why, Change, Tests, Evidence, Overlap.
- Plain subject line, then a short body saying what and why.
- Say what you ran and what you did not. A test you could not run is fine to name; a claim without a run is not.
- If an AI coding agent wrote part of it, say so. You remain responsible for it.

## Good first changes

- A missing or unclear sentence in a doc, checked against the code.
- A test for a path that has none, such as an error reply in `server/`.
- A [title table row](title-requests.md#what-the-maintainers-do) for a game you own. Send only the ID, the serials and where you read them, never the files.
- A known issue in [KNOWN_ISSUES.md](../KNOWN_ISSUES.md) that you can reproduce and narrow down.
- A check in `tools/` that fails on a mistake the docs already warn about.

## What is refused

- Game material: disc or update files, decrypted or lifted game code, extracted assets, saves, keys or firmware, and any link to them.
- Secrets or private logs: user names, paths, tokens or addresses in anything you paste.
- A claim that a title works without a run that shows it. See [what tested means](title-requests.md#what-tested-means).
- A new dependency in the server module, or one added in a change that does something else.
- Renames of the names that stay (see [AGENTS.md](../AGENTS.md)): the Go module path, the `psnr_*` C functions and the UDP magic.
- A wire-format change that breaks [protocol.md section 13](protocol.md#13-versioning-and-compatibility) instead of adding a capability bit or message type, or that leaves `protocol.md` and `api.md` out of date.
- Anything that reaches a service you do not run yourself, including the project's own public server. Use local fixtures and the [development server](dev-server.md).
- Security problems as issues or pull requests: use [SECURITY.md](../SECURITY.md).
