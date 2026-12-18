package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"
)

// Native fuzz targets for what a remote peer can send the server: the frame decoder, the field reader, every request body (one
// target per group of messages, seeded with valid bodies), the XLive packet stream, the relay stream legs, UDP datagrams, the
// PROXY header and the operator-file parsers. Each must return, never panic, and never break an invariant stated in its comment.
// Run one for ten minutes with, for example:
//
//	go test -run '^$' -fuzz '^FuzzSendInvite$' -fuzztime 10m ./server
//
// A crasher the fuzzer finds is kept as a file in testdata/fuzz/<target>/ and runs with the normal tests.

// world is a server with three players of one title: alice owns a room, bob is in it and has asked for INVITE pushes, carol is
// in no room. A request is sent as one of them. Nothing the server writes is read back.
type world struct {
	s       *Server
	players [3]*client
	room    uint64
	closers []func()
}

func newWorld(tb testing.TB, setup func(*Server)) *world {
	tb.Helper()
	s := NewServer(10, false)
	s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	s.relay = true
	if setup != nil {
		setup(s)
	}
	w := &world{s: s}
	for i, name := range []string{"alice", "bob", "carol"} {
		a, peer := net.Pipe()
		go io.Copy(io.Discard, peer) // the server's replies and pushes
		c := &client{id: uint32(i + 1), conn: a, commID: "NPWR00001_00", onlineID: name, rooms: map[uint64]*room{}, token: uint32(100 + i), ip: [4]byte{127, 0, 0, 1}}
		w.players[i] = c
		s.clients[c.id] = c
		w.closers = append(w.closers, func() { c.stopOutput(); c.waitOutput(); peer.Close() })
	}
	create := &writer{}
	create.u8(4)
	create.u32(0)
	create.blob([]byte("x"))
	create.blob(nil)
	create.blob(nil)
	s.handle(w.players[0], msgCreateRoom, append([]byte{0, 0, 0, 1}, create.b...))
	for id := range s.rooms {
		w.room = id
	}
	join := &writer{}
	join.u64(w.room)
	join.blob(nil)
	s.handle(w.players[1], msgJoinRoom, append([]byte{0, 0, 0, 2}, join.b...))
	w.players[1].wantInvite = true
	return w
}

func (w *world) close() {
	for _, f := range w.closers {
		f()
	}
}

// send sends one request as player who (any byte; it picks one of the three).
func (w *world) send(who byte, typ byte, payload []byte) {
	w.s.handle(w.players[int(who)%3], typ, payload)
}

// req is the request id every seed starts with.
func req(w *writer) []byte { return append([]byte{0, 0, 0, 9}, w.b...) }

// FuzzReadPacketLimit: the decoder never returns a payload over its limit, and what it returns is what writePacket writes.
func FuzzReadPacketLimit(f *testing.F) {
	f.Add([]byte{msgHeartbeat, 0, 4, 0, 0, 0, 1}, uint16(100))
	f.Add([]byte{msgHello, 0xFF, 0xFF}, uint16(0xFFFF))
	f.Add([]byte{0x30, 0, 0}, uint16(0))
	f.Add([]byte{}, uint16(1))
	f.Fuzz(func(t *testing.T, b []byte, limit uint16) {
		typ, p, err := readPacketLimit(bytes.NewReader(b), int(limit))
		if err != nil {
			return
		}
		if len(p) > int(limit) {
			t.Fatalf("payload of %d bytes over the limit %d", len(p), limit)
		}
		var out bytes.Buffer
		if err := writePacket(&out, typ, p); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), b[:out.Len()]) || out.Len() != 3+len(p) {
			t.Fatalf("frame does not round-trip: %x from %x", out.Bytes(), b)
		}
	})
}

// FuzzReader: any sequence of field reads ends without a panic; once a read is short the error stays and every later field is zero;
// a field read never takes more than the buffer holds.
func FuzzReader(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, []byte{0, 1, 2, 3, 4, 5})
	f.Add([]byte{0xFF, 0xFF, 'a'}, []byte{4, 4, 4})
	f.Fuzz(func(t *testing.T, buf, ops []byte) {
		r := &reader{b: buf}
		for _, op := range ops {
			before, hadErr := len(r.b), r.err != nil
			switch op % 6 {
			case 0:
				r.u8()
			case 1:
				r.u16()
			case 2:
				r.u32()
			case 3:
				r.u64()
			case 4:
				if got := r.blob(); r.err == nil && len(got) > before {
					t.Fatalf("blob of %d bytes from %d", len(got), before)
				}
			case 5:
				if got := r.str(int(op>>3) % 40); r.err == nil && len(got) > before {
					t.Fatalf("str of %d bytes from %d", len(got), before)
				}
			}
			if len(r.b) > before {
				t.Fatal("the reader grew")
			}
			if hadErr && (r.err == nil || len(r.b) != before) {
				t.Fatal("the error did not stay, or a field was read after it")
			}
		}
	})
}

// FuzzSendInvite: SEND_INVITE from alice, bob or carol, to any name, in any room, with any text. Whatever it is, the handler returns
// and a room's grant map stays inside its cap.
func FuzzSendInvite(f *testing.F) {
	seed := func(to string, room uint64, subject, body, data []byte) {
		w := &writer{}
		w.str(to, 16)
		w.u64(room)
		w.blob(subject)
		w.blob(body)
		w.blob(data)
		f.Add(byte(0), req(w), true)
	}
	seed("bob", 0, []byte("s"), []byte("b"), nil)
	seed("bob", 1, []byte("s"), []byte("b"), []byte("d"))
	seed("carol", 1, nil, nil, nil)
	seed("", 0, nil, nil, nil)
	seed("alice", 7, make([]byte, maxInviteSubject+1), nil, nil)
	f.Fuzz(func(t *testing.T, who byte, payload []byte, code bool) {
		w := newWorld(t, nil)
		defer w.close()
		if code { // a room with a code: invites to it grant a join
			sa := &writer{}
			sa.u64(w.room)
			sa.u8(accessCode)
			w.send(0, msgSetRoomAccess, req(sa))
		}
		for i := 0; i < 3; i++ { // repeated, to reach the rate window and the grant cap
			w.send(who, msgSendInvite, payload)
		}
		if r := w.s.rooms[w.room]; r != nil && len(r.grants) > maxInviteGrants {
			t.Fatalf("%d grants over the cap %d", len(r.grants), maxInviteGrants)
		}
	})
}

// roomSeeds adds one valid body of every room message.
func roomSeeds(f *testing.F, room uint64) {
	add := func(typ byte, w *writer) { f.Add(byte(0), typ, req(w)) }
	create := &writer{}
	create.u8(2)
	create.u32(0)
	create.blob([]byte("x"))
	create.blob(nil)
	create.blob(nil)
	add(msgCreateRoom, create)
	search := &writer{}
	search.u16(0)
	search.u16(10)
	add(msgSearchRooms, search)
	rw := &writer{}
	rw.u64(room)
	rw.blob([]byte("pw"))
	add(msgJoinRoom, rw)
	lv := &writer{}
	lv.u64(room)
	add(msgLeaveRoom, lv)
	sd := &writer{}
	sd.u64(room)
	sd.u8(0)
	sd.blob([]byte("data"))
	add(msgSetRoomData, sd)
	msg := &writer{}
	msg.u64(room)
	msg.u16(0)
	msg.blob([]byte("hi"))
	add(msgRoomMessage, msg)
	kick := &writer{}
	kick.u64(room)
	kick.u16(2)
	add(msgKickMember, kick)
	acc := &writer{}
	acc.u64(room)
	acc.u8(accessCode)
	add(msgSetRoomAccess, acc)
	add(msgGetRoomAccess, lv)
	bc := &writer{}
	bc.str("ABCD1234", codeLen)
	bc.blob(nil)
	add(msgJoinByCode, bc)
}

// roomTypes are the room messages; a fuzz input picks one.
var roomTypes = []byte{msgCreateRoom, msgSearchRooms, msgJoinRoom, msgLeaveRoom, msgSetRoomData, msgRoomMessage, msgKickMember, msgSetRoomAccess, msgGetRoomAccess, msgJoinByCode}

// FuzzRoomRequests: two requests in a row (the second from another player) of the room messages. The server never panics, and a
// player is in a room only if the room lists the player.
func FuzzRoomRequests(f *testing.F) {
	roomSeeds(f, 1)
	f.Fuzz(func(t *testing.T, who, sel byte, payload []byte) {
		w := newWorld(t, nil)
		defer w.close()
		typ := roomTypes[int(sel)%len(roomTypes)]
		w.send(who, typ, payload)
		w.send(who+1, roomTypes[int(sel>>4)%len(roomTypes)], payload)
		w.send(who+2, msgLeaveRoom, payload)
		for _, c := range w.players {
			for id, r := range c.rooms {
				if r.memberOf(c) == nil {
					t.Fatalf("%s thinks it is in room %d, the room does not list it", c.onlineID, id)
				}
			}
		}
	})
}

// FuzzMatching2Requests: SET_MEMBER_DATA, GET_ROOMS_EXTERNAL and GET_USERS.
func FuzzMatching2Requests(f *testing.F) {
	smd := &writer{}
	smd.u64(1)
	smd.blob([]byte("m"))
	f.Add(byte(0), byte(0), req(smd))
	gre := &writer{}
	gre.u8(2)
	gre.u64(1)
	gre.u64(2)
	f.Add(byte(1), byte(1), req(gre))
	gu := &writer{}
	gu.u8(2)
	gu.str("alice", 16)
	gu.str("nobody", 16)
	f.Add(byte(2), byte(2), req(gu))
	types := []byte{msgSetMemberData, msgGetRoomsExternal, msgGetUsers}
	f.Fuzz(func(t *testing.T, who, sel byte, payload []byte) {
		w := newWorld(t, nil)
		defer w.close()
		w.send(who, types[int(sel)%len(types)], payload)
	})
}

// FuzzScoreRequests: RECORD_SCORE, GET_RANKING and GET_RANKING_ID, twice (a score then a read).
func FuzzScoreRequests(f *testing.F) {
	score := &writer{}
	score.u32(1)
	score.u8(0)
	score.u64(100)
	score.blob([]byte("c"))
	f.Add(byte(0), byte(0), req(score))
	rk := &writer{}
	rk.u32(1)
	rk.u8(0)
	rk.u16(0)
	rk.u16(5)
	f.Add(byte(0), byte(1), req(rk))
	f.Add(byte(0), byte(2), req(&writer{}))
	types := []byte{msgRecordScore, msgGetRanking, msgGetRankingID}
	f.Fuzz(func(t *testing.T, who, sel byte, payload []byte) {
		w := newWorld(t, nil)
		defer w.close()
		w.send(who, types[int(sel)%len(types)], payload)
		w.send(who, types[int(sel>>4)%len(types)], payload)
	})
}

// FuzzSessionRequests: the messages that need no room, on a connection that has not said HELLO yet and on one that has.
func FuzzSessionRequests(f *testing.F) {
	hello := &writer{}
	hello.str("NPWR00001_00", 12)
	hello.str("dave", 16)
	hello.u16(3658)
	f.Add(byte(0), byte(0), req(hello))
	caps := &writer{}
	caps.u32(wantNotice | wantInvite)
	f.Add(byte(1), byte(1), req(caps))
	ck := &writer{}
	ck.blob([]byte("key"))
	f.Add(byte(1), byte(2), req(ck))
	f.Add(byte(1), byte(3), req(&writer{}))
	f.Add(byte(1), byte(4), []byte{0, 0, 0, 1, 0x00, 0x20})
	types := []byte{msgHello, msgGetCaps, msgSetCompatKey, msgPeerAuth, msgHeartbeat}
	f.Fuzz(func(t *testing.T, who, sel byte, payload []byte) {
		w := newWorld(t, nil)
		defer w.close()
		a, peer := net.Pipe()
		go io.Copy(io.Discard, peer)
		defer peer.Close()
		fresh := &client{id: 9, conn: a, rooms: map[uint64]*room{}, addr: netip.MustParseAddr("127.0.0.1"), ip: [4]byte{127, 0, 0, 1}}
		defer func() { fresh.stopOutput(); fresh.waitOutput() }()
		w.s.clients[fresh.id] = fresh
		c := fresh
		if who%2 == 1 {
			c = w.players[int(who>>1)%3]
		}
		typ := types[int(sel)%len(types)]
		w.s.handle(c, typ, payload)
		w.s.handle(c, types[int(sel>>4)%len(types)], payload)
	})
}

// FuzzRelayLeg: the first packet of a relay stream connection (STREAM_CONNECT or STREAM_ACCEPT), with the players of one room that
// may relay. A leg that gets as far as waiting for the other side is released by stopping the server, so an execution ends.
func FuzzRelayLeg(f *testing.F) {
	conn := &writer{}
	conn.u32(5)   // req
	conn.u32(1)   // from
	conn.u32(100) // token of alice
	conn.u32(2)   // to bob
	conn.u16(3658)
	f.Add(byte(msgStreamConnect), conn.b)
	acc := &writer{}
	acc.u32(5)
	acc.u32(2)
	acc.u32(101)
	acc.u32(1)
	f.Add(byte(msgStreamAccept), acc.b)
	f.Add(byte(msgStreamConnect), []byte{})
	f.Fuzz(func(t *testing.T, typ byte, payload []byte) {
		w := newWorld(t, nil)
		defer w.close()
		a, peer := net.Pipe()
		go io.Copy(io.Discard, peer)
		defer peer.Close()
		defer a.Close()
		done := make(chan struct{})
		go func() { defer close(done); w.s.streamLeg(a, typ, payload) }()
		select {
		case <-done:
		case <-time.After(20 * time.Millisecond):
			close(w.s.stopped) // the leg waits for the other side: stop the server
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("a relay leg did not end when the server stopped")
			}
		}
	})
}

// nullPacketConn is a PacketConn that delivers its datagram once, from from, then reports the end, and takes every answer.
type nullPacketConn struct {
	wrote int
	pkt   []byte
	from  net.Addr
	sent  bool
}

func (n *nullPacketConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if n.sent {
		return 0, nil, io.EOF
	}
	n.sent = true
	return copy(b, n.pkt), n.from, nil
}
func (n *nullPacketConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	n.wrote += len(b)
	return len(b), nil
}
func (*nullPacketConn) Close() error { return nil }
func (*nullPacketConn) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3658}
}
func (*nullPacketConn) SetDeadline(time.Time) error      { return nil }
func (*nullPacketConn) SetReadDeadline(time.Time) error  { return nil }
func (*nullPacketConn) SetWriteDeadline(time.Time) error { return nil }

// FuzzUDPDatagram: one datagram through the UDP read loop: the rate limiter, the discovery answer, the relay and the probe.
func FuzzUDPDatagram(f *testing.F) {
	relay := make([]byte, 17+8)
	copy(relay, udpMagic)
	relay[4] = udpRelay
	binary.BigEndian.PutUint32(relay[5:], 1)
	binary.BigEndian.PutUint32(relay[9:], 100)
	binary.BigEndian.PutUint32(relay[13:], 2)
	f.Add(relay, byte(0))
	probe := make([]byte, 17)
	copy(probe, udpMagic)
	probe[4] = udpProbe
	f.Add(probe, byte(1))
	disc := make([]byte, discoverRequestLen)
	copy(disc, udpMagic)
	disc[4] = udpDiscover
	f.Add(disc, byte(2))
	f.Add([]byte{}, byte(0))
	f.Fuzz(func(t *testing.T, pkt []byte, kind byte) {
		w := newWorld(t, func(s *Server) { s.discover = true })
		defer w.close()
		w.players[1].udpPort, w.players[1].udpIP = 4000, [4]byte{127, 0, 0, 1}
		from := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5000}
		if kind&1 == 1 {
			from.IP = net.IPv4(10, 1, 2, 3) // not the player's address
		}
		// the whole read loop: the limiter, the discovery answer, the relay and the probe
		w.s.serveUDP(&nullPacketConn{pkt: pkt, from: from}, time.Now)
	})
}

// FuzzXLiveStream: a whole XLive connection, as bytes. The server reads frames until the stream ends or a frame is refused,
// handles each, and returns.
func FuzzXLiveStream(f *testing.F) {
	frame := func(t byte, p []byte) []byte {
		return append([]byte{t, byte(len(p) >> 8), byte(len(p))}, p...)
	}
	hello := &writer{}
	hello.u32(0x4D530001)
	hello.bytes(make([]byte, xliveAddrLen))
	hello.bytes([]byte("dave\x00"))
	stream := frame(xlHello, hello.b)
	reg := &writer{}
	reg.bytes(make([]byte, 8)) // XNKID
	reg.bytes(make([]byte, 16))
	stream = append(stream, frame(xlRegister, reg.b)...)
	stream = append(stream, frame(xlSearch, make([]byte, 8))...)
	stream = append(stream, frame(xlJoin, make([]byte, 24))...)
	stream = append(stream, frame(xlLeave, make([]byte, 8))...)
	stream = append(stream, frame(xlHeartbeat, nil)...)
	stream = append(stream, frame(xlUnregister, nil)...)
	f.Add(stream)
	f.Add(frame(xlHello, nil))
	f.Add([]byte{xlHello, 0xFF, 0xFF})
	f.Fuzz(func(t *testing.T, in []byte) {
		s := NewServer(10, false)
		s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
		s.xliveTimeout, s.xliveHelloWait = 2*time.Second, 2*time.Second
		a, peer := net.Pipe()
		go io.Copy(io.Discard, peer)
		go func() { peer.Write(in); peer.Close() }()
		c := &client{id: 1, conn: a, addr: netip.MustParseAddr("127.0.0.1"), ip: [4]byte{127, 0, 0, 1}, rooms: map[uint64]*room{}, xl: &xliveConn{joined: map[uint64]*room{}}}
		s.clients[c.id] = c
		s.runXLive(c)
	})
}

// FuzzProxyHeader: a PROXY protocol header, version 1 or 2, then anything. It returns an address or an error; a returned
// address is valid.
func FuzzProxyHeader(f *testing.F) {
	f.Add([]byte("PROXY TCP4 192.0.2.1 192.0.2.2 1234 80\r\n"))
	f.Add([]byte("PROXY UNKNOWN\r\n"))
	f.Add(append(append([]byte(nil), proxyV2Sig...), 0x21, 0x11, 0, 12, 192, 0, 2, 1, 192, 0, 2, 2, 4, 210, 0, 80))
	f.Add([]byte("PROXY"))
	f.Fuzz(func(t *testing.T, b []byte) {
		addr, ok, err := readProxyHeader(bytes.NewReader(b))
		if err == nil && ok && !addr.IsValid() {
			t.Fatal("an invalid address with ok")
		}
	})
}

// FuzzTitleRules: the operator's rules file. A file that parses has no title the server would reject.
func FuzzTitleRules(f *testing.F) {
	f.Add([]byte(`{"defaults":{"max_rooms":5},"titles":{"NPWR00001_00":{"max_room_size":4,"peer":false,"note":"x"}}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"titles":{"":{}}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := parseTitleRules(b)
		if err != nil {
			return
		}
		for id := range r.titles {
			if !validTitleID(id) {
				t.Fatalf("accepted the title %q", id)
			}
		}
	})
}

// FuzzSmallParsers: the one-line parsers for operator settings and the games list. They return a value or an error, never panic.
func FuzzSmallParsers(f *testing.F) {
	f.Add("ban", "alice")
	f.Add("10.0.0.0/8,2001:db8::/32", "pid=12\nstart=1")
	f.Add("NPWR00001_00,NPWR00002_00", "NPWR00001_00 Game One\n# comment")
	f.Add("connect,relay", "192.0.2.1")
	f.Fuzz(func(t *testing.T, a, b string) {
		parseTrusted(a)
		parseTitleList(a)
		parseRequirePass(a)
		parseBanTarget(a, b)
		parsePidFile([]byte(b))
		parseLANPublic(b)
		parseGames(b)
		parseMediusAddr(a, 3658)
	})
}
