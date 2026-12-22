# The development server

`open-net dev` starts a throwaway open-net server on your PC with no settings, no token and no title request, so you can run
your game twice and test its online play. It is for a developer adding online play to a port. It is not a server to run
for other people: for that see [Running the server](running.md).

## Contents

- [Two-minute start](#two-minute-start)
- [What it turns on](#what-it-turns-on)
- [Flags](#flags)
- [Two PCs on one network](#two-pcs-on-one-network)
- [Development titles](#development-titles)
- [Testing on a bad network](#testing-on-a-bad-network)
- [Moving to a real title](#moving-to-a-real-title)
- [Kits that use it](#kits-that-use-it)

## Two-minute start

1. Use [v0.18.0 or later](README.md#which-build-to-use). From the checkout root run `go run ./server dev`
   or, if you already built and installed the current server, run

   ```sh
   open-net dev
   ```

   It prints a banner with the address, the status page and the lines below. Leave it running.

2. Give the game these settings. The [pair kit](pair-kit.md) and the desktop app's Play read the same names:

   ```sh
   PSNR_SERVER=127.0.0.1:36100
   PSNR_TITLE=DEVL00001_00
   ```

3. Start the host in one terminal. In a second terminal, set `ROOM_CODE` to the printed code before
   starting the guest. These examples use the pair or room kit’s environment helpers, which read a code or a room
   number from `PSNR_ROOM`. A game on the core client’s `psnr_env_room64` reads only a room number there, not a code
   (the desktop app’s Play passes a number too); the banner shows that form as well.

   ```sh
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./your-game
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 PSNR_ROOM="$ROOM_CODE" ./your-game
   ```

4. Watch it at `http://127.0.0.1:36101/`: players, rooms (a pair kit room is invite-only, so it is counted but not listed) and
   relay traffic. The server's own log, at debug level, is on the terminal.

**No game to try yet?** The pair chat example can play the game's part. On Linux with a C compiler, build it from the
checkout root and run one copy in each of two more terminals, with the address the banner printed. Replace `CODE` with
the room code the host prints:

```sh
cc -std=c11 -Wall -Wextra -pedantic -D_POSIX_C_SOURCE=200112L -Iclient client/examples/pair/pair_chat.c client/psnr.c client/psnr_peer.c client/psnr_pair.c -o pair_chat
PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./pair_chat host
PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./pair_chat join CODE
```

A line typed in one terminal appears in the other. That checks the example, not your game's integration.

Press Ctrl-C to stop. The server closes cleanly. It wrote nothing to disk and everything it knew, rooms and scores, is gone.

## What it turns on

| Setting | In `open-net dev` |
|---|---|
| Address | `127.0.0.1`, TCP and UDP on the same port: 36100, or the next free one of the following ten (the banner says which) |
| Status page | `127.0.0.1` on the game port plus 1, with no token, reachable from this PC only; `/api/rooms` is on (`-public-rooms`) |
| Relay | on, so a pair that cannot punch through falls back to it; every stream goes through it only with `-relay-force` |
| Development titles | on (`-dev-titles`) |
| Log | debug level, text format, on the terminal |
| Scores | in memory (`-db memory`): gone when the server stops |
| Sign-in | none: no pass, no admin API, no token |
| Limits | the normal ones |

It does not read settings from the environment, and it refuses to start if one is set: an `OPEN_NET_` variable (such as
`OPEN_NET_HTTP_TOKEN`) in the environment looks like a production server's settings, and starting a test server on top of them
is an accident waiting to happen. It names the variables, never their values. Unset them, or add `-ignore-env` if you know
why they are there. The game's own `PSNR_SERVER`, `PSNR_TITLE` and `PSNR_ROOM` are not settings of the server and are never
a reason to refuse.

## Flags

| Flag | Default | What it does |
|---|---|---|
| `-port N` | 36100 | The game port, TCP and UDP. The status page uses N+1. If either is busy the next ten ports are tried and the banner names the one used. |
| `-lan` | off | Listen on every network interface, not only this PC. See below. |
| `-relay-force` | off | Send every stream through the relay, to test the relay path from one PC (see [`-relay-force`](running.md#flags)). |
| `-ignore-env` | off | Start although `OPEN_NET_` settings are in the environment. They are still not read. |

## Two PCs on one network

`open-net dev -lan` listens on `0.0.0.0` so a game on a second PC can reach it. Then the second PC uses this PC's address in
`PSNR_SERVER` (for example `PSNR_SERVER=192.168.1.20:36100`).

**Warning:** with `-lan`, anyone who can reach this PC on that port can join, make rooms and use the relay, and there is no
sign-in. The banner says so too. Use it on a network you trust, such as your own home network, with the firewall as it is. The
status page stays on `127.0.0.1` and shows the players' online IDs only to this PC. `-lan` is not a way to run a public server:
for that use [Running a server that the internet can reach](public-server.md).

## Development titles

A title is the communication ID a game sends in HELLO. A development title is the reserved prefix `DEVL`, five digits and
`_00`, the shape of an NP communication ID: `DEVL00001_00`, up to `DEVL99999_00`. Use any of them: two games, or two builds of
one, with different IDs never see each other's rooms or scores. No request and no row in `titles.tsv` is needed.

- **`open-net dev` accepts them.** A normal server accepts them only with `-dev-titles` (`OPEN_NET_DEV_TITLES`, off by default), so
  a game left on a development ID cannot reach a public server by accident.
- **Refused without the flag.** A HELLO with a title that starts with `DEVL` gets ERROR 1 (bad request), the same code as an
  empty title, and the server logs `hello refused` with the reason (development titles are off). A malformed `DEVL` title
  (`DEVL1`, `DEVL00001_01`, `DEVLABCDE_00`) is refused the same way even with the flag: the prefix is reserved, so a typo is
  not turned into a title. Nothing else changes for the title and no new wire message or error code is added
  ([protocol](protocol.md#11-errors)).
- **Marked.** `/api/stats` and `/api/rooms` mark a room of a development title `"dev": true`, and `/api/stats` marks its
  boards the same way.

## Testing on a bad network

Use a `nightly` build for `netem`. First confirm that both players can exchange traffic on a clean connection.

Two copies of a game on one PC see a perfect network: no delay and no loss, so lag and loss bugs hide. `open-net netem` is a
small UDP proxy that puts them back. It holds each datagram back for a delay with a random jitter around it, and drops a share
of them, in both directions. It needs no root and no settings, and listens on `127.0.0.1` only unless `-lan` is given.

```sh
open-net netem -listen 127.0.0.1:36200 -to 127.0.0.1:36100 -delay 80ms -jitter 20ms -loss 2%
```

It prints its settings and runs until Ctrl-C, then prints how many datagrams it passed and dropped each way.

### Between two game copies and `open-net dev`

The game sends its UDP to the server's port, the same port as its TCP connection, so netem takes the server's place: it
listens on its own port, passes UDP on to `open-net dev` with the delay and loss, and passes TCP on the same port through
unchanged. Peer traffic goes through the server only on the relay path, so force it:

1. Start the server: `open-net dev` (port 36100).
2. Start the proxy in a second terminal. Its defaults are `-listen 127.0.0.1:36200 -to 127.0.0.1:36100`, so with `open-net dev`
   on its default port only the impairment is needed:

   ```sh
   open-net netem -delay 80ms -jitter 20ms -loss 2%
   ```

3. Run both copies against the proxy’s port. Set `ROOM_CODE` from the new host and force relay
   ([pair kit](pair-kit.md) and [room kit](room-kit.md): `PSNR_PAIR_RELAY=only`):

   ```sh
   PSNR_SERVER=127.0.0.1:36200 PSNR_TITLE=DEVL00001_00 PSNR_PAIR_RELAY=only ./your-game
   PSNR_SERVER=127.0.0.1:36200 PSNR_TITLE=DEVL00001_00 PSNR_PAIR_RELAY=only PSNR_ROOM="$ROOM_CODE" ./your-game
   ```

Every datagram between the copies now crosses the proxy twice (game to server, server to the other game), so with
`-delay 80ms` a one-way trip takes about 160 ms and a round trip about 320 ms, and `-loss 2%` loses about 4% of them. To give
the two copies different networks, run two proxies on two ports, both with `-to 127.0.0.1:36100`, and point one copy at each.

Without `PSNR_PAIR_RELAY=only`, two copies on one PC punch straight to each other's `127.0.0.1` port and their game traffic goes
around the proxy; only their traffic with the server (UDP probes) is affected. The TCP connection is never delayed or dropped:
TCP resends lost data itself, and the game's server calls are not what this tests.

### Flags

| Flag | Default | What it does |
|---|---|---|
| `-listen ADDR` | `127.0.0.1:36200` | Where the game sends. UDP, and TCP on the same port unless `-tcp=false`. Port 0 picks a free port (the banner names it). |
| `-to ADDR` | `127.0.0.1:36100` | Where datagrams are passed on to: `open-net dev`'s default port. |
| `-delay D` | 0 | How long each datagram is held back, each way, such as `80ms`. At most `10s`. |
| `-jitter D` | 0 | A random change to the delay, up to this much either way, such as `20ms`: each datagram is held from delay minus jitter to delay plus jitter, so datagrams can arrive out of order. At most `-delay`. |
| `-loss P%` | 0% | The share of datagrams dropped, each way, from `0%` to `100%` (`2` and `2%` are the same). |
| `-seed N` | 1 | The seed of the random generator. The same seed and the same traffic drop and delay the same datagrams, so a run can be repeated; change it for another pattern. |
| `-lan` | off | Allow `-listen` and `-to` addresses that are not loopback. Without it netem refuses to start on one, such as `0.0.0.0` or an empty host. With it anyone who can reach the port can send through the proxy; the banner warns. |
| `-tcp` | on | Pass TCP on the `-listen` port to `-to` unchanged. `-tcp=false` leaves TCP alone, for two programs that only talk UDP. |

Addresses are IP addresses (or `localhost`) and a port; IPv6 is written `[::1]:36200`.

**How it works.** Each game socket that sends to the proxy gets a socket of its own towards `-to`, so the server sees one
address per game socket, as it would behind a router, and its replies come back to the game from the `-listen` address. A game
socket with no traffic in either direction for two minutes is forgotten; if it sends again it gets a new socket towards `-to`, so
the server sees a new source address. At most 256 game sockets are served at once, and at most 4096 datagrams are held back per
direction of each (the limit counts datagrams, not bytes: with `-lan` and a long `-delay`, a sender can make the proxy hold a lot
of memory); more are dropped and counted. Each direction of each game socket draws from its own stream of the seeded generator,
numbered in the order the game sockets were first seen, so the same seed, the same traffic and the same order of first datagrams
repeat the pattern. A game socket forgotten and seen again takes a new number.
The code is `server/netem.go`.

## Moving to a real title

A development title is for development. When the game is ready for other people, send the title as a communication ID of the
game itself and ask for it to be checked as described in [Requesting a title](title-requests.md), then switch `PSNR_TITLE` to
it. Nothing else in the game changes: rooms, scores and the relay work the same way. Scores, rooms and room data are scoped to
the title, so those made under `DEVL00001_00` do not carry over.

## Kits that use it

- [The pair kit](pair-kit.md): a host's room code, UDP punching with a relay fallback, a build check. `PSNR_PAIR_RELAY=only`
  with `open-net dev` tests the relay path from one PC.
- [The lockstep kit](lockstep-kit.md): delay-based input exchange on top of the pair kit, with desync detection.
- [Add open-net to a ps3recomp port](recomp-quickstart.md): the one-page start for a ps3recomp port. Its bridge sends the
  game's own communication ID, not `PSNR_TITLE`; `open-net dev` accepts that too (any title is accepted), so `DEVL` titles are for
  games that choose their own ID.
- [Integrating](integrating.md): the other ways to add online play.
- [The room kit](room-kit.md) supports up to 16 players. Use its [chat example](../client/examples/pair/room_chat.c) for membership and routing, or use the [C client](sdk-guide.md) directly for custom room handling.
