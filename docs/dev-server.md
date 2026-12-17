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
- [Moving to a real title](#moving-to-a-real-title)
- [Kits that use it](#kits-that-use-it)

## Two-minute start

1. Run the server binary (a [release](https://github.com/undecuple/open-net/releases), or `go run .` in `server/`) with `dev`:

   ```sh
   open-net dev
   ```

   It prints a banner with the address, the status page and the lines below. Leave it running.

2. Give the game these settings. The [pair kit](pair-kit.md) and the desktop app's Play read the same names:

   ```sh
   PSNR_SERVER=127.0.0.1:36100
   PSNR_TITLE=DEVL00001_00
   ```

3. Run the game twice. The first copy hosts and shows a room code; the second joins with it:

   ```sh
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./your-game
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 PSNR_ROOM=<room code> ./your-game
   ```

4. Watch it at `http://127.0.0.1:36101/`: players, rooms (a pair kit room is invite-only, so it is counted but not listed) and
   relay traffic. The server's own log, at debug level, is on the terminal.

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

There is no room kit in this repository yet; the [C client](sdk-guide.md) has the room calls directly.
