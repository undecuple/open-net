# SPDX-License-Identifier: MIT (see LICENSE)
# The room kit's direct-to-relay failover in two Godot processes, one side per process. run.sh starts the host under
# LD_PRELOAD=libpathcut.so (client/tools/pathcut), which cuts the host's direct UDP to and from the other player on
# command, and the joiner without it:
#   godot ... --script res://test_failover.gd -- host <port> <folder> <control file>
#   godot ... --script res://test_failover.gd -- join <port> <folder>
# Both use relay = fallback and send a 64-byte datagram every 20 ms for the whole test. Once linked direct, the host steps
# through three cuts by writing the control file, and both sides check each step:
#   both   the direct path is cut both ways: member_path_changed to relay within 6 s, then datagrams keep arriving;
#          both sides saw a gap of at least 2 s (the cut really held until the failover)
#   none   the cut is lifted: member_path_changed back to direct within 5 s, with no gap over 1.5 s on either side
#   out    only what the host sends is cut: relay again within 6 s; the host, whose receive is not cut, never waits
#          over 1.5 s for a datagram, the joiner does wait at least 2 s, and both sides keep receiving
# Hand-offs go through files in <folder>: code, join-ready<step>, step<step> (the wall-clock time of the cut), host-end.
# Each side prints one MEASURE line per step with the time from the cut to its path change and its longest gap.
extends "res://harness.gd"

const SEND_EVERY_MS := 20
const AFTER := 25          # datagrams that must arrive after a path change, within FLOW_MS
const FLOW_MS := 3000
const STEPS := [
	["both", "relay", 6.0, [2.0, 6.5], [2.0, 6.5]],
	["none", "direct", 5.0, [0.0, 1.5], [0.0, 1.5]],
	["out", "relay", 6.0, [0.0, 1.5], [2.0, 6.5]],
]
# [mode, path after it, the limit for the change in s, [shortest, longest] longest gap between two datagrams on the host,
# the same on the joiner, in s]. The kit leaves direct 2.5 to 3.5 s after a cut, so a side whose receive is cut waits
# at least 2 s, and one whose receive is not never waits long.

var room: OpenNetRoom
var peer := -1
var mine := 0
var theirs := 0
var seq := 0
var next_send := 0
var rx := 0                # the other side's datagrams received
var bad := 0
var last_rx := 0.0         # wall clock of the last one
var max_gap := 0.0         # the longest wait between two, since reset_gap()
var changes: Array = []    # [wall clock, link] per member_path_changed


func wall() -> float:
	return Time.get_unix_time_from_system()


## The harness polls every frame through pump(): this one also sends a datagram every SEND_EVERY_MS once linked.
func pump() -> void:
	super.pump()
	if peer < 0 or room.get_state() != OpenNetRoom.STATE_IN_ROOM:
		return
	var now := Time.get_ticks_msec()
	if now >= next_send:
		next_send = now + SEND_EVERY_MS
		var d := PackedByteArray()
		d.resize(64)
		d.fill(seq & 0xFF)
		d[0] = mine
		d.encode_u16(1, seq & 0xFFFF)
		room.send(peer, d)
		seq += 1


func reset_gap() -> void:
	last_rx = wall()
	max_gap = 0.0


func link_name(link: int) -> String:
	return OpenNetRoom.link_name(link)


## The first path change to want after time t0, [] if none yet.
func change_after(t0: float, want: String) -> Array:
	for c in changes:
		if c[0] >= t0 and link_name(c[1]) == want:
			return c
	return []


func write_control(path: String, mode: String) -> void:
	# Written beside it and renamed, so pathcut never reads a half-written file.
	write_file(path + ".new", mode + "\n")
	DirAccess.rename_absolute(path + ".new", path)


func run(args: PackedStringArray) -> void:
	var role := args[0]
	var port := int(args[1])
	var dir := args[2]
	var control := args[3] if args.size() > 3 else ""
	if OS.get_name() != "Linux":
		print("SKIP pathcut needs Linux")
		return
	if role == "host" and not check(OS.get_environment("LD_PRELOAD").contains("pathcut") and control != "",
			"the host runs under LD_PRELOAD=libpathcut.so with a control file"):
		return
	var opts := {"title": TITLE, "compat_key": "open-net godot test build".sha256_buffer(),
		"relay": OpenNetRoom.RELAY_FALLBACK, "max_members": 4}

	room = OpenNetRoom.new()
	var rr := Rec.new().watch(room)
	pollers = [room]
	mine = 0x48 if role == "host" else 0x4A   # 'H' or 'J'
	theirs = 0x4A if role == "host" else 0x48
	room.datagram_received.connect(func(_member_id: int, data: PackedByteArray):
		if data.size() == 64 and data[0] == theirs:
			var t := wall()
			max_gap = maxf(max_gap, t - last_rx)
			last_rx = t
			rx += 1
		else:
			bad += 1)
	room.member_path_changed.connect(func(_id: int, _name: String, link: int): changes.append([wall(), link]))

	if role == "host":
		write_control(control, "none")
		check(room.host_room(HOST, port, "host-f", opts) == OK, "host starts")
	else:
		if not await wait_file(dir.path_join("code")):
			return
		var code := FileAccess.get_file_as_string(dir.path_join("code")).strip_edges()
		check(room.join_room(HOST, port, "join-f", code, opts) == OK, "joiner starts with code " + code)
	if not await wait_for(func(): return rr.has("room_ready") or rr.has("room_failed"), "in the room", 20000):
		return
	if not check(rr.has("room_ready"), "room_ready: %s" % [rr.events]):
		return
	if role == "host":
		write_file(dir.path_join("code"), room.get_code())
	if not await wait_for(func(): return rr.has("member_linked"), "the other member is linked", 20000):
		return
	var linked := rr.first("member_linked")
	peer = linked[1]
	if link_name(linked[3]) != "direct":
		# Linked through the relay first (a slow start): the kit's probe moves it to direct.
		await wait_for(func(): return room.get_link(peer) == OpenNetRoom.LINK_DIRECT, "the link moves to direct", 10000)
	if not check(room.get_link(peer) == OpenNetRoom.LINK_DIRECT, "linked direct (member_linked said %s)" % link_name(linked[3])):
		return
	reset_gap()
	if not await wait_for(func(): return rx >= AFTER, "%d datagrams on the direct path" % AFTER, FLOW_MS):
		return

	for k in STEPS.size():
		var step: Array = STEPS[k]
		var mode: String = step[0]
		var want: String = step[1]
		var limit: float = step[2]
		var gaps: Array = step[3] if role == "host" else step[4]
		var t0: float
		var step_file := dir.path_join("step%d" % k)
		if role == "host":
			if not await wait_file(dir.path_join("join-ready%d" % k)):
				return
			reset_gap()
			t0 = wall()
			write_control(control, mode)
			write_file(step_file + ".new", "%.6f" % t0)
			DirAccess.rename_absolute(step_file + ".new", step_file)
		else:
			reset_gap()
			write_file(dir.path_join("join-ready%d" % k), "ok")
			if not await wait_file(step_file):
				return
			t0 = float(FileAccess.get_file_as_string(step_file))
		# The change counts from the cut; the wait is bounded a little past the limit so a late change shows its time.
		if not await wait_for(func(): return not change_after(t0, want).is_empty(),
				"%s: member_path_changed to %s" % [mode, want], int((limit + 2.0) * 1000)):
			return
		var after := (change_after(t0, want)[0] as float) - t0
		check(after <= limit, "%s: member_path_changed to %s after %.2f s (limit %.1f s)" % [mode, want, after, limit])
		var base := rx
		if not await wait_for(func(): return rx >= base + AFTER, "%s: %d datagrams after the change" % [mode, AFTER], FLOW_MS):
			return
		check(room.get_link(peer) == (OpenNetRoom.LINK_RELAY if want == "relay" else OpenNetRoom.LINK_DIRECT),
			"%s: the link is still %s" % [mode, want])
		check(max_gap >= gaps[0] and max_gap <= gaps[1], "%s: longest wait for a datagram %.2f s (expected %.1f to %.1f s)" % [
			mode, max_gap, gaps[0], gaps[1]])
		print("MEASURE %s %s path=%s after_ms=%d max_gap_ms=%d rx=%d" % [role, mode, want, int(after * 1000),
			int(max_gap * 1000), rx])

	check(bad == 0, "%d unexpected datagrams" % bad)
	if role == "host":
		write_control(control, "none")
		write_file(dir.path_join("host-end"), "ok")
		if await wait_for(func(): return rr.has("member_left", func(e): return e[1] == peer), "the joiner's leave", 15000):
			check(room.get_member_count() == 0, "the member is gone")
	else:
		await wait_file(dir.path_join("host-end"))
		room.close()
		check(room.get_state() == OpenNetRoom.STATE_IDLE, "closed")
