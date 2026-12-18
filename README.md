<div align="center">

![open-net, private game servers: rooms, matchmaking, leaderboards and a relay; a server above a room of three players, two linked directly and the third through the relay](docs/img/banner.svg)

# open-net

**One community, many games.** With open-net, a group can run one multiplayer server for several compatible game ports.
Players can keep the same group and server when they switch games. Developers can reuse matchmaking,
rooms and leaderboards across ports through a game or runtime adapter.

[![CI](https://img.shields.io/github/actions/workflow/status/undecuple/open-net/ci.yml?branch=main&label=CI&labelColor=2b2733&style=flat-square)](https://github.com/undecuple/open-net/actions/workflows/ci.yml) <!-- version -->![version v0.17.0](https://img.shields.io/badge/pre--release-v0.17.0-997e95?labelColor=2b2733&style=flat-square)<!-- /version --> [![licence: AGPL-3.0-or-later, C client MIT](https://img.shields.io/badge/licence-AGPL--3.0--or--later%20%C2%B7%20client%20MIT-a7d8b0?labelColor=2b2733&style=flat-square)](#licence) [![Discord: join](https://img.shields.io/badge/Discord-join-8288a0?logo=discord&logoColor=e1ffe5&labelColor=2b2733&style=flat-square)](https://discord.gg/W8fMT78Q7k) [![Ask DeepWiki](https://img.shields.io/badge/Ask-DeepWiki-787487?labelColor=2b2733&style=flat-square)](https://deepwiki.com/undecuple/open-net)

**[Download](https://github.com/undecuple/open-net/releases)** · [Quick start](#quick-start-host-a-server) · [Features](docs/features.md) · [Install](#install) · [Configuration](#configuration) · [Documentation](#more) · [Website](https://undecuple.github.io/open-net/) · [Report an issue](https://github.com/undecuple/open-net/issues/new/choose)

</div>

> [!IMPORTANT]
> **Bring your own game.** This repository has no game code, assets, keys, firmware or BIOS, and you need none from it. Play
> only games you own. open-net is not affiliated with or endorsed by Sony Interactive Entertainment, Microsoft or Nintendo.

**Where we’re headed.** We want players to find compatible sessions across console and PC environments in one place.
The [hub proposal](docs/hubs.md) explains how project and community servers could share public listings by choice.
Today you connect to a server you select. Each port still needs an integration, and compatibility depends on the build and mode.

Upgrading an earlier install? Check [the migration guide](docs/renamed.md) for filenames and supported aliases.

<p align="center"><sub>Each part's status is in the <a href="docs/features.md">features list</a>: available means merged, with a test or a recorded run. No shipped game is claimed to work. Sign-in passes have no login service yet, so nothing can mint a pass outside tests.</sub></p>

<p align="center">
  <img src="docs/project-facts.svg" alt="Project Facts: what open-net does, its limits and how to use it" width="624">
</p>

| | |
|---|---|
| **1** static server binary | the server uses only Go's standard library; the optional desktop app uses third-party modules ([app/README.md](app/README.md)) |
| **1** default game port | The main protocol uses TCP and UDP 36100 ([ports](docs/running.md#ports)) |
| **1** core C source file | The core client has no third-party dependencies ([client/psnr.c](client/psnr.c)) |
| **Linux and Windows** | amd64 and arm64 on Linux, amd64 on Windows ([releases](https://github.com/undecuple/open-net/releases)) |
| **1** optional desktop app | a local browser UI opens for Play, Host or Both, offline trophies and authenticated friends; advanced terminal controls remain available ([client guide](docs/client-ui.md)) |

[Play with friends](#play-for-players) · [Host a server](#host-run-a-server) · [Add support to a game](#start-here) · [Contribute to open-net](CONTRIBUTING.md)

## Contents

- [Play: for players](#play-for-players): [desktop app](#desktop-app), [install the app](#install-the-app), [join a server](#join-a-server)
- [Host: run a server](#host-run-a-server): [quick start](#quick-start-host-a-server), [install](#install), [configuration](#configuration), [security and privacy](#security-and-privacy)
- [Build: for recomp and game developers](#build-for-recomp-and-game-developers): [start here](#start-here), [overview](#overview), [example](#example), [client libraries](#client-libraries)
- [The project](#the-project): [why use open-net](#why-use-open-net), [what makes it different](#what-makes-it-different), [features](#features), [direction](#project-direction), [about](#about-this-project), [more](#more), [website](#website), [credits](#credits), [licence](#licence), [how AI was used](#how-ai-was-used)

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## Play: for players

Check that your game build supports open-net and that your group uses compatible builds and modes. Ask the host for the game address. The optional desktop app saves servers, checks connections and keeps local trophies and friends.

### Desktop app

The optional [Windows/Linux app](app/README.md) opens a local browser interface with `open-net-app` or
`open-net-app ui`; the advanced terminal interface is `open-net-app tui`. Its colors, local monospace fonts and double
frames follow [undecuple/me](https://undecuple.github.io/me/), with Light and System browser appearance options.
With `open-net-window` beside it (app archives from v0.8.0 on hold it) the same interface opens in a window of its
own instead of a browser tab ([the native window](docs/client-ui.md#the-native-window)).

*The screenshot shows an older layout. For a source build, see the [setup wizard](docs/client-ui.md#first-run-setup-wizard) and [sidebar](docs/client-ui.md#sidebar).*

![The app's Home page in Both mode: a checked Play target at 127.0.0.1:36100 and the app's own running host at 127.0.0.1:37100, with local trophies and friends below](docs/img/app-overview.png)

On first launch, choose **Play games online**, **Run a server for friends** or **Both**. You can skip setup
or change your workspace later in Settings. To join friends, save their game address and choose a compatible
game. To host, open **Your server** and choose **Start server**. Selecting a workspace starts nothing.

Closing the browser tab leaves the app and any server it started running. Choose **Stop app** to stop both.
A server started separately keeps running.

A local profile lets games report trophies on this computer. You can register for the optional friends service
separately on each host. Friends and trophies use different settings from the game’s own room invitations.
Check the [client guide](docs/client-ui.md) for setup and the [trophy SDK](docs/app-framework.md) for
integration details.

Gameplay can work without the desktop app or a profile. Desktop accounts do not verify gameplay names.
Protect the profile directory and use [encrypted recovery](docs/app-framework.md#portable-identity-and-encrypted-recovery)
when moving to another computer.

### Install the app

1. Open the [releases page](https://github.com/undecuple/open-net/releases). Download the **app** archive
   for your system and `SHA256SUMS` from the same release. [Older releases use the previous filenames](docs/renamed.md#what-does-not-change).
2. [Check the download](#release-archives) and unpack the whole archive. Keep the app, host and window programs together.
3. Run the app. If you prefer a script, use the installer from that release with `--app` on Linux or `-App` on Windows.
   See the [installation guide](docs/installing.md).

Stop the app and its host before updating. See the [update limits](docs/client-ui.md#install-and-update).
The [app build guide](app/README.md#build-and-test) explains which platforms have been tested.

### Join a server

Ask the host for the game address and port. The default port is 36100. In the app, choose **+ Add server** in the
sidebar. You can [check the address before saving](docs/servers.md#add-a-server-in-the-app). In a game, use
the [settings for your port](#using-it-from-a-game). If you cannot connect, see [Connecting players](docs/connecting.md).

The project lists [open-net official](https://open-net.undecuple.com/) as its public test server.
Read its joining instructions, rules and logging policy. Rooms and scores may reset.
[play.undecuple.com](https://play.undecuple.com/) is the proposed starting point for the project hub.
A web address alone does not tell a game which host and port to use. You can always choose a community server.

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## Host: run a server

### Quick start: host a server

Start with a [compatible game build](docs/features.md). A game needs an adapter to use open-net.
The commands below use the current source names. For a release through v0.17.0, use the
[executable names in that archive](docs/renamed.md#what-does-not-change).

**Linux**

1. Download the archive for your CPU from the [releases page](https://github.com/undecuple/open-net/releases) and check it:
   `sha256sum -c SHA256SUMS --ignore-missing`.
2. Unpack it and run `./open-net`. It listens on TCP and UDP 36100.
3. Give your players your address and port 36100 (they must not use `127.0.0.1`).

*For players outside your network, check [ways to connect](docs/connecting.md). A router may need to forward TCP and UDP 36100.*

**Windows**

1. Download the `.zip` from the releases page and compare `Get-FileHash` with the line in `SHA256SUMS`.
2. Unzip it and run `open-net.exe`.
3. Allow TCP and UDP 36100 in the firewall, then give your players your address and port.

*Caveat: the release's Windows binary is cross-built and has not been run by us; the server's tests do run on Windows in CI.*

More ways to install (container, install script, from source) are under [Install](#install).

### Install

**Recommended:** download a [release archive or AppImage](#release-archives) from the
[releases page](https://github.com/undecuple/open-net/releases) and verify it against `SHA256SUMS`.

These are pre-releases. Check the release notes for the features in your download. The setup wizard,
sidebar and other changes on this branch may be newer than your build.

#### Optional quick install (Linux)

Download `install.sh` and `SHA256SUMS` from the same release. [Verify and read the script](docs/installing.md#install-step-by-step)
before running it. Pass `--version` with the tag you downloaded. Add `--app` to install the desktop app.

#### Optional quick install (Windows)

Download `install.ps1` and `SHA256SUMS` from the same release. [Verify and read the script](docs/installing.md#install-step-by-step)
before running it. Pass `-Version` with the tag you downloaded. Add `-App` to install the desktop app.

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

For a published image, use the image name and tag in the release notes. See the
[image naming transition](docs/renamed.md#what-still-works-and-until-when).
You can also build a local image from this repository with Docker or Podman.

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

The [build script](scripts/release-build.sh) creates server and desktop app archives for Linux
(amd64 and arm64) and Windows (amd64). Choose the app archive if you want the desktop controls and
its matching host. The standalone server runs independently. Linux x86_64 also has a [server AppImage](docs/releasing.md#the-appimage).

Use the names in that release’s `SHA256SUMS`. [Earlier packages](docs/renamed.md#what-does-not-change)
retain their original names. Save the checksum list beside your download.

- **Linux** — Run `sha256sum -c SHA256SUMS --ignore-missing` and check that the name of your file appears with `OK`.
- **Windows** — Run `Get-FileHash <archive> -Algorithm SHA256` in PowerShell, replacing `<archive>` with the file path. Compare its hash with the line for that file.

Stop if the file is missing from the list or the hashes differ. For an AppImage, make the verified file
executable with `chmod +x` before running it. See [installation details](docs/installing.md).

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

Start with [the integration guide](docs/integrating.md). Choose the services your port needs and map its
online calls to a supported adapter. For a first experiment, [run two clients locally](docs/dev-server.md).
The [minimal C example](client/examples/minimal.c) demonstrates the main protocol. The
[SDK guide](docs/sdk-guide.md) covers its calls and the [developer guide](docs/developers.md) explains how to contribute.

If you’re working on open-net itself, see [Contributing](CONTRIBUTING.md). The main server uses the Go
standard library. The [desktop app](app/README.md#build-and-test) has a separate Go 1.26 module and its
own platform tests. The browser interface adds no frontend dependencies.

### Overview

Suppose your group races on Friday and plays a co-op game on Saturday. You can run one open-net
server for both. Each port translates its own online calls, and the server keeps the games’ rooms separate.
Players looking for a race can search that title’s rooms. The games still handle simulation and synchronization.

| Integration | What it can use today | What to check |
|---|---|---|
| [Main game protocol](docs/api.md) | Rooms, invites, leaderboards and an optional traffic relay through the C client or a compatible implementation | Check the server capabilities and both players’ game builds. |
| [Xbox 360 xlive listener](docs/xlive.md) | Optional session discovery and joining on the same server | The game handles its own traffic. This listener has no game relay. |
| [Medius profiles](docs/medius-scope.md) | Research candidates | No profile is implemented or supported yet. |

A shared server can host several environments. Cross-play still needs compatible game protocols and a tested combination of builds.
See [how to record a title test](docs/title-requests.md).

<details>
<summary>How two clients use the main protocol</summary>

```mermaid
sequenceDiagram
  participant A as Player A
  participant S as Game server
  participant B as Player B
  A->>S: HELLO and capability check
  B->>S: HELLO and capability check
  A->>S: Probe and create a room
  B->>S: Probe and join
  S-->>B: Room members
  S-->>A: New member
  alt Direct path works
    A->>B: Game data
    B->>A: Game data
  else Both can use a relay
    A->>S: Game data
    S->>B: Forward game data
  else No working path
    Note over A,B: Explain the failed connection
  end
```

</details>

#### A session, step by step

This example follows the main protocol. Other adapters may have a different sequence.

1. **Start a server.** The default game port is 36100 over TCP and UDP. An optional status page uses its own HTTP address.
2. **Identify the game.** A client sends `HELLO` over TCP with the title ID, player name and peer port. Check the reply and `GET_CAPS` before using optional features.
3. **Check the UDP path.** A probe from the game socket tells the server which address and port it saw. A successful probe alone cannot confirm that another player can reach you.
4. **Meet in a room.** Create a room or join by search, invitation or code when supported. Ordinary member records can include peer addresses.
5. **Exchange game data.** Clients can try a direct path or use the server relay when both the game and host support it. Players need a working data path to play together. Treat peer addresses as visible even when using the current relay.

Leaderboards use the control connection. See [architecture](docs/architecture.md) and [the wire reference](docs/api.md).

#### Using it from a game

| Your starting point | Next step |
|---|---|
| A runtime or PC port | [Write an adapter](docs/runtime-adapter.md) or evaluate the [pair](docs/pair-kit.md) and [room](docs/room-kit.md) kits. |
| A PS3 port built with ps3recomp | Use [the existing NP bridge](docs/recomp-quickstart.md). The upstream bridge needs [ps3recomp#200](https://github.com/sp00nznet/ps3recomp/pull/200) or a compatible build. Its settings include `PS3_NET_ONLINE=1` and `PSNR_SERVER=host[:port]`. |
| An Xbox 360 port using xlive | Check the [session listener and its limits](docs/xlive.md) before planning gameplay tests. |
| Local achievements | Integrate the [local trophy SDK](docs/app-framework.md#recomp-developer-contract) separately. |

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

<a id="why-not-just-use-something-else"></a>

### Why use open-net?

- **Players** can keep their group together across compatible games. Save the servers you use and check a connection before starting the game.
- **Hosts** can run multiple titles on one service, choose which listeners to enable and keep a group private.
- **Port developers** can reuse matchmaking and relay code, then focus on the game’s own networking and synchronization.

For a game that already offers LAN play, an overlay may be enough. For a different integration, compare
[the alternatives](docs/alternatives.md). Existing platforms and game-specific services can still be the best fit.

### What makes it different

| Claim | Proof |
|---|---|
| A group can start on its own server | [Quick start](#quick-start-host-a-server). Default play needs no project account. Operators may require a pass. |
| A host can support different session protocols | [Main protocol](docs/api.md) and [optional xlive listener](docs/xlive.md). Each has its own capabilities. |
| Developers can test a port before inviting players | [Local development](docs/dev-server.md) and the [NAT lab](lab/README.md). |
| The core server uses the Go standard library | [Server module](go.mod) and [CI](.github/workflows/ci.yml). |
| You can see what was tested | [Features and evidence](docs/features.md) and [title reports](docs/title-requests.md). |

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

<a id="coming-soon"></a>

### Project direction

The next design goal is a shared browser for compatible sessions across independently run hubs.
Hosts would decide whether to publish listings. Players could start with the project hub, choose a community hub
or connect by address. See the [hub proposal](docs/hubs.md) and the [roadmap](ROADMAP.md).
The [feature list](docs/features.md) tracks current evidence separately.

### About this project

open-net began as a fork of [psnr](https://github.com/sp00nznet/psnr) by sp00nz, who wrote the original server, the C client and the
protocol. Upstream's MIT licence and copyright line stay in [LICENSE-MIT](LICENSE-MIT), and [NOTICE.md](NOTICE.md) credits the upstream work.
open-net adds hardened CI and fuzz targets, invite-only rooms, limits, logging, reverse proxy support, a UDP source check, container
files and release tooling. The [features list](docs/features.md) and [CHANGELOG.md](CHANGELOG.md) have the details. v0.5.0
added a lobby view with game names, counts of members whose UDP probes succeeded and player-reported latency. It also added `-relay-force` for testing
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
| [docs/alternatives.md](docs/alternatives.md) | RPCN, VPNs, Steam, game backends, streaming, rollback and emulator netplay: when each fits better, and where they combine with open-net |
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
