# Running the server

How to build and run the open-net server, its flags and environment variables, the UDP source address check, running it
behind a reverse proxy, logging, ports, firewall rules, and what state it keeps.

## Contents

- [Run it](#run-it)
- [Flags](#flags)
- [Status page appearance](#status-page-appearance)
- [UDP source address](#udp-source-address)
- [UDP rate limits and counters](udp-guardrails.md)
- [Behind a reverse proxy](#behind-a-reverse-proxy)
- [Health checks and restarts](restarts.md)
- [Settings for a server the internet can reach](public-server.md)
- [Environment variables](#environment-variables)
- [Logging](#logging)
- [Sign-in passes: keys, clocks and logs](#sign-in-passes-keys-clocks-and-logs)
- [Slow clients and event delivery](#slow-clients-and-event-delivery)
- [Ports](#ports)
- [Firewall](#firewall)
- [Storage](#storage)
- [Stopping and replacing](#stopping-and-replacing)
- [State, backup, upgrade](#state-backup-upgrade)
- [Status-page views](#status-page-views)

## Run it

```sh
cd server
go build -o open-net .      # open-net.exe on Windows
./open-net
```

```text
time=2026-09-29T02:17:35.000+00:00 level=INFO msg=started version=0.1.0 clients=[::]:36100 udp=[::]:36100 relay=false
```

To try a game on one PC, `./open-net dev` starts a throwaway server with no flags, no token and nothing written to disk; see
[the development server](dev-server.md).

With Docker (see [docker/README.md](../docker/README.md)):

```sh
docker compose -f docker/docker-compose.yml up -d
```

## Flags

Each row pairs a command-line flag with its environment variable. See
[precedence and older names](#environment-variables) when migrating an existing server.

[Listeners](#game-and-status-listeners) · [Proxies and limits](#proxies-and-connection-limits) ·
[Discovery](#discovery-and-lan-addresses) · [Admin](#admin-listener-and-moderation) ·
[Relay](#relay-and-bandwidth-limits) · [Title rules](#title-rules-and-development-builds) ·
[Sign-in](#sign-in-requirements) · [Medius](#medius-listener-limits) · [Storage and logs](#storage-logs-and-process-replacement)

| Flag | Variable | Default | What it does |
|---|---|---|---|
| `-addr` | `OPEN_NET_ADDR` | `:36100` | TCP and UDP address for game clients |
| `-tcp-addr` | `OPEN_NET_TCP_ADDR` | `-addr` | TCP address for game clients, if different |
| `-udp-addr` | `OPEN_NET_UDP_ADDR` | `-addr` | UDP address for game clients, if different |
| `-xlive` | `OPEN_NET_XLIVE` | none (off) | TCP address of the optional xlive session listener for Xbox 360 recomps, for example `:36000`; sessions count as rooms, no game traffic is carried ([docs/xlive.md](xlive.md)) |
| `-http` | `OPEN_NET_HTTP` | none (off) | Status page, `/api/stats`, `/api/rooms` (with `-public-rooms`), `/metrics` (with `-metrics`) and `/healthz` on this address, for example `127.0.0.1:36101` |
| `-http-token` | `OPEN_NET_HTTP_TOKEN` | none | Required outside loopback. Send `Authorization: Bearer` or `?token=` |
| `-http-addr-file` | `OPEN_NET_HTTP_ADDR_FILE` | none | After the `-http` listener binds, write the address it bound (`host:port`) to this file (mode 0600, written whole or not at all, removed at stop), for a program that starts the server with `-http 127.0.0.1:0`. Requires `-http`; the folder must not be writable by group or others |
| `-public-rooms` | `OPEN_NET_PUBLIC_ROOMS` | off | Serve `/api/rooms` without a token, including public-room members' online IDs. Requires `-http`. |
| `-metrics` | `OPEN_NET_METRICS` | off | Serve `/metrics` in the Prometheus text format, behind `-http-token` like `/api/stats`: aggregate counts only, no names, addresses, rooms or tokens. Requires `-http` |
| `-admin` | `OPEN_NET_ADMIN` | none (off) | **Experimental.** An admin API on its own address; needs `-admin-read-token-file`, and an address that is not loopback also needs `-admin-tls-cert` and `-admin-tls-key` ([admin-api.md](admin-api.md)) |
| `-admin-read-token-file` | `OPEN_NET_ADMIN_READ_TOKEN_FILE` | none | File holding the admin read token (at least 32 characters, mode 0600), read again on SIGHUP |
| `-admin-write-token-file` | `OPEN_NET_ADMIN_WRITE_TOKEN_FILE` | none (actions off) | Separate token file for moderation (mode 0600). Needs `-admin-ban-file`. Read again on SIGHUP. |
| `-admin-ban-file` | `OPEN_NET_ADMIN_BAN_FILE` | none | Persistent moderation ban file (mode 0600). Needs `-admin-write-token-file`. Read again on SIGHUP. |
| `-admin-tls-cert` | `OPEN_NET_ADMIN_TLS_CERT` | none | Certificate file for the admin listener (TLS 1.2 or newer) |
| `-admin-tls-key` | `OPEN_NET_ADMIN_TLS_KEY` | none | Private key file for the admin listener |
| `-max-rooms` | `OPEN_NET_MAX_ROOMS` | `1000` | Rooms across all titles |
| `-max-player-rooms` | `OPEN_NET_MAX_PLAYER_ROOMS` | `8` | Rooms one player may be in at once (0: no limit) |
| `-max-rooms-per-addr` | `OPEN_NET_MAX_ROOMS_PER_ADDR` | `32` | Open rooms the players of one address may have created; an IPv6 address counts as its /64 (0: no limit). A room counts under its creator's address until it closes, also after the creator has left it |
| `-max-room-members` | `OPEN_NET_MAX_ROOM_MEMBERS` | `16` | The largest room, 2 to 255 members including the owner; a room asked for larger gets this size |
| `-max-conns` | `OPEN_NET_MAX_CONNS` | `4096` | Open TCP connections in total, players and relay legs (0: no limit) |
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
| `-relay-idle` | `OPEN_NET_RELAY_IDLE` | `600` | With `-relay`, close a relay stream after this many seconds with no bytes in either direction (0: never) |
| `-relay-rate` | `OPEN_NET_RELAY_RATE` | `1048576` | With `-relay`, bytes per second each way through one relay stream, and through the relay from one player's datagrams; over it a stream is slowed and a datagram dropped (0: no limit) |
| `-relay-rate-total` | `OPEN_NET_RELAY_RATE_TOTAL` | `0` | With `-relay`, bytes per second through the relay in total, streams and datagrams together (0: no limit) |
| `-relay-rate-room` | `OPEN_NET_RELAY_RATE_ROOM` | `0` | Bytes per second per room across relay streams and datagrams. Zero means unlimited. |
| `-dev-titles` | `OPEN_NET_DEV_TITLES` | off | Accept development titles (`DEVL00001_00`) in HELLO, for a throwaway test server; `open-net dev` turns it on ([docs/dev-server.md](dev-server.md)) |
| `-relay-force` | `OPEN_NET_RELAY_FORCE` | off | With `-relay`, send every stream through the relay, even between players who could connect directly. For testing the relay from one network; uses the host's bandwidth |
| `-no-peer-titles` | `OPEN_NET_NO_PEER_TITLES` | none | Comma-separated communication IDs of titles that use no peer traffic. For their players the server answers no UDP probe, relays nothing and routes nothing, and HELLO_ACK says the relay is off; rooms and scores work as usual. Other titles are unaffected |
| `-title-rules` | `OPEN_NET_TITLE_RULES` | none | File of per-title rules (JSON, version 1, mode 0600, read again on SIGHUP). `peer` and `relay` false turn those off for a title (never on); `max_rooms`, `max_room_size` and `max_player_rooms` apply, never above the server's own limits (`max_room_size` never above `-max-room-members`); `max_players` is shown only, not applied. See [title rules](running.md#title-rules-and-development-builds) |
| `-pass-key-file` | `OPEN_NET_PASS_KEY_FILE` | none | File of public keys that sign-in passes are checked against (one `<kid> <base64url key>` per line, mode 0600, read again on SIGHUP); needs `-pass-issuer` and `-pass-audience`. See [Sign-in passes](api.md#sign-in-passes) |
| `-pass-issuer` | `OPEN_NET_PASS_ISSUER` | none | The issuer a pass must carry exactly (needs `-pass-key-file`) |
| `-pass-audience` | `OPEN_NET_PASS_AUDIENCE` | none | The audience a pass must carry exactly, so a pass made for another server is refused (needs `-pass-key-file`) |
| `-require-pass` | `OPEN_NET_REQUIRE_PASS` | none | What needs a pass, comma-separated: `relay` (the relay carries traffic only between players who both hold an unexpired pass with the `relay` scope) and `connect` (after HELLO nothing but AUTH, HEARTBEAT and the pass bit of GET_CAPS works until a pass with the `connect` scope is accepted; a client that never sends AUTH gets ERROR 10 and is closed after 30 s) |
| `-pass-revoked-file` | `OPEN_NET_PASS_REVOKED_FILE` | none | File of accounts to refuse, one `github:<number>` or `discord:<number>` per line; read again on SIGHUP |
| `-pass-max-conns-per-sub` | `OPEN_NET_PASS_MAX_CONNS_PER_SUB` | `2` | Connections one signed-in account may hold (0: no limit) |
| `-pass-max-unauth-conns` | `OPEN_NET_PASS_MAX_UNAUTH_CONNS` | `64` | With `-require-pass connect`: connections that have not signed in yet, in total (0: no limit); a further one is closed at once |
| `-pass-max-unauth-per-addr` | `OPEN_NET_PASS_MAX_UNAUTH_PER_ADDR` | `4` | With `-require-pass connect`: connections that have not signed in yet from one remote address (an IPv6 address counts as its /64; 0: no limit) |
| `-discover` | `OPEN_NET_DISCOVER` | off | Answer LAN discovery broadcasts on the game UDP port, from private-network senders only ([connecting.md](connecting.md#finding-a-server-on-the-lan)) |
| `-name` | `OPEN_NET_NAME` | none | Server name shown in LAN discovery: at most 24 printable ASCII bytes; shown only with `-discover` |
| `-lan-public-addr` | `OPEN_NET_LAN_PUBLIC_ADDR` | none | IPv4 address given to players outside the LAN as the address of players who connected over a private, carrier-grade NAT or link-local address; the host must forward each such player's P2P port |
| `-medius` | `OPEN_NET_MEDIUS` | off | Medius compatibility switch. **No Medius protocol is implemented** ([scope](medius-scope.md)): it opens the `-medius-port` listener, which closes every connection |
| `-medius-port` | `OPEN_NET_MEDIUS_PORT` | `10071` | TCP port of the Medius listener; a value other than the default needs `-medius` |
| `-medius-addr` | `OPEN_NET_MEDIUS_ADDR` | `127.0.0.1` | Address of the Medius listener: a loopback, private or link-local IP address, or `0.0.0.0` / `::` in a container (which also needs `-medius-allow-wide`); a value other than the default needs `-medius` |
| `-medius-allow-wide` | `OPEN_NET_MEDIUS_ALLOW_WIDE` | `false` | Confirms that the Medius listener may bind every interface (`-medius-addr 0.0.0.0` or `::`). Checked at start only; refused when this computer has an address that may be reachable from outside, including `100.64.0.0/10`, and it cannot see how a container's port is published (publish it to `127.0.0.1` or a private address only). Needs `-medius` |
| `-db` | `OPEN_NET_DB` | `off` | Score storage: `off` or `memory` (in memory only), or `file:PATH` (a JSON file at that absolute path, kept across restarts) |
| `-db-file` | `OPEN_NET_DB_FILE` | none | Read the `-db` setting from this file instead |
| `-max-scores-per-addr` | `OPEN_NET_MAX_SCORES_PER_ADDR` | `5000` | Leaderboard entries the players of one address (IPv6: its /64) may add since the start, and while set at most 64 titles they may start (0: no limit) |
| `-max-scores-per-name` | `OPEN_NET_MAX_SCORES_PER_NAME` | `2000` | Leaderboard entries one online ID may hold across all titles (0: no limit) |
| `-replace` | `OPEN_NET_REPLACE` | off | If an earlier open-net of this user holds the game port, stop it (SIGTERM) and start in its place (Linux only) |

### Game and status listeners

- `-tcp-addr`, `-udp-addr` — Give TCP or UDP its own address (a different port, or one interface). Unset, each takes `-addr`.
- `-xlive` — A TCP address for the optional xlive session listener, for Xbox 360 recomps built for the xlive protocol (`OPEN_NET_XLIVE`, for example `:36000`, the protocol's port). Its sessions count as rooms and its connections in the connection limits; it carries no game traffic and has no sign-in. See [xlive](xlive.md).
- `-http` — Status page, `/api/stats`, `/api/rooms` (with `-public-rooms`), `/metrics` (with `-metrics`) and `/healthz` on this address, for example `127.0.0.1:36101`. Unset or empty, none of them is served.
- `-http-token` — Require this token on the status page, as `Authorization: Bearer <token>` or `?token=<token>`. Current source refuses to start without a token if the bind may be reachable beyond loopback. This includes wildcard addresses, LAN addresses and hostnames other than `localhost`. Without a token, `localhost` binds to `127.0.0.1`. For IPv6 use `[::1]:36101`. A whitespace-only token is invalid. Older builds may only warn. Prefer the header for scripts because URLs can appear in logs and browser history.
- `-public-rooms` — Serve `/api/rooms` without a token (`OPEN_NET_PUBLIC_ROOMS=true`). Requires `-http`. Anyone who can reach it sees the online IDs of public-room members.
- `-metrics` — Serve `/metrics` in the Prometheus text format (`OPEN_NET_METRICS=true`) on the `-http` listener, behind `-http-token` exactly like `/api/stats`. Requires `-http`. Aggregate counts only; see [Metrics](#metrics).

### Proxies and connection limits

- `-trusted-proxies` — Reverse proxies allowed to name the real client: CIDRs or addresses, comma-separated. See [Behind a reverse proxy](#behind-a-reverse-proxy).
- `-trust-cf-connecting-ip` — Prefer `CF-Connecting-IP` from a trusted proxy in status-page logs (`OPEN_NET_TRUST_CF_CONNECTING_IP=true`). With no trusted proxies configured, it has no effect and startup logs a warning.
- `-proxy-protocol` — Require a PROXY protocol v1 or v2 header on the game TCP port from a trusted proxy. Needs `-trusted-proxies`.
- `-max-conns` — Open TCP connections in total, players and relay legs together (0: no limit). Both legs of a relayed stream count until their sockets close, including after the accepting leg's handshake finishes. A relayed stream holds two sockets, so a server near this limit needs a file-descriptor limit above it (the systemd unit sets `LimitNOFILE=16384`).
- `-max-room-members` — The largest room the server makes, 2 to 255 members including the owner (`OPEN_NET_MAX_ROOM_MEMBERS`); any other value stops the server at start. A CREATE_ROOM, or an xlive REGISTER, that asks for more gets a room of this size instead of an error: a Matching2 bridge passes on the game's own slot count, which the player cannot change. ROOM_JOINED carries the size the room got, and a join past it is refused as full (error 3). The default, 16, is the room kit's limit. Every member links to every other, so a room's peer and relay traffic grows with the square of its size; [Relay settings for a full room](room-kit.md#relay-settings-for-a-full-room) has the numbers for 16. A `-title-rules` `max_room_size` below it still refuses with error 6.
- `-max-udp-rate` — UDP packets per second per source (IPv4 address or IPv6 /64), including invalid packets, with the same-size burst allowance. Probes and UDP relay traffic share it; 0 disables the limiter, negative values stop startup. Players behind one NAT share one allowance. See [UDP guardrails](udp-guardrails.md).
- `-udp-any-source` — Accept UDP probes and relay packets from an address other than the player's TCP address. By default they must match; turn this on only for players whose UDP leaves from another public address (some multi-WAN or carrier NAT setups). It weakens the check, and the server warns at start. See [UDP source address](#udp-source-address).

### Discovery and LAN addresses

- `-discover` — Answer LAN discovery broadcasts on the game UDP port, from private-network senders only. See [Finding a server on the LAN](connecting.md#finding-a-server-on-the-lan). With it off, a discovery packet is treated like any other unknown UDP packet.
- `-name` — Server name shown in LAN discovery: at most 24 bytes of printable ASCII; anything else stops startup. It is shown only when `-discover` is on. Discovery trusts the packet's source address; leave `-discover` off where a proxy or NAT hides the real sender.
- `-lan-public-addr` — An IPv4 address. For a server on a LAN with players on the internet: a player who connected from a private, carrier-grade NAT (100.64/10) or link-local address is given to players on public addresses as this address and that player's P2P port, instead of an address they cannot reach. The host must forward each such P2P port to the player. Players on private addresses are unaffected. An invalid value stops the server at start; logs the address at start.

### Admin listener and moderation

- `-admin` — **Experimental.** An admin API on its own address. It needs `-admin-read-token-file`; an address that is not loopback also needs `-admin-tls-cert` and `-admin-tls-key`. It must differ from `-http`. See [admin-api.md](admin-api.md).
- `-admin-read-token-file` — File holding the admin read token: one line of at least 32 printable characters, mode 0600 (refused when group or others can read it, except on Windows). Read again on SIGHUP. Must differ from `-http-token`.
- `-admin-write-token-file` — Separate file for the moderation token, at least 32 characters, mode 0600. Needs `-admin` and `-admin-ban-file`. Read again on SIGHUP. The same token sends players a notice, such as a restart warning ([admin-api.md](admin-api.md#notices)).
- `-admin-ban-file` — Persistent ban file, mode 0600. Create an empty file before first use. Needs `-admin-write-token-file`. Read again on SIGHUP.
- `-admin-tls-cert`, `-admin-tls-key` — Certificate and key for the admin listener (TLS 1.2 or newer, HTTP/1.1 only). Both or neither.

### Relay and bandwidth limits

- `-relay` — Carry traffic between players who can't reach each other directly: streams into a player behind a router, and datagrams when a router won't let punched traffic through. Uses this server's bandwidth.
- `-relay-idle` — With `-relay`, a relay stream (a TCP connection pair that the server copies bytes between) is closed after this many seconds with no bytes in either direction; traffic in one direction keeps it open. 0 means never. A write to a stream leg that a peer does not read is dropped after 30 seconds.
- `-relay-rate` — With `-relay`, bytes per second through one relay stream in each direction, and through the relay from one player's datagrams. A token bucket with a burst of one second's worth: a stream over it waits before its bytes are passed on, so TCP slows the sender; a datagram over it is dropped and counted under `udp_drops.relay_rate`, so the UDP loop never waits. A datagram larger than one second's worth is always dropped. The default, 1 MiB/s (8 Mbit/s), is a generous bound chosen without measuring any game's peer traffic. 0 means no limit; a negative value stops the server at start.
- `-relay-rate-total` — With `-relay`, bytes per second through the relay in total, every stream and datagram together, with the same burst and the same behaviour over it. Streams and datagrams share it fairly: datagrams have a share of half the total (a burst of half a second's worth) that streams never use, so a busy stream cannot shut datagrams out, and every byte, stream or datagram, still counts against the total, so streams wait for the datagrams' bytes. While both are busy datagrams get up to half and streams the rest; alone, either gets the whole rate. A datagram larger than half the total passes only when the total has room. Set it below your uplink or what your transfer allowance can carry; there is no default because it depends on the host. 0 means no limit; a negative value stops the server at start. `/api/stats` shows both caps under `limits` and what they held back in `relay_throttled_bytes` and `relay_dropped_bytes`.
- `-relay-rate-room` — With `-relay`, bytes per second through the relay for one room, all its streams and datagrams together, with the same burst and the same behaviour over it. It is one bucket per room, charged before the total, so one room cannot take the whole relay; a datagram it drops is counted as `relay_rate`. 0 means no limit; a negative value stops the server at start. Shown under `limits` in `/api/stats`; see [UDP guardrails](udp-guardrails.md#relay-byte-caps-and-load).
- `-relay-force` — With `-relay`, send every stream through the relay, even between players on one network or with a public address, so a test can exercise the relay without two networks. Needs `-relay` (the server refuses to start without it) and logs a warning at start. For testing only; it uses this server's bandwidth. Datagrams are not forced: a client still switches a peer to the relay only after it has punched and heard nothing.

### Title rules and development builds

- `-dev-titles` — Accept development titles in HELLO: `DEVL`, five digits and `_00`, such as `DEVL00001_00`, the shape of an NP communication ID. Off, a HELLO with a title that starts with `DEVL` gets ERROR 1 and the server logs why. Rooms and boards of a development title are marked `"dev": true` in `/api/stats` and `/api/rooms`. For a throwaway test server; [`open-net dev`](dev-server.md) turns it on, and a public server should leave it off.
- `-no-peer-titles` — Comma-separated communication IDs of titles that use no peer traffic, for a title that runs its own game server or never uses peer sockets. For their players the server answers no UDP probe (so it records no UDP endpoint and nobody punches toward them), refuses relay datagrams and streams from or to them (a stream gets the "no relay" error and a datagram counts under `relay_disabled`), sends no relay route, and clears the relay flag in HELLO_ACK. Rooms, scores and everything else work as usual, and other titles on the server are unaffected. Each ID is 1 to 12 printable ASCII bytes; anything else stops startup.
- `-title-rules` — File of per-title rules: one JSON object, `{"version": 1, "defaults": {...}, "titles": {"<communication ID>": {...}}}`, at most 64 KiB and 256 titles, no access for group or others (0600, or 0400 on a container mount). A title entry may hold `max_rooms` (1 to 100000), `max_room_size` (1 to 255), `max_player_rooms` (1 to 64), `max_players` (1 to 100000), `peer` and `relay` (true or false) and a `note` for you (up to 80 printable ASCII bytes, never shown). An unknown field, a repeated key, a wrong `version` or a value out of range rejects the whole file. **`peer: false` treats a title as if it were in `-no-peer-titles` (no UDP probe, no relay, no relay route); `relay: false` turns off only the relay for that title (the probe still works). A title's own entry replaces `defaults` as a whole; `defaults` apply to every title with no entry. Rules only turn things off: `peer` or `relay` true never undoes `-no-peer-titles` or `-relay` off. `max_rooms` caps the open rooms of the title, `max_room_size` refuses a CREATE_ROOM that asks for more players (after the request is lowered to `-max-room-members`, so a rule above that never refuses), and `max_player_rooms` caps the rooms one player of the title may be in (create and join); each is refused with error 6, like `-max-rooms` and `-max-player-rooms`. The effective value is the smaller of the rule and the server's own (`-max-player-rooms 0` lets the rule apply as written), and `-max-rooms` still caps all titles together. `max_players` is read and shown but not applied.** The rules are read at each decision, so a reload applies to the next HELLO_ACK, GET_CAPS, probe, relay route, stream, relayed datagram, room create and room join; rooms already open stay open even above a lowered limit, and players stay in them; what was already sent or set up (a HELLO_ACK, a route, an open relay stream, a UDP endpoint already recorded) keeps what it got, and nobody is disconnected. The communication ID is what the client says in HELLO and is not checked, so rules limit honest titles and cap accidents; they are not access control. On the status page, **Server details → Game rules** lists them and says whether the file is loaded. A bad file at start stops the server with a one-line error naming the file; on SIGHUP a bad file keeps the last good rules, logs a warning and the status page says the reload failed. First in v0.11.0.

### Sign-in requirements

- `-pass-key-file` — File of public keys that sign-in passes are checked against: one `<kid> <base64url key>` per line, at most 16, blank and `#` lines ignored, no access for group or others (0600, or 0400 on a container mount). Read again on SIGHUP; a bad file at reload keeps the old keys, and a key taken out of the file ends the passes it signed and the relay streams they cover (their holders need a new one). Needs `-pass-issuer` and `-pass-audience`. See [Sign-in passes](api.md#sign-in-passes).
- `-pass-issuer`, `-pass-audience` — The issuer and audience a pass must carry exactly (`OPEN_NET_PASS_ISSUER`, `OPEN_NET_PASS_AUDIENCE`), so a pass from another service or made for another server is refused. Both are required with `-pass-key-file`.
- `-require-pass` — What needs a pass: a comma-separated list of `relay` and `connect`. With `relay`, the relay carries streams and datagrams only between players who both hold a pass with the `relay` scope; everything else works as before (it does nothing without `-relay`). With `connect`, a connection is not a player until it has sent HELLO and then AUTH with a pass that has the `connect` scope: before that only AUTH, HEARTBEAT and GET_CAPS (the pass bit only) are answered, every other request gets ERROR 10, HELLO reserves no name, and the connection is closed 30 seconds after it was accepted if it has not signed in (a HEARTBEAT does not extend this). A client that predates AUTH is refused on purpose. See [Connect mode](api.md#connect-mode). Needs `-pass-key-file`.
- `-pass-revoked-file` — File of accounts to refuse, one `github:<number>` or `discord:<number>` per line, at most 1 MiB, no access for group or others. Read again on SIGHUP: a listed account is refused at sign-in and its live control connections and open relay streams are closed. A file that group or others can access (anything but 0600 or 0400) fails the reload with a warning and the old list stays.
- `-pass-max-conns-per-sub` — Connections one signed-in account may hold (`OPEN_NET_PASS_MAX_CONNS_PER_SUB`; 0 for no limit).
- `-pass-max-unauth-conns` — With `-require-pass connect`: connections that have not signed in yet, in total (`OPEN_NET_PASS_MAX_UNAUTH_CONNS`; 0 for no limit, a negative value stops the server at start). A connection over the limit is closed when it is accepted. These connections also count against `-max-conns` and `-max-conns-per-addr`. Has no effect without `-require-pass connect`.
- `-pass-max-unauth-per-addr` — The same per remote address (`OPEN_NET_PASS_MAX_UNAUTH_PER_ADDR`; an IPv6 address counts as its /64, behind a trusted proxy the address in the PROXY header). Players who share one public address (a LAN event, carrier NAT) share this allowance while they connect; raise it if that is a problem. A relay stream connection counts until its first frame arrives.

### Medius listener limits

- `-medius` — Enable Medius compatibility. **No Medius protocol, profile or message is implemented** ([scope](medius-scope.md)): with it on, the server opens the Medius port and closes every connection to it without reading or writing, and logs a warning at start. It does not make any Medius title work.
- `-medius-port` — TCP port of the Medius listener. A value other than the default needs `-medius`; the server refuses to start with one and `-medius` off.
- `-medius-addr` — Address of the Medius listener: a loopback, private or link-local IP address, or `0.0.0.0` / `::` for a container, which also needs `-medius-allow-wide` (the server warns that every interface then accepts). A public address or a host name stops startup. A value other than the default needs `-medius`.
- `-medius-allow-wide` — Confirms that the Medius listener may bind every interface. The server refuses it when this computer has an address that may be reachable from outside (anything but loopback, private, link-local or IPv6 unique-local; `100.64.0.0/10` counts as outside), so it works in a container with only a private address and not on a host with a public one; a host that uses `100.64.0.0/10` (a tailnet, some container networks) must give one explicit `-medius-addr`. The check reads this computer's addresses once at start, and it cannot see how a container's port is published: publish it to `127.0.0.1` or a private host address only. Needs `-medius`.

### Storage, logs and process replacement

- `-db` — Score storage: `off` or `memory`, which both keep scores in memory, or `file:PATH`, which keeps them in a JSON file at that absolute path across restarts. See [Storage](#storage).
- `-db-file` — Read the `-db` setting from this file instead. Set `-db` or `-db-file`, not both.
- `-log-level` — `debug` (room and relay events), `info` (connects, hellos, disconnects), `warn` (refusals and warnings) or `error`. UDP drops use aggregate counters; see [UDP guardrails](udp-guardrails.md#drop-counters).
- `-replace` — If the game port is already in use by an earlier instance of this server, ask it to stop, wait for the port, then start. Linux only; see [Stopping and replacing](#stopping-and-replacing).

## Status page appearance

With `-http 127.0.0.1:36101`, open `http://127.0.0.1:36101/`. The read-only status page opens on **Overview**.
Choose **Rooms** for players or **Leaderboards** for scores. The sidebar becomes a
top bar in a narrow window. With a tab focused, press Left or Right to switch tabs. Up and Down also work in
the sidebar. Home and End select the first and last tabs. **Server details** shows connection limits,
relay counters and published game rules. The tabs change only what this browser shows. Invite-only rooms stay unlisted.
The numbers on the page and in `/api/stats` are built at most once a second and shared by every request, so a busy or hostile
status address costs the game one snapshot a second however often it is asked; a change shows within a second. Building a
snapshot takes the lock every game request takes, for about 0.2 ms at 1,000 players and 1.2 ms at 5,000.
`/api/stats` keeps its existing JSON fields and token rules, and adds aggregate [`udp_drops` counters](udp-guardrails.md#drop-counters). It also reports the server state (version, relay, limits in force and TCP refusals); see [Server state](api.md#server-state).

The header offers System, Light and Dark; System follows the browser and responds to changes while the page is open.
Appearance offers 14/16/18 px text, comfortable/compact spacing and eight custom colour slots for each light or dark mode.
Enter six-digit hex colours and choose Apply colours. Text, muted, accent and status colours must have at least 4.5:1
contrast on both backgrounds; invalid changes leave the current colours intact. Reset appearance restores the defaults.
Choices stay in this browser's storage for the server origin; they change no server flags or other visitors' settings.
If storage is unavailable, choices work for the current page and a message explains that they cannot be saved.

Each number has a short description. Narrow windows keep it available to screen readers and save space for the tables.
**What do these words mean?** at the bottom explains
the room, member and leaderboard columns and the host counters in plain words. For example, "connections total" counts every
connection the server has accepted since it started, including ones that have closed and ones it turned away for a bad
request, so it is higher than the number of players.

With JavaScript, status data refreshes every five seconds while the page is visible. Pause refresh keeps a snapshot;
Refresh now still works while paused. A failed refresh retains the previous snapshot and shows an error. Theme, focus
and tabs stay in place during updates. The browser fetches only this server's `/api/stats`; nothing loads from other sites.
Without JavaScript both tables are visible, the system colour scheme applies, and the page reloads every five seconds.
The existing `-http-token` protects both views: browser links may use `?token=...`, which the refresh request preserves
without saving it in appearance settings. The page and `/api/stats` disable caching and referrer forwarding.

Assets are embedded in the binary with `embed` and `html/template`; there is no frontend build or runtime dependency.
The HTML response uses hashes for its embedded CSS and script in its Content Security Policy. `go test ./...` checks
line-ending normalization, so CRLF checkouts produce the same rendered assets and hashes. Polling retains exact decimal
text for integers beyond JavaScript's safe range, including signed 64-bit scores; `/api/stats` still returns JSON numbers.
The same suite checks
escaping, authentication and the actual rendered hashes. `python3 -m unittest tools.test_status` checks palette parity;
`node --test tools/status.test.js` checks custom colour validation and stored settings. The optional
`tools/status_browser_check.mjs` uses the existing Chromium DevTools helper against an owned loopback
`TestStatusBrowserFixture` (set `OPEN_NET_STATUS_BROWSER_READY` to a fresh ready-file path). This fixture creates a room
and score over real loopback TCP, writes its ephemeral HTTP URL to that file, and exits when the file is removed or after
two minutes. Its token is the public synthetic string `synthetic-status-token`, never a deployment credential.
The check takes a Chromium debug port, that URL with the synthetic token, and an artifact directory. Do not aim it at
a deployed server: it changes browser preferences and tests deliberate refresh failures in its isolated browser profile.

### Public rooms feed

To publish the room list, enable `-public-rooms` or set `OPEN_NET_PUBLIC_ROOMS=true` alongside `-http`. The option is off
by default, and the server refuses to start if you enable it without a status address. Anyone who can reach `/api/rooms`
can see the online IDs of public-room members, just as token holders see them on the status page. Invite-only rooms are
excluded. The status token still protects every other path, including `/api/stats`.

The response contains `version`, `clients` and `rooms`. Each room contains `id`, `title`, `label`, `max`, `members`,
`tags`, `signed_in`, `age` and `compat_key` from the shared one-second status snapshot. `tags` and `signed_in` are the
[display tags](api.md#display-tags): a short random tag beside each room member who has not signed in, or a mark for one who has.
They are display only, never logged and never sent to games. Leaderboards show names without them. Successful responses carry `Cache-Control: public, max-age=1`.
Set a request-rate limit at your reverse proxy if you publish the feed. The status listener has no request-rate limiter.
See [Public rooms](api.md#public-rooms) for the HTTP contract.

### Metrics

`-metrics` (or `OPEN_NET_METRICS=true`) adds `/metrics` to the status listener, in the Prometheus text format, for a
Prometheus server or any scraper that reads it. It is off by default, and the server refuses to start if you enable it
without `-http`. It follows the same token rule as `/api/stats`: with `-http-token` set, a scrape must send
`Authorization: Bearer <token>` (in Prometheus, `authorization: { credentials: ... }` or `credentials_file`), and
`-public-rooms` does not open it. Without `-metrics`, `/metrics` answers 404 after the usual token check.

It carries aggregate counts only: open connections, players, rooms (public and invite-only), relay streams, TCP refusals
by reason (connection limits, banned addresses, missing PROXY headers, and the not-signed-in limits and sign-in deadline
of `-require-pass connect`), requests refused before sign-in, UDP drops (with refused LAN DISCOVER requests and failed
replies), accepted UDP probes, relayed datagrams and relay bytes. No online ID, address, room ID or code, title,
communication ID or token appears in it, as a value or as a label; the only labels are `visibility` and `reason`, from
fixed lists. Every value is read into the same one-second snapshot as `/api/stats`, so a value both report agrees; some,
such as open connections, relay streams and accepted probes, are not in `/api/stats`. Counters reset when the server restarts;
`open_net_start_time_seconds` says when that was. [Metrics](api.md#metrics) lists every metric.

## UDP source address

A UDP PROBE (and a datagram sent through `-relay`) is accepted only from the same IP address as the player's TCP
connection; the token alone is not enough. Without this, anyone holding a player's token, or able to forge a source
address, could point that player's endpoint at a third party and have other players send their game traffic there.

What it does not cover: a forger who can send packets with the player's own source address, or a player sharing that
address (the same household or carrier NAT). It also refuses players whose UDP leaves from a different public address
than their TCP (multi-WAN routers that balance per connection, some carrier NAT): their probes go unanswered, so other
players on other networks get the address TCP shows instead of the router's mapping. The first refused probe per player is
logged at warn level (`UDP probe refused`, with both addresses and the flag that turns the check off). If you see it for real players, `-udp-any-source` turns the
check off. The same check means UDP must reach open-net with the player's own address: published straight to the host (see
the next section), not through a proxy or port forwarder that rewrites the source. A TCP proxy without `-trusted-proxies`
makes every player look like the proxy, so every probe is refused.

The `local_ip` a probe carries is kept only if it is private (10/8, 172.16/12, 192.168/16), carrier-grade NAT (100.64/10),
link-local (169.254/16), or the probe's own source address. Anything else is stored as none, since it is handed to players
on the same network, who send UDP to it.

## Behind a reverse proxy

The release archives carry an `examples/` folder (in this repository, [deploy/](../deploy/README.md)): `open-net.env.example` (every setting, commented, with its
default; copy it to `open-net.env`), `open-net.service` (a systemd unit, reading `/etc/psnr/psnr.env`, then `/etc/re-psn/re-psn.env`, then `/etc/open-net/open-net.env`) and configs for Traefik, nginx
and HAProxy. A [Caddy status-page example](../deploy/caddy/README.md) is in the v0.4.0 archives and later;
v0.3.0 and earlier archives do not contain it. Only the Traefik one has been run (see below).

Without a proxy nothing changes. With one, the server must learn the real player address, or every player looks like the proxy
(`-max-conns-per-addr` trips for everyone, and the address other players receive is wrong).

- **Game TCP port:** have the proxy send a PROXY protocol v2 (or v1) header and start open-net with `-trusted-proxies <proxy address>
  -proxy-protocol`. A peer in the list must send a header: one that sends none is closed, so a misconfigured proxy cannot make
  everyone look like one address. A header from a peer that is not in the list is not believed.
- **UDP:** not proxied. Publish UDP straight to the host (the address probes need the player's own source address). A
  player behind your proxy still needs UDP reachable on its own.
- **Status page:** for requests from a listed proxy, the server walks `X-Forwarded-For` from the right, past other listed
  proxies, to find the client address for the log. With `-trust-cf-connecting-ip` enabled, a valid `CF-Connecting-IP`
  from a listed proxy takes precedence. If neither supplies a usable address, the log shows the socket peer.
- **The list is trust.** Put only your own proxies in it. A list that includes `0.0.0.0/0` lets any client claim any address; the
  server logs a warning at start if it sees one.

Traefik, with a TCP router sending PROXY protocol v2 to open-net (tested with Traefik 3.1 under Podman: the HELLO reply and the log
showed the client's own address, and a forged `X-Forwarded-For` on the status page was not believed):

```yaml
tcp:
  routers:
    game: {entryPoints: [game], rule: "HostSNI(`*`)", service: open-net-tcp}
  services:
    open-net-tcp:
      loadBalancer:
        proxyProtocol: {version: 2}
        servers: [{address: "127.0.0.1:36100"}]
```

with `OPEN_NET_TRUSTED_PROXIES=127.0.0.1` and `OPEN_NET_PROXY_PROTOCOL=true`. The example in [deploy/traefik/dynamic.yml](../deploy/traefik/dynamic.yml) has
open-net listen behind Traefik on `127.0.0.1:36200` instead, so both fit on one host.

nginx (`proxy_protocol on;` in a `stream` block, which sends PROXY protocol **v1**) and HAProxy
(`send-proxy-v2` on the server line; a health check to open-net needs `check-send-proxy` as well) passed [local TCP checks](../deploy/README.md#behind-a-reverse-proxy) with the frontend restricted to loopback. open-net
accepts v1 and v2. A v2 header must describe a TCP stream: a datagram or unassigned family or transport is refused and the connection closed.

The [Caddy example](../deploy/caddy/README.md) uses stock Caddy 2 for HTTP only and starts on loopback. It keeps game TCP
and UDP direct; leave `-proxy-protocol` off for that setup. It removes the client-supplied `CF-Connecting-IP` header
before forwarding and uses the status page's existing token check. The [Caddy loopback test](../deploy/caddy/README.md#validate-and-run-on-your-host) covered validation and token handling for health and stats.

> [!NOTE]
> **Cloudflare:** for the status page, enable `-trust-cf-connecting-ip` and put Cloudflare's published IP ranges in
> `-trusted-proxies`. Keep the ranges current. Behind any other proxy, leave `-trust-cf-connecting-ip` off.
> The ordinary proxy carries only HTTP and HTTPS, so it can front the status page but not the game port. Cloudflare Spectrum can send
> PROXY protocol for TCP and UDP, but its documentation lists it as an Enterprise feature, so below that plan Cloudflare is not a way to get real
> player addresses on the game port (check Cloudflare's current plan page).

## Environment variables

Every flag can be set as `OPEN_NET_<FLAG>`, upper case, dashes as underscores: `-max-rooms` is `OPEN_NET_MAX_ROOMS`, `-tcp-addr`
is `OPEN_NET_TCP_ADDR`, `-v` is `OPEN_NET_V`. A variable that is set but empty counts as set, so `OPEN_NET_HTTP=` keeps the status
page off even when `PSNR_HTTP` is set. A number or true/false that does not parse stops the server at start with a message naming the variable it read.
Booleans take `true` or `false` (also `1`, `0`).

The old names still work until 1.0: `RE_PSN_<FLAG>` (the name up to v0.17.0, before the open-net rename) for every
setting, and the older `PSNR_<FLAG>` for settings that had one. The order is: the flag on the command line, then
`OPEN_NET_<FLAG>`, then `RE_PSN_<FLAG>`, then `PSNR_<FLAG>`, then the default; set-but-empty counts as set for every name.
When the server reads an old name it logs a warning at start naming the old and the new variable, once per variable.
When a new and an old name are both set with different values it uses `OPEN_NET_<FLAG>` and logs a warning saying so.
These warnings name variables only, never their values. Rename the old variables when convenient; nothing else changes.
Settings added after the first rename, such as `OPEN_NET_TRUST_CF_CONNECTING_IP`, have no `PSNR_` name: the server ignores
`PSNR_TRUST_CF_CONNECTING_IP` and logs a warning. See [Renamed from re-psn](renamed.md) for the other old names.

The Docker image has no fixed flags: it is configured only by these variables. The status page is off, and not reachable from
the host, until you set `OPEN_NET_HTTP` (for example `0.0.0.0:36101` inside the container) and `OPEN_NET_HTTP_TOKEN`; the compose file
shows the lines. A token set this way is visible to `docker inspect` and to other users on the host (process list, for a
native run), so treat the token as protecting a status page on a trusted machine, not as a secret that survives a shared host.
If you change a port, change it in the compose `ports` list as well, and in your firewall rule.

## Logging

The log goes to standard error, and to `-log-file` if set. It holds online IDs and client addresses, because a refusal
is about them; it never holds the status page token, the UDP probe token, the `-db` setting or a request query string. What is logged:

| Level | Events |
|---|---|
| info | server start (and the storage backend), a stop on SIGINT or SIGTERM, an earlier instance replaced (`-replace`), each HELLO (client, title, online ID, address), a reconnect that replaces a connection, each disconnect and failed read of a connection that became a player |
| warn | a connection refused (too many from one address, in total, or not signed in; no valid PROXY header; all limited, see below), a UDP probe from another address than the player's TCP connection (once per player), a connection closed for its request rate (limited before sign-in), a HELLO refused (name taken; limited), a pass refused or a connection closed for refused passes or before it signed in (limited), a room request refused (room limit, blob over limit), an unknown request type, a status page request refused (path only), a score request or status page that the score store failed |
| debug | connects, a disconnect or failed read of a connection that never became a player, requests before HELLO, room created, joined and closed, relay streams, UDP probe results |

A client that is not a player yet can repeat some of these at will. Those warn lines are limited, each kind on its own: a
kind is its message and reason (for example `connection refused` with `too many connections`, or `pass refused` for a given
reason). A kind writes at most one line a second, ending in `skipped_since_last_line=N`, the number of lines of that kind left
out since its previous line. When a kind stops with lines left out, a `log lines left out` line with its message (`line=`),
its reason and the count follows a second after its last line, and at shutdown. So the log never says less than the number of events, but
the second and later lines of a burst have no client or address. Which events are limited:

- a connection refused for the per-address, total or not-signed-in limit, and a trusted proxy's connection with no valid PROXY
  header;
- a HELLO refused for a taken name, in plain mode and at AUTH in connect mode (the address is in the first line only);
- a pass refused, whenever the server has pass settings (a client may send AUTH under `-require-pass relay` too), and a
  connection closed for refused passes;
- under `-require-pass connect` also: a connection closed for no sign-in in time, for a frame too long before sign-in, or
  for its request rate before it signed in.

Without `-require-pass connect` a connection that is not signed in has no sign-in state: a connection closed for its request
rate is always logged, and each connect, HELLO and close still writes its info lines, bounded only by the per-address limit
(`-max-conns-per-addr`). The lines about a player (one who is registered: HELLO accepted, or signed in in connect mode) are never left out.
The counters in `/api/stats` are not changed: `tcp_refusals` has `conns`, `conns_per_addr` and `req_rate` for the total and per-address
refusals and the request-rate closes, and `connections_total` counts every connection. The other events have no counter; their number is in the
`skipped_since_last_line` counts. The warn line for a refused status page token, which [fail2ban.md](fail2ban.md) reads, is not limited.

Rotate the file with logrotate or your service manager (`copytruncate`, or restart after moving it); the server does not rotate it.

For optional host bans after repeated HTTP status-token refusals, see [fail2ban.md](fail2ban.md). Its disabled example
uses JSON journal logs and a separate firewall action; game/UDP bans and live host enforcement are not covered.

## Sign-in passes: keys, clocks and logs

This is for a host that turns on `-pass-key-file` and runs a login service of its own; what a pass is, is in
[Sign-in passes](api.md#sign-in-passes). Your server only reads public keys from a file. Your login service keeps the private key. Nothing
copies a key from one to the other: you do it, on purpose, and a mistake shows up in the log, not in a player's screen.

**Rotating the signing key.** A pass lives at most 3600 s, and the server accepts it for 60 s more. Give the new key a new `kid`
(a `kid` is never reused for another key), and take the old one out only when no pass it signed can still be in use:

1. Add a line `<new kid> <new public key>` to the key file of your server, keeping the old line. The file holds at most 16 keys.
2. Send your server SIGHUP (`kill -HUP <pid>`, or `docker kill -s HUP <container>`) and wait for `pass settings reloaded` in its log. See below if it says anything else.
3. Tell your login service to sign with the new key and `kid`. From now on it makes no pass with the old one.
4. Wait one hour and a minute (3660 s), counted from step 3. The last pass signed with the old key has then run out, even with the 60 s of skew.
5. Remove the old line, send SIGHUP and check the log again. Now only the new key is trusted.

Do not skip the wait. A key taken out of the file ends the passes it signed at once, and with `-require-pass connect` it closes those
players' connections and with `relay` the relay streams they cover; the players need a new pass. Taking the key out is also the way to react to a key that leaked, and
the same effect is what you want then.

**Clocks.** A pass is checked against the clock of your server, with 60 s of tolerance. Run NTP (chrony, systemd-timesyncd or the
time service of your system) on the host of your server and on the host of your login service, and look at them now and then (`timedatectl`
should say `System clock synchronized: yes`). A server clock more than 60 s behind
refuses a fresh pass as `not yet valid`. A clock ahead of the login service's cuts the life of every pass by that much: a pass of 3600 s checked by a server clock 120 s ahead
stops being accepted 3540 s after it was made instead of 3660. Only a clock ahead by the pass's whole life plus 60 s (3660 s for a pass of the longest life) refuses a fresh pass, as `expired`.

**Why a pass was refused.** The player gets only ERROR 10, with no reason. The reason is in the server log, at warn level, so it shows at the default
`-log-level info`. Read stderr in the terminal, `journalctl -u open-net.service` for the supplied systemd unit, or the file set by `-log-file`.

```
level=WARN msg="pass refused" reason="not yet valid" client=17 skipped_since_last_line=0
```

These lines are limited: each reason is written at most once a second, and `skipped_since_last_line` counts the refusals of that reason left out since its
previous line (see [Logging](#logging)). A name conflict is the exception to "pass refused": under `-require-pass connect` the connection also needs a free
online ID, and when another player holds it AUTH is answered with ERROR 8 and the log says `hello refused` with `reason="name taken"`, not `pass refused`. The pass itself had passed its checks.

- `request` means an invalid AUTH body or version. `too long`, `format` and `payload` mean the pass exceeds its size limit,
  has invalid encoding or framing, or has invalid JSON or unknown or extra fields, respectively.
- `key or version` means an unknown `kid` or unsupported payload version. `signature` means verification failed, and
  `bound pass on a bearer-only server` means the pass contains a key binding this server does not accept.
- `issuer` and `audience` mean a settings mismatch. `subject` means an invalid account ID, and `lifetime` means invalid issue or expiry times.
  `not yet valid` and `expired` refer to the server clock with the tolerance above. `scope` means empty, unknown or duplicate scopes,
  or a missing `connect` scope when required.
- `revoked` means the account is on the revoke list. `revoked or key removed` means a reload changed the result during verification.
  `other subject` means a refresh named a different account. `too many connections for one account` means its connection cap was reached.
- `connection closed` with `too many refused passes` means three consecutive AUTH refusals on that connection, including name conflicts.

The refusal lines carry neither the pass, a key nor the account ID; an account shows as a short tag that changes at each start. For examples, see the [pass vectors](../server/testdata/pass_vectors.jsonl).

**Relay refusals.** A TCP relay setup can return ERROR 10 when a pass check fails, or ERROR 9 when relaying is disabled
for the server or the title. These replies have no dedicated refusal log line. UDP relay refusals are counted in
[`udp_drops`](udp-guardrails.md#drop-counters), including `relay_no_pass` when either peer lacks a valid relay scope under
the relay pass gate. A `relay stream closed` warning names the stream and the reason it was cut: `pass revoked` means
an account was revoked, `pass key removed` means a signing key was removed, and `pass expired` means the pass ran out.

**Reloading.** At start, a key file or revoke file that cannot be read stops the server. At SIGHUP the same files are read again, the signal gives the sender no answer, and the log
is the only report:

- `pass settings reloaded` (info): both files were read and are now in force.
- `pass settings reload failed; the previous ones stay in force` (warn), with `err=` naming the file and the line: nothing changed. The old keys and the old revoke list both stay, even if only one file was bad.
  Typical causes are a file that group or others can read (use mode 0600, or 0400 on a container mount), a repeated `kid`, a key that is not 32 bytes in base64url without padding, more than 16 keys,
  or an empty file.

So the server never ends up with no keys by accident, but it can end up with old ones without anyone being told: read the log after every SIGHUP, and do not call a rotation finished until
you have seen `pass settings reloaded`. The flags themselves (`-pass-issuer`, `-pass-audience`, `-require-pass`) are read only at start; changing them needs a restart.

## Slow clients and event delivery

Each control connection has one writer. Room replies and pushes enter its queue in room-operation order, including
events produced by disconnect cleanup. Socket writes happen outside the shared room-state lock, so a player who
stops reading does not delay another player's requests or reorder later ownership changes ahead of earlier ones.

The fixed limits are 2048 frames and 128 KiB of encoded frame bytes per control connection, counting the three-byte
header and the frame currently being written. Either limit closes the connection when the next frame would exceed
it. An empty queue can hold the 2033-frame PEER_AUTH response at the default eight-room limit: one reply and
8 × 254 peer keys. Accumulated backlog or larger configured room memberships can still exhaust the queue.

At the default 4096-connection limit, the encoded-byte accounting allows at most 512 MiB of retained outbound
frames. On a 64-bit build, the lazily grown queue-slot arrays add at most 192 MiB once grown; their resize operation
briefly retains old and new arrays. These figures exclude transient reply construction, allocator overhead, memory
awaiting garbage collection, goroutine stacks, socket buffers and other server state. They are queue accounting,
not a process-memory ceiling. `-max-conns 0` removes the aggregate connection bound while retaining each queue's limits.

An exhausted output queue closes that connection. A write failure or a write stalled for ten seconds also closes it.
The normal disconnect path removes its room memberships and tells the remaining members. A reconnect obtains
current room state. Relay stream offers use the target's control queue; raw TCP relay payload uses the separate
relay streams and their existing idle/write limits.

## Ports

| Port | Proto | Open to |
|---|---|---|
| 36100 | TCP and UDP | every player (the only port the server needs reachable). UDP carries the players' address probes. |
| 36101 | TCP | you, and only when `-http` is set. The page shows public-room members and leaderboard leaders. Keep it private. Set `-http-token` even on loopback on shared hosts. |
| each player's P2P port (3658 unless the game or its runtime sets another; ps3recomp reads `PS3_NET_P2P_PORT`) | UDP and TCP | the other players. The game opens this port itself; titles use both (Simpsons Arcade sends its game setup over TCP). |

Players on the same LAN or tailnet need nothing forwarded. Across the internet,
the server's machine must accept TCP and UDP 36100, and each player must accept the
other players' traffic on their P2P port. The server passes out addresses and
relays nothing unless `-relay` is on.

See also [connecting.md](connecting.md): the ways players can reach the server, with Tailscale and ZeroTier.

## Firewall

**The server (TCP and UDP 36100).** On Windows, `Setup.cmd` offers to add the
rules. By hand, from an admin terminal:

```bat
netsh advfirewall firewall add rule name=open-net dir=in action=allow protocol=TCP localport=36100 program="C:\path\to\open-net\server\open-net.exe"
netsh advfirewall firewall add rule name=open-net dir=in action=allow protocol=UDP localport=36100 program="C:\path\to\open-net\server\open-net.exe"
```

On Linux, `setup.sh` prints the commands if a firewall is on:

```sh
sudo ufw allow 36100                                        # ufw: TCP and UDP
sudo firewall-cmd --permanent --add-port=36100/tcp --add-port=36100/udp && sudo firewall-cmd --reload   # firewalld
```

**Each player (the P2P port, UDP and TCP).** On Windows, the first time the
game goes online Windows asks whether to allow it; allow it on the network
type you play on (private, or public too). Or add the rule ahead of time:

```bat
netsh advfirewall firewall add rule name="open-net game" dir=in action=allow program="C:\path\to\game.exe"
```

On Linux: `sudo ufw allow 3658` (both protocols).

> [!TIP]
> A tailnet needs neither rule for players on it.

## Storage

Scores are kept by a storage backend that `-db` (or `OPEN_NET_DB`) picks:

- `off` (the default) and `memory` are the same thing: scores live in memory and a restart empties every board.
- `file:PATH` keeps the scores in memory and in a JSON file at `PATH`, which must be an absolute path, so they survive a
  restart. For the systemd unit use `OPEN_NET_DB=file:/var/lib/psnr/scores.json`: its state directory keeps the name
  `/var/lib/psnr` (`StateDirectory=psnr`) for existing installs. In the Docker image the folder is `/var/lib/open-net`
  instead ([public-compose.md](public-compose.md#optional-scores-across-restarts)).

A setting that starts with `sqlite:`, `postgres://`, `postgresql://` or `mysql://` stops the server at start with a message
saying that backend is not built yet; anything else stops it as a bad setting. Because a connection string can hold a
password, `-db-file` (or `OPEN_NET_DB_FILE`) reads the setting from a file instead, and the server never prints the setting or
the file's contents: errors name the variable, the scheme and the file's path only. If the score store fails, a score
request gets ERROR 6 and the failure is logged at warn level.

### The score file

- **At start** the server reads the file. A missing file is created, mode 0600, so the folder must exist and be writable by
  the server. A file that is not valid (bad JSON, a version other than 1, a name or comment over its length, a player twice
  on a board, more than the limits below) or is larger than 64 MiB stops the start with a message naming the file and the
  fault; the server never overwrites it. Fix it, or move it away to start with empty boards. On Linux and macOS the server
  also refuses a file or folder that group or others can write (`chmod go-w`); reading is allowed, as scores are not
  secret. Windows has no such check. A symbolic link at `PATH` also stops the start, because each save replaces the file
  and would turn the link into a regular file: set the real file's path instead. The folder may be a link.
- **Saving:** when a score changed, the server writes the whole file at most every 30 seconds, and once more on a clean
  stop (SIGINT or SIGTERM; Ctrl-C on Windows). Each write goes to a temporary file in the same folder, is flushed to disk
  and then renamed over the old file, so a crash or power cut leaves the old file or the new one, never a part of one. A
  crash loses at most the last 30 seconds of scores. A failed write is logged at warn level, keeps the old file and is
  tried again 30 seconds later. Leftover temporary files (`.scores.json.tmp-*` for `scores.json`) are removed at the next start.
- **Format:** `{"version":1,"saved":...,"boards":[{"title":...,"board":...,"ascending":...,"entries":[...]}]}`, each
  board's entries best first, each with `id`, `score`, `comment` (base64) and `at`. A title or online ID that is not valid
  UTF-8 is written as `title_b64` or `id_b64` instead. Stop the server before editing the file by hand, or your edit is
  overwritten by the next save.

`-max-req-rate` only limits requests per second on each connection; it does not bound the in-memory score store. The
store has its own fixed limits: at most 1000 titles, 1000 boards per title, 10000 players per board and 100000 players
across all boards (with `file:`, that total keeps the file under 64 MiB). Three share limits keep one title, one name or one
address from taking the whole store: one title holds at most half of it (50000 entries), one online ID at most
`-max-scores-per-name` entries (2000) and the players of one address add at most `-max-scores-per-addr` entries (5000) and
start at most 64 titles. A score past any of them gets ERROR 6 (see [docs/api.md](api.md#leaderboards)); a player already on a
board can still improve. The defaults are far above normal play: a player who sets a score on every board of a title with 200
boards holds 200 entries, and 20 such players behind one address add 4000. Raise `-max-scores-per-addr` for a server where many
players share one address (a LAN event behind one router, a large carrier NAT). The per-address counts are kept in memory
only (the score file holds no addresses) and start again at each start. A score file that already holds more than a share
(from an older version) still loads; the title or name then takes no new entries until it is below its share. The per-name
count does include the entries read from the file, and a name is held only while its player is connected (unless
`-require-pass` ties names to passes), so entries someone else recorded under a player's name count against that player's
share until they are removed.

To remove scores, use the admin API (with moderation enabled): `POST /admin/v1/scores/clear` with a title, an online ID or
both removes that title's boards, that player's entries everywhere, or that player's entries in that title, and the next
save writes the change to the score file ([admin-api.md](admin-api.md#scores)). Without the admin API, stop the server and
edit the file, or move it away.

### Backing up and restoring the score file

A save never writes into the score file: it writes a new file beside it and renames that over it (see Saving above). So:

- **Backup, server running:** copy the file at `PATH` at any time. The file is mode 600 and owned by the user the
  server runs as (with the systemd unit, a dynamic user), so read it as root and decide who owns the copy, for example
  `sudo install -m 600 -o root -g root /var/lib/psnr/scores.json /srv/backup/scores-$(date +%F).json`, which leaves a
  copy only root can read. The copy is a whole file, the old one or the new one, with the scores of the last save (up
  to 30 seconds old). Do not copy the `.scores.json.tmp-*` files: they are saves in progress. Keep the copies private:
  they hold every player's online ID and comments. On Windows, a save can fail while a copy program holds the file
  open; the server logs it at warn level and tries again 30 seconds later.
- **Backup with nothing missing:** stop the server (SIGINT or SIGTERM; `sudo systemctl stop open-net` for the unit), which
  saves the last scores, copy the file, then start it again.
- **Restore:** stop the server first. A running server keeps the boards in memory, and its next save would replace the
  file you put back. Put the backup at `PATH` as root, as a regular file (not a symbolic link), owned by the user the
  server runs as and not writable by group or others. The systemd unit runs as a dynamic user, so copy it in and give
  it the state folder's owner: `sudo install -m 600 /srv/backup/scores-DATE.json /var/lib/psnr/scores.json` and then
  `sudo chown --reference=/var/lib/psnr/ /var/lib/psnr/scores.json`. In the Docker image the file goes in the
  `open-net-scores` volume, mode 600 and owned by 10001. Then start the server: it reads the file, and one it cannot use
  stops the start with a message naming the fault and is left as it is, so you can put another copy in its place.
- These steps follow how the server writes the file (`server/store/file.go`); they have not been run on a real system.
- **Empty boards instead:** move the file away while the server is stopped; the next start creates a new one.

## Stopping and replacing

SIGINT (Ctrl-C) or SIGTERM stops the server: it logs `stopping`, sends a `Server stopping` notice to the players whose
client asked for notices, waits until those are written or 2 s have passed, then closes the game ports and the status
page and exits 0. A server with no such player does not wait. On Windows only Ctrl-C does. Older clients never ask and
see only the connection close. To warn players some minutes ahead, send a notice through the admin API first
([admin-api.md](admin-api.md#notices)), then stop the server when the time comes.

`/healthz` on the opt-in status listener reports whether both game serving loops are active; it uses the same token
check as the status page. Shutdown first marks the server unready, then closes accepted connections as well as the
listeners within a bounded cleanup period. Rooms are lost on restart, and scores too unless `-db file:PATH` is set. See [Health checks and restarts](restarts.md)
for probe responses, supervisor settings and the limits of this check.

Once the game ports are bound, the server writes a pidfile, `<port>.pid` (the TCP port), mode 0600, in
`$XDG_RUNTIME_DIR/open-net/`, or in `open-net-<uid>/` under the temp directory when that variable is not set. The file holds the
pid, the process start time, the executable and the TCP address; a graceful stop removes it. If the directory is not owned
by you, is open to other users or is a symlink, the server logs a warning and writes no pidfile. A file left by a process
that is gone is replaced.

When the port is busy, the server still exits 1, and if the pidfile names a running open-net of yours the message says so:
`port 36100 is in use by an earlier open-net (pid 4242, started ...); stop it, or run with -replace`. With `-replace` it sends
that process SIGTERM, waits up to 10 s for the port, and starts. It signals only a process that passes every check: the
pidfile parses, the pid is running, it is yours, its start time matches the file's (so a reused pid is not signalled), and
its program is named like this one or starts with `open-net`. Anything else, or a port still busy after 10 s, stops the new
server with a message naming what it found. It never sends SIGKILL. The same goes for the UDP port. `-replace` is Linux
only: on Windows and macOS it exits with a message.

The AppImage takes the same flag. Started twice from a file manager, the first copy keeps running without a terminal and
the second cannot bind; `./open-net-vX.Y.Z-x86_64.AppImage -replace` stops the first and takes its place.

## State, backup, upgrade

- **State:** rooms and leaderboards live in memory. Restarting the server closes every room, and empties every
  leaderboard unless `-db file:PATH` is set. Two things can be kept across a restart: the scores in that file, and the
  `-admin-ban-file`, when it is set: the server saves its bans there.
- **Backup:** the score file and the ban file, if you use them, and the files you wrote yourself (settings, token and key
  files). Copying the score file while the server runs is safe: it is only ever replaced whole. See
  [Backing up and restoring the score file](#backing-up-and-restoring-the-score-file).
- **Upgrade:** stop the server, rebuild it, start it again. Titles reconnect when
  they next go online.

## Status-page views

The status page is read-only. **Overview** shows rooms and scores together. **Server details** shows
the running server’s limits, relay activity and published game rules. Join a room from the game or manage
a server from the computer running it. A narrow browser moves the tabs
above the tables. You can [change text size, spacing and colours](#status-page-appearance) in this browser.

![The read-only Overview shows room occupancy and leaderboard scores below the server counters](status.png)
