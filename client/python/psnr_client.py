#!/usr/bin/env python3
"""Single-file Python client for the open-net TCP protocol (docs/api.md). Standard library only.

Covers every request on the control connection: HELLO, heartbeat, capabilities, sign-in pass,
peer keys, compatibility key, rooms (search with a flag filter, join by code, access, room and
member data, messages, kick), room and user lookups, invites and scores. It does not cover the
two stream legs (STREAM_CONNECT, STREAM_ACCEPT), the relay's UDP datagrams or UDP probes.
Pushes are kept as raw (type, payload) pairs. Unofficial fan work; it talks only to the host you
give it. Not thread-safe: use one thread per Client.

    c = Client("127.0.0.1", 36100, "OPENNET-DEMO", "alice")
    room = c.create_room(max_members=4, external=b"hi")
    print(c.search_rooms())
"""
import itertools
import socket
import struct

HELLO, HEARTBEAT, PEER_AUTH, GET_CAPS, AUTH, SET_COMPAT_KEY = 0x01, 0x02, 0x03, 0x04, 0x05, 0x06
CREATE_ROOM, SEARCH_ROOMS, JOIN_ROOM, LEAVE_ROOM = 0x10, 0x11, 0x12, 0x13
SET_ROOM_DATA, ROOM_MESSAGE, KICK_MEMBER = 0x14, 0x15, 0x16
SET_ROOM_ACCESS, JOIN_BY_CODE, GET_ROOM_ACCESS, SET_MEMBER_DATA = 0x17, 0x18, 0x19, 0x1A
GET_ROOMS_EXTERNAL, GET_USERS, SEND_INVITE = 0x1B, 0x1C, 0x1D
RECORD_SCORE, GET_RANKING, GET_RANKING_ID = 0x20, 0x21, 0x22
ERROR = 0x8F
HELLO_ACK, ROOM_JOINED, ROOM_LIST, OK, CAPS, ROOM_ACCESS, ROOMS_EXTERNAL, USERS = 0x81, 0x90, 0x91, 0x93, 0x94, 0x97, 0x98, 0x99
SCORE_RECORDED, RANKING = 0xB0, 0xB1
# The one reply type each request may get besides ERROR (docs/protocol.md, section 3). A reply of another type with the
# request's id is a fault of the server or of the stream, not an answer.
REPLY_TYPE = {
    HELLO: HELLO_ACK, PEER_AUTH: OK, GET_CAPS: CAPS, AUTH: OK, SET_COMPAT_KEY: OK,
    CREATE_ROOM: ROOM_JOINED, SEARCH_ROOMS: ROOM_LIST, JOIN_ROOM: ROOM_JOINED, LEAVE_ROOM: OK, SET_ROOM_DATA: OK,
    ROOM_MESSAGE: OK, KICK_MEMBER: OK, SET_ROOM_ACCESS: ROOM_ACCESS, JOIN_BY_CODE: ROOM_JOINED, GET_ROOM_ACCESS: ROOM_ACCESS,
    SET_MEMBER_DATA: OK, GET_ROOMS_EXTERNAL: ROOMS_EXTERNAL, GET_USERS: USERS, SEND_INVITE: OK,
    RECORD_SCORE: SCORE_RECORDED, GET_RANKING: RANKING, GET_RANKING_ID: RANKING,
}

# GET_CAPS bits this module names (docs/api.md, Capabilities).
CAP_PEER_KEYS, CAP_COMPAT_KEY, CAP_MATCHING2 = 1 << 3, 1 << 8, 1 << 10
CAP_NOTICE = 1 << 9
CAP_INVITES, CAP_SEARCH_FILTER, CAP_SCORE_LATEST, CAP_USERS_ROOM = 1 << 11, 1 << 12, 1 << 13, 1 << 14
# GET_CAPS want bits: the optional pushes this client asks for (caps(want=...)).
WANT_NOTICE, WANT_INVITE = 1 << 0, 1 << 1

MAX_LOOKUPS = 20            # GET_ROOMS_EXTERNAL ids, GET_USERS names
MAX_ROOM_BLOB = 4096
MAX_MEMBER_DATA = MAX_ROOM_BLOB
MAX_SCORE_COMMENT = 64      # RECORD_SCORE bytes
MAX_RANKING_ROWS = 100      # GET_RANKING rows and GET_RANKING_ID names
ROOM_CODE_ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

E_BAD_REQUEST, E_NOT_FOUND, E_ROOM_FULL, E_NOT_OWNER, E_NOT_IN_ROOM = 1, 2, 3, 4, 5
E_LIMIT, E_NO_HELLO, E_NAME_TAKEN, E_NO_RELAY, E_PASS = 6, 7, 8, 9, 10
E_INCOMPATIBLE = 11     # JOIN_ROOM or JOIN_BY_CODE for a room with another compatibility key
ERROR_NAMES = {1: "bad request", 2: "not found", 3: "room full", 4: "not owner", 5: "not in room",
               6: "limit", 7: "no hello", 8: "name taken", 9: "no relay", 10: "pass refused or needed", 11: "incompatible room"}


class ServerError(Exception):
    """The server answered ERROR; .code is the number from docs/api.md."""

    def __init__(self, code):
        super().__init__("server error %d (%s)" % (code, ERROR_NAMES.get(code, "unknown")))
        self.code = code


def _own_timeout(e):
    return isinstance(e, socket.timeout) and e.errno is None


def blob(data):
    if len(data) > MAX_ROOM_BLOB:
        raise ValueError("blobs are at most %d bytes" % MAX_ROOM_BLOB)
    return struct.pack(">H", len(data)) + data


def normalize_room_code(code):
    """The form of a room code the server stores, or None if it is not one: 8 symbols of
    ROOM_CODE_ALPHABET in either case, O read as 0 and I and L as 1. join_by_code uses it,
    because the server counts a code with a bad symbol as a miss and closes the connection
    after 5."""
    if len(code) != 8 or not code.isascii():
        return None
    out = code.upper().replace("O", "0").replace("I", "1").replace("L", "1")
    return out if len(out) == 8 and all(c in ROOM_CODE_ALPHABET for c in out) else None


def _online_id(text):
    raw = text.encode("utf-8")
    if not 1 <= len(raw) <= 16 or b"\0" in raw:
        raise ValueError("online id %r: want 1-16 bytes without NUL" % text)
    return raw.ljust(16, b"\0")


def _name(text, width):
    raw = text.encode("utf-8")
    if len(raw) > width:
        raise ValueError("%r is longer than %d bytes" % (text, width))
    return raw.ljust(width, b"\0")


_NAME_BYTES = bytes(ord("?") if c < 0x20 or c == 0x7F else c for c in range(256))
_CODE_BYTES = bytes(c if 0x21 <= c <= 0x7E else ord("?") for c in range(256))


def _text(raw):
    """Cut a fixed name at the first NUL and replace ASCII controls without changing UTF-8."""
    return raw.split(b"\0", 1)[0].translate(_NAME_BYTES).decode("utf-8", "replace")


def _blob_at(p, off):
    n, = struct.unpack_from(">H", p, off)
    if off + 2 + n > len(p):
        raise ValueError("short reply")
    return p[off + 2:off + 2 + n], off + 2 + n


def _strict(parse):
    """A parser that raises ValueError, never struct.error, on bytes that are too short."""
    def wrapped(*args):
        try:
            return parse(*args)
        except struct.error as e:
            raise ValueError("short reply: %s" % e) from e
    wrapped.__name__, wrapped.__doc__ = parse.__name__, parse.__doc__
    return wrapped


@_strict
def _parse_hello_ack(r):
    user_id, ip, token, flags = struct.unpack_from(">I4sIB", r, 0)
    return user_id, ".".join(map(str, ip)), token, flags


@_strict
def _parse_caps(r):
    bits, = struct.unpack_from(">I", r, 0)
    return bits, _blob_at(r, 4)[0].decode("utf-8", "replace")


@_strict
def _parse_room_list(p):
    total, n = struct.unpack_from(">HH", p, 0)
    off, rooms = 4, []
    for _ in range(n):
        rid, owner, cur, mx, flags = struct.unpack_from(">Q16sBBI", p, off)
        external, off = _blob_at(p, off + 30)
        rooms.append({"room_id": rid, "owner": _text(owner), "current": cur, "max": mx,
                      "flags": flags, "external": external})
    return total, rooms


@_strict
def _parse_score_recorded(r):
    rank, = struct.unpack_from(">I", r, 0)
    if rank == 0:
        raise ValueError("bad SCORE_RECORDED reply: rank 0")
    return rank


def parse_room_access(p):
    """ROOM_ACCESS: (invite_only, code); the code is "" for a public room."""
    if len(p) != 9 or p[0] > 1:
        raise ValueError("bad ROOM_ACCESS reply")
    code = p[1:]
    if (p[0] == 0 and any(code)) or (p[0] == 1 and 0 in code):
        raise ValueError("bad ROOM_ACCESS reply: code does not match mode")
    return p[0] == 1, code.translate(_CODE_BYTES).decode("ascii") if p[0] else ""


@_strict
def parse_rooms_external(p, ids):
    """ROOMS_EXTERNAL: one dict per id asked, in order. "found" is False for an unknown room,
    another title's room and a private room the caller is not in; the rest is then absent."""
    if not p or p[0] != len(ids):
        raise ValueError("bad ROOMS_EXTERNAL reply: count")
    off, out = 1, []
    for want in ids:
        rid, found = struct.unpack_from(">QB", p, off)
        off += 9
        if rid != want or found > 1:
            raise ValueError("bad ROOMS_EXTERNAL reply: entry for room %d" % rid)
        e = {"room_id": rid, "found": bool(found)}
        if found:
            owner, cur, mx, flags = struct.unpack_from(">16sBBI", p, off)
            external, off = _blob_at(p, off + 22)
            e.update(owner=_text(owner), current=cur, max=mx, flags=flags, external=external)
        out.append(e)
    if off != len(p):
        raise ValueError("bad ROOMS_EXTERNAL reply: trailing bytes")
    return out


def parse_users(p, names, rooms):
    """USERS: one dict per name asked, in order. Entries are 18 bytes, or 26 with the room id
    when asked for and the server has CAP_USERS_ROOM (an older server answers 18: "room_id" is 0)."""
    size = 26 if rooms and len(p) == 26 * len(names) else 18
    if len(p) != size * len(names):
        raise ValueError("bad USERS reply: %d bytes for %d names" % (len(p), len(names)))
    out = []
    for i, want in enumerate(names):
        oid, online, count = struct.unpack_from(">16sBB", p, i * size)
        room = struct.unpack_from(">Q", p, i * size + 18)[0] if size == 26 else 0
        if oid.split(b"\0", 1)[0] != want.encode("utf-8") or online > 1:
            raise ValueError("bad USERS reply: entry %d" % i)
        out.append({"online_id": _text(oid), "online": bool(online), "rooms": count, "room_id": room})
    return out


@_strict
def _parse_ranking(p, names=None):
    """RANKING: (total, rows). With names (GET_RANKING_BY_ID) the rows must be one per name, in order,
    each with the name as asked."""
    total, n = struct.unpack_from(">IH", p, 0)
    off, out = 6, []
    if names is not None and n != len(names):
        raise ValueError("bad RANKING reply: count")
    for i in range(n):
        rank, oid, score = struct.unpack_from(">I16sq", p, off)
        if names is not None and oid.split(b"\0", 1)[0] != names[i].encode("utf-8"):
            raise ValueError("bad RANKING reply: rows do not answer the names asked")
        comment, off = _blob_at(p, off + 28)
        when, = struct.unpack_from(">Q", p, off)
        off += 8
        out.append({"rank": rank, "online_id": _text(oid), "score": score,
                    "comment": comment, "recorded_unix": when})
    return total, out


@_strict
def parse_member(p, off):
    mid, uid, oid, ip, port, owner = struct.unpack_from(">HI16s4sHB", p, off)
    data, off = _blob_at(p, off + 29)
    return {"member_id": mid, "user_id": uid, "online_id": _text(oid),
            "ip": ".".join(map(str, ip)), "p2p_port": port, "owner": bool(owner), "data": data}, off


@_strict
def parse_room_joined(p):
    room_id, me, owner, mx, flags = struct.unpack_from(">QHHBI", p, 0)
    external, off = _blob_at(p, 17)
    internal, off = _blob_at(p, off)
    count, = struct.unpack_from(">B", p, off)
    off += 1
    members = []
    for _ in range(count):
        m, off = parse_member(p, off)
        members.append(m)
    return {"room_id": room_id, "my_member": me, "owner": owner, "max": mx, "flags": flags,
            "external": external, "internal": internal, "members": members}


class Client:
    """One TCP connection. Replies are matched by request id; pushes (types 0xA0-0xAF) are
    kept in .pushes as (type, payload) until you take them with pop_pushes().
    A socket read or write timeout raises TimeoutError and closes the connection."""

    def __init__(self, host, port, comm_id, online_id, p2p_port=0, timeout=5.0):
        self.sock = socket.create_connection((host, port), timeout)
        self.sock.settimeout(timeout)
        self._req = itertools.count(1)
        self.pushes = []
        try:
            r = self.call(HELLO, _name(comm_id, 12) + _name(online_id, 16) + struct.pack(">H", p2p_port))
            self.user_id, self.public_ip, self.token, self.flags = _parse_hello_ack(r)
        except BaseException:
            self.sock.close()       # an ERROR, a lost connection or a bad HELLO_ACK leaves no open socket behind
            raise

    def close(self):
        self.sock.close()

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    def _send(self, data):
        # A dead connection is always ConnectionError, whether it shows on send or on receive.
        # The socket's own timeout stays a TimeoutError. A system ETIMEDOUT is a lost connection.
        try:
            self.sock.sendall(data)
        except OSError as e:
            if _own_timeout(e):
                # sendall cannot tell us how much of the frame was sent.
                self.close()
                raise
            raise ConnectionError("connection lost: %s" % e) from e

    def _read(self, n):
        buf = b""
        while len(buf) < n:
            try:
                chunk = self.sock.recv(n - len(buf))
            except OSError as e:
                if _own_timeout(e):
                    # The next recv could start in the middle of a frame.
                    self.close()
                    raise
                raise ConnectionError("connection lost: %s" % e) from e
            if not chunk:
                raise ConnectionError("connection closed by the server")
            buf += chunk
        return buf

    def _frame(self):
        t, n = struct.unpack(">BH", self._read(3))
        return t, self._read(n)

    def call(self, msg_type, body=b""):
        """Send one request and return the reply payload after the request id."""
        req = next(self._req)
        payload = struct.pack(">I", req) + body
        if len(payload) > 65535:
            raise ValueError("request too large")
        self._send(struct.pack(">BH", msg_type, len(payload)) + payload)
        while True:
            t, p = self._frame()
            if 0xA0 <= t <= 0xAF:       # pushes carry no request id
                self.pushes.append((t, p))
                continue
            if len(p) < 4 or struct.unpack_from(">I", p, 0)[0] != req:
                continue                # a late reply to something else
            if t == ERROR:
                if len(p) < 8:
                    raise ValueError("short ERROR reply")
                raise ServerError(struct.unpack_from(">I", p, 4)[0])
            want = REPLY_TYPE.get(msg_type)
            if want is not None and t != want:
                raise ValueError("reply type 0x%02X to request 0x%02X, want 0x%02X" % (t, msg_type, want))
            return p[4:]

    def pop_pushes(self):
        out, self.pushes = self.pushes, []
        return out

    def heartbeat(self, rtt_ms=None):
        """HEARTBEAT has no reply; send one at least every 90 seconds (the C client does every 20)."""
        body = struct.pack(">I", 0) + (b"" if rtt_ms is None else struct.pack(">H", rtt_ms))
        self._send(struct.pack(">BH", HEARTBEAT, len(body)) + body)

    def caps(self, want=None):
        """GET_CAPS: (bits, server version text). Servers up to 0.5.0 answer ERROR 1.
        want, if given, is the WANT_* bits of the optional pushes to receive from now on
        (NOTICE 0xA9, INVITE 0xAB), or 0 to clear both; without it the earlier choice stands.
        Read the pushes with pop_pushes()."""
        if want is not None and want & ~(WANT_NOTICE | WANT_INVITE):
            raise ValueError("unknown GET_CAPS want bits")
        body = b"" if want is None else struct.pack(">I", want)
        return _parse_caps(self.call(GET_CAPS, body))

    def create_room(self, max_members, flags=0, external=b"", internal=b"", member_data=b""):
        return parse_room_joined(self.call(
            CREATE_ROOM, struct.pack(">BI", max_members, flags) + blob(external) + blob(internal) + blob(member_data)))

    def join_room(self, room_id, member_data=b""):
        return parse_room_joined(self.call(JOIN_ROOM, struct.pack(">Q", room_id) + blob(member_data)))

    def leave_room(self, room_id):
        self.call(LEAVE_ROOM, struct.pack(">Q", room_id))

    def search_rooms(self, start=0, count=10, flag_mask=None, flag_value=0):
        """Returns (total, rooms). The server may return fewer rooms than total.
        flag_mask and flag_value (CAP_SEARCH_FILTER) list only rooms whose flags AND mask equal
        value; value must have no bit outside the mask. A server without the bit ignores the
        filter and lists every room, so check caps() first or filter the answer too."""
        body = struct.pack(">HH", start, count)
        if flag_mask is not None:
            if flag_value & ~flag_mask:
                raise ValueError("flag_value %#x has bits outside flag_mask %#x" % (flag_value, flag_mask))
            body += struct.pack(">II", flag_mask, flag_value)
        elif flag_value:
            raise ValueError("flag_value needs a flag_mask")
        return _parse_room_list(self.call(SEARCH_ROOMS, body))

    def set_room_data(self, room_id, which, data):
        """which: 0 external, 1 internal, 2 flags (data is then a 4-byte big-endian u32). Owner only."""
        self.call(SET_ROOM_DATA, struct.pack(">QB", room_id, which) + blob(data))

    def room_message(self, room_id, data, to=0):
        """to is a member id, or 0 for everyone else in the room."""
        self.call(ROOM_MESSAGE, struct.pack(">QH", room_id, to) + blob(data))

    def kick(self, room_id, member_id):
        self.call(KICK_MEMBER, struct.pack(">QH", room_id, member_id))

    def record_score(self, board, score, higher_is_better=True, comment=b"", latest=False, *, preflight=False):
        """Returns the player's rank. With latest=True (CAP_SCORE_LATEST) the player's latest
        score stands, not the best. A server without the bit records orders 2 and 3 as order 0
        (best score, higher is better), so check caps() first.
        preflight=True refuses a comment over MAX_SCORE_COMMENT bytes here with ValueError."""
        if preflight and len(comment) > MAX_SCORE_COMMENT:
            raise ValueError("comment is at most %d bytes" % MAX_SCORE_COMMENT)
        order = (0 if higher_is_better else 1) + (2 if latest else 0)
        r = self.call(RECORD_SCORE, struct.pack(">IBq", board, order, score) + blob(comment))
        return _parse_score_recorded(r)

    def get_ranking(self, board, start=1, count=10, *, preflight=False):
        """Returns (total, entries) with rank, online_id, score, comment, recorded_unix.
        preflight=True checks the 1-based start and count locally, raising ValueError."""
        if preflight and not (1 <= start <= 0xFFFFFFFF and 0 <= count <= MAX_RANKING_ROWS):
            raise ValueError("want a positive u32 start and 0 to %d rows" % MAX_RANKING_ROWS)
        return _parse_ranking(self.call(GET_RANKING, struct.pack(">IIH", board, start, count)))

    def get_ranking_by_id(self, board, online_ids):
        """The ranks of the named players: one entry per name asked, in order, as get_ranking
        returns them. A name with no score has rank 0 and score 0."""
        if len(online_ids) > MAX_RANKING_ROWS:
            raise ValueError("at most %d names" % MAX_RANKING_ROWS)
        online_ids = list(online_ids)
        body = struct.pack(">IH", board, len(online_ids)) + b"".join(_online_id(n) for n in online_ids)
        return _parse_ranking(self.call(GET_RANKING_ID, body), online_ids)

    # ---- later requests -------------------------------------------------------------------

    def peer_auth(self):
        """PEER_AUTH (CAP_PEER_KEYS): ask for peer keys. While this connection and another are in
        one room, each gets a PEER_KEY push (type 0xA8) with the same new key about the other."""
        self.call(PEER_AUTH)

    def auth(self, pass_bytes):
        """AUTH: send a sign-in pass of 1 to 2048 bytes. Returns the UDP token the server sent
        back (under -require-pass connect), or None. ERROR 10 is a refused pass."""
        if not 1 <= len(pass_bytes) <= 2048:
            raise ValueError("a pass is 1 to 2048 bytes")
        r = self.call(AUTH, b"\x01" + blob(pass_bytes))
        if not r:
            return None
        if len(r) < 4:
            raise ValueError("short OK reply: a token is 4 bytes")
        self.token, = struct.unpack_from(">I", r, 0)
        return self.token

    def set_compat_key(self, key):
        """SET_COMPAT_KEY (CAP_COMPAT_KEY): 1 to 64 bytes of 0x21-0x7E, once, before any room.
        Rooms then match by key: a room with another key is not listed and joining it is
        ERROR 11."""
        raw = key.encode("utf-8") if isinstance(key, str) else bytes(key)
        if not 1 <= len(raw) <= 64 or any(not 0x21 <= c <= 0x7E for c in raw):
            raise ValueError("a compatibility key is 1-64 bytes, each 0x21-0x7E")
        self.call(SET_COMPAT_KEY, blob(raw))

    def set_room_access(self, room_id, invite_only):
        """Owner only. Returns (invite_only, code); asking again returns the same code."""
        return parse_room_access(self.call(SET_ROOM_ACCESS, struct.pack(">QB", room_id, 1 if invite_only else 0)))

    def get_room_access(self, room_id):
        """Returns (invite_only, code) for a room this player is in."""
        return parse_room_access(self.call(GET_ROOM_ACCESS, struct.pack(">Q", room_id)))

    def join_by_code(self, code, member_data=b""):
        """Join an invite-only room by its code, in either case (see normalize_room_code). A code
        that is not 8 symbols is refused here with ValueError and never sent."""
        norm = normalize_room_code(code)
        if norm is None:
            raise ValueError("a room code is 8 symbols of %s" % ROOM_CODE_ALPHABET)
        return parse_room_joined(self.call(JOIN_BY_CODE, norm.encode("ascii") + blob(member_data)))

    def set_member_data(self, room_id, data):
        """Replace this player's own data in a room (CAP_MATCHING2); the others get a MEMBER_DATA push (0xAA)."""
        self.call(SET_MEMBER_DATA, struct.pack(">Q", room_id) + blob(data))

    def get_rooms_external(self, room_ids):
        """GET_ROOMS_EXTERNAL (CAP_MATCHING2): what a searcher sees of 1 to 20 rooms, in the order asked."""
        ids = list(room_ids)
        if not 1 <= len(ids) <= MAX_LOOKUPS:
            raise ValueError("1 to %d room ids" % MAX_LOOKUPS)
        p = self.call(GET_ROOMS_EXTERNAL, bytes([len(ids)]) + b"".join(struct.pack(">Q", i) for i in ids))
        return parse_rooms_external(p, ids)

    def get_users(self, online_ids, with_rooms=False):
        """GET_USERS (CAP_MATCHING2) for 1 to 20 names: whether each can be found, and in how many rooms.
        with_rooms (CAP_USERS_ROOM) also fills room_id with the lowest id of the rooms that count, else 0."""
        names = list(online_ids)
        if not 1 <= len(names) <= MAX_LOOKUPS:
            raise ValueError("1 to %d names" % MAX_LOOKUPS)
        body = bytes([len(names)]) + b"".join(_online_id(n) for n in names) + (b"\x01" if with_rooms else b"")
        return parse_users(self.call(GET_USERS, body), names, with_rooms)

    def send_invite(self, to, room_id=0, subject=b"", body=b"", data=b""):
        """SEND_INVITE (CAP_INVITES): delivery requires caps(WANT_INVITE) at the recipient.
        OK does not confirm delivery. Subject at most 54 bytes, body 512, data 1024.
        room_id is 0 or a room this player is in."""
        for what, v, limit in (("subject", subject, 54), ("body", body, 512), ("data", data, 1024)):
            if len(v) > limit:
                raise ValueError("invite %s is at most %d bytes" % (what, limit))
        self.call(SEND_INVITE, _online_id(to) + struct.pack(">Q", room_id) + blob(subject) + blob(body) + blob(data))


if __name__ == "__main__":
    import sys
    if len(sys.argv) != 4:
        sys.exit("usage: psnr_client.py HOST PORT NAME")
    with Client(sys.argv[1], int(sys.argv[2]), "OPENNET-DEMO", sys.argv[3]) as c:
        print("user", c.user_id, "ip", c.public_ip, "flags", c.flags)
        print("rooms", c.search_rooms())
