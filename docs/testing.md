# Testing

The checks beyond `go test ./...` and CI: the local loopback runner, fuzzing, coverage, soak and load tests, and the
Windows build of the C client. Each section says what it covers and what it cannot see. The commands to run before a
pull request are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## Contents

- [Local loopback checks](#local-loopback-checks): [run](#run), [what runs](#what-runs),
  [isolation and cleanup](#isolation-and-cleanup), [limits](#limits)
- [Checks that something fails or never arrives](#checks-that-something-fails-or-never-arrives)
- [Room delivery ordering](#room-delivery-ordering)
- [Fuzzing the Go client](#fuzzing-the-go-client)
- [Fuzzing the Python client's decoders](#fuzzing-the-python-clients-decoders)
- [The status address file and the app's host start](#the-status-address-file-and-the-apps-host-start)
- [The QR encoder and the invite link](#the-qr-encoder-and-the-invite-link)
- [Coverage of the code that reads input or checks rights](#coverage-of-the-code-that-reads-input-or-checks-rights)
- [Soak test](#soak-test)
- [Weekly race run](#weekly-race-run)
- [Throughput and latency baseline](#throughput-and-latency-baseline)
- [The GET_CAPS registry test](#the-get_caps-registry-test)
- [Windows build of the C client (MinGW and Wine)](#windows-build-of-the-c-client-mingw-and-wine)
- [Fuzzing the C client](#fuzzing-the-c-client)
- [Optional fail2ban filter check](#optional-fail2ban-filter-check)
- [The init and host commands](#the-init-and-host-commands)

## Local loopback checks

Run a focused check of the native C client and Go app client against temporary servers built from this repository.
The traffic and test identities are synthetic. The command reports success only when every test named in the table below passes;
missing tests, skips, failed builds and timeouts fail the command.

### Run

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

### What runs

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

The same suite also requires `TestPassVectors`, `TestConnectGateRefusesEveryRequestBeforeAuth` and
`TestConnectGateOpensAfterAuth`, and every `TestCClient*` test in `server/` (they skip where no C compiler is on PATH, and
the Linux runner has one). So a skip or a rename of the sign-in pass vectors, any C client check, or the connect-mode gate
fails the build instead of passing quietly. `tools/test_review_workflows.py` fails when a `TestCClient*` test is missing
from the list in `ci.yml`.

The Python client's tests (`client/python/test_psnr_client.py`) build the server from this tree. A failed build is an
error, not a skip; they skip only when neither `PSNR_SERVER` nor `go` is available.

The native room test (`TestCClientRoom`) also checks the room kit's server key: a joiner with another key
or none is refused with `PSNR_ROOM_E_INCOMPATIBLE` before it takes a seat, by code and by ID, and a search with another key does
not list a keyed public room; and it sends a datagram of `PSNR_ROOMKIT_MAX_PAYLOAD` (65489) bytes each way, direct and through
the relay, and has one byte more refused. `TestCClientRoomSends` runs `client/test_room_sends.c`, which needs no server: it
builds a room and its members by hand and records every datagram the kit hands to the socket layer. In relay-only mode nothing
goes to a member's address and the probe carries no local address (the fallback mode, run the same way, is the control that
direct sends are seen); a member whose address and port are withheld (zero) gets nothing sent to `0.0.0.0` and is relayed at
once; the largest datagram goes out whole on both paths and one byte more is refused. Each check was shown to fail with a
planted fault in `client/psnr_room.c` (the zero-address check, the immediate relay, the relay-only punch guard, the probe's
local address, the length bound, and the `psnr_set_compat_key` call).

How the kits end is checked without a server too. `TestCClientPairCore` drives a direct-only pair that nobody answers to
`E_PUNCH` at `fallback_ms` (a relay-fallback pair relays instead), gives each state its own error at the overall timeout,
and checks the server-error mapping and that every error code has its own text; `TestCClientRoomCore` feeds a `KICKED` push
for the room (`E_KICKED` and one `ROOM_CLOSED` event; another room's changes nothing) and checks the same mapping and texts.
`TestCClientPairCore`'s subtest "name taken at connect" runs `client/test_kit_names.c` against a stand-in server that answers every HELLO with
ERROR name taken: both kits end with `E_NAME_TAKEN`, after one HELLO each. Its subtest "connect wait on a silent server" runs
`client/test_kit_connect_wait.c` against a stand-in that accepts and never answers HELLO: a `psnr_pair_wait` or
`psnr_room_wait` of 200 ms that runs out while connecting leaves the kit connecting with no error, and the next one connects
again; waits that keep running out end at the overall timeout with `E_SERVER`; `psnr_*_step` ends the connect at
`connect_ms` with `E_SERVER`. Each check was shown to fail with a planted fault in `client/psnr_pair.c` or
`client/psnr_room.c`.

### Isolation and cleanup

The existing fixtures explicitly bind loopback: the C test uses `127.0.0.1`, and the app tests select free TCP/UDP
loopback ports and disable the HTTP status page. The runner removes `OPEN_NET_*` and the older `RE_PSN_*` and `PSNR_*`
settings from child environments, so personal server settings are not applied. The Python client's tests clear the same
settings from the server they start (after reading `PSNR_SERVER`), and `InheritedSettingsTest` checks that a planted room
limit under all three names does not reach it. Test files and server binaries use temporary directories.

The fixtures stop their servers on normal completion. Each phase also has a process deadline: on POSIX the runner
creates its own process group and kills remaining group members on completion, timeout or interruption. On Windows it
uses a new process group and `taskkill /T /F` if the command is still running at cleanup. Normal test cleanup remains
necessary on Windows; cancellation behavior there has not been exercised locally.

### Limits

These checks do not run games, prove LAN/Internet reachability, exercise NAT traversal across routers, or establish
Medius or title compatibility. Use the full Go suites and CI for broader regression coverage, and the separate
[NAT lab](../lab/README.md) for its Docker scenarios and its [probe pacing baseline](../lab/README.md#probe-pacing). Runner checks were executed on Linux; Windows and macOS execution
still need validation.

A loopback pass covers the listed client paths. For a port, continue with the
[development server and network simulation](dev-server.md#testing-on-a-bad-network) and the
[NAT lab](../lab/README.md). Record the direct and relay outcomes separately. A title claim needs
[build and mode evidence](title-requests.md#what-to-send).

For two people testing an actual game, the [match worksheet](../lab/pilot.md) records direct and automatic
relay attempts separately. Its offline checks cover reported values only.

## Checks that something fails or never arrives

A test that expects a refusal, an error or silence names what it expects: the error value or code, the message or the
state. "Some error", a non-zero exit or a read that timed out is not enough, because a different failure (a broken
setup, a missing tool, a closed connection) would pass for the one under test.

In the server tests, "nothing was pushed" is shown with a round trip, not a wait. `pushesUntilReply`
(`server/helpers_test.go`) sends SEARCH_ROOMS on the same connection and returns every push that came before its reply,
including pushes an earlier `call` had already set aside; `noPush` wants none. Frames to one connection go out in
order, so an empty result means nothing was sent. A closed connection, no reply within 2 s, or a first reply that is not
this request's ROOM_LIST fails by name. A connection the server must close is checked with `closedByServer`: end of file
or a reset counts, a frame or a read that only times out does not.

The app's client tests do the same with their own `noPush` (`app/internal/client/requests_more_test.go`): after the
SEARCH_ROOMS round trip it queues an end mark on the connection's events, and any push read before the mark fails.

The C client's tests (`client/test_notice.c`, `test_matching2.c` and `test_invites.c`) each have a `no_push` that waits
as before, then sends GET_CAPS and reads up to its reply: a push of the forbidden type, or the connection ending, fails.

These checks were shown to fail with planted faults that the waits they replaced let through: a push that comes after
the wait or, in the server tests, a connection that closes instead.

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

## Fuzzing the Go client

`app/internal/client/fuzz_test.go` has native Go fuzz targets (`testing.F`) for what the app's client reads from a
server and from the network. Plain `go test` runs each one on its seeds, so the seeds are part of the normal suite;
to fuzz one for a while:

```sh
cd app
go test -run '^$' -fuzz '^FuzzDecodeReply$' -fuzztime 60s ./internal/client
```

| Target | What it feeds | What must hold |
|---|---|---|
| `FuzzDecodeReply` | any bytes to each reply decoder (HELLO_ACK, AUTH, ROOM_JOINED, ROOM_LIST, RANKING, CAPS) | no panic; accepts what a reference written here from the field lists in `docs/protocol.md` accepts, reads the same fields, leaves the same bytes over; every shorter prefix is refused |
| `FuzzDecodePush` | any push type with any payload | checks all five decoded pushes including INVITE, copies other types unchanged and checks that notice text is printable UTF-8 of at most 200 bytes |
| `FuzzCleanNotice` | any bytes to the notice cleaner | the same promise, stable on its own output, clean text passes through |
| `FuzzReadFrame` | any byte stream to the frame reader | a frame has the length its header says and uses nothing past it; write then read gives it back; a cut frame is an error |
| `FuzzParseDiscoverReply` | any datagram, nonce and sender to the LAN discovery parser | taken only when 52 bytes with the magic, type, nonce and an IPv4 sender; text fields printable ASCII, nothing after a NUL |
| `FuzzApply` | a stream of pushes onto a room | pushes about another room change nothing; a member list, a copy of the room or a route map the caller held is never written into; owner flags follow the owner; at most 255 members |
| `FuzzConnReplies` | arbitrary frames as the answer to one request on a pipe | the call ends, a well-formed CAPS reply is always taken, `Close` returns, the events channel closes |
| `FuzzEncode` | arbitrary values for HELLO, CREATE_ROOM and RECORD_SCORE | a request that passes its own check fits a frame and reads back field by field; one within the limits is not refused |

A reply may carry bytes after its last field; the Go decoders ignore them (except in USERS, whose length must match the
names asked), as protocol.md allows for later versions
(the C client's decoders are stricter, see [Fuzzing the C client](#fuzzing-the-c-client)).

**Calibration.** The targets were run against 20 planted faults in the decoders, encoders, frame reader, discovery
parser, `Apply` and the read loop (a limit off by one, a field of the wrong width, a length masked, a nonce not checked,
a buffer shared, a swapped pair of blobs, a request id left in a reply, and so on), each put in by hand and removed. The
seeds of the fuzz targets alone catch 19 of the 20 (checked with `-run '^Fuzz'`, so the older plain tests do not help);
the twentieth, a member limit one too high, needs fuzzing and is found in about 30 s. Three plants first survived, and each
showed a missing check in a target (a frame whose payload is not the header's length, a push for another room that was
taken, an error accepted where a well-formed reply was owed); those checks and their seeds were added and the three are
now caught.

**What it found.** `Room.Apply` rewrote storage a caller still held (a MEMBER_LEFT filtered the member list in place; a
join wrote into a shared array; a route wrote into a shared map), and a reply that arrived just before the server hung up
could be lost to a random choice in `call`. Both are fixed, each with a plain test that fails on the old code
(`TestApplyLeavesHeldListsAlone`, `TestReplyBeforeHangUpIsNotLost`).

**Cannot see.** The reference and the decoder share one reading of the layouts, so a mistake in `docs/protocol.md` itself
is not found here. The targets do not cross a real socket for the decoders (the conformance tests do), and a hostile server's
timing (slow, stalled, one byte at a time) is not modelled beyond a reply followed by a hang-up.

`client/python/test_reply_table.py` checks the Python client's `REPLY_TYPE` against the Reply column of
[protocol.md section 4.1](protocol.md#41-requests) and the type bytes of section 4.2, with no server.

## Fuzzing the Python client's decoders

`client/python/test_decoder_fuzz.py` is a seeded, standard-library test of every reply decoder in `psnr_client.py`. It
needs no server and runs in about 7 seconds as part of `python3 -m unittest discover -s client/python` (and on its own:
`python3 client/python/test_decoder_fuzz.py`). It has its own reference, written in the test from the field lists in
[protocol.md](protocol.md) (sections 2, 4.2 and 7.6) without calling the client's helpers. For each decoder it makes random
valid replies (edge values, empty and 4096-byte blobs, names cut at a NUL with bytes after it, signed scores), checks every
field against the reference, then truncates (every prefix), extends, corrupts, inserts, deletes and fills with garbage.
For each variant the reference says "valid, these fields" or "refuse", and the client must agree: the same fields (and
types), or exactly `ValueError`, never `struct.error`, `IndexError` or `UnicodeDecodeError`, and an answer within 3 seconds.

| Decoder (client method) | Bytes after the last field |
|---|---|
| HELLO_ACK (`Client()`), CAPS, ROOM_JOINED with its members, ROOM_LIST, SCORE_RECORDED, RANKING (`get_ranking`, `get_ranking_by_id`), OK with a token (`auth`) | ignored |
| ROOM_ACCESS, ROOMS_EXTERNAL, USERS | refused (these replies have a fixed size) |

The protocol does not say whether a client ignores bytes after a reply (it says a server must not grow replies without a
capability bit, [section 13](protocol.md#13-versioning-and-compatibility)); the table pins what the Python client does, so a
change is deliberate. Replies with a request id are also read through `Client.call` from a byte stream cut into random chunks:
pushes (0xA0 to 0xAF) are kept in order, replies of under 4 bytes or for another request id are dropped, an ERROR gives
`ServerError` with its code (a short one `ValueError`), a stream that ends gives `ConnectionError`, and no byte past the answer
is read. A failed `Client()` (ERROR, short HELLO_ACK, lost connection) must close its socket.

```sh
PSNR_FUZZ_SEED=7 PSNR_FUZZ_COUNT=3000 python3 client/python/test_decoder_fuzz.py   # another seed, more cases (about 2 minutes)
```

A failure prints the seed, the count, the decoder, the case number, the variant and the input in hex; the same seed and
count repeat it. The default seed is fixed, so the default run is the same every time.

**Calibration.** 49 faults were planted one at a time in a scratch copy of the client (a field offset one off, a
width or signedness slip, a length or bound not checked, a trailing-byte rule dropped, a name or order not compared, a
push range one short, a socket left open, a token not kept): 11 decoders plus the frame reader and helpers, 2 to 6 each. The
test catches all 49. Two survived the first run and each showed a gap in the test: a name changed only in case was never
generated (a case-flip mutation was added), and one plant was dead code, not a fault. The test alone is run; the older
tests do not help.

**What it found.** On the first run the decoders raised `struct.error` or `IndexError` on short bytes (CAPS, ROOM_LIST,
ROOM_JOINED cut before its member count, SCORE_RECORDED, HELLO_ACK, an ERROR frame under 8 bytes); text fields were cut only
at trailing NULs, not at the first NUL; `get_ranking_by_id` accepted rows that did not answer the names asked; a failed
`Client()` left its socket open; and a 1 to 3 byte OK body to AUTH read as "no token". Each is fixed, with a case in
`ReplyParserTest` that names the input.

**Cannot see.** The reference and the client share one reading of the layouts, so a mistake in `protocol.md` is not found
here. Since the reply-type check, the frame test also requires that a reply of any type other than the request's one reply type
(or ERROR) with the right request id is a `ValueError`. Timeouts in the middle of a frame are covered by the older `OfflineTest`, not here.

## The status address file and the app's host start

`server/addrfile_test.go` checks `-http-addr-file`. `TestHTTPAddrFileNamesBoundListener` starts the real server in a
subprocess with `-http 127.0.0.1:0` (by flag and by `OPEN_NET_HTTP_ADDR_FILE`), reads the file as fast as it can from the
moment the process starts (every read must find no file or a whole line), then checks that the file names 127.0.0.1 and a
port where this server's `/healthz` answers at once, that it is mode 0600, that no temporary file is left, and that a clean
stop removes it. `TestHTTPAddrFileRefusals` checks that a folder group or others can write, a missing folder and the
setting without `-http` stop the server at start with an error that does not show the path, and write nothing.
`TestWriteAddrFileWholeOrNothing` rewrites the file 500 times while another goroutine reads it.

`app/internal/host/host_addr_test.go` runs the app's host helper against the test binary itself as a stand-in server
(`fakeChild`), which refuses to run unless it was asked for `-http 127.0.0.1:0` and a report file in a 0700 folder.
`TestStartUsesReportedStatusAddress` checks that `Manager.Start` talks to exactly the address the child reported;
`TestStartRefusesBadStatusAddress` writes 14 bad reports (0.0.0.0, `[::]`, `localhost`, a TEST-NET address, port 0 or
65536, a sign or leading zero, no port, no newline, two lines, empty, too long) and checks that each is refused before the
start timeout, the child is stopped and no request reaches the child's listener; `TestStartTimesOutWithoutStatusAddress`
checks that a child that reports nothing is stopped when the start timeout ends. The real-server lifecycle test in
`host_test.go` also checks that the status origin is the address in the private folder.

On Windows, a file that a rename is putting in place refuses other opens for a moment (a sharing violation or access
denied), so both readers, the app's and the server test's, take those errors as "not written yet" and look again.
`TestReadStatusAddressWhileFileIsLocked` (`statusaddr_windows_test.go`, Windows only) holds the file open with no sharing,
as a rename does, and checks that the app's reader says "not yet" instead of refusing the start, then reads the address
once the file is free; with the check removed it fails with the sharing violation. A file that stays refused until the
start timeout (a real permissions problem, for example) is not reported as a plain timeout:
`TestStartReportsUnreadableStatusAddress` (Windows only; `fakeChild`'s `locked` mode writes the file and holds it) checks
that `Manager.Start` then fails with "server's status address file could not be read" and stops the child.

Calibrated with 11 planted faults (the server writing the configured address instead of the bound one, a wrong port,
mode 0644, writing in place without the rename, no folder mode check, the file left at stop; the app skipping the loopback
check, picking the port itself and passing it on as before, skipping the port range check, leaving the child running after
a refused report, accepting a line without its newline): all caught. The in-place write is caught by the concurrent
reader, which depends on timing; it was caught in each of 5 runs on Linux.

## The QR encoder and the invite link

`app/internal/qr` is a QR encoder in the standard library (byte mode, levels L and M, versions 1 to 7). There is no QR
decoder on the build machines and none is a dependency, so its tests carry their own reader, `verify_test.go`. For each
symbol it reads back only what `Code` exposes (size and modules) and checks: the finder, separator, timing, alignment and
dark modules; both format information copies (equal, BCH(15,5) valid, equal to the published value for the level and mask)
and the version 7 information; the data modules in zigzag order after unmasking, counted against the published totals;
the deinterleaved blocks, each a Reed-Solomon codeword with zero syndromes (field arithmetic done bit by bit, not with
the encoder's tables); the mode, length, data, terminator and pad bytes against the input; and that the chosen mask has
the lowest penalty of the eight, scored by a second implementation. `TestEveryLengthVerifiesAtBothLevels` runs it on
every length from 1 byte to the capacity at both levels. `qr_test.go` holds published reference values (the generator
polynomials for 7, 10 and 13 error correction codewords, the 1-M "HELLO WORLD" error correction codewords, the format
information table for L and M, version information for 7 and 8, the byte capacities of versions 1 to 7, the first field
elements, and the mask formulas) and hand-worked penalty scores. The SVG and text renderings are read back and compared
with the modules.

`app/internal/addlink/invite_test.go` and `app/internal/webui/invite_link_test.go` cover the invite link: build then
`addlink.Parse` gives the same server and label, any extra setting (`token=`, `key=`, `pass=`, an unknown key, a repeat)
is refused by the parser and by `VerifyInvite`, a label that looks like settings stays one escaped label, and hostile or
unusable hosts (loopback, `localhost` and its hosts file names, unspecified, link-local, reserved and broadcast addresses,
`127.1`, hex or octal forms, zones, paths, user parts) and ports are refused, each with its own message.
`tools/client_ui.test.js` runs the page: making a link by button, row and Enter, one at a time, and that a link never stays
or appears after the host has stopped or restarted.

Limits. The reader and the encoder were written by the same author from the same reading of the standard, so a
misreading that both share is not caught by the tests; the reference values above are the independent part. Outside the
tests, the ZBar decoder (0.23.93) read the SVG codes of 28 invite links exactly, each drawn at 256 and 600 pixels: host names
of 13 to 72 characters, labels of up to 63 characters, accents, Japanese, IPv4 and IPv6 addresses. No phone or camera app has
been tried, nor the terminal text. Planted faults (wrong penalty weight, wrong generator polynomial, bad format bits, an
off-by-one in data placement, a wrong alignment position, an accepted extra field, and others) were each confirmed to
fail a test; two more planted changes could not change the output.

## Coverage of the code that reads input or checks rights

Per-package coverage, measured with `go test -cover` on 2026-12-18 (Linux, `-covermode=atomic`; later changes
move the numbers):

| Package | Statements covered |
|---|---|
| `server` | 92.2%, then 92.6% |
| `server/store` | 92.5% |
| `app/framework` | 81.4%, then 84.6% with the tests below |
| `app/internal/client` | 87.6% |
| `app/internal/config` | 88.9%, then 92.5% |
| `app/internal/webui` | 85.9%, then 87.5% |

To list the weakest functions, and to see which lines of one function no test reaches:

```sh
cd server && go test -coverpkg=./... -coverprofile=/tmp/server.cover ./... && go tool cover -func=/tmp/server.cover | sort -k3 -n | head -40
go tool cover -html=/tmp/server.cover   # opens the line-by-line view
```

`-coverpkg=./...` counts a function as covered when any package's tests reach it; without it, a package is credited
only for its own tests. Rank the functions that parse input (decoders, file readers, validators) or decide who may do
what (membership, rights, origins, permissions) before the rest. The last pass added tests for the refusals of:

- `ROOM_MESSAGE`, `JOIN_ROOM` and `JOIN_BY_CODE`: a player outside the room cannot send into it, and a blob over 4096
  bytes is refused without a delivery, a seat or a code miss (`server/room_rights_test.go`).
- The app settings checkers: friend-service origin, host address and online ID (`app/internal/config/validators_test.go`,
  `app/framework/origin_test.go`). This found that an origin ending in `#` was accepted.
- The web UI's action decoder and its restore and friends paths: duplicate or upper-case keys, depth, a second value,
  unknown fields, strict base64, the archive size limit (`app/internal/webui/actions_input_test.go`).
- Restore of an authentic archive with a bad profile, restore destination rules, and the friend-state validators
  (`app/framework/validation_test.go`).
- The secret-file readers, key ids and `remoteIP` (`server/secret_files_test.go`).

Each of these was checked by planting a fault in the code and seeing the test fail. Some checks are written twice on
purpose (a friend's revoked flag is tested from both sides in `validateSocialDisk`); removing one copy alone cannot be
detected, and the tests do not claim to.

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
  go -C app test -count=1 -timeout 30m -run '^TestSoakClient$' -v ./internal/client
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
(10 s) while the connecting side stays connected; if that side hangs up, the server drops the stream at once
([A relayed connection](architecture.md#a-relayed-connection)). The bound allows for the 10 s wait; the per-address and total connection limits
keep it finite on a real server.

**App client against the server binary (`app/internal/client/soak_test.go`).** The test builds and starts the real server
with a score file, runs 24 players through `Conn` (dial, hello, rooms, scores, ranking, heartbeat; half of them never read
their events, and some requests are cancelled as they are sent, which closes that connection as the client documents), and
reads the server process's descriptors, threads and resident memory from `/proc`. At the end both processes must be back
near where they started; the server is stopped with SIGINT and started again on the same file, and the rankings of every
board must be the ones it gave before. Linux only.

Planted faults checked: a server that forgets one client in four on disconnect, a stream left in the live list, a score
file saved with a changed score (both tests), and a `Close` that skips closing one connection in five (client test) are each
caught.

## Weekly race run

`.github/workflows/weekly-race.yml` runs the server and app suites three times over with the race detector, once a week
on `nightly`, to catch data races and timing flakes that one CI pass rarely shows. Pull requests already run each suite
once with `-race`. The run reports results only: a failed run is the signal, and it files and comments nothing.

The schedule runs on `main`, where GitHub runs schedules, and only asks for a run on `nightly`, as the nightly build does,
so `nightly`'s code runs in its own context. GitHub starts it only once the file is on `main`. To run it by hand after
that: `gh workflow run weekly-race.yml --ref nightly`. The same loop locally:

```sh
go test -race -count=3 -timeout 90m ./...                         # repository root: the server
(cd app && go test -mod=readonly -race -count=3 -timeout 60m ./...)
```

Under `-race` the server package takes about 5 minutes a pass, so raise `-timeout` for any looped run. With go test's
default of 10 minutes, `-count=2` stops with `panic: test timed out` partway through: a timeout, not a hang.

## Throughput and latency baseline

`server/bench_test.go` is a Go benchmark of five requests at 1, 10 and 100 clients against an in-process server on
loopback. `go test` does not run it. Run it under a memory cap with a fixed count, so a run repeats:

```sh
systemd-run --user --scope -p MemoryMax=8G -p MemorySwapMax=2G \
  go test -run '^$' -bench '^BenchmarkServer$' -benchtime 20000x -count 3 ./server
```

Each sub-benchmark starts a fresh server, connects its clients (not timed), then every client sends requests one after the
other, as fast as the server answers, until `b.N` have been timed. It reports `ops/s` (timed requests per second of wall
time) and the `p50-µs` and `p99-µs` of the time from the request being written to its reply being read. The per-connection
request-rate limit (200 a second by default) is switched off for it; it would close a connection that works at the speed of
the server. What each one sends:

- **create**: CREATE_ROOM, then the client leaves the room (untimed) so the player-room limit is not reached. The wall time
  includes that LEAVE_ROOM, so ops/s is for a create-and-leave pair; the latency is the create's.
- **join**: JOIN_ROOM into one room of 255 seats, all clients into the same room, then a LEAVE_ROOM (untimed, in the wall
  time). A join answers with the member list and tells the other members, so its cost grows with the clients in the room.
- **search**: SEARCH_ROOMS for the first 20 of 200 public rooms.
- **message**: ROOM_MESSAGE of 64 bytes to the other member of the client's own room of two; that member's connection reads and
  discards what it is sent.
- **score**: RECORD_SCORE of a random value on one board, from every client.

**Baseline** (a 12-thread Intel Core i5-12500T on Linux, Go 1.27.5, measured at integration commit 2700bec plus the
benchmark file; the median of 3 runs of 20000 requests, with the range of the three for ops/s). The clients and the server
share this machine's 12 threads, so the figures at 100 clients include the cost of the load generator.

| Request | Clients | ops/s | ops/s, range of 3 | p50 µs | p99 µs |
|---|---|---|---|---|---|
| create | 1 | 22,911 | 21,386-23,748 | 18.3 | 52.6 |
| create | 10 | 79,030 | 78,862-101,300 | 28.8 | 354 |
| create | 100 | 58,437 | 55,829-60,172 | 135 | 8,661 |
| join | 1 | 16,271 | 15,721-18,551 | 26.3 | 72.3 |
| join | 10 | 15,736 | 15,223-16,811 | 141 | 1,265 |
| join | 100 | 2,929 | 2,920-2,942 | 12,541 | 68,002 |
| search | 1 | 12,771 | 12,603-14,229 | 70.8 | 233 |
| search | 10 | 37,301 | 36,954-37,446 | 87.2 | 1,643 |
| search | 100 | 34,970 | 34,771-35,355 | 3,006 | 5,321 |
| message | 1 | 45,879 | 44,294-45,967 | 20.3 | 41.2 |
| message | 10 | 73,908 | 66,799-84,153 | 134 | 619 |
| message | 100 | 94,648 | 69,027-96,069 | 745 | 4,955 |
| score | 1 | 40,439 | 39,689-42,634 | 20.6 | 55.3 |
| score | 10 | 174,595 | 166,881-213,825 | 31.0 | 269 |
| score | 100 | 158,442 | 139,354-159,437 | 398 | 3,800 |

The p99 at 10 and 100 clients is mostly queueing: the server answers each connection on its own goroutine and the client
goroutines compete with them for the same threads. The numbers are for comparing one build with another on one machine, run
back to back; they are not a promise about any other machine, and a run on a busy machine is not comparable. Spread between
runs is up to about 20% for the ops/s, and more for message at 10 and 100 clients.

**Join by room size.** The join row above is the worst case: 100 clients into one room. `BenchmarkJoinRoomSize` joins into rooms
that already hold size-1 members, with 10 rooms and one joining client each (the other members read and discard what they are
sent), and the client leaves again untimed. Same machine and method as above (10000 requests, median of 3):

| Room size after the join | ops/s | ops/s, range of 3 | p50 µs | p99 µs |
|---|---|---|---|---|
| 2 | 52,616 | 41,759-60,320 | 76 | 280 |
| 4 | 25,643 | 23,854-28,690 | 177 | 735 |
| 8 | 12,734 | 12,653-12,973 | 296 | 1,886 |
| 16 | 6,887 | 6,587-6,953 | 551 | 3,159 |
| 32 | 3,370 | 3,242-3,478 | 1,076 | 6,380 |
| 64 | 1,748 | 1,668-2,659 | 2,121 | 11,166 |
| 128 | 1,378 | 1,368-1,413 | 2,187 | 14,225 |
| 255 | 683 | 681-697 | 4,720 | 25,675 |

The titles read so far create rooms of 2 or 4 (the `maxSlot` of their CreateJoinRoom call); at those sizes a join takes
76 to 177 µs at p50 and under 1 ms at p99. The cost is linear in the room's size, about 20 µs a member for a join and its leave:
a join answers with the member list and sends MEMBER_JOINED to every member, and the leave sends MEMBER_LEFT to every member.
A CPU profile of the 100-clients-in-one-room case (`-cpuprofile`) puts 66% of the time in the per-client writer, almost all of
it in the `write` system call, and under 2% in the join logic (`joinRoom`); the rest is the load generator reading. So the cost
is one TCP write per member per event, which the protocol requires, and not something to remove in the server's code. The
writer sends one frame per write; a join sends each member one frame, so batching frames would not change it. No optimization
was made, because rooms of 2 to 4 are not slowed by it. If a title ever needs rooms of 64 or more with frequent joins, this is
the table to look at first.

Checked that it measures what it says: a 500 µs sleep planted in the SEARCH_ROOMS handler took search at 1 client from 71 µs
to 1,191 µs at p50 and from 12,771 to 836 ops/s. Score at 1 client stayed in the same range (32,010 ops/s in that shorter run
of 5000 requests, against 40,439).

## The GET_CAPS registry test

`server/caps_registry_test.go` holds one table of the GET_CAPS bits (bit, the server's constant, the Go client's constant, the C
name, the Python name, the name in protocol.md and in api.md). `TestCapsRegistry` checks every place that names a bit against it:
`app/internal/client/messages.go`, `client/psnr.h`, `client/python/psnr_client.py`, the CAPS tables in `docs/protocol.md` and
`docs/api.md`, the table in `docs/sdk-guide.md`, and the "bits N and up are reserved" lines. A source that has a different value,
a name the table lacks, no row for a bit, or a stale "reserved" or "not assigned here" note fails with the source and the bit.
To add a bit, add its row to the table first, then the constants and docs.

`TestCapsRegistryDetectsFaults` is the control: it plants one fault in each source (a wrong value, a renamed row, a bit left
out, an extra one, a stale reserved line) and fails if the test does not report it for that source. Run with
`go test -run TestCapsRegistry ./server`.

## Windows build of the C client (MinGW and Wine)

`scripts/check-mingw.sh` cross-compiles the C client with MinGW-w64 and, when Wine is available, runs its tests. On NixOS:

```sh
nix shell nixpkgs#pkgsCross.mingwW64.stdenv.cc nixpkgs#wineWow64Packages.stable -c scripts/check-mingw.sh
```

(The nixpkgs toolchain links `libmcfgthread`, which a static link needs on the library path; the script tries a link first and, if that fails on it, asks nix for the library itself. `MINGW_LDFLAGS` overrides this.) It
compiles `psnr.c`, `psnr_app.c`, `psnr_peer.c`, `psnr_pair.c`, `psnr_lockstep.c` and `psnr_room.c` with `-Wall -Wextra -Werror` at
`-O0`, `-O1`, `-O2`, `-O3` and `-Os`, and the single header as strict c99 at `-O0` and `-O2`; links nine of the test programs into
static `.exe` files; and under Wine runs the six that need no server (`test_env`, `test_decoders`, `test_lockstep_core`,
`test_rollback_core`, `test_pair_core`, `test_room_core`) and, against a Linux build of `./server` on loopback, `test_psnr` (the conformance test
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
| `fuzz_room.c` | the room kit's handlers with 1 to 15 other members (up to a full room of `PSNR_ROOMKIT_MAX_MEMBERS`), learned and not | the same, for members: an incompatible member stays ignored, a held datagram belongs to a ready member, the event queue stays in bounds |
| `fuzz_lockstep.c` | the lockstep kit's parsers for the peer's input datagrams, in delay and in rollback mode | the ack only moves forward and never past what was sent, a held frame is never overwritten and is the bytes sent, a datagram of the wrong size or type changes nothing, no more than 32 frames and 2 hashes are taken; in rollback mode a delay-mode datagram changes nothing, frames below the confirmed base are not taken, and a replay is asked for exactly when a played frame's real input differs from its guess |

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

## The init and host commands

`server/init_test.go`, `server/host_test.go` and `app/internal/addlink/hostlink_test.go` test `open-net init`, `open-net host` and
`open-net pass` ([docs/public-server.md](public-server.md#set-a-server-up-with-open-net-init)). Run them with
`go test -run 'TestInit|TestHost|TestPass|TestCheckPublicHost|TestJoinLink|TestSigningKey' ./server` and, for the app's parser,
`cd app && go test ./internal/addlink`.

| Test | What it checks |
|---|---|
| `TestInitEveryAnswerCombinationIsAccepted` | 24 combinations (who, data, snippet, kind of address): `init` writes a settings file and the real `main`, started in a subprocess on it, runs; an open server registers a player at HELLO, a friends-only one does not until AUTH with a pass made from the signing key `init` wrote. Only the data folder and the key file's mount path are replaced by test paths. |
| `TestInitRefusesBadAnswers`, `TestInitDoesNotOverwrite`, `TestInitSecretsAreModeAndNeverPrinted`, `TestInitSystemdOutPath`, `TestWriteFilesForceIsAllOrNothing` | bad port, empty or malformed address, bad data folder (a systemd one deeper than `/var/lib/<name>`, or systemd's own `/var/lib/private`, included), an `-out` path the unit's `LoadCredential` line could not carry as written (`%`, a newline, a space; nothing is made) and the line and its comment for a plain one, an existing file (nothing else written, `-force` replaces it, a symlink is never followed; a planted failure while files are swapped in leaves the old files and nothing else, and a stale `NAME.new` stops it with a message naming the file). On Windows a friends-only systemd unit is refused (its `LoadCredential` path is a Unix path): the tests that need one check the refusal there instead, and the overwrite test uses the Docker snippet so it runs everywhere, files mode 0600, a folder others can enter refused, keys absent from the output |
| `TestInitSettingsAreRealFlags`, `TestInitUnitKeepsDeployHardening` | every variable written is in `deploy/open-net.env.example`; the unit has every sandboxing line of `deploy/open-net.service` |
| `TestHostServesFriendsOnly` and the other `TestHost*` | `host` runs a server a client can HELLO to and sign in to with the pass it prints, refuses a pass from another key, and one signed with its own key for another address (the data-folder test; only the audience check can refuse it), prints a link with the address, port and label only, keeps the pass out of the log, leaves no file in memory mode, keeps the key in a data folder (mode 0700 and 0600), and refuses a bad port, address, label, data folder, mode or environment |
| `TestHostLocalhostLinkIsWarned`, `TestHostListenTakesBrackets`, `TestPassCommand` | `-public localhost` gets the this-PC-only warning; `-listen [::1]` listens on ::1 (skipped without IPv6 loopback); `open-net pass` says host cannot cancel a pass and names `-pass-revoked-file`, never "the revoked file". `TestHostRefusals` also refuses `-public 0.0.0.0` and `::`, `-listen` with a port, and `-port 0` with `-data`; the data-folder test checks the banner says mode 0700 on unix only |
| `TestHostConsoleSkipsALongLine`, `TestHostConsoleSaysWhenInputEnds`, `TestHostConsoleWaitsOutTerminalRefusals`, `TestHostWithStdinFromDevNull`, `TestHostWithStdinFromAPipe`, `TestHostAsABackgroundJobKeepsServing` | host's console: a line too long to keep is skipped with a note; the end of input says typing is off and how passes can still be made (with `-data`, the `open-net pass -key` command; in memory, that none can); reads a terminal refuses are retried (unix); with stdin from `/dev/null` or a pipe that closes, the real program keeps answering HELLO. The last runs `open-net host &` under `sh` with `set -m` on a pseudo-terminal of its own (Linux; skipped without `/dev/ptmx`) and fails if the job is stopped or stops answering: without the ignored SIGTTIN the terminal stops it |
| `TestHostPrintsALinkTheAppParses`, `TestInitAndHostAgreeWithTheAppOnAddresses` (app) | the printed link is read by `addlink.Parse`, is in its normal form, and `init` accepts an address exactly when `addlink.Host` does |
