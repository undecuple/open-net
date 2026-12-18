package main

import "testing"

// GET_USERS with a last byte of 1 (GET_CAPS capUsersRoom) adds the room id of each player: the lowest id of the rooms that
// count for the caller (the same rooms as in_room_count), 0 for none.

func TestGetUsersRoomID(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, m2Title, "alice", 3658)
	bob := dial(t, addr, m2Title, "bob", 3659)
	dave := dial(t, addr, m2Title, "dave", 3660)
	erin := dial(t, addr, m2Title, "erin", 3661)
	carl := dial(t, addr, m2Title, "carl", 3662)
	seeker := dial(t, addr, m2Title, "seeker", 3663)

	// Room ids are random, so nothing here assumes an order: alice owns four public rooms, bob is in the last one made, and the
	// expected id is the smallest of the four whatever they are.
	var aliceRooms []uint64
	for i := 0; i < 4; i++ {
		aliceRooms = append(aliceRooms, capCreate(t, alice, 4, nil, nil, nil))
	}
	lowest := aliceRooms[0]
	for _, id := range aliceRooms {
		lowest = min(lowest, id)
	}
	bobsRoom := aliceRooms[3]
	m2Join(t, bob, bobsRoom, nil)
	r3 := capCreate(t, dave, 4, nil, nil, nil) // dave's room is invite-only and erin is in it
	m2JoinByCode(t, erin, m2Code(t, dave, r3))
	r4 := capCreate(t, carl, 4, nil, nil, nil)

	read := func(c *tc, tail []byte, names ...string) (rooms []uint64, counts []uint8) {
		w := &writer{}
		w.u8(uint8(len(names)))
		for _, n := range names {
			w.str(n, 16)
		}
		w.b = append(w.b, tail...)
		rt, r := c.call(msgGetUsers, w.b)
		if rt != msgUsers {
			t.Fatalf("GET_USERS: got 0x%02X", rt)
		}
		size := 18
		if len(tail) == 1 && tail[0]&1 == 1 {
			size = 26
		}
		if len(r.b) != size*len(names) {
			t.Fatalf("tail %v: reply holds %d bytes for %d names, want %d each", tail, len(r.b), len(names), size)
		}
		for range names {
			r.str(16)
			r.u8()
			counts = append(counts, r.u8())
			if size == 26 {
				rooms = append(rooms, r.u64())
			}
		}
		return rooms, counts
	}

	// a seeker in no room: alice's listed rooms count, so the room is the lower of her two; carl's only one; dave's and erin's are
	// invite-only and not shown; bob only sits in alice's room, so he does not count for a player outside it
	rooms, counts := read(seeker, []byte{1}, "alice", "carl", "dave", "erin", "bob", "nobody")
	wantRooms := []uint64{lowest, r4, 0, 0, 0, 0}
	wantCounts := []uint8{4, 1, 0, 0, 0, 0}
	for i := range wantRooms {
		if rooms[i] != wantRooms[i] || counts[i] != wantCounts[i] {
			t.Errorf("seeker, name %d: room %d count %d, want %d and %d", i, rooms[i], counts[i], wantRooms[i], wantCounts[i])
		}
	}
	// the id can be joined: it is a room the seeker can see
	w := &writer{}
	w.u64(rooms[0])
	w.blob(nil)
	if rt, _ := seeker.call(msgJoinRoom, w.b); rt != msgRoomJoined {
		t.Errorf("join the room %d from GET_USERS: 0x%02X", rooms[0], rt)
	}

	// bob, who shares one room with alice, sees all four of hers (one shared, three listed) and the lowest id; himself only in his one
	if rooms, counts := read(bob, []byte{1}, "alice", "bob"); rooms[0] != lowest || counts[0] != 4 || rooms[1] != bobsRoom || counts[1] != 1 {
		t.Errorf("bob: rooms %v counts %v", rooms, counts)
	}
	// erin, a member of dave's invite-only room, sees dave's room id: shared rooms count whatever their access
	if rooms, _ := read(erin, []byte{1}, "dave", "erin"); rooms[0] != r3 || rooms[1] != r3 {
		t.Errorf("erin: rooms %v, want both %d", rooms, r3)
	}
	// only bit 0 matters: other bits set beside it still ask for the room ids
	if rooms, _ := read(seeker, []byte{0xFF}, "alice"); rooms[0] != lowest {
		t.Errorf("tail 0xFF: room %d, want %d", rooms[0], lowest)
	}
	// without the byte, or with a byte whose bit 0 is clear, or with other lengths, the reply is the old 18-byte entries
	for _, tail := range [][]byte{nil, {0}, {2}, {0xFE}, {1, 1}, {1, 0, 0}} {
		_, counts := read(seeker, tail, "alice", "nobody")
		if counts[0] != 4 || counts[1] != 0 {
			t.Errorf("tail %v: counts %v", tail, counts)
		}
	}
	// other title: its own players only, and the room id is not another title's
	other := dial(t, addr, m2Other, "other", 3664)
	if rooms, counts := read(other, []byte{1}, "alice"); rooms[0] != 0 || counts[0] != 0 {
		t.Errorf("other title saw room %d count %d", rooms[0], counts[0])
	}
}
