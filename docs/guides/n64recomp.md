# Start guide: N64Recomp ports

One page for a developer whose game is an [N64Recomp](https://github.com/N64Recomp/N64Recomp) port: what open-net gives
that toolkit today, five steps to two players in a room, and where to ask. Every line points to the page or the
[features list](../features.md) row it rests on; this page promises nothing beyond them.

## What open-net gives an N64Recomp port today

There is **no N64Recomp adapter**: open-net maps none of a Nintendo game's calls, and an adapter for the netplay or online
calls of Nintendo recompilations is a later item that has not started. It will not include a Nintendo online service,
accounts or keys (`platform-nintendo` in [Platforms](../features.md#platforms), status *later*). Nothing on this page has
been run with an N64Recomp port.

What a port can use today is the general part: the C client and the kits built on it, added to the port's own code.

| What | Where | Status |
|---|---|---|
| The C client: two files (`psnr.c`, `psnr.h`), no dependencies, no threads | `client-c` in [Client](../features.md#client) | available |
| Rooms, joined by an 8-character invite code | `rooms-basic`, `rooms-codes` in [Rooms and matchmaking](../features.md#rooms-and-matchmaking) | available |
| UDP hole punching, and a relay when punching fails and the server runs with `-relay` | `net-punch`, `net-relay` in [Network](../features.md#network) | available |
| Leaderboards, through the C client | `scores-boards` in [Leaderboards](../features.md#leaderboards) | available |
| Two players in a few calls: a room code, punching with relay fallback, a build check | [The pair kit](../pair-kit.md) | [`client-pair`](../features.md#client) · v0.18.0 |
| Delay-based input lockstep for a deterministic game, with a desync report | [The lockstep kit](../lockstep-kit.md) | [`client-lockstep`](../features.md#client) · delay mode; rollback partial ([`client-rollback`](../features.md#client)) |
| Up to 16 players, unreliable datagrams to one member or all | [The room kit](../room-kit.md) | [`client-room`](../features.md#client) · v0.18.0 |
| A local server with no settings for testing a game twice on one PC | [The development server](../dev-server.md) | [`dev-local`](../features.md#testing-and-ci) · v0.18.0 |

**The kit to use** depends on the game. For two players exchanging controller input, the
[lockstep kit](../lockstep-kit.md) on the [pair kit](../pair-kit.md): both copies run the whole game and only inputs
travel, so the game must be deterministic, bit for bit, from the same build, settings and save
([What lockstep needs from a game](../lockstep-kit.md#what-lockstep-needs-from-a-game)). The lockstep kit is for two players
only ([Limits](../lockstep-kit.md#limits)); for three or more, the [room kit](../room-kit.md) moves the datagrams and the port
writes its own netcode on top.

A real-world example of the lockstep path is OnlineShao, on another toolkit: a fork of the OpenShao PC port of an original
Xbox game that exchanges controller input in delay-based lockstep over open-net's C client, with room codes, punching and the
relay. Its [Netplay](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/NETPLAY.md)
page lists what it had to pin down to make a recompiled game deterministic (clocks, the boot random seed, thread
scheduling), and its [Playing online](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/PLAYING-ONLINE.md)
page calls online play an early test.

## Five steps to two players in a room

Keep the server running in its own terminal. Use separate terminals for the host and guest. In the guest terminal, set `ROOM_CODE` to the code printed by the current host before joining.

1. **Start a development server.** From a [current checkout](../README.md#which-build-to-use), run
   `go run ./server dev` at the repository root and leave it running. It listens on `127.0.0.1:36100` with the relay and the
   status page on, and accepts the `DEVL` development titles
   ([The development server](../dev-server.md#two-minute-start)).
2. **Try the kit without the game.** The lockstep demo is a two-player program for two terminals
   ([A minimal loop](../lockstep-kit.md#a-minimal-loop),
   [`lockstep_demo.c`](../../client/examples/pair/lockstep_demo.c); POSIX only). From the repository root:

   ```sh
   cc -std=gnu11 -Wall -Wextra -Iclient client/examples/pair/lockstep_demo.c client/psnr.c client/psnr_peer.c \
      client/psnr_pair.c client/psnr_lockstep.c -o lockstep_demo
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./lockstep_demo host        # prints an invite code
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./lockstep_demo join "$ROOM_CODE"
   ```

3. **Add the kit to the port's build.** Compile `psnr.c`, `psnr_peer.c`, `psnr_pair.c` and `psnr_lockstep.c` with the port
   (with GCC or Clang in a gnu mode, such as `-std=gnu11`), or with CMake FetchContent link `psnr::lockstep_sources`
   ([Compile the client with FetchContent](../sdk.md#compile-the-client-with-fetchcontent),
   [C client: build and install](../sdk.md#c-client-build-and-install)). The client is MIT; keep its copyright lines
   ([Licences and credits](../recomp-quickstart.md#licences-and-credits)).
4. **Connect, then exchange inputs.** Read the settings with `psnr_pair_config_from_env`, set the player's name and a
   32-byte compat key (a hash of the build and of the settings that change the simulation), start the pair and step it until
   `PSNR_PAIR_READY`; the host shows its room code. Then start a lockstep on the pair and, every frame, add this player's
   input, wait for both inputs, run the frame with them as player 1 and player 2, and end the frame with a state hash when
   asked ([The pair kit](../pair-kit.md#a-minimal-use), [The compat key](../pair-kit.md#the-compat-key),
   [A minimal loop](../lockstep-kit.md#a-minimal-loop)). Where a frame begins and where controller state is read is the
   port's own code; the kit knows nothing about N64Recomp.
5. **Run the port twice** with the environment lines the development server prints. The first copy hosts and shows a
   room code; the second joins with it ([Two-minute start](../dev-server.md#two-minute-start)):

   ```sh
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./your-port
   PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 PSNR_ROOM="$ROOM_CODE" ./your-port
   ```

   The status page at `http://127.0.0.1:36101/` shows the two players; the kit's room is invite-only, so it is counted but
   not listed ([Two-minute start](../dev-server.md#two-minute-start)). `PSNR_PAIR_RELAY=only` tests the relay path from one
   PC ([Kits that use it](../dev-server.md#kits-that-use-it)).

Then: a second PC on the same network with `open-net dev -lan`
([Two PCs on one network](../dev-server.md#two-pcs-on-one-network)), a title of the game's own instead of `DEVL00001_00`
([Moving to a real title](../dev-server.md#moving-to-a-real-title)), and the
[acceptance checks](../integrating.md#acceptance-checks-before-claiming-a-title-works) before calling it working.
`PSNR_TITLE` reads only the NP shape (four capital letters, five digits, `_` and two digits), although the server accepts any
ID of up to 12 bytes (`platform-pc` in [Platforms](../features.md#platforms); the shape is in [Started by the desktop app](../sdk-guide.md#started-by-the-desktop-app)).

## Where to ask

- **Questions and help:** the Discord server's forum, linked from the [README](../../README.md#more).
- **A bug in open-net or its kits:** an [issue](https://github.com/undecuple/open-net/issues/new/choose).
- **An adapter for N64Recomp:** it is the `platform-nintendo` row ([Platforms](../features.md#platforms)); a
  [feature request](https://github.com/undecuple/open-net/issues/new?template=feature_request.yml) can say what your port
  needs.
- **A title to be named or checked:** a [title request](../title-requests.md#what-to-send).
- **A security problem:** privately, as [SECURITY.md](../../SECURITY.md) says, not in an issue.
