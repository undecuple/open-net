package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// Tests for SEND_INVITE and the INVITE push (invites.go).

const (
	invTitle = "NPWR00001_00"
	invOther = "NPWR99999_00"
)

// invBody builds a SEND_INVITE body.
func invBody(to string, room uint64, subject, body, data []byte) []byte {
	w := &writer{}
	w.str(to, 16)
	w.u64(room)
	w.blob(subject)
	w.blob(body)
	w.blob(data)
	return w.b
}

type invitePush struct {
	from          string
	room          uint64
	subject, body []byte
	data          []byte
}

// invites returns the INVITE pushes sent to c so far, from its stash and the wire up to the reply of a round trip
// (pushesUntilReply), and clears them. Other pushes are dropped.
func invites(t *testing.T, c *tc) []invitePush {
	t.Helper()
	var out []invitePush
	take := func(p pkt) {
		if p.t != msgInvite {
			return
		}
		r := &reader{b: p.p}
		got := invitePush{from: r.str(16), room: r.u64(), subject: r.blob(), body: r.blob(), data: r.blob()}
		if r.err != nil || len(r.b) != 0 {
			t.Fatalf("INVITE body: err %v, %d bytes left", r.err, len(r.b))
		}
		out = append(out, got)
	}
	for _, p := range pushesUntilReply(t, c) {
		take(p)
	}
	return out
}

// inviteTo sends an invite with the given room and no text, and returns the reply type and, for an error, its code.
func inviteTo(c *tc, to string, room uint64, data []byte) (byte, uint32) {
	rt, r := c.call(msgSendInvite, invBody(to, room, []byte("s"), []byte("b"), data))
	if rt == msgError {
		return rt, r.u32()
	}
	return rt, 0
}

func wantInvites(t *testing.T, c *tc) {
	t.Helper()
	if bits := askNotices(t, c, wantInvite); bits&capInvites == 0 {
		t.Fatalf("CAPS bits %#x lack the invites bit", bits)
	}
}

// The attachment, subject and body arrive as sent, byte for byte, including bytes that look like terminators; the
// sender gets nothing back but OK.
func TestInviteCarriesTheBytesUnchanged(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	wantInvites(t, bob)
	room := capCreate(t, alice, 4, nil, nil, nil)

	data := make([]byte, 24) // the attachment of the titles read so far: the room id, then bytes the server must not touch
	for i := range data {
		data[i] = byte(0xFF - 7*i)
	}
	data[8], data[9], data[23] = 0, 0, 0
	subject := append(bytes.Repeat([]byte("s"), maxInviteSubject-1), 0) // at the limit, NUL at the end
	body := append([]byte("come play\x00hidden"), bytes.Repeat([]byte(" "), maxInviteBody-len("come play\x00hidden"))...)
	if len(body) != maxInviteBody {
		t.Fatalf("test body is %d bytes", len(body))
	}
	rt, r := alice.call(msgSendInvite, invBody("bob", room, subject, body, data))
	if rt != msgOK || r.u32() != 0 {
		t.Fatalf("SEND_INVITE: got 0x%02X", rt)
	}
	got := invites(t, bob)
	if len(got) != 1 {
		t.Fatalf("bob got %d invites, want 1", len(got))
	}
	g := got[0]
	if g.from != "alice" || g.room != room || !bytes.Equal(g.subject, subject) || !bytes.Equal(g.body, body) || !bytes.Equal(g.data, data) {
		t.Fatalf("invite changed on the way: %+v", g)
	}
	if got := invites(t, alice); len(got) != 0 {
		t.Fatalf("the sender got %d invites", len(got))
	}
}

// The limits are exact, and a refused invite delivers nothing.
func TestInviteLimits(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	wantInvites(t, bob)
	send := func(subject, body, data int) (byte, uint32) {
		rt, r := alice.call(msgSendInvite, invBody("bob", 0, make([]byte, subject), make([]byte, body), make([]byte, data)))
		if rt == msgError {
			return rt, r.u32()
		}
		return rt, 0
	}
	for _, c := range []struct{ subject, body, data int }{
		{0, 0, 0}, {maxInviteSubject, 0, 0}, {0, maxInviteBody, 0}, {0, 0, maxInviteData}, {1, 1, 24},
	} {
		if rt, _ := send(c.subject, c.body, c.data); rt != msgOK {
			t.Fatalf("%+v: got 0x%02X", c, rt)
		}
	}
	if got := invites(t, bob); len(got) != 5 {
		t.Fatalf("bob got %d invites, want 5", len(got))
	}
	for _, c := range []struct{ subject, body, data int }{
		{maxInviteSubject + 1, 0, 0}, {0, maxInviteBody + 1, 0}, {0, 0, maxInviteData + 1},
	} {
		if rt, code := send(c.subject, c.body, c.data); rt != msgError || code != errBadRequest {
			t.Fatalf("%+v: got 0x%02X code %d, want bad request", c, rt, code)
		}
	}
	for name, body := range map[string][]byte{
		"empty":         nil,
		"cut in the id": invBody("bob", 0, nil, nil, nil)[:10],
		"no data blob":  invBody("bob", 0, nil, nil, nil)[:16+8+2+2],
		"short blob":    append(invBody("bob", 0, nil, nil, nil)[:16+8+2+2], 0, 5, 1),
	} {
		if rt, r := alice.call(msgSendInvite, body); rt != msgError || r.u32() != errBadRequest {
			t.Fatalf("%s: got 0x%02X", name, rt)
		}
	}
	if got := invites(t, bob); len(got) != 0 {
		t.Fatalf("refused invites delivered %d times", len(got))
	}
}

// A caller learns nothing about who is here: the reply is OK for a player who got the invite and for one who did not,
// because they are absent, in another title, did not ask, or are the sender.
func TestInviteReplyDoesNotShowWhoIsHere(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "Bob", 3659)
	carol := dial(t, addr, invTitle, "carol", 3660) // never asks
	dave := dial(t, addr, invOther, "dave", 3661)   // another title
	wantInvites(t, bob)
	wantInvites(t, alice)
	wantInvites(t, dave)

	for _, to := range []string{"bob", "BOB", "carol", "dave", "nobody", "alice", ""} {
		if rt, _ := inviteTo(alice, to, 0, nil); rt != msgOK {
			t.Fatalf("invite to %q: got 0x%02X, want OK", to, rt)
		}
	}
	if got := invites(t, bob); len(got) != 2 {
		t.Fatalf("bob (case-insensitive) got %d invites, want 2", len(got))
	}
	for name, c := range map[string]*tc{"alice": alice, "carol": carol, "dave": dave} {
		if got := invites(t, c); len(got) != 0 {
			t.Fatalf("%s got %d invites", name, len(got))
		}
	}
}

// A client that clears its want bit stops getting invites; one that never set it (every client from before) gets none.
func TestInviteOnlyToClientsThatAsked(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	send := func() { inviteTo(alice, "bob", 0, nil) }
	send()
	if got := invites(t, bob); len(got) != 0 {
		t.Fatalf("a client that never asked got %d invites", len(got))
	}
	askNotices(t, bob, wantInvite)
	send()
	if got := invites(t, bob); len(got) != 1 {
		t.Fatalf("bob got %d invites, want 1", len(got))
	}
	askNotices(t, bob, wantNotice) // a want field without the bit turns it off
	send()
	if got := invites(t, bob); len(got) != 0 {
		t.Fatalf("bob got %d invites after clearing the bit", len(got))
	}
	rt, r := bob.call(msgGetCaps, nil) // no want field: leaves the choice as it was
	if rt != msgCaps {
		t.Fatalf("GET_CAPS: got 0x%02X", rt)
	}
	if bits := r.u32(); bits&capInvites == 0 {
		t.Fatalf("bits %#x lack the invites bit", bits)
	}
}

// An invite to oneself is dropped like one to a player who is not there: OK, and no INVITE comes back, even to a
// sender who asked for invites. Bob, who also asked, shows the same send does arrive when it names someone else.
func TestInviteToOneselfIsDropped(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	wantInvites(t, alice)
	wantInvites(t, bob)
	if rt, code := inviteTo(alice, "alice", 0, nil); rt != msgOK {
		t.Fatalf("an invite to oneself: got 0x%02X (error %d), want OK", rt, code)
	}
	if got := invites(t, alice); len(got) != 0 {
		t.Fatalf("the sender got %d invites from inviting itself", len(got))
	}
	if rt, _ := inviteTo(alice, "bob", 0, nil); rt != msgOK {
		t.Fatalf("an invite to bob: got 0x%02X", rt)
	}
	if got := invites(t, bob); len(got) != 1 || got[0].from != "alice" {
		t.Fatalf("bob got %+v, want one invite from alice", got)
	}
}

// The room named must be one the sender is in.
func TestInviteRoomMustBeTheSenders(t *testing.T) {
	_, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	carol := dial(t, addr, invTitle, "carol", 3660)
	wantInvites(t, carol)
	room := capCreate(t, bob, 4, nil, nil, nil)
	for name, id := range map[string]uint64{"not a member": room, "no such room": room + 1} {
		if rt, code := inviteTo(alice, "carol", id, nil); rt != msgError || code != errNotInRoom {
			t.Fatalf("%s: got 0x%02X code %d, want not in room", name, rt, code)
		}
	}
	if got := invites(t, carol); len(got) != 0 {
		t.Fatalf("refused invites delivered %d times", len(got))
	}
	if rt, _ := inviteTo(bob, "carol", room, nil); rt != msgOK {
		t.Fatalf("a member's invite: got 0x%02X", rt)
	}
	if got := invites(t, carol); len(got) != 1 || got[0].room != room {
		t.Fatalf("carol's invites: %+v", got)
	}
}

// An invite to an invite-only room lets the recipient JOIN_ROOM it once without the code; nobody else can, and the
// other checks of a join still apply.
func TestInviteOpensAnInviteOnlyRoomOnce(t *testing.T) {
	s, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	carol := dial(t, addr, invTitle, "carol", 3660)
	dave := dial(t, addr, invTitle, "dave", 3661) // invited, but never asked for invites: no grant
	wantInvites(t, bob)
	wantInvites(t, carol)
	room := capCreate(t, alice, 4, nil, nil, nil)
	m2Code(t, alice, room)

	join := func(c *tc) (byte, uint32) {
		rt, r := c.call(msgJoinRoom, joinBody(room, nil))
		if rt == msgError {
			return rt, r.u32()
		}
		return rt, 0
	}
	if rt, code := join(bob); rt != msgError || code != errNotFound {
		t.Fatalf("join before the invite: got 0x%02X code %d, want not found", rt, code)
	}
	inviteTo(alice, "bob", room, nil)
	inviteTo(alice, "dave", room, nil)
	if got := invites(t, bob); len(got) != 1 {
		t.Fatalf("bob got %d invites", len(got))
	}
	if rt, code := join(carol); rt != msgError || code != errNotFound {
		t.Fatalf("join without an invite: got 0x%02X code %d, want not found", rt, code)
	}
	if rt, code := join(dave); rt != msgError || code != errNotFound {
		t.Fatalf("join by a player who did not ask for invites: got 0x%02X code %d, want not found", rt, code)
	}
	if rt, _ := join(bob); rt != msgRoomJoined {
		t.Fatalf("join after the invite: got 0x%02X", rt)
	}
	// used once
	if rt, _ := bob.call(msgLeaveRoom, joinBody(room, nil)[:8]); rt != msgOK {
		t.Fatalf("leave: got 0x%02X", rt)
	}
	if rt, code := join(bob); rt != msgError || code != errNotFound {
		t.Fatalf("join again with a used invite: got 0x%02X code %d, want not found", rt, code)
	}
	// it runs out
	inviteTo(alice, "carol", room, nil)
	s.mu.Lock()
	r := s.rooms[room]
	for id := range r.grants {
		r.grants[id] = time.Now().Add(-time.Second)
	}
	s.mu.Unlock()
	if rt, code := join(carol); rt != msgError || code != errNotFound {
		t.Fatalf("join with an old invite: got 0x%02X code %d, want not found", rt, code)
	}
}

// A grant does not skip the compatibility key check, and a public room needs no grant and records none.
func TestInviteGrantKeepsTheOtherJoinChecks(t *testing.T) {
	s, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	carol := dial(t, addr, invTitle, "carol", 3660)
	wantInvites(t, bob)
	wantInvites(t, carol)
	m2Key(t, alice, m2KeyOne)
	m2Key(t, bob, "build-two")
	room := capCreate(t, alice, 4, nil, nil, nil)
	m2Code(t, alice, room)
	inviteTo(alice, "bob", room, nil)
	if rt, r := bob.call(msgJoinRoom, joinBody(room, nil)); rt != msgError || r.u32() != errIncompatible {
		t.Fatalf("join with another key: got 0x%02X", rt)
	}

	pub := capCreate(t, alice, 4, nil, nil, nil)
	inviteTo(alice, "carol", pub, nil)
	s.mu.Lock()
	n := len(s.rooms[pub].grants)
	s.mu.Unlock()
	if n != 0 {
		t.Fatalf("a public room holds %d grants", n)
	}
}

// A room holds at most maxInviteGrants open grants; one more is refused, a second grant to the same player does not count
// twice, and grants that ran out make room.
func TestInviteGrantLimit(t *testing.T) {
	r := &room{}
	now := time.Now()
	for i := 0; i < maxInviteGrants; i++ {
		if !r.grant(&client{id: uint32(i + 1)}, now) {
			t.Fatalf("grant %d refused", i+1)
		}
	}
	if r.grant(&client{id: 1000}, now) {
		t.Fatalf("grant %d accepted", maxInviteGrants+1)
	}
	if !r.grant(&client{id: 1}, now.Add(time.Second)) {
		t.Fatalf("a second grant to the same player was refused")
	}
	if !r.invited(&client{id: 1}, now.Add(inviteGrantTTL-time.Second)) || r.invited(&client{id: 1}, now.Add(inviteGrantTTL+time.Second)) {
		t.Fatalf("a grant should last just inviteGrantTTL")
	}
	if !r.grant(&client{id: 1000}, now.Add(inviteGrantTTL)) { // all but player 1's renewed grant have run out
		t.Fatalf("a grant was refused although the old ones ran out")
	}
	if len(r.grants) != 2 {
		t.Fatalf("%d grants held, want 2", len(r.grants))
	}
}

// Over the wire the same limit is error 6 and delivers nothing.
func TestInviteGrantLimitOnTheWire(t *testing.T) {
	s, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	wantInvites(t, bob)
	room := capCreate(t, alice, 4, nil, nil, nil)
	m2Code(t, alice, room)
	s.mu.Lock()
	for i := 0; i < maxInviteGrants; i++ {
		s.rooms[room].grant(&client{id: uint32(5000 + i)}, time.Now())
	}
	s.mu.Unlock()
	if rt, code := inviteTo(alice, "bob", room, nil); rt != msgError || code != errLimitReached {
		t.Fatalf("got 0x%02X code %d, want limit reached", rt, code)
	}
	if got := invites(t, bob); len(got) != 0 {
		t.Fatalf("a refused invite was delivered")
	}
}

// A connection may send inviteRate invites in inviteWindow; the next is error 6 and delivers nothing, and a new window
// starts the count again.
func TestInviteRateLimit(t *testing.T) {
	s, addr := capServer(t)
	alice := dial(t, addr, invTitle, "alice", 3658)
	bob := dial(t, addr, invTitle, "bob", 3659)
	wantInvites(t, bob)
	for i := 0; i < inviteRate; i++ {
		if rt, _ := inviteTo(alice, "bob", 0, nil); rt != msgOK {
			t.Fatalf("invite %d: got 0x%02X", i+1, rt)
		}
	}
	if rt, code := inviteTo(alice, "bob", 0, nil); rt != msgError || code != errLimitReached {
		t.Fatalf("invite %d: got 0x%02X code %d, want limit reached", inviteRate+1, rt, code)
	}
	if got := invites(t, bob); len(got) != inviteRate {
		t.Fatalf("bob got %d invites, want %d", len(got), inviteRate)
	}
	s.mu.Lock()
	for _, c := range s.clients {
		if c.onlineID == "alice" {
			c.inviteWindow = time.Now().Add(-inviteWindow)
		}
	}
	s.mu.Unlock()
	if rt, _ := inviteTo(alice, "bob", 0, nil); rt != msgOK {
		t.Fatalf("invite in a new window: got 0x%02X", rt)
	}
}

// An invite's text and attachment are never logged, only their sizes.
func TestInviteTextNeverLogged(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			buf := &syncBuf{}
			_, addr := startTCPUDPWith(t, func(s *Server) { s.log = newLogger(buf, slog.LevelDebug, format) })
			alice := dial(t, addr, invTitle, "alice", 0)
			bob := dial(t, addr, invTitle, "bob", 0)
			wantInvites(t, bob)
			const marker = "Marker-4Kd9 msg=forged level=ERROR"
			rt, _ := alice.call(msgSendInvite, invBody("bob", 0, []byte(marker), []byte(marker), []byte(marker)))
			if rt != msgOK {
				t.Fatalf("SEND_INVITE: got 0x%02X", rt)
			}
			invites(t, bob)
			alice.call(msgSendInvite, invBody("bob", 0, make([]byte, maxInviteSubject+1), []byte(marker), nil)) // a refused one too
			out := buf.String()
			if !strings.Contains(out, "invite") {
				t.Fatalf("log has no invite line:\n%s", out)
			}
			if strings.Contains(out, "Marker-4Kd9") || strings.Contains(out, "forged") {
				t.Fatalf("invite text in the log:\n%s", out)
			}
		})
	}
}
