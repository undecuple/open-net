# Releasing

How a maintainer cuts an open-net pre-release: where the version lives, the bump, the tag, the draft release and what is
checked on the way. Pre-releases come often and on no schedule, whenever there is something worth trying.

> [!NOTE]
> The first release, v0.2.0, was cut by this process on 2026-11-06 as a pre-release. The tag step and the draft job ran on that
> tag and passed; the draft was published by hand after its assets were read back. v0.5.0 (2026-11-11) is the first release with
> the ten assets: the `release` workflow built and drafted them on the tag push, and `release-check.yml` read the ten back
> after the draft was published. What has still not been checked is listed in [Not checked yet](#not-checked-yet).

## Contents

- [Versions and tags](#versions-and-tags)
- [Cut a pre-release](#cut-a-pre-release)
- [Rehearse a release](#rehearse-a-release)
- [Nightly builds](#nightly-builds)
- [The AppImage](#the-appimage)
- [The container image](#the-container-image)
- [Checked automatically](#checked-automatically)
- [Not checked yet](#not-checked-yet)

## Versions and tags

The [rename](renamed.md#what-does-not-change) left published files intact. The release checker uses the
original archive prefix for v0.2.0 through v0.17.0 and the current prefix for new tags. A rerun of an
old check still validates the asset count, checksums and, when present, the scripts from that tag.

- [`VERSION`](../VERSION) holds the version, `X.Y.Z`. The default of `var version` in `server/main.go` and in `app/cmd/open-net-app/main.go`, the newest numbered
  heading in [CHANGELOG.md](../CHANGELOG.md) and the `<!-- version -->...<!-- /version -->` spans in the
  [README](../README.md) (the status line and the release archives note) state the same number; `TestVersionAgrees`
  fails when they differ, and `tools/repo_check.py` when the release archives note names its release outside a span.
  Release builds also set the version with `-ldflags -X main.version=...` from the tag.
- The project's stage is the `pre-release` label of the version badge, inside the version span in the README top row. A
  bump changes only the number in that span, not the label. Change the label by hand only when the project's stage changes
  (for example at 1.0.0), in the same pull request as that decision.
- A tag is `v` + `VERSION` at the tagged commit, for example `v0.2.0`. Tags are never moved, deleted or reused. A bad
  release is followed by the next version.
- Every release is a pre-release while the version is below 1.0.0: the workflow creates it with the pre-release flag,
  the notes include a pre-release notice, and `release-check` fails a 0.x release that is not marked pre-release.
- The notes end with `Next release: when ready`. There is no release day and no skipped cycle to announce.
- The source started at 0.1.0. The first published tag was `v0.2.0`. There is no `v0.1.0` tag.

## Cut a pre-release

A release goes through `nightly` like any other change, and `main` then moves to it: the release pull request into
`nightly`, the site: regenerate pull request, `main` fast-forwarded to that commit, then the tag on `main`.

1. Everything to ship is merged into `nightly` and listed under `## [Unreleased]` in CHANGELOG.md, and `main` is an
   ancestor of `nightly` (`git merge-base --is-ancestor origin/main origin/nightly`). To lead the notes with a short
   description, add one `Summary: ...` line under `## [Unreleased]` now, before the bump.
2. On a new branch from `nightly` (for example `release/X.Y.Z`) with a clean working tree, look at the bump, then make it:

   ```sh
   scripts/bump-version.sh --dry-run X.Y.Z   # prints the diff, writes nothing
   scripts/bump-version.sh X.Y.Z
   ```

   It changes exactly five files: `VERSION`, the `var version` default in `server/main.go` and in `app/cmd/open-net-app/main.go`, `CHANGELOG.md` (the
   Unreleased entries move under `## [X.Y.Z] - <today, UTC>`, a fresh empty Unreleased stays above, and an
   `[Unreleased]: .../compare/...` link moves on if the file has one) and the version span in `README.md`. It refuses a
   version that is not `X.Y.Z` or not newer than `VERSION`, an empty Unreleased section, a CHANGELOG whose newest version
   is not `VERSION`, and a dirty working tree. `--date YYYY-MM-DD` sets the heading's date. It writes the five files
   first and then builds the notes for the new version with `scripts/release-notes.sh`, failing if they do not build; a
   failure there leaves the five files changed. Use `git diff` to review them before retrying.
3. Regenerate the label that states the version: `python3 tools/project_facts.py` (the README's Project Facts label,
   `docs/project-facts.svg`); CI fails while it is stale. Do not commit `site/`: after the merge, the site: regenerate
   pull request brings it up to date ([website.md](website.md#how-site-is-updated)).
   Review: `git diff` shows only those version places, the span, the CHANGELOG move and the label. Then run
   the checks and read the notes:

   ```sh
   scripts/check-release.sh
   scripts/release-notes.sh X.Y.Z
   ```

   The screenshots show the version in the app's header and on the status page. `sh tools/art/screens.sh` alone only
   checks, and stops at the first file that differs; to see every one, write them and ask git:

   ```sh
   sh tools/art/screens.sh --write   # writes docs/status.png and docs/img/app-*.png once two runs agree
   git status --short docs/          # each capture that changed
   ```

   Look at each changed image before committing it.
4. Commit the five version files and the label by name in one commit, and the changed screenshots in a second; then
   `sh tools/art/screens.sh --check` passes. Open a pull request into `nightly` and merge it once CI is green and it is
   reviewed. The script makes no commit, tag or push. Then merge the site: regenerate pull request for the new version.
   Move `main` to that `nightly` commit as a fast-forward, with the maintainer's word: pushes to `nightly` run no CI,
   so open a pull request from `nightly` into `main` to get `main`'s required checks on the commit, and push the
   commit to `main` once they are green (GitHub then shows the pull request as merged). `main` stays an ancestor of
   `nightly`, and no commit is rewritten.
5. Tag that commit on `main`, and only with the maintainer's word:

   ```sh
   git tag -a vX.Y.Z -m vX.Y.Z <merge commit>
   git push origin vX.Y.Z
   ```

6. Follow the [release workflow](../.github/workflows/release.yml) through its jobs.

   | Job | What to check |
   |---|---|
   | `window` and `licences` | These run first, in parallel. Native runners build `open-net-window` for Linux amd64, Linux arm64 and Windows amd64 with Rust 1.99.1 and `Cargo.lock`. The licence job fetches the locked sources and passes Cargo metadata to `tools/third_party.py` for `THIRD-PARTY-WINDOW.txt`. |
   | `build` | After downloading those artifacts, the job runs `scripts/check-release.sh --tag` on a pushed tag. A mismatch with `VERSION` stops packaging. It verifies Go modules, collects licences, vets and race-tests both Go modules with Go 1.26, and runs `cargo test --locked` for the window. |
   | `attest` | This separate job verifies the nine downloads against `SHA256SUMS` and attests their provenance. The build jobs have no signing credentials. |
   | `draft` | Only a tag push can reach this job. It waits for `build` and `attest`, checks the sums again, refuses to overwrite an existing release and creates a draft pre-release titled with the tag. |

   The build produces a server archive and an app archive for each target. The app includes its
   matching `open-net-host`, the native window and its Rust licences. Both archives include
   `THIRD-PARTY-GO.txt`. The [Go licence generator](../tools/third_party_go.py) checks the dependency
   lists for each target against the module pins and allowed licences. The Linux x86_64 [AppImage](#the-appimage),
   byte-identical copies of both [installers](installing.md) and `SHA256SUMS` complete the ten files.
   `scripts/check-release.sh --assets` checks the list.

   `scripts/release-notes.sh` uses the changelog entry for `VERSION` and adds the files, checksums and
   closing line. A `Summary: ...` line (step 1) comes first, before the pre-release notice. Relative links in the entry
   (`docs/running.md#flags`) become links into the repository at the new tag, and images link to the raw file, since the
   release page has no files beside it; write them relative in CHANGELOG.md as usual.

7. Check the draft: the notes, the assets (three server archives, three app archives, the AppImage, `install.sh`, `install.ps1`, `SHA256SUMS`: ten
   in all), and a download checked with `sha256sum -c SHA256SUMS`. A bad draft is deleted before it is published; then re-run the workflow for the same
   tag, or, if the tagged commit is wrong, bump to the next version.
8. Publishing is the maintainer's. Publishing starts
   [`.github/workflows/release-check.yml`](../.github/workflows/release-check.yml), which reads the release back.

   The checker expects nine assets for v0.2.0, five for v0.3.0, seven for v0.4.0 and ten for
   v0.5.0 onward. It compares installer scripts with the tagged files for releases that include them.

9. After publication, confirm CI and the release checks passed. Reference the release on fixed issues.
   Verify that the container workflow succeeded and that the manifest is accessible without signing in.
   Update release links, [container instructions](../docker/README.md#the-published-image) and the
   [image migration guide](renamed.md#container-tags) in a follow-up pull request.
   Review source-only feature labels before regenerating the website. List candidates with
   `awk -F'\t' '$6=="main" || $6=="nightly" {print $1}' docs/features.tsv`. Compare each feature’s
   implementation and tests with the tag and its changelog section. Set `since` to the release number
   only for features present in that tag. Keep unshipped rows on the branch that actually carries them.
   Refresh [the build comparison](README.md#which-build-to-use), run `python3 tools/features.py` and, for a pull request
   into `main`, `python3 tools/site.py`, then check the generated diff. Into `nightly`, leave `site/` to the site:
   regenerate pull request. The bump script leaves `since` alone.

> [!NOTE]
> One bump is one commit, made by the maintainer. A fix found after the tag goes into the next pre-release, never into a
> moved tag.

## Rehearse a release

Run the release workflow by hand (Actions, release, Run workflow). A manual run builds the archives and the AppImage for
`v0.0.0`, copies the install scripts, checks the ten assets with `scripts/check-release.sh --assets`, and keeps them,
with `notes.md`, as a run artifact. Even if the selected ref is a tag, a manual run skips the release tag
check and cannot create a draft. Only the isolated attestation job can write provenance. The build still runs
`scripts/check-release.sh` through `scripts/release-build.sh` and uses `VERSION` for the notes. Before tagging, check the artifact sizes and verify `SHA256SUMS`.
Unpack the Linux archive in an empty directory and start the server without Go or build tools. Record
which cross-built packages were run and on which platforms.

### Local archive check

Use Bash on Linux from a clean repository root. The build replaces `dist/`. Move any files you need
out of that directory first. The following example stops if the directory already exists. It requires
Go 1.26, Python 3, GNU tar, zip, unzip and the app modules. Like the workflow, generate the
**required Go licence file** from the dependency lists for all six builds using the same toolchain.

```bash
(
  set -euo pipefail
  if [ -e dist ]; then echo "Use a clean checkout without dist/" >&2; exit 1; fi
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  export GOTOOLCHAIN=local
  (cd app && go mod download && go mod verify)
  lists=()
  for target in windows/amd64 linux/amd64 linux/arm64; do
    os=${target%/*}
    arch=${target#*/}
    (cd app && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go list -mod=readonly -deps -json ./cmd/open-net-app) > "$work/app-$os-$arch.json"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go list -mod=readonly -deps -json ./server > "$work/server-$os-$arch.json"
    lists+=(--list "app-$os-$arch=$work/app-$os-$arch.json" --list "server-$os-$arch=$work/server-$os-$arch.json")
  done
  python3 tools/third_party_go.py "${lists[@]}" --go-mod app/go.mod --go-sum app/go.sum \
    --goroot-licence "$(go env GOROOT)/LICENSE" --go-version "$(go version)" --out "$work/THIRD-PARTY-GO.txt"
  extra=()
  if [ "${WITH_APPIMAGE:-0}" = 1 ]; then
    scripts/build-appimage.sh fetch "$work/appimage-tools"
    extra+=(--appimage-tools "$work/appimage-tools")
  fi
  scripts/release-build.sh v0.0.0 --go-licence-file "$work/THIRD-PARTY-GO.txt" "${extra[@]}"
  (cd dist && sha256sum -c SHA256SUMS)
)
```

The default run produces six archives, two installers and `SHA256SUMS`. On x86_64 Linux,
run `export WITH_APPIMAGE=1` before the block to fetch the pinned tools and include the tenth file.
That also runs the AppImage smoke test and the ten-asset check. These local app archives omit the
native window. For the complete window builds, licence files and attestations use the manual workflow.

## Nightly builds

`.github/workflows/nightly-build.yml` publishes a build of the `nightly` branch as one pre-release with the tag
`nightly-build`, replacing the previous one. It is not a release: it is development code, built without review between
releases.

- **When.** Every day at 06:17 UTC, if `nightly` has moved since the published build. GitHub runs schedules only on `main`,
  so the scheduled run does one thing: it starts a run of the workflow on `nightly`, which builds. `nightly`'s code is never
  built in `main`'s context or cache. GitHub starts a schedule or a manual run only once the file is on `main`, so both
  begin when a release carries it. It publishes only while the newest vX.Y.Z release is
  v0.18.0 or later: from that release on, the install scripts skip the `nightly-build` tag. Scripts from v0.17.0 and earlier
  take the newest release of any tag and stop on it, so pin a version with those.
- **What.** The release workflow, called with `channel: nightly`, builds the three server and three desktop app archives
  under the tag name `nightly` (`open-net-nightly-linux-amd64.tar.gz` and so on). The programs report the version
  `X.Y.Z+nightly.YYYYMMDD.SHA`: `VERSION`, the commit's date (UTC) and 12 digits of its hash. `godot-addon.yml` builds
  `open-net-godot-addon-nightly.zip`. There's no AppImage and no install script; `SHA256SUMS` lists the seven files.
  Each file gets a build provenance attestation.
- **Rehearse.** Run nightly-build by hand on the `nightly` branch (`gh workflow run nightly-build.yml --ref nightly`, or
  Actions, nightly-build, Run workflow, branch `nightly`) with `publish` unticked: it builds everything and keeps the files
  as run artifacts. Ticked, it publishes like the schedule, under the same v0.18.0 rule. A run on any other branch stops
  before building.
- **Never.** It doesn't run on pull requests. The release it makes starts no other workflow (it uses the workflow's own
  token), and `release-notify.yml` and `release-check.yml` skip the tag anyway.

## The AppImage

`open-net-vX.Y.Z-x86_64.AppImage` is the linux/amd64 server as one runnable file, for people who would rather not unpack an
archive. It is a command-line server: double-clicking it does nothing useful. `./open-net-vX.Y.Z-x86_64.AppImage -h` works
like `open-net -h`, and any other arguments go to the server the same way.

- **Contents:** the same `open-net` binary as `open-net-vX.Y.Z-linux-amd64.tar.gz`, byte for byte, the examples (`deploy/`,
  in `usr/share/open-net/examples`), `LICENSE`, `LICENSE-MIT` and `NOTICE.md`, and from [`scripts/appimage/`](../scripts/appimage) an
  `AppRun` that runs the binary with the arguments given, a `.desktop` file and an icon (a small SVG in the colours of
  [`docs/art/palette.json`](art/palette.json); the art in `docs/img/` has no square image). `--appimage-extract` unpacks
  it into `squashfs-root/`, which is how to get at the examples.
- **Running it:** `chmod +x` it first. Mounting needs FUSE on the host (the kernel module and `fusermount3` or
  `fusermount`; the runtime carries its own libfuse, so no libfuse2 package is needed). Without FUSE, for example in
  most containers, run it with `--appimage-extract-and-run` as the first argument: it unpacks to a temporary directory,
  runs, and cleans up afterwards. The tarball needs neither.
- **x86_64 only.** The arm64 binary is cross-built, and an aarch64 AppImage could not be run once on the x86_64 runner
  before it ships; arm64 hosts take the tarball.
- **Unsigned,** like the rest of the release (signing is planned later, with Windows signing; see
  [ROADMAP.md](../ROADMAP.md)). Check a download against `SHA256SUMS`:

  ```sh
  sha256sum -c SHA256SUMS --ignore-missing
  ```

How it is built ([`scripts/build-appimage.sh`](../scripts/build-appimage.sh), run by `scripts/release-build.sh` with
`--appimage-tools`):

1. `release.yml` downloads two files, each from a fixed GitHub release and checked against its SHA-256 before anything
   else happens (a mismatch stops the job):

   | File | Version and source | SHA-256 | Licence |
   |---|---|---|---|
   | `appimagetool-x86_64.AppImage` | [appimagetool 1.9.1](https://github.com/AppImage/appimagetool/releases/tag/1.9.1) | `ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0` | MIT |
   | `runtime-x86_64` | [type-2 runtime 20251108](https://github.com/AppImage/type2-runtime/releases/tag/20251108) | `2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d` | MIT |

   Both are x86_64 programs and run on the x86_64 `ubuntu-latest` runner. Nothing is committed; [NOTICE.md](../NOTICE.md)
   records them. To move to a newer version, change the URL and hash in both `scripts/build-appimage.sh` and
   `release.yml` (`TestAppImagePinsAgree` fails when they differ), here and in NOTICE.md.
2. The script checks both hashes again, on its own copies, and refuses to run anything on a mismatch. It refuses a tag
   that is not `vMAJOR.MINOR.PATCH`, or not `v` + `VERSION` (except the dry run's `v0.0.0`).
3. It builds the AppDir from the linux/amd64 archive in `dist/`, with fixed modes and every mtime set to
   `SOURCE_DATE_EPOCH` (default 0), and packs it with appimagetool and `--runtime-file`, so appimagetool fetches
   nothing. Two builds of the same commit with the same Go give the same file.
4. Smoke test: the files in the AppImage equal the AppDir, its binary equals the archive's, `--appimage-extract-and-run -h`
   prints what the binary's `-h` prints (apart from the program path on the first line), and the server it starts on
   loopback reports the tag's version.
5. It adds the AppImage to `SHA256SUMS`, and `sha256sum -c SHA256SUMS` runs on the lot.

## The container image

`.github/workflows/container.yml` builds `docker/Dockerfile` for linux/amd64 and linux/arm64 and pushes `ghcr.io/<owner>/open-net`.

- A published (not draft) release runs it and pushes. The workflow file is the one in the release's tag, so a tag made before the
  file existed does not trigger it.
- A manual run takes the release tag and a `push` choice. With `push` off (the default) it builds both platforms and pushes nothing:
  the dry run. With `push` on it pushes, which is also how an older tag such as `v0.2.0` gets its image: the run checks out that tag's
  Dockerfile.
- The tag must be v + VERSION (`scripts/check-release.sh --tag`). The amd64 image is started and must report the version and run as
  uid 10001 before anything is pushed.
- Tags: `X.Y.Z` always; `X.Y` and `latest` only for a release that is not a pre-release. A manual run counts as a pre-release, so it never pushes `X.Y` or `latest`.
- The image is unsigned. After the push, `actions/attest-build-provenance` attests the pushed digest and pushes the
  attestation to ghcr.io too; Buildx's own provenance and SBOM attestations stay off, so the manifest list holds only the
  two images.
- The package starts private under a user account. Making it public, and linking it to the repository, is a setting changed by hand;
  the image's `org.opencontainers.image.source` label points at this repository.

## Checked automatically

| Check | Where |
|---|---|
| `VERSION`, `server/main.go`, `app/cmd/open-net-app/main.go`, the newest CHANGELOG.md version and the README span agree (`TestVersionAgrees`) | `go test ./...` in CI on pushes to `main` and pull requests; `scripts/check-release.sh`; `scripts/release-build.sh` |
| The bump and notes scripts on a fixture tree (`TestBumpVersion`, `TestReleaseNotes`) | the same; skipped on Windows, where the scripts do not run |
| The notes for the current version build from the real CHANGELOG.md | `scripts/check-release.sh`; `release.yml` builds the notes with `scripts/release-notes.sh` |
| Tag shape `vMAJOR.MINOR.PATCH` | `scripts/release-build.sh`, both release workflows |
| The tag is `v` + `VERSION` at the tagged commit (`TestCheckReleaseTag` for the script) | `scripts/check-release.sh --tag` in `build`, after the window and licence jobs and before packaging |
| The deploy examples match the server's flags | `scripts/check-deploy.sh`, run by `scripts/release-build.sh` |
| `SHA256SUMS` verifies | `scripts/release-build.sh`, `release.yml` (build, attestation and draft jobs), `release-check.yml` |
| The build holds exactly the ten assets, `SHA256SUMS` has one `HASH  NAME` line (LF, no BOM) for each of the other nine, and `install.sh` and `install.ps1` are the tree's scripts byte for byte (`TestCheckReleaseAssets`); the script and both workflows name the same ten (`TestReleaseAssetListsAgree`) | `scripts/check-release.sh --assets`, run by `scripts/release-build.sh` with the AppImage, in `release.yml`; the tests in `go test ./...` |
| appimagetool and the runtime match their SHA-256 pins; the script and the workflow pin the same files (`TestAppImagePinsAgree`); a wrong hash or tag is refused before anything runs (`TestBuildAppImageRefuses`) | `release.yml`, `scripts/build-appimage.sh`; the tests in `go test ./...` |
| The AppImage holds the archive's binary, and its `-h` and version match | `scripts/build-appimage.sh` (smoke test), in `release.yml` |
| No release exists for the tag yet | `release.yml` |
| Published, titled with the tag, pre-release while 0.x, exactly the ten assets (the historical lists for v0.2.0, nine, v0.3.0, five, and v0.4.0, seven), checksums, and `install.sh` and `install.ps1` equal to the files at the tag; `TestReleaseCheckWorkflow` exercises metadata and script comparison with local API responses | `release-check.yml` |

## Not checked yet

- The window program (`open-net-window`): the app archives have carried it since v0.8.0 (`THIRD-PARTY-WINDOW.txt`, the licence texts of its Rust crates, came later; the list names every platform's crates, so it is a superset of one binary). It is built per system with a
  Rust toolchain that the runner downloads at the pinned version, and `install.sh --app` /
  `install.ps1 -App` install it when the release has it. See [platform evidence](client-ui.md#platform-evidence) for the distinction between a controller test, a web view and a packaged binary. The binaries are
  unsigned.
- `THIRD-PARTY-GO.txt` (the licence texts of the Go standard library and of the modules the Go programs link) has shipped in every release archive and the AppImage since v0.10.0. The container image carries no licence texts yet, and the install scripts keep it only in the downloaded archive.
- That the Windows and arm64 binaries run; they are cross-built. The exe, the AppImage and `SHA256SUMS` are unsigned.
- The AppImage on other distributions: it was built and run (with FUSE and with `--appimage-extract-and-run`) on one
  x86_64 Linux machine only.
- Cross-builds alone do not establish packaged Windows or ARM64 compatibility. v0.5.0 is the first release whose `release`
  workflow built the three app archives and drafted ten assets, and `release-check.yml` passed on it (the asset names equal
  the expected ten, the scripts equal the tag's). v0.4.0 carries seven assets, v0.3.0 five and v0.2.0 nine. A manual run of
  the release workflow builds and checks the ten files but creates no draft.
- The bump leaves historical logs in [the server guide](running.md) and [the session example](guides/session-example.md) unchanged.
