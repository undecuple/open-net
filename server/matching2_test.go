package main

import (
	"net"
	"testing"
	"time"
)

// Tests for SET_MEMBER_DATA, GET_ROOMS_EXTERNAL and GET_USERS (matching2.go).

const (
	m2Title  = "NPWR00001_00"
	m2Other  = "NPWR99999_00"
	m2KeyOne = "build-one"
)

// m2Key sets a connection's compatibility key.
func m2Key(t *testing.T, c *tc, key string) {
	t.Helper()
	w := &writer{}
	w.blob([]byte(key))
	if rt, _ := c.call(msgSetCompatKey, w.b); rt != msgOK {
		t.Fatalf("set compat key: got 0x%02X", rt)
	}
}

// m2Code makes a room invite-only and returns its code.
func m2Code(t *testing.T, owner *tc, room uint64) string {
	t.Helper()
	w := &writer{}
	w.u64(room)
	w.u8(accessCode)
	rt, r := owner.call(msgSetRoomAccess, w.b)
	if rt != msgRoomAccess {
		t.Fatalf("set access: got 0x%02X", rt)
	}
	r.u8()
	return r.str(codeLen)
}

func m2JoinByCode(t *testing.T, c *tc, code string) {
	t.Helper()
	w := &writer{}
	w.str(code, codeLen)
	w.blob(nil)
	if rt, _ := c.call(msgJoinByCode, w.b); rt != msgRoomJoined {
		t.Fatalf("join by code: got 0x%02X", rt)
	}
}

func m2Join(t *testing.T, c *tc, room uint64, data []byte) {
	t.Helper()
	if rt, _ := c.call(msgJoinRoom, capJoinBody(room, data)); rt != msgRoomJoined {
		t.Fatalf("join: got 0x%02X", rt)
	}
}

func m2SetMember(c *tc, room uint64, data []byte) (byte, *reader) {
	return c.call(msgSetMemberData, capJoinBody(room, data))
}

// m2MemberData returns the MEMBER_DATA pushes c has, from its stash and the wire, and clears them. Other pushes are
// dropped.
func m2MemberData(c *tc) []*reader {
	var out []*reader
	take := func(p pkt) {
		if p.t == msgMemberData {
			out = append(out, &reader{b: p.p})
		}
	}
	for _, p := range c.pushes {
		take(p)
	}
	c.pushes = nil
	c.conn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	for {
		t, p, err := readPacket(c.conn)
		if err != nil {
			return out
		}
		take(pkt{t, p})
	}
}

// m2Joined reads a ROOM_JOINED reply and returns each member's data by member id.
func m2Joined(t *testing.T, r *reader) map[uint16][]byte {
	t.Helper()
	r.u64()
	r.u16()
	r.u16()
	r.u8()
	r.u32()
	r.blob()
	r.blob()
	n := int(r.u8())
	out := map[uint16][]byte{}
	for i := 0; i < n; i++ {
		id := r.u16()
		r.u32()
		r.str(16)
		r.take(4)
		r.u16()
		r.u8()
		out[id] = r.blob()
	}
	if r.err != nil || len(r.b) != 0 {
		t.Fatalf("ROOM_JOINED: err %v, %d bytes left", r.err, len(r.b))
	}
	return out
}

func TestSetMemberData(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	bob := dial(t, addr, m2Title, "bob", 3659)
	carol := dial(t, addr, m2Title, "carol", 3660)
	room := capCreate(t, alice, 4, nil, nil, []byte("a0"))
	m2Join(t, bob, room, []byte("b0"))
	m2Join(t, carol, room, []byte("c0"))
	r := alice.next(msgMemberJoined) // bob's join
	r.u64()
	bobID := r.u16()
	capDrain(alice)
	capDrain(bob)
	capDrain(carol)

	if rt, _ := m2SetMember(bob, room, []byte("b1")); rt != msgOK {
		t.Fatalf("set member data: got 0x%02X", rt)
	}
	for name, c := range map[string]*tc{"alice": alice, "carol": carol} {
		got := m2MemberData(c)
		if len(got) != 1 {
			t.Fatalf("%s got %d MEMBER_DATA pushes, want 1", name, len(got))
		}
		p := got[0]
		id, m, d := p.u64(), p.u16(), p.blob()
		if id != room || m != bobID || string(d) != "b1" || p.err != nil || len(p.b) != 0 {
			t.Fatalf("%s: MEMBER_DATA room %d member %d data %q (err %v, %d left)", name, id, m, d, p.err, len(p.b))
		}
	}
	if got := m2MemberData(bob); len(got) != 0 {
		t.Fatalf("the sender got %d MEMBER_DATA pushes", len(got))
	}

	// a later ROOM_JOINED carries the new data
	dave := dial(t, addr, m2Title, "dave", 3661)
	rt, jr := dave.call(msgJoinRoom, capJoinBody(room, nil))
	if rt != msgRoomJoined {
		t.Fatalf("join: got 0x%02X", rt)
	}
	if data := m2Joined(t, jr); string(data[bobID]) != "b1" {
		t.Fatalf("ROOM_JOINED shows bob's data %q, want b1", data[bobID])
	}
	// an empty blob is data too
	if rt, _ := m2SetMember(bob, room, nil); rt != msgOK {
		t.Fatalf("empty member data: got 0x%02X", rt)
	}
	if got := m2MemberData(dave); len(got) != 1 {
		t.Fatalf("dave got %d MEMBER_DATA pushes, want 1", len(got))
	}
}

func TestSetMemberDataRefusals(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	bob := dial(t, addr, m2Title, "bob", 3659)
	room := capCreate(t, alice, 4, nil, nil, []byte("a0"))

	// not a member, and a room that does not exist
	if rt, r := m2SetMember(bob, room, []byte("x")); rt != msgError || r.u32() != errNotInRoom {
		t.Fatalf("not a member: got 0x%02X", rt)
	}
	if rt, r := m2SetMember(bob, room+1, []byte("x")); rt != msgError || r.u32() != errNotInRoom {
		t.Fatalf("unknown room: got 0x%02X", rt)
	}
	// a member of another room is not a member of this one
	other := capCreate(t, bob, 4, nil, nil, nil)
	if rt, r := m2SetMember(bob, room, []byte("x")); rt != msgError || r.u32() != errNotInRoom {
		t.Fatalf("member of another room: got 0x%02X", rt)
	}
	// the size of a blob: the limit at join, exact
	if rt, _ := m2SetMember(bob, other, make([]byte, maxRoomBlob)); rt != msgOK {
		t.Fatalf("blob of %d bytes: got 0x%02X", maxRoomBlob, rt)
	}
	if rt, r := m2SetMember(bob, other, make([]byte, maxRoomBlob+1)); rt != msgError || r.u32() != errBadRequest {
		t.Fatalf("blob of %d bytes: got 0x%02X", maxRoomBlob+1, rt)
	}
	// a short body
	if rt, r := bob.call(msgSetMemberData, []byte{0, 0, 0}); rt != msgError || r.u32() != errBadRequest {
		t.Fatalf("short body: got 0x%02X", rt)
	}
	if got := m2MemberData(alice); len(got) != 0 {
		t.Fatalf("refused requests pushed %d times", len(got))
	}
}

// Like SET_ROOM_DATA, a blob that would make the room's ROOM_JOINED reply larger than one packet is error 6 and changes
// nothing; the limit is exact and counts the old data out.
func TestSetMemberDataReplyLimit(t *testing.T) {
	s, addr := capServer(t)
	owner := dial(t, addr, m2Title, "alice", 3658)
	room := capCreate(t, owner, 32, nil, nil, nil) // the owner's data is empty, so it has room to grow
	members := capFill(t, s, addr, owner, room, func(c *tc, data []byte) (byte, *reader) {
		return c.call(msgJoinRoom, capJoinBody(room, data))
	})
	capDrain(members[1])
	s.mu.Lock()
	slack := maxPayload - joinedSize(s.rooms[room], -1)
	s.mu.Unlock()
	if slack <= 0 || slack >= maxRoomBlob-20 {
		t.Fatalf("test needs 0 < slack < %d, got %d", maxRoomBlob-20, slack)
	}

	if rt, r := m2SetMember(owner, room, make([]byte, slack+1)); rt != msgError || r.u32() != errLimitReached {
		t.Fatalf("slack+1 bytes: got 0x%02X, want error %d", rt, errLimitReached)
	}
	if got := m2MemberData(members[1]); len(got) != 0 {
		t.Fatalf("a refused write pushed %d times", len(got))
	}
	s.mu.Lock()
	n := len(s.rooms[room].members[0].data)
	s.mu.Unlock()
	if n != 0 {
		t.Fatalf("a refused write changed the data to %d bytes", n)
	}
	if rt, _ := m2SetMember(owner, room, make([]byte, slack)); rt != msgOK {
		t.Fatalf("exactly slack bytes: got 0x%02X", rt)
	}
	if got := m2MemberData(members[1]); len(got) != 1 {
		t.Fatalf("an accepted write pushed %d times, want 1", len(got))
	}
	if rt, _ := m2SetMember(owner, room, make([]byte, slack)); rt != msgOK { // the old blob counts out
		t.Fatalf("the same size again: got 0x%02X", rt)
	}
	// another member shrinking frees exactly what it gives up
	if rt, _ := m2SetMember(members[1], room, capData[:capBlob-10]); rt != msgOK {
		t.Fatalf("a member shrinking: got 0x%02X", rt)
	}
	if rt, _ := m2SetMember(owner, room, make([]byte, slack+10)); rt != msgOK {
		t.Fatalf("growing into the freed 10 bytes: got 0x%02X", rt)
	}
	if rt, r := m2SetMember(owner, room, make([]byte, slack+11)); rt != msgError || r.u32() != errLimitReached {
		t.Fatalf("one byte more: got 0x%02X, want error %d", rt, errLimitReached)
	}
}

// m2RoomEntry is one entry of ROOMS_EXTERNAL.
type m2RoomEntry struct {
	id       uint64
	found    bool
	owner    string
	cur, max uint8
	flags    uint32
	external []byte
}

func m2Rooms(t *testing.T, c *tc, ids ...uint64) []m2RoomEntry {
	t.Helper()
	w := &writer{}
	w.u8(uint8(len(ids)))
	for _, id := range ids {
		w.u64(id)
	}
	rt, r := c.call(msgGetRoomsExternal, w.b)
	if rt != msgRoomsExternal {
		t.Fatalf("GET_ROOMS_EXTERNAL: got 0x%02X", rt)
	}
	if n := int(r.u8()); n != len(ids) {
		t.Fatalf("ROOMS_EXTERNAL count %d, want %d", n, len(ids))
	}
	var out []m2RoomEntry
	for range ids {
		e := m2RoomEntry{id: r.u64(), found: r.u8() == 1}
		if e.found {
			e.owner, e.cur, e.max, e.flags, e.external = r.str(16), r.u8(), r.u8(), r.u32(), r.blob()
		}
		out = append(out, e)
	}
	if r.err != nil || len(r.b) != 0 {
		t.Fatalf("ROOMS_EXTERNAL: err %v, %d bytes left", r.err, len(r.b))
	}
	return out
}

func TestGetRoomsExternal(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	bob := dial(t, addr, m2Title, "bob", 3659)
	dave := dial(t, addr, m2Title, "dave", 3660)
	carol := dial(t, addr, m2Other, "carol", 3661)
	keyed := dial(t, addr, m2Title, "keyed", 3662)
	m2Key(t, keyed, m2KeyOne)

	open := capCreate(t, alice, 4, []byte("ext-open"), []byte("secret"), nil)
	if rt, _ := capSetData(alice, open, 2, []byte{0, 0, 0, 7}); rt != msgOK {
		t.Fatalf("set flags: got 0x%02X", rt)
	}
	full := capCreate(t, dave, 1, []byte("ext-full"), nil, nil)
	secret := capCreate(t, dave, 4, []byte("ext-secret"), nil, nil)
	code := m2Code(t, dave, secret)
	foreign := capCreate(t, carol, 4, []byte("ext-foreign"), nil, nil)
	keyedRoom := capCreate(t, keyed, 4, []byte("ext-keyed"), nil, nil)

	got := m2Rooms(t, bob, open, 12345, secret, foreign, keyedRoom, full, open)
	want := []struct {
		id    uint64
		found bool
	}{{open, true}, {12345, false}, {secret, false}, {foreign, false}, {keyedRoom, false}, {full, true}, {open, true}}
	if len(got) != len(want) {
		t.Fatalf("%d entries, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].id != w.id || got[i].found != w.found {
			t.Fatalf("entry %d: id %d found %v, want id %d found %v", i, got[i].id, got[i].found, w.id, w.found)
		}
	}
	if e := got[0]; e.owner != "alice" || e.cur != 1 || e.max != 4 || e.flags != 7 || string(e.external) != "ext-open" {
		t.Fatalf("open room entry: %+v", e)
	}
	// a full room is found by its id, although a search skips it
	if e := got[5]; e.owner != "dave" || e.cur != 1 || e.max != 1 || string(e.external) != "ext-full" {
		t.Fatalf("full room entry: %+v", e)
	}

	// an invite-only room is found by its members only
	if got := m2Rooms(t, dave, secret); !got[0].found || string(got[0].external) != "ext-secret" {
		t.Fatalf("the owner of an invite-only room: %+v", got[0])
	}
	if got := m2Rooms(t, bob, secret); got[0].found {
		t.Fatal("a non-member found an invite-only room")
	}
	m2JoinByCode(t, bob, code)
	if got := m2Rooms(t, bob, secret); !got[0].found || got[0].cur != 2 {
		t.Fatalf("a member of an invite-only room: %+v", got[0])
	}
	if got := m2Rooms(t, alice, secret); got[0].found {
		t.Fatal("another non-member found an invite-only room")
	}
	// another title and another compatibility key see their own rooms only
	if got := m2Rooms(t, carol, foreign, open); !got[0].found || got[1].found {
		t.Fatalf("other title: %+v", got)
	}
	if got := m2Rooms(t, keyed, keyedRoom, open); !got[0].found || got[1].found {
		t.Fatalf("compatibility key: %+v", got)
	}
}

func TestGetRoomsExternalLimits(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	room := capCreate(t, alice, 4, make([]byte, maxRoomBlob), nil, nil)

	bad := func(name string, body []byte) {
		t.Helper()
		if rt, r := alice.call(msgGetRoomsExternal, body); rt != msgError || r.u32() != errBadRequest {
			t.Fatalf("%s: got 0x%02X, want bad request", name, rt)
		}
	}
	bad("no body", nil)
	bad("count 0", []byte{0})
	w := &writer{}
	w.u8(maxLookup + 1)
	for i := 0; i <= maxLookup; i++ {
		w.u64(room)
	}
	bad("count 21", w.b)
	bad("fewer ids than the count", []byte{2, 0, 0, 0, 0, 0, 0, 0, 1})

	// a handful of big rooms fit one packet; 20 with 4096 bytes each do not
	ids := make([]uint64, 15)
	for i := range ids {
		ids[i] = room
	}
	if got := m2Rooms(t, alice, ids...); len(got) != 15 || !got[14].found {
		t.Fatalf("15 rooms: %d entries", len(got))
	}
	w = &writer{}
	w.u8(maxLookup)
	for i := 0; i < maxLookup; i++ {
		w.u64(room)
	}
	if rt, r := alice.call(msgGetRoomsExternal, w.b); rt != msgError || r.u32() != errLimitReached {
		t.Fatalf("20 rooms of %d bytes: got 0x%02X, want error %d", maxRoomBlob, rt, errLimitReached)
	}
	// the connection is fine
	if got := m2Rooms(t, alice, room); !got[0].found {
		t.Fatal("room not found after the refusal")
	}
}

type m2User struct {
	name   string
	online bool
	rooms  uint8
}

func m2Users(t *testing.T, c *tc, names ...string) []m2User {
	t.Helper()
	w := &writer{}
	w.u8(uint8(len(names)))
	for _, n := range names {
		w.str(n, 16)
	}
	rt, r := c.call(msgGetUsers, w.b)
	if rt != msgUsers {
		t.Fatalf("GET_USERS: got 0x%02X", rt)
	}
	var out []m2User
	for range names {
		out = append(out, m2User{r.str(16), r.u8() == 1, r.u8()})
	}
	if r.err != nil || len(r.b) != 0 {
		t.Fatalf("USERS: err %v, %d bytes left", r.err, len(r.b))
	}
	return out
}

func TestGetUsers(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	bob := dial(t, addr, m2Title, "bob", 3659)
	dave := dial(t, addr, m2Title, "dave", 3660)
	erin := dial(t, addr, m2Title, "erin", 3661)
	frank := dial(t, addr, m2Title, "frank", 3662)
	gina := dial(t, addr, m2Title, "gina", 3663)
	carl := dial(t, addr, m2Title, "carl", 3664)
	carol := dial(t, addr, m2Other, "carol", 3665)
	dial(t, addr, m2Title, "hank", 3666) // connected, in no room
	m2Key(t, gina, m2KeyOne)

	// alice owns two public rooms; bob is in the first
	r1 := capCreate(t, alice, 4, nil, nil, nil)
	m2Join(t, bob, r1, nil)
	capCreate(t, alice, 4, nil, nil, nil)
	// dave owns an invite-only room and erin is in it
	r3 := capCreate(t, dave, 4, nil, nil, nil)
	m2JoinByCode(t, erin, m2Code(t, dave, r3))
	// frank's room is full, so SEARCH_ROOMS does not list it
	capCreate(t, frank, 1, nil, nil, nil)
	// gina's has another compatibility key, carol's is another title's
	capCreate(t, gina, 4, nil, nil, nil)
	capCreate(t, carol, 4, nil, nil, nil)
	// carl owns a public room alice is a member of
	r6 := capCreate(t, carl, 4, nil, nil, nil)
	m2Join(t, alice, r6, nil)

	// bob sees alice in r1 (shared) and her second room (listed, she owns it), but not r6, where she is only a member.
	// He sees himself in r1, carl as the owner of r6, and nobody else.
	got := m2Users(t, bob, "alice", "bob", "dave", "erin", "frank", "gina", "carol", "hank", "nobody", "ALICE", "carl")
	want := []m2User{
		{"alice", true, 2},
		{"bob", true, 1},
		{"dave", false, 0},
		{"erin", false, 0},
		{"frank", false, 0},
		{"gina", false, 0},
		{"carol", false, 0},
		{"hank", false, 0},
		{"nobody", false, 0},
		{"ALICE", true, 2},
		{"carl", true, 1},
	}
	if len(got) != len(want) {
		t.Fatalf("%d entries, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d: got %+v, want %+v", i, got[i], want[i])
		}
	}

	// the members of an invite-only room know each other; bob, in no such room, is not shown to erin
	got = m2Users(t, erin, "dave", "erin", "bob")
	if got[0] != (m2User{"dave", true, 1}) || got[1] != (m2User{"erin", true, 1}) || got[2].online {
		t.Fatalf("members of an invite-only room: %+v", got)
	}
	// another title sees its own players only
	if got := m2Users(t, carol, "alice", "carol"); got[0].online || !got[1].online {
		t.Fatalf("other title: %+v", got)
	}
}

func TestGetUsersLimits(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	bad := func(name string, body []byte) {
		t.Helper()
		if rt, r := alice.call(msgGetUsers, body); rt != msgError || r.u32() != errBadRequest {
			t.Fatalf("%s: got 0x%02X, want bad request", name, rt)
		}
	}
	bad("no body", nil)
	bad("count 0", []byte{0})
	bad("count 21", append([]byte{maxLookup + 1}, make([]byte, 16*(maxLookup+1))...))
	bad("fewer names than the count", append([]byte{2}, make([]byte, 16)...))
	names := make([]string, maxLookup)
	for i := range names {
		names[i] = "nobody"
	}
	if got := m2Users(t, alice, names...); len(got) != maxLookup {
		t.Fatalf("20 names: %d entries", len(got))
	}
	// an empty name is no one
	if got := m2Users(t, alice, ""); got[0].online || got[0].name != "" {
		t.Fatalf("empty name: %+v", got[0])
	}
}

// The three requests need HELLO like any other.
func TestMatching2NeedsHello(t *testing.T) {
	_, addr := capServer(t)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	c := &tc{t: t, conn: conn}
	for _, typ := range []byte{msgSetMemberData, msgGetRoomsExternal, msgGetUsers} {
		if rt, r := c.call(typ, nil); rt != msgError || r.u32() != errNoHello {
			t.Fatalf("request 0x%02X before HELLO: got 0x%02X", typ, rt)
		}
	}
}

// The three requests count against the per-connection request rate like any other.
func TestMatching2RequestRate(t *testing.T) {
	s := NewServer(10, false)
	s.maxReqRate = 5
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.Serve(ln)
	a := dial(t, ln.Addr().String(), m2Title, "alice", 3658) // request 1
	types := []byte{msgSetMemberData, msgGetRoomsExternal, msgGetUsers}
	for i := 0; i < 4; i++ { // requests 2 to 5: served (an empty body is a bad request)
		if rt, _ := a.call(types[i%3], nil); rt != msgError {
			t.Fatalf("request %d: got 0x%02X", i+2, rt)
		}
	}
	for i := 0; i < 5; i++ { // over the limit: the connection is dropped
		w := &writer{}
		w.u32(100 + uint32(i))
		writePacket(a.conn, types[i%3], w.b)
	}
	a.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		if _, _, err := readPacket(a.conn); err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("connection stayed open past the rate limit")
			}
			return
		}
	}
}

// GET_CAPS shows the bit.
func TestCapsMatching2(t *testing.T) {
	_, addr := startRelay(t, false)
	p, _ := joinTitle(t, addr, onTitle, "alice")
	if bits, _ := getCaps(t, p); bits&0x400 == 0 {
		t.Fatalf("bits %#x, want bit 10 (0x400)", bits)
	}
}
