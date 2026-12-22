# SPDX-License-Identifier: MIT (see LICENSE)
# A tiny deterministic game in rollback mode through OpenNetLockstep, one side per process. run.sh starts the host, then
# the joiner, with the same folder for their hand-offs:
#   godot ... --script res://test_lockstep_rollback.gd -- host <port> <folder>
#   godot ... --script res://test_lockstep_rollback.gd -- join <port> <folder>
# The host writes its code to <folder>/code; the joiner joins by it. Each side plays 330 frames at 60 Hz with inputs that
# change often, so guesses are often wrong, and the kit saves, loads and replays through the GDScript Callables. Each side
# writes the snapshot of every confirmed frame to <folder>/<role>.hashes; both check that the first 300 are identical, that
# rollbacks happened (on either side), that the window was never exceeded, that no desync was reported and that every
# snapshot was freed.
extends "res://harness.gd"

const FRAMES := 330
const COMPARED := 300
const INPUT_SIZE := 4

var st := PackedInt64Array()      # x, y, vx, vy of player 1, the same of player 2, the random generator, the frame
var snap_hex := {}                # frame -> the newest snapshot of it, as hex
var saves := 0
var frees := 0
var loads := 0
var advances := 0
var rng_seed := 0
var cur := PackedByteArray([0, 0, 0, 0])


func game_init() -> void:
	st = PackedInt64Array([-4000, 0, 0, 0, 4000, 0, 0, 0, 0x9e3779b9, 0])


func bounce(i: int, v: int, lo: int, hi: int) -> void:
	if st[i] < lo:
		st[i] = lo
		st[v] = -st[v] / 2
	if st[i] > hi:
		st[i] = hi
		st[v] = -st[v] / 2


## One frame of the game: integer arithmetic only, the same on both sides.
func step(p1: PackedByteArray, p2: PackedByteArray) -> void:
	for i in 2:
		var inp := p1 if i == 0 else p2
		var b := i * 4
		var k: int = inp[1] % 8 + 1
		var ax := 0
		var ay := 0
		if inp[0] & 1: ax -= k
		if inp[0] & 2: ax += k
		if inp[0] & 4: ay -= k
		if inp[0] & 8: ay += k
		st[b + 2] += ax * 16 + (inp[2] & 7) - (inp[3] & 7)
		st[b + 3] += ay * 16 - 3
		st[b + 2] -= st[b + 2] / 16
		st[b + 3] -= st[b + 3] / 16
		st[b] += st[b + 2]
		st[b + 1] += st[b + 3]
		bounce(b, b + 2, -10000, 10000)
		bounce(b + 1, b + 3, 0, 8000)
	var dx := st[0] - st[4]
	var dy := st[1] - st[5]
	if absi(dx) < 600 and absi(dy) < 600:
		var t := st[2]
		st[2] = st[6]
		st[6] = t
	st[8] = ((st[8] * 1664525 + 1013904223) ^ (st[0] ^ st[5])) & 0xFFFFFFFF
	st[9] += 1


## This side's next input: kept, or a new one on about 35% of the frames.
func next_input() -> PackedByteArray:
	rng_seed ^= (rng_seed << 13) & 0xFFFFFFFF
	rng_seed ^= rng_seed >> 17
	rng_seed ^= (rng_seed << 5) & 0xFFFFFFFF
	if rng_seed % 100 < 35:
		cur = PackedByteArray([(rng_seed >> 8) & 0xFF, (rng_seed >> 16) & 0xFF, (rng_seed >> 24) & 0xFF, (rng_seed >> 4) & 0xFF])
	return cur


# ---- the kit's callbacks ----

func save_state(frame: int) -> PackedByteArray:
	saves += 1
	var b := st.to_byte_array()
	if frame >= 0:
		snap_hex[frame] = b.hex_encode()
	return b


func load_state(frame: int, data: PackedByteArray) -> bool:
	loads += 1
	st = data.to_int64_array()
	return st.size() == 10 and st[9] == frame + 1


func advance_frame(frame: int, p1: PackedByteArray, p2: PackedByteArray, _predicted: bool) -> void:
	advances += 1
	if st[9] != frame:
		check(false, "advance_frame %d on the state of frame %d" % [frame, st[9]])
	step(p1, p2)


func free_state(_frame: int) -> void:
	frees += 1


func run(args: PackedStringArray) -> void:
	var role := args[0]
	var port := int(args[1])
	var dir := args[2]
	var other := "join" if role == "host" else "host"
	rng_seed = 0x1234567 if role == "host" else 0x7654321
	game_init()

	var ls := OpenNetLockstep.new()
	var rec := Rec.new().watch(ls)
	pollers = [ls]
	ls.set_callbacks(save_state, load_state, advance_frame, free_state)
	var opts := {"title": TITLE, "compat_key": "open-net godot rollback test".sha256_buffer(), "relay": OpenNetLockstep.DIRECT_ONLY,
		"input_size": INPUT_SIZE, "mode": OpenNetLockstep.MODE_ROLLBACK, "delay": 0, "window": 8, "frame_rate": 60}
	check(ls.host(HOST, port, "rb-x", {"title": TITLE}) == OpenNetLockstep.E_ARG, "the options must name input_size")
	check(ls.host(HOST, port, "rb-x", opts.merged({"frame_rate": -1}, true)) == OpenNetLockstep.E_ARG and
		ls.host(HOST, port, "rb-x", opts.merged({"frame_rate": 1001}, true)) == OpenNetLockstep.E_ARG, "frame_rate is 0 to 1000")
	if role == "host":
		check(ls.host(HOST, port, "rb-host", opts) == OK, "host starts")
		if not await wait_for(func(): return rec.has("code_ready") or rec.has("failed"), "the room code", 20000):
			return
		if not check(rec.has("code_ready"), "code_ready: %s" % [rec.events]):
			return
		write_file(dir.path_join("code"), rec.first("code_ready")[1])
	else:
		if not await wait_file(dir.path_join("code")):
			return
		var code := FileAccess.get_file_as_string(dir.path_join("code")).strip_edges()
		check(ls.join(HOST, port, "rb-join", code, opts) == OK, "joiner starts with code " + code)
	if not await wait_for(func(): return rec.has("started") or rec.has("failed"), "the lockstep starts", 30000):
		return
	if not check(rec.has("started") and ls.get_state() == OpenNetLockstep.STATE_RUNNING, "started: %s" % [rec.events]):
		return
	check(rec.has("pair_ready", func(e): return e[1] == OpenNetLockstep.PATH_DIRECT), "pair_ready on the direct path")

	# The frame loop at 60 Hz: add_local_input, frame_inputs, step, end_frame; then read the socket until the next tick.
	var played := 0
	var added := false
	var idle := false
	var stall_ticks := 0
	var max_ahead := 0
	var idles := 0
	var predicted := 0
	var next := Time.get_ticks_usec()
	var give_up := Time.get_ticks_msec() + 40000
	while played < FRAMES and Time.get_ticks_msec() < give_up:
		next += 16667
		if idle:
			idle = false
			idles += 1
		else:
			if not added:
				if not check(ls.add_local_input(next_input()) == OpenNetLockstep.OK, "add_local_input at frame %d" % played):
					break
				added = true
			var r := ls.frame_inputs(0)
			if r["result"] == OpenNetLockstep.WAITING:
				stall_ticks += 1
			elif r["result"] == OpenNetLockstep.OK:
				if r["frame"] != st[9]:
					check(false, "frame_inputs for frame %d on the state of frame %d" % [r["frame"], st[9]])
					break
				if r["predicted"]:
					predicted += 1
				step(r["p1"], r["p2"])
				ls.end_frame()
				added = false
				played += 1
				var s := ls.get_rollback_stats()
				max_ahead = maxi(max_ahead, s["frames_ahead"])
				idle = s["idle_hint"]
			else:
				check(false, "frame_inputs: %s" % OpenNetLockstep.error_text(r["result"]))
				break
		while true:
			var left := (next - Time.get_ticks_usec()) / 1000
			if left <= 0:
				break
			ls.service(left)

	var stats := ls.get_rollback_stats()
	check(played == FRAMES, "played %d of %d frames" % [played, FRAMES])
	check(stats["confirmed_frame"] >= COMPARED, "confirmed %d frames" % stats["confirmed_frame"])
	check(max_ahead <= 8 and stats["max_rollback"] <= 8, "within the window: %d ahead, %d replayed at most" % [max_ahead, stats["max_rollback"]])
	check(stats["rollbacks"] == rec.count("rolled_back") and stats["frames_resimulated"] == advances and stats["rollbacks"] == loads,
		"stats match the signals and the callbacks: %s" % [stats])
	check(not rec.has("desync") and not rec.has("peer_left") and not rec.has("peer_timeout"), "no desync, nobody left")
	var st := ls.get_status()
	# delay 0: the status says what the automatic delay came from (rollback: the median of the burst's last 10 round trips)
	check(st.has("delay_samples") and st["delay_samples"] >= 1 and st["delay_samples"] <= 10 and st["delay_rtt_ms"] >= 0 and
		st["delay_jitter_ms"] >= 0, "the status reports the measured start: %s" % [st])
	print("%s: %d frames, %d rollbacks, %d frames replayed, at most %d, %d predicted, %d stall ticks, %d idles, delay %d" % [
		role, played, stats["rollbacks"], stats["frames_resimulated"], stats["max_rollback"], predicted, stall_ticks, idles,
		ls.get_delay()])

	var lines := PackedStringArray()
	for f in COMPARED:
		lines.append("%d %s" % [f, snap_hex.get(f, "missing")])
	write_file(dir.path_join(role + ".hashes"), "\n".join(lines) + "\n")
	write_file(dir.path_join(role + ".rollbacks"), str(stats["rollbacks"]))
	write_file(dir.path_join(role + "-done"), "ok")

	# Keep answering until the other side is done too, then compare.
	var until := Time.get_ticks_msec() + 20000
	while not FileAccess.file_exists(dir.path_join(other + "-done")) and Time.get_ticks_msec() < until:
		ls.service(10)
	if check(FileAccess.file_exists(dir.path_join(other + "-done")), "the other side finished"):
		var mine := FileAccess.get_file_as_string(dir.path_join(role + ".hashes"))
		var theirs := FileAccess.get_file_as_string(dir.path_join(other + ".hashes"))
		check(mine == theirs and mine.count("\n") == COMPARED and not mine.contains("missing"),
			"the first %d confirmed frames are identical on both sides" % COMPARED)
		var total := int(FileAccess.get_file_as_string(dir.path_join(other + ".rollbacks"))) + int(stats["rollbacks"])
		check(total > 0, "rollbacks happened: %d on both sides" % total)
	for i in 30:
		ls.service(10)
	ls.close()
	check(ls.get_state() == OpenNetLockstep.STATE_IDLE, "closed")
	check(frees == saves, "every snapshot freed: %d saved, %d freed" % [saves, frees])
