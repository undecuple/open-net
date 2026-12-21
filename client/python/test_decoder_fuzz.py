"""Seeded randomized test of the reply decoders of psnr_client.py, against the field lists of docs/protocol.md.

No server is needed. Every reply the client decodes has an independent reference here, written from the field lists in
docs/protocol.md section 4.2 and 7.6 and the conventions of section 2 (the reference does not call the client's
helpers). For each decoder the test makes random valid replies, checks the client reads every field as the reference
does, then truncates, extends and corrupts the bytes. For each such input the reference says "valid" (and gives the
fields) or "refuse", and the client must agree: the same fields, or ValueError, never another exception type (struct.error,
IndexError, UnicodeDecodeError, ...) and never a hang. A frame stream gets the same treatment through Client.call.

    python3 client/python/test_decoder_fuzz.py
    PSNR_FUZZ_SEED=123 PSNR_FUZZ_COUNT=2000 python3 client/python/test_decoder_fuzz.py

A failure prints the seed, the decoder, the case number and the input in hex; the same seed and count repeat the run.
"""
import contextlib
import os
import random
import signal
import sys
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import psnr_client as pc  # noqa: E402

SEED = int(os.environ.get("PSNR_FUZZ_SEED", "20261218"))
COUNT = int(os.environ.get("PSNR_FUZZ_COUNT", "150"))     # valid replies per decoder; each gets dozens of variants


# ---- the reference: bytes in, fields out, from docs/protocol.md ---------------------------------------------------

class Reject(Exception):
    """The reference says these bytes are not a reply of the kind."""


class Cur:
    def __init__(self, b):
        self.b, self.i = b, 0

    def take(self, n):
        if self.i + n > len(self.b):
            raise Reject("short")
        v = self.b[self.i:self.i + n]
        self.i += n
        return v

    def u(self, n):
        return int.from_bytes(self.take(n), "big")

    def s64(self):
        return int.from_bytes(self.take(8), "big", signed=True)

    def blob(self):
        return self.take(self.u(2))

    def name(self, n=16):
        """[n]: cut at the first NUL, replace ASCII controls and preserve UTF-8."""
        return display(txt(self.take(n).split(b"\0")[0]))

    def end(self, strict):
        if strict and self.i != len(self.b):
            raise Reject("trailing bytes")


def txt(raw):
    return raw.decode("utf-8", "replace")


def display(name):
    return "".join("?" if ord(c) < 32 or ord(c) == 127 else c for c in name)


def ref_hello(b, ctx):
    c = Cur(b)
    uid, ip, token, flags = c.u(4), c.take(4), c.u(4), c.u(1)
    return {"user_id": uid, "public_ip": ".".join(str(x) for x in ip), "token": token, "flags": flags}


def ref_caps(b, ctx):
    c = Cur(b)
    return c.u(4), txt(c.blob())


def ref_member(c):
    mid, uid, oid, ip, port, owner = c.u(2), c.u(4), c.name(), c.take(4), c.u(2), c.u(1)
    return {"member_id": mid, "user_id": uid, "online_id": oid, "ip": ".".join(str(x) for x in ip),
            "p2p_port": port, "owner": owner != 0, "data": c.blob()}


def ref_room_joined(b, ctx):
    c = Cur(b)
    room_id, me, owner, mx, flags = c.u(8), c.u(2), c.u(2), c.u(1), c.u(4)
    external, internal = c.blob(), c.blob()
    members = [ref_member(c) for _ in range(c.u(1))]
    return {"room_id": room_id, "my_member": me, "owner": owner, "max": mx, "flags": flags,
            "external": external, "internal": internal, "members": members}


def ref_room_list(b, ctx):
    c = Cur(b)
    total, count = c.u(2), c.u(2)
    rooms = []
    for _ in range(count):
        rid, owner, cur, mx, flags = c.u(8), c.name(), c.u(1), c.u(1), c.u(4)
        rooms.append({"room_id": rid, "owner": owner, "current": cur, "max": mx, "flags": flags, "external": c.blob()})
    return total, rooms


def ref_room_access(b, ctx):
    c = Cur(b)
    mode = c.u(1)
    code = c.take(8)
    c.end(True)                      # 9 bytes exactly: the client has always refused more
    if mode == 0 and code == bytes(8):
        return False, ""
    if mode != 1 or not all(code):
        raise Reject("mode or padding")
    return True, "".join(chr(c) if 33 <= c <= 126 else "?" for c in code)


def ref_rooms_external(b, ctx):
    c = Cur(b)
    if c.u(1) != len(ctx):
        raise Reject("count")
    out = []
    for want in ctx:
        rid, found = c.u(8), c.u(1)
        if rid != want or found > 1:
            raise Reject("entry")
        e = {"room_id": rid, "found": found == 1}
        if found:
            owner, cur, mx, flags = c.name(), c.u(1), c.u(1), c.u(4)
            e.update(owner=owner, current=cur, max=mx, flags=flags, external=c.blob())
        out.append(e)
    c.end(True)
    return out


def ref_users(b, ctx):
    names, rooms = ctx
    n = len(names)
    if len(b) == 18 * n:
        size = 18
    elif rooms and len(b) == 26 * n:
        size = 26
    else:
        raise Reject("size")
    c, out = Cur(b), []
    for want in names:
        oid, online, count = c.take(16).split(b"\0")[0], c.u(1), c.u(1)
        room = c.u(8) if size == 26 else 0
        if oid != want.encode() or online > 1:
            raise Reject("entry")
        out.append({"online_id": display(want), "online": online == 1, "rooms": count, "room_id": room})
    return out


def ref_score(b, ctx):
    rank = Cur(b).u(4)
    if not rank:
        raise Reject("zero rank")
    return rank


def ref_ranking(b, ctx):
    c = Cur(b)
    total, count = c.u(4), c.u(2)
    rows = []
    for _ in range(count):
        rank, oid, score = c.u(4), txt(c.take(16).split(b"\0")[0]), c.s64()
        comment = c.blob()
        rows.append({"rank": rank, "online_id": oid, "score": score, "comment": comment, "recorded_unix": c.u(8)})
    if ctx is not None:             # GET_RANKING_BY_ID: "one row per name asked, in request order", the name as asked
        if [r["online_id"] for r in rows] != ctx:
            raise Reject("rows do not answer the names")
    for row in rows:
        row["online_id"] = display(row["online_id"])
    return total, rows


def ref_auth(b, ctx):
    """OK: nothing, or in answer to an AUTH under connect mode a u32 token."""
    if not b:
        return None
    return Cur(b).u(4)


# ---- the generators: random valid replies, encoded from the same field lists ---------------------------------------

def u(n, v):
    return v.to_bytes(n, "big")


def bl(b):
    return u(2, len(b)) + b


def edge(r, bits):
    return r.choice((0, 1, (1 << bits) - 1, (1 << bits) - 2, 1 << (bits - 1), r.getrandbits(bits), r.getrandbits(bits)))


def rblob(r):
    n = r.choice((0, 1, 300, 4096)) if r.random() < 0.08 else r.randrange(0, 20)
    return r.randbytes(n)


def rname(r, width=16):
    """A [width] field and the text a reader gets from it (cut at the first NUL)."""
    k = r.randrange(7)
    letters = "abcXYZ019_-. "
    if k <= 1:
        s = "".join(r.choice(letters) for _ in range(r.randrange(0, width + 1))).encode()
    elif k == 2:
        s = "".join(r.choice(letters) for _ in range(width)).encode()
    elif k == 3:
        s = b"ab\0" + r.randbytes(r.randrange(1, width))      # text, NUL, then bytes that are not part of the value
    elif k == 4:
        s = r.randbytes(r.randrange(0, width + 1))
    elif k == 5:
        s = b""
    else:
        s = ("Zoë" * 6).encode()                         # cut in the middle of a character at the width
    raw = s[:width].ljust(width, b"\0")
    return raw, display(txt(raw.split(b"\0")[0]))


def request_names(r, n):
    out = []
    for _ in range(n):
        out.append(r.choice(("a", "Bob", "zed_9", "n" * 16, "Zoë", "x" * r.randrange(1, 17), "é" * 8)))
    return out


def echo(r, name):
    """What a server sends for a name asked: the name padded, sometimes with bytes after the first NUL."""
    raw = name.encode()
    if len(raw) < 16 and r.random() < 0.2:
        raw += b"\0" + r.randbytes(r.randrange(0, 15 - len(raw) + 1))
    return raw[:16].ljust(16, b"\0")


def gen_hello(r):
    uid, ip, token, flags = edge(r, 32), r.randbytes(4), edge(r, 32), edge(r, 8)
    return None, u(4, uid) + ip + u(4, token) + u(1, flags), {
        "user_id": uid, "public_ip": ".".join(str(x) for x in ip), "token": token, "flags": flags}


def gen_caps(r):
    bits, version = edge(r, 32), r.choice((b"0.17.0", b"", rblob(r)))
    return None, u(4, bits) + bl(version), (bits, txt(version))


def gen_member(r):
    mid, uid, port, owner, ip, data = edge(r, 16), edge(r, 32), edge(r, 16), r.choice((0, 1)), r.randbytes(4), rblob(r)
    raw, name = rname(r)
    return u(2, mid) + u(4, uid) + raw + ip + u(2, port) + u(1, owner) + bl(data), {
        "member_id": mid, "user_id": uid, "online_id": name, "ip": ".".join(str(x) for x in ip),
        "p2p_port": port, "owner": bool(owner), "data": data}


def gen_room_joined(r):
    room, me, owner, mx, flags, ext, internal = edge(r, 64), edge(r, 16), edge(r, 16), edge(r, 8), edge(r, 32), rblob(r), rblob(r)
    n = r.choice((0, 1, 2, 3, 5, 255)) if r.random() < 0.3 else r.randrange(0, 5)
    ms = [gen_member(r) for _ in range(n)]
    data = u(8, room) + u(2, me) + u(2, owner) + u(1, mx) + u(4, flags) + bl(ext) + bl(internal) + u(1, n) + b"".join(m[0] for m in ms)
    return None, data, {"room_id": room, "my_member": me, "owner": owner, "max": mx, "flags": flags,
                        "external": ext, "internal": internal, "members": [m[1] for m in ms]}


def gen_room_list(r):
    total = edge(r, 16)
    n = r.choice((0, 1, 2, 3, 100)) if r.random() < 0.3 else r.randrange(0, 5)
    data, rooms = u(2, total) + u(2, n), []
    for _ in range(n):
        rid, cur, mx, flags, ext = edge(r, 64), edge(r, 8), edge(r, 8), edge(r, 32), rblob(r)
        raw, name = rname(r)
        data += u(8, rid) + raw + u(1, cur) + u(1, mx) + u(4, flags) + bl(ext)
        rooms.append({"room_id": rid, "owner": name, "current": cur, "max": mx, "flags": flags, "external": ext})
    return None, data, (total, rooms)


def gen_room_access(r):
    if r.random() < 0.5:
        return None, bytes(9), (False, "")
    code = "".join(r.choice(pc.ROOM_CODE_ALPHABET) for _ in range(8))
    return None, b"\1" + code.encode(), (True, code)


def gen_rooms_external(r):
    ids = [edge(r, 64) for _ in range(r.randrange(1, 6 if r.random() < 0.8 else 21))]
    if len(ids) > 1 and r.random() < 0.3:
        ids[-1] = ids[0]
    data, out = u(1, len(ids)), []
    for rid in ids:
        found = r.random() < 0.6
        data += u(8, rid) + u(1, found)
        e = {"room_id": rid, "found": found}
        if found:
            raw, name = rname(r)
            cur, mx, flags, ext = edge(r, 8), edge(r, 8), edge(r, 32), rblob(r)
            data += raw + u(1, cur) + u(1, mx) + u(4, flags) + bl(ext)
            e.update(owner=name, current=cur, max=mx, flags=flags, external=ext)
        out.append(e)
    return ids, data, out


def gen_users(r):
    names = request_names(r, r.randrange(1, 6 if r.random() < 0.8 else 21))
    rooms = r.random() < 0.5
    wide = rooms and r.random() < 0.8              # a server without CAP_USERS_ROOM answers 18 bytes
    data, out = b"", []
    for n in names:
        online, count, room = r.choice((0, 1)), edge(r, 8), edge(r, 64)
        data += echo(r, n) + u(1, online) + u(1, count) + (u(8, room) if wide else b"")
        out.append({"online_id": n, "online": bool(online), "rooms": count, "room_id": room if wide else 0})
    return (names, rooms), data, out


def gen_score(r):
    v = edge(r, 32) or 1
    return None, u(4, v), v


def gen_ranking(r, names=None):
    total = edge(r, 32)
    n = len(names) if names is not None else (r.choice((0, 1, 2, 100)) if r.random() < 0.3 else r.randrange(0, 5))
    data, rows = u(4, total) + u(2, n), []
    for i in range(n):
        rank, score, comment, when = edge(r, 32), r.choice((edge(r, 64) - (1 << 63), -1, 0, 1, (1 << 63) - 1, -(1 << 63))), rblob(r), edge(r, 64)
        if names is None:
            raw, name = rname(r)
        else:
            raw, name = echo(r, names[i]), names[i]
        data += u(4, rank) + raw + score.to_bytes(8, "big", signed=True) + bl(comment) + u(8, when)
        rows.append({"rank": rank, "online_id": name, "score": score, "comment": comment, "recorded_unix": when})
    return names, data, (total, rows)


def gen_ranking_by_id(r):
    return gen_ranking(r, request_names(r, r.randrange(0, 5)))


def gen_auth(r):
    if r.random() < 0.4:
        return None, b"", None
    t = edge(r, 32)
    return None, u(4, t), t


# ---- running the client on reply bytes -----------------------------------------------------------------------------

class Dummy:
    closed = False

    def settimeout(self, t):
        pass

    def close(self):
        self.closed = True


class Stub(pc.Client):
    """A Client whose call() returns the reply bytes after the request id."""
    reply = b""

    def __init__(self):
        self.sock, self.pushes, self._req, self.token, self.flags = Dummy(), [], iter(range(1, 1 << 40)), 0, 0

    def call(self, msg_type, body=b""):
        return self.reply


def stub(data):
    c = Stub()
    c.reply = data
    return c


class HelloStub(pc.Client):
    reply = b""

    def call(self, msg_type, body=b""):
        return self.reply


def run_hello(data, ctx):
    sock = Dummy()
    HelloStub.reply = data
    try:
        with mock.patch.object(pc.socket, "create_connection", return_value=sock):
            c = HelloStub("127.0.0.1", 1, "OPENNET-TEST", "x")
    except Exception:
        if not sock.closed:
            raise AssertionError("the constructor failed and left its socket open")
        raise
    return {"user_id": c.user_id, "public_ip": c.public_ip, "token": c.token, "flags": c.flags}


def run_auth(data, ctx):
    c = stub(data)
    got = c.auth(b"p")
    if got is not None and c.token != got:
        raise AssertionError("auth() returned a token it did not keep")
    return got


class Decoder:
    def __init__(self, name, gen, ref, run):
        self.name, self.gen, self.ref, self.run = name, gen, ref, run


DECODERS = [
    Decoder("HELLO_ACK (Client constructor)", gen_hello, ref_hello, run_hello),
    Decoder("CAPS (caps)", gen_caps, ref_caps, lambda d, x: stub(d).caps()),
    Decoder("ROOM_JOINED (join_room, create_room, join_by_code)", gen_room_joined, ref_room_joined,
            lambda d, x: stub(d).join_room(1)),
    Decoder("ROOM_LIST (search_rooms)", gen_room_list, ref_room_list, lambda d, x: stub(d).search_rooms()),
    Decoder("ROOM_ACCESS (get_room_access, set_room_access)", gen_room_access, ref_room_access,
            lambda d, x: stub(d).get_room_access(1)),
    Decoder("ROOMS_EXTERNAL (get_rooms_external)", gen_rooms_external, ref_rooms_external,
            lambda d, ids: stub(d).get_rooms_external(ids)),
    Decoder("USERS (get_users)", gen_users, ref_users, lambda d, x: stub(d).get_users(x[0], x[1])),
    Decoder("SCORE_RECORDED (record_score)", gen_score, ref_score, lambda d, x: stub(d).record_score(1, 2)),
    Decoder("RANKING (get_ranking)", gen_ranking, lambda b, x: ref_ranking(b, None), lambda d, x: stub(d).get_ranking(1)),
    Decoder("RANKING (get_ranking_by_id)", gen_ranking_by_id, ref_ranking, lambda d, names: stub(d).get_ranking_by_id(1, names)),
    Decoder("OK with a token (auth)", gen_auth, ref_auth, run_auth),
]


# ---- the harness ---------------------------------------------------------------------------------------------------

class Hang(Exception):
    pass


@contextlib.contextmanager
def deadline(seconds):
    if not hasattr(signal, "setitimer"):
        yield
        return

    def fire(signum, frame):
        raise Hang()
    old = signal.signal(signal.SIGALRM, fire)
    signal.setitimer(signal.ITIMER_REAL, seconds)
    try:
        yield
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, old)


def same(a, b):
    """Equal, and of the same types all the way down (so True is not 1 and bytes are not str)."""
    if type(a) is not type(b):
        return False
    if isinstance(a, dict):
        return list(a) == list(b) and all(same(a[k], b[k]) for k in a)
    if isinstance(a, (list, tuple)):
        return len(a) == len(b) and all(same(x, y) for x, y in zip(a, b))
    return a == b


def outcome(fn, *args):
    """("ok", value) or ("raised", exception), or fail on a hang."""
    try:
        with deadline(3):
            return "ok", fn(*args)
    except Hang:
        return "hang", None
    except Exception as e:      # noqa: BLE001
        return "raised", e


def mutants(r, data):
    """Variants of one valid reply: every prefix (a sample when long), extensions, corruptions, garbage."""
    n = len(data)
    cuts = range(n) if n <= 160 else sorted(set([0, 1, 2, 3, 4, n - 1, n - 2] + [r.randrange(n) for _ in range(60)]))
    for k in cuts:
        yield "cut to %d" % k, data[:k]
    for k in (1, 2, 3, 4, 8, 30):
        yield "plus %d bytes" % k, data + r.randbytes(k)
    yield "plus a NUL", data + b"\0"
    for _ in range(24):
        if not n:
            break
        i = r.randrange(n)
        b = bytearray(data)
        b[i] = r.choice((0, 1, 0x7F, 0x80, 0xFF, b[i] ^ 0x80, (b[i] + 1) & 255, (b[i] - 1) & 255, b[i] ^ 0x20, r.getrandbits(8)))
        yield "byte %d set to %#04x" % (i, b[i]), bytes(b)
    for _ in range(12):
        if n < 2:
            break
        i, w = r.randrange(n - 1), r.choice((2, 4, 8))
        b = bytearray(data)
        b[i:i + w] = r.choice((b"\xff", b"\0", b"\x80", b"\x7f"))[0:1] * len(b[i:i + w])
        yield "%d bytes from %d filled" % (w, i), bytes(b)
    for _ in range(6):
        if not n:
            break
        i = r.randrange(n)
        yield "byte %d deleted" % i, data[:i] + data[i + 1:]
        yield "byte inserted at %d" % i, data[:i] + r.randbytes(1) + data[i:]
    for _ in range(3):
        yield "garbage", r.randbytes(r.randrange(0, 70))
    yield "empty", b""


class DecoderFuzz(unittest.TestCase):
    def bad(self, d, case, label, data, why):
        self.fail("%s\n  decoder %s, case %d (%s)\n  input %s\n  replay: PSNR_FUZZ_SEED=%d PSNR_FUZZ_COUNT=%d" % (
            why, d.name, case, label, data.hex() or "(empty)", SEED, COUNT))

    def check(self, d, case, ctx, label, data):
        try:
            want = d.ref(data, ctx)
        except Reject:
            want = Reject
        kind, got = outcome(d.run, data, ctx)
        if kind == "hang":
            self.bad(d, case, label, data, "no answer within 3 s")
        if want is Reject:
            if kind == "ok":
                self.bad(d, case, label, data, "the reference refuses this, the client returned %r" % (got,))
            if type(got) is not ValueError:
                self.bad(d, case, label, data, "want ValueError, got %s: %s" % (type(got).__name__, got))
        else:
            if kind != "ok":
                self.bad(d, case, label, data, "the reference reads %r, the client raised %s: %s" % (want, type(got).__name__, got))
            if not same(got, want):
                self.bad(d, case, label, data, "the reference reads %r, the client returned %r" % (want, got))

    def test_decoders(self):
        for d in DECODERS:
            with self.subTest(decoder=d.name):
                for case in range(COUNT):
                    r = random.Random("%d/%s/%d" % (SEED, d.name, case))
                    ctx, data, expected = d.gen(r)
                    # the reference and the generator agree, so a wrong reference cannot hide a client fault
                    self.assertTrue(same(d.ref(data, ctx), expected), "test bug in the reference of %s: case %d" % (d.name, case))
                    self.check(d, case, ctx, "valid", data)
                    kind, got = outcome(d.run, data, ctx)
                    self.assertEqual(kind, "ok", "%s case %d valid reply: %r" % (d.name, case, got))
                    self.assertTrue(same(got, expected), "%s case %d: want %r got %r" % (d.name, case, expected, got))
                    for label, m in mutants(r, data):
                        self.check(d, case, ctx, label, m)


# ---- the frame reader and call() -----------------------------------------------------------------------------------

class Stream:
    """A socket that serves a byte string in random chunks, then reports the end."""

    def __init__(self, data, r):
        self.data, self.i, self.r, self.closed = data, 0, r, False

    def sendall(self, d):
        pass

    def settimeout(self, t):
        pass

    def recv(self, n):
        if self.i >= len(self.data):
            return b""
        k = min(n, self.r.randint(1, 9))
        chunk = self.data[self.i:self.i + k]
        self.i += len(chunk)
        return chunk

    def close(self):
        self.closed = True


def frame(t, payload):
    return bytes([t]) + u(2, len(payload)) + payload


def ref_call(data, req):
    """docs/protocol.md section 3 and 4.3: frames are type, u16 length, payload. Types 0xA0 to 0xAF are pushes (no req).
    Any other frame whose payload is under 4 bytes, or whose req is not ours, is dropped. ERROR (0x8F) carries a u32
    code after req. Returns (what, pushes, bytes read)."""
    i, pushes = 0, []
    while True:
        if i + 3 > len(data):
            return ("connection", None), pushes, i
        t, n = data[i], int.from_bytes(data[i + 1:i + 3], "big")
        if i + 3 + n > len(data):
            return ("connection", None), pushes, i
        p = data[i + 3:i + 3 + n]
        i += 3 + n
        if 0xA0 <= t <= 0xAF:
            pushes.append((t, p))
        elif n < 4 or int.from_bytes(p[:4], "big") != req:
            continue
        elif t == 0x8F:
            if n < 8:
                return ("value", None), pushes, i
            return ("server", int.from_bytes(p[4:8], "big")), pushes, i
        elif t == 0x94:     # CAPS, the one reply type GET_CAPS may get besides ERROR
            return ("ok", p[4:]), pushes, i
        else:
            return ("value", None), pushes, i


def run_call(data, req, r):
    s = Stream(data, r)
    c = pc.Client.__new__(pc.Client)
    c.sock, c._req, c.pushes = s, iter([req]), []
    try:
        with deadline(3):
            got = ("ok", c.call(pc.GET_CAPS))
    except Hang:
        return ("hang", None), [], s.i
    except pc.ServerError as e:
        got = ("server", e.code)
    except ConnectionError:
        got = ("connection", None)
    except Exception as e:      # noqa: BLE001
        got = ("value" if type(e) is ValueError else "other: %s: %s" % (type(e).__name__, e), None)
    return got, c.pushes, s.i


class FrameFuzz(unittest.TestCase):
    def stream(self, r, req):
        out = b""
        for _ in range(r.randrange(0, 6)):
            k = r.randrange(4)
            if k == 0:
                out += frame(r.randrange(0xA0, 0xB0), r.randbytes(r.randrange(0, 40)))
            elif k == 1:
                out += frame(r.randrange(0x80, 0xA0), u(4, (req + r.randrange(1, 1000)) & 0xFFFFFFFF) + r.randbytes(r.randrange(0, 20)))
            elif k == 2:
                out += frame(r.randrange(0x80, 0xA0), r.randbytes(r.randrange(0, 4)))
            else:
                out += frame(0xB0, u(4, req) [:r.randrange(0, 4)])
        t = r.choice((0x94, 0x8F, 0x93, 0x90, 0xB0, 0xB1, 0x99))
        body = r.randbytes(r.randrange(0, 40)) if t != 0x8F else u(4, edge(r, 32)) + r.randbytes(r.choice((0, 0, 4)))
        return out + frame(t, u(4, req) + body)

    def test_call_reads_frames_as_the_protocol_says(self):
        for case in range(COUNT * 2):
            r = random.Random("%d/frames/%d" % (SEED, case))
            req = r.randrange(1, 1 << 32)
            data = self.stream(r, req)
            for label, m in [("valid", data)] + list(mutants(r, data)):
                want, wpush, wpos = ref_call(m, req)
                got, gpush, gpos = run_call(m, req, random.Random(case))
                where = "seed=%d case=%d (%s) input %s" % (SEED, case, label, m.hex())
                self.assertEqual(got, want, where)
                self.assertEqual(gpush, wpush, where)
                if want[0] != "connection":
                    self.assertEqual(gpos, wpos, "read past the answer: " + where)

    def test_a_failed_hello_closes_the_socket(self):
        ok = u(4, 1) + u(4, 7) + bytes(4) + u(4, 9) + b"\x06"
        for what, stream, want in (
                ("ERROR 8", frame(0x8F, u(4, 1) + u(4, 8)), pc.ServerError),
                ("HELLO_ACK of 5 bytes", frame(0x81, u(4, 1) + bytes(5)), ValueError),
                ("a frame cut short", frame(0x81, ok)[:9], ConnectionError),
                ("no bytes at all", b"", ConnectionError)):
            sock = Stream(stream, random.Random(1))
            with mock.patch.object(pc.socket, "create_connection", return_value=sock):
                with self.assertRaises(want, msg=what) as e:
                    pc.Client("127.0.0.1", 1, "OPENNET-TEST", "x")
            self.assertIs(type(e.exception), want, what)
            self.assertTrue(sock.closed, "the constructor left its socket open after: " + what)


if __name__ == "__main__":
    unittest.main(verbosity=2)
