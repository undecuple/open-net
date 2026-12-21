# Architecture

One open-net server can serve several game ports. An adapter maps the calls a game makes to services the server offers.
On the main protocol, a port uses the client library or a compatible implementation for rooms, leaderboards and peer
addresses. A supported game may use direct or relayed traffic. The optional [xlive listener](xlive.md) handles
session discovery only. The [hub proposal](hubs.md) describes how independent communities could share listings.

## Contents

- [Overview](#overview)
- [The parts](#the-parts)
- [Planned title-profile-specific Medius frontend](#planned-title-profile-specific-medius-frontend)
  - [Logical sessions across service sockets](#logical-sessions-across-service-sockets)
- [Direct and relayed game traffic](#direct-and-relayed-game-traffic)
  - [A relayed connection](#a-relayed-connection)
- [Why rooms and leaderboards first](#why-rooms-and-leaderboards-first)
  - [Rooms today](#rooms-today)

## Overview

```mermaid
flowchart LR
  subgraph A["recompiled title (host A)"]
    direction TB
    ga["guest code<br/>(PS3: sceNpMatching2 / Score)"] --> ha["runtime online layer<br/>(PS3: ps3recomp HLE modules)"]
    ha --> ca["client/psnr.c"]
    sa["sys_net (host sockets)"]
  end
  subgraph B["recompiled title (host B)"]
    direction TB
    gb["guest code<br/>(PS3: sceNpMatching2 / Score)"] --> hb["runtime online layer<br/>(PS3: ps3recomp HLE modules)"]
    hb --> cb["client/psnr.c"]
    sb["sys_net (host sockets)"]
  end
  srv[("open-net server (server/)<br/>rooms, leaderboards<br/>HTTP status :36101 if -http is set")]
  ca -- "TCP 36100" --> srv
  cb -- "TCP 36100" --> srv
  sa <-. "UDP, peer to peer" .-> sb
```

The diagram shows a direct connection. The server handles rooms, leaderboards and peer addresses over TCP.
The port owns the gameplay protocol. A host can also enable [relayed streams and datagrams](#a-relayed-connection).

Behind a reverse proxy (optional, off by default; see [running.md](running.md#behind-a-reverse-proxy)), the game's TCP connection passes through
the proxy, which tells the server the player's real address with PROXY protocol. UDP is published straight to the server:

```mermaid
flowchart LR
  player["player"] -- "TCP 36100" --> proxy["reverse proxy<br/>(Traefik, nginx, HAProxy)"]
  proxy -- "TCP + PROXY protocol header<br/>(only from -trusted-proxies)" --> srv[("open-net server")]
  player -. "UDP 36100, published directly" .-> srv
  admin["status page client"] -- "HTTP" --> proxy
  proxy -- "HTTP + X-Forwarded-For<br/>(from -trusted-proxies)" --> srv
```

With `-trust-cf-connecting-ip` enabled, a valid `CF-Connecting-IP` from a trusted proxy takes priority for status-page logs.

## The parts

**`server/`** (Go, standard library only)
- Owns every room and every leaderboard.
- Runs two goroutines per connection: one reads and handles requests, one writes
  its output. Rooms and sessions share one mutex; score requests run outside it,
  under the score store's own lock.
- Handlers run under the lock and return the pushes they owe other clients.
  Those pushes are queued under the lock, in order, and written to the socket by
  each connection's own writer, so a slow peer socket never stalls another
  client's request.
- Keeps state in memory only, except the optional admin ban file and the optional score file (`-db file:PATH`) (see
  [running.md](running.md)).

**`client/`** (C: `psnr.c` and `psnr.h` for the game client, plus the separate `psnr_app.c` and `psnr_app.h` trophy SDK; a single-file Python client is in `client/python/`)
- Written in C because ps3recomp's HLE libraries are C17 and will vendor it.
- **Has no threads.** `psnr_send` returns a request id, and replies and pushes
  come out of `psnr_poll`. Receiving does not wait for new data, but sends and
  automatic heartbeat writes can wait for socket writability. See the
  [integration guide](integrating.md#own-the-client-and-every-returned-message) for owner/callback scheduling.
- The design follows how ps3recomp already delivers asynchronous events. For
  example, `cellSysutilCheckCallback` drains a queue on the guest thread that
  calls it. An NP module sends when the title starts a request, and drains
  `psnr_poll` from the title's own poll or callback call, so the title's
  callbacks run on the thread it expects. A background reader thread would
  need a second queue and a lock to get to the same place.

## Planned title-profile-specific Medius frontend

This is a future boundary, not an implemented service. The existing psnr frontend and its C client keep their present
behavior. A separate, explicitly enabled Medius-compatible frontend would handle framing, profile and service state,
then translate only evidenced operations into domain operations. The domain boundary would own session, membership and
authorization invariants rather than exposing psnr handlers as a presumed Medius protocol. This is a design direction,
not a claim that the current server is already split into independent layers.

The server has an off-by-default `-medius` switch (with `-medius-port`, `-medius-addr` and, for a wildcard address, `-medius-allow-wide`). It only opens a listener that closes every connection; no Medius protocol is implemented. See [Medius scope and profile](medius-scope.md).

Profiles are selected explicitly for a particular title and build; the frontend is off by default. Unknown or
unsupported profiles, versions, application IDs and messages must cause explicit failure, not a generic success or
fallback. If a wire field's layout is unknown, it cannot be claimed as validated. The only allowed TicketLogin is the
unauthenticated synthetic local envelope in the [scope](../ROADMAP.md#scope); it cannot establish a PSN identity or
entitlement. SVO is not part of open-net and would require a separate companion decision.

### Logical sessions across service sockets

A future Medius logical session may span discovery, session/login and lobby sockets, and possibly a data connection.
The sockets have distinct service roles and states; a socket is not itself a player identity or a complete session.
Any cross-socket association needs profile and application isolation, bounded lifetimes and resources, scoped
authorization, and explicit transfer, replay and cleanup rules. Local or private addressing is not authentication.
The actual service order and transfer rules remain unknown.

Medius worlds, parties and memberships are not assumed to be equivalent to psnr rooms. No reuse of psnr NAT traversal,
relay or a DME data path is promised: the required data plane and its authorization must first be established for the
profile. The [Medius scope and profile](medius-scope.md) separates source observations from assumptions and unknowns.

## Direct and relayed game traffic

With the main protocol a member learns peer addresses and advertised ports through the room.
A port can use its own sockets or start with the [pair kit](pair-kit.md) for two players or the
[room kit](room-kit.md) for up to 16. The [lockstep kit](lockstep-kit.md) adds input synchronization
for two deterministic simulations. The xlive listener is separate and handles session discovery only.

A UDP probe tells the server the observed endpoint. Both players try to establish a direct path from
their game sockets. A probe alone cannot tell whether the other player can reach that endpoint. NATs
that choose a different mapping per destination can prevent a direct connection.

With `-relay` enabled the server can forward UDP datagrams and TCP streams for eligible peers in the
same room. A port must implement that path. `-relay-force` directs streams through the relay for testing.
Budget for the extra hop and bandwidth, including [per-room and aggregate limits](running.md#flags).
Without a usable direct path or relay, players need a different network arrangement such as a shared VPN.
See [connection evidence](connecting.md) for what has been tested.

### A relayed connection

The example: the host runs open-net with `-relay` on a VPS with a public address. Players A and B are in different homes, each behind a router, and B's
router gives each destination a different public port, so the direct test fails (the [NAT lab](../lab/README.md)'s `symmetric` scenario). The control connection (rooms, leaderboards) always goes to the VPS. A direct path is tried first; when it fails, game
datagrams and streams are carried by the VPS, which costs the VPS's bandwidth.

```mermaid
flowchart TB
  srv[("VPS with a public address<br/>open-net -relay, TCP + UDP 36100")]
  subgraph homeA["home A"]
    a["player A<br/>title + client/psnr.c"] --- ra["router"]
  end
  subgraph homeB["home B"]
    b["player B<br/>title + client/psnr.c"] --- rb["router<br/>(port varies by destination)"]
  end
  ra <-- "TCP control + UDP probes" --> srv
  rb <-- "TCP control + UDP probes" --> srv
  ra -. "direct path: blocked" .- rb
  ra == "game traffic relayed: UDP datagrams, TCP stream legs" ==> srv
  srv == "carried on to B" ==> rb
```

How a relayed stream is set up (a player behind a router cannot accept an incoming connection, so both sides connect out to the VPS):

```mermaid
sequenceDiagram
  participant A as player A
  participant S as open-net -relay (VPS)
  participant B as player B (behind NAT)
  S->>A: ROUTE: streams to B go through the relay
  A->>S: new TCP connection: STREAM_CONNECT (to B, vport)
  S->>B: STREAM_OFFER (stream id) on B's control connection
  B->>S: new TCP connection: STREAM_ACCEPT (stream id)
  S-->>A: STREAM_READY
  S-->>B: STREAM_READY
  A->>S: stream bytes
  S->>B: the same bytes, no framing, copied until either side closes
```

Both players must share a room, and B has 10 seconds to accept. If A hangs up before B has accepted, the server drops the stream
at once and B's later STREAM_ACCEPT is answered with ERROR 2 (not found); bytes A sends before STREAM_READY are kept and delivered to B
first, up to 64 KB.

## Why rooms and leaderboards first

These are the two services that show up across the recompiled library:

- **Rooms:** sceNpMatching2 is the multiplayer path for Simpsons Arcade, You
  Don't Know Jack, and the Sonic/Gunstar Genesis hub.
- **Leaderboards:** sceNpScore is used by about twelve surveyed titles,
  including Crazy Taxi.

Titles whose online play ran on their own servers need a stand-in for that
server, not for PSN; these publisher servers are outside this project's scope:

| Server | Titles |
|---|---|
| Demonware | Guitar Hero III |
| GameSpy | Marvel Ultimate Alliance, Saints Row 2 |
| EA | Orange Box, Trivial Pursuit |

Some titles also use Medius or DNAS. Only the narrow, opt-in Medius profiles described above are in scope; DNAS remains
excluded. A title that requires DNAS, a real PSN ticket, a publisher service or a real secret cannot be supported under
this scope.

The psnr protocol is modelled on the SDK's concepts, not its structs:

- Matching2 bin attributes travel as opaque `external`/`internal` blobs.
- Error codes are the server's own. The client maps them to whatever SDK error
  the title expects.
- The server never needs an SDK header, and a change in how one title packs its
  room data doesn't touch it.

### Rooms today

A player can create a room for their title after a successful HELLO, plus AUTH if connect passes are required. The
creator becomes its owner. Players of that title can join a public room by ID if there is space. The owner can
switch the room to invite-only, which removes it from search and requires an invite code for new members.

Any member can leave. Disconnecting removes that connection from all its rooms. If the owner departs, the longest-standing
remaining member takes over. The last departure deletes the room and frees its code. Rooms live in memory and end on restart.

The defaults are 1000 rooms across the server and eight memberships per player. The creator sets a capacity of 1–255
members, including the owner, and the server lowers it to `-max-room-members`, 16 by default (2–255): every member links to
every other, so a room's relay traffic grows with the square of its size. A larger request gets a room of the cap rather
than an error, because a Matching2 bridge passes on the game's own slot count; the reply carries the capacity the room got. Each room blob is capped at 4096 bytes, and the joined-room snapshot must fit in a
single reply of at most 65535 payload bytes. See [Rooms in the protocol](protocol.md#7-rooms) for request details.
