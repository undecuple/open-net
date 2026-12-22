package main

// The optional xlive listener (-xlive, docs/xlive.md): a TCP listener compatible with the session protocol of
// sp00nznet/xlive as documented in its README, so Xbox 360 recomps built for that protocol find and join sessions through
// this server. It is written from that protocol table alone.
//
// Packets are u8 type | u16 length | payload, big-endian: the same framing as the main protocol, so a connection reuses the
// per-client output queue (output.go). An xlive connection is a client of the xlive kind: it is counted in the same
// connection limits, but it is kept out of s.clients (it has no sceNp name to hold, no UDP token and no notices) and out of
// client.rooms. Its sessions are ordinary rooms (room.xlive is set) in a title named XL plus the title ID in 8 upper-case
// hex digits, so they count toward -max-rooms and the title limits and can never be found by a PS3 title's room requests.
//
// A host's XNADDR is only ever sent to the players the protocol sends it to (JOIN_ACK, PLAYER_JOINED, SESSION_LIST). It is
// not logged and not shown by any status view.

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// Client to server packet types.
const (
	xlHello      = 0x01
	xlRegister   = 0x03
	xlUnregister = 0x04
	xlSearch     = 0x05
	xlJoin       = 0x06
	xlLeave      = 0x07
	xlHeartbeat  = 0x08
)

// Server to client packet types.
const (
	xlHelloAck     = 0x81
	xlSessionList  = 0x85
	xlJoinAck      = 0x86
	xlPlayerJoined = 0x87
	xlPlayerLeft   = 0x88
	xlError        = 0x8F
)

// ERROR codes. The protocol table fixes the layout of ERROR, not the codes; these are this server's.
const (
	xlErrBadRequest = 1
	xlErrNotFound   = 2
	xlErrFull       = 3
	xlErrLimit      = 4 // a room or session limit
	xlErrQoS        = 5 // QoS data over xliveMaxQoS
	xlErrKeyInUse   = 6 // another host in the title has the XNKID
)

const (
	xliveMaxPayload = 2048 // the largest client packet payload; a longer declared length closes the connection
	xliveMaxQoS     = 512  // the largest QoS blob a session may carry
	xliveMaxSearch  = 64   // sessions in one SESSION_LIST
	xliveMaxName    = 32   // bytes of a HELLO name
	xliveAddrLen    = 36   // an XNADDR

	defaultXLiveHelloWait = 10 * time.Second // a connection that has not said HELLO by then is closed
	defaultXLiveIdle      = 90 * time.Second // no packet from a connection for this long: its session expires and it is closed
)

// xliveSession is what a room carries when it is an xlive session.
type xliveSession struct {
	key    [8]byte // the XNKID
	xnaddr [xliveAddrLen]byte
	qos    []byte
	host   *client
}

// xliveConn is the state of an xlive connection, on its client. Everything but hello is under s.mu.
type xliveConn struct {
	commID string // XL plus the title ID
	xnaddr [xliveAddrLen]byte
	hosted *room            // the session this connection registered, if any
	joined map[uint64]*room // sessions it joined, by room id
}

// xliveTitle is the communication ID an xlive title ID is filed under: it never matches a PS3 one.
func xliveTitle(id uint32) string { return fmt.Sprintf("XL%08X", id) }

// ServeXLive accepts xlive connections on ln until it is closed or the server shuts down.
func (s *Server) ServeXLive(ln net.Listener) error {
	s.lifeMu.Lock()
	if s.stopping || s.xliveLn != nil {
		s.lifeMu.Unlock()
		ln.Close()
		return net.ErrClosed
	}
	s.xliveLn = ln
	s.handlers.Add(1)
	s.lifeMu.Unlock()
	defer s.handlers.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		s.lifeMu.Lock()
		if s.stopping {
			s.lifeMu.Unlock()
			conn.Close()
			return net.ErrClosed
		}
		owned := &ownedConn{Conn: conn, server: s, closed: make(chan struct{})}
		s.owned[owned] = struct{}{}
		s.handlers.Add(1)
		s.lifeMu.Unlock()
		go func() {
			defer s.handlers.Done()
			s.admitXLive(owned)
		}()
	}
}

// admitXLive applies the limits admit applies to a game connection that no PROXY header changes: a banned address, the
// per-address limit and -max-conns, counted in the same tables. It then runs the connection.
func (s *Server) admitXLive(conn *ownedConn) {
	real := connAddr(conn)
	host := real.String()
	limitKey := addrLimitKey(real)
	s.mu.Lock()
	switch {
	case s.moderation.banned(addressBan(real), time.Now().Unix()):
		s.mu.Unlock()
		s.refusedBanned.Add(1)
		s.limitedWarn("connection refused", "banned", "kind", "address", "id", subTag("address:"+addressBan(real).value))
		conn.Close()
		return
	case s.maxPerAddr > 0 && s.addrConns[limitKey] >= s.maxPerAddr:
		s.mu.Unlock()
		atomic.AddUint64(&s.refusedConns, 1)
		s.limitedWarn("connection refused", "too many connections", "addr", host, "limit", s.maxPerAddr)
		conn.Close()
		return
	case s.maxConns > 0 && s.openConns >= s.maxConns:
		s.mu.Unlock()
		atomic.AddUint64(&s.refusedTotal, 1)
		s.limitedWarn("connection refused", "too many connections in total", "limit", s.maxConns)
		conn.Close()
		return
	}
	s.addrConns[limitKey]++
	s.openConns++
	s.xliveConns++
	s.nextID++
	c := &client{id: s.nextID, conn: conn, addr: real.Unmap().WithZone(""), connectedAt: time.Now(),
		rooms: map[uint64]*room{}, xl: &xliveConn{joined: map[uint64]*room{}}}
	if real.Is4() {
		c.ip = real.As4()
	}
	s.mu.Unlock()
	s.log.Debug("xlive connected", "client", c.id)
	s.runXLive(c)
	<-conn.closed
	s.mu.Lock()
	s.openConns--
	s.xliveConns--
	if s.addrConns[limitKey]--; s.addrConns[limitKey] <= 0 {
		delete(s.addrConns, limitKey)
	}
	s.mu.Unlock()
}

// runXLive reads packets from c until it closes, and removes what it held.
func (s *Server) runXLive(c *client) {
	defer func() {
		c.stopOutput()
		s.mu.Lock()
		out := s.xliveDrop(c)
		s.flush(out)
		s.mu.Unlock()
		c.waitOutput()
		s.log.Debug("xlive disconnected", "client", c.id)
	}()
	hello := false
	windowStart, inWindow := time.Now(), 0
	for {
		wait := s.xliveTimeout
		if !hello {
			wait = s.xliveHelloWait
		}
		c.conn.SetReadDeadline(time.Now().Add(wait))
		t, p, err := readPacketLimit(c.conn, xliveMaxPayload) // the length is checked from the header, before any payload is read
		if err != nil {
			switch {
			case errors.Is(err, errFrameTooLong):
				s.limitedWarn("connection closed", "xlive frame too long", "client", c.id, "limit", xliveMaxPayload)
			default:
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					s.log.Debug("xlive connection closed", "client", c.id, "reason", "idle", "hello", hello)
				}
			}
			return
		}
		if now := time.Now(); now.Sub(windowStart) >= time.Second {
			windowStart, inWindow = now, 0
		}
		if inWindow++; s.maxReqRate > 0 && inWindow > s.maxReqRate {
			atomic.AddUint64(&s.refusedReqRate, 1)
			s.log.Warn("connection closed", "client", c.id, "reason", "request rate", "limit", s.maxReqRate, "kind", "xlive")
			return
		}
		if !hello {
			if t != xlHello || !s.xliveHello(c, p) {
				s.log.Debug("xlive connection closed", "client", c.id, "reason", "no valid HELLO first")
				return
			}
			hello = true
			continue
		}
		s.mu.Lock()
		if c.outputClosed() {
			s.mu.Unlock()
			return
		}
		var out []push
		switch t {
		case xlRegister:
			out = s.xliveRegister(c, p)
		case xlUnregister:
			out = s.xliveUnregister(c)
		case xlSearch:
			s.xliveSearch(c, p)
		case xlJoin:
			out = s.xliveJoin(c, p)
		case xlLeave:
			out = s.xliveLeave(c, p)
		case xlHeartbeat: // the read deadline was moved by this packet
		default:
			xliveError(c, xlErrBadRequest, "unknown request")
		}
		s.flush(out)
		s.mu.Unlock()
	}
}

// xliveName makes a HELLO name safe to store and show: valid UTF-8, no control characters.
func xliveName(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	n := strings.ToValidUTF8(string(b), "�")
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '�'
		}
		return r
	}, n)
	return strings.TrimSpace(n)
}

// xliveHello handles the first packet: title_id(4) xnaddr(36) name(at most 32, NUL-terminated). A malformed one is
// false, and the caller closes the connection. A name with no NUL is taken whole if it fits.
func (s *Server) xliveHello(c *client, p []byte) bool {
	r := &reader{b: p}
	title := r.u32()
	copyAddr := r.take(xliveAddrLen)
	name := r.b
	if r.err != nil || len(name) > xliveMaxName+1 { // the name and its NUL
		return false
	}
	if i := bytes.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	if len(name) > xliveMaxName {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c.xl.commID = xliveTitle(title)
	copy(c.xl.xnaddr[:], copyAddr)
	c.onlineID = xliveName(name)
	if c.onlineID == "" {
		c.onlineID = fmt.Sprintf("player%d", c.id)
	}
	c.commID = c.xl.commID
	s.log.Info("xlive hello", "client", c.id, "comm_id", c.commID)
	var ack writer
	ack.u32(c.id)
	c.send(xlHelloAck, ack.b)
	return true
}

// xliveError queues an ERROR: code(4) and a message of at most 63 bytes and its NUL.
func xliveError(c *client, code uint32, msg string) {
	if len(msg) > 63 {
		msg = msg[:63]
	}
	var w writer
	w.u32(code)
	w.bytes([]byte(msg))
	w.u8(0)
	c.send(xlError, w.b)
}

// xliveFind is the session in c's title with the XNKID, or nil. The caller holds s.mu.
func (s *Server) xliveFind(commID string, key [8]byte) *room {
	for _, r := range s.rooms {
		if r.xlive != nil && r.commID == commID && r.xlive.key == key {
			return r
		}
	}
	return nil
}

// xliveRegister handles REGISTER: xnkid(8) max_players(1) qos_len(2) qos. It replaces the connection's earlier session.
func (s *Server) xliveRegister(c *client, p []byte) []push {
	rd := &reader{b: p}
	var key [8]byte
	copy(key[:], rd.take(8))
	max := rd.u8()
	qosLen := int(rd.u16())
	if rd.err != nil || max == 0 {
		xliveError(c, xlErrBadRequest, "bad REGISTER")
		return nil
	}
	if qosLen > xliveMaxQoS {
		xliveError(c, xlErrQoS, "QoS data too large")
		return nil
	}
	qos := append([]byte(nil), rd.take(qosLen)...)
	if rd.err != nil {
		xliveError(c, xlErrBadRequest, "bad REGISTER")
		return nil
	}
	if old := s.xliveFind(c.xl.commID, key); old != nil && old != c.xl.hosted {
		xliveError(c, xlErrKeyInUse, "session key in use")
		return nil
	}
	replacing := 0
	if c.xl.hosted != nil {
		replacing = 1 // the session this one replaces is not counted against the limits
	}
	if got := s.roomSize(max); got != max { // lowered to -max-room-members, as for CREATE_ROOM (roomSize)
		s.log.Debug("xlive session size lowered", "client", c.id, "comm_id", c.commID, "asked", max, "max", got)
		max = got
	}
	lim := s.limitsFor(c.commID)
	if len(s.rooms)-replacing >= s.maxRooms || lim.rooms > 0 && s.titleRooms[c.commID]-replacing >= lim.rooms ||
		lim.roomSize > 0 && int(max) > lim.roomSize {
		s.refused(c, "xlive register", "room limit")
		xliveError(c, xlErrLimit, "limit reached")
		return nil
	}
	if s.addrRoomsFull(c, replacing) {
		s.refused(c, "xlive register", "room limit per address") // the same reason as CREATE_ROOM's, so the log names the limit
		xliveError(c, xlErrLimit, "limit reached")
		return nil
	}
	out := s.xliveDropHosted(c)
	s.nextRoom++
	r := &room{id: s.newRoomID(), seq: s.nextRoom, commID: c.commID, max: max, created: time.Now(), srv: s, addrKey: roomAddrKey(c),
		xlive: &xliveSession{key: key, xnaddr: c.xl.xnaddr, qos: qos, host: c}}
	s.roomAdded(r)
	me := &member{id: r.nextMemberID(), c: c}
	r.members = append(r.members, me)
	r.owner = me.id
	c.xl.hosted = r
	s.log.Debug("xlive session registered", "room", r.id, "client", c.id, "comm_id", c.commID, "max", max)
	return out
}

// xliveUnregister handles UNREGISTER: the connection's session ends.
func (s *Server) xliveUnregister(c *client) []push {
	return s.xliveDropHosted(c)
}

// xliveDropHosted ends the session c hosts, if any. Its other members are removed without a push: the protocol has none
// for them. The caller holds s.mu.
func (s *Server) xliveDropHosted(c *client) []push {
	r := c.xl.hosted
	if r == nil {
		return nil
	}
	c.xl.hosted = nil
	for _, m := range r.members {
		delete(m.c.xl.joined, r.id)
	}
	r.members = nil
	s.roomRemoved(r)
	s.log.Debug("xlive session closed", "room", r.id)
	return nil
}

// xliveRemoveMember takes c out of the session r it joined and tells the host. The caller holds s.mu.
func (s *Server) xliveRemoveMember(c *client, r *room) []push {
	delete(c.xl.joined, r.id)
	for i, m := range r.members {
		if m.c == c {
			r.members = append(r.members[:i], r.members[i+1:]...)
			var w writer
			w.bytes(r.xlive.key[:])
			w.u32(c.id)
			return []push{{r.xlive.host, xlPlayerLeft, w.b}}
		}
	}
	return nil
}

// xliveDrop removes everything a closing connection held and returns the pushes for the hosts it leaves. The caller holds s.mu.
func (s *Server) xliveDrop(c *client) []push {
	out := s.xliveDropHosted(c)
	for _, r := range c.xl.joined { // removing deletes from the map: ranging over it while deleting is allowed
		out = append(out, s.xliveRemoveMember(c, r)...)
	}
	return out
}

// xliveSearch handles SEARCH: title_id(4), 0 for the connected title. It answers a SESSION_LIST of that title's sessions
// that are not full, newest first, at most xliveMaxSearch.
func (s *Server) xliveSearch(c *client, p []byte) {
	rd := &reader{b: p}
	title := rd.u32()
	if rd.err != nil {
		xliveError(c, xlErrBadRequest, "bad SEARCH")
		return
	}
	commID := c.xl.commID
	if title != 0 {
		commID = xliveTitle(title)
	}
	var open []*room
	for _, r := range s.rooms {
		if r.xlive != nil && r.commID == commID && len(r.members) < int(r.max) {
			open = append(open, r)
		}
	}
	sort.Slice(open, func(i, j int) bool { return roomBefore(open[j], open[i]) }) // newest first
	if len(open) > xliveMaxSearch {
		open = open[:xliveMaxSearch]
	}
	var w writer
	w.u16(uint16(len(open)))
	for _, r := range open {
		w.bytes(r.xlive.key[:])
		w.bytes(r.xlive.xnaddr[:])
		w.u8(uint8(len(r.members)))
		w.u8(r.max)
		w.u16(uint16(len(r.xlive.qos)))
		w.bytes(r.xlive.qos)
	}
	c.send(xlSessionList, w.b)
}

// xliveJoin handles JOIN: xnkid(8). It answers JOIN_ACK with the host's XNADDR and pushes PLAYER_JOINED to the host.
func (s *Server) xliveJoin(c *client, p []byte) []push {
	rd := &reader{b: p}
	var key [8]byte
	copy(key[:], rd.take(8))
	if rd.err != nil {
		xliveError(c, xlErrBadRequest, "bad JOIN")
		return nil
	}
	r := s.xliveFind(c.xl.commID, key)
	if r == nil {
		xliveError(c, xlErrNotFound, "no such session")
		return nil
	}
	ack := func() {
		var w writer
		w.bytes(key[:])
		w.bytes(r.xlive.xnaddr[:])
		c.send(xlJoinAck, w.b)
	}
	switch {
	case r.xlive.host == c:
		xliveError(c, xlErrBadRequest, "own session")
		return nil
	case r.memberOf(c) != nil:
		ack() // joined already: the same answer, no second push
		return nil
	case len(r.members) >= int(r.max):
		xliveError(c, xlErrFull, "session full")
		return nil
	}
	if n := s.limitsFor(c.commID).playerRooms; n > 0 && len(c.xl.joined) >= n {
		s.refused(c, "xlive join", "room limit")
		xliveError(c, xlErrLimit, "limit reached")
		return nil
	}
	r.members = append(r.members, &member{id: r.nextMemberID(), c: c})
	c.xl.joined[r.id] = r
	ack()
	var w writer
	w.bytes(key[:])
	w.bytes(c.xl.xnaddr[:])
	w.u32(c.id)
	s.log.Debug("xlive joined", "room", r.id, "client", c.id)
	return []push{{r.xlive.host, xlPlayerJoined, w.b}}
}

// xliveLeave handles LEAVE: xnkid(8). Leaving a session the connection is not in is an ERROR.
func (s *Server) xliveLeave(c *client, p []byte) []push {
	rd := &reader{b: p}
	var key [8]byte
	copy(key[:], rd.take(8))
	if rd.err != nil {
		xliveError(c, xlErrBadRequest, "bad LEAVE")
		return nil
	}
	for _, r := range c.xl.joined {
		if r.xlive.key == key {
			return s.xliveRemoveMember(c, r)
		}
	}
	xliveError(c, xlErrNotFound, "not in that session")
	return nil
}
