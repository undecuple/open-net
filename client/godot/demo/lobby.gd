# SPDX-License-Identifier: MIT (see LICENSE)
# Lobby demo: OpenNetClient against `open-net dev`. Connect, create or find a room, join it, chat, keep a score.
# Everything comes back as signals from client.poll(), called every frame in _process.
#
# Command line (after --): --auto runs connect, create, message and score by itself; --shot=<file.png> saves a
# screenshot once that is done and quits; --server=<host:port> and --name=<name> set those fields.
extends Control

const TITLE := "DEVL00001_00"   # a development title: open-net dev accepts it, public servers do not
const BOARD := 1

var client := OpenNetClient.new()
var room_id := 0
var rooms: Array = []

var server_edit := LineEdit.new()
var name_edit := LineEdit.new()
var room_list := ItemList.new()
var message_edit := LineEdit.new()
var log_view := RichTextLabel.new()
var status := Label.new()
var args := {}


func _ready() -> void:
	for a in OS.get_cmdline_user_args():
		var kv := a.trim_prefix("--").split("=", true, 1)
		args[kv[0]] = kv[1] if kv.size() > 1 else ""
	_build_ui()
	client.connected.connect(_on_connected)
	client.connect_failed.connect(func(code, message): _log("[color=red]connect failed[/color] %d: %s" % [code, message]))
	client.disconnected.connect(_on_disconnected)
	client.error.connect(func(id, code, message): _log("[color=red]request %d failed[/color] (error %d): %s" % [id, code, message]))
	client.room_joined.connect(_on_room_joined)
	client.rooms_found.connect(_on_rooms_found)
	client.member_joined.connect(func(_room, m): _log("%s joined (member %d)" % [m.name, m.member_id]))
	client.member_left.connect(func(_room, member, _owner): _log("member %d left" % member))
	client.room_message.connect(func(_room, from, _to, data): _log("[b]member %d:[/b] %s" % [from, data.get_string_from_utf8()]))
	client.room_data.connect(func(_room, which, data): _log("room data %d: %s" % [which, data.get_string_from_utf8()]))
	client.kicked.connect(_on_kicked)
	client.score_recorded.connect(_on_score_recorded)
	client.ranking_received.connect(_on_ranking)
	client.notice.connect(func(text, _seconds): _log("[color=yellow]server notice:[/color] " + text))
	if args.has("auto"):
		_connect_pressed()


func _process(_delta: float) -> void:
	client.poll()   # replies, pushes and heartbeats: call it every frame
	status.text = ["disconnected", "connecting...", "connected"][client.get_state()]
	if room_id:
		status.text += "  |  room %d" % room_id
	if client.get_state() == OpenNetClient.STATE_CONNECTED:
		status.text += "  |  rtt %d ms" % client.get_rtt_ms()


func _build_ui() -> void:
	var margin := MarginContainer.new()
	margin.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	for side in ["left", "right", "top", "bottom"]:
		margin.add_theme_constant_override("margin_" + side, 12)
	add_child(margin)
	var v := VBoxContainer.new()
	margin.add_child(v)
	var title := Label.new()
	title.text = "open-net lobby (OpenNetClient)"
	title.add_theme_font_size_override("font_size", 22)
	var top := HBoxContainer.new()
	top.add_theme_constant_override("separation", 24)
	v.add_child(top)
	top.add_child(title)
	top.add_child(status)

	var row := HBoxContainer.new()
	v.add_child(row)
	server_edit.text = args.get("server", "127.0.0.1:36100")
	server_edit.custom_minimum_size.x = 200
	name_edit.text = args.get("name", "player%d" % (randi() % 1000))
	name_edit.custom_minimum_size.x = 140
	row.add_child(_label("Server"))
	row.add_child(server_edit)
	row.add_child(_label("Name"))
	row.add_child(name_edit)
	row.add_child(_button("Connect", _connect_pressed))
	row.add_child(_button("Disconnect", _disconnect_pressed))

	row = HBoxContainer.new()
	v.add_child(row)
	row.add_child(_button("Create room", func(): client.create_room(4, 0, "demo room".to_utf8_buffer())))
	row.add_child(_button("Search", func(): client.search_rooms()))
	row.add_child(_button("Join selected", _join_pressed))
	row.add_child(_button("Leave", _leave_pressed))
	row.add_child(_button("Score +100", func(): client.record_score(BOARD, 100 + randi() % 900)))
	row.add_child(_button("Game traffic demo", func(): get_tree().change_scene_to_file("res://game.tscn")))

	var split := HBoxContainer.new()
	split.size_flags_vertical = Control.SIZE_EXPAND_FILL
	v.add_child(split)
	room_list.custom_minimum_size.x = 300
	split.add_child(room_list)
	log_view.bbcode_enabled = true
	log_view.scroll_following = true
	log_view.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	split.add_child(log_view)

	row = HBoxContainer.new()
	v.add_child(row)
	message_edit.placeholder_text = "room message"
	message_edit.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	message_edit.text_submitted.connect(func(_t): _send_message())
	row.add_child(message_edit)
	row.add_child(_button("Send", _send_message))


func _label(text: String) -> Label:
	var l := Label.new()
	l.text = text
	return l


func _button(text: String, on_press: Callable) -> Button:
	var b := Button.new()
	b.text = text
	b.pressed.connect(on_press)
	return b


func _log(text: String) -> void:
	log_view.append_text(text + "\n")


func _disconnect_pressed() -> void:
	client.disconnect_from_server()
	room_id = 0


func _leave_pressed() -> void:
	if room_id:
		client.leave_room(room_id)
		room_id = 0


func _on_disconnected(_reason: int, message: String) -> void:
	_log("disconnected: " + message)
	room_id = 0


func _on_kicked(_room: int) -> void:
	_log("kicked from the room")
	room_id = 0


func _on_score_recorded(_id: int, rank: int) -> void:
	_log("score recorded: rank %d" % rank)
	client.get_ranking(BOARD)


func _connect_pressed() -> void:
	var parts := server_edit.text.rsplit(":", true, 1)
	var port := int(parts[1]) if parts.size() == 2 else 36100
	var rc := client.connect_to_server(parts[0], port, TITLE, name_edit.text, {"compat_key": "open-net-demo-1", "notices": true})
	_log("connecting to %s ..." % server_edit.text if rc == OK else "[color=red]%s[/color]" % OpenNetClient.error_text(rc))


func _on_connected(info: Dictionary) -> void:
	_log("connected: user %d, server %s" % [info.user_id, info.server_version])
	if not info.online_play_available:
		_log("[color=red]online play is unavailable on this server without a sign-in[/color]")
		return
	client.search_rooms()
	if args.has("auto"):
		client.create_room(4, 0, "demo room".to_utf8_buffer())


func _on_rooms_found(_id: int, found: Array, total: int) -> void:
	rooms = found
	room_list.clear()
	for r in found:
		room_list.add_item("%s's room  (%d/%d)  %d" % [r.owner, r.members, r.max, r.room_id])
	_log("%d room(s) found" % total)


func _join_pressed() -> void:
	var sel := room_list.get_selected_items()
	if sel.size() == 1:
		client.join_room(rooms[sel[0]].room_id)


func _on_room_joined(_id: int, room: Dictionary) -> void:
	room_id = room.room_id
	_log("in room %d as member %d, with %s" % [room_id, room.my_member, ", ".join(room.members.map(func(m): return m.name))])
	if args.has("auto"):
		client.send_room_message(room_id, "hello from the demo".to_utf8_buffer())
		client.set_room_data(room_id, OpenNetClient.ROOM_DATA_INTERNAL, "map=dust".to_utf8_buffer())
		client.record_score(BOARD, 4200)
		client.search_rooms()


func _send_message() -> void:
	if room_id and message_edit.text != "":
		client.send_room_message(room_id, message_edit.text.to_utf8_buffer())
		_log("[b]me:[/b] " + message_edit.text)
		message_edit.text = ""


func _on_ranking(_id: int, total: int, rows: Array) -> void:
	var lines := []
	for r in rows:
		lines.append("%d. %s %d" % [r.rank, r.name, r.score])
	_log("ranking (%d players): %s" % [total, ", ".join(lines)])
	if args.has("shot"):
		_screenshot.call_deferred(args["shot"])


func _screenshot(path: String) -> void:
	await get_tree().create_timer(0.5).timeout
	await RenderingServer.frame_post_draw
	get_viewport().get_texture().get_image().save_png(path)
	client.disconnect_from_server()
	get_tree().quit()
