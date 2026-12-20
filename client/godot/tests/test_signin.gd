# SPDX-License-Identifier: MIT (see LICENSE)
# Sign-in against a server started with -require-pass connect (run.sh makes throwaway keys and passes with passgen):
# without a pass the server answers token 0 and the extension reports "online play unavailable" and refuses requests
# locally; sign_in with a good pass makes it available; a refused pass fails the connect; a pass in the options signs in
# as part of connecting.
#   godot --headless --path client/godot/tests --script res://test_signin.gd -- <port> <good pass file> <bad pass file>
extends "res://harness.gd"


func run(args: PackedStringArray) -> void:
	var port := int(args[0])
	var good := FileAccess.get_file_as_bytes(args[1])
	var bad := FileAccess.get_file_as_bytes(args[2])
	check(good.size() > 0 and bad.size() > 0, "pass files read")

	# 1. No pass: token 0, flag bit 3. Connected, but online play is unavailable and requests stay local.
	var c := OpenNetClient.new()
	var rc := Rec.new().watch(c)
	pollers = [c]
	check(c.connect_to_server(HOST, port, TITLE, "carol") == OK, "carol connects without a pass")
	if not await wait_for(func(): return rc.has("connected") or rc.has("connect_failed"), "carol's connect ends"):
		return
	if not check(rc.has("connected"), "carol is connected: %s" % [rc.events]):
		return
	var info: Dictionary = rc.first("connected")[1]
	check(info.sign_in_required and not info.signed_in and not info.online_play_available, "token 0 reads as sign-in required: %s" % info)
	check(not c.is_online_play_available(), "is_online_play_available() is false")
	check(c.create_room(2) == OpenNetClient.E_SIGN_IN_REQUIRED, "create_room is refused locally with E_SIGN_IN_REQUIRED")
	check(OpenNetClient.error_text(OpenNetClient.E_SIGN_IN_REQUIRED).contains("unavailable"),
		"its text says online play is unavailable: " + OpenNetClient.error_text(OpenNetClient.E_SIGN_IN_REQUIRED))
	check(OpenNetClient.error_text(OpenNetClient.E_PASS).contains("unavailable"), "ERROR 10's text too: " + OpenNetClient.error_text(10))

	# 2. sign_in with a good pass, on the worker thread.
	check(c.sign_in(good) == OK, "carol signs in")
	check(c.create_room(2) == OpenNetClient.E_BUSY, "requests wait while the sign-in runs (E_BUSY)")
	if not await wait_for(func(): return rc.has("signed_in") or rc.has("sign_in_failed"), "the sign-in ends"):
		return
	if check(rc.has("signed_in"), "signed_in: %s" % [rc.events.back()]):
		info = rc.first("signed_in")[1]
		check(info.online_play_available and c.is_signed_in() and int(info.caps) & OpenNetClient.CAP_ROOMS != 0,
			"after sign-in online play is available and the full caps are back: %s" % info)
	var id := c.create_room(2)
	if check(id > 0, "create_room is sent after the sign-in"):
		await wait_for(func(): return rc.has("room_joined", func(e): return e[1] == id), "the room is made")

	# 3. A refused pass fails the connect under connect mode.
	var d := OpenNetClient.new()
	var rd := Rec.new().watch(d)
	pollers.append(d)
	check(d.connect_to_server(HOST, port, TITLE, "dave", {"pass": bad}) == OK, "dave connects with a pass signed by another key")
	if await wait_for(func(): return rd.has("connected") or rd.has("connect_failed"), "dave's connect ends"):
		var e := rd.first("connect_failed")
		check(not e.is_empty() and e[1] == OpenNetClient.E_PASS and d.get_state() == OpenNetClient.STATE_DISCONNECTED,
			"connect_failed with E_PASS: %s" % [rd.events])

	# 4. A good pass in the options signs in while connecting.
	var f := OpenNetClient.new()
	var rf := Rec.new().watch(f)
	pollers.append(f)
	check(f.connect_to_server(HOST, port, TITLE, "frank", {"pass": good, "compat_key": "k"}) == OK, "frank connects with a good pass")
	if await wait_for(func(): return rf.has("connected") or rf.has("connect_failed"), "frank's connect ends"):
		if check(rf.has("connected"), "frank is connected: %s" % [rf.events]):
			info = rf.first("connected")[1]
			check(info.signed_in and info.online_play_available and info.compat_key_set, "signed in on connect: %s" % info)
