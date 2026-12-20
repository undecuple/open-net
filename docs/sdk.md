# Client quick start

How to build the C client, or use the single-file Python client, against an open-net server. This is unofficial fan
work. The server has no account of its own: run your own server on loopback while you develop.
For what the messages mean see [Protocol](api.md); for wiring a client into a recompiled game see
[Integrating open-net into a recompiled game](integrating.md). For two-player sessions in a few calls (a room by code, UDP
punching, relay fallback, a build check) see the [pair kit](pair-kit.md). For two deterministic simulations
add [lockstep](lockstep-kit.md). For three to eight peers use the [room kit](room-kit.md).
These kits require [source after v0.17.0](README.md#which-build-to-use). Build the headers, library and examples from one revision.
For a Godot 4 game, the [Godot extension](godot.md) wraps the client and the room kit for GDScript.
For a C++17 port with RmlUi, the optional [in-game overlay](../client/overlay/README.md) displays a
snapshot from the game’s room connection. Keep networking on its owning thread.

All commands run from the repository root. The repository's `nix develop` shell supplies Go, a C compiler and make only. The pkg-config and CMake steps below need
`pkg-config` (or `pkgconf`) and `cmake` from your system, or from a shell that adds them.

## Start a server

```sh
go build -o /tmp/open-net-server ./server
/tmp/open-net-server -addr 127.0.0.1:36100 -http "" -db off
```

It listens on loopback only, with the status page off and scores kept in memory. Leave it running in a second terminal.

## C client: build and install

The client is `client/psnr.c` and `client/psnr.h`; the local trophy SDK adds `client/psnr_app.c` and
`client/psnr_app.h`. Vendoring the files you need is still the simplest route. For a system or project-local install, `client/Makefile` builds a
static library and a pkg-config file:

```sh
make -C client PREFIX=/tmp/psnr-prefix install
```

This installs `lib/libpsnr.a` (the client, the trophy SDK and the pair, lockstep and room kits), the headers `include/psnr.h`,
`include/psnr_app.h`, `include/psnr_pair.h`, `include/psnr_lockstep.h` and `include/psnr_room.h`, and `lib/pkgconfig/psnr.pc`. `DESTDIR` is
honored. A `PREFIX` containing a space is not supported. The version in `psnr.pc` is the repository's `VERSION` file, which names the server release; the client has
no version number of its own yet.

Build and run the minimal example against the installed library:

```sh
cc -std=gnu11 -Wall -Wextra $(PKG_CONFIG_PATH=/tmp/psnr-prefix/lib/pkgconfig pkg-config --cflags psnr) \
  client/examples/minimal.c $(PKG_CONFIG_PATH=/tmp/psnr-prefix/lib/pkgconfig pkg-config --libs psnr) -o /tmp/open-net-minimal
/tmp/open-net-minimal 127.0.0.1 36100 demo_one
```

Success prints `HELLO user=...` and `ROOM_LIST total=... count=...`.

Use `-std=gnu11`. Strict `-std=c11` fails to compile `psnr.c`, because it uses POSIX clock and network-interface
declarations; `-std=c11 -D_POSIX_C_SOURCE=200809L` still fails on the network-interface flags (`IFF_BROADCAST`, `IFF_UP`),
so gnu mode is the supported way.

### CMake

`client/CMakeLists.txt` builds the same static library as the target `psnr::psnr` and installs a package file:

```sh
cmake -S client -B /tmp/psnr-build -DCMAKE_INSTALL_PREFIX=/tmp/psnr-cmake-prefix
cmake --build /tmp/psnr-build
cmake --install /tmp/psnr-build
```

In your project:

```cmake
find_package(psnr REQUIRED)
target_link_libraries(mygame PRIVATE psnr::psnr)
```

Pass `-DCMAKE_PREFIX_PATH=/tmp/psnr-cmake-prefix` when configuring your project. The package has no version file, so
`find_package(psnr 1.2 ...)` with a version is not supported; ask for `psnr` without one. The target keeps compiler extensions
on (gnu11) and links `ws2_32` on Windows; the Windows part is not tested here.

### Compile the client with FetchContent

Use the build-tree target `psnr::sources` to compile just `psnr.c` with your own target's flags. It supplies the
include directory, a C11 requirement and Winsock on Windows. Link it privately to one target. Mixing it with
another copy of `psnr.c` or `psnr::psnr` can duplicate the client. For the trophy SDK or an installed package,
use the static library above.

A ps3recomp port already compiles its own copy of `psnr.c`; do not add `psnr::sources` there.
For the [pair kit](pair-kit.md), link `psnr::pair_sources` instead: it adds `psnr_pair.c` and the shared `psnr_peer.c` on top of `psnr::sources`.
For input exchange with desync detection in a deterministic game, the [lockstep kit](lockstep-kit.md) sits on the pair kit:
link `psnr::lockstep_sources`.
For the [room kit](room-kit.md) (up to 8 members) link `psnr::room_sources` the same way.
Winsock linking through `psnr::sources` has not been tested with MSVC on Windows.

The [FetchContent example](../client/examples/fetchcontent/CMakeLists.txt) needs CMake 3.28 or newer so it can
exclude the static library from the default build and install. Try it offline from the repository root with the
server running as above:

```sh
cmake -S client/examples/fetchcontent -B build/example -DFETCHCONTENT_SOURCE_DIR_OPEN_NET="$PWD"
cmake --build build/example
./build/example/psnr_minimal 127.0.0.1 36100 demo_one
```

Expect `HELLO` followed by `ROOM_LIST`. To fetch with Git instead, use a fresh build directory and replace the
source override with `-DOPEN_NET_REVISION=<full-commit-sha>` for a reviewed commit that provides `psnr::sources`.

For your own port, copy the example through `FetchContent_MakeAvailable(open_net)`, enable C in your project
(`LANGUAGES C CXX` for a C++ port), then use your existing executable target:

```cmake
set_target_properties(mygame PROPERTIES C_EXTENSIONS ON)
target_link_libraries(mygame PRIVATE psnr::sources)
```

### Windows

From a Developer Command Prompt (Visual Studio C++ tools), MSVC builds the client and the minimal example directly:

```bat
cl /W4 /std:c11 /Iclient client\psnr.c client\examples\minimal.c ws2_32.lib
```

Add `client\psnr_app.c` for the local trophy SDK. CI compiles and links these with MSVC but does not run them. The CMake
route above is the other way; its Windows part is not tested here. For a ps3recomp port nothing is built here: see
[Add open-net to a ps3recomp port](recomp-quickstart.md).

### One header (psnr_single.h)

For a port that vendors one file, `tools/single_header.py` writes `psnr_single.h` in the stb style: `psnr.h` and the
pair, lockstep and room kit headers, then `psnr.c`, `psnr_peer.c`, `psnr_pair.c`, `psnr_lockstep.c` and `psnr_room.c`
behind `#ifdef PSNR_IMPLEMENTATION`. The trophy SDK (`psnr_app.c`) is not in it. The file is not checked in; generate
it from the checkout you want:

```sh
python3 tools/single_header.py --out /tmp/psnr_single.h
python3 tools/single_header.py --check /tmp/psnr_single.h   # exit 1 if the file is not what the sources give
```

In exactly one C file, define `PSNR_IMPLEMENTATION` and include the header before any other header; every other file
includes it plainly:

```c
#define PSNR_IMPLEMENTATION
#include "psnr_single.h"
```

Included first, the implementation compiles with strict `-std=c99`, because the header then sets `_DEFAULT_SOURCE`
for the POSIX and BSD declarations the client needs; after another system header it needs `-std=gnu99` or newer. On
Windows link `ws2_32`. The output has no time stamp, so the same sources always give the same bytes. The .c files reuse
some private names (`pump`, `fail`, `BUF_SIZE`); the generator renames a clashing file-scope name per file
(`psnr_single_pair_pump`) and `#undef`s each file's private macros after it. The public API and its names are
unchanged. Only gcc on Linux has compiled the result; Windows and macOS have not been tried.

## Python client

`client/python/psnr_client.py` is one file with no dependencies beyond the Python 3 standard library. It covers
every request on the control connection: HELLO, heartbeat, GET_CAPS, rooms (create, search with a flag filter, join,
join by code, leave, access, room data, member data, room messages, kick), room and user lookups, invites, scores (with
the latest-score orders, ranking by range and by name), the sign-in pass, peer keys and the compatibility key. It does
not cover the two stream legs (STREAM_CONNECT, STREAM_ACCEPT), the relay's UDP datagrams or UDP probes.
Invites and notices arrive only after asking for them, as in the C client: `c.caps(want=WANT_INVITE | WANT_NOTICE)`;
they are kept raw in `c.pushes`.

```sh
python3 client/python/psnr_client.py 127.0.0.1 36100 demo_py
```

It prints your user id, the address the server sees and the room list. From your own code:

```python
import sys
sys.path.insert(0, "client/python")
from psnr_client import Client, ServerError

with Client("127.0.0.1", 36100, "OPENNET-DEMO", "alice") as c:
    room = c.create_room(max_members=4, external=b"mode=1")
    print(c.search_rooms())
    print("rank", c.record_score(board=1, score=500))
    print(c.get_ranking(1))
    try:
        c.join_room(123456789)
    except ServerError as e:
        print(e.code, e)          # 2: not found
    c.leave_room(room["room_id"])
```

Pushes (member joined, room data, room message, kicked) arrive between replies; the client keeps them in
`c.pushes`, and `c.pop_pushes()` returns and clears them. Send a heartbeat at least every 90 seconds on an idle
connection, or the server drops it.

The client is not thread-safe, and every call waits up to the connection timeout (5 seconds by default). A lost
connection raises `ConnectionError` on a send or a receive; a timeout raises `socket.timeout` (`TimeoutError`) and closes the client, so make a new one; an `ERROR` reply raises
`ServerError`.

Run its tests (they build and start their own loopback server, and skip if neither `go` nor `PSNR_SERVER` is
available):

```sh
python3 client/python/test_psnr_client.py
```

## What is not here yet

- A Go client other apps can import: the one in `app/internal/client` is internal to the desktop app module.
- A client version number or a `psnr_error_string` function in the C client.
- Python support for the two stream legs, the relay's UDP datagrams and probes, and typed decoders for the pushes.
