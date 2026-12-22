"""Tests for psnr_client.py with fake sockets and a real server on loopback.

Set PSNR_SERVER to a built server binary, or run from a checkout with Go installed and the
test builds ./server into a temporary directory. Without either, the tests are skipped.
    python3 client/python/test_psnr_client.py
"""
from collections import deque
import errno
import os
import re
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import psnr_client as pc  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(HERE))
COMM = "OPENNET-TEST"

# The ValueError messages the client's own checks raise; a test names the one it expects, so a
# refusal for another reason (or a bug that happens to raise ValueError) does not pass it.
BLOB = "^blobs are at most 4096 bytes$"
ROOM_CODE = "^a room code is 8 symbols of "
ONLINE_ID = "^online id .*: want 1-16 bytes without NUL$"
SHORT = "^short reply"


def server_env():
    """The environment without server settings (`OPEN_NET_*`, the older `RE_PSN_*` and `PSNR_*`, any case, as
    tools/loopback.py does), so a developer's own settings do not change the server under test."""
    return {key: value for key, value in os.environ.items()
            if not key.upper().startswith(("OPEN_NET_", "RE_PSN_", "PSNR_"))}


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class ServerCase(unittest.TestCase):
    proc = None
    tmp = None

    @classmethod
    def setUpClass(cls):
        binary = os.environ.get("PSNR_SERVER")      # read here; server_env() keeps it from the server itself
        if not binary and shutil.which("go"):
            cls.tmp = tempfile.mkdtemp()
            binary = os.path.join(cls.tmp, "server")
            built = subprocess.run(["go", "build", "-buildvcs=false", "-o", binary, "./server"],
                                   cwd=ROOT, capture_output=True, text=True)
            if built.returncode:  # a broken server is a failure, not a reason to skip (CI has go on PATH)
                shutil.rmtree(cls.tmp, ignore_errors=True)
                raise RuntimeError("server build failed: " + built.stderr[-300:])
        if not binary:
            raise unittest.SkipTest("no PSNR_SERVER and no go on PATH")
        cls.port = free_port()
        cls.proc = subprocess.Popen([binary, "-addr", "127.0.0.1:%d" % cls.port, "-http", "", "-db", "memory"],
                                    env=server_env(), stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(100):
            try:
                socket.create_connection(("127.0.0.1", cls.port), 0.2).close()
                return
            except OSError:
                time.sleep(0.05)
        cls.tearDownClass()
        raise RuntimeError("server did not start")

    @classmethod
    def tearDownClass(cls):
        if cls.proc:
            cls.proc.terminate()
            cls.proc.wait(5)
        if cls.tmp:
            shutil.rmtree(cls.tmp, ignore_errors=True)

    def client(self, name):
        c = pc.Client("127.0.0.1", self.port, COMM, name)
        self.addCleanup(c.close)
        return c


class ClientTest(ServerCase):
    def test_hello_and_caps(self):
        c = self.client("hello_a")
        self.assertGreater(c.user_id, 0)
        self.assertEqual(c.public_ip, "127.0.0.1")
        bits, version = c.caps()
        self.assertEqual(bits & 0xF, 0xF)   # rooms, scores, room codes, peer keys are always on
        self.assertTrue(version)

    def test_same_address_takes_over_name_and_limits(self):
        # The same address with the same name (any case) is a reconnect: the old connection is closed.
        old = self.client("taken_a")
        new = self.client("TAKEN_A")
        self.assertNotEqual(old.user_id, 0)
        self.assertGreater(new.user_id, 0)
        with self.assertRaises(ConnectionError):
            old.call(pc.GET_CAPS)
        with self.assertRaises(ConnectionError):    # a second call on the dead connection, send side
            for _ in range(50):
                old.heartbeat()
                time.sleep(0.01)
        with self.assertRaisesRegex(ValueError, "^'x{17}' is longer than 16 bytes$"):
            pc._name("x" * 17, 16)
        with self.assertRaisesRegex(ValueError, BLOB):
            pc.blob(b"x" * 4097)

    def test_rooms_pushes_and_messages(self):
        a, b = self.client("room_a"), self.client("room_b")
        room = a.create_room(4, external=b"mode=1", internal=b"secret", member_data=b"A")
        self.assertEqual(room["my_member"], 1)
        self.assertEqual(room["owner"], 1)
        self.assertEqual([m["online_id"] for m in room["members"]], ["room_a"])
        total, rooms = b.search_rooms()
        mine = [r for r in rooms if r["room_id"] == room["room_id"]]
        self.assertEqual(len(mine), 1)
        self.assertEqual(mine[0]["external"], b"mode=1")
        self.assertGreaterEqual(total, 1)

        joined = b.join_room(room["room_id"], b"B")
        self.assertEqual(joined["internal"], b"secret")
        self.assertEqual([m["data"] for m in joined["members"]], [b"A", b"B"])
        a.heartbeat(25)
        a.set_room_data(room["room_id"], 0, b"mode=2")     # also makes a read its pushes
        a.room_message(room["room_id"], b"ping")
        a.set_room_data(room["room_id"], 2, struct.pack(">I", 7))
        b.heartbeat()
        b.caps()                      # any call drains pushes into b.pushes
        kinds = [t for t, _ in b.pop_pushes()]
        self.assertEqual(kinds, [0xA3, 0xA4, 0xA3])
        with self.assertRaises(pc.ServerError) as e:
            b.set_room_data(room["room_id"], 0, b"nope")
        self.assertEqual(e.exception.code, pc.E_NOT_OWNER)

        a.kick(room["room_id"], joined["my_member"])
        b.caps()
        self.assertIn(0xA5, [t for t, _ in b.pop_pushes()])
        a.leave_room(room["room_id"])

    def test_missing_room_is_not_found(self):
        c = self.client("missing_a")
        with self.assertRaises(pc.ServerError) as e:
            c.join_room(123456789)
        self.assertEqual(e.exception.code, pc.E_NOT_FOUND)

    def test_scores(self):
        a, b = self.client("score_a"), self.client("score_b")
        self.assertEqual(a.record_score(9, 100, comment=b"first"), 1)
        self.assertEqual(b.record_score(9, 50), 2)
        total, rows = b.get_ranking(9)
        self.assertEqual(total, 2)
        self.assertEqual([(r["rank"], r["online_id"], r["score"]) for r in rows],
                         [(1, "score_a", 100), (2, "score_b", 50)])
        self.assertEqual(rows[0]["comment"], b"first")
        # lower is better on a different board
        self.assertEqual(a.record_score(10, 30, higher_is_better=False), 1)
        self.assertEqual(b.record_score(10, 20, higher_is_better=False), 1)


# A room limit of one under every name the server reads (server/config.go): the current name and both older ones.
PLANTED_SETTINGS = {prefix + "MAX_ROOMS": "1" for prefix in ("OPEN_NET_", "RE_PSN_", "PSNR_")}


class InheritedSettingsTest(ServerCase):
    """Server settings in the test's own environment do not reach the server under test."""

    @classmethod
    def setUpClass(cls):
        with mock.patch.dict(os.environ, PLANTED_SETTINGS):
            super().setUpClass()

    def test_planted_room_limit_is_not_inherited(self):
        a, b = self.client("env_a"), self.client("env_b")
        a.create_room(2)
        try:
            b.create_room(2)
        except pc.ServerError as e:
            self.fail("second room refused (%s): the server took a planted room limit from the environment" % e)


class FakeSocket:
    def __init__(self, send_exc=None, recv_exc=None, recv_chunks=()):
        self.send_exc, self.recv_exc, self.sent = send_exc, recv_exc, []
        self.recv_chunks = deque(recv_chunks)
        self.closed = False

    def sendall(self, data):
        if self.closed:
            raise OSError(errno.EBADF, "socket closed")
        if self.send_exc:
            raise self.send_exc
        self.sent.append(data)

    def recv(self, n):
        if self.closed:
            raise OSError(errno.EBADF, "socket closed")
        if not self.recv_chunks:
            if self.recv_exc:
                raise self.recv_exc
            return b""
        chunk = self.recv_chunks.popleft()
        if isinstance(chunk, OSError):
            raise chunk
        if len(chunk) > n:
            self.recv_chunks.appendleft(chunk[n:])
        return chunk[:n]

    def settimeout(self, t):
        pass

    def close(self):
        self.closed = True


def offline_client(sock):
    c = pc.Client.__new__(pc.Client)
    c.sock, c._req, c.pushes = sock, iter(range(1, 100)), []
    return c


class OfflineTest(unittest.TestCase):
    def test_caps_want(self):
        replies = [struct.pack(">BHIIH", pc.CAPS, 10, req, 1 << 11, 0) for req in range(1, 5)]
        invite = struct.pack(">16sQHHH", b"sender", 0, 0, 0, 0)
        replies.insert(2, struct.pack(">BH", 0xAB, 30) + invite)
        sock = FakeSocket(recv_chunks=replies)
        c = offline_client(sock)
        c.caps()
        c.caps(want=pc.WANT_INVITE)
        c.caps(pc.WANT_NOTICE | pc.WANT_INVITE)
        self.assertEqual(c.pop_pushes(), [(0xAB, invite)])
        c.caps(0)
        self.assertEqual(sock.sent, [struct.pack(">BHI", pc.GET_CAPS, 4, 1),
                                     struct.pack(">BHII", pc.GET_CAPS, 8, 2, 2),
                                     struct.pack(">BHII", pc.GET_CAPS, 8, 3, 3),
                                     struct.pack(">BHII", pc.GET_CAPS, 8, 4, 0)])
        with self.assertRaisesRegex(ValueError, "^unknown GET_CAPS want bits$"):
            c.caps(4)  # reserved

    def test_score_preflight(self):
        sock = FakeSocket(recv_chunks=[struct.pack(">BHII", pc.ERROR, 8, req, 1) for req in range(1, 4)])
        c = offline_client(sock)
        rows = "^want a positive u32 start and 0 to 100 rows$"
        for fn, message in ((lambda **kw: c.record_score(1, 2, comment=bytes(65), **kw), "^comment is at most 64 bytes$"),
                            (lambda **kw: c.get_ranking(1, count=101, **kw), rows),
                            (lambda **kw: c.get_ranking(1, start=0, **kw), rows)):
            with self.assertRaisesRegex(ValueError, message):
                fn(preflight=True)
            with self.assertRaises(pc.ServerError) as e:
                fn()
            self.assertEqual(e.exception.code, pc.E_BAD_REQUEST)
        with self.assertRaisesRegex(ValueError, BLOB):
            c.set_member_data(1, bytes(4097))
        self.assertEqual(len(sock.sent), 3)
        c.call = mock.Mock(return_value=struct.pack(">I", 1))
        self.assertEqual(c.record_score(1, 2, comment=bytes(64), preflight=True), 1)
        c.call.return_value = bytes(6)
        for count in (0, 100):
            self.assertEqual(c.get_ranking(1, count=count, preflight=True), (0, []))
        c.set_member_data(1, bytes(4096))
        self.assertEqual((pc.MAX_SCORE_COMMENT, pc.MAX_RANKING_ROWS, pc.MAX_MEMBER_DATA), (64, 100, 4096))

    def test_old_server_advice(self):
        for method, bit, fallback in ((pc.Client.search_rooms, "CAP_SEARCH_FILTER", "lists every room"),
                                      (pc.Client.record_score, "CAP_SCORE_LATEST", "order 0")):
            self.assertIn("caps()", method.__doc__)
            self.assertIn(bit, method.__doc__)
            self.assertIn(fallback, method.__doc__)
            self.assertNotIn("ERROR 1", method.__doc__)

    def test_system_timeout_is_a_lost_connection(self):
        c = offline_client(FakeSocket(send_exc=OSError(errno.ETIMEDOUT, "timed out")))
        with self.assertRaises(ConnectionError):
            c.heartbeat()
        c = offline_client(FakeSocket(recv_exc=OSError(errno.ETIMEDOUT, "timed out")))
        with self.assertRaises(ConnectionError):
            c.caps()

    def test_own_timeout_stays_a_timeout(self):
        c = offline_client(FakeSocket(send_exc=socket.timeout("timed out")))
        with self.assertRaises(socket.timeout):
            c.heartbeat()
        with self.assertRaises(ConnectionError):
            c.heartbeat()
        c = offline_client(FakeSocket(recv_exc=socket.timeout("timed out")))
        with self.assertRaises(socket.timeout):
            c.caps()

    def assert_partial_reply_timeout_closes_connection(self, split):
        # The first reply's payload can look like a push if read as a new header.
        reply = struct.pack(">BHI", 0x84, 7, 1) + b"\xa0\x00\x00"
        next_reply = struct.pack(">BHI", 0x84, 6, 2) + b"ok"
        sock = FakeSocket(recv_chunks=(reply[:split], socket.timeout("timed out"),
                                       reply[split:] + next_reply),
                          recv_exc=socket.timeout("timed out"))
        c = offline_client(sock)
        with self.assertRaises(socket.timeout):
            c.call(pc.GET_CAPS)
        with self.assertRaises(ConnectionError):
            c.call(pc.GET_CAPS)
        self.assertEqual(len(sock.sent), 1)
        self.assertEqual(c.pop_pushes(), [])

    def test_timeout_in_reply_header_closes_connection(self):
        self.assert_partial_reply_timeout_closes_connection(2)

    def test_timeout_in_reply_body_closes_connection(self):
        self.assert_partial_reply_timeout_closes_connection(7)

    def test_heartbeat_frame_bytes(self):
        s = FakeSocket()
        c = offline_client(s)
        c.heartbeat()
        c.heartbeat(25)
        self.assertEqual(s.sent, [b"\x02\x00\x04\x00\x00\x00\x00",
                                  b"\x02\x00\x06\x00\x00\x00\x00\x00\x19"])


def push_of(c, kind):
    """The payload of the next push of this type, reading from the connection if none is waiting."""
    for _ in range(3):
        for i, (t, payload) in enumerate(c.pushes):
            if t == kind:
                del c.pushes[i]
                return payload
        c.caps()       # any call drains pushes into c.pushes
    raise AssertionError("no push 0x%02X; have %s" % (kind, [hex(t) for t, _ in c.pushes]))


class LaterRequestsTest(ServerCase):
    """The requests added after the first twelve, against the real server."""

    def refused(self, code, fn, *args, **kw):
        with self.assertRaises(pc.ServerError) as e:
            fn(*args, **kw)
        self.assertEqual(e.exception.code, code)

    def test_room_access_and_codes(self):
        a, b, c, d = (self.client(n) for n in ("acc_a", "acc_b", "acc_c", "acc_d"))
        room = a.create_room(3)
        self.assertEqual(a.get_room_access(room["room_id"]), (False, ""))
        self.refused(pc.E_NOT_IN_ROOM, b.set_room_access, room["room_id"], True)
        self.refused(pc.E_NOT_IN_ROOM, b.get_room_access, room["room_id"])
        invite_only, code = a.set_room_access(room["room_id"], True)
        self.assertTrue(invite_only)
        self.assertEqual(pc.normalize_room_code(code), code)
        self.assertEqual(a.set_room_access(room["room_id"], True), (True, code))
        self.assertEqual(b.search_rooms()[1], [])               # not listed
        self.refused(pc.E_NOT_FOUND, b.join_room, room["room_id"])
        alt = code.lower().replace("0", "o").replace("1", "l")
        joined = b.join_by_code(alt, b"B")
        self.assertEqual(joined["room_id"], room["room_id"])
        self.assertEqual(b.get_room_access(room["room_id"]), (True, code))
        # codes that are no code are refused here and never counted as misses by the server
        for bad in ("", "ABC", "ABCDEFGHJ", "UUUUUUUU", "ABCD EFG", "ABCDEFG\0"):
            with self.assertRaisesRegex(ValueError, ROOM_CODE, msg=repr(bad)):
                c.join_by_code(bad)
        with self.assertRaisesRegex(ValueError, BLOB):
            c.join_by_code(code, b"x" * 4097)
        for _ in range(8):
            with self.assertRaisesRegex(ValueError, ROOM_CODE):
                c.join_by_code("ABCDEFG!")
        self.refused(pc.E_NOT_FOUND, c.join_by_code, "ZZZZZZZZ")
        c.join_by_code(code)                                     # the connection still works
        self.refused(pc.E_ROOM_FULL, d.join_by_code, code)
        self.refused(pc.E_NOT_OWNER, b.set_room_access, room["room_id"], False)
        self.assertEqual(a.set_room_access(room["room_id"], False), (False, ""))
        self.refused(pc.E_NOT_FOUND, d.join_by_code, code)

    def test_compat_key(self):
        a, same, other, none, late = (self.client("ck_" + n) for n in ("a", "same", "other", "none", "late"))
        for bad in ("", "k" * 65, "a b", "a\x01b", "a\x7fb", "cl\u00e9"):
            with self.assertRaisesRegex(ValueError, "^a compatibility key is 1-64 bytes, each 0x21-0x7E$", msg=repr(bad)):
                a.set_compat_key(bad)
        a.set_compat_key("b7-3f9a")
        a.set_compat_key("b7-3f9a")                              # the same key again
        self.refused(pc.E_BAD_REQUEST, a.set_compat_key, "other")
        room = a.create_room(4)
        same.set_compat_key("b7-3f9a")
        self.assertEqual([r["room_id"] for r in same.search_rooms()[1]], [room["room_id"]])
        other.set_compat_key("b8-0000")
        self.assertEqual(other.search_rooms()[1], [])
        self.refused(pc.E_INCOMPATIBLE, other.join_room, room["room_id"])
        self.refused(pc.E_INCOMPATIBLE, none.join_room, room["room_id"])
        late.create_room(2)
        self.refused(pc.E_BAD_REQUEST, late.set_compat_key, "late-key")
        _, code = a.set_room_access(room["room_id"], True)
        self.refused(pc.E_INCOMPATIBLE, other.join_by_code, code)
        same.join_by_code(code)
        self.assertEqual(pc.ERROR_NAMES[pc.E_INCOMPATIBLE], "incompatible room")

    def test_member_data_and_lookups(self):
        a, b, c, third = (self.client(n) for n in ("Look_a", "look_b", "look_c", "look_t"))
        pub = a.create_room(2, flags=7, external=b"pub")
        priv = c.create_room(4, external=b"priv")
        c.set_room_access(priv["room_id"], True)
        b.join_room(pub["room_id"], b"b0")
        b.set_member_data(pub["room_id"], b"new")
        payload = push_of(a, 0xAA)
        self.assertEqual(struct.unpack_from(">QH", payload, 0)[0], pub["room_id"])
        self.assertTrue(payload.endswith(b"new"))
        self.refused(pc.E_NOT_IN_ROOM, third.set_member_data, pub["room_id"], b"x")
        with self.assertRaisesRegex(ValueError, BLOB):
            b.set_member_data(pub["room_id"], b"x" * 4097)

        res = third.get_rooms_external([pub["room_id"], 424242, priv["room_id"], pub["room_id"]])
        self.assertEqual([r["found"] for r in res], [True, False, False, True])
        self.assertEqual([r["room_id"] for r in res], [pub["room_id"], 424242, priv["room_id"], pub["room_id"]])
        self.assertEqual((res[0]["owner"], res[0]["current"], res[0]["max"], res[0]["flags"], res[0]["external"]),
                         ("Look_a", 2, 2, 7, b"pub"))
        self.assertEqual(c.get_rooms_external([priv["room_id"]])[0]["external"], b"priv")
        for ids in ([], [1] * 21):
            with self.assertRaisesRegex(ValueError, "^1 to 20 room ids$"):
                third.get_rooms_external(ids)
        self.assertEqual(len(third.get_rooms_external([1] * 20)), 20)

        users = b.get_users(["LOOK_A", "look_c", "nobody", "look_b"])
        self.assertEqual([(u["online"], u["rooms"], u["room_id"]) for u in users],
                         [(True, 1, 0), (False, 0, 0), (False, 0, 0), (True, 1, 0)])
        self.assertEqual([u["online_id"] for u in users], ["LOOK_A", "look_c", "nobody", "look_b"])
        rooms = b.get_users(["look_a", "look_c", "look_b"], with_rooms=True)
        self.assertEqual([u["room_id"] for u in rooms], [pub["room_id"], 0, pub["room_id"]])
        count = "^1 to 20 names$"
        for names, message in (([], count), (["x"] * 21, count), (["a", ""], ONLINE_ID), (["n" * 17], ONLINE_ID),
                               (["a\0b"], ONLINE_ID)):
            with self.assertRaisesRegex(ValueError, message, msg=repr(names)):
                b.get_users(names)
        self.assertEqual(len(b.get_users(["n" * 16])), 1)

    def test_peer_auth(self):
        a, b = self.client("pa_a"), self.client("pa_b")
        self.assertTrue(a.flags & 4)
        self.assertTrue(a.caps()[0] & pc.CAP_PEER_KEYS)
        a.peer_auth()
        b.peer_auth()
        a.peer_auth()                                            # twice changes nothing
        room = a.create_room(2)
        b.join_room(room["room_id"])
        ka, kb = push_of(a, 0xA8), push_of(b, 0xA8)
        self.assertEqual((len(ka), len(kb)), (28, 28))
        self.assertEqual(ka[12:], kb[12:])
        self.assertNotEqual(ka[12:], bytes(16))

    def test_search_filter_and_latest_score(self):
        a, b = self.client("flt_a"), self.client("flt_b")
        bits, _ = a.caps()
        self.assertTrue(bits & pc.CAP_SEARCH_FILTER and bits & pc.CAP_SCORE_LATEST)
        r1, r2 = a.create_room(4, flags=0x10), b.create_room(4, flags=0x30)
        ids = lambda **kw: sorted(r["room_id"] for r in a.search_rooms(count=50, **kw)[1])
        self.assertEqual(ids(flag_mask=0x10, flag_value=0x10), sorted([r1["room_id"], r2["room_id"]]))
        self.assertEqual(ids(flag_mask=0x20, flag_value=0x20), [r2["room_id"]])
        self.assertEqual(ids(flag_mask=0x20, flag_value=0), [r1["room_id"]])
        with self.assertRaisesRegex(ValueError, "^flag_value 0x2 has bits outside flag_mask 0x1$"):
            a.search_rooms(flag_mask=1, flag_value=2)
        with self.assertRaisesRegex(ValueError, "^flag_value needs a flag_mask$"):
            a.search_rooms(flag_value=1)
        # latest score: the later, worse score replaces the better one
        self.assertEqual(a.record_score(30, 90, latest=True), 1)
        self.assertEqual(b.record_score(30, 50, latest=True), 2)
        self.assertEqual(a.record_score(30, 10, latest=True), 2)
        self.assertEqual([r["score"] for r in a.get_ranking(30)[1]], [50, 10])
        self.assertEqual(a.record_score(31, 10, higher_is_better=False, latest=True), 1)
        self.assertEqual(a.record_score(31, 20, higher_is_better=False, latest=True), 1)
        self.assertEqual(a.get_ranking(31)[1][0]["score"], 20)
        self.refused(pc.E_BAD_REQUEST, a.record_score, 30, 1, comment=b"x" * 65)    # the server's limit, as before

    def test_ranking_by_id(self):
        a, b, c = self.client("rk_a"), self.client("rk_b"), self.client("rk_c")
        a.record_score(40, 5)
        b.record_score(40, 9)
        total, rows = c.get_ranking_by_id(40, ["rk_a", "nobody", "rk_b", "RK_B"])
        self.assertEqual(total, 2)
        self.assertEqual([(r["rank"], r["online_id"], r["score"]) for r in rows],
                         [(2, "rk_a", 5), (0, "nobody", 0), (1, "rk_b", 9), (0, "RK_B", 0)])   # one per name, case-sensitive
        self.assertEqual(c.get_ranking_by_id(40, [])[1], [])
        for names, message in ((["x"] * 101, "^at most 100 names$"), (["n" * 17], ONLINE_ID), ([""], ONLINE_ID)):
            with self.assertRaisesRegex(ValueError, message):
                c.get_ranking_by_id(40, names)
        self.refused(pc.E_BAD_REQUEST, c.get_ranking, 40, start=0)                 # the server answers these, as before
        self.refused(pc.E_BAD_REQUEST, c.get_ranking, 40, count=101)

    def test_invites(self):
        a, b = self.client("inv_a"), self.client("inv_b")
        self.assertTrue(a.caps()[0] & pc.CAP_INVITES)
        b.caps(pc.WANT_INVITE)
        b.caps()  # omission leaves the subscription alone
        a.send_invite("inv_b", subject=b"s" * 54, body=b"b" * 512, data=b"d" * 1024)   # exactly the limits
        self.assertEqual(push_of(b, 0xAB), struct.pack(">16sQ", b"inv_a", 0) +
                         pc.blob(b"s" * 54) + pc.blob(b"b" * 512) + pc.blob(b"d" * 1024))
        b.caps(0)
        a.send_invite("inv_b")
        b.caps()
        self.assertNotIn(0xAB, [t for t, _ in b.pop_pushes()])
        for kw, message in (({"subject": b"s" * 55}, "^invite subject is at most 54 bytes$"),
                            ({"body": b"b" * 513}, "^invite body is at most 512 bytes$"),
                            ({"data": b"d" * 1025}, "^invite data is at most 1024 bytes$")):
            with self.assertRaisesRegex(ValueError, message):
                a.send_invite("inv_b", **kw)
        for to in ("", "t" * 17):
            with self.assertRaisesRegex(ValueError, ONLINE_ID):
                a.send_invite(to)
        self.refused(pc.E_NOT_IN_ROOM, a.send_invite, "inv_b", room_id=999)

    def test_auth_without_pass_settings(self):
        a = self.client("auth_a")
        self.refused(pc.E_BAD_REQUEST, a.auth, b"x")           # this server has no pass settings
        for bad in (b"", b"x" * 2049):
            with self.assertRaisesRegex(ValueError, "^a pass is 1 to 2048 bytes$"):
                a.auth(bad)


class ReplyParserTest(unittest.TestCase):
    """What a client does with reply bytes a server should never send."""

    def test_reply_of_another_type_is_refused(self):
        """GET_CAPS answered by OK (0x93) with the right request id: before the reply-type check this decoded as CAPS."""
        import socket as _s
        a, b = _s.socketpair()
        try:
            c = pc.Client.__new__(pc.Client)
            c.sock, c._req, c.pushes = a, iter([7]), []
            b.sendall(struct.pack(">BH", 0x93, 4) + struct.pack(">I", 7))
            with self.assertRaisesRegex(ValueError, "^reply type 0x93 to request 0x04, want 0x94$"):
                c.call(pc.GET_CAPS)
            b.sendall(struct.pack(">BH", 0x94, 6) + struct.pack(">I", 8) + b"\x00\x00")
            c._req = iter([8])
            self.assertEqual(c.call(pc.GET_CAPS), b"\x00\x00")   # the right type still passes
        finally:
            a.close()
            b.close()

    def test_room_access(self):
        self.assertEqual(pc.parse_room_access(b"\x01K7M2Q9XA"), (True, "K7M2Q9XA"))
        self.assertEqual(pc.parse_room_access(b"\x00" + bytes(8)), (False, ""))
        size, mode = "^bad ROOM_ACCESS reply$", "^bad ROOM_ACCESS reply: code does not match mode$"
        for bad, message in ((b"", size), (b"\x01K7M2Q9X", size), (b"\x01K7M2Q9XAB", size), (b"\x02K7M2Q9XA", size),
                             (b"\0K7M2Q9XA", mode), (bytes(8) + b"A", mode), (b"\x01" + bytes(8), mode),
                             (b"\x0186\x001R250", mode)):
            with self.assertRaisesRegex(ValueError, message, msg=repr(bad)):
                pc.parse_room_access(bad)

    def entry(self, rid, found, extra=b""):
        return struct.pack(">QB", rid, found) + extra

    def test_rooms_external(self):
        found = struct.pack(">16sBBI", b"own", 1, 4, 9) + pc.blob(b"x")
        ok = b"\x02" + self.entry(5, 1, found) + self.entry(6, 0)
        res = pc.parse_rooms_external(ok, [5, 6])
        self.assertEqual((res[0]["owner"], res[0]["external"], res[1]["found"]), ("own", b"x", False))
        count, entry = "^bad ROOMS_EXTERNAL reply: count$", "^bad ROOMS_EXTERNAL reply: entry for room 5$"
        for name, p, ids, message in (("count byte 3 over two entries", b"\x03" + ok[1:], [5, 6], count),
                                      ("count byte 1 over two entries", b"\x01" + ok[1:], [5, 6], count),
                                      ("fewer results", ok, [5, 6, 7], count), ("more results", ok, [5], count),
                                      ("order", ok, [6, 5], entry), ("found byte 2", b"\x01" + self.entry(5, 2), [5], entry),
                                      ("truncated", ok[:-3], [5, 6], SHORT),
                                      ("trailing byte", ok + b"\0", [5, 6], "^bad ROOMS_EXTERNAL reply: trailing bytes$"),
                                      ("empty", b"", [5], count)):
            with self.assertRaisesRegex(ValueError, message, msg=name):
                pc.parse_rooms_external(p, ids)

    def user(self, name, online, count, room=None):
        return struct.pack(">16sBB", name.encode(), online, count) + (b"" if room is None else struct.pack(">Q", room))

    def test_users(self):
        names = ["alice", "bob"]
        plain = self.user("alice", 1, 2) + self.user("bob", 0, 0)
        withroom = self.user("alice", 1, 2, 77) + self.user("bob", 0, 0, 0)
        self.assertEqual(pc.parse_users(plain, names, False)[0], {"online_id": "alice", "online": True, "rooms": 2, "room_id": 0})
        self.assertEqual(pc.parse_users(withroom, names, True)[0]["room_id"], 77)
        self.assertEqual(pc.parse_users(plain, names, True)[0]["room_id"], 0)     # a server without the room id
        size = "^bad USERS reply: %d bytes for 2 names$"
        entry = "^bad USERS reply: entry 0$"
        for name, p, rooms, message in (("26 for a plain request", withroom, False, size % 52),
                                        ("a byte too many", plain + b"\0", False, size % 37),
                                        ("a byte too few", plain[:-1], False, size % 35),
                                        ("other names", self.user("bob", 1, 1) + self.user("alice", 0, 0), False, entry),
                                        ("online byte 2", self.user("alice", 2, 1) + self.user("bob", 0, 0), False, entry),
                                        ("nothing", b"", False, size % 0),
                                        ("mixed sizes", self.user("alice", 1, 2, 77) + self.user("bob", 0, 0), True,
                                         size % 44)):
            with self.assertRaisesRegex(ValueError, message, msg=name):
                pc.parse_users(p, names, rooms)

    # ---- found by test_decoder_fuzz.py: each case names the input that failed -----------------------------------------

    @staticmethod
    def stub(reply):
        c = offline_client(FakeSocket())
        c.call = lambda t, body=b"": reply
        return c

    def test_fixed_text_fields_are_cut_at_the_first_nul(self):
        # docs/protocol.md section 2: a [n] field is cut at the first NUL. The client cut only trailing NULs.
        users = b"a\0junk".ljust(16, b"\0") + b"\x01\x02"
        self.assertEqual(pc.parse_users(users, ["a"], False)[0]["online_id"], "a")
        member = struct.pack(">HI16s4sHB", 1, 2, b"ab\0cd".ljust(16, b"\0"), bytes(4), 0, 1) + pc.blob(b"")
        self.assertEqual(pc.parse_member(member, 0)[0]["online_id"], "ab")
        entry = struct.pack(">Q16sBBI", 5, b"ow\0ner".ljust(16, b"\0"), 1, 2, 3) + pc.blob(b"")
        self.assertEqual(self.stub(struct.pack(">HH", 1, 1) + entry).search_rooms()[1][0]["owner"], "ow")
        row = struct.pack(">I16sq", 1, b"x\0y".ljust(16, b"\0"), 9) + pc.blob(b"") + struct.pack(">Q", 0)
        self.assertEqual(self.stub(struct.pack(">IH", 1, 1) + row).get_ranking(1)[1][0]["online_id"], "x")

    def test_fixed_text(self):
        raw, want = "Zoë\x01\x1f\x7f", "Zoë???"
        name = (raw.encode() + b"\0junk").ljust(16, b"\0")
        member = bytes(6) + name + bytes(7) + pc.blob(b"\x01")
        self.assertEqual(pc.parse_member(member, 0)[0]["online_id"], want)
        self.assertEqual(pc.parse_member(member, 0)[0]["data"], b"\x01")
        room = struct.pack(">HHQ", 1, 1, 2) + name + bytes(8)
        self.assertEqual(self.stub(room).search_rooms()[1][0]["owner"], want)
        users = name + bytes(2)
        self.assertEqual(pc.parse_users(users, [raw], False)[0]["online_id"], want)
        row = struct.pack(">IHI", 0, 1, 0) + name + bytes(18)
        self.assertEqual(self.stub(row).get_ranking_by_id(1, [raw])[1][0]["online_id"], want)
        with self.assertRaisesRegex(ValueError, "^bad USERS reply: entry 0$"):
            pc.parse_users(users, [want], False)
        with self.assertRaisesRegex(ValueError, "^bad RANKING reply: rows do not answer the names asked$"):
            self.stub(row).get_ranking_by_id(1, [want])
        self.assertEqual(pc.parse_room_access(b"\x01AB\x01\x1f\x7f\xffCD"), (True, "AB????CD"))

    def test_recorded_rank(self):
        with self.assertRaisesRegex(ValueError, "^bad SCORE_RECORDED reply: rank 0$"):
            self.stub(bytes(4)).record_score(1, 2)
        self.assertEqual(self.stub(struct.pack(">I", 1)).record_score(1, 2), 1)

    def test_short_replies_are_a_value_error(self):
        # Each of these raised struct.error or IndexError.
        member = struct.pack(">HI16s4sHB", 1, 2, b"m".ljust(16, b"\0"), bytes(4), 0, 1) + pc.blob(b"")
        joined = struct.pack(">QHHBI", 7, 1, 1, 4, 0) + pc.blob(b"") + pc.blob(b"") + b"\x01" + member
        self.assertEqual(self.stub(joined).join_room(7)["members"][0]["online_id"], "m")
        for name, fn, bad in (
                ("CAPS of 0 bytes", lambda c: c.caps(), b""),
                ("CAPS with a version blob cut", lambda c: c.caps(), b"\0\0\0\x01\0\x05ab"),
                ("ROOM_JOINED of 0 bytes", lambda c: c.join_room(7), b""),
                ("ROOM_JOINED without its member count byte", lambda c: c.join_room(7), joined[:17 + 2 + 2]),
                ("ROOM_JOINED with a member cut", lambda c: c.join_room(7), joined[:-1]),
                ("ROOM_LIST of 3 bytes", lambda c: c.search_rooms(), b"\0\0\0"),
                ("ROOM_LIST naming one entry, none sent", lambda c: c.search_rooms(), struct.pack(">HH", 1, 1)),
                ("SCORE_RECORDED of 3 bytes", lambda c: c.record_score(1, 2), b"\0\0\0")):
            with self.assertRaisesRegex(ValueError, SHORT, msg=name) as e:
                fn(self.stub(bad))
            self.assertIs(type(e.exception), ValueError, name)

    def test_short_error_reply_is_a_value_error(self):
        for n in range(4):
            c = offline_client(FakeSocket(recv_chunks=(struct.pack(">BHI", 0x8F, 4 + n, 1) + bytes(n),)))
            with self.assertRaisesRegex(ValueError, "^short ERROR reply$"):
                c.call(pc.GET_CAPS)

    def test_failed_hello_closes_the_socket(self):
        # ERROR 8 (name taken), a HELLO_ACK of 5 bytes and a connection that ends mid-reply all left the socket open.
        ok = struct.pack(">IIIIB", 1, 7, 0, 9, 6)
        for what, stream, want, message in (
                ("ERROR 8", struct.pack(">BHII", 0x8F, 8, 1, 8), pc.ServerError, re.escape("server error 8 (name taken)")),
                ("HELLO_ACK of 5 bytes", struct.pack(">BHI", 0x81, 9, 1) + bytes(5), ValueError, SHORT),
                ("a reply cut short", struct.pack(">BH", 0x81, 21) + ok[:6], ConnectionError,
                 "^connection closed by the server$")):
            sock = FakeSocket(recv_chunks=(stream,))
            with mock.patch.object(pc.socket, "create_connection", return_value=sock):
                with self.assertRaisesRegex(want, message, msg=what):
                    pc.Client("127.0.0.1", 1, COMM, "x")
            self.assertTrue(sock.closed, what)

    def test_ranking_by_id_must_answer_the_names(self):
        def row(name, rank=1):
            return struct.pack(">I16sq", rank, name.encode().ljust(16, b"\0"), 5) + pc.blob(b"") + struct.pack(">Q", 0)
        head = lambda n: struct.pack(">IH", 2, n)
        ok = head(2) + row("a") + row("b", 2)
        self.assertEqual([r["online_id"] for r in self.stub(ok).get_ranking_by_id(1, ["a", "b"])[1]], ["a", "b"])
        count, rows = "^bad RANKING reply: count$", "^bad RANKING reply: rows do not answer the names asked$"
        for what, reply, message in (("one row for two names", head(1) + row("a"), count),
                                     ("three rows for two names", head(3) + row("a") + row("b") + row("c"), count),
                                     ("rows in the other order", head(2) + row("b") + row("a"), rows),
                                     ("another name (case differs)", head(2) + row("A") + row("b"), rows)):
            with self.assertRaisesRegex(ValueError, message, msg=what):
                self.stub(reply).get_ranking_by_id(1, ["a", "b"])

    def test_auth_token_reply(self):
        self.assertIsNone(self.stub(b"").auth(b"p"))
        c = self.stub(struct.pack(">I", 0xABCDEF01) + b"extra")      # bytes after the last field are ignored, as in other OKs
        self.assertEqual(c.auth(b"p"), 0xABCDEF01)
        self.assertEqual(c.token, 0xABCDEF01)
        with self.assertRaisesRegex(ValueError, "^short OK reply: a token is 4 bytes$"):   # cut short, not "no token"
            self.stub(b"\x01\x02").auth(b"p")


    def test_normalize_room_code(self):
        self.assertEqual(pc.normalize_room_code("k7m2q9xa"), "K7M2Q9XA")
        self.assertEqual(pc.normalize_room_code("OIL0O1IL"), "01100111")
        for bad in ("", "K7M2Q9X", "K7M2Q9XAB", "K7M2Q9XU", "K7M2Q9X!", "K7M2 9XA", "\uff2b" * 8,
                    "AAAAAAAß", "AAAAAAAı"):
            self.assertIsNone(pc.normalize_room_code(bad), bad)
        c = offline_client(FakeSocket())
        with self.assertRaisesRegex(ValueError, ROOM_CODE):
            c.join_by_code("AAAAAAAß", b"x")
        self.assertEqual(c.sock.sent, [])

    def test_request_bytes(self):
        """The exact request bodies, with the call replaced: no server needed."""
        sent = []
        replies = {0x11: struct.pack(">HH", 0, 0), 0x20: struct.pack(">I", 1)}

        def call(t, body=b""):
            sent.append((t, body))
            return replies.get(t, b"")
        c = offline_client(FakeSocket())
        c.call = call
        c.set_compat_key("ab")
        c.peer_auth()
        c.search_rooms(1, 2, flag_mask=0xF0, flag_value=0x30)
        c.search_rooms(1, 2)
        c.record_score(7, -5, higher_is_better=False, latest=True)
        c.record_score(7, 5)
        c.send_invite("bob", 9, b"s", b"", b"d")
        replies[0x1C] = b"a".ljust(16, b"\0") + b"\x00\x00"
        c.get_users(["a"])
        replies[0x1C] += bytes(8)
        c.get_users(["a"], with_rooms=True)
        n = len(sent)
        for call_, message in ((lambda: c.get_users(["a\0b"]), ONLINE_ID), (lambda: c.send_invite("a\0b"), ONLINE_ID),
                               (lambda: c.get_ranking_by_id(1, ["a\0b"]), ONLINE_ID),
                               (lambda: c.get_rooms_external([]), "^1 to 20 room ids$"),
                               (lambda: c.join_by_code("ABCDEFG!"), ROOM_CODE)):
            with self.assertRaisesRegex(ValueError, message):
                call_()
        self.assertEqual(len(sent), n, "a refused request was sent")
        self.assertEqual(sent, [
            (0x06, b"\x00\x02ab"), (0x03, b""),
            (0x11, struct.pack(">HHII", 1, 2, 0xF0, 0x30)), (0x11, struct.pack(">HH", 1, 2)),
            (0x20, struct.pack(">IBq", 7, 3, -5) + b"\x00\x00"), (0x20, struct.pack(">IBq", 7, 0, 5) + b"\x00\x00"),
            (0x1D, b"bob".ljust(16, b"\0") + struct.pack(">Q", 9) + b"\x00\x01s\x00\x00\x00\x01d"),
            (0x1C, b"\x01" + b"a".ljust(16, b"\0")), (0x1C, b"\x01" + b"a".ljust(16, b"\0") + b"\x01"),
        ])


if __name__ == "__main__":
    unittest.main(verbosity=2)
