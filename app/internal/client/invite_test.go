package client

// Draft: the invite calls (SEND_INVITE and the INVITE push, protocol.md 7.7) against the decoder and the real server.

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func inviteBody(from string, room uint64, subject, body, data []byte) []byte {
	e := &encoder{}
	e.str(from, onlineIDLen)
	e.u64(room)
	e.blob(subject)
	e.blob(body)
	e.blob(data)
	return e.b
}

func TestDecodeInvite(t *testing.T) {
	p, err := decodePush(typeInvite, inviteBody("alice", 77, []byte("join me"), []byte("body"), []byte{0, 1, 2}))
	if err != nil {
		t.Fatal(err)
	}
	inv := p.(*Invite)
	if inv.From != "alice" || inv.Room != 77 || string(inv.Subject) != "join me" || string(inv.Body) != "body" || !bytes.Equal(inv.Data, []byte{0, 1, 2}) {
		t.Fatalf("invite %+v", inv)
	}
	whole := inviteBody("alice", 0, nil, nil, nil)
	if p, err := decodePush(typeInvite, whole); err != nil || p.(*Invite).Room != 0 || len(p.(*Invite).Data) != 0 {
		t.Fatalf("empty blobs: %+v %v", p, err)
	}
	for n := 0; n < len(whole); n++ { // every cut is an error
		if _, err := decodePush(typeInvite, whole[:n]); err == nil {
			t.Fatalf("a push cut to %d bytes decoded", n)
		}
	}
}

func TestOutInviteValidate(t *testing.T) {
	ok := OutInvite{To: "bob", Subject: make([]byte, maxInviteSubject), Body: make([]byte, maxInviteBody), Data: make([]byte, maxInviteData)}
	if err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	for name, inv := range map[string]OutInvite{
		"no recipient":   {},
		"long recipient": {To: strings.Repeat("x", 17)},
		"long subject":   {To: "b", Subject: make([]byte, maxInviteSubject+1)},
		"long body":      {To: "b", Body: make([]byte, maxInviteBody+1)},
		"long data":      {To: "b", Data: make([]byte, maxInviteData+1)},
	} {
		if err := inv.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	e := &encoder{}
	OutInvite{To: "bob", Room: 5, Subject: []byte("s"), Body: []byte("b"), Data: []byte("d")}.encode(e)
	if !bytes.Equal(e.b, inviteBody("bob", 5, []byte("s"), []byte("b"), []byte("d"))) { // the request and the push have one layout
		t.Fatalf("request body %x", e.b)
	}
}

func TestConformanceInvite(t *testing.T) {
	addr := startServer(t)
	ctx := testCtx(t)
	alice, _ := hello(t, addr, "alice", 0)
	bob, _ := hello(t, addr, "bob", 0)
	carol, _ := hello(t, addr, "carol", 0)

	caps, err := bob.Caps(ctx, WantInvite)
	if err != nil || caps.Bits&CapInvites == 0 || CapInvites != 0x800 { // bit 11 on the wire
		t.Fatalf("caps %+v, %v", caps, err)
	}
	if _, err := carol.Caps(ctx, 0); err != nil { // carol did not ask
		t.Fatal(err)
	}
	room, err := alice.CreateRoom(ctx, CreateRoom{Max: 4})
	if err != nil {
		t.Fatal(err)
	}

	if err := alice.SendInvite(ctx, OutInvite{To: "bob", Room: room.ID, Subject: []byte("join me"), Body: []byte("a game"), Data: []byte{9, 8, 7}}); err != nil {
		t.Fatal(err)
	}
	inv := waitPush[*Invite](t, bob)
	if inv.From != "alice" || inv.Room != room.ID || string(inv.Subject) != "join me" || string(inv.Body) != "a game" || !bytes.Equal(inv.Data, []byte{9, 8, 7}) {
		t.Fatalf("invite %+v", inv)
	}
	if _, err := bob.JoinRoom(ctx, inv.Room, nil); err != nil {
		t.Fatalf("join from the invite: %v", err)
	}

	// The same reply for a player who asked for nothing, one who is not here, and oneself: nothing about who is connected.
	for _, to := range []string{"carol", "nobody", "alice"} {
		if err := alice.SendInvite(ctx, OutInvite{To: to}); err != nil {
			t.Errorf("invite to %s: %v", to, err)
		}
	}
	select {
	case p := <-carol.Events():
		t.Fatalf("push to a client that did not ask: %+v", p)
	case <-time.After(200 * time.Millisecond):
	}

	wantCode(t, alice.SendInvite(ctx, OutInvite{To: "bob", Room: room.ID + 1}), ErrNotInRoom)
	if err := alice.SendInvite(ctx, OutInvite{To: "bob", Subject: make([]byte, maxInviteSubject+1)}); err == nil || !strings.HasPrefix(err.Error(), "send invite: ") {
		t.Fatalf("an over-long subject: %v", err)
	}
	// 10 a minute. Alice has sent four that count (the refused and the invalid ones do not), so six more pass and the next is refused.
	for i := 0; i < 6; i++ {
		if err := alice.SendInvite(ctx, OutInvite{To: "bob"}); err != nil {
			t.Fatalf("invite %d: %v", i, err)
		}
	}
	wantCode(t, alice.SendInvite(ctx, OutInvite{To: "bob"}), ErrLimitReached)
}
