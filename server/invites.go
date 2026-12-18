package main

// SEND_INVITE and the INVITE push: the carrier for a title's "invite a friend to my room" message (sceNpBasic
// SendMessageGui, invite type, in the PS3 titles read so far). The server does not look inside what a title puts in an
// invite; it moves it to the named player unchanged, within the limits below.
//
//	SEND_INVITE  req u32 | to online_id [16] | room_id u64 | subject blob | body blob | data blob     -> OK
//	INVITE       from online_id [16] | room_id u64 | subject blob | body blob | data blob              (push 0xAB)
//
// room_id is a room the sender is in, or 0 for an invite to nothing in particular. For an invite-only room it also lets
// the recipient JOIN_ROOM it once, within inviteGrantTTL, without the room code; a public room needs no grant. data is
// the title's own attachment (24 bytes in the titles read so far) and is never changed or looked into.
//
// What a caller can learn from it is no more than from ROOM_MESSAGE: the reply is OK whether or not the named player is
// here, is in the sender's title, has asked for invites, or is the sender. Only the player's own refusals differ: a
// malformed or over-limit request (1), a room the sender is not in (5) and too many invites (6). Nothing in an invite
// is logged except its sizes.

import (
	"strings"
	"time"
)

const (
	msgSendInvite = 0x1D // request: to [16] | room_id u64 | subject blob | body blob | data blob
	msgInvite     = 0xAB // push: from [16] | room_id u64 | subject blob | body blob | data blob

	wantInvite = 1 << 1 // GET_CAPS want bit: send this connection INVITE pushes

	maxInviteSubject = 54   // bytes
	maxInviteBody    = 512  // bytes
	maxInviteData    = 1024 // bytes; the titles read so far send 24 and read back at most 0x400

	inviteGrantTTL  = 10 * time.Minute // how long a recipient may join an invite-only room after an invite
	maxInviteGrants = 32               // open grants per room

	inviteRate   = 10 // SEND_INVITE requests per connection in inviteWindow
	inviteWindow = time.Minute
)

// inviteGrant is what a room remembers about a recipient who was invited: the client's id, not its name, so a player who
// reconnects under the same name is not carried over.
type inviteGrant map[uint32]time.Time

// invited reports whether c holds a grant that has not run out. The caller holds s.mu.
func (r *room) invited(c *client, now time.Time) bool {
	until, ok := r.grants[c.id]
	return ok && now.Before(until)
}

// grant gives c a grant, dropping the ones that ran out first. It reports false when the room already has
// maxInviteGrants open ones and c has none of them.
func (r *room) grant(c *client, now time.Time) bool {
	for id, until := range r.grants {
		if !now.Before(until) {
			delete(r.grants, id)
		}
	}
	if _, ok := r.grants[c.id]; !ok && len(r.grants) >= maxInviteGrants {
		return false
	}
	if r.grants == nil {
		r.grants = inviteGrant{}
	}
	r.grants[c.id] = now.Add(inviteGrantTTL)
	return true
}

// findPlayer returns the registered player of c's title whose online ID is name, compared without regard to case, or nil.
// The caller holds s.mu.
func (s *Server) findPlayer(c *client, name string) *client {
	for _, p := range s.clients {
		if p.commID == c.commID && p.commID != "" && strings.EqualFold(p.onlineID, name) {
			return p
		}
	}
	return nil
}

// sendInvite answers SEND_INVITE.
func (s *Server) sendInvite(c *client, req uint32, rd *reader) (byte, []byte, []push) {
	to, roomID := rd.str(16), rd.u64()
	subject, body, data := rd.blob(), rd.blob(), rd.blob()
	if rd.err != nil || len(subject) > maxInviteSubject || len(body) > maxInviteBody || len(data) > maxInviteData {
		s.refused(c, "send invite", "malformed or over a limit")
		return msgError, errReply(req, errBadRequest), nil
	}
	var r *room
	if roomID != 0 {
		var ok bool
		if r, ok = s.rooms[roomID]; !ok || r.memberOf(c) == nil {
			return msgError, errReply(req, errNotInRoom), nil
		}
	}
	now := time.Now()
	if now.Sub(c.inviteWindow) >= inviteWindow {
		c.inviteWindow, c.inviteCount = now, 0
	}
	if c.inviteCount >= inviteRate {
		s.refused(c, "send invite", "too many invites")
		return msgError, errReply(req, errLimitReached), nil
	}
	c.inviteCount++

	p := s.findPlayer(c, to)
	if p == nil || p == c || !p.wantInvite || p.outputClosed() {
		return msgOK, okReply(req), nil // the same answer as for a player who got it
	}
	if r != nil && r.code != "" && !r.grant(p, now) {
		s.refused(c, "send invite", "room grant limit")
		return msgError, errReply(req, errLimitReached), nil
	}
	s.log.Debug("invite", "client", c.id, "to", p.id, "room", roomID, "subject", len(subject), "body", len(body), "data", len(data))
	w := &writer{}
	w.str(c.onlineID, 16)
	w.u64(roomID)
	w.blob(subject)
	w.blob(body)
	w.blob(data)
	return msgOK, okReply(req), []push{{p, msgInvite, w.b}}
}
