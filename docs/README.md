# open-net documentation

## Where to start

| Goal | First step | Next step |
|---|---|---|
| Play a compatible game | [Desktop app](../app/README.md) | [Find a server](servers.md) or [use your launcher](integrations.md) |
| Host for friends | [Run a server](running.md#run-it) | [Check connectivity](connecting.md) |
| Bring a port online | [Choose an integration path](integrating.md) | [Test locally](dev-server.md) and [verify the title](title-requests.md) |
| Contribute | [Build](../BUILDING.md) | [Find the source and tests](code-map.md) |

[Project overview](../README.md) · [Glossary](sdk-guide.md#18-glossary) · [Feature status](features.md) · [Search offline](docs-index.md)

## Which build to use

| You have | What you can rely on |
|---|---|
| [v0.18.1 packages](https://github.com/undecuple/open-net/releases/tag/v0.18.1) | The current release, under the open-net names; v0.18.0 brought the pair, room and lockstep kits with rollback, `open-net dev` and `netem`, Matching2 member updates and lookups with room IDs, online invites, filtered room search, latest scores, the optional xlive listener, a per-room relay budget, the searchable desktop library, launcher handoff and an optional RmlUi room menu. |
| [v0.17.0 packages](renamed.md#what-does-not-change) | Use that tag’s executable names, installer and checksums. It predates the rename, session kits, `dev` command and library wizard. |
| [main](https://github.com/undecuple/open-net/tree/main) | The source of the latest release; it moves only on a release. |
| [nightly](https://github.com/undecuple/open-net/tree/nightly) | Development builds: what is new since v0.18.1 is under `[Unreleased]` in the [CHANGELOG](../CHANGELOG.md). Build the server and clients from the same checkout. |
| A design note | Check [feature status](features.md) and [title evidence](title-requests.md#what-tested-means) before planning an integration. Shared discovery across hosts is a [proposal](hubs.md). |

For a network feature, ask the server with [GET_CAPS](protocol.md#63-get_caps-0x04) after sign-in.
A source build can report the last release number while offering more capabilities. A host can also
disable a feature for a title. Record the commit, adapter, title, game build and mode with test results.

## Play and connect

- [Desktop app](client-ui.md) covers setup, saved games, invitations and the connection doctor.
- [Companion projects](integrations.md) covers launching through RecompLauncher, joining Archipelago, streaming local co-op and reporting achievements.
- [Servers you can try](servers.md) points to the test server and explains how to list a community server.
- [Connecting players](connecting.md) covers LANs, NAT, forwarding, VPNs and relays.
- [Windows: what is checked and what is not](windows.md), with a checklist for a real Windows test run.
- [Desktop profiles](app-framework.md) covers local trophies, friends, recovery and reporting grants.
- [Alternatives](alternatives.md) compares networking models, including [LibreRemotePlay for local co-op](alternatives.md#libreremoteplay-for-local-co-op).

## Host a server

- [Installation scripts](installing.md) cover Linux and Windows release installs.
- [Running the server](running.md) includes all flags, environment variables, ports and storage.
- [Public server checklist](public-server.md) covers internet exposure and limits.
- [Public Docker Compose setup](public-compose.md) builds on the [container guide](../docker/README.md).
- [Migration guide](renamed.md) covers executable names, configuration and service upgrades.

See [deployment examples](../deploy/README.md) and the [Caddy example](../deploy/caddy/README.md) for proxy configuration.

## Add online play to a port

- [Integration paths](integrating.md) cover requirements and acceptance checks for a game.
- [PC ports](guides/pc-ports.md) can connect through the C client.
- [N64Recomp](guides/n64recomp.md) covers where the runtime adapter fits.
- [PS3 and ps3recomp](guides/ps3recomp.md) introduces the existing bridge.
- [ps3recomp quick start](recomp-quickstart.md) shows the bridge settings and calls.
- [Xbox 360](guides/xbox360.md) covers the available paths and limitations.
- [Runtime adapter](runtime-adapter.md) covers startup, callbacks and threading for a new port.
- [Client quick start](sdk.md) gets the C or Python client running.
- [SDK guide](sdk-guide.md) walks through the client API and examples.
- [Pair kit](pair-kit.md) connects two players.
- [Room kit](room-kit.md) tracks membership and room events. Add the optional [RmlUi menu](../client/overlay/README.md) for controller input.
- [Godot extension](godot.md) exposes the lobby and room-kit game traffic to GDScript in Godot 4.
- [Lockstep kit](lockstep-kit.md) exchanges synchronized inputs for deterministic games.
- [Side service](side-service.md) keeps a game's existing server in the loop.
- [xlive listener](xlive.md) describes the supported subset of Xbox 360 sessions.
- [Development server](dev-server.md) starts a local test instance with `open-net dev`.
- [GitHub Action](ci-action.md) runs open-net in a port's CI.
- [Two-player example](guides/session-example.md) shows room, connection and score output.
- [Title requests](title-requests.md) explains how to report compatibility.

## Operate

- [Public server operations](operating.md) covers monitoring, moderation and incident response.
- [Health checks and restarts](restarts.md) covers process supervision.
- [UDP guardrails](udp-guardrails.md) explains rate limits and drop counters.
- [Fail2ban](fail2ban.md) covers log-based filtering.
- [Admin API](admin-api.md) documents the optional, experimental management listener.

## Change open-net itself

- [Developer guide](developers.md) covers checkout, build, generated files and review.
- [Code map](code-map.md) links each area to its source, entry points and tests.
- [Architecture](architecture.md) explains how the server, clients and relay work together.
- [Testing](testing.md) covers the loopback runner, fuzzing, coverage, soak and load tests and the Windows build of the C client. The [NAT lab](../lab/README.md) adds routers.

Read [contributor guidelines](../CONTRIBUTING.md) and [repository commands](../AGENTS.md) before submitting changes.

## Maintain

- [Documentation search](docs-index.md) covers offline builds, topics and the website index.
- [Website](website.md) covers generation, controls and publishing.
- [Releases](releasing.md) covers version changes and release checks.

## Reference

- [Feature status](features.md) records evidence and limits for each feature.
- [Game protocol guide](api.md) follows a connection message by message.
- [Wire specification](protocol.md) defines framing, fields and compatibility rules.
- [Standards check](standards.md) compares each RFC the docs and code name with what the code does.
- [App framework API](app-framework-api.md) documents the Go interfaces for profiles, trophies and friends.

## Designs and research

These pages discuss possible work or a mix of shipped and proposed behavior. Check [feature status](features.md) before depending on it.

- [Community and official hubs](hubs.md) distinguishes current discovery from proposed federation.
- [Desktop library design](app-layout-design.md) records implemented and pending layout decisions.
- [Medius scope](medius-scope.md) records candidate titles and gaps.
- [Offline invitations](invite-storage-design.md) proposes storage for absent players.
- [Clans](clans-design.md) sketches group membership.
- [Per-player storage](tus-design.md) covers the proposed storage service.
- [Friends and presence](friends-presence-design.md) covers proposed game networking features.
