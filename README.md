<div align="center">

![open-net, private game servers: rooms, matchmaking, leaderboards and a relay; a server above a room of three players, two linked directly and the third through the relay](docs/img/banner.svg)

# open-net

**One community, many games.** With open-net, a group can run one multiplayer server for several compatible game ports.
Players can keep the same group and server when they switch games. Developers can reuse matchmaking,
rooms and leaderboards across ports through a game or runtime adapter.

<!-- version -->[Pre-release v0.17.0](https://github.com/undecuple/open-net/releases/tag/v0.17.0)<!-- /version --> · [CI results](https://github.com/undecuple/open-net/actions/workflows/ci.yml) · [AGPL-3.0-or-later · MIT client](#licence) · [Discord](https://discord.gg/W8fMT78Q7k) · [DeepWiki](https://deepwiki.com/undecuple/open-net)

**[Download](https://github.com/undecuple/open-net/releases)** · [Quick start](#quick-start-host-a-server) · [Features](docs/features.md) · [Install](#install) · [Configuration](#configuration) · [Documentation](#more) · [Website](https://undecuple.github.io/open-net/) · [Report an issue](https://github.com/undecuple/open-net/issues/new/choose)

</div>

> [!IMPORTANT]
> **Bring your own game.** This repository has no game code, assets, keys, firmware or BIOS, and you need none from it. Play
> only games you own. open-net is not affiliated with or endorsed by Sony Interactive Entertainment, Microsoft or Nintendo.

**Where we’re headed.** We want players to find compatible sessions across console and PC environments in one place.
The [hub proposal](docs/hubs.md) explains how project and community servers could share public listings by choice.
Today you connect to a server you select. Each port still needs an integration, and compatibility depends on the build and mode.

**Choose a build.** [Compare packages, main and nightly](docs/README.md#which-build-to-use).
The examples use current source names. The desktop screenshots show `nightly`.

Upgrading an earlier install? Check [the migration guide](docs/renamed.md) for filenames and supported aliases.

<p align="center"><sub>The <a href="docs/features.md">feature list</a> links each claim to its evidence. A passing SDK example only verifies that example. Sign-in passes have no login service yet. The host must supply an issuer.</sub></p>

<p align="center">
  <img src="docs/project-facts.svg" alt="Project Facts: what open-net does, its limits and how to use it" width="624">
</p>

| | |
|---|---|
| **1** static server binary | the server uses only Go's standard library; the optional desktop app uses third-party modules ([app/README.md](app/README.md)) |
| **1** default game port | The main protocol uses TCP and UDP 36100 ([ports](docs/running.md#ports)) |
| **1** core C source file | The core client has no third-party dependencies ([client/psnr.c](client/psnr.c)) |
| **Linux and Windows** | amd64 and arm64 on Linux, amd64 on Windows ([releases](https://github.com/undecuple/open-net/releases)) |
| **1** optional desktop app | a native window or local browser for saved games, server checks, optional hosting, trophies and friends; advanced terminal controls remain available ([client guide](docs/client-ui.md)) |

[Play with friends](#play-for-players) · [Host a server](#host-run-a-server) · [Add support to a game](#start-here) · [Contribute to open-net](CONTRIBUTING.md)

## Contents

- [Play: for players](#play-for-players): [desktop app](#desktop-app), [companion projects](#companion-projects), [install the app](#install-the-app), [join a server](#join-a-server)
- [Host: run a server](#host-run-a-server): [quick start](#quick-start-host-a-server), [install](#install), [configuration](#configuration), [security and privacy](#security-and-privacy)
- [Build: for recomp and game developers](#build-for-recomp-and-game-developers): [start here](#start-here), [overview](#overview), [example](#example), [client libraries](#client-libraries)
- [The project](#the-project): [why use open-net](#why-use-open-net), [what makes it different](#what-makes-it-different), [features](#features), [direction](#project-direction), [about](#about-this-project), [more](#more), [website](#website), [credits](#credits), [licence](#licence), [testing](#testing)

<p align="center"><img src="docs/img/divider.svg" alt="" width="660"></p>

## Play: for players

Check that your game build supports open-net and that your group uses compatible builds and modes. Ask the host for the game address. The optional desktop app saves servers, checks connections and keeps local trophies and friends.

### Desktop app

The optional [Windows/Linux app](app/README.md) opens a local browser interface with `open-net-app` or
`open-net-app ui`. The `nightly` client groups saved games and servers in a searchable sidebar.
Choose a game to check its server, browse rooms or launch it. On a saved server, use **Check server**
or open **Games that use this server**. To change servers with a running Linux RecompLauncher,
review [Restart and play](docs/integrations.md#set-the-game-server) first. Settings offers Dark, Light, System
and custom colours. Run `open-net-app tui` for the terminal interface.
App archives from v0.8.0 include `open-net-window`. Keep it beside `open-net-app` to open the interface in
[its own window](docs/client-ui.md#the-native-window).

![Home in the nightly desktop client with a checked game server and a separate server running on this computer](docs/img/app-overview.png)

In the [setup wizard](docs/client-ui.md#first-run-setup-wizard), choose **Play games online**, **Run a server for friends** or **Both**. You can skip setup
or change your workspace later in Settings. To join friends, save their game address and choose a compatible
game in the [sidebar](docs/client-ui.md#sidebar). To host, open **Your server** and choose **Start server**. Selecting a workspace starts nothing.

Closing the browser tab leaves the app and any server it started running. Choose **Stop app** to stop both.
A server started separately keeps running.

A local profile lets games report trophies on this computer. You can register for the optional friends service
separately on each host. Friends and trophies use different settings from the game’s own room invitations.
Check the [client guide](docs/client-ui.md) for setup and the [trophy SDK](docs/app-framework.md) for
integration details.

Gameplay can work without the desktop app or a profile. Desktop accounts do not verify gameplay names.
Protect the profile directory and use [encrypted recovery](docs/app-framework.md#portable-identity-and-encrypted-recovery)
when moving to another computer.

### Companion projects

Open **Companion projects** in the `nightly` desktop client, including during first-run setup.
Each tool is optional and installed separately.

| Project | When to use it | Where to start |
|---|---|---|
| [RecompLauncher](https://github.com/elripalda/RecompLauncher) | Start installed games from open-net and keep the launcher's library and achievements. | [Choose Launch through](docs/integrations.md#recomplauncher) |
| [Archipelago](https://github.com/ArchipelagoMW/Archipelago) | Join a multiworld with a compatible game or client. | [Open a room or client](docs/integrations.md#archipelago) |
| [LibreRemotePlay](https://github.com/PiterWeb/LibreRemotePlay) | Stream a game with local co-op from one host. The stream has separate IP privacy settings. | [Review remote play](docs/alternatives.md#libreremoteplay-for-local-co-op) |

<details>
<summary>See a saved game with RecompLauncher</summary>

Choose **RecompLauncher** under **Launch through** when adding a game. Save the launcher executable path and the game’s catalog ID.
On the game page, **Check server** tests the saved address. **Play via RecompLauncher** asks the launcher to start the game
after you confirm the first launch. [Set up the launcher](docs/integrations.md#save-a-game-for-repeated-play).

![Network demo in open-net with Play via RecompLauncher and the last server check](docs/img/app-game.png)

</details>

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

For the public test server, enter `play.undecuple.com:36100` under **Game server**. Check the
[server guide](https://open-net.undecuple.com/) for rules and logging details. Rooms and scores may reset.
Only add a status URL if the host provides one. You can also choose a community server.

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

To see rooms and scores on the server computer, add `-http 127.0.0.1:36101` at startup and open
[the local status page](http://127.0.0.1:36101/). Players connect to the game port, normally `36100`.
The [read-only dashboard](docs/guides/session-example.md#status-page) below shows a test session on `nightly`.

![Server status in Overview with one public room and a leaderboard led by alice with 100 points](docs/status.png)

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
[versioned image and settings](docs/renamed.md#container-tags).
You can also build a local image from this repository with Docker or Podman.

[docker/README.md](docker/README.md) covers ports, the status page and Podman.

<details>
<summary>Build and run commands</summary>

```sh
docker build -f docker/Dockerfile -t open-net .            # or: podman build -f docker/Dockerfile -t open-net .
docker run --rm -p 36100:36100 -p 36100:36100/udp open-net
docker compose -f docker/docker-compose.yml up -d        # the same, with a restart policy
```

Set `OPEN_NET_*` variables for this source build. Earlier releases use the [original prefix](docs/renamed.md#container-tags).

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

For a first run you can leave settings at their defaults. See [Running the server](docs/running.md)
for [every flag and default](docs/running.md#flags) and the [sample settings file](deploy/open-net.env.example)
for the matching environment variables.

#### Settings

A command-line flag takes priority over its `OPEN_NET_` variable. For example, use `-max-rooms 50`
or `OPEN_NET_MAX_ROOMS=50`. An invalid number prevents startup.

#### Coming from PSNR_ settings or the psnr binary

The server executable is `open-net`. See the [migration guide](docs/renamed.md) for services and
containers and the [variable lookup order](docs/running.md#environment-variables) for older settings.
Ports still use the `psnr_*` client API and `PSNR_SERVER`.

#### Ports

Allow TCP and UDP on 36100 for players. The optional status page lists player names. Keep it
on loopback with `-http 127.0.0.1:36101`. Other binds require `OPEN_NET_HTTP_TOKEN` on nightly. See [ports and firewall rules](docs/running.md#ports)
for player connections and other listeners.

#### Reverse proxy, status page, limits and storage

Before opening a server to the internet, review [public settings](docs/public-server.md),
[trusted proxies](docs/running.md#behind-a-reverse-proxy), [UDP limits](docs/udp-guardrails.md)
and [persistent scores](docs/running.md#storage).

### Security and privacy

- **Game-server persistence:** rooms, player names and scores stay in memory by default. A runtime pidfile tracks the
  process; an optional `-log-file` persists online IDs and addresses, never tokens; an optional `-admin-ban-file` keeps
  banned addresses and sign-in IDs until each ban expires (30 days at most). See [runtime metadata](docs/running.md#stopping-and-replacing).
- **What other players learn:** everyone in a room receives the other members' IP addresses and P2P ports, because that is how they
  connect. The status page names the members of public rooms and each leaderboard's leader (who may be offline), and only
  counts invite-only rooms and verified players. That is why it is off unless `-http` is set, and then stays on localhost
  or behind a token.
- **Game-protocol names:** names are self-asserted by default. Hosts can require a pass with `-require-pass connect` and their own issuer. The project supplies no issuer. Run it for people you would let onto your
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
| Achievements | [Choose a reporter](docs/integrations.md#achievements-and-local-trophies) or integrate the [local trophy SDK](docs/app-framework.md#recomp-developer-contract) separately. |

### Example

In the [two-player walkthrough](docs/guides/session-example.md), Alice hosts a room and Bob joins.
Compare your logs with the server and client output, then check the room and score on the status page.

### Client libraries

- **C client:** [client/psnr.c](client/psnr.c) and `psnr.h` (MIT), built with make or CMake ([client quick start](docs/sdk.md));
  the [SDK guide](docs/sdk-guide.md) covers every call.
- **Kits on top of it:** the [pair kit](docs/pair-kit.md) (two players), the [room kit](docs/room-kit.md) (up to 8) and the
  [lockstep kit](docs/lockstep-kit.md) (delay-based lockstep).
- **In-game menus on nightly.** The optional [RmlUi room overlay](client/overlay/README.md) reads a copy of
  the active room. The port supplies rendering, input and the connection. The reference host includes
  controller and keyboard navigation.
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

See [feature status and evidence](docs/features.md) for the first release or source branch of each feature.

- **Rooms** support search, member data, messages, owner handoff and eight-character codes. Nightly can deliver an [online invitation](docs/api.md#invites) to a player who opted in.
- **Leaderboards** keep best scores by default. Nightly adds a latest-score mode. Hosts can persist boards with `-db file:PATH`.
- **Networking** supports address probes, UDP hole punching and an optional relay with per-stream, per-room and total limits. [Peer keys](docs/api.md#peer-keys) are opt-in and travel over plain TCP.
- **Hosting** includes a private status dashboard, an optional public room feed, metrics and a separate admin listener. [Review access settings](SECURITY.md) before opening ports.
- **Clients** include the core C library, session kits, a Python control client and the optional desktop app. [Choose a path](docs/integrating.md#choose-an-integration-path) for each port.
- **Checks** include protocol conformance, race tests, sanitizer runs, the NAT lab, source analysis and dependency checks. See [testing](docs/testing.md).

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

Use the [documentation index](docs/README.md) to find a guide by task, or the [code map](docs/code-map.md)
to find the implementation and tests. For project status, see the [roadmap](ROADMAP.md),
[known issues](KNOWN_ISSUES.md) and [changelog](CHANGELOG.md).

[Build from source](BUILDING.md) · [Contribute](CONTRIBUTING.md) · [Report a bug](https://github.com/undecuple/open-net/issues) · [Third-party notices](NOTICE.md)

[![Join Discord](site/discord-badge.svg)](https://discord.gg/W8fMT78Q7k)

The [community forum on Discord](https://discord.gg/W8fMT78Q7k) is for players and hosts.
It is an unofficial fan community with no affiliation to Sony.

### Website

The project page is built from `site/` by [tools/site.py](tools/site.py) out of the features list, `VERSION`, the [server settings table](docs/running.md#flags) and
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

### Testing

[CI](.github/workflows/ci.yml) checks formatting, runs Go tests on Linux and Windows, and runs the Linux
race detector and C client tests. It also checks generated files, scans for vulnerabilities and secrets,
and runs the NAT lab. Code scanning runs separately.

The [nightly UI check](.github/workflows/nightly-ui.yml) verifies the artwork and captures each documented
view twice. Both captures must match the committed PNG byte for byte.
See [Interface review](docs/developers.md#interface-review) for the controls, inputs and local commands.
