# Running a server that the internet can reach

Recommended settings for an open-net server that is open to the internet, not only to a LAN, a VPN or friends you know. Read
[SECURITY.md](../SECURITY.md) first: open-net is written for people you would let onto your own network, and this page does
not change that. It lists what to set, what to leave off and what stays your problem when anyone can connect. The flags
are in [running.md](running.md); this page only recommends values.

This is for a host who chooses to expose their own server. The project's own public game server, `play.undecuple.com:36100`, is run the same way; its rules are on the project's
website, [open-net.undecuple.com](https://open-net.undecuple.com/).

After setup, see [Operating a public server](operating.md) for room watching, moderation and day-to-day checks.

## What you are taking on

A public server is open to everyone who finds the address. These are the limits to accept before you start:

- **There is no authentication by default.** Anyone who can reach TCP 36100 can connect and claim any online ID. You can
  require a [sign-in pass](api.md#sign-in-passes) to connect; even then the online ID is the one the client chooses. A name can be taken
  over by a connection from the same address. Scores come from whatever the client sends; nothing proves them.
- **Players' addresses go to the other players in a room.** Every member learns every other member's IP address and P2P port,
  because they need it to connect. Say so in whatever rules you publish for your server.
- **The server does not stop a flood.** It limits connections, requests and UDP packets per source, and that is all. Those
  limits control memory and work, and are not DDoS protection ([UDP guardrails](udp-guardrails.md)). A saturated link needs
  protection from your network or provider.
- **There is no TLS and no encryption on the game port.** Tokens and names cross it in the clear.
- **Rooms and scores are in memory.** A restart closes every room and empties every board, unless you keep the scores in a
  file with `-db file:PATH` ([Storage](running.md#storage)).
- **Moderation is off by default.** Kick and ban need the admin API with a write token and a ban file
  ([admin-api.md](admin-api.md#moderation-actions); first in v0.11.0). Without them you can restart the server, firewall an
  address, or set limits; you cannot kick or ban a player.
- **You are the operator.** Your logs hold online IDs and addresses. Decide what you keep and for how long, and who you tell.

## The short version

For a typical public host: leave the status page off or on localhost with a token, keep every default limit, leave the relay off
unless you have bandwidth to give, publish only 36100 (TCP and UDP), run as an unprivileged user, and keep the logs.

```sh
# /etc/open-net/open-net.env  (systemd; or use --env-file with Docker). Everything not listed keeps its default.
OPEN_NET_ADDR=:36100
OPEN_NET_HTTP=127.0.0.1:36101
OPEN_NET_HTTP_TOKEN=<a long random string>
OPEN_NET_LOG_FORMAT=json
OPEN_NET_LOG_FILE=/var/lib/psnr/open-net.log
# OPEN_NET_RELAY=true            # only if you accept the bandwidth, see "The relay" below
```

## Set a server up with open-net init

`open-net init` asks four questions and writes a settings file plus a systemd unit or a Docker Compose snippet, so a new host
does not start from the full example file. It reads nothing from the environment and starts nothing.

```sh
open-net init -out ./my-server                 # asks what you leave out
open-net init -address play.example.org -port 36100 -who friends -data disk -format systemd -out ./my-server
```

| Question | Flag | Answers |
|---|---|---|
| Public host name or IP address | `-address` | The name players use to reach this server. Checked by the rules of the app's add link. |
| Port | `-port` | TCP and UDP, 36100 by default. |
| Who may join | `-who` | `open`: anyone who finds the address. `friends`: a pass from you is needed (below). |
| Where scores are kept | `-data` | `memory` (lost on restart), `disk` (the folder the snippet prepares), or a full path. |
| Snippet | `-format` | `systemd` or `docker`. |

The files are `open-net.env` (the `OPEN_NET_` settings: address, JSON log, the score file, and for friends-only the pass
settings), `open-net.service` or `docker-compose.open-net.yml`, and for friends-only `pass-keys` (the public key file the server reads) and
`pass-signing.key` (the secret). With no `-out` the settings and the snippet are printed and nothing is written; a friends-only
server needs `-out`, because its key is never printed. Files are written with mode 0600 into a folder made with mode 0700.
`init` never replaces a file that exists: it stops before writing anything and says which file, and `-force` replaces it.
With `-force` the files are replaced all or none: if one cannot be, the old ones are put back. A folder
others can enter is refused when a secret would go in it. With systemd the data folder is `/var/lib/<name>`, one folder
directly under `/var/lib` (the unit's `StateDirectory` makes it; a deeper folder is refused, because nothing would make it); with
Docker it is `/var/lib/open-net`, the folder the image prepares; the unit and the snippet say which files to copy where. A
friends-only unit loads `pass-keys` with `LoadCredential=` from the full path of the `-out` folder, so run `init` on the server
itself with an `-out` path of letters, digits and `/ . - _` only (a `%` or a space is refused); if you move `pass-keys`, change
that line. The unit carries the sandboxing of [`deploy/open-net.service`](../deploy/open-net.service); a test keeps the two in step.

### Friends-only servers

A friends-only server uses the [sign-in passes](api.md#sign-in-passes) the server already has: `-pass-key-file`, `-pass-issuer`,
`-pass-audience` (the public address and port) and `-require-pass connect`, so a connection is a player only after it
sends a pass. Nothing new is on the wire. The secret is the signing key in `pass-signing.key`; keep it with the admin. You hand
a friend a pass, not the key:

```sh
open-net pass -key ./my-server/pass-signing.key       # a pass on stdout, valid for an hour
open-net pass -key ./my-server/pass-signing.key -friend 7 -minutes 30
```

A pass is made for one friend number (random unless you give `-friend`; the server only accepts `github:<number>` or
`discord:<number>` names, and here the number is only a label nothing looks up), carries the connect and relay scopes and lives
at most 60 minutes. Whoever holds it can use it until it runs out, so give it to one friend. The connection closes shortly after the
pass runs out unless the client sends a new one, so a friend asks for a new pass for each hour of play; the passes are not
a shared password. On a server set up with `init` for systemd, to refuse one friend sooner, list `github:<number>` in a file
owned by root with mode 0600 (`/etc/open-net/pass-revoked`, for example), add `LoadCredential=pass-revoked:/etc/open-net/pass-revoked`
to the unit and `OPEN_NET_PASS_REVOKED_FILE=/run/credentials/open-net.service/pass-revoked` to `open-net.env` (init writes
neither), and restart. The unit runs as a dynamic user that reads only what systemd hands it this way, and systemd copies the
file when the service starts, so restart after each edit: a reload does not see it. To refuse every pass made so far, make a new key (`init -force` with the same answers), put the new `pass-keys` where the
unit loads it from and restart: systemd copies the file when the service starts, so a reload does not see it. `open-net host`
has no revoked list: its passes end within the hour they were made for. The pass crosses the game port in the clear like every token ([What you are taking on](#what-you-are-taking-on)).
The clients' side, [what a game sends](api.md#sign-in-passes) in AUTH, is up to the game or tool; the app has no place to type a pass today.

## Try a friends-only server with open-net host

`open-net host` starts the same kind of server in one command, for a few friends, and prints the link that adds it:

```sh
open-net host -public play.example.org                  # port 36100, nothing saved
open-net host -public play.example.org -port 40000 -data ~/open-net-host
```

It prints `Join link: open-net://add?server=play.example.org&port=36100`, the form of the app's add links
(`app/internal/addlink` reads it): the public address and port, and the `-name` label if you gave one, and nothing
secret. Friends open the link, then need a pass from you: type `pass` and press Enter in the running command, and it prints one
(valid for an hour, printed on the command's output, never logged: `open-net host > file` puts passes in that file), or run
`open-net pass -key FILE` in another terminal. Started in the background (`open-net host &`), it keeps serving and reads what you
type once you bring it back with `fg`. With no input at all (`nohup`, a service, a closed pipe) it says that typing is off: with
`-data` make passes with `open-net pass -key`; in memory no more can be made in that run. Without
`-data` nothing is saved: the scores and the signing key last as long as the process. With `-data FOLDER` (made with mode 0700; Windows
has no modes, so keep it in a folder only you can open) the scores and
`pass-signing.key` are kept there and a restart on the same address and port still accepts passes from `open-net pass -key`. The
key is for that address and port, so `-data` needs a port number: `-port 0` (a free port, a new one at each start) is refused
with it. The
default `-public 127.0.0.1` is for trying it on one PC (`localhost` gets the same warning; `0.0.0.0` and `::` are refused, as
no friend can dial them). Peer addresses and the UDP address check are IPv4 only, so a friend who joins over IPv6 gets no
address for direct play: where friends have IPv4, give `-public` an IPv4 address or a name with one. `-listen` takes an
interface address without a port, with or without brackets (`::1` or `[::1]`). `-relay` turns the relay on. Like `open-net dev`, `host` refuses to start with `OPEN_NET_`
settings in the environment (`-ignore-env` overrides) and does not read them. For anything that should survive reboots, use `init`.

## Settings

| Setting | Recommended | Why |
|---|---|---|
| `-addr` | `:36100` (or an address on one interface) | The only port players need. TCP and UDP both. |
| `-http` | off, or `127.0.0.1:36101` | The page identifies public-room members and leaderboard leaders. Never bind it to a public address. |
| `-http-token` | set it whenever `-http` is on | Even on localhost it keeps another local user out. Current source refuses non-loopback binds without it. Configure the token before upgrading. Keep it set with `-public-rooms` too: that opens only `/api/rooms`. |
| `-admin` | off | Experimental. If you use it, keep it on loopback with `-admin-read-token-file` (a different token from the status page); a non-loopback address needs TLS. It is read-only unless `-admin-write-token-file` and `-admin-ban-file` are also set, which enable kick and ban. |
| `-max-conns` | keep `4096`, or lower it to what your machine can carry | Counts players and relay legs together. Keep the file-descriptor limit above twice this value (the systemd unit sets 16384). |
| `-max-conns-per-addr` | keep `32` | Households and mobile carriers put many players behind one address; a low value locks them out. Behind a proxy without PROXY protocol every player looks like the proxy and this trips for everyone, so set up the proxy as described below. |
| `-max-req-rate` | keep `200` | A connection that sends more requests per second is closed. |
| `-max-udp-rate` | keep `1000`, never `0` | Per source address, shared by probes and relayed datagrams, with a one-second burst. Raise it only if the drop counters show real players being limited behind one NAT. |
| `-max-rooms`, `-max-player-rooms` | keep `1000` and `8`, or lower `-max-rooms` | Memory grows with rooms. Lower `-max-rooms` if you want a smaller server. |
| `-max-room-members` | keep `16` | The largest room. Relay use grows with the square of a room's size; a larger value only helps titles whose rooms are larger than the room kit's. |
| `-relay` | off unless you can give the bandwidth | See below. |
| `-relay-idle` | keep `600` | Closes a relay stream with no bytes either way. |
| `-relay-rate` | keep `1048576` | Bytes per second each way per relay stream, and per player's relayed datagrams. |
| `-relay-rate-total` | below your uplink, if you turn the relay on | Bytes per second through the relay in total. Off (0) by default. |
| `-relay-force` | off | A test setting. |
| `-no-peer-titles` | list titles that use no peer traffic | Those titles get no UDP probe and no relay, so nobody can use your server to carry their traffic. A `-title-rules` file does the same per title with `peer: false`, or turns off only the relay with `relay: false`. |
| `-udp-any-source` | off | It turns off the check that a UDP probe or relayed datagram comes from the player's own address, and weakens spoof protection. Turn it on only for a known multi-WAN or carrier NAT problem. |
| `-discover` | off | LAN discovery has no use on the internet. |
| `-medius` | off | No Medius protocol is implemented. |
| `-log-level` | `info` | Connects, hellos and disconnects. `warn` loses them; `debug` adds room and relay events and is for troubleshooting. |
| `-log-format` | `json` | One line per event, easy for tools and for fail2ban. |
| `-log-file` | set, and rotate it | The server does not rotate. Use logrotate with `copytruncate`, or restart after moving it. It is created with mode 0600. |
| `-trusted-proxies`, `-proxy-protocol` | only with a proxy you run | List only your own proxies. A list such as `0.0.0.0/0` lets any client claim any address. |

### The relay

`-relay` carries traffic between players who cannot reach each other directly. It is off by default and costs the host's
bandwidth. On a public server, think before you turn it on:

- **Cap its bandwidth.** `-relay-rate` (1 MiB/s by default) bounds each stream in each direction and each player's relayed
  datagrams; `-relay-rate-total` (off by default) bounds the relay as a whole. Set the total below your uplink, or below what
  your monthly transfer allowance can carry, before you turn the relay on. A stream over a cap is slowed and a datagram over
  it is dropped. A rate cap does not bound the monthly total: watch `relay_bytes`, `relay_throttled_bytes` and
  `relay_dropped_bytes` in `/api/stats`.
- **Size it for full rooms.** Rooms are at most `-max-room-members` (16) members, and in a relayed room every member sends to
  every other through the server. The default `-relay-rate` carries a full room's game states of up to about 1160 bytes at 60
  a second per member; one such room at 250-byte states is about 29 Mbit/s each way.
  [Relay settings for a full room](room-kit.md#relay-settings-for-a-full-room) has the formula and a table.
- **Anyone who joins a room can use it** with the other room members.
- **Titles that do not need it** can be excluded with `-no-peer-titles`, or with `relay: false` in `-title-rules`.
- It carries any payload that fits one UDP datagram; see [Real-time titles such as rollback](api.md#real-time-titles-such-as-rollback).

Without the relay, players who cannot punch through their routers cannot connect to each other. That is a reasonable choice
for a server you cannot afford to carry traffic for.

## Network

- **Publish only TCP and UDP 36100.** The status page, the admin API and the Medius port are not for the internet. Each
  player's P2P port is on the players' machines, not yours.
- **UDP must arrive with the player's own source address.** Publish UDP straight to the host. A proxy or port forwarder that
  rewrites the source makes every probe refused. With Docker, if players all appear to come from the host or gateway, use
  [`docker-compose.host.yml`](../docker/docker-compose.host.yml) (Linux, host networking) so the container sees real addresses.
- **A reverse proxy fronts the TCP port only**, with PROXY protocol, and only if you need one; UDP is not proxied. The
  proxy examples are in [deploy/](../deploy/README.md); only the Traefik one has been run.
- **`-public-rooms` publishes names despite the token.** With it on, `/api/rooms` answers anyone who reaches the status
  listener with the version, the client count and every public-room member's online ID; the token still guards the
  other paths. Fetch it without `?token=` so the token does not end up in a cache key or log. This is how players watch
  your rooms in the app; see [Letting players watch your rooms](operating.md#letting-players-watch-your-rooms).
- **The status page can be fronted by a proxy** if you want it reachable: keep the token on, and keep it off the public
  game port. Cloudflare's ordinary proxy cannot carry the game port.

## Run it as an unprivileged service

- **systemd:** [`deploy/open-net.service`](../deploy/open-net.service) already uses `DynamicUser`, `NoNewPrivileges`,
  `ProtectSystem=strict`, `PrivateTmp` and more, and `LimitNOFILE=16384`. Keep them.
- **Docker or Podman:** the compose files run as user 10001 with `cap_drop: [ALL]`, `no-new-privileges` and a read-only root
  file system. A log file needs a volume. The game port is above 1024, so no capability is needed.
- **Firewall:** allow 36100/tcp and 36100/udp, and nothing else inbound for open-net. Commands are in
  [running.md](running.md#firewall).
- **Do not run it as root.**

## Watch it

- `/api/stats` (needs `-http` and the token) reports the version, the limits in force, `relay_bytes` (and what the relay caps held back or dropped), TCP refusals and the
  `udp_drops` counters (`rate_limit`, `source_capacity`, `malformed`, `unauthorized`, `source_mismatch`, `relay_disabled`, `write_error`, `discover_refused`, `relay_no_pass`, `relay_rate`; see [udp-guardrails.md](udp-guardrails.md#drop-counters)). A steady rise in
  `rate_limit` from real players behind one NAT means the UDP allowance is too low; a spike of `malformed` or `unauthorized`
  from nowhere you know is scanning.
- `GET /healthz` on the status listener, with the token, reports whether both serving loops are active; use it with a
  supervisor ([restarts.md](restarts.md)). It is a liveness check, not a test that games work.
- **Warn lines** in the log include connection refusals, request-rate closes, taken names and UDP probes from a different
  address. Refused passes are logged when pass settings are enabled. [Logging](running.md#logging) lists which warnings
  are limited and which counters exist.

### Handling abuse

- **Game TCP** defaults to 32 open connections per IPv4 address or IPv6 /64 and 4096 in total, including relay legs.
  A game control connection closes when it exceeds 200 requests in a one-second window. In connect-pass mode, unsigned
  connections also have separate caps (four per source, 64 total). Pass authentication defaults to two connections per account.
- **Game UDP** defaults to 1000 datagrams per second per IPv4 address or IPv6 /64, with a burst of 1000. Excess datagrams
  are dropped. Players sharing a source address share its allowance. [UDP guardrails](udp-guardrails.md) has the settings and counters.
- **Invite-code checks** close the offending connection after five wrong codes on it or 20 from its source in a minute. A room
  owner can kick a member, who can rejoin if the normal join checks pass (in an invite-only room, with the code).
- **Admin**, if enabled, accepts up to eight open connections per source and 32 in total. Repeated refused requests from
  a source increase the delay before the error response, up to five seconds.
- **Operator actions** include lowering the [connection and rate limits](#settings) or blocking a verified source at the
  firewall or proxy that sees it (game and UDP bans are not covered by the fail2ban example). An operator can add an account to the configured `-pass-revoked-file` and
  reload the settings. The optional [fail2ban example](fail2ban.md) starts disabled and covers repeated HTTP status-token refusals.

## Docker Compose

[`docker/docker-compose.public.yml`](../docker/docker-compose.public.yml) applies these settings to a container: non-root, no
capabilities, a read-only root, limits, a health check, rotated JSON logs, the status page on localhost with a token, and
the relay, discovery and Medius off. [public-compose.md](public-compose.md) says what each setting is for and what the file
does not do.

## Upgrades and restarts

Rooms and scores live in memory, so every restart disconnects everyone and empties the boards, unless `-db file:PATH` keeps
the scores. Pick a quiet time, stop the server (SIGTERM closes the listeners, saves the score file if you use one and exits),
start the new version, and players reconnect when their game next goes online. Rooms are not saved. Keep copies of your settings, token and key files, and the ban file if you use one. Check the [changelog](../CHANGELOG.md) for protocol changes before you upgrade.

## What to tell your players

- That the server is unofficial fan work and is not affiliated with Sony, and that they must bring their own game.
- That other players in a room see their IP address.
- That names are not protected: anyone can use any name that is not currently connected.
- What you log and how long you keep it.
- What you do when someone abuses the server: for example, that you block addresses at the firewall.

## Not checked

This page is written from the flags, the protocol, the security notes and the example files. It has not been checked against
a server on the open internet, under attack, or under a real relay load. The default limits are an initial choice, not a
measured capacity ([udp-guardrails.md](udp-guardrails.md)). The Windows server binary is cross-built and has not been run by
us; its tests run on Windows in CI.
