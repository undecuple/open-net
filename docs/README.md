# open-net documentation

An index of the pages in this folder and the READMEs in the other folders, grouped by what you want to do. open-net has
no account of its own. Players and operators choose which servers to use; the project runs one public server,
[open-net official](https://open-net.undecuple.com/). The [project README](../README.md) has the overview.

[How hubs could work](hubs.md) describes the proposed discovery network and the parts that already work.

## Where to start

| You want to | Read first | Then |
|---|---|---|
| Play on a server | [Desktop app](../app/README.md) | [Connecting players](connecting.md) if you cannot connect |
| Test your game's online play on one PC | [The development server](dev-server.md) (`open-net dev`, no settings) | The [pair kit](pair-kit.md) |
| Run a server for friends | [Running the server](running.md) | [Connecting players](connecting.md) |
| Run a server open to the internet | [Running a server that the internet can reach](public-server.md) | [Operating a public server](operating.md) |
| Add online play to a ps3recomp port | [Add open-net to a ps3recomp port](recomp-quickstart.md) (one page) | [Integrating](integrating.md#acceptance-checks-before-claiming-a-title-works) for the checks before you call it working |
| Add online play to another port | [Integrating](integrating.md) (choose a path), then [Write your own runtime adapter](runtime-adapter.md) | The [SDK guide](sdk-guide.md) as a reference, chapter by chapter |
| See what open-net gives your toolkit (ps3recomp, N64Recomp, Xbox 360, PC) | The start guide for it: [ps3recomp](guides/ps3recomp.md), [N64Recomp](guides/n64recomp.md), [Xbox 360](guides/xbox360.md), [PC ports](guides/pc-ports.md) | [Features](features.md) for the status of each part |
| Write a client in another language | [Protocol guide](api.md) | [Protocol specification](protocol.md) |
| Change open-net itself | [Developer guide](developers.md) (set up in 10 minutes) | [Code map](code-map.md) to find the code |

Words such as title, online ID, room, push, PROBE, PUNCH, relay and pass are explained in the
[SDK guide's glossary](sdk-guide.md#18-glossary).

## Play and connect

- [RecompLauncher and Archipelago](integrations.md) covers launch options, multiworld clients and achievement ownership.
- [Connecting players](connecting.md): the ways players can reach a server (one LAN, port forward, public address, VPN, reverse proxy).
- [Servers you can try](servers.md) lists addresses that operators share for players to add by hand.
- [open-net and the alternatives](alternatives.md): RPCN, VPN overlays, Steam, game backends, streaming, rollback and
  emulator netplay: when each is the better choice, and where it works alongside open-net.
- [Optional desktop client](client-ui.md): run `open-net-app` to open the Windows/Linux client in its own window when `open-net-window` is installed beside it, otherwise in your browser.
- [Desktop app](../app/README.md): the optional app for Play, Host or Both, local trophies and authenticated friends.
- [Design note: a library-style desktop client layout](app-layout-design.md): the sidebar is built. The later steps are proposals.
- [Features](features.md): what open-net does today and what is planned, with the evidence for each row.
- [Renamed from re-psn](renamed.md): the old names that still work after the rename, and until when.

## Host a server

- [Running the server](running.md): how to build and run it, its flags and environment variables, ports, logging and state.
- [Installing with the scripts](installing.md): two optional scripts that install the server, or with `--app` / `-App` the desktop app, from a GitHub release.
- [Running in a container](../docker/README.md): build the image and run it with Docker or Podman.
- [Deployment examples](../deploy/README.md): a settings file, a systemd unit, and Traefik, nginx, HAProxy and Caddy configs.
- [Running a server that the internet can reach](public-server.md): recommended settings for a server open to the internet.
- [Docker Compose for a public server](public-compose.md): the compose file for a server open to the internet, and why each setting is there.
- [Health checks and restarts](restarts.md): the health endpoint and shutdown behavior.
- [UDP rate limits and drop counters](udp-guardrails.md): the packet allowance per UDP source and its counters.
- [The xlive listener](xlive.md): an optional listener for Xbox 360 recomps that use the xlive session protocol, and how it maps onto rooms.
- [fail2ban for the status page](fail2ban.md): an optional example that blocks sources of refused status-page tokens.
- [Running open-net beside a title's own server](side-service.md): using open-net as a side service for the platform layer.

## Add online play to a port

Start guides, one page per toolkit: what open-net gives it today, five steps to two players in a room, and where to ask.

- [Start guide: ps3recomp ports](guides/ps3recomp.md): the NP bridge already in ps3recomp, `open-net dev` and two instances.
- [Start guide: N64Recomp ports](guides/n64recomp.md): no adapter yet; the lockstep kit on the pair kit in the port's own code.
- [Start guide: Xbox 360 recompilations](guides/xbox360.md): no adapter yet; the kits in the port's own code, or session discovery through the xlive listener.
- [Start guide: PC ports](guides/pc-ports.md): hand decompilations, other recompilers and PC games: which kit to use, `open-net dev` and the `PSNR_` lines.

The pages for every kind of port:

- [Add open-net to a ps3recomp port](recomp-quickstart.md): the one-page start for a ps3recomp port: launcher settings, the title's ID, two local instances, what the bridge maps and its limits.
- [The development server](dev-server.md): `open-net dev`, a one-command local server with no settings or token for testing a game twice on one PC, and the reserved `DEVL` development titles.
- [A server for your CI](ci-action.md): a GitHub Action that starts a pinned, checksum-checked open-net release on loopback for a port's CI job (Linux runners), with a complete example workflow.
- [Requesting a title](title-requests.md): what compatibility means here and what to send to ask for a game to be checked.
- [Integrating open-net into a recompiled game](integrating.md): choose an integration path for your port.
- [The pair kit](pair-kit.md): two players in a few calls on top of the C client: a room code, UDP punching with relay fallback, a build check and datagrams that hide the path.
- [The lockstep kit](lockstep-kit.md): delay-based lockstep on top of the pair kit: input exchange with an automatic delay, resends, a state hash check that reports the first desync, and a status for a status line; shaped for rollback later.
- [The room kit](room-kit.md): the pair kit for up to 8 players: a link to every member (punching with relay fallback, a build check, round trips), events for members joining and leaving, and datagrams to one member or all.
- [Write your own runtime adapter](runtime-adapter.md): for a port without ps3recomp's NP modules: the worker thread, queues, connecting, mapping, errors, peer transport and shutdown, with a tested example.
- [Client quick start](sdk.md): build the C client with make or CMake, or use the single-file Python client.
- [SDK guide (C client)](sdk-guide.md): a detailed, code-first guide to the C client, the Python client and the local trophy SDK: connection, rooms, pushes, scores, NAT traversal, the relay, testing and a checklist.
- [Protocol guide](api.md): how game clients talk to the server over TCP, message by message, with advice.
- [Protocol specification](protocol.md): the reference for writing a second client or server: byte layouts, state machine, error codes, limits.
- [App framework API](app-framework-api.md): the Go package for an app-owned trophy store, identities and friends.
- [Desktop profiles, trophies and authenticated friends](app-framework.md): how the desktop app uses that framework.
- [Admin API](admin-api.md): an experimental second HTTP listener that reads the server's state, with optional kick and ban actions behind a separate write token.
- [Medius scope and candidate profile](medius-scope.md): a scope and evidence record, not an implementation.
- [Design note: storing invites for players who are offline](invite-storage-design.md): a design only, nothing is built.
- [Design note: clans](clans-design.md): a design only, nothing is built.
- [Design note: per-player storage](tus-design.md): a design only, nothing is built.
- [Design note: friends and presence](friends-presence-design.md): a design only, nothing is built.

## Change open-net itself

- [Developer guide](developers.md): set up a checkout, add a feature, regenerate files and send a pull request.
- [Architecture](architecture.md): the server, the C client, the relay and how the parts fit.
- [Code map](code-map.md): where things live: the layers and modules of the server, clients, app, site and CI, the main flows, entry points and which test runs where.
- [AGENTS.md](../AGENTS.md): the short version of the contributor rules and commands, with an index of where to start for each kind of change.

## Operate

- [Operating a public server](operating.md) covers room watching, moderation, logs and restarts.
- [Running the server](running.md): the flags, ports and firewall rules.
- [Admin API](admin-api.md): read the server's state from another machine, and optionally kick or ban players.
- [Health checks and restarts](restarts.md): supervising the server process.

## Maintain

- [Local documentation index](docs-index.md) searches C symbols, guide headings and features offline.
- [Releasing](releasing.md): how a maintainer cuts a pre-release and what is checked on the way.
- [Local loopback checks](testing.md): run the native C client and Go app client against temporary servers.
- [NAT lab](../lab/README.md): reproduces players behind NAT routers in Docker, on one machine.
- [Project website and terminal view](website.md): how the project website presents the same documentation.

## Reference

- [Protocol](api.md): the game protocol, message by message.
- [Features](features.md): the full list of features and their status.
- [Medius scope and candidate profile](medius-scope.md): the candidate titles and what is recorded about each.
