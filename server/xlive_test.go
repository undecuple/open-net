package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// xlTitle is a title ID as an xlive client sends it. The server files it under XL4D5307E6.
const xlTitle = 0x4D5307E6

// xlLog is a log sink the test can read while the server writes to it.
type xlLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *xlLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *xlLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startXLive runs a server's xlive listener on a free local port. tune may change the server before it serves. The test's
// cleanup shuts the server down and fails if that does not finish, which is the check that no goroutine of it remains.
func startXLive(t *testing.T, tune func(*Server)) (*Server, string) {
	t.Helper()
	s := NewServer(10, false)
	if tune != nil {
		tune(s)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- s.ServeXLive(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Shutdown(ctx); err != nil {
			t.Errorf("shutdown: %v", err)
		}
		select {
		case <-served:
		case <-time.After(2 * time.Second):
			t.Error("ServeXLive did not return after Shutdown")
		}
	})
	return s, ln.Addr().String()
}

// xlClient is a synthetic xlive client on a real socket.
type xlClient struct {
	t    *testing.T
	conn net.Conn
	id   uint32 // from HELLO_ACK
}

func xlConnect(t *testing.T, addr string) *xlClient {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &xlClient{t: t, conn: conn}
}

// xlAddr is an XNADDR made of the text, padded with zeros. The tests use text so a leak shows in a log or a JSON body.
func xlAddr(text string) [xliveAddrLen]byte {
	var a [xliveAddrLen]byte
	copy(a[:], text)
	return a
}

func xlHelloBody(title uint32, xnaddr string, name []byte) []byte {
	a := xlAddr(xnaddr)
	b := binary.BigEndian.AppendUint32(nil, title)
	b = append(b, a[:]...)
	b = append(b, name...)
	return append(b, 0)
}

// xlDial connects and says HELLO, and waits for HELLO_ACK.
func xlDial(t *testing.T, addr string, title uint32, xnaddr, name string) *xlClient {
	t.Helper()
	c := xlConnect(t, addr)
	c.send(xlHello, xlHelloBody(title, xnaddr, []byte(name)))
	typ, p := c.read()
	if typ != xlHelloAck || len(p) != 4 {
		t.Fatalf("hello: got type 0x%02X, %d bytes", typ, len(p))
	}
	c.id = binary.BigEndian.Uint32(p)
	return c
}

func (c *xlClient) send(typ byte, p []byte) {
	c.t.Helper()
	if err := writePacket(c.conn, typ, p); err != nil {
		c.t.Fatal(err)
	}
}

func (c *xlClient) read() (byte, []byte) {
	c.t.Helper()
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	typ, p, err := readPacket(c.conn)
	if err != nil {
		c.t.Fatal(err)
	}
	return typ, p
}

// expectClosed reads until the server closes the connection, and fails if it does not within two seconds.
func (c *xlClient) expectClosed() {
	c.t.Helper()
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var buf [256]byte
	for {
		if _, err := c.conn.Read(buf[:]); err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				c.t.Fatal("the connection is still open")
			}
			return
		}
	}
}

// expectError reads one packet, which must be an ERROR with the code, and returns its message.
func (c *xlClient) expectError(code uint32) string {
	c.t.Helper()
	typ, p := c.read()
	if typ != xlError || len(p) < 5 || p[len(p)-1] != 0 || binary.BigEndian.Uint32(p) != code {
		c.t.Fatalf("got type 0x%02X % x, want ERROR %d", typ, p, code)
	}
	return string(p[4 : len(p)-1])
}

// expectPush reads one packet that must have the type and exactly the payload.
func (c *xlClient) expectPush(typ byte, want []byte) {
	c.t.Helper()
	got, p := c.read()
	if got != typ || !bytes.Equal(p, want) {
		c.t.Fatalf("got type 0x%02X % x, want type 0x%02X % x", got, p, typ, want)
	}
}

func xlRegisterBody(key []byte, max byte, qos []byte) []byte {
	b := append([]byte(nil), key...)
	b = append(b, max)
	b = binary.BigEndian.AppendUint16(b, uint16(len(qos)))
	return append(b, qos...)
}

// search sends SEARCH for the title (0: the connected one) and returns the SESSION_LIST payload.
func (c *xlClient) search(title uint32) []byte {
	c.t.Helper()
	c.send(xlSearch, binary.BigEndian.AppendUint32(nil, title))
	typ, p := c.read()
	if typ != xlSessionList || len(p) < 2 {
		c.t.Fatalf("search: got type 0x%02X, %d bytes", typ, len(p))
	}
	return p
}

func xlCount(list []byte) int { return int(binary.BigEndian.Uint16(list)) }

func xlKey(n byte) []byte { return []byte{n, n + 1, n + 2, n + 3, n + 4, n + 5, n + 6, n + 7} }

// xlWait polls until cond holds, for at most three seconds.
func xlWait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// xlState reads the server's xlive numbers under its lock.
func xlState(s *Server) (conns, sessions, rooms int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rooms {
		if r.xlive != nil {
			sessions++
		}
	}
	return s.xliveConns, sessions, len(s.rooms)
}

// TestXLiveSearchSeesSession: a REGISTER from one client shows in another client's SEARCH, byte for byte in the layout of
// the protocol table: count(2), then xnkid(8) xnaddr(36) cur(1) max(1) qos_len(2) qos.
func TestXLiveSearchSeesSession(t *testing.T) {
	_, addr := startXLive(t, nil)
	key, qos := xlKey(1), []byte("qos-data")
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(key, 4, qos))
	host.search(0) // the same connection is answered in order, so the REGISTER is done when this returns
	guest := xlDial(t, addr, xlTitle, "XNADDR-guest", "guest")

	hostAddr := xlAddr("XNADDR-host")
	want := []byte{0x00, 0x01}
	want = append(want, key...)
	want = append(want, hostAddr[:]...)
	want = append(want, 1, 4, 0x00, 0x08)
	want = append(want, qos...)
	if got := guest.search(0); !bytes.Equal(got, want) {
		t.Fatalf("SESSION_LIST\n got % x\nwant % x", got, want)
	}
	if got := guest.search(xlTitle); !bytes.Equal(got, want) { // the title named in the request
		t.Fatalf("SESSION_LIST for the named title\n got % x\nwant % x", got, want)
	}
}

// TestXLiveRegisterReplacesAndUnregisters: one session per client; a second REGISTER replaces the first, an oversized QoS
// is an ERROR that leaves the first in place, another host cannot take a key in use, and UNREGISTER ends the session.
func TestXLiveRegisterReplacesAndUnregisters(t *testing.T) {
	s, addr := startXLive(t, nil)
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	other := xlDial(t, addr, xlTitle, "XNADDR-other", "other")

	host.send(xlRegister, xlRegisterBody(xlKey(1), 4, nil))
	host.send(xlRegister, xlRegisterBody(xlKey(20), 4, nil)) // replaces the first
	list := host.search(0)
	if xlCount(list) != 1 || !bytes.Equal(list[2:10], xlKey(20)) {
		t.Fatalf("after a second REGISTER: % x", list)
	}
	if _, sessions, rooms := xlState(s); sessions != 1 || rooms != 1 {
		t.Fatalf("%d sessions, %d rooms, want 1 and 1", sessions, rooms)
	}

	host.send(xlRegister, xlRegisterBody(xlKey(30), 4, make([]byte, xliveMaxQoS+1)))
	host.expectError(xlErrQoS)
	if list := host.search(0); xlCount(list) != 1 || !bytes.Equal(list[2:10], xlKey(20)) {
		t.Fatalf("a refused REGISTER changed the session: % x", list)
	}
	host.send(xlRegister, xlRegisterBody(xlKey(30), 4, make([]byte, xliveMaxQoS))) // the largest allowed
	if xlCount(host.search(0)) != 1 {
		t.Fatal("a 512-byte QoS was refused")
	}

	other.send(xlRegister, xlRegisterBody(xlKey(30), 4, nil)) // the key the host holds now
	other.expectError(xlErrKeyInUse)
	other.send(xlRegister, xlRegisterBody(xlKey(40), 0, nil)) // no places
	other.expectError(xlErrBadRequest)

	host.send(xlUnregister, nil)
	if xlCount(host.search(0)) != 0 {
		t.Fatal("UNREGISTER left the session")
	}
	if _, sessions, rooms := xlState(s); sessions != 0 || rooms != 0 {
		t.Fatalf("%d sessions, %d rooms after UNREGISTER", sessions, rooms)
	}
}

// TestXLiveJoinAndLeave: JOIN answers JOIN_ACK with the host's XNADDR and pushes PLAYER_JOINED to the host; LEAVE pushes
// PLAYER_LEFT.
func TestXLiveJoinAndLeave(t *testing.T) {
	_, addr := startXLive(t, nil)
	key := xlKey(1)
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(key, 4, nil))
	host.search(0)
	guest := xlDial(t, addr, xlTitle, "XNADDR-guest", "guest")

	hostAddr, guestAddr := xlAddr("XNADDR-host"), xlAddr("XNADDR-guest")
	guest.send(xlJoin, key)
	guest.expectPush(xlJoinAck, append(append([]byte(nil), key...), hostAddr[:]...))
	joined := append(append([]byte(nil), key...), guestAddr[:]...)
	joined = binary.BigEndian.AppendUint32(joined, guest.id)
	host.expectPush(xlPlayerJoined, joined)
	if list := guest.search(0); list[2+8+xliveAddrLen] != 2 { // cur counts the host and the guest
		t.Fatalf("cur = %d, want 2", list[2+8+xliveAddrLen])
	}

	guest.send(xlJoin, key) // again: the same answer, and the host hears nothing more
	guest.expectPush(xlJoinAck, append(append([]byte(nil), key...), hostAddr[:]...))

	guest.send(xlLeave, key)
	host.expectPush(xlPlayerLeft, binary.BigEndian.AppendUint32(append([]byte(nil), key...), guest.id))
	if list := host.search(0); list[2+8+xliveAddrLen] != 1 {
		t.Fatalf("cur = %d after LEAVE, want 1", list[2+8+xliveAddrLen])
	}
	guest.send(xlLeave, key)
	guest.expectError(xlErrNotFound)
	guest.send(xlJoin, xlKey(90))
	guest.expectError(xlErrNotFound)
	host.send(xlJoin, key) // a host cannot join its own session
	host.expectError(xlErrBadRequest)
}

// TestXLiveFullSession: a session with no place left is an ERROR to JOIN and is not listed.
func TestXLiveFullSession(t *testing.T) {
	_, addr := startXLive(t, nil)
	key := xlKey(1)
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(key, 2, nil)) // the host and one more
	host.search(0)
	a := xlDial(t, addr, xlTitle, "XNADDR-a", "a")
	b := xlDial(t, addr, xlTitle, "XNADDR-b", "b")
	a.send(xlJoin, key)
	if typ, _ := a.read(); typ != xlJoinAck {
		t.Fatalf("first join: type 0x%02X", typ)
	}
	b.send(xlJoin, key)
	if msg := b.expectError(xlErrFull); msg == "" || len(msg) > 63 {
		t.Fatalf("ERROR message %q", msg)
	}
	if n := xlCount(b.search(0)); n != 0 {
		t.Fatalf("a full session is listed (%d)", n)
	}
}

// TestXLiveDisconnectCleanup: a joined client that disconnects is PLAYER_LEFT to the host; a host that disconnects takes
// its session with it, and the numbers return to zero.
func TestXLiveDisconnectCleanup(t *testing.T) {
	s, addr := startXLive(t, nil)
	key := xlKey(1)
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(key, 4, nil))
	host.search(0)
	guest := xlDial(t, addr, xlTitle, "XNADDR-guest", "guest")
	watcher := xlDial(t, addr, xlTitle, "XNADDR-watcher", "watcher")
	guest.send(xlJoin, key)
	guest.read()
	host.read() // PLAYER_JOINED

	guest.conn.Close()
	host.expectPush(xlPlayerLeft, binary.BigEndian.AppendUint32(append([]byte(nil), key...), guest.id))

	host.conn.Close()
	xlWait(t, "the session to go with its host", func() bool {
		conns, sessions, rooms := xlState(s)
		return conns == 1 && sessions == 0 && rooms == 0
	})
	if xlCount(watcher.search(0)) != 0 {
		t.Fatal("the session of a disconnected host is still listed")
	}
	watcher.conn.Close()
	xlWait(t, "every connection to be counted out", func() bool {
		conns, _, _ := xlState(s)
		s.mu.Lock()
		defer s.mu.Unlock()
		return conns == 0 && s.openConns == 0 && len(s.addrConns) == 0
	})
}

// TestXLiveSessionExpires: a session lasts while its host sends packets and expires after a silence of the timeout (a
// field of the server, short here). The silent host's connection is closed.
func TestXLiveSessionExpires(t *testing.T) {
	_, addr := startXLive(t, func(s *Server) { s.xliveTimeout = 400 * time.Millisecond })
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	guest := xlDial(t, addr, xlTitle, "XNADDR-guest", "guest")
	host.send(xlRegister, xlRegisterBody(xlKey(1), 4, nil))
	for i := 0; i < 8; i++ { // 800 ms, twice the timeout, with a HEARTBEAT every 100 ms
		time.Sleep(100 * time.Millisecond)
		host.send(xlHeartbeat, nil)
		guest.send(xlHeartbeat, nil)
	}
	if n := xlCount(guest.search(0)); n != 1 {
		t.Fatalf("the session of a host that kept sending is listed %d times, want 1", n)
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		guest.send(xlHeartbeat, nil)
		if xlCount(guest.search(0)) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session of a silent host did not expire")
		}
	}
	host.expectClosed()
}

// TestXLiveSearchStaysInOneTitle: SEARCH lists the sessions of its own title, or of the title it names, and no other.
func TestXLiveSearchStaysInOneTitle(t *testing.T) {
	_, addr := startXLive(t, nil)
	const other = 0x00000FFF
	a := xlDial(t, addr, xlTitle, "XNADDR-a", "a")
	b := xlDial(t, addr, other, "XNADDR-b", "b")
	a.send(xlRegister, xlRegisterBody(xlKey(1), 4, nil))
	b.send(xlRegister, xlRegisterBody(xlKey(1), 4, nil)) // the same key in another title is no conflict
	a.search(0)
	b.search(0)
	c := xlDial(t, addr, xlTitle, "XNADDR-c", "c")
	for _, row := range []struct {
		title uint32
		host  string
	}{{0, "XNADDR-a"}, {xlTitle, "XNADDR-a"}, {other, "XNADDR-b"}} {
		list := c.search(row.title)
		want := xlAddr(row.host)
		if xlCount(list) != 1 || !bytes.Equal(list[10:10+xliveAddrLen], want[:]) {
			t.Errorf("search %#x: % x", row.title, list)
		}
	}
	if n := xlCount(c.search(0x1234)); n != 0 {
		t.Errorf("a title with no session lists %d", n)
	}
	c.send(xlJoin, xlKey(1)) // JOIN is in the connected title
	aAddr := xlAddr("XNADDR-a")
	if typ, p := c.read(); typ != xlJoinAck || !bytes.Equal(p[8:], aAddr[:]) {
		t.Errorf("JOIN reached another title: type 0x%02X", typ)
	}
}

// TestXLiveSearchCap: a reply holds at most 64 sessions, newest first.
func TestXLiveSearchCap(t *testing.T) {
	s, addr := startXLive(t, func(s *Server) { s.maxRooms = 100; s.maxPerAddr = 0; s.maxConns = 0; s.maxRoomsPerAddr = 0 })
	for i := 0; i < xliveMaxSearch+3; i++ {
		h := xlDial(t, addr, xlTitle, "XNADDR-h", "h")
		h.send(xlRegister, xlRegisterBody(binary.BigEndian.AppendUint64(nil, uint64(i+1)), 4, nil))
		h.search(0)
	}
	if _, sessions, _ := xlState(s); sessions != xliveMaxSearch+3 {
		t.Fatalf("%d sessions", sessions)
	}
	c := xlDial(t, addr, xlTitle, "XNADDR-c", "c")
	list := c.search(0)
	if xlCount(list) != xliveMaxSearch {
		t.Fatalf("%d sessions in one reply, want %d", xlCount(list), xliveMaxSearch)
	}
	first := binary.BigEndian.Uint64(list[2:10])
	if first != xliveMaxSearch+3 { // the last registered is the newest
		t.Fatalf("first listed key %d, want the newest, %d", first, xliveMaxSearch+3)
	}
}

// TestXLiveBadFramesClose: an oversized length, a request before HELLO, a malformed HELLO and an idle connection are closed;
// the largest allowed length is not.
func TestXLiveBadFramesClose(t *testing.T) {
	_, addr := startXLive(t, func(s *Server) { s.xliveHelloWait = 300 * time.Millisecond })

	big := xlConnect(t, addr) // after HELLO, a header that declares 2049 bytes
	big.send(xlHello, xlHelloBody(xlTitle, "XNADDR-big", []byte("big")))
	big.read()
	if _, err := big.conn.Write([]byte{xlSearch, 0x08, 0x01}); err != nil {
		t.Fatal(err)
	}
	big.expectClosed()

	bigFirst := xlConnect(t, addr) // the same before HELLO
	bigFirst.conn.Write([]byte{xlHello, 0xFF, 0xFF})
	bigFirst.expectClosed()

	edge := xlDial(t, addr, xlTitle, "XNADDR-edge", "edge") // exactly 2048 bytes: read, then an unknown type is an ERROR
	edge.send(0x7E, make([]byte, xliveMaxPayload))
	edge.expectError(xlErrBadRequest)
	edge.send(xlHeartbeat, nil)
	if xlCount(edge.search(0)) != 0 {
		t.Error("the connection did not carry on after a request of the largest length")
	}

	early := xlConnect(t, addr) // a request before HELLO
	early.send(xlSearch, binary.BigEndian.AppendUint32(nil, 0))
	early.expectClosed()

	second := xlDial(t, addr, xlTitle, "XNADDR-second", "second") // a second HELLO is an ERROR, not a new identity
	second.send(xlHello, xlHelloBody(xlTitle, "XNADDR-second", []byte("again")))
	second.expectError(xlErrBadRequest)

	short := xlConnect(t, addr) // a HELLO without room for the XNADDR
	short.send(xlHello, make([]byte, 10))
	short.expectClosed()

	long := xlConnect(t, addr) // a name of 33 bytes and its NUL
	long.send(xlHello, xlHelloBody(xlTitle, "XNADDR-long", bytes.Repeat([]byte("n"), xliveMaxName+1)))
	long.expectClosed()

	idle := xlConnect(t, addr) // no HELLO at all
	idle.expectClosed()
}

// TestXLiveNames: a name is at most 32 bytes up to its NUL, and bytes that are not UTF-8 or are control characters become
// U+FFFD; an empty name gets a placeholder.
func TestXLiveNames(t *testing.T) {
	s, addr := startXLive(t, nil)
	cases := []struct {
		name []byte
		want string
	}{
		{[]byte{0xFF, 'a', 'b'}, "�ab"},
		{[]byte("tab\there"), "tab�here"},
		{bytes.Repeat([]byte("n"), xliveMaxName), strings.Repeat("n", xliveMaxName)},
		{[]byte("ok\x00hidden"), "ok"},
	}
	nameOf := func(title uint32) string { // the host's name in the session of the title
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, r := range s.rooms {
			if r.commID == xliveTitle(title) {
				return r.members[0].c.onlineID
			}
		}
		return "(no session)"
	}
	for i, row := range cases {
		title := xlTitle + uint32(i) + 1
		c := xlConnect(t, addr)
		c.send(xlHello, xlHelloBody(title, "XNADDR-n", row.name))
		if typ, _ := c.read(); typ != xlHelloAck {
			t.Fatalf("name % x: type 0x%02X", row.name, typ)
		}
		c.send(xlRegister, xlRegisterBody(xlKey(1), 2, nil))
		c.search(0)
		if got := nameOf(title); got != row.want {
			t.Errorf("name % x became %q, want %q", row.name, got, row.want)
		}
	}
	c := xlConnect(t, addr)
	c.send(xlHello, xlHelloBody(xlTitle, "XNADDR-n", nil))
	typ, p := c.read()
	if typ != xlHelloAck {
		t.Fatalf("empty name: type 0x%02X", typ)
	}
	c.send(xlRegister, xlRegisterBody(xlKey(1), 2, nil))
	c.search(0)
	if got, want := nameOf(xlTitle), fmt.Sprintf("player%d", binary.BigEndian.Uint32(p)); got != want {
		t.Errorf("an empty name became %q, want %q", got, want)
	}
}

// TestXLiveLimits: xlive connections count in the same per-address and total connection limits, the room limit counts
// sessions, and the same request rate limit applies.
func TestXLiveLimits(t *testing.T) {
	t.Run("per address", func(t *testing.T) {
		_, addr := startXLive(t, func(s *Server) { s.maxPerAddr = 2 })
		xlDial(t, addr, xlTitle, "XNADDR-1", "1")
		xlDial(t, addr, xlTitle, "XNADDR-2", "2")
		third := xlConnect(t, addr)
		writePacket(third.conn, xlHello, xlHelloBody(xlTitle, "XNADDR-3", []byte("3")))
		third.expectClosed()
	})
	t.Run("in total", func(t *testing.T) {
		_, addr := startXLive(t, func(s *Server) { s.maxConns = 1 })
		xlDial(t, addr, xlTitle, "XNADDR-1", "1")
		second := xlConnect(t, addr)
		writePacket(second.conn, xlHello, xlHelloBody(xlTitle, "XNADDR-2", []byte("2")))
		second.expectClosed()
	})
	t.Run("a slot comes back", func(t *testing.T) {
		s, addr := startXLive(t, func(s *Server) { s.maxConns = 1 })
		first := xlDial(t, addr, xlTitle, "XNADDR-1", "1")
		first.conn.Close()
		xlWait(t, "the slot to be free", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.openConns == 0
		})
		xlDial(t, addr, xlTitle, "XNADDR-2", "2")
	})
	t.Run("rooms", func(t *testing.T) {
		s, addr := startXLive(t, func(s *Server) { s.maxRooms = 1 })
		a := xlDial(t, addr, xlTitle, "XNADDR-a", "a")
		b := xlDial(t, addr, xlTitle, "XNADDR-b", "b")
		a.send(xlRegister, xlRegisterBody(xlKey(1), 2, nil))
		a.search(0)
		b.send(xlRegister, xlRegisterBody(xlKey(9), 2, nil))
		b.expectError(xlErrLimit)
		a.send(xlRegister, xlRegisterBody(xlKey(2), 2, nil)) // replacing is not a second session
		if n := xlCount(a.search(0)); n != 1 {
			t.Errorf("%d sessions after a replacing REGISTER", n)
		}
		if _, sessions, _ := xlState(s); sessions != 1 {
			t.Errorf("%d sessions", sessions)
		}
	})
	t.Run("rooms per address", func(t *testing.T) {
		logs := &syncBuf{}
		s, addr := startXLive(t, func(s *Server) {
			s.maxRoomsPerAddr = 1
			s.log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
		})
		a := xlDial(t, addr, xlTitle, "XNADDR-a", "a")
		b := xlDial(t, addr, xlTitle, "XNADDR-b", "b") // the same address
		a.send(xlRegister, xlRegisterBody(xlKey(1), 2, nil))
		a.search(0)
		b.send(xlRegister, xlRegisterBody(xlKey(9), 2, nil))
		b.expectError(xlErrLimit)
		if l := logs.String(); !strings.Contains(l, `request="xlive register" reason="room limit per address"`) {
			t.Errorf("the refusal's log line does not name the per-address limit:\n%s", l)
		}
		a.send(xlRegister, xlRegisterBody(xlKey(2), 2, nil)) // replacing is not a second session
		if n := xlCount(a.search(0)); n != 1 {
			t.Errorf("%d sessions after a replacing REGISTER", n)
		}
		if _, sessions, _ := xlState(s); sessions != 1 {
			t.Errorf("%d sessions", sessions)
		}
	})
	t.Run("request rate", func(t *testing.T) {
		_, addr := startXLive(t, func(s *Server) { s.maxReqRate = 5 })
		c := xlDial(t, addr, xlTitle, "XNADDR-1", "1")
		for i := 0; i < 30; i++ {
			if err := writePacket(c.conn, xlHeartbeat, nil); err != nil {
				break
			}
		}
		c.expectClosed()
	})
}

// TestXLiveSharesCountsAndStaysAwayFromPS3: one server with both listeners counts both kinds of connection against the same
// per-address limit, and a PS3 client that claims the title string of an xlive title neither finds nor joins its sessions.
func TestXLiveSharesCountsAndStaysAwayFromPS3(t *testing.T) {
	s, xaddr := startXLive(t, func(s *Server) { s.maxPerAddr = 3 })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.Serve(ln)

	host := xlDial(t, xaddr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(xlKey(1), 4, nil))
	host.search(0)

	ps3 := dial(t, ln.Addr().String(), xliveTitle(xlTitle), "mallory", 0)
	w := &writer{}
	w.u16(0)
	w.u16(10)
	rt, r := ps3.call(msgSearchRooms, w.b)
	if rt != msgRoomList {
		t.Fatalf("search: type 0x%02X", rt)
	}
	if total := r.u16(); total != 0 {
		t.Errorf("a PS3 search listed %d xlive sessions", total)
	}
	var id uint64
	s.mu.Lock()
	for k := range s.rooms {
		id = k
	}
	s.mu.Unlock()
	w = &writer{}
	w.u64(id)
	w.blob(nil)
	if rt, _ := ps3.call(msgJoinRoom, w.b); rt != msgError {
		t.Errorf("a PS3 join of an xlive session: type 0x%02X, want an error", rt)
	}
	if _, sessions, _ := xlState(s); sessions != 1 {
		t.Errorf("%d sessions", sessions)
	}

	xlDial(t, xaddr, xlTitle, "XNADDR-guest", "guest") // the third connection from this address
	s.mu.Lock()
	open := s.openConns
	s.mu.Unlock()
	if open != 3 {
		t.Errorf("%d open connections, want 3", open)
	}
	fourth := xlConnect(t, xaddr)
	writePacket(fourth.conn, xlHello, xlHelloBody(xlTitle, "XNADDR-4", []byte("4")))
	fourth.expectClosed()
}

// TestXLiveStatsAndMetrics: /api/stats gets xlive connections and sessions, the two gauges have no labels, the room is
// marked and shown with its title, and no XNADDR is in any status view or in the log.
func TestXLiveStatsAndMetrics(t *testing.T) {
	var logs xlLog
	s, addr := startXLive(t, func(s *Server) {
		s.log = newLogger(&logs, slog.LevelDebug, "text")
		s.publicRooms = true
	})
	host := xlDial(t, addr, xlTitle, "XNADDR-host-secret", "hostname")
	host.send(xlRegister, xlRegisterBody(xlKey(1), 4, []byte("qos")))
	host.search(0)
	guest := xlDial(t, addr, xlTitle, "XNADDR-guest-secret", "guestname")
	guest.send(xlJoin, xlKey(1))
	guest.read()
	host.read()

	st := s.statusSnapshot()
	if st.XLive != (xliveJSON{Connections: 2, Sessions: 1}) {
		t.Fatalf("xlive = %+v", st.XLive)
	}
	if len(st.Rooms) != 1 || !st.Rooms[0].XLive || st.Rooms[0].Title != "XL4D5307E6" || len(st.Rooms[0].Members) != 2 {
		t.Fatalf("rooms = %+v", st.Rooms)
	}
	body, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"xlive":{"connections":2,"sessions":1}`) {
		t.Errorf("/api/stats has no xlive counts: %s", body)
	}
	if !bytes.Contains(st.roomsFeed, []byte(`"xlive":true`)) || !bytes.Contains(st.roomsFeed, []byte("XL4D5307E6")) {
		t.Errorf("the public rooms feed does not show the session: %s", st.roomsFeed)
	}

	text := string(metricsText(st))
	samples, _ := parseMetrics(t, text)
	seen := 0
	for _, sm := range samples {
		if !strings.HasPrefix(sm.name, "open_net_xlive_") {
			continue
		}
		seen++
		want := map[string]float64{"open_net_xlive_connections": 2, "open_net_xlive_sessions": 1}[sm.name]
		if len(sm.labels) != 0 || sm.value != want {
			t.Errorf("%s labels %v value %v, want no labels and %v", sm.name, sm.labels, sm.value, want)
		}
	}
	if seen != 2 {
		t.Errorf("%d xlive metrics, want 2", seen)
	}
	guest.conn.Close()
	host.expectPush(xlPlayerLeft, binary.BigEndian.AppendUint32(append([]byte(nil), xlKey(1)...), guest.id))
	for _, secret := range []string{"XNADDR", "secret"} {
		for what, got := range map[string]string{"stats": string(body), "metrics": text, "feed": string(st.roomsFeed), "log": logs.String()} {
			if strings.Contains(got, secret) {
				t.Errorf("%s holds %q", what, secret)
			}
		}
	}
}

// TestXLiveShutdownLeavesNothing: Shutdown returns once every goroutine of the listener, its connections and their
// writers has ended, closes the clients, and leaves no connection or session counted.
func TestXLiveShutdownLeavesNothing(t *testing.T) {
	s := NewServer(10, false)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- s.ServeXLive(ln) }()
	addr := ln.Addr().String()
	host := xlDial(t, addr, xlTitle, "XNADDR-host", "host")
	host.send(xlRegister, xlRegisterBody(xlKey(1), 4, nil))
	host.search(0)
	guest := xlDial(t, addr, xlTitle, "XNADDR-guest", "guest")
	guest.send(xlJoin, xlKey(1))
	guest.read()
	idle := xlConnect(t, addr) // never says HELLO
	xlWait(t, "three connections", func() bool { conns, _, _ := xlState(s); return conns == 3 })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	select {
	case err := <-served:
		if !errors.Is(err, net.ErrClosed) {
			t.Errorf("ServeXLive returned %v, want net.ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeXLive did not return")
	}
	conns, sessions, rooms := xlState(s)
	s.mu.Lock()
	open, addrs := s.openConns, len(s.addrConns)
	s.mu.Unlock()
	s.lifeMu.Lock()
	tracked := len(s.owned)
	s.lifeMu.Unlock()
	if conns != 0 || sessions != 0 || rooms != 0 || open != 0 || addrs != 0 || tracked != 0 {
		t.Errorf("left: %d xlive connections, %d sessions, %d rooms, %d open, %d addresses, %d tracked sockets",
			conns, sessions, rooms, open, addrs, tracked)
	}
	host.expectClosed()
	guest.expectClosed()
	idle.expectClosed()
	if c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond); err == nil { // a closed listener refuses
		c.Close()
		t.Error("the listener still accepts")
	}
	// a listener given to a stopped server is closed and refused
	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServeXLive(ln2); !errors.Is(err, net.ErrClosed) {
		t.Errorf("ServeXLive on a stopped server returned %v, want net.ErrClosed", err)
	}
}
