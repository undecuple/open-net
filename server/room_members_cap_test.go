package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// joinedMax is the max field of a ROOM_JOINED reply: room_id u64 | my_member u16 | owner u16 | max u8.
func joinedMax(t *testing.T, x res, what string) uint8 {
	t.Helper()
	if x.rt != msgRoomJoined {
		t.Fatalf("%s: got 0x%02X, want ROOM_JOINED", what, x.rt)
	}
	x.r.u64()
	x.r.u16()
	x.r.u16()
	return x.r.u8()
}

// roomMaxes are the capacities of the server's open rooms, read under its lock.
func roomMaxes(s *Server) map[uint64]uint8 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uint64]uint8{}
	for id, r := range s.rooms {
		out[id] = r.max
	}
	return out
}

// By default a room is at most 16 members: 16 is made as asked, and a CREATE_ROOM that asks for 17 or 255 gets a room of
// 16, said in ROOM_JOINED, instead of an error. That room then takes 16 members and refuses the 17th as full.
func TestMaxRoomMembersDefault(t *testing.T) {
	s, addr := startServer(t)
	if s.maxRoomMembers != 16 || defaultMaxRoomMembers != 16 {
		t.Fatalf("default %d (const %d), want 16", s.maxRoomMembers, defaultMaxRoomMembers)
	}
	a := dial(t, addr, "NPWR00001_00", "alice", 3658)
	for _, c := range []struct{ ask, want uint8 }{{2, 2}, {16, 16}, {17, 16}, {255, 16}} {
		if got := joinedMax(t, createSized(a, c.ask), fmt.Sprintf("room of %d", c.ask)); got != c.want {
			t.Fatalf("asked %d: ROOM_JOINED max %d, want %d", c.ask, got, c.want)
		}
	}
	for id, max := range roomMaxes(s) {
		if max > 16 {
			t.Fatalf("room %d holds max %d", id, max)
		}
	}
	host := dial(t, addr, "NPWR00001_00", "host", 3600)
	room := wantRoom(t, createSized(host, 17), "host's room of 17")
	for i := 1; i < 16; i++ {
		m := dial(t, addr, "NPWR00001_00", fmt.Sprintf("member%d", i), uint16(3600+i))
		if got := joinID(m, room); got.rt != msgRoomJoined {
			t.Fatalf("member %d of 16: got 0x%02X", i+1, got.rt)
		}
	}
	late := dial(t, addr, "NPWR00001_00", "late", 3700)
	got := joinID(late, room)
	if got.rt != msgError {
		t.Fatalf("17th member: got 0x%02X, want ERROR", got.rt)
	}
	if code := got.r.u32(); code != errRoomFull {
		t.Fatalf("17th member: error %d, want %d (room full)", code, errRoomFull)
	}
}

// A custom cap lowers rooms to it and leaves smaller ones alone; 255 makes every size as asked, as before the cap.
func TestMaxRoomMembersCustom(t *testing.T) {
	s, addr := startServer(t)
	s.mu.Lock()
	s.maxRoomMembers = 4
	s.mu.Unlock()
	a := dial(t, addr, "NPWR00001_00", "alice", 3658)
	for _, c := range []struct{ ask, want uint8 }{{1, 1}, {3, 3}, {4, 4}, {5, 4}, {16, 4}} {
		if got := joinedMax(t, createSized(a, c.ask), fmt.Sprintf("cap 4, room of %d", c.ask)); got != c.want {
			t.Fatalf("cap 4, asked %d: max %d, want %d", c.ask, got, c.want)
		}
	}
	s.mu.Lock()
	s.maxRoomMembers = 255
	s.mu.Unlock()
	b := dial(t, addr, "NPWR00001_00", "bob", 3659)
	for _, ask := range []uint8{17, 64, 255} {
		if got := joinedMax(t, createSized(b, ask), fmt.Sprintf("cap 255, room of %d", ask)); got != ask {
			t.Fatalf("cap 255, asked %d: max %d", ask, got)
		}
	}
}

// A title's max_room_size applies to the size after the cap: a rule above the cap never refuses, one below it still does.
func TestMaxRoomMembersWithTitleRule(t *testing.T) {
	s, addr := startServer(t)
	setRules(t, s, `{"version":1,"titles":{"`+titleA+`":{"max_room_size":20},"`+titleB+`":{"max_room_size":8}}}`)
	a, b := dial(t, addr, titleA, "alice", 3658), dial(t, addr, titleB, "bob", 3659)
	if got := joinedMax(t, createSized(a, 24), "rule 20, room of 24"); got != 16 {
		t.Fatalf("rule 20, asked 24: max %d, want 16", got)
	}
	wantLimit(t, createSized(b, 12), "rule 8, room of 12")
	wantLimit(t, createSized(b, 255), "rule 8, room of 255")
	if got := joinedMax(t, createSized(b, 8), "rule 8, room of 8"); got != 8 {
		t.Fatalf("rule 8, asked 8: max %d", got)
	}
	checkTitleRooms(t, s)
}

// An xlive REGISTER is a room too: a session asked for more than the cap gets the cap, shown in SESSION_LIST.
func TestMaxRoomMembersXLive(t *testing.T) {
	_, addr := startXLive(t, nil)
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(xlKey(1), 32, nil))
	list := host.search(0)
	// count(2), then xnkid(8) xnaddr(36) cur(1) max(1) qos_len(2)
	if xlCount(list) != 1 || len(list) < 2+8+36+2 {
		t.Fatalf("SESSION_LIST % x", list)
	}
	if max := list[2+8+36+1]; max != 16 {
		t.Fatalf("session asked for 32 shows max %d, want 16", max)
	}
	host.send(xlRegister, xlRegisterBody(xlKey(2), 12, nil)) // replaces the first; under the cap, kept as asked
	if max := host.search(0)[2+8+36+1]; max != 12 {
		t.Fatalf("session asked for 12 shows max %d", max)
	}
}

// /api/stats and the admin state show the cap in limits, as max_room_members.
func TestMaxRoomMembersInLimits(t *testing.T) {
	s := NewServer(10, false)
	s.maxRoomMembers = 24
	b, err := json.Marshal(s.limitsInForce())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"max_room_members":24`) {
		t.Fatalf("limits: %s", b)
	}
}

// -max-room-members takes 2 to 255, from the command line or the environment; anything else stops the server at start.
func TestMaxRoomMembersFlag(t *testing.T) {
	for _, c := range []struct {
		n  int
		ok bool
	}{{1, false}, {2, true}, {16, true}, {255, true}, {256, false}, {0, false}, {-1, false}} {
		if err := checkMaxRoomMembers(c.n); (err == nil) != c.ok {
			t.Errorf("checkMaxRoomMembers(%d) = %v", c.n, err)
		}
	}
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	const want = "-max-room-members must be from 2 to 255"
	for _, env := range []string{
		"OPEN_NET_TEST_ARGS=-max-room-members=1",
		"OPEN_NET_TEST_ARGS=-max-room-members=256",
		"OPEN_NET_TEST_ARGS=-max-room-members=0",
		"OPEN_NET_MAX_ROOM_MEMBERS=300",
		"OPEN_NET_MAX_ROOM_MEMBERS=lots",
	} {
		// A server that wrongly accepts the value would serve until killed: the timeout turns that into a failure.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
		cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_ADDR=127.0.0.1:0", env)
		out, err := cmd.CombinedOutput()
		cancel()
		w := want
		if strings.HasSuffix(env, "lots") {
			w = "OPEN_NET_MAX_ROOM_MEMBERS: not a number"
		}
		if err == nil || !strings.Contains(string(out), w) {
			t.Fatalf("%s: want a refusal with %q, got %v:\n%s", env, w, err, out)
		}
	}
}
