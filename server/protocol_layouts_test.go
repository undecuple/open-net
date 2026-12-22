package main

import (
	"fmt"
	"net"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The layouts of docs/protocol.md section 4, checked against a running server: every reply and push the server sends is
// read at its exact size and field by field. The sizes in the tables' "Payload bytes" columns, plain numbers and
// formulas like "30 + subject + body + data" alike, are read out of the document and compared with what the server
// sent, so a table that drifts from the code fails here.

// sizing is one reply or push as the server sent it: its payload length and, under the names its size formula uses,
// what each variable part came to. A part is its own bytes (a blob's bytes without its u16 length field, which the
// formula's base counts), or, for a "K x name" term, the count. A fixed-size message has no parts.
type sizing struct {
	total int
	parts map[string]int
}

func (s sizing) String() string {
	if len(s.parts) == 0 {
		return fmt.Sprintf("%d bytes", s.total)
	}
	var names []string
	for name := range s.parts {
		names = append(names, name)
	}
	sort.Strings(names)
	for i, name := range names {
		names[i] = fmt.Sprintf("%s %d", name, s.parts[name])
	}
	return fmt.Sprintf("%d bytes with %s", s.total, strings.Join(names, ", "))
}

// sizeTerm is one name added to a formula's base: the part's own bytes when times is 0, else times x the part's count.
type sizeTerm struct {
	times int
	name  string
}

// sizeFormula is one way a "Payload bytes" cell gives a size: "13", "26 + blobs + members", "4 + 18 x count".
type sizeFormula struct {
	text  string
	base  int
	terms []sizeTerm
}

var sizeTermRe = regexp.MustCompile(`^(?:(\d+) x )?([a-z][a-z ]*[a-z])$`)

// parseSize reads a "Payload bytes" cell: one formula, or several joined by ", or ". A note after a formula, in
// parentheses or starting "with", is not part of it: "4 (8 for that AUTH)", "6 + text (7 to 206)", "4 + 26 x count with
// the GET_USERS flag (...)".
func parseSize(cell string) ([]sizeFormula, bool) {
	var out []sizeFormula
	for _, text := range strings.Split(cell, ", or ") {
		f := text
		if i := strings.Index(f, " ("); i >= 0 {
			f = f[:i]
		}
		if i := strings.Index(f, " with "); i >= 0 {
			f = f[:i]
		}
		words := strings.Split(f, " + ")
		base, err := strconv.Atoi(words[0])
		if err != nil {
			return nil, false
		}
		sf := sizeFormula{text: text, base: base}
		for _, w := range words[1:] {
			m := sizeTermRe.FindStringSubmatch(w)
			if m == nil {
				return nil, false
			}
			times := 0
			if m[1] != "" {
				times, _ = strconv.Atoi(m[1])
			}
			sf.terms = append(sf.terms, sizeTerm{times, m[2]})
		}
		out = append(out, sf)
	}
	return out, true
}

// impliedBase is the base that s gives under f: its length less the parts f names. It is false when f names other parts
// than the ones measured.
func (f sizeFormula) impliedBase(s sizing) (int, bool) {
	if len(f.terms) != len(s.parts) {
		return 0, false
	}
	n := s.total
	named := map[string]bool{}
	for _, tm := range f.terms {
		v, ok := s.parts[tm.name]
		if !ok || named[tm.name] {
			return 0, false
		}
		named[tm.name] = true
		if tm.times > 0 {
			v *= tm.times
		}
		n -= v
	}
	return n, true
}

// The variable parts inside the replies and pushes, as docs/protocol.md 4.2 defines them, each with its blob's length
// field: a `member` is 29 bytes plus its blob, 31 with the length field; an `entry` is room_id 8, owner 16, cur 1,
// max 1, flags 4 and the external blob, 32 plus its bytes; a `result` is 9 bytes when not found, else 33 plus the blob;
// a `row` is rank 4, online_id 16, score 8, recorded 8 and the comment blob, 38 plus its bytes.
func memberSize(data string) int { return 31 + len(data) }
func entrySize(ext string) int   { return 32 + len(ext) }
func resultSize(ext string) int  { return 33 + len(ext) }
func rowSize(comment string) int { return 38 + len(comment) }

const resultNotFound = 9

// plen is the payload length of a reply whose reader has been read up to the field after `req`.
func plen(r *reader) int { return 4 + len(r.b) }

// collect returns every push sent to c so far, those already stashed by call and those on the wire, read up to the
// reply of a round trip (pushesUntilReply), which fails the test if the connection ends instead.
func collect(t *testing.T, c *tc) []pkt {
	t.Helper()
	return pushesUntilReply(t, c)
}

// ofType is the payload lengths of the pushes of one type.
func ofType(ps []pkt, typ byte) []int {
	var out []int
	for _, p := range ps {
		if p.t == typ {
			out = append(out, len(p.p))
		}
	}
	return out
}

func TestProtocolLayouts(t *testing.T) {
	s, addr := startRelay(t, true)
	observed := map[string][]sizing{} // payload sizes by message name, compared with the document below
	sized := func(name string, total int, parts map[string]int) {
		observed[name] = append(observed[name], sizing{total, parts})
	}
	note := func(name string, n int) { // a fixed size
		for _, s := range observed[name] {
			if s.parts == nil && s.total != n {
				t.Errorf("%s came as %d bytes and as %d", name, s.total, n)
			}
		}
		sized(name, n, nil)
	}
	want := func(what string, got, exp int) {
		t.Helper()
		if got != exp {
			t.Errorf("%s: %d bytes, want %d", what, got, exp)
		}
	}

	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	ca, cb := a.c, b.c

	// HELLO_ACK: user_id u32, public_ip [4], token u32, flags u8
	hw := &writer{}
	hw.str("NPWR00001_00", 12)
	hw.str("carol", 16)
	hw.u16(3658)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	cc := &tc{t: t, conn: conn}
	rt, r := cc.call(msgHello, hw.b)
	if rt != msgHelloAck {
		t.Fatalf("HELLO answered 0x%02X", rt)
	}
	note("HELLO_ACK", plen(r))
	r.u32()
	r.take(4)
	if r.u32()&1 != 1 {
		t.Error("HELLO_ACK token is even")
	}
	r.u8()
	want("HELLO_ACK fields", len(r.b), 0)

	// GET_CAPS: bits u32, version blob
	rt, r = ca.call(msgGetCaps, nil)
	if rt != msgCaps {
		t.Fatalf("GET_CAPS answered 0x%02X", rt)
	}
	n := plen(r)
	bits, ver := r.u32(), r.blob()
	_ = bits
	sized("CAPS", n, map[string]int{"length of version": len(ver)})
	want("CAPS fields", len(r.b), 0)

	// PEER_AUTH, SET_COMPAT_KEY, HEARTBEAT
	for _, c := range []*tc{ca, cb} {
		rt, r = c.call(msgPeerAuth, nil)
		if rt != msgOK {
			t.Fatalf("PEER_AUTH answered 0x%02X", rt)
		}
		note("OK", plen(r))
	}

	// CREATE_ROOM -> ROOM_JOINED: room u64, my_member u16, owner u16, max u8, flags u32, external blob, internal blob,
	// count u8, then count members of member_id u16, user_id u32, online_id [16], ip [4], p2p_port u16, owner u8, data blob
	cw := &writer{}
	cw.u8(4)
	cw.u32(0xA5)
	cw.blob([]byte("ext"))
	cw.blob([]byte("int"))
	cw.blob([]byte("md-a"))
	rt, r = ca.call(msgCreateRoom, cw.b)
	if rt != msgRoomJoined {
		t.Fatalf("CREATE_ROOM answered 0x%02X", rt)
	}
	sized("ROOM_JOINED", plen(r), map[string]int{"blobs": len("ext") + len("int"), "members": memberSize("md-a")})
	room := r.u64()
	r.u16()
	r.u16()
	r.u8()
	r.u32()
	r.blob()
	r.blob()
	if cnt := r.u8(); cnt != 1 {
		t.Errorf("ROOM_JOINED lists %d members", cnt)
	}
	r.u16()
	r.u32()
	r.take(16)
	r.take(4)
	r.u16()
	r.u8()
	r.blob()
	want("ROOM_JOINED fields", len(r.b), 0)
	if r.err != nil {
		t.Errorf("ROOM_JOINED: %v", r.err)
	}

	// SEARCH_ROOMS -> ROOM_LIST: total u16, count u16, then entries of room u64, owner [16], cur u8, max u8, flags u32, external blob
	sw := &writer{}
	sw.u16(0)
	sw.u16(10)
	rt, r = cb.call(msgSearchRooms, sw.b)
	if rt != msgRoomList {
		t.Fatalf("SEARCH_ROOMS answered 0x%02X", rt)
	}
	sized("ROOM_LIST", plen(r), map[string]int{"entries": entrySize("ext")})
	sw = &writer{}
	sw.u16(0)
	sw.u16(0)
	if rt, r = cb.call(msgSearchRooms, sw.b); rt != msgRoomList {
		t.Fatalf("SEARCH_ROOMS answered 0x%02X", rt)
	}
	sized("ROOM_LIST", plen(r), map[string]int{"entries": 0})

	// JOIN_ROOM -> ROOM_JOINED with two members; the pushes to the first member in order
	jw := &writer{}
	jw.u64(room)
	jw.blob([]byte("md-b"))
	rt, r = cb.call(msgJoinRoom, jw.b)
	if rt != msgRoomJoined {
		t.Fatalf("JOIN_ROOM answered 0x%02X", rt)
	}
	sized("ROOM_JOINED", plen(r), map[string]int{
		"blobs":   len("ext") + len("int"),
		"members": memberSize("md-a") + memberSize("md-b"),
	})
	pa := collect(t, ca)
	var order []byte
	for _, p := range pa {
		order = append(order, p.t)
	}
	if string(order) != string([]byte{msgMemberJoined, msgRoute, msgPeerKey}) {
		t.Errorf("pushes to the owner after a join: % X", order)
	}
	for _, n := range ofType(pa, msgMemberJoined) {
		sized("MEMBER_JOINED", n, map[string]int{"member": memberSize("md-b")})
	}
	for _, n := range ofType(pa, msgRoute) {
		note("ROUTE", n)
	}
	for _, n := range ofType(pa, msgPeerKey) {
		note("PEER_KEY", n)
	}
	collect(t, cb)

	// the relay: STREAM_CONNECT -> STREAM_OFFER to the target, STREAM_ACCEPT -> STREAM_READY on both legs
	w := &writer{}
	w.u32(a.id)
	w.u32(a.token)
	w.u32(b.id)
	w.u16(3658)
	legA := streamFirst(t, addr, msgStreamConnect, w.b)
	var offer []byte
	for {
		rt, body := cb.read()
		if rt == msgStreamOffer {
			offer = body
			break
		}
	}
	note("STREAM_OFFER", len(offer))
	acw := &writer{}
	acw.u32(b.id)
	acw.u32(b.token)
	acw.u32((&reader{b: offer}).u32())
	legB := streamFirst(t, addr, msgStreamAccept, acw.b)
	for _, leg := range []*tc{legA, legB} {
		leg.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		rt, body, err := readPacket(leg.conn)
		if err != nil || rt != msgStreamReady {
			t.Fatalf("stream leg: 0x%02X %v, want STREAM_READY", rt, err)
		}
		note("STREAM_READY", len(body))
	}

	// SET_ROOM_ACCESS and GET_ROOM_ACCESS -> ROOM_ACCESS: mode u8, code [8]
	aw := &writer{}
	aw.u64(room)
	rt, r = ca.call(msgGetRoomAccess, aw.b)
	if rt != msgRoomAccess {
		t.Fatalf("GET_ROOM_ACCESS answered 0x%02X", rt)
	}
	note("ROOM_ACCESS", plen(r))
	aw.u8(1)
	rt, r = ca.call(msgSetRoomAccess, aw.b)
	if rt != msgRoomAccess {
		t.Fatalf("SET_ROOM_ACCESS answered 0x%02X", rt)
	}
	note("ROOM_ACCESS", plen(r))
	aw.b = aw.b[:8]
	aw.u8(0)
	ca.call(msgSetRoomAccess, aw.b)

	// SET_ROOM_DATA -> OK and ROOM_DATA to the others: room u64, which u8, data blob
	dw := &writer{}
	dw.u64(room)
	dw.u8(0)
	dw.blob([]byte("E2"))
	if rt, _ = ca.call(msgSetRoomData, dw.b); rt != msgOK {
		t.Fatalf("SET_ROOM_DATA answered 0x%02X", rt)
	}
	// ROOM_MESSAGE -> OK and ROOM_MSG: room u64, from u16, to u16, data blob
	mw := &writer{}
	mw.u64(room)
	mw.u16(0)
	mw.blob([]byte("hi"))
	if rt, _ = ca.call(msgRoomMessage, mw.b); rt != msgOK {
		t.Fatalf("ROOM_MESSAGE answered 0x%02X", rt)
	}
	// SET_MEMBER_DATA -> OK and MEMBER_DATA: room u64, member_id u16, member_data blob
	xw := &writer{}
	xw.u64(room)
	xw.blob([]byte("new-md"))
	if rt, _ = ca.call(msgSetMemberData, xw.b); rt != msgOK {
		t.Fatalf("SET_MEMBER_DATA answered 0x%02X", rt)
	}
	pb := collect(t, cb)
	for _, n := range ofType(pb, msgRoomData) {
		sized("ROOM_DATA", n, map[string]int{"data": len("E2")})
	}
	for _, n := range ofType(pb, msgRoomMsg) {
		sized("ROOM_MSG", n, map[string]int{"data": len("hi")})
	}
	for _, n := range ofType(pb, msgMemberData) {
		sized("MEMBER_DATA", n, map[string]int{"data": len("new-md")})
	}
	if len(ofType(pb, msgRoomData)) != 1 || len(ofType(pb, msgRoomMsg)) != 1 || len(ofType(pb, msgMemberData)) != 1 {
		t.Errorf("pushes to the second member: ROOM_DATA %v ROOM_MSG %v MEMBER_DATA %v",
			ofType(pb, msgRoomData), ofType(pb, msgRoomMsg), ofType(pb, msgMemberData))
	}

	// GET_ROOMS_EXTERNAL -> ROOMS_EXTERNAL: count u8, results of room u64, found u8, and when found owner [16], cur u8, max u8, flags u32, external blob
	ew := &writer{}
	ew.u8(2)
	ew.u64(room)
	ew.u64(424242)
	rt, r = ca.call(msgGetRoomsExternal, ew.b)
	if rt != msgRoomsExternal {
		t.Fatalf("GET_ROOMS_EXTERNAL answered 0x%02X", rt)
	}
	sized("ROOMS_EXTERNAL", plen(r), map[string]int{"results": resultSize("E2") + resultNotFound})

	// GET_USERS -> USERS: count x (online_id [16], online u8, in_room_count u8), no count field
	uw := &writer{}
	uw.u8(2)
	uw.str("alice", 16)
	uw.str("nobody", 16)
	rt, r = ca.call(msgGetUsers, uw.b)
	if rt != msgUsers {
		t.Fatalf("GET_USERS answered 0x%02X", rt)
	}
	sized("USERS", plen(r), map[string]int{"count": 2})

	// GET_USERS with the flags byte, bit 0 set (GET_CAPS bit 14) -> USERS: count x (online_id [16], online u8,
	// in_room_count u8, room_id u64)
	uw.u8(1)
	rt, r = ca.call(msgGetUsers, uw.b)
	if rt != msgUsers {
		t.Fatalf("GET_USERS with room ids answered 0x%02X", rt)
	}
	sized("USERS", plen(r), map[string]int{"count": 2})

	// SEND_INVITE -> INVITE, to a player who asked for invites (want bit 1): from [16], room_id u64, subject blob,
	// body blob, data blob
	askNotices(t, cb, wantNotice|wantInvite)
	iw := &writer{}
	iw.str("bob", 16)
	iw.u64(room)
	iw.blob([]byte("S"))
	iw.blob([]byte("BB"))
	iw.blob([]byte("DDD"))
	if rt, _ := ca.call(msgSendInvite, iw.b); rt != msgOK {
		t.Fatalf("SEND_INVITE answered 0x%02X", rt)
	}
	sized("INVITE", len(cb.next(msgInvite).b), map[string]int{"subject": len("S"), "body": len("BB"), "data": len("DDD")})

	// NOTICE, to a player who asked for notices (want bit 0): seconds u32, text blob
	if _, err := s.sendNotice("hello", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	sized("NOTICE", len(cb.next(msgNotice).b), map[string]int{"text": len("hello")})

	// RECORD_SCORE -> SCORE_RECORDED: rank u32; GET_RANKING and GET_RANKING_BY_ID -> RANKING: total u32, count u16, rows of
	// rank u32, online_id [16], score s64, comment blob, recorded u64
	rw := &writer{}
	rw.u32(7)
	rw.u8(0)
	rw.u64(500)
	rw.blob([]byte("c"))
	rt, r = ca.call(msgRecordScore, rw.b)
	if rt != msgScoreRecorded {
		t.Fatalf("RECORD_SCORE answered 0x%02X", rt)
	}
	note("SCORE_RECORDED", plen(r))
	rw = &writer{}
	rw.u32(7)
	rw.u8(0)
	rw.u64(900)
	rw.blob([]byte("bb"))
	cb.call(msgRecordScore, rw.b)
	gw := &writer{}
	gw.u32(7)
	gw.u32(1)
	gw.u16(10)
	rt, r = ca.call(msgGetRanking, gw.b)
	if rt != msgRanking {
		t.Fatalf("GET_RANKING answered 0x%02X", rt)
	}
	sized("RANKING", plen(r), map[string]int{"rows": rowSize("bb") + rowSize("c")})
	gw = &writer{}
	gw.u32(7)
	gw.u16(2)
	gw.str("alice", 16)
	gw.str("nobody", 16)
	rt, r = ca.call(msgGetRankingID, gw.b)
	if rt != msgRanking {
		t.Fatalf("GET_RANKING_BY_ID answered 0x%02X", rt)
	}
	// one row per name, "nobody" with no score and no comment
	sized("RANKING", plen(r), map[string]int{"rows": rowSize("c") + rowSize("")})

	// KICK_MEMBER and LEAVE_ROOM: KICKED room u64, MEMBER_LEFT room u64, member_id u16, owner u16
	kw := &writer{}
	kw.u64(room)
	kw.u16(2)
	if rt, _ = ca.call(msgKickMember, kw.b); rt != msgOK {
		t.Fatalf("KICK_MEMBER answered 0x%02X", rt)
	}
	for _, n := range ofType(collect(t, cb), msgKicked) {
		note("KICKED", n)
	}
	lw := &writer{}
	lw.u64(room)
	if rt, _ = ca.call(msgLeaveRoom, lw.b); rt != msgOK {
		t.Fatalf("LEAVE_ROOM answered 0x%02X", rt)
	}

	// a second room for MEMBER_LEFT
	if rt, r = ca.call(msgCreateRoom, cw.b); rt != msgRoomJoined {
		t.Fatalf("second CREATE_ROOM answered 0x%02X", rt)
	}
	room2 := r.u64()
	jw = &writer{}
	jw.u64(room2)
	jw.blob(nil)
	if rt, _ = cb.call(msgJoinRoom, jw.b); rt != msgRoomJoined {
		t.Fatalf("JOIN_ROOM of the second room answered 0x%02X", rt)
	}
	collect(t, ca)
	collect(t, cb)
	lw = &writer{}
	lw.u64(room2)
	cb.call(msgLeaveRoom, lw.b)
	for _, n := range ofType(collect(t, ca), msgMemberLeft) {
		note("MEMBER_LEFT", n)
	}

	// ERROR: code u32
	lw = &writer{}
	lw.u64(123)
	rt, r = ca.call(msgLeaveRoom, lw.b)
	if rt != msgError {
		t.Fatalf("LEAVE_ROOM of an unknown room answered 0x%02X", rt)
	}
	note("ERROR", plen(r))

	// The "Payload bytes" cells of the replies and pushes (4.2 and 4.3), plain numbers and formulas, must fit what the
	// server sent: every observation fits one of its row's formulas, base included, and every formula fits one
	// observation. A row this test cannot observe goes in unchecked with the reason; none does today, and a row that is
	// neither observed nor listed fails, as does a size cell this test cannot read.
	unchecked := map[string]string{}
	raw, err := os.ReadFile("../docs/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	// Windows checkouts can use CRLF. Match the same table rows on both platforms.
	doc := strings.ReplaceAll(string(raw), "\r\n", "\n")
	start, end := strings.Index(doc, "### 4.2 "), strings.Index(doc, "### 4.4 ")
	if start < 0 || end < start {
		t.Fatal("docs/protocol.md has no sections 4.2 and 4.3 before 4.4")
	}
	row := regexp.MustCompile(`^\| 0x[0-9A-F]{2} \| ([A-Z_]+) \|.*\| ([^|]+) \|$`)
	documented := map[string]bool{}
	for _, line := range strings.Split(doc[start:end], "\n") {
		if !strings.HasPrefix(line, "| 0x") {
			continue
		}
		m := row.FindStringSubmatch(line)
		if m == nil {
			t.Errorf("docs/protocol.md has a row this test cannot read: %s", line)
			continue
		}
		name, cell := m[1], m[2]
		documented[name] = true
		formulas, ok := parseSize(cell)
		if !ok {
			t.Errorf("docs/protocol.md gives %s a size of %q, which this test cannot read", name, cell)
			continue
		}
		seen, listed := observed[name]
		if reason, skip := unchecked[name]; skip {
			if listed {
				t.Errorf("%s is listed as unchecked (%s) and this test saw it", name, reason)
			}
			continue
		}
		if !listed {
			t.Errorf("docs/protocol.md gives %s a size of %q; this test did not see it and does not list it as unchecked",
				name, cell)
			continue
		}
		used := make([]bool, len(formulas))
		for _, s := range seen {
			var why []string
			fit := false
			for i, f := range formulas {
				base, ok := f.impliedBase(s)
				switch {
				case ok && base == f.base:
					fit, used[i] = true, true
				case !ok:
					why = append(why, fmt.Sprintf("docs/protocol.md says %s is %q; the server sent %v, "+
						"other parts than the formula names", name, f.text, s))
				case len(f.terms) == 0:
					why = append(why, fmt.Sprintf("docs/protocol.md says %s is %d payload bytes; the server sent %d",
						name, f.base, s.total))
				default:
					why = append(why, fmt.Sprintf("docs/protocol.md says %s is %q, a base of %d; the server sent %v, "+
						"a base of %d", name, f.text, f.base, s, base))
				}
			}
			if !fit {
				t.Error(strings.Join(why, "; and "))
			}
		}
		for i, f := range formulas {
			if !used[i] && len(formulas) > 1 {
				t.Errorf("docs/protocol.md gives %s a size of %q and nothing the server sent fits it", name, f.text)
			}
		}
	}
	for name, seen := range observed {
		if !documented[name] {
			t.Errorf("%s came as %v and has no row in the tables of docs/protocol.md", name, seen[0])
		}
	}
	for name := range unchecked {
		if !documented[name] {
			t.Errorf("%s is listed as unchecked and has no row in the tables of docs/protocol.md", name)
		}
	}
}

// The answers docs/protocol.md section 15.3 used to list as "no test pins", now pinned: the small rules of requests that
// have no room around them.
func TestProtocolEdgeAnswers(t *testing.T) {
	_, addr := startServer(t)
	errCode := func(c *tc, typ byte, body []byte) uint32 {
		t.Helper()
		rt, r := c.call(typ, body)
		if rt != msgError {
			t.Fatalf("request 0x%02X answered 0x%02X, want ERROR", typ, rt)
		}
		if n := plen(r); n != 8 {
			t.Errorf("ERROR is %d payload bytes", n)
		}
		return r.u32()
	}

	// before HELLO: HEARTBEAT and an unknown type both answer ERROR 7
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	raw := &tc{t: t, conn: conn}
	if code := errCode(raw, msgHeartbeat, nil); code != 7 {
		t.Errorf("HEARTBEAT before HELLO: ERROR %d, want 7", code)
	}
	if code := errCode(raw, 0x7E, nil); code != 7 {
		t.Errorf("unknown type before HELLO: ERROR %d, want 7", code)
	}

	a := dial(t, addr, "NPWR00001_00", "alice", 3658)
	b := dial(t, addr, "NPWR00001_00", "bob", 3659)

	// after HELLO an unknown request type, a pull-type byte used as a request, answers ERROR 1; the connection stays open
	for _, typ := range []byte{0x7E, 0xA1, 0x00} {
		if code := errCode(a, typ, nil); code != 1 {
			t.Errorf("unknown type 0x%02X after HELLO: ERROR %d, want 1", typ, code)
		}
	}

	// a payload under 4 bytes is dropped silently: no reply, and the connection still answers the next request. The round
	// trip's reply is the next frame: a reply to the short frame would come first and fail it.
	if err := writePacket(a.conn, msgHeartbeat, []byte{1, 2}); err != nil {
		t.Fatal(err)
	}
	if ps := pushesUntilReply(t, a); len(ps) != 0 {
		t.Errorf("a payload of 2 bytes brought %d pushes, the first 0x%02X", len(ps), ps[0].t)
	}

	// HEARTBEAT has no reply, with or without rtt_ms; a 1-byte body is ignored
	for _, body := range [][]byte{nil, {0}, {0, 25}, {0, 25, 9}} {
		w := &writer{}
		w.u32(77)
		w.bytes(body)
		if err := writePacket(a.conn, msgHeartbeat, w.b); err != nil {
			t.Fatal(err)
		}
	}
	if ps := pushesUntilReply(t, a); len(ps) != 0 { // a reply to a HEARTBEAT would come before the round trip's and fail it
		t.Errorf("a HEARTBEAT brought %d pushes, the first 0x%02X", len(ps), ps[0].t)
	}

	// scores: order 5 acts as 0, and the ranking limits
	score := func(c *tc, order byte, value uint64) {
		w := &writer{}
		w.u32(9)
		w.u8(order)
		w.u64(value)
		w.blob(nil)
		if rt, _ := c.call(msgRecordScore, w.b); rt != msgScoreRecorded {
			t.Fatalf("RECORD_SCORE answered 0x%02X", rt)
		}
	}
	score(a, 5, 100) // the first score on a board sets its order: 5 acts as 0, higher is better
	score(b, 0, 300)
	rank := func(c *tc, start uint32, count uint16) (byte, *reader) {
		w := &writer{}
		w.u32(9)
		w.u32(start)
		w.u16(count)
		return c.call(msgGetRanking, w.b)
	}
	rt, r := rank(b, 1, 10)
	if rt != msgRanking {
		t.Fatalf("GET_RANKING answered 0x%02X", rt)
	}
	r.u32()
	if n := r.u16(); n != 2 || r.u32() != 1 || r.str(16) != "bob" {
		t.Errorf("order 5 did not rank 300 above 100 (count %d)", n)
	}
	if rt, r = rank(b, 0, 10); rt != msgError || r.u32() != 1 {
		t.Errorf("GET_RANKING start 0: 0x%02X", rt)
	}
	if rt, r = rank(b, 1, 101); rt != msgError || r.u32() != 1 {
		t.Errorf("GET_RANKING count 101: 0x%02X", rt)
	}
	if rt, r = rank(b, 1, 0); rt != msgRanking || plen(r) != 10 {
		t.Errorf("GET_RANKING count 0: 0x%02X, %d bytes", rt, plen(r))
	}

	// ROOM_MESSAGE to an absent member and to oneself answers OK and delivers nothing
	cw := &writer{}
	cw.u8(4)
	cw.u32(0)
	cw.blob(nil)
	cw.blob(nil)
	cw.blob(nil)
	if rt, r = a.call(msgCreateRoom, cw.b); rt != msgRoomJoined {
		t.Fatalf("CREATE_ROOM answered 0x%02X", rt)
	}
	room := r.u64()
	for _, to := range []uint16{99, 1} {
		w := &writer{}
		w.u64(room)
		w.u16(to)
		w.blob([]byte("x"))
		if rt, _ := a.call(msgRoomMessage, w.b); rt != msgOK {
			t.Errorf("ROOM_MESSAGE to member %d answered 0x%02X, want OK", to, rt)
		}
	}
	if got := collect(t, a); len(got) != 0 {
		t.Errorf("the sender got %d pushes from its own messages", len(got))
	}
}
