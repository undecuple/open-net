# SPDX-License-Identifier: MIT (see LICENSE)
# Game-traffic demo: OpenNetRoom (the room kit). Host a room and show its 8-symbol code, or join one by code; every frame
# each player broadcasts its position as one 9-byte datagram, and the others draw it. "Add a bot" joins the same room
# from this process with a second OpenNetRoom (its own UDP socket), so one copy of the demo shows a link and traffic.
# Arrow keys move your dot. The list shows each member's path (direct or relay) and round trip.
#
# Command line (after --): --auto hosts and adds a bot by itself; --relay forces the relay; --shot=<file.png> saves a
# screenshot once both links are up and quits; --server=<host:port> and --name=<name> set those fields.
extends Control

const TITLE := "DEVL00001_00"
const TAG_POS := 0x50   # 'P': x f32, y f32

var room := OpenNetRoom.new()
var bot: OpenNetRoom = null
var key := "open-net demo build 1".sha256_buffer()   # the compat key: members with another build are not linked
var me := Vector2(200, 200)
var bot_angle := 0.0
var positions := {}   # member id -> Vector2
var names := {}       # member id -> name
var args := {}
var shot_taken := false

var server_edit := LineEdit.new()
var name_edit := LineEdit.new()
var code_edit := LineEdit.new()
var relay_check := CheckBox.new()
var info := Label.new()
var members_label := Label.new()
var field := Control.new()


func _ready() -> void:
	for a in OS.get_cmdline_user_args():
		var kv := a.trim_prefix("--").split("=", true, 1)
		args[kv[0]] = kv[1] if kv.size() > 1 else ""
	_build_ui()
	room.room_ready.connect(_on_room_ready)
	room.room_failed.connect(func(code, message): info.text = "failed (%d): %s" % [code, message])
	room.room_closed.connect(func(code, message): info.text = "room closed (%d): %s" % [code, message])
	room.member_joined.connect(func(id, n): names[id] = n)
	room.member_left.connect(_on_member_left)
	room.member_incompatible.connect(func(_id, n, _why): info.text = n + " runs another build")
	room.datagram_received.connect(_on_datagram)
	if args.has("auto"):
		relay_check.button_pressed = args.has("relay")
		_host_pressed()


func _build_ui() -> void:
	var v := VBoxContainer.new()
	v.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	v.offset_left = 12
	v.offset_top = 12
	v.offset_right = -12
	v.offset_bottom = -12
	add_child(v)
	var title := Label.new()
	title.text = "open-net game traffic (OpenNetRoom)"
	title.add_theme_font_size_override("font_size", 22)
	v.add_child(title)
	var row := HBoxContainer.new()
	v.add_child(row)
	server_edit.text = args.get("server", "127.0.0.1:36100")
	server_edit.custom_minimum_size.x = 180
	name_edit.text = args.get("name", "player%d" % (randi() % 1000))
	code_edit.placeholder_text = "code"
	code_edit.custom_minimum_size.x = 110
	relay_check.text = "relay only"
	row.add_child(server_edit)
	row.add_child(name_edit)
	row.add_child(_button("Host", _host_pressed))
	row.add_child(code_edit)
	row.add_child(_button("Join", _join_pressed))
	row.add_child(relay_check)
	row.add_child(_button("Add a bot", _add_bot))
	row.add_child(_button("Leave", _leave_pressed))
	row.add_child(_button("Lobby demo", func(): get_tree().change_scene_to_file("res://lobby.tscn")))
	info.add_theme_font_size_override("font_size", 18)
	v.add_child(info)
	var h := HBoxContainer.new()
	h.size_flags_vertical = Control.SIZE_EXPAND_FILL
	v.add_child(h)
	field.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	field.clip_contents = true
	field.draw.connect(_draw_field)
	h.add_child(field)
	members_label.custom_minimum_size.x = 300
	members_label.size_flags_vertical = Control.SIZE_SHRINK_BEGIN
	h.add_child(members_label)


func _button(text: String, on_press: Callable) -> Button:
	var b := Button.new()
	b.text = text
	b.pressed.connect(on_press)
	return b


func _options() -> Dictionary:
	return {"title": TITLE, "compat_key": key, "max_members": 8,
		"relay": OpenNetRoom.RELAY_ONLY if relay_check.button_pressed else OpenNetRoom.RELAY_FALLBACK}


func _server() -> Array:
	var parts := server_edit.text.rsplit(":", true, 1)
	return [parts[0], int(parts[1]) if parts.size() == 2 else 36100]


func _host_pressed() -> void:
	var s := _server()
	var rc := room.host_room(s[0], s[1], name_edit.text, _options())
	info.text = "connecting..." if rc == OK else OpenNetRoom.error_text(rc)


func _join_pressed() -> void:
	var s := _server()
	var rc := room.join_room(s[0], s[1], name_edit.text, code_edit.text, _options())
	info.text = "joining..." if rc == OK else OpenNetRoom.error_text(rc)


func _leave_pressed() -> void:
	room.close()
	if bot:
		bot.close()
		bot = null
	positions.clear()
	info.text = "left the room"


func _add_bot() -> void:
	if bot or room.get_state() != OpenNetRoom.STATE_IN_ROOM:
		return
	var s := _server()
	bot = OpenNetRoom.new()
	bot.join_room(s[0], s[1], "bot%d" % (randi() % 1000), room.get_room_text(), _options())


func _on_room_ready(text: String) -> void:
	info.text = "in the room, code %s  (others join with it)" % text if room.is_owner() else "in the room " + text
	if args.has("auto"):
		_add_bot()


func _on_member_left(id: int, _name: String) -> void:
	positions.erase(id)
	names.erase(id)


func _on_datagram(member_id: int, data: PackedByteArray) -> void:
	if data.size() == 9 and data[0] == TAG_POS:
		positions[member_id] = Vector2(data.decode_float(1), data.decode_float(5))


func _position_datagram(p: Vector2) -> PackedByteArray:
	var d := PackedByteArray()
	d.resize(9)
	d[0] = TAG_POS
	d.encode_float(1, p.x)
	d.encode_float(5, p.y)
	return d


func _process(delta: float) -> void:
	room.poll()   # the kit's timers, its events as signals, and received datagrams: every frame
	var dir := Input.get_vector("ui_left", "ui_right", "ui_up", "ui_down")
	me = (me + dir * 240.0 * delta).clamp(Vector2(10, 10), field.size - Vector2(10, 10))
	if room.get_state() == OpenNetRoom.STATE_IN_ROOM:
		room.broadcast(_position_datagram(me))
	if bot:
		bot.poll()
		if bot.get_state() == OpenNetRoom.STATE_IN_ROOM:
			bot_angle += delta
			bot.broadcast(_position_datagram(field.size / 2 + Vector2(cos(bot_angle), sin(bot_angle)) * 120.0))
	_update_members()
	field.queue_redraw()
	if args.has("shot") and not shot_taken and _links_up() >= 1 and positions.size() >= 1:
		shot_taken = true
		_screenshot.call_deferred(args["shot"])


func _links_up() -> int:
	var n := 0
	for m in room.get_members():
		if m.path == "direct" or m.path == "relay":
			n += 1
	return n


func _update_members() -> void:
	var lines := ["state: " + ["connecting", "in room", "failed"][room.get_state()] if room.get_state() >= 0 else "state: idle"]
	if room.get_state() == OpenNetRoom.STATE_IN_ROOM:
		lines.append("me: member %d%s" % [room.get_my_id(), " (owner)" if room.is_owner() else ""])
	for m in room.get_members():
		lines.append("%s  #%d  %s  %s" % [m.name, m.member_id, m.path, ("%d ms" % m.rtt_ms) if m.rtt_ms >= 0 else "-"])
	members_label.text = "\n".join(lines)


func _draw_field() -> void:
	field.draw_rect(Rect2(Vector2.ZERO, field.size), Color(0.1, 0.11, 0.13))
	var font := ThemeDB.fallback_font
	field.draw_circle(me, 10, Color(0.35, 0.8, 0.45))
	field.draw_string(font, me + Vector2(14, 5), "me", HORIZONTAL_ALIGNMENT_LEFT, -1, 16)
	for id in positions:
		var p: Vector2 = positions[id]
		field.draw_circle(p, 10, Color(0.9, 0.55, 0.3))
		field.draw_string(font, p + Vector2(14, 5), names.get(id, "#%d" % id), HORIZONTAL_ALIGNMENT_LEFT, -1, 16)


func _screenshot(path: String) -> void:
	await get_tree().create_timer(1.5).timeout   # a few round trips, so the list shows them
	await RenderingServer.frame_post_draw
	get_viewport().get_texture().get_image().save_png(path)
	_leave_pressed()
	get_tree().quit()
