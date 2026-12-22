# SPDX-License-Identifier: MIT (see LICENSE)
# Online off means no network: what a game that presets the public server does until the player turns online play on.
#
#   godot --headless --path client/godot/tests --script res://test_offline.gd -- <mode> <prefix>
#
# mode "classes" instances OpenNetClient, OpenNetRoom and OpenNetLockstep (when the build has it), calls the methods
# that need no connection, polls them for 120 frames and checks that no signal fired and every state stayed idle; it
# also checks DEFAULT_PORT, public_host() and parse_server(). Modes "bare" (the extension loaded) and "noext" (a project
# that does not load it) touch none of the classes. Then, when prefix is not "-", the process writes its PID to
# <prefix>.pid and waits (at most 30 s) for <prefix>.done, so run.sh can count the sockets in /proc/<pid>/fd and compare
# the three.
#
# The classes are reached by name (ClassDB) only, so the bare run also works in a project that does not load the
# extension. Every wait is bounded. Prints "ok" or "FAIL" per check and one RESULT line; exits 0 when all passed.
extends SceneTree

const FRAMES := 120
const PUBLIC_HOST := "play.undecuple.com"
const PUBLIC_PORT := 36100

var failed := false
var objects: Array = []   # [class name, object]: kept alive until the process exits, so their sockets would count
var fired: Array = []     # signals that fired, as "Class.signal"


func _initialize() -> void:
	_main.call_deferred()


func _main() -> void:
	var args := OS.get_cmdline_user_args()
	var mode := args[0] if args.size() > 0 else "classes"
	var prefix := args[1] if args.size() > 1 else "-"
	match mode:
		"classes":
			await run_classes()
		"bare":
			check(ClassDB.class_exists("OpenNetClient"), "the extension is loaded (classes untouched)")
		"noext":
			check(not ClassDB.class_exists("OpenNetClient"), "the extension is not loaded")
		_:
			check(false, "mode is classes, bare or noext, not " + mode)
	if prefix != "-":
		await report_and_wait(prefix)
	print("RESULT ", "FAIL" if failed else "PASS")
	quit(1 if failed else 0)


func check(cond: bool, what: String) -> bool:
	if cond:
		print("ok   ", what)
	else:
		printerr("FAIL ", what)
		failed = true
	return cond


## Sockets this process holds, from /proc/self/fd; -1 where there is no /proc (not Linux).
func socket_count() -> int:
	var dir := DirAccess.open("/proc/self/fd")
	if dir == null:
		return -1
	var n := 0
	for f in dir.get_files():
		if dir.read_link("/proc/self/fd/" + f).begins_with("socket:"):
			n += 1
	return n


func run_classes() -> void:
	var before := socket_count()
	for name in ["OpenNetClient", "OpenNetRoom", "OpenNetLockstep"]:
		if not ClassDB.class_exists(name):
			if name == "OpenNetLockstep":
				print("skip ", name, " (not in this build)")
				continue
			check(false, name + " is registered")
			continue
		var obj: Object = ClassDB.instantiate(name)
		objects.append([name, obj])
		var watched := 0
		var own := ClassDB.class_get_signal_list(name, true)
		for s in own:
			var label: String = name + "." + s["name"]
			var n: int = s["args"].size()
			var on_fire := func(): fired.append(label)
			if obj.connect(s["name"], on_fire.unbind(n) if n > 0 else on_fire) == OK:
				watched += 1
		check(watched > 0 and watched == own.size(), "watching all %d signals of %s" % [own.size(), name])
	check(objects.size() >= 2, "OpenNetClient and OpenNetRoom instanced")

	# Calls that need a connection must refuse locally (no network) and send no signal.
	for pair in objects:
		var obj: Object = pair[1]
		match pair[0]:
			"OpenNetClient":
				var e_not_connected := ClassDB.class_get_integer_constant("OpenNetClient", "E_NOT_CONNECTED")
				check(obj.get_server_caps() == e_not_connected, "OpenNetClient.get_server_caps refuses offline")
				check(obj.search_rooms() == e_not_connected, "OpenNetClient.search_rooms refuses offline")
				check(obj.record_score(1, 10) == e_not_connected, "OpenNetClient.record_score refuses offline")
				obj.disconnect_from_server()
			"OpenNetRoom":
				var e_not_in_room := ClassDB.class_get_integer_constant("OpenNetRoom", "E_NOT_IN_ROOM")
				check(obj.send(1, PackedByteArray([1])) == e_not_in_room, "OpenNetRoom.send refuses offline")
				check(obj.broadcast(PackedByteArray([1])) == e_not_in_room, "OpenNetRoom.broadcast refuses offline")
				check(obj.receive().is_empty(), "OpenNetRoom.receive has nothing offline")
				obj.close()

	var most := before
	for i in FRAMES:
		for pair in objects:
			pair[1].poll()
		most = maxi(most, socket_count())
		await process_frame
	check(fired.is_empty(), "no signal in %d frames (fired: %s)" % [FRAMES, fired])
	if before >= 0:
		check(most == before, "no socket opened while polling (%d before, at most %d)" % [before, most])
	else:
		print("skip socket count in this process (no /proc/self/fd)")

	for pair in objects:
		var name: String = pair[0]
		var obj: Object = pair[1]
		match name:
			"OpenNetClient":
				check(obj.get_state() == ClassDB.class_get_integer_constant(name, "STATE_DISCONNECTED"),
						"OpenNetClient is disconnected")
				check(not obj.is_busy() and not obj.is_signed_in() and obj.get_user_id() == 0,
						"OpenNetClient is not busy, signed in or known to a server")
			"OpenNetRoom":
				check(obj.get_state() == ClassDB.class_get_integer_constant(name, "STATE_IDLE"), "OpenNetRoom is idle")
				check(obj.get_member_count() == 0 and obj.get_max_members() == 0 and obj.get_code() == "", "OpenNetRoom has no room")
			"OpenNetLockstep":
				check(obj.get_state() == ClassDB.class_get_integer_constant(name, "STATE_IDLE"), "OpenNetLockstep is idle")

	check_server_text()


func check_server_text() -> void:
	var client: Object = objects[0][1]
	for name in ["OpenNetClient", "OpenNetRoom"]:
		check(ClassDB.class_get_integer_constant(name, "DEFAULT_PORT") == PUBLIC_PORT, name + ".DEFAULT_PORT is 36100")
	for pair in objects:
		if pair[0] != "OpenNetLockstep":
			check(pair[1].call("public_host") == PUBLIC_HOST, pair[0] + ".public_host() is " + PUBLIC_HOST)

	var preset: String = "%s:%d" % [client.call("public_host"), ClassDB.class_get_integer_constant("OpenNetClient", "DEFAULT_PORT")]
	# [text, ok, host, port, part of the error]
	var cases := [
		[PUBLIC_HOST, true, PUBLIC_HOST, PUBLIC_PORT, ""],               # no port: the default
		[preset, true, PUBLIC_HOST, PUBLIC_PORT, ""],                    # the preset a game shows
		["Example.ORG:4000", true, "example.org", 4000, ""],             # a port; the name in lower case
		["  192.0.2.7:36101 ", true, "192.0.2.7", 36101, ""],             # spaces around are ignored
		["example.org:65535", true, "example.org", 65535, ""],
		["example.org:0", false, "", 0, "port"],
		["example.org:65536", false, "", 0, "port"],
		["example.org:port", false, "", 0, "port"],
		["example.org:", false, "", 0, "port"],
		["", false, "", 0, "no server"],
		["   ", false, "", 0, "no server"],
		["[2001:db8::1]:36100", false, "", 0, "IPv6"],
		["2001:db8::1", false, "", 0, "IPv6"],
		["bad host!", false, "", 0, "host name"],
		[":36100", false, "", 0, "host name"],
	]
	for c in cases:
		var r: Dictionary = client.call("parse_server", c[0])
		var good: bool = r.get("ok") == c[1] and r.get("host") == c[2] and r.get("port") == c[3]
		if c[1]:
			good = good and r.get("error") == ""
		else:
			good = good and String(r.get("error", "")).contains(c[4])
		check(good, "parse_server(%s) gives %s" % [JSON.stringify(c[0]), r])


func report_and_wait(prefix: String) -> void:
	var tmp := prefix + ".pid.tmp"
	var f := FileAccess.open(tmp, FileAccess.WRITE)
	if not check(f != null, "write " + tmp.get_file()):
		return
	f.store_string(str(OS.get_process_id()))
	f.close()
	DirAccess.rename_absolute(tmp, prefix + ".pid")   # whole, so run.sh never reads half a number
	var end := Time.get_ticks_msec() + 30000
	while not FileAccess.file_exists(prefix + ".done"):
		if Time.get_ticks_msec() > end:
			check(false, "in time: " + prefix.get_file() + ".done")
			return
		OS.delay_msec(10)
		await process_frame
