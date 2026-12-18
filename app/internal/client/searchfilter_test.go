package client

import (
	"fmt"
	"strings"
	"testing"
)

// SearchRoomsFlags against the real server: the flags filter of SEARCH_ROOMS.
func TestConformanceSearchRoomsFlags(t *testing.T) {
	const closed, hidden = 0x80000000, 0x10000000
	addr := startServer(t)
	ctx := testCtx(t)
	for i, f := range []uint32{0, closed, hidden, closed | hidden} {
		h, _ := hello(t, addr, fmt.Sprintf("host%d", i), 0)
		if _, err := h.CreateRoom(ctx, CreateRoom{Max: 4, Flags: f}); err != nil {
			t.Fatal(err)
		}
	}
	seeker, _ := hello(t, addr, "seeker", 0)
	caps, err := seeker.Caps(ctx, 0)
	if err != nil || caps.Bits&CapSearchFilter == 0 || CapSearchFilter != 0x1000 { // bit 12 on the wire; bit 11 is not assigned here
		t.Fatalf("caps %+v, %v", caps, err)
	}

	flagsOf := func(l RoomList) string {
		var out []string
		for _, r := range l.Rooms {
			out = append(out, fmt.Sprintf("%x", r.Flags))
		}
		return strings.Join(out, ",")
	}
	all, err := seeker.SearchRooms(ctx, 0, 10)
	if err != nil || all.Total != 4 || len(all.Rooms) != 4 {
		t.Fatalf("plain search: %+v %v", all, err)
	}
	for _, tc := range []struct {
		name        string
		mask, value uint32
		want        string
		total       int
	}{
		{"hidden left out", hidden, 0, "0,80000000", 2},
		{"closed and hidden left out", closed | hidden, 0, "0", 1},
		{"only hidden", hidden, hidden, "10000000,90000000", 2},
		{"everything", 0, 0, "0,80000000,10000000,90000000", 4},
	} {
		l, err := seeker.SearchRoomsFlags(ctx, 0, 10, tc.mask, tc.value)
		if err != nil || flagsOf(l) != tc.want || l.Total != tc.total {
			t.Errorf("%s: %q total %d, %v; want %q total %d", tc.name, flagsOf(l), l.Total, err, tc.want, tc.total)
		}
	}
	if l, err := seeker.SearchRoomsFlags(ctx, 1, 1, hidden, 0); err != nil || flagsOf(l) != "80000000" || l.Total != 2 {
		t.Errorf("page 1 of the unhidden: %q total %d, %v", flagsOf(l), l.Total, err)
	}
	// a value with a bit outside the mask is refused before it is sent
	if _, err := seeker.SearchRoomsFlags(ctx, 0, 10, hidden, closed); err == nil || !strings.HasPrefix(err.Error(), "search rooms: ") {
		t.Errorf("value outside the mask: %v", err)
	}
	// and by the server, if one sent it anyway
	_, err = seeker.call(ctx, "search rooms", typeSearchRooms, typeRoomList, func(e *encoder) {
		e.u16(0)
		e.u16(10)
		e.u32(hidden)
		e.u32(closed)
	})
	wantCode(t, err, ErrBadRequest)
}
