package client

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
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
	for _, bad := range []string{"", "K7M2Q9X", "K7M2Q9XAB", "K7M2Q9XU", "K7M2Q9X!", "K7M2 9XA", "K7M2Q9X\x00", "ÄÄÄÄ", "ＫＫＫＫＫＫＫＫ", "AAAAAAı"} {
		if got, ok := NormalizeRoomCode(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestDecodeRoomAccessRefusals(t *testing.T) {
	code := []byte("K7M2Q9XA")
	private := &decoder{b: append([]byte{1}, code...)}
	if a := decodeRoomAccess(private); private.err != nil || !a.InviteOnly || a.Code != "K7M2Q9XA" {
		t.Errorf("invite-only: %+v, %v", a, private.err)
	}
	public := &decoder{b: make([]byte, 9)}
	if a := decodeRoomAccess(public); public.err != nil || a.InviteOnly || a.Code != "" {
		t.Errorf("public: %+v, %v", a, public.err)
	}
	for name, b := range map[string][]byte{
		"mode 2": append([]byte{2}, code...), "short": {1, 'A'}, "empty": nil,
		"public with code":          append([]byte{0}, code...),
		"public with last byte set": []byte("\x00\x00\x00\x00\x00\x00\x00\x00A"),
		"empty private code":        append([]byte{1}, make([]byte, 8)...),
		"partial private code":      []byte("\x01ABC\x00EFGH"),
	} {
		d := &decoder{b: b}
		decodeRoomAccess(d)
		if d.err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRecordedRank(t *testing.T) {
	nc, peer := net.Pipe()
	c := newConn(nc)
	defer c.Close()
	defer peer.Close()
	go func() {
		for _, rank := range []uint32{0, 1} {
			_, p, err := readFrame(peer)
			if err != nil {
				return
			}
			writeFrame(peer, typeScoreRecorded, (&wbuf{}).raw(p[:4]).u32(rank).b)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if rank, err := c.RecordScore(ctx, Score{}); err == nil {
		t.Errorf("accepted recorded rank %d", rank)
	}
	if rank, err := c.RecordScore(ctx, Score{}); err != nil || rank != 1 {
		t.Errorf("rank %d, %v, want 1", rank, err)
	}
}

func TestRequestLimits(t *testing.T) {
	if MaxScoreComment != 64 || MaxRankingRows != 100 || MaxMemberData != 4096 {
		t.Fatal("client limits differ from the protocol")
	}
	// A request that gets as far as call sees ErrClosed.
	c := &Conn{err: ErrClosed}
	ctx := t.Context()
	for _, extra := range []int{0, 1} {
		_, comment := c.RecordScore(ctx, Score{Comment: make([]byte, 64+extra)})
		_, rows := c.Ranking(ctx, 1, 1, uint16(100+extra))
		member := c.SetMemberData(ctx, 1, make([]byte, 4096+extra))
		for field, err := range map[string]error{"comment": comment, "rows": rows, "member": member} {
			if err == nil || errors.Is(err, ErrClosed) != (extra == 0) {
				t.Errorf("%s at limit + %d: %v", field, extra, err)
			}
		}
	}
}

func TestFixedText(t *testing.T) {
	const raw, want = "Zoë\x01\x1f\x7f", "Zoë???"
	name := raw + "\x00junk"
	m := decodeMember(&decoder{b: seedMember(1, name, 1, "\x01")})
	if m.OnlineID != want || string(m.Data) != "\x01" {
		t.Errorf("member %+v", m)
	}
	list := (&wbuf{}).u16(1).u16(1).u64(1).str(name, 16).u8(1).u8(2).u32(0).blob("").b
	if got := decodeRoomList(&decoder{b: list}).Rooms[0].Owner; got != want {
		t.Errorf("owner %q", got)
	}
	rows := (&wbuf{}).u32(0).u16(1).u32(0).str(name, 16).u64(0).blob("").u64(0).b
	if got := decodeRanking(&decoder{b: rows}).Rows[0]; got.OnlineID != want || got.Rank != 0 {
		t.Errorf("missing score %+v", got)
	}
	inv := (&wbuf{}).str(name, 16).u64(0).blob("").blob("").blob("").b
	if p, err := decodePush(typeInvite, inv); err != nil || p.(*Invite).From != want {
		t.Errorf("invite %+v, %v", p, err)
	}
	users := (&wbuf{}).str(name, 16).u8(0).u8(0).b
	d := &decoder{b: users}
	if got := decodeUsers(d, []string{raw}, false); d.err != nil || got[0].OnlineID != want {
		t.Errorf("users %+v, %v", got, d.err)
	}
	d = &decoder{b: users}
	decodeUsers(d, []string{want}, false)
	if d.err == nil {
		t.Error("accepted a different name with the same display text")
	}
	d = &decoder{b: []byte("\x01AB\x01\x1f\x7f\xffCD")}
	if a := decodeRoomAccess(d); d.err != nil || a.Code != "AB????CD" {
		t.Errorf("code %q, %v", a.Code, d.err)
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
