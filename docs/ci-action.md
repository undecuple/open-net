# A server for your CI: the GitHub Action

`.github/actions/server` is a composite GitHub Action that starts an open-net server on 127.0.0.1 inside a CI job, so a
port's tests can connect to it the way the game does. It downloads a release you name, checks it against the release's
`SHA256SUMS` the way [the install script](installing.md) (`scripts/install.sh`) does, starts the server in the background, waits until its
health endpoint answers, and gives you the address. It is for Linux runners only for now.

> [!IMPORTANT]
> The examples target v0.18.0 or later. v0.17.0 still has the [original filenames](renamed.md#what-does-not-change).
> Until a compatible release is published, build the server from your checkout using [the local guide](dev-server.md).
> CI exercises the action with local fixtures. See [What is not proven yet](#what-is-not-proven-yet).

## Contents

- [Example workflow](#example-workflow)
- [Inputs](#inputs)
- [Outputs](#outputs)
- [What it does](#what-it-does)
- [Pinning](#pinning)
- [Limits](#limits)
- [What is not proven yet](#what-is-not-proven-yet)
- [Tests](#tests)

## Example workflow

A complete workflow for a port's repository, `.github/workflows/online.yml`. It starts the server, runs the port's own
online tests against it with a [development title](dev-server.md#development-titles), stops the server cleanly and keeps
its log when something failed. Replace `COMMIT_SHA` with the full commit of open-net that you use (see [Pinning](#pinning)),
and `./ci/online-tests.sh` with your tests.

```yaml
name: online tests
on:
  push:
  pull_request:
permissions:
  contents: read
jobs:
  online:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1  # v7.0.1
        with:
          persist-credentials: false
      - name: Start open-net
        id: open-net
        uses: undecuple/open-net/.github/actions/server@COMMIT_SHA  # v0.18.0
        with:
          version: v0.18.0
          dev-titles: true
      - name: Check the server
        env:
          STATUS_URL: ${{ steps.open-net.outputs.status-url }}
        run: curl -fsS "${STATUS_URL}api/stats"
      - name: Online tests
        env:
          PSNR_SERVER: ${{ steps.open-net.outputs.address }}
          PSNR_TITLE: DEVL00001_00
        run: ./ci/online-tests.sh
      - name: Stop open-net
        if: always() && steps.open-net.outputs.pid != ''
        env:
          SERVER_PID: ${{ steps.open-net.outputs.pid }}
        run: |
          kill -TERM "$SERVER_PID" 2>/dev/null || exit 0
          for _ in $(seq 50); do kill -0 "$SERVER_PID" 2>/dev/null || exit 0; sleep 0.1; done
          echo "open-net did not stop within 5 s" >&2
      - name: Keep the server log
        if: failure() && steps.open-net.outputs.log != ''
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9  # v7.0.2
        with:
          name: open-net-log
          path: ${{ steps.open-net.outputs.log }}
          retention-days: 7
```

The outputs reach the shell as environment variables, never pasted into a `run:` script, so a value cannot become a
command. The two steps after the tests are optional: the runner stops the server at the end of the job anyway, but the
stop step lets it shut down cleanly (it sends its `Server stopping` notice and closes its sockets, see
[Health checks and restarts](restarts.md#what-stopping-does)), and the log helps when a test failed.

To test with a real title instead of a development one, leave `dev-titles` out and set `PSNR_TITLE` to that title's
communication ID.

## Inputs

| Input | Default | What it does |
|---|---|---|
| `version` | required | The release tag to run, such as `v0.18.0` (a leading `v` is added when missing). v0.18.0 or later. There is no `latest`: a CI run should not change because a release came out. |
| `port` | `36100` | TCP and UDP port for game clients, on 127.0.0.1 (`-addr`). |
| `http-port` | `port` + 1 | Port of the status listener on 127.0.0.1 (`-http`): the status page, `/api/stats` and `/healthz`, with no token. |
| `relay` | `true` | Turn on the relay (`-relay`). `true` or `false`. |
| `dev-titles` | `false` | Accept development titles such as `DEVL00001_00` (`-dev-titles`, see [The development server](dev-server.md#development-titles)). `true` or `false`. |
| `sha256` | none | The SHA-256 of the release's Linux archive for the runner's CPU (`open-net-vX.Y.Z-linux-amd64.tar.gz` on most runners). When set, the download must match it as well as `SHA256SUMS`. See [Pinning](#pinning). |
| `health-timeout` | `30` | Seconds to wait for `/healthz` to answer 200 before the step fails, from 1 to 600. |

Every other server setting keeps its default: scores in memory only (`-db off`), no sign-in, no LAN discovery, no Medius
listener, the default limits. The action removes every `OPEN_NET_`, `RE_PSN_` and `PSNR_` variable from the server's
environment, so the job's own variables, such as `PSNR_SERVER` for the game, cannot change the server's settings.

## Outputs

| Output | Example | Use |
|---|---|---|
| `address` | `127.0.0.1:36100` | The game address, TCP and UDP: give it to the game as `PSNR_SERVER`. |
| `status-url` | `http://127.0.0.1:36101/` | The status page; `/api/stats`, `/api/rooms` (not on by default) and `/healthz` are below it. |
| `pid` | `12345` | The server's process ID, to stop it before the job ends. |
| `log` | a path under `RUNNER_TEMP` | The server's log (standard output and error), to print or keep. |

## What it does

1. Checks the inputs and the runner: Linux on amd64 (x86_64) or arm64 (aarch64), with `curl`, `sha256sum`, `tar` and `od`. It
   fails if something already accepts TCP connections on either port, so a test cannot reach another program by mistake. Only
   TCP is checked: if another program holds the UDP game port, the server exits and the action reports that, with the
   server's "address already in use" line in the log it prints.
2. Downloads `open-net-vX.Y.Z-linux-<arch>.tar.gz` and `SHA256SUMS` from
   `https://github.com/undecuple/open-net/releases/download/vX.Y.Z/` into a new folder under `RUNNER_TEMP`, with curl
   limited to HTTPS and TLS 1.2 or newer, redirects included.
3. Checks the archive against its one line in `SHA256SUMS`, and against `sha256` when it is set. A missing line, more than
   one line or a different hash stops the step before the archive is unpacked.
4. Starts `open-net -addr 127.0.0.1:PORT -http 127.0.0.1:HTTP_PORT -relay=true|false` (plus `-dev-titles` when asked) in
   the background, with its output going to the log file.
5. Polls `GET /healthz` twice a second until it answers 200 (see [Health checks and restarts](restarts.md#health-endpoint)).
   If the server exits first, or `health-timeout` passes, the step prints the log and fails; a server that never became
   healthy is stopped.
6. Writes the outputs. The server keeps running for the later steps of the job.

The shell is `.github/actions/server/start.sh`; `action.yml` passes the inputs to it as environment variables. The action
uses no other action, so it has no third-party code to pin.

## Pinning

Pin both things the workflow names:

- **The action**, by a full commit SHA, the way open-net's own workflows pin theirs. Use the commit of the release tag
  whose server you run, so the action and the server come from the same release:
  `git ls-remote https://github.com/undecuple/open-net 'refs/tags/v0.18.0^{}'` prints it (the first column). Keep the tag
  as a comment after the SHA; Dependabot's `github-actions` updates in your repository can then propose a newer commit, but
  they do not change the `version` input, so move both together.
- **The server**, by `version`. `SHA256SUMS` comes from the same release as the archive, so it catches a broken or cut-off
  download, not a release whose files were replaced. To refuse that too, set `sha256` to the archive's hash from the
  release page or from the `SHA256SUMS` you checked once (for a job on `ubuntu-latest`, the `linux-amd64` line). The
  release's [build provenance attestation](installing.md#get-the-script-then-read-it) (`gh attestation verify`) is another
  check; this action does not make it.

## Limits

- **Linux runners only.** A Windows or macOS runner fails at once with a message saying so. There are no macOS builds; a
  Windows variant could follow.
- **Loopback only.** The server listens on 127.0.0.1, so only programs on the same runner, or in the same job container,
  reach it. All of them share one source address, so the default `-max-conns-per-addr` of 32 counts every test client
  together.
- **No post step.** A composite action cannot run code when the job ends; the server runs until you stop it (`pid`) or the
  runner ends the job's processes.
- **Fixed settings.** Only the inputs above can be set. Scores are kept in memory, and every run starts empty.
- **Two servers in one job** need two steps with different `port` values (and `http-port`s that do not meet).

## What is not proven yet

These checks need a published release with the open-net file names, which does not exist yet (the newest release, v0.17.0,
uses the re-psn names), and a commit with the action on `main`:

- The download from GitHub's release URLs and the redirect to its file servers. The tests serve the files with a stub
  `curl` that follows the same URL layout and file names as `scripts/release-build.sh`.
- That a server started in the background by one step keeps running for the later steps on GitHub's hosted runners, and
  that the runner stops it at the end of the job. This is how GitHub's runners behave for background processes, but it has
  not been run here.
- arm64 runners and job containers: only the amd64 path has run, and outside a container.
- `-dev-titles`: the flag is new since v0.17.0, so `dev-titles: true` needs v0.18.0 or later.

## Tests

`bash .github/actions/server/test.sh [OPEN_NET_BINARY]` runs `start.sh` with a stub `curl` that serves fake releases from
a temporary folder (no network), a server binary built from the checkout (or the one given), and two stand-ins that exit
at once or never become healthy. It checks a good start and its outputs, `relay`, `dev-titles`, `http-port` and `sha256`,
that the job's `OPEN_NET_`/`RE_PSN_`/`PSNR_` variables do not reach the server, a checksum mismatch, a missing
`SHA256SUMS` line, a wrong pin, a missing release, a port already in use, a server that exits, the health timeout, bad
inputs, a macOS runner, and that an error message cannot carry a workflow command. It needs bash, curl, sha256sum, tar
and, without a binary, Go; it starts servers on 127.0.0.1 only and stops them all before it exits. The Linux test job runs this fixture in CI.
