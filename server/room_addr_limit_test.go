package main

import (
	"fmt"
	"net/netip"
	"testing"
)

// fillRooms plays four addresses that each open conns connections and create rooms on every one of them until refused,
// then a player from a fifth address creates a room in another title. It returns the rooms created and the type of the
// fifth player's answer.
func fillRooms(t *testing.T, maxRooms, perAddr, conns int) (created int, other byte) {
	s, addr := startServer(t)
	s.mu.Lock()
	s.maxRooms, s.maxRoomsPerAddr = maxRooms, perAddr
	s.mu.Unlock()
	for a := 0; a < 4; a++ {
		for i := 0; i < conns; i++ {
			c := dialFrom(t, addr, fmt.Sprintf("127.0.0.%d", 2+a), fmt.Sprintf("JUNK%04d_00", a*conns+i), fmt.Sprintf("r%d", a*conns+i))
			for k := 0; k < 8; k++ {
				if rt, _ := c.call(msgCreateRoom, createBody(nil)); rt == msgRoomJoined {
					created++
				}
			}
		}
	}
	v := dialFrom(t, addr, "127.0.0.9", "NPWR00001_00", "realhost")
	rt, _ := v.call(msgCreateRoom, createBody(nil))
	return created, rt
}

// A handful of addresses cannot take every room on the server: each stops at -max-rooms-per-addr. The control turns
// the limit off and shows the same four addresses then use up -max-rooms.
func TestRoomsFewAddressesCannotFill(t *testing.T) {
	created, other := fillRooms(t, 40, 8, 4)
	if created != 32 || other != msgRoomJoined {
		t.Fatalf("four addresses created %d rooms (want 4 x 8); another player's CREATE_ROOM: 0x%02X, want ROOM_JOINED", created, other)
	}
	t.Run("control without the per-address limit", func(t *testing.T) {
		created, other := fillRooms(t, 40, 0, 4)
		if created != 40 || other != msgError {
			t.Fatalf("without the limit four addresses created %d rooms and the other got 0x%02X; want 40 and ERROR", created, other)
		}
	})
}

// The count is per address, an IPv6 /64 counting as one; a closed room no longer counts, and a room stays counted
// under the address of the player who created it after that player leaves it to someone from elsewhere.
func TestRoomsPerAddressCount(t *testing.T) {
	s := NewServer(100, false)
	s.maxRoomsPerAddr = 2
	n := uint32(0)
	player := func(addr string) *client {
		n++
		return &client{id: n, commID: "NPWR00001_00", onlineID: fmt.Sprint("p", n), addr: netip.MustParseAddr(addr), rooms: map[uint64]*room{}, conn: pipeConn(t)}
	}
	create := func(c *client) (byte, *room) {
		rt, body := s.createRoom(c, 1, &reader{b: createBody(nil)})
		if rt != msgRoomJoined {
			return rt, nil
		}
		r := &reader{b: body}
		r.u32()
		return rt, s.rooms[r.u64()]
	}
	a1, a2 := player("2001:db8:1:2::1"), player("2001:db8:1:2:ffff::9") // one /64
	if rt, _ := create(a1); rt != msgRoomJoined {
		t.Fatalf("first room: 0x%02X", rt)
	}
	_, second := create(a2)
	if second == nil {
		t.Fatal("second room from the same /64 refused")
	}
	if rt, _ := create(a2); rt != msgError {
		t.Fatalf("third room from the same /64: 0x%02X, want ERROR", rt)
	}
	if rt, _ := create(player("2001:db8:1:3::1")); rt != msgRoomJoined {
		t.Fatalf("another /64 refused: 0x%02X", rt)
	}
	if rt, _ := create(player("192.0.2.1")); rt != msgRoomJoined {
		t.Fatalf("an IPv4 address refused: 0x%02X", rt)
	}
	// a2's room handed to a player from elsewhere still counts for the /64 until it closes
	b := player("198.51.100.4")
	s.addMember(second, b, nil)
	s.leave(second, a2)
	if rt, _ := create(a1); rt != msgError {
		t.Fatalf("a room handed over freed the creator's count: 0x%02X", rt)
	}
	s.leave(second, b) // closes it
	if rt, _ := create(a1); rt != msgRoomJoined {
		t.Fatalf("a closed room still counts: 0x%02X", rt)
	}
	if got := s.addrRooms[addrLimitKey(a1.addr)]; got != 2 {
		t.Fatalf("count for the /64: %d, want 2", got)
	}
}
