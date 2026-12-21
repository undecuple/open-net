package client

// One method per request this package implements (docs/api.md).

import (
	"context"
	"fmt"
	"time"
)

// Hello sends HELLO, which must be the first request on a connection.
func (c *Conn) Hello(ctx context.Context, h Hello) (HelloAck, error) {
	const op = "hello"
	if err := h.validate(); err != nil {
		return HelloAck{}, fmt.Errorf("%s: %w", op, err)
	}
	d, err := c.call(ctx, op, typeHello, typeHelloAck, h.encode)
	if err != nil {
		return HelloAck{}, err
	}
	return finish(op, d, decodeHelloAck(d))
}

// Caps sends GET_CAPS with the want bits (WantNotice, WantInvite, both or 0) and returns the server's capabilities. A server
// from before GET_CAPS answers ErrBadRequest; one from before the want field ignores it. A notice that is current when
// the client asks arrives before the reply, so LastNotice already has it when Caps returns.
func (c *Conn) Caps(ctx context.Context, want uint32) (Caps, error) {
	const op = "get caps"
	d, err := c.call(ctx, op, typeGetCaps, typeCaps, func(e *encoder) { e.u32(want) })
	if err != nil {
		return Caps{}, err
	}
	return finish(op, d, decodeCaps(d))
}

// AuthReply is the OK reply to AUTH.
type AuthReply struct {
	// Token is the UDP token the server issued when it accepted the pass under -require-pass connect. It is only
	// meaningful when HasToken is true; otherwise keep the HELLO token.
	Token    uint32
	HasToken bool
}

// Auth sends AUTH (version 1) with a sign-in pass, which must follow HELLO. The pass is an opaque blob of 1 to 2048
// bytes that the caller got from a login service: Auth does not parse or check it, never logs it, and keeps no copy
// (nothing in the returned error or reply holds it). A second Auth on the same connection is a refresh. A refused
// pass is a *ServerError with code ErrPass; a taken name under -require-pass connect is ErrNameTaken; a server with
// no pass settings, or one from before AUTH, answers ErrBadRequest (that is not proof of anything, see docs/api.md).
func (c *Conn) Auth(ctx context.Context, pass []byte) (AuthReply, error) {
	const op = "auth"
	if len(pass) == 0 || len(pass) > maxPass {
		return AuthReply{}, fmt.Errorf("%s: pass of %d bytes: want 1-%d", op, len(pass), maxPass)
	}
	d, err := c.call(ctx, op, typeAuth, typeOK, func(e *encoder) {
		e.u8(1)
		e.blob(pass)
	})
	if err != nil {
		return AuthReply{}, err
	}
	return decodeAuthReply(d), nil
}

// Heartbeat sends HEARTBEAT, which keeps the connection alive and has no reply. After ReportRTT(true), and once a
// call has been timed, it carries the round trip in milliseconds or 0xFFFF when all samples have expired.
func (c *Conn) Heartbeat(ctx context.Context) error {
	var body func(*encoder)
	if c.reportRTT.Load() {
		if ms, ok := c.rtt.report(); ok {
			body = func(e *encoder) { e.u16(ms) }
		}
	}
	if err := c.send(ctx, typeHeartbeat, c.nextReq.Add(1), body); err != nil {
		return fmt.Errorf("heartbeat: %w", err)
	}
	return nil
}

// KeepAlive sends a HEARTBEAT every interval (HeartbeatEvery if 0) until ctx
// ends or the connection does. It returns why it stopped.
func (c *Conn) KeepAlive(ctx context.Context, every time.Duration) error {
	if every <= 0 {
		every = HeartbeatEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return c.endErr()
		case <-t.C:
			if err := c.Heartbeat(ctx); err != nil {
				return err
			}
		}
	}
}

// CreateRoom creates a room of this player's title; the caller becomes its owner.
func (c *Conn) CreateRoom(ctx context.Context, r CreateRoom) (Room, error) {
	const op = "create room"
	if err := r.validate(); err != nil {
		return Room{}, fmt.Errorf("%s: %w", op, err)
	}
	d, err := c.call(ctx, op, typeCreateRoom, typeRoomJoined, r.encode)
	if err != nil {
		return Room{}, err
	}
	return finish(op, d, decodeRoom(d))
}

// SearchRooms lists the open rooms of this player's title, oldest first, from offset start.
func (c *Conn) SearchRooms(ctx context.Context, start, max uint16) (RoomList, error) {
	const op = "search rooms"
	d, err := c.call(ctx, op, typeSearchRooms, typeRoomList, func(e *encoder) {
		e.u16(start)
		e.u16(max)
	})
	if err != nil {
		return RoomList{}, err
	}
	return finish(op, d, decodeRoomList(d))
}

// SearchRoomsFlags is SearchRooms with a filter on the rooms' flags: only rooms whose flags AND mask equal value are listed,
// and start, max and the list's total count those rooms. The server does not know what a flag means; a title picks the bits.
// A value with a bit outside the mask matches nothing and is refused here. A server without CapSearchFilter ignores the
// filter and lists every room, so check Caps first, or filter the answer too.
func (c *Conn) SearchRoomsFlags(ctx context.Context, start, max uint16, mask, value uint32) (RoomList, error) {
	const op = "search rooms"
	if value&^mask != 0 {
		return RoomList{}, fmt.Errorf("%s: value %#x has bits outside mask %#x", op, value, mask)
	}
	d, err := c.call(ctx, op, typeSearchRooms, typeRoomList, func(e *encoder) {
		e.u16(start)
		e.u16(max)
		e.u32(mask)
		e.u32(value)
	})
	if err != nil {
		return RoomList{}, err
	}
	return finish(op, d, decodeRoomList(d))
}

// JoinRoom joins a room by id with this player's member data.
func (c *Conn) JoinRoom(ctx context.Context, room uint64, memberData []byte) (Room, error) {
	op := fmt.Sprintf("join room %d", room)
	if err := blobsFit(memberData); err != nil {
		return Room{}, fmt.Errorf("%s: %w", op, err)
	}
	d, err := c.call(ctx, op, typeJoinRoom, typeRoomJoined, func(e *encoder) {
		e.u64(room)
		e.blob(memberData)
	})
	if err != nil {
		return Room{}, err
	}
	return finish(op, d, decodeRoom(d))
}

// LeaveRoom leaves a room.
func (c *Conn) LeaveRoom(ctx context.Context, room uint64) error {
	op := fmt.Sprintf("leave room %d", room)
	_, err := c.call(ctx, op, typeLeaveRoom, typeOK, func(e *encoder) { e.u64(room) })
	return err
}

// SendInvite sends an invitation to the player named To. The server answers OK whether or not that player is here, is in
// this player's title or asked for invites (WantInvite), so a nil error does not mean the invite arrived. Room is 0 or a room
// this player is in; for an invite-only room the player may then join it once without the code. A server from before invites
// answers ErrBadRequest: check CapInvites in Caps first. A room this player is not in is ErrNotInRoom. At most 10
// invites a minute per connection: more gets ErrLimitReached.
func (c *Conn) SendInvite(ctx context.Context, inv OutInvite) error {
	const op = "send invite"
	if err := inv.validate(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	_, err := c.call(ctx, op, typeSendInvite, typeOK, inv.encode)
	return err
}

// RecordScore submits a score and returns the player's rank on the board
// afterwards. Check CapScoreLatest before using orders 2 or 3. Older servers treat both as order 0.
func (c *Conn) RecordScore(ctx context.Context, s Score) (uint32, error) {
	op := fmt.Sprintf("record score on board %d", s.Board)
	if len(s.Comment) > MaxScoreComment {
		return 0, fmt.Errorf("%s: comment of %d bytes is over %d", op, len(s.Comment), MaxScoreComment)
	}
	d, err := c.call(ctx, op, typeRecordScore, typeScoreRecorded, s.encode)
	if err != nil {
		return 0, err
	}
	rank := d.u32()
	if d.err == nil && rank == 0 {
		d.err = fmt.Errorf("recorded rank is zero")
	}
	return finish(op, d, rank)
}

// Ranking reads count rows (at most 100) of a board from rank start (1-based).
func (c *Conn) Ranking(ctx context.Context, board, start uint32, count uint16) (Ranking, error) {
	op := fmt.Sprintf("get ranking of board %d", board)
	if start == 0 || count > MaxRankingRows {
		return Ranking{}, fmt.Errorf("%s: want start >= 1 and count <= %d", op, MaxRankingRows)
	}
	d, err := c.call(ctx, op, typeGetRanking, typeRanking, func(e *encoder) {
		e.u32(board)
		e.u32(start)
		e.u16(count)
	})
	if err != nil {
		return Ranking{}, err
	}
	return finish(op, d, decodeRanking(d))
}

// RankingByID reads one row per online ID (at most 100), in the order given.
func (c *Conn) RankingByID(ctx context.Context, board uint32, ids []string) (Ranking, error) {
	op := fmt.Sprintf("get ranking by id of board %d", board)
	if len(ids) > MaxRankingRows {
		return Ranking{}, fmt.Errorf("%s: %d ids, at most %d", op, len(ids), MaxRankingRows)
	}
	for _, id := range ids {
		if len(id) > onlineIDLen {
			return Ranking{}, fmt.Errorf("%s: online id %q is over %d bytes", op, id, onlineIDLen)
		}
	}
	d, err := c.call(ctx, op, typeGetRankingID, typeRanking, func(e *encoder) {
		e.u32(board)
		e.u16(uint16(len(ids)))
		for _, id := range ids {
			e.str(id, onlineIDLen)
		}
	})
	if err != nil {
		return Ranking{}, err
	}
	return finish(op, d, decodeRanking(d))
}

// PeerAuth sends PEER_AUTH, which asks for peer keys: while this connection and another are in one room, each gets a
// PEER_KEY push (a RawPush of type 0xA8) with the same new key about the other. Check CapPeerKeys, or HELLO_ACK flag
// bit 2. Sending it twice changes nothing.
func (c *Conn) PeerAuth(ctx context.Context) error {
	_, err := c.call(ctx, "peer auth", typePeerAuth, typeOK, nil)
	return err
}

// SetCompatKey sets this connection's compatibility key, which keeps players with different builds or mods apart: rooms
// carry their creator's key, SearchRooms lists only rooms with this key, and JoinRoom and JoinByCode answer ErrIncompatible for
// another. The key is 1 to 64 bytes from 0x21 to 0x7E, set once, before this player is in any room; the same key again is
// fine, a different one is ErrBadRequest. Check CapCompatKey: a server from before it answers ErrBadRequest and does not filter.
func (c *Conn) SetCompatKey(ctx context.Context, key string) error {
	const op = "set compat key"
	if err := checkCompatKey(key); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	_, err := c.call(ctx, op, typeSetCompatKey, typeOK, func(e *encoder) { e.blob([]byte(key)) })
	return err
}

// SetRoomData replaces a part of a room (RoomExternal, RoomInternal or RoomFlags, whose data is 4 bytes). Only the owner may:
// ErrNotOwner otherwise, ErrNotInRoom for a room this player is not in. The other members get a ROOM_DATA push (a RawPush of
// type 0xA3). ErrLimitReached when the room's ROOM_JOINED reply would no longer fit.
func (c *Conn) SetRoomData(ctx context.Context, room uint64, which RoomDataKind, data []byte) error {
	op := fmt.Sprintf("set room data of room %d", room)
	switch {
	case which > RoomFlags:
		return fmt.Errorf("%s: part %d: want 0 (external), 1 (internal) or 2 (flags)", op, which)
	case which == RoomFlags && len(data) != 4:
		return fmt.Errorf("%s: flags of %d bytes: want 4", op, len(data))
	}
	if err := blobsFit(data); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	_, err := c.call(ctx, op, typeSetRoomData, typeOK, func(e *encoder) {
		e.u64(room)
		e.u8(uint8(which))
		e.blob(data)
	})
	return err
}

// SetRoomFlags is SetRoomData of the room's flags.
func (c *Conn) SetRoomFlags(ctx context.Context, room uint64, flags uint32) error {
	var e encoder
	e.u32(flags)
	return c.SetRoomData(ctx, room, RoomFlags, e.b)
}

// RoomMessage sends data to every other member of a room (to 0) or to one member, by member id. A member id that is not
// in the room still gets a nil error and nothing is delivered. Recipients get a ROOM_MSG push (a RawPush of type 0xA4).
func (c *Conn) RoomMessage(ctx context.Context, room uint64, to uint16, data []byte) error {
	op := fmt.Sprintf("room message to room %d", room)
	if err := blobsFit(data); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	_, err := c.call(ctx, op, typeRoomMessage, typeOK, func(e *encoder) {
		e.u64(room)
		e.u16(to)
		e.blob(data)
	})
	return err
}

// KickMember removes a member from a room: owner only (ErrNotOwner), and not the owner itself or a member that is not there
// (ErrNotFound). The member gets a KICKED push (a RawPush of type 0xA5) and the others a MemberLeft.
func (c *Conn) KickMember(ctx context.Context, room uint64, member uint16) error {
	op := fmt.Sprintf("kick member %d of room %d", member, room)
	_, err := c.call(ctx, op, typeKickMember, typeOK, func(e *encoder) {
		e.u64(room)
		e.u16(member)
	})
	return err
}

// SetRoomAccess makes a room invite-only (true) or public (false) and returns the new access: owner only. An invite-only room
// has a code and is left out of SearchRooms; asking again returns the same code. Nobody else is told.
func (c *Conn) SetRoomAccess(ctx context.Context, room uint64, inviteOnly bool) (RoomAccess, error) {
	op := fmt.Sprintf("set access of room %d", room)
	d, err := c.call(ctx, op, typeSetRoomAccess, typeRoomAccess, func(e *encoder) {
		e.u64(room)
		if inviteOnly {
			e.u8(1)
		} else {
			e.u8(0)
		}
	})
	if err != nil {
		return RoomAccess{}, err
	}
	return finish(op, d, decodeRoomAccess(d))
}

// GetRoomAccess returns a room's access and, when it is invite-only, its code. Any member may ask.
func (c *Conn) GetRoomAccess(ctx context.Context, room uint64) (RoomAccess, error) {
	op := fmt.Sprintf("get access of room %d", room)
	d, err := c.call(ctx, op, typeGetRoomAccess, typeRoomAccess, func(e *encoder) { e.u64(room) })
	if err != nil {
		return RoomAccess{}, err
	}
	return finish(op, d, decodeRoomAccess(d))
}

// JoinByCode joins an invite-only room by its code, in either case (see NormalizeRoomCode). A code that is not 8 symbols is
// refused here and never sent, because the server counts every wrong code against the connection and closes it after 5. An
// unknown code is ErrNotFound, another compatibility key ErrIncompatible, a full room ErrRoomFull.
func (c *Conn) JoinByCode(ctx context.Context, code string, memberData []byte) (Room, error) {
	const op = "join by code"
	norm, ok := NormalizeRoomCode(code)
	if !ok || len(norm) != codeLen {
		return Room{}, fmt.Errorf("%s: want a code of %d symbols from %s", op, codeLen, roomCodeAlphabet)
	}
	if err := blobsFit(memberData); err != nil {
		return Room{}, fmt.Errorf("%s: %w", op, err)
	}
	d, err := c.call(ctx, op, typeJoinByCode, typeRoomJoined, func(e *encoder) {
		e.b = append(e.b, norm...)
		e.blob(memberData)
	})
	if err != nil {
		return Room{}, err
	}
	return finish(op, d, decodeRoom(d))
}

// SetMemberData replaces this player's own data in a room. The other members get a MEMBER_DATA push (a RawPush of type
// 0xAA); this player does not. Check CapMatching2. ErrNotInRoom, or ErrLimitReached when the room's ROOM_JOINED reply would no longer fit.
func (c *Conn) SetMemberData(ctx context.Context, room uint64, data []byte) error {
	op := fmt.Sprintf("set member data in room %d", room)
	if err := blobsFit(data); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	_, err := c.call(ctx, op, typeSetMemberData, typeOK, func(e *encoder) {
		e.u64(room)
		e.blob(data)
	})
	return err
}

// RoomsExternal looks up 1 to 20 rooms by id and returns what a searcher sees of each, in the order asked. A room that does
// not exist, belongs to another title, or is private and not this player's is Found false, never an error. A full room is
// found. Check CapMatching2.
func (c *Conn) RoomsExternal(ctx context.Context, ids []uint64) ([]ExternalResult, error) {
	const op = "get rooms external"
	if len(ids) == 0 || len(ids) > maxLookups {
		return nil, fmt.Errorf("%s: %d room ids: want 1-%d", op, len(ids), maxLookups)
	}
	d, err := c.call(ctx, op, typeGetRoomsExternal, typeRoomsExternal, func(e *encoder) {
		e.u8(uint8(len(ids)))
		for _, id := range ids {
			e.u64(id)
		}
	})
	if err != nil {
		return nil, err
	}
	return finish(op, d, decodeExternal(d, ids))
}

// Users asks whether 1 to 20 players can be found: for each name, whether this player shares a room with it or could see a
// room it owns in SearchRooms, and in how many rooms. Names are not case sensitive. Players of another title and names nobody
// uses are Online false. Check CapMatching2.
func (c *Conn) Users(ctx context.Context, names []string) ([]User, error) {
	return c.users(ctx, names, false)
}

// UsersRoom is Users that also fills User.Room with the lowest id of the rooms that count, so a friends list can JoinRoom it.
// A server without CapUsersRoom ignores the request for rooms: every Room is then 0.
func (c *Conn) UsersRoom(ctx context.Context, names []string) ([]User, error) {
	return c.users(ctx, names, true)
}

func (c *Conn) users(ctx context.Context, names []string, rooms bool) ([]User, error) {
	const op = "get users"
	if err := checkNames(names); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	d, err := c.call(ctx, op, typeGetUsers, typeUsers, func(e *encoder) {
		e.u8(uint8(len(names)))
		for _, n := range names {
			e.str(n, onlineIDLen)
		}
		if rooms {
			e.u8(1)
		}
	})
	if err != nil {
		return nil, err
	}
	return finish(op, d, decodeUsers(d, names, rooms))
}
