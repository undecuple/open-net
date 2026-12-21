"""REPLY_TYPE against docs/protocol.md: each control request's reply type is the one its Reply column names.

Section 4.1 lists the requests with their reply's name; section 4.2 gives each reply's type byte. Both are compared as
bytes, so a name the module spells differently (GET_RANKING_ID) does not matter. No server is needed.
"""

import os
import unittest

import psnr_client as pc

HERE = os.path.dirname(os.path.abspath(__file__))
PROTOCOL = os.path.join(HERE, "..", "..", "docs", "protocol.md")
# The stream legs are answered on their own connection, not as a control reply.
STREAM_LEGS = ("STREAM_CONNECT", "STREAM_ACCEPT")


def documented_replies(text):
    """{request byte: reply byte} from sections 4.1 and 4.2, for every request that has a reply."""
    requests, replies, section = {}, {}, ""
    for line in text.splitlines():
        if line.startswith("##"):
            section = line.strip()
        if not line.startswith("| 0x") or section not in ("### 4.1 Requests", "### 4.2 Replies"):
            continue
        cols = line.split("|")
        if len(cols) != 6:
            raise ValueError("unexpected catalogue row: %s" % line)
        code, name = int(cols[1].strip(), 16), cols[2].strip()
        if section == "### 4.2 Replies":
            replies[name] = code
        elif name not in STREAM_LEGS and cols[4].strip() != "none":
            requests[code] = cols[4].strip()
    want = {}
    for code, name in requests.items():
        if name not in replies:
            raise ValueError("request 0x%02X: no reply named %r in section 4.2" % (code, name))
        want[code] = replies[name]
    return want


class ReplyTableTest(unittest.TestCase):
    def test_reply_type_matches_protocol(self):
        with open(PROTOCOL, encoding="utf-8") as f:
            want = documented_replies(f.read())
        self.assertGreater(len(want), 20, "too few control requests found in protocol.md")
        for req, reply in sorted(want.items()):
            self.assertEqual(pc.REPLY_TYPE.get(req), reply,
                             "request 0x%02X: REPLY_TYPE has %r, protocol.md says 0x%02X" % (req, pc.REPLY_TYPE.get(req), reply))
        self.assertEqual(sorted(set(pc.REPLY_TYPE) - set(want)), [], "REPLY_TYPE maps requests protocol.md does not list")


if __name__ == "__main__":
    unittest.main()
