# Start guide: Xbox 360 recompilations

One page for a developer whose game is an Xbox 360 recompilation, for example a port built with
[ReXGlue](https://github.com/rexglue/rexglue-sdk) or [XenonRecomp](https://github.com/hedge-dev/XenonRecomp): what open-net
gives these ports today, five steps to two players in a room, and where to ask. Every line points to the page or the
[features list](../features.md) row it rests on; this page promises nothing beyond them.

## What open-net gives an Xbox 360 port today

There is **no adapter for the online calls of Xbox 360 recompilations**: open-net maps none of the
game's online calls, and such an adapter is a later item that has not started. It will not include an Xbox Live service,
accounts or keys
(`platform-xbox360` in [Platforms](../features.md#platforms), status *later*). open-net contains no code for ReXGlue or
XenonRecomp. A port built with ReXGlue uses it as its recompiler and runtime, and adds online play in the port's own code,
next to the recompiled game, with one of the two paths below. Nothing on this page has been run with an Xbox 360 port.

| What | Where | Status |
|---|---|---|
| The xlive listener: session register, search, join and leave for ports whose session code speaks the [sp00nznet/xlive](https://github.com/sp00nznet/xlive) session protocol | `net-xlive` in [Network](../features.md#network), [The xlive listener](../xlive.md) | partial: tested with a synthetic client only; no relay for the game's own traffic, no sign-in |
| The C client: two files (`psnr.c`, `psnr.h`), no dependencies, no threads | `client-c` in [Client](../features.md#client) | available |
| Rooms, joined by an 8-character invite code | `rooms-basic`, `rooms-codes` in [Rooms and matchmaking](../features.md#rooms-and-matchmaking) | available |
| UDP hole punching, and a relay when punching fails and the server runs with `-relay` | `net-punch`, `net-relay` in [Network](../features.md#network) | available |
| Two players in a few calls: a room code, punching with relay fallback, a build check | [The pair kit](../pair-kit.md) | [`client-pair`](../features.md#client) · v0.18.0 |
| Delay-based input lockstep for a deterministic game, with a desync report | [The lockstep kit](../lockstep-kit.md) | [`client-lockstep`](../features.md#client) · delay mode; rollback partial ([`client-rollback`](../features.md#client)) |
| Up to 16 players, unreliable datagrams to one member or all | [The room kit](../room-kit.md) | [`client-room`](../features.md#client) · v0.18.0 |
| A local server with no settings for testing a game twice on one PC | [The development server](../dev-server.md) | [`dev-local`](../features.md#testing-and-ci) · v0.18.0 |

**The kit to use:**

- **The port keeps the game's own network traffic** and only needs sessions found and joined: the
  [xlive listener](../xlive.md). The game's traffic still goes directly between the players, so their UDP must reach each
  other (a forwarded port, a LAN or a VPN); there is no relay for it ([What it does and does not do](../xlive.md#what-it-does-and-does-not-do)).
- **The port replaces the game's traffic with its own:** the [pair kit](../pair-kit.md) for two players, the
  [lockstep kit](../lockstep-kit.md) on it when the game is deterministic and only inputs should travel
  ([What lockstep needs from a game](../lockstep-kit.md#what-lockstep-needs-from-a-game)), or the [room kit](../room-kit.md)
  for up to 16 players. These get punching and the relay fallback ([pair kit](../pair-kit.md#relay-modes)).

A real-world example of the lockstep path is OnlineShao: a fork of the OpenShao PC port of an original Xbox (not Xbox 360)
game that exchanges controller input in delay-based lockstep over open-net's C client, with room codes, punching and the
relay. Its [Netplay](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/NETPLAY.md)
page lists what it had to pin down to make a recompiled game deterministic, and its
[Playing online](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/PLAYING-ONLINE.md)
page calls online play an early test.

## Five steps to two players in a room

Keep the server running in its own terminal. Use separate terminals for the host and guest. In the guest terminal, set `ROOM_CODE` to the code printed by the current host before joining.

1. **Start a development server.** From a [current checkout](../README.md#which-build-to-use), run
   `go run ./server dev` at the repository root and leave it running. It listens on `127.0.0.1:36100` with the relay and the
   status page on, and accepts the `DEVL` development titles ([The development server](../dev-server.md#two-minute-start)).
2. **Try the kit without the game.** From the repository root, build the pair kit's example and run it twice
   ([A minimal use](../pair-kit.md#a-minimal-use), [`pair_chat.c`](../../client/examples/pair/pair_chat.c); POSIX only). For
   the lockstep kit, [`lockstep_demo.c`](../../client/examples/pair/lockstep_demo.c) works the same way with
   `client/psnr_lockstep.c` added:

   ```sh
   cc -std=gnu11 -Wall -Wextra -Iclient client/examples/pair/pair_chat.c client/psnr.c client/psnr_peer.c \
      client/psnr_pair.c -o pair_chat
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./pair_chat host        # prints an invite code
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./pair_chat join "$ROOM_CODE"
   ```

3. **Add the kit to the port's build.** Compile `psnr.c`, `psnr_peer.c` and `psnr_pair.c` (and `psnr_lockstep.c`, or
   `psnr_room.c` for the room kit) with the port, with GCC or Clang in a gnu mode such as `-std=gnu11`; or with CMake
   FetchContent link `psnr::pair_sources`, `psnr::lockstep_sources` or `psnr::room_sources`
   ([Compile the client with FetchContent](../sdk.md#compile-the-client-with-fetchcontent),
   [C client: build and install](../sdk.md#c-client-build-and-install)). The client is MIT; keep its copyright lines
   ([Licences and credits](../recomp-quickstart.md#licences-and-credits)).
4. **Connect.** Read the settings with `psnr_pair_config_from_env`, set the player's name and a 32-byte compat key (a hash
   of the build and of the settings that must match), start the pair and step it until `PSNR_PAIR_READY`; the host shows
   its room code. Then send and receive the port's datagrams, or start a lockstep on the pair
   ([The pair kit](../pair-kit.md#a-minimal-use), [The compat key](../pair-kit.md#the-compat-key),
   [A minimal loop](../lockstep-kit.md#a-minimal-loop)).
5. **Run the port twice** with the environment lines the development server prints. The first copy hosts and shows a
   room code; the second joins with it ([Two-minute start](../dev-server.md#two-minute-start)):

   ```sh
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./your-port
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 PSNR_ROOM="$ROOM_CODE" ./your-port
   ```

   The status page at `http://127.0.0.1:36101/` shows the two players; the kit's room is invite-only, so it is counted but
   not listed ([Two-minute start](../dev-server.md#two-minute-start)).

`PSNR_TITLE` reads only the NP shape (four capital letters, five digits, `_` and two digits), although the server accepts
any ID of up to 12 bytes (`platform-pc` in [Platforms](../features.md#platforms); the shape is in
[Started by the desktop app](../sdk-guide.md#started-by-the-desktop-app)). When the port is ready for other people,
move off the development title ([Moving to a real title](../dev-server.md#moving-to-a-real-title)).

## The xlive path instead

`open-net dev` has no xlive listener ([Flags](../dev-server.md#flags)), so start a server by hand. On one PC
([Turning it on](../xlive.md#turning-it-on), [Running the server](../running.md#flags)):

```sh
open-net -addr 127.0.0.1:36100 -http 127.0.0.1:36101 -public-rooms -xlive 127.0.0.1:36000 -v
```

The port's session code connects to `127.0.0.1:36000` with the game's title ID, the player's XNADDR and a name; the host
registers its session, and the other copy searches and joins it ([The protocol, in our words](../xlive.md#the-protocol-in-our-words)).
sp00nznet/xlive's README shows a C++ client library with these calls; open-net was written from that protocol description
and has not been tested with that library ([The xlive listener](../xlive.md), `net-xlive` in
[Network](../features.md#network)). Each session is a room in a title named `XL` plus the title ID in hex, marked
`"xlive": true` in `/api/rooms`, and `/api/stats` counts xlive connections and sessions
([How it maps onto open-net](../xlive.md#how-it-maps-onto-open-net), [What it adds to the status views](../xlive.md#what-it-adds-to-the-status-views)).
The listener has no sign-in: do not make it reachable from the internet without knowing that anyone who reaches it can
register sessions and read the session list ([What it does and does not do](../xlive.md#what-it-does-and-does-not-do)).

## Where to ask

- **Questions and help:** the Discord server's forum, linked from the [README](../../README.md#more).
- **A bug in open-net, its kits or the xlive listener:** an [issue](https://github.com/undecuple/open-net/issues/new/choose).
- **An adapter for Xbox 360 recompilations:** it is the `platform-xbox360` row ([Platforms](../features.md#platforms)); a
  [feature request](https://github.com/undecuple/open-net/issues/new?template=feature_request.yml) can say what your port
  needs.
- **A security problem:** privately, as [SECURITY.md](../../SECURITY.md) says, not in an issue.
