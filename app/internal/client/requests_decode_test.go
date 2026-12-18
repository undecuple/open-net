package client

import (
	"strings"
	"testing"
)

// The decoders of the later replies against bytes a server should never send: a client reads what the network gives it.

func name16(s string) []byte { return append([]byte(s), make([]byte, 16-len(s))...) }

func TestNormalizeRoomCode(t *testing.T) {
	good := map[string]string{"K7M2Q9XA": "K7M2Q9XA", "k7m2q9xa": "K7M2Q9XA", "OIL0O1IL": "01100111"}
	for in, want := range good {
		if got, ok := NormalizeRoomCode(in); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "K7M2Q9X", "K7M2Q9XAB", "K7M2Q9XU", "K7M2Q9X!", "K7M2 9XA", "K7M2Q9X\x00", "ÄÄÄÄ", "ＫＫＫＫＫＫＫＫ"} {
		if got, ok := NormalizeRoomCode(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestDecodeRoomAccessRefusals(t *testing.T) {
	code := []byte("K7M2Q9XA")
	if a := decodeRoomAccess(&decoder{b: append([]byte{1}, code...)}); !a.InviteOnly || a.Code != "K7M2Q9XA" {
		t.Errorf("invite-only: %+v", a)
	}
	if a := decodeRoomAccess(&decoder{b: append([]byte{0}, make([]byte, 8)...)}); a.InviteOnly || a.Code != "" {
		t.Errorf("public: %+v", a)
	}
	for name, b := range map[string][]byte{
		"mode 2": append([]byte{2}, code...), "short": {1, 'A'}, "empty": nil,
	} {
		d := &decoder{b: b}
		decodeRoomAccess(d)
		if d.err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDecodeExternalRefusals(t *testing.T) {
	entry := func(id uint64, found byte) []byte {
		e := &encoder{}
		e.u64(id)
		e.u8(found)
		if found == 1 {
			e.b = append(e.b, name16("own")...)
			e.u8(1)
			e.u8(4)
			e.u32(9)
			e.blob([]byte("x"))
		}
		return e.b
	}
	ok := append([]byte{2}, append(entry(5, 1), entry(6, 0)...)...)
	if got := decodeExternal(&decoder{b: ok}, []uint64{5, 6}); len(got) != 2 || !got[0].Found || got[0].Room.Owner != "own" || got[1].Found {
		t.Errorf("good reply: %+v", got)
	}
	for name, c := range map[string]struct {
		b    []byte
		want []uint64
	}{
		"fewer results than ids": {ok, []uint64{5, 6, 7}},
		"more results than ids":  {ok, []uint64{5}},
		"results out of order":   {ok, []uint64{6, 5}},
		"found byte 2":           {append([]byte{1}, entry(5, 2)...), []uint64{5}},
		"truncated entry":        {ok[:len(ok)-3], []uint64{5, 6}},
		"empty":                  {nil, []uint64{5}},
	} {
		d := &decoder{b: c.b}
		decodeExternal(d, c.want)
		if d.err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDecodeUsersRefusals(t *testing.T) {
	user := func(n string, online, count byte, room *uint64) []byte {
		e := &encoder{}
		e.b = append(e.b, name16(n)...)
		e.u8(online)
		e.u8(count)
		if room != nil {
			e.u64(*room)
		}
		return e.b
	}
	r77 := uint64(77)
	names := []string{"alice", "bob"}
	plain := append(user("alice", 1, 2, nil), user("bob", 0, 0, nil)...)
	withRoom := append(user("alice", 1, 2, &r77), user("bob", 0, 0, new(uint64))...)

	if got := decodeUsers(&decoder{b: plain}, names, false); len(got) != 2 || !got[0].Online || got[0].InRoomCount != 2 || got[1].Online {
		t.Errorf("plain: %+v", got)
	}
	if got := decodeUsers(&decoder{b: withRoom}, names, true); got[0].Room != 77 || got[1].Room != 0 {
		t.Errorf("with rooms: %+v", got)
	}
	// a server without CapUsersRoom answers 18-byte entries to a request for rooms
	if got := decodeUsers(&decoder{b: plain}, names, true); len(got) != 2 || got[0].Room != 0 || !got[0].Online {
		t.Errorf("old server: %+v", got)
	}
	for name, c := range map[string]struct {
		b     []byte
		rooms bool
	}{
		"26-byte entries to a plain request": {withRoom, false},
		"a byte too many":                    {append(plain[:len(plain):len(plain)], 0), false},
		"a byte too few":                     {plain[:len(plain)-1], false},
		"entries for other names":            {append(user("bob", 1, 1, nil), user("alice", 0, 0, nil)...), false},
		"online byte 2":                      {append(user("alice", 2, 1, nil), user("bob", 0, 0, nil)...), false},
		"no entries":                         {nil, false},
		"mixed sizes":                        {append(user("alice", 1, 2, &r77), user("bob", 0, 0, nil)...), true},
	} {
		d := &decoder{b: c.b}
		decodeUsers(d, names, c.rooms)
		if d.err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCheckersOfTheLaterRequests(t *testing.T) {
	for _, k := range []string{"a", "b7-3f9a", strings.Repeat("~", 64), "!"} {
		if err := checkCompatKey(k); err != nil {
			t.Errorf("key %q: %v", k, err)
		}
	}
	for _, k := range []string{"", strings.Repeat("k", 65), " ", "a b", "\x00", "\x7f", "é"} {
		if checkCompatKey(k) == nil {
			t.Errorf("key %q accepted", k)
		}
	}
	if checkNames([]string{"a"}) != nil || checkNames(make([]string, 0)) == nil {
		t.Error("name list bounds")
	}
}
