# SPDX-License-Identifier: MIT (see LICENSE)
# Lobby: two OpenNetClients in one process against open-net dev. Connect without blocking, create a room, search and join
# it, member events, room messages both ways, room data, member data, an invite, scores and rankings, leave, kick.
#   godot --headless --path client/godot/tests --script res://test_lobby.gd -- <port>
extends "res://harness.gd"


func reply(rec: Rec, name: String, id: int, what: String) -> Array:
	if not check(id > 0, what + ": request sent (id %d)" % id):
		return []
	if not await wait_for(func(): return rec.has(name, func(e): return e[1] == id) or rec.has("error", func(e): return e[1] == id), what):
		return []
	var err := rec.reply("error", id)
	if not err.is_empty():
		check(false, "%s: server answered error %d (%s)" % [what, err[2], err[3]])
		return []
	return rec.reply(name, id)


func run(args: PackedStringArray) -> void:
	var port := int(args[0])
	var a := OpenNetClient.new()
	var b := OpenNetClient.new()
	var ra := Rec.new().watch(a)
	var rb := Rec.new().watch(b)
	pollers = [a, b]

	# Connect: the call returns at once; the worker thread does the TCP connect and HELLO.
	var opts := {"compat_key": "godot-test-1", "invites": true, "notices": true}
	var t0 := Time.get_ticks_usec()
	check(a.connect_to_server(HOST, port, TITLE, "alice", opts) == OK, "alice starts connecting")
	var call_us := Time.get_ticks_usec() - t0
	check(b.connect_to_server(HOST, port, TITLE, "bob", opts) == OK, "bob starts connecting")
	check(a.get_state() == OpenNetClient.STATE_CONNECTING and a.is_busy(), "connect_to_server returns while connecting")
	check(call_us < 50000, "connect_to_server took %d us on the main thread" % call_us)
	check(a.connect_to_server(HOST, port, TITLE, "alice", opts) == OpenNetClient.E_BUSY, "a second connect is refused (E_BUSY)")
	if not await wait_for(func(): return ra.has("connected") and rb.has("connected"), "both connected"):
		return
	var info: Dictionary = ra.first("connected")[1]
	check(info.online_play_available and not info.sign_in_required and info.compat_key_set, "connected info: %s" % info)
	check(a.get_state() == OpenNetClient.STATE_CONNECTED and a.get_user_id() > 0, "alice is connected with a user id")
	check(a.has_cap(OpenNetClient.CAP_ROOMS) and a.has_cap(OpenNetClient.CAP_INVITES), "caps include rooms and invites")
	check(a.get_server_version() != "", "server version: " + a.get_server_version())

	# Create, search, join.
	var e := await reply(ra, "room_joined", a.create_room(4, 5, "lobby-ext".to_utf8_buffer()), "alice creates a room")
	if e.is_empty():
		return
	var room: Dictionary = e[2]
	var room_id: int = room.room_id
	check(room_id > 0 and room.my_member == 1 and room.owner == 1 and room.max == 4 and room.flags == 5, "room: %s" % room)

	e = await reply(rb, "rooms_found", b.search_rooms(), "bob searches")
	if e.is_empty():
		return
	var found: Array = e[2].filter(func(r): return r.room_id == room_id)
	check(found.size() == 1 and found[0].owner == "alice" and found[0].members == 1 and found[0].external.get_string_from_utf8() == "lobby-ext",
		"search lists alice's room: %s" % [e[2]])

	e = await reply(rb, "room_joined", b.join_room(room_id, "bob-data".to_utf8_buffer()), "bob joins")
	if e.is_empty():
		return
	var joined: Dictionary = e[2]
	var names: Array = joined.members.map(func(m): return m.name)
	check(joined.room_id == room_id and joined.my_member == 2 and names.has("alice") and names.has("bob"), "bob's room: members %s" % [names])
	if not await wait_for(func(): return ra.has("member_joined", func(x): return x[1] == room_id and x[2].name == "bob"), "alice sees bob join"):
		return
	var mj: Dictionary = ra.first("member_joined")[2]
	check(mj.member_id == 2 and mj.data.get_string_from_utf8() == "bob-data" and not mj.owner, "member_joined: %s" % mj)

	# Room messages both ways.
	e = await reply(ra, "request_completed", a.send_room_message(room_id, "hello bob".to_utf8_buffer()), "alice sends a room message")
	if not await wait_for(func(): return rb.has("room_message"), "bob gets the message"):
		return
	e = rb.first("room_message")
	check(e[1] == room_id and e[2] == 1 and e[3] == 0 and e[4].get_string_from_utf8() == "hello bob", "bob's room_message: %s" % [e])
	await reply(rb, "request_completed", b.send_room_message(room_id, "hello alice".to_utf8_buffer(), 1), "bob sends to member 1")
	if not await wait_for(func(): return ra.has("room_message"), "alice gets the message"):
		return
	e = ra.first("room_message")
	check(e[1] == room_id and e[2] == 2 and e[3] == 1 and e[4].get_string_from_utf8() == "hello alice", "alice's room_message: %s" % [e])

	# Room data: set by the owner, pushed to the others; refused for a member who is not the owner.
	await reply(ra, "request_completed", a.set_room_data(room_id, OpenNetClient.ROOM_DATA_INTERNAL, "map=dust".to_utf8_buffer()), "alice sets room data")
	if not await wait_for(func(): return rb.has("room_data"), "bob gets room data"):
		return
	e = rb.first("room_data")
	check(e[1] == room_id and e[2] == OpenNetClient.ROOM_DATA_INTERNAL and e[3].get_string_from_utf8() == "map=dust", "room_data: %s" % [e])
	var id := b.set_room_data(room_id, OpenNetClient.ROOM_DATA_EXTERNAL, "x".to_utf8_buffer())
	if await wait_for(func(): return rb.has("error", func(x): return x[1] == id), "bob's set_room_data is refused"):
		e = rb.reply("error", id)
		check(e[2] == OpenNetClient.E_NOT_OWNER and e[3] == OpenNetClient.error_text(OpenNetClient.E_NOT_OWNER), "error: %s" % [e])
	await reply(ra, "request_completed", a.set_room_flags(room_id, 9), "alice sets the flags")

	# Member data and an invite.
	await reply(rb, "request_completed", b.set_member_data(room_id, "ready".to_utf8_buffer()), "bob sets member data")
	if await wait_for(func(): return ra.has("member_data"), "alice gets member data"):
		e = ra.first("member_data")
		check(e[1] == room_id and e[2] == 2 and e[3].get_string_from_utf8() == "ready", "member_data: %s" % [e])
	await reply(ra, "request_completed", a.send_invite("bob", room_id, "join me".to_utf8_buffer()), "alice invites bob")
	if await wait_for(func(): return rb.has("invite"), "bob gets the invite"):
		var inv: Dictionary = rb.first("invite")[1]
		check(inv.from == "alice" and inv.room_id == room_id and inv.subject.get_string_from_utf8() == "join me", "invite: %s" % inv)

	# Rooms by id and users.
	e = await reply(rb, "rooms_received", b.get_rooms(PackedInt64Array([room_id])), "bob looks the room up by id")
	if not e.is_empty():
		check(e[2].size() == 1 and e[2][0].found and e[2][0].room_id == room_id, "rooms_received: %s" % [e[2]])
	e = await reply(rb, "users_found", b.get_users(PackedStringArray(["alice", "nobody"]), true), "bob asks for users")
	if not e.is_empty():
		check(e[2].size() == 2 and e[2][0].online and e[2][0].room_id == room_id and not e[2][1].online, "users_found: %s" % [e[2]])

	# Scores.
	e = await reply(ra, "score_recorded", a.record_score(7, 1500), "alice records 1500")
	if not e.is_empty():
		check(e[2] == 1, "alice's rank is 1")
	e = await reply(rb, "score_recorded", b.record_score(7, 900, OpenNetClient.ORDER_HIGHER_BEST, "gg".to_utf8_buffer()), "bob records 900")
	if not e.is_empty():
		check(e[2] == 2, "bob's rank is 2")
	e = await reply(ra, "ranking_received", a.get_ranking(7, 1, 10), "alice reads the ranking")
	if not e.is_empty():
		var rows: Array = e[3]
		check(e[2] == 2 and rows.size() == 2 and rows[0].name == "alice" and rows[0].score == 1500 and rows[1].name == "bob"
			and rows[1].score == 900 and rows[1].comment.get_string_from_utf8() == "gg" and rows[0].rank == 1, "ranking: %s" % [rows])
	e = await reply(rb, "ranking_received", b.get_ranking_by_id(7, PackedStringArray(["alice"])), "bob reads alice's rank")
	if not e.is_empty():
		check(e[3].size() == 1 and e[3][0].rank == 1 and e[3][0].score == 1500, "ranking by id: %s" % [e[3]])

	# Leave, then rejoin and be kicked.
	await reply(rb, "request_completed", b.leave_room(room_id), "bob leaves")
	if await wait_for(func(): return ra.has("member_left", func(x): return x[1] == room_id and x[2] == 2), "alice sees bob leave"):
		check(ra.first("member_left")[3] == 1, "alice is still the owner")
	e = await reply(rb, "room_joined", b.join_room(room_id), "bob joins again")
	if e.is_empty():
		return
	var bob_id: int = e[2].my_member
	await reply(ra, "request_completed", a.kick_member(room_id, bob_id), "alice kicks bob")
	await wait_for(func(): return rb.has("kicked", func(x): return x[1] == room_id), "bob is told he was kicked")
	await wait_for(func(): return ra.has("member_left", func(x): return x[2] == bob_id), "alice sees the kick as member_left")

	# Lower to the cap: a room asked for 255 members is made with the server's -max-room-members (16 by default), and
	# room_joined's max is the size the room got, not the size asked.
	e = await reply(rb, "room_joined", b.create_room(255), "bob creates a room of 255")
	if not e.is_empty():
		check(e[2].max == 16 and e[2].owner == e[2].my_member, "the room of 255 got the cap, 16: %s" % e[2])

	# Caps on request, the round trip, and a clean disconnect.
	e = await reply(ra, "caps_received", a.get_server_caps(), "alice asks for caps")
	if not e.is_empty():
		check(int(e[2]) & OpenNetClient.CAP_SCORES != 0, "caps_received: %d %s" % [e[2], e[3]])
	check(a.get_rtt_ms() >= 0, "round trip measured: %d ms" % a.get_rtt_ms())
	b.disconnect_from_server()
	check(b.get_state() == OpenNetClient.STATE_DISCONNECTED and b.create_room(2) == OpenNetClient.E_NOT_CONNECTED,
		"after disconnect_from_server, requests give E_NOT_CONNECTED")
