# Code map

A maintainer's map of where things live in this repository (unofficial fan work), read at version 0.17.0. It says which
file or symbol owns which job, how a request moves through the server, and which command or CI job runs which test.
It is a pointer, not a description of behaviour: for the parts and the design reasons see [architecture.md](architecture.md),
for the wire format see [protocol.md](protocol.md), and for the contributor workflow see [developers.md](developers.md).
Line numbers are for the 0.17.0 sources and drift; the symbol names are the stable handle.

## Find a change by task

| Task | Source to edit | How to check it |
|---|---|---|
| Add a server setting | [Flags](../server/main.go), [environment lookup](../server/config.go), [example](../deploy/open-net.env.example), [settings table](running.md#flags) | `python3 tools/site.py` and `python3 -m unittest tools.test_site` |
| Change a game adapter | [C client](../client/psnr.h) and [runtime contract](runtime-adapter.md) | [Loopback checks](testing.md) and [NAT lab](../lab/README.md) |
| Change the desktop handoffs | [UI assets](../app/internal/webui/assets) and [integration guide](integrations.md) | `node --test tools/client_ui.test.js` |
| Add a guide | [Task index](README.md) and [search generator](../tools/docs_index.py) | [Rebuild and test search](docs-index.md#tests) |
| Change feature status | [Feature list](features.tsv) and [roadmap](../ROADMAP.md) | `python3 tools/features.py` then `python3 tools/site.py` |

## Contents

- [Layers](#layers)
- [Server (`server/`)](#server-server)
- [C and Python clients (`client/`)](#c-and-python-clients-client)
- [Desktop app (`app/`)](#desktop-app-app)
- [Site, tools and scripts](#site-tools-and-scripts)
- [CI and deploy](#ci-and-deploy)
- [Entry points](#entry-points)
- [Data and control flow](#data-and-control-flow)
- [Build and test map](#build-and-test-map)
- [Reading test results](#reading-test-results)

## Layers

```mermaid
flowchart LR
  subgraph root["root Go module (go.mod)"]
    srv["server/<br/>package main + store/"]
  end
  subgraph cl["client/"]
    c["psnr.c / psnr.h<br/>TCP protocol client"]
    sdk["psnr_app.c / psnr_app.h<br/>trophy SDK"]
    py["python/psnr_client.py"]
  end
  subgraph app["app/ (own Go module)"]
    ctl["cmd/open-net-app<br/>+ internal/webui, tui, host"]
    fw["framework/<br/>profiles, broker, social"]
    shell["shell/ (Rust, Tauri)<br/>open-net-window"]
  end
  subgraph gen["site/, tools/, scripts/"]
    t["Python generators + checks"]
    s["site/ front end"]
  end
  subgraph ops["CI and deploy"]
    wf[".github/workflows"]
    dk["docker/, deploy/, lab/"]
  end
  c -- "TCP framed protocol" --> srv
  py -- "TCP framed protocol" --> srv
  ctl -- "TCP + optional HTTP status" --> srv
  ctl -- "spawns open-net-host" --> srv
  sdk -- "loopback 'RPT1'" --> fw
  shell -- "spawns, reads link file" --> ctl
  t -- "writes" --> s
  wf --> t
  wf --> srv
  wf --> ctl
  dk --> srv
```

## Server (`server/`)

One Go `package main` plus the `server/store` subpackage (`go.mod:1`, `server/scores.go` imports the store). All state
sits behind one mutex (`Server.mu`, `server/server.go:90`); the score store has its own lock.

| Area | Files and symbols |
| --- | --- |
| Entry and flags | `server/main.go` `main` (:27); flag defaults from the environment in `server/config.go` (`envStr`, `envInt`, `envBool`, `lookupSetting`); `var version` at `server/main.go:25` |
| Core and TCP | `server/server.go`: `Server`, `NewServer`, `Serve` (accept loop), `admit`, `run` (per-connection loop), `handle` (dispatch), `hello`, `register` |
| Status bind and token | `server/main.go` checks `checkedStatusAddr` in `server/api.go` before startup. See `server/api_test.go` and `server/statuspage_test.go` |
| xlive session discovery | `server/xlive.go` uses `ServeXLive`, `admitXLive` and `runXLive`. See `server/xlive_test.go` and [xlive](xlive.md) for session scope and limits |
| Wire framing | `server/proto.go`: message constants, `readPacket`, `writePacket`, `reader`/`writer`. Feature messages live beside their code (`server/caps.go`, `server/peerkey.go`, `server/pass.go`, `server/relay.go`) |
| Rooms | `server/rooms.go`: `createRoom`, `searchRooms`, `joinRoom`, `leaveRoom`, `setRoomData`, `roomMessage`, `kick`, `setRoomAccess`, `joinByCode`; the room size cap (`-max-room-members`) in `roomSize`, tested in `server/room_members_cap_test.go`; compatibility keys in `server/compat.go` `setCompatKey` |
| Scores | `server/scores.go`: `scoreRequest`, `recordScore`, `getRanking`, `getRankingByID`; backends in `server/store/store.go` (interface, `Open`: `off` or `memory`, or `file:PATH`; a planned prefix such as `postgresql://` returns `NotBuiltError`, any other setting `ErrUnknown`), `server/store/memory.go`, `server/store/file.go` (memory with the boards kept in a JSON file) |
| Relay | `server/relay.go`: `relayStream`, `routePush`, `streamLeg`, `watchLeg`, `awaitAcceptOr` (and its wrapper `awaitAccept`), `splice`, `relayUDP`; bandwidth caps (`-relay-rate`, `-relay-rate-total`) in `server/relay_rate.go` (`byteBucket`, `setRelayRates`, `relayWait`, `relayAllowDatagram`) |
| UDP | `server/udp.go` `serveUDP` (probe, discovery, relay); `server/udp_guard.go` `udpLimiter`; `server/discover.go` `discoverUDP` |
| Sign-in pass | `server/pass.go`: `checkPass`, `handleAuth`, `loadPassKeys`, `reloadPass`, `passAllows` |
| Caps, peer keys | `server/caps.go` `capsFor`, `getCaps`; `server/peerkey.go` `peerAuth`, `peerKeyPush`; `server/caps_registry_test.go` the table of every bit checked against all sources |
| Output queue | `server/output.go`: `clientOutput`, `send`, `writeOutput` (bounded, non-blocking) |
| Answer rules | `server/never_trigger_test.go`: every request type from 0x00 to 0xFF answered with its own request id within a second in three states; LeaveRoom answered for any room; a dead host handed to a member the others know in one MEMBER_LEFT; nothing about a room after leaving or a kick; only defined room pushes; refused joins and creates leave no ghost; 64 players answered in milliseconds |
| Soak tests | `server/soak_test.go` and `app/internal/client/soak_test.go` (skipped unless `OPEN_NET_SOAK` is set; goroutine, descriptor and memory bounds, relay streams, the score file across a restart; see [Testing](testing.md)) |
| Throughput and latency baseline | `server/bench_test.go` (`BenchmarkServer`: create, join, search, room message and score at 1, 10 and 100 clients; not run by `go test`; figures in [Testing](testing.md)) |
| Users with room id | `server/matching2.go` `getUsers` (optional last byte; capability `capUsersRoom`); tests `server/users_room_test.go`, `client/test_matching2.c` |
| Latest score mode | `server/scores.go` `recordScore` (order 2 and 3), `server/store` `PutLatest`; tests `server/score_latest_test.go`, `store/storetest` "latest score stands", `TestFilePutLatestIsSaved` |
| Score store shares | `server/store/memory.go` `Limits`, `full`, `Clear` (one title at most half the store, per-name and per-address entry limits, per-address title starts; `Entry.Source` is the address, never saved or returned); `server/config.go` `scoreLimits` (`-max-scores-per-addr`, `-max-scores-per-name`); `server/admin.go` `clearScores` (`POST /admin/v1/scores/clear`); tests `server/score_share_test.go`, `server/store/share_limit_test.go`, `store/storetest` "clear" |
| Rooms per address | `server/rooms.go` `roomAddrKey`, `addrRoomsFull` (`-max-rooms-per-addr`, counted in `server/title_rules.go` `roomAdded` and `roomRemoved`; also checked by `server/xlive.go` REGISTER); tests `server/room_addr_limit_test.go`, `TestXLiveLimits` "rooms per address" |
| Search filter | `server/rooms.go` `searchRooms` (the optional flags mask and value; capability `capSearchFilter`); tests `server/search_filter_test.go` |
| Invites | `server/invites.go`: `sendInvite`, `findPlayer`, `room.grant`, `room.invited` (SEND_INVITE, the INVITE push and the one-use grant for an invite-only room; capability `capInvites`, GET_CAPS want bit `wantInvite`); tests `server/invites_test.go`. Clients on `nightly` include `psnr_send_invite` and `psnr_invite_parse` in `client/psnr.c`, `Conn.SendInvite` and the `*Invite` push in `app/internal/client`; tests `client/test_invites.c` (run by `server/client_invites_test.go`) and `app/internal/client/invite_test.go` |
| Matching2 calls | `server/matching2.go`: `setMemberData`, `getRoomsExternal`, `getUsers`, `visibleTo` (SET_MEMBER_DATA, GET_ROOMS_EXTERNAL, GET_USERS; capability `capMatching2`); tests `server/matching2_test.go`, `client/test_matching2.c` run by `server/client_matching2_test.go` |
| Operator notice | `server/notice.go`: `sendNotice`, `broadcastNotice`, `current` (the NOTICE text sent to clients that asked for it) |
| Proxy, logging | `server/proxy.go` (PROXY v1/v2, `-trusted-proxies`); `server/logging.go` (`log/slog`) |
| Lifecycle | `server/lifecycle.go` (`Shutdown`, `ready`); `server/replace.go` (pid file, `listenGame`, `-replace`); `server/proc_linux.go`, `server/proc_other.go`, `server/sys_unix.go`, `server/sys_windows.go` |
| Status HTTP (`-http`) | `server/api.go` (`HTTP()`, `/healthz`, `/api/stats`, `authorized`); `server/status.go` embeds `status.html`, `status.css`, `status.js` and builds the CSP; `server/titles.go` + `server/titles.tsv`; display tags after member names in `server/tags.go` (`memberTag`); `/metrics` (opt-in, Prometheus text) in `server/metrics.go` (`metricsText`, `serveMetrics`); `-http-addr-file` (the bound status address written for the program that started the server) in `server/addrfile.go` (`checkAddrFileDir`, `writeAddrFile`, `removeAddrFile`), wired in `server/main.go` |
| Admin HTTP (`-admin`, experimental) | `server/admin.go`: `newAdminServer`, `handler`, `GET /admin/v1/state` (read token), `GET /admin/v1/connections` and `GET /admin/v1/bans` (write token); `server/moderation.go`: `moderate` for `POST /admin/v1/kick`, `/admin/v1/ban` and `/admin/v1/unban` (write token), `loadModerationBans` and `saveModerationBans` for the ban file |
| `open-net dev`, development titles (`-dev-titles`) | `server/dev.go`: `runDev`, `runDevWith`, `parseDevFlags`, `prodEnv`, `choosePort`, `listenDev`, `newDevServer`, `renderDevBanner`; `server/devtitle.go`: `isDevTitle`, `titleAllowed` (checked in `hello`); tests `dev_test.go`, `devtitle_test.go`; [docs/dev-server.md](dev-server.md) |
| `open-net init`, `open-net host`, `open-net pass` (set up and try a server) | `server/initcmd.go`: `runInitWith`, `initOptions.validate`, `renderEnv`, `renderUnit`, `renderCompose`, `writeFiles`; `server/hostcmd.go`: `runHostWith`, `newHostServer`, `runPassWith`; `server/hostkit.go`: `checkPublicHost`, `joinLink`, `signingKey`; tests `init_test.go`, `host_test.go`, `app/internal/addlink/hostlink_test.go`; [docs/public-server.md](public-server.md#set-a-server-up-with-open-net-init) |
| `open-net netem` (bad-network UDP proxy) | `server/netem.go`: `runNetem`, `runNetemWith`, `parseNetemFlags`, `netemAddr` (loopback unless `-lan`), `impairment` (`newImpairment`, `next`: seeded delay, jitter and loss), `delayLine`, `netem` (`startNetem`, `serveUDP`, `session`, `serveSession`, `serveTCP`, `reap`), `renderNetemBanner`; tests `netem_test.go`; [docs/dev-server.md](dev-server.md#testing-on-a-bad-network) |
| Title rules (`-title-rules`) | `server/title_rules.go`: `loadTitleRules`, `parseTitleRules`, `reloadTitleRules`, `peerRelayOff`, `relayOffPair`, `limitsFor`; `server/title_peer.go` (`-no-peer-titles`) |
| Medius (`-medius`) | `server/medius.go`: a listener that accepts and closes every connection; no Medius protocol is implemented |

## C and Python clients (`client/`)

| Part | Files |
| --- | --- |
| Protocol client (C, no threads) | `client/psnr.c`, `client/psnr.h`. Groups: connect and poll (`psnr_connect`, `psnr_send`, `psnr_poll`, `psnr_call`), decoders for rooms and scores, relay (`psnr_stream_connect`, `psnr_stream_accept`, `psnr_relay_wrap`), discovery (`psnr_discover`), sign-in (`psnr_auth`) |
| Trophy SDK (C) | `client/psnr_app.c`, `client/psnr_app.h`: `psnr_app_load_grant`, `psnr_app_unlock`, `psnr_app_status`. Independent of `psnr.c` |
| Python client | `client/python/psnr_client.py` (`Client`); stdlib only; every control-connection request, but not the two stream legs, UDP datagrams or probes (docstring, :3-8) |
| Examples | `client/examples/minimal.c`, `client/examples/app_trophy.c`, `client/examples/app_trophies.json`, `client/examples/guide/` (`first.c`, `lobby.c`, `join_async.c`, `follow.c`, `scores.c`, `unit_test.c` and the shared `psnr_util.h`: the SDK guide's whole programs, checked against it by `server/client_guide_test.go`, and `adapter.c`, the threaded example of [Write your own runtime adapter](runtime-adapter.md), which the same test builds and runs) |
| Library build | `client/Makefile`, `client/CMakeLists.txt` (both build the static `libpsnr` from `psnr.c`, `psnr_app.c`, `psnr_peer.c`, `psnr_pair.c`, `psnr_lockstep.c` and `psnr_room.c`). CMake also exposes `psnr::sources` for `psnr.c` alone, and the opt-in `psnr::pair_sources`, `psnr::lockstep_sources` and `psnr::room_sources` |
| Shared kit transport (C) | `client/psnr_peer.c`, `client/psnr_peer_internal.h` (internal): the UDP socket layer, tags, hello, ping, relay send and room-code parsing that the pair and room kits share |
| Room admission (pair and room kits) | `TestCClientAdmission` in `server/client_admission_test.go` runs `client/test_admission.c` against loopback replies for capability checks, invite confirmation, explicit public hosting and retry after failure. The room snapshot reports the access known at entry. `TestCClientInviteWindow` in `server/client_invite_window_test.go` runs `client/test_invite_window.c`: a third client joins an invite-only host's room before SET_ROOM_ACCESS (an expected failure, see [Known limits](pair-kit.md#known-limits)). |
| Room kit (C) | `client/psnr_room.c`, `client/psnr_room.h`: up to 16 members, a link to each (punching, relay fallback, build check, round trip), events and datagrams to one member or all ([Room kit](room-kit.md)). Example `client/examples/pair/room_chat.c`; tests `client/test_room.c` run by `server/client_room_test.go` and `client/test_room_size.c` (rooms of 10 and 16) run by `server/client_room_size_test.go` `TestCClientRoom` also checks the server key (`server_key`, sent with `psnr_set_compat_key` in `do_connect`). `client/test_room_sends.c`, run by `TestCClientRoomSends` (no server: every datagram the kit sends is recorded; relay-only sends, withheld member addresses, the size limit). |
| Game menu roster (C++17) | [`client/room_snapshot.hpp`](../client/room_snapshot.hpp) copies room state. `client/examples/pair/room_snapshot.hpp` keeps the example include working. `TestCClientRoomSnapshot` in `server/client_room_test.go` runs `client/test_room_snapshot.cpp` on direct and relayed links. See [Members and links](room-kit.md#members-and-links). |
| [In-game room overlay](../client/overlay/README.md) | `client/overlay/` holds the optional CMake target, `room_overlay.hpp` and `.cpp`, `room.rml` and `room.rcss`. `client/examples/room-overlay/` builds the SDL2 host (`host.hpp`, `main.cpp`), room owner (`game.hpp`) and `tests.cpp`. `.github/workflows/room-overlay.yml` runs the render and input checks. |
| [Godot extension](godot.md) | `client/godot/`: `src/open_net_client.cpp` (`OpenNetClient`: `connect_to_server`, `poll`, `dispatch`, the request methods), `src/open_net_room.cpp` (`OpenNetRoom`: `host_room`, `join_room`, `poll`), `src/open_net_lockstep.cpp` (`OpenNetLockstep`: `host`, `join`, `poll`, the frame calls, and the C callbacks `cb_save`, `cb_load`, `cb_advance` that call the game's Callables), `src/worker.cpp` (`Worker`, the thread that runs blocking connects), `src/register_types.cpp`; build `SConstruct` with godot-cpp from `fetch-godot-cpp.sh`; demo project `demo/`; headless tests `tests/test_*.gd` run by `tests/run.sh` (not run by CI yet) |
| Pair kit (C) | `client/psnr_pair.c`, `client/psnr_pair.h`: two players, a room code, punching with relay fallback, a build check ([Pair kit](pair-kit.md)). Example `client/examples/pair/pair_chat.c`; test `client/test_pair.c` run by `server/client_pair_test.go` |
| Reply types | the `want` argument of `call` and `replyFields` in `app/internal/client/client.go` (each request passes its one reply type), `REPLY_TYPE` in `client/python/psnr_client.py`, `reply_type` and `call_impl` in `client/psnr.c`. Tests in `client/python/test_reply_table.py` and `client/test_reply_type.c` (run by `TestCClientReplyType` in `server/client_call_test.go`) |
| C typed decoders | `psnr_room_access_parse`, `psnr_score_recorded_parse`, `psnr_stream_ready_parse`, `psnr_member_joined_parse`, `psnr_member_left_parse`, `psnr_room_data_parse`, `psnr_room_msg_parse`, `psnr_kicked_parse`, `psnr_route_parse`, `psnr_peer_key_parse` and `psnr_stream_offer_parse` in `client/psnr.c` and `client/psnr.h`; tests `client/test_decoders.c`, run by `TestCClientDecoders` and `TestCClientDecodesLiveFrames` in `server/client_decoders_test.go`; fuzzed in `client/fuzz_wire.c` |
| C client fuzzers | `client/fuzz_common.h` (mutation engine), `client/fuzz_wire.c`, `client/fuzz_peer.c`, `client/fuzz_room.c`, `client/fuzz_lockstep.c`, run under sanitizers by `server/client_fuzz_test.go` ([Testing](testing.md#fuzzing-the-c-client)) |
| Lockstep kit (C) | `client/psnr_lockstep.c`, `client/psnr_lockstep.h`: delay-based or rollback input exchange over the pair kit with resends and desync detection; rollback is the `rb_` functions ([Lockstep kit](lockstep-kit.md)). Example `client/examples/pair/lockstep_demo.c`; tests `client/test_lockstep_core.c` and `client/test_lockstep.c` run by `server/client_lockstep_test.go`; rollback tests `client/test_rollback_core.c` (simulated network) and `client/test_rollback.c` (two processes, direct, relay and `netem`) with the toy game `client/test_rollback_game.h`, run by `server/client_rollback_test.go`. Hash logs are compared by `tools/desync_compare.py`; `client/examples/pair/hash_log.c` writes one (built and run by `tools/test_desync_compare.py`) |
| Kit path changes (pair, room, lockstep) | `client/test_pair_paths.c` and `client/test_room_paths.c` cut the direct path between players, per direction, with the test-side drop shim `client/test_path_shim.h` (the linker's `--wrap` of `sendto` and `recvfrom`), and check the move to the relay and back, the flow of datagrams and lockstep play; `test_pair_paths.c` also drops each side's first ping or pong (`shim_drop_kit`) and checks that the early pings measure the round trip soon after READY; run by `server/client_kit_paths_test.go` (Linux). In a running process (a Godot game), the test-only `LD_PRELOAD` library `client/tools/pathcut/pathcut.c` does the same on command; `client/godot/tests/test_failover.gd` uses it |
| Pair, room and lockstep examples | `tools/test_pair_examples.py` checks the source and include paths in the build instructions under `client/examples/pair/`. |
| FetchContent example | `client/examples/fetchcontent/CMakeLists.txt` builds `minimal.c` with `psnr::sources`. `tools/test_client_cmake.py` tests the offline build on POSIX with CMake 3.28+, make and a C compiler |

## Desktop app (`app/`)

`app/` is its own Go module (`app/go.mod:1`), separate from the standard-library-only server module.

| Part | Files and symbols |
| --- | --- |
| CLI | `app/cmd/open-net-app/main.go` `run` (dispatch: ui, tui, host, check, profile commands); `ui.go` `runUI`, `runHost`; `window.go` `delegateToWindow`; `framework.go` `runFramework` |
| Local web controller | `app/internal/webui/server.go` (`Server`, `handle`, `setupDone`, embedded `assets/`: `index.html`, `app.js` with `setupSteps`, `ageWords`, `roomsNote`, `failureHints`, `copyText`, `inviteKind`, `inviteLoopbackOnly`, `inviteWanted` and `renderSetup`, `app.css`), `actions.go`, `serverlist.go`, `invite.go` (`buildInvite`, the injectable `addrLister`), `invite_link.go` (`buildInviteLink`: the invite link and QR SVG for the running host; `POST /api/host/invite-link`; `makeInviteLink` in `app.js`), `host_status.go` (`buildHostStatus`, the injectable `statsReader` that wraps `tui.FetchHTTPStats`; `POST /api/host/status`; `statusUptime`, `statusRows` and `statusKey` in `app.js`), `lan.go` (`buildLAN`, `lanPort`, the injectable `discoverer` that wraps `client.Discover`; `POST /api/lan/find`; `State.lan`; `lanPortFrom`, `lanRows` and `lanNote` in `app.js`) |
| [Companion projects](integrations.md) | `app/internal/webui/assets/app.js` (`launchFields`, `launcherArgs`, `savedLauncher`, `catalogID`, `recompOptions`, `archipelagoTarget`), dialogs in `index.html` and tests in `tools/client_ui.test.js`. Saved RecompLauncher games use `gamelist.go` and the regular `/api/games/play` path. One-off links stay in the UI. Linux session detection lives in `app/internal/launch/recomp.go` and restart confirmation in `app/internal/webui/launcher.go`, covered by `recomp_linux_test.go` and `launcher_linux_test.go`. |
| Web UI features | `app/internal/webui/`: `doctor.go` (the connection doctor, `/api/doctor`), `gamelist.go` (`GameRow`, the saved games list), `recent.go` (`recent.json` and `/api/recent`: when each saved game and server was last opened, added or started, for the sidebar's short lists), `partners.go` (public room feeds of watched saved servers), `colours.go` (`ColourSet`, `/api/colours`); every `/api/*` action is registered in `actions.go` (`/api/recent`, which changes no list, is answered in `server.go` before the one-action lock) |
| Terminal UI and shared services | `app/internal/tui/` (`ProfileSession` in `profile.go`; `Fetcher`, `Protocol`, `NativeStatus` in `status.go` and `http_status.go`; `ServerStats` in `server_stats.go`; `FetchPartnerRooms` in `partner_status.go`; `CompatShort` in `http_view.go`; `server_view.go`, `field.go`, `text.go` (`clean` for server text), `theme.go` (palette)) |
| Game-protocol client | `app/internal/client/`: `wire.go` (framing, field codecs), `messages.go` (typed messages, `HelloAck` flags), `requests.go` (one method per request: `Hello`, `Caps`, `Auth`, `SearchRooms`, `Ranking`, `SendInvite`, `SetCompatKey`, `SetRoomData`, `RoomMessage`, `KickMember`, `SetRoomAccess`, `JoinByCode`, `SetMemberData`, `RoomsExternal`, `UsersRoom`, ...), `rtt.go` (`RTT`, `ReportRTT`), LAN discovery |
| Owned server child | `app/internal/host/host.go` (`Manager.Start` runs the sibling `open-net-host` with fixed hardening flags, `-http 127.0.0.1:0` and `-http-addr-file` in its private folder, then reads the reported status address with `readStatusAddress` and `parseStatusAddress`; `process_*.go` per platform; `statusaddr_*.go`: `notWrittenYet`, the Windows open errors that mean the file is still being renamed into place); tests in `host_test.go` (real server) and `host_addr_test.go` (`fakeChild`, the test binary as a stand-in server); the web UI's start, stop and invite actions in `app/internal/webui/host_start_test.go` |
| Single instance | `app/internal/appinstance/instance.go` (`Acquire`, `Reopen`, `ReopenWith`; `lock_unix.go`, `lock_windows.go`) |
| Add-server and join links | `app/internal/addlink/addlink.go` (`Parse`, `Check`, `Action`), `join.go` (`ParseJoin`, `CheckJoin`) and `invite.go` (`Invite`, `VerifyInvite`: the link a server's owner gives to friends); `app/internal/qr/` (`Encode`, `Code.SVG`, `Code.Text`: the QR encoder, standard library only, with `gf.go` for the Reed-Solomon code); `open-url` in `app/cmd/open-net-app/main.go`; `open-net-app invite` in `app/cmd/open-net-app/invite.go`; `--add-link` and `--join-link` in `ui.go`; `OfferAdd`, `OfferJoin` and the `/api/open` offer in `app/internal/webui/server.go`; `addOfferFields`, `applyAddOffer`, `joinOfferFields` and `applyJoinOffer` in `app.js` |
| Settings, server list | `app/internal/config/` (`open-net.ini`; custom colours in `colours.go`), `app/internal/servers/servers.go` (`servers.json`: `Key`, `Normalize`, `Validate`, `List.Add`), `app/internal/games/games.go` (`games.json`: the player's games, `StampOf`, `ConfirmedFor`, `LaunchKey`) `lastused.go` (`games-last.json`) and `trophychoice.go` (`games-trophies.json`); file identity and owner checks in `identity_*.go`, `owner_unix.go` |
| Play | `app/internal/launch/launch.go` (`CheckServer`, `CheckTitle`, `CheckRoom`, `Env`: starts a saved game's program with checked `PSNR_*` values, no shell); `detach_*.go`, `inherit_*.go` |
| Check history | `app/internal/history/history.go` (`Store.Add`, `Samples`, `Forget`: the last Check results per saved server) |
| Browser fallback | `app/internal/desktop/browser.go` (`OpenBrowser`); `terminal.go` (`Launch`: opens the terminal UI when a Linux desktop starts the app without a terminal) |
| Framework | `app/framework/`: `store.go` (profiles, trophies), `broker.go` (loopback `RPT1` broker), `archive.go` (encrypted export), `social_limits.go` (`TitleLimits`, `ClampFor`: a list cut to a title's array size), `social_client.go` and `social.go` (HTTPS mutual-TLS friends), `types.go` (package doc, shared types), `io.go` (strict JSON decoding) with `io_unix.go`/`io_windows.go` |
| Native window | `app/shell/` (Rust, Tauri 2; `src/main.rs`, `build.rs`); shipped as `open-net-window` per `scripts/release-build.sh`, with `THIRD-PARTY-WINDOW.txt` written by `tools/third_party.py` (tested by `tools/test_third_party.py`); the Go programs' licence texts, `THIRD-PARTY-GO.txt`, come from `tools/third_party_go.py` (tested by `tools/test_third_party_go.py`) |
| Packaging | `app/share/applications/open-net.desktop` |
| Integration test | `app/integration/framework_test.go` |

## Site, tools and scripts

- [Local documentation index](docs-index.md) uses `tools/docs_index.py`, `tools/docs_index.html` and the search script `tools/docs_index.js` with `docs/Doxyfile.xml` or a header scan. Tests in `tools/test_docs_index.py` and `tools/docs_index.test.js` use `tools/testdata/doxygen/`. `tools/site.py` builds the same index (header scan) into `site/docs/` for the website; `tools/test_site.py` (`DocsPageTest`) covers it.
- `tools/*.py` generators write checked-in outputs, and each takes `--check` to compare bytes: `tools/site.py` (the
  five `site/` files and `site/docs/`; CI only builds them, and `site-regenerate.yml` commits them after a merge), `tools/features.py` (`docs/features.md` from `docs/features.tsv`), `tools/badges.py`
  (`docs/img/badges/`), `tools/project_facts.py` (`docs/project-facts.svg`), `tools/art/make_art.py` (`docs/img/banner.svg`,
  `banner.png`, `social.png`, `term-*.png` and `tools/art/art.json`). `tools/site_action.py` holds the script of
  `site/action.html` for `tools/site.py`. `tools/single_header.py` writes `psnr_single.h` (the C client and its kits in
  one stb-style header, not checked in) and takes `--check FILE`; tested by `tools/test_single_header.py`.
- `tools/art/`: `capture.sh` records the transcripts in `docs/art/transcripts/` from a loopback run; `capture-app.sh`,
  `capture-status.sh` (with `capture-app.mjs`, `capture-status.mjs`, `pin.mjs`, `status-frame.js`, `browser-env.sh`)
  take the app and status page screenshots. `tools/capture.test.js` checks when frames are stable. `screens.sh` compares two fresh runs of the views in `screens.txt` using the pinned renderer.
- `tools/art/ui.py` embeds `controls.css`, the palette and symbols in both interfaces. It draws the Linux,
  AppImage and window icons and the README divider. `tools/art/test_ui.py` checks the generated resources.
- `site/` holds the hand-written front end (`terminal.js`, `action.js`, `discuss.js`, `nav.js`, `style.css`).
  The pages, `site/data.json` and `favicon.svg` are generated. The favicon uses the same mark as the desktop.
- Checkers: `tools/repo_check.py` (tracked layout, links, the old-name rule: the pre-rename project name, `OLD_NAME`, only where
  `OLD_NAME_ALLOWED` lists it, and no repeated entry under one CHANGELOG version; policy in `tools/repo_layout.json`),
  `tools/check_conformance.py` (requires named Go tests to pass), `tools/loopback.py`, `tools/check_fail2ban.py`,
  `tools/desync_compare.py` (the first differing frame of two lockstep hash logs; tested by `tools/test_desync_compare.py`),
  `tools/privacy_scan.py` (identities, attribution lines, private terms and gitleaks over a commit range; settings in
  `tools/privacy_scan.json`; tested by `tools/test_privacy_scan.py`).
- `scripts/`: `bump-version.sh`, `check-release.sh`, `release-build.sh`, `release-notes.sh`, `build-appimage.sh`,
  `check-deploy.sh`, `check-mingw.sh` (the C client built with MinGW and run under Wine), `install.sh`/`install.ps1` with their tests, `test-shell-window.sh`, `build-docs.sh` (the C API
  reference with `docs/Doxyfile` into a given folder; tested by `tools/test_build_docs.py`), `appimage/`.
- `setup.sh` and `Setup.cmd` build the server and write a launcher; `flake.nix` defines only a dev shell.

## CI and deploy

| Piece | Where |
| --- | --- |
| CI for PRs to `nightly` and `main`, pushes to `main` | `.github/workflows/ci.yml`: jobs `test`, `app`, `shell`, `govulncheck`, `cargo-audit`, `secrets`, `nat-lab` |
| Static analysis | `.github/workflows/codeql.yml` |
| Privacy scan | `.github/workflows/privacy-scan.yml` (job `privacy-scan`): `tools/privacy_scan.py` over each pull request's commits, in the merge queue and on demand ([CONTRIBUTING.md](../CONTRIBUTING.md#privacy-scan)) |
| Website regeneration | `.github/workflows/site-regenerate.yml`: after each push to `nightly`, opens or updates the one site: regenerate pull request that brings `site/` up to date, and starts the required checks on it ([website.md](website.md#how-site-is-updated)) |
| Desktop and status page | `nightly-ui.yml` compares independent renders and checked-in art. `nightly-desktop-check.yml` exercises browser and launcher paths; it reports on every pull request to `nightly`, and its `changes` job skips `desktop` and `windows` (reported as passed) when no desktop path changes |
| In-game overlay | `room-overlay.yml` tests the optional C++ menu, virtual controller and local peer traffic on relevant changes |
| Review workflow checks | `tools/test_review_workflows.py` checks PR targets and deployment boundaries |
| Release draft | `.github/workflows/release.yml` (tag push; creates a draft pre-release, never publishes; a manual run is a build-only dry run) |
| After publish | `.github/workflows/release-check.yml`, `release-notify.yml`, `container.yml` |
| Nightly build | `.github/workflows/nightly-build.yml` (daily from `main`'s copy; builds `nightly` with `release.yml` called as `channel: nightly` and `godot-addon.yml`, then replaces the `nightly-build` pre-release; a manual run without `publish` is a dry run) ([releasing.md](releasing.md#nightly-builds)) |
| Weekly race run | `.github/workflows/weekly-race.yml` (Sundays from `main`'s copy; asks for a run on `nightly` that runs the server and app suites three times over with `-race`; results only) |
| Godot add-on build | `.github/workflows/godot-addon.yml`: Linux x86_64 and arm64, Windows x86_64 (MinGW-w64), debug and release, packaged as one zip; also runs on pull requests that change `client/godot/` or the C client |
| Pages | `.github/workflows/pages.yml`: a build job that uploads `site/` and a separate deploy job (only when the repository variable `PAGES_ENABLED` is `true`) |
| Container | `docker/Dockerfile` (two-stage, non-root uid 10001); compose variants in `docker/` |
| Examples | `deploy/` (env file, systemd unit, proxy configs, fail2ban); nothing there runs by itself |
| NAT lab | `lab/run.sh`, `lab/docker-compose.yml`, `lab/router.sh`, `lab/player.sh` (routes a player through its router, then runs natcheck), `lab/natcheck.c`; the probe pacing scenario without Docker: `lab/pacing.py` (builds, runs and checks against its baseline) and `lab/pacing.c` (the kits with a probe-loss shim) |
| Server action for ports' CI | `.github/actions/server/action.yml` (composite; inputs and outputs), `start.sh` (download, `SHA256SUMS` check, start, health wait), `test.sh`; [ci-action.md](ci-action.md) |

## Entry points

| Entry | Location |
| --- | --- |
| Server binary | `server/main.go` `main` |
| TCP, UDP, status, admin, Medius loops | `Server.Serve` (`server/server.go`), `Server.ServeUDP` (`server/udp.go`), `Server.HTTP` (`server/api.go`), `adminServer.Serve` (`server/admin.go`), `mediusListener.Serve` (`server/medius.go`) |
| Reload on SIGHUP | `Server.reloadPass` (`server/pass.go`), `adminServer.reload` (`server/admin.go`), `Server.reloadTitleRules` (`server/title_rules.go`), wired in `server/main.go` |
| App binary | `app/cmd/open-net-app/main.go` `main`; subcommands `ui` (default), `tui`, `host serve`, `check`, `invite`, `open-url`, `version`, `help`, and `profile`, `trophies`, `friends`, `account-relay` |
| Native window | `app/shell/src/main.rs` `main` |
| C API | `client/psnr.h`, `client/psnr_app.h` |
| Python client | `client/python/psnr_client.py` `Client` and its `__main__` block |
| Generators and checks | `tools/site.py`, `tools/features.py`, `tools/badges.py`, `tools/project_facts.py`, `tools/art/make_art.py`, `tools/repo_check.py`, `tools/loopback.py`, `tools/third_party.py` (`THIRD-PARTY-WINDOW.txt` for the release), `tools/third_party_go.py` (`THIRD-PARTY-GO.txt`), `tools/single_header.py` (`psnr_single.h`) |
| Release | `scripts/release-build.sh`, `scripts/check-release.sh`, `.github/workflows/release.yml` |
| NAT lab | `lab/run.sh`; probe pacing `lab/pacing.py` |

The [hub proposal](hubs.md) describes a possible directory above these services. Federation has no runtime path in this revision.

## Data and control flow

### Main request path

```mermaid
flowchart LR
  conn["TCP connection"] --> serve["Serve<br/>(accept)"]
  serve --> admit["admit<br/>PROXY header, limits"]
  admit --> run["run<br/>read loop, deadlines, rate"]
  run -- "first frame 0x30/0x31" --> leg["streamLeg<br/>(relay)"]
  run --> handle["handle<br/>dispatch"]
  handle -- "0x20-0x22" --> sc["scoreRequest<br/>outside s.mu"]
  sc --> st[("store.Store")]
  handle -- "everything else,<br/>under s.mu" --> h["hello, peerAuth, getCaps,<br/>heartbeat, room handlers"]
  h --> q["client.send<br/>output queue"]
  sc --> q
  q --> w["writeOutput<br/>goroutine"]
```

`Serve` (`server/server.go`) wraps each accepted socket and runs `admit`, which reads an optional PROXY header
(`server/proxy.go`), applies per-address, total and unauthenticated limits, and creates the `client`. `run` reads frames
with `readPacketLimit` (`server/proto.go`), diverts a connection whose first frame is STREAM_CONNECT or STREAM_ACCEPT
to `streamLeg`, and applies the request rate. `handle` answers ERROR 7 for any request before HELLO, sends score
requests to `scoreRequest` without holding `s.mu` (`server/scores.go`, 2 s store timeout), and runs the rest in one
switch under `s.mu`. Handlers return pushes for other clients; `flush` queues them while the lock is held, and all
writes go through `client.send` into the bounded queue in `server/output.go`.

### Relay path

```mermaid
flowchart LR
  rp["routePush<br/>relayStream decides"] --> a["initiator: new TCP conn,<br/>STREAM_CONNECT"]
  a --> sl["streamLeg<br/>token, -relay, pass"]
  sl --> off["STREAM_OFFER push<br/>to target"]
  off --> b["target: new TCP conn,<br/>STREAM_ACCEPT"]
  b --> aw["awaitAcceptOr<br/>(10 s, or the connecting<br/>leg closing, see watchLeg)"]
  aw --> rd["STREAM_READY<br/>both ends"]
  rd --> sp["splice<br/>idle cut-off, write timeout"]
  rd --> cut["streamCutReason, rearmStreams<br/>pass lapse or revoke"]
  udp["UDP 'PSNR' 0x03"] --> ru["relayUDP<br/>to probed endpoint"]
```

Relaying is opt-in (`-relay`). `relayStream` (`server/relay.go`) decides per pair whether a viewer is told to use the
relay (never under `-no-peer-titles` or a `-title-rules` entry with `peer` or `relay` false, via `relayOffPair`, always under `-relay-force`, otherwise only when the target has probed, sits behind a NAT and is not on the viewer's
network; all of it needs `-relay`). The client side is `stream_leg` in `client/psnr.c`. `splice` ends a stream on idle or a write timeout; a pass that lapses or is revoked is handled outside it
(`streamCutReason`, `rearmStreams`). The UDP side goes `serveUDP` to `relayUDP` after token, room-share, pass and source
checks. Direct paths use PROBE and PUNCH datagrams; the server records each client's observed UDP endpoint
(`server/udp.go`).

### Pass check

```mermaid
flowchart LR
  auth["AUTH 0x05<br/>(handle)"] --> ha["handleAuth"]
  ha --> cp["checkPass<br/>signature, issuer, audience,<br/>expiry, key id, revoked"]
  cp --> lock["under s.mu:<br/>revocation recheck, subject,<br/>per-account cap"]
  lock --> ok["scopes and expiry set;<br/>live streams re-armed"]
  hup["SIGHUP"] --> rl["reloadPass<br/>keys + revoked file"]
  rl -. "replaces" .-> cfg["Server.pass<br/>(atomic pointer)"]
  cp -. "reads" .-> cfg
```

Passes are off unless `-pass-key-file` is set (`server/main.go` loads keys with `loadPassKeys`). Verification runs
before `s.mu` is taken; three refused passes close the connection (`maxAuthFails`). `passAllows` is the scope check
used by relay and caps. A failed reload keeps the old settings. The client side is `psnr_auth` in `client/psnr.c`.
Test vectors are in `server/testdata/pass_vectors.jsonl`.

### App path

```mermaid
flowchart LR
  win["open-net-window<br/>(shell/src/main.rs)"] -- "spawns ui --url-file" --> app["open-net-app<br/>runUI"]
  app --> web["webui.Server<br/>loopback only"]
  win -- "reads link, opens webview" --> web
  app -. "no window beside it" .-> br["desktop.OpenBrowser"]
  web --> play["/api/play"]
  play --> f["NativeStatus -> Protocol"]
  f --> srv[("server")]
  web --> hostm["host.Manager"]
  hostm -- "child process" --> srv
  web --> g["/api/grant<br/>ProfileSession.Grant"]
  g --> br2["framework.Broker<br/>loopback"]
  sdk["client/psnr_app.c"] --> br2
```

The window program starts `open-net-app ui` and reads a one-use launch link from a private file; the page exchanges the
bootstrap token for a session token at `/api/open` (`app/internal/webui/server.go`). Without a window, `delegateToWindow`
returns and the app opens the system browser (`app/cmd/open-net-app/window.go`). Contact with a server happens only on
explicit actions such as `/api/play`, `/api/servers/check`, the `check` command, or starting the owned host child.

### Release flow

```mermaid
flowchart LR
  tag["tag vX.Y.Z pushed"] --> win["release.yml: window job<br/>cargo build x3"]
  tag --> lic["release.yml: licences job<br/>tools/third_party.py"]
  lic --> bld
  win --> bld["build job<br/>check-release.sh --tag, third_party_go.py,<br/>vet, tests, release-build.sh"]
  bld --> dr["draft job<br/>gh release create --draft --prerelease"]
  dr --> man["maintainer publishes by hand"]
  man --> cc["container.yml<br/>image build, smoke test, push"]
  man --> rc["release-check.yml<br/>assets, checksums, installers"]
  man --> rn["release-notify.yml<br/>notification if configured"]
```

`release.yml` never publishes; it creates a draft pre-release with ten assets. `scripts/bump-version.sh` is the local
step that changes the version in `VERSION`, `server/main.go`, `app/cmd/open-net-app/main.go`, `CHANGELOG.md` and
`README.md`. See [releasing.md](releasing.md) for the process.

### Pages flow

```mermaid
flowchart LR
  src["docs/features.tsv, docs/art/palette.json,<br/>VERSION, docs/running.md, CHANGELOG.md, go.mod"] --> site["tools/site.py"]
  dsrc["client/psnr*.h, tracked docs/*.md"] --> di["tools/docs_index.py"] --> site
  site --> out["site/index.html, data.json,<br/>action.html, discuss.html,<br/>discord-badge.svg, docs/"]
  out --> js["site/terminal.js, action.js<br/>fetch data.json"]
  out --> chk["ci test: site.py builds"]
  night["push to nightly"] --> regen["site-regenerate.yml<br/>runs site.py"] --> pr["pull request<br/>site: regenerate"]
  push["push to main touching site/**"] --> pg["pages.yml<br/>if PAGES_ENABLED is true"]
  pg --> dep["upload site/, deploy-pages"]
```

## Build and test map

Commands run from the repository root. [BUILDING.md](../BUILDING.md) and [testing.md](testing.md) have the full instructions; this table only says what each test is and where CI runs it.

| What is tested | Command | Where it runs |
| --- | --- | --- |
| Server format, vet, unit and loopback tests | `gofmt -l server`, `go vet ./...`, `go test -race -json ./...` through `tools/check_conformance.py` (the tests passed as `--require` in `ci.yml`) | `ci.yml` job `test`, Linux |
| Server tests without race | `go test -v ./...` | `ci.yml` job `test`, Windows |
| Room chat example | `TestCClientRoomChat` in `server/client_room_chat_test.go` builds `client/examples/pair/room_chat.c` in strict C11 mode and checks a two-process exchange on loopback | Required by `ci.yml` job `test`, Linux |
| C client (`test_psnr.c`, `test_stream.c`, `test_auth.c`, `test_connect_wait.c`, `test_call_deadline.c`, `test_queue_bounds.c`, `test_relay_pair.c`, `test_relay_wrap.c`, `test_call.c`, `test_env.c`, `minimal.c`) | Go tests in `server/` (`client_test.go`, `rtt_client_test.go`, `client_stream_test.go`, `client_auth_test.go`, `client_connect_wait_test.go`, `client_relay_pair_test.go`, `client_relay_wrap_test.go`, `client_call_test.go`, `client_env_test.go`, `client_call_deadline_test.go`) compile and run them; skipped without `cc`, `gcc` or `clang` | Linux CI inside `go test`; also `python3 tools/loopback.py` (`TestCClient` plus four app tests) |
| C client on MSVC | compile and link of `psnr.c`, `minimal.c`, `psnr_app.c`, `app_trophy.c`; not run | `ci.yml` job `test`, Windows |
| Python client | `python3 -m unittest discover -s client/python -v`; skips without `PSNR_SERVER` or Go | `ci.yml` job `test` |
| Python sign-in and UDP relay | `server/client_python_auth_test.go` runs `server/testdata/python_auth_relay.py` against a loopback server with disposable passes. UDP is test-only. | Required on Linux in `ci.yml` |
| Go client fuzz | `app/internal/client/fuzz_test.go`: `FuzzDecodeReply`, `FuzzDecodePush`, `FuzzCleanNotice`, `FuzzReadFrame`, `FuzzParseDiscoverReply`, `FuzzApply`, `FuzzConnReplies`, `FuzzEncode`; plain regression tests `apply_test.go`, `reply_then_close_test.go` | seeds in `go test ./...`; `go test -fuzz` by hand |
| Protocol layouts | `server/protocol_layouts_test.go`: `TestProtocolLayouts` (every reply and push of docs/protocol.md section 4 read at its exact size and fields from a running server; the tables' sizes, plain numbers and formulas such as `30 + subject + body + data`, are parsed out of the page and their bases compared), `TestProtocolEdgeAnswers` | part of `go test ./...` |
| Standards the docs name | `server/standards_test.go`: `TestEd25519RFC8032Section71` (RFC 8032 section 7.1 vectors through `crypto/ed25519`), `TestEd25519RefusesUnreducedS`, `TestPassVerifiesWithRFC8032Key`, `TestPassBase64IsRFC4648Section5`, `TestPassPayloadNotUTF8IsRefused`; `app/internal/tui/rfc3339_test.go`: `TestCachedSnapshotTimeIsRFC3339`. The findings are in [Standards check](standards.md) | part of `go test ./...` |
| Fuzz | `FuzzReadPacket`, `FuzzHandle` in `server/fuzz_test.go`; in `server/fuzz_wire_test.go` `FuzzReadPacketLimit`, `FuzzReader`, `FuzzSendInvite`, `FuzzRoomRequests`, `FuzzMatching2Requests`, `FuzzScoreRequests`, `FuzzSessionRequests`, `FuzzRelayLeg`, `FuzzUDPDatagram`, `FuzzXLiveStream`, `FuzzProxyHeader`, `FuzzTitleRules` and `FuzzSmallParsers`; in `server/fuzz_auth_test.go` `FuzzPassCheck`, `FuzzPassClaims` and `FuzzAuthRequest` (AUTH and the pass parser, with a signing key made in each run); `FuzzAdminAuth` in `server/admin_test.go`, `FuzzReadProxyHeader` in `server/proxy_test.go` | `go test -fuzz` by hand |
| Store backends | `server/store/store_test.go` runs `storetest.Run` (`server/store/storetest/storetest.go`) against the memory and file backends; `file_test.go`, `file_unix_test.go` and `memory_limit_test.go` test each backend's own behaviour | part of `go test ./...` |
| Pass vectors | `TestPassVectors`, `TestPassVectorsFileIsCurrent` (rewrite with `PASS_VECTORS_UPDATE=1`) | part of `go test ./...` |
| Repo layout, links, the old name and CHANGELOG repeats | `python3 tools/repo_check.py` (the old-name rule: `OLD_NAME_ALLOWED`, tested in `tools/test_repo_check.py`) | `ci.yml` job `test` |
| Generated files current | `tools/features.py --check`, `tools/badges.py --check` | `ci.yml` job `test` |
| Website builds | `python3 tools/site.py` (not compared with the committed `site/`) | `ci.yml` job `test`, `nightly-ui.yml` |
| Website regenerated | `python3 tools/site.py`, then the site: regenerate pull request | `site-regenerate.yml`, after each push to `nightly` |
| Python tools | `python3 -m unittest -v` | `ci.yml` job `test` |
| Site and status scripts | `node --test` on `terminal`, `status`, `status_role`, `action`, `discuss`, `nav`, `docs_index` tests in `tools/` | `ci.yml` job `test` |
| Desktop and status UI | `python3 tools/art/ui.py --check`, `sh tools/art/screens.sh --check` | `nightly-ui.yml` for the nightly branch |
| README art | `make_art.py --fetch-fonts`, `--check`, `python3 -m unittest -v tools.art.test_make_art` in a pinned Pillow venv | `ci.yml` job `test` |
| Native window dependencies | [Fetch the locked registry entries and check withdrawals and RustSec advisories](../CONTRIBUTING.md#testing) | `ci.yml` job `cargo-audit` |
| Install scripts | `scripts/test-install.sh` (dash and bash), `scripts/test-install.ps1` | `ci.yml` job `test` |
| Server action | `bash .github/actions/server/test.sh` (stub curl, a server built from the checkout) | `ci.yml` Linux test job |
| App module | `gofmt`, `go mod verify`, `go vet -mod=readonly`, `go test -mod=readonly -race -json ./...` (14 required on Linux, 12 without `-race` on Windows) | `ci.yml` job `app` |
| App web UI script | `node --test tools/client_ui.test.js` | `ci.yml` job `app` |
| App cross-build | `GOOS=windows` and `GOOS=darwin` builds; guard that root `go.mod` has no `require` | `ci.yml` job `app` |
| Native window | `cargo fmt --check`, `clippy -D warnings`, `cargo test`, `cargo build`; Linux window test `scripts/test-shell-window.sh` under xvfb | `ci.yml` job `shell` |
| Known vulnerabilities | `govulncheck` for root and `app/` | `ci.yml` job `govulncheck` |
| Secrets in history | `gitleaks git` with `.gitleaks.toml` and two historical invalid grant fixtures in `.gitleaksignore` | `ci.yml` job `secrets` |
| NAT scenarios (cone, symmetric, symmetric-norelay, samelan) | `sh lab/run.sh` | `ci.yml` job `nat-lab` |
| [Probe pacing baseline](../lab/README.md#probe-pacing) (pair and room kits; jittered comparison with `--compare`) | `python3 lab/pacing.py` | Not in CI; `tools/test_lab_pacing.py` checks its measures, baseline check and timer rewrite on synthetic events in the Python suite |
| [Two-player match worksheet](../lab/pilot.md) | `lab/pilot-runs.csv`, `tools/check_pilot.py` | `tools/test_check_pilot.py` checks synthetic records in the Python suite. Gameplay requires manual review. |
| Static analysis | CodeQL for Go and workflow files | `codeql.yml` |
| Release assembly | `scripts/check-release.sh --tag`, `go vet`, `go test -race -count=1 ./...` (root module), vet and race tests for `app/`, `cargo test --locked` for the window, `scripts/release-build.sh` | `release.yml` job `build` |
| Window crate licences | `tools/third_party.py` on `cargo metadata --locked`; its own tests are `python3 -m unittest` (`tools/test_third_party.py`) | `release.yml` job `licences` |
| Go licences | `tools/third_party_go.py` on `go list -deps -json`; its own tests are `python3 -m unittest` (`tools/test_third_party_go.py`) | `release.yml` job `build` |
| Published release | tag shape, asset list, `sha256sum -c`, installer scripts equal the tag | `release-check.yml` |
| Container image | amd64 smoke test (version in log, uid 10001), then push | `container.yml` |
| fail2ban filter | `python3 tools/check_fail2ban.py --out FRESHDIR` (needs `fail2ban-regex` and `fail2ban-client`) | manual offline test |
| Native client and app loopback | `python3 tools/loopback.py` | by hand; see [testing.md](testing.md) |
| Browser acceptance | `tools/site_browser_check.mjs` (with `site_browser_cdp.mjs`), `status_browser_check.mjs`, `client_browser_check.mjs`, `launcher_browser_check.mjs` | Site checks run manually. The nightly desktop workflow runs the other checks on relevant pull requests. `site_browser_cdp.mjs` sends a command again, at most three tries in all, when Chromium answers "No data found for resource" (a response body not stored yet), and logs each retry; `site_browser_cdp.test.js` tests that bound. |

Local library builds: `make` in `client/` (`libpsnr.a`, `psnr.pc`) or the CMake project in `client/CMakeLists.txt`;
server builds with `go build` in `server/` (see `setup.sh`, `Setup.cmd`); `nix develop` gives a toolchain shell.

## Reading test results

The table maps checks to code. For the result of a particular run, use the check details on the
pull request and record the commit, platform and skipped tests. A compiled client, a loopback run and
two players finishing a match answer different questions.

- [Testing](testing.md) covers local protocol, browser and network checks.
- [Title requests](title-requests.md) describes the evidence for a specific game and mode.
- [Release checks](releasing.md) cover archive contents and provenance. The server and app version
  comes from `VERSION`. The window crate has its own package metadata.
- [Website](website.md) explains the generated files. A successful build alone does not establish
  that Pages is enabled or that a public host runs this revision.
