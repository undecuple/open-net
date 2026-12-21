package client

// Typed messages and their payload layouts (docs/api.md). Request encoders
// write the fields after the u32 request id; reply decoders start after it.

import (
	"fmt"
	"maps"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Hello is the HELLO request: who this player is and where it takes peer traffic.
type Hello struct {
	CommID   string // the title's NP communication ID, e.g. NPWR00860_00; 1-12 bytes
	OnlineID string // the player's name; 1-16 bytes
	P2PPort  uint16 // UDP port the title receives peer traffic on, or 0
}

func (h Hello) validate() error {
	switch {
	case h.CommID == "" || len(h.CommID) > commIDLen:
		return fmt.Errorf("comm id %q: want 1-%d bytes", h.CommID, commIDLen)
	case h.OnlineID == "" || len(h.OnlineID) > onlineIDLen:
		return fmt.Errorf("online id %q: want 1-%d bytes", h.OnlineID, onlineIDLen)
	}
	return nil
}

func (h Hello) encode(e *encoder) {
	e.str(h.CommID, commIDLen)
	e.str(h.OnlineID, onlineIDLen)
	e.u16(h.P2PPort)
}

// HELLO_ACK flag bits.
const (
	FlagRelay     = 1 << 0 // the server relays traffic (-relay)
	FlagRoomCodes = 1 << 1 // the server has invite-only rooms
	FlagPass      = 1 << 3 // the server wants AUTH before it treats this connection as a player (a hint only)
)

// HelloAck is the server's answer to HELLO.
type HelloAck struct {
	UserID   uint32
	PublicIP netip.Addr // the address the server sees this connection come from
	Token    uint32     // carried by UDP probes
	Flags    uint8
}

// Relay reports whether the server carries traffic for players who cannot reach each other.
func (a HelloAck) Relay() bool { return a.Flags&FlagRelay != 0 }

// RoomCodes reports whether the server has invite-only rooms.
func (a HelloAck) RoomCodes() bool { return a.Flags&FlagRoomCodes != 0 }

// PassRequired reports HELLO_ACK flag bit 3: the server wants a pass to connect (-require-pass connect). It is a hint
// from the server, not proof: a forged or older server can leave it clear or set it. See docs/api.md, Sign-in passes.
func (a HelloAck) PassRequired() bool { return a.Flags&FlagPass != 0 }

func decodeHelloAck(d *decoder) HelloAck {
	return HelloAck{UserID: d.u32(), PublicIP: netip.AddrFrom4(d.ip()), Token: d.u32(), Flags: d.u8()}
}

// decodeAuthReply reads the token only if exactly 4 bytes are there (a reply to AUTH outside connect mode has none).
func decodeAuthReply(d *decoder) AuthReply {
	if len(d.b) == 4 {
		return AuthReply{Token: d.u32(), HasToken: true}
	}
	return AuthReply{}
}

// Member is one room member entry. Addr is where this client should send the member's P2P traffic.
type Member struct {
	ID       uint16
	UserID   uint32
	OnlineID string
	Addr     netip.AddrPort
	Owner    bool
	Data     []byte
}

func decodeMember(d *decoder) Member {
	m := Member{ID: d.u16(), UserID: d.u32(), OnlineID: d.str(onlineIDLen)}
	ip, port := d.ip(), d.u16()
	m.Addr = netip.AddrPortFrom(netip.AddrFrom4(ip), port)
	m.Owner = d.u8() == 1
	m.Data = d.blob()
	return m
}

// CreateRoom is the CREATE_ROOM request.
type CreateRoom struct {
	Max        uint8  // member slots, at least 1
	Flags      uint32 // opaque to the server, shown to searchers
	External   []byte // shown to searchers
	Internal   []byte // shown to members only
	MemberData []byte // this player's own member data
}

func (r CreateRoom) validate() error {
	if r.Max == 0 {
		return fmt.Errorf("max members is 0")
	}
	return blobsFit(r.External, r.Internal, r.MemberData)
}

func (r CreateRoom) encode(e *encoder) {
	e.u8(r.Max)
	e.u32(r.Flags)
	e.blob(r.External)
	e.blob(r.Internal)
	e.blob(r.MemberData)
}

func blobsFit(blobs ...[]byte) error {
	for _, b := range blobs {
		if len(b) > maxRoomBlob {
			return fmt.Errorf("room data of %d bytes is over %d", len(b), maxRoomBlob)
		}
	}
	return nil
}

// Room is the ROOM_JOINED reply: the room as this client sees it after creating or joining.
type Room struct {
	ID       uint64
	MyMember uint16
	Owner    uint16
	Max      uint8
	Flags    uint32
	External []byte
	Internal []byte
	Members  []Member
	Routes   map[uint32]Route // by user id, from ROUTE pushes (only with -relay); see Apply
}

func decodeRoom(d *decoder) Room {
	r := Room{ID: d.u64(), MyMember: d.u16(), Owner: d.u16(), Max: d.u8(), Flags: d.u32()}
	r.External, r.Internal = d.blob(), d.blob()
	n := int(d.u8())
	for i := 0; i < n && d.err == nil; i++ {
		r.Members = append(r.Members, decodeMember(d))
	}
	return r
}

// RoomList is the ROOM_LIST reply to SEARCH_ROOMS.
type RoomList struct {
	Total int // open rooms of this title, all pages
	Rooms []RoomInfo
}

// RoomInfo is one ROOM_LIST entry.
type RoomInfo struct {
	ID       uint64
	Owner    string // the owner's online ID
	Cur, Max uint8
	Flags    uint32
	External []byte
}

func decodeRoomList(d *decoder) RoomList {
	l := RoomList{Total: int(d.u16())}
	n := int(d.u16())
	for i := 0; i < n && d.err == nil; i++ {
		ri := RoomInfo{ID: d.u64(), Owner: d.str(onlineIDLen), Cur: d.u8(), Max: d.u8(), Flags: d.u32()}
		ri.External = d.blob()
		l.Rooms = append(l.Rooms, ri)
	}
	return l
}

// Score order: which way a board ranks. The first RECORD_SCORE on a board sets it.
type Order uint8

const (
	HigherIsBetter Order = 0
	LowerIsBetter  Order = 1
	// The same two directions with each player's latest score kept, not the best (GET_CAPS CapScoreLatest).
	HigherIsBetterLatest Order = 2
	LowerIsBetterLatest  Order = 3
)

// Score is the RECORD_SCORE request.
type Score struct {
	Board   uint32
	Order   Order
	Value   int64
	Comment []byte // at most 64 bytes
}

func (s Score) encode(e *encoder) {
	e.u32(s.Board)
	e.u8(uint8(s.Order))
	e.u64(uint64(s.Value))
	e.blob(s.Comment)
}

// Ranking is the RANKING reply.
type Ranking struct {
	Total int // players on the board
	Rows  []RankRow
}

// RankRow is one RANKING entry. Rank 0 means the player has no score (GET_RANKING_BY_ID only).
type RankRow struct {
	Rank     uint32
	OnlineID string
	Score    int64
	Comment  []byte
	Recorded int64 // unix seconds
}

func decodeRanking(d *decoder) Ranking {
	k := Ranking{Total: int(d.u32())}
	n := int(d.u16())
	for i := 0; i < n && d.err == nil; i++ {
		row := RankRow{Rank: d.u32(), OnlineID: d.str(onlineIDLen), Score: int64(d.u64())}
		row.Comment = d.blob()
		row.Recorded = int64(d.u64())
		k.Rows = append(k.Rows, row)
	}
	return k
}

// CAPS bits this package names (docs/api.md, Capabilities); ignore the others.
const (
	CapPeerKeys     = 1 << 3  // PEER_AUTH, and PEER_KEY pushes to a client that sent it (PeerAuth)
	CapRelay        = 1 << 5  // the server relays streams and datagrams for this player
	CapCompatKey    = 1 << 8  // SET_COMPAT_KEY, and rooms matched by key (SetCompatKey)
	CapNotice       = 1 << 9  // the server sends NOTICE pushes to a client that asks with WantNotice
	CapMatching2    = 1 << 10 // SET_MEMBER_DATA, GET_ROOMS_EXTERNAL and GET_USERS (SetMemberData, RoomsExternal, Users)
	CapInvites      = 1 << 11 // SEND_INVITE, and INVITE pushes to a client that asks with WantInvite
	CapSearchFilter = 1 << 12 // SEARCH_ROOMS takes a flags mask and value (SearchRoomsFlags)
	CapScoreLatest  = 1 << 13 // RECORD_SCORE orders 2 and 3: the latest score stands
	CapUsersRoom    = 1 << 14 // GET_USERS can also return each player's room id (UsersRoom)
)

// GET_CAPS want bits: the optional pushes this client can read.
const (
	WantNotice = 1 << 0
	WantInvite = 1 << 1 // INVITE pushes (see Invite)
)

// Caps is the CAPS reply to GET_CAPS.
type Caps struct {
	Bits    uint32
	Version string // the server's version text
}

func decodeCaps(d *decoder) Caps {
	bits := d.u32()
	return Caps{Bits: bits, Version: string(d.blob())}
}

// Push is a server-initiated event. It is one of *MemberJoined, *MemberLeft,
// *Route, *Notice, *Invite, or *RawPush for the push types this package does not decode.
type Push interface{ push() }

// MemberJoined (0xA1): a member joined a room this client is in.
type MemberJoined struct {
	Room   uint64
	Member Member
}

// MemberLeft (0xA2): a member left; Owner is the owner after the leave.
type MemberLeft struct {
	Room   uint64
	Member uint16
	Owner  uint16
}

// Route (0xA7, only with -relay): how to reach a member. Bit 0 of Flags set
// means streams to that player go through the relay.
type Route struct {
	Room   uint64
	UserID uint32
	Flags  uint8
}

// StreamRelay reports whether streams to the member go through the relay.
func (r Route) StreamRelay() bool { return r.Flags&1 != 0 }

// Notice (0xA9, only after GET_CAPS with WantNotice) is a short text from the server's operator, such as a warning
// before a restart.
type Notice struct {
	Text    string    // printable text, at most 200 bytes; anything else the server sent is replaced (see cleanNotice)
	Seconds uint32    // seconds until the server expects to stop, counted from Arrived; 0 when no time was given
	Arrived time.Time // when this client read it
}

// StopsAt is when the server expects to stop, or the zero time when the notice gave no time.
func (n Notice) StopsAt() time.Time {
	if n.Seconds == 0 {
		return time.Time{}
	}
	return n.Arrived.Add(time.Duration(n.Seconds) * time.Second)
}

// cleanNotice keeps a notice to what the server promises even if it sends more: valid UTF-8 with printable
// characters only (anything else becomes U+FFFD), at most maxNotice bytes.
func cleanNotice(b []byte) string {
	s := strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return utf8.RuneError
		}
		return r
	}, strings.ToValidUTF8(string(b), string(utf8.RuneError)))
	for len(s) > maxNotice {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// Invite (0xAB, only after GET_CAPS with WantInvite) is another player's invitation, carried by the server unchanged. The
// subject, body and data are the title's own bytes (a title usually puts text in the first two and its own record in
// Data); this package does not read or clean them, so check them before showing them.
type Invite struct {
	From    string // the sender's online ID
	Room    uint64 // the room the sender named, or 0. For an invite-only room the server lets this client JOIN_ROOM it once, without the code
	Subject []byte // at most 54 bytes
	Body    []byte // at most 512 bytes
	Data    []byte // at most 1024 bytes
}

// OutInvite is what SendInvite sends.
type OutInvite struct {
	To      string // the recipient's online ID, 1 to 16 bytes
	Room    uint64 // 0, or a room the sender is in
	Subject []byte // at most 54 bytes
	Body    []byte // at most 512 bytes
	Data    []byte // at most 1024 bytes
}

func (i OutInvite) validate() error {
	switch {
	case i.To == "" || len(i.To) > onlineIDLen:
		return fmt.Errorf("recipient of %d bytes: want 1-%d", len(i.To), onlineIDLen)
	case len(i.Subject) > maxInviteSubject:
		return fmt.Errorf("subject of %d bytes is over %d", len(i.Subject), maxInviteSubject)
	case len(i.Body) > maxInviteBody:
		return fmt.Errorf("body of %d bytes is over %d", len(i.Body), maxInviteBody)
	case len(i.Data) > maxInviteData:
		return fmt.Errorf("data of %d bytes is over %d", len(i.Data), maxInviteData)
	}
	return nil
}

func (i OutInvite) encode(e *encoder) {
	e.str(i.To, onlineIDLen)
	e.u64(i.Room)
	e.blob(i.Subject)
	e.blob(i.Body)
	e.blob(i.Data)
}

// RawPush is a push this package does not decode (ROOM_DATA, ROOM_MSG, KICKED, STREAM_OFFER).
type RawPush struct {
	Type    byte
	Payload []byte
}

func (*MemberJoined) push() {}
func (*MemberLeft) push()   {}
func (*Route) push()        {}
func (*Notice) push()       {}
func (*Invite) push()       {}
func (*RawPush) push()      {}

func decodePush(t byte, p []byte) (Push, error) {
	d := &decoder{b: p}
	var out Push
	switch t {
	case typeMemberJoined:
		out = &MemberJoined{Room: d.u64(), Member: decodeMember(d)}
	case typeMemberLeft:
		out = &MemberLeft{Room: d.u64(), Member: d.u16(), Owner: d.u16()}
	case typeRoute:
		out = &Route{Room: d.u64(), UserID: d.u32(), Flags: d.u8()}
	case typeNotice:
		seconds := d.u32()
		out = &Notice{Seconds: seconds, Text: cleanNotice(d.blob()), Arrived: time.Now()}
	case typeInvite:
		out = &Invite{From: d.str(onlineIDLen), Room: d.u64(), Subject: d.blob(), Body: d.blob(), Data: d.blob()}
	default:
		return &RawPush{Type: t, Payload: append([]byte(nil), p...)}, nil
	}
	if d.err != nil {
		return nil, fmt.Errorf("push type 0x%02X: %w", t, d.err)
	}
	return out, nil
}

// Apply updates r with a push about it: a member joining or leaving, or a
// route. It reports whether the push was about r (a join into a room that already lists 255 members, the most a
// ROOM_JOINED reply can carry, is refused and reports false). It never writes into a member list that r held before: a copy of the
// room, or a slice of Members read earlier, keeps what it had.
func (r *Room) Apply(p Push) bool {
	switch ev := p.(type) {
	case *MemberJoined:
		if ev.Room != r.ID {
			return false
		}
		if len(r.Members) >= maxMembers {
			return false // a server cannot have more members than ROOM_JOINED can list; this also bounds the copy below
		}
		r.Members = append(r.Members[:len(r.Members):len(r.Members)], ev.Member) // the full slice expression: a copy of the room never shares the new slot
	case *MemberLeft:
		if ev.Room != r.ID {
			return false
		}
		r.Owner = ev.Owner
		kept := make([]Member, 0, len(r.Members)) // not r.Members[:0]: a copy of the room, or a slice read earlier, shares that array
		for _, m := range r.Members {
			if m.ID != ev.Member {
				m.Owner = m.ID == ev.Owner
				kept = append(kept, m)
			}
		}
		r.Members = kept
	case *Route:
		if ev.Room != r.ID {
			return false
		}
		routes := make(map[uint32]Route, len(r.Routes)+1) // a new map: a copy of the room shares the old one
		maps.Copy(routes, r.Routes)
		routes[ev.UserID] = *ev
		r.Routes = routes
	default:
		return false
	}
	return true
}

// RoomDataKind says which part of a room SetRoomData replaces.
type RoomDataKind uint8

const (
	RoomExternal RoomDataKind = 0 // what searchers see
	RoomInternal RoomDataKind = 1 // what members see
	RoomFlags    RoomDataKind = 2 // the room's flags, 4 bytes (see SetRoomFlags)
)

// RoomAccess is the ROOM_ACCESS reply to GET_ROOM_ACCESS and SET_ROOM_ACCESS.
type RoomAccess struct {
	InviteOnly bool   // the room has a code and is not listed by SearchRooms
	Code       string // the 8-symbol code; empty for a public room
}

func decodeRoomAccess(d *decoder) RoomAccess {
	mode, code := d.u8(), d.take(codeLen)
	if d.err != nil {
		return RoomAccess{}
	}
	if mode > 1 {
		d.err = fmt.Errorf("room access mode %d", mode)
		return RoomAccess{}
	}
	var text [codeLen]byte
	for i, b := range code {
		if (mode == 0) != (b == 0) {
			d.err = fmt.Errorf("room code does not match mode %d", mode)
			return RoomAccess{}
		}
		if b < 0x21 || b > 0x7E {
			b = '?'
		}
		text[i] = b
	}
	if mode == 0 {
		return RoomAccess{}
	}
	return RoomAccess{InviteOnly: true, Code: string(text[:])}
}

// roomCodeAlphabet is the code's symbols (docs/protocol.md 7.2). The server reads a code in either case, with O as 0 and
// I and L as 1.
const roomCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NormalizeRoomCode returns the form of a room code the server stores, or false if s is not one: 8 symbols from the
// alphabet, in either case, with O read as 0 and I and L as 1. JoinByCode uses it, because the server counts a code with a
// bad symbol as a miss against the connection and closes it after 5.
func NormalizeRoomCode(s string) (string, bool) {
	if len(s) != codeLen {
		return "", false
	}
	b := []byte(s)
	for i, c := range b {
		// Fold ASCII bytes only. Unicode case conversion can change the field width.
		if 'a' <= c && c <= 'z' {
			c -= 'a' - 'A'
		}
		switch c {
		case 'O':
			c = '0'
		case 'I', 'L':
			c = '1'
		}
		if strings.IndexByte(roomCodeAlphabet, c) < 0 {
			return "", false
		}
		b[i] = c
	}
	return string(b), true
}

// ExternalResult is one answer of GET_ROOMS_EXTERNAL.
type ExternalResult struct {
	ID    uint64
	Found bool     // false for an unknown room, another title's room, and a private room the caller is not in: they look the same
	Room  RoomInfo // valid only when Found
}

func decodeExternal(d *decoder, want []uint64) []ExternalResult {
	n := int(d.u8())
	if d.err == nil && n != len(want) {
		d.err = fmt.Errorf("%d results for %d room ids", n, len(want))
	}
	var out []ExternalResult
	for i := 0; i < n && d.err == nil; i++ {
		r := ExternalResult{ID: d.u64()}
		switch found := d.u8(); found {
		case 0:
		case 1:
			r.Found = true
			r.Room = RoomInfo{ID: r.ID, Owner: d.str(onlineIDLen), Cur: d.u8(), Max: d.u8(), Flags: d.u32()}
			r.Room.External = d.blob()
		default:
			if d.err == nil {
				d.err = fmt.Errorf("found byte %d", found)
			}
		}
		if d.err == nil && r.ID != want[i] {
			d.err = fmt.Errorf("result %d is for room %d, asked %d", i, r.ID, want[i])
		}
		out = append(out, r)
	}
	return out
}

// User is one answer of GET_USERS.
type User struct {
	OnlineID    string // as asked, with ASCII controls replaced
	Online      bool   // this player is in a room that counts for the caller (docs/protocol.md 7.6)
	InRoomCount uint8  // how many rooms count, at most 255
	Room        uint64 // UsersRoom only: the lowest id of those rooms, 0 when none (JoinRoom takes it)
}

// decodeUsers reads one entry per name asked, which are 18 bytes each, or 26 with the room id when rooms is set. A
// server from before CapUsersRoom answers 18 bytes to a request that asked for rooms: that is returned with Room 0.
func decodeUsers(d *decoder, names []string, rooms bool) []User {
	size := 18
	if rooms && len(d.b) == 26*len(names) {
		size = 26
	}
	if d.err == nil && len(d.b) != size*len(names) {
		d.err = fmt.Errorf("%d bytes for %d names", len(d.b), len(names))
	}
	var out []User
	for i := 0; i < len(names) && d.err == nil; i++ {
		raw := d.fixed(onlineIDLen)
		u := User{OnlineID: cleanName(raw)}
		switch online := d.u8(); online {
		case 0, 1:
			u.Online = online == 1
		default:
			d.err = fmt.Errorf("online byte %d", online)
		}
		u.InRoomCount = d.u8()
		if size == 26 {
			u.Room = d.u64()
		}
		if d.err == nil && raw != names[i] {
			d.err = fmt.Errorf("entry %d is for %q, asked %q", i, raw, names[i])
		}
		out = append(out, u)
	}
	return out
}

func checkNames(names []string) error {
	if len(names) == 0 || len(names) > maxLookups {
		return fmt.Errorf("%d names: want 1-%d", len(names), maxLookups)
	}
	for _, n := range names {
		if n == "" || len(n) > onlineIDLen || strings.IndexByte(n, 0) >= 0 {
			return fmt.Errorf("online id %q: want 1-%d bytes without NUL", n, onlineIDLen)
		}
	}
	return nil
}

// checkCompatKey follows docs/protocol.md 7.5: 1 to 64 bytes, each from 0x21 to 0x7E.
func checkCompatKey(k string) error {
	if k == "" || len(k) > maxCompat {
		return fmt.Errorf("compatibility key of %d bytes: want 1-%d", len(k), maxCompat)
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7E {
			return fmt.Errorf("compatibility key byte %d is %#x: want 0x21-0x7E", i, k[i])
		}
	}
	return nil
}
