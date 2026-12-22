package client

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// The requests added after the first eleven, against the real server: room data, messages, kicks, access and codes,
// compatibility keys, member data, the lookups and peer keys. Each also has its refusals, which the client makes before
// it sends anything.

// pushOfType waits for the next push of type 0xNN (a RawPush) and returns its payload.
func rawPush(t *testing.T, c *Conn, typ byte) []byte {
	t.Helper()
	for {
		p := nextPush(t, c)
		if r, ok := p.(*RawPush); ok && r.Type == typ {
			return r.Payload
		}
	}
}

// endMark is queued by noPush behind everything the connection had read.
type endMark struct{}

func (*endMark) push() {}

// noPush fails the test, saying what, when c was pushed anything up to now. A SEARCH_ROOMS round trip is the barrier:
// the server queues a push before its reply to any later request on the same connection, and the read loop queues a
// push before it hands over a reply read after it. Events are delivered in order, so a mark queued once the reply is
// back comes after every such push; what Events gives before the mark is a push that should not have come, and a closed
// connection fails the round trip or closes Events first. No timer decides the result.
func noPush(t *testing.T, c *Conn, what string) {
	t.Helper()
	ctx := testCtx(t)
	if _, err := c.SearchRooms(ctx, 0, 1); err != nil {
		t.Errorf("%s: the round trip that ends the check failed: %v", what, err)
		return
	}
	mark := &endMark{}
	c.mu.Lock()
	c.queue = append(c.queue, mark)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	for {
		select {
		case p, ok := <-c.Events():
			if !ok {
				t.Errorf("%s: events closed before the round trip's mark", what)
				return
			}
			if p == Push(mark) {
				return
			}
			got := fmt.Sprintf("%+v", p)
			if len(got) > 160 {
				got = got[:160] + "..."
			}
			t.Errorf("%s: push %T %s", what, p, got)
		case <-ctx.Done():
			t.Errorf("%s: the mark queued after the round trip did not come", what)
			return
		}
	}
}

func TestConformanceRoomDataMessagesAndKick(t *testing.T) {
	addr := startServer(t)
	ctx := testCtx(t)
	alice, _ := hello(t, addr, "alice", 0)
	bob, _ := hello(t, addr, "bob", 0)
	room, err := alice.CreateRoom(ctx, CreateRoom{Max: 4, External: []byte("ext"), Internal: []byte("int"), MemberData: []byte("md-a")})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := bob.JoinRoom(ctx, room.ID, []byte("md-b"))
	if err != nil {
		t.Fatal(err)
	}
	waitPush[*MemberJoined](t, alice)

	// SET_ROOM_DATA: each part, seen by the other member only
	if err := alice.SetRoomData(ctx, room.ID, RoomExternal, []byte("E2")); err != nil {
		t.Fatal(err)
	}
	got := rawPush(t, bob, 0xA3)
	if want := append(append(binary.BigEndian.AppendUint64(nil, room.ID), 0, 0, 2), "E2"...); !bytes.Equal(got, want) {
		t.Errorf("ROOM_DATA external: % X, want % X", got, want)
	}
	if err := alice.SetRoomData(ctx, room.ID, RoomInternal, nil); err != nil { // an empty blob is valid
		t.Fatal(err)
	}
	if got := rawPush(t, bob, 0xA3); len(got) != 8+1+2 || got[8] != 1 {
		t.Errorf("ROOM_DATA internal: % X", got)
	}
	if err := alice.SetRoomFlags(ctx, room.ID, 0x80000001); err != nil {
		t.Fatal(err)
	}
	if got := rawPush(t, bob, 0xA3); len(got) != 8+1+2+4 || got[8] != 2 || binary.BigEndian.Uint32(got[11:]) != 0x80000001 {
		t.Errorf("ROOM_DATA flags: % X", got)
	}
	l, err := bob.SearchRooms(ctx, 0, 10)
	if err != nil || len(l.Rooms) != 1 || l.Rooms[0].Flags != 0x80000001 || string(l.Rooms[0].External) != "E2" {
		t.Errorf("search after SetRoomData: %+v, %v", l, err)
	}
	noPush(t, alice, "the owner who set the data was told of it")
	// not the owner, not in the room, and the refusals made before sending
	wantCode(t, bob.SetRoomData(ctx, room.ID, RoomExternal, []byte("x")), ErrNotOwner)
	wantCode(t, alice.SetRoomData(ctx, room.ID+1, RoomExternal, nil), ErrNotInRoom)
	for name, err := range map[string]error{
		"part 3":           alice.SetRoomData(ctx, room.ID, 3, nil),
		"flags of 3 bytes": alice.SetRoomData(ctx, room.ID, RoomFlags, []byte{1, 2, 3}),
		"empty flags":      alice.SetRoomData(ctx, room.ID, RoomFlags, nil),
		"blob over 4096":   alice.SetRoomData(ctx, room.ID, RoomInternal, make([]byte, 4097)),
	} {
		refusedHere(t, name, err, "set room data of room ")
	}
	if err := alice.SetRoomData(ctx, room.ID, RoomInternal, make([]byte, 4096)); err != nil {
		t.Errorf("a blob of exactly 4096 bytes: %v", err)
	}
	rawPush(t, bob, 0xA3)

	// ROOM_MESSAGE: to everyone, to one member, to nobody
	if err := alice.RoomMessage(ctx, room.ID, 0, []byte("hi all")); err != nil {
		t.Fatal(err)
	}
	if got := rawPush(t, bob, 0xA4); !bytes.Equal(got, append(append(binary.BigEndian.AppendUint64(nil, room.ID), 0, byte(room.MyMember), 0, 0, 0, 6), "hi all"...)) {
		t.Errorf("ROOM_MSG to all: % X", got)
	}
	if err := alice.RoomMessage(ctx, room.ID, joined.MyMember, []byte("psst")); err != nil {
		t.Fatal(err)
	}
	if got := rawPush(t, bob, 0xA4); binary.BigEndian.Uint16(got[10:]) != joined.MyMember || string(got[14:]) != "psst" {
		t.Errorf("ROOM_MSG to bob: % X", got)
	}
	if err := alice.RoomMessage(ctx, room.ID, 99, []byte("nobody")); err != nil { // OK, delivered to nobody
		t.Errorf("message to an absent member: %v", err)
	}
	if err := alice.RoomMessage(ctx, room.ID, room.MyMember, []byte("me")); err != nil { // to oneself: OK, nothing delivered
		t.Errorf("message to oneself: %v", err)
	}
	noPush(t, bob, "a message to an absent member or to oneself reached the other member")
	noPush(t, alice, "a message to an absent member or to oneself reached the sender")
	wantCode(t, alice.RoomMessage(ctx, room.ID+1, 0, nil), ErrNotInRoom)
	refusedHere(t, "a message over 4096 bytes", alice.RoomMessage(ctx, room.ID, 0, make([]byte, 4097)), "room message to room ")

	// SET_MEMBER_DATA: the others hear it, the sender does not, and a later search of the room shows it
	if err := bob.SetMemberData(ctx, room.ID, []byte("new-md")); err != nil {
		t.Fatal(err)
	}
	if got := rawPush(t, alice, 0xAA); string(got[10+2:]) != "new-md" || binary.BigEndian.Uint16(got[8:]) != joined.MyMember {
		t.Errorf("MEMBER_DATA: % X", got)
	}
	if err := alice.SetMemberData(ctx, room.ID, nil); err != nil {
		t.Errorf("an empty blob: %v", err)
	}
	wantCode(t, bob.SetMemberData(ctx, room.ID+1, nil), ErrNotInRoom)
	refusedHere(t, "member data over 4096 bytes", bob.SetMemberData(ctx, room.ID, make([]byte, 4097)), "set member data in room ")

	// KICK_MEMBER
	wantCode(t, bob.KickMember(ctx, room.ID, room.MyMember), ErrNotOwner)
	wantCode(t, alice.KickMember(ctx, room.ID, room.MyMember), ErrNotFound) // the owner itself
	wantCode(t, alice.KickMember(ctx, room.ID, 99), ErrNotFound)
	wantCode(t, alice.KickMember(ctx, room.ID+1, joined.MyMember), ErrNotInRoom)
	if err := alice.KickMember(ctx, room.ID, joined.MyMember); err != nil {
		t.Fatal(err)
	}
	if got := rawPush(t, bob, 0xA5); binary.BigEndian.Uint64(got) != room.ID || len(got) != 8 {
		t.Errorf("KICKED: % X", got)
	}
	if left := waitPush[*MemberLeft](t, alice); left.Member != joined.MyMember || left.Owner != room.MyMember {
		t.Errorf("MEMBER_LEFT: %+v", left)
	}
	wantCode(t, bob.SetMemberData(ctx, room.ID, nil), ErrNotInRoom)
}

func TestConformanceAccessAndCodes(t *testing.T) {
	addr := startServer(t)
	ctx := testCtx(t)
	alice, _ := hello(t, addr, "alice", 0)
	bob, _ := hello(t, addr, "bob", 0)
	carol, _ := hello(t, addr, "carol", 0)
	room, err := alice.CreateRoom(ctx, CreateRoom{Max: 3})
	if err != nil {
		t.Fatal(err)
	}
	if a, err := alice.GetRoomAccess(ctx, room.ID); err != nil || a.InviteOnly || a.Code != "" {
		t.Fatalf("a new room: %+v, %v", a, err)
	}
	wantCode(t, ignore(bob.SetRoomAccess(ctx, room.ID, true)), ErrNotInRoom)
	wantCode(t, ignore(bob.GetRoomAccess(ctx, room.ID)), ErrNotInRoom)

	a, err := alice.SetRoomAccess(ctx, room.ID, true)
	if err != nil || !a.InviteOnly || len(a.Code) != 8 {
		t.Fatalf("invite-only: %+v, %v", a, err)
	}
	if norm, ok := NormalizeRoomCode(a.Code); !ok || norm != a.Code {
		t.Errorf("the server's own code is not in the alphabet: %q", a.Code)
	}
	if again, err := alice.SetRoomAccess(ctx, room.ID, true); err != nil || again != a {
		t.Errorf("asking again: %+v, %v; want the same code %+v", again, err, a)
	}
	if l, err := bob.SearchRooms(ctx, 0, 10); err != nil || len(l.Rooms) != 0 {
		t.Errorf("an invite-only room is listed: %+v, %v", l, err)
	}
	wantCode(t, ignore(bob.JoinRoom(ctx, room.ID, nil)), ErrNotFound) // not by id

	// the code in another case, and with O, I and L for 0 and 1
	alt := strings.NewReplacer("0", "o", "1", "l").Replace(strings.ToLower(a.Code))
	if _, err := bob.JoinByCode(ctx, alt, []byte("md-b")); err != nil {
		t.Fatalf("join by %q (the code is %q): %v", alt, a.Code, err)
	}
	if got, err := bob.GetRoomAccess(ctx, room.ID); err != nil || got != a {
		t.Errorf("a member reads the code: %+v, %v", got, err)
	}

	// Codes that are no code are refused here, so they never count as misses against the connection (5 close it)
	for _, bad := range []string{"", "ABC", "ABCDEFGHJ", "UUUUUUUU", "ABCD EFG", "ABCD-EFG", "ABCDEFG\x00", "ÄÄÄÄ"} {
		_, err := carol.JoinByCode(ctx, bad, nil)
		refusedHere(t, fmt.Sprintf("code %q", bad), err, "join by code: ")
	}
	for i := 0; i < 8; i++ { // more than the server's 5 misses
		carol.JoinByCode(ctx, "ABCDEFG!", nil)
	}
	wantCode(t, ignore(carol.JoinByCode(ctx, "ZZZZZZZZ", nil)), ErrNotFound) // a good-looking code that does not exist: one miss
	if _, err := carol.JoinByCode(ctx, strings.ToLower(a.Code), nil); err != nil {
		t.Fatalf("after the refused codes the connection is still usable: %v", err)
	}
	// the room is now full (max 3: alice, bob, carol); a fourth player is refused
	dave, _ := hello(t, addr, "dave", 0)
	wantCode(t, ignore(dave.JoinByCode(ctx, a.Code, nil)), ErrRoomFull)
	_, err = bob.JoinByCode(ctx, a.Code, make([]byte, 4097))
	refusedHere(t, "join by code with member data over 4096 bytes", err, "join by code: ")

	// back to public: no code, listed again, the old code is gone
	wantCode(t, ignore(bob.SetRoomAccess(ctx, room.ID, false)), ErrNotOwner)
	if got, err := alice.SetRoomAccess(ctx, room.ID, false); err != nil || got.InviteOnly || got.Code != "" {
		t.Errorf("public again: %+v, %v", got, err)
	}
	if l, err := dave.SearchRooms(ctx, 0, 10); err != nil || len(l.Rooms) != 0 { // full: not listed either
		t.Errorf("a full room is listed: %+v, %v", l, err)
	}
	wantCode(t, ignore(dave.JoinByCode(ctx, a.Code, nil)), ErrNotFound)
}

func TestConformanceCompatKey(t *testing.T) {
	addr := startServer(t)
	ctx := testCtx(t)
	alice, _ := hello(t, addr, "alice", 0)
	caps, err := alice.Caps(ctx, 0)
	if err != nil || caps.Bits&CapCompatKey == 0 || CapCompatKey != 0x100 {
		t.Fatalf("caps %+v, %v", caps, err)
	}
	for name, key := range map[string]string{
		"empty": "", "65 bytes": strings.Repeat("k", 65), "a space": "a b", "a control byte": "a\x01b", "DEL": "a\x7fb", "non-ASCII": "clé",
	} {
		refusedHere(t, name, alice.SetCompatKey(ctx, key), "set compat key: ")
	}
	if err := alice.SetCompatKey(ctx, "b7-3f9a"); err != nil {
		t.Fatal(err)
	}
	if err := alice.SetCompatKey(ctx, "b7-3f9a"); err != nil { // the same key again
		t.Errorf("the same key twice: %v", err)
	}
	wantCode(t, alice.SetCompatKey(ctx, "other"), ErrBadRequest)
	if err := alice.SetCompatKey(ctx, strings.Repeat("k", 64)); err == nil { // 64 bytes is allowed, but a second, different key is not
		t.Error("a second key was accepted")
	}
	room, err := alice.CreateRoom(ctx, CreateRoom{Max: 4})
	if err != nil {
		t.Fatal(err)
	}

	same, _ := hello(t, addr, "same", 0)
	if err := same.SetCompatKey(ctx, "b7-3f9a"); err != nil {
		t.Fatal(err)
	}
	if l, err := same.SearchRooms(ctx, 0, 10); err != nil || len(l.Rooms) != 1 {
		t.Errorf("a player with the key sees the room: %+v, %v", l, err)
	}
	other, _ := hello(t, addr, "other", 0)
	if err := other.SetCompatKey(ctx, "b8-0000"); err != nil {
		t.Fatal(err)
	}
	if l, err := other.SearchRooms(ctx, 0, 10); err != nil || len(l.Rooms) != 0 || l.Total != 0 {
		t.Errorf("a player with another key sees the room: %+v, %v", l, err)
	}
	wantCode(t, ignore(other.JoinRoom(ctx, room.ID, nil)), ErrIncompatible)
	none, _ := hello(t, addr, "none", 0)
	wantCode(t, ignore(none.JoinRoom(ctx, room.ID, nil)), ErrIncompatible)
	if ErrIncompatible.String() != "incompatible room" {
		t.Errorf("ErrIncompatible is %q", ErrIncompatible)
	}
	// a first key while in a room is refused
	late, _ := hello(t, addr, "late", 0)
	if _, err := late.CreateRoom(ctx, CreateRoom{Max: 2}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, late.SetCompatKey(ctx, "late-key"), ErrBadRequest)
	// by code, too
	a, err := alice.SetRoomAccess(ctx, room.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, ignore(other.JoinByCode(ctx, a.Code, nil)), ErrIncompatible)
	if _, err := same.JoinByCode(ctx, a.Code, nil); err != nil {
		t.Errorf("join by code with the key: %v", err)
	}
}

func TestConformanceLookups(t *testing.T) {
	addr := startServer(t)
	ctx := testCtx(t)
	alice, _ := hello(t, addr, "Alice", 0)
	bob, _ := hello(t, addr, "bob", 0)
	carol, _ := hello(t, addr, "carol", 0)
	caps, err := alice.Caps(ctx, 0)
	if err != nil || caps.Bits&CapMatching2 == 0 || caps.Bits&CapUsersRoom == 0 || CapMatching2 != 0x400 || CapUsersRoom != 0x4000 {
		t.Fatalf("caps %+v, %v", caps, err)
	}
	pub, err := alice.CreateRoom(ctx, CreateRoom{Max: 2, Flags: 7, External: []byte("pub")})
	if err != nil {
		t.Fatal(err)
	}
	priv, err := carol.CreateRoom(ctx, CreateRoom{Max: 4, External: []byte("priv")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := carol.SetRoomAccess(ctx, priv.ID, true); err != nil {
		t.Fatal(err)
	}

	// ROOMS_EXTERNAL: in the order asked, repeats included; unknown and private rooms look alike; a full room is found
	if _, err := bob.JoinRoom(ctx, pub.ID, nil); err != nil {
		t.Fatal(err)
	}
	third, _ := hello(t, addr, "third", 0)
	res, err := third.RoomsExternal(ctx, []uint64{pub.ID, 424242, priv.ID, pub.ID})
	if err != nil || len(res) != 4 {
		t.Fatalf("RoomsExternal: %+v, %v", res, err)
	}
	if !res[0].Found || res[0].Room.ID != pub.ID || res[0].Room.Owner != "Alice" || res[0].Room.Cur != 2 || res[0].Room.Max != 2 || res[0].Room.Flags != 7 || string(res[0].Room.External) != "pub" {
		t.Errorf("the full public room: %+v", res[0])
	}
	if res[1].Found || res[2].Found || res[1].ID != 424242 || res[2].ID != priv.ID {
		t.Errorf("an unknown room and a private one: %+v %+v", res[1], res[2])
	}
	if res[3].ID != pub.ID || !res[3].Found {
		t.Errorf("a repeat: %+v", res[3])
	}
	if res, err = carol.RoomsExternal(ctx, []uint64{priv.ID}); err != nil || !res[0].Found || string(res[0].Room.External) != "priv" {
		t.Errorf("a member finds its own private room: %+v, %v", res, err)
	}
	for _, ids := range [][]uint64{nil, make([]uint64, 21)} {
		_, err := third.RoomsExternal(ctx, ids)
		refusedHere(t, fmt.Sprintf("%d ids", len(ids)), err, "get rooms external: ")
	}
	if res, err = third.RoomsExternal(ctx, make([]uint64, 20)); err != nil || len(res) != 20 {
		t.Errorf("20 ids: %d results, %v", len(res), err)
	}

	// USERS: Alice is in the public room (full, so listed by no search, but bob shares it); carol owns a private one
	users, err := bob.Users(ctx, []string{"ALICE", "carol", "nobody", "bob"})
	if err != nil || len(users) != 4 {
		t.Fatalf("Users: %+v, %v", users, err)
	}
	for i, want := range []User{
		{OnlineID: "ALICE", Online: true, InRoomCount: 1}, // shares a room with bob
		{OnlineID: "carol"}, // a private room bob is not in
		{OnlineID: "nobody"},
		{OnlineID: "bob", Online: true, InRoomCount: 1},
	} {
		if users[i] != want {
			t.Errorf("user %d: %+v, want %+v", i, users[i], want)
		}
	}
	rooms, err := bob.UsersRoom(ctx, []string{"alice", "carol", "bob"})
	if err != nil || len(rooms) != 3 || rooms[0].Room != pub.ID || rooms[1].Room != 0 || rooms[2].Room != pub.ID || !rooms[0].Online {
		t.Errorf("UsersRoom: %+v, %v (the room is %d)", rooms, err, pub.ID)
	}
	if plain, _ := bob.Users(ctx, []string{"alice"}); plain[0].Room != 0 {
		t.Errorf("Users filled a room id: %+v", plain)
	}
	for name, names := range map[string][]string{
		"none": nil, "21 names": make([]string, 21), "an empty name": {"a", ""}, "17 bytes": {strings.Repeat("n", 17)}, "a NUL": {"a\x00b"},
	} {
		for i := range names {
			if name == "21 names" {
				names[i] = "x"
			}
		}
		_, err := bob.Users(ctx, names)
		refusedHere(t, name, err, "get users: ")
	}
	if u, err := bob.Users(ctx, []string{strings.Repeat("n", 16)}); err != nil || len(u) != 1 {
		t.Errorf("a 16-byte name: %+v, %v", u, err)
	}
}

func TestConformancePeerAuth(t *testing.T) {
	addr := startServer(t)
	ctx := testCtx(t)
	alice, ack := hello(t, addr, "alice", 0)
	bob, _ := hello(t, addr, "bob", 0)
	if ack.Flags&4 == 0 {
		t.Fatalf("HELLO_ACK flags %#x: no peer keys", ack.Flags)
	}
	if caps, err := alice.Caps(ctx, 0); err != nil || caps.Bits&CapPeerKeys == 0 || CapPeerKeys != 8 {
		t.Fatalf("caps %+v, %v", caps, err)
	}
	for _, c := range []*Conn{alice, bob} {
		if err := c.PeerAuth(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := alice.PeerAuth(ctx); err != nil { // twice changes nothing
		t.Errorf("a second PEER_AUTH: %v", err)
	}
	room, err := alice.CreateRoom(ctx, CreateRoom{Max: 2})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := bob.JoinRoom(ctx, room.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	ka, kb := rawPush(t, alice, 0xA8), rawPush(t, bob, 0xA8)
	if len(ka) != 28 || len(kb) != 28 || !bytes.Equal(ka[12:], kb[12:]) || bytes.Equal(ka[12:], make([]byte, 16)) {
		t.Errorf("the pair's keys: % X and % X", ka, kb)
	}
	if binary.BigEndian.Uint64(ka) != room.ID || len(joined.Members) != 2 {
		t.Errorf("PEER_KEY room %d, %d members", binary.BigEndian.Uint64(ka), len(joined.Members))
	}
	// a player who never asked gets none
	carol, _ := hello(t, addr, "carol", 0)
	if _, err := carol.JoinRoom(ctx, room.ID, nil); err == nil { // the room is full: max 2
		t.Error("a third member joined a room of 2")
	}
}

// refusedHere checks that err came from the client's own check, before anything was sent: it carries the prefix and is
// not an answer from the server.
func refusedHere(t *testing.T, what string, err error, prefix string) {
	t.Helper()
	var se *ServerError
	switch {
	case err == nil:
		t.Errorf("%s: accepted", what)
	case errors.As(err, &se):
		t.Errorf("%s: sent, and the server refused it: %v", what, err)
	case !strings.HasPrefix(err.Error(), prefix):
		t.Errorf("%s: %v", what, err)
	}
}

// ignore drops a value and keeps the error, for wantCode.
func ignore[T any](_ T, err error) error { return err }
