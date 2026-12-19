# open-net and the alternatives

"Why wouldn't I just use something that already exists?" is a fair question, and often the answer is that you should. This
page names the options players, hosts and port developers usually bring up, says when each one is the better choice, and says
what open-net does differently or where the two work together.

The facts about other projects come from their own pages, linked under [Sources](#sources), checked on 2026-12-18. They can
change after that date; their own pages win. Nothing here is an endorsement, and no project on this page is affiliated with
open-net.

## Contents

- [What open-net is for](#what-open-net-is-for)
- [In one table](#in-one-table)
- [RPCN](#rpcn)
- [Virtual LANs and VPN overlays](#virtual-lans-and-vpn-overlays)
- [Port forwarding and direct IP](#port-forwarding-and-direct-ip)
- [Steamworks](#steamworks)
- [Streaming the game: Remote Play Together and Parsec](#streaming-the-game-remote-play-together-and-parsec)
- [Game backends: Nakama, Epic Online Services and PlayFab](#game-backends-nakama-epic-online-services-and-playfab)
- [Rollback libraries: GGPO](#rollback-libraries-ggpo)
- [Emulator netplay: Dolphin and RetroArch](#emulator-netplay-dolphin-and-retroarch)
- [Sources](#sources)

## What open-net is for

open-net lets a community host several compatible game ports together. The services available to a game depend on
its adapter. The [xlive listener](xlive.md) handles session discovery. The main protocol exposes the following
features, each tracked in the [feature list](features.md).

- **Rooms:** create, search, join and leave, room and member data, and invite-only rooms with a code, modelled on the PS3's
  sceNpMatching2 calls.
- **Leaderboards:** best or latest scores, depending on the board, in memory or in a file.
- **Connecting players:** address probes and hole punching, an optional relay (`-relay`, off by default) for players who cannot
  reach each other, and LAN discovery.
- **No account of its own:** the game protocol needs no signup. A host may require a sign-in pass, but no login service exists
  yet ([SECURITY.md](../SECURITY.md)).
- **Small and open:** one server binary using only Go's standard library, AGPL-3.0-or-later; the client is MIT.

A game needs an integration before it can use open-net. Each runtime implements its own gameplay protocol.
The [lockstep kit](lockstep-kit.md) uses input delay. Players in ordinary rooms can receive peer addresses
even when game traffic uses a relay. Read [Security and privacy](../README.md#security-and-privacy) before hosting.

## In one table

| Option | It is the better choice when | open-net's part |
|---|---|---|
| [RPCN](#rpcn) | you play PS3 games in the RPCS3 emulator | none: open-net serves recompiled ports, not RPCS3 |
| [Virtual LAN or VPN overlay](#virtual-lans-and-vpn-overlays) | the game has LAN or direct-IP play and everyone can join one network | works alongside: run open-net on that network |
| [Port forwarding, direct IP](#port-forwarding-and-direct-ip) | the game lets players type an address and the host can forward ports | works alongside: the open-net host forwards one port pair |
| [Steamworks](#steamworks) | you ship a game on Steam | open-net needs no store release and no Steam account; Steam's relay hides addresses, open-net does not |
| [Remote Play Together, Parsec](#streaming-the-game-remote-play-together-and-parsec), [LibreRemotePlay](#libreremoteplay-for-local-co-op) | the game has local multiplayer and only the host owns it | different: each open-net player runs their own copy |
| [Nakama, EOS, PlayFab](#game-backends-nakama-epic-online-services-and-playfab) | you write a new game and want a full backend | open-net offers a smaller self-hosted set of multiplayer services for game ports |
| [GGPO](#rollback-libraries-ggpo) | a game needs rollback netcode | works alongside: GGPO times inputs, open-net finds the other players |
| [Dolphin or RetroArch netplay](#emulator-netplay-dolphin-and-retroarch) | you play those systems in those emulators | different layer: open-net serves a port's own online mode |

## RPCN

**What it is.** RPCN is the online service of RPCS3, the PS3 emulator: a server, written in Rust and licensed AGPL-3.0, that
gives games running in RPCS3 rooms for matchmaking, scoreboards and title user storage (cloud saves); its source also handles
friends and trophies. RPCS3 signs in to it with an account (a name, a password and a token) and points at the official server
by default. The emulator keeps a list of servers, and the server's source, settings file and container files are public, so
others can run one. Its README says it does not work with real PS3 consoles.

**When it is the better choice.** If you play a PS3 game in RPCS3, use RPCN. It covers far more of the PS3's online services
than open-net, for the games RPCS3 runs.

**What open-net does differently.** open-net does not plug into RPCS3. It is for statically recompiled ports, which run as
native programs without an emulator, and whose online code talks to open-net's own protocol through the C client. Its game
protocol needs no account.

## Virtual LANs and VPN overlays

**What they are.** Tools that put friends' computers on one private network over the internet:
[Tailscale](https://tailscale.com/docs/how-to/quickstart) (WireGuard, signed in through an identity provider),
[ZeroTier](https://docs.zerotier.com/start/) (a network ID, members authorised in ZeroTier Central),
[Radmin VPN](https://www.radmin-vpn.com/) (free, Windows only) and [LogMeIn Hamachi](https://vpn.net/) (a hosted VPN for
Windows, macOS and Linux). [XLink Kai](https://www.teamxlink.co.uk/wiki/RPCS3_XLink_Kai_Setup) tunnels console LAN play,
with experimental, Windows-only support for RPCS3.

**When they are the better choice.** If the game already has LAN or direct-IP play, and your friends already share a Tailscale
network (or will all install the same overlay), use that. No server is needed.

**What open-net adds.** An overlay gives each player an address, not rooms, a room search or leaderboards. A recompiled port
whose online mode asks the platform for rooms and scores still needs a server to answer those calls, and open-net is that
server. The two combine: run open-net on the overlay and give players the host's overlay address; the relay is not needed
there. [Connecting players](connecting.md#tailscale) has the steps; open-net has not been tested over a real overlay yet.

## Port forwarding and direct IP

**What it is.** The host forwards a port on their router and the others type the host's public address into the game.

**When it is the better choice.** For a game with a direct-IP mode, when the host can forward ports, that is all you need.

**What open-net adds.** The online modes open-net serves find other players through the platform's matching calls
(sceNpMatching2 rooms) rather than a typed address, so they need a server to answer. open-net uses forwarding too: the
host forwards TCP and UDP 36100 to the server, and players behind routers are connected by hole punching or, if the host turns it
on, the relay ([Connecting players](connecting.md#ways-to-connect)).

## Steamworks

**What it is.** Valve's services for games on Steam. Lobbies live on Steam's back end, and every member is authenticated with
Steam; they can be searched by their data and carry chat, but carry no game traffic. Steam Networking connects small
groups peer to peer, and Steam Datagram Relay carries game traffic over Valve's network so that IP addresses are never
revealed. Steam Datagram Relay is only for games distributed on Steam. The open-source GameNetworkingSockets library
(BSD-3-Clause) has the peer-to-peer part with NAT traversal, but not access to the relay network.

**When it is the better choice.** If you ship a game on Steam, use Steamworks: its lobbies, relay and address hiding are
built for that.

**What open-net does differently.** It needs no store release, no Steam account and no developer agreement, which suits fan
ports built from a game the player owns. It runs on a machine you choose. It does not hide addresses: room members learn each
other's IP address and P2P port. A relay-only room that keeps them hidden is planned, not built
([features list](features.md#rooms-and-matchmaking)).

## Streaming the game: Remote Play Together and Parsec

If the game supports split-screen or couch co-op, one player can run the game while friends watch and send
controller input. [Steam Remote Play Together](https://store.steampowered.com/remoteplay) and
[Parsec](https://parsec.app/) are two options. With native online play, each player runs a compatible build
and the game can use open-net for rooms, scores and connections.

### LibreRemotePlay for local co-op

[LibreRemotePlay](https://github.com/PiterWeb/LibreRemotePlay) is an experimental open-source option for
Windows and Linux hosts. Guests can use a browser. The host can start the port from RecompLauncher, then
share the game through LibreRemotePlay. Check the [current release](https://github.com/PiterWeb/LibreRemotePlay/releases/latest)
and [host requirements](https://github.com/PiterWeb/LibreRemotePlay/blob/main/docs/LINUX.md)
before inviting a friend. Test that the game sees two independent controllers.

**Keep invitations private.** Share only the intended game window, grant only the input access needed and
stop sharing after the session. Keep connection codes out of public room names, status feeds and logs.

**The stream has its own network path.** LibreRemotePlay uses WebRTC for media and controls.
A direct connection can reveal a peer's IP address. An open-net relay-only room cannot enforce privacy
on this separate connection. Configuring a TURN server alone does not guarantee relay-only transport.
See [WebRTC IP address handling](https://www.rfc-editor.org/rfc/rfc8828) and
[WebRTC transport policy](https://www.w3.org/TR/webrtc/#dom-rtcicetransportpolicy).

open-net does not start LibreRemotePlay, handle its invitations or carry the stream. No open-net server is
needed for a local co-op session. If the game has no local multiplayer, screen sharing alone cannot add it.

## Game backends: Nakama, Epic Online Services and PlayFab

**What they are.**

- [Nakama](https://heroiclabs.com/docs/nakama/getting-started/) by Heroic Labs: an open-source backend (Apache-2.0) with
  accounts, friends, storage, a matchmaker, leaderboards and real-time multiplayer, and server code in Lua, TypeScript or Go.
  You run it yourself with CockroachDB or a PostgreSQL-compatible database, or use Heroic Cloud.
- [Epic Online Services](https://onlineservices.epicgames.com/licensing): Epic's hosted services (matchmaking, lobbies,
  sessions, peer-to-peer networking, friends and presence, leaderboards, storage, voice, anti-cheat) for any engine and store,
  without royalty or hosting fees; it is for video games only. A developer sets up the game in Epic's Developer Portal
  with an Epic Games account.
- [PlayFab](https://learn.microsoft.com/en-us/gaming/playfab/multiplayer/): Microsoft's hosted backend on Azure, with lobbies,
  matchmaking, hosted game servers and Party (networking with Azure relays or direct peer to peer, and voice and text chat).
  Use is billed by usage meters.

**When they are the better choice.** If you are writing a new game, or a port that will be released, and you want accounts,
storage, chat or hosted servers, one of these does far more than open-net.

**What open-net does differently.** It is much smaller: one binary, no database to run, no developer account or portal, and
nothing hosted by a company. Its protocol follows the PS3 calls that recompiled games already make (sceNpMatching2 rooms,
sceNpScore boards), so ps3recomp's NP modules map onto it without the game being rewritten for another backend. A few Nakama
features (a matchmaker queue, parties, scheduled leaderboards, per-player storage) are on open-net's
[roadmap](../ROADMAP.md), modelled on Nakama's.

## Rollback libraries: GGPO

**What it is.** [GGPO](https://github.com/pond3r/ggpo) is an MIT-licensed SDK for rollback networking: it predicts the other
player's input and runs ahead, then corrects. Its README does not cover matchmaking, lobbies or NAT traversal; the game gives it
the other player's address.

**When it is the better choice.** For a fighting game or another game that needs rollback, GGPO (or a library like it) is the
part that makes play feel local. open-net does not do rollback.

**Together.** They are different layers. A port can use GGPO for its frames and open-net to find the other player in a room and
learn an address that works. This combination has not been tried here. open-net's own [lockstep kit](lockstep-kit.md) is
delay-based; its API is shaped like GGPO's so rollback can be added later.

## Emulator netplay: Dolphin and RetroArch

**What it is.** [Dolphin](https://dolphin-emu.org/docs/guides/netplay-guide/) (GameCube and Wii) and
[RetroArch](https://docs.libretro.com/guides/netplay-getting-started/) synchronise players' inputs across copies of the same
emulator: every player needs the same game (and, in Dolphin, the same emulator version). Dolphin's netplay is lockstep
with an input buffer, and a traversal server hands out host codes so that, on many routers, hosting needs no port forward.
RetroArch's netplay rewinds and replays with savestates, lists rooms in a public lobby and has a relay server option.

**When it is the better choice.** If you play those systems in those emulators, use their netplay. It turns local
multiplayer into online play without any change to the game.

**What open-net does differently.** It works at the level of a game's own online mode, for recompiled ports that run without an
emulator: the port's online calls go to an open-net server, and the players' copies are not kept in step by open-net.

## Sources

Each page was read on 2026-12-18.

| Option | Sources |
|---|---|
| RPCN | [RipleyTom/rpcn](https://github.com/RipleyTom/rpcn) (README, `rpcn.cfg`, licence, `src/server/client/`); RPCS3's [rpcn_config.h](https://github.com/RPCS3/rpcs3/blob/master/rpcs3/Emu/NP/rpcn_config.h) (account fields, default server, server list); [RPCS3's RPCN page](https://rpcs3.net/rpcn) for players |
| Tailscale | <https://tailscale.com/docs/how-to/quickstart> |
| ZeroTier | <https://docs.zerotier.com/start/> |
| Radmin VPN | <https://www.radmin-vpn.com/> |
| LogMeIn Hamachi | <https://vpn.net/> |
| XLink Kai | <https://www.teamxlink.co.uk/wiki/RPCS3_XLink_Kai_Setup> |
| Steamworks | [Multiplayer](https://partner.steamgames.com/doc/features/multiplayer), [Matchmaking and lobbies](https://partner.steamgames.com/doc/features/multiplayer/matchmaking), [Steam Datagram Relay](https://partner.steamgames.com/doc/features/multiplayer/steamdatagramrelay), [GameNetworkingSockets](https://github.com/ValveSoftware/GameNetworkingSockets) |
| Remote Play Together | <https://store.steampowered.com/remoteplay> |
| Parsec | <https://parsec.app/> |
| LibreRemotePlay | [Project and supported devices](https://github.com/PiterWeb/LibreRemotePlay), [releases](https://github.com/PiterWeb/LibreRemotePlay/releases) |
| Nakama | [Getting started](https://heroiclabs.com/docs/nakama/getting-started/), [heroiclabs/nakama](https://github.com/heroiclabs/nakama) (licence, database) |
| Epic Online Services | [Licensing](https://onlineservices.epicgames.com/licensing), [Epic Online Services](https://onlineservices.epicgames.com/) |
| PlayFab | [Multiplayer](https://learn.microsoft.com/en-us/gaming/playfab/multiplayer/), [Party](https://learn.microsoft.com/en-us/gaming/playfab/multiplayer/networking/) |
| GGPO | <https://github.com/pond3r/ggpo> |
| Dolphin | <https://dolphin-emu.org/docs/guides/netplay-guide/> |
| RetroArch | [Getting started](https://docs.libretro.com/guides/netplay-getting-started/), [Netplay internals](https://docs.libretro.com/development/retroarch/netplay/) |

The RPCN facts above come from RPCN's and RPCS3's source code.
