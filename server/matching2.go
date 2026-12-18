package main

// Room calls a Matching2 bridge needs beyond the basic room requests (docs/api.md, "Matching2 calls"):
//
//	SET_MEMBER_DATA     room_id u64 | member_data blob                 -> OK, push MEMBER_DATA to the other members
//	GET_ROOMS_EXTERNAL  count u8 (1-20) | room_id u64 x count          -> ROOMS_EXTERNAL
//	GET_USERS           count u8 (1-20) | online_id [16] x count       -> USERS
//
// None of them shows a caller more than SEARCH_ROOMS and the rooms the caller is in already show: no address, user id or
// room id of anyone else, no member name of a room the caller is not in.

import "strings"

const (
	msgSetMemberData    = 0x1A // request: room_id u64 | member_data blob
	msgGetRoomsExternal = 0x1B // request: count u8 | room_id u64 x count
	msgGetUsers         = 0x1C // request: count u8 | online_id [16] x count
	msgRoomsExternal    = 0x98 // reply to GET_ROOMS_EXTERNAL
	msgUsers            = 0x99 // reply to GET_USERS
	msgMemberData       = 0xAA // push: room_id u64 | member_id u16 | member_data blob

	maxLookup = 20 // ids in one GET_ROOMS_EXTERNAL or GET_USERS
)

// ownerName is the online ID of r's owner, "" if the owner is somehow not a member.
func ownerName(r *room) string {
	for _, m := range r.members {
		if m.id == r.owner {
			return m.c.onlineID
		}
	}
	return ""
}

// visibleTo reports whether c may see room r by its id: the same title, not an xlive session, and either c is a member or
// the room is public and has c's compatibility key (the rules SEARCH_ROOMS applies). Unlike a search, a full room is
// visible: asking for a room by id does not list rooms. The caller holds s.mu.
func (r *room) visibleTo(c *client) bool {
	if r.commID != c.commID || r.xlive != nil {
		return false
	}
	return r.memberOf(c) != nil || r.code == "" && r.compatKey == c.compatKey
}

// SET_MEMBER_DATA: room_id u64 | member_data blob. Replaces the caller's own member data in that room. The size rules are
// those of the blob at join and of SET_ROOM_DATA: over maxRoomBlob is bad request (1); a blob that would make the room's
// ROOM_JOINED reply larger than one packet is error 6 and changes nothing. The other members get MEMBER_DATA.
func (s *Server) setMemberData(c *client, req uint32, rd *reader) (byte, []byte, []push) {
	r, ok := s.rooms[rd.u64()]
	data := rd.blob()
	if tooBig(data) {
		s.refused(c, "set member data", "blob over limit")
	}
	if rd.err != nil || tooBig(data) {
		return msgError, errReply(req, errBadRequest), nil
	}
	var me *member
	if ok {
		me = r.memberOf(c)
	}
	switch {
	case me == nil:
		return msgError, errReply(req, errNotInRoom), nil
	case joinedSize(r, -1)-len(me.data)+len(data) > maxPayload:
		s.log.Debug("set member data refused: room state would not fit one reply", "room", r.id, "online_id", c.onlineID)
		return msgError, errReply(req, errLimitReached), nil
	}
	me.data = data
	w := &writer{}
	w.u64(r.id)
	w.u16(me.id)
	w.blob(data)
	var out []push
	for _, m := range r.members {
		if m != me {
			out = append(out, push{m.c, msgMemberData, w.b})
		}
	}
	return msgOK, okReply(req), out
}

// getRoomsExternal answers GET_ROOMS_EXTERNAL: for each requested id, in order, room_id u64 | found u8 and, when found,
// the fields of a ROOM_LIST entry after the id. An unknown id, another title's room, and a room the caller could not see
// (invite-only without membership, another compatibility key) are all found = 0. The reply must fit one packet; if the
// external blobs asked for together would not, the answer is error 6 and the caller asks for fewer rooms (one room
// always fits).
func (s *Server) getRoomsExternal(c *client, req uint32, rd *reader) (byte, []byte) {
	n := int(rd.u8())
	ids := make([]uint64, 0, maxLookup)
	for i := 0; i < n && i < maxLookup && rd.err == nil; i++ {
		ids = append(ids, rd.u64())
	}
	if rd.err != nil || n == 0 || n > maxLookup {
		return msgError, errReply(req, errBadRequest)
	}
	w := &writer{}
	w.u32(req)
	w.u8(uint8(n))
	for _, id := range ids {
		w.u64(id)
		r, ok := s.rooms[id]
		if !ok || !r.visibleTo(c) {
			w.u8(0)
			continue
		}
		w.u8(1)
		w.str(ownerName(r), 16)
		w.u8(uint8(len(r.members)))
		w.u8(r.max)
		w.u32(r.flags)
		w.blob(r.external)
	}
	if len(w.b) > maxPayload {
		s.log.Debug("get rooms external refused: reply would not fit one packet", "online_id", c.onlineID, "size", len(w.b))
		return msgError, errReply(req, errLimitReached)
	}
	return msgRoomsExternal, w.b
}

// getUsers answers GET_USERS: for each requested online ID, in order, the ID as asked, online u8 and in_room_count u8.
//
// There is no "findable" opt-in, so what a player shows is what SEARCH_ROOMS and the caller's own rooms show already. The
// rooms that count for a player are those in the caller's title that the caller is a member of and the player is too, and
// those the player owns that SEARCH_ROOMS would list to the caller (public, not full, the caller's compatibility key, not an
// xlive session). in_room_count is how many (255 at most); online is 1 when it is not 0. A player of another title, or one
// not in such a room, is offline with a count of 0; so is a name nobody uses. Names are compared without regard to case,
// as HELLO does.
func (s *Server) getUsers(c *client, req uint32, rd *reader) (byte, []byte) {
	n := int(rd.u8())
	names := make([]string, 0, maxLookup)
	for i := 0; i < n && i < maxLookup && rd.err == nil; i++ {
		names = append(names, rd.str(16))
	}
	if rd.err != nil || n == 0 || n > maxLookup {
		return msgError, errReply(req, errBadRequest)
	}
	// An optional last byte, exactly one after the names (capUsersRoom): bit 0 asks for each player's room id.
	withRoom := len(rd.b) == 1 && rd.b[0]&1 != 0
	want := make(map[string]int, len(names))
	roomOf := make(map[string]uint64, len(names)) // the lowest id of the rooms that count, for withRoom
	for _, name := range names {
		want[strings.ToLower(name)] = 0
	}
	for _, r := range s.rooms {
		if r.commID != c.commID || r.xlive != nil {
			continue
		}
		shared := r.memberOf(c) != nil
		listed := len(r.members) < int(r.max) && r.code == "" && r.compatKey == c.compatKey
		if !shared && !listed {
			continue
		}
		for _, m := range r.members {
			if !shared && m.id != r.owner {
				continue
			}
			key := strings.ToLower(m.c.onlineID)
			if k, ok := want[key]; ok {
				if k < 255 {
					want[key] = k + 1
				}
				if id := roomOf[key]; id == 0 || r.id < id {
					roomOf[key] = r.id
				}
			}
		}
	}
	w := &writer{}
	w.u32(req)
	for _, name := range names {
		k := want[strings.ToLower(name)]
		w.str(name, 16)
		if k > 0 {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.u8(uint8(k))
		if withRoom {
			w.u64(roomOf[strings.ToLower(name)]) // 0 when no room counts
		}
	}
	return msgUsers, w.b
}
