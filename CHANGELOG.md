# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

- App: the window's lockfile takes `field-offset` 0.3.8; every earlier release of that crate is now yanked, which failed
  the cargo-audit check.
- App: when the server or the network ends the desktop app's connection, requests and the keep-alive return an error
  that matches `ErrClosed`, as its comment says, and that still names the cause. Before, only a connection the app
  closed itself matched.
- Client: a room kit room survives the loss of the server connection: members linked directly stay, and datagrams keep
  crossing between them; relayed members leave with reason `PSNR_ROOM_E_SERVER`, the new event
  `PSNR_ROOM_EV_SERVER_LOST` tells the game, and a member whose direct path goes silent afterwards is dropped. Before,
  any server loss closed the room for everyone.
- Server: while it stops, the server no longer tells the members still connected that the others left, so a restart
  does not end rooms whose members are linked directly.
- Server: the `open-net dev` banner says its room code lines are for a game on the pair or room kit, and gives the
  room-number form (`PSNR_ROOM=ROOM`) for a game on the core client's `psnr_env_room64`, which reads no code.
- Docs: the README says the public test server keeps scores across restarts; only rooms may reset.
- Docs: the README's release archives note names the current release inside a version span, so a version bump keeps
  it current, and the install guide points to it instead of naming v0.17.0. `tools/repo_check.py` fails when the note
  names a release outside a span or another than `VERSION`, or the install steps name a fixed release.
- Docs: the feature list, the roadmap and the PC, N64 and Xbox 360 port guides say the C client is two files, `psnr.c`
  and `psnr.h`, not one. `tools/repo_check.py` fails on a line that calls the C client one file without naming `psnr.h`.
- Docs: "What has been tested" in docs/connecting.md says each result covers only its own build, mode and network, and
  the J-STARS Victory VS+ row gives its port revision (not recorded) and network path. `tools/repo_check.py` fails when
  the section loses that line or a row about a game's port states no network path.
- Docs: stale statements fixed. The PC, N64 and Xbox 360 guides mention rollback (partial); the pass notes say a host
  mints passes with `open-net pass`; the Docker README names Go 1.27 and Alpine 3.25 and pulls 0.18.1; the Caddy example
  no longer contradicts its loopback check; NOTICE and the app README give Bubble Tea v2.4.1, and NOTICE lists the pair,
  room and lockstep kits as MIT; AGENTS.md points to `tools/art/controls.css`. Pages that still said "on `nightly`" or
  "not released yet" about netem, invites, latest scores, GET_USERS bit 14, Companion projects and the CI action now say
  v0.18.0 or later, and docs/README.md names v0.18.1 as the current release.
- App: clearer wording in the window. Where the page says a saved server you chose to show rooms for is asked about
  every 30 seconds, it now says to untick Show this server's rooms to stop. The LAN search button reads "Find nearby
  servers"; the broadcast is explained in its confirm step. The service that keeps friend lists is called the "friends
  service", never a "relay", which now means only game traffic on a host. The connection doctor's button
  names the saved server it checks, and its note on Play says the Game server form has unsaved edits and names the saved
  server the doctor would check.
- Tests: a probe pacing scenario in the NAT lab, `lab/pacing.py`, that needs no Docker or root. It runs the pair and room
  kits against a server on loopback, loses chosen probes, and records the current pacing as a baseline: the setup retry
  interval, probes sent, the setup deadline, the time to the first reply after three lost probes, the keep-alive interval
  and its gaps, the time to READY and the path for the cone and symmetric models, and how probes bunch up when eight
  players start together. A run fails, naming the value, when the pacing leaves the baseline. `--compare` runs the same
  with a jittered copy of the kits' two probe timers beside it; the kits themselves are unchanged
  ([Probe pacing](lab/README.md#probe-pacing)).
- Server: `open-net init`, `open-net host` and `open-net pass`, for people who run a server. `init` asks four questions (public address, port, who may join, where data is kept) and writes a settings file and a systemd unit or Docker Compose snippet (printed, or written with mode 0600 into a folder you name; it never replaces a file without `-force`); a friends-only server uses the sign-in passes the server already has, with a signing key that is never printed. `host` starts a friends-only server in one command and prints an `open-net://add` link with the address and port only; `pass` makes a one-hour pass for a friend. Flags and settings of the server itself are unchanged. See [docs/public-server.md](docs/public-server.md#set-a-server-up-with-open-net-init). Tests: every combination of the answers is run by the real server, bad answers and existing files are refused, a client signs in to `host`, and the app's parser reads the printed link ([docs/testing.md](docs/testing.md#the-init-and-host-commands)).
- App: an invite link and QR code for server admins. The Host page's "What to give friends" panel can make the `open-net://add` link for your running host (an **Invite link** button on each address, or a typed name or address and an optional label), with **Copy invite link** and a QR code, and `open-net-app invite [-port N] [-name LABEL] [-qr|-svg] HOST` prints the same. The link holds the server's address, port and label only, never a token, key or pass (`addlink.Invite`, `addlink.VerifyInvite`); an address only this computer can use is refused, and so is a link for a server that listens only on this computer. A shown link goes once the page sees that the server has stopped or restarted. On a friends-only server you give people the pass separately. The new `app/internal/qr` package is a QR encoder in the standard library (byte mode, level M or, for a longer link, L, versions 1 to 7, SVG and terminal output); no dependency was added. It is checked by an independent reader in its tests, and the ZBar decoder read its invite links; no phone camera has been tried. See [servers](docs/servers.md#make-the-link-and-a-qr-code-for-your-own-server) and [testing](docs/testing.md#the-qr-encoder-and-the-invite-link).
- Client: the C lockstep kit's automatic delay (`delay = 0`) is now measured from a short burst of pings at start (16
  pings 50 ms apart, the last 10 of 14 answers, 1.5 s at most) and covers the 90th-percentile round trip plus a jitter
  margin, up to 8 frames, for the game's `frame_rate` (new config field, 0 = 60; a `frame_rate` option in the Godot
  add-on). At 60 Hz a steady 120 ms round trip gives 5 frames and 200 ms gives 7, where the old table stopped at 4; a
  jittery link gets more. Rollback mode keeps its old choice (no margin), now from the median of the burst. New:
  `psnr_pair_measure_rtt`, `psnr_pair_rtt_samples`, `psnr_lockstep_delay_for_samples`, `psnr_lockstep_delay_samples`,
  and the `delay_samples`, `delay_rtt_ms` and `delay_jitter_ms` status fields (also in the Godot add-on's `get_status()`).
  Nothing changes on the wire.
- Client, changed behaviour: `psnr_lockstep_delay_for_rtt` follows the new formula (30 ms gives 2, was 1; an unknown
  round trip gives 3, was 2; the range is 1 to 8, was 1 to 4). `psnr_lockstep_config` and `psnr_lockstep_status_t` have
  new fields at the end: rebuild against the new header rather than linking an older build. The pair kit now matches a
  pong to any of its last 16 pings (was 4), so an answer up to about 16 seconds late still counts as a round trip.
- Setup: `./setup.sh` runs as the README says. The file was not marked executable, so the command failed with
  "Permission denied" on Linux and macOS.
- Server: `open-net netem -listen HOST:0` finds a free port on Windows when the ports it tries first are reserved for TCP.
  It could stop with "forbidden by its access permissions" there.
- Install script: `install.sh` also refuses to install into `/` when it is written another way, such as `//` or `/.`, or
  reached through a symlink.
- App: the connection doctor no longer says a server name "has only IPv6 addresses" when eight or more of them come before
  its IPv4 address.

## [0.18.1] - 2026-12-22

Summary: a fix release for the room and pair kits: when players share one address, each player's messages now stay with that player, a port the server listed for a player is preferred, and a player is marked incompatible only on word from its own listed port or through the relay. The wire format is unchanged, so 0.18.0 and 0.18.1 kits play together.

- Client: in the room kit, a member's first message from a new port is matched only by its name, so when members share an
  address one member's messages are no longer taken for another's by mistake. The pair kit likewise learns the other
  player's port only from a hello carrying that player's name.
- Client: in the room and pair kits, a hello from the port the server listed for a player is learned first, replacing a
  port learned earlier from the name alone, and no other port replaces it.
- Client: in the room and pair kits, a player is marked incompatible only on word from its listed port or through the
  relay, never from another port at its address. In direct-only mode, a truly incompatible player behind a symmetric NAT
  shows CONNECTING instead (a pair ends with `E_PUNCH`); with the relay allowed, the verdict comes through it after the
  fallback time.
- Client: in the room and pair kits, a hello from a player's learned port that carries another name is ignored.
- Maintainers: `scripts/release-notes.sh` turns the changelog's relative links into links into the repository at the
  release's tag (images: the raw file), so the links on a release page work; with `--unreleased`, at nightly.

## [0.18.0] - 2026-12-22

Summary: re-psn is now open-net (the server under AGPL-3.0-or-later, the C client still MIT), and this release adds the pair, room (up to 16 players) and lockstep kits with rollback, a Godot 4 extension, `open-net dev` and `open-net netem` for local testing, and server calls for Matching2 bridges, invites, filtered room search and latest scores; rooms are capped at 16 members by default, a status listener outside loopback now needs a token, and it also tightens sign-in handling and adds per-address limits on rooms and scores.

- **Server upgrade.** A status listener outside loopback now requires `OPEN_NET_HTTP_TOKEN` or `-http-token`
  before startup. This includes wildcard binds inside containers. [Check your configuration](docs/running.md#flags)
  before restarting. Leave `-public-rooms` off unless you intend to publish public-room members.
- **Server: new `-http-addr-file PATH` (`OPEN_NET_HTTP_ADDR_FILE`).** After the `-http` listener binds, the server writes
  the address it bound (`host:port` and a newline) to PATH, so a program that starts it with `-http 127.0.0.1:0` learns
  the port from the server. The file is mode 0600, written whole or not at all (a temporary file in the same folder,
  synced, then renamed) and removed at a clean stop; a folder that group or others can write is refused at start (not
  checked on Windows). Requires `-http`. See docs/running.md.
- **App: the owned host reports its own status port.** The app no longer picks a free status port, releases it and
  passes it to its `open-net-host` child; the child binds `127.0.0.1:0` and reports the address through
  `-http-addr-file` in the host's private folder. The app waits for the report within the existing start timeout,
  accepts only a loopback address with a port from 1 to 65535, and sends the status token only to that address; any other
  report, or none, stops the child and fails the start. This needs the matching `open-net-host` from the same release.
  Tested by `server/addrfile_test.go` and `app/internal/host/host_addr_test.go` (docs/testing.md, "The status address
  file and the app's host start").
- Client: a C room kit room can now be keyed, opt-in: with `psnr_room_config::server_key` set, the kit sends it with
  `psnr_set_compat_key` right after connecting, before it creates or joins the room, so the server refuses a joiner with
  another key (or none) with `PSNR_ROOM_E_INCOMPATIBLE` before it takes a seat, and lists a public room only to players with
  the same key. Empty, the default, changes nothing. A key with a byte outside `0x21` to `0x7E` fails with `PSNR_ROOM_E_ARG`;
  a server from before compatibility keys does not filter and the kit goes on. The new field is at the end of the struct;
  rebuild code that uses it. See docs/room-kit.md.
- Client: in relay-only mode the C room kit no longer sends its LAN address to the server (the probe's local address is
  zero), so the server has none to hand to members on the same network. A member entry whose address and port are withheld
  (both zero, as relay-only rooms will send them) is accepted: the kit never sends it anything directly and relays to it at
  once instead of after `fallback_ms`; today's server always fills the address in. docs/room-kit.md and `psnr_room.h` say
  that relay-only mode is a route, not address privacy: the server still hands every member's public address and P2P port
  to the others. New test `client/test_room_sends.c` (`TestCClientRoomSends`) records every datagram the kit sends;
  `TestCClientRoom` also sends the largest datagram (`PSNR_ROOMKIT_MAX_PAYLOAD`) each way, direct and relayed.

- Server: share limits on the score store. One title holds at most half the store (50000 entries), one online ID at most
  `-max-scores-per-name` entries (default 2000), and the players of one address (an IPv6 address counts as its /64) add at
  most `-max-scores-per-addr` entries (default 5000) and start at most 64 titles' boards. Past a limit a new entry gets
  ERROR 6, as for the store's other limits; a player already on a board can still improve. The defaults are far above
  normal play (docs/running.md, Storage). New admin action `POST /admin/v1/scores/clear` removes a title's boards, a
  player's entries, or a player's entries in one title (docs/admin-api.md, Scores). The store interface gains `Clear` and
  `Entry.Source` (the address, kept in memory only: never written to the score file or returned).
- Server: `-max-rooms-per-addr` (default 32), the open rooms the players of one address may have created; an IPv6 address
  counts as its /64, as for the connection limit, and xlive sessions count too. A room counts under its creator's address
  until it closes. Past the limit CREATE_ROOM and xlive REGISTER get error 6, like `-max-rooms`.
- Maintainers: `tools/privacy_scan.py` scans a branch's commits before a push for author and committer identities,
  attribution lines, private terms (kept outside the repository) and secrets ([Privacy scan](CONTRIBUTING.md#privacy-scan)); CI runs it on every pull request (`privacy-scan.yml`).
- A [Godot 4 extension](docs/godot.md) wraps the C client for GDScript: `OpenNetClient` for the lobby, `OpenNetRoom` for game traffic.
- The [lockstep kit](docs/lockstep-kit.md#rollback) runs two-player rollback: `PSNR_LOCKSTEP_ROLLBACK` predicts late inputs,
  saves a snapshot per frame within a window of up to 16 frames, replays from the snapshot before a wrong guess, gives a
  frame-advantage estimate with an idle hint, and checks confirmed frames for desyncs. New: `psnr_lockstep_set_window`,
  `psnr_lockstep_predicted`, `psnr_lockstep_rollback_stats`, the `STALLED` and `ROLLBACK` events and `PSNR_LS_E_STATE`.
  Delay mode is unchanged; a rollback peer refuses a delay-mode peer at once. With an automatic delay, a rollback side
  whose first round trip is late starts when the peer's first inputs arrive, so the peer does not stall a second at the
  start. Tested directly, relayed and through `open-net netem` (`TestCClientRollback`), and over a simulated network
  (`TestCClientRollbackCore`).
- The [pair kit](docs/pair-kit.md#what-goes-on-the-wire) pings again 100, 300 and 700 ms after READY until a round trip is
  measured, so a lost first ping or answer delays `psnr_pair_rtt_ms`, and a delay-mode lockstep start with an automatic
  delay, by about a tenth of a second instead of a second. No wire format change.
- `OpenNetLockstep` brings lockstep and rollback to [Godot](docs/godot.md#lockstep-and-rollback-opennetlockstep), with
  GDScript Callables for the snapshots.
- `OpenNetRoom` emits `member_path_changed(id, name, link)` when the room kit moves a link between direct and the relay.
- Tests: `client/tools/pathcut`, a test-only `LD_PRELOAD` library (Linux) that cuts a running process's direct UDP path
  between players on command through a control file, and lets the server's datagrams through. The Godot test
  `test_failover.gd` uses it to cut the direct path both ways, then not, then one way, and checks that `member_path_changed`
  moves both links to the relay and back while datagrams keep flowing ([Testing failover](client/godot/README.md#testing-failover)).
- Server: `-max-room-members` (`OPEN_NET_MAX_ROOM_MEMBERS`, 2 to 255, default 16) caps room size; a CREATE_ROOM or xlive REGISTER that asks for more gets a room of the cap (ROOM_JOINED says so) instead of an error, so a server that hosts larger rooms must now set it. [Relay settings for a full room](docs/room-kit.md#relay-settings-for-a-full-room) give `-relay-rate` and `-max-udp-rate` for 16 members.
- The Godot extension supports a preset public server with online play off by default: `public_host()`, `DEFAULT_PORT`
  and `parse_server()`, plus a [guide](docs/godot.md#presetting-the-public-server-online-off-until-the-player-turns-it-on).
  A test shows that the classes open no socket before a connect.
- CI: the browser captures and checks send a DevTools command again, at most three tries in all, when Chromium answers
  "No data found for resource" for a response body it has not stored yet. Each retry is logged; any other error fails as before.
- CI: the site regenerate bot also starts the privacy scan on its pull request, so all of `nightly`'s required checks run
  there; a test now derives the workflows it must start from those that run on every pull request to `nightly`.
- CI: pull requests no longer commit the generated website files in `site/`. CI checks that `tools/site.py` builds, and after
  each push to `nightly` a workflow opens or updates one "site: regenerate" pull request ([how](docs/website.md#how-site-is-updated)).
  The desktop checks report on every pull request to `nightly` (skipped as passed when no desktop path changes), and the
  room overlay job is named `room-overlay`.
- CI: the required checks also run on `merge_group`, ready for a merge queue (GitHub offers none to a repository owned by a
  user account, so pull requests merge one at a time), and the Linux jobs drop the
  preset packages.microsoft.com apt source before `apt-get update`, since its errors failed runs and nothing comes from it.
- Install: `install.sh` and `install.ps1`, run without a version, install the newest release whose tag is exactly vX.Y.Z,
  skipping nightly builds and suffixed tags (v1.2.3-rc1) instead of failing on them. The Discord release message and the
  published-release check skip those tags too. Scripts from v0.17.0 and earlier still pick the newest release of any tag:
  pass `--version` (`-Version`) to them.
- Releases: a nightly build. Once a day, `nightly-build.yml` builds the `nightly` branch: the server and desktop app archives
  (`open-net-nightly-*`, version `X.Y.Z+nightly.YYYYMMDD.SHA`) and the Godot add-on as one zip (Linux x86_64 and arm64,
  Windows x86_64), with checksums and provenance attestations. It replaces the one `nightly-build` pre-release, but only
  while the newest release is v0.18.0 or later; a manual run without `publish` is a dry run. `godot-addon.yml` also builds
  the add-on on pull requests that change it. See [releasing.md](docs/releasing.md#nightly-builds).
- **Fixed (C client): the pair kit stalled when its direct path stopped after READY.** It kept sending on direct with no
  check, so both players waited and a lockstep game ended with `PEER_TIMEOUT`. It also took any datagram that arrived directly
  as proof that direct worked, so a side whose own direct datagrams were lost kept sending into that path. Now a pair uses direct
  only while its own pings get answers over it. After 3.5 s without one it moves to the relay (in fallback mode with a relay),
  probes direct once a second, and returns on the first answer. `psnr_pair_path` reports each change. No wire or API change.
  See [Relay modes](docs/pair-kit.md#relay-modes); `TestCClientPairPaths` cuts the direct path both ways, one way, and under
  lockstep play.
- **Fixed (C client): the room kit's links did the same, per member,** and now follow the same rule. A new event,
  `PSNR_ROOM_EV_MEMBER_PATH` (7), reports each change of a linked member's path; `psnr_room_member_info` shows it too. A game
  that ignores unknown events is unaffected. See [Path changes](docs/room-kit.md#path-changes) and `TestCClientRoomPaths`.
- Server: a connection gets no answer to anything it sent behind its third refused AUTH, and a pass among those requests
  is not checked; before, requests read before the close landed could still be answered.
- **Renamed: re-psn is now open-net.** The repository is `undecuple/open-net`, the server binary `open-net`, the app
  `open-net-app`, settings `OPEN_NET_*`, metrics `open_net_*` and the image `ghcr.io/undecuple/open-net`. Old names keep
  working: `RE_PSN_*` and `PSNR_*` settings and `re-psn://` links until 1.0, `re_psn_*` metrics and the `re-psn` image tags
  for 0.18.x. The app moves its settings folder on first start. The game side (`PSNR_*` game variables, the `psnr_*` C
  API, the wire protocol and the grant file header) is unchanged. See [Renamed from re-psn](docs/renamed.md). Entries
  written before the rename, here and in released sections, keep the old name.
- Fix after the rename: `open-net.service` reads `/etc/re-psn/re-psn.env` again (after `/etc/psnr/psnr.env`, before
  `/etc/open-net/open-net.env`), so an existing install keeps its settings when it switches units. `.gitignore` and the
  Docker build's ignore file list the old `re-psn.env`, `docker/re-psn.public.env` and old build outputs again, so an
  existing settings file with a token can't be committed or sent into an image build.
- Licence: re-psn moves from MIT to AGPL-3.0-or-later, except the C client in `client/`, which stays MIT (now with its
  own `client/LICENSE`) so games and recompilers can keep building it in. Upstream psnr's code and re-psn's changes made
  before this release stay available under MIT, in `LICENSE-MIT`; `NOTICE.md` has a table of which part is under which
  licence. Release archives and the AppImage now also hold `LICENSE-MIT`, the installers copy it with the other files, the
  container image's licence label reads `AGPL-3.0-or-later AND MIT`, and `CITATION.cff` lists both.
- Server: three room calls for a Matching2 bridge, announced by GET_CAPS bit 10. SET_MEMBER_DATA (0x1A) replaces the
  caller's own member data and pushes MEMBER_DATA (0xAA) to the other members; GET_ROOMS_EXTERNAL (0x1B, 1 to 20 ids,
  reply ROOMS_EXTERNAL 0x98) reads rooms by id with the visibility of SEARCH_ROOMS (a full room is found, an invite-only one
  only by its members); GET_USERS (0x1C, 1 to 20 names, reply USERS 0x99) says whether a player shares a room with the
  caller or owns a room SEARCH_ROOMS would list to it, and reveals nothing else. All three count toward the request rate
  limit. Client: `PSNR_SET_MEMBER_DATA` and the other new types, `PSNR_CAP_MATCHING2`, `psnr_set_member_data`,
  `psnr_member_data_parse`, `psnr_rooms_external_parse` with `psnr_room_external_next`, and `psnr_users_parse` with
  `psnr_user_next`. Docs: api.md, protocol.md (section 7.6) and a "Matching2 calls" note in integrating.md, which also says
  that ROOM_LIST entries are 30 bytes plus the external blob.
- Server: a carrier for a title's invite message, announced by GET_CAPS bit 11. SEND_INVITE (0x1D) names a player by online ID, a room the sender is in (or 0) and three blobs, a subject of at most 54 bytes, a body of at most 512 and an attachment of at most 1024 (the PS3 titles read so far use 24), and the server pushes them unchanged as INVITE (0xAB) to a player of the same title who set GET_CAPS `want` bit 1. The reply is OK either way, so it shows nothing about who is connected; 10 a minute per connection. An invite that names an invite-only room lets the player JOIN_ROOM it once, within 10 minutes, without the code (at most 32 open per room); every other join check still applies. Nothing is stored and no friends list or presence goes with it. Docs: protocol.md (section 7.7), api.md and code-map.md. Draft client side: the C client has `PSNR_SEND_INVITE`, `PSNR_INVITE`, `PSNR_CAP_INVITES`, `PSNR_WANT_INVITE`, `psnr_send_invite` and `psnr_invite_parse`, and the desktop app's Go client has `Conn.SendInvite`, the `*Invite` push, `CapInvites` and `WantInvite`.
- Server: SEARCH_ROOMS can end with `flag_mask u32` and `flag_value u32` (8 bytes, announced by GET_CAPS bit 12): only rooms whose `flags` AND mask equal value are listed, and `start`, `max` and `total` count those, so a bridge can leave out the rooms its title marks closed or hidden. A value outside the mask is ERROR 1; any other number of trailing bytes is ignored as before. The C client names the bit `PSNR_CAP_SEARCH_FILTER` and the Go client has `Conn.SearchRoomsFlags`.
- Server: RECORD_SCORE `order` 2 (higher is better) and 3 (lower is better) keep each player's **latest** score, not the best, for a board whose value is a rating or last result; announced by GET_CAPS bit 13. Orders 0 and 1 and every value from 4 up behave as before; a title that sent 2 or 3 by accident now gets latest mode. The store interface gains `PutLatest`. The Go client names them `HigherIsBetterLatest` and `LowerIsBetterLatest` and `CapScoreLatest`; the C client `PSNR_CAP_SCORE_LATEST`.
- Server: GET_USERS can end with one flags byte (GET_CAPS bit 14); with bit 0 set each USERS entry is 26 bytes, the old 18 and `room_id u64`, the lowest id of the rooms that count for the caller (0 for none), so a friends search can join a friend's room. Without the byte the reply is as before. C client: `PSNR_CAP_USERS_ROOM`, `psnr_users_room_parse`, `psnr_user_room_next`.
- Server: `re-psn dev`, a one-command local server for game developers, and reserved development title IDs. `re-psn dev`
  needs no settings: it listens on 127.0.0.1:36100 (TCP and UDP; the next ten ports are tried when one is busy) with the relay,
  public rooms, the status page on the next port without a token (loopback only), a debug log, scores in memory, no sign-in and
  development titles, writes nothing to disk, and prints the `PSNR_SERVER` and `PSNR_TITLE` lines and two example command lines
  (host, then join with `PSNR_ROOM`). `-port`, `-lan` (every interface, with a warning), `-relay-force` and `-ignore-env`; it
  refuses to start while a `RE_PSN_` setting is in the environment. A development title is `DEVL`, five digits and `_00`
  (`DEVL00001_00`): a normal server refuses a HELLO with one (ERROR 1, with a log line saying why) unless the new `-dev-titles`
  flag (`RE_PSN_DEV_TITLES`, off by default) is set, and a malformed `DEVL` title is refused either way. Rooms and boards of a
  development title are marked `"dev": true` in `/api/stats` and `/api/rooms`. No wire change. See `docs/dev-server.md`.
- Server: `open-net netem`, a bad-network UDP proxy for local testing. It holds datagrams back (`-delay`, `-jitter`) and drops
  a share of them (`-loss`) in both directions, from a seeded generator (`-seed`) so a run repeats, and passes TCP on the same
  port through unchanged so a game can use it as its server address in front of `open-net dev`. Loopback only unless `-lan`;
  no root. It prints its settings at start and its counts at Ctrl-C. See `docs/dev-server.md`.
- Server: an optional xlive listener, `-xlive ADDR` (`RE_PSN_XLIVE`, off unless set; the protocol's port is 36000), so
  Xbox 360 recomps built for the xlive session protocol find and join sessions through re-psn. It is compatible with the
  session protocol of [sp00nznet/xlive](https://github.com/sp00nznet/xlive) as documented in its README, and was written
  from that description alone. A client is filed under the title `XL` plus the title ID in hex; REGISTER makes a room
  (max, XNKID, host XNADDR and up to 512 bytes of QoS kept with it), SEARCH lists the title's open sessions newest first
  (at most 64), JOIN answers JOIN_ACK and pushes PLAYER_JOINED to the host, and LEAVE, UNREGISTER or a closed connection
  end the membership or session (PLAYER_LEFT to the host). A session expires after 90 s with no packet from its host.
  Sessions count in `-max-rooms` and the title room limits, connections in `-max-conns` and `-max-conns-per-addr`.
  `/api/stats` gets `xlive` (`connections`, `sessions`), `/metrics` the label-free gauges `re_psn_xlive_connections` and
  `re_psn_xlive_sessions`, and a session room is marked `"xlive": true` with its title on the status page and `/api/rooms`.
  XNADDRs are never shown or logged. No game traffic is relayed yet. See [docs/xlive.md](docs/xlive.md).
- Server: relay monitoring. The relay counts the bytes it carries per room (streams and datagrams, both directions; a
  packet counts for the room both players are in, else outside rooms) and a once-a-second sampler keeps 10 s and 60 s
  rates for the total and per room, with no lock taken per packet and a room's count ended when the room closes.
  `/api/stats` gets a `relay_load` object (named so because `relay` is the on/off switch): `rate_10s`, `rate_60s`, `cap`
  (`-relay-rate-total`), `headroom_pct` (null without a cap) and `top_rooms`, the five busiest public rooms by 60 s rate.
  `/metrics` gets `re_psn_relay_rate_bytes{window="10s"|"60s"}`, `re_psn_relay_cap_bytes` and `re_psn_relay_rooms_active`,
  with no room as a label. `relay_bytes` is unchanged.
- Server: `-relay-rate-room` (`RE_PSN_RELAY_RATE_ROOM`, bytes per second, 0 for no limit and the default): one token bucket
  per room, charged before `-relay-rate-total`, so one room cannot take the whole relay. A datagram it drops is counted as
  `relay_rate`; the value is in `limits.relay_rate_room`. A negative value stops the server at start.
- Server, fix: **an abandoned relay stream is released at once.** A STREAM_CONNECT whose sender hung up before the target accepted kept its stream entry, its goroutine and its connection for the whole 10 s accept wait (a client cycling them used up its own connection slots); the server now watches the connecting leg and drops the stream when it closes. Bytes the leg sent before STREAM_READY (up to 64 KB) are delivered to the target first, as before.
- Server: the `status page` log line names the address the page listens on, so with `-http 127.0.0.1:0` (the system
  picks a free port) it logs that port, not port 0; a taken port still stops the server at start-up. The server's tests
  start the page on port 0 and read the port from that line, instead of probing for a free port that another process
  could take before the server bound it.
- Server and app: a 401 from the status page and from the desktop app's local web UI now carries `WWW-Authenticate:
  Bearer`, as the admin API's already did (RFC 9110 section 15.5.2). The two rows in docs/standards.md now read "meets".
- Client (C): `psnr_room_max_members(r)` gives the room kit's room size as the server made it, from ROOM_JOINED, on every
  member. A server lowers a host's larger `max_members` to its `-max-room-members`, so a game shows and plans for this
  value. Godot: `OpenNetRoom.get_max_members()`. Tests: a host asking for 16 on a server capped at 6, and CREATE_ROOM
  asking for 255 read back as 16 by the C client, the desktop app's client and `OpenNetClient`.
- Client (C): the room kit's links ping again 100, 300 and 700 ms after they come up until a round trip is measured, as
  the pair kit does, so a lost first ping or answer leaves a member's `rtt_ms` at -1 for about a tenth of a second rather than a
  second. The same 5-byte pings: no wire format change.
- Client (C): the pair kit, `client/psnr_pair.h` and `psnr_pair.c` (MIT, POSIX and Windows), for a two-player session in a few
  calls. A host creates an invite-only room (SET_ROOM_ACCESS mode 1, so it is not in SEARCH_ROOMS or on the status page) and
  shows its 8-character code with `psnr_pair_room_text` or `psnr_pair_code`, a guest joins by it with JOIN_BY_CODE,
  `psnr_pair_parse_room` tells a code from a numeric room ID, `public_room = 1` keeps the room public and joined by its ID (what
  the desktop app's Play sets in `PSNR_ROOM`), and a server without invite-only rooms leaves it public. Both sides punch UDP
  directly and fall back to the relay after `fallback_ms` (6 s; or relay only, or direct only), a hello on the pair channel carrying a 32-byte compat key refuses
  a peer with a different build (`PSNR_PAIR_E_INCOMPATIBLE`), and `psnr_pair_send` and `psnr_pair_recv` move whole datagrams
  on either path (1 byte of overhead direct, 18 relayed) with the kit's own round trip in `psnr_pair_rtt_ms`.
  `psnr_pair_config_from_env` reads `PSNR_SERVER`, `PSNR_TITLE`, `PSNR_ROOM` and a new `PSNR_PAIR_RELAY=only|direct|fallback`.
  See `docs/pair-kit.md` and the `client/examples/pair/pair_chat.c` example; `client/test_pair.c` runs the three modes with
  codes, a public room, an unlisted room, a wrong code, a key mismatch and a missing room against a real server from `go test`. The CMake `psnr` library and
  `client/Makefile` include it, the opt-in `psnr::pair_sources` target adds it on top of `psnr::sources` (which stays
  `psnr.c` only), and the header is installed.
- Client (C): the room kit, `client/psnr_room.h` and `psnr_room.c` (MIT, POSIX and Windows), the pair kit for up to 16 players, for
  ports whose games move datagrams between room members (sceNpSignaling and cellRudp bridges). A host creates an invite-only room
  (or a public one) for 2 to 16 members (`PSNR_ROOMKIT_MAX_MEMBERS`; the default is 4), the others join by its code, and every member gets its own link to every other member:
  a hello with the 32-byte compat key (a member with another key is never linked, `PSNR_ROOM_EV_MEMBER_INCOMPATIBLE`), UDP
  punching, relay fallback per link (or relay only, or direct only) and a round trip per member. Members join and leave at any time;
  `psnr_room_next_event` reports MEMBER_JOINED, MEMBER_LINKED, MEMBER_INCOMPATIBLE, MEMBER_LEFT, OWNER_CHANGED and ROOM_CLOSED, and
  `psnr_room_send`, `psnr_room_broadcast` and `psnr_room_recv` move unreliable whole datagrams with the pair kit's framing.
  `psnr_room_config_from_env` reads `PSNR_SERVER`, `PSNR_TITLE`, `PSNR_ROOM`, `PSNR_PAIR_RELAY` and a new `PSNR_ROOM_MAX`.
  The transport code the two kits share moved into `client/psnr_peer.c` (internal; the pair kit's API and behaviour are
  unchanged, but a program that compiles `psnr_pair.c` itself now adds `psnr_peer.c` too; the static library and
  `psnr::pair_sources` already do). New CMake target `psnr::room_sources`; `psnr::sources` stays `psnr.c` alone. See
  `docs/room-kit.md` and `client/examples/pair/room_chat.c`; `client/test_room.c` runs four members through all links, 50
  datagrams to each member and a broadcast, an incompatible fifth member, a leave and the owner's leave, in fallback and
  relay-only mode against a real server from `go test`. `psnr_room_member_count` returns up to 15 (size arrays from
  `PSNR_ROOMKIT_MAX_MEMBERS`); the C++ roster snapshot (`room_snapshot.hpp`) holds 15 peers, the RmlUi room menu
  pages through up to four roster pages, and the Godot add-on's `OpenNetRoom.MAX_MEMBERS` is 16.
  [Cost per member](docs/room-kit.md#cost-per-member) gives the kit's traffic for a full room; `TestCClientRoomSize` runs
  rooms of 10 and 16 on direct and relayed links.
- Client (C): the lockstep kit, `client/psnr_lockstep.h` and `psnr_lockstep.c` (MIT, C99, POSIX and Windows), on top of the pair
  kit, for a deterministic two-player game. Each frame's input goes out with a fixed input delay (automatic from the round
  trip: 1 to 4 frames, or 1 to 8 by hand), every datagram carries all inputs the peer has not acknowledged plus an ack so a lost
  datagram is covered by the next, `psnr_lockstep_frame_inputs` waits with a timeout and raises WAITING, RESUMED, PEER_TIMEOUT
  and PEER_LEFT events, and a state hash every `hash_every` frames is compared so both sides report the first differing frame
  once (DESYNC). `psnr_lockstep_status` fills a struct for a status line. The config and callbacks (save, load, free,
  advance) are shaped for rollback, which is declared (`PSNR_LOCKSTEP_ROLLBACK`) and returns `PSNR_LS_E_UNSUPPORTED` for now.
  See `docs/lockstep-kit.md` and `client/examples/pair/lockstep_demo.c`; `client/test_lockstep_core.c` and
  `client/test_lockstep.c` run from `go test` (600 frames direct and relayed, a forced desync, 20% datagram loss, a silent and a
  leaving peer). The CMake `psnr` library and `client/Makefile` include it, the header is installed, and `psnr::lockstep_sources`
  is the opt-in source target.
- Client (C): typed decoders for the replies and pushes that a game had to read by hand: `psnr_room_access_parse`,
  `psnr_score_recorded_parse`, `psnr_stream_ready_parse`, `psnr_member_joined_parse`, `psnr_member_left_parse`,
  `psnr_room_data_parse`, `psnr_room_msg_parse`, `psnr_kicked_parse`, `psnr_route_parse`, `psnr_peer_key_parse` and
  `psnr_stream_offer_parse`, with the types they fill and `PSNR_ROOM_CODE_LEN`, `PSNR_PEER_PUSH_KEY_LEN` and
  `PSNR_ROOM_DATA_*`. Like the others they refuse a short payload, a byte too many and another message type. They are
  unit tested on hand-built bytes, compared with the server's own reader on frames recorded from a running server, and
  fuzzed with a model of the layouts. Only HELLO_ACK, OK and ERROR still have none.
- Client (C): `psnr_room_parse64` and `psnr_env_room64` read `PSNR_ROOM` into a `uint64_t`, from 1 to 9007199254740991.
  `psnr_room_parse` and `psnr_env_room` are unchanged, limited to 4294967295 and kept for compatibility; new code should
  use the 64-bit pair. The guide's `adapter.c` example now uses it.
- Client (C): a build-tree CMake target `psnr::sources` that compiles `psnr.c` with the port's own flags, and a
  FetchContent example (`client/examples/fetchcontent/`, CMake 3.28 or newer); the installed `psnr::psnr` library is unchanged.
- Client (C) and app, fix: a room ID above 4294967295 was refused by the C client's `PSNR_ROOM` helpers, by the desktop app's Play and by the
  web UI's Play check, though the server's room IDs go up to 2^53-1 (one real room was 3988510895265004). Play now gives
  a game any room from 1 to 9007199254740991.
- Client (C), fix: the pair kit could fail a healthy connection at once. A reply or push handled during a step set the punch or
  phase start time after that step had read the clock, and the unsigned elapsed-time check then wrapped around. Direct-only
  pairs failed with `PSNR_PAIR_E_PUNCH`, a host could fail with `PSNR_PAIR_E_SERVER` before its room code arrived, and
  fallback pairs could switch to the relay instead of punching. Elapsed times now never wrap, and the step re-reads the
  clock after handling replies. The pair and lockstep tests give the guest's wait for the host's room a deadline, so a
  failing host no longer hangs them.
- Client (C), fix: **a hello's name array.** The pair kit copied the whole name array of a peer's hello, including bytes after
  the name's end that came from the stack; the hello parser now clears the array first. It read nothing outside a buffer.
- Client (C), fix: `psnr_room.c` copied a member name with `strncpy` into a buffer that was already zeroed, which GCC at `-O3` warned about (output may be truncated); it is now a bounded copy that gives the same bytes. Found by the MinGW build below; the same warning showed on Linux at `-O3`.
- Client (Python): the requests it lacked, so it sends every request on the control connection: `search_rooms` with a flag
  mask and value, `record_score(latest=True)`, `get_ranking_by_id`, `set_room_access`, `get_room_access`, `join_by_code`,
  `set_member_data`, `get_rooms_external`, `get_users` (with the room id), `send_invite`, `set_compat_key`, `peer_auth` and
  `auth`, with `E_INCOMPATIBLE` (ERROR 11), the `CAP_*` constants and `normalize_room_code`. Like the Go client's, they check
  their arguments before sending (a room code that is not 8 symbols is never sent: the server counts it as a miss and closes
  the connection after 5) and refuse a reply that does not answer what was asked. Only the two stream legs, UDP and typed
  push decoders are still missing. Tested against the built server, on reply bytes the server never sends and with planted
  faults. The guide's raw-call example now uses the methods.
- Client (Python): `caps(want=...)` asks for the optional pushes (`WANT_INVITE`, `WANT_NOTICE`), so a Python client can
  receive invites and notices; `caps()` with no argument sends the same bytes as before.
- Client (Go): eleven more requests, so the app's client now sends every request of the protocol except the two
  stream legs: `PeerAuth`, `SetCompatKey`, `SetRoomData` (and `SetRoomFlags`), `RoomMessage`, `KickMember`, `SetRoomAccess`,
  `GetRoomAccess`, `JoinByCode`, `SetMemberData`, `RoomsExternal` and `Users` / `UsersRoom` (the room id of GET_USERS), with
  `ErrIncompatible` (ERROR 11), the capability constants for bits 3, 8, 10 and 14 and `NormalizeRoomCode`. Each checks its
  arguments before it sends: a room code that is not 8 symbols of the alphabet is never sent, because the server counts it
  as a miss and closes the connection after 5; a reply that does not answer what was asked (count, order, names, entry
  size) is refused. The pushes these requests cause (ROOM_DATA, ROOM_MSG, KICKED, MEMBER_DATA, PEER_KEY) still arrive as
  `RawPush`. Tested against the built server for every request and each error code it can answer, on decoder bytes the
  server never sends, and with planted faults.
- Client (Go), fix: **a reply followed at once by a hang-up could be lost.** A server that answered a request and closed the connection straight away (an ERROR and then a close, say) could make the call return "connection ended" instead of the reply, because the reply and the end of the connection were both ready and the wait picked one at random. A call now takes a reply that is already queued before it reports the end. Found by `FuzzConnReplies`.
- Client (Go), fix: **`Room.Apply` rewrote lists a caller still held.** A MEMBER_LEFT filtered the member list in place, so a slice read earlier or a copy of the room saw members shifted and owner flags changed under it (a data race if another goroutine read it); a MEMBER_JOINED could write into spare room in an array that copies of the room share, and a ROUTE wrote into a map they share. `Apply` now builds a new list or map each time, and a join into a room that already lists 255 members (the most ROOM_JOINED can carry) is refused. Found by `FuzzApply`.
- Client (overlay): the optional [RmlUi room menu](client/overlay/README.md) ships as source with a controller-driven
  reference host. It uses a copy of the existing room roster.
- App: the Host status panel and the terminal Server view show the server's room size (`max_room_members` from
  `/api/stats`, "Most players per room" and "Room size"), and the status summary says it; a server before 0.18.0 shows
  "not reported".
- App: the [setup wizard](docs/client-ui.md#first-run-setup-wizard) guides new players and hosts.
  Open a [server page](docs/client-ui.md#server-page) to check one server, watch rooms or find its games.
  **Servers** manages the list. **+ Add server** can try an address without saving it. Join and add links
  open the matching game or the filled-in form. Home remains the start page after setup.
- App: open a [game page](docs/client-ui.md#game-page) from the sidebar or Games table to play, choose
  and check a server, see matching rooms and trophies, or run the connection doctor on that game’s saved server.
  Add game can save a new server first. A trophy list chosen for a game is kept in `games-trophies.json`, so
  `games.json` keeps its format and older builds still read it.
- App: the [sidebar](docs/client-ui.md#sidebar) lists saved games and servers. Search by name without contacting
  a server, open a saved server or open either Add form. The Play, Host and Both buttons moved to Settings. Home
  stays the start page. This is the first step in the [layout design](docs/app-layout-design.md).
- App: the desktop game page groups Play, the saved server and its last check. Invalid launcher fields get focus and an explanation. The read-only server page adds a responsive sidebar and keyboard controls.
- App: [companion projects](docs/integrations.md) adds RecompLauncher to the setup wizard and saved games. Launch once by catalog ID or open an Archipelago multiworld without saving a server. The desktop app and site also link to LibreRemotePlay for remote couch co-op.
- App, fix: changing an Archipelago address or game invalidates the reviewed copy action, including changes made by browser autofill.
- App: the friend service origin in `[social] origin` and in the friend client no longer accepts an origin ending in `#`
  (Go drops an empty fragment while parsing, so it passed as a bare origin).
- App: Bubble Tea 2.3.0, Lip Gloss 2.1.1 and `golang.org/x/sys` 0.51.0 (Dependabot). The program now also links
  `github.com/bits-and-blooms/bitset` (BSD-3-Clause), which before was in the module graph for tests only; `NOTICE.md`
  and the app README name it, and the release's `THIRD-PARTY-GO.txt` carries its licence text.
- App: the desktop window uses patched versions of `serde_json` (1.0.157) and `url` (2.5.9).
  CI now checks the window lockfile against RustSec and the registry for withdrawn versions. [Known warnings](KNOWN_ISSUES.md#dependency-advisories)
  remain visible.
- Docs: the README's top is shorter (the facts table moved to [At a glance](README.md#at-a-glance), the direction
  paragraph is left to [Project direction](README.md#project-direction)), it names the Godot extension under features,
  client libraries and game types, it links the website once, and what 0.18.0 ships no longer says nightly.
- Docs: the README is sorted by reader: Play (the desktop app, installing it, joining a server), Host (quick start,
  install, configuration, security and privacy), Build (for recomp and game developers, with a list of the client
  libraries), then the project itself. Its sections moved; none was removed, and the links into it still work.
- Docs: "Why not just use something else?" in the README answers the question in one table (RPCN, RePSN, VPN overlays,
  Steam and game backends, streaming, rollback and emulator netplay), and the new `docs/alternatives.md` compares each in
  more detail: when it is the better choice, what open-net does differently or where the two combine, with sources checked
  on 2026-12-18.
- Docs: the public server's page is now open-net.undecuple.com (re-psn.undecuple.com still works as an alias), in the
  README, the documentation index, the public-server page and the rename page. The repository check no longer allows the
  old host name outside the changelog and the rename page.
- Docs: re-psn now reads as Private Server Network, for statically recompiled games in general: PS3 ports today, with
  PC ports and mods next and Xbox 360 and Nintendo recompilations later on the roadmap. The README, site and citation say
  so, and that re-psn is not affiliated with Sony, Microsoft or Nintendo. The roadmap and features list add those
  platforms and four features modelled on Nakama, each off unless a host turns it on: a matchmaker queue, per-player
  storage (small and temporary for anonymous players; larger and kept for signed-in players, optionally on a separate
  storage service), parties and scheduled leaderboards. Wallets and purchases stay out of scope.
- Docs: a simpler README banner and social preview that say "Private Server Network" and show networking instead of one
  console: a server above a room of three players, two linked directly and the third through the relay. The banner is
  now an animated SVG (`docs/img/banner.svg`, about 20 KB): a few packets move slowly along the links and the cursor
  blinks, and with reduced motion turned on it shows still packets and no blink. `docs/img/banner.png` is the same
  image, still. The banner's status strip and palette strip are gone, so the art no longer reads `docs/features.tsv`;
  the features list keeps the status words. The social preview is still and is uploaded by hand.
- Docs: the documentation index starts with a "Where to start" table (what you want to do, what to read first, what
  next) and splits its developer list into adding online play to a port and changing re-psn itself; the SDK guide has a
  short path for a first connection; the developer guide's generated-files table names the project facts label and the
  banner's real inputs and outputs.
- Docs: the [guide index](docs/README.md) groups documentation by task. Local and website search can narrow results by topic.
- Docs: the [build comparison](docs/README.md#which-build-to-use) separates packages, main and nightly.
  The SDK examples now explain room visibility, one-use invitations, capability checks and score replacement.
- Docs: `AGENTS.md` gains a quick index (where to start for each common change), a generated-files table, search
  conventions and the licence rule; `docs/code-map.md` is brought up to 0.17.0 (file store, relay caps, notices, tags,
  `/metrics`, the app's games, Play, history, doctor and partner feeds, art and docs scripts).
- Docs: a first-run check of docs/integrating.md, docs/sdk.md and the SDK guide, from a fresh export of the repository: the server, the minimal example by hand, by pkg-config and by CMake (install and FetchContent), the single header, the guide's `first.c`, `lobby.c`, the trophy SDK demo, the Python scripts and the conformance and loopback checks all ran. Fixed what did not match: the guide's `first` output and capability bits (it stopped at bit 9 and printed `0x1f`; a current server answers `0x7f1f`), and what `make install` builds and installs (the pair, lockstep and room kits as well).
- Docs: protocol.md says the PEER_KEY order at a join is tested, lists the Go client's handling of bytes after a reply, points to the xlive listener's own protocol page, and lists two more tests in section 15. Tests: `TestProtocolLayouts` reads every reply and push of section 4 from a running server and compares the fixed sizes with the tables; `TestProtocolEdgeAnswers` pins small answers section 15.3 listed as untested.
- Docs: the protocol page's compatibility rules no longer call CAPS bit 10 reserved (it is the Matching2 calls bit, after
  0.17.0); bits 15 and up are. A new test, `TestCapsBitsDocumented`, checks that every bit `server/caps.go` sets has a row in the GET_CAPS table
  and that the reserved range starts above the highest one.
- Docs: protocol.md corrections from a review against the code:
  - INVITE is 30 bytes plus its blobs, not 28;
  - the type map runs to 0x1D and 0xAB;
  - USERS entries are 18 or 26 bytes;
  - KICK_MEMBER answers ERROR 2 for an unknown member and JOIN_BY_CODE for an unknown code;
  - the Go client reads USERS at its exact length.
  A new test, `TestMessageTypesInTypeMap`, checks every message type the server defines against the type map.
- Docs: a HELLO_ACK token of 0 (in C, `psnr_pass_hint` 1) means the server wants a sign-in first; a client without a pass
  treats it as "online play unavailable" instead of retrying. `TestHelloTokenZeroOnlyInConnectMode` pins the rule.
- Docs: [a design note](docs/app-layout-design.md) for a library-style desktop client layout; a design, nothing is built.
- Docs: the README, `docker/README.md`, the roadmap and the protocol page name 0.17.0 as the newest release and its image
  `ghcr.io/undecuple/re-psn:0.17.0`; 0.16.0 joins the list of older images that are still available.
- Docs: [docs/standards.md](docs/standards.md) checks each RFC the docs and code name against the code (Ed25519, base64url, JSON, RFC 3339 times, NAT words, requirement words, HTTP on the status listener, the admin API and the app's local web UI), with new tests: the RFC 8032 section 7.1 vectors through `crypto/ed25519` and the pass checker, a pass in the wrong base64 alphabet or padded, bytes that are not UTF-8 in a pass, and the terminal UI's RFC 3339 time. The HTTP findings (a 401 without `WWW-Authenticate`, a case-sensitive `Bearer`, 405 without `Allow`, and others) are listed for the maintainers and not changed.
- Docs: docs/protocol.md opens its requirement-words paragraph with the BCP 14 text of RFC 8174 (the page's own explanation of each word is kept) and gains section 17, References, split into normative and informative. No section is renumbered and every heading is unchanged; five requirement words were corrected (two optional fields now say MAY, three statements that are advice or project process no longer use capitals), listed in docs/standards.md.
- Website: the About paragraph says re-psn is for statically recompiled games, PS3 ports today, with PC, Xbox 360 and
  Nintendo ports on the roadmap, as the README does.
- Website: a docs search page (`site/docs/`, linked as **docs search**) built by `tools/site.py` from the same index: the C API, guide headings and features, with source links to GitHub.
- Website: the [server reference](docs/running.md#flags) now supplies the website settings, including `-relay-rate-room`.
- Tests: native Go fuzz targets for the app client's reply decoders, push decoders, frame reader, LAN discovery parser, `Room.Apply`, the read loop and the request encoders, each checked against a reference written from the protocol field lists and calibrated with planted faults (docs/testing.md, "Fuzzing the Go client").
- Tests: new tests for the refusals of the server's
  room requests, the app's settings checkers, the web UI's action decoder and restore path, the profile restore and
  friend-state validators, and the secret-file readers; see [Coverage](docs/testing.md#coverage-of-the-code-that-reads-input-or-checks-rights).
- Tests: a throughput and latency baseline for the server, `BenchmarkServer` in `server/bench_test.go`: create, join, search, room message and score at 1, 10 and 100 clients, reporting ops/s and p50 and p99 latency. Not run by `go test`; the baseline figures and how to run it are in docs/testing.md.
- Tests: `BenchmarkJoinRoomSize` in `server/bench_test.go`, join cost at room sizes 2 to 255 with the joining clients spread over rooms; docs/testing.md has the table and the profile of the one-room case (the time is the per-member `write` system call, so no change was made to the server).
- Tests: the Go client's conformance tests fail when the server they build does not compile. Before, a failed
  `go build ./server` skipped every test that needs the server (19 of them), and a plain `go test` run still passed; CI
  caught it only because `tools/check_conformance.py` fails on skipped required tests. A missing server source or `go`
  command still only skips.
- Tests and docs: small fixes from a review against the code.
  - The app soak test's command works from the repository root (`go -C app test ...`); `go test ./app/...` there finds
    no package, because app is its own module.
  - `tools/loopback.py` reports its five required tests, not four.
  - The code map names the relay's `watchLeg` and `awaitAcceptOr`, and the lockstep kit's sources and CMake target.
  - The server drops an unused UDP punch constant.
- Tests: one table of the GET_CAPS bits (`server/caps_registry_test.go`) checked against the server's constants, the Go client's constants, the C header, the Python client and the tables in docs/protocol.md, docs/api.md and docs/sdk-guide.md, with a planted fault per source.
- Docs: the P2P-port rows in docs/connecting.md and docs/running.md, and the architecture diagram, no longer read as
  PS3-only: the port is 3658 unless the game or its runtime sets another (ps3recomp reads `PS3_NET_P2P_PORT`), and the
  diagram's middle box is the runtime's online layer, ps3recomp's HLE modules for a PS3 title.
- CI: `tools/check_conformance.py` has `--require-prefix PACKAGE:PREFIX:MIN`: every top-level test of the package whose name starts with the prefix must pass, none may fail or be skipped, and at least MIN must have passed. The Linux app job uses it for the 14 `TestConformance*` tests of the Go client (invites, search filter, latest score, room data and kick, room access and codes, compatibility key, lookups, peer auth and the older ones), so a new conformance test is held to the same rule without a new `--require` line, and renaming or dropping some of them fails. The Windows job is unchanged.
- Docs: [docs/windows.md](docs/windows.md) says in plain words what is checked on Windows (CI tests, MSVC compile) and what is not (running the server or the C client, the window and links, a real game, file privacy, signing), with a checklist for a real Windows test run. No code or setting changed.
- App: clearer wording. The welcome heading is "Connect to a server, run one, or both." Every address box is
  "Game server (host and port)" beside "Status page (optional)". The rooms checkbox says it checks every 30 seconds,
  and its note gives the 1, 2 and 5 minute waits after a failed check. "Game ID" is "title communication ID" as in the
  protocol filters, "Stop owned host" is "Stop server", and "Friend relay" is "Friends service". The Games note is
  split into three short paragraphs.
- Server: the status page (`/`) and `/api/stats` answer only `GET` and `HEAD`; other methods get 405 with
  `Allow: GET, HEAD`, as `/healthz`, `/metrics` and `/api/rooms` already did. `HEAD` no longer builds the page or the
  snapshot.
- Website: the roadmap's first group is "In source" instead of "Done": a feature there is in the code, which may be
  newer than the latest release.
- **Fixed (Python client): short replies raised `struct.error` or `IndexError`, and text fields were cut at the wrong NUL.** CAPS, ROOM_LIST, ROOM_JOINED, SCORE_RECORDED, HELLO_ACK and an ERROR frame under 8 bytes now raise `ValueError` on short bytes, like the other decoders. A fixed text field (a name, the room code) is cut at its first NUL, as docs/protocol.md section 2 says, not only at trailing NULs. `get_ranking_by_id` refuses a reply whose rows are not one per name asked, in order. `Client()` closes its socket when HELLO fails. `auth()` reads a token followed by more bytes and refuses a body of 1 to 3 bytes instead of calling it "no token". Found by the new decoder test.
- Tests: a seeded randomized test of the Python client's reply decoders (`client/python/test_decoder_fuzz.py`), checked field by field against a reference written from the field lists in docs/protocol.md, then fed truncated, extended and corrupted replies and frame streams; it must get the same fields or `ValueError`, never another exception. About 7 seconds, no server; `PSNR_FUZZ_SEED` and `PSNR_FUZZ_COUNT` change the run. Calibrated with planted faults (docs/testing.md, "Fuzzing the Python client's decoders").
- Python client: a reply whose type is not the request's one reply type (or ERROR) is now a `ValueError`; before, a frame of another type with the right request id was decoded as if it were the answer. The types follow docs/protocol.md section 3.
- Client (Python): it refuses a ROOM_ACCESS whose code bytes do not match the mode and a SCORE_RECORDED rank of 0,
  accepts only eight ASCII symbols as a join code, keeps UTF-8 names with ASCII control bytes shown as `?`, and refuses
  unknown `caps(want)` bits. `preflight=True` on `record_score` and `get_ranking` checks the comment length, start
  and count before sending; by default the server's error is kept. The docs say to check CAPS bits 12 and 13 before
  filtering rooms or asking for the latest score.
- Client (Go library): the same checks as the Python client. It drops a complete reply too short to carry a request
  id instead of ending the connection, refuses a ROOM_ACCESS whose code bytes do not match the mode and a SCORE_RECORDED
  rank of 0, accepts only eight ASCII symbols as a join code, and keeps UTF-8 names with ASCII control bytes shown as
  `?`. `MaxScoreComment`, `MaxRankingRows` and `MaxMemberData` are checked before sending. Round-trip samples expire
  after 60 seconds; with `ReportRTT(true)` the heartbeat then carries 0xFFFF, as the C client's does.
- Client (C): `psnr_call` discards a reply with the right request id but the wrong type and returns
  `PSNR_AUTH_E_REPLY` (-4); before, it returned 1 with that reply. A server ERROR still returns 1, and the four helpers
  that map call results keep -4 instead of turning it into an I/O failure. `client/python/test_reply_table.py` checks
  the Python client's reply table against docs/protocol.md.
- C client relay streams now require STREAM_READY to echo that leg's request id in exactly four bytes.
  `psnr_relay_available` reports the HELLO hint. Refresh GET_CAPS after AUTH for current relay eligibility.
- C callers can use `psnr_users_parse_count` to check the requested layout and count before reading USERS.
  Thirteen plain entries and nine entries with room ids have the same length.
- `psnr_set_member_data` now returns `PSNR_AUTH_E_ARG` locally above 4096 bytes. The C header exposes the member,
  score comment and ranking limits. The guide's range helper rejects counts above 100 and a starting rank of zero.
- The C client keeps UTF-8 in player names, as the Python and Go clients do: a decoded name ends at the first NUL, keeps
  well-formed UTF-8, and has ASCII control bytes and malformed UTF-8 (overlong forms, surrogates, values above U+10FFFF,
  a sequence cut by the end of the field) replaced with `?`. Before, every non-ASCII byte became `?`.
- Tests: gaps found by a review of the tests against the code.
  - The connection limit, request rate and trusted-proxy tests count a connection as closed only on end of file or a
    reset. Before, a read that timed out passed too, so a server that kept the connection open without answering passed.
  - The layout test also checks USERS with room ids (26 bytes a player), INVITE and NOTICE.
  - CI requires every `TestCClient*` test on Linux (25 more), and a tools test fails when one is left off the list.
  - The Python client's tests fail when the server does not build, instead of skipping.
  - Test children drop `RE_PSN_*` settings too: the server still reads them, so a developer's own could reach a test.
- Docs: wording fixes from a review of the docs against the app and server.
  - The Project Facts card says TCP and UDP 36100, for listening and for forwarding.
  - The docs index no longer says the servers page lists addresses (it has no listings yet).
  - "A link that adds your server" is now "A link that fills in Add server": the link only fills in the form.
  - Join links: Play passes a title to a game only in the form `NPWR00860_00` (docs/servers.md, app/README.md).
  - The relayed-connection example in docs/architecture.md names the NAT lab scenario that reproduces it.
  - The bug report form offers the Godot add-on, and asks for the last step that worked.
- Docs: docs/releasing.md describes the release order as it is done: the bump goes into `nightly` (without `site/`,
  which the site: regenerate pull request updates), `main` is fast-forwarded to that commit, and the tag goes on `main`.
  The steps also cover the Summary line and recapturing the screenshots. docs/website.md agrees.
- App: the local server the desktop app starts no longer inherits the user's settings under the old `RE_PSN_*` names,
  as it already did not inherit `OPEN_NET_*` or `PSNR_*`. The server still reads those names until 1.0, so a
  setting the app does not pass itself (such as `RE_PSN_MAX_CONNS`) could reach it.
- App: the desktop app's local web page answers by RFC 9110: every 405 carries `Allow` (`GET, HEAD` for the page files,
  `POST` for `/api/open`, `/api/reopen` and the actions, `GET` for `/api/state`), and a request in the wrong media type
  is 415 where it was 405 or 400. The app's own page and window send nothing that changes answer.
- Tests: `scripts/check-mingw.sh` cross-compiles the C client with MinGW-w64 (every source at five optimisation levels with `-Wall -Wextra -Werror`, and the single header as strict c99) and, when Wine is available, runs eight of the test programs, three of them against a loopback server; docs/testing.md says what is and is not covered.
- CI: development pull requests to `nightly` now run CI and CodeQL. Manual release rehearsals stay dry even
  on tag refs. Published-asset checks use the original archive names through v0.17.0.
- CI: `.github/actions/server`, a composite GitHub Action for a port's CI job. It downloads a pinned release (v0.18.0 or
  later), checks it against `SHA256SUMS` (and an optional `sha256` pin), starts the server on 127.0.0.1 with `port`,
  `relay` and `dev-titles` inputs, waits for `/healthz` and outputs `address`, `status-url`, `pid` and `log`. Linux runners
  only; it uses no other action. `.github/actions/server/test.sh` tests it with a stub `curl`. See `docs/ci-action.md`.
- CI: Dependabot version updates now open against `nightly`, where changes merge first; `main` moves only on a release.
- CI: a weekly race-detector run, `weekly-race.yml`. On Sundays it runs the server and app suites three times over with
  `-race` on `nightly` and reports results only. Its schedule, on `main`, only asks for the run on `nightly`, as the
  nightly build does, so it starts once a release carries the file. See [docs/testing.md](docs/testing.md#weekly-race-run).
- Tests: when the RecompLauncher browser check fails, it now also prints the result line the test game wrote (or that it
  wrote none), the line it expected, and the app's error text, so a failure can be told apart from a timing problem.
- Releases: every release file listed in `SHA256SUMS`, and every container image pushed to ghcr.io, gets a build provenance
  attestation (`actions/attest-build-provenance`, signed through GitHub's Sigstore instance), so
  `gh attestation verify FILE --repo undecuple/re-psn` shows which workflow run and commit built it. The release's draft
  waits for the attestation job. Buildx's own provenance and SBOM attestations stay off.
- Tools: `tools/repo_check.py` fails when a CHANGELOG entry repeats an earlier one under the same version, also under
  another leading label (`Server:` or `**Fixed (...):**`), so a copy brought back by a rebase is caught.
- Tools: a [local documentation index](docs/docs-index.md) prototype (`tools/docs_index.py`) for searching the C API, guides, features and optional proposals offline.

## [0.17.0] - 2026-12-15

Summary: Room ids are now random numbers instead of a counter from 1, so an id no longer tells how many rooms a server has had or which comes next, and the default in-memory score store now holds at most 100000 players in all, so a stream of new names can no longer grow it without limit. The docs match the server in more places, and the nginx example keeps a status token out of its access log.

- Deploy: the nginx example's status-page and rooms-feed server blocks now write their access log with a format that
  keeps the path but not the query (`psnr_noquery`), so a status token sent as `?token=` is not written to nginx's log.
  The example also says to send the token in an `Authorization: Bearer` header where possible. The Caddy, Traefik and
  HAProxy examples write no access log.
- CI: Dependabot now also proposes weekly updates for the desktop window's Rust crates (`app/shell/Cargo.lock`), grouped
  in one pull request like the other ecosystems; before, only security alerts covered them. The README art check now
  runs on a pinned Python 3.12 (`actions/setup-python`), because Pillow's wheel, and so the PNG bytes the check
  compares, depends on the Python version and `ubuntu-latest` changes its system Python when it moves to a new image.
- Server: room ids are random numbers from 1 to 2^53 - 1 instead of a counter from 1, so a room id no longer tells how
  many rooms a server has had or which id comes next. That is the first step toward rooms joined only by id (hidden
  rooms). Searches, the status page and the admin connections list still show rooms oldest first, from a creation counter.
  No wire format changes: room ids were already `u64`, and the C and Go clients and the app treat them as opaque.
  `TestRandomRoomIDs` and `TestRoomIDsSortOldestFirst` cover it.
- Docs: the protocol pages and guides now match the server (part 2). `docs/protocol.md`: the AUTH checks in the order the
  server runs them (bans and a reload's revocations, then the per-account limit in every mode), stream-leg ERROR 1 only
  under 12 bytes and 9 before 10, and member ids that wrap and skip ids in use. The SDK guide, `docs/integrating.md` and
  `docs/architecture.md` say scores survive a restart with `-db file:PATH`. The SDK guide lists CAPS bit 9 and the NOTICE
  push, the joiner's PEER_KEY pushes, and what a 0.16.0 server reports beside the 0.9.0 samples, and says `lifecycle.c`
  and `caps.c` are files the reader writes. `docs/integrating.md` counts four Go loopback scenarios, and
  `docs/admin-api.md` shows the refusal log line again. Prose only.
- Docs: four places now match the server. The README says `-db` also takes `file:PATH` (since 0.13.0) and counts 52
  flags, not 49. `KNOWN_ISSUES.md` no longer calls the admin API read-only (it has had moderation actions since 0.11.0)
  or lists relay budgets as planned (`-relay-rate` and `-relay-rate-total` since 0.12.0). The features list names
  capability bits 7 to 9 (relay pass, compatibility keys, notices). Prose only.
- Server: the default in-memory score store (`-db off` or `memory`) now keeps at most 100000 players across all boards,
  the same total as a score file. Before, only titles, boards per title and players per board were limited, so clients
  could keep adding players on new boards until the server ran out of memory. A new player past the total gets ERROR 6;
  a player already kept can still improve. `TestMemoryTotalLimit` fills the default store to the limit.
- Docs and tests: rules that no longer matched the project are corrected. AGENTS.md and the pull request template say a
  wire change adds a capability bit or a message type (there is no protocol version number), the used-up dependency waiver
  is gone, the website rule allows several script files, and `check-deploy.sh` is run with `bash`. `docs/releasing.md`
  says the bump commit also holds the regenerated Project Facts label and site files. CONTRIBUTING.md's first checks match
  CI's (`gofmt` fails on unformatted files) and point to the full list. BUILDING.md and the developer guide say CI tests the
  server with Go 1.22, its oldest supported version. `TestVersionAgreesCatchesEachPlace` no longer logs the errors it
  expects, which CI showed as four failure notes on every passing run.
- Docs: the README's DeepWiki badge is drawn like the other badges (shields.io, the palette's label colour and `grey1`)
  instead of loading `deepwiki.com/badge.svg`, which answered 429 (too many requests) and showed as a broken image. The link is unchanged.
- Docs: the README, `docker/README.md`, the roadmap and the protocol page name 0.16.0 as the newest release and its image
  `ghcr.io/undecuple/re-psn:0.16.0`; 0.15.0 joins the list of older images that are still available.

## [0.16.0] - 2026-12-09

Summary: When `re-psn-window` starts the desktop app, every action now also needs a key that only that window holds, so a copied session token can no longer start a program, and a browser tab opened onto that app can look but not change anything. The join panel picks the game you last started for a title, the C client keeps its heartbeat on a monotonic clock, keeps its round trip fresh and keeps connect errors per thread, and the server's `/metrics` page counts more kinds of refusal and traffic.

- App: when `re-psn-window` starts the app, every action (Play, saving or confirming a program, settings, Stop app and
  the rest) also needs a window key that the app hands only to that window, through its private launch-link file, so a
  copied session token can no longer start a program. A browser tab opened onto a window-started app can look but not
  change anything and says so (start with `re-psn-app ui --browser` to use one); an app started in a browser keeps the
  token-only rules. New `re-psn-app ui --window` flag, for the window only.
- App: the window key is covered by automated tests, but nobody pressed Play in a real `re-psn-window` before this
  release. If the window refuses every action, start the app with `re-psn-app ui --browser` and report it.
- Server: `/metrics` counts more, all aggregate and not in `/api/stats`. `re_psn_tcp_refusals_total` has five new reasons:
  `banned` (a banned address, closed at accept), `proxy_header` (no valid PROXY header from a trusted proxy),
  `pass_max_unauth_conns`, `pass_max_unauth_per_addr` and `sign_in_timeout` (`-require-pass connect`). New counters:
  `re_psn_requests_refused_before_sign_in_total`, `re_psn_udp_probes_accepted_total` and `re_psn_relay_datagrams_total`.
  No new label names; see docs/api.md#metrics.
- Tests: the app tests that start a server or a fake one on a port picked in advance (the host manager tests, the
  connection check's fake game server, the client conformance tests) try a fresh port, up to a fixed number of times,
  when the bind is refused or the server cannot bind, and keep the last error. On Windows a port free for TCP can sit in
  a range reserved for UDP, which had failed these tests at random on the Windows runner.
- Docs: the README's table of contents, which links every top-level section, now sits near the top, right after the
  project facts, instead of after "Coming soon".
- App: the join-link panel chooses the game you last started for the link's title ID first, when several saved games
  have it; you still press Play, and the program confirmation is unchanged. The choice is kept in `games-last.json`
  beside `games.json` (mode 0600); a removed or renamed game falls back to the first in the list.
- Docs: the README's top row links DeepWiki's generated pages for this repository ("Ask DeepWiki"), a third-party site
  not run by this project.
- Docs: the README, `docker/README.md`, the roadmap and the protocol page name 0.15.0 as the newest release and its image
  (the README's "newest" line still named the 0.11.0 image); the roadmap and features list say the metrics endpoint,
  score-file backup steps and custom colours are first in 0.15.0 instead of on main. The add-link text in `app/README.md`
  and `docs/client-ui.md` now matches the join link's (starting the app still refreshes the servers you chose to watch),
  and `docs/sdk-guide.md` says `psnr_connect_error()` can keep an earlier code after a failed name lookup, while a refused
  or silent TCP connect leaves 0, rather than that it can be stale after a DNS or TCP failure.
- C client: the automatic heartbeat in `psnr_poll` now measures its 20 seconds on the monotonic clock instead of `time()`,
  so a system clock set backwards no longer holds it back until the server drops the connection at 90 seconds. The round
  trip now refreshes for titles that use `psnr_send` and `psnr_poll`: every request's reply is timed when it is read, not
  only `psnr_call`'s, and `psnr_rtt_ms` counts only samples from the last 60 seconds; a reporting heartbeat sends 0xFFFF
  (unknown) when none is that recent, instead of repeating the setup value. `psnr_connect_error` is per thread and reset
  at the start of every connect, so another thread's connect cannot overwrite it and an early failure (DNS, a refused
  name) reads 0 rather than an older code; `psnr_discover`'s counter is atomic; the connect policy stays one unlocked
  process-wide setting, to set before the first connect. Every function that takes a client accepts `NULL` and returns
  its failure value. `psnr_room_joined_parse`, `psnr_room_list_parse` and `psnr_ranking_parse` return 0 for a message of
  another type, as `psnr_caps_parse` and `psnr_notice_parse` already did. `psnr_connect_timeout`'s budget now bounds the
  HELLO write too, which could wait up to `PSNR_SEND_TIMEOUT_MS` (5 s) on its own. `client/test_hardening.c`
  (`TestCClientHardening`, Linux only, required in CI) covers each with fake clocks; each check fails on the old code.

## [0.15.0] - 2026-12-08

Summary: The desktop app can start your game. Save a program for a game in the Games panel and Play starts it with the server, title and room in its environment (`PSNR_SERVER`, `PSNR_TITLE`, `PSNR_ROOM`), after showing the program and its arguments and asking you to confirm; a link can preselect a room but never start anything. C games read those three values with the new `psnr_env_server`, `psnr_env_title` and `psnr_env_room`. A per-game option allows a program on a shared drive or folder that other users can change, with that risk stated. Also new: custom colours in the app with a contrast warning, an opt-in Prometheus `/metrics` page on the server, and a guide to writing your own runtime adapter. A `games.json` with a program is version 3, which older app builds refuse as unreadable.

- Client: `psnr_env_server`, `psnr_env_title` and `psnr_env_room` read what the desktop app's Play gives a game:
  `PSNR_SERVER` as `host[:port]` (port `PSNR_DEFAULT_PORT`, 36100, when none is given), `PSNR_TITLE` as a title ID such as
  `NPWR00860_00`, and `PSNR_ROOM` as a room number from 1 to 4294967295. Each returns 1 when the variable is set and
  valid, 0 when it is unset or empty, and -1 when it is set but invalid, and writes its outputs only on 1. They accept the
  forms the app writes (a host name or dotted IPv4 address; no spaces, signs or leading zeros) and refuse the rest,
  IPv6 included, since the client connects over IPv4 only. For a value typed by hand, a host name may be in any letter
  case and is written out in lower case. `psnr_server_parse`, `psnr_title_parse` and
  `psnr_room_parse` apply the same rules to a string. `client/test_env.c` (`TestCClientEnv`, required in CI) covers valid,
  edge, invalid, empty and unset values. The runtime adapter example uses them instead of its own parser, connects with
  `PSNR_TITLE` when set, and joins `PSNR_ROOM`'s room after connecting, staying in the lobby when that room is gone. The
  SDK guide has a section "Started by the desktop app"; the runtime adapter page links it. The Python client has no
  equivalent: its tests use `PSNR_SERVER` for the server binary to start. `docs/integrating.md` and the features list no
  longer say the app starts no game.

- Docs: `docs/runtime-adapter.md`, "Write your own runtime adapter", walks a developer whose port does not use ps3recomp's NP
  modules through an adapter around the C client: a worker thread that owns the connection, a request queue and a
  completion queue drained on the game thread, the threading and blocking rules the client really has, connecting from
  `PSNR_SERVER`, mapping a lobby API, the game's own error codes, peer transport, disconnects and shutdown. Its example,
  `client/examples/guide/adapter.c`, is built and run against a loopback server by the guide examples test. The
  integration page, the docs index and the README link it. The `psnr_connect_error` comment in `client/psnr.h` and
  `docs/side-service.md` now say what the code does: a failed name lookup keeps an older code, a refused or silent TCP
  connect leaves 0.

- Server: `-metrics` (`RE_PSN_METRICS`, off by default, needs `-http`) serves `/metrics` in the Prometheus text format on the
  status listener, behind `-http-token` exactly like `/api/stats`. It has gauges for open connections, players, verified
  players, rooms (public and invite-only), relay streams and whether the relay is on, and counters for accepted connections,
  TCP refusals by connection limit (refusals of connections not signed in are not counted), UDP drops by reason (these
  include refused LAN DISCOVER requests and failed replies), and relay bytes carried, held back and dropped. Values are read
  into the same snapshot as `/api/stats`; open connections and relay streams are the two that `/api/stats` does not report. The only labels are `visibility` and `reason`, from fixed lists: no online ID, address, room, title or token
  appears in it. It is written with the standard library; the server still has no dependency. See docs/api.md#metrics.

- App: the notes shown for a re-psn:// link (add, join elsewhere, refused) and after Use in Find on my network said
  "Nothing was saved or contacted", but the app may still contact the player's own saved servers it watches. They now
  say "Nothing was saved, and the link's server was not contacted" (or that server, or no server named in a refused
  link), as do the `open-url` and `--join-link` help, the install script's Links line, `app/README.md` and
  `docs/client-ui.md`. A test checks that no link note says nothing was contacted.

- Docs: the roadmap and features list are brought up to 0.14.0. The connection doctor makes `net-checks` partial (it
  cannot show the NAT type, whether another player can be reached, or loss). SQLite is no longer planned as the way to
  keep leaderboards across restarts, which the score file already does since 0.13.0, but for data such as player
  records once accounts exist. `docs/running.md` has backup and restore steps for the score file (copy it at any time,
  as each save replaces it whole; stop the server before putting a copy back), so `store-backup` is partial. Rows first
  released in 0.13.0 and 0.14.0 name that release instead of main, the admin API row lists notices, and the remaining
  UDP guardrails and per-game launch line say what already exists.

- App: custom colours in the browser interface. Settings has a Colours section with eight named colours (background,
  surface, text, muted, accent, good, warn, bad) for Dark and for Light, as `#rrggbb` boxes with a live preview. A
  contrast check lists in words every text colour below 4.5:1 on the background or the surface; Reset to defaults fills in
  the preset, and export and import are a short JSON text to copy and paste. The colours are saved in the `[colours]`
  section of `re-psn.ini`; the app checks them too, and a missing or bad value uses the default for that slot. Nothing is
  fetched. The terminal UI does not use them.

- App: Play can start a saved game. A game in the Games panel can have a program (a full path, saved with links
  resolved and checked on this computer when you save and at every Play: an existing regular file; on Linux and macOS
  executable, not writable by group or others, owned by you or root, in folders up to `/` that only you or root can
  change unless they have the sticky bit; an `.exe` on Windows) and arguments, one per box. Play starts it directly
  (no shell, no `PATH` search, no input, output discarded; on Linux no descriptors beyond 0 to 2 and on Windows only the
  standard handles, while other Unix systems are not covered), with `PSNR_SERVER`, `PSNR_TITLE` and, from a join
  link's panel, `PSNR_ROOM` in its environment and every other `PSNR_*` variable removed. "No shell" is only about how
  Play starts the program: a shell or interpreter (`cmd.exe`, `powershell.exe`, `wsl.exe`, `/bin/sh`) can still be
  chosen as the program, and its arguments then do what they say. The first Play after the program or its arguments
  are set or changed shows the full path and each argument and asks to confirm, and asks again if either changes or
  the file is replaced or written to. The confirmation is no protection against someone who holds the app's session
  token, who can now run a program as you; the token's own protections (the one-use launch link, the Host, Origin
  and Sec-Fetch checks and the page's Content Security Policy) are what stop that. A link can never set a program or
  start anything, Play uses a link's server only once you saved it, and Play is refused when what the page showed no
  longer matches. Without a program a game works as before. `games.json` is version 3 while any game has a program.
  See `app/README.md` (Play).

- App: a per-game option in the Games panel, **Allow this program even though other users can change it or its
  folders**, for setups the folder rule above refuses: a shared NTFS or exFAT drive mounted open to everyone on Linux
  (dual-boot Proton players), a group-writable home folder, macOS `/Applications`. It lifts only the owner and write
  checks on that game's program and its folders; the regular-file, executable, full-path and Windows rules stay. The
  risk is stated where it is set and at Play: anyone else on the computer who can write to that file or folder can
  change what Play runs, and it runs as you. In the app only the Games form sets it (no link, server or import can), it cannot be turned off while the
  folder is still open to others (that save is refused), the Play
  confirmation says when it is on, and turning it on or off asks for the confirmation again; with it on, the confirmation does not promise to
  notice a replaced file. A refusal now mentions the option. It is saved as `"allow_shared": true` in `games.json` version 3. The confirm dialog
  now keeps spaces as entered (`white-space: pre-wrap`), so an argument's spaces show as typed. A program path or
  argument with a line or paragraph separator (U+2028, U+2029) or an invisible character (soft hyphen, zero-width
  characters, word joiner, U+FEFF, variation selectors and similar) is refused, and the page drops them from text it
  shows. The key for a program and its arguments is now built from length-prefixed fields, so a confirmation saved
  by an earlier build is dropped when `games.json` is read and Play asks for it once more; the rest of the file is kept.
  A saved confirmation whose arguments or option no longer match (a hand edit) is dropped the same way.

- Docs: the README says re-psn is not RePSN (repsn.org), a separate project with a similar name, its own accounts,
  emulator build and servers, so that people looking for one do not ask the other for help.

- Docs: the README's Project Facts label is drawn like the website's panels: a header bar with the version, monospace text,
  green section marks and dashed rules. Lines now fill the label's width (every font in its monospace list fits the same
  wrap), and a warning's bold label keeps the space after it (it showed as "Do not use:as a public service" in some
  viewers; a test checks it). The wording covers public servers as well as a group of friends: the serving size, the
  uses, that other players in a room see your IP address, that names are not protected, and the app's newer uses.

- Docs: the README, `docker/README.md`, the roadmap and the protocol page name 0.14.0 as the newest release and its image;
  the pages that said notices and display tags came "after 0.13.0" now say "from 0.14.0", and `app/README.md` and
  `docs/client-ui.md` say an add link leaves the link's server uncontacted until you press Add server, rather than that
  nothing is contacted (starting the app runs its usual refresh of the servers you chose to watch).

## [0.14.0] - 2026-12-08

Summary: Hosts can warn players before a restart: the admin API sends a short notice, a clean stop sends "Server stopping", and only clients that ask receive notices, so older games are unaffected. The desktop app gets a connection doctor that checks a saved server step by step and gives a report to copy when asking for help, and opens re-psn://add and re-psn://join links from web pages: they fill in the Add server form or preselect a server, game and room, and no server or setting is saved and the link's server is not contacted until the player presses a button (the app does not start games). Room lists show a display tag after players who have not signed in and a mark after those who have, and the room and leaderboard views show names with PSN online ID characters only, so a name cannot fake the mark; other characters show as `?`.

- Docs: the README, `docker/README.md`, the roadmap and the protocol page name 0.13.0 as the newest release and its image; the
  pages that said compatibility keys came "after 0.12.0" now say "from 0.13.0", and `docs/running.md` no longer claims the
  1 MiB/s relay default is far above what games need: no game has been measured against it.
- Server: players can be warned before a restart. The admin API's write token can send every player a short notice
  (`POST /admin/v1/notice`, text of at most 200 printable bytes and an optional number of seconds until the stop), and a
  clean stop (SIGINT or SIGTERM) sends "Server stopping" before it closes the connections, waiting at most 2 seconds. The
  log gives the length of a notice, never its text.
- Protocol: a new NOTICE push (0xA9) and CAPS bit 9. A client asks for notices with a new optional `want` field in
  GET_CAPS; a client that does not ask, which includes every older client, is sent nothing new. See
  `docs/protocol.md` section 6.6.
- C client: `PSNR_WANT_NOTICE`, `PSNR_CAP_NOTICE`, `PSNR_NOTICE` and `psnr_notice_parse` read notices.
- Server: the status page, `/api/stats` and `/api/rooms` show a display tag after the name of each room member who has not
  signed in, such as `Ratchet ·a3f9`, and a mark for a member with an accepted sign-in pass, `Ratchet ✓`; leaderboards
  show names only. The JSON has two new arrays beside `members`: `tags` (4 lowercase hex characters, `""` for a signed-in
  player) and `signed_in`. A tag is drawn from a cryptographic random source for each connection, never from the address;
  it is not logged and not sent to games, so the name a game sees and the protocol are unchanged. It is not an identity: it
  changes on every reconnect. The mark shows only that the player signed in with some account, not that the name is
  theirs. It ends 60 seconds after the pass expires (unless renewed) or when its signing key is removed from the key file;
  the player then shows its tag again, except under `-require-pass connect`, where the connection is closed instead.
- Server and app: the room and leaderboard views show player names (room members and owners, leaderboard leaders) with only the characters
  of a PSN online ID, ASCII letters, digits, `-` and `_`; every other character, and each invalid UTF-8 byte, shows as
  `?`. A name therefore cannot forge a mark, a tag, a separator or another member, or reorder its neighbours. The mark and
  tag are drawn as their own elements. A game whose players use accented or non-Latin letters shows `?` for them in these
  views, and ASCII letters that look alike (such as `I` and `l`) still look alike. The JSON keeps names as sent and the
  server accepts the same names.
- App: the Play rooms table, watched servers and the terminal status view show the same tags and marks after names.
- App: the Go client can send GET_CAPS (`Conn.Caps`) and reads notices; a check that uses a game connection now asks for
  them, and the Play page shows the server's current notice as a banner. A check that reads a working status URL opens no
  game connection, so it shows no notice.
- App: the Play page has a connection doctor. It checks the saved game server step by step (name, TCP game port, UDP
  probe, the address the server sees, whether the router kept the UDP port, and the server's relay) under the game's
  title ID when the Play page or a saved game gives one, else under the server's default rules (and says so), says what
  to try for each problem, says "could not tell" where the data is not enough, and gives a plain-text report to copy
  when asking for help.
- App: `re-psn://add?server=HOST[&port=PORT][&name=LABEL]` links open the app with the Add server form filled in (in a Host
  only workspace or before a workspace is chosen, a note says to choose Play or Both and open the link again); no server
  or setting is saved and nothing contacts the link's server until you press Add server. The installers register the link for the current user (`--no-links` or
  `-NoLinks` to leave it out), and `re-psn-app open-url LINK` does the same from a terminal. A link the app refuses opens it with a note saying so, never
  the link's text.
- App: `re-psn://join?server=HOST[:PORT]&title=TITLEID&room=ROOMID` links open Play with that server and title ID
  preselected, the Public rooms table showing only the room with that exact ID once a check of the link's server has
  listed rooms (**Show all rooms** goes back), and a panel that says what the link asks for, with **Copy room ID**,
  **Dismiss** (which puts the Play boxes back to your saved settings) and, for a server not in your list, **Fill in Add
  server**. No server or setting is saved and nothing contacts the link's server until you press a button, and the app
  does not start the game or join the room: you start the game and choose the room in it. A refused join link opens the
  app with the same note as a refused add link. The same link handler opens them; game ports register none. While the
  Play boxes hold unsaved edits, **Run connection doctor** waits, since it checks the saved game server.

## [0.13.0] - 2026-12-08

Summary: Games can now keep players of different builds or mods apart: a game sends a compatibility key, and rooms match only players with the same key (older clients keep working, in rooms without a key). Two new server settings: `-relay-rate` caps relay bandwidth per stream and per player (1 MiB/s by default, a generous bound chosen without measuring any game) and `-relay-rate-total` caps all relay traffic together (off by default), and `-db file:PATH` keeps the leaderboards in a file across restarts (the default stays in memory). Two things to know about the score file: it holds the online IDs players chose, their score comments and times, so keep it as private as your logs; and on Windows a save fails while another program, such as a backup tool or virus scanner, holds the file open, so the server may log repeated save warnings (each failed save keeps the old file and is retried 30 seconds later). There is a new guide for adding re-psn to a ps3recomp port, and the README links the project's public test server, re:psn official.

- Server: rooms can match only players of the same build and mods. A game sends a compatibility key once per connection
  with the new SET_COMPAT_KEY request (0x06, 1 to 64 printable bytes; GET_CAPS bit 8 says the server has it). Its rooms
  carry the key, SEARCH_ROOMS lists only rooms with the same key, and JOIN_ROOM or JOIN_BY_CODE into a room with another
  key answers the new error 11. A player without a key sees and joins only rooms without one, so older clients keep
  working unchanged. Older servers answer the request with error 1.
- Server: the status page, `/api/stats` and `/api/rooms` show each room's key (`compat_key`, empty for none).
- C client: `psnr_set_compat_key`, `PSNR_CAP_COMPAT_KEY` and `PSNR_E_INCOMPATIBLE`.
- App: the room lists show the first 8 characters of a room's key as "build ...".
- Docs: the protocol page, `docs/api.md` and `docs/integrating.md` describe compatibility keys and how a game should build
  one: a hash of its build id and sorted mod ids, never file paths or anything about the player.
- Docs: the README links the project's own public test server, re:psn official, and the pages that said there is no
  public instance now say that each server is run by its own host.
- Server: `-relay-rate` (default 1 MiB/s each way per relay stream and per player's relayed datagrams) and `-relay-rate-total` (off by default) cap relay bandwidth; `/api/stats` reports the caps and the bytes they held back or dropped.
- Server: `-db file:PATH` keeps the leaderboards in a JSON file so they survive a restart; the default stays in memory.
- App: on Windows a check that the server refused now shows the "refused" hints; it fell to the general hints because
  the app looked only for the error code other systems use.
- Docs: the app screenshots and `docs/status.png` are retaken from the current interface, with a new one of Saved servers
  (check history, ping, Edit, and a watched server's rooms). `tools/art/capture-app.sh` and `capture-status.sh` now take
  Chromium, Node, Pillow and the fonts from one pinned nixpkgs revision and show fixed example times, ping and room ages,
  so two runs give byte-identical images on one machine; the mermaid-cli/puppeteer path is gone.
- Docs: the README, `docker/README.md`, the roadmap and the protocol page name 0.12.0 as the newest release and its image.
- Docs: new [Add re-psn to a ps3recomp port](docs/recomp-quickstart.md) page (launcher settings, the title's ID, a local two-instance run, what ps3recomp's bridge maps and its limits); the integration guide points to it, and the guides now agree on the communication ID and name rules, the log level default, the wire-format rule (no protocol version number) and LAN discovery status. The SDK guide is renamed SDK guide (C client).

## [0.12.0] - 2026-12-03

Summary: Servers can publish a rooms-only feed at /api/rooms with the new -public-rooms option (off by default), so players can watch their rooms in the desktop app while the status token stays on; the feed shows the server version, the player count and the online IDs of players in public rooms, nothing else. The app now reads that feed. New pages: a day-to-day guide for operators and a list of servers to try. Two things to act on: if you copied the nginx example in front of the status page, add `proxy_set_header CF-Connecting-IP "";` (a client could choose the address the fail2ban jail bans); and if your status page is behind Cloudflare, turn on -trust-cf-connecting-ip after upgrading, because the server no longer reads that header by default.

- Docs: the README, `docker/README.md` and the roadmap name 0.11.0 as the newest release and its image (they still named 0.10.0), and the protocol page, running and public-server guides, roadmap and feature list say moderation and per-title rules are first in v0.11.0 instead of not released.
- Docs: the app framework pages and the feature list describe what hosts do not share in plain words.
- Server: `-public-rooms` adds an opt-in `/api/rooms` feed with the server version, connected-client count and public rooms with their member names. It needs `-http` and works without a token while `-http-token` still protects every other status path.
- App: watched servers use the public `/api/rooms` feed and fall back to `/api/stats` for 10 minutes after a 404, so hosts can enable `-public-rooms` while keeping `-http-token` on.
- Docs: new [Servers you can try](docs/servers.md) page, with no entries yet. Operators add their own server by pull request and players add servers by hand. The app never reads it. New [Operating a public server](docs/operating.md) runbook covers checks before opening, room watching, finding players, kicks and bans, logs, load, upgrades and restarts.
- Security: the nginx example (`deploy/nginx/psnr.conf`) did not remove a client-supplied `CF-Connecting-IP` header. re-psn 0.11.0 and earlier prefer that header from a trusted proxy, so behind a copy of that example a client could choose the address logged for a refused status request, which the fail2ban jail then bans: it could avoid a ban or get another address banned. If you copied the example, add `proxy_set_header CF-Connecting-IP "";` next to `X-Forwarded-For`. The Caddy example already removed it.
- Server: after upgrading a status page behind Cloudflare, enable `-trust-cf-connecting-ip` (`RE_PSN_TRUST_CF_CONNECTING_IP=true`) with Cloudflare's ranges in `-trusted-proxies`, or status refusals will log Cloudflare's address when `X-Forwarded-For` supplies no usable client address.

## [0.11.0] - 2026-12-03

Summary: The desktop app can watch saved servers you choose and show their public rooms on Play, with a Play there button that only switches your Play target; it asks those servers by itself about every 30 seconds while its window is open, and only those you ticked. It also keeps a short history of each server's checks, shows ping in words, and has an Edit button and tabs instead of a side menu. Servers gain per-title rules (rooms, room size, peer and relay) and admin moderation: kick, timed bans, and lists of connections and bans. Two things to know before you upgrade: a saved-server list with a watched server, or a games list with a title ID, is written as file version 2, which older app builds cannot read; and the admin write token now reveals every signed-in player's IP address, online ID and sign-in account, so guard it like a password.

- App: Other servers you saved on Play shows the status and public rooms of servers you watch, with player counts and expandable member names. When a room matches the title communication ID in Play or your Games list, Play there switches the Play target to that saved server. Games has an Optional title communication ID box for this. While any game has a title ID, `games.json` is version 2, which needs this version or newer: older app builds refuse it whole and report it as unreadable; with no title IDs the app still writes version 1.
- App: while the app window is open, the app asks each saved server with Show this server's rooms checked for its public rooms, about every 30 seconds (every minute after two identical answers, up to 5 minutes apart after failures), and no other server. Entries that share a status page share its requests and answers. It sends no player name or token. Results stay in memory and are in the local state response. The Home and Saved servers text that said nothing is contacted until you press a button now names this exception.
- Server: the room limits of `-title-rules` now apply: `max_rooms` caps a title's open rooms, `max_room_size` refuses a CREATE_ROOM that asks for more players, and `max_player_rooms` caps the rooms one player of the title may be in, on create and on join. A refusal is error 6, as for `-max-rooms` and `-max-player-rooms`; the effective value is the smaller of the rule and the server's own (`-max-player-rooms 0`, no limit, lets the title's `max_player_rooms` apply as written), and `-max-rooms` still caps all titles together. A SIGHUP reload applies to the next create or join and never closes a room. `max_players` is still only read and shown, not applied; the status page's Game rules table says so in a Players (not applied) column, and `/api/stats` lists it under `limits.title_rules_shown_only`. Without a rules file nothing changes. `TestMaxRoomsPerTitle`, `TestMaxRoomSizePerTitle`, `TestMaxPlayerRoomsPerTitle`, `TestTitleRoomCountOnLeaveAndDisconnect` and the other `TestTitleLimits` tests cover it.
- Server: the `peer` and `relay` switches of `-title-rules` now apply: `peer: false` treats a title like one in `-no-peer-titles`, `relay: false` turns off only its relay, a title's entry replaces `defaults`, and true never undoes `-no-peer-titles` or `-relay` off; a SIGHUP reload applies to the next decision. Without a rules file nothing changes. `TestPeerOffRuleLikeNoPeerTitles` and `TestRelayOffRuleOnlyThatTitle` cover it.
- App: each row of Saved servers has an Edit button that changes the entry in place (with Cancel). Changing a server's address or status URL deletes its last check and check history, as removing it does, and moves the games that use it to the new pair; an edit to an address a game cannot use is refused while a game uses that server. A new Show this server's rooms box saves a per-server choice and marks the row "Watching rooms". It needs an HTTPS status URL (HTTP only on your local network), and import clears it. While any entry has it checked, `servers.json` and exported lists are version 2, which older app builds refuse whole and report as unreadable; with every box unchecked the app still writes version 1.
- App: the Saved servers table has a Recent checks column built from the kept check history: one mark per check, oldest first (a block by ping band, ✕ when not reachable, read out in words to screen readers), a line such as "Reachable 9 of last 10 · best 18 ms, worst 240 ms" and how long ago the newest check ran, or a dash with no history. A Clear button on each row and a Clear history button under the table (with a confirmation step on the page) delete the kept results through the new `/api/servers/clear-history` action; the saved servers, `servers.json` and the latest result stay. If the history file cannot be written, the panel says so and the app tries again with the next Check or list change. The history never leaves this computer and nothing new is contacted; Home is unchanged.
- App: Play and the Home Play card now show the last Check's ping as a rounded word (for example "Ping 18 ms · Fast") after the check time, only when the server was reachable. Play used to show the raw number with many decimals. It is the same measured round trip as before; no new connection is made.
- Server: new `-title-rules FILE` (`RE_PSN_TITLE_RULES`) reads a JSON file of per-title rules (version 1, at most 64 KiB and 256 titles, mode 0600; an unknown field, a repeated key or a value out of range rejects the whole file), reads it again on SIGHUP and shows the rules in a Game rules table in the status page's Host view and under `limits.title_rules` in `/api/stats`. A bad file at start stops the server with a one-line error; a bad file on reload keeps the last good rules and the status page says so. The `peer` and `relay` switches and the room limits apply (see the entries above); `max_players` is only read and shown, and without the flag nothing changes. `TestTitleRulesStrictParse` and the other `TestTitleRules` tests cover it.
- App: each finished Check of a saved server is now also kept, as time, reachable or not, round trip and room count, in a new `check-history.json` beside `servers.json` (last 10 per server, 64 servers, mode 0600), servers are named in the file only by a SHA-256 hash, so it holds no address or status URL, and removing a server or editing its address deletes its history. Nothing is sent anywhere and no new check is run. The one visible change: a reachable Check that read no room list now shows a dash in the Rooms column instead of 0.
- Server: optional admin moderation can kick connections and persist expiring address and sign-in bans. Actions require a separate write token, and admin state shows only moderation counts.
- Server: the admin write token can list signed-in connections and active bans and lift an address or sign-in ban without a reload. The connection list shows each signed-in player's IP address, online ID and verified pass subject, more than the status page shows, so guard the write token like a password.
- App: the Saved servers table now has separate Status and Ping columns beside Last check. Status keeps its symbol and word, and Ping shows the round trip the last Check measured, with a word: `18 ms · Fast` under 100 ms, `OK` under 250 ms, `Slow` above. Status words and numbers also get a green, amber or red tone (a second signal; the words and symbols stay), for both themes; the Home status tags use the same tones. Nothing new is contacted: Ping is the time the existing Check and Check all already record, not a separate probe, and a server that was never checked shows a dash.
- App: each row of Saved servers has a Copy address button (named for its server to screen readers) that copies its game server address to the clipboard, or selects it with a hint to press Ctrl+C when the browser refuses; the note it leaves is hidden until used and cleared when the list redraws. It contacts nothing and changes no setting. Rooms on the Play page have no button because the room data holds no address.
- App: the Host status panel now has plainer row names (for example "Most rooms per player") and one sentence above the rows such as "This server says it allows 4 rooms per player and 64 connections per address. The app has timed it up for 3 hours.", with "any number of" for a limit of 0 (a limit that is not a whole number is left out). It uses only fields the app already reads, and the panel says these are the host's own unchecked claims, except the running time, which the app timed itself. Nothing new is contacted and no number is checked or changed.
- App: the Play page's public rooms table has a filter row (a text box for game title or room ID, and a Has free slots checkbox), and the Home page's Play card shows how many players are in how many rooms from the last check, Not checked before any check, or No room list from the last check when the server was not reached or the check had no title ID or status URL to read rooms with. Both only use the rooms the last check already fetched, nothing new is contacted and nothing is saved; filtering by friends present is not included.
- App: Home has a Check button on the Play card, which does what Save & check server does on the Play page when the Play form has no unsaved edits and is valid; otherwise it only switches to the Play page with a message and contacts nothing (the Play form has unsaved or incomplete edits). It also has a Stop host button on the host card that shows only while the app's own host runs and asks the same question as the Host page. Neither button contacts anything until it is pressed or starts any polling, and the pages and requests are otherwise unchanged (room watching, above, is separate).
- App: the desktop app's pages now sit under a row of tabs instead of a side menu, and each panel has a title bar numbered from the top of its page, with dashed rules under table headings. The look is a terminal dashboard; the style sheet changed, plus one heading on the Play page's main form, so no button or request is different. The numbers come from a style counter and the status words keep their symbol.
- App: the first page of the desktop app is now called Home instead of Overview. It shows the same four cards; the Play and host cards show their status as a symbol and a word (`● Reachable`, `✕ Unavailable`, `○ Not checked`, `● Running`, `○ Not running`), so the state never depends on colour alone. Nothing new is contacted. The screenshot in the README still shows the old name.
- C client: the receive path has bounds. One `psnr_poll` or `psnr_call` step now reads at most `PSNR_PUMP_MAX_BYTES` (64 KiB) from the socket before it returns, so a server that never stops sending cannot hold the caller in one call. Messages waiting for `psnr_poll` are limited to `PSNR_MAX_QUEUED_MSGS` (4096) and `PSNR_MAX_QUEUED_BYTES` (4 MiB); one more marks the connection dead with the new `PSNR_DEAD_QUEUE_FULL` (5), and the queued messages can still be read. A new enum value and three macros you can override; nothing existing changes value. `TestCClientQueueBounds` covers it.
- Server: a score request now reads the player's title and name in the same locked step as the sign-in checks and is refused (error 7, no HELLO) if a takeover of the name has cleared them in between. Before, a connection whose name was being taken over could in a very narrow window record or read a score under an empty title. The window is a few instructions wide and no test fails on the old code; `TestScoreIdentityRefusesAfterTakeover` and `TestScoresNeverRecordedUnderEmptyTitle` guard the new behaviour.
- Server: a relayed stream's accepting leg now keeps its connection slot until its socket really closes. The slot was given back as soon as the handshake finished, so a stream's two legs no longer counted against `-max-conns` and `-max-conns-per-addr` while they carried traffic. `TestRelayLegsHoldConnectionSlots` covers the total and per-address limits.
- C client: `psnr_call` now starts its reply wait after the request has been sent, as `psnr.h` says. It started it before the send, so a send that waited for the socket to take the bytes (up to `PSNR_SEND_TIMEOUT_MS` for the header and again for the body) used up part or all of the reply budget; the round trip reported by `psnr_rtt_ms` still includes the send. A fake-clock test (`TestCClientCallDeadline`) fails on the old code.
- Docs: the whole C programs of the SDK guide (`first.c`, `lobby.c`, `join_async.c`, `follow.c`, `scores.c`, `unit_test.c` and the twelve-part `psnr_util.h`) are now files in `client/examples/guide/`. A new test checks that each file equals the guide's text, builds them with warnings on, runs the decoder test and runs `first` against a live server, so the guide cannot drift from code that compiles.
- App: a Games list on the Play page remembers, for each game you name, which saved server it uses and an optional online ID. Use fills the Play target and the online ID, shows the line to give the game (`PS3_NET_ONLINE=1 PSNR_SERVER=... PS3_NP_ONLINE_ID=...`) and contacts nothing; the app starts no game. The list is `games.json` beside `re-psn.ini` (private, at most 64 games).
- Docs: the README, `docker/README.md` and the roadmap name 0.10.0 as the newest release and its image (they still named 0.9.0), and the README says the licence-text files are in archives from 0.10.0 on.

## [0.10.0] - 2026-12-01

Summary: The desktop app can find servers on your network, shows how the host is doing and what to give friends, and fills the Play page from a saved server; releases now carry the licence texts of the Go and window libraries; new docs for the SDK, the repository and the abuse limits; and the Medius listener needs an explicit flag to bind every interface.

### Added
- App: the Play page has a Find on my network panel. After one confirmation sentence it sends a single discovery broadcast to this computer's subnets and lists the servers that answer (at most 16, with the name, player count and version each reports); Use fills the Game server box and nothing is saved or contacted until you press Save & check server. The list is kept in memory only and is cleared when settings change.
- App: while the app's own host runs, the Host page has a Host status panel. Pressing Refresh status reads the host's own status page once and shows players connected, public and unlisted rooms, how long it has run, the limits in force and what it has refused, with the local time it was read. Fields an older host does not send say not reported, a failed read gives a plain message, the access token stays on the app side, and nothing is read until you press the button, and it is never polled.
- Release: every server and desktop app archive, and the AppImage, now holds `THIRD-PARTY-GO.txt`, which holds the licence texts of the Go standard library and of each Go module linked into the programs. The release workflow writes it with `tools/third_party_go.py` from `go list -deps -json` of each shipped system and architecture, built with the same toolchain; it fails when a module has no licence file, its licence is not MIT, BSD-3-Clause, BSD-2-Clause or Apache-2.0, or its version or hash is not in go.mod and go.sum. `scripts/release-build.sh` now requires `--go-licence-file` and checks that every archive holds the file.
- App: while the app's own host runs, the Host page has a What to give friends panel with the listen address as configured and, for a host listening on every interface, this computer's addresses with the port, each labelled loopback, link-local, private network or may be reachable from outside, with a Copy button and plain notes on what each can reach. It is a guess read from the network interfaces: nothing is contacted and it does not say which address is public. A host bound to loopback shows a warning that friends cannot reach it. The list is read once for each host start (the first time the Host page is shown) or when Refresh addresses is pressed, never polled.
- Release: the desktop app archives that hold `re-psn-window` now also hold `THIRD-PARTY-WINDOW.txt`, which holds the licence texts of the Rust crates compiled into the window. A new `licences` job in the release workflow writes it with `tools/third_party.py` from `cargo metadata --locked`; where a crate ships no licence file, the script prints the standard text of the licence it declares (MIT or BSD-3-Clause) with the authors from its Cargo.toml as the copyright holder, and it fails when a crate has no licence, a crate's sources are missing, a licence is not on the script's allow-list or a declared licence has neither a file nor such a standard text; `scripts/release-build.sh` now requires `--licence-file` with `--shell-dir`. The list covers every platform's crates, so it is a superset of what one binary contains.
- App: the Play page has a "Fill from a saved server" drop-down above the Game server box. Choosing an entry fills the server and status URL boxes without contacting anything (typed text that is not saved is not replaced without asking), the list stays in step when you add or remove a saved server, and a Manage saved servers button jumps to the list. A new test also checks that every id the page script looks up exists in the page.
- App: the Play page says what a check found and did not find: a server reached with no title ID or status URL set lists no rooms and now says why, a status page's count of unlisted rooms is shown, a Copy address button copies the saved game server address (selecting it when the browser blocks copying), and a failed check lists a few things that may be the cause, chosen by the kind of failure.
- App: a first-run Getting started checklist in the browser interface, shown after the first workspace choice until you skip or finish it (the `[app] setup_done` key; an existing settings file without the key is treated as done, so nobody who already uses the app sees it). Its buttons only open pages and contact nothing, and it returns on reload until you skip or finish it. The Play page also shows when the last check finished and a fixed next step.
- Docs: `docs/sdk-guide.md`, a developer guide to the SDK in three parts: how the pieces fit, building and the connection lifecycle, blocking and threads, errors and capabilities; rooms, pushes, leaderboards, a mapping from sceNpMatching2-style calls and the Python client; then NAT traversal, the relay, LAN discovery, sign-in passes, the local trophy SDK, testing and troubleshooting. Its C and Python examples were compiled, and the small ones run against a loopback server.
- Docs: `docs/code-map.md`, a maintainer's map of the repository with diagrams: the layers and modules of the server, the C and Python clients, the desktop app, the site and tools, and CI and deploy; the main request, relay, sign-in pass and release flows; the entry points; and a table of which test runs where. It also lists what it does not cover.
- Docs: `scripts/build-docs.sh OUTPUT_DIR` builds the C client reference (`client/psnr.h`, `client/psnr_app.h` and the examples) with Doxygen into a directory outside the repository, using `docs/Doxyfile`, and fails on any warning, including a public function with no documentation. It is a local tool; nothing in CI or on the website uses it yet.

### Changed
- Docker: `docker/Dockerfile.dockerignore` now also leaves `docker/*.env` out of the image build context, so `docker/re-psn.public.env` (the file that holds the status token) is never sent to the builder. The image itself never copied it.
- CI: the Linux test step now also requires `TestCClientAuth`, `TestCClientCall`, `TestPassVectors`, `TestConnectGateRefusesEveryRequestBeforeAuth` and `TestConnectGateOpensAfterAuth` to run and pass, so a skip or a rename fails the build. `docs/testing.md` lists them.
- Server: a Medius listener address of `0.0.0.0` or `::` now needs the new `-medius-allow-wide` flag (`RE_PSN_MEDIUS_ALLOW_WIDE`), and the server refuses it when this computer has an address that may be reachable from outside (anything but loopback, private, link-local or IPv6 unique-local; `100.64.0.0/10` counts as outside). A container with only a private address works with the flag; a host with a public address needs one private `-medius-addr` instead. The flag without `-medius` is refused like the other Medius settings. Before this, a wildcard address only logged a warning. No Medius protocol is added.
- Server: the `-medius` flag checks and start-up warnings moved out of `main` into `setupMedius`, so tests can reach them. Behaviour is unchanged. New tests cover the refusal of a non-default `-medius-port` or `-medius-addr` without `-medius`, the refusal of a public address, the one-warning and two-warning start-up logs, and that the log never holds a client's address, port or bytes.
- Docs: wording corrections found in a read-through. `NOTICE.md` now says the Go and window licence files are in archives from the first release after v0.9.0 (earlier ones do not have them), lists all four C client files (`psnr.c`, `psnr.h`, `psnr_app.c`, `psnr_app.h`), and the README says four files where it said one. The README says the fuzz targets run on their seed inputs in CI, as the features list already did. The four C client files now start with an `SPDX-License-Identifier: MIT` comment. No code changes.
- Docs: the project text now says the server has no account of its own, instead of "no accounts", because a host may optionally require a sign-in pass from a login service it runs itself; the README tagline, the known issues, the protocol and SDK pages and the SDK guide are changed to match, and the roadmap no longer says re-psn will not grow beyond its scope. `docs/running.md` now says a refused pass is logged whenever the server has pass settings, not only under `-require-pass connect`. The desktop app known issue states the Windows and Wine evidence.
- Docs: the README header is quieter. The seven status badges under the banner are gone, because the banner's strip already shows the same words from the features list; the shield rows shrink to one (CI, release, licence, Discord), and a one-line note says what the strip means. The banner's cursor blinks like a terminal's. `docs/img/banner.png` is now an animated PNG of two frames (cursor on, cursor off) that loops forever; GitHub plays it, and other viewers show the first frame, the cursor on. `tools/art/make_art.py` draws it and its test checks the two frames.
- Docs: six shipped features (the desktop app, its local browser interface, appearance mode, the app framework, portable identities and friends) were marked in progress; they are now `partial` with the release that first had them, so the Desktop app badge reads partial. The ROADMAP lists them, and the 20 features it never named (the status page fields, admin API, capabilities, LAN discovery, connect policy, app archives and sign-in passes), under Done, and says nothing is in progress.
- Docs: the README is drawn in the website's dark palette throughout. The Project Facts label is no longer black on white: it uses the palette's panel, text, accent and frame colours (a test checks that each one is a token of `docs/art/palette.json`), and the CI, status, Discord and DeepWiki badges use the same label and value colours as the others (the CI badge keeps its pass and fail colours).
- Docs: corrections to the SDK and app pages. `docs/integrating.md` says that LAN discovery exists and that the server can check optional sign-in passes (there is still no login service), and its source pin note lists the later changes; `docs/app-framework-api.md` has the spaces back in numbers that ran into words; `docs/client-ui.md` and `app/README.md` say the installer stages the app, the host and, from v0.8.0, `re-psn-window`, and `app/README.md` lists the saved servers file, the `shell/`, `share/` and `internal/servers/` folders and a command example that runs from the repository root.
- Docs: corrections to the entry pages. The README and ROADMAP say the desktop app has shipped (since v0.7.0, with `re-psn-window` from v0.8.0) and list the host and window in the app archives, `docs/installing.md` gives v0.7.0 as the first release `--app` works with (v0.5.0 and v0.6.0 app archives have no `re-psn-host`, which the scripts require), `KNOWN_ISSUES.md` no longer says the app has no Host screen and says that `-require-pass connect` can gate who joins, `CONTRIBUTING.md` counts the required app tests and no longer says a wire change bumps a protocol version number, and `BUILDING.md` and `docs/README.md` mention the C client install and the `--app` install.
- Docs: the README and `docker/README.md` name 0.9.0 as the newest release and its image (they still named 0.8.0), and the features list gives `since` 0.9.0 for the three sign-in pass rows and 0.3.0 for the website row, which were marked `main` although the files ship in those releases.
- Docs: corrections to the hosting pages. `docs/running.md` says that `-http` also serves `/healthz`, that a revoke file is refused when group or others can access it (not only when it is not 0600), and lists its Storage and Status-page views sections in its contents; `docs/public-server.md` lists all nine UDP drop counters; and `docker/README.md` says the public compose file health-checks `/healthz` with the base image's `wget` (the image has no `HEALTHCHECK` instruction of its own) and describes what `Dockerfile.dockerignore` really keeps out of the build context. Prose only.
- Docs: corrections to the protocol pages. `docs/protocol.md` and `docs/admin-api.md` name version 0.9.0 and no longer call the admin API unreleased, `docs/admin-api.md` says when a request with the right token is still delayed (an `Origin` header or an unacceptable `Host`), `docs/udp-guardrails.md` lists its reasons in the order the server checks them and says which probes are not counted and that a failed DISCOVER reply counts as `write_error`, `docs/side-service.md` gives the real `psnr_connect` time limits and lists LAN discovery, and `docs/api.md` lists the Sign-in passes and Peer keys sections in its contents. Prose only.
- Docs: corrections to the developer pages. `docs/testing.md` names the tests the loopback command runs (`TestCClientReportsRTT` is in the full suite only), `docs/website.md` says the site has one dark theme and stores nothing, lists all five generated and six hand-written site files and gives the full Node test command that CI runs, `docs/releasing.md` no longer says the window program is unreleased or not installed by the install scripts and gives the right sample log versions, and `docs/architecture.md` and `docs/developers.md` describe the whole of `client/` and `tools/` and mention the off-by-default `-medius` switch. Prose only.
- Docs: the client quick start no longer says the C client is two files (it is `psnr.c` and `psnr.h`, plus `psnr_app.c` and `psnr_app.h` for the local trophy SDK), the Python section lists what that client lacks (invite-only room requests and GET_RANKING_BY_ID, besides the relay, probes and passes), and the integration guide points to the install routes. The `psnr_call` comment in `client/psnr.h` now says that a server ERROR is a reply (the return is 1 and the type is `PSNR_ERROR`), and the `PEER_CLOSED` comment says that a server that ends a connection for repeated refused passes or a revoked account shows up as one. Comments and prose only.
- Docs: the server docs gain a Rooms today section in `docs/architecture.md`, a Handling abuse section in `docs/public-server.md` (the default limits and what an operator can do), a plainer list of the reasons a pass is refused with a note on relay refusals in `docs/running.md`, and a bullet in `docs/integrating.md` for hosting for friends on your own machine.
- Release: the tag build now tests with Go 1.26, the Go line CI uses for the desktop app, instead of whatever the latest stable Go is, and it also runs `go vet` and `go test -race` for the desktop app module and `cargo test --locked` for the native window before packaging, as CI does. The job's time limit goes from 20 to 30 minutes for the added tests.

### Fixed
- Release: the tag build's check that every archive holds `THIRD-PARTY-GO.txt` and the window files no longer reports a file that is there as missing. It piped the archive listing to `grep -q`, which stops at the first match; with `pipefail` the listing program's broken-pipe error then failed the check (found by a manual run of the release workflow: `re-psn-v0.0.0-linux-amd64.tar.gz lacks THIRD-PARTY-GO.txt`). The checks now read the whole listing, and a test guards the pattern.
- Release: the tag build's step that runs `scripts/release-build.sh` is now a block script. Written as one folded line with trailing backslashes, YAML joined it into a single line with stray `\ ` arguments, so the script stopped on its own arguments (`THIRD-PARTY-GO.txt is not a directory`) and no tag could have built the archives. A manual run of the release workflow on main found it.
- Server: the `-medius` listener no longer stops the whole server when one accept fails (for example when the process is out of file descriptors for a moment). It waits 5 ms, doubling to at most 1 s, and tries again, and Shutdown ends the wait. A warning says the accept failed but not why, as the error text can carry a peer address. No Medius protocol is added: the listener still closes every connection without reading it. A test also pins that the 100.64.0.0/10 range stays refused as a `-medius-addr`.
- Client: `psnr_relay_wrap` returns 0 for a payload over `PSNR_RELAY_MAX_PAYLOAD` (65490 bytes, the most a relayed datagram carries) and checks the length before adding the 17-byte header, so a length near `SIZE_MAX` can no longer wrap the size check and overrun the output buffer. Before, it accepted any length that fit the buffer. `test_relay_wrap.c` covers 0, the maximum, one more and `SIZE_MAX`.
- Server: a room's member IDs no longer repeat. The ID counter wrapped after 65535 joins to a room and could give a new member the ID of a current member, such as the owner, whose ID decides who may change or kick. A new member now gets an ID no current member holds, and 0 stays unused.
- Python client: a socket timeout in the middle of a request now closes the client instead of leaving it half way through a frame, where the next reply would have been read from the wrong place. The timeout is still raised as `TimeoutError`; make a new `Client` to carry on. `docs/sdk.md` and `docs/sdk-guide.md` say so.
- Tests: the desktop window test (`scripts/test-shell-window.sh`) now closes the second shell's own window, found by that shell's process ID, instead of the last window the name search lists, which is not always the second shell's. A run on main had timed out waiting for the second shell to end.

## [0.9.0] - 2026-11-23

Summary: Sign-in passes can now gate who connects (with C and desktop-app clients that send them) and a relay stream ends when its pass stops; a log limit keeps a flood of refused clients out of the log; new docs for hosting on the internet (a public compose file), the wire protocol, a client quick start and the exact pass format with shared test vectors.

### Added
- **Docker:** `docker/docker-compose.public.yml`, a compose file for a host who exposes their own server to the internet, and `docs/public-compose.md`, which says why each setting is there and what the file leaves out. It runs as user 10001 with no capabilities, no new privileges, a read-only root, memory, CPU, process and file limits, a health check on `/healthz`, rotated JSON logs, the status page on localhost with a token from an env file, and the relay, discovery and Medius off. A commented block turns on sign-in passes for a host with their own login service.
- **Clients:** a build and install path for the C client and a single-file Python client. `make -C client PREFIX=... install` installs a static `libpsnr.a`, the headers and a `psnr.pc`; `client/CMakeLists.txt` provides `psnr::psnr` and a `find_package(psnr)` config. `client/python/psnr_client.py` (standard library only) covers HELLO, heartbeat, GET_CAPS, rooms, room data and messages, kick and scores, with loopback tests run in CI. The C sources and headers are unchanged. See the [client quick start](docs/sdk.md).
- **Docs and tooling:** the README shows seven status badges (server, relay, sign-in passes, C client, desktop app, LAN discovery, admin API) in the site's colours, each linking to its table in the features list. `tools/badges.py` generates them in `docs/img/badges/` from the status words in `docs/features.tsv` (the weakest row of a component decides), and CI checks them with `--check`. A badge shows only that status word; "available" means merged with a test or a recorded run, not tried with a game.
- **Server:** optional sign-in passes for the relay. With `-pass-key-file`, `-pass-issuer`, `-pass-audience` and `-require-pass relay`, the relay carries streams and datagrams only between players who both hold a short-lived pass (Ed25519, checked offline, valid for at most an hour plus 60 s of clock skew) signed by a login service the host trusts. New request AUTH (0x05), ERROR 10, GET_CAPS bit 7, the `relay_no_pass` drop counter, `-pass-revoked-file` and `-pass-max-conns-per-sub`. Off by default: a server without these settings behaves as before. No login service or client exists yet, and players' names are still unauthenticated. See [Sign-in passes](docs/api.md#sign-in-passes).
- **Server:** optional `-require-pass connect`, with `-pass-max-unauth-conns` (default 64) and `-pass-max-unauth-per-addr` (default 4). A connection becomes a player only when AUTH accepts a pass with the `connect` scope: until then HELLO is only parked (no name reserved, no UDP token, not listed), every request but AUTH, HEARTBEAT and the pass bit of GET_CAPS gets ERROR 10, and the connection is closed 30 s after accept if it has not signed in (HEARTBEAT does not extend this; a frame before AUTH is at most 2055 bytes). HELLO_ACK flag bit 3 hints that a pass is needed; OK to AUTH carries the UDP token in this mode; the connection is closed 60 s after the pass expires unless a refresh AUTH arrived. Off by default: a server without these settings behaves as before. Passes bound to a client key are not built, no login service or client sends AUTH yet, and players' names are still unauthenticated. A client that predates AUTH is refused on purpose under this setting. See [Connect mode](docs/api.md#connect-mode).
- **Docs:** `docs/public-server.md`: recommended settings for a server that the internet can reach. What you take on (no authentication, no flood protection, no TLS, no moderation tool), a table of each relevant setting with a value and a reason, the relay and its unlimited bandwidth, which ports to publish, running as an unprivileged service, what to watch in `/api/stats`, and what to tell players. It says no public instance exists.
- **Clients:** AUTH from the C client and the desktop app's Go client. C: `psnr_auth(c, pass, len, timeout_ms)` sends AUTH (version 1) with an opaque pass of 1 to 2048 bytes and returns 0 or the ERROR code (10 pass refused or needed, 8 name taken, 1 from a server with no pass settings), plus `PSNR_AUTH`, `PSNR_E_PASS`, `PSNR_CAP_PASS_RELAY`, `PSNR_PASS_MAX` and `psnr_pass_hint` (HELLO_ACK flag bit 3). Go: `Conn.Auth`, `ErrPass`, `HelloAck.PassRequired`. An empty or oversize pass is refused before anything is sent; the UDP token in an OK under `-require-pass connect` replaces the HELLO token. The clients never fetch, store, parse, check or log a pass; they send what they are given. No login service exists yet, so nothing but a test key can mint a pass, and the desktop app has no sign-in screen. Tested on Linux against the real server (`TestCClientAuth`, `TestAuth*`). See [Sending a pass from a client](docs/api.md#sending-a-pass-from-a-client).
- **Docs and tests:** the sign-in pass format is written down exactly in `docs/api.md` (text, base64url without padding, the 2048-byte limit, Ed25519 over the text as sent, integer numbers, the eight fields and the ninth name `cnf` that is always refused, the 60 s skew), with a plain statement of what the server does today: key names are matched without regard to case, when a key is repeated the last one wins, and a `null` or missing `iat` is read as 0. Nothing in the server changes. `server/testdata/pass_vectors.jsonl` holds over a hundred passes, valid and invalid, made with a throwaway test-only key, and `TestPassVectors` runs every one against the server's check. `docs/running.md` has a section for hosts that use passes: rotating the key, clocks, where a refusal reason is logged and how to tell that a SIGHUP reload failed.

### Changed
- **Server:** a client that is not a player yet can no longer fill the log with warn lines. Each kind (message and reason) of these is written at most once a second, ending in `skipped_since_last_line=N` for the lines of that kind left out since the previous one, and a kind that stops with lines left out reports them in a `log lines left out` line a second later and at shutdown. The kinds: a connection refused for the per-address, total or not-signed-in limit (these two used `refused_since_last_line` before) or for no valid PROXY header, a HELLO refused for a taken name, and, under `-require-pass connect`, a pass refused and a connection closed for refused passes, for no sign-in in time, for a frame too long before sign-in or for its request rate before sign-in. Without `-require-pass connect` a connection has no sign-in state, so its request-rate close is still always logged and its connect, HELLO and close lines are bounded only by the per-address limit. A disconnect or failed read of a connection that never became a player (HELLO accepted, or AUTH accepted in connect mode) is logged at debug instead of info. Lines about players are unchanged, and no flag, wire message or fail2ban filter changes. The `/api/stats` counters are unchanged too: only the `tcp_refusals` counters (`conns`, `conns_per_addr`, `req_rate`) count refusals, so the other events are counted by the `skipped_since_last_line` numbers. See [Logging](docs/running.md#logging).
- **Docs:** `docs/protocol.md`, a protocol specification: byte layouts for every TCP frame and UDP packet, the connection state machine, the order of checks and the error code each request can return, limits, versioning rules, security notes and the tests that pin each area, with the behavior no test pins marked. `docs/api.md` is corrected where it disagreed with the server (the largest relayed datagram is 65490 bytes; a pass can open the relay for about 62 minutes; the kicker also gets MEMBER_LEFT; HEARTBEAT before HELLO gets ERROR 7; capability bit 7 also needs `-relay`; ROUTE bit 0 follows the `local_ip` a client sends and is sent once, at join; an unknown room is ERROR 5 for every room request but JOIN_ROOM) and gains a link to the specification.
- **Server:** a relay stream that is already open now ends when a pass stops covering it. It is closed at SIGHUP when either player's account is revoked or, where `-require-pass` is set, when the key that signed either pass is removed, and 60 s after either pass expires unless that player's own connection sends a refresh AUTH. A stream is tracked from its offer, so a reload during setup cannot miss it, and it leaves nothing behind when it ends normally.
- **Docs:** the comments in `client/psnr.h` and `client/psnr_app.h` are now Doxygen blocks (`@file`, `@defgroup` groups, `@brief`, `@param`, `@return`, `@note`), and every public declaration has text. The existing behaviour text is moved, not rewritten. Comments only: the preprocessed headers have the same tokens as before. No Doxygen configuration or CI job is added yet.
- **Docs and tooling:** the README banner (`docs/img/banner.png`) has a status strip along the bottom: one cell for each component of the README badges (Server, Relay, Sign-in passes, C client, Desktop app, LAN discovery, Admin API) with its status word in the badge colours. `tools/art/make_art.py` reads the words from `docs/features.tsv` through `tools/badges.py` (the weakest row decides), so the image cannot say more than the list. `tools/art/art.json` pins both files, so `--check` also fails when the strip's source changes without a new render. The name is a little smaller to make room, and the repository address moved to the bottom row. `social.png` and the terminal images are unchanged.
- **Docs:** `docs/README.md`, an index of every page in `docs/` and the app, deploy, docker and lab READMEs, grouped by what you want to do (play and connect, host, develop, operate, maintain, reference). The README's "More" section links to it, and `tools/repo_check.py` now fails when a `docs/*.md` page is not linked from the index.
- **Docs:** the README no longer points to the GitHub wiki.
- **Docs:** the README's first screen now follows the website's look: a centred title and one-line description that says it is unofficial fan work, two badge rows in the site's colours (with the Discord invite badge), and a divider image between sections.
- **Docs:** the README settings table (now 43 flags) and the website's settings list include the two sign-in limit flags for connect mode.
- **Docs:** the README settings table and the website's settings list now include the six sign-in pass flags (`-pass-key-file`, `-pass-issuer`, `-pass-audience`, `-require-pass`, `-pass-revoked-file`, `-pass-max-conns-per-sub`), and the README says 41 flags, not 35. The sign-in pass change had left both stale.
- **Docs:** the "Project Facts" label on the README is wider and larger (shown at 624 pixels, not 420), with sharper edges and more text on each line, and the Purpose column no longer crowds the right edge.
- **Docs and tooling:** the README and `docker/README.md` name v0.8.0 and its container image as the newest (its manifest lists amd64 and arm64 and is readable without a login), and the notes about `re-psn-window` say it is in the app archives from v0.8.0 on. No row of the features list changes its `since` value: the website row stays at `main`, as the site is deployed from `main`, not released.

## [0.8.0] - 2026-11-18

Summary: The app keeps a list of saved servers, can open in a window of its own and explains its words in plain language; the status page is lighter on busy servers; new notes for games that need fast peer-to-peer play.

### Added
- **Docs:** a "Project Facts" label on the README, set out like the label on a medicine box: what the server does, the warnings, directions, and other information. `docs/project-facts.svg` is generated by `tools/project_facts.py` (black on white, no font or outside address; its `--check` is a unit test, so CI runs it) and states the version, so a bump regenerates it.
- **Docs:** a section in `docs/api.md` for titles that run a real-time peer-to-peer session such as rollback netcode: one P2P socket, a room flag and an `external` record to agree on the mode, roles, direct, hole-punched and relayed paths, and what the relay carries (any payload that fits a UDP datagram, 1000 packets a second per source by default). Two server tests (`server/relay_rollback_test.go`) show 60 datagrams a second in each direction and payloads up to 60000 bytes passing through the relay. The server is unchanged.
- **Website:** a Discord badge in the page footer, linking to the re-psn Discord invite and described as unofficial fan work. It is a file stored in the site (`site/discord-badge.svg`), drawn in the site's own palette and generated by `tools/site.py`, so the page still loads nothing from another site.
- **Desktop app:** the Saved servers list can import a list from a file (the file Export list writes). A confirmation shows how many entries will be added and how many skipped; a file that is not a valid list is refused whole; imported entries stay "Not checked" and import contacts no server.
- **Desktop app:** a Saved servers list on the Play screen: add, remove, check one or all (4 at a time, 5 seconds each, after a confirmation), use an entry as the Play target, and export the list. It is a list you keep yourself in `servers.json` (private, at most 64 entries); nothing is contacted until you press a check, no list is fetched from anywhere, and a check never sends the Play status token.
- **Desktop app:** `re-psn-app` opens the app in `re-psn-window` when that program is beside it, and `--browser` opens a browser tab instead; it passes its `ui` flags on to the window, and falls back to the browser when the window ends with an error within 5 seconds. `install.sh --app` and `install.ps1 -App` install `re-psn-window` beside the app and its host when the release has it, replacing and restoring the three files together. Run on Linux; not run on Windows. See `docs/client-ui.md` and `docs/installing.md`.
- **Desktop app:** a native window for the app, `re-psn-window` (a small Tauri program in `app/shell/`): it starts `re-psn-app`, shows its private launch link in a window of its own and stops the app when the window closes. `re-psn-app ui` gets `--exit-with-parent`, which stops the app cleanly when its standard input closes, so a parent program can stop it on any system. The release builds it natively for Linux (x86_64 and arm64) and Windows and puts it in the app archives. Dependencies are pinned in `app/shell/Cargo.lock`. Linux needs WebKitGTK 4.1 installed to run it, Windows the WebView2 runtime. Run on Linux with a virtual display; not run on Windows, and the install scripts do not install it yet. See `docs/client-ui.md`.

### Changed
- **Server:** the status page and `/api/stats` now share one snapshot per second instead of building one for every request. A snapshot takes the lock every game request takes (about 0.2 ms at 1,000 players, 1.2 ms at 5,000), and in a load test four status clients asking flat out cut game throughput by 59%; now the cost to the game is one build a second however often the status address is asked. The numbers can be up to a second old. Embedding the server in tests or other code is unchanged: with no cache set, every request is current.
- **Desktop app:** a "What do these words mean?" section at the bottom of the app explains Play target, game server, status URL, Reachable, saved servers, owned host, Both, the relay on a host and the friend relay in plain words, written from what the app does.
- **Docs and tooling:** `scripts/release-notes.sh` accepts an optional first line `Summary: ...` in a version's CHANGELOG section and prints it first as `**Summary:** ...`, before the pre-release notice, so the start of the release notes (which a chat post shows) says what changed. A Summary with no text, or with no entries under it, is refused. Sections without one print as before.
- **Server status page:** each number at the top now has a one-line caption saying what it counts (for example, "connections total" is every connection accepted since the server started, including closed ones), and a "What do these words mean?" section explains the room, member, leaderboard and host terms. It needs no JavaScript.
- **Docs and tooling:** the README's server status screenshot is retaken (it showed v0.3.0), and five screenshots of the app (first run, Overview, Play, Host, Profile) are added to the README and the client guide. `tools/art/capture-app.sh` retakes them from the real app on loopback with synthetic data; like the status screenshot they are taken by hand and are not part of `make_art.py --check`.
- **Local browser interface:** the page now rewrites a piece of text only when it changes, so a refresh every 4 seconds no longer clears a text selection or makes screen readers announce the status line again (the clock moved to its own silent element), and the Cancel and Continue buttons of the confirm popup close it themselves instead of through a form submission. Checked in Chromium 156 against the real app; not run in Edge, WebView2 or WebKitGTK, and the Edge popup report is still not reproduced.
- **Docs and tooling:** the file list in the release notes (`.github/workflows/release.yml`) says that the `re-psn-app` archives also hold the matching `re-psn-host` server binary and that `install.sh --app` and `install.ps1 -App` install both; before, it described the app archive as one binary. Only the notes text changes: no asset, name or check.
- **Docs and tooling:** the README and `docker/README.md` name v0.7.0 and its container image as the newest (its manifest lists amd64 and arm64 and is readable without a login). No row of the features list changes its `since` value: the website row stays at `main`, as the site is deployed from `main`, not released.

### Fixed
- **Server status page:** the page no longer reloads itself every 5 seconds. Its no-JavaScript refresh tag was removed by the script too late to stop the reload the browser had already scheduled, so even with JavaScript on the whole page reloaded and lost its state; the tag now sits inside `<noscript>`. Checked in Chromium 156 (4 page loads in 18 seconds before, 1 after; with JavaScript off the page still refreshes); not run in other browsers.

## [0.7.0] - 2026-11-15

### Added
- **Desktop app:** an optional local browser interface, opened by default (`tui` and the command-line actions stay). It has Play, Host and Both views and keeps the remote play target apart from local hosting: services start only when asked. It wires catalog approval, game grants for the trophy SDK, encrypted profile backup and restore, and the friend actions to its screens. The browser launch is private and one-use, reopening is authenticated, and a per-settings controller lock allows one controller per settings directory. Stopping the app stops only the host it started; a separately started server keeps running. This is a large change: the embedded screens, the authenticated controller, process ownership on Linux and Windows, the paired packaging and the regression tests belong to one workflow. See `docs/client-ui.md`. Not checked: hosting and the default-browser launch on native Windows, ARM hardware and a live game.
- **Desktop app:** profiles, trophies and friends in the desktop: Profile, Trophies and Friends panes, explicit profile, trophy and friend command-line actions, and host-local companion administration. One desktop session owns its profile store, renews the game grant for its title and cancels social operations when it closes; an expired grant says it needs reissuing. The new native SDK and two-host tests are required in Linux CI and a Windows compile and link check of the SDK is added. See `docs/app-framework.md`.
- **Desktop app:** an app framework (`app/framework`): a bounded, atomically written local profile and trophy store, a portable identity with encrypted backup and restore (AES-GCM, key from a passphrase of at least 12 characters), a loopback broker that gives each game title a scoped, revocable grant, and an opt-in TLS 1.3 social service and client with explicit host admission, per-host registration, consent-based friendships, blocking and host revocation. The C and C++ SDK is `client/psnr_app.h` and `client/psnr_app.c` with an example (`client/examples/app_trophy.c`). The game protocol and the server do not change: game names stay unauthenticated, a trophy report records only when it was received and proves neither an earned achievement nor a PSN account, and live presence, invitations, remote trophy sync and provider verification are not there. `ROADMAP.md` and `SECURITY.md` state the changed scope; see `docs/app-framework-api.md`.
- **Server:** the read-only status page has Play, Host and Both views (a preference kept in the browser; Host grants no permission). Host shows the existing counters and limits, and Both adds the player tables. Appearance controls, keyboard use, narrow layouts and the tables without JavaScript are kept.
- **Docs and tooling:** `CITATION.cff`: citation metadata that GitHub shows as "Cite this repository" (title, maintainer, repository and website, MIT licence, and the upstream psnr project as a reference); the repository layout check allows the file in the root.
- **Docs and tooling:** `BUILDING.md`: a short page that points to where each part is built and tested (the server, the desktop app, the C client, the container image, release archives and the AppImage); the README's document list links it, and the repository layout check allows the file in the root.
- **Docs and tooling:** `KNOWN_ISSUES.md`: what is known not to work or not to have been checked (early software, binaries and scripts not run on every platform, the experimental admin API, the relay off by default and other limits), each with a link to the page that says it in full; the README's document list links it, and the repository layout check allows the file in the root.

### Changed
- **Desktop app:** the app archives now contain the matching `re-psn-host` (the server, under that name) next to `re-psn-app`, and `install.sh` and `install.ps1` install both with `--app` / `-App`. The pair is staged and rolled back if a move fails, but two files are not replaced atomically across a crash: stop the app and its host before updating. An older app archive without `re-psn-host` is refused, and an installed standalone `re-psn` is not touched. The Windows app is built as a windowed program (`-H=windowsgui`).
- **Docs and tooling:** the issue chooser's link to the upstream issues says re-psn began as a fork of psnr, instead of "This is a fork." (`.github/ISSUE_TEMPLATE/config.yml`; the link and its target are unchanged).
- **Docs and tooling:** the README's longest sentences are split (the fork history, the overview, the session steps, the desktop app and build paragraphs, the security list, the roadmap line and the closing paragraph); no fact, link or command changed.
- **Docs and tooling:** `docs/installing.md` starts with "Install, step by step": numbered steps for Linux and for Windows, each with what the script prints, what to do when the folder is not on `PATH`, and how a failure shows. A few of the longest sentences in that page are split; no command, flag or behaviour changed.
- **Docs and tooling:** the wording that called re-psn "a fork" in `CONTRIBUTING.md`, `AGENTS.md`, `NOTICE.md`, `SECURITY.md` and the website now says it began as a fork of psnr and is a repository of its own; the credit to upstream and the licence lines are unchanged. The security page heading "What this fork changes" is now "What re-psn changes".
- **Docs and tooling:** the README's first screen is centred (banner, one-line description, badges) with a links line (Download, Quick start, Features, Install, Configuration, Documentation, Website, Report an issue), and its main sections are separated by horizontal rules. The "About this fork" section is now "About this project": it says re-psn began as a fork of psnr and is now a repository of its own, and the credits keep the upstream work and licence line as before.
- **Docs and tooling:** the README and `docker/README.md` name v0.6.0 and its container image as the newest, and the features list says `since` 0.6.0, not `main`, for four rows that shipped in it (`-no-peer-titles`, the capability report, the C client's connect policy and the experimental admin API).

### Fixed
- **Desktop app:** a protocol request now honors its context while it waits for and uses the connection: acquiring the writer respects cancellation, cancellation is checked before a socket write, and a blocked write is interrupted. A frame interrupted half way closes the connection; cancelling a request that is only queued keeps it open. A request that already completed is not undone.
- **Client:** the whole setup of `psnr_stream_connect` and `psnr_stream_accept` now runs under one monotonic deadline: an interrupted wait is retried with the time left (also for `psnr_connect_timeout`), partial reads and writes during setup are handled, a negative relay timeout still means no limit, and a successful call returns a blocking stream. The setup-deadline, interrupted-connect and native relay-pair tests are required in Linux CI.
- **Server:** replies and pushes to a connection now leave in the order the room changed. Each control connection has one output queue, written outside the room lock, so a join, a leave, a disconnect clean-up and a relay offer can no longer overtake each other. A queue holds at most 2048 frames and 128 KiB; a connection that overflows it or fails to write is closed. The wire format and settings are unchanged.

## [0.6.0] - 2026-11-12

### Added
- **Docs and tooling:** website: the plain pages (index, in action, discuss) are laid out like the undecuple page: under the banner a box of key and value rows with dotted leaders (project, version, features, repository) beside a box of links, double-framed tables with alternate-row shading, and section headings with a block of four greys. The sticky title bar and the framed section legends are gone, and the menu entries are now lower case (`in action`, `discuss`). The terminal view keeps its layout and hides the new block; its buttons (`[F1 help]`, `plain view`, the command chips) and the menu tabs now have a visible outline, as have the four entries of the legend on the "in action" page. The "in action" and "discuss" pages offer a "Main page" link at the top and the bottom and, when the reader came from another page of this site, a "Previous page" button (`site/nav.js`, same origin, nothing stored or sent). The font list is now the undecuple page's (local fonts only, ligatures off), so the two sites look alike on one machine; line spacing stays at 1.5. The change is in `site/style.css`, `tools/site.py`, the new `site/nav.js` and the generated pages; the Content-Security-Policy of every page is unchanged (`nav.js` is a same-origin script).
- **Docs and tooling:** website: the terminal view has a `discuss` command and a "Discuss" menu entry. `discuss` says what the discussion page is and links it (`discuss.html`), the Discussions on GitHub and the issues; like the page, the command loads nothing from another site.
- **Docs and tooling:** website: in the terminal view the name in the header of an answer now ends in `.md` (`about.md`, `features/rooms-basic.md`, `settings/addr.md`), and the newest answer fills the pane, with the line-number gutter's rule running to the bottom, like a file open in a viewer. Styles and file names only; no new command and no change to what an answer says.
- **Docs and tooling:** website: a discussion page (`site/discuss.html`, "Discuss" in the menu): one GitHub Discussions thread (repository `undecuple/me`, category Announcements, term `re-psn`) shown with giscus. Nothing is requested from giscus.app or GitHub until the reader presses "Load the discussion"; `site/discuss.js` then adds the giscus script. This is the only page whose Content-Security-Policy allows another site (`https://giscus.app` for scripts, styles and frames); the other pages keep the strict policy, and a test checks both. The settings of the thread are in `tools/site.py`; no setting of the repository was changed by this.
- **Docs and tooling:** website: the terminal view has an `action` command and an "In action" menu entry. `action` lists the four simulated scenarios; `action direct`, `action punch`, `action relayed` or `action blocked` prints that scenario's numbered steps with the message names, and every answer links to the animated page. The text comes from the same data as `site/action.html`, so nothing is added to the page's data.
- **Docs and tooling:** website: a "see it in action" page (`site/action.html`, linked from the page's menu as "In action"): four simulated scenarios (direct, hole punch, relayed, relay off), each a diagram and numbered steps that name the real messages (`HELLO`, `PROBE`, `PUNCH`, `ROUTE`, `STREAM_CONNECT` and so on). The script is `tools/site_action.py`: documentation addresses only, no live traffic, no script on the page, and a test checks every message name against `docs/api.md`. With script (`site/action.js`, same origin, no library) one scenario shows at a time and a packet moves along the diagram: Play/Pause, Back, Step, Restart, a speed choice, a clickable step list and the keys Space, Right, Left and R; with a reduced-motion setting nothing moves by itself and Step and Back show each step at once.
- **Client:** `psnr_set_connect_policy(fn, user)` (`client/psnr.h`): the host registers one callback that the C client asks before it opens a TCP connection, so a runtime that restricts where a game may connect can refuse it. It is asked for the server connection (once per resolved address, with the host as typed) and for each relay leg; it returns nonzero to allow and 0 to refuse. If every address is refused, `psnr_connect` returns NULL and `psnr_connect_error()` is the new `PSNR_E_POLICY` (1000, set by the client, not sent by a server); a refused relay leg returns -1. No callback, the default, changes nothing. `psnr_discover` and the title's own P2P socket are not covered.
- **Server:** a capability report (#77, item 3): `GET_CAPS` (0x04, no body, after HELLO) is answered with `CAPS` (0x94): `bits u32` and the server version as a blob. The bits say which features the server offers this player: rooms, scores, room codes, peer keys, the UDP probe, the relay and LAN discovery; the probe and relay bits are per title, so a title in `-no-peer-titles` sees them clear. A server before this answers `GET_CAPS` with error 1. The C client has `PSNR_GET_CAPS`, `PSNR_CAPS`, the `PSNR_CAP_*` bits and `psnr_caps_parse`. See `docs/api.md`, "Capabilities".
- **Deploy:** `docker/docker-compose.yml` and `docker/docker-compose.host.yml` now run the container as user 10001 with all capabilities dropped, `no-new-privileges` and a read-only root filesystem with a 16 MB tmpfs on `/tmp`, the lines `docker-compose.test.yml` already had. A log file (`RE_PSN_LOG_FILE`) inside the container needs a volume, and a listen port below 1024 cannot be bound. Memory, CPU and process limits stay in the test file only.
- **Deploy:** `deploy/re-psn.service` sets `LimitNOFILE=16384`, so a server at the default `-max-conns` (4096, a relayed stream counting two sockets) stays under the file-descriptor limit. `scripts/check-deploy.sh` checks the line. An install that copied the unit earlier keeps its old limit until the file is copied again.
- **Network:** `-relay-idle` (`RE_PSN_RELAY_IDLE`, default 600 seconds; 0 for never) closes a relay TCP stream that has carried no bytes in either direction for that long, and a write to a stream leg that the peer does not read is dropped after 30 seconds. Before, a relay stream cleared its deadlines and stayed open as long as both legs did, so idle or stalled streams held connections (now counted by `-max-conns`) indefinitely. A stream that keeps moving bytes is not limited in time or size.
- **Docs and tooling:** `docs/integrating.md` has a "Mapping the NP calls" section: suggested NP call families to re-psn message tables, a list of what the protocol does not cover (world lists included), and a recommended NP error category for each protocol error code. It is suggested, not tested in a title, and cites sections instead of line numbers.
- **Server:** `-max-conns` (`RE_PSN_MAX_CONNS`, default 4096; 0 for no limit) caps the open TCP connections in total, players and relay legs together. Until now only `-max-conns-per-addr` (32) bounded them, so many addresses could open connections until the process ran out of file descriptors. A connection over the cap is closed without an answer, counted in `/api/stats` (`limits.max_conns`, `tcp_refusals.conns`) and in the admin state, and logged at warn level at most once a second. A server that really holds more than 4096 players at once needs a higher value (and a file-descriptor limit above it).
- **Server:** `-no-peer-titles` (`RE_PSN_NO_PEER_TITLES`, off by default): a comma-separated list of communication IDs (1 to 12 printable ASCII bytes each; anything else stops startup) of titles that use no peer traffic. For a player of a listed title the server answers no UDP probe and records no UDP endpoint, drops relay datagrams from or to the player (counted under `relay_disabled`), answers a relay stream with the "no relay" error (9), pushes no relay route even with `-relay-force`, and clears the relay flag (bit 0) in HELLO_ACK. Rooms, scores and every other title on the same server are unaffected. One list turns off the probe and the relay together; LAN discovery is not covered. See `docs/running.md` and `docs/side-service.md`.
- **Server:** Experimental, read-only admin API, off by default: `-admin ADDR` (`RE_PSN_ADMIN`) opens a second listener with one route, `GET /admin/v1/state`, for a read token kept in a file (`-admin-read-token-file`; at least 32 characters, mode 0600, read again on SIGHUP). An address that is not loopback needs `-admin-tls-cert` and `-admin-tls-key` (TLS 1.2 or newer). The state is aggregate only (version, uptime, relay, limits, refusal counts, the ban count, which is 0 for now): no address, player or token. A wrong or missing token gets one identical 401 after a growing, capped delay and one log line that carries only the socket's remote address, at most 8 of the 32 connections go to one source, an `Origin` header, or a name in `Host` over plain HTTP, is refused. There are no actions yet, and the status page and `/api/stats` are unchanged. See docs/admin-api.md.
- **Server:** Medius compatibility switch, off by default: `-medius` (`RE_PSN_MEDIUS`), `-medius-port` (default 10071) and `-medius-addr` (default `127.0.0.1`; a loopback, private or link-local address, or `0.0.0.0`/`::` in a container). **No Medius protocol is implemented**: with the switch on, the server opens that port and closes every connection to it without reading or writing, and says so in a start-up warning. A port or address other than the defaults is refused without the switch. Commented examples in both Docker compose files, `deploy/re-psn.env.example` and `docs/running.md`.
- **Client:** constants for `PEER_AUTH`, `SET_ROOM_ACCESS`, `JOIN_BY_CODE`, `GET_ROOM_ACCESS`, `ROOM_ACCESS` and `PEER_KEY`, and
  bounds-checked decoders for ROOM_JOINED, member entries, ROOM_LIST and RANKING (`psnr_room_joined_parse` and friends).
- **Client:** `psnr_connect_timeout(...)` (`client/psnr.h`): `psnr_connect` with a time limit. The TCP connect is non-blocking and the wait for HELLO_ACK is bounded, both by one `timeout_ms` budget; a stalled server gives NULL instead of blocking the caller. DNS is still blocking and not covered. `psnr_connect` is unchanged.
- **Client:** `psnr_dead_reason(c)` and `psnr_last_os_error(c)`: why the C client's connection was lost (peer closed, I/O error, out of memory, send timeout) and the OS error at that point. The first failure is kept.
- **Client:** `PSNR_SEND_TIMEOUT_MS` (5000, overridable before including `psnr.h`): the most time one write may wait for the socket to accept data, in total.
- **Docs and tooling:** CI compiles the C client (`client/psnr.c`, `client/examples/minimal.c`) with MSVC on Windows and does not run it there; the build instructions in `docs/integrating.md` give the MSVC command.

### Fixed
- **Server:** wrong or malformed invite codes are now also counted by address, so opening a new connection no longer starts the count again: 20 misses in 60 seconds from one address (an IPv6 /64 counts as one) close the connection, besides the existing 5 per connection. The higher limit allows for players sharing a router.
- **Server:** a player's connection no longer reads its title without the server lock while a new connection from the same address takes over its name. The race detector flagged the unlocked read; the takeover itself is unchanged.
- **Server:** a connection that sends a frame header declaring a long payload and then stops no longer costs the server the declared size (up to 64 KB). The payload buffer starts at 2 KB and grows with the bytes that arrive, so memory held by idle half-sent frames is bounded by what was sent.
- **Server:** a relay stream whose accepting side arrived just as the connecting side's 10 second wait ended no longer leaves the accepting connection open. The accepting leg is now used if it had already claimed the stream, and the connection is closed otherwise; before, the accepting player could be told the stream was ready while the connecting player was told it was not.
- **Server:** the in-memory score store now keeps boards for at most 1000 titles, next to its existing 1000 boards per title and 10000 players per board. A RECORD_SCORE that would start a board for a 1001st title gets ERROR 6 and is not kept; titles that already have boards, and players already on a board, are unaffected. Before, the number of titles was not limited. The limit is fixed, not a flag. See `docs/api.md`, Leaderboards.
- **Server:** `-max-conns-per-addr` now counts an IPv6 address as its /64 (an IPv4-mapped address as the IPv4 address), as the UDP limit and the admin failure delay already did. Before, it counted each exact IPv6 address, so connections from different addresses of one network each had a full allowance. The address a player is known by (rooms, peers, logs) is unchanged. Players behind one IPv6 /64, such as one LAN, now share the limit, as players behind one IPv4 address always did; raise `-max-conns-per-addr` if that is too tight.
- **Server:** the `-http` status page now closes a connection that does not finish its request header within 5 seconds, its request within 10 seconds, does not read its answer within 10 seconds, or sits idle for 30 seconds. Before, the status server had no such limits.
- **Server:** `SET_ROOM_DATA` no longer lets the owner make the room's own join reply too big for one packet: a write to the external or internal blob that would is refused with error 6 and changes nothing, so a member who asks for the room again always gets an answer. Before, such a write was accepted and later joins and re-joins were refused.
- **Server:** A search no longer disconnects the player when the rooms' data is large: the reply lists only as many rooms as fit in one packet, and the player pages on from there.
- **Server:** A player whose connection stops reading no longer freezes the other players in its room: the server drops it after 10 seconds of a stuck write (`writeTimeout`), so its room mates' requests get their replies and the stuck player is removed from the room.
- **Server:** A second HELLO on one connection gets error 1 and changes nothing, and a name is held by the player's full IPv6 address: before, all IPv6 players shared one address, so any of them could take another's name.
- **Server:** A room whose members' data, with the room's blobs, would make its join reply too big for one packet no longer breaks the joiner: JOIN_ROOM and JOIN_BY_CODE answer error 6 and the joiner is not added, instead of the connection being closed after the other members were told of it.
- **Server:** a player with no IPv4 address (an IPv6 connection) is no longer treated as being on the same network as every other such player. Before, two IPv6 players both had the address 0.0.0.0, so each was handed the other's TCP-derived address instead of its probed UDP endpoint, and a relay stream between them was never chosen. Now they are never on one network, so the probed endpoint is announced and, with `-relay`, the relay can be chosen for them. This only shows when such a player has a recorded UDP probe, which needs an IPv4 UDP source and `-udp-any-source`, since a probe from an address other than the TCP one is otherwise ignored.
- **Server:** A score server no longer slows down or grows without bound under many boards: the memory store keeps at most 1000 boards per title and 10000 players per board, and a score that would pass either gets ERROR 6 (an existing player can still improve their score). Ranks are read from a sorted list instead of sorting the board on every request, and a GET_RANKING_BY_ID with more than 100 ids is refused before its ids are read.
- **Client:** The C client has `psnr_relay_unwrap_from`, which accepts a relayed datagram only from the server's UDP address. A title that
  reads relayed datagrams with `psnr_relay_unwrap` can be sent a forged sender by any room member; `psnr_relay_unwrap` is kept
  unchanged for compatibility and documented as not checking the source.
- **Docs and tooling:** a comment in `server/rooms.go` that pointed at the missing `docs/room-codes.md` now names the section of `docs/api.md` that holds the content; SECURITY.md states that players behind one address can take over each other's names, and the docs say that `-max-req-rate` does not bound the in-memory score store (which has its own fixed limits per title and board), and that peer keys give no replay protection on their own.
- **Client:** the receive path checks its allocations (a failure now ends the connection instead of dereferencing NULL), a reply
  frame too short to hold its request id is dropped instead of being delivered as a push, and `psnr_connect` refuses a
  `comm_id` over 12 or an `online_id` over 16 bytes instead of cutting it.
- **Client:** in the desktop app, `r` (refresh) on Rooms, Leaderboards and Server does nothing while a fetch is running and for one second after its answer. Every fetch opens a new game connection to the server and says HELLO under a throwaway name, so holding or repeating `r` used to open one connection per press and inflate the server's connection counts. A second refresh right after an answer needs a second press.

### Changed
- **Docs and tooling:** the NAT lab's player (`lab/natcheck.c`) unwraps relayed datagrams with `psnr_relay_unwrap_from` and the source address `recvfrom` reported, instead of `psnr_relay_unwrap`, which does not check the source and which `client/psnr.h` says titles should not use on the P2P socket. The lab's `symmetric` scenario is the one that sends pings through the relay.
- **Docs and tooling:** `docs/releasing.md` no longer says the ten-asset release and the first run of the app-archive upload and `release-check.yml` are still to come: v0.5.0 is that release, and both ran on it and passed. The Windows and arm64 app binaries are still listed as not run.
- **Docs and tooling:** `scripts/bump-version.sh` now also sets the `var version` default of the desktop app (`app/cmd/re-psn-app/main.go`), and `TestVersionAgrees` checks it against `VERSION`; before, a bump left the app's source default at the old number. Release builds set the app version with `-ldflags` and were not affected.
- **Docs and tooling:** the website, the README images, the favicon, the README badges, the desktop app's dark colours and the status page's dark colours now follow the colours of https://undecuple.github.io/me/ (`docs/art/palette.json`); the website has one dark theme (the System/Light/Dark switch and the `theme` command are gone) and a pixel-letter banner in a double frame above the title bar. The light colours of the app and the status page are unchanged. The colours credit guts.nvim through that page; guts.nvim has no licence file, so NOTICE.md names it as the source and states no licence. `docs/img/social.png` must be uploaded to the repository settings by hand to change the social preview. The banner reads "re:psn" in pixel letters and sits at the top of the page, above the terminal view; on screens at least 1400 px wide a tall copy of it stands at the left edge instead.
- **Docs and tooling:** the features list says `since` 0.5.0, not `main`, for the twelve rows that shipped in v0.5.0 (LAN discovery in the server, the C client and the app, game names, verified player counts, server state and reported latency in the status page, `-relay-force`, peer keys, `-lan-public-addr`, the app Server tab and the app archives), and `docs/releasing.md` has the step that sets this column at each release.
- **Docs and tooling:** the README settings table now lists all 35 flags (it lacked `-admin`, `-admin-read-token-file`, `-admin-tls-cert`, `-admin-tls-key`, `-discover`, `-name`, `-lan-public-addr`, `-medius`, `-medius-port` and `-medius-addr`, and said 21), and the Flags table in `docs/running.md` lists `-max-player-rooms`, `-max-conns`, `-max-conns-per-addr` and `-max-req-rate`.
- **Docs and tooling:** `docs/side-service.md` says re-psn offers none of the platform social services (sign-in ticket, friends, presence, block list, recent players, messages, lookup by online ID, account region and age) and that a title with its own server answers them locally; the planned friends, presence and invites feature is not built.
- **Docs and tooling:** README no longer says the desktop app has no release binary: from v0.5.0 a release carries the app archives (the "Release archives" section already said so).
- **Docs and tooling:** README and ROADMAP no longer call ps3recomp#200 a draft: GitHub shows it merged into ps3recomp's `master` on 2026-10-07.
- **Client:** The C client's writes give up after `PSNR_SEND_TIMEOUT_MS` in total instead of waiting without a limit. The connection is then dead with `PSNR_DEAD_SEND_TIMEOUT`, as a failed write already was.

## [0.5.0] - 2026-11-11

### Added
- The desktop app's Status screen has a read-only Server tab when a status URL is set: version, uptime, relay on or off, the limits in
  force (0 shown as none), TCP refusals and UDP drop counters, and the payload the relay has carried with a bytes-per-second rate
  between two refreshes (not network bandwidth). A counter going down is shown as a server restart. A server that omits the fields
  shows each as not reported, never as 0. It changes nothing on the server.
- The release build also makes three archives of the desktop app, `re-psn-app-vX.Y.Z-linux-amd64.tar.gz`, `-linux-arm64.tar.gz` and
  `-windows-amd64.zip`, each with the static `re-psn-app` binary (no cgo, version set from the tag), `LICENSE`, `NOTICE.md` and the
  app's README, and listed in `SHA256SUMS`. A release now has ten assets; `scripts/check-release.sh --assets`, both release workflows
  and their tests expect them (v0.4.0, with seven, is still accepted by the release check). The install scripts do not install the app unless asked (see below).
- `install.sh --app` and `install.ps1 -App` install the desktop app (`re-psn-app`) from a release instead of the server, with the same checksum check, no sudo and no profile edits. They need a release that has the app archives (after v0.4.0) and say so when the download is missing. Without the flag the scripts behave as before.
- `-lan-public-addr IP` (`RE_PSN_LAN_PUBLIC_ADDR`, off by default, IPv4): when a player connected from a private, carrier-grade NAT or
  link-local address, players on public addresses are given IP and that player's P2P port instead of the unreachable LAN address
  (the host must forward that port). Players on private addresses and players with public addresses are unaffected.
- LAN discovery on the server, opt-in: `-discover` (`RE_PSN_DISCOVER`, off by default) answers a 64-byte DISCOVER sent to the game UDP
  port with a 52-byte DISCOVER_REPLY (TCP and UDP ports, relay flag, player count, name, version), only to private, carrier-grade NAT,
  link-local or loopback senders, under the existing UDP rate limit. `-name` (`RE_PSN_NAME`, at most 24 printable ASCII bytes) sets the
  name shown. `/api/stats` `udp_drops` gains `discover_refused`. With the flag off the server behaves as before. No client helper yet.
- The C client can find servers on the local network: `psnr_discover(port, timeout_ms, out, max)` (`client/psnr.h`) broadcasts one UDP request from its own temporary socket (never a title socket) and returns each server that answers. Only servers started with discovery on reply; it does not cross subnets or client-isolated Wi-Fi, so keep a manual host:port path. On Windows it broadcasts to 255.255.255.255 only; elsewhere it also tries each IPv4 interface's directed broadcast.
- `/api/stats` reports the server's version, whether the relay is on, the payload the relay has carried, the limits in force and
  how many TCP connections were refused (too many from one address, request rate). Aggregate only; same access rules as the rest
  of `/api/stats`. Older servers omit the fields.
- HEARTBEAT may carry the player's own last round trip (`rtt_ms`, 2 bytes). The server shows it next to each member on the status
  page and in `/api/stats` as reported by the player, unverified and for display only; a HEARTBEAT without it, and older servers,
  behave as before. The C client sends it once a title opts in with `psnr_report_rtt(c, 1)` (recommended; off by default), from the
  round trips of its own calls (`psnr_rtt_ms`, `psnr_heartbeat`). The app's Go client does the same with `Conn.ReportRTT(true)`.
- `/api/stats` and the status page count verified players: each public room has `verified` (members whose UDP probe the server
  has accepted on this connection) and the top level has `verified_players`. The page shows "(N verified)" after a room's
  member count when N is above zero. The protocol is unchanged.
- `client/psnr.h` now says what the C client touches: only the sockets it makes itself (the server connection and relay stream connections, which the caller owns), never the title's; connecting and disconnecting are explicit and nothing reconnects by itself; the process-wide effects (`WSAStartup` on Windows, one global connect-error value, plain `send()` so a closed connection can raise `SIGPIPE`, IPv4 only). A comment only; no code changes.
- A test checks that no secret reaches the log: it drives a session at debug level, in both log formats, and looks for each player's UDP token, a room's invite code (right and wrong), a peer key and the status token (right and wrong). The server's behaviour is unchanged.
- Peer keys, for players who connect directly: a client may send PEER_AUTH (0x03, after HELLO, when HELLO_ACK's flag bit 2 says the server issues keys), and then each pair of members who both asked gets one new random 16-byte key from the server in a PEER_KEY push (0xA8) when they share a room. It is the groundwork for tagging packets between peers; no client uses it yet. A client that does not ask is unaffected, and the keys are not confidential on the wire (they travel over the plain TCP connection). HELLO_ACK's flags gain bit 2.
- `-relay-force` (`RE_PSN_RELAY_FORCE`, off by default, needs `-relay`): every stream goes through the relay, even between players
  who could connect directly, so the relay can be tested from one network. The server logs a warning at start and refuses to
  start with it and without `-relay`. It sets the existing ROUTE flag, so clients need no change; datagrams (UDP RELAY) are not
  forced. For testing only: it uses the host's bandwidth.
- The desktop app can find servers on the local network: Find on LAN (`f` in Settings, Ctrl+F while typing the server, also on the
  first start) broadcasts one 64-byte UDP datagram (`PSNR`, type 0x04, a random nonce) from a temporary socket, lists the replies
  (name, address:port, players, relay, version) and puts the chosen address in the server field; typing `host:port` still works.
  The Go client package has `Discover` for it. A server answers only when it was started with `-discover`, and only inside its own subnet; otherwise the list says none found.

### Added
- The status page and `/api/stats` show known games by name: rooms and leaderboards carry a `label` such as
  `[Killzone 3 (BCUS98234, BCES01007)]`, with `game` and `serials` fields, and are sorted by it. A game the table does not
  know keeps its communication ID. The table is embedded in the server (four games so far), never fetched, and the
  `title` field is unchanged. The protocol is unchanged.

### Fixed
- `deploy/re-psn.env.example` now lists `RE_PSN_DISCOVER`, `RE_PSN_NAME` and `RE_PSN_LAN_PUBLIC_ADDR`, and the old names of those and of `-relay-force`, so `scripts/check-deploy.sh` (run by the release build) passes again. A test now runs that check, so a flag added without its example line fails in CI.
- The start log line for LAN discovery ("lan discovery on") no longer shows the server name quoted twice; the name is logged as a plain
  attribute, quoted once by the log format. A test checks it in text and JSON.
- The advice for the UDP PROBE (`client/psnr.h`, `docs/api.md`) is now concrete: send one about every 15 seconds while the title is
  online, from its own P2P socket, because some home gateways drop an idle UDP mapping after 30 seconds. Comments and docs only.
- `re-psn -h` no longer prints the status token. The `-http-token` default was read from `RE_PSN_HTTP_TOKEN` (or the old
  `PSNR_HTTP_TOKEN`), so the usage text showed it, and a pasted `-h` or a CI log could leak it. The flag's own default is now
  empty, as for `-db`, and the variable is read after the command line is parsed. The token is still taken from either
  variable or the flag, the flag still wins, and nothing else about the status page changes. If you ever ran `-h` with the
  token set and kept the output, rotate the token.

## [0.4.0] - 2026-11-09

### Added
- Optional fail2ban instructions and a disabled journal jail/filter for refused HTTP status tokens, with offline
  synthetic log checks. Live host bans are unverified; the example leaves game TCP/UDP outside its scope.
- A recomp developer integration guide with pinned runtime sources, callback/lifecycle and peer-transport guidance.
  A minimal C HELLO/search example runs in the required native-client check; C API comments now clarify blocking
  writes, diagnostic state and reply-wait timeout limits without changing implementation or the wire protocol.
- Native optional HTTP status in the shared Windows/Linux terminal app: server totals, public-room members/age and
  leaderboard summaries, using a local Bearer-token file. Requests and displayed data are bounded, redirects/proxies
  are disabled and failures fall back to the game protocol. Initial refresh and changed-source sequencing are corrected.
- Linux desktop startup for the shared terminal app: open an installed terminal when no TTY is attached, with literal
  arguments and a recursion guard. A desktop entry and the site's favicon artwork are provided as installation inputs;
  no release assets are added, and the Windows build retains its normal console behavior.
- Bounded per-source UDP admission (per IPv4 address, per IPv6 /64) with `-max-udp-rate` / `RE_PSN_MAX_UDP_RATE` (default 1000 packets/second,
  same-size burst; 0 disables it), shared by probes and relay datagrams. Aggregate `udp_drops` counters in the
  opt-in `/api/stats` identify refusal reasons without per-packet logging or source labels. Relay byte/stream budgets
  remain planned; the packet format and token checks are unchanged.
- `/healthz` on the opt-in status listener, protected by the existing HTTP token. It reports game TCP/UDP readiness
  without player data. Shutdown marks the server unready and closes accepted client/relay sockets with bounded cleanup;
  restart behavior and supervisor settings are documented in `docs/restarts.md`.
- A stock Caddy 2 example for the HTTP status page, included with the deployment examples. It defaults to loopback;
  game TCP and UDP stay direct. The example has not been run or validated with Caddy.
- The opt-in server status page now matches the website and terminal app's gruvbox-material palette and monospace
  framing, with Overview/Rooms/Leaderboards tabs, System/Light/Dark, text size, spacing and contrast-checked custom colours.
  Appearance is local to each browser. Live refresh can be paused and retains the last snapshot on failure; without
  JavaScript both tables remain visible and reload as before. The status token is unchanged; the fields of `/api/stats`
  are unchanged by this page (the `udp_drops` counters are a separate addition).
  Embedded assets normalize line endings before rendering and CSP hashing. Polling preserves full 64-bit score and
  identifier values without changing their JSON types on the server.
- An offline repository check for tracked root/top-level layout, local Markdown links and anchors, and static
  workflow/Dependabot input paths. Run `python3 tools/repo_check.py`; CI runs it with the documentation checks.
- A focused loopback check: `python3 tools/loopback.py` runs the existing native C-client and Go app-client conformance
  tests against temporary loopback servers. Required skips and timeouts fail; `--race` is optional. See `docs/testing.md`.
- Numbered file-style output in the website's terminal view: a header, frame, line-number gutter, syntax-style colours
  and wrapped continuation rows with an empty gutter. Headers and numbers are excluded from text selection. See
  `docs/website.md` for controls and browser-test instructions.
- Optional install scripts: `scripts/install.sh` (POSIX sh; Linux amd64 and arm64) and `scripts/install.ps1` (Windows amd64;
  written for PowerShell 5.1 and 7, tested on 7 only) install the server for the current user from a GitHub release, the newest one (pre-releases included)
  or a pinned `--version` / `-Version`. They check the download against `SHA256SUMS` and stop before installing anything on a
  mismatch or a missing line, need no sudo or administrator rights, edit no shell profile, and change the user PATH only with
  `-AddToPath` on Windows. macOS is refused (there are no macOS builds). `--dry-run` / `-DryRun` downloads nothing. Tested
  with `scripts/test-install.sh` and `scripts/test-install.ps1` against a fake release. See `docs/installing.md`.
- `.github/FUNDING.yml`, which gives the repository a sponsor link (Ko-fi).
- Tests for room kick behavior, contributed by Tzeentchnet.

### Changed
- The website's pager trial is removed: the `pager` command, its keys, buttons and status bar, and the saved pager
  setting are gone, and long output is shown in full in the scrolling output pane. Numbered file output is unchanged.
- The README install section recommends the release archives and shows an optional quick install: the installer is
  fetched from a pinned revision of the repository, its hash is checked, and it is read before it is run.
- The release carries seven assets: the three archives, the AppImage, `SHA256SUMS`, and the two install scripts as
  `install.sh` and `install.ps1`, byte for byte the tagged `scripts/` files, with their checksums in `SHA256SUMS`. Check one
  with `sha256sum -c SHA256SUMS --ignore-missing` before reading and running it. `scripts/check-release.sh --assets` checks a
  build holds exactly the seven, and `release-check` compares the published scripts with the tag.

## [0.3.0] - 2026-11-06

### Changed
- The website starts in the plain view on a phone (narrow screens); the `terminal view` button switches the interface on, and nothing is stored.
- The website's interface on a phone: the version no longer wraps one letter per line in the title bar, and the menu is a row of tabs that scrolls sideways with the page content shown under it, instead of a full-screen list that hid the content.
- Credits: README, NOTICE.md and the website name undecuple as the maintainer of re-psn and author of the changes since the fork, and LICENSE
  keeps upstream's copyright line with a second line for the fork's changes.
- The status page and `/api/stats` are off unless `-http` / `RE_PSN_HTTP` names an address; they used to listen on
  `127.0.0.1:36101` by default. To keep the old behaviour, set `RE_PSN_HTTP=127.0.0.1:36101` (or `-http 127.0.0.1:36101`).
  `-http-token` and the warning for a page reachable beyond localhost without a token are unchanged.
- The release carries one `SHA256SUMS` instead of a `.sha256` file per download: five assets instead of nine.
  Check a download with `sha256sum -c SHA256SUMS --ignore-missing`.
- A shorter README: its long reference parts fold into dropdowns, and a short list linking to `docs/features.md` replaces the features table.
- The container image moves from Alpine 3.20 (end of life) to Alpine 3.24 and Go 1.26, both bases pinned by digest, and the server
  runs as the non-root user 10001. Tested with Podman and in the NAT lab on CI.

### Added
- `re-psn-app` starts a terminal UI when run with no arguments, built on Bubble Tea v2.1.1 and Lip Gloss v2.0.6 (MIT; the app module's
  first dependencies, pinned in `app/go.mod` and `app/go.sum`; the server module still has none). On first start it asks whether
  this machine plays, hosts or both, then for the online ID and the server, and saves `re-psn.ini`. The home screen has a menu
  (Overview, Rooms, Leaderboards, Settings, Help) beside the content, or one at a time under 70 columns. Rooms and Leaderboards
  are the tabs of a Status screen filled over the game protocol only (HELLO, SEARCH_ROOMS, GET_RANKING for a typed board id);
  the server's version, uptime and connection counts read "not available over the protocol". Settings edits mode, name, server,
  status URL and theme (`[app] theme`, new) and saves with mode 0600. Dark by default, `t` for light, in the website's colours;
  `NO_COLOR` turns colour off. Without a terminal, or with `--no-tui`, it prints one line and exits 2. See `app/README.md`.
- Website: autocomplete in the terminal interface. While you type, the command line shows the rest of the best match dimmed and a list of up to eight matches (command names, `--status` and its values, feature ids, setting names, `theme` values) with a one-line description each. Tab or Right arrow takes the match, Up and Down choose from the list, Enter takes a chosen item, Esc closes the list, and a click or tap takes an item. The input is an ARIA combobox and the list a listbox, with a polite count of the suggestions. Nothing new is requested or stored.
- Website: a visible System / Light / Dark switch in the page header and in the terminal interface (without script it is hidden and the page follows the system), kept in step with the `theme` command and remembered in the browser; and colour from the whole gruvbox-material palette for headings, status tags, command names, the prompt, flags, ids, links and the bars. Every text colour is checked at 4.5:1 or more against its background in both modes; where an accent is too faint as text on the light page it is a border or an underline and the text keeps a passing colour.
- `site/`, the project website: `tools/site.py` generates `site/index.html` and `site/data.json` from `docs/features.tsv`, `VERSION`, the README settings table
  and this file (`--check` compares the committed files and the colour tokens of `site/style.css` with the sources), and `site/style.css` is hand-written in the
  gruvbox-material palette, dark by default and light with the system. No script and no third-party loads (a CSP says so). `.github/workflows/pages.yml`
  deploys `site/` to GitHub Pages on a push to main that touches it, or by hand; the deploy job runs only when the repository variable `PAGES_ENABLED` is `true`.
- `site/terminal.js`, the terminal-style interface of the project website: a menu, a content pane and a command line (`features [--status S] [id]`, `roadmap`, `settings [name]`,
  `install`, `connect`, `version`, `changelog`, `about`, `credits`, `licence`, `docs`, `links`, `theme`, `clear`, `history`, `--help`), Tab completion, history, a dark and a light theme,
  and, on a phone, a row of scrolling tabs over the content with tappable command chips. The page still works without script and a `plain view` link switches the interface off. The only request is for `data.json`
  on the same site (the content security policy allows scripts and requests from this site only). The section bar now stays in view while scrolling, there is a Top link, a real
  page heading and a favicon. Tested with `node --test tools/terminal.test.js`.
- `app/`, the start of the desktop app, as a Go module of its own: a client
  for the TCP protocol (HELLO, heartbeat, rooms, leaderboards, and the MEMBER_JOINED, MEMBER_LEFT and ROUTE pushes) with a
  conformance test against the real server, a reader and writer for the per-user settings file `re-psn.ini`, and
  `re-psn-app check HOST:PORT` and `re-psn-app version`, next to the terminal UI described above. See `app/README.md`.
- `docker/docker-compose.test.yml`: an opt-in hardened host-network compose file for a shared test host (non-root, no capabilities,
  read-only filesystem, resource limits). It refuses to start without an explicit `RE_PSN_BIND` address.
- `.github/workflows/container.yml`: builds the image for linux/amd64 and linux/arm64 and, when a release is published, pushes it to
  `ghcr.io/undecuple/re-psn` (tags `X.Y.Z`, plus `X.Y` and `latest` for a release that is not a pre-release). A manual run builds and
  pushes nothing unless asked. The first image, `0.2.0`, was pushed by a manual run (amd64 and arm64, unsigned); the arm64 image was not run.
- `-replace` (`RE_PSN_REPLACE`): when the game port is held by an earlier re-psn of the same user, the server sends it SIGTERM,
  waits up to 10 s for the port and starts in its place (Linux only). It finds the earlier instance through a pidfile in
  `$XDG_RUNTIME_DIR/re-psn/` and signals it only if the pid, owner, start time and program name all check out. The server now
  stops cleanly on SIGINT or SIGTERM, and without `-replace` a busy port names the earlier re-psn holding it. See `docs/running.md`.

## [0.2.0] - 2026-11-06

### Added
- A Linux x86_64 AppImage of the server in the release, `re-psn-vX.Y.Z-x86_64.AppImage`, beside the archives: the same binary and
  examples as one runnable file, built by `scripts/build-appimage.sh` with appimagetool 1.9.1 and the type-2 runtime 20251108
  (both downloaded by the release workflow and checked against pinned SHA-256 hashes), smoke-tested in the workflow, listed in
  `SHA256SUMS`. Unsigned; needs FUSE or `--appimage-extract-and-run`. See `docs/releasing.md`.
- `docs/img/social.png` (1280x640), drawn by the art generator for the repository's social preview. It is uploaded by hand in the
  repository settings and no page uses it.
- `tools/art/make_art.py` draws the README banner and terminal images (`docs/img/`) in the gruvbox-material palette
  (`docs/art/palette.json`) with JetBrains Mono pinned by SHA-256. Terminal images come only from transcripts of real runs
  (`docs/art/transcripts/`, recorded by `tools/art/capture.sh`). CI renders them again and fails on any byte that differs.
- `AGENTS.md`: the commands, layout and rules for AI coding agents working in the repository.
- A `VERSION` file with a test that the code, this file and the README agree on it, `scripts/bump-version.sh` (one bump, every place,
  `--dry-run` shows the diff), `scripts/release-notes.sh` (notes from this file) and
  `scripts/check-release.sh`, run by `scripts/release-build.sh`. See `docs/releasing.md`.
- Scores go through a storage interface, and `-db` / `-db-file` (`RE_PSN_DB`, `RE_PSN_DB_FILE`) pick the backend. Only `off` (the default)
  and `memory` exist, so scores are still kept in memory; database settings stop the server at start, and the setting is never printed.
- `docs/connecting.md`: the ways players reach a server (LAN, port forwarding, a public server with `-relay`, Tailscale, ZeroTier, a
  reverse proxy), with diagrams and links to the overlays' documentation. re-psn has not been run over Tailscale or ZeroTier.
- A features list: `docs/features.tsv` holds one row per feature with its status and evidence, and `tools/features.py` generates
  `docs/features.md` from it. CI runs `python3 tools/features.py --check`, which fails on a stale page, a malformed row, or
  evidence that does not exist.
- Release archives include an `examples/` folder: `re-psn.env.example` with every setting, a systemd unit, and Traefik, nginx and HAProxy
  configs that pass the real client address. `scripts/check-deploy.sh` checks the env file against the server's flags and runs in
  `scripts/release-build.sh`. Only the Traefik config has been run.
- Reverse proxy support: `-trusted-proxies` and `-proxy-protocol` (PROXY protocol v1/v2 on the game TCP port), and forwarded
  headers for the status page log, both off by default. The real client address then counts for `-max-conns-per-addr`, the
  name take-over rule, `public_ip` and the log. UDP is not proxied. See `docs/running.md`.
- Every flag can be set as a `PSNR_<FLAG>` environment variable (a flag wins), and `-tcp-addr` / `-udp-addr` give the two
  game sockets their own addresses or ports. A bad value stops the server at start. See `docs/running.md`.
- Invite-only rooms (protocol 0.4): `SET_ROOM_ACCESS`, `JOIN_BY_CODE` and `GET_ROOM_ACCESS` give a room an 8-character code and take it
  out of search and the status page (which counts "unlisted rooms"). Wrong codes are rate-limited. HELLO_ACK flags bit 1 says the server
  has them. See `docs/api.md`.
- Logging with levels: `-log-level` (debug, info, warn, error), `-log-format` (text or json) and `-log-file`. Every refusal
  (connection or request limit, name taken, status page token) is now logged at warn level; `-v` is the same as
  `-log-level debug`. Tokens and query strings are never logged. See `docs/running.md`.
- One player per name on a server, compared case-insensitively. A HELLO with a
  name someone else holds gets ERROR 8 (name taken); from the same IP address
  it is the same player reconnecting, and the old connection is closed. The C
  client reports the refusal through `psnr_connect_error()`.
- Firewall: `Setup.cmd` offers to add a Windows Firewall rule for the server
  (TCP 36100, one UAC prompt); `setup.sh` prints the ufw/firewalld command when
  a firewall is on. `docs/running.md` covers the server's and players' rules.

- NAT traversal. The server listens on UDP 36100 too. A player's P2P socket
  sends it a PROBE (with a token from HELLO_ACK), and the server records the
  public endpoint the probe came from. Member entries now give each viewer the
  address that works from where they are: that public endpoint from another
  network, the member's LAN address from the same one. Clients built against
  0.2 still work; without a probe nothing changes. The C client builds and
  reads the packets (`psnr_probe_packet`, `psnr_punch_packet`,
  `psnr_probe_reply`, `psnr_is_control`); the caller sends them from its own
  P2P socket. Protocol in `docs/api.md`, "UDP".
- The relay (`-relay`, off by default), for players who can't reach each other
  directly. Streams into a player behind a router go through the server
  (STREAM_CONNECT / STREAM_OFFER / STREAM_ACCEPT / STREAM_READY), and ROUTE
  pushes say which members need it. Datagrams go through the server's UDP
  port (RELAY) when punching doesn't get through, as with a symmetric NAT.
  HELLO_ACK gains a flags byte saying whether the relay is on. The C client
  wraps and unwraps relayed datagrams and opens and accepts relayed streams.
  In the lab, the symmetric-NAT scenario now passes, and every scenario also
  runs a host-to-joiner stream.
- `lab/`: a NAT lab in Docker. A psnr server on a pretend internet, headless
  players behind NATing routers, and three scenarios: two homes (passes), a
  symmetric NAT (fails until psnr has a relay), and two players in one home
  (passes, over LAN addresses). CI runs it.

### Fixed
- `docs/running.md` said the P2P port is UDP only; titles use TCP on it too.

### Changed
- The release workflow builds its notes with `scripts/release-notes.sh` from the CHANGELOG.md entries for the version in `VERSION`
  (ending "Next release: when ready"), and on a tag fails before building unless the tag is `v` + `VERSION` and
  `scripts/check-release.sh --tag` passes. A manual run still builds everything and publishes nothing.
- `README.md` is rewritten: a fork notice crediting sp00nz, an overview with a session diagram, an example from real local runs,
  the available features, install, a settings table checked against the flags, and the `PSNR_*` migration note.
- `ROADMAP.md` is rewritten around the feature ids (Done, Now, Next, Later, Not planned), keeping upstream's scope section; the
  features list gains planned and later rows for storage, high availability, metrics, the apps' themes and the docs, and
  `tools/features.py --check` also fails when a roadmap item sits under a section that does not match its status.
- `deploy/README.txt` is now `deploy/README.md` (`examples/README.md` in the release archives); the docs share one layout, and the deploy and Docker READMEs gain Mermaid diagrams.
- The docs use the fork's name, re-psn, and credit sp00nz as the author of the original psnr. `client/psnr.c` keeps its name.
- Settings are read from `RE_PSN_<FLAG>` variables. The old `PSNR_<FLAG>` names still work as aliases: a flag wins, then
  `RE_PSN_<FLAG>`, then `PSNR_<FLAG>`. An old name logs a warning at start naming the old and new variable (never the value), and
  if both are set and differ the new one is used, with a warning. `deploy/psnr.env.example` is now `deploy/re-psn.env.example`,
  with the old names in a comment block; `scripts/check-deploy.sh` checks both lists and refuses a live `deploy/re-psn.env` or
  `deploy/psnr.env`. The compose file, Docker README and proxy examples use the new names.
- The server binary is `re-psn` (`re-psn.exe` on Windows): release archives are `re-psn-vX.Y.Z-<os>-<arch>` (.tar.gz, .zip) with
  `re-psn-*.sha256` files and SHA256SUMS, and the release workflows look for those names. No `psnr` copy is shipped. The image, the
  compose service and the `Setup.cmd` / `setup.sh` launchers (`Start re-psn.cmd`, `start-re-psn.sh`) and Windows firewall rule
  (`re-psn`; the old `psnr` rule is removed) use the new name. `deploy/psnr.service` is now `deploy/re-psn.service`: it starts
  `/usr/local/bin/re-psn` and reads `/etc/psnr/psnr.env`, then `/etc/re-psn/re-psn.env` (both optional, the later one wins); the
  state directory stays `/var/lib/psnr`. `scripts/check-deploy.sh` checks the unit's binary and both env paths. The Go module path,
  the C API, the UDP magic and the wire format are unchanged.
- The architecture and NAT lab diagrams are Mermaid (GitHub renders them), and `docs/architecture.md` gains a diagram of the optional
  reverse proxy path and diagrams of a relayed connection (a VPS example) and of how a relayed stream is set up. The text there that said
  there is no hole punching and no relay is corrected.
- PROXY protocol v2 headers are now checked for family and transport: unassigned values, and a datagram or unspecified transport on the
  TCP game port, close the connection (a LOCAL header still carries no client and is consumed to its declared length). The nginx example
  is labelled v1 (`proxy_protocol on;` sends v1), and `docs/running.md` says Cloudflare Spectrum's PROXY protocol is an Enterprise feature.
- The Dockerfile, compose file and `Dockerfile.dockerignore` moved into `docker/`, with a README. Build from the repository root with
  `docker build -f docker/Dockerfile .`, or run `docker compose -f docker/docker-compose.yml up -d`. `lab/run.sh` and Dependabot follow.
- The Docker image no longer forces `-http 0.0.0.0:36101` without a token: the status page stays on localhost inside the
  container until `PSNR_HTTP` and `PSNR_HTTP_TOKEN` are set (the compose file shows how).
- Protocol additions that Simpsons Arcade's Matching2 use needs. Clients
  built against 0.1.0 no longer match.
  - CREATE_ROOM and JOIN_ROOM carry the member's own data, and every member
    entry returns it.
  - SET_ROOM_DATA `which` 2 sets the room's flags, which searchers see.
  - ROOM_MSG pushes say which member the message was sent to.
- `docker/docker-compose.host.yml`: an opt-in compose file for host networking on Linux, for runtimes that rewrite source addresses. `docker/docker-compose.yml` keeps its ports and defaults and gains a commented `RE_PSN_RELAY` example; `docker/README.md` says what relay is and when to use host networking.
- The README status line is now a row of badges in the gruvbox-material colours, and `docs/status.png` is a new screenshot of the real
  status page (`tools/art/capture-status.sh`; it is not part of `tools/art/make_art.py --check`, a browser screenshot is not reproducible).

### Security
- UDP PROBE and RELAY packets are accepted only from the IP address of the player's TCP connection, so a stolen or guessed
  token, or a forged source address, can no longer point a player's endpoint at a third party. A probe's `local_ip` is kept
  only if it is private, carrier-grade NAT, link-local or the probe's own source. Players whose UDP leaves from another address
  (some multi-WAN or carrier NAT setups) are refused; `-udp-any-source` (`PSNR_UDP_ANY_SOURCE`) turns the check off. See
  `docs/running.md`.

## [0.1.0] - 2026-09-29

### Added
- Server (`server/`), speaking a big-endian TCP protocol with request ids so
  several asynchronous NP calls can be in flight at once.
- Rooms modelled on sceNpMatching2:
  - create, search, join, leave and kick;
  - external and internal room data, and room messages;
  - owner handoff when the owner leaves;
  - member pushes that carry each peer's address and P2P port.
- Leaderboards modelled on sceNpScore:
  - each player's best score kept, ties to whoever scored first;
  - higher-is-better and lower-is-better boards;
  - ranking by range and by online ID.
- A read-only status page and `/api/stats` JSON on a separate localhost
  listener.
- C client (`client/`) with no threads: `psnr_send` returns a request id, and
  `psnr_poll` hands out replies and pushes without blocking.
- Tests:
  - the Go end-to-end tests run over real sockets;
  - `TestCClient` builds the C client test and runs it against the server.
- Docker image and compose file. `Setup.cmd` / `setup.sh` quick start.
