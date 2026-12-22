# SPDX-License-Identifier: MIT (see LICENSE)
# Errors: a wrong room code, a server that is not there, a server that goes away mid-session (run.sh stops it once
# <folder>/ready exists), an oversize datagram refused before it reaches the kit, and arguments refused locally.
#   godot ... --script res://test_errors.gd -- <port> <port with no server> <port of the server run.sh stops> <folder>
extends "res://harness.gd"


func run(args: PackedStringArray) -> void:
	var port := int(args[0])
	var dead := int(args[1])
	var doomed := int(args[2])
	var dir := args[3]

	# Wrong code: the room kit and the lobby both report not found.
	var w := OpenNetRoom.new()
	var rw := Rec.new().watch(w)
	pollers = [w]
	check(w.has_signal("member_path_changed"), "OpenNetRoom has member_path_changed for the room kit's path changes")
	check(w.join_room(HOST, port, "err-w", "hello", {"title": TITLE}) == OpenNetRoom.E_ARG, "a text that is no code or id is refused at once")
	check(w.join_room(HOST, port, "err-w", "ZZZZZZZZ", {"title": TITLE}) == OK, "joining a code nobody has")
	if await wait_for(func(): return rw.has("room_failed"), "the wrong code fails", 15000):
		var e := rw.first("room_failed")
		check(e[1] == OpenNetRoom.E_NOT_FOUND and e[2] == OpenNetRoom.error_text(OpenNetRoom.E_NOT_FOUND) and w.get_state() == OpenNetRoom.STATE_FAILED,
			"room_failed: %s" % [e])
	var lc := OpenNetClient.new()
	var rl := Rec.new().watch(lc)
	pollers.append(lc)
	lc.connect_to_server(HOST, port, TITLE, "err-lobby")
	if await wait_for(func(): return rl.has("connected"), "the lobby client connects"):
		var id := lc.join_by_code("zzzzzzzz")
		if await wait_for(func(): return rl.has("error", func(e): return e[1] == id), "join_by_code with a wrong code is answered"):
			var e := rl.reply("error", id)
			check(e[2] == OpenNetClient.E_NOT_FOUND and e[3] == "not found", "error: %s" % [e])
		check(lc.join_by_code("abc") == OpenNetClient.E_ARG, "a code of the wrong length is refused locally")

	# No server on the port: both fail, quickly, and the main thread keeps running meanwhile.
	var c := OpenNetClient.new()
	var rc := Rec.new().watch(c)
	var r := OpenNetRoom.new()
	var rr := Rec.new().watch(r)
	pollers.append_array([c, r])
	var t0 := Time.get_ticks_msec()
	check(c.connect_to_server(HOST, dead, TITLE, "err-c", {"timeout_ms": 3000}) == OK, "connect to a port with no server")
	check(r.host_room(HOST, dead, "err-r", {"title": TITLE, "connect_ms": 3000, "timeout_ms": 5000}) == OK, "host a room there")
	var frames := [0]
	var both_failed := func():
		frames[0] += 1
		return rc.has("connect_failed") and rr.has("room_failed")
	if await wait_for(both_failed, "both fail", 10000):
		var e := rc.first("connect_failed")
		check(e[1] == OpenNetClient.E_UNREACHABLE and c.get_state() == OpenNetClient.STATE_DISCONNECTED, "connect_failed: %s" % [e])
		e = rr.first("room_failed")
		check(e[1] == OpenNetRoom.E_SERVER, "room_failed: %s" % [e])
		check(frames[0] > 1, "%d frames ran during the failing connects (%d ms)" % [frames[0], Time.get_ticks_msec() - t0])

	# A server that takes the TCP connection but never answers HELLO: the worker waits out the time limit while the main
	# thread keeps running frames.
	var silent := TCPServer.new()
	check(silent.listen(0, HOST) == OK, "a silent TCP listener")
	var sc := OpenNetClient.new()
	var rsc := Rec.new().watch(sc)
	var sr := OpenNetRoom.new()
	var rsr := Rec.new().watch(sr)
	pollers.append_array([sc, sr])
	t0 = Time.get_ticks_msec()
	sc.connect_to_server(HOST, silent.get_local_port(), TITLE, "err-sc", {"timeout_ms": 1500})
	sr.host_room(HOST, silent.get_local_port(), "err-sr", {"title": TITLE, "connect_ms": 1500, "timeout_ms": 1500})
	var spins := [0]
	var silent_failed := func():
		spins[0] += 1
		return rsc.has("connect_failed") and rsr.has("room_failed")
	if await wait_for(silent_failed, "both give up on the silent server", 10000):
		var ms := Time.get_ticks_msec() - t0
		check(rsc.first("connect_failed")[1] == OpenNetClient.E_UNREACHABLE, "connect_failed: %s" % [rsc.first("connect_failed")])
		check(rsr.first("room_failed")[1] == OpenNetRoom.E_SERVER, "room_failed: %s" % [rsr.first("room_failed")])
		check(ms >= 1400 and spins[0] > 100, "%d frames ran in the %d ms the connects waited" % [spins[0], ms])
	silent.stop()

	# The server goes away mid-session: the lobby gets disconnected, the room room_closed, nothing crashes on a write.
	var m := OpenNetClient.new()
	var rm := Rec.new().watch(m)
	var k := OpenNetRoom.new()
	var rk := Rec.new().watch(k)
	pollers.append_array([m, k])
	m.connect_to_server(HOST, doomed, TITLE, "err-m")
	k.host_room(HOST, doomed, "err-k", {"title": TITLE})
	if await wait_for(func(): return rm.has("connected") and rk.has("room_ready"), "connected to the server that will stop"):
		write_file(dir.path_join("ready"), "ok")
		if await wait_for(func(): return rm.has("disconnected") and rk.has("room_closed"), "the loss is reported", 20000):
			# The server closed or reset the connection; a full queue, no memory or a send timeout is another fault.
			var lost: int = rm.first("disconnected")[1]
			check(lost in [OpenNetClient.DEAD_PEER_CLOSED, OpenNetClient.DEAD_IO_ERROR] and m.get_state() == OpenNetClient.STATE_DISCONNECTED, "disconnected: %s" % [rm.first("disconnected")])
			var e := rk.first("room_closed")
			check(e[1] == OpenNetRoom.E_SERVER and k.get_state() == OpenNetRoom.STATE_FAILED, "room_closed: %s" % [e])
			check(m.create_room(2) == OpenNetClient.E_NOT_CONNECTED, "requests after the loss: E_NOT_CONNECTED")
			check(k.broadcast(PackedByteArray([1])) == OpenNetRoom.E_NOT_IN_ROOM, "datagrams after the loss: E_NOT_IN_ROOM")

	# Oversize datagrams are refused by the extension, before the kit; the largest allowed one goes.
	var h := OpenNetRoom.new()
	var rh := Rec.new().watch(h)
	pollers.append(h)
	var big := PackedByteArray()
	big.resize(OpenNetRoom.MAX_PAYLOAD + 1)
	check(h.broadcast(big) == OpenNetRoom.E_TOO_LARGE, "oversize refused before a room exists")
	h.host_room(HOST, port, "err-h", {"title": TITLE})
	if await wait_for(func(): return rh.has("room_ready"), "a room to send in"):
		check(h.send(2, big) == OpenNetRoom.E_TOO_LARGE, "send of MAX_PAYLOAD + 1 bytes: E_TOO_LARGE")
		check(h.broadcast(big) == OpenNetRoom.E_TOO_LARGE, "broadcast of MAX_PAYLOAD + 1 bytes: E_TOO_LARGE")
		big.resize(OpenNetRoom.MAX_PAYLOAD)
		check(h.broadcast(big) == 0, "broadcast of MAX_PAYLOAD bytes is accepted (0 members to send to)")
		check(h.send(99, PackedByteArray([1])) == OpenNetRoom.E_NO_LINK, "send to a member that is not there: E_NO_LINK")
		check(h.send(2, PackedByteArray()) == OpenNetRoom.E_ARG, "an empty datagram: E_ARG")
		check(h.host_room(HOST, port, "err-h", {}) == OpenNetRoom.E_BUSY, "a second start: E_BUSY")

	# Arguments refused locally.
	var x := OpenNetClient.new()
	check(x.create_room(2) == OpenNetClient.E_NOT_CONNECTED, "a request before connecting: E_NOT_CONNECTED")
	check(x.connect_to_server(HOST, port, TITLE, "a-name-longer-than-16") == OpenNetClient.E_ARG, "a name over 16 bytes: E_ARG")
	check(x.connect_to_server(HOST, 0, TITLE, "x") == OpenNetClient.E_ARG, "port 0: E_ARG")
	var y := OpenNetRoom.new()
	check(y.host_room(HOST, port, "y", {"compat_key": PackedByteArray([1, 2, 3])}) == OpenNetRoom.E_ARG, "a compat key that is not 32 bytes: E_ARG")
	check(OpenNetRoom.MAX_MEMBERS == 16, "OpenNetRoom.MAX_MEMBERS is 16: %d" % OpenNetRoom.MAX_MEMBERS)
	check(y.host_room(HOST, port, "y", {"max_members": 17}) == OpenNetRoom.E_ARG, "17 members: E_ARG")
	check(y.host_room(HOST, port, "y", {"max_members": 1}) == OpenNetRoom.E_ARG, "1 member: E_ARG")
