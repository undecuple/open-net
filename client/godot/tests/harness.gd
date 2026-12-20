# SPDX-License-Identifier: MIT (see LICENSE)
# The base of every headless test: run with
#   godot --headless --path client/godot/tests --script res://test_<name>.gd -- <arguments>
# A test extends this script and overrides run(). Every wait is bounded (wait_for, and a whole-test deadline), and the
# process exits 0 when every check passed, 1 otherwise. Prints "ok" or "FAIL" per check and one RESULT line.
extends SceneTree

const TITLE := "DEVL00001_00"
const HOST := "127.0.0.1"

var pollers: Array = []      # OpenNetClient, OpenNetRoom and OpenNetLockstep objects that pump() polls every frame
var failed := false
var deadline_ms := 0


func _initialize() -> void:
	deadline_ms = Time.get_ticks_msec() + 90000
	_main.call_deferred()


func _main() -> void:
	await run(OS.get_cmdline_user_args())
	for p in pollers:
		if p is OpenNetClient:
			p.disconnect_from_server()
		elif p is OpenNetRoom or p is OpenNetLockstep:
			p.close()
	pollers.clear()
	print("RESULT ", "FAIL" if failed else "PASS")
	quit(1 if failed else 0)


## Overridden by each test.
func run(_args: PackedStringArray) -> void:
	pass


func check(cond: bool, what: String) -> bool:
	if cond:
		print("ok   ", what)
	else:
		printerr("FAIL ", what)
		failed = true
	return cond


## Polls every object in pollers once.
func pump() -> void:
	for p in pollers:
		p.poll()
	OS.delay_msec(1)


## Pumps frames until cond returns true; false (and a failed check) after ms milliseconds or the test's deadline.
func wait_for(cond: Callable, what: String, ms := 10000) -> bool:
	var end := mini(Time.get_ticks_msec() + ms, deadline_ms)
	while not cond.call():
		if Time.get_ticks_msec() > end:
			check(false, "in time: " + what)
			return false
		pump()
		await process_frame
	return true


func wait_file(path: String, ms := 20000) -> bool:
	return await wait_for(func(): return FileAccess.file_exists(path), "file " + path.get_file(), ms)


func write_file(path: String, text: String) -> void:
	var f := FileAccess.open(path, FileAccess.WRITE)
	f.store_string(text)
	f.close()


## Records every signal an object sends, in order, as [name, arg...].
class Rec:
	var events: Array = []

	func watch(obj: Object) -> Rec:
		for s in obj.get_signal_list():
			var n: int = s["args"].size()
			if n <= 4:
				obj.connect(s["name"], Callable(self, "_h%d" % n).bind(s["name"]))
		return self

	func _h0(name): events.append([name])
	func _h1(a, name): events.append([name, a])
	func _h2(a, b, name): events.append([name, a, b])
	func _h3(a, b, c, name): events.append([name, a, b, c])
	func _h4(a, b, c, d, name): events.append([name, a, b, c, d])

	## The first event called name for which pred (given the event) is true; [] if none.
	func first(name: String, pred := Callable()) -> Array:
		for e in events:
			if e[0] == name and (pred.is_null() or pred.call(e)):
				return e
		return []

	func has(name: String, pred := Callable()) -> bool:
		return not first(name, pred).is_empty()

	## The reply event (name) to request id; [] if it has not come.
	func reply(name: String, id: int) -> Array:
		return first(name, func(e): return e[1] == id)

	func count(name: String) -> int:
		var n := 0
		for e in events:
			if e[0] == name:
				n += 1
		return n
