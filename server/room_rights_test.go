package main

import (
	"testing"
	"time"
)

// Rights and size checks on the room requests that carry a blob (ROOM_MESSAGE, JOIN_ROOM, JOIN_BY_CODE), found
// uncovered by `go test -cover`: who may send into a room, and that an oversize blob is refused before anything is
// joined or delivered.

func messageBody(room uint64, to uint16, data []byte) []byte {
	w := &writer{}
	w.u64(room)
	w.u16(to)
	w.blob(data)
	return w.b
}

func joinBody(room uint64, member []byte) []byte {
	w := &writer{}
	w.u64(room)
	w.blob(member)
	return w.b
}

func codeBody(code string, member []byte) []byte {
	w := &writer{}
	w.str(code, 8)
	w.blob(member)
	return w.b
}

// hearsNothing reports whether c gets no frame for a short while.
func hearsNothing(c *tc) bool {
	c.conn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	_, _, err := readPacket(c.conn)
	return err != nil
}

// ROOM_MESSAGE needs a seat in the room: a player outside it, a room of another title and an unknown room all get
// ERROR 5, and nobody in the room hears anything.
func TestRoomMessageNeedsMembership(t *testing.T) {
	addr := start(t)
	alice := dial(t, addr, "NPWR00001_00", "alice", 3658)
	bob := dial(t, addr, "NPWR00001_00", "bob", 3659)
	other := dial(t, addr, "NPWR00002_00", "carol", 3660)
	room := roomOf(t, alice)
	for name, c := range map[string]*tc{"same title, not a member": bob, "another title": other} {
		if got := call(c, msgRoomMessage, messageBody(room, 0, []byte("hi"))).errCode(t); got != errNotInRoom {
			t.Errorf("%s: ERROR %d, want %d (not in room)", name, got, errNotInRoom)
		}
	}
	if got := call(alice, msgRoomMessage, messageBody(room+1000, 0, []byte("hi"))).errCode(t); got != errNotInRoom {
		t.Errorf("unknown room: ERROR %d, want %d", got, errNotInRoom)
	}
	if !hearsNothing(alice) {
		t.Error("the member heard a message from outside the room")
	}
	// once bob is in, the same message is delivered
	if rt, _ := bob.call(msgJoinRoom, joinBody(room, nil)); rt != msgRoomJoined {
		t.Fatalf("bob's join: 0x%02X", rt)
	}
	drain(alice)
	if rt, _ := bob.call(msgRoomMessage, messageBody(room, 0, []byte("hi"))); rt != msgOK {
		t.Fatalf("member's message: 0x%02X", rt)
	}
	if rt, _ := alice.read(); rt != msgRoomMsg {
		t.Errorf("member did not receive ROOM_MSG, got 0x%02X", rt)
	}
	// a member that left may not send any more
	if rt, _ := bob.call(msgLeaveRoom, func() []byte { w := &writer{}; w.u64(room); return w.b }()); rt != msgOK {
		t.Fatalf("leave: 0x%02X", rt)
	}
	if got := call(bob, msgRoomMessage, messageBody(room, 0, []byte("hi"))).errCode(t); got != errNotInRoom {
		t.Errorf("after leaving: ERROR %d, want %d", got, errNotInRoom)
	}
}

// A blob over 4096 bytes is ERROR 1 for ROOM_MESSAGE, JOIN_ROOM and JOIN_BY_CODE, one at 4096 is accepted, and a refused
// request leaves nothing behind: no message delivered, no seat taken, no miss counted against the code.
func TestRoomBlobsOverTheLimitAreRefused(t *testing.T) {
	addr := start(t)
	alice := dial(t, addr, "NPWR00001_00", "alice", 3658)
	bob := dial(t, addr, "NPWR00001_00", "bob", 3659)
	room := roomOf(t, alice)
	big, edge := make([]byte, maxRoomBlob+1), make([]byte, maxRoomBlob)

	if got := call(alice, msgRoomMessage, messageBody(room, 0, big)).errCode(t); got != errBadRequest {
		t.Errorf("ROOM_MESSAGE of %d bytes: ERROR %d, want 1", len(big), got)
	}
	if rt, _ := alice.call(msgRoomMessage, messageBody(room, 0, edge)); rt != msgOK {
		t.Errorf("ROOM_MESSAGE of %d bytes: 0x%02X, want OK", len(edge), rt)
	}

	if got := call(bob, msgJoinRoom, joinBody(room, big)).errCode(t); got != errBadRequest {
		t.Errorf("JOIN_ROOM with %d bytes of member data: ERROR %d, want 1", len(big), got)
	}
	if !hearsNothing(alice) {
		t.Error("a refused JOIN_ROOM told the room about a member")
	}

	rt, r := alice.call(msgSetRoomAccess, func() []byte { w := &writer{}; w.u64(room); w.u8(1); return w.b }())
	if rt != msgRoomAccess {
		t.Fatalf("SET_ROOM_ACCESS: 0x%02X", rt)
	}
	r.u8()
	code := r.str(8)
	if got := call(bob, msgJoinByCode, codeBody(code, big)).errCode(t); got != errBadRequest {
		t.Errorf("JOIN_BY_CODE with %d bytes of member data: ERROR %d, want 1", len(big), got)
	}
	for i := 0; i < maxCodeMisses+2; i++ { // none of those refusals counted as a wrong code
		if got := call(bob, msgJoinByCode, codeBody(code, big)).errCode(t); got != errBadRequest {
			t.Fatalf("attempt %d: ERROR %d, want 1", i, got)
		}
	}
	if rt, _ := bob.call(msgJoinByCode, codeBody(code, edge)); rt != msgRoomJoined {
		t.Errorf("JOIN_BY_CODE with %d bytes: 0x%02X, want ROOM_JOINED (the connection was cut or counted?)", len(edge), rt)
	}
}
