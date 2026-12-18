<div align="center">

![open-net, private game servers: rooms, matchmaking, leaderboards and a relay; a server above a room of three players, two linked directly and the third through the relay](docs/img/banner.svg)

# open-net

**open-net (formerly re-psn). Unofficial fan work: your own matchmaking and leaderboard server for statically recompiled games, PS3 ports today, with PC, Xbox 360 and Nintendo ports on the [roadmap](ROADMAP.md). One small binary, no account of its own, no cloud service.**

[![CI](https://img.shields.io/github/actions/workflow/status/undecuple/open-net/ci.yml?branch=main&label=CI&labelColor=2b2733&style=flat-square)](https://github.com/undecuple/open-net/actions/workflows/ci.yml) <!-- version -->![version v0.17.0](https://img.shields.io/badge/pre--release-v0.17.0-997e95?labelColor=2b2733&style=flat-square)<!-- /version --> [![licence: AGPL-3.0-or-later, C client MIT](https://img.shields.io/badge/licence-AGPL--3.0--or--later%20%C2%B7%20client%20MIT-a7d8b0?labelColor=2b2733&style=flat-square)](#licence) [![Discord: join](https://img.shields.io/badge/Discord-join-8288a0?logo=discord&logoColor=e1ffe5&labelColor=2b2733&style=flat-square)](https://discord.gg/W8fMT78Q7k) [![Ask DeepWiki](https://img.shields.io/badge/Ask-DeepWiki-787487?labelColor=2b2733&style=flat-square)](https://deepwiki.com/undecuple/open-net)

**[Download](https://github.com/undecuple/open-net/releases)** · [Quick start](#quick-start-host-a-server) · [Features](docs/features.md) · [Install](#install) · [Configuration](#configuration) · [Documentation](#more) · [Website](https://undecuple.github.io/open-net/) · [Report an issue](https://github.com/undecuple/open-net/issues/new/choose)

</div>

> [!IMPORTANT]
> **Bring your own game.** This repository has no game code, assets, keys, firmware or BIOS, and you need none from it. Play
> only games you own. open-net is not affiliated with or endorsed by Sony Interactive Entertainment, Microsoft or Nintendo.

> [!NOTE]
> **open-net was called re-psn** up to v0.17.0. The old setting names, `re-psn://` links, metric names and container
> image keep working for a while: see [Renamed from re-psn](docs/renamed.md). open-net is not RePSN (repsn.org), a
> separate project, and is not part of PlayStation Network.

<p align="center"><sub>Each part's status is in the <a href="docs/features.md">features list</a>: available means merged, with a test or a recorded run. No shipped game is claimed to work. Sign-in passes have no login service yet, so nothing can mint a pass outside tests.</sub></p>

<p align="center">
  <img src="docs/project-facts.svg" alt="Project Facts: what open-net does, its limits and how to use it" width="624">
</p>

| | |
|---|---|
| **1** static server binary | the server uses only Go's standard library; the optional desktop app uses third-party modules ([app/README.md](app/README.md)) |
| **1** port | TCP and UDP 36100 for players ([ports](docs/running.md#ports)) |
| **1** C file | the client: no third-party libraries and no threads ([client/psnr.c](client/psnr.c)) |
| **Linux and Windows** | amd64 and arm64 on Linux, amd64 on Windows ([releases](https://github.com/undecuple/open-net/releases)) |
| **1** optional desktop app | a local browser UI opens for Play, Host or Both, offline trophies and authenticated friends; advanced terminal controls remain available ([client guide](docs/client-ui.md)) |

**Pick your path:** [Play](#play-for-players) on a server with a game or the desktop app · [Host](#host-run-a-server) a server for your group · [Build](#build-for-recomp-and-game-developers) online play into a port.

## Contents

- [Play: for players](#play-for-players): [desktop app](#desktop-app), [install the app](#install-the-app), [join a server](#join-a-server)
- [Host: run a server](#host-run-a-server): [quick start](#quick-start-host-a-server), [install](#install), [configuration](#configuration), [security and privacy](#security-and-privacy)
- [Build: for recomp and game developers](#build-for-recomp-and-game-developers): [start here](#start-here), [overview](#overview), [example](#example), [client libraries](#client-libraries)
- [The project](#the-project): [why not something else](#why-not-just-use-something-else), [what makes it different](#what-makes-it-different), [features](#features), [coming soon](#coming-soon), [about](#about-this-project), [more](#more), [website](#website), [credits](#credits), [licence](#licence), [how AI was used](#how-ai-was-used)

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## Play: for players

A player needs a game that has open-net built in (see [Build](#build-for-recomp-and-game-developers)) and the address of a
server. The desktop app is optional: it saves and checks servers, and keeps local trophies and friends.

### Desktop app

The optional [Windows/Linux app](app/README.md) opens a local browser interface with `open-net-app` or
`open-net-app ui`; the advanced terminal interface is `open-net-app tui`. Its colors, local monospace fonts and double
frames follow [undecuple/me](https://undecuple.github.io/me/), with Light and System browser appearance options.
With `open-net-window` beside it (app archives from v0.8.0 on hold it) the same interface opens in a window of its
own instead of a browser tab ([the native window](docs/client-ui.md#the-native-window)).

*This screenshot predates the [sidebar](docs/client-ui.md#sidebar). The workspace buttons are now in Settings.*

![The app's Home page in Both mode: a checked Play target at 127.0.0.1:36100 and the app's own running host at 127.0.0.1:37100, with local trophies and friends below](docs/img/app-overview.png)

Choose **Play / connect** to save/check a remote game server and inspect public snapshots, **Host** to explicitly
start/stop the app's own local server, or **Both** to keep those targets independent. Selecting a role starts no
server or registration. Host needs no profile. Closing the browser tab keeps the controller/owned host running;
launch the app again to reopen it, or use Stop app to stop what it owns. Standalone servers remain independent.

Local profiles provide approved trophy catalogs, title-scoped game reporting, encrypted recovery and explicit
HTTPS friend registration/consent at each selected relay. Local trophies need no relay account. There is no live
presence, invitation, automatic game configuration or trophy upload. Ordinary gameplay connects directly to the
server without this client, profile or account. See the [client guide](docs/client-ui.md) and
[recomp SDK guide](docs/app-framework.md).

The optional app separately stores its local identity/trophy profile; the opt-in friend companion stores registrations
and consent at each host. These accounts do not authenticate gameplay names. Protect their private directories and
use the [encrypted recovery flow](docs/app-framework.md#portable-identity-and-encrypted-recovery).

### Install the app

Download the `open-net-app-vX.Y.Z-<os>-<arch>` archive for your system from the
[releases page](https://github.com/undecuple/open-net/releases) and check it against `SHA256SUMS` (what each release carries
is under [Release archives](#release-archives)), or let the install scripts do it with `install.sh --app` or
`install.ps1 -App` ([docs/installing.md](docs/installing.md)).

App archives from v0.7.0 on include a matching
`open-net-host` component beside the app (v0.8.0 on add `open-net-window`); the current installers require both and preserve a separate `open-net` server.
Two-file updates are not crash-atomic; stop the app/host first and read the [update limits](docs/client-ui.md#install-and-update).
Linux synthetic browser/host/SDK workflows and Windows PE controller/SDK checks under Wine are separate evidence.
The tested Wine environment rejects the server's UDP setup; native Windows hosting is not established by those runs.

The app is a separate Go 1.26 module. Its terminal UI uses [Bubble Tea](https://github.com/charmbracelet/bubbletea)
and [Lip Gloss](https://github.com/charmbracelet/lipgloss) (MIT); the browser assets add no frontend dependencies.
The game server stays standard-library only. [Build and startup instructions](app/README.md#build-and-test) cover
source use and platform qualifications.

### Join a server

Ask the host for the address and port (36100 unless they say otherwise). In the app, **Play / connect** saves the server
and checks that it answers ([Servers you can try](docs/servers.md) shows how to add one). A ps3recomp port takes it as
`PSNR_SERVER=host[:port]` ([Using it from a game](#using-it-from-a-game)). If you cannot connect,
[Connecting players](docs/connecting.md) covers one LAN, port forwarding, a public server and VPNs.

The project also runs a public server, open-net official, for anyone who wants to play without hosting: see
[open-net.undecuple.com](https://open-net.undecuple.com/) for how to join, its rules and what it logs. It is a test server for now, and
rooms and scores may be reset. Any other server is run by its own host.

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## Host: run a server

### Quick start: host a server

The steps for hosting a server. A game still has to be recompiled to use the [client](client/psnr.c); no shipped game is
claimed to work yet; see the [features list](docs/features.md) for what is tested.

**Linux**

1. Download the archive for your CPU from the [releases page](https://github.com/undecuple/open-net/releases) and check it:
   `sha256sum -c SHA256SUMS --ignore-missing`.
2. Unpack it and run `./open-net`. It listens on TCP and UDP 36100.
3. Give your players your address and port 36100 (they must not use `127.0.0.1`).

*Caveat: the newest release is a pre-release; behind a router you must forward TCP and UDP 36100 ([ways to connect](docs/connecting.md)).*

**Windows**

1. Download the `.zip` from the releases page and compare `Get-FileHash` with the line in `SHA256SUMS`.
2. Unzip it and run `open-net.exe`.
3. Allow TCP and UDP 36100 in the firewall, then give your players your address and port.

*Caveat: the release's Windows binary is cross-built and has not been run by us; the server's tests do run on Windows in CI.*

More ways to install (container, install script, from source) are under [Install](#install).

### Install

**Recommended:** download a [release archive or AppImage](#release-archives) from the
[releases page](https://github.com/undecuple/open-net/releases) and verify it against `SHA256SUMS`.

Releases are pre-releases for now: the newest, [v0.17.0](https://github.com/undecuple/open-net/releases/tag/v0.17.0), is on the [releases page](https://github.com/undecuple/open-net/releases) (see [Release archives](#release-archives)). Its container image is `ghcr.io/undecuple/open-net:0.17.0` (see [Container](#container)).

#### Optional quick install (Linux)

The installer downloads the packaged release and checks it against `SHA256SUMS`. Download this pinned script, verify
its hash and read it before running it. Each `&&` stops the sequence if the previous command fails:

```sh
curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 \
  -o install.sh https://raw.githubusercontent.com/undecuple/open-net/dc0238c2407570837ab4e14b803fb260ff77742e/scripts/install.sh &&
printf '%s  install.sh\n' 'fef1f7f9a424275e45cbca80398477b4440c82b87c106ce6aa7626f3bbce1772' | sha256sum -c - &&
less install.sh &&
sh install.sh --version v0.4.0
```

This installs into `~/.local/bin` for the current user. The script comes from a pinned repository revision; the v0.4.0 release carries the same `install.sh` (identical SHA-256) as a release asset, listed in `SHA256SUMS`. See
[docs/installing.md](docs/installing.md) for options and the Windows installer.

#### Optional quick install (Windows)

The same idea for Windows (amd64): download the pinned script with the `curl.exe` that ships with Windows 10 and 11, check
its hash and read it before running it. In PowerShell:

```powershell
curl.exe -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 -o install.ps1 https://raw.githubusercontent.com/undecuple/open-net/2eb988b63eaebbe3a9bc7e7aa81c9daa3370780c/scripts/install.ps1
if ((Get-FileHash install.ps1 -Algorithm SHA256).Hash -ine '98ab633eeeffaecc6968e2fa342830ad4ceed4a5d2397a19dfcfb28e16d9d3a7') { throw 'install.ps1 does not match the pinned hash' }
notepad install.ps1
powershell -ExecutionPolicy Bypass -File install.ps1 -Version v0.4.0
```

This installs the server only (`open-net.exe` into `%LOCALAPPDATA%\open-net\bin`, no administrator rights, no PATH change unless you add
`-AddToPath`). This historical pinned script predates the paired desktop install; use the [current client guide](docs/client-ui.md#install-and-update)
for app updates. The script comes from a pinned repository revision, and the v0.4.0 release carries the same
`install.ps1` (identical SHA-256) as a release asset. It has been tested on PowerShell 7 only and, like the Windows binary, has not been run on Windows by us. See
[docs/installing.md](docs/installing.md) for options.

#### From source

Prerequisites: Go 1.22 or newer (as in `go.mod`); a C compiler only for the C client and its tests. The quick way is `Setup.cmd`
(Windows; it offers to install Go with winget) or `./setup.sh` (Linux, macOS). Both build the server in `server/` and leave a
`Start open-net.cmd` or `start-open-net.sh` launcher, which turns the status page on at `127.0.0.1:36101`. By hand from the repository root, captured from a local run on loopback (the
build prints nothing when it succeeds):

```text
$ go version
go version go1.26.10 linux/amd64
$ go build -o open-net ./server
```

Run the tests with `go vet ./...` and `go test ./...` (on Linux with a C compiler, this also builds and runs the C client test).

#### Container

The 0.17.0 image is on GitHub's container registry for amd64 and arm64: `docker pull ghcr.io/undecuple/open-net:0.17.0`; 0.16.0, 0.15.0, 0.14.0, 0.13.0, 0.12.0, 0.11.0, 0.10.0, 0.9.0, 0.8.0, 0.7.0, 0.6.0, 0.5.0, 0.4.0, 0.3.0 and 0.2.0 are still there. It is unsigned, and
the arm64 image has been built but not run. You can also build it from this repository with Docker or Podman.
[docker/README.md](docker/README.md) covers ports, the status page and Podman.

<details>
<summary>Build and run commands</summary>

```sh
docker build -f docker/Dockerfile -t open-net .            # or: podman build -f docker/Dockerfile -t open-net .
docker run --rm -p 36100:36100 -p 36100:36100/udp open-net
docker compose -f docker/docker-compose.yml up -d        # the same, with a restart policy
```

It is configured only by `OPEN_NET_*` variables.

</details>

#### Release archives

> [!NOTE]
> [v0.17.0](https://github.com/undecuple/open-net/releases/tag/v0.17.0) is a pre-release (GitHub marks none as "latest" yet, so use the [releases page](https://github.com/undecuple/open-net/releases)): archives for Linux (amd64, arm64) and Windows (amd64), and an x86_64 AppImage, all unsigned. The Windows and arm64 binaries are cross-built and have not been run on those systems.

<details>
<summary>What each release carries, and how to check a download</summary>

Each release carries `open-net-vX.Y.Z-windows-amd64.zip`, `open-net-vX.Y.Z-linux-amd64.tar.gz` and
`open-net-vX.Y.Z-linux-arm64.tar.gz` (built by [scripts/release-build.sh](scripts/release-build.sh)): a static `open-net` binary
(`open-net.exe` on Windows), `LICENSE`, `NOTICE.md` and the deployment examples in `examples/`. From v0.4.0 it also carries the
install scripts `install.sh` and `install.ps1` ([docs/installing.md](docs/installing.md)), seven assets in all (v0.3.0 has
five, without the scripts). From v0.5.0 a release adds three archives of the desktop app, `open-net-app-vX.Y.Z-<os>-<arch>` (same
three platforms: the `open-net-app` binary, the matching `open-net-host` server binary (from v0.7.0), `open-net-window` (from v0.8.0), `LICENSE`, `NOTICE.md` and the app's README), ten assets in all; the install scripts
install the app only when asked (`install.sh --app`, `install.ps1 -App`). Archives from v0.10.0 on also hold `THIRD-PARTY-GO.txt`, the licence texts of the Go standard library and modules in the programs, and app archives also hold `THIRD-PARTY-WINDOW.txt`, the licence texts of the Rust crates in `open-net-window`. App archives from v0.7.0 on also carry the
matching `open-net-host` component, and the installers refuse older archives without it. See [paired update limits](docs/client-ui.md#install-and-update). `SHA256SUMS` lists the archives and the AppImage, and from v0.4.0 the scripts. Check a download with `sha256sum -c SHA256SUMS --ignore-missing` on Linux, or compare the output of
`Get-FileHash <archive>` with the line in `SHA256SUMS` on Windows.

Linux x86_64 also gets `open-net-vX.Y.Z-x86_64.AppImage`, the same binary as one runnable file (unsigned): check it with
`sha256sum -c SHA256SUMS --ignore-missing`, then `chmod +x` it and run it like the binary. It needs FUSE to mount;
without it, add `--appimage-extract-and-run` as the first argument. The tarball needs neither. See
[docs/releasing.md](docs/releasing.md#the-appimage).

</details>

### Configuration

open-net runs with no settings at all. [docs/running.md](docs/running.md) has the full text, and
[deploy/open-net.env.example](deploy/open-net.env.example) lists every variable with a comment.

#### Settings

Each of the 52 flags can also be set as a `OPEN_NET_<FLAG>` variable. A flag on the command line wins, then the variable; a value
that does not parse stops the server at start.

<details>
<summary>Every flag, its variable and its default</summary>

Variables are upper case, with dashes as underscores. Defaults are those of `./open-net -h`.

| Flag | Variable | Default | What it does |
|---|---|---|---|
| `-addr` | `OPEN_NET_ADDR` | `:36100` | TCP and UDP address for game clients |
| `-tcp-addr` | `OPEN_NET_TCP_ADDR` | `-addr` | TCP address for game clients, if different |
| `-udp-addr` | `OPEN_NET_UDP_ADDR` | `-addr` | UDP address for game clients, if different |
| `-xlive` | `OPEN_NET_XLIVE` | none (off) | TCP address of the optional xlive session listener for Xbox 360 recomps, for example `:36000`; sessions count as rooms, no game traffic is carried ([docs/xlive.md](docs/xlive.md)) |
| `-http` | `OPEN_NET_HTTP` | none (off) | Status page, `/api/stats`, `/api/rooms` (with `-public-rooms`), `/metrics` (with `-metrics`) and `/healthz` on this address, for example `127.0.0.1:36101` |
| `-http-token` | `OPEN_NET_HTTP_TOKEN` | none | Token the status page requires (`Authorization: Bearer`, or `?token=`) |
| `-public-rooms` | `OPEN_NET_PUBLIC_ROOMS` | off | Serve `/api/rooms` without a token, including public-room members' online IDs. Requires `-http`. |
| `-metrics` | `OPEN_NET_METRICS` | off | Serve `/metrics` in the Prometheus text format, behind `-http-token` like `/api/stats`: aggregate counts only, no names, addresses, rooms or tokens. Requires `-http`; not in v0.14.0 |
| `-admin` | `OPEN_NET_ADMIN` | none (off) | **Experimental.** An admin API on its own address; needs `-admin-read-token-file`, and an address that is not loopback also needs `-admin-tls-cert` and `-admin-tls-key` ([admin-api.md](docs/admin-api.md)); not in v0.5.0 |
| `-admin-read-token-file` | `OPEN_NET_ADMIN_READ_TOKEN_FILE` | none | File holding the admin read token (at least 32 characters, mode 0600), read again on SIGHUP; not in v0.5.0 |
| `-admin-write-token-file` | `OPEN_NET_ADMIN_WRITE_TOKEN_FILE` | none (actions off) | Separate token file for moderation (mode 0600). Needs `-admin-ban-file`. Read again on SIGHUP. |
| `-admin-ban-file` | `OPEN_NET_ADMIN_BAN_FILE` | none | Persistent moderation ban file (mode 0600). Needs `-admin-write-token-file`. Read again on SIGHUP. |
| `-admin-tls-cert` | `OPEN_NET_ADMIN_TLS_CERT` | none | Certificate file for the admin listener (TLS 1.2 or newer); not in v0.5.0 |
| `-admin-tls-key` | `OPEN_NET_ADMIN_TLS_KEY` | none | Private key file for the admin listener; not in v0.5.0 |
| `-max-rooms` | `OPEN_NET_MAX_ROOMS` | `1000` | Rooms across all titles |
| `-max-player-rooms` | `OPEN_NET_MAX_PLAYER_ROOMS` | `8` | Rooms one player may be in at once (0: no limit) |
| `-max-conns` | `OPEN_NET_MAX_CONNS` | `4096` | Open TCP connections in total, players and relay legs (0: no limit); not in v0.5.0 |
| `-max-conns-per-addr` | `OPEN_NET_MAX_CONNS_PER_ADDR` | `32` | Open connections per remote address; an IPv6 address counts as its /64 (0: no limit) |
| `-max-req-rate` | `OPEN_NET_MAX_REQ_RATE` | `200` | Requests per second per connection before it is closed (0: no limit) |
| `-max-udp-rate` | `OPEN_NET_MAX_UDP_RATE` | `1000` | UDP packets per second per source (IPv4 address or IPv6 /64), shared by probes and relay traffic; same-size burst (0: no limit); since v0.4.0 |
| `-v` | `OPEN_NET_V` | off | Same as `-log-level debug` |
| `-log-level` | `OPEN_NET_LOG_LEVEL` | `info` | `debug` (room events), `info`, `warn` or `error` |
| `-log-format` | `OPEN_NET_LOG_FORMAT` | `text` | `text` or `json` |
| `-log-file` | `OPEN_NET_LOG_FILE` | none | Also append the log to this file (mode 0600) |
| `-trusted-proxies` | `OPEN_NET_TRUSTED_PROXIES` | none | Reverse proxies allowed to name the real client (CIDRs or addresses) |
| `-trust-cf-connecting-ip` | `OPEN_NET_TRUST_CF_CONNECTING_IP` | off | Prefer `CF-Connecting-IP` from a trusted proxy in status-page logs. Enable with Cloudflare's ranges in `-trusted-proxies`. Leave off behind other proxies. |
| `-proxy-protocol` | `OPEN_NET_PROXY_PROTOCOL` | off | Require a PROXY v1/v2 header from a trusted proxy on the game TCP port |
| `-udp-any-source` | `OPEN_NET_UDP_ANY_SOURCE` | off | Accept UDP probes and relay packets from another address than the player's TCP one |
| `-relay` | `OPEN_NET_RELAY` | off | Carry traffic for players who cannot reach each other (uses the host's bandwidth) |
| `-relay-idle` | `OPEN_NET_RELAY_IDLE` | `600` | With `-relay`, close a relay stream after this many seconds with no bytes in either direction (0: never); not in v0.5.0 |
| `-relay-rate` | `OPEN_NET_RELAY_RATE` | `1048576` | With `-relay`, bytes per second each way through one relay stream, and through the relay from one player's datagrams; over it a stream is slowed and a datagram dropped (0: no limit); not in v0.12.0 |
| `-relay-rate-total` | `OPEN_NET_RELAY_RATE_TOTAL` | `0` | With `-relay`, bytes per second through the relay in total, streams and datagrams together (0: no limit); not in v0.12.0 |
| `-dev-titles` | `OPEN_NET_DEV_TITLES` | off | Accept development titles (`DEVL00001_00`) in HELLO, for a throwaway test server; `open-net dev` turns it on ([docs/dev-server.md](docs/dev-server.md)) |
| `-relay-force` | `OPEN_NET_RELAY_FORCE` | off | With `-relay`, send every stream through the relay, even between players who could connect directly. For testing the relay from one network; uses the host's bandwidth |
| `-no-peer-titles` | `OPEN_NET_NO_PEER_TITLES` | none | Comma-separated communication IDs of titles that use no peer traffic. For their players the server answers no UDP probe, relays nothing and routes nothing, and HELLO_ACK says the relay is off; rooms and scores work as usual. Other titles are unaffected; not in v0.5.0 |
| `-title-rules` | `OPEN_NET_TITLE_RULES` | none | File of per-title rules (JSON, version 1, mode 0600, read again on SIGHUP). `peer` and `relay` false turn those off for a title (never on); `max_rooms`, `max_room_size` and `max_player_rooms` apply, never above the server's own limits; `max_players` is shown only, not applied. See [running.md](docs/running.md) |
| `-pass-key-file` | `OPEN_NET_PASS_KEY_FILE` | none | File of public keys that sign-in passes are checked against (one `<kid> <base64url key>` per line, mode 0600, read again on SIGHUP); needs `-pass-issuer` and `-pass-audience`. See [Sign-in passes](docs/api.md#sign-in-passes) |
| `-pass-issuer` | `OPEN_NET_PASS_ISSUER` | none | The issuer a pass must carry exactly (needs `-pass-key-file`) |
| `-pass-audience` | `OPEN_NET_PASS_AUDIENCE` | none | The audience a pass must carry exactly, so a pass made for another server is refused (needs `-pass-key-file`) |
| `-require-pass` | `OPEN_NET_REQUIRE_PASS` | none | What needs a pass, comma-separated: `relay` (the relay carries traffic only between players who both hold an unexpired pass with the `relay` scope) and `connect` (after HELLO nothing but AUTH, HEARTBEAT and the pass bit of GET_CAPS works until a pass with the `connect` scope is accepted; a client that never sends AUTH gets ERROR 10 and is closed after 30 s) |
| `-pass-revoked-file` | `OPEN_NET_PASS_REVOKED_FILE` | none | File of accounts to refuse, one `github:<number>` or `discord:<number>` per line; read again on SIGHUP |
| `-pass-max-conns-per-sub` | `OPEN_NET_PASS_MAX_CONNS_PER_SUB` | `2` | Connections one signed-in account may hold (0: no limit) |
| `-pass-max-unauth-conns` | `OPEN_NET_PASS_MAX_UNAUTH_CONNS` | `64` | With `-require-pass connect`: connections that have not signed in yet, in total (0: no limit); a further one is closed at once |
| `-pass-max-unauth-per-addr` | `OPEN_NET_PASS_MAX_UNAUTH_PER_ADDR` | `4` | With `-require-pass connect`: connections that have not signed in yet from one remote address (an IPv6 address counts as its /64; 0: no limit) |
| `-discover` | `OPEN_NET_DISCOVER` | off | Answer LAN discovery broadcasts on the game UDP port, from private-network senders only ([connecting.md](docs/connecting.md#finding-a-server-on-the-lan)) |
| `-name` | `OPEN_NET_NAME` | none | Server name shown in LAN discovery: at most 24 printable ASCII bytes; shown only with `-discover` |
| `-lan-public-addr` | `OPEN_NET_LAN_PUBLIC_ADDR` | none | IPv4 address given to players outside the LAN as the address of players who connected over a private, carrier-grade NAT or link-local address; the host must forward each such player's P2P port |
| `-medius` | `OPEN_NET_MEDIUS` | off | Medius compatibility switch. **No Medius protocol is implemented** ([scope](docs/medius-scope.md)): it opens the `-medius-port` listener, which closes every connection; not in v0.5.0 |
| `-medius-port` | `OPEN_NET_MEDIUS_PORT` | `10071` | TCP port of the Medius listener; a value other than the default needs `-medius`; not in v0.5.0 |
| `-medius-addr` | `OPEN_NET_MEDIUS_ADDR` | `127.0.0.1` | Address of the Medius listener: a loopback, private or link-local IP address, or `0.0.0.0` / `::` in a container (which also needs `-medius-allow-wide`); a value other than the default needs `-medius`; not in v0.5.0 |
| `-medius-allow-wide` | `OPEN_NET_MEDIUS_ALLOW_WIDE` | `false` | Confirms that the Medius listener may bind every interface (`-medius-addr 0.0.0.0` or `::`). Checked at start only; refused when this computer has an address that may be reachable from outside, including `100.64.0.0/10`, and it cannot see how a container's port is published (publish it to `127.0.0.1` or a private address only). Needs `-medius` |
| `-db` | `OPEN_NET_DB` | `off` | Score storage: `off` or `memory` (in memory only), or `file:PATH` (a JSON file at that absolute path, kept across restarts) |
| `-db-file` | `OPEN_NET_DB_FILE` | none | Read the `-db` setting from this file instead |
| `-replace` | `OPEN_NET_REPLACE` | off | If an earlier open-net of this user holds the game port, stop it (SIGTERM) and start in its place (Linux only) |

</details>

#### Coming from PSNR_ settings or the psnr binary

Nothing breaks: the old `PSNR_<FLAG>` names still work, with a warning at start, and the binary is now `open-net`.

<details>
<summary>The old names, the binary, the service unit and the image</summary>

Nothing breaks. The old `PSNR_<FLAG>` names are still read after `OPEN_NET_<FLAG>`; when one is used, the server logs a warning at
start naming the old and the new variable, never the value. If both are set and differ, `OPEN_NET_<FLAG>` wins, with a warning.
Captured from a local run on loopback:

```text
$ PSNR_MAX_ROOMS=50 ./open-net
time=2026-11-05T22:37:03.659Z level=WARN msg="old variable name; it still works, rename it when convenient" old=PSNR_MAX_ROOMS new=OPEN_NET_MAX_ROOMS
```

The binary is now `open-net` (`open-net.exe`); no `psnr` copy is built. The unit `open-net.service` reads `/etc/psnr/psnr.env`, then the settings
file of the name between (see [Renamed from re-psn](docs/renamed.md)), then `/etc/open-net/open-net.env` (run `systemctl disable --now psnr` first); the image and compose service are `open-net` (use
`--remove-orphans` once). The Go module path, the C client's `psnr_*` API and the wire format keep upstream's names.

</details>

#### Ports

| Port | Protocol | Open to |
|---|---|---|
| 36100 | TCP and UDP | Every player: game connection and address probes |
| 36101 | TCP | You only, when `-http` turns the status page on: it lists every online ID |
| each player's P2P port (3658 unless the game's `PS3_NET_P2P_PORT` says otherwise) | UDP and TCP | The other players; the game opens it |

Players on one LAN or VPN need nothing forwarded. Firewall commands are in [docs/running.md](docs/running.md#firewall).

#### Reverse proxy, status page, limits and storage

What to set before the server goes behind a proxy or on the internet.

<details>
<summary>Reverse proxy, the status page token, limits and storage</summary>

- **Reverse proxy:** off by default. With `-trusted-proxies` and `-proxy-protocol`, the real player address counts for the limits,
  the name rule and the address other players receive. UDP is never proxied: publish it straight to the host. See
  [docs/running.md](docs/running.md#behind-a-reverse-proxy) and [deploy/README.md](deploy/README.md) (Traefik tested; nginx and
  HAProxy not yet run).
- **Status page:** off by default; `-http 127.0.0.1:36101` turns it on. Set `-http-token` whenever `-http` is not on localhost;
  the server warns at start if it is reachable without one.
- **Limits:** room data is capped at 4096 bytes; the `-max-*` settings above also bound rooms, connections and request rates.
  UDP admission uses a bounded per-source-IP packet allowance, shared by players behind one NAT; see
  [UDP guardrails](docs/udp-guardrails.md). UDP drops are counted in `/api/stats` without per-packet refusal logs.
- **Storage:** `-db` takes `off` (the default), `memory` or `file:PATH`. `off` and `memory` keep scores in memory, so a
  restart empties every board; `file:PATH` keeps them in a file across restarts. Database backends are planned ([docs/features.md](docs/features.md#storage)); a database setting stops the server at start.

</details>

### Security and privacy

- **Game-server persistence:** rooms, player names and scores stay in memory by default. A runtime pidfile tracks the
  process; an optional `-log-file` persists online IDs and addresses, never tokens; an optional `-admin-ban-file` keeps
  banned addresses and sign-in IDs until each ban expires (30 days at most). See [runtime metadata](docs/running.md#stopping-and-replacing).
- **What other players learn:** everyone in a room receives the other members' IP addresses and P2P ports, because that is how they
  connect. The status page names the members of public rooms and each leaderboard's leader (who may be offline), and only
  counts invite-only rooms and verified players. That is why it is off unless `-http` is set, and then stays on localhost
  or behind a token.
- **Game-protocol names:** a name is not authenticated; by default anyone who can reach TCP 36100 can join; only a host that sets `-require-pass connect` with its own login service (none exists yet) can change that. Run it for people you would let onto your
  network.

Limits, the UDP source check and how to report a vulnerability privately are in [SECURITY.md](SECURITY.md).

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## Build: for recomp and game developers

### Start here

For a ps3recomp port, start with [Add open-net to a ps3recomp port](docs/recomp-quickstart.md): launcher settings, the
title's ID, two local instances, what the bridge maps and its limits. For other runtimes, see
[Integrating open-net into a recompiled game](docs/integrating.md): direct C/C++ integration, callback ownership, peer/relay transport and failure handling. To write the adapter yourself, follow
[Write your own runtime adapter](docs/runtime-adapter.md). The [minimal C example](client/examples/minimal.c)
is compiled and exercised against a loopback server by the required native-client check. For app-managed local trophies,
use the separate [local trophy SDK](docs/app-framework.md#recomp-developer-contract). The [SDK guide (C client)](docs/sdk-guide.md)
covers the client calls in depth. Source-level runtime findings
are pinned; synthetic checks do not certify a title's gameplay or NAT behavior. To contribute, see the
[developer guide](docs/developers.md); to ask for a game to be checked, see [Requesting a title](docs/title-requests.md).

### Overview

A recompiled PS3 game that wants to play online needs someone to answer its matchmaking and leaderboard calls. open-net is that
someone, for a group running its own server: a LAN, a VPN, or friends connecting to one person's machine. The server keeps rooms
and leaderboards and tells each player where the others are. The game traffic itself goes directly between players, and through
the server only when two players cannot reach each other and the host has turned the relay on.

<details>
<summary>The message flow of a session, as a diagram</summary>

```mermaid
sequenceDiagram
  participant A as player A (title + client/psnr.c)
  participant S as open-net server
  participant B as player B (title + client/psnr.c)
  A->>S: TCP 36100: HELLO (title, name, P2P port)
  S-->>A: HELLO_ACK (user id, address seen, token, flags)
  A->>S: UDP 36100 from the P2P socket: PROBE (token)
  S-->>A: PROBE_REPLY (public address and port)
  A->>S: CREATE_ROOM
  S-->>A: ROOM_JOINED
  B->>S: HELLO, PROBE, SEARCH_ROOMS, JOIN_ROOM
  S-->>B: ROOM_JOINED with A's address and P2P port
  S-->>A: MEMBER_JOINED with B's address and P2P port
  A->>B: PUNCH, then game traffic, peer to peer
  B->>A: PUNCH, then game traffic, peer to peer
  Note over A,B: if nothing direct gets through and the server runs with -relay,<br/>datagrams and streams go through the server instead
```

</details>

#### A session, step by step

1. **The host starts open-net**, listening on TCP and UDP 36100 (and, with `-http 127.0.0.1:36101`, a status page there).
2. **A game connects** through the C client (`client/psnr.c`): it sends HELLO with the game's ID, the player's name and P2P port.
   HELLO_ACK returns a user id, the address the server sees, a token and flags (relay on, invite-only rooms).
3. **A UDP PROBE** from the game's P2P socket tells the server its public address and port (accepted only from the TCP address).
4. **Rooms:** one player creates a room, others search and join, or join with a code. Each member entry carries the address and
   P2P port that work from where the receiving player is.
5. **Direct:** both sides send PUNCH packets to open their routers, then play peer to peer.
6. **Relay, if needed:** when nothing direct gets through and the server runs with `-relay`, traffic goes through the server.
   Without it, players need port forwarding or a shared VPN.

Leaderboards use the same TCP connection. More in [docs/architecture.md](docs/architecture.md) (the parts, the relay) and [docs/api.md](docs/api.md) (every message).

#### Using it from a game

Games are recompiled with [ps3recomp](https://github.com/sp00nznet/ps3recomp), whose NP modules talk to open-net through the C client.
That side is upstream's work and not part of this repository; [Add open-net to a ps3recomp port](docs/recomp-quickstart.md) is the
one-page start for a port. It needs a ps3recomp build with
[ps3recomp#200](https://github.com/sp00nznet/ps3recomp/pull/200) (merged into ps3recomp on 2026-10-07). There, `PS3_NET_ONLINE=1` and `PSNR_SERVER=host[:port]`
point a game at the server (its `docs/ONLINE.md` lists the rest). With it, upstream has played Simpsons Arcade online, two players
from lobby to Stage 1 in sync, on one machine and later across two with either player behind a NAT.

### Example

Two test players meet in a room and connect directly, and the C client's test leaves a score; all captured from real local runs.

<details>
<summary>The transcripts: the server, two players, the status page and the C client test</summary>

Two test players meet in a room and connect directly. They are `lab/natcheck.c`, the NAT lab's player, which does what the
runtime does for a game (HELLO, probe, room, punch, ping, a stream) without one. Built from a fresh clone with the commands shown.

Captured from a local run on loopback with an early build (the `version=` field shows 0.2.0; the current release is 0.17.0): start the server with the defaults.

```text
$ ./open-net
time=2026-11-06T01:44:42.396Z level=INFO msg=storage backend=memory
time=2026-11-06T01:44:42.396Z level=INFO msg=started version=0.2.0 clients=[::]:36100 udp=[::]:36100 relay=false
```

The status page is off by default. The rest comes from a second run of the same build, started as
`./open-net -v -http 127.0.0.1:36101` (debug log, status page on).

Captured from a local run on loopback: build the test player, and let alice host a room in one terminal.

```text
$ gcc -std=gnu11 -o natcheck client/psnr.c lab/natcheck.c
$ ./natcheck 127.0.0.1 alice host 3658
alice: P2P socket seen at 127.0.0.1:3658
alice: the other player is at 127.0.0.1:3659
PASS alice: "PONG bob" direct
PASS alice: stream direct, got "ACK from bob"
```

Captured from a local run on loopback: in a second terminal, while alice waits, the status page shows her room; then bob joins.

```text
$ curl -s http://127.0.0.1:36101/api/stats
{"uptime":"2s","clients":1,"connections_total":1,"rooms":[{"id":1,"title":"NPWR00001_00","members":["alice"],"max":2,"age":"1s"}],"unlisted_rooms":0,"boards":[]}
$ ./natcheck 127.0.0.1 bob join 3659
bob: P2P socket seen at 127.0.0.1:3659
bob: the other player is at 127.0.0.1:3658
PASS bob: "PONG alice" direct
PASS bob: stream direct, got "SETUP from alice"
```

Captured from a local run on loopback: the C client's own test (`client/test_psnr.c`: HELLO, a room joined by a second client,
a room message, a score), then the leaderboard it left on the status page.

```text
$ gcc -std=gnu11 -o test_psnr client/psnr.c client/test_psnr.c
$ ./test_psnr 127.0.0.1 36100
test_psnr: all passed
$ curl -s http://127.0.0.1:36101/api/stats
{"uptime":"6s","clients":0,"connections_total":4,"rooms":[],"unlisted_rooms":0,"boards":[{"title":"NPWR00001_00","board":1,"entries":1,"leader":"alice","best":100}]}
```

</details>

With `-http 127.0.0.1:36101`, http://127.0.0.1:36101/ shows a terminal-style status page. Overview shows both tables;
Rooms and Leaderboards open either table separately. Below, alice is hosting a room and leads the leaderboard with 100.
The screenshot uses the old image's 1000 px width, with enough height to show both tables, and comes from a real loopback server
and protocol clients ([tools/art/capture-status.sh](tools/art/capture-status.sh) can capture another; it shows fixed example
times, so two runs give the same image).
System/Light/Dark, text size, spacing and custom colours are [browser-local appearance settings](docs/running.md#status-page-appearance).
Routers and the relay are tested in Docker by the
[NAT lab](lab/README.md).

![Terminal-style server status in dark mode: alice's room and her leaderboard score of 100, shown together in Overview](docs/status.png)

"connections total" counts every connection since the server started, including the ones the C client's test suite makes
on purpose to be refused, so it is higher than the one player shown. The room ID, alice's tag, the uptime, the round trips
and the times are fixed example values (tools/art/pin.mjs), so the screenshot comes out the same on every capture.

### Client libraries

- **C client:** [client/psnr.c](client/psnr.c) and `psnr.h` (MIT), built with make or CMake ([client quick start](docs/sdk.md));
  the [SDK guide](docs/sdk-guide.md) covers every call.
- **Kits on top of it:** the [pair kit](docs/pair-kit.md) (two players), the [room kit](docs/room-kit.md) (up to 8) and the
  [lockstep kit](docs/lockstep-kit.md) (delay-based lockstep).
- **Python client:** one file, [client/python/psnr_client.py](client/python/psnr_client.py).
- **Local trophy SDK:** `psnr_app.c` and `psnr_app.h` ([docs/app-framework.md](docs/app-framework.md)).
- **Testing on one PC:** `open-net dev`, a local server with no settings ([docs/dev-server.md](docs/dev-server.md)).
- **Another language:** the [protocol guide](docs/api.md) and the [protocol specification](docs/protocol.md).

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## The project

### Why not just use something else?

Often you should. open-net is for recompiled ports whose online code needs a server to answer: rooms and leaderboards on a server
you or your community run, with no account of its own. [open-net and the alternatives](docs/alternatives.md) has more, with sources.

| If you | Use | open-net's part |
|---|---|---|
| play PS3 games in the RPCS3 emulator | RPCN, RPCS3's own service | none: open-net serves recompiled ports, not RPCS3 |
| want the PS3 menu on PC with a PSN-style account | RePSN | none: a separate project |
| have a game with LAN or direct-IP play, and friends on one Tailscale, ZeroTier or Radmin VPN network | that network | works alongside: run open-net on the same network |
| ship a game on Steam, or write a new one and want a full backend | Steamworks, Nakama, Epic Online Services or PlayFab | smaller (one binary, no database, no developer account) and shaped like the PS3 calls a port already makes |
| want local co-op over the internet when only the host has the game | Steam Remote Play Together or Parsec | different: each open-net player runs their own copy |
| need rollback netcode, or play in Dolphin or RetroArch | GGPO, or the emulator's netplay | a different layer: open-net finds the players, it does not sync frames |

### What makes it different

| Claim | Proof |
|---|---|
| Game networking needs no signup; default room, player-name and score data stay in memory | [Security and privacy](#security-and-privacy) |
| The server uses only Go's standard library | [go.mod](go.mod) has no `require` line, and CI enforces it ([ci.yml](.github/workflows/ci.yml)) |
| Players behind routers get connected, with an optional relay | tested in Docker by the [NAT lab](lab/README.md) |
| The C client is four files | [client/psnr.c](client/psnr.c) and `psnr.h`, plus the local trophy SDK `psnr_app.c` and `psnr_app.h`; tested against the server by `client/test_psnr.c` |
| Hardened and checked | fuzz targets (CI runs their seed inputs only), race detector, vulnerability and secret scans in [CI](.github/workflows/ci.yml) |
| A lobby you can read: games by name, verified player counts and player-reported latency | in v0.5.0: [features list](docs/features.md), [`/api/stats`](docs/api.md#http) |
| Every feature says how far it got | [features list](docs/features.md) with status and evidence |

### Features

Available on `main` today; [docs/features.md](docs/features.md) has every feature with its status, evidence and notes.

- **Rooms:** create, search, join and leave, room and member data, owner handoff, and invite-only rooms with an 8-character code.
- **Leaderboards:** each player's best score, higher- or lower-is-better, ranked by range or by name; kept in memory, or across restarts in a file with `-db file:PATH`.
- **NAT traversal:** address probes and hole punching, an optional relay, and a UDP source address check.
- **Hosting:** limits, log levels, a status page with an optional token, reverse proxy support, `OPEN_NET_*` settings, Docker and
  Podman files, and deployment examples.
- **Lobby view (v0.5.0):** the status page and `/api/stats` name known games, count verified players and show the
  round trip each player reports, labelled as reported and unverified.
- **Peer keys (v0.5.0, server side only):** an opt-in way for the server to give each pair of players in a room a shared
  key for tagging their direct packets. No client uses it yet, and it gives no confidentiality ([docs/api.md](docs/api.md#peer-keys)).
- **C client:** four files (`psnr.c`, `psnr.h`, `psnr_app.c`, `psnr_app.h`), no third-party libraries, no threads.
- **Checks:** fuzz targets (CI runs their seed inputs only); CI with the race detector, vulnerability and secret scans, the NAT lab and code scanning.

Partial, unverified and planned work (release archives and the AppImage, the nginx and HAProxy examples, storage backends, the
desktop apps and more) is in [ROADMAP.md](ROADMAP.md) too.

### Coming soon

Still planned: live friend presence and invites, private rooms, opt-in SQLite storage, deeper connection diagnostics,
launch profiles, extra app themes and signed releases (a Prometheus `/metrics` endpoint is new in v0.15.0). The optional
[graphical client](docs/client-ui.md) (since v0.7.0), local trophy SDK and per-relay authenticated friend lists exist; these do not
authenticate gameplay names. The [features list](docs/features.md) and [roadmap](ROADMAP.md) distinguish source work
from released features.

### About this project

open-net began as a fork of [psnr](https://github.com/sp00nznet/psnr) by sp00nz, who wrote the original server, the C client and the
protocol. Upstream's MIT licence and copyright line stay in [LICENSE-MIT](LICENSE-MIT), and [NOTICE.md](NOTICE.md) credits the upstream work.
open-net adds hardened CI and fuzz targets, invite-only rooms, limits, logging, reverse proxy support, a UDP source check, container
files and release tooling. The [features list](docs/features.md) and [CHANGELOG.md](CHANGELOG.md) have the details. v0.5.0
added a lobby view with game names, verified player counts and player-reported latency. It also added `-relay-force` for testing
the relay from one network, LAN discovery (`-discover`), the server half of opt-in peer keys, and archives of the desktop app.

### More

[ROADMAP.md](ROADMAP.md) lists what is done, what is planned (database storage, room passwords and private slots, a standby server and more) and what
is out of scope. open-net is for groups running their own server, not a public PSN replacement. Issues and pull requests are
welcome; [CONTRIBUTING.md](CONTRIBUTING.md) has the ground rules and the tests to run. The [documentation index](docs/README.md) lists every page in `docs/`.

[![Discord](https://img.shields.io/badge/Discord-join-8288a0?logo=discord&logoColor=e1ffe5&labelColor=2b2733&style=flat-square)](https://discord.gg/W8fMT78Q7k)

There is also a Discord server with a forum for open-net players and hosts: [join it](https://discord.gg/W8fMT78Q7k). It is unofficial fan work and
not affiliated with Sony. Bug reports still belong in [issues](https://github.com/undecuple/open-net/issues).

| Document | What is in it |
|---|---|
| [docs/client-ui.md](docs/client-ui.md) | Optional browser client, Play/Host/Both, reopen, local trophies/friends, updates and platform evidence |
| [docs/servers.md](docs/servers.md) | Servers that operators list for players to add by hand |
| [docs/app-framework.md](docs/app-framework.md) | Local C/C++ trophy SDK, portable profile recovery and authenticated friend companion |
| [docs/recomp-quickstart.md](docs/recomp-quickstart.md) | Adding open-net to a ps3recomp port: launcher settings, title ID, local run, bridge limits |
| [docs/integrating.md](docs/integrating.md) | Developer integration paths, a tested C example, callback ownership, peer transport and acceptance checks |
| [docs/runtime-adapter.md](docs/runtime-adapter.md) | Writing your own runtime adapter for a port without ps3recomp's NP modules, with a tested threaded example |
| [docs/architecture.md](docs/architecture.md) | The parts, the threadless client, why game traffic is peer to peer, the relay |
| [docs/api.md](docs/api.md) | The protocol: framing, session, rooms, leaderboards, UDP, relay, HTTP |
| [docs/running.md](docs/running.md) | Flags, variables, UDP source check, reverse proxy, logging, ports, firewall, storage |
| [docs/operating.md](docs/operating.md) | Day-to-day room watching, moderation, logs and restarts for a public server |
| [docs/fail2ban.md](docs/fail2ban.md) | Optional status-token jail, JSON journal logging, firewall placement, tests and recovery; host enforcement unverified |
| [docs/features.md](docs/features.md) | Every feature with its status and evidence (generated from [docs/features.tsv](docs/features.tsv)) |
| [docs/connecting.md](docs/connecting.md) | Ways players connect: LAN, port forwarding, a public server, Tailscale or ZeroTier |
| [docs/alternatives.md](docs/alternatives.md) | RPCN, RePSN, VPNs, Steam, game backends, streaming, rollback and emulator netplay: when each fits better, and where they combine with open-net |
| [docs/releasing.md](docs/releasing.md) | The version, the bump and cutting a pre-release (for maintainers) |
| [deploy/README.md](deploy/README.md) | Settings file, systemd unit, Traefik, nginx and HAProxy examples |
| [docker/README.md](docker/README.md) | Building and running the container with Docker or Podman |
| [lab/README.md](lab/README.md) | The NAT lab: players behind routers in Docker |
| [BUILDING.md](BUILDING.md) | Where to find how to build and test each part |
| [KNOWN_ISSUES.md](KNOWN_ISSUES.md) | What is known not to work or not to have been checked |
| [CHANGELOG.md](CHANGELOG.md), [NOTICE.md](NOTICE.md) | What changed; third-party components and credits |

### Website

The project page is built from `site/` by [tools/site.py](tools/site.py) out of the features list, `VERSION`, the settings table above and
[CHANGELOG.md](CHANGELOG.md). It works without script; `site/terminal.js` (no dependencies) adds a terminal-style interface with commands such as `features`, `settings` and `install`, and the `plain view` link switches it off. Nothing is loaded from another site, and the only request is for `data.json` on the same site. It is published at <https://undecuple.github.io/open-net/>.

Command output has a file header, line-number gutter and syntax-style colours. See [docs/website.md](docs/website.md) for controls and contributor browser checks.

### Credits

- **sp00nz** ([sp00nznet](https://github.com/sp00nznet)) wrote [psnr](https://github.com/sp00nznet/psnr): the server, the C client,
  the protocol, NAT traversal, the relay and the NAT lab. Thanks to everyone in
  [upstream's contributors](https://github.com/sp00nznet/psnr/graphs/contributors).
- **undecuple** ([undecuple](https://github.com/undecuple)) maintains open-net and wrote everything added since the fork began, listed in
  [CHANGELOG.md](CHANGELOG.md): the release and container tooling, the AppImage, hardening and limits, rooms and invite codes, the
  desktop app, the website, the documentation and the tests.
- [ps3recomp](https://github.com/sp00nznet/ps3recomp) is the recompiler whose NP modules use the client, and open-net follows the
  model of [xlive](https://github.com/sp00nznet/xlive): the server handles discovery, game traffic goes peer to peer.

### Licence

AGPL-3.0-or-later, see [LICENSE](LICENSE), except the C client in [`client/`](client), which stays MIT ([client/LICENSE](client/LICENSE)) so any game or recompiler can build it in. Code from upstream psnr stays under its MIT licence and copyright line too, kept in [LICENSE-MIT](LICENSE-MIT); [NOTICE.md](NOTICE.md) says which is which. PlayStation, PS3 and PSN are trademarks of Sony Interactive
Entertainment, Xbox and Xbox 360 of Microsoft, and Nintendo of Nintendo, used only to say which games the server is for.

### How AI was used

Developed with AI agent assistance. Every change is reviewed and tested before it is merged. CI runs gofmt, go vet, the Go tests with
the race detector on Linux (including the C client against the server) and on Windows, the features list check, a vulnerability
scan, a secret scan over the full history and the NAT lab. Code scanning runs on its own workflow.
