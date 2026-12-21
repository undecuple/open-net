# SPDX-License-Identifier: MIT (see LICENSE)
# Game traffic through the room kit, one side per process (each OpenNetRoom owns one UDP socket). run.sh starts the
# host, then the joiner, with the same folder for their hand-offs:
#   godot ... --script res://test_room_peer.gd -- host <port> <folder> <fallback|only> <direct|relay>
#   godot ... --script res://test_room_peer.gd -- join <port> <folder> <fallback|only> <direct|relay>
# The host shows its code (written to <folder>/code), the joiner joins by it; each side waits for the link, checks the
# path it expects, sends 100 datagrams (the host with send, the joiner with broadcast) and receives the other's 100.
# Then the joiner leaves and the host must see member_left.
extends "res://harness.gd"

const COUNT := 100


func make_datagram(tag: int, seq: int) -> PackedByteArray:
	var d := PackedByteArray()
	d.resize(64)
	d.fill(seq & 0xFF)
	d[0] = tag
	d.encode_u16(1, seq)
	return d


func run(args: PackedStringArray) -> void:
	var role := args[0]
	var port := int(args[1])
	var dir := args[2]
	var relay := OpenNetRoom.RELAY_ONLY if args[3] == "only" else OpenNetRoom.RELAY_FALLBACK
	var expect := args[4]
	var suffix := "r" if args[3] == "only" else "d"
	var opts := {"title": TITLE, "compat_key": "open-net godot test build".sha256_buffer(), "relay": relay, "max_members": 4}

	var room := OpenNetRoom.new()
	var rr := Rec.new().watch(room)
	pollers = [room]
	var got := {}   # seq -> true, for the other side's datagrams
	var mine := 0x48 if role == "host" else 0x4A   # 'H' or 'J'
	var theirs := 0x4A if role == "host" else 0x48
	var bad := [0]
	room.datagram_received.connect(func(member_id: int, data: PackedByteArray):
		if data.size() == 64 and data[0] == theirs:
			got[data.decode_u16(1)] = true
		else:
			bad[0] += 1)

	if role == "host":
		check(room.host_room(HOST, port, "host-" + suffix, opts) == OK, "host starts")
	else:
		if not await wait_file(dir.path_join("code")):
			return
		var code := FileAccess.get_file_as_string(dir.path_join("code")).strip_edges()
		check(room.join_room(HOST, port, "join-" + suffix, code.to_lower(), opts) == OK, "joiner starts with code " + code)
	check(room.get_state() == OpenNetRoom.STATE_CONNECTING, "the call returned while connecting")
	if not await wait_for(func(): return rr.has("room_ready") or rr.has("room_failed"), "in the room", 20000):
		return
	if not check(rr.has("room_ready"), "room_ready: %s" % [rr.events]):
		return
	if role == "host":
		var text: String = rr.first("room_ready")[1]
		check(text.length() == OpenNetRoom.CODE_LEN and text == room.get_code() and room.is_owner(), "host shows code " + text)
		write_file(dir.path_join("code"), text)

	# The link to the other side.
	if not await wait_for(func(): return rr.has("member_linked"), "the other member is linked", 20000):
		return
	var linked := rr.first("member_linked")
	var peer: int = linked[1]
	check(OpenNetRoom.link_name(linked[3]) == expect, "member_linked path is %s (expected %s)" % [OpenNetRoom.link_name(linked[3]), expect])
	check(rr.has("member_joined", func(e): return e[1] == peer), "member_joined came first")
	check(room.get_member_count() == 1 and room.get_member(peer).path == expect, "get_member: %s" % room.get_member(peer))
	check(room.get_max_members() == 4, "get_max_members is the room's size from the server: %d" % room.get_max_members())
	if role == "join":
		check(peer == room.get_owner_id() and not room.is_owner(), "the joiner's peer is the owner")

	# 100 datagrams each way.
	var sent := 0
	var dropped := 0
	var seq := 0
	while seq < COUNT:
		for i in 10:
			var d := make_datagram(mine, seq)
			var r := room.send(peer, d) if role == "host" else room.broadcast(d)
			if r == 1:
				sent += 1
			else:
				dropped += 1
			seq += 1
		pump()
		await process_frame
	check(sent == COUNT and dropped == 0, "%d datagrams sent (%d not)" % [sent, dropped])
	await wait_for(func(): return got.size() == COUNT, "the other side's %d datagrams" % COUNT, 15000)
	check(got.size() == COUNT and bad[0] == 0, "received %d of %d, %d unexpected" % [got.size(), COUNT, bad[0]])
	await wait_for(func(): return room.get_rtt_ms(peer) >= 0, "a round trip on the link", 5000)
	check(room.get_link(peer) == (OpenNetRoom.LINK_RELAY if expect == "relay" else OpenNetRoom.LINK_DIRECT),
		"the link is still %s; rtt %d ms" % [expect, room.get_rtt_ms(peer)])

	write_file(dir.path_join(role + "-done"), "ok")
	if role == "join":
		# Leave only once the host has everything, so its count is not cut short.
		await wait_file(dir.path_join("host-done"))
		room.close()
		check(room.get_state() == OpenNetRoom.STATE_IDLE, "closed")
	else:
		if await wait_for(func(): return rr.has("member_left", func(e): return e[1] == peer), "the joiner's leave", 15000):
			check(room.get_member_count() == 0 and room.get_member(peer).is_empty(), "the member is gone")
