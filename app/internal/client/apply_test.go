package client

import "testing"

// Room.Apply must not write into storage a copy of the room, or a slice read earlier, still uses (found by FuzzApply).
func TestApplyLeavesHeldListsAlone(t *testing.T) {
	room := Room{ID: 7, Owner: 1, Members: []Member{{ID: 1, Owner: true}, {ID: 2}, {ID: 3}}}

	// a member leaves: a list read before keeps its members and its owner flags
	before := room.Members
	room.Apply(&MemberLeft{Room: 7, Member: 2, Owner: 3})
	if len(before) != 3 || before[0].ID != 1 || before[1].ID != 2 || before[2].ID != 3 || !before[0].Owner || before[2].Owner {
		t.Fatalf("a member list held before the leave was rewritten: %+v", before)
	}
	if len(room.Members) != 2 || room.Members[0].ID != 1 || room.Members[1].ID != 3 || room.Members[0].Owner || !room.Members[1].Owner {
		t.Fatalf("members after the leave: %+v", room.Members)
	}

	// two copies of a room take different joins: each keeps its own
	room.Apply(&MemberJoined{Room: 7, Member: Member{ID: 4}}) // leaves spare room in the array
	a, b := room, room
	a.Apply(&MemberJoined{Room: 7, Member: Member{ID: 5}})
	b.Apply(&MemberJoined{Room: 7, Member: Member{ID: 6}})
	if a.Members[len(a.Members)-1].ID != 5 || b.Members[len(b.Members)-1].ID != 6 {
		t.Fatalf("joins on two copies collided: %+v and %+v", a.Members, b.Members)
	}

	// two copies take different routes: the map is not shared
	a.Apply(&Route{Room: 7, UserID: 1, Flags: 1})
	b.Apply(&Route{Room: 7, UserID: 2, Flags: 1})
	if len(a.Routes) != 1 || len(b.Routes) != 1 || len(room.Routes) != 0 {
		t.Fatalf("routes are shared: %v %v %v", a.Routes, b.Routes, room.Routes)
	}
}

// A server cannot make the member list longer than ROOM_JOINED can describe.
func TestApplyBoundsTheMemberList(t *testing.T) {
	room := Room{ID: 7}
	for i := 0; i < maxMembers; i++ {
		if !room.Apply(&MemberJoined{Room: 7, Member: Member{ID: uint16(i)}}) {
			t.Fatalf("join %d refused", i)
		}
	}
	if room.Apply(&MemberJoined{Room: 7, Member: Member{ID: 999}}) || len(room.Members) != maxMembers {
		t.Fatalf("a join past %d members was taken (%d members)", maxMembers, len(room.Members))
	}
}
