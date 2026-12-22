# Protocol specification

**Status of this memo.** The open-net project maintains this specification alongside the reference server.
It has no IETF publication status or RFC number. Cite the repository commit when comparing implementations.

This document describes the main game protocol. Use the [API guide](api.md) for examples and the
[architecture overview](architecture.md) to choose an adapter. Other listeners have their own protocols.
If an implementation and this page disagree, report the message, expected result and observed result with
a minimal example using synthetic data. Follow [the private reporting process](../SECURITY.md) for sensitive concerns.

## Contents

- [1. Status and scope](#1-status-and-scope)
- [2. Conventions](#2-conventions)
- [3. Framing](#3-framing)
- [4. Message catalogue](#4-message-catalogue)
- [5. Connection state machine](#5-connection-state-machine)
- [6. Session messages](#6-session-messages)
- [7. Rooms](#7-rooms)
- [8. Scores](#8-scores)
- [9. UDP](#9-udp)
- [10. Relay](#10-relay)
- [11. Errors](#11-errors)
- [12. Limits](#12-limits)
- [13. Versioning and compatibility](#13-versioning-and-compatibility)
- [14. Security considerations](#14-security-considerations)
- [15. Conformance](#15-conformance)
- [16. What this page does not cover](#16-what-this-page-does-not-cover)
- [17. References](#17-references)
- [Appendix A. Worked bytes](#appendix-a-worked-bytes)

## 1. Status and scope

This specification covers TCP frames, UDP control packets and relay traffic at this revision.
A source build can include changes beyond the release named in [VERSION](../VERSION).
Discover optional features with [GET_CAPS](#63-get_caps-0x04) before using them.

The HTTP status page, `/api/stats`, [admin API](admin-api.md), PROXY protocol header and
[desktop broker](app-framework-api.md) are outside this specification. Server settings appear here
when they affect what a client sends or receives.

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT
RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14
\[[RFC2119](#171-normative-references)\] \[[RFC8174](#171-normative-references)\] when, and only when, they appear in all
capitals, as shown here. MUST and MUST NOT state requirements and prohibitions. SHOULD and SHOULD NOT allow exceptions
when the implementer understands and weighs the consequences. MAY marks an option.
Lowercase words have their ordinary meanings.

Client requirements apply to programs that connect using this protocol. Server requirements apply to
implementations that answer them. The field layouts and state transitions define how to interoperate.
Where this page describes the reference server’s behavior without a requirement word, a compatible
server SHOULD behave the same way.

**Reading the tables**

- **(untested)** the behavior is read from the source and no test in the repository pins it, see [section 15](#15-conformance).
- A flag in backticks, such as `-relay`, is a server setting. See [running.md](running.md).

## 2. Conventions

- Every integer is big-endian. `u8`, `u16`, `u32` and `u64` are unsigned; `s64` is two's complement in 8 bytes.
- `[n]` is a fixed field of `n` bytes, padded with NUL (0x00). A reader takes the `n` bytes and cuts at the first NUL. A
  value that fills all `n` bytes has no terminator. The server checks no character set. A client SHOULD send printable
  ASCII only; the C client replaces bytes outside 0x20 to 0x7E with `?` when it copies a name out of a reply.
- `blob` is `u16 length` followed by that many bytes. A blob may be empty.
- `ip [4]` is an IPv4 address in network order. The protocol carries no IPv6 address (see [section 9.5](#95-ipv6)).
- `req` is a `u32` request id. The client chooses it and the server echoes it in the reply. The server does not check
  that ids are unique and accepts 0. A client SHOULD NOT use 0, because the C client reserves it to mean "push".
- A "title" is the 12-byte `comm_id` a client gives in HELLO. Rooms, scores and relay permission are all scoped to it.
- A "player" is a registered connection. It has a `user_id` and a `token` (see [6.1](#61-hello-0x01)). The server takes
  the `user_id` from a counter over every accepted connection, from 1, for the life of the process: connections that
  never say HELLO and stream legs use up ids too. Ids are unique and nonzero but not dense, and a player's first id is
  not necessarily 1.

## 3. Framing

One TCP connection carries a stream of frames:

```text
u8 type | u16 length | payload (length bytes)
```

`length` counts the payload only. The largest payload is 65535 bytes, so the largest frame is 65538 bytes. A sender
MUST NOT send more; a `u16` cannot declare it.

Requests (client to server) and replies (server to client) start their payload with `req u32`. Pushes (server to client,
types 0xA0 to 0xAF) have no `req` and start with their own fields. The "after req" columns below do not repeat the
`req`; the "payload" columns do count it.

A reply answers a request only if it echoes `req` and its type is ERROR or the type in the
[Reply column](#41-requests). The [reply catalogue](#42-replies) gives the type bytes. HEARTBEAT has no reply.

A server reads `req` first. A request whose payload is shorter than 4 bytes is dropped: no reply, no error, the
connection stays open, and the frame still counts toward the request rate limit (untested). A client SHOULD drop a
reply frame (type 0x80 or higher, not 0xA0 to 0xAF) whose payload is shorter than 4 bytes; a server MUST NOT send one.

A client SHOULD send only the fields listed for the request. Most handlers ignore bytes after the last field.
AUTH refuses any bytes after the pass. Two requests use the remaining length to decide whether an option is present:

- SEARCH_ROOMS reads the filter only with exactly 8 bytes after `max`. A ninth byte turns the filter off.
- GET_USERS reads `flags` only with exactly 1 byte after the names. A second byte gives plain USERS entries.

HEARTBEAT reads `rtt_ms` with at least 2 bytes after `req`, and GET_CAPS reads `want` with at least 4. Both ignore the rest.

A client MUST ignore push types it does not know. A client MUST ignore bits it does not know in HELLO_ACK `flags`, ROUTE
`flags` and CAPS `bits`.

## 4. Message catalogue

### 4.1 Requests

The first column is the type byte. Replies are listed in [4.2](#42-replies).

| Type | Name | After `req` | Reply |
|---|---|---|---|
| 0x01 | HELLO | `comm_id [12]` `online_id [16]` `p2p_port u16` | HELLO_ACK |
| 0x02 | HEARTBEAT | optional `rtt_ms u16` | none |
| 0x03 | PEER_AUTH | none | OK |
| 0x04 | GET_CAPS | none, or `want u32` | CAPS |
| 0x05 | AUTH | `version u8` `pass blob` | OK |
| 0x06 | SET_COMPAT_KEY | `key blob` | OK |
| 0x10 | CREATE_ROOM | `max u8` `flags u32` `external blob` `internal blob` `member_data blob` | ROOM_JOINED |
| 0x11 | SEARCH_ROOMS | `start u16` `max u16`, then optionally `flag_mask u32` `flag_value u32` (GET_CAPS bit 12) | ROOM_LIST |
| 0x12 | JOIN_ROOM | `room_id u64` `member_data blob` | ROOM_JOINED |
| 0x13 | LEAVE_ROOM | `room_id u64` | OK |
| 0x14 | SET_ROOM_DATA | `room_id u64` `which u8` `data blob` | OK |
| 0x15 | ROOM_MESSAGE | `room_id u64` `to u16` `data blob` | OK |
| 0x16 | KICK_MEMBER | `room_id u64` `member_id u16` | OK |
| 0x17 | SET_ROOM_ACCESS | `room_id u64` `mode u8` | ROOM_ACCESS |
| 0x18 | JOIN_BY_CODE | `code [8]` `member_data blob` | ROOM_JOINED |
| 0x19 | GET_ROOM_ACCESS | `room_id u64` | ROOM_ACCESS |
| 0x1A | SET_MEMBER_DATA | `room_id u64` `member_data blob` | OK |
| 0x1B | GET_ROOMS_EXTERNAL | `count u8` then `count` x `room_id u64` | ROOMS_EXTERNAL |
| 0x1C | GET_USERS | `count u8` then `count` x `online_id [16]`, then optionally `flags u8` (GET_CAPS bit 14) | USERS |
| 0x1D | SEND_INVITE | `to [16]` `room_id u64` `subject blob` `body blob` `data blob` | OK |
| 0x20 | RECORD_SCORE | `board u32` `order u8` `score s64` `comment blob` | SCORE_RECORDED |
| 0x21 | GET_RANKING | `board u32` `start u32` `count u16` | RANKING |
| 0x22 | GET_RANKING_BY_ID | `board u32` `n u16` then `n` x `online_id [16]` | RANKING |
| 0x30 | STREAM_CONNECT | `user_id u32` `token u32` `to_user u32` `vport u16` | STREAM_READY (first frame of a new connection only) |
| 0x31 | STREAM_ACCEPT | `user_id u32` `token u32` `stream_id u32` | STREAM_READY (first frame of a new connection only) |

Any failed request is answered with ERROR (0x8F) with the same `req`, except where [section 3](#3-framing) or the
request's own section says there is no reply.

### 4.2 Replies

| Type | Name | After `req` | Payload bytes |
|---|---|---|---|
| 0x81 | HELLO_ACK | `user_id u32` `public_ip [4]` `token u32` `flags u8` | 17 |
| 0x8F | ERROR | `code u32` | 8 |
| 0x90 | ROOM_JOINED | `room_id u64` `my_member u16` `owner u16` `max u8` `flags u32` `external blob` `internal blob` `count u8` then `count` x member | 26 + blobs + members |
| 0x91 | ROOM_LIST | `total u16` `count u16` then `count` x entry | 8 + entries |
| 0x93 | OK | none; in answer to an AUTH under connect mode also `token u32` | 4 (8 for that AUTH) |
| 0x94 | CAPS | `bits u32` `version blob` | 10 + length of version |
| 0x96 | STREAM_READY | none | 4 |
| 0x97 | ROOM_ACCESS | `mode u8` `code [8]` | 13 |
| 0x98 | ROOMS_EXTERNAL | `count u8` then `count` x result | 5 + results |
| 0x99 | USERS | `count` x user (no count field) | 4 + 18 x count, or 4 + 26 x count with the GET_USERS flag ([7.6](#76-matching2-calls)) |
| 0xB0 | SCORE_RECORDED | `rank u32` | 8 |
| 0xB1 | RANKING | `total u32` `count u16` then `count` x row | 10 + rows |

`member` (inside ROOM_JOINED and MEMBER_JOINED): `member_id u16` `user_id u32` `online_id [16]` `ip [4]` `p2p_port u16`
`owner u8` `data blob`. It is 29 bytes plus the blob, 31 with the blob's length field.

`entry` (ROOM_LIST): `room_id u64` `owner online_id [16]` `cur u8` `max u8` `flags u32` `external blob`.

`result` (ROOMS_EXTERNAL): `room_id u64` `found u8`, and when `found` is 1 also `owner online_id [16]` `cur u8` `max u8`
`flags u32` `external blob` (the fields of an `entry` after its `room_id`). It is 9 bytes when `found` is 0, else 33 plus
the blob.

`user` (USERS): `online_id [16]` (as requested) `online u8` (0 or 1) `in_room_count u8`. It is 18 bytes. When the
GET_USERS request sets flags bit 0 (GET_CAPS bit 14), every `user` also carries `room_id u64` and is 26 bytes
([7.6](#76-matching2-calls)).

`row` (RANKING): `rank u32` `online_id [16]` `score s64` `comment blob` `recorded_unix u64` (whole Unix seconds).

Types 0x92, 0x95 and 0x9A to 0x9F are unassigned.

HELLO_ACK `flags`:

| Bit | Value | Set when |
|---|---|---|
| 0 | 0x01 | `-relay` is on, the title is not in `-no-peer-titles` and its `-title-rules` entry sets neither `peer` nor `relay` false |
| 1 | 0x02 | always |
| 2 | 0x04 | always: the server issues peer keys |
| 3 | 0x08 | `-require-pass connect` is on; `token` is then 0 |
| 4 to 7 | | never set today |

A server with no optional settings answers 0x06.

### 4.3 Pushes

Sent by the server with no request. They carry no `req`.

| Type | Name | Layout | Payload bytes |
|---|---|---|---|
| 0xA1 | MEMBER_JOINED | `room_id u64` `member` | 8 + member |
| 0xA2 | MEMBER_LEFT | `room_id u64` `member_id u16` `owner u16` | 12 |
| 0xA3 | ROOM_DATA | `room_id u64` `which u8` `data blob` | 11 + data |
| 0xA4 | ROOM_MSG | `room_id u64` `from u16` `to u16` `data blob` | 14 + data |
| 0xA5 | KICKED | `room_id u64` | 8 |
| 0xA6 | STREAM_OFFER | `stream_id u32` `from_user u32` `vport u16` | 10 |
| 0xA7 | ROUTE | `room_id u64` `user u32` `flags u8` | 13 |
| 0xA8 | PEER_KEY | `room_id u64` `user u32` `key [16]` | 28 |
| 0xA9 | NOTICE | `seconds u32` `text blob` | 6 + text (7 to 206) |
| 0xAA | MEMBER_DATA | `room_id u64` `member_id u16` `member_data blob` | 12 + data |
| 0xAB | INVITE | `from [16]` `room_id u64` `subject blob` `body blob` `data blob` | 30 + subject + body + data |

ROUTE `flags` bit 0: a stream to that user goes through the relay. NOTICE is sent only to a client that asked for it
([6.6](#66-notice-0xa9)). MEMBER_DATA goes to the other members after a SET_MEMBER_DATA; the sender gets OK ([7.6](#76-matching2-calls)). INVITE is sent only to a client that asked for it ([7.7](#77-invites)). Types 0xA0 and 0xAC to 0xAF are unassigned. A client
SHOULD treat any type from 0xA0 to 0xAF as a push with no `req`, and any other type as a reply with one.

### 4.4 Type map

| Range | Use |
|---|---|
| 0x01 to 0x06 | session requests |
| 0x10 to 0x1D | room requests |
| 0x20 to 0x22 | score requests |
| 0x30 to 0x31 | stream legs |
| 0x81, 0x8F | HELLO_ACK, ERROR |
| 0x90 to 0x91, 0x93 to 0x94, 0x96 to 0x99 | room, OK, caps and stream replies (0x92 and 0x95 are unassigned) |
| 0xA1 to 0xAB | pushes |
| 0xB0 to 0xB1 | score replies |

A request type the server does not know, and a reply or push type sent to it as a request, gets ERROR 1 after HELLO and
ERROR 7 before HELLO. Under connect mode, before AUTH, it gets ERROR 10. The server does not close the connection.

## 5. Connection state machine

```text
accept
  |  caps at accept: -max-conns, -max-conns-per-addr (IPv6 counts as its /64),
  |  under connect mode the unsigned caps, and an address banned in the -admin-ban-file list.
  |  Over a cap, or when banned, the connection is closed, no reply.
  |  A PROXY header comes first when the server is configured for one.
  v
[NEW]
  | first frame is 0x30 or 0x31 ......... [STREAM LEG], see section 10
  | HEARTBEAT, or any request but HELLO ... ERROR 7, state unchanged
  | HELLO, comm_id empty ................. ERROR 1, state unchanged (HELLO may be retried)
  | HELLO, comm_id DEVL... not allowed .... ERROR 1, state unchanged (6.1)
  | HELLO, name held from another address  ERROR 8, state unchanged (normal mode; see 6.5 for connect mode)
  v
  +-- normal mode ----------------------------+   +-- connect mode (-require-pass connect) --+
  | HELLO registers the player, HELLO_ACK     |   | HELLO parks the names and port only;     |
  |  [REGISTERED]                             |   | HELLO_ACK has token 0 and flag bit 3.    |
  |                                           |   |  [HELLO SEEN]                            |
  |                                           |   |  only AUTH, HEARTBEAT, GET_CAPS answered;|
  |                                           |   |  anything else ERROR 10; 30 s from accept|
  |                                           |   | AUTH ok: name check, register, listed,   |
  |                                           |   |  OK carries token                        |
  |                                           |   |  [REGISTERED]                            |
  +-------------------------------------------+   +------------------------------------------+
  v
[REGISTERED]  all requests; refresh AUTH allowed; closes on any condition in 12.2
  v
[CLOSED]  leaves every room (MEMBER_LEFT to the others), drops UDP endpoint and account slot
```

- HELLO is sent once. A second HELLO gets ERROR 1 and changes nothing, in both modes.
- Under connect mode, a request before HELLO still gets ERROR 7, AUTH included.
- The control connection and a stream leg are different kinds of connection. 0x30 and 0x31 are legs only as the first
  frame on a new connection. Later on a control connection they are unknown types and get ERROR 1.

## 6. Session messages

### 6.1 HELLO (0x01)

Request after `req`: `comm_id [12]` `online_id [16]` `p2p_port u16`. The payload is 30 bytes after `req` (34 counting it). A shorter one gets ERROR 1.

Rules:

- `comm_id` MUST NOT be empty (ERROR 1). `online_id` MAY be empty; the server accepts it. The Go client refuses to send
  an empty one and the C client does not.
- A `comm_id` that starts with `DEVL` is in the reserved space of development titles: it MUST be `DEVL`, five ASCII digits and
  `_00` (`DEVL00001_00`), and the server accepts it only when started with `-dev-titles` (`open-net dev` does). Otherwise it gets
  ERROR 1 and nothing is registered or parked, in both modes. No new error code or capability bit: a client cannot tell this
  from other bad requests except by the title it sent. See [the development server](dev-server.md#development-titles).
- `p2p_port` is the UDP port of the title's own P2P socket. The server hands it to other members as part of their
  member entry.
- Name check: another connection with the same `online_id`, compared case-insensitively, from another address gets
  ERROR 8. From the same address (IPv4, or IPv6 as the exact address) the old connection is closed and the new one is
  accepted. An empty name is compared like any other.
- Score boards key on the exact `online_id` string, not the case-folded one ([section 8](#8-scores)).
- A second HELLO on a connection gets ERROR 1.

Reply: HELLO_ACK, 17 bytes. `user_id` is nonzero and unique among live connections (see [section 2](#2-conventions)). `public_ip` is the address the server sees the TCP connection come
from; it is 0.0.0.0 for an IPv6 client. `token` is a random `u32` ORed with 1, so it is never 0 outside connect mode; in
connect mode it is 0 until AUTH succeeds. The token is the secret a client later shows in UDP PROBE and RELAY datagrams
and in stream legs.

A `token` of 0 has one meaning: the server wants a sign-in (AUTH, [6.5](#65-auth-0x05)) before most requests. The
server sends 0 only under `-require-pass connect`, and then always with flag bit 3; `-require-pass relay` alone gives a
real token. Until an AUTH is accepted, every request but AUTH, HEARTBEAT and GET_CAPS gets ERROR 10, a PROBE or RELAY
datagram is dropped, and the server closes the connection 30 s after accept (HEARTBEAT does not move this), or at once
on the third refused AUTH. A client that has no pass, or never signs in, SHOULD treat a token of 0 as "online play
unavailable on this server" and tell the player, rather than retrying its calls: each retry gets ERROR 10 again until
the close. `TestHelloTokenZeroOnlyInConnectMode` checks this rule in each pass setting.

A client MUST NOT assume the C client's tolerance of short HELLO_ACKs: the C client reads `token` and `flags` only if
the body is long enough, and the Go client needs all 13 bytes after `req`. A server MUST send all 17 payload bytes.

### 6.2 HEARTBEAT (0x02)

After `req`: optional `rtt_ms u16`. No reply after HELLO. Any frame resets the 90 s idle timer, so HEARTBEAT is the
cheapest way to do it; the C client sends one every 20 s.

A body of 2 or more bytes starts with `rtt_ms`, the client's own measure of round-trip time. A value of 0xFFFF, or over
60000, clears the report; otherwise the server keeps it and shows it on the status page for 3 minutes. A 1-byte body is
ignored. Bytes after the first two are ignored.

Before HELLO, HEARTBEAT gets ERROR 7 like any other request (in connect mode too).

### 6.3 GET_CAPS (0x04)

Allowed after HELLO, and in connect mode before AUTH. Request after `req`: nothing, or `want u32`. Reply CAPS: `bits u32`,
`version blob`. `version` identifies the software build. Use `bits` to choose features.

`want` says which optional pushes the client can read. Bit 0 (0x01) asks for NOTICE pushes ([6.6](#66-notice-0xa9)); bit 1
(0x02) asks for INVITE pushes ([7.7](#77-invites)); the other bits are reserved, a client MUST send them clear and a server
MUST ignore them. A GET_CAPS with `want` sets the connection's choice, so a later one with bit 0 clear turns notices off
again, and likewise bit 1 for invites. The two request forms have different effects.

| Payload | Length | Effect on optional pushes |
|---|---|---|
| `req` only | 4 bytes | Keep the current choice. A new connection starts with both disabled. |
| `req` and `want` | 8 bytes | Replace both choices. A value of 0 disables both. A value of 3 requests both. |

The lengths include the request ID and exclude the frame header. Bytes after `want` are ignored. Servers through
0.13.0 ignore this field along with other trailing request bytes (section 3) and send no NOTICE.

| Bit | Value | Name | Set when |
|---|---|---|---|
| 0 | 0x01 | rooms | always |
| 1 | 0x02 | scores | always |
| 2 | 0x04 | room codes | always |
| 3 | 0x08 | peer keys | always |
| 4 | 0x10 | probe | the title is not in `-no-peer-titles` and its `-title-rules` entry does not set `peer` false |
| 5 | 0x20 | relay | `-relay`, the title is not in `-no-peer-titles`, its `-title-rules` entry sets neither `peer` nor `relay` false, and, under `-require-pass relay`, this player's pass has the `relay` scope and has not lapsed |
| 6 | 0x40 | discover | `-discover` |
| 7 | 0x80 | pass needed for relay | `-relay`, `-require-pass relay`, the title is not in `-no-peer-titles` and its `-title-rules` entry sets neither `peer` nor `relay` false |
| 8 | 0x100 | compatibility keys | always (from 0.13.0): SET_COMPAT_KEY is understood and rooms are matched by key, see [7.5](#75-compatibility-keys) |
| 9 | 0x200 | notice | always (from 0.14.0): the server sends NOTICE to a client that sets `want` bit 0 |
| 10 | 0x400 | matching2 calls | always (from 0.18.0): SET_MEMBER_DATA, GET_ROOMS_EXTERNAL and GET_USERS are understood, see [7.6](#76-matching2-calls) |
| 11 | 0x800 | invites | always (from 0.18.0): SEND_INVITE is understood and the server sends INVITE to a client that sets `want` bit 1, see [7.7](#77-invites) |
| 12 | 0x1000 | search filter | always (from 0.18.0): SEARCH_ROOMS accepts a flags mask and value, see [7.2](#72-requests). |
| 13 | 0x2000 | latest score | always (from 0.18.0): RECORD_SCORE `order` 2 and 3 keep the player's latest score, see [8. Scores](#8-scores). |
| 14 | 0x4000 | users with room | always (from 0.18.0): GET_USERS may end with a flags byte and then returns each player's room id, see [7.6](#76-matching2-calls). |

Bit 7 needs `-relay` as well as `-require-pass relay`. Under connect mode, before AUTH, `bits` is 0x80 or 0 and the
version blob is empty; the whole set is returned after AUTH. With default settings, v0.18.0 answers 0x7F1F and v0.17.0 answers 0x031F. Check the bits even when the version text matches. A `want` sent before AUTH is kept for after it: if it sets
bit 0 and a notice is kept, the first AUTH that is accepted sends that notice immediately before its OK.

Only bit 5 says whether this player can use the relay now. A client MUST NOT treat any capability bit, or an ERROR 1 in
answer to GET_CAPS, as proof of anything: both can be forged on a plain TCP connection.

### 6.4 PEER_AUTH (0x03) and PEER_KEY

A client sends PEER_AUTH (no body) after HELLO if it wants peer keys, only if HELLO_ACK flag bit 2 is set. The reply is
OK. Sending it twice changes nothing.

When two members who have both sent PEER_AUTH are in a room together, each gets a PEER_KEY push with the same new random
16-byte key about the other: when the second one joins, or when the second one asks. A member with several peers gets a
different key for each pair. The key is new for every join. The server does not keep it or use it for anything else.
Sending is queued after MEMBER_JOINED and ROUTE for that join. See [14.6](#146-peer-keys) for what this does and does
not give.

### 6.5 AUTH (0x05)

After `req`: `version u8` (1; 2 is reserved and refused) and `pass blob` (1 to 2048 bytes). The payload MUST contain
nothing after the blob; extra bytes refuse the pass.

Reply: OK, or ERROR 10, 1, 8, 7. OK holds the 4-byte `req`. Under connect mode every accepted AUTH, the first and each
refresh, appends `token u32`, for 8 payload bytes; a refresh returns the same token. The third refusal in a row is the exception: the server queues the ERROR and closes the
connection at once, so a client may read the ERROR or only end of stream, and MUST be ready for the close (in testing
no ERROR was read).

Order of checks:

1. A server with no pass settings answers ERROR 1. It is not counted as a refusal.
2. The body must be exactly `version`, `pass blob`; `version` must be 1; the pass must verify (format, signature,
   `iss`, `aud`, `sub`, scopes, `iat` and `exp`, revoked file). Otherwise ERROR 10, counted as a refusal.
3. Under connect mode the pass must carry the `connect` scope, also on a refresh; otherwise ERROR 10.
4. A banned subject or address, or a pass whose account was revoked or whose key was removed by a reload since step 2:
   ERROR 10.
5. A refresh (a second AUTH on the same connection) MUST name the same `sub` as the first; otherwise ERROR 10.
6. On the first AUTH: under connect mode the name check (ERROR 8 on conflict, also counted as a refusal); then, in any
   mode, the per-account connection limit `-pass-max-conns-per-sub` (ERROR 10); then, under connect mode, registration.
7. OK.

A refused AUTH changes nothing. Refusals count whichever code answers them (10 or 8). Three in a row close the
connection and the reply to the third is not guaranteed; nothing sent behind the third is answered, and a pass among
those requests is not checked. A good AUTH resets the count. A refresh
replaces the first pass's scopes and expiry.

The pass format and its checks are in [section 14.3](#143-the-sign-in-pass).

### 6.6 NOTICE (0xA9)

A push with a short text from the server's operator, such as a warning before a restart. New in 0.14.0; CAPS bit 9
says the server has it.

```text
A9 | u16 length | seconds u32 | text blob
```

- `seconds`: how long until the server expects to stop, counted from when the server sent the push; 0 when the notice
  gives no time. At most 86400.
- `text`: 1 to 200 bytes of UTF-8. Every character is printable: a letter, mark, number, punctuation, symbol or the ASCII
  space (U+0020). Control characters (including line breaks and tabs), format characters (including direction overrides
  and zero-width characters) and every other space are refused when the operator sets the notice. The payload is 7 to 206
  bytes.

Rules:

- A server MUST NOT send NOTICE to a connection that has not set `want` bit 0 in GET_CAPS ([6.3](#63-get_caps-0x04)), or
  that cleared it again. A client from before NOTICE never sets it, so it is never sent one.
- A server sends NOTICE only to a registered player: under connect mode, not before AUTH is accepted. A client that set
  `want` bit 0 before AUTH while a notice is kept is sent it immediately before the OK to its first accepted AUTH, with
  the seconds left (rounded up); a refresh sends nothing.
- The server keeps the latest notice: until its stop time when `seconds` is not 0, or for 10 minutes otherwise. A client
  that sets `want` bit 0 while one is kept is sent it, with the seconds left (rounded up), immediately before the CAPS
  reply, on every such GET_CAPS. A client that has read the CAPS reply has therefore read that notice. A new notice
  replaces the kept one; there is no way to withdraw one other than to send another.
- On a clean stop (SIGINT, or SIGTERM where the system has it) the reference server sends `Server stopping` with `seconds`
  0 to every player who asked, waits until those frames are written or 2 s have passed, and then closes every connection
  as [running.md](running.md#stopping-and-replacing) describes. The notice is best effort: a slow reader can miss it, and
  a crash or a stop by any other means sends none.
- A client SHOULD treat a notice as untrusted text: show it as text only, never as markup or a command, and check the
  length and character rules again. A client MAY show the latest notice until it reads another or the connection closes,
  and MAY treat a repeated identical notice as one.
- A server logs the length of a notice, never its text.

The [admin API](admin-api.md#notices) sends a notice (`POST /admin/v1/notice`). There is no request on the game
protocol to send one.

## 7. Rooms

### 7.1 General rules

- A room belongs to its creator's title. Every room request is scoped to the caller's title. Another title's room id
  answers ERROR 2 to JOIN_ROOM and ERROR 5 to LEAVE_ROOM, SET_ROOM_DATA, ROOM_MESSAGE, KICK_MEMBER, SET_ROOM_ACCESS and
  GET_ROOM_ACCESS.
- Room ids are random numbers from 1 to 2^53 - 1 (so a JSON reader that holds numbers as doubles reads them exactly).
  No two open rooms share one; a closed room's id is not set aside, but a repeat is as likely as guessing it. A room id
  says nothing about how many rooms there were and is not a secret: a search shows it. ROOM_LIST and the status page list
  a title's rooms oldest first. Earlier versions counted room ids up from 1. Member ids count up from 1 in the room as a
  `u16`. They are never 0 and never shared with a current member: after 65535 joins to one room the counter wraps, and
  an id still in use is skipped, so an id of a member who left can be given out again.
- A player MAY be in several rooms at once, up to `-max-player-rooms` (default 8). Every reply and push names the room.
- The owner is the creator. When the owner leaves or disconnects, the first remaining member in join order becomes
  owner. An empty room closes and frees its code.
- A blob a player puts in a room (CREATE_ROOM `external`, `internal` and `member_data`, JOIN_ROOM and JOIN_BY_CODE
  `member_data`, SET_ROOM_DATA `data`, SET_MEMBER_DATA `member_data`, ROOM_MESSAGE `data`) is at most 4096 bytes; more is ERROR 1.
- A ROOM_JOINED reply MUST fit 65535 payload bytes: 26 + `external` + `internal` + 31 + data per member. A JOIN or a
  SET_ROOM_DATA or SET_MEMBER_DATA that would make it larger gets ERROR 6.

### 7.2 Requests

**CREATE_ROOM.** `max` is 1 to 255; 0 is ERROR 1. A server MAY give the room a smaller `max` than asked: open-net lowers it
to `-max-room-members` (16 by default) instead of refusing. ROOM_JOINED carries the `max` the room got, and a client MUST
take the room's capacity from there. `flags` is stored and shown to searchers. The creator is member 1 and
the owner. A new room is public. ERROR 6 at the room limit or per-player room limit.

**SEARCH_ROOMS.** `start` is a 0-based offset into the list of the caller's title's public rooms that are not full and
have the caller's compatibility key (none for a player that never sent one, see [7.5](#75-compatibility-keys)), oldest
first. `max` is the most entries wanted; 0 returns none. `total` in the reply is the length of the whole list, not
of the page. The reply stops adding entries when the next would take it past 65535 bytes, so `count` can be under `max`
and under what remains; the caller continues at `start + count`. A first entry too big to fit on its own is sent with empty
external data.
With GET_CAPS bit 12 a caller MAY add exactly 8 bytes after `max`: `flag_mask u32` and `flag_value u32`. A room is then
listed only when its `flags` AND `flag_mask` equal `flag_value`, and `start`, `max` and `total` count the rooms that pass.
The server does not know what a flag means, so a title (or the bridge for it) chooses the bits, for example to leave out
rooms it marks closed or hidden. A `flag_value` with a bit outside `flag_mask` can match no room and is ERROR 1. Mask 0 and
value 0 is the plain search. Any other number of bytes after `max` is ignored, as it always was, and so is the filter on a
server from before bit 12 (the list is then not filtered).

**JOIN_ROOM.** ERROR 2 for an unknown room, another title's room, or an invite-only room without membership or an unused [invite grant](#77-invites). ERROR 11
when the room's compatibility key is not the caller's ([7.5](#75-compatibility-keys)). ERROR 3 when members equal `max`. Joining a room the caller is already in returns ROOM_JOINED again with the old member data,
and sends nothing new. ERROR 6 if the room has grown too large to describe.

**LEAVE_ROOM**, **SET_ROOM_DATA**, **ROOM_MESSAGE**, **KICK_MEMBER**, **SET_ROOM_ACCESS**, **GET_ROOM_ACCESS.** A room
that does not exist, or that the caller is not in, gets ERROR 5, never ERROR 2. KICK_MEMBER answers ERROR 2 only when the
room has no member with that id other than the caller.

**SET_ROOM_DATA.** Owner only. `which` 0 is `external`, 1 is `internal`, 2 is `flags` (a 4-byte blob). `which` over 2, or a
`flags` blob that is not 4 bytes, is ERROR 1. Checks in order: body, in room (5), owner (4), size (6). Every member
except the caller gets ROOM_DATA with the same `which` and blob.

**ROOM_MESSAGE.** Any member. `to` 0 sends to every member except the sender; a member id sends to that member only if it
is present. A message to a member id that is not there, or to oneself, still gets OK and delivers nothing. Recipients get
ROOM_MSG with `from`, `to` and the data.

**KICK_MEMBER.** Owner only (ERROR 4 otherwise). The target gets KICKED. Every remaining member, the kicker included,
gets MEMBER_LEFT. A member id that is not in the room, or the owner naming itself, is ERROR 2. An owner cannot be
kicked.

**SET_ROOM_ACCESS.** Owner only. `mode` 1 gives the room a code and removes it from SEARCH_ROOMS and the status page; if
a code is already set the same code returns. `mode` 0 removes the code. A mode over 1 is ERROR 1. No push goes to the
other members, so they learn of the change only by asking. Reply ROOM_ACCESS: `mode u8`, `code [8]` (all NUL when there
is none).

**GET_ROOM_ACCESS.** Any member. Reply ROOM_ACCESS.

**JOIN_BY_CODE.** `code [8]` is 8 symbols from `0123456789ABCDEFGHJKMNPQRSTVWXYZ`, read case-insensitively with `O` as 0
and `I` and `L` as 1. Otherwise ERROR 1 (not counted as a miss when the body is too short to hold a code; counted when
it holds 8 bytes with a bad symbol). An unknown code is ERROR 2 and counts as a miss: 5 misses on one connection or 20
from one address (IPv6 counts as its /64) within 60 s close the connection. A code that names a room of the connection's
title resets that connection's count, even if the join is then refused (another compatibility key, room full, or the
player's room limit). ERROR 11 when the room's compatibility key is not the caller's; ERROR 3 for a full room.

### 7.3 Order of messages around a join

The joiner's ROOM_JOINED is queued first. Then, in this order: MEMBER_JOINED to each existing member; with `-relay`, ROUTE
for each pair in both directions; and PEER_KEY for each pair that both sent PEER_AUTH, to both sides. A member already in the room receives MEMBER_JOINED, ROUTE and
PEER_KEY in that order (`TestProtocolLayouts`).

### 7.4 Member endpoint

For viewer V and member M, the `ip` and `p2p_port` in M's entry are chosen in this order:

1. `-lan-public-addr` is set, M's TCP address is private, carrier-grade NAT or link-local, and V's is not: that
   address with M's HELLO port.
2. M has probed and V is not on M's public address: M's probe source address and port.
3. M's probe gave a usable `local_ip`: that with M's HELLO port.
4. Otherwise M's TCP address with M's HELLO port.

"On the same public address" is IPv4 equality of the TCP addresses; an IPv6 client is never on the same network as
anyone. A usable `local_ip` is private, carrier-grade NAT, link-local, or equal to the probe's source address.

### 7.5 Compatibility keys

Players of one title can run different builds and mod sets, and a room that mixes them desyncs. A compatibility key lets
a title keep them apart. The key is an opaque string the title computes, for example a hash of its build id and its
sorted mod ids; [integrating.md](integrating.md#compatibility-keys) says how. The server compares keys as bytes and gives
them no other meaning. A server that offers keys sets CAPS bit 8 (0x100).

**SET_COMPAT_KEY (0x06).** After `req`: `key blob`. Reply OK (4 payload bytes). Rules:

- `key` is 1 to 64 bytes, each from 0x21 to 0x7E (printable ASCII without the space). An empty, longer or other key, or
  a body too short for the blob, is ERROR 1. Bytes after the blob are ignored, as for other requests.
- The key is set once per connection and lasts until it closes. The same key again is OK and changes nothing. A different
  key once one is set is ERROR 1, and so is a first key while the player is in any room. A client SHOULD send it right
  after HELLO (after AUTH under connect mode), before its first room request.
- Before HELLO it is ERROR 7; under connect mode before AUTH, ERROR 10, like any other request.

A player that never sends SET_COMPAT_KEY has no key. Then:

| Request | Effect of the key |
|---|---|
| CREATE_ROOM | the room takes the creator's key, or none; it never changes for the room's life |
| SEARCH_ROOMS | lists only rooms whose key equals the caller's; a caller without a key sees only rooms without one. `total` counts only those rooms |
| JOIN_ROOM, JOIN_BY_CODE | ERROR 11 when the room's key is not the caller's (one has a key and the other none, or both have different keys). Checked after the checks that find the room (ERROR 1 and 2, and for JOIN_BY_CODE the code), before room full (3), the player's room limit and the reply size (6). A member asking again (JOIN_ROOM on a room it is in) gets ROOM_JOINED as before |

No reply or push changes: ROOM_LIST and ROOM_JOINED do not carry the key, because a client already knows its own and
only ever sees rooms that match it. The status page, `/api/stats` and `/api/rooms` show each listed room's key as
`compat_key` (see [api.md](api.md#public-rooms)); it is not secret, so a title MUST NOT put anything personal in it.

**Compatibility.** A client that never sends a key is unchanged: it finds and joins the rooms of other players without a
key as before, and rooms with a key are hidden from it. A server from before keys answers SET_COMPAT_KEY with
ERROR 1 (an unknown type) and leaves CAPS bit 8 clear; it does not filter rooms. A client that needs the filter SHOULD
check bit 8, and on ERROR 1 SHOULD NOT create or join public rooms as if keys applied (for example, tell the player the
server is too old for modded play). A keyed client and an unkeyed one never share a room on a server that has keys.

Example: `req` 7 and the key `b7-3f9a`, in hex:

```text
06 000d 00000007 0007 62372d33663961
```

The reply is `93 0004 00000007`. A JOIN_ROOM with `req` 8 into a room with another key is answered
`8f 0008 00000008 0000000b`.

### 7.6 Matching2 calls

From 0.18.0; CAPS bit 10 ([6.3](#63-get_caps-0x04)). Three requests and one push. A server from before them answers the
requests ERROR 1 (an unknown type). Like every request they count toward the per-connection request rate, and before
HELLO they get ERROR 7.

**SET_MEMBER_DATA (0x1A).** `room_id u64` `member_data blob`. Replaces the data of the caller's own member entry in that
room. Checks in order: body (ERROR 1 when short), blob over 4096 bytes (ERROR 1), room exists and the caller is a member
(ERROR 5), the new ROOM_JOINED size, which is the current size minus the old data plus the new, over 65535 (ERROR 6; nothing
changes). The reply is OK. Every other member gets MEMBER_DATA (0xAA) `room_id u64` `member_id u16` `member_data blob`
(the caller's member id and the new data); the caller does not. An empty blob is valid. Later ROOM_JOINED replies and
MEMBER_JOINED pushes carry the new data.

**GET_ROOMS_EXTERNAL (0x1B).** `count u8` then `count` x `room_id u64`. `count` 0 or over 20, or a body shorter than
`count` ids, is ERROR 1. The reply, ROOMS_EXTERNAL (0x98), is `count u8` and one `result` ([4.2](#42-replies)) per id in the
order asked, repeats included. `found` is 1 only when all of these hold, and 0 otherwise (never an error, so an unknown id
and a room the caller may not see look the same):

1. the room exists, belongs to the caller's title and is not an xlive session;
2. the caller is a member, or the room is public and its compatibility key is the caller's ([7.5](#75-compatibility-keys)).

Unlike SEARCH_ROOMS, fullness is not tested: a full room is found by its id. The reply MUST fit 65535 payload bytes; if the
results would not, the answer is ERROR 6 and the caller can ask for fewer ids (a single result always fits).

**GET_USERS (0x1C).** `count u8` then `count` x `online_id [16]`. `count` 0 or over 20, or a short body, is ERROR 1. The
reply, USERS (0x99), is one `user` per name in the order asked, with no count field. The server has no per-player
"findable" setting, so `online` is derived from what SEARCH_ROOMS and the caller's own rooms already show. For the caller's
title, a room counts for player P when either: the caller and P are both members of it (any access, any key); or P is its
owner and SEARCH_ROOMS would list it to the caller (public, not full, the caller's compatibility key, not an xlive
session). `in_room_count` is the number of rooms that count, capped at 255; `online` is 1 exactly when that number is
not 0. A member who is not the owner of a room the caller is not in does not count, so member names of other rooms stay
private. A player of another title, a name nobody uses, and a player who counts for no room are all `online` 0,
`in_room_count` 0. Names compare without regard to case, as in HELLO; the entry carries the name as the caller wrote it.
With GET_CAPS bit 14 the body MAY end with exactly one `flags u8` after the names. When its bit 0 is set, every entry is 26 bytes, the 18 above and `room_id u64`: the lowest id of the rooms that count for the caller (the ones `in_room_count` counts), 0 when none. It is a room the caller can see (shared, or listed by SEARCH_ROOMS), so a friends search can join it with JOIN_ROOM. Other bits of `flags` are ignored, and any other number of bytes after the names is ignored as before (the reply is then 18-byte entries, as it is from a server before bit 14).
The reply carries no user id, address or token, and a room id only when flags bit 0 asks for it.

### 7.7 Invites

From 0.18.0; CAPS bit 11 ([6.3](#63-get_caps-0x04)). One request and one push, for a title's message "come to my room"
(sceNpBasic SendMessageGui of the invite type, in the PS3 titles read so far). The server carries what the title puts in
it and does not look inside. A server from before it answers SEND_INVITE ERROR 1 (an unknown type). Like every request it
counts toward the per-connection request rate, and before HELLO it gets ERROR 7.

**SEND_INVITE (0x1D).** `to [16]` `room_id u64` `subject blob` `body blob` `data blob`. `to` is the online ID of the
player to invite, compared without regard to case. `room_id` is a room the caller is in, or 0 for an invite that names no
room. `subject` is at most 54 bytes, `body` at most 512 and `data` at most 1024; more, or a short body, is ERROR 1. The
sizes are those of the PS3 titles read so far (a subject of 54 bytes, a body of 512 and a 24-byte `data`, read back
through a 1024-byte buffer); the server does not read any of the three as text or as a structure, and a NUL inside one is
just a byte. A `room_id` that does not exist, or that the caller is not in, is ERROR 5. A connection may send 10
SEND_INVITE requests a minute; the next is ERROR 6.

The reply is OK, and it is the same whether the player got the invite or not, so a caller learns nothing about who is on
the server. The player gets it only when all of these hold: it is registered in the caller's title, it is not the caller,
and it has asked for INVITE pushes (`want` bit 1). Nothing is stored: an invite to a player who is not there is gone.

**INVITE (0xAB).** `from [16]` `room_id u64` `subject blob` `body blob` `data blob`. `from` is the caller's online ID, as
HELLO gave it; the other fields are the caller's, byte for byte. A client SHOULD treat `subject` and `body` as untrusted
text from another player.

**Invite-only rooms.** When `room_id` names an invite-only room and the invite is delivered, the room remembers that
player for 10 minutes, and JOIN_ROOM of that room by that player works as if it were a member's, without the room code.
The grant is used up by joining. Every other check of a join still applies (compatibility key, full room, the per-player
room limit). A room remembers at most 32 players at once; an invite that would make it 33 is ERROR 6 and is not delivered.
A public room needs no grant and keeps none. A player who gets an invite learns the room id of an invite-only room; that
id lets nobody in who has no grant.

The server logs the sizes of an invite and never its content.

## 8. Scores

Scores are scoped to the title and the board, and use the title and name from HELLO.

A board holds one entry per player. The first record fixes the direction and each write selects whether to
keep the best result or replace it with the latest. Ties go to the earlier entry.

**RECORD_SCORE.** `board u32`, `order u8`, `score s64`, `comment blob`. `order` 1 means lower is better and keeps the player's best; 2 is higher is better and 3 lower is better, both keeping the player's
**latest** score: a worse score replaces a better one, the entry's time is the new one, and a tie goes to the score reached earlier (GET_CAPS bit 13;
for a game whose rating or last result is the value to show, not the best). Any other value behaves as 0, higher is better with the best kept, and is not
validated; before bit 13, 2 and 3 were among those values, so a title that sent one of them by accident now gets latest mode. The first RECORD_SCORE on a board sets its direction (lower or higher is better); each call applies its own keep rule to the player's one entry. The comment is at
most 64 bytes, else ERROR 1. Reply SCORE_RECORDED with `rank u32`, the player's rank after recording, 1 for the best (in best mode a worse score leaves the old entry in place). Memory store limits: 1000 titles, 1000 boards per title, 10000 players per board, 100000
players across all boards; past them ERROR 6.

**GET_RANKING.** `board`, `start u32` (a 1-based rank; 0 is ERROR 1), `count u16` (at most 100; more is ERROR 1).
Reply RANKING with `total` (the number of players on the board) and `count` rows. A `count` of 0, or a `start` past the
end, is a RANKING with zero rows, not an error.

**GET_RANKING_BY_ID.** `board`, `n u16` (at most 100, ERROR 1 otherwise, and ERROR 1 if the body holds fewer than `n`
names), then `n` names of 16 bytes. The reply has one row per name asked, in request order. A name with no score returns the name
as asked, rank 0, score 0, an empty comment and time 0.

**Names.** Boards key on the exact `online_id` as sent. A name that differs only by case is a different player on a
board, although the HELLO name check treats the two as one name. A client SHOULD send the same capitalization every time.

## 9. UDP

The server listens for UDP on the same host as TCP. The default port is 36100 for both; `-tcp-addr` and `-udp-addr` may
set different ones, and a client that is not told the UDP port SHOULD assume the TCP port. Every packet starts with the
four bytes `PSNR` and a type byte. The UDP socket is separate from the title's own P2P socket; a client sends from the
P2P socket so the server sees that socket's public mapping.

### 9.1 Packets

| Type | Name | Direction | Layout after `PSNR` + type | Bytes |
|---|---|---|---|---|
| 0x01 | PROBE | P2P socket to server | `user_id u32` `token u32` `local_ip [4]` | 17 |
| 0x81 | PROBE_REPLY | server to P2P socket | `public_ip [4]` `public_port u16` | 11 |
| 0x02 | PUNCH | peer to peer | `user_id u32` | 9 |
| 0x03 | RELAY (up) | P2P socket to server | `from_user u32` `token u32` `to_user u32` then payload | 17 + payload |
| 0x03 | RELAY (down) | server to P2P socket | `from_user u32` then payload | 9 + payload |
| 0x04 | DISCOVER | client to server | `nonce u32` then zeros | exactly 64 |
| 0x84 | DISCOVER_REPLY | server to client | `nonce u32` `tcp_port u16` `udp_port u16` `flags u8` `players u16` `name [24]` `version [12]` | 52 |

### 9.2 PROBE

1. Once it holds a nonzero `token`, the client sends PROBE from its P2P socket with its `user_id` and `token`, and
   `local_ip` set to its own LAN address. The token comes from HELLO_ACK, or under connect mode from the OK to AUTH
   ([6.5](#65-auth-0x05)); a probe sent before then is dropped. During setup the client repeats the probe until a
   PROBE_REPLY arrives or a deadline passes, and SHOULD repeat it while online to keep the router mapping open. The
   reference kits use 250 ms setup retries with a 5 s deadline and a 15 s refresh. These intervals are guidance, not
   protocol rules; see [the UDP guide](api.md#udp).
2. The server accepts the probe when: it is at least 17 bytes (bytes after 17 are ignored), the user is registered, the
   token matches, the title is not in `-no-peer-titles` (nor has a `-title-rules` entry with `peer` false), and the source IPv4 address equals the player's TCP address
   (unless `-udp-any-source`). It then records the probe's source address and port and `local_ip` for the player and
   answers PROBE_REPLY with the source address and port it saw.
3. Anything else is dropped without a reply and counted under a reason (`unauthorized`, `source_mismatch`,
   `malformed`, and so on). A PROBE from an IPv6 source is counted `malformed`. Except that a probe from a player of a
   title in `-no-peer-titles` (or with a `-title-rules` entry with `peer` false) is dropped silently and counted under no reason. A
   `-title-rules` entry with only `relay` false leaves the probe working.
4. The server does not expire the record.

A PUNCH sent to the server is counted `malformed` and not answered. PUNCH is for peers: a few of them sent to the address
in a member entry open the sender's router for the peer. Both sides do it. The server never sends one.

### 9.3 DISCOVER

Only with `-discover`. The server answers only a datagram of exactly 64 bytes (the header, `nonce`, then filler; a client SHOULD send zeros, and
the server does not check them), and only to a
source that is private, carrier-grade NAT, link-local or loopback. The reply echoes `nonce`, and is never larger than the
request. `flags` bit 0: the server relays. `players` is the connected count, capped at 65535. `name` is at most 24
printable ASCII bytes; `version` is cut at 12 bytes. With `-discover` off, or for any other length, type 0x04 is unknown:
dropped and counted `malformed`.

### 9.4 Control packets and the title

A client runtime MUST drop any datagram of 5 or more bytes that starts with `PSNR` before the title sees it. Later versions may add packet types.

### 9.5 IPv6

TCP connections over IPv6 are accepted and counted by /64. The protocol is otherwise IPv4. For an IPv6 client,
`public_ip` in HELLO_ACK and `ip` in member entries are 0.0.0.0, a UDP probe from IPv6 is dropped as `malformed`, and
the "same address" checks for probes and relays compare IPv4 only. A client that needs peers MUST use IPv4.

## 10. Relay

The relay needs `-relay`. It carries game traffic between two players that share a room, in two forms.

### 10.1 ROUTE

On join, the server sends ROUTE for each pair, both ways. Bit 0 is set for a pair when the title of neither is in
`-no-peer-titles` or has a `-title-rules` entry with `peer` or `relay` false, and either `-relay-force` is on, or the target has probed, the probe's source address differs from the
`local_ip` it sent, and the two are not on one public address. A missing or unusable `local_ip` counts as different.
ROUTE is computed at join time only and is not sent again: a member who has not probed yet when someone joins gets bit 0
clear. A title that needs a current answer has to work it out itself.

### 10.2 Streams

```text
A: opens a new TCP connection, first frame STREAM_CONNECT(req, A.user, A.token, B.user, vport)
server: A known, token matches, B registered, A and B share a room, no -no-peer-titles,
        (under -require-pass relay) both passes allow the relay
server -> B on B's control connection: STREAM_OFFER(stream_id, A.user, vport)
B: opens a new TCP connection, first frame STREAM_ACCEPT(req, B.user, B.token, stream_id)
server -> A's leg and B's leg: STREAM_READY, each echoing that leg's own req
then raw bytes are copied both ways, no framing, until either side closes, which closes both
```

Payloads are 18 bytes for STREAM_CONNECT and 16 for STREAM_ACCEPT. STREAM_READY is 4 bytes. On failure the server
writes one ERROR on the leg and closes it. Its `req` is that of the leg's frame, or 0 if the frame was too short to hold
one.

| Code | Leg failure |
|---|---|
| 1 | frame under 12 bytes (too short for `req`, `user_id` and `token`) |
| 2 | everything else: a frame cut inside its later fields, bad token, not a room mate, unknown or already taken `stream_id`, B did not accept in 10 s. Under connect mode an unsigned connection is not listed, so a leg from it gets 2 |
| 9 | a leg of at least 12 bytes on a server without `-relay`; or, with `-relay`, a STREAM_CONNECT between room mates with a good token whose title (the sender's or the target's) is in `-no-peer-titles` or has a `-title-rules` entry with `peer` or `relay` false. The title check runs before the pass check, so such a leg gets 9 even if a pass is also missing. A listed title's leg that fails an earlier check gets that check's code, 2 for example |
| 10 | the pass `-require-pass relay` needs is missing or lapsed, or a pass of either player no longer counts (revoked account, removed key) |

A stream from a player to themselves is not rejected when they share a room with themselves (untested). The idle limit is
`-relay-idle` (default 600 s, 0 for never); a write stalled for 30 s closes the stream.

A stream that is open also ends when a pass stops covering it. With `-require-pass relay` or `connect`, it ends 60 s after
the earlier `exp` of its two players' passes unless that player's own connection sends a refresh AUTH (a closed
connection cannot extend it), and at SIGHUP when the key that signed either pass leaves the key file. In every mode it
ends at SIGHUP when either account is revoked. Both legs are closed without an ERROR.

### 10.3 Datagrams

A datagram `PSNR 03 from_user token to_user payload` sent to the server's UDP port is forwarded when both players are
registered, the token matches, they share a room, the server runs with `-relay`, neither player's title has peer or relay
turned off (`-no-peer-titles`, `-title-rules`), passes allow it (if required), the target has
probed, and, unless `-udp-any-source`, the sender's source IPv4 address equals its TCP address. The forward is `PSNR 03
from_user payload`, sent from the server's UDP port to the target's probe endpoint. An empty payload is forwarded as 9
bytes. Drops are counted by reason: `malformed`, `relay_disabled`, `relay_no_pass`, `unauthorized`, `source_mismatch`,
`relay_rate`, `write_error`, `rate_limit`, `source_capacity`, `discover_refused`.

On IPv4 a UDP datagram holds at most 65507 payload bytes (65535 less a 20-byte IPv4 header and an 8-byte UDP header).
Less the 17-byte RELAY (up) header, the largest payload a client can relay is 65490. A client SHOULD size relayed
datagrams to fit the path MTU, headers included, so they are not fragmented
([RFC 8085 section 3.2](https://www.rfc-editor.org/rfc/rfc8085.html#section-3.2)).

A client that accepts relayed datagrams MUST check that they came from the server's address and port; the relay is the
only voucher for who sent them.

## 11. Errors

ERROR (0x8F): `req u32` `code u32`.

| Code | Name | Used for |
|---|---|---|
| 1 | bad request | a malformed or short body; an unknown request type; a second HELLO; an empty `comm_id`; a HELLO `comm_id` starting with `DEVL` (a development title, [dev-server.md](dev-server.md)) on a server without `-dev-titles`, or one that is not `DEVL`, five digits and `_00`; a SET_COMPAT_KEY key that is empty, over 64 bytes or outside 0x21 to 0x7E, a second different key, or a first key while in a room; CREATE_ROOM `max` 0 or an over-limit blob; SET_ROOM_DATA `which` over 2, or `flags` not 4 bytes; SET_ROOM_ACCESS `mode` over 1; SET_MEMBER_DATA with a blob over 4096 bytes; SEND_INVITE with a `subject` over 54, `body` over 512 or `data` over 1024 bytes; GET_ROOMS_EXTERNAL or GET_USERS with `count` 0, over 20 or more than the body holds; JOIN_BY_CODE with a code that is not 8 valid symbols; RECORD_SCORE comment over 64; GET_RANKING `start` 0 or `count` over 100; GET_RANKING_BY_ID `n` over 100 or with fewer names than `n`; AUTH on a server with no pass settings; a stream leg under 12 bytes |
| 2 | not found | JOIN_ROOM for an unknown id, another title's room, or an invite-only room the caller is not in and has no unused invite to; JOIN_BY_CODE with an unknown code; KICK_MEMBER for a member that is not there or for oneself; any stream failure that is not 1, 9 or 10 |
| 3 | room full | JOIN_ROOM or JOIN_BY_CODE when members equal `max` |
| 4 | not owner | SET_ROOM_DATA, KICK_MEMBER, SET_ROOM_ACCESS by a member who is not the owner |
| 5 | not in room | LEAVE_ROOM, SET_ROOM_DATA, SET_MEMBER_DATA, ROOM_MESSAGE, SEND_INVITE with a `room_id` other than 0, KICK_MEMBER, SET_ROOM_ACCESS, GET_ROOM_ACCESS for a room that does not exist or that the caller is not in |
| 6 | limit reached | a room limit or a per-player room limit, the server's or a title's from `-title-rules` (`max_rooms`, `max_player_rooms`); a CREATE_ROOM `max` above the title's `max_room_size`; a join, SET_ROOM_DATA or SET_MEMBER_DATA that would not fit one ROOM_JOINED; an 11th SEND_INVITE in a minute, or an invite that would give an invite-only room a 33rd open grant; a GET_ROOMS_EXTERNAL whose results would not fit one packet; a failed room-code random source; a score store limit or failure |
| 7 | no hello | any request, HEARTBEAT, AUTH, GET_CAPS and unknown types included, before HELLO; AUTH in connect mode if the connection was taken over |
| 8 | name taken | HELLO (or AUTH under connect mode) when another address holds the name, case-insensitively |
| 9 | no relay | a stream leg on a server without `-relay`, or a STREAM_CONNECT for a title in `-no-peer-titles` (or with a `-title-rules` entry with `peer` or `relay` false) that passed every other check (see [10.2](#102-streams)) |
| 10 | pass | AUTH refused (not guaranteed for the third refusal in a row, see [6.5](#65-auth-0x05)); a stream leg without the pass `-require-pass relay` needs; any request but HELLO, AUTH, HEARTBEAT, GET_CAPS before sign-in under connect mode |
| 11 | incompatible | JOIN_ROOM or JOIN_BY_CODE into a room whose compatibility key is not the caller's ([7.5](#75-compatibility-keys)): the room needs a different version or mods |

0 and 12 and above are unassigned. A client MUST treat an unknown code as a general failure. The C client also has
`PSNR_E_POLICY` (1000), which is local to the client and never on the wire.

Several codes depend on the request, not only on the problem: an unknown room is 2 for JOIN_ROOM (and an unknown room
code 2 for JOIN_BY_CODE), and 5 for the room requests that need membership. Among those, KICK_MEMBER's 2 means an
unknown member, not an unknown room.

### 11.1 Silence and closes

The server sends no ERROR for: a payload under 4 bytes; HEARTBEAT after HELLO; PUNCH; a UDP packet it drops.

It closes the connection without an ERROR for: 90 s without a frame; more than 200 frames a second; an outbound queue
over 2048 frames or 128 KiB; a frame that declares too long a payload before sign-in; no sign-in in time; a pass that
has expired (connect mode); the third refused AUTH in a row (an ERROR may be queued first, but none is guaranteed); too
many wrong room codes; the connection caps and address bans at accept; an admin kick, or an admin ban that matches
the connection's address or account; both legs of a relay stream that a pass has stopped covering.

## 12. Limits

The values are the defaults of the reference server. A different server MAY use others; a client SHOULD NOT depend on them
being exactly these.

### 12.1 Sizes

| What | Value |
|---|---|
| Frame payload | 65535 |
| Room blob | 4096 |
| Score comment | 64 |
| Rows in GET_RANKING, names in GET_RANKING_BY_ID | 100 |
| `comm_id`, `online_id` | 12, 16 |
| AUTH pass | 1 to 2048 |
| Compatibility key | 1 to 64 |
| NOTICE text | 1 to 200 |
| Invite `subject`, `body`, `data` | 54, 512, 1024 |
| Frame before sign-in (connect mode) | 2055 |
| UDP read buffer | 65536 |
| Largest relayed payload, IPv4 | 65490 |
| C client `psnr_send` body | 65531 |

### 12.2 Rates, counts and times

| What | Value |
|---|---|
| Default game port, TCP and UDP | 36100 |
| Idle timeout | 90 s |
| Write timeout for one frame | 10 s |
| Outbound queue per connection | 2048 frames or 128 KiB |
| Request rate | 200 a second per connection (`-max-req-rate`) |
| Connections | 4096 total (`-max-conns`), 32 per address (`-max-conns-per-addr`) |
| Rooms | 1000 total (`-max-rooms`), 8 per player (`-max-player-rooms`), 16 members each (`-max-room-members`; a larger CREATE_ROOM `max` is lowered); per title, lower with `-title-rules` (`max_rooms`, `max_room_size`, `max_player_rooms`) |
| Wrong room codes | 5 per connection or 20 per address in 60 s |
| Refused AUTH in a row | 3 |
| Sign-in time (connect mode) | 30 s from accept |
| Unsigned connections (connect mode) | 64 total, 4 per address |
| Connections per account | 2 (`-pass-max-conns-per-sub`) |
| Reported round trip | kept up to 60000 ms, shown for 3 min |
| Invites | 10 SEND_INVITE a minute per connection; 32 open grants per room, each lasting 10 min |
| Notice | `seconds` at most 86400; one without a stop time kept for 10 min; the stop notice waits at most 2 s |
| Stream accept wait | 10 s |
| Stream idle | 600 s (`-relay-idle`), write stall 30 s |
| UDP rate | 1000 a second per source and burst (`-max-udp-rate`), 4096 tracked sources |
| Score store | 1000 titles, 1000 boards each, 10000 players per board, 100000 players across all boards |
| C client | heartbeat 20 s; a send stalled 5 s ends the client; TCP connect uses the system timeout and the HELLO reply wait is 5 s; `psnr_connect_timeout` bounds both |

## 13. Versioning and compatibility

1. **There is no protocol version number on the wire.** HELLO carries none. The only version byte is AUTH's, and it
   versions the pass format. The server's software version string is returned in CAPS, in DISCOVER_REPLY (cut to 12
   bytes) and on `/api/stats`.
2. **Capabilities are the feature handshake.** A client SHOULD send GET_CAPS after HELLO, use the bits it knows, and
   ignore the rest. A clear bit means the server does not offer it.
3. **A server from before GET_CAPS answers ERROR 1 to it.** This is how api.md describes servers from 0.5.0 or before; no server
   from that time was run for this page (untested). A client MAY send a new request type to an older server and read
   ERROR 1 as "not supported". The server never closes the connection for an unknown type.
4. **A server MAY add push types in 0xA0 to 0xAF, and new reply types, without a version change.** A client MUST ignore
   unknown pushes. The Go client hands them on as raw bytes.
5. **Requests can grow at the end.** A server ignores trailing bytes on most requests, so a later version can add a field
   there. AUTH refuses them, and on SEARCH_ROOMS and GET_USERS an extra byte turns an option off ([section 3](#3-framing)). Replies and pushes are different: every parse function of the C client (`psnr_room_joined_parse`,
   `psnr_room_list_parse`, `psnr_ranking_parse`, `psnr_caps_parse` and the typed decoders for the other replies and pushes,
   such as `psnr_route_parse` and `psnr_room_msg_parse`) returns failure when bytes follow the last field, so a server MUST NOT
   grow those messages without a capability bit a client has to ask for. `client/test_decoders.c` runs this on every decoder
   of the later group: a byte too many is refused. The Go client's decoders (`app/internal/client/messages.go`) do the opposite and ignore bytes after the last
   field, except USERS: it has no count field, so its length must be exactly 18 or 26 bytes per name asked; that too was read from the source. A server that grows a reply therefore breaks the C client first.
6. **Flags and bits.** Ignore the ones you do not know. HELLO_ACK bits 4 to 7, ROUTE bits 1 to 7, CAPS bits 15 and
   up and GET_CAPS `want` bits 2 and up are reserved. CAPS bit 8 and SET_COMPAT_KEY came in 0.13.0, without a protocol
   version change, as point 3 allows. CAPS bit 9 (notice) came in 0.14.0, and so did the GET_CAPS `want` field and
   the NOTICE push: a server from 0.13.0 or before ignores `want` and never sends NOTICE. CAPS bit 10 (the Matching2
   calls, [7.6](#76-matching2-calls)) came in 0.18.0; a server without it answers those requests with ERROR 1.
7. **Names are title-scoped.** Two titles never see each other's rooms or boards.
8. The release marks in api.md ("0.3 on", "after 0.4") name released versions of this server, not protocol numbers.

A change that breaks a requirement in this page MUST come with a new capability bit or a new type, not a silent change.

## 14. Security considerations

The protocol is plain TCP and UDP with no encryption and no authentication of the server to the client. A client that
sends something over it MUST assume anyone on the path can read and alter it. This section says what is and is not
protected. Report a problem as [SECURITY.md](../SECURITY.md) describes.

### 14.1 Names and identity

`online_id` and `comm_id` are claims, not identities. The HELLO name check stops two addresses from holding one name at
once; it does not say who the player is. A server SHOULD NOT treat a name as an account. Under connect mode only a
signed-in connection holds a name, so a connection that never signs in cannot keep anyone out of theirs.

### 14.2 The token

The HELLO_ACK `token` is a random 32-bit value. It is the proof a UDP PROBE, a relay datagram or a stream leg comes from
the player the server registered. It travels in the clear, so anyone who can read the connection can use it. It stops a
blind third party from moving another player's UDP endpoint; it does not stop a path attacker. A server MUST NOT accept a
PROBE or RELAY packet for a user whose token does not match. Under connect mode, no token exists until AUTH succeeds, so
before it a PROBE, RELAY or stream leg for that id is refused and counted `unauthorized`.

By default a probe also has to come from the player's TCP address (`-udp-any-source` turns this off), which makes
off-path spoofing of a probe by another address harder.

### 14.3 The sign-in pass

A pass is optional and off by default (`-pass-key-file`). A server that sets it checks an Ed25519 signature offline against
public keys from a file; it never contacts a provider and holds no provider secret. A pass shows that an account at a
login service signed in. It says nothing about who the player is or what name they use.

Format: `v1.` + base64url(payload) + `.` + base64url(signature), no padding. The signature is Ed25519 over the ASCII bytes
`v1.` + base64url(payload) exactly as sent. Nothing is canonicalised and there is no algorithm field. The payload is compact
JSON with exactly these fields. An unknown or missing field refuses the pass, and so does a `cnf` field.

| Field | Rule |
|---|---|
| `v` | `"v1"` |
| `kid` | names a key in the key file; an unlisted kid is refused |
| `iss` | equals `-pass-issuer` |
| `aud` | equals `-pass-audience`, which MUST NOT be empty |
| `sub` | `github:<number>` or `discord:<number>`, 1 to 19 digits, no leading zero; no name or email |
| `scope` | array of `"connect"` and `"relay"`, no repeats |
| `iat`, `exp` | whole seconds; `exp` after `iat` and at most 3600 s later; both compared with 60 s of skew |

Lifetime. `iat` may be up to 60 s ahead of the server clock, `exp` up to 3600 s after `iat`, and the relay check allows 60 s
past `exp`. A pass can therefore open the relay for up to 3719 s, about 62 minutes, from the time it was accepted: it is accepted from 60 s before `iat`, and it lapses 3720 s later (a 3600 s lifetime plus 60 s of skew on each side), when the check `now - 60 < exp` first fails. A
pass is checked when a stream or datagram starts, and a stream that is already open ends with its pass as described in
[10.2](#102-streams). Rooms, scores and direct peer traffic need no pass.

Server duties:

- A server MUST verify the signature and every field before it changes any state, and a refused AUTH MUST change nothing.
- A server MUST NOT log a pass. The reference server logs a short keyed hash of the account; the key is random, made at
  each start and never stored.
- A server SHOULD limit connections per account (`-pass-max-conns-per-sub`) and SHOULD re-read the revoked file and key
  file on SIGHUP, closing the connections and open relay streams of revoked accounts and of passes whose key was removed.

Client duties:

- A pass is a bearer token sent over plain TCP: anyone who can read the connection can use it until it expires. A client
  SHOULD send a pass only to a server the player chose, and MUST NOT log it.
- A client MUST NOT treat ERROR 1 in answer to AUTH, HELLO_ACK flag bit 3, or CAPS bit 7 as proof of anything. A forged
  server can say any of them.

A pass bound to a client key (version 2) is not built, and its AUTH version is refused.

### 14.4 The connect gate

`-require-pass connect` (it can be combined with `relay`) makes AUTH the way in. A connection is not a player until a pass
with the `connect` scope is accepted.

- Before AUTH, HELLO is read but only parked: no name, no token, no entry in the player list, any room, any UDP lookup or any
  relay lookup. The only requests answered are AUTH, HEARTBEAT and GET_CAPS. Everything else, defined or not, gets ERROR 10.
  A second HELLO gets ERROR 1.
- The connection MUST sign in within 30 s of accept. The time counts from accept, not from HELLO, and HEARTBEAT does not
  extend it. Before AUTH a frame may declare at most 2055 payload bytes; a longer header closes the connection before the
  body is read.
- Connections that have not signed in are capped (default 64 in all, 4 per address). One over the cap is closed at accept with
  no reply. They also count against `-max-conns` and `-max-conns-per-addr`.
- The connection is closed 60 s after the pass's `exp` unless a refresh AUTH moved it. A refresh needs the `connect` scope
  too, so a refresh cannot drop it. A client SHOULD refresh well before `exp`.
- A client that does not send AUTH is refused on purpose: its first request after HELLO gets ERROR 10 and it is closed at the
  deadline.

### 14.5 Resource limits and denial of service

The limits in [section 12](#12-limits) are the protection. A server SHOULD keep the per-connection request rate, the
per-address connection cap, the outbound queue cap and the pre-sign-in frame cap, and MUST NOT allocate from a length a
peer declares without checking it against the cap first. Every frame counts toward the request rate, replied to or not.
The room code is 8 symbols of a 32-symbol alphabet and wrong guesses are limited per connection and per address.

DISCOVER answers only from private-range sources, only to a 64-byte request, and never with a larger reply, so it cannot
be used to amplify traffic at a public address.

Relayed datagrams and streams use the server's bandwidth; `-relay-rate`, `-relay-rate-total`, `-max-udp-rate`,
`-relay-idle` and the stream write timeout bound it. The relay is off unless `-relay` is set.

### 14.6 Peer keys

A peer key gives two players and the server a secret that a member cannot use to forge a packet from another member to a
third, and that a sender outside the room cannot make. It gives no confidentiality: the key travels in the clear. It gives
no replay protection, because the protocol carries no counter. A title that tags its packets with a key SHOULD put a
sequence number or nonce inside the tagged data and drop repeats. Direct TCP streams are not covered.

### 14.7 What is not protected

- No confidentiality or integrity on TCP or UDP. A path attacker can read and change anything, and can read the token, a
  pass and peer keys.
- No authentication of the server to the client.
- A name is not an identity (14.1).
- Anyone who joins a room can see its members' endpoints as per [7.4](#74-member-endpoint). Joining a room is how a title
  learns who to connect to; a player who does not want a peer to learn their address should not join a room with them.
- A relay stream that is open when a pass lapses or an account is revoked is closed by the server, but it can carry
  data until the server notices, at the latest 60 s after `exp`.
- A NOTICE says nothing about who wrote it. Anyone who can alter the connection, or a forged server, can send any text
  in one, so a client shows it as text and acts on nothing in it ([6.6](#66-notice-0xa9)).

## 15. Conformance

There is no separate conformance suite. The protocol is pinned by tests in this repository that talk to a real server
over loopback. A client or server that passes the tests that apply to it matches the reference on what the tests cover.

### 15.1 Running them

```sh
python3 tools/loopback.py          # five required Go tests: TestCClient (the native C client) and four of the Go app client
python3 tools/loopback.py --race
go test ./server                   # the server suite
go -C app test ./internal/client   # the Go client (app/ is its own module)
```

`tools/loopback.py` runs through `tools/check_conformance.py`, which requires the named tests to run and pass, and fails
on a skip or a renamed test. [testing.md](testing.md) describes it, its isolation and its limits. These runs do not cover
a game, a real router, or any non-loopback network. A change to wire behavior must update the tests in the same commit.

### 15.2 Tests by area

Names are Go test functions. Server tests are in `server/`; the Go client tests are in `app/internal/client/`. The C client
is driven by the `TestCClient*` Go tests, which build and run `client/test_*.c` and `client/examples/minimal.c` against an
in-process server.

| Area | Tests |
|---|---|
| Reply types without sockets | Python `test_reply_table.py` (checks `REPLY_TYPE` against 4.1 and 4.2), C `TestCClientReplyType` (Linux) |
| Native C client against the server | `TestCClient`, `TestCClientReportsRTT`, `TestCClientAuth`, `TestCClientConnectWait`, `TestCClientStreamDeadline`, `TestCClientRelayPair`, `TestCClientNotice`, `TestCClientApp` (the trophy SDK in `client/psnr_app.c`, against a fake app) |
| Go client: rooms, scores, errors, route | `TestConformanceRoomsAndScores`, `TestConformanceRelayRoute`, `TestConformanceErrors`, `TestConformanceHeartbeatReportsRTT`, `TestHelloChecksFieldsBeforeSending`, `TestDecodeTruncatedPush` |
| Go client: the later requests (peer keys, compatibility key, room data, messages, kick, access and codes, member data, room and user lookups) | `TestConformanceRoomDataMessagesAndKick`, `TestConformanceAccessAndCodes`, `TestConformanceCompatKey`, `TestConformanceLookups`, `TestConformancePeerAuth`, `TestNormalizeRoomCode`, `TestDecodeRoomAccessRefusals`, `TestDecodeExternalRefusals`, `TestDecodeUsersRefusals`, `TestCheckersOfTheLaterRequests` |
| Go client: AUTH | `TestAuthConnectMode`, `TestAuthRefusals`, `TestAuthRelayOnlyMode`, `TestAuthOldServerAnswersBadRequest`, `TestAuthTokenOptional` |
| HELLO and names | `TestSecondHelloRefused`, `TestSameAddr`, `TestSameNetworkNeedsIPv4`, `TestIPv6NameNotTakenFromAnotherAddress`, `TestEndpointIPv6PlayersNotSameLAN`, `TestRelayStreamIPv6Viewer` |
| Capabilities | `TestCapsDefault`, `TestCapsRelayDiscoverAndNoPeer`, `TestCapsNeedsHello`, `TestCapsOnlyOnRequest`, `TestCapsBitsDocumented` (this page names every bit) |
| Rooms: compatibility keys | `TestCompatKeyCapBit`, `TestCompatKeySearchAndJoin`, `TestCompatKeyBeforeRoomFull`, `TestCompatKeyJoinByCode`, `TestCompatKeyBounds`, `TestCompatKeyOldClientUnchanged`, `TestCompatKeyStatus`; the C client's `psnr_set_compat_key` in `TestCClient` |
| Notices | `TestNoticeOnlyToClientsThatAsked`, `TestNoticeWantBitCanBeCleared`, `TestNoticeRepeatedToLateAsker`, `TestNoticeBounds`, `TestNoticeWaitsForSignIn`, `TestStopNoticeBeforeShutdown`, `TestStopNoticeIsBounded`, `TestStopSignalSendsNotice`, `TestNoticeTextNeverLogged`, `TestAdminNotice`, `TestAdminNoticeNeedsActions`; Go client `TestConformanceNotice`, `TestDecodeNotice`, `TestCleanNotice` |
| Heartbeat and reported round trip | `TestHeartbeatReportsRTT`, `TestReportedRTTGoesStale` |
| Rooms: limits and sizes | `TestBlobLimit`, `TestPlayerRoomLimit`, `TestSetRoomDataReplyLimit`, `TestJoinReplyLimitJoinRoom`, `TestJoinReplyLimitByCode`, `TestJoinReplyLimitRejoin`, `TestJoinedSizeMatchesReply`, `TestSearchReplyFitsPacket`, `TestSearchFirstEntryTooBig` |
| Rooms: kick, access and codes | `TestRoomKick`, `TestRoomKickDispatchOrder`, `TestInviteOnlyRoom`, `TestRoomAccessErrors`, `TestCodeGuessesCloseTheConnection`, `TestCodeLeavesWithTheRoom`, `TestCodeShape`, `TestCodeMissesCountByAddressAcrossConnections`, `TestAddressCodeMissesExpireWithTheWindow`, `TestAddressCodeMissesAreForgotten` |
| Rooms: message order | `TestRoomEventsFollowTransitions` |
| Layouts of the replies and pushes (sizes and fields, with the sizes and size formulas of section 4 read out of this page) | `TestProtocolLayouts`, `TestProtocolEdgeAnswers` |
| Peer keys | `TestPeerKeyPair`, `TestPeerKeysPerPair`, `TestPeerKeyNeedsBoth`, `TestPeerKeyLateOptIn`, `TestPeerKeyRepeatAndRejoin`, `TestPeerAuthNeedsHello` |
| Scores | `TestBoardLimitAnswersSix`, `TestRankingByIDRefusesBeforeReading`, `TestRankingByIDLargeCountWire` |
| Connection limits and rate | `TestConnLimitPerAddr`, `TestRequestRateLimit`, `TestMaxConnsRefusesBeyondTheTotal`, `TestMaxConnsAndPerAddrCountSeparately`, `TestMaxConnsDefault` |
| UDP probe, guard and drops | `TestUDPLimiter`, `TestUDPLimiterIPv6Prefix`, `TestUDPAdmissionRealPackets`, `TestUDPDropReasonsAndOff`, `TestUDPProbeWriteErrorsAndSourceMismatch`, `TestUDPProbeFromIPv6Dropped`, `TestUDPProbeFromIPv4MappedAccepted`, `TestUDPProbeSourceFamily`, `TestUDPSourceCapacityAccounting` |
| Endpoint choice | `TestLANPublicAddrOff`, `TestLANPublicAddrRemoteViewer`, `TestLANPublicAddrLANViewer`, `TestLANPublicAddrPublicMember` |
| Discovery | `TestDiscoverOffNoReply`, `TestDiscoverReply`, `TestDiscoverWrongLengthAndOtherTypes`, `TestDiscoverSourceClasses`, `TestDiscoverPublicSourceRefused`, `TestDiscoverRateLimited`, `TestDiscoverNameRules` |
| Relay: streams cut off with the pass | `TestRelayStreamEndsWhenAccountRevoked`, `TestRelayStreamEndsWhenKeyRemoved`, `TestRelayStreamEndsWhenPassExpires`, `TestRelayStreamKeepsRunningPastExpiryWithoutRequirement`, `TestRelayReloadRacingStreamSetup`, `TestRelayStreamLeavesNothingBehind`, `TestRelayCutWhileWaitingReleasesAtOnce`, `TestRelayEndedStreamStopsItsTimer`, `TestRelayLegArrivingAfterCutIsClosed` |
| Relay: route, streams, datagrams | `TestRoutePushOnJoin`, `TestRelayStreamRule`, `TestStreamRelay`, `TestUDPRelay`, `TestUDPRelayOff`, `TestUDPRelayFromOtherAddress`, `TestUDPRelayDropAccounting`, `TestUDPRelayRollbackTraffic`, `TestUDPRelayPayloadSizes`, `TestRelayForceRule`, `TestRoutePushForced`, `TestRelayForceNeedsRelay`, `TestAwaitAcceptUsesLegClaimedAtTimeout`, `TestAwaitAcceptClaimedThenFailed`, `TestAwaitAcceptTimesOutWhenUnclaimed` |
| Titles that opt out of peer traffic | `TestNoPeerTitleProbe`, `TestNoPeerTitleHelloFlag`, `TestNoPeerTitleRoute`, `TestNoPeerTitleRelayRefused`, `TestNoPeerTitleRelayCounter` |
| Pass: format, checks, refresh | `TestCheckPassAcceptsAGoodPass`, `TestCheckPassRefusals`, `TestCheckPassSkewAndRevocation`, `TestPassAllowsBoundary`, `TestAuthWithoutPassSettingsIsBadRequest`, `TestAuthBeforeHello`, `TestAuthAcceptsAndRefuses`, `TestConnectionClosedAfterRefusedPasses`, `TestRelayPassNothingAnsweredAfterTheThirdRefusedPass`, `TestRefreshReplacesScopes` |
| Pass: relay requirement | `TestRelayCapsFollowThePass`, `TestCapsWithoutRequirementAreAsBefore`, `TestRelayUDPNeedsPassesAtBothEnds`, `TestRelayUDPWithoutRequirementIsAsBefore`, `TestStreamsNeedPassesAtBothEnds`, `TestStreamAcceptNeedsThePassToo`, `TestStreamErrorCodeIsPass` |
| Pass: accounts, reload, logging | `TestPerAccountConnectionLimit`, `TestTakeoverFreesTheAccountSlotOnce`, `TestReloadEndsPassesOfRemovedKeys`, `TestReloadClosesRevokedAccountsAndKeepsOldSettingsOnError`, `TestPassNeverInTheLog`, `TestSubTagIsKeyed` |
| Connect gate | `TestConnectBeforeHelloIsUnchanged`, `TestConnectGateRefusesEveryRequestBeforeAuth`, `TestConnectPreAuthCapsFollowTheRelaySettings`, `TestConnectGateOpensAfterAuth`, `TestConnectHelloIsInert`, `TestHelloTokenZeroOnlyInConnectMode`, `TestConnectUnauthenticatedHelloHoldsNoName`, `TestConnectNameClashAtAuth`, `TestConnectSubLimitWithTakeover`, `TestConnectUDPProbeNeedsAuth`, `TestConnectRelayDatagramNeedsAuth`, `TestConnectRelayLegNeedsAuth`, `TestConnectUnauthLimits`, `TestConnectCountersReturnToZero`, `TestConnectDeadline`, `TestConnectDeadlineNotExtendedByHeartbeat`, `TestConnectDeadlineCountsFromAccept`, `TestConnectFrameLimitBeforeAuth`, `TestConnectFrameLimitLiftedAfterAuth`, `TestConnectRefusedPasses`, `TestConnectNothingAnsweredAfterTheThirdRefusedPass`, `TestConnectRefresh`, `TestConnectExpiry`, `TestExpiryDoesNotCloseWithoutConnectMode`, `TestConnectOldClientIsRefused`, `TestConnectOffRegistersAtHello`, `TestConnectAndRelayBothRequired`, `TestConnectReload`, `TestConnectTakeoverVictimIsGuarded`, `TestConnectLogHygiene`, `TestConnectStress`, `TestConnectFlags` |

### 15.3 Requirements no test pins

These are stated above from the source. A client or server MAY rely on them, but a change would not fail a test today.

- That the request rate limit counts a frame with a payload under 4 bytes (the silent drop itself is in `TestProtocolEdgeAnswers`).
- Score names are case-sensitive.
- The 62-minute bound on pass lifetime and the 65490-byte
  relay payload limit: both are arithmetic over the constants.
- A stream from a player to themselves.

### 15.4 Not checked

Not run for this page: a server from 0.5.0 or before (the ERROR 1 statements about it are api.md's); any non-loopback network
(the member-endpoint and ROUTE cases for different public addresses were read from the source and checked with synthetic
records); the idle, sign-in, stream-accept and write-stall timeouts as wall-clock waits; outbound-queue overflow close;
the PROXY header; the HTTP and admin endpoints; Windows. See also [testing.md](testing.md).

## 16. What this page does not cover

- The status page, the admin API and `/api/stats`.
- The xlive listener (`-xlive`), which speaks a different session protocol on its own TCP port; see [xlive.md](xlive.md). Its
  sessions are rooms of this server, so they count toward the room limits and are never listed to the titles of this protocol.
- The desktop app's trophy store and local broker.
- What a title does on top: how it maps its own online calls onto rooms and scores. See [integrating.md](integrating.md).
- A game's behavior over the relay, or any compatibility with a title, a platform service or a Sony protocol.
- Real-time titles over the relay. [api.md](api.md#real-time-titles-such-as-rollback) has the advice.

## 17. References

Each entry says where this page relies on it. [standards.md](standards.md) checks them against the code.

### 17.1 Normative references

- **[RFC2119]** Bradner, S., "Key words for use in RFCs to Indicate Requirement Levels", BCP 14, RFC 2119, March 1997,
  <https://www.rfc-editor.org/rfc/rfc2119>. The requirement words ([1](#1-status-and-scope)).
- **[RFC8174]** Leiba, B., "Ambiguity of Uppercase vs Lowercase in RFC 2119 Key Words", BCP 14, RFC 8174, May 2017,
  <https://www.rfc-editor.org/rfc/rfc8174>. The requirement words ([1](#1-status-and-scope)).
- **[RFC4648]** Josefsson, S., "The Base16, Base32, and Base64 Data Encodings", RFC 4648, October 2006,
  <https://www.rfc-editor.org/rfc/rfc4648>. Section 5, without padding: the sign-in pass ([14.3](#143-the-sign-in-pass)).
- **[RFC8032]** Josefsson, S. and I. Liusvaara, "Edwards-Curve Digital Signature Algorithm (EdDSA)", RFC 8032, January 2017,
  <https://www.rfc-editor.org/rfc/rfc8032>. Ed25519, the signature of the sign-in pass ([14.3](#143-the-sign-in-pass)).
- **[RFC8259]** Bray, T., Ed., "The JavaScript Object Notation (JSON) Data Interchange Format", STD 90, RFC 8259, December
  2017, <https://www.rfc-editor.org/rfc/rfc8259>. The payload of the sign-in pass ([14.3](#143-the-sign-in-pass)).
- **[RFC9293]** Eddy, W., Ed., "Transmission Control Protocol (TCP)", STD 7, RFC 9293, August 2022,
  <https://www.rfc-editor.org/rfc/rfc9293>. The connection that carries the frames ([3](#3-framing)) and relay streams
  ([10.2](#102-streams)).
- **[RFC768]** Postel, J., "User Datagram Protocol", STD 6, RFC 768, August 1980, <https://www.rfc-editor.org/rfc/rfc768>.
  The UDP packets ([9](#9-udp)) and relayed datagrams ([10.3](#103-datagrams)).
- **[RFC791]** Postel, J., "Internet Protocol", STD 5, RFC 791, September 1981, <https://www.rfc-editor.org/rfc/rfc791>.
  The IPv4 addresses the protocol carries ([2](#2-conventions), [9.5](#95-ipv6)).

### 17.2 Informative references

- **[RFC1918]** Rekhter, Y., Moskowitz, B., Karrenberg, D., de Groot, G. J., and E. Lear, "Address Allocation for Private
  Internets", BCP 5, RFC 1918, February 1996, <https://www.rfc-editor.org/rfc/rfc1918>. "Private" addresses
  ([7.4](#74-member-endpoint), [9.3](#93-discover)).
- **[RFC6598]** Weil, J., Kuarsingh, V., Donley, C., Liljenstolpe, C., and M. Azinger, "IANA-Reserved IPv4 Prefix for Shared
  Address Space", BCP 153, RFC 6598, April 2012, <https://www.rfc-editor.org/rfc/rfc6598>. "Carrier-grade NAT" addresses
  ([7.4](#74-member-endpoint), [9.3](#93-discover)).
- **[RFC3927]** Cheshire, S., Aboba, B., and E. Guttman, "Dynamic Configuration of IPv4 Link-Local Addresses", RFC 3927, May
  2005, <https://www.rfc-editor.org/rfc/rfc3927>. "Link-local" addresses ([7.4](#74-member-endpoint), [9.3](#93-discover)).
- **[RFC4787]** Audet, F., Ed. and C. Jennings, "Network Address Translation (NAT) Behavioral Requirements for Unicast UDP",
  BCP 127, RFC 4787, January 2007, <https://www.rfc-editor.org/rfc/rfc4787>. Router mapping timeouts, the reason PROBE is
  repeated ([9.2](#92-probe)).
- **[RFC5737]** Arkko, J., Cotton, M., and L. Vegoda, "IPv4 Address Blocks Reserved for Documentation", RFC 5737, January
  2010, <https://www.rfc-editor.org/rfc/rfc5737>. The client address in [Appendix A](#appendix-a-worked-bytes).
- **[RFC7841]** Halpern, J., Ed., Daigle, L., Ed., and O. Kolkman, Ed., "RFC Streams, Headers, and Boilerplates", RFC 7841,
  May 2016, <https://www.rfc-editor.org/rfc/rfc7841>. The status note at the top of this page and this references section.

## Appendix A. Worked bytes

A HELLO request with `req` 1, `comm_id` `NPUA80001`, `online_id` `alice`, `p2p_port` 3658 (0x0E4A), in hex. 34 payload bytes:

Fields: type 0x01, length 0x0022, `req` 00000001, `comm_id` padded to 12 bytes, `online_id` padded to 16 bytes, `p2p_port`
0x0E4A. On the wire, with no spaces:

```text
010022000000014e5055413830303031000000616c69636500000000000000000000000e4a
```

The server's HELLO_ACK for `user_id` 1, a client at 203.0.113.7, `token` 0x1234ABCD and no optional settings, 17 payload
bytes:

```text
81 0011 00000001 00000001 cb007107 1234abcd 06
```

Without spaces: `8100110000000100000001cb0071071234abcd06`.

A heartbeat reporting 35 ms:

```text
02 0006 00000002 0023
```

A GET_CAPS with `req` 3 that asks for notices, then a NOTICE `Restart in 5 min` (16 bytes) with `seconds` 300, sent before
the CAPS reply:

```text
04 0008 00000003 00000001
a9 0016 0000012c 0010 5265737461727420696e2035206d696e
```

An ERROR 5 in answer to a LEAVE_ROOM with `req` 9:

```text
8f 0008 00000009 00000005
```
