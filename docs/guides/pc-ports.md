# Start guide: PC ports

One page for a developer of a PC port or a mod that is not a ps3recomp port: a hand decompilation, a port from another
recompiler, or a PC game of its own. It says what open-net gives such a port today, five steps to two players in a room,
and where to ask. Every line points to the page or the [features list](../features.md) row it rests on; this page
promises nothing beyond them.

## What open-net gives a PC port today

The server already takes any game: it accepts any non-empty title ID of up to 12 bytes. What is planned for PC ports is
this guide and the C client's `PSNR_TITLE` accepting any such ID; today `PSNR_TITLE` reads only the NP shape, four capital
letters, five digits, `_` and two digits (`platform-pc` in [Platforms](../features.md#platforms), status *planned*; the shape is in
[Started by the desktop app](../sdk-guide.md#started-by-the-desktop-app)). The
port adds online play in its own code, with the C client or a kit on it.

| What | Where | Status |
|---|---|---|
| The C client: one file, no dependencies, no threads | `client-c` in [Client](../features.md#client) | available |
| Rooms and search, room and member data | `rooms-basic`, `rooms-data` in [Rooms and matchmaking](../features.md#rooms-and-matchmaking) | available |
| Rooms joined by an 8-character invite code | `rooms-codes` in [Rooms and matchmaking](../features.md#rooms-and-matchmaking) | available |
| Compatibility keys, so search shows only rooms of the same build and mods | `rooms-compat` in [Rooms and matchmaking](../features.md#rooms-and-matchmaking) | available |
| Leaderboards | `scores-boards` in [Leaderboards](../features.md#leaderboards) | available |
| UDP hole punching, and a relay when punching fails and the server runs with `-relay` | `net-punch`, `net-relay` in [Network](../features.md#network) | available |
| Two players in a few calls: a room code, punching with relay fallback, a build check | [The pair kit](../pair-kit.md) | no feature row; its tests are listed in the [code map](../code-map.md#c-and-python-clients-client) |
| Delay-based input lockstep for a deterministic game, with a desync report | [The lockstep kit](../lockstep-kit.md) | no feature row; delay mode only, rollback is declared, not implemented ([Limits](../lockstep-kit.md#limits)) |
| Up to 8 players, unreliable datagrams to one member or all | [The room kit](../room-kit.md) | no feature row; see the [code map](../code-map.md#c-and-python-clients-client) |
| A local server with no settings for testing a game twice on one PC | [The development server](../dev-server.md) | no feature row; `open-net dev` |

**The kit to use** ([Choose an integration path](../integrating.md#choose-an-integration-path)):

| Your port | Use |
|---|---|
| Two players who need a session: a room code, punching, relay fallback, a build check | The [pair kit](../pair-kit.md) |
| A deterministic game where only inputs should travel | The [lockstep kit](../lockstep-kit.md) on the pair kit; read [What lockstep needs from a game](../lockstep-kit.md#what-lockstep-needs-from-a-game) first. Two players only. |
| Up to 8 players | The [room kit](../room-kit.md); the port writes its own netcode on its datagrams |
| A game that keeps its original lobby or online calls (a hand decompilation, a custom HLE layer) | The C client in your own adapter: [Write your own runtime adapter](../runtime-adapter.md) |
| A title with its own game server | open-net beside it, for rooms and leaderboards only: [Running open-net beside a title's own server](../side-service.md) |

A real-world example of the lockstep path is OnlineShao: a fork of the OpenShao PC port of an original Xbox game, made by
static recompilation, that exchanges controller input in delay-based lockstep over open-net's C client, with room codes,
punching and the relay. It uses its own lockstep code over the vendored C client, not the lockstep kit. Its
[Netplay](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/NETPLAY.md) page lists
what it had to pin down to make a recompiled game deterministic (clocks, the boot random seed, thread scheduling), and its
[Playing online](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/PLAYING-ONLINE.md)
page calls online play an early test.

## Five steps to two players in a room

1. **Start a development server.** Run `open-net dev` (a [release](https://github.com/undecuple/open-net/releases), or
   `go run . dev` in `server/` of a checkout) and leave it running. It listens on `127.0.0.1:36100` with the relay and the
   status page on, and accepts the `DEVL` development titles ([The development server](../dev-server.md#two-minute-start)).
2. **Try the kit without the game.** From the repository root, build the pair kit's example and run it twice
   ([A minimal use](../pair-kit.md#a-minimal-use), [`pair_chat.c`](../../client/examples/pair/pair_chat.c); POSIX only).
   [`lockstep_demo.c`](../../client/examples/pair/lockstep_demo.c) (add `client/psnr_lockstep.c`) and
   [`room_chat.c`](../../client/examples/pair/room_chat.c) (`client/psnr_room.c` instead of `client/psnr_pair.c`) work the
   same way:

   ```sh
   cc -std=gnu11 -Wall -Wextra -Iclient client/examples/pair/pair_chat.c client/psnr.c client/psnr_peer.c \
      client/psnr_pair.c -o pair_chat
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./pair_chat host        # prints an invite code
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./pair_chat join <room code>
   ```

3. **Add the kit to the port's build.** Compile `psnr.c`, `psnr_peer.c` and the kit's file with the port, with GCC or
   Clang in a gnu mode such as `-std=gnu11`; or with CMake FetchContent link `psnr::pair_sources`,
   `psnr::lockstep_sources` or `psnr::room_sources`
   ([Compile the client with FetchContent](../sdk.md#compile-the-client-with-fetchcontent),
   [C client: build and install](../sdk.md#c-client-build-and-install), [Windows](../sdk.md#windows)). The client itself builds
   with MSVC (CI compiles and links it, and never runs it); the kit files say they also build on Windows, but nothing in this
   repository builds them with MSVC yet. The client is MIT; keep its copyright lines ([Licences and credits](../recomp-quickstart.md#licences-and-credits)).
4. **Connect.** Read the settings with `psnr_pair_config_from_env` (or `psnr_room_config_from_env`), set the player's
   name and a 32-byte compat key (a hash of the build and of the settings that must match), start the kit and step it until
   it is ready; the host shows its room code. Then send and receive the game's datagrams, or start a lockstep on the pair
   ([The pair kit](../pair-kit.md#a-minimal-use), [The compat key](../pair-kit.md#the-compat-key),
   [The room kit](../room-kit.md#a-minimal-use), [A minimal loop](../lockstep-kit.md#a-minimal-loop)).
5. **Run the port twice** with the environment lines the development server prints. The first copy hosts and shows a
   room code; the second joins with it ([Two-minute start](../dev-server.md#two-minute-start)):

   ```sh
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./your-port
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 PSNR_ROOM=<room code> ./your-port
   ```

   The status page at `http://127.0.0.1:36101/` shows the two players; the kit's room is invite-only, so it is counted but
   not listed ([Two-minute start](../dev-server.md#two-minute-start)). `PSNR_PAIR_RELAY=only` tests the relay path from one
   PC ([Kits that use it](../dev-server.md#kits-that-use-it)).

Then: a second PC on the same network with `open-net dev -lan`
([Two PCs on one network](../dev-server.md#two-pcs-on-one-network)), a title of the game's own instead of `DEVL00001_00`
([Moving to a real title](../dev-server.md#moving-to-a-real-title)), the desktop app's Play, which starts a saved game with
`PSNR_SERVER`, `PSNR_TITLE` and `PSNR_ROOM` ([Started by the desktop app](../sdk-guide.md#started-by-the-desktop-app)), and
the [acceptance checks](../integrating.md#acceptance-checks-before-claiming-a-title-works) before calling it working.

## Where to ask

- **Questions and help:** the Discord server's forum, linked from the [README](../../README.md#more).
- **A bug in open-net or its kits:** an [issue](https://github.com/undecuple/open-net/issues/new/choose).
- **Something a PC port needs that is missing:** the `platform-pc` row lists what is planned
  ([Platforms](../features.md#platforms)); a
  [feature request](https://github.com/undecuple/open-net/issues/new?template=feature_request.yml) can say what else.
- **A title to be named or checked:** a [title request](../title-requests.md#what-to-send).
- **A security problem:** privately, as [SECURITY.md](../../SECURITY.md) says, not in an issue.
