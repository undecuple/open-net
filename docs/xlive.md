# The xlive listener

An optional listener that lets Xbox 360 recompilations built for the xlive session protocol find and join sessions
through open-net. It is off unless you turn it on.

It is compatible with the session protocol of [sp00nznet/xlive](https://github.com/sp00nznet/xlive), as documented in its
README. It was written from that protocol description alone, not from that project's code, and it is not part of that
project. The protocol is theirs; credit for it goes to them.

## What it does and does not do

xlive stands in for Xbox Live session discovery: a game registers a session, other copies of the game search for sessions
and join one, and the players then talk to each other directly over the game's own network traffic. This listener is the
session registry part, backed by the same rooms open-net already keeps for PS3 titles.

It does **not** carry any game traffic. The relay and the UDP probes of the main protocol do not apply to xlive players, so
there is no XNet traffic relay yet: players still need the game's own UDP to be reachable between them (a forwarded port, a
LAN or a VPN). A later step may add a relay for it. Nothing here signs a player in either: the listener has no sign-in, so
do not put it on the internet without knowing that anyone who can reach it can register sessions and read the session list.

## Turning it on

| Flag | Variable | Default | What it does |
|---|---|---|---|
| `-xlive ADDR` | `OPEN_NET_XLIVE` | none (off) | A TCP address for the xlive listener. The protocol's own port is 36000, so `-xlive :36000` (everywhere) or `-xlive 127.0.0.1:36000` (this computer only). Unset or empty, nothing listens. |

The setting is new, so it has no `PSNR_` name. Open the TCP port in the firewall like the game port; it needs no UDP.
Starting with an address that is reachable from outside logs a warning, because there is no sign-in.

Nothing is added to the HTTP listener except what `/api/stats`, `/metrics`, `/api/rooms` and the status page show about
sessions (below).

## The protocol, in our words

Packets are binary and big-endian: one byte of type, two bytes of payload length, then the payload. The client speaks first.

| Client sends | Type | Payload |
|---|---|---|
| HELLO | `0x01` | title ID (4), XNADDR (36), name (at most 32 bytes, ends with a NUL byte) |
| REGISTER | `0x03` | XNKID (8), maximum players (1), QoS length (2), QoS data |
| UNREGISTER | `0x04` | empty |
| SEARCH | `0x05` | title ID (4); 0 means the title from HELLO |
| JOIN | `0x06` | XNKID (8) |
| LEAVE | `0x07` | XNKID (8) |
| HEARTBEAT | `0x08` | empty; sent about every 20 seconds |

| Server sends | Type | Payload |
|---|---|---|
| HELLO_ACK | `0x81` | client ID (4) |
| SESSION_LIST | `0x85` | count (2), then for each session: XNKID (8), host XNADDR (36), current players (1), maximum players (1), QoS length (2), QoS data |
| JOIN_ACK | `0x86` | XNKID (8), host XNADDR (36) |
| PLAYER_JOINED | `0x87` | XNKID (8), the joining player's XNADDR (36), the joining player's ID (4); sent to the host |
| PLAYER_LEFT | `0x88` | XNKID (8), the leaving player's ID (4); sent to the host |
| ERROR | `0x8F` | code (4), message (at most 63 bytes) and a NUL byte |

HELLO, REGISTER, UNREGISTER, LEAVE and HEARTBEAT get no reply when they succeed. The error codes are this server's own (the
protocol fixes the layout, not the numbers): 1 bad request, 2 not found, 3 full, 4 limit reached, 5 QoS data too large,
6 session key already in use.

## How it maps onto open-net

- **A client** is an open-net client of the xlive kind once it has said HELLO. It is filed under the title `XL` plus the title
  ID as 8 upper-case hex digits (title `0x4D5307E6` is `XL4D5307E6`), so it can never collide with a PS3 communication ID.
  It counts toward `-max-conns` and `-max-conns-per-addr` like any other connection, and it is not a PS3 player: it holds no
  online ID, takes none, and has no UDP token or notices. Its client ID, the one in HELLO_ACK and PLAYER_JOINED, is the
  ordinary open-net connection counter.
- **REGISTER** makes a room in that title. The client is its owner, the maximum is the maximum players (lowered to
  `-max-room-members`, 16 by default, as for a PS3 room; SESSION_LIST shows the maximum the session got), and the XNKID, the
  host's XNADDR from its HELLO and the QoS data are kept with it. A client has one session; a second REGISTER replaces the
  first. A QoS blob over 512 bytes is an ERROR and changes nothing. Within one title an XNKID belongs to one session at a
  time: a second host that registers a key already in use gets an ERROR.
- **SEARCH** lists the sessions of the asked title that are not full, newest first, at most 64 in a reply. Current players
  counts the host.
- **JOIN** adds the client as a member, answers JOIN_ACK with the host's XNADDR and pushes PLAYER_JOINED to the host. A full
  or unknown session is an ERROR. Joining again changes nothing and is answered again. A client can join as many sessions
  as `-max-player-rooms` allows (the same limit as for rooms).
- **LEAVE, UNREGISTER and a closed connection** remove the membership or the session. A member that goes gives PLAYER_LEFT
  to the host. When a host goes its session ends; the protocol has no message for the other members, so they are not told.
- **Expiry.** A session lasts while its host's connection sends something: a HEARTBEAT or any packet. After 90 seconds
  with no packet the connection is closed, and its session and memberships go with it. Send a HEARTBEAT every 20 seconds.
- **Rooms.** A session is a room: it counts in `-max-rooms`, in `-max-rooms-per-addr` (under the host's address) and in the room limits of `-title-rules`, in the room count of
  `/api/stats`, and it is listed on the status page and in `/api/rooms` with its title and a mark, `"xlive": true` (the
  status page adds " · xlive" to the title). A PS3 client that sends the title string of an xlive title does not find or
  join these rooms with the main protocol.

## Safety

- The length in a packet is checked before anything is read: it can be at most 2048 bytes, and a larger one closes the
  connection. The HELLO and every request are length-checked.
- The first packet must be a valid HELLO; anything else closes the connection. A connection with no HELLO in 10 seconds
  is closed.
- A name is at most 32 bytes up to its NUL. Bytes that are not valid UTF-8 and control characters become U+FFFD. An empty
  name becomes `player` and the client ID.
- The request rate limit of the main protocol, `-max-req-rate`, applies to each connection.
- The XNADDRs are sent only where the protocol sends them (SESSION_LIST, JOIN_ACK, PLAYER_JOINED). They are never shown on
  `/api/rooms`, the status page or `/api/stats`, and never written to the log.
- The listener starts after the game listener and stops with it: on shutdown every connection is closed and every goroutine
  ends.

## What it adds to the status views

- `/api/stats` has `xlive`: `{"connections": N, "sessions": N}`, both 0 when the listener is off. Its connections are also
  in `open_net_connections_open`, and its sessions are also in the room counts.
- `/metrics` has the gauges `open_net_xlive_connections` and `open_net_xlive_sessions`, with no labels.
- A room that is a session has `"xlive": true` in `/api/stats` and `/api/rooms`.

## Not done yet

- No relay for the game's own traffic (see above).
- No sign-in, `-require-pass` or ban list for it: the ban list of the admin API does refuse a banned address at accept.
- No PROXY protocol on this listener: it sees the address of whatever connects to it.
