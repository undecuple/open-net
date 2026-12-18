package main

import (
	"fmt"
	"testing"
)

// Tests for the flags filter of SEARCH_ROOMS (rooms.go searchRooms, GET_CAPS bit capSearchFilter).

const (
	sfClosed = 0x80000000 // example title bits: the server does not know what a flag means
	sfHidden = 0x10000000
)

func sfBody(start, max uint16, filter ...uint32) []byte {
	w := &writer{}
	w.u16(start)
	w.u16(max)
	for _, f := range filter {
		w.u32(f)
	}
	return w.b
}

// sfList sends a search and returns the room flags in the page, total and the reply type (and the error code for an error).
func sfList(c *tc, body []byte) (flags []uint32, total int, rt byte, code uint32) {
	c.t.Helper()
	rt, r := c.call(msgSearchRooms, body)
	if rt == msgError {
		return nil, 0, rt, r.u32()
	}
	total, count := int(r.u16()), int(r.u16())
	for i := 0; i < count; i++ {
		r.u64()
		r.str(16)
		r.u8()
		r.u8()
		flags = append(flags, r.u32())
		r.blob()
	}
	return flags, total, rt, 0
}

func sfRoom(t *testing.T, c *tc, max uint8, flags uint32) uint64 {
	t.Helper()
	w := &writer{}
	w.u8(max)
	w.u32(flags)
	w.blob(nil)
	w.blob(nil)
	w.blob(nil)
	rt, r := c.call(msgCreateRoom, w.b)
	if rt != msgRoomJoined {
		t.Fatalf("create: 0x%02X", rt)
	}
	return r.u64()
}

func TestSearchFlagFilter(t *testing.T) {
	addr := start(t)
	// one host a room: the server keeps a player to a few rooms, so each room has its own host
	var hosts []*tc
	for i, f := range []uint32{0, sfClosed, sfHidden, sfClosed | sfHidden, 0x1} {
		h := dial(t, addr, "NPWR00001_00", fmt.Sprintf("host%d", i), 3658)
		sfRoom(t, h, 4, f)
		hosts = append(hosts, h)
	}
	seeker := dial(t, addr, "NPWR00001_00", "seeker", 3659)

	for _, tc := range []struct {
		name        string
		body        []byte
		want        []uint32
		wantMissing string
	}{
		{"no filter lists every room", sfBody(0, 10), []uint32{0, sfClosed, sfHidden, sfClosed | sfHidden, 1}, ""},
		{"mask 0 value 0 lists every room", sfBody(0, 10, 0, 0), []uint32{0, sfClosed, sfHidden, sfClosed | sfHidden, 1}, ""},
		{"leave hidden out", sfBody(0, 10, sfHidden, 0), []uint32{0, sfClosed, 1}, ""},
		{"leave closed and hidden out", sfBody(0, 10, sfClosed|sfHidden, 0), []uint32{0, 1}, ""},
		{"only hidden", sfBody(0, 10, sfHidden, sfHidden), []uint32{sfHidden, sfClosed | sfHidden}, ""},
		{"an exact match of two bits", sfBody(0, 10, sfClosed|sfHidden, sfClosed|sfHidden), []uint32{sfClosed | sfHidden}, ""},
		{"a low bit", sfBody(0, 10, 1, 1), []uint32{1}, ""},
		{"no room matches", sfBody(0, 10, 0x2, 0x2), nil, ""},
	} {
		got, total, rt, _ := sfList(seeker, tc.body)
		if rt != msgRoomList || fmt.Sprint(got) != fmt.Sprint(tc.want) || total != len(tc.want) {
			t.Errorf("%s: got %x total %d (0x%02X), want %x total %d", tc.name, got, total, rt, tc.want, len(tc.want))
		}
	}

	// paging follows the filtered list: start and max count only the rooms that pass, and total is their number
	got, total, _, _ := sfList(seeker, sfBody(1, 1, sfHidden, 0))
	if fmt.Sprint(got) != fmt.Sprint([]uint32{sfClosed}) || total != 3 {
		t.Errorf("page 1 of the unhidden: %x total %d", got, total)
	}
	got, total, _, _ = sfList(seeker, sfBody(3, 5, sfHidden, 0))
	if len(got) != 0 || total != 3 {
		t.Errorf("past the end of the filtered list: %x total %d", got, total)
	}

	// a value with a bit outside the mask can match nothing: ERROR 1, not an empty list
	if _, _, rt, code := sfList(seeker, sfBody(0, 10, sfHidden, sfClosed)); rt != msgError || code != errBadRequest {
		t.Errorf("value outside the mask: 0x%02X code %d", rt, code)
	}

	// trailing bytes that are not exactly a filter are ignored, as before the filter: 4 and 12 bytes give the whole list
	for _, extra := range [][]uint32{{sfHidden}, {sfHidden, 0, 0}} {
		got, total, rt, _ := sfList(seeker, sfBody(0, 10, extra...))
		if rt != msgRoomList || len(got) != 5 || total != 5 {
			t.Errorf("%d trailing bytes: %x total %d", 4*len(extra), got, total)
		}
	}

	// a room that is full or invite-only is still left out of a filtered search
	full := dial(t, addr, "NPWR00001_00", "fullhost", 3660)
	fid := sfRoom(t, full, 1, 0)
	if got, _, _, _ := sfList(seeker, sfBody(0, 10, sfHidden, 0)); len(got) != 3 {
		t.Errorf("a full room was listed: %x", got)
	}
	lone := dial(t, addr, "NPWR00001_00", "lonehost", 3661)
	lid := sfRoom(t, lone, 4, 0)
	if got, _, _, _ := sfList(seeker, sfBody(0, 10, sfHidden, 0)); len(got) != 4 {
		t.Fatalf("the new room was not listed: %x", got)
	}
	w := &writer{}
	w.u64(lid)
	w.u8(accessCode)
	lone.call(msgSetRoomAccess, w.b)
	if got, total, _, _ := sfList(seeker, sfBody(0, 10, sfHidden, 0)); len(got) != 3 || total != 3 {
		t.Errorf("an invite-only room was listed: %x", got)
	}
	_ = fid

	// the owner changes a room's flags: the filter follows
	w = &writer{}
	w.u64(lid)
	w.u8(accessPublic)
	lone.call(msgSetRoomAccess, w.b)
	w = &writer{}
	w.u64(lid)
	w.u8(2) // SET_ROOM_DATA which 2: the flags
	w.blob([]byte{0x10, 0, 0, 0})
	if rt, _ := lone.call(msgSetRoomData, w.b); rt != msgOK {
		t.Fatalf("set flags: 0x%02X", rt)
	}
	if got, _, _, _ := sfList(seeker, sfBody(0, 10, sfHidden, 0)); len(got) != 3 {
		t.Errorf("a room that became hidden was listed: %x", got)
	}
	if got, _, _, _ := sfList(seeker, sfBody(0, 10, sfHidden, sfHidden)); len(got) != 3 {
		t.Errorf("a room that became hidden was not found by its flag: %x", got)
	}
	_ = hosts
}

func TestSearchFilterKeepsTitleAndKey(t *testing.T) {
	addr := start(t)
	h := dial(t, addr, "NPWR00001_00", "host", 3658)
	sfRoom(t, h, 4, sfHidden)
	other := dial(t, addr, "NPWR99999_00", "other", 3658)
	if got, total, _, _ := sfList(other, sfBody(0, 10, sfHidden, sfHidden)); len(got) != 0 || total != 0 {
		t.Errorf("another title saw the room: %x", got)
	}
	keyed := dial(t, addr, "NPWR00001_00", "keyed", 3659)
	w := &writer{}
	w.blob([]byte("k"))
	if rt, _ := keyed.call(msgSetCompatKey, w.b); rt != msgOK {
		t.Fatalf("set compat key: 0x%02X", rt)
	}
	if got, total, _, _ := sfList(keyed, sfBody(0, 10, sfHidden, sfHidden)); len(got) != 0 || total != 0 {
		t.Errorf("a player with another key saw the room: %x", got)
	}
}
