# SPDX-License-Identifier: AGPL-3.0-or-later
"""Loopback fixture for TestPythonClientAuthRelay. No external provider or persistent credentials."""
from pathlib import Path
import socket
import struct
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "client/python"))
import psnr_client as pc

HOST = "127.0.0.1"
TITLE = "OPENNET-TEST"
RELAY = 1 << 5


def probe(sock, client):
    sock.send(b"PSNR\x01" + struct.pack(">II4s", client.user_id, client.token, socket.inet_aton(HOST)))
    expected = b"PSNR\x81" + socket.inet_aton(HOST) + struct.pack(">H", sock.getsockname()[1])
    assert sock.recv(128) == expected


def exchange(source, sender, dest, receiver, payload):
    source.send(b"PSNR\x03" + struct.pack(">III", sender.user_id, sender.token, receiver.user_id) + payload)
    assert dest.recv(128) == b"PSNR\x03" + struct.pack(">I", sender.user_id) + payload


def main(port):
    if not __debug__:
        raise RuntimeError("test requires assertions")
    print("sign-in", flush=True)
    host_pass, guest_pass, connect_only = sys.stdin.buffer.read().splitlines()
    with pc.Client(HOST, port, TITLE, "Host") as host, pc.Client(HOST, port, TITLE, "Guest") as guest:
        assert host.flags & 8 and guest.flags & 8 and not host.token and not guest.token
        assert host.auth(host_pass)
        room = host.create_room(2)["room_id"]
        try:
            guest.join_room(room)
        except pc.ServerError as error:
            assert error.code == pc.E_PASS
        else:
            raise AssertionError("unsigned guest joined")
        token = guest.auth(guest_pass)
        assert token and len(guest.join_room(room)["members"]) == 2
        assert host.caps()[0] & RELAY and guest.caps()[0] & RELAY

        print("probe and relay", flush=True)
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as a, socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as b:
            for sock, player in ((a, host), (b, guest)):
                sock.settimeout(2)
                sock.connect((HOST, port))
                probe(sock, player)
            exchange(a, host, b, guest, b"out")
            exchange(b, guest, a, host, b"back")

            print("remove relay scope", flush=True)
            assert guest.auth(connect_only) == token
            assert not guest.caps()[0] & RELAY and host.caps()[0] & RELAY
            for sock, sender, receiver in ((a, host, guest), (b, guest, host)):
                sock.send(b"PSNR\x03" + struct.pack(">III", sender.user_id, sender.token, receiver.user_id) + b"denied")
                # The server handles UDP serially. Await the next probe before restoring scope.
                # The Go test also requires both sends to increment the missing-pass counter.
                probe(sock, sender)

            print("restore relay scope", flush=True)
            assert guest.auth(guest_pass) == token
            assert guest.caps()[0] & RELAY
            exchange(a, host, b, guest, b"again")
            exchange(b, guest, a, host, b"reply")
        guest.leave_room(room)
        host.leave_room(room)


if __name__ == "__main__":
    main(int(sys.argv[1]))
