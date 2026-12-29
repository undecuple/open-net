# The room kit: up to 16 players, datagrams to any member

`client/psnr_room.h` and `client/psnr_room.c` are the [pair kit](pair-kit.md) for a whole room. One player hosts an invite-only
room and shows its 8-character code, the others join by it, and every member gets **its own link to every other member**: a
hello carrying a 32-byte compat key, UDP punching, a fall back to the server's relay, and a round-trip measurement. Then the
game sends an unreliable datagram to one member (`psnr_room_send`) or to all (`psnr_room_broadcast`) and reads whatever
arrives (`psnr_room_recv`), without caring which path each link uses. Members can join and leave at any time while the room
exists. It is MIT, like the rest of the client, and it uses only the public API of [`psnr.h`](../client/psnr.h).

It shares its transport code (the UDP socket layer, hello, ping, relay send, code parsing) with the pair kit in `psnr_peer.c`;
the pair kit's API and behaviour are unchanged. For exactly two players the pair kit is simpler: no events, no member table.

To build it: compile `psnr.c`, `psnr_peer.c` and `psnr_room.c` together, link `psnr::psnr` (the static library includes it), or
with FetchContent link `psnr::room_sources` ([SDK](sdk.md#compile-the-client-with-fetchcontent)). A program that uses both kits
links both targets, and the shared file is built once.

## A minimal use

```c
psnr_room_config cfg;
psnr_room_config_from_env(&cfg);    /* PSNR_SERVER, PSNR_TITLE, PSNR_ROOM, PSNR_PAIR_RELAY, PSNR_ROOM_MAX */
snprintf(cfg.name, sizeof cfg.name, "%s", player_name);
memcpy(cfg.compat_key, build_and_settings_hash, PSNR_ROOMKIT_KEY_LEN);
snprintf(cfg.server_key, sizeof cfg.server_key, "%s", build_hash_hex);   /* optional: the server matches rooms by it */
psnr_room_kit* r = psnr_room_start(&cfg);              /* role: host unless PSNR_ROOM was set */

while (psnr_room_step(r, 50) == PSNR_ROOM_CONNECTING_SERVER) {}
if (psnr_room_state(r) == PSNR_ROOM_FAILED) { show_to_player(psnr_room_error_text(psnr_room_error(r))); return; }
if (psnr_room_is_owner(r)) {                       /* the host: show the code to the others */
    char code[PSNR_ROOMKIT_TEXT_MAX];
    if (psnr_room_text(r, code, sizeof code)) show_to_player(code);
}

for (;;) {                                         /* every frame */
    psnr_room_event ev;
    while (psnr_room_next_event(r, &ev)) handle(&ev);   /* members joining, linking, leaving */

    psnr_room_broadcast(r, &my_state, sizeof my_state);
    uint8_t buf[PSNR_ROOMKIT_MAX_PAYLOAD];
    uint16_t from;
    int n;
    while ((n = psnr_room_recv(r, &from, buf, sizeof buf, 0)) > 0) apply(from, buf, n);
    if (n < 0) break;                              /* the room ended: psnr_room_error */
}
psnr_room_close(r);
```

A runnable version is [`client/examples/pair/room_chat.c`](../client/examples/pair/room_chat.c): up to four terminals, `room_chat host`
prints an invite code, `room_chat join CODE` joins, a typed line goes to everyone, and `/who` shows each member's path and round
trip. Build it with the line in its header.

Nothing runs between calls: no threads, no callbacks. `psnr_room_recv` is what reads the socket (hellos, pings, the server's
pushes and the members' datagrams), so call it every frame even when the game has nothing to read. Only one thread may use a
room at a time. The room allocates once, in `psnr_room_start` (about 200 KB); nothing is allocated per packet.

## Rooms and codes

By default the host requests invite-only access as in the [pair kit](pair-kit.md#rooms-and-codes).
The server creates the room before applying the access change, so the room may briefly be listed.
Close a failed attempt and let the player decide whether to try a different server or host publicly.
Older kits can reach `PSNR_ROOM_IN_ROOM` without an invite when a server lacks code support.
For an invite-only host, check `psnr_room_code(r)` for an eight-character code before displaying an
invitation. If the code is empty after entry, call `psnr_room_close` and tell the player why.
`psnr_room_text` can return a decimal room ID for a public room. The kit never prints the code.

Use `public_room = 1` to list a room and accept joins by ID. `psnr_room_parse_text` reads a code or
a room number. Setting `PSNR_ROOM` uses that parser and selects the join role. For an invite-only
field, set `cfg.room = 0` and pass `NULL` for the parser's ID output, including for eight digits.
`max_members` includes the host and ranges from 2 to 16 (`PSNR_ROOMKIT_MAX_MEMBERS`), with a default of 4. The environment variable
`PSNR_ROOM_MAX` sets this capacity independently of the C macro of the same name. The server makes no room larger than its
`-max-room-members` (16 by default, the kit's own limit): a host that asks for more gets a room of that size, and a join past
it is refused as full ([Limits](#limits)). `psnr_room_max_members(r)` is the size the room got, from the server's
ROOM_JOINED, on every member once IN_ROOM: show and plan for it, not `max_members`.

## Members and links

A nonempty `psnr_room_code(r)` in the room confirms invite admission. An empty code alone cannot
establish public visibility. A one-use invitation can also allow a join by ID. For an explicitly
public host, pass the original configuration to `capture(r, session, config)`. The C++ snapshot
reports the access known at entry without copying the code. The server does not push access changes.

For invite-only hosting, the kit checks `PSNR_CAP_ROOM_CODES` before creation. Servers v0.2.0 through v0.5.0 do not advertise this bit.
Earlier room kits obtained invite codes on those releases, but the current kit refuses invite hosting
there. Both kit versions obtained codes on v0.6.0 through v0.17.0. A missing advertisement or an unconfirmed
access reply gives `PSNR_ROOM_E_REFUSED`. Close the failed handle and retry with a fresh one. A lost connection
or deadline can also end setup. Start a public room only if the player chooses public hosting separately.

`psnr_room_member_count` is the number of **other** members now in the room, and `psnr_room_member_info(r, index, &m)` describes
one: its `member_id` (what `psnr_room_send` takes), `name`, `link`, `rtt_ms` (the round trip over that link, from the kit's own
pings, -1 before the first answer) and `is_owner`. `psnr_room_my_id`, `psnr_room_owner_id`, `psnr_room_max_members` and `psnr_room_code` describe the room.
Each link pings when it comes up and, until one is answered, again 100, 300 and 700 ms later, then once a second, as the
[pair kit](pair-kit.md) does; a pong to any of its last four pings counts. A lost first ping or answer therefore delays a
member's first `rtt_ms` by a tenth of a second or so, not a second. The early pings are ordinary 5-byte pings, so a member with
an older kit answers them. `TestCClientRoomCore` checks the schedule on a simulated clock.
A member is in the table from the moment it is noticed until it leaves.

Each member's link is one of:

| Link | Meaning |
|---|---|
| `PSNR_ROOM_LINK_CONNECTING` | Hello, punch and (after `fallback_ms`) relay are under way; no datagrams yet. |
| `PSNR_ROOM_LINK_DIRECT` | Linked; datagrams go straight to the member. It becomes RELAY when direct goes silent (see [Path changes](#path-changes)). |
| `PSNR_ROOM_LINK_RELAY` | Linked; datagrams go through the server. It becomes DIRECT once a round trip on direct works, for instance when a punch works late. |
| `PSNR_ROOM_LINK_INCOMPATIBLE` | The member's compat key differs. It is never linked and everything from it is ignored. |
| `PSNR_ROOM_LINK_GONE` | The member left. Only the `MEMBER_LEFT` event reports it; the member is out of the table. |

The links are independent: with four members one pair may be DIRECT while another is on the RELAY. A link comes up when each
side has seen the other's hello, as in the pair kit. A link that cannot come up (direct only, with a failed punch) stays
CONNECTING and keeps trying; the room itself does not fail for it.

**Displaying the roster in a game menu.** The optional
[C++17 snapshot](../client/room_snapshot.hpp) reads the room your game already owns.
A second connection with the same player name and address can replace the first one. Keep the game's
network loop running while the menu is open or hidden.

```cpp
#include "room_snapshot.hpp"

// Run on the thread that owns the room, after handling game packets and events.
const auto roster = open_net::rooms::capture(room, session);
```

Add `client/` to the include path. Link the usual room kit. The example has no
renderer dependency. For a menu on another thread, pass the copy through a synchronised queue. Keep the
room handle on the network thread. Increment the game's session number when leaving or reconnecting and
ignore copies from older sessions. Pass `nullptr` with the new number to publish an idle, empty roster.

`roster.count` counts other players. Key each row by `roster.peers[i].id` within the session since a departure can
change the array order. Show the path per player and leave latency blank while `rtt_ms` is negative. The
snapshot omits player names, addresses and invite codes. Run `go test -v ./server -run '^TestCClientRoomSnapshot$'`
on Linux with C and C++17 compilers to check direct and relayed play on loopback.

For a rendered menu, the optional [RmlUi room overlay](../client/overlay/README.md) adds controller navigation,
invite entry and a paged roster. Its SDL2 example runs against the loopback development server.

**Withheld addresses.** The server gives each member's address and P2P port in the room's member list. The kit also accepts an
entry with both zero, as relay-only rooms will send them: it never punches that member or sends it
anything directly (no datagram ever goes to `0.0.0.0`), and it starts the relay hellos at once instead of after `fallback_ms`,
so the link comes up on the RELAY and stays there. In direct-only mode such a member gets nothing and its link stays
CONNECTING. Today's server always fills the address in; `client/test_room_sends.c` checks this with entries made by hand.

## Events

After a live room fails, the room ID, invite, member and owner IDs and roster clear. A game can still
read the queued events, including the closing reason, before it frees the handle.

Poll events with `psnr_room_next_event` in the order they happened. At most 128
wait; if the game does not poll, the oldest are dropped. `psnr_room_step` returns early when one is waiting.

| Event | When |
|---|---|
| `PSNR_ROOM_EV_MEMBER_JOINED` | A member is in the room (also for each member already there when this player joins). Its link is CONNECTING. |
| `PSNR_ROOM_EV_MEMBER_LINKED` | The link came up; `path` is `PSNR_ROOM_LINK_DIRECT` or `_RELAY`. |
| `PSNR_ROOM_EV_MEMBER_INCOMPATIBLE` | The member's build differs. `reason` is `PSNR_ROOM_WHY_KEY` (its hello's key differs) or `_REFUSED` (it told us so). |
| `PSNR_ROOM_EV_MEMBER_LEFT` | The member left or was kicked. `reason` is `PSNR_ROOM_E_SERVER` when the kit dropped it after a server loss (see [Server loss](#server-loss)), else 0. |
| `PSNR_ROOM_EV_OWNER_CHANGED` | The owner changed (the old owner left): `member_id` is the new owner, maybe this player. |
| `PSNR_ROOM_EV_ROOM_CLOSED` | This player is out of the room: the owner kicked it, or the server connection was lost with no direct link left. `reason` is a `PSNR_ROOM_E_*` code; the state is FAILED. |
| `PSNR_ROOM_EV_MEMBER_PATH` | A linked member's path changed: `path` is the new one, `PSNR_ROOM_LINK_DIRECT` or `_RELAY` (see [Path changes](#path-changes)). Added in 0.18.0; a game that ignores unknown events loses nothing, `psnr_room_member_info` shows the same. |
| `PSNR_ROOM_EV_SERVER_LOST` | The server connection was lost; the room stays IN_ROOM with its direct links (see [Server loss](#server-loss)). `reason` is `PSNR_ROOM_E_SERVER`. Added in 0.19.0; a game that ignores unknown events still sees the relayed members leave. |

## Server loss

When the server connection is lost in a live room (a restart, a crash, the network to the server), the match goes on
between the members this player reaches directly:

- members whose link is DIRECT and up stay, and `psnr_room_send` and `psnr_room_broadcast` keep working for them;
- members on the relay, and members whose link was not up yet, leave (`PSNR_ROOM_EV_MEMBER_LEFT`, reason
  `PSNR_ROOM_E_SERVER`); the game hears `PSNR_ROOM_EV_SERVER_LOST` first;
- from then on nobody joins, there is no relay, and owner changes are not heard; a member whose direct path stays
  silent for about 3.5 s leaves the same way, since no server can say it left;
- with no member left, or none linked directly at the loss, the room closes as before (`PSNR_ROOM_EV_ROOM_CLOSED`,
  `PSNR_ROOM_E_SERVER`, state FAILED).

Keep calling `psnr_room_step` (or send and receive) after a loss: about 3.5 s without it, a loading screen for example,
drops every member for good, and so can a lossy link, since there is no relay to fall back on. A member that was already
silent at the loss leaves a step later; if it was the last, `PSNR_ROOM_EV_MEMBER_LEFT` and `PSNR_ROOM_EV_ROOM_CLOSED` arrive
a tick apart.

If the owner leaves or is dropped after the loss, the room has no owner: `psnr_room_owner_id` keeps the old id and
`is_owner` is false for every member. The room code and `psnr_room_id` still read back, but nobody can join with them.

The loss can be one-sided: when only this player's connection to the server breaks, the server keeps it for up to 90 s
and may let new members in that this player never sees. Rosters then differ until the server drops the player: the
others hear it leave and stop answering it, its direct paths go silent, and its room closes.

The kit does not reconnect. A game that wants new players after a loss closes the room and starts a new one. Before the
room is entered, a server loss still fails the handle with `PSNR_ROOM_E_SERVER`. Before 0.19.0 any server loss closed the room.

## Relay modes

Set `cfg.relay` (or `PSNR_PAIR_RELAY=fallback|only|direct`, the pair kit's variable, so one setting forces a path for both kits).

- **Fallback** (default): each link punches directly; after `fallback_ms` (6 s) without a direct hello it also sends through the
  relay. The server must run `-relay` for that; without it a link that cannot punch never comes up.
- **Relay only**: no punching; every datagram goes through the server. The room fails with `PSNR_ROOM_E_NO_RELAY` if the server
  offers no relay. The kit sends nothing to a member's address (no PUNCH, hello, ping or game datagram), reads nothing that
  does not come from the server's address, and leaves its local (LAN) address out of the probe it sends the server, which the
  relay needs. `client/test_room_sends.c` records every datagram the kit sends and checks this.
- **Direct only**: the relay is never used.

### Path changes

In fallback mode with a relay, a linked member's path follows what works, per link:

- A link starts on direct only if both directions are known to work: the member's hello came directly, and no hello of ours went
  through the relay, so its acknowledgement can only be for one sent directly. Otherwise it starts on the relay.
- On direct, the link moves to the relay after 3.5 s without a round trip on the direct path, that is, without a pong over
  direct to one of our own pings sent direct (three ping intervals and half a second for the round trip). Receiving the
  member's datagrams directly is not enough: they prove only one direction.
- On the relay, the kit sends a hello and a ping directly once a second. The first pong that comes back directly moves the link
  to direct. A direct path that works one way only is never used.
- Each change gives `PSNR_ROOM_EV_MEMBER_PATH`. Datagrams are accepted on both paths at all times, so the two ends of a link
  may change a moment apart without losing any.

All of this runs in `psnr_room_recv` and the other calls; nothing is allocated for it. `TestCClientRoomPaths` checks it.

Members can see peer addresses even when the game uses relay only. Use `psnr_room_member_info`
to show the actual route for each linked peer. A **Relay** label describes where the packets travel.
See [protocol limits](protocol.md#147-what-is-not-protected).

**Relay only is a route, not address privacy.** Until relay-only rooms exist, the server still
learns this player's public address and P2P port (from the TCP connection, HELLO and the probe) and hands them to every other
member in `ROOM_JOINED` and `MEMBER_JOINED`, as it hands theirs to this player. A member in fallback mode can punch the
address it was given; this kit ignores what arrives, but the other side has learned the address all the same. Do not tell
players that relay-only mode hides their address.

## The compat key

`cfg.compat_key` is 32 bytes that must match between members: a hash of the game build, region, mod list, patch set and anything
else that makes two copies unable to play together. It is checked **per link**, in the hello. A member whose key differs is not
linked: both sides raise `MEMBER_INCOMPATIBLE` for each other, ignore the other from then on, and the rest of the room is
unaffected. The incompatible member stays in `psnr_room_member_count` (with link INCOMPATIBLE) until it leaves, so the game can
say why a player does not show up. Do not put per-player things in the key (name, language). The server cannot check it for the
room: only members compare.

**The server key** (optional) moves the check to the server, before a player takes a seat. Set `cfg.server_key` to a string of 1
to 64 bytes from `0x21` to `0x7E`, for example the compat key in lower-case hex (exactly 64 characters). The kit sends it with
`psnr_set_compat_key` right after connecting, before `CREATE_ROOM` or the join. The room then carries the key: a joiner with
another key, or with none, is refused with `PSNR_ROOM_E_INCOMPATIBLE` (the server checks the key before the seats, so the
refusal is the same whether the room is full or not), and `SEARCH_ROOMS` lists a public room only to players with the same key.
Empty, the default, sends nothing, as before, and such a player joins only rooms without a key. A key with a byte outside the
range fails the room with `PSNR_ROOM_E_ARG` before it connects. A server from before compatibility keys answers `ERROR 1` and
does not filter; the kit then goes on, and the per-link check above still applies. Set both: the server key keeps other builds
out of the room, and `compat_key` still guards each link. The setting call blocks for at most `connect_ms`, like the connect.

## Datagrams

`psnr_room_send(r, member_id, data, len)` returns 1 sent, 0 dropped because the socket's buffer was full, -1 on an error (not in
the room, bad length, no such member, link not up). `psnr_room_broadcast` sends to every linked member and returns how many it
reached. `psnr_room_recv(r, &from, buf, cap, timeout_ms)` returns the length, 0 for nothing, -1 when the room has ended.

- **Unreliable.** Nothing is queued, acknowledged, resent or ordered; a datagram can be lost, duplicated by the network, or arrive
  late. Whole datagrams only: one `send` is one `recv`, or nothing.
- **Size.** Up to `PSNR_ROOMKIT_MAX_PAYLOAD` (65489) bytes on either path. The framing is the pair kit's: one tag byte (hello
  `0xC1`, ping `0xC2`, pong `0xC3`, game datagram `0xC4`), so a datagram grows by `PSNR_ROOMKIT_OVERHEAD_DIRECT` (1) byte direct
  and `PSNR_ROOMKIT_OVERHEAD_RELAY` (18) relayed. The limit comes from the relay: its 17-byte header plus the tag byte plus 65489
  bytes is 65507, the largest IPv4 UDP datagram, and the direct path uses the same limit. One byte more and `psnr_room_send` or
  `psnr_room_broadcast` returns -1 and sends nothing; the kit never splits a datagram. A receive buffer smaller than the datagram
  drops it.
- **Keep datagrams small anyway.** Anything over the path MTU (about 1200 bytes of payload is safe on the internet, less the
  overhead above) is fragmented by IP, and losing any fragment loses the whole datagram, so loss grows with size. A datagram
  larger than the server's `-relay-rate` burst (one second's worth, 1 MiB by default) is always dropped by the relay. A game that
  packs several resent inputs or replies into one datagram should cap how many it packs, so the worst case stays under about
  1200 bytes, and send the rest in a following datagram.
- **Who is believed.** A datagram is accepted only from a linked member's learned address, or relayed from the server and
  unwrapped with `psnr_relay_unwrap_from` (which checks the server's address). Only a hello teaches a member's address, and
  only one that names the member. Names are compared as a hello carries them (bytes outside printable ASCII read as `?`), so
  UTF-8 names match.
  - A hello from the IP and port the server listed for a member comes first: it is learned even if another port was
    learned for that member before, and then no other port replaces it.
  - Otherwise members behind one router share an IP, so the first compatible hello from an unknown port is matched to the
    member it names at that IP, and a member's datagrams are not taken for another's by mistake. A hello that names no
    member this side has listed yet (its join is still on the way) teaches nothing, and the sender's next hello is matched
    once the roster has it. Two members at one IP whose names read the same are told apart only by hellos from their
    listed ports; otherwise their links relay (or, in direct-only mode, do not come up).
  - A hello from a member's learned port that names anyone else is ignored.
  - A refusal, another kit version or another compat key counts only from the port the server listed for the member, or
    through the relay; from any other port, one learned from the name included, it decides nothing. A member with another
    build whose datagrams never come from its listed port (behind a NAT that changes the port) therefore gets its verdict
    through the relay after the fallback time, or in direct-only mode stays CONNECTING instead of INCOMPATIBLE.
- **Bounded.** The room holds one received game datagram at a time and reads no more from the socket until `psnr_room_recv` takes
  it, so a game that stops calling it loses datagrams in the kernel's buffer, not in memory.

## Limits

- Unreliable datagrams only: no streams, no reliability, no ordering, no fragmentation of its own.
- At most 16 members (`PSNR_ROOMKIT_MAX_MEMBERS`), this player included. IPv4 only. A room another client made larger can be
  joined, but only the first 15 other members get a link and events. A server with the default `-max-room-members` (16) makes
  no room larger than that: a CREATE_ROOM that asks for more gets a room of 16, and its ROOM_JOINED reply says so. A server
  that raises it can hold larger rooms made by other clients.
- **The relay's per-address datagram rate.** Everything a source address sends to the server, its probes and every relayed
  datagram, counts against `-max-udp-rate` (1000 a second by default) in total ("What the relay carries" in [Protocol](api.md)),
  and players behind one router share it. In a relayed room a broadcast to 15 members is 15 datagrams from the sender; four
  members at 60 datagrams a second to each other are about 720 a second from one household. Relayed bytes also count against the
  server's `-relay-rate` caps. Send per-member only what that member needs. [Cost per member](#cost-per-member) has the numbers
  for a full room.
- One thread per room; call `psnr_room_recv` every frame.

## Cost per member

Every member keeps a link to every other member, so a room of n members has n(n-1) directed links and the kit's own traffic
grows with the square of n. These are the kit's numbers for a full room of 16 (15 links per player), from the constants in
`psnr_room.c`; the relayed total was measured with `TestCClientRoomSize` (below).

| What | Per player | Whole room of 16 |
|---|---|---|
| Idle, every link direct: a ping a second on each link (5 bytes) and a pong for each member's ping | 30 datagrams/s sent, 30 received | 480/s, none through the server |
| Idle, every link relayed (relay-only mode) | 30 datagrams/s to the server (22 bytes each with the relay header), 30 from it | 480/s into the server and 480/s out (measured: 480/s) |
| Idle, fallback mode with a link on the relay: the same pings and pongs, plus a hello (53 bytes) and a ping sent direct once a second to see whether direct works again | 2 more direct datagrams/s per relayed link | - |
| Joining: per link not yet up, every 250 ms a punch (9 bytes) and a hello direct, and a hello through the relay once it is in use (after `fallback_ms`, or at once in relay-only mode), and one answer to each hello | a new member: up to 180 datagrams/s for its 15 links until they are up, plus the answers; the others: up to 12/s for the one new link | measured on the relay only: about 1000 relayed datagrams in the second all 16 joined |
| Keep-alive probe to the server | one every 15 s | - |
| A broadcast of the game's at B a second | 15B datagrams/s sent (each through the server when relayed), 15B received | 240B/s |

Against the server's defaults:

- **`-max-udp-rate`** (1000 datagrams a second per source address, `max-udp-rate` in [UDP guardrails](udp-guardrails.md)): a
  player on its own address with all 15 links relayed uses 30/s at idle, and can broadcast up to about 60 a second (30 + 15 x 64
  = 990). Players behind one router share the limit: 16 of them with every link relayed use 480/s at idle, which leaves room for
  only about 2 broadcasts a second each. A datagram over the limit is dropped, not queued.
- **`-relay-rate`** (1 MiB/s of relayed payload per player's datagrams by default) counts payload bytes. At idle a player's
  pings and pongs are 150 bytes a second. A player broadcasting a 1000-byte state 60 times a second to 15 relayed members sends
  about 0.9 MB/s, just under it.
- **`-relay-rate-room`** (off by default) caps a room's relayed bytes, all members together: the room's 16 x 15 x B x (payload + 1)
  bytes a second when every link is relayed. **`-relay-rate-total`** caps the whole relay. An operator who sets either should
  size it for the largest rooms the titles use.
- **`-max-room-members`** (16 by default) is the largest room the server makes, so the numbers above are the most one room of
  this kit can cost a default server. A server that raises it for other clients' larger rooms raises these numbers with the
  square of the size.
- **Work per call.** Each `psnr_room_recv` reads at most 64 datagrams from the socket before it returns, and `live_tick` walks
  the 16 member slots; a full room at 60 broadcasts a second brings each player about 900 game datagrams a second, about 15 a
  frame at 60 frames a second.

### Relay settings for a full room

What one member of a full room of 16 sends through the relay when every link is relayed, for a game that broadcasts a state of
P bytes B times a second to every other member. `-relay-rate` counts the payload after the 17-byte relay header, so a game
datagram costs P + 1 bytes (the kit's type byte) and each idle ping or pong 5 bytes; `-max-udp-rate` counts datagrams per source
address. So each member needs:

- **`-relay-rate`:** 15 x B x (P + 1) + 150 bytes a second (15 links, 30 idle pings and pongs of 5 bytes);
- **`-max-udp-rate`:** 30 + 15 x B datagrams a second from its address, more while members join (up to 180 a second for a new
  member until its links are up);
- **the room as a whole** (`-relay-rate-room`, and its share of `-relay-rate-total`): 16 times the `-relay-rate` figure, in and
  again out, plus the headers on the wire (17 bytes in, 9 out, and 28 of IPv4 and UDP each way).

| B (per second) | P (bytes) | `-relay-rate` per member | Datagrams per member | Whole room, payload each way |
|---|---|---|---|---|
| 20 | 250 | 75,450 B/s | 330/s | 1,207,200 B/s (9.7 Mbit/s) |
| 30 | 250 | 113,100 B/s | 480/s | 1,809,600 B/s (14.5 Mbit/s) |
| 30 | 1000 | 450,600 B/s | 480/s | 7,209,600 B/s (57.7 Mbit/s) |
| 60 | 250 | 226,050 B/s | 930/s | 3,616,800 B/s (28.9 Mbit/s) |
| 60 | 500 | 451,050 B/s | 930/s | 7,216,800 B/s (57.7 Mbit/s) |
| 60 | 1000 | 901,050 B/s | 930/s | 14,416,800 B/s (115.3 Mbit/s) |

What to set:

- **`-relay-rate`:** keep the default, 1 MiB/s (1,048,576), for any state of up to 1163 bytes at 60 a second (2328 at 30, 3493
  at 20). For a larger state, set it to the formula's value plus a quarter for bursts: a 1500-byte state at 60 a second needs
  1,351,050 B/s, so about 1,700,000. It also caps each direction of a relay stream, so it is the most one member can push.
- **`-max-udp-rate`:** keep the default, 1000, while each player has an address of their own and the game broadcasts at most 64
  times a second (930 at 60). Players behind one router share it: k of them need k x (30 + 15 x B), so four players of one
  household at 60 a second need 3720; set 4000. Raise it only if `udp_drops.rate_limit` in `/api/stats` shows real players
  being dropped.
- **`-relay-rate-room` and `-relay-rate-total`:** a room cap below the "whole room" figure drops datagrams from that room only;
  the total should hold the number of full rooms you expect to relay at once and stay below your uplink. One full room at 60
  states of 250 bytes a second is about 29 Mbit/s each way before headers, so a 100 Mbit/s uplink relays about three.

`TestCClientRoomSize` (`server/client_room_size_test.go`, `client/test_room_size.c`) runs rooms of 10 and 16 members on
loopback (direct, and 16 on the relay only): every link comes up, one more join is refused with `PSNR_ROOM_E_FULL`, a
datagram from each member reaches every other, and after one member leaves the rest stay linked and exchange again. On
loopback every link of a 16-member room was up about 0.26 s after the last member entered the room on direct, and about
0.76 s on the relay only. All the members there share 127.0.0.1, so the relay case also shows that 16 players behind one
address stay under the default per-address limit at idle.

## Known limits

**An invite-only room starts public.** The host sends CREATE_ROOM with `flags` 0, then SET_ROOM_ACCESS. A player who finds the
room with SEARCH_ROOMS before the access change has been applied can join it by ID. The kit then fails with
`PSNR_ROOM_E_REFUSED` and never admits the player. `TestCClientInviteWindow` shows this, and the proposed CAPS-gated
"invite-only at creation" byte for CREATE_ROOM is described under [Known limits](pair-kit.md#known-limits) in the pair kit's
page. Both kits would use it.

## Building a cellRudp or Signaling bridge on it

A PS3 game that runs its session on `sceNpSignaling` and `cellRudp` (Ratchet & Clank: All 4 One, Full Frontal Assault) needs, per
room member, an unreliable datagram channel with direct UDP when possible and a relay otherwise, and builds its own reliability
above it. The room kit is that channel:

- **Signaling contexts.** Map each `sceNpSignalingActivateConnection` of a peer to a member: keep a table from the game's peer
  (its NP ID) to the `member_id` (the member's `name` is the online ID the game logged in with, so the table can be keyed on it).
  `MEMBER_LINKED` is the "connection established" callback, with `path` for the connection info (direct or
  relayed) and `rtt_ms` for the ping; `MEMBER_LEFT` and `MEMBER_INCOMPATIBLE` are "connection lost".
- **Room membership.** `MEMBER_JOINED` and `MEMBER_LEFT` feed the game's room/lobby events, and `OWNER_CHANGED` its host
  migration. Set the compat key from what the game checks before play, so a different patch never links.
- **cellRudp.** Open one rudp context per member. Its send callback calls `psnr_room_send(r, member_id, ...)` with the packet cellRudp
  built; what `psnr_room_recv` returns for that `from` is fed to the context. The kit does not retransmit: cellRudp's own
  reliability does, so keep its timeouts above the relay's extra delay. A cellRudp packet is under about 1200 bytes, so it
  fits the direct path's MTU.
- **Thread.** Run all room calls on the bridge's one worker thread, with the loop above at a steady rate (at least every 25 ms
  so hellos and pings keep up); queue game requests to it.

This is a recipe, not tested against a game: the kit has been run only against the native test and the example.

See also the [pair kit](pair-kit.md), the [SDK](sdk.md) and the [protocol](api.md).
