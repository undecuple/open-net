# Start guide: ps3recomp ports

One page for a developer whose game is a [ps3recomp](https://github.com/sp00nznet/ps3recomp) port: what open-net gives
that toolkit today, five steps to two players in a room, and where to ask. Every line points to the page or the
[features list](../features.md) row it rests on; this page promises nothing beyond them. The full setup is in
[Add open-net to a ps3recomp port](../recomp-quickstart.md).

## What open-net gives a ps3recomp port today

ps3recomp already contains the bridge from its NP modules to open-net and a copy of open-net's C client, so a port mostly
starts it with the right settings ([quick start](../recomp-quickstart.md)). The server side of what the bridge uses:

| What | Feature row | Status |
|---|---|---|
| Matching2 rooms: search, create, join, leave, kick, room data, room messages | `rooms-basic`, `rooms-data` in [Rooms and matchmaking](../features.md#rooms-and-matchmaking) | available |
| Score leaderboards, kept in memory unless the host keeps a score file | `scores-boards` in [Leaderboards](../features.md#leaderboards) | available |
| The other players' addresses, UDP hole punching | `net-punch` in [Network](../features.md#network) | available |
| A relay for players who cannot reach each other, when the server runs with `-relay` | `net-relay` in [Network](../features.md#network) | available |
| The integration guide for ps3recomp ports and direct C/C++ adapters | `docs-integration` in [Documentation](../features.md#documentation) | available |

What the bridge maps, module by module, is in [What the bridge maps](../recomp-quickstart.md#what-the-bridge-maps). Not
covered: friends, presence and invites, PSN tickets or any proof of identity, voice audio and durable scores
([What you get, and what is not covered](../recomp-quickstart.md#what-you-get-and-what-is-not-covered)). The bridge's own
limits (among them one blocking connection attempt, no reconnect, 8 peers, no source check on relay datagrams and an old client
copy) are ps3recomp's, listed in
[Known limits of the stock bridge](../recomp-quickstart.md#known-limits-of-the-stock-bridge). The ps3recomp details were
read from its source at one commit, not from a game run ([quick start](../recomp-quickstart.md)).

## Five steps to two players in a room

1. **Check your ps3recomp revision.** It needs `libs/network/np_psnr.c` and the client copy in `libs/network/psnr/`, with
   ps3recomp#200 merged. ps3recomp's CMake already builds both: do not link a second `psnr.c`
   ([Requirements](../recomp-quickstart.md#requirements), [Build](../recomp-quickstart.md#build)).
2. **Add the launcher glue.** Settle the online settings first thing in `main()`, before anything calls `getenv`, and
   never default the player's name to the OS user name. The project template does not call `np_psnr_setup`, so a port
   started from it adds the glue ([Launcher glue](../recomp-quickstart.md#launcher-glue)).
3. **Start a development server.** From a [current checkout](../README.md#which-build-to-use), run
   `go run ./server dev` at the repository root and leave it running. It listens on `127.0.0.1:36100` with the relay and the status
   page on and no settings or token. It accepts the game's own communication ID like any other title, so the `DEVL`
   development titles are not needed here ([The development server](../dev-server.md#two-minute-start),
   [Run locally](../recomp-quickstart.md#run-locally)).
4. **Run the port twice**, each copy with its own name and P2P port. These are the environment lines for a port without
   glue of its own; with the glue from step 2, use its `--psnr` and `--username` flags instead
   ([Run locally](../recomp-quickstart.md#run-locally)):

   ```sh
   PS3_NET_ONLINE=1 PSNR_SERVER=127.0.0.1:36100 PS3_NP_ONLINE_ID=DevOne PS3_NET_P2P_PORT=3658 ./your-port
   PS3_NET_ONLINE=1 PSNR_SERVER=127.0.0.1:36100 PS3_NP_ONLINE_ID=DevTwo PS3_NET_P2P_PORT=3659 ./your-port
   ```

5. **Make a room in one copy and join it from the other** through the game's own online menu. The first copy prints
   `[psnr] connected to 127.0.0.1:36100 ...` and `created room <id> as member 1`, the second `joined room <id> as member 2`
   (room ids are random numbers), and the status page
   at `http://127.0.0.1:36101/` shows both players ([expected lines](../recomp-quickstart.md#run-locally),
   [what `open-net dev` turns on](../dev-server.md#what-it-turns-on)).

**The kit to use** is the bridge itself: it maps the NP calls the game already makes
([quick start](../recomp-quickstart.md)). A port that adds a two-player mode of its own, beside the NP modules, can use the
[pair kit](../pair-kit.md) next to the same `psnr.c`, the [lockstep kit](../lockstep-kit.md) on top of it for a
deterministic game, or the [room kit](../room-kit.md) for up to 16 players ([quick start](../recomp-quickstart.md)). A
real-world example of the lockstep path, on another toolkit, is OnlineShao: a fork of the OpenShao PC port of an original
Xbox game that exchanges controller input in delay-based lockstep over open-net's C client, with room codes, punching and
the relay. Its own docs call online play an early test
([Playing online](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/PLAYING-ONLINE.md),
[Netplay](https://github.com/undecuple/OnlineShao/blob/517075061aac2d0c8b05c03d815fa3bdf903eed6/docs/NETPLAY.md)).

Two copies on one PC are not a network test. Before calling a title working, go through the
[acceptance checks](../integrating.md#acceptance-checks-before-claiming-a-title-works) and report the
[test level](../title-requests.md#what-tested-means).

## Where to ask

- **Questions and help:** the Discord server's forum, linked from the [README](../../README.md#more).
- **A bug in open-net:** an [issue](https://github.com/undecuple/open-net/issues/new/choose); something that is also wrong in
  upstream may be worth reporting there too ([Contributing](../../CONTRIBUTING.md)).
- **A title to be named or checked:** a [title request](../title-requests.md#what-to-send).
- **A security problem:** privately, as [SECURITY.md](../../SECURITY.md) says, not in an issue.
- **A limit of the bridge itself** (reconnect, the 8-peer table, the old client copy): it is in ps3recomp, not in open-net
  ([Known limits of the stock bridge](../recomp-quickstart.md#known-limits-of-the-stock-bridge)).
