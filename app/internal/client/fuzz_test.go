package client

// Native fuzz targets for what the client reads from a server and from the network (docs/testing.md, "Fuzzing the
// Go client"). Each target compares the real decoder with a small reference written here straight from the field
// lists in docs/protocol.md, using plain offsets and none of the decoder type, so that a wrong width, a wrong limit or a
// missing check shows as a difference and not only as a panic.
//
//	go test -run '^$' -fuzz '^FuzzDecodeReply$' -fuzztime 30s ./internal/client
//
// Without -fuzz, `go test` runs each target on its seeds, which is part of the normal suite.

import (
	"bytes"
	"context"
	"encoding/binary"
	"maps"
	"net"
	"net/netip"
	"reflect"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// ---- the reference: the layouts of docs/protocol.md as offsets ----

// refReader is a cursor over b that records the first short read.
type refReader struct {
	b   []byte
	off int
	bad bool
}

func (r *refReader) n(k int) []byte {
	if r.bad || r.off+k > len(r.b) {
		r.bad = true
		return make([]byte, k)
	}
	v := r.b[r.off : r.off+k]
	r.off += k
	return v
}
func (r *refReader) u8() uint8   { return r.n(1)[0] }
func (r *refReader) u16() uint16 { return binary.BigEndian.Uint16(r.n(2)) }
func (r *refReader) u32() uint32 { return binary.BigEndian.Uint32(r.n(4)) }
func (r *refReader) u64() uint64 { return binary.BigEndian.Uint64(r.n(8)) }
func (r *refReader) blob() []byte {
	return append([]byte(nil), r.n(int(r.u16()))...)
}
func (r *refReader) str(w int) string {
	f := r.n(w)
	if i := bytes.IndexByte(f, 0); i >= 0 {
		f = f[:i]
	}
	return string(f)
}
func (r *refReader) ip() netip.Addr { return netip.AddrFrom4([4]byte(r.n(4))) }

func (r *refReader) name() string {
	s := []rune(r.str(16))
	for i, c := range s {
		if c < 32 || c == 127 {
			s[i] = '?'
		}
	}
	return string(s)
}

func (r *refReader) member() Member {
	m := Member{ID: r.u16(), UserID: r.u32(), OnlineID: r.name()}
	ip := r.ip()
	m.Addr = netip.AddrPortFrom(ip, r.u16())
	m.Owner = r.u8() == 1
	m.Data = r.blob()
	return m
}

func (r *refReader) room() Room {
	x := Room{ID: r.u64(), MyMember: r.u16(), Owner: r.u16(), Max: r.u8(), Flags: r.u32()}
	x.External, x.Internal = r.blob(), r.blob()
	for i, n := 0, int(r.u8()); i < n && !r.bad; i++ {
		x.Members = append(x.Members, r.member())
	}
	return x
}

func (r *refReader) roomList() RoomList {
	l := RoomList{Total: int(r.u16())}
	for i, n := 0, int(r.u16()); i < n && !r.bad; i++ {
		ri := RoomInfo{ID: r.u64(), Owner: r.name(), Cur: r.u8(), Max: r.u8(), Flags: r.u32()}
		ri.External = r.blob()
		l.Rooms = append(l.Rooms, ri)
	}
	return l
}

func (r *refReader) ranking() Ranking {
	k := Ranking{Total: int(r.u32())}
	for i, n := 0, int(r.u16()); i < n && !r.bad; i++ {
		row := RankRow{Rank: r.u32(), OnlineID: r.name(), Score: int64(r.u64())}
		row.Comment = r.blob()
		row.Recorded = int64(r.u64())
		k.Rows = append(k.Rows, row)
	}
	return k
}

// ---- builders for seeds: a model encoder, written separately from the package's ----

type wbuf struct{ b []byte }

func (w *wbuf) u8(v uint8) *wbuf   { w.b = append(w.b, v); return w }
func (w *wbuf) u16(v uint16) *wbuf { w.b = binary.BigEndian.AppendUint16(w.b, v); return w }
func (w *wbuf) u32(v uint32) *wbuf { w.b = binary.BigEndian.AppendUint32(w.b, v); return w }
func (w *wbuf) u64(v uint64) *wbuf { w.b = binary.BigEndian.AppendUint64(w.b, v); return w }
func (w *wbuf) blob(v string) *wbuf {
	w.u16(uint16(len(v)))
	w.b = append(w.b, v...)
	return w
}
func (w *wbuf) str(s string, n int) *wbuf {
	f := make([]byte, n)
	copy(f, s)
	w.b = append(w.b, f...)
	return w
}
func (w *wbuf) raw(v []byte) *wbuf { w.b = append(w.b, v...); return w }

func seedMember(id uint16, name string, owner byte, data string) []byte {
	w := &wbuf{}
	w.u16(id).u32(uint32(id)*7).str(name, 16).raw([]byte{10, 0, 0, byte(id)}).u16(4000 + id).u8(owner).blob(data)
	return w.b
}

func seedRoom(members ...[]byte) []byte {
	w := &wbuf{}
	w.u64(0x0102030405060708).u16(1).u16(1).u8(4).u32(0xA5).blob("ext").blob("int").u8(uint8(len(members)))
	for _, m := range members {
		w.raw(m)
	}
	return w.b
}

func seedRoomList(rooms int) []byte {
	w := &wbuf{}
	w.u16(uint16(rooms)).u16(uint16(rooms))
	for i := 0; i < rooms; i++ {
		w.u64(uint64(i+1)).str("owner", 16).u8(1).u8(4).u32(0).blob("x")
	}
	return w.b
}

func seedRanking(rows int) []byte {
	w := &wbuf{}
	w.u32(uint32(rows)).u16(uint16(rows))
	for i := 0; i < rows; i++ {
		w.u32(uint32(i+1)).str("player", 16).u64(uint64(1000 - i)).blob("c").u64(1700000000)
	}
	return w.b
}

// ---- FuzzDecodeReply: every reply decoder against the reference ----

// FuzzDecodeReply feeds arbitrary bytes to each reply decoder (kind picks which of the six). The decoder must not panic; it
// must accept exactly what the reference accepts, read the same fields, and leave the same bytes over (a reply may
// carry bytes at the end, which are ignored); and every strict prefix of what it read must be refused.
func FuzzDecodeReply(f *testing.F) {
	for kind := byte(0); kind < 6; kind++ {
		f.Add(kind, []byte{})
	}
	hello := (&wbuf{}).u32(9).raw([]byte{203, 0, 113, 7}).u32(0xCAFE).u8(FlagRelay | FlagPass).b
	f.Add(byte(0), hello)
	f.Add(byte(0), append(append([]byte(nil), hello...), 1, 2, 3))
	f.Add(byte(0), hello[:len(hello)-1])
	f.Add(byte(1), []byte{0, 0, 0, 5})
	f.Add(byte(1), []byte{0, 0, 0})
	f.Add(byte(1), []byte{0, 0, 0, 5, 0})
	m1, m2 := seedMember(1, "alice", 1, "data-a"), seedMember(2, "bob", 0, "")
	f.Add(byte(2), seedRoom(m1, m2))
	f.Add(byte(2), seedRoom(m1, seedMember(3, "carol", 2, "")))
	f.Add(byte(2), seedRoom())
	f.Add(byte(2), append(seedRoom(m1), 0xFF))
	f.Add(byte(2), []byte{0xFF, 0xFF})
	f.Add(byte(3), seedRoomList(3))
	f.Add(byte(3), seedRoomList(0))
	f.Add(byte(3), []byte{0xFF, 0xFF, 0xFF, 0xFF})
	f.Add(byte(4), seedRanking(2))
	f.Add(byte(4), seedRanking(0))
	f.Add(byte(4), []byte{0, 0, 0, 1, 0xFF, 0xFF})
	f.Add(byte(5), (&wbuf{}).u32(0x7F1F).blob("0.18.0").b)
	f.Add(byte(5), (&wbuf{}).u32(0).blob("").b)
	f.Add(byte(5), (&wbuf{}).u32(1).u16(9).b)
	f.Fuzz(func(t *testing.T, kind byte, b []byte) {
		kind %= 6
		got, gotRest, gotErr := decodeKind(kind, b)
		want, wantRest, wantOK := refKind(kind, b)
		if (gotErr == nil) != wantOK {
			t.Fatalf("kind %d on %x: decoder error %v, reference ok %v", kind, b, gotErr, wantOK)
		}
		if gotErr != nil {
			return
		}
		if gotRest != wantRest {
			t.Fatalf("kind %d on %x: decoder left %d bytes, reference %d", kind, b, gotRest, wantRest)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("kind %d on %x:\n decoder   %+v\n reference %+v", kind, b, got, want)
		}
		if kind == 1 { // an AUTH reply is read by its length, so a prefix is a different message
			return
		}
		used := len(b) - gotRest
		for k := 0; k < used && k < 4096; k++ {
			if _, _, err := decodeKind(kind, b[:k]); err == nil {
				t.Fatalf("kind %d: the first %d of the %d bytes it read decoded without error", kind, k, used)
			}
		}
	})
}

// decodeKind runs one decoder and returns its value, the bytes it left over and its error.
func decodeKind(kind byte, b []byte) (any, int, error) {
	d := &decoder{b: b}
	var v any
	switch kind {
	case 0:
		v = decodeHelloAck(d)
	case 1:
		v = decodeAuthReply(d)
	case 2:
		v = decodeRoom(d)
	case 3:
		v = decodeRoomList(d)
	case 4:
		v = decodeRanking(d)
	case 5:
		v = decodeCaps(d)
	}
	if kind == 1 { // the AUTH reply never fails: a reply of any other length than 4 has no token
		return v, len(d.b), nil
	}
	_, err := finish("fuzz", d, v)
	return v, len(d.b), err
}

func refKind(kind byte, b []byte) (any, int, bool) {
	r := &refReader{b: b}
	var v any
	switch kind {
	case 0:
		v = HelloAck{UserID: r.u32(), PublicIP: r.ip(), Token: r.u32(), Flags: r.u8()}
	case 1:
		// a token only when the bytes after the request id are exactly four
		if len(b) == 4 {
			return AuthReply{Token: binary.BigEndian.Uint32(b), HasToken: true}, 0, true
		}
		return AuthReply{}, len(b), true
	case 2:
		v = r.room()
	case 3:
		v = r.roomList()
	case 4:
		v = r.ranking()
	case 5:
		bits := r.u32()
		v = Caps{Bits: bits, Version: string(r.blob())}
	}
	return v, len(b) - r.off, !r.bad
}

// ---- FuzzDecodePush ----

// FuzzDecodePush feeds any push type with any payload to decodePush. It must match the reference for the five
// decoded types, hand the other types back unchanged and as a copy, keep a notice's text to what the server
// promises (valid UTF-8, printable, at most 200 bytes), and never panic.
func FuzzDecodePush(f *testing.F) {
	f.Add(byte(typeMemberJoined), (&wbuf{}).u64(5).raw(seedMember(2, "bob", 0, "d")).b)
	f.Add(byte(typeInvite), (&wbuf{}).str("Zoë\x01", 16).u64(0).blob("hi").blob("").blob("").b)
	f.Add(byte(typeMemberLeft), (&wbuf{}).u64(5).u16(2).u16(1).b)
	f.Add(byte(typeRoute), (&wbuf{}).u64(5).u32(9).u8(1).b)
	f.Add(byte(typeNotice), (&wbuf{}).u32(300).blob("Server restarting in 5 minutes").b)
	f.Add(byte(typeNotice), (&wbuf{}).u32(0).blob("bad \xff\x1b[31m text").b)
	f.Add(byte(typeNotice), (&wbuf{}).u32(1).u16(9).b)
	f.Add(byte(0xA3), []byte("room data"))
	f.Add(byte(0xA6), []byte{})
	f.Add(byte(typeMemberJoined), []byte{})
	f.Fuzz(func(t *testing.T, typ byte, p []byte) {
		orig := append([]byte(nil), p...)
		got, err := decodePush(typ, p)
		r := &refReader{b: orig}
		switch typ {
		case typeInvite:
			want := &Invite{From: r.name(), Room: r.u64(), Subject: r.blob(), Body: r.blob(), Data: r.blob()}
			checkPush(t, typ, orig, got, err, r.bad, want)
		case typeMemberJoined:
			want := &MemberJoined{Room: r.u64(), Member: r.member()}
			checkPush(t, typ, orig, got, err, r.bad, want)
		case typeMemberLeft:
			want := &MemberLeft{Room: r.u64(), Member: r.u16(), Owner: r.u16()}
			checkPush(t, typ, orig, got, err, r.bad, want)
		case typeRoute:
			want := &Route{Room: r.u64(), UserID: r.u32(), Flags: r.u8()}
			checkPush(t, typ, orig, got, err, r.bad, want)
		case typeNotice:
			secs := r.u32()
			text := r.blob()
			if (err == nil) == r.bad {
				t.Fatalf("notice %x: decoder error %v, reference bad %v", orig, err, r.bad)
			}
			if err != nil {
				return
			}
			n := got.(*Notice)
			if n.Seconds != secs {
				t.Fatalf("notice %x: seconds %d, want %d", orig, n.Seconds, secs)
			}
			checkNoticeText(t, text, n.Text)
		default:
			if err != nil {
				t.Fatalf("type 0x%02X is not decoded but gave %v", typ, err)
			}
			raw := got.(*RawPush)
			if raw.Type != typ || !bytes.Equal(raw.Payload, orig) {
				t.Fatalf("raw push of type 0x%02X changed: %x", typ, raw.Payload)
			}
			for i := range p {
				p[i] ^= 0xFF
			}
			if !bytes.Equal(raw.Payload, orig) {
				t.Fatalf("raw push of type 0x%02X shares the frame's buffer", typ)
			}
		}
	})
}

func checkPush(t *testing.T, typ byte, in []byte, got Push, err error, refBad bool, want Push) {
	t.Helper()
	if (err == nil) == refBad {
		t.Fatalf("type 0x%02X on %x: decoder error %v, reference bad %v", typ, in, err, refBad)
	}
	if err == nil && !reflect.DeepEqual(got, want) {
		t.Fatalf("type 0x%02X on %x:\n decoder   %+v\n reference %+v", typ, in, got, want)
	}
}

// checkNoticeText holds a notice's text to its promise whatever the server sent.
func checkNoticeText(t *testing.T, in []byte, out string) {
	t.Helper()
	if len(out) > maxNotice {
		t.Fatalf("notice text of %d bytes from %q", len(out), in)
	}
	if !utf8.ValidString(out) {
		t.Fatalf("notice text %q from %q is not valid UTF-8", out, in)
	}
	for _, r := range out {
		if !unicode.IsPrint(r) {
			t.Fatalf("notice text %q from %q holds U+%04X, which is not printable", out, in, r)
		}
	}
	if cleanNotice([]byte(out)) != out {
		t.Fatalf("cleanNotice is not stable on its own output %q (from %q)", out, in)
	}
	// text that already keeps the promise passes through
	if utf8.Valid(in) && len(in) <= maxNotice {
		ok := true
		for _, r := range string(in) {
			if !unicode.IsPrint(r) || r == utf8.RuneError {
				ok = false
				break
			}
		}
		if ok && out != string(in) {
			t.Fatalf("a clean notice %q came out as %q", in, out)
		}
	}
}

// FuzzCleanNotice is the notice cleaner on its own, with any bytes.
func FuzzCleanNotice(f *testing.F) {
	f.Add([]byte("plain"))
	f.Add([]byte("line\nbreak\ttab"))
	f.Add([]byte("bad \xff byte"))
	f.Add(bytes.Repeat([]byte("é"), 101))
	f.Add(append(bytes.Repeat([]byte("x"), 199), "é"...))
	f.Add([]byte("bidi \u202e override"))
	f.Fuzz(func(t *testing.T, b []byte) {
		checkNoticeText(t, b, cleanNotice(b))
	})
}

// ---- FuzzReadFrame ----

// FuzzReadFrame reads frames from arbitrary bytes the way the read loop does. A frame has the length its header says,
// is read from nothing beyond it, and writeFrame then readFrame gives it back; a stream that stops inside a frame is an
// error and never a short frame.
func FuzzReadFrame(f *testing.F) {
	f.Add([]byte{typeOK, 0, 4, 0, 0, 0, 1})
	f.Add([]byte{typeOK, 0, 4, 0, 0})
	f.Add([]byte{0x01, 0xFF, 0xFF})
	f.Add([]byte{})
	f.Add([]byte{typeOK, 0, 0, typeOK, 0, 1, 7, 9})
	f.Add(append([]byte{typeOK, 0x9C, 0x40}, make([]byte, 40000)...)) // over 32 KB: the length is all 16 bits
	f.Add(append([]byte{typeOK, 0xFF, 0xFF}, make([]byte, 0xFFFF)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		rd := bytes.NewReader(b)
		for {
			before := rd.Len()
			typ, p, err := readFrame(rd)
			if err != nil {
				if before >= 3 && len(p) != 0 {
					t.Fatalf("error %v with a payload of %d bytes", err, len(p))
				}
				if before >= 3 {
					want := 3 + int(binary.BigEndian.Uint16(b[len(b)-before+1:]))
					if before >= want {
						t.Fatalf("a whole frame of %d bytes among %d left was refused: %v", want, before, err)
					}
				}
				return
			}
			used := before - rd.Len()
			if used != 3+len(p) {
				t.Fatalf("frame of %d payload bytes used %d", len(p), used)
			}
			start := len(b) - before
			if n := int(binary.BigEndian.Uint16(b[start+1:])); n != len(p) {
				t.Fatalf("the header says %d payload bytes and the frame has %d", n, len(p))
			}
			if want := b[start : start+used]; !bytes.Equal(want[3:], p) || want[0] != typ {
				t.Fatalf("frame content differs from the stream")
			}
			var out bytes.Buffer
			if err := writeFrame(&out, typ, p); err != nil {
				t.Fatal(err)
			}
			t2, p2, err := readFrame(&out)
			if err != nil || t2 != typ || !bytes.Equal(p2, p) || out.Len() != 0 {
				t.Fatalf("round trip of type 0x%02X, %d bytes: %v", typ, len(p), err)
			}
		}
	})
}

// ---- FuzzParseDiscoverReply ----

// FuzzParseDiscoverReply feeds arbitrary datagrams to the LAN discovery reply parser, with the nonce and sender it
// waits for and with others. A reply is taken only when it is exactly 52 bytes with the magic, the reply type, the
// nonce and an IPv4 sender; the text fields hold printable ASCII and nothing after a NUL; it never panics.
func FuzzParseDiscoverReply(f *testing.F) {
	good := make([]byte, discoverReplyLen)
	copy(good, "PSNR")
	good[4] = typeDiscoverReply
	binary.BigEndian.PutUint32(good[5:], 0xAABBCCDD)
	binary.BigEndian.PutUint16(good[9:], 36100)
	binary.BigEndian.PutUint16(good[11:], 36101)
	good[13] = 1
	binary.BigEndian.PutUint16(good[14:], 12)
	copy(good[16:], "Lab\x00\x01hidden")
	copy(good[16+discoverNameLen:], "0.18.0\x7f!")
	f.Add(good, uint32(0xAABBCCDD), []byte{192, 168, 1, 5}, false)
	f.Add(good, uint32(1), []byte{192, 168, 1, 5}, false)
	f.Add(good[:len(good)-1], uint32(0xAABBCCDD), []byte{192, 168, 1, 5}, false)
	f.Add(append(append([]byte(nil), good...), 0), uint32(0xAABBCCDD), []byte{192, 168, 1, 5}, false)
	f.Add(good, uint32(0xAABBCCDD), []byte{192, 168, 1, 5}, true)
	f.Add([]byte{}, uint32(0), []byte{0, 0, 0, 0}, false)
	f.Fuzz(func(t *testing.T, p []byte, nonce uint32, ip []byte, v6 bool) {
		var from netip.Addr
		if v6 {
			var a [16]byte
			copy(a[:], ip)
			from = netip.AddrFrom16(a) // an IPv6 sender, or a mapped IPv4 one when the bytes say so
		} else {
			var a [4]byte
			copy(a[:], ip)
			from = netip.AddrFrom4(a)
		}
		got, ok := parseReply(p, nonce, from)
		wantOK := len(p) == 52 && string(p[:4]) == "PSNR" && p[4] == typeDiscoverReply &&
			binary.BigEndian.Uint32(p[5:9]) == nonce && from.Unmap().Is4()
		if ok != wantOK {
			t.Fatalf("accepted %v, want %v for %x from %v", ok, wantOK, p, from)
		}
		if !ok {
			return
		}
		if got.IP != from.Unmap() || got.TCPPort != binary.BigEndian.Uint16(p[9:]) || got.UDPPort != binary.BigEndian.Uint16(p[11:]) ||
			got.Relay != (p[13]&1 == 1) || got.Players != binary.BigEndian.Uint16(p[14:]) {
			t.Fatalf("fields of %x read as %+v", p, got)
		}
		for _, s := range []struct{ got, field string }{{got.Name, string(p[16:40])}, {got.Version, string(p[40:52])}} {
			var want []byte
			for _, c := range []byte(s.field) {
				if c == 0 {
					break
				}
				if c >= 0x20 && c < 0x7f {
					want = append(want, c)
				}
			}
			if s.got != string(want) {
				t.Fatalf("text field %q read as %q, want %q", s.field, s.got, want)
			}
		}
		if got.Addr() != netip.AddrPortFrom(got.IP, got.TCPPort).String() {
			t.Fatal("Addr differs from IP and port")
		}
	})
}

// ---- FuzzApply ----

// FuzzApply replays pushes onto a room. A push about another room changes nothing and reports false. A member list
// that the caller already holds is never rewritten under them (a copy of the room taken before stays as it was), the
// owner flags follow the owner, and a member who left is gone.
func FuzzApply(f *testing.F) {
	f.Add([]byte{1, 2, 0, 3, 1, 0, 2, 1, 4, 3, 2, 9})
	f.Add([]byte{2, 1, 2, 2, 2, 3, 2, 1})
	f.Add([]byte{3, 0, 1, 1, 3, 0, 1, 2})
	f.Add([]byte{0, 0, 1, 0, 0, 2, 0, 0, 3, 1, 1, 0, 0, 0, 4})
	f.Add([]byte{2, 0, 1, 2, 0, 2, 2, 1, 3, 2, 0, 1})
	f.Add([]byte{2, 5, 1, 0, 5, 2, 1, 5, 0}) // pushes about another room
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, ops []byte) {
		room := Room{ID: 7, Owner: 1, Members: []Member{{ID: 1, Owner: true}, {ID: 2}, {ID: 3}}, Max: 4}
		for len(ops) >= 3 {
			kind, a, b := ops[0]%4, uint16(ops[1]%6), uint16(ops[2]%6)
			ops = ops[3:]
			target := room.ID
			if a == 5 {
				target = 99 // another room
			}
			var p Push
			switch kind {
			case 0:
				p = &MemberJoined{Room: target, Member: Member{ID: b + 10}}
			case 1:
				p = &MemberLeft{Room: target, Member: a, Owner: b}
			case 2:
				p = &Route{Room: target, UserID: uint32(b), Flags: 1}
			default:
				p = &RawPush{Type: 0xA3}
			}
			held := room.Members // what a caller of a goroutine of theirs may be reading
			heldCopy := append([]Member(nil), held...)
			before := room
			before.Members = heldCopy
			before.Routes = nil
			var fork Room // a copy of the room, as a caller may keep, that takes a different join
			joinID := uint16(0)
			if j, ok := p.(*MemberJoined); ok && j.Room == room.ID {
				joinID = j.Member.ID
				fork = room
				fork.Apply(&MemberJoined{Room: room.ID, Member: Member{ID: 200}})
			}
			heldRoutes := room.Routes
			heldRoutesCopy := maps.Clone(heldRoutes)
			applied := room.Apply(p)
			if len(room.Members) > maxMembers {
				t.Fatalf("a room of %d members", len(room.Members))
			}
			if applied && target != room.ID {
				t.Fatalf("Apply(%T) took a push about room %d into room %d", p, target, room.ID)
			}
			if !maps.Equal(heldRoutes, heldRoutesCopy) {
				t.Fatalf("Apply(%T) wrote into the route map the caller held: was %v, now %v", p, heldRoutesCopy, heldRoutes)
			}
			if joinID != 0 && applied {
				if n := len(room.Members); n == 0 || room.Members[n-1].ID != joinID {
					t.Fatalf("after a join of %d the room's last member is %+v", joinID, room.Members)
				}
				if n := len(fork.Members); n == 0 || fork.Members[n-1].ID != 200 {
					t.Fatalf("a join on the room's copy was overwritten by a join on the room: %+v", fork.Members)
				}
			}
			if !sameMembers(held, heldCopy) {
				t.Fatalf("Apply(%T %+v) rewrote the member list the caller held:\n was %+v\n now %+v", p, p, heldCopy, held)
			}
			if !applied {
				if !maps.Equal(room.Routes, heldRoutesCopy) {
					t.Fatalf("Apply(%T) said no and changed the routes: %v", p, room.Routes)
				}
				if !sameMembers(room.Members, heldCopy) || room.Owner != before.Owner {
					t.Fatalf("Apply(%T) said no and changed the room", p)
				}
				continue
			}
			if l, ok := p.(*MemberLeft); ok {
				for _, m := range room.Members {
					if m.ID == l.Member {
						t.Fatalf("member %d is still in the room after leaving", l.Member)
					}
					if m.Owner != (m.ID == l.Owner) {
						t.Fatalf("owner flag of member %d is %v with owner %d", m.ID, m.Owner, l.Owner)
					}
				}
				if room.Owner != l.Owner {
					t.Fatalf("owner is %d, want %d", room.Owner, l.Owner)
				}
			}
		}
	})
}

// ---- FuzzConnReplies ----

// FuzzConnReplies is a client on a pipe whose server answers one request with arbitrary frames. The call must end
// (with a value or an error) before its context does, the connection must close at once when asked, and the events
// channel must close. frames is a stream of whole frames and cut bytes; the first frame's request id is set to the
// request's, so that the reply is matched when the type fits.
func FuzzConnReplies(f *testing.F) {
	caps := (&wbuf{}).u32(0).u32(0x7F1F).blob("0.18.0").b
	frame := func(typ byte, p []byte) []byte { return append([]byte{typ, byte(len(p) >> 8), byte(len(p))}, p...) }
	f.Add(frame(typeCaps, caps))
	f.Add(append(frame(typeNotice, (&wbuf{}).u32(10).blob("soon").b), frame(typeCaps, caps)...))
	f.Add(frame(typeError, (&wbuf{}).u32(0).u32(7).b))
	f.Add(frame(typeCaps, caps[:6]))
	f.Add(frame(typeOK, caps))
	f.Add(append(frame(typeMemberJoined, []byte{1}), frame(typeCaps, caps)...))
	f.Add([]byte{typeCaps, 0xFF, 0xFF, 1, 2})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, frames []byte) {
		nc, peer := net.Pipe()
		c := newConn(nc)
		defer peer.Close()
		// a first frame that is a well-formed CAPS reply must be taken: request id, bits, version blob, nothing needed after
		var wantCaps *Caps
		if len(frames) >= 3 && frames[0] == typeCaps {
			if n := int(binary.BigEndian.Uint16(frames[1:3])); len(frames) >= 3+n && n >= 4 {
				if n >= 7 {
					r := &refReader{b: frames[7 : 3+n]}
					bits := r.u32()
					if v := r.blob(); !r.bad {
						wantCaps = &Caps{Bits: bits, Version: string(v)}
					}
				}
			}
		}
		go func() { // the server: read the request, answer with the fuzz bytes
			typ, p, err := readFrame(peer)
			if err != nil || typ != typeGetCaps || len(p) < 4 {
				return
			}
			out := append([]byte(nil), frames...)
			if len(out) >= 7 && !isPush(out[0]) {
				copy(out[3:7], p[:4]) // the first frame answers this request
			}
			peer.SetWriteDeadline(time.Now().Add(time.Second))
			peer.Write(out)
			peer.Close() // a server that sent what it had and hung up: a cut frame is then an error, not a wait
		}()
		events := make(chan struct{})
		go func() {
			defer close(events)
			for range c.Events() {
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		start := time.Now()
		got, err := c.Caps(ctx, WantNotice)
		if time.Since(start) > time.Second {
			t.Fatalf("the call took %v after the server hung up (err %v)", time.Since(start), err)
		}
		if err == nil && got.Version == "" && got.Bits == 0 && len(frames) == 0 {
			t.Fatal("a reply came from no bytes")
		}
		if wantCaps != nil && (err != nil || got != *wantCaps) {
			t.Fatalf("a well-formed CAPS reply gave %+v, %v; want %+v", got, err, *wantCaps)
		}
		done := make(chan struct{})
		go func() { c.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Close did not return")
		}
		select {
		case <-events:
		case <-time.After(2 * time.Second):
			t.Fatal("the events channel stayed open after Close")
		}
		if _, err := c.Caps(context.Background(), 0); err == nil {
			t.Fatal("a call on a closed connection succeeded")
		}
	})
}

// ---- FuzzEncode ----

// FuzzEncode builds each request from arbitrary values. A request that passes its own check must fit a frame, read
// back through the reference in the field order of docs/protocol.md, and never run past the width of a field; one that
// does not pass must say so before anything is written.
func FuzzEncode(f *testing.F) {
	f.Add("NPWR00860_00", "alice", uint16(3658), uint8(4), uint32(7), []byte("e"), []byte("i"), []byte("m"), []byte("c"))
	f.Add("", "", uint16(0), uint8(0), uint32(0), []byte{}, []byte{}, []byte{}, []byte{})
	f.Add("0123456789ABC", "a-very-long-online-id", uint16(1), uint8(1), uint32(1), bytes.Repeat([]byte{1}, 4097), []byte{}, []byte{}, bytes.Repeat([]byte{1}, 65))
	f.Add("a\x00b", "x\x00", uint16(1), uint8(255), uint32(1<<31), bytes.Repeat([]byte{1}, 4096), bytes.Repeat([]byte{2}, 4096), bytes.Repeat([]byte{3}, 4096), bytes.Repeat([]byte{4}, 64))
	f.Fuzz(func(t *testing.T, comm, online string, port uint16, max uint8, flags uint32, ext, intl, md, comment []byte) {
		h := Hello{CommID: comm, OnlineID: online, P2PPort: port}
		if h.validate() == nil {
			e := &encoder{}
			h.encode(e)
			r := &refReader{b: e.b}
			if len(e.b) != 12+16+2 || r.str(12) != trimNUL(comm) || r.str(16) != trimNUL(online) || r.u16() != port || r.bad {
				t.Fatalf("hello %q %q %d encoded as %x", comm, online, port, e.b)
			}
		}
		cr := CreateRoom{Max: max, Flags: flags, External: ext, Internal: intl, MemberData: md}
		if cr.validate() == nil {
			e := &encoder{}
			cr.encode(e)
			if len(e.b)+4 > maxPayload {
				t.Fatalf("a room request that passed its check is %d bytes", len(e.b)+4)
			}
			r := &refReader{b: e.b}
			if r.u8() != max || r.u32() != flags || !bytes.Equal(r.blob(), ext) || !bytes.Equal(r.blob(), intl) || !bytes.Equal(r.blob(), md) || r.bad || r.off != len(e.b) {
				t.Fatalf("create room encoded as %x", e.b)
			}
			if max == 0 {
				t.Fatal("a room of no members passed its check")
			}
			if len(ext) > maxRoomBlob || len(intl) > maxRoomBlob || len(md) > maxRoomBlob {
				t.Fatalf("a room request with a blob of %d, %d or %d bytes passed (the limit is %d)", len(ext), len(intl), len(md), maxRoomBlob)
			}
		} else if max != 0 && len(ext) <= maxRoomBlob && len(intl) <= maxRoomBlob && len(md) <= maxRoomBlob {
			t.Fatalf("a room request in limits was refused: %v", cr.validate())
		}
		s := Score{Board: flags, Order: Order(max % 2), Value: int64(flags) << 20, Comment: comment}
		e := &encoder{}
		s.encode(e)
		r := &refReader{b: e.b}
		if r.u32() != flags || r.u8() != uint8(max%2) || int64(r.u64()) != s.Value || !bytes.Equal(r.blob(), comment) || r.bad || r.off != len(e.b) {
			t.Fatalf("score encoded as %x", e.b)
		}
	})
}

// sameMembers compares two member lists, an empty one and a nil one being the same.
func sameMembers(a, b []Member) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func trimNUL(s string) string {
	if i := bytes.IndexByte([]byte(s), 0); i >= 0 {
		return s[:i]
	}
	return s
}
