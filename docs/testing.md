# Local loopback checks

Run a focused check of the native C client and Go app client against temporary servers built from this repository.
The traffic and test identities are synthetic. The command reports success only when every test named in the table below passes;
missing tests, skips, failed builds and timeouts fail the command.

## Contents

- [Run](#run)
- [What runs](#what-runs)
- [Isolation and cleanup](#isolation-and-cleanup)
- [Limits](#limits)
- [Room delivery ordering](#room-delivery-ordering)
- [Windows build of the C client (MinGW and Wine)](#windows-build-of-the-c-client-mingw-and-wine)
- [Fuzzing the C client](#fuzzing-the-c-client)
- [Optional fail2ban filter check](#optional-fail2ban-filter-check)

## Run

From a checkout with Go, Python 3 and a C compiler on PATH:

```sh
python3 tools/loopback.py
python3 tools/loopback.py --race
```

Use the Go version required by `app/go.mod` (currently 1.26). `nix develop` supplies Go and gcc on Linux. The C-client
test selects `cc`, `gcc` or `clang` from PATH. `--race` also needs cgo support; it is optional. The Go module's existing
dependencies may be downloaded if they are not already cached. No additional package is required by the runner.

`--timeout 180` sets the maximum seconds for each phase, including compilation. The default is 180; a slow first
build may need more time. The command can be invoked by its absolute path from another working directory.

## What runs

| Phase | Existing tests | Coverage |
|---|---|---|
| Native client | `TestCClient` | Builds/runs `client/test_psnr.c` and `client/examples/minimal.c` against the in-process TCP/UDP server, including example argument validation and empty/populated searches. `TestCClientReportsRTT` (the round trip a client reports in HEARTBEAT reaches the server) runs in the full Go suite, not under this command |
| Go app client | `TestConformanceRoomsAndScores`, `TestConformanceRelayRoute`, `TestConformanceErrors`, `TestConformanceHeartbeatReportsRTT` | Builds the server, starts it on free loopback ports, and exercises two-client room/score operations, route notifications and protocol errors; the last test checks that a connection that opted in reports its round trip in HEARTBEAT and one that did not sends an empty one |

CI also requires `TestCheckReleaseAssets`, `TestReleaseAssetListsAgree` and `TestReleaseCheckWorkflow` to run on Linux, so a
missing `sh`, `awk` or `diff` fails the job instead of skipping them.

The runner uses `tools/check_conformance.py` to require the exact package/test names, disables Go's result cache with
`-count=1`, and forwards test output. The app module uses `-mod=readonly`. There is no option for an external target.
The route-notification test does not establish that relayed gameplay data works.

The full Linux CI suite also requires `TestCClientStreamDeadline`, `TestCClientConnectWait` and
`TestCClientRelayPair`. These check fragmented or stalled setup replies, interrupted connection waits sharing one
deadline, and two native C clients exchanging binary bytes through the real TCP relay. The pair test checks blocking
socket mode and cleanup after either leg closes; it does not run a game or exercise a router's NAT behavior.

The same suite also requires `TestCClientAuth`, `TestCClientCall`, `TestCClientEnv`, `TestCClientHardening`,
`TestPassVectors`, `TestConnectGateRefusesEveryRequestBeforeAuth` and `TestConnectGateOpensAfterAuth`, so a skip or a rename
of the sign-in pass vectors, the C client's sign-in, call, environment and hardening checks, or the connect-mode gate fails
the build instead of passing quietly.

## Isolation and cleanup

The existing fixtures explicitly bind loopback: the C test uses `127.0.0.1`, and the app tests select free TCP/UDP
loopback ports and disable the HTTP status page. The runner removes `OPEN_NET_*` and legacy `PSNR_*` settings from child
environments, so personal server settings are not applied. Test files and server binaries use temporary directories.

The fixtures stop their servers on normal completion. Each phase also has a process deadline: on POSIX the runner
creates its own process group and kills remaining group members on completion, timeout or interruption. On Windows it
uses a new process group and `taskkill /T /F` if the command is still running at cleanup. Normal test cleanup remains
necessary on Windows; cancellation behavior there has not been exercised locally.

## Limits

These checks do not run games, prove LAN/Internet reachability, exercise NAT traversal across routers, or establish
Medius or title compatibility. Use the full Go suites and CI for broader regression coverage, and the separate
[NAT lab](../lab/README.md) for its Docker scenarios. Runner checks were executed on Linux; Windows and macOS execution
still need validation.

## Room delivery ordering

Run the server suite, including its deterministic room-output checks:

```sh
go test -race ./server
go test -race ./server -run '^TestRoomEventsFollowTransitions$' -count=10
```

The ordering regression holds an owner's reply at the socket while another member leaves, disconnects, joins or
kicks a member. It checks the remaining client's event order against room state. Queue tests cover frame and byte
limits, the in-flight frame, payload ownership, a legal default-limit peer-key burst, write failures and shutdown.
The TCP slow-member test also checks that a client which stops reading is removed while other clients remain usable.
These checks use synthetic clients and controlled local sockets; real games and router behavior need separate runs.

## Soak test

Two opt-in tests run many players for a chosen time and watch goroutines, open file descriptors and memory. Each is
skipped unless `OPEN_NET_SOAK` holds a Go duration of at least 10 s, so the normal suite is not slowed. `OPEN_NET_SOAK_LOG`
writes one CSV row every 5 seconds. Run them under a memory cap:

```sh
OPEN_NET_SOAK=10m OPEN_NET_SOAK_STORE=file OPEN_NET_SOAK_LOG=/tmp/soak.csv \
  systemd-run --user --scope -p MemoryMax=8G -p MemorySwapMax=2G \
  go test -count=1 -timeout 30m -run '^TestSoak$' -v ./server

OPEN_NET_SOAK=10m OPEN_NET_SOAK_LOG=/tmp/soak-client.csv \
  systemd-run --user --scope -p MemoryMax=8G -p MemorySwapMax=2G \
  go test -count=1 -timeout 30m -run '^TestSoakClient$' -v ./app/internal/client
```

**Server, in process (`server/soak_test.go`).** `OPEN_NET_SOAK_WORKERS` sets the players at a time (default 40, over three
titles). Each connects, signs in, makes random requests (create, search, join, leave, room data, room message, score,
ranking, user lookup) for 1 to 6 seconds, closes (a third of the time with a reset) and connects again. `OPEN_NET_SOAK_RELAY`
sets the number of relay pairs (default 4, with the relay forced on): each round signs in two players, makes a room and
offers a stream, then carries up to 512 KB each way and checks every byte and closes cleanly or with a reset, or leaves the
offer unaccepted, accepts it with a wrong token, accepts it after the target left the room, or drops the connecting
player's control connection. `OPEN_NET_SOAK_STORE=file` keeps scores in the file backend; at the end the test closes it, opens
the file again and compares every board's size and leader. It fails on any unexpected error or reply for the wrong
request, on goroutines, descriptors, rooms or live streams beyond a bound while running, on a heap that grows by more than
16 MB between the second and the last quarter and, once everyone has left, on a client, room or stream left over or goroutines,
descriptors or heap that do not return to where they started (descriptors are counted on Linux only).

A stream offered and never accepted keeps its stream entry, its goroutine and its connection for the whole accept timeout
(10 s) even when the connecting side closed at once, because the server does not read from that connection while it waits. The
bound allows for it; the per-address and total connection limits keep it finite on a real server.

**App client against the server binary (`app/internal/client/soak_test.go`).** The test builds and starts the real server
with a score file, runs 24 players through `Conn` (dial, hello, rooms, scores, ranking, heartbeat; half of them never read
their events, and some requests are cancelled as they are sent, which closes that connection as the client documents), and
reads the server process's descriptors, threads and resident memory from `/proc`. At the end both processes must be back
near where they started; the server is stopped with SIGINT and started again on the same file, and the rankings of every
board must be the ones it gave before. Linux only.

Planted faults checked: a server that forgets one client in four on disconnect, a stream left in the live list, a score
file saved with a changed score (both tests), and a `Close` that skips closing one connection in five (client test) are each
caught.

## Windows build of the C client (MinGW and Wine)

`scripts/check-mingw.sh` cross-compiles the C client with MinGW-w64 and, when Wine is available, runs its tests. On NixOS:

```sh
nix shell nixpkgs#pkgsCross.mingwW64.stdenv.cc nixpkgs#wineWow64Packages.stable -c scripts/check-mingw.sh
```

(The nixpkgs toolchain links `libmcfgthread`, which a static link needs on the library path; the script tries a link first and, if that fails on it, asks nix for the library itself. `MINGW_LDFLAGS` overrides this.) It
compiles `psnr.c`, `psnr_app.c`, `psnr_peer.c`, `psnr_pair.c`, `psnr_lockstep.c` and `psnr_room.c` with `-Wall -Wextra -Werror` at
`-O0`, `-O1`, `-O2`, `-O3` and `-Os`, and the single header as strict c99 at `-O0` and `-O2`; links eight of the test programs into
static `.exe` files; and under Wine runs the five that need no server (`test_env`, `test_decoders`, `test_lockstep_core`,
`test_pair_core`, `test_room_core`) and, against a Linux build of `./server` on loopback, `test_psnr` (the conformance test
with discovery, the connect policy and compatibility keys), `test_invites` and `test_matching2`. Without Wine it builds and
says that nothing was run.

What it does not cover: the other test programs are POSIX harnesses (`fork`, pthreads, `mmap`, `sys/wait.h`, `arpa/inet.h`) or
need a server the Go test builds in process with special settings or a fake server (`test_auth`, `test_call`, `test_notice`,
`test_stream`, `test_relay_wrap`), so they do not build for Windows or were not run under Wine; neither do the examples that use
`poll.h`, `arpa/inet.h` or `nanosleep` (the guide's chapters say they build on Linux and macOS), nor the libFuzzer harnesses.

Checked that it catches Windows faults: an unused variable planted in a `_WIN32` branch of `psnr.c` fails every compile in
the first two steps; the Windows non-blocking-connect test changed from `WSAEWOULDBLOCK` to `WSAEINPROGRESS` passes the
compile and fails `test_psnr` under Wine (`test_invites` and `test_matching2` still pass, which is why the conformance test is
on the list). Wine is a reimplementation of Windows, and this runs on a Linux kernel, so it is not a Windows run: it does not
replace running the client on Windows, and it says nothing about MSVC.

## Fuzzing the C client

The C client parses bytes in the game's own process that a server, or another player, chooses. Four mutation fuzzers in
`client/` feed it mutated input, built with AddressSanitizer and UndefinedBehaviorSanitizer. There is no libFuzzer or AFL in
the toolchain, so each is a plain program: it builds valid seeds by hand, mutates them with a seeded generator (bit flips,
boundary values, insertions, deletions, truncation, repeats, splices, blobs sized at and around every limit) and checks what
the code must promise, not only that it does not crash. `fuzz_common.h` holds the engine; `server/client_fuzz_test.go`
(`TestCClientFuzz`) builds and runs all four on two seeds, about 25 seconds, and skips where the compiler has no sanitizers.

| Program | What it feeds | Checks beyond "no crash" |
|---|---|---|
| `fuzz_wire.c` | the TCP frame reader behind `psnr_poll` (random cuts into reads), every payload decoder and cursor (the typed decoders for the single-record replies and pushes, and INVITE, also against a model of the layouts: accepted exactly when the size and the limits say so, field by field), the relay datagram unwrap and the probe reply, the server, title and room text parsers | a decoder that returns 1 walks its whole list to exactly the end with every pointer inside the payload (the users list is the exception: its parse checks lengths only, by design, and the walk may stop at an entry with a bad flag); the frame reader delivers what an independent model of the framing says, however the bytes are cut; a parser accepts only its grammar |
| `fuzz_peer.c` | the pair kit's datagram handlers with a pair made by hand, the hello, room code and room text parsers | an address that is neither the server nor the peer, or a relayed datagram of another user, changes nothing; a game datagram is held only when ready, inside the buffer; a name is printable and bounded; the result does not depend on the bytes after the datagram (two runs with different bytes there, a fixed clock, must end in identical state) |
| `fuzz_room.c` | the room kit's handlers with several members, learned and not | the same, for members: an incompatible member stays ignored, a held datagram belongs to a ready member, the event queue stays in bounds |
| `fuzz_lockstep.c` | the lockstep kit's parser for the peer's input datagrams | the ack only moves forward and never past what was sent, a held frame is never overwritten and is the bytes sent, a datagram of the wrong size or type changes nothing, no more than 32 frames and 2 hashes are taken |

A failure prints the file and line and aborts; replay it with `fuzz_x ITERATIONS SEED` as printed. A longer run:

```sh
OPEN_NET_FUZZ_ITERATIONS=1000000 go test -count=1 -timeout 60m -run TestCClientFuzz -v ./server
```

Calibration: each program catches planted faults (an off-by-one in a blob length, a missing trailing-bytes check, a reply with
too short a request id, a relay unwrap that reads one byte too many, a missing source check, a stale ack, a frame count past
the limit, a name copy that leaks stack bytes). What it cannot see: handlers read a datagram out of a 64 KB buffer inside
their struct, so an overread there is caught only by the "does not depend on the bytes after" check, not by the sanitizer; the
HELLO_ACK that `psnr_connect_timeout` reads needs a live socket and is not fuzzed (the CAPS decoder is); the Windows and
macOS builds are not run.

## Optional fail2ban filter check

For the optional [status-token jail](fail2ban.md), run `python3 tools/check_fail2ban.py --out FRESH_DIRECTORY` with Go and fail2ban-regex
installed. This separately exercises synthetic HTTP/logger fixtures through the real fail2ban filter engine; its
required tools and fixture tests must execute. It makes no live journal, daemon or firewall changes. Normal CI runs
the Go fixture tests but does not install fail2ban. Run the optional checker again after changing the refusal logs,
filter or jail example, then verify the intended host's journal and firewall separately before enabling it.
