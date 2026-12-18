package main

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"
)

// Tests for the "never trigger" rules of a title that has no timeout of its own: a request the server accepts and never answers
// hangs the player's lobby, a leave must be answered even for a room that is gone, a dead host must hand the room to a member
// the others know, and a player must hear nothing about a room it has left.

const (
	nvTitle = "NPWR00001_00"
	// answerWithin is the budget for an answer here: one second, far under the ten a title tolerates.
	answerWithin = time.Second
)

// rawRequest sends one frame with a request id and the body as given (no reply is waited for).
func rawRequest(t *testing.T, conn net.Conn, typ byte, req uint32, body []byte) {
	t.Helper()
	w := &writer{}
	w.u32(req)
	w.bytes(body)
	conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := writePacket(conn, typ, w.b); err != nil {
		t.Fatalf("write type 0x%02X: %v", typ, err)
	}
}

// awaitReply reads until a frame that is not a push arrives, or the budget ends. It reports the type, the request id the reply
// carries and whether there was one in time.
func awaitReply(conn net.Conn, within time.Duration) (typ byte, req uint32, ok bool) {
	deadline := time.Now().Add(within)
	for {
		conn.SetReadDeadline(deadline)
		t, p, err := readPacket(conn)
		if err != nil {
			return 0, 0, false
		}
		if t >= 0xA0 && t < 0xB0 { // a push has no request id
			continue
		}
		r := &reader{b: p}
		return t, r.u32(), r.err == nil
	}
}

// noReplyTypes are the requests the protocol answers with nothing: HEARTBEAT only.
var noReplyTypes = map[byte]bool{msgHeartbeat: true}

// Every request type from 0x00 to 0xFF, with four kinds of body, in three states (before HELLO, signed in and in no room, and
// the owner of a room), is answered with its own request id within a second. A server that kept quiet for any of them would
// leave a title that has no timeout waiting for ever.
func TestEveryRequestIsAnswered(t *testing.T) {
	bodies := map[string][]byte{
		"empty":    nil,
		"one byte": {1},
		"zeros":    make([]byte, 24),
		"ones": func() []byte {
			b := make([]byte, 64)
			for i := range b {
				b[i] = 0xFF
			}
			return b
		}(),
	}
	addr := start(t)
	failures := 0
	for _, state := range []string{"before hello", "no room", "owner of a room"} {
		for typ := 0; typ < 256; typ++ {
			if noReplyTypes[byte(typ)] || (state != "before hello" && typ == msgHello) {
				continue
			}
			for name, body := range bodies {
				conn, err := net.Dial("tcp", addr)
				if err != nil {
					t.Fatal(err)
				}
				switch state {
				case "no room", "owner of a room":
					c := helloConn(t, conn, nvTitle, "probe", 3658)
					if state == "owner of a room" {
						capCreate(t, c, 4, nil, nil, nil)
					}
				}
				rawRequest(t, conn, byte(typ), 777, body)
				rt, req, ok := awaitReply(conn, answerWithin)
				conn.Close()
				if !ok {
					t.Errorf("%s, type 0x%02X, %s body: no answer within %v", state, typ, name, answerWithin)
					if failures++; failures >= 5 {
						t.Fatal("stopping after 5 requests left unanswered")
					}
					continue
				}
				if req != 777 {
					t.Errorf("%s, type 0x%02X, %s body: the reply (0x%02X) carries request id %d, want 777", state, typ, name, rt, req)
				}
			}
		}
	}
}

// A frame too short to hold a request id cannot be answered (there is no id to put in the reply), and the server must not fall
// over on it: the connection still answers the next request.
func TestShortFrameThenARequest(t *testing.T) {
	addr := start(t)
	c := dial(t, addr, nvTitle, "short", 3658)
	for _, n := range []int{0, 1, 3} {
		if err := writePacket(c.conn, msgSearchRooms, make([]byte, n)); err != nil {
			t.Fatal(err)
		}
	}
	if rt, _ := c.call(msgSearchRooms, searchBody(0, 10)); rt != msgRoomList {
		t.Fatalf("after short frames: 0x%02X", rt)
	}
}

func leaveBody(room uint64) []byte {
	w := &writer{}
	w.u64(room)
	return w.b
}

// LeaveRoom is answered within a second whatever room it names, because a title sends it without checking whether the room is
// still there: an id nobody made, 0, the largest, another title's room, a room it was kicked from, a room already left, and a
// room that is gone because its last member left.
func TestLeaveRoomAlwaysAnswered(t *testing.T) {
	addr := start(t)
	a := dial(t, addr, nvTitle, "alice", 3658)
	b := dial(t, addr, nvTitle, "bob", 3659)
	other := dial(t, addr, "NPWR99999_00", "zed", 3660)
	roomA := capCreate(t, a, 4, nil, nil, nil)
	m2Join(t, b, roomA, nil)
	roomOther := capCreate(t, other, 4, nil, nil, nil)
	kicked := capCreate(t, a, 4, nil, nil, nil)
	m2Join(t, b, kicked, nil)
	gone := capCreate(t, b, 4, nil, nil, nil)

	// kick bob from `kicked`: KICK_MEMBER room u64 | member u16
	kb := &writer{}
	kb.u64(kicked)
	kb.u16(2)
	if rt, _ := a.call(msgKickMember, kb.b); rt == msgError {
		t.Fatalf("setup: kick refused")
	}

	leave := func(who string, c *tc, room uint64, body []byte) {
		t.Helper()
		if body == nil {
			body = leaveBody(room)
		}
		start := time.Now()
		rawRequest(t, c.conn, msgLeaveRoom, 4242, body)
		rt, req, ok := awaitReply(c.conn, answerWithin)
		if !ok || req != 4242 {
			t.Errorf("%s leaving room %d (%d-byte body): no answer within %v (type 0x%02X, id %d)", who, room, len(body), answerWithin, rt, req)
			return
		}
		if d := time.Since(start); d > answerWithin {
			t.Errorf("%s leaving room %d: answered after %v", who, room, d)
		}
	}
	leave("an unknown room", b, 987654321, nil)
	leave("room 0", b, 0, nil)
	leave("the largest id", b, ^uint64(0), nil)
	leave("another title's room", b, roomOther, nil)
	leave("a room it was kicked from", b, kicked, nil)
	leave("a short body", b, 0, []byte{1, 2, 3})
	leave("an empty body", b, 0, []byte{})
	leave("the room, for real", b, roomA, nil)
	leave("the room again", b, roomA, nil)
	leave("owner of a room, for real", b, gone, nil) // bob owns `gone` alone: the room goes away
	leave("the room that is gone", b, gone, nil)
	leave("a gone room from another member", a, gone, nil)
	if err := b.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	// the connection still works afterwards
	if rt, _ := b.call(msgSearchRooms, searchBody(0, 10)); rt != msgRoomList {
		t.Fatalf("after the leaves: 0x%02X", rt)
	}
}

// nvCreate makes a public room and returns its id and the creator's member id.
func nvCreate(t *testing.T, c *tc, max uint8) (room uint64, me uint16) {
	t.Helper()
	w := &writer{}
	w.u8(max)
	w.u32(0)
	w.blob(nil)
	w.blob(nil)
	w.blob(nil)
	rt, r := c.call(msgCreateRoom, w.b)
	if rt != msgRoomJoined {
		t.Fatalf("create: 0x%02X", rt)
	}
	room, me = r.u64(), r.u16()
	return room, me
}

// nvJoin joins a room and returns the joiner's member id and the owner's.
func nvJoin(t *testing.T, c *tc, room uint64) (me, owner uint16) {
	t.Helper()
	rt, r := c.call(msgJoinRoom, capJoinBody(room, nil))
	if rt != msgRoomJoined {
		t.Fatalf("join: 0x%02X", rt)
	}
	r.u64()
	return r.u16(), r.u16()
}

// A dead host (the connection just closes) is followed, for every member that stays, by one MEMBER_LEFT that names the host and
// a new owner who is one of the members still in the room; the new owner can then act as owner and the old one cannot. A title
// that gets a "host left" without an owner it knows loses the session.
func TestDeadHostHandsTheRoomToAKnownMember(t *testing.T) {
	addr := start(t)
	host := dial(t, addr, nvTitle, "host", 3658)
	a := dial(t, addr, nvTitle, "ann", 3659)
	b := dial(t, addr, nvTitle, "ben", 3660)
	room, hostID := nvCreate(t, host, 4)
	aID, _ := nvJoin(t, a, room)
	bID, _ := nvJoin(t, b, room)
	a.next(msgMemberJoined) // ben joined
	if len(a.pushes) != 0 || len(b.pushes) != 0 {
		t.Fatalf("stray pushes: %d and %d", len(a.pushes), len(b.pushes))
	}

	host.conn.Close() // the host dies
	for name, c := range map[string]*tc{"ann": a, "ben": b} {
		r := c.next(msgMemberLeft)
		gotRoom, gone, owner := r.u64(), r.u16(), r.u16()
		if gotRoom != room || gone != hostID {
			t.Errorf("%s: MEMBER_LEFT for room %d member %d, want room %d host %d", name, gotRoom, gone, room, hostID)
		}
		if owner != aID && owner != bID {
			t.Errorf("%s: the new owner %d is not a member (ann %d, ben %d)", name, owner, aID, bID)
		}
		if owner != aID { // the longest-standing member
			t.Errorf("%s: the new owner is %d, want the longest-standing member %d", name, owner, aID)
		}
	}
	// no second push for the same event
	a.conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if tp, _, err := readPacket(a.conn); err == nil {
		t.Errorf("ann got another push 0x%02X after MEMBER_LEFT", tp)
	}
	// the new owner acts as owner: SET_ROOM_DATA works for ann, not for ben
	setFlags := func(c *tc) byte {
		w := &writer{}
		w.u64(room)
		w.u8(2)
		w.blob([]byte{0, 0, 0, 1})
		rt, _ := c.call(msgSetRoomData, w.b)
		return rt
	}
	if rt := setFlags(b); rt != msgError {
		t.Errorf("a member who is not the owner could set room data: 0x%02X", rt)
	}
	a.conn.SetReadDeadline(time.Time{})
	if rt := setFlags(a); rt != msgOK {
		t.Errorf("the new owner could not set room data: 0x%02X", rt)
	}
	// then the new owner dies too: ben is told and takes over
	a.conn.Close()
	r := b.next(msgRoomData) // ben saw ann's flag change first
	_ = r
	r = b.next(msgMemberLeft)
	if gotRoom, gone, owner := r.u64(), r.u16(), r.u16(); gotRoom != room || gone != aID || owner != bID {
		t.Errorf("second death: room %d member %d owner %d, want %d, %d, %d", gotRoom, gone, owner, room, aID, bID)
	}
}

// pending reads everything that arrives within the wait and returns the push types.
func pending(c *tc, wait time.Duration) []byte {
	var types []byte
	for _, p := range c.pushes {
		types = append(types, p.t)
	}
	c.pushes = nil
	for {
		c.conn.SetReadDeadline(time.Now().Add(wait))
		tp, _, err := readPacket(c.conn)
		if err != nil {
			return types
		}
		types = append(types, tp)
	}
}

// A player who has left a room or been kicked from it hears nothing more about it: no room data, messages, joins or leaves. A
// title that gets events for a room it has left can crash or lose its session.
func TestNothingAboutARoomAfterLeavingIt(t *testing.T) {
	addr := start(t)
	host := dial(t, addr, nvTitle, "host", 3658)
	ann := dial(t, addr, nvTitle, "ann", 3659)
	ben := dial(t, addr, nvTitle, "ben", 3660)
	late := dial(t, addr, nvTitle, "late", 3661)
	room, _ := nvCreate(t, host, 8)
	nvJoin(t, ann, room)
	benID, _ := nvJoin(t, ben, room)
	pending(host, 100*time.Millisecond)
	pending(ann, 100*time.Millisecond)
	pending(ben, 100*time.Millisecond)

	lw := &writer{}
	lw.u64(room)
	if rt, _ := ann.call(msgLeaveRoom, lw.b); rt != msgOK {
		t.Fatalf("leave: 0x%02X", rt)
	}
	if got := pending(ben, 200*time.Millisecond); len(got) != 1 || got[0] != msgMemberLeft { // ben is still in the room: he is told ann left
		t.Fatalf("ben, after ann left: pushes %x, want one MEMBER_LEFT", got)
	}
	kw := &writer{}
	kw.u64(room)
	kw.u16(benID)
	if rt, _ := host.call(msgKickMember, kw.b); rt != msgOK {
		t.Fatalf("kick: 0x%02X", rt)
	}
	if got := pending(ben, 300*time.Millisecond); len(got) != 1 || got[0] != msgKicked {
		t.Fatalf("ben, after the kick: pushes %x, want only KICKED (0x%02X)", got, msgKicked)
	}
	pending(ann, 100*time.Millisecond) // nothing is owed to ann either; what she gets after the leave is tested below

	// the room carries on without them: room data, a message, a join and a leave
	dw := &writer{}
	dw.u64(room)
	dw.u8(0)
	dw.blob([]byte("new data"))
	if rt, _ := host.call(msgSetRoomData, dw.b); rt != msgOK {
		t.Fatalf("set room data: 0x%02X", rt)
	}
	mw := &writer{}
	mw.u64(room)
	mw.u16(0)
	mw.blob([]byte("hello"))
	if rt, _ := host.call(msgRoomMessage, mw.b); rt != msgOK {
		t.Fatalf("room message: 0x%02X", rt)
	}
	nvJoin(t, late, room)
	if rt, _ := late.call(msgLeaveRoom, lw.b); rt != msgOK {
		t.Fatalf("late leave: 0x%02X", rt)
	}
	if got := pending(ann, 400*time.Millisecond); len(got) != 0 {
		t.Errorf("ann, who left, got pushes %x for the room afterwards", got)
	}
	if got := pending(ben, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("ben, who was kicked, got pushes %x for the room afterwards", got)
	}
}

// Every push the server sends is one of the defined room pushes (the 0xA0 range of protocol.md): never a "start over" or a
// "stop", which end the whole online session of a title that has no recovery for them. The test drives every room action there is
// and checks the types that come back.
func TestOnlyDefinedPushesAreSent(t *testing.T) {
	addr := start(t)
	defined := map[byte]bool{msgMemberJoined: true, msgMemberLeft: true, msgRoomData: true, msgRoomMsg: true, msgKicked: true}
	host := dial(t, addr, nvTitle, "host", 3658)
	ann := dial(t, addr, nvTitle, "ann", 3659)
	ben := dial(t, addr, nvTitle, "ben", 3660)
	room, _ := nvCreate(t, host, 8)
	annID, _ := nvJoin(t, ann, room)
	benID, _ := nvJoin(t, ben, room)
	call := func(c *tc, typ byte, build func(*writer)) {
		w := &writer{}
		build(w)
		c.call(typ, w.b)
	}
	call(host, msgSetRoomData, func(w *writer) { w.u64(room); w.u8(0); w.blob([]byte("x")) })
	call(host, msgSetRoomData, func(w *writer) { w.u64(room); w.u8(1); w.blob([]byte("y")) })
	call(host, msgSetRoomData, func(w *writer) { w.u64(room); w.u8(2); w.blob([]byte{0, 0, 0, 3}) })
	call(ann, msgRoomMessage, func(w *writer) { w.u64(room); w.u16(0); w.blob([]byte("hi")) })
	call(host, msgSetRoomAccess, func(w *writer) { w.u64(room); w.u8(1) })
	call(host, msgSetRoomAccess, func(w *writer) { w.u64(room); w.u8(0) })
	call(host, msgKickMember, func(w *writer) { w.u64(room); w.u16(benID) })
	call(ann, msgLeaveRoom, func(w *writer) { w.u64(room) })
	_ = annID
	for name, c := range map[string]*tc{"host": host, "ann": ann, "ben": ben} {
		for _, tp := range pending(c, 150*time.Millisecond) {
			if !defined[tp] {
				t.Errorf("%s was sent push type 0x%02X, which is not a defined room push", name, tp)
			}
		}
	}
}

// A create or join that is refused leaves the player out of the room: no ghost member that the room still counts and the owner
// is told about. A title shows "could not join" for the error and carries on, so a ghost would take a seat for good.
func TestRefusedJoinLeavesNoGhost(t *testing.T) {
	addr := start(t)
	fullHost := dial(t, addr, nvTitle, "fullhost", 3658)
	openHost := dial(t, addr, nvTitle, "openhost", 3659)
	codeHost := dial(t, addr, nvTitle, "codehost", 3660)
	other := dial(t, addr, "NPWR99999_00", "zed", 3661)
	keyed := dial(t, addr, nvTitle, "keyed", 3662)
	m2Key(t, keyed, m2KeyOne)
	seeker := dial(t, addr, nvTitle, "seeker", 3663)

	full, _ := nvCreate(t, fullHost, 1)
	open, _ := nvCreate(t, openHost, 4)
	invite, _ := nvCreate(t, codeHost, 4)
	m2Code(t, codeHost, invite) // invite-only now
	foreign, _ := nvCreate(t, other, 4)

	for _, a := range []struct {
		name string
		c    *tc
		room uint64
	}{
		{"a full room", seeker, full},
		{"another title's room", seeker, foreign},
		{"a room that does not exist", seeker, 123456789},
		{"an invite-only room, by id", seeker, invite},
		{"a room with another compatibility key", keyed, open},
	} {
		rt, r := a.c.call(msgJoinRoom, capJoinBody(a.room, nil))
		if rt != msgError || r.u32() == 0 {
			t.Errorf("%s: join answered 0x%02X, want an error with a code", a.name, rt)
			continue
		}
		lw := &writer{}
		lw.u64(a.room)
		if rt, r := a.c.call(msgLeaveRoom, lw.b); rt != msgError || r.u32() != errNotInRoom {
			t.Errorf("%s: the refused player is in the room (leave answered 0x%02X)", a.name, rt)
		}
	}
	for name, h := range map[string]*tc{"the full room's owner": fullHost, "the open room's owner": openHost, "the invite-only room's owner": codeHost} {
		if got := pending(h, 150*time.Millisecond); len(got) != 0 {
			t.Errorf("%s was sent pushes %x for refused joins", name, got)
		}
	}
	// a refused create (max 0, then one past the per-player room limit) makes no room and puts the player in none
	listed := func() uint16 {
		rt, r := seeker.call(msgSearchRooms, searchBody(0, 50))
		if rt != msgRoomList {
			t.Fatalf("search: 0x%02X", rt)
		}
		return r.u16()
	}
	before := listed() // open only: the full and the invite-only rooms are not listed
	w := &writer{}
	w.u8(0)
	w.u32(0)
	w.blob(nil)
	w.blob(nil)
	w.blob(nil)
	if rt, _ := seeker.call(msgCreateRoom, w.b); rt != msgError {
		t.Errorf("create with max 0: 0x%02X, want an error", rt)
	}
	made := 0
	for i := 0; i < 20; i++ { // the server's room limit per player stops this loop
		w := &writer{}
		w.u8(4)
		w.u32(0)
		w.blob(nil)
		w.blob(nil)
		w.blob(nil)
		rt, _ := seeker.call(msgCreateRoom, w.b)
		if rt == msgError {
			break
		}
		made++
	}
	if made == 0 || made >= 20 {
		t.Fatalf("made %d rooms before a refusal", made)
	}
	if got := listed(); int(got) != int(before)+made {
		t.Errorf("rooms listed %d after %d made (and one refused), want %d: a refused create left a room", got, made, int(before)+made)
	}
}

// With many players asking at once every request is still answered well inside the ten seconds a title tolerates: 64 connections
// each create a room, search, join a neighbour's room and leave it, and no answer takes over two seconds.
func TestAnswersUnderConcurrentLoad(t *testing.T) {
	const players = 64
	s := NewServer(1000, false)
	s.maxPerAddr = 200 // every test player connects from loopback
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.Serve(ln)
	addr := ln.Addr().String()
	conns := make([]*tc, players)
	for i := range conns {
		conns[i] = dial(t, addr, nvTitle, fmt.Sprintf("p%02d", i), uint16(3000+i))
	}
	rooms := make([]uint64, players)
	var wg sync.WaitGroup
	var mu sync.Mutex
	slowest := time.Duration(0)
	var failures []string
	timed := func(c *tc, typ byte, body []byte) (byte, *reader) {
		begin := time.Now()
		c.req++
		w := &writer{}
		w.u32(c.req)
		w.bytes(body)
		if err := writePacket(c.conn, typ, w.b); err != nil {
			mu.Lock()
			failures = append(failures, err.Error())
			mu.Unlock()
			return 0, &reader{}
		}
		for {
			c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			rt, p, err := readPacket(c.conn)
			if err != nil {
				mu.Lock()
				failures = append(failures, fmt.Sprintf("type 0x%02X: no answer in 5 s", typ))
				mu.Unlock()
				return 0, &reader{}
			}
			if rt >= 0xA0 && rt < 0xB0 {
				continue
			}
			mu.Lock()
			if d := time.Since(begin); d > slowest {
				slowest = d
			}
			mu.Unlock()
			r := &reader{b: p}
			r.u32()
			return rt, r
		}
	}
	// step 1: everyone makes a room; step 2: everyone searches and joins the next player's room, then leaves it
	for step := 0; step < 2; step++ {
		for i := range conns {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				c := conns[i]
				if step == 0 {
					w := &writer{}
					w.u8(4)
					w.u32(0)
					w.blob(nil)
					w.blob(nil)
					w.blob(nil)
					if rt, r := timed(c, msgCreateRoom, w.b); rt == msgRoomJoined {
						rooms[i] = r.u64()
					}
					return
				}
				timed(c, msgSearchRooms, searchBody(0, 100))
				next := rooms[(i+1)%players]
				timed(c, msgJoinRoom, capJoinBody(next, nil))
				timed(c, msgLeaveRoom, leaveBody(next))
			}(i)
		}
		wg.Wait()
	}
	for _, f := range failures {
		t.Error(f)
	}
	if slowest > 2*time.Second {
		t.Errorf("the slowest answer took %v", slowest)
	}
	t.Logf("slowest answer: %v", slowest)
}
