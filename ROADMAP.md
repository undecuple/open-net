# Roadmap

What open-net has, what is being worked on, and what comes next. Each item starts with its id in
[docs/features.md](docs/features.md), where its status, evidence and notes are. No dates are promised.

## Scope

> [!NOTE]
> The private self-hosting goal comes from sp00nz's [psnr](https://github.com/sp00nznet/psnr); the narrow Medius
> scope below is specific to open-net. Upstream's own roadmap, including ps3recomp work, is in
> [psnr's ROADMAP.md](https://github.com/sp00nznet/psnr/blob/main/ROADMAP.md).

open-net aims to bring several console and PC environments into one multiplayer ecosystem.
Players should be able to find their group, hosts should be able to run their own community and
developers should be able to reuse services across ports. Each adapter translates the features a
game supports. Compatibility is tested per title, build and mode.

The first proposed step toward federation is [shared discovery](docs/hubs.md).
An official open-net hub would give players a place to start. Independent hosts could publish selected
listings, choose which communities to follow or stay private. Players could still connect by address.

**Current boundaries**

- Servers operate independently today. The app has no built-in federation client. Sharing a listing would require explicit consent.
- Player names are self-asserted by default. A host can require passes from an external issuer. Desktop profiles and per-host friend accounts
  are separate, optional services with no public directory.
- The project excludes live console-vendor infrastructure, impersonation of those services and real PSN, Xbox Live
  or Nintendo authentication and tickets.
- DNAS, DRM, commerce, publisher services and reliance on real keys or credentials are outside the project’s scope.

The existing path uses ps3recomp's NP modules and psnr's own protocol. In addition, explicitly opt-in,
disabled-by-default Medius-compatible endpoints for **named title/build profiles** are within scope for controlled
self-hosted groups. This does not change the existing psnr path or make a general PSN service.

The only TicketLogin envelope in scope is a **locally generated, explicitly unauthenticated synthetic** envelope
for an explicitly selected, named profile. It is not PSN authentication, proof of identity, ownership or entitlement.
Names can be impersonated, and a private network is not authentication. Real tickets and ticket files are not accepted.
Unknown or unsupported profiles, versions, application IDs and messages must fail explicitly in any future
implementation, not fall back to generic success.

SVO is outside open-net. If it proves necessary, a separate synthetic companion requires its own scope decision and
review; it must not proxy live services. If a title requires an excluded service or secret, that path remains out of
scope.

The candidate is Killzone 3 US `BCUS98234`, update `1.14`, Medius application ID `23044`. **Compatibility is not
tested and not supported.** See the [Medius scope and profile](docs/medius-scope.md) for what is observed, modelled
and still unknown.

## Done

These features have working code or examples. Some remain partial. The [build comparison](docs/README.md#which-build-to-use)
distinguishes packages from source. For each item, [feature evidence](docs/features.md) names the first release or the branch that contains it.

**New in v0.18.0**

- [client-pair] Connect two peers by code with direct UDP or a relay fallback.
- [client-room] Manage datagrams and events for up to 16 players, with a [C++ roster snapshot](docs/room-kit.md).
- [client-lockstep] Exchange inputs for two deterministic simulations with delay and desync reporting, or rollback.
- [dev-local] Start a disposable server with `open-net dev` and a development title.
- [rooms-matching2] Update member data and query visible rooms and users.
- [net-xlive] Discover Xbox 360 sessions on an optional, separate TCP listener. Gameplay remains the port’s responsibility.

- [client-room-overlay] Show a copied roster with the optional [RmlUi menu](client/overlay/README.md). Each port owns its renderer and input.
- [rooms-invites] Deliver an invitation to an online player who has requested pushes. Offline storage is a proposal.
- [rooms-search-filter] Filter room search by flags. User lookups can separately request a visible room ID.
- [scores-latest] Choose latest or best on each write. The first write sets the board direction.
- [dev-netem] Test UDP delay, jitter and loss with a local proxy.
- [client-rollback] Run two-player rollback with predicted inputs in the [lockstep kit](docs/lockstep-kit.md#rollback), from C or Godot. Partial: tested on loopback and through netem, not yet in a game port.
- [docs-search] Browse guide topics and look up C symbols offline or on the generated website.
- [platform-pc] Follow the [PC integration guide](docs/guides/pc-ports.md). The environment helper still requires an NP-shaped title ID.

[Rooms and matchmaking](docs/features.md#rooms-and-matchmaking)
- [rooms-basic] Create, search, join and leave rooms, with room messages, owner kicks and owner handoff.
- [rooms-data] Room and member data, and room flags that searchers see.
- [rooms-codes] Invite-only rooms with an 8-character code, hidden from search and the status page.
- [rooms-compat] Compatibility keys: rooms match only players of the same build and mods, first in v0.13.0.

[Leaderboards](docs/features.md#leaderboards) and [players](docs/features.md#players)
- [scores-boards] Leaderboards with a best score per player, kept in memory, or in a file with [store-file].
- [store-interface] A storage layer with an in-memory backend and a `-db` setting, changing nothing by default.
- [store-file] Leaderboards kept in a file across restarts with `-db file:PATH`, off by default, first in v0.13.0.
- [store-backup] Partial: backup and restore steps for the score file in docs/running.md, first in v0.15.0; there are no
  other databases to back up yet.
- [players-names] Names are compared without case. A reconnect from the same address replaces the old session. Another address gets a name-taken error.

[Limits](docs/features.md#limits), [logging](docs/features.md#logging) and the [status page](docs/features.md#status-page)
- [limits-requests] Limits on rooms, connections, request rate and room data size, each refusal logged.
- [logs-levels] Log levels, text or JSON output, and an optional log file.
- [status-page] The [read-only status page](docs/running.md#status-page-appearance) and `/api/stats` are off unless `-http` is set. Since v0.18.0 the room and leaderboard views have a responsive sidebar and keyboard navigation.
- [metrics-endpoint] `/metrics` for Prometheus with `-metrics`, off by default, behind the status token, with aggregate counts only and no personal data. First in v0.15.0.
- [status-games] `/api/stats` and the status page label rooms and leaderboards with the game's name and serials, from a small table embedded in the server; a game the table does not know keeps its communication ID. In v0.5.0.
- [status-verified] Each public room reports how many members have a verified UDP probe, shown as `(UDP check passed for N)`; this counts accepted probes, not who the players are or whether they can reach each other. In v0.5.0.
- [status-server-state] `/api/stats` reports the version, relay state, relay payload carried, limits in force and refused TCP connections, as aggregate counts with no address or player. In v0.5.0.
- [status-latency] The server shows each member's own reported round trip, sent in HEARTBEAT once a title opts in; it is reported by the player, not verified, and for display only. In v0.5.0.
- [status-tags] The status page, `/api/stats`, `/api/rooms` and the app show a short random display tag after each room member who has not signed in and a mark for a signed-in member, with names shown so they cannot forge either; display only, never logged or sent to games; first in v0.14.0.
- [admin-api] The experimental admin API separates read-only state from moderation. A write token permits connection and ban inspection, kicks, expiring bans and notices. See [operator access](docs/admin-api.md).

[Reverse proxy](docs/features.md#reverse-proxy), [deployment](docs/features.md#deployment) and [settings](docs/features.md#settings)
- [proxy-support] PROXY protocol v1 and v2 and trusted proxies, so the real client address counts.
- [ha-restart] A data-free health endpoint and bounded shutdown of client/relay sockets, with restart documentation; in v0.4.0. Rooms remain in memory and are lost on restart; scores too unless `-db file:PATH` is set.
- [deploy-examples] A settings file, a systemd unit and a Traefik example, shipped in the release archives.
- [deploy-nginx-haproxy] Local nginx and HAProxy tests verified the client address and room creation with PROXY v1 and v2. Public networks remain untested.
- [deploy-caddy] The Caddy example passed validation and loopback checks with and without a status token. The HTTPS example still needs deployment evidence.
- [deploy-fail2ban] Disabled fail2ban example for HTTP status-token failures, with offline filter checks; live journal/firewall enforcement remains unverified.
- [deploy-container] A Dockerfile and compose file, run under Podman.
- [settings-env] Every flag as a `OPEN_NET_*` variable, with the old `PSNR_*` names as aliases.

[Network](docs/features.md#network) and the [client](docs/features.md#client)
- [net-punch] Address discovery and hole punching over UDP, reproduced in the NAT lab.
- [net-relay] An optional relay for players who cannot reach each other directly.
- [net-udp-guard] UDP packets accepted only from the address of the player's TCP connection.
- [net-guardrails] Per-source UDP rate limits, aggregate drop counters and receive-loop fuzz coverage. Repeated-failure blocking and a separate server payload limit remain open.
- [net-relay-force] `-relay-force`, off by default and needing `-relay`, sends every stream through the relay for testing from one network, using the host's bandwidth. In v0.5.0.
- [net-relay-rate] The per-stream and per-player default is 1 MiB/s. Optional total and per-room limits share the budget across traffic. The room limit and live load arrived in v0.18.0.
- [net-no-peer-titles] `-no-peer-titles` lists titles that use no peer traffic: their players get no UDP probe reply or relay but still use rooms and scores. In v0.6.0.
- [net-caps] `GET_CAPS` after HELLO returns a bit set of what the server offers that player, plus the server version; the C client can parse it. In v0.6.0.
- [net-peer-keys] Clients can request pairwise keys. They travel over plain TCP. The game remains responsible for how it protects gameplay traffic.
- [net-lan-discover] `-discover`, off by default, answers a LAN discovery request on the game UDP port from private, link-local and loopback senders; the server side (the C client and the app ask, below). In v0.5.0.
- [net-lan-public-addr] `-lan-public-addr IP`, off by default, gives players on public addresses the host's address and P2P port for a player who connected from a private address. In v0.5.0.
- [client-lan-discover] `psnr_discover` in the C client broadcasts one UDP request and returns the LAN servers that answer; it finds only servers started with `-discover`. In v0.5.0.
- [client-connect-policy] `psnr_set_connect_policy` in the C client registers one callback asked before each TCP connection the client opens, including relay legs; a refusal skips that address. In v0.6.0.
- [client-c] A C client in two files, `psnr.c` and `psnr.h`, with no dependencies.
- [app-tui] The released terminal app provides a first-run choice, Rooms/Leaderboards, Settings and dark/light themes. An optional HTTP status source adds version, totals, public room members/age and board summaries, with game-protocol fallback. Since v0.7.0 it is the advanced `open-net-app tui`, with an owned Host pane; see the client work below. It does not launch or join a game.
- [app-client] Since v0.18.0 it includes control requests for codes, messages, invitations, kicks, lookups and member data. The Go package leaves gameplay UDP and stream relay legs to the game.
- [client-python] The standard-library Python client covers the control requests from v0.18.0. The original client shipped in v0.9.0.
- [app-lan-discover] Find on LAN in the desktop app lists servers started with `-discover` and fills the server field with the chosen address; typing host:port still works. In v0.5.0.
- [app-server-view] With a status URL set, the desktop app's Status screen has a read-only Server tab showing version, uptime, relay, limits, refusals and relay payload; fields an older server omits are shown as not reported. In v0.5.0.
- [net-checks] Partial: the desktop app's connection doctor checks the saved server step by step (name, TCP game port
  and HELLO, UDP probe, the address the server sees, whether the router kept the UDP port, the relay flag) with advice
  and a report to copy, first in v0.14.0. It cannot show the NAT type, peer reachability or loss.

[Testing and CI](docs/features.md#testing-and-ci), [release](docs/features.md#release) and [documentation](docs/features.md#documentation)
- [test-fuzz] Fuzz tests for the frame parser, the request handlers and the PROXY header.
- [ci-checks] Review pull requests to both branches with Linux and Windows jobs, Go and Rust advisory checks, full-history secret scanning, the NAT lab and CodeQL.
- [release-archives] Check archives, installer names and checksums for each tag. Cross-builds and tests of a packaged binary are [separate evidence](docs/releasing.md).
- [release-process] Written release steps and a dry run, then the first tag (v0.2.0, a pre-release); further pre-releases come with no fixed release day.
- [release-appimage] A Linux x86_64 AppImage beside the archives; partial: published in the v0.2.0 pre-release, unsigned, and run on one machine.
- [app-archives] Release builds make desktop app archives for linux/amd64, linux/arm64 and windows/amd64 with checksums; from v0.7.0 each app archive also holds the matching `open-net-host`, and from v0.8.0 `open-net-window`. First in v0.5.0.
- [install-script] Install scripts for Linux and Windows that check SHA256SUMS; partial: release assets since v0.4.0 (the published v0.4.0 `install.sh` ran on Linux amd64 into a temporary directory), PowerShell fake-release tests passed on Linux and Windows CI under PowerShell 7, and PowerShell 5.1 remains untested.
- [docs-features] This features list, generated from one data file and checked in CI.
- [docs-diagrams] Architecture and NAT lab diagrams in Mermaid.
- [docs-markdown] Markdown guides by task with searchable topics, plus diagrams for deploy and Docker.
- [docs-integration] A recomp integration guide covering ps3recomp and direct C integration, a required-tested minimal example, ownership/lifecycle and peer-transport checks; in v0.4.0.
- [repo-check] An offline CI guard for tracked root/top-level layout, local Markdown links/anchors and static workflow/Dependabot input paths; available in v0.4.0.
- [docs-connecting] A page on the ways players connect, with Tailscale and ZeroTier links; neither overlay has been run.
- [docs-readme] A rewritten README with an example from real runs, the features, the settings and credit to upstream.
- [docs-art] A generator for the README banner and terminal images from real runs, in one palette, checked in CI.
- [docs-website] A static project website built from the features list, version, settings table and changelog; partial: published at https://undecuple.github.io/open-net/ with a dark terminal-style interface, commands, numbered file output and phone tabs. The site is read-only and has one theme; the local client/status page have separate appearance controls. Browser checks cover command entry, selection and narrow layouts; a real keyboard, screen reader, physical phone, self-hosted font and animated diagrams remain unverified or unfinished. See docs/website.md.

On the ps3recomp side (upstream's work):
- **Sockets:** real host sockets behind `PS3_NET_ONLINE`
  ([ps3recomp#196](https://github.com/sp00nznet/ps3recomp/pull/196), merged).
- **Rooms and leaderboards:** Matching2, Score, Lookup and Avc2 over psnr
  ([ps3recomp#200](https://github.com/sp00nznet/ps3recomp/pull/200), merged on 2026-10-07).
- **First online match:** Simpsons Arcade, two instances on one machine, lobby
  to Stage 1 in sync, and later across two machines, with either player behind a NAT
  ([ps3recomp#202](https://github.com/sp00nznet/ps3recomp/pull/202)).

[Sign-in passes](docs/features.md#network)
- [net-pass-relay] Optional `-require-pass relay` makes the relay carry traffic only for players holding a short-lived signed pass checked offline; off by default. No login service exists yet; a host can mint passes from its own key with `open-net pass` (unreleased). In v0.9.0.
- [net-pass-connect] Optional `-require-pass connect` makes a connection a player only after AUTH accepts a pass, with a 30 s sign-in deadline; off by default. No login service exists yet, and names are still not authenticated. In v0.9.0.
- [client-pass-auth] The C, Go and Python clients send AUTH with an opaque pass and return the server's answer. No login service and no app sign-in screen exist yet; a pass comes from the host (`open-net pass`, unreleased). In v0.9.0.

### Desktop app, trophies and friends

The initial components shipped between v0.3.0 and v0.8.0. The [client guide](docs/client-ui.md#platform-evidence) records later checks by platform.

- [client-desktop] Optional Windows/Linux client with independent Play/Host/Both workspaces, owned host start/stop,
  authenticated reopen and paired app/host archives. Ordinary gameplay and standalone hosting remain independent.
- [client-gui] Embedded local browser interface, now the default launch; advanced `tui` remains available. The
  searchable sidebar, system fonts and grouped controls need no frontend dependencies. Browser close and explicit app shutdown have
  different outcomes. The [companion guide](docs/integrations.md) covers launcher startup, switching servers and Archipelago links. LibreRemotePlay runs separately.
- [app-appearance] Browser Dark/Light/System, advanced terminal dark/light. Extra presets and terminal system-following remain.
- [app-colours] Browser custom colours: eight #rrggbb slots for Dark and for Light, a written contrast warning below
  4.5:1, Reset, and export/import as text to paste; saved in the settings file. Not in the terminal UI. First in v0.15.0.
- [app-framework] Working app-managed offline store, private title-scoped C/C++ trophy reporting and encrypted recovery.
  Real-title adapters, Sony trophy-save parsing, automatic platinum, trophy verification and remote sync are not supplied.
- [players-accounts] Portable open-net identities and explicit authenticated per-host registration. These authenticate key
  control, not gameplay names or provider ownership; restoring a profile does not restore another host's authority.
- [players-friends] Per-host mutually accepted requests, removal and blocks in the client and companion. Live presence,
  game-facing NPBasic integration and join-a-friend remain open. Game invitations use a separate protocol request.

Windows/Linux binaries are built. Linux synthetic browser/owned-host/SDK runs and Windows controller/profile/SDK/reopen
checks under Wine are separately labeled. Wine rejects the server UDP setup with WSAIoctl error 10045; those runs do
not establish native Windows hosting. Native physical Windows/ARM64 execution and real-title support remain unverified.
App installers refuse archives without `open-net-host` (before v0.7.0); paired replacements are not crash-atomic.

## Now

The current integration branch is `nightly`. Priorities are a clear route from a saved game to its server,
repeatable tests for each adapter and accurate evidence for each title. Local hosting remains optional.
The server dashboard is read-only. [Shared discovery](docs/hubs.md) remains a design proposal.

## Next

In about this order.

### Platforms
- Extend the C environment helper to cover the wider set of title IDs accepted by the protocol. Retain the existing port settings and reserved development namespace.

### Storage, off unless a host turns it on
- [store-sqlite] SQLite storage for data that one JSON file does not suit, such as player records once accounts exist.
  Leaderboards already survive a restart with the score file (`-db file:PATH`, v0.13.0).
- [store-objects] Per-player storage, off unless a host turns it on: key-value objects per player and game, with read and
  write permissions (owner only, or readable by others), in two tiers. Anonymous players (the game's unauthenticated name)
  get a small quota, kept in memory and dropped after a set time and at a restart. Signed-in players (a sign-in pass,
  see players-accounts) get a larger quota, kept across restarts, either in the server's own store (store-sqlite) or, for
  a host short on disk, on a separate storage service instead of the game and relay server. The host sets both quotas.
  Modelled on Nakama's storage engine.
- Backup and restore steps for each database that comes after the score file (store-backup).

### Running a server
- [ha-failover] Docs and examples for a standby server that takes over the address.
- The remaining UDP guardrails (payload limits and failed-token blocking); relay rate caps are in
  since v0.13.0. See [Network](docs/features.md#network).
- [ci-more] Expand native C execution beyond Linux. Windows already has MSVC compile and link checks.

### Medius profiles
- [medius-transport] Opt-in, profile-specific transport and discovery, beginning with synthetic local tests.
- [medius-lobby] Profile-specific logical sessions and lobby work, including only the synthetic local login above.
- [medius-data] A profile-specific data path, only after its requirements and authorization are evidenced.

### Apps
- Qualify more launcher versions, native desktops and game builds. The app already launches saved programs. Validate a real session separately from starting a process.
- [app-themes] Colour presets in the apps, each shipped only once its licence is credited.

### Players and rooms
- [rooms-private] Matching2 room passwords and private slots. Joining a public room by ID already works.
- [match-queue] A matchmaker queue, off unless a host turns it on: players queue with properties (mode, region, a skill
  range), and the server forms a group and creates its room. Modelled on Nakama's matchmaker.
- Game-facing friend integration, live presence, offline invitations and join-a-friend beyond the current opt-in consent lists.
- The rest of the connection check (net-checks): NAT type, whether another player can be reached, loss and whether each
  peer is up.

## Later

- [platform-xbox360] Xbox 360 recompilations (such as XenonRecomp ports): an adapter for their online calls, like the
  ps3recomp bridge. No Xbox Live service, accounts or keys.
- [platform-nintendo] Nintendo recompilations (such as N64Recomp ports): an adapter for their netplay or online calls.
  No Nintendo online service, accounts or keys.
- [players-parties] Parties: a small group that stays together across rooms and joins the matchmaker queue as one, off unless a
  host turns it on.
- [lb-scheduled] Scheduled leaderboards: boards that reset on a schedule, and tournaments with start and end times and
  join rules, off unless a host turns it on.
- [store-postgres] PostgreSQL storage for hosts who bring their own database.
- [store-mariadb] MariaDB storage for hosts who bring their own database.
- [ha-multi] Several servers behind one address, kept on the back burner until one server is not enough.
- [metrics-dashboard] A Grafana dashboard and alert rules built on the `/metrics` endpoint.
- [release-signing] Signed Windows binaries and signed checksums.
- [net-upnp] Opening a player's P2P port on their router automatically.
- [medius-multititle] Consider further Medius title/build profiles separately, with evidence for each.

## Not planned

- [ha-handover] Live room handover: rooms that survive the loss of a server.
- **A public PSN, Xbox Live or Nintendo service or directory**, or access to live Sony, Microsoft or Nintendo
  infrastructure.
- **Wallets, virtual currency or purchases** (Nakama's economy features): commerce stays out of scope.
- **Real PSN authentication and tickets**, including issuing, verifying or accepting real tickets. TicketLogin is in
  scope only for the explicitly unauthenticated synthetic local envelope described above.
- **SVO in open-net.** A synthetic companion, if needed, is a separate decision and must not proxy live services.
- **Third-party game servers:** Demonware (Guitar Hero III), GameSpy (MUA,
  Saints Row 2), EA, Quazal. Each would be its own project.
- **DNAS, publisher services, store, commerce, DRM, or real secrets.** No emulation or fake success for DNAS, and no
  dependence on real credentials, keys, tickets or other secrets.
