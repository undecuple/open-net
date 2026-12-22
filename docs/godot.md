# Godot 4 extension

The [Godot extension](../client/godot/README.md) puts the C client inside a Godot 4 GDExtension. Three classes cover
the lobby and the game traffic:

- `OpenNetClient` handles the lobby. It connects, signs in, creates, searches and joins rooms, and handles room data,
  room messages, member data, invites and scores. It wraps [`psnr.h`](../client/psnr.h).
- `OpenNetRoom` handles game traffic for up to 16 players. It uses room codes, direct UDP links with a relay fallback,
  a build check and unreliable datagrams. It wraps the [room kit](room-kit.md).
- `OpenNetLockstep` runs a two-player deterministic game in lockstep: delay-based, or rollback with input prediction.
  It wraps the [pair kit](pair-kit.md) and the [lockstep kit](lockstep-kit.md).

The extension is MIT, like the rest of `client/`. Building it is in the
[extension README](../client/godot/README.md). This page describes the GDScript API. All three classes are `RefCounted`, so
create them with `.new()` and keep a reference. Call `poll()` once a frame. Signals fire from `poll()` on the thread
that calls it. Nothing calls back from another thread.

## Connecting without blocking

The C client connects with blocking calls: the TCP connect, HELLO, sign-in and the compat key. The room kit also blocks
on its first step. The extension runs those calls on a worker thread. `connect_to_server`, `sign_in`, `host_room` and
`join_room` return at once with `OK` or an error code. The result arrives later as a signal from `poll()`.

The worker owns the C connection until it finishes, and `poll()` takes the connection back. Only one thread uses a
connection at a time. Every other call (`send`, `poll`, the request methods) is non-blocking and runs on the calling
thread. If you close or free a class while its worker is still connecting, the worker finishes on its own thread
and discards its result. The extension joins those threads when it unloads.

While a connect or sign-in runs, `is_busy()` is true and requests return `E_BUSY`. The tests time this. A connect to
a server that is down, or to one that accepts TCP but never answers, still runs frames the whole time it waits.

## Lobby: OpenNetClient

```gdscript
var client := OpenNetClient.new()

func _ready() -> void:
	client.connected.connect(_on_connected)
	client.connect_failed.connect(func(code, message): print("connect failed: ", message))
	client.room_joined.connect(_on_room_joined)
	client.rooms_found.connect(_on_rooms_found)
	client.room_message.connect(func(room_id, from, to, data): print(from, ": ", data.get_string_from_utf8()))
	client.error.connect(func(request_id, code, message): print("request ", request_id, " failed: ", message))
	client.connect_to_server("127.0.0.1", 36100, "DEVL00001_00", "alice", {"compat_key": "mygame-1.2-eu"})

func _process(_delta: float) -> void:
	client.poll()

func _on_connected(info: Dictionary) -> void:
	if not info.online_play_available:
		print("this server needs a sign-in")   # see "Sign-in" below
		return
	client.search_rooms()

func _on_rooms_found(_id: int, rooms: Array, _total: int) -> void:
	if rooms.is_empty():
		client.create_room(4, 0, "my room".to_utf8_buffer())
	else:
		client.join_room(rooms[0].room_id)

func _on_room_joined(_id: int, room: Dictionary) -> void:
	client.send_room_message(room.room_id, "hello".to_utf8_buffer())
```

### Connecting

`connect_to_server(host, port, title, online_id, options = {})` takes a host name or IPv4 address, the server's TCP
port, the 12-character title ID (`comm_id`) and the player's name of 1 to 16 bytes. It returns `OK` or `E_ARG`/`E_BUSY`.
Then one of these signals fires:

- `connected(info)`. `info` has `user_id`, `server_version`, `caps`, `sign_in_required`, `signed_in`,
  `sign_in_error`, `online_play_available`, `compat_key_set` and `compat_key_error`.
- `connect_failed(code, message)`. `code` is `E_UNREACHABLE`, `E_TIMEOUT`, `E_IO`, `E_BAD_REPLY` or a server error.

The options are:

| Key | Default | Meaning |
|---|---|---|
| `timeout_ms` | 10000 | Limit for the TCP connect and HELLO |
| `step_ms` | 5000 | Limit for each later step: GET_CAPS, sign-in and the compat key |
| `pass` | none | A sign-in pass, as a `String` or `PackedByteArray`, sent during the connect (see below) |
| `compat_key` | none | The session's compatibility key (SET_COMPAT_KEY): 1 to 64 printable ASCII bytes without spaces, such as a hash of the build and mods. Rooms then match only players with the same key |
| `p2p_port` | 0 | The UDP port the game takes peer traffic on, which the server records for this player (0 if none) |
| `report_rtt` | true | Measure and report the round trip to the server; `get_rtt_ms()` reads it |
| `notices` | false | Ask for operator notices, which arrive as `notice(text, seconds)` |
| `invites` | false | Ask for invite pushes, which arrive as `invite(dict)` |

`disconnect_from_server()` closes the connection. `disconnected(reason, message)` fires when the server or the network
ends it. `reason` is one of the `DEAD_*` constants. `get_state()` returns `STATE_DISCONNECTED`, `STATE_CONNECTING` or
`STATE_CONNECTED`. `has_cap(OpenNetClient.CAP_...)`, `get_caps()`, `get_server_version()`, `get_user_id()` and
`get_rtt_ms()` read the connection. `poll()` sends heartbeats itself.

### Requests and replies

Each request method returns a request id greater than 0. If the request could not be sent, it returns a negative code:
`E_NOT_CONNECTED`, `E_ARG`, `E_BUSY` or `E_SIGN_IN_REQUIRED`. The reply's signal carries the same id. A server `ERROR`
arrives as `error(request_id, code, message)` instead. Requests whose reply has no data of its own emit
`request_completed(id)`. `OpenNetClient.error_text(code)` gives the text for any code.

| Method | Reply signal |
|---|---|
| `get_server_caps()` | `caps_received(id, caps, version)` |
| `create_room(max_members, flags = 0, external = [], internal = [], member_data = [])` | `room_joined(id, room)` |
| `join_room(room_id, member_data = [])` | `room_joined(id, room)` |
| `join_by_code(code, member_data = [])` | `room_joined(id, room)` |
| `search_rooms(start = 0, max = 20, flag_mask = 0, flag_value = 0)` | `rooms_found(id, rooms, total)` |
| `get_rooms(room_ids)` | `rooms_received(id, rooms)` |
| `leave_room(room_id)`, `kick_member(room_id, member_id)` | `request_completed(id)` |
| `set_room_data(room_id, which, data)`, `set_room_flags(room_id, flags)`, `set_member_data(room_id, data)` | `request_completed(id)` |
| `send_room_message(room_id, data, to_member = 0)` | `request_completed(id)` |
| `set_room_access(room_id, invite_only)`, `get_room_access(room_id)` | `room_access(id, invite_only, code)` |
| `get_users(names, with_room = false)` | `users_found(id, users)` |
| `send_invite(to, room_id, subject, body, data)` | `request_completed(id)` |
| `record_score(board, score, order = 0, comment = [])` | `score_recorded(id, rank)` |
| `get_ranking(board, start = 1, count = 10)`, `get_ranking_by_id(board, names)` | `ranking_received(id, total, rows)` |

Blobs are `PackedByteArray`s of up to `ROOM_BLOB_MAX` (4096) bytes. `which` is `ROOM_DATA_EXTERNAL` or
`ROOM_DATA_INTERNAL`. `order` is one of `ORDER_HIGHER_BEST`, `ORDER_LOWER_BEST`, `ORDER_HIGHER_LATEST` and
`ORDER_LOWER_LATEST`. The dictionaries contain these keys:

- room (`room_joined`): `room_id`, `my_member`, `owner`, `max`, `flags`, `external`, `internal` and `members`, an
  array of members. `max` is the size the room got: a server lowers a larger `create_room` ask to its
  `-max-room-members` (16 by default), so read it here rather than keeping the size asked.
- member: `member_id`, `user_id`, `name`, `owner` (bool) and `data`.
- room entry (`rooms_found`, `rooms_received`): `room_id`, `owner` (a name), `members`, `max`, `flags` and `external`.
  `rooms_received` adds `found`.
- user: `name`, `online`, `in_room_count` and `room_id`.
- ranking row: `rank`, `name`, `score`, `comment` and `recorded_unix`.
- invite: `from`, `room_id`, `subject`, `body` and `data`.

Pushes from the server arrive as `member_joined(room_id, member)`, `member_left(room_id, member_id, owner_id)`,
`room_data(room_id, which, data)`, `room_message(room_id, from, to, data)`, `member_data(room_id, member_id, data)`,
`kicked(room_id)`, `invite(dict)` and `notice(text, seconds)`.

An invite-only room is created public and then changed with `set_room_access(room_id, true)`, so it can be listed
briefly in between. The [room kit](room-kit.md#rooms-and-codes) does the same. Do not rely on a room staying unlisted
in that window.

### Sign-in

Some servers run with `-require-pass connect`. When such a server is connected without a pass, its HELLO reply says that
online play needs a sign-in. `connected` then fires with `online_play_available` false. Room and score requests return
`E_SIGN_IN_REQUIRED` locally, without a round trip, and `error_text` explains it. `sign_in(pass)` sends a pass on the
worker thread. It ends with `signed_in(info)` or `sign_in_failed(code, message)`, and requests return `E_BUSY`
meanwhile. A pass given in the connect options is sent during the connect. If the server refuses it, `connect_failed`
fires with that code (`E_PASS`), and the extension closes the connection. Passes are wiped from memory after use. The
extension does not obtain passes; the game or its launcher gets one from the server's sign-in service.

## Game traffic: OpenNetRoom

```gdscript
var room := OpenNetRoom.new()
var key := "mygame-1.2-eu".sha256_buffer()   # 32 bytes: same build and settings, or no link

func host() -> void:
	room.room_ready.connect(func(text): print("give your friends this code: ", text))
	room.room_failed.connect(func(code, message): print("could not host: ", message))
	room.member_linked.connect(func(id, name, link): print(name, " is linked (", OpenNetRoom.link_name(link), ")"))
	room.member_left.connect(func(id, name): print(name, " left"))
	room.datagram_received.connect(_on_datagram)
	room.host_room("127.0.0.1", 36100, "alice", {"title": "DEVL00001_00", "compat_key": key, "max_members": 4})

func join(code: String) -> void:
	room.datagram_received.connect(_on_datagram)
	room.join_room("127.0.0.1", 36100, "bob", code, {"title": "DEVL00001_00", "compat_key": key})

func _process(_delta: float) -> void:
	room.poll()
	if room.get_state() == OpenNetRoom.STATE_IN_ROOM:
		var state := PackedByteArray([1, 2, 3])
		room.broadcast(state)                # to every linked member; returns how many it reached

func _on_datagram(member_id: int, data: PackedByteArray) -> void:
	pass
```

`host_room(host, port, name, options)` and `join_room(host, port, name, room_text, options)` return `OK` or an error at
once. `room_text` is an 8-symbol invite code, in any case, or a public room's decimal ID. `OpenNetRoom.parse_room_text`
checks the text before a join. Exactly one of these signals follows: `room_ready(room_text)`, when this player is in the
room, or `room_failed(code, message)`. `room_closed(code, message)` fires when a room that was ready ends. The host shows
the `room_text` from `room_ready` to other players. `get_code()` and `get_room_id()` also give it.

The options are:

| Key | Default | Meaning |
|---|---|---|
| `title` | `ROOM00000_00` | The title ID (`comm_id`) |
| `compat_key` | zeros | 32 bytes that must match between members: a hash of the build, region and mods |
| `relay` | `RELAY_FALLBACK` | `RELAY_FALLBACK` tries a direct link and uses the relay after `fallback_ms`, `RELAY_ONLY` always uses the relay, `DIRECT_ONLY` never does |
| `max_members` | 4 | The room size the host asks for, from 2 to 16 (`OpenNetRoom.MAX_MEMBERS`), the host included; the server may give less (`get_max_members()`) |
| `public` | false | Host a listed room that players join by ID; the default is invite-only with a code |
| `fallback_ms`, `timeout_ms`, `connect_ms` | the kit's defaults | The room kit's timers ([room kit](room-kit.md)) |
| `max_per_poll` | 1024 | The most datagrams one `poll()` delivers |

Member events: `member_joined(id, name)`, `member_linked(id, name, link)`, `member_path_changed(id, name, link)`,
`member_incompatible(id, name, reason)` (another compat key), `member_left(id, name)` and `owner_changed(id)`.
`get_members()` returns dictionaries with `member_id`, `name`, `link`, `path` (`"connecting"`, `"direct"`, `"relay"`,
`"incompatible"`), `rtt_ms` and `is_owner`. `get_member(id)`, `get_link(id)`, `get_rtt_ms(id)`, `get_my_id()`,
`get_owner_id()`, `is_owner()`, `get_member_count()` and `get_max_members()` read single values. `get_max_members()` is the
room's size as the server made it, 0 before `room_ready`: a server lowers a larger ask to its `-max-room-members`, so show and
plan for this value, not `max_members`.

`send(member_id, data)` returns 1 when the datagram was sent and 0 when it was dropped because the socket buffer was
full. It returns a negative code otherwise: `E_ARG` for an empty datagram, `E_TOO_LARGE` above `MAX_PAYLOAD`,
`E_NOT_IN_ROOM` or `E_NO_LINK`. `broadcast(data)` returns how many members the datagram reached. By default `poll()`
delivers received datagrams as `datagram_received(member_id, data)`. With `auto_receive = false`, call `receive()`
yourself. It returns `{member, data}`, or `{}` when nothing is waiting. `close()` leaves the room.

A link uses direct only while a round trip on direct proves it works both ways. When direct goes quiet for about 3.5 s
(`DIRECT_SILENCE_MS` in the [room kit](room-kit.md)), the link moves to the relay, and it moves back once a direct round trip
works again; each change emits `member_path_changed`, and `get_members()` shows the current path. This needs `relay` left at
fallback. Datagrams in flight during a change can be lost, as on any unreliable path.

### Testing failover

To see your game handle a path change, cut the direct path of a running Godot process with the test-only
[pathcut](../client/tools/pathcut/README.md) library (`LD_PRELOAD`, Linux): it drops this player's direct datagrams on
command and lets the relay through. `client/godot/tests/test_failover.gd` uses it to check `member_path_changed` both ways
([Testing failover](../client/godot/README.md#testing-failover)).

## Presetting the public server (online off until the player turns it on)

A game can ship with the public open-net server, `play.undecuple.com` on port 36100, already filled in. The player
sees the server in the game's options and can change it, and online play stays off until the player turns it on. The
switch belongs to the game: the extension has no "enabled" setting. Instead, the extension opens nothing until the game
calls one of its connect methods. The game makes no such call while online play is off.

The extension gives the preset and a reader for what the player types:

- `OpenNetClient.public_host()` returns `"play.undecuple.com"`. `OpenNetRoom.public_host()` returns the same.
  It is a method because a GDExtension class constant can only be an integer.
- `OpenNetClient.DEFAULT_PORT` and `OpenNetRoom.DEFAULT_PORT` are 36100, the C client's `PSNR_DEFAULT_PORT`.
- `OpenNetClient.parse_server(text)` reads `host`, `host:port` or an IPv4 address with a port. It returns
  `{ok, host, port, error}`. Without a port, `port` is `DEFAULT_PORT`. Spaces around the text are ignored, and a host
  name comes back in lower case. On a refusal, `ok` is false and `error` says why in words an options screen can show:
  no server given, a port outside 1 to 65535, or not a host name or IPv4 address. IPv6 addresses, bracketed or not,
  are refused with their own message, because the C client connects over IPv4 only. The rules are those of
  `PSNR_SERVER` (`psnr_server_parse` in [`psnr.h`](../client/psnr.h)).

The game keeps the setting with its other options:

```gdscript
# online_settings.gd: saved with the game's options and shown in its options menu.
class_name OnlineSettings
extends Resource

@export var online_enabled := false   # off until the player turns it on
@export var server := "%s:%d" % [OpenNetClient.public_host(), OpenNetClient.DEFAULT_PORT]   # editable
```

The game creates nothing and calls nothing until the setting is on:

```gdscript
var client: OpenNetClient   # null while online play is off

func apply_online(settings: OnlineSettings, pass_bytes: PackedByteArray) -> void:
	if not settings.online_enabled:
		if client:
			client.disconnect_from_server()
			client = null
		return
	var s := OpenNetClient.parse_server(settings.server)
	if not s.ok:
		show_online_error("Server: " + s.error)   # next to the server field in the options
		return
	var options := {"compat_key": "mygame-1.2-eu"}
	if not pass_bytes.is_empty():
		options["pass"] = pass_bytes
	client = OpenNetClient.new()
	client.connected.connect(_on_connected)
	client.connect_failed.connect(func(_code, message): show_online_error(message))
	client.connect_to_server(s.host, s.port, "DEVL00001_00", player_name, options)

func _process(_delta: float) -> void:
	if client:
		client.poll()

func _on_connected(info: Dictionary) -> void:
	if not info.online_play_available:
		show_online_error("Online play unavailable")   # the server needs a sign-in and there is no pass
```

The rules behind this pattern:

- **What contacts the network.** Only five calls start network traffic: `OpenNetClient.connect_to_server`,
  `OpenNetRoom.host_room` and `OpenNetRoom.join_room`, and, where the build has the lockstep class,
  `OpenNetLockstep.host` and `OpenNetLockstep.join`. Every other method works on a connection that one of these
  opened. Without such a connection, lobby requests return `E_NOT_CONNECTED` and `send` returns `E_NOT_IN_ROOM`, all
  without a round trip. `poll()` on an object that was never started does nothing. `parse_server`, `public_host`,
  `error_text`, `parse_room_text` and `link_name` only compute. `OpenNetClient.join_room` is a lobby request on an
  open connection, so it is not one of the five.
- **Loading and instancing open nothing.** Loading the extension registers the classes. Outside Windows it also
  sets `SIGPIPE` to ignored if nothing handles it yet. `.new()` allocates the object and its buffers and nothing
  else: no socket, no thread, no name lookup. The worker thread and the sockets come with the five calls. The `offline` test checks this
  ([extension README](../client/godot/README.md#tests)).
- **No environment variables.** The extension never reads `PSNR_*` (or `OPEN_NET_*`) environment variables. The C
  client's `psnr_env_*` helpers and `psnr_room_config_from_env` are compiled in but never called, so a launcher's
  `PSNR_SERVER` does not change the game's server. A game that wants to take the server from its launcher reads the
  variable itself (`OS.get_environment("PSNR_SERVER")`) and passes the value through `parse_server`.
- **Sign-in.** A server can require a sign-in ([Sign-in](#sign-in)). If the game has no pass for it, `connected`
  fires with `online_play_available` false. The game then shows "Online play unavailable" and leaves the setting as
  the player chose it. It does not retry in a loop or move to another server on its own.

## Lockstep and rollback: OpenNetLockstep

`OpenNetLockstep` pairs two players by code (the [pair kit](pair-kit.md)) and then runs the
[lockstep kit](lockstep-kit.md) on the pair. In rollback mode the kit plays a frame with a guess when the other player's
input is late, and calls the game's Callables to save, restore and replay frames when the guess was wrong
([how rollback works](lockstep-kit.md#rollback)).

```gdscript
var ls := OpenNetLockstep.new()
var state := PackedInt64Array([0, 0, 0, 0])          # the whole simulated state: integers, no floats
var added := false                                   # this frame's input went in

func start(code := "") -> void:
	ls.set_callbacks(save_state, load_state, advance_frame)
	ls.code_ready.connect(func(text): print("give the other player this code: ", text))
	ls.failed.connect(func(code, message): print("could not start: ", message))
	ls.desync.connect(func(frame, mine, theirs): print("desync at frame ", frame))
	ls.stalled.connect(func(frame, ahead): print("waiting for the other player"))
	var opts := {"title": "DEVL00001_00", "compat_key": "mygame-1.2".sha256_buffer(), "input_size": 2,
		"mode": OpenNetLockstep.MODE_ROLLBACK}
	if code.is_empty():
		ls.host("127.0.0.1", 36100, "alice", opts)
	else:
		ls.join("127.0.0.1", 36100, "bob", code, opts)

func _physics_process(_delta: float) -> void:   # one simulated frame per tick
	ls.poll()
	if ls.get_state() != OpenNetLockstep.STATE_RUNNING:
		return
	var s := ls.get_rollback_stats()
	if s["idle_hint"]:
		return                                       # running ahead of the other player: skip this tick
	if not added:
		ls.add_local_input(read_pad())               # input_size bytes
		added = true
	var r := ls.frame_inputs()
	if r["result"] == OpenNetLockstep.WAITING:
		return                                       # the window is full: try again next tick
	if r["result"] != OpenNetLockstep.OK:
		return                                       # E_PEER_GONE, E_STATE
	simulate(r["p1"], r["p2"])                       # p1 is the host's input
	ls.end_frame()
	added = false

func save_state(frame: int) -> PackedByteArray:     # frame is -1 for the state before frame 0
	return state.to_byte_array()

func load_state(frame: int, data: PackedByteArray) -> bool:
	state = data.to_int64_array()
	return true

func advance_frame(frame: int, p1: PackedByteArray, p2: PackedByteArray, predicted: bool) -> void:
	simulate(p1, p2)                                 # the same code as the tick, and nothing else: no sound, no effects
```

`host(host, port, name, options)` and `join(host, port, name, code, options)` return `OK` or an error at once. The host
gets `code_ready(room_text)` to show; then both get `pair_ready(path, peer_name)` and `started(delay)`, or
`failed(code, message)`. `set_callbacks(save_state, load_state, advance_frame, free_state = Callable())` must come before
`host` or `join` in rollback mode:

| Callable | Called with | Returns |
|---|---|---|
| `save_state` | `frame` (-1 before frame 0) | the whole state as a `PackedByteArray`; empty means failure. Equal states must give equal bytes: the desync check hashes them |
| `load_state` | `frame`, the bytes `save_state` returned | `false` for a failure, anything else for success |
| `advance_frame` | `frame`, `p1`, `p2` (`PackedByteArray`), `predicted` | nothing; it replays one frame |
| `free_state` | `frame` | nothing; optional: the extension frees the bytes itself |

The Callables run inside `frame_inputs` and `end_frame`, and must not call the `OpenNetLockstep`. Signals never come from
inside a Callable: they go out after the call that caused them returns.

The options are those of the pair (`title`, `compat_key`, `relay`, `timeout_ms`, `connect_ms`, as for `OpenNetRoom`)
and of the lockstep:

| Key | Default | Meaning |
|---|---|---|
| `input_size` | none: required | Bytes of one player's input for one frame, 1 to `MAX_INPUT` (64) |
| `mode` | `MODE_DELAY` | `MODE_DELAY` or `MODE_ROLLBACK` |
| `delay` | 0 | Input delay in frames, up to `MAX_DELAY`; 0 measures the round trip at start and picks it ([lockstep-kit.md](lockstep-kit.md#delay)) |
| `frame_rate` | 0 | Frames per second the game runs at, for the automatic delay, 0 to 1000; 0 means 60 |
| `window` | 8 | Rollback: frames the game may run past the last confirmed one, up to `MAX_WINDOW` (16) |
| `hash_every` | 30 | Frames between two desync checks |
| `wait_timeout_ms` | 10000 | How long a stalled frame waits before `peer_timeout` |

The frame calls are the kit's: `add_local_input(bytes)` returns `OK`, `E_INPUT_SIZE` or a kit error;
`frame_inputs(timeout_ms = 0)` returns `{result, frame, p1, p2, predicted}` (`p1` and the rest only with `OK`);
`end_frame(state_hash = 0)` (delay mode compares the hash when `wants_hash()` is true; rollback hashes the snapshots
itself); `service(timeout_ms = 0)` reads the socket between frames. `poll()` moves the pair on, starts the lockstep, and
once it runs reads the socket as `service(0)` does.

Signals: `waiting(frame, waited_ms)`, `resumed(frame, waited_ms)`, `stalled(frame, frames_ahead)` (rollback: the window
is full), `rolled_back(frame, frames)` (frames replayed from `frame`), `desync(frame, local_hash, remote_hash)`,
`peer_timeout(frame, waited_ms)`, `peer_left(code, message)`, and once a second in rollback mode
`rollback_stats(stats)`. `get_rollback_stats()` returns the same dictionary: `confirmed_frame`, `frames_ahead`, `window`,
`frame_advantage`, `idle_hint`, `rollbacks`, `frames_resimulated`, `max_rollback`, `predicted_frames`, `stalls` and
`snapshots`. `get_status()` has the delay-mode status (`frame`, `delay`, `rtt_ms`, `path`, `waiting_ms`, `desync_frame`,
`peer_gone`, `hashes_compared`, and for an automatic delay `delay_samples`, `delay_rtt_ms` and `delay_jitter_ms`: log them
once at start). `close()` says goodbye, frees the snapshots and closes the pair.

`client/godot/tests/test_lockstep_rollback.gd` is a complete two-process example: a small integer game in rollback mode.

## Limits

- IPv4 only, like the C client.
- Game traffic is unreliable and unordered. Datagrams can be lost, duplicated or late, and nothing is resent. Build
  reliability and ordering into the game protocol if it needs them.
- At most 16 players in a room-kit room (`MAX_MEMBERS`), this player included; the kit's own traffic grows with the square of the room size ([cost per member](room-kit.md#cost-per-member)). `OpenNetLockstep` is for two players only.
- The rollback Callables run GDScript on every replayed frame: keep the state small and `advance_frame` cheap.
- A datagram is at most `OpenNetRoom.MAX_PAYLOAD` (65489) bytes. Keep it under about 1200 bytes to avoid IP
  fragmentation. Relayed datagrams count against the server's per-address rate (`-max-udp-rate`; see
  [room kit limits](room-kit.md#limits)).
- Lobby blobs are at most 4096 bytes, as the server allows.
- The demo and tests use development titles (`DEVL…`), which only `open-net dev` and `-dev-titles` servers accept.
- Tested on Linux x86_64 with Godot 4.7.2 only. The [extension README](../client/godot/README.md#platforms) lists the
  build state of each platform.
