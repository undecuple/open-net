# open-net for Godot 4 (GDExtension)

This GDExtension wraps the open-net C client for Godot 4. It has three classes:

- `OpenNetClient` handles the lobby: rooms, room data and messages, member data, invites, scores and sign-in.
- `OpenNetRoom` handles game traffic through the [room kit](../../docs/room-kit.md). It supports up to 16 players and
  sends unreliable datagrams directly or through the relay.
- `OpenNetLockstep` runs a two-player deterministic game through the [pair kit](../../docs/pair-kit.md) and the
  [lockstep kit](../../docs/lockstep-kit.md), in delay or rollback mode, with GDScript Callables for the snapshots.

The extension compiles the C client (`psnr.c`, `psnr_peer.c`, `psnr_room.c`, `psnr_pair.c` and `psnr_lockstep.c`) into one library, so a game installs
nothing else. It is MIT, like the rest of `client/` ([LICENSE](../LICENSE)). The godot-cpp bindings are MIT too, and
`addons/open_net/LICENSE.md` carries both notices.

**API guide with GDScript examples: [docs/godot.md](../../docs/godot.md).**

A game that presets the public server (`play.undecuple.com:36100`) with online play off until the player turns it
on: see [Presetting the public server](../../docs/godot.md#presetting-the-public-server-online-off-until-the-player-turns-it-on).
The extension opens nothing until the game calls a connect method, and it never reads `PSNR_*` environment variables.

## Layout

| Path | What |
|---|---|
| `src/` | `OpenNetClient`, `OpenNetRoom`, `OpenNetLockstep`, the worker thread that runs blocking connects, and registration |
| `addons/open_net/` | The addon to copy into a game: `open_net.gdextension`, `LICENSE.md` and `bin/`, which the build fills |
| `demo/` | A Godot project with a lobby scene (`lobby.tscn`) and a game-traffic scene (`game.tscn`) |
| `tests/` | Headless tests and `run.sh`, which runs them against servers built from this checkout |
| `SConstruct`, `build_profile.json` | The SCons build. The profile binds only the engine classes the extension uses |
| `fetch-godot-cpp.sh` | Fetches godot-cpp at the pinned tag and checks the commit |

## Build

You need a C/C++ toolchain, Python 3, SCons and git. From this folder:

```sh
sh fetch-godot-cpp.sh              # godot-cpp 10.0.1-stable into ./godot-cpp (ignored by git), commit checked
scons                              # addons/open_net/bin/libopen_net.linux.template_debug.x86_64.so
scons target=template_release      # the library exported games load
```

godot-cpp is pinned to tag `10.0.1-stable`, commit `7d69bf214ce5f4bd2a75ce9047f606bdd536e679`. The script refuses any
other commit. That tag is the current stable godot-cpp release. godot-cpp 10 has its own version numbers and builds
for any Godot API from 4.3 on. The extension targets API 4.3 (`api_version` in `SConstruct`), and Godot loads an
extension built for an older API in later 4.x versions. `compatibility_minimum` is therefore 4.3.

Each build also copies the addon into `demo/addons/` and `tests/addons/`.

## Install in a game

Copy `addons/open_net/` with its `bin/` into the game project as `res://addons/open_net/`. Godot finds the
`.gdextension` file the next time the editor opens the project. Then `OpenNetClient`, `OpenNetRoom` and
`OpenNetLockstep` exist in GDScript. Exported games need the `template_release` library for each platform they ship.

## Platforms

| Platform | State |
|---|---|
| Linux x86_64 | Built, debug and release. All tests pass on Godot 4.7.2 (headless), and the demo scenes ran on it |
| Windows x86_64 | Cross-built with MinGW (below), and by CI. The DLL links only system DLLs (CI checks it). Not run: no Windows test yet |
| Linux arm64 | Built by CI on an arm64 runner. Not run: no arm64 test yet |
| macOS | `scons platform=macos` on a Mac should give `bin/libopen_net.macos.<target>.framework`. Not built or tested; macOS also needs signing for export |
| Android, iOS, web | Not supported. The web cannot open raw UDP and TCP sockets |

Windows, cross-built on Linux with MinGW-w64:

```sh
scons platform=windows use_mingw=yes
```

The MinGW cross compiler from nixpkgs uses mcfgthread, so pass its headers and library path:

```sh
MCF=$(nix build --no-link --print-out-paths nixpkgs#pkgsCross.mingwW64.windows.mcfgthreads)
MCF_DEV=$(nix build --no-link --print-out-paths nixpkgs#pkgsCross.mingwW64.windows.mcfgthreads.dev)
CPATH=$MCF_DEV/include MINGW_LDFLAGS=-L$MCF/lib \
  nix shell nixpkgs#scons nixpkgs#pkgsCross.mingwW64.stdenv.cc -c scons platform=windows use_mingw=yes
```

A prebuilt add-on for these three platforms, `open-net-godot-addon-nightly.zip`, comes with each nightly build
([releasing.md](../../docs/releasing.md#nightly-builds)); `.github/workflows/godot-addon.yml` builds it.

## Tests

`tests/run.sh` builds the extension and the server from this checkout. It starts loopback servers and runs Godot
headless. Godot, SCons, Go and a C/C++ toolchain must be on `PATH`. Override them with `GODOT=` and `SCONS=`.

```sh
client/godot/tests/run.sh               # or --no-build to reuse the last build
nix shell nixpkgs#godot_4 nixpkgs#scons -c client/godot/tests/run.sh   # on NixOS
```

| Test | What it checks |
|---|---|
| lobby (`test_lobby.gd`) | It checks that the connect does not block. Two clients in one process create, search for and join rooms. They exchange messages both ways and use room and member data and flags. It also checks a refused request (`E_NOT_OWNER`), invites, `get_rooms`, `get_users` with the room, scores and rankings, leave, rejoin, kick, caps and the round trip |
| sign-in (`test_signin.gd`) | A server runs with `-require-pass connect` and throwaway keys from `tests/passgen`. With no pass, the client reports that online play is unavailable and refuses requests locally. Then `sign_in` succeeds. A pass signed by another key fails with `E_PASS`, and a good pass signs in during the connect |
| direct, relay (`test_room_peer.gd`) | Two Godot processes, a host and a joiner, send 100 datagrams each way. The test checks the path, direct or relay-only, and the host sees `member_left` when the joiner leaves |
| rollback (`test_lockstep_rollback.gd`) | Two Godot processes run a small integer game with `OpenNetLockstep` in rollback mode for 330 frames at 60 Hz, saving, loading and replaying through GDScript Callables. The first 300 confirmed frames must be identical on both sides, rollbacks must have happened, the window is never exceeded, no desync is reported and every snapshot is freed |
| failover (`test_failover.gd`) | Two Godot processes in a room-kit room with `RELAY_FALLBACK`, the host under [pathcut](../tools/pathcut/README.md), which cuts its direct UDP on command. Cutting both directions must move both links to the relay, lifting the cut must bring them back to direct, and a one-way cut must move them to the relay again, each time with `member_path_changed` and datagrams flowing. See [Testing failover](#testing-failover) |
| errors (`test_errors.gd`) | It covers a wrong code, no server, a TCP listener that never answers (frames keep running), oversize and empty datagrams, and a server stopped mid-session, which gives `disconnected` and `room_closed` |
| offline (`test_offline.gd`) | Online off means no network. The classes are instanced, refuse requests locally and are polled for 120 frames: no signal fires and every state stays idle. On Linux, `run.sh` counts the sockets in `/proc/<pid>/fd` of three waiting processes: Godot without the extension, with it loaded, and with the classes in use. The counts must match. It also checks `parse_server`, `DEFAULT_PORT` and `public_host()` |

Every wait has a time limit. A test that hangs fails, and `GODOT_TEST_LIMIT` (default 120 s) kills any Godot run
that goes past it. Temporary files go to `GODOT_TEST_WORK` (default: a new `mktemp -d`). The folder may be reused:
each test's own folder in it is emptied before the test starts, so no file from an earlier run is read as this run's.

A CI job needs Go, Python 3, a C/C++ toolchain, SCons and a Godot 4.3+ binary that can run `--headless`. It runs
`sh client/godot/fetch-godot-cpp.sh`, which needs network access to github.com, and then `client/godot/tests/run.sh`.
A cold build of godot-cpp takes a few minutes, so cache `client/godot/godot-cpp` and its `bin/` by the pinned commit.

Some Godot builds crash in `godot --headless --import` when a project contains any GDExtension class. Godot 4.7.2
from nixpkgs does, and so does godot-cpp's own test project. The crash happens while the editor writes class docs, and
running games are not affected. So `run.sh` does not import. It writes `.godot/extension_list.cfg` itself, which is
the file the import would write.

### Testing failover

`test_failover.gd` tests the room kit's move from the direct path to the relay and back in real Godot processes, with
the extension as a game loads it. `run.sh` builds `libpathcut.so` from [client/tools/pathcut](../tools/pathcut/README.md)
into its work folder. It starts the host with `LD_PRELOAD` set to it, `PATHCUT_SERVER_PORT` set to the server's port and
`PATHCUT_CONTROL` set to a file in the work folder. The joiner runs without it. Both send a 64-byte datagram every 20 ms
for the whole test. Once the link is direct, the host writes each mode to the control file and waits for the joiner
between steps:

| Step | Mode | Both sides expect |
|---|---|---|
| 1 | `both` | `member_path_changed` to relay within 6 s of the cut, then 25 more datagrams within 3 s. Each side waited at least 2 s for a datagram at some point, so the cut held until the move |
| 2 | `none` | `member_path_changed` back to direct within 5 s, and never more than 1.5 s without a datagram |
| 3 | `out` | The relay again within 6 s. The host, whose receive is not cut, never waits more than 1.5 s for a datagram. The joiner, which gets nothing from the host until it moves, waits at least 2 s |

Each side prints a `MEASURE` line per step with the time from the cut to its path change, in its log in the work folder.
The kit gives up on direct 3.5 s after the last round trip on it (`DIRECT_SILENCE_MS`), so between about 2.5 and 3.5 s
after the cut, and comes back with the next probe, within about a second. `run.sh` then checks the library's exit line in the host's log: it
must have dropped datagrams in both directions, which shows the cut really happened. The test is skipped, with the
reason, when the system is not Linux or the library does not build.

To cut the direct path of your own game in a harness, use the same library: see its
[README](../tools/pathcut/README.md).

## Demo

`demo/` is a Godot project. Build the extension, then start a development server:

```sh
go run ./server dev -port 36100
godot --path client/godot/demo
```

- The lobby scene connects, creates or searches for rooms, joins, chats and records scores.
- The game-traffic scene hosts a room and shows its code, or joins one by code. Each player's dot moves with the arrow
  keys, and its position goes out as a 9-byte datagram every frame. The member list shows each player's path and round
  trip. "Add a bot" joins the room from the same process with a second `OpenNetRoom`, so one copy shows a link.

Both scenes accept `-- --auto --server=127.0.0.1:36100 --shot=out.png`. With these options the scene runs by itself
and saves a screenshot when it is done.
