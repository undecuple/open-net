package main

import "testing"

// createRoomID creates a room as c and returns its id from ROOM_JOINED.
func createRoomID(t *testing.T, c *tc) uint64 {
	t.Helper()
	rt, r := c.call(msgCreateRoom, createBody(nil))
	if rt != msgRoomJoined {
		t.Fatalf("create room: got 0x%02X, want ROOM_JOINED", rt)
	}
	id := r.u64()
	if r.err != nil {
		t.Fatalf("ROOM_JOINED: %v", r.err)
	}
	return id
}

// TestRandomRoomIDs: room ids are random, non-zero, below 2^53 and distinct, so they say nothing about how many rooms
// a server has had and one room's id does not give away the next one.
func TestRandomRoomIDs(t *testing.T) {
	s, addr := startServer(t)
	s.maxPlayerRooms = 0 // one owner makes every room
	owner := dial(t, addr, "NPWR00001_00", "alice", 3658)
	seen := map[uint64]bool{}
	var ids []uint64
	for i := 0; i < 8; i++ {
		id := createRoomID(t, owner)
		if id == 0 || id > maxRoomID {
			t.Fatalf("room id %d outside 1..2^53-1", id)
		}
		if seen[id] {
			t.Fatalf("room id %d handed out twice", id)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	counting := true // 8 ids that count up by one would be the old counter (chance of random: about 2^-370)
	for i := 1; i < len(ids); i++ {
		if ids[i] != ids[i-1]+1 {
			counting = false
		}
	}
	if counting {
		t.Fatalf("room ids %v count up by one, want random ids", ids)
	}
}

// TestRoomIDsSortOldestFirst: a search lists a title's rooms in the order they were created, whatever their ids.
func TestRoomIDsSortOldestFirst(t *testing.T) {
	s, addr := startServer(t)
	s.maxPlayerRooms = 0
	owner := dial(t, addr, "NPWR00001_00", "alice", 3658)
	searcher := dial(t, addr, "NPWR00001_00", "bob", 3659)
	var created []uint64
	for i := 0; i < 6; i++ {
		created = append(created, createRoomID(t, owner))
	}
	rt, r := searcher.call(msgSearchRooms, searchBody(0, 100))
	if rt != msgRoomList {
		t.Fatalf("search: got 0x%02X, want ROOM_LIST", rt)
	}
	r.u16() // total
	count := int(r.u16())
	if count != len(created) {
		t.Fatalf("search listed %d rooms, want %d", count, len(created))
	}
	for i := 0; i < count; i++ {
		id := r.u64()
		r.str(16)
		r.u8()
		r.u8()
		r.u32()
		r.blob()
		if id != created[i] {
			t.Fatalf("entry %d is room %d, want %d (creation order %v)", i, id, created[i], created)
		}
	}
	if r.err != nil {
		t.Fatalf("ROOM_LIST: %v", r.err)
	}
}
