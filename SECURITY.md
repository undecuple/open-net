# Security

open-net handles player data: online IDs, and each player's IP address and P2P
port. It hands that data to the other players in the same room, because they
need it to connect to each other. Anyone who joins your room learns your
address, the same as on real PSN P2P.

## What to know before you run it

- **Game identity is unverified by default.** HELLO alone lets players choose a name. Keep the game
  port on a trusted network. A host with a separate issuer can require [sign-in passes](docs/running.md#flags)
  with `-require-pass connect` for play and `-require-pass relay` for relay use, or `connect,relay` for both.
  open-net supplies no login service. The separate [xlive listener](docs/xlive.md#safety) has no pass check.
- **Traffic is unencrypted.** A pass, invitation, compatibility key or peer key does not secure the transport.
  Use a trusted private network for game traffic. Keep passes and room codes out of screenshots and logs.
- **The status page** is off by default. It shows public-room members and leaderboard leaders.
  Keep it on `127.0.0.1:36101`. From v0.18.0 the server requires a token for a non-loopback bind, including
  inside a bridged container. Use a private connection or TLS proxy to protect the token in transit.
  Older builds may only warn. Set `OPEN_NET_HTTP_TOKEN` before upgrading.
- **Public rooms** (`-public-rooms`, off by default) make `/api/rooms` answer without the token, even when
  `-http-token` is set: anyone who can reach the status listener sees the server version, the connected-client count
  and the online ID of every member of a public room. The server logs a warning at start when the listener is reachable
  from elsewhere. Leave it off unless you mean to publish those names.
- **The relay** (`-relay`, off by default) carries traffic between players
  in the same room. It can't tell what the traffic is, but it does see how
  much there is and between whom, and it uses the host's bandwidth.
- **The admin write token** (`-admin-write-token-file`, off by default) is not only for actions. With it,
  `GET /admin/v1/connections` returns every signed-in player's IP address, online ID and verified pass subject, more
  than the status page shows, and `GET /admin/v1/bans` returns the banned addresses and sign-in IDs. Guard it like a
  password and do not share it with someone you would not show those addresses to
  ([docs/admin-api.md](docs/admin-api.md#what-an-operator-can-see)).
- **Server storage.** Protect the optional log (`-log-file`), ban list with expiry (`-admin-ban-file`)
  and persistent leaderboard (`-db file:PATH`), including backups. Scores can include online IDs, comments
  and timestamps. The server also writes a small runtime pidfile about the process (its ID, program path and listen
  address, and on Linux its start time) in the per-user runtime directory, or a private folder under the temporary
  directory when there is none. See [runtime metadata](docs/running.md#stopping-and-replacing). The optional desktop
  [profile framework](docs/app-framework.md) separately stores a private signing seed, local trophy reports and
  cached friend snapshots. Its opt-in social companion persists registrations, revocations and friend/block edges.
  Protect those directories and encrypted recovery backups. They do not authenticate game-protocol names.
- **The desktop app can start programs.** Its Play button starts the program you set for a game, so the app's local
  session token is guarded like a password: it reaches only the app's page through a one-use launch link and is
  accepted only from the app's own loopback origin. When `open-net-window` started the app, every action also needs a
  window key that only that window holds, so a copied token cannot start a program; an app started in a browser keeps
  the token-only rules. Details: [docs/client-ui.md](docs/client-ui.md#window-key).
- **Names on shared networks.** Under default sign-in settings, players who connect from the same public address (carrier-grade NAT, a
  household NAT, or a TCP proxy used without `-proxy-protocol`) can take over each other's online IDs: a HELLO with a name
  another connection holds from that address makes the server close the old connection and accept the new one
  ([docs/api.md](docs/api.md), HELLO). Behind such a proxy, `-max-conns-per-addr` counts every player together, so the
  limit applies to the whole server ([docs/running.md](docs/running.md#behind-a-reverse-proxy)).

## What open-net changes

See [docs/running.md](docs/running.md) for the flags.

- Room blobs are capped at 4096 bytes, a room holds at most 16 members, a player can be in 8 rooms at once, one address
  can hold 32 connections, the server holds at most 4096 connections in all, and a connection that sends more than 200
  requests a second is closed (`-max-room-members`, `-max-player-rooms`, `-max-conns-per-addr`, `-max-conns`,
  `-max-req-rate`; 0 turns a limit off, except the room size, which is 2 to 255).
- UDP admission defaults to 1000 packets/second per source IP with the same burst, shared by valid and invalid probes
  and relay datagrams. A bounded table holds at most 4096 sources and expires idle entries. Players behind one NAT
  share the allowance; `-max-udp-rate 0` disables it. Aggregate drop counters add no source labels. This does not
  bound relay bytes or protect a saturated network link; see [UDP guardrails](docs/udp-guardrails.md). A relay
  stream (TCP) is closed after `-relay-idle` seconds (default 600) with no bytes either way, and a write that a peer does
  not read is dropped after 30 seconds. Relay bytes are capped by `-relay-rate` (each stream direction and each player's
  relayed datagrams, 1 MiB/s by default), `-relay-rate-room` (per room) and `-relay-rate-total` (the whole relay). The last two limits default to off.
- `-http-token` protects the status page, `/api/stats`, `/metrics` (with `-metrics`) and `/healthz`. Only `-public-rooms` enables `/api/rooms` and that feed is public.
- A UDP probe or relayed datagram must come from the player's TCP address, so a stolen token or a forged source can't
  point other players' traffic at a third party. It can't stop someone who sends from the player's own address, and it
  refuses players whose UDP leaves from another address; `-udp-any-source` turns it off. See [docs/running.md](docs/running.md#udp-source-address).

## Reporting a vulnerability

> [!IMPORTANT]
> To report a vulnerability, use "Report a vulnerability" under this repository's Security tab (a private advisory).
> Please don't use a public issue.

A problem that is also in sp00nznet/psnr should be reported there as well.
