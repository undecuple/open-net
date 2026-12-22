# The pair kit: two players in a few calls

`client/psnr_pair.h` and `client/psnr_pair.c` turn the glue every two-player port writes on top of the C client into a few
calls: the host creates an invite-only room and shows its 8-character code, the guest joins by that code, both learn the other's address, punch UDP
directly and fall back to the server's relay if that fails, then move game datagrams without caring which path is in use.
Before the session starts the two sides compare a 32-byte compat key, so a player with a different build is refused with a
clear reason. It is MIT, like the rest of the client, and it uses only the public API of [`psnr.h`](../client/psnr.h).

This is the layer above the [C client](sdk.md). For up to 16 players use the [room kit](room-kit.md), the same transport for a
whole room. If you need room lists, scores or your own transport, use the client directly ([Integrating](integrating.md), [Protocol](api.md)).

To build it: compile `psnr.c`, `psnr_peer.c` (the transport code the pair and [room](room-kit.md) kits share) and `psnr_pair.c` together, link `psnr::psnr` (the static library includes the kit), or with
FetchContent link `psnr::pair_sources`, which adds the kit on top of `psnr::sources` ([SDK](sdk.md#compile-the-client-with-fetchcontent)).

## A minimal use

```c
psnr_pair_config cfg;
psnr_pair_config_from_env(&cfg);               /* PSNR_SERVER, PSNR_TITLE, PSNR_ROOM, PSNR_PAIR_RELAY */
snprintf(cfg.name, sizeof cfg.name, "%s", player_name);
memcpy(cfg.compat_key, build_and_settings_hash, PSNR_PAIR_KEY_LEN);
psnr_pair* p = psnr_pair_start(&cfg);          /* role: host unless PSNR_ROOM was set */

int state;
while ((state = psnr_pair_step(p, 50)) != PSNR_PAIR_READY && state != PSNR_PAIR_FAILED) {
    char code[PSNR_PAIR_ROOM_TEXT_MAX];          /* the host: show the code once the room is set up */
    if (psnr_pair_is_host(p) && psnr_pair_room_text(p, code, sizeof code)) show_to_player(code);
}
if (state == PSNR_PAIR_FAILED) { show_to_player(psnr_pair_error_text(psnr_pair_error(p))); return; }

for (;;) {                                     /* every frame */
    psnr_pair_send(p, &my_input, sizeof my_input);
    uint8_t buf[PSNR_PAIR_MAX_PAYLOAD];
    int n = psnr_pair_recv(p, buf, sizeof buf, 0);   /* 0: nothing yet, -1: the pair ended */
    if (n > 0) apply(buf, n);
}
```

A runnable version is [`client/examples/pair/pair_chat.c`](../client/examples/pair/pair_chat.c): `pair_chat host` prints an
invite code, `pair_chat join CODE` joins with it, and lines typed on one side print on the other with the path and the round
trip. Build it with the line in its header.

## Rooms and codes

By default the host requests invite-only access with SET_ROOM_ACCESS after CREATE_ROOM. The room can be
listed until the server confirms the change. After confirmation it disappears from SEARCH_ROOMS and the
status page. A numeric ID alone cannot admit a new guest. Share the eight-character code privately.
It stops working when the room closes or becomes public.
The code uses `0123456789ABCDEFGHJKMNPQRSTVWXYZ`. See [Rooms](api.md#rooms) for access rules.

- **Showing it.** `psnr_pair_room_text(p, buf, size)` writes what the host shows the other player: the code if there is one,
  else the room's decimal ID. `psnr_pair_code(p)` is the code alone, or `""` without one. Both are empty until the room is set
  up, and so is `psnr_pair_room`, so the numeric ID of a private room is never there before its code. The kit never prints or
  logs the code: it leaves the kit only through these calls.
- **Joining.** Set `cfg.code`, or `cfg.room`, or let `psnr_pair_parse_room(text, &cfg.room, cfg.code)` fill the right one from
  what the player typed. A text of exactly 8 characters from the symbols above is a code, read case-insensitively with `O` as
  `0` and `I` or `L` as `1` (the server does the same): the guest joins with JOIN_BY_CODE. Decimal digits are a room ID and
  join with JOIN_ROOM. A wrong or expired code, like an unknown room, ends with `PSNR_PAIR_E_ROOM`. An 8-digit text could be
  either, so the parser returns it as a code and also fills the ID, and the guest tries the ID if the code is not found.
  For a dedicated invite field, set `cfg.room = 0` and pass `NULL` for the parser's ID output.
- **`PSNR_ROOM`** goes through the same parser in `psnr_pair_config_from_env`, so it can hold a code or a number. The desktop
  app's Play sets it to a numeric room ID. A join by ID alone does not establish visibility because a one-use
  invitation can also grant access by ID.
- **`public_room`.** `cfg.public_room = 1` keeps the room public: it is listed, joined by its numeric ID, and
  `psnr_pair_code` is `""`. Use it when the game wants the session in the room list or reached from the desktop app's Play.
- **Across SDK versions.** If invite setup fails, close the pair and explain the failure. Never retry in
  public mode without a separate player choice. Older kits can stay public if the server answers
  SET_ROOM_ACCESS with “bad request”. For those builds, even after `psnr_pair_room(p)` returns an ID,
  require a nonempty `psnr_pair_code(p)` before offering an invite. If it is empty, call `psnr_pair_close`.

The pair is not thread-safe and starts no threads: one thread drives it. `psnr_pair_recv` is also what reads the socket
once the pair is READY, so call it every frame even when you expect nothing.

## States

For invite-only hosting, the kit checks `PSNR_CAP_ROOM_CODES` before creating a room. Servers v0.2.0 through
v0.5.0 do not advertise this bit. Earlier pair kits obtained invite codes on those releases, but the
current kit refuses invite hosting there. Both kit versions obtained codes on v0.6.0 through v0.17.0.
A missing advertisement or an unconfirmed access change gives `PSNR_PAIR_E_REFUSED`. A connection loss or timeout
can also end setup. Close the failed pair and start a fresh attempt. Offer public hosting only as
a separate choice. Creation and access confirmation still take two requests.

`psnr_pair_step(p, timeout_ms)` does the timed work, reads the UDP socket for at most `timeout_ms` and returns the state;
`psnr_pair_wait(p, timeout_ms)` is the blocking form that loops until READY, FAILED or the time is up.

| State | Meaning |
|---|---|
| `PSNR_PAIR_CONNECTING_SERVER` | Connecting to the server, probing its UDP port, creating or joining the room (and, for a host, making it invite-only). |
| `PSNR_PAIR_WAITING_FOR_PEER` | Host only: in the room (its code is `psnr_pair_code`), nobody has joined. |
| `PSNR_PAIR_PUNCHING` | Both known. PUNCH packets and hellos go directly to the other player's endpoint. |
| `PSNR_PAIR_RELAYING` | The relay is in use as well: after `fallback_ms` in fallback mode, from the start in relay-only mode. |
| `PSNR_PAIR_READY` | Hellos exchanged and the keys match. `psnr_pair_send` and `psnr_pair_recv` work. |
| `PSNR_PAIR_FAILED` | `psnr_pair_error` says why; the pair is finished. Close it. |

The errors are `PSNR_PAIR_E_*`, each with a sentence from `psnr_pair_error_text`: the server is unreachable or did not
answer; the room was not found or is full; the other player runs a different build or settings (`E_INCOMPATIBLE`); nobody
answered within the overall timeout; the punch failed and the relay is off (`E_PUNCH`); the relay was asked for but the server
has none (`E_NO_RELAY`); the other player left; the name is taken or the server refused the request; and no socket or memory.

The overall `timeout_ms` counts from `psnr_pair_start` (default 120 s for a host, who may be waiting for a friend, and 30 s for
a guest). It stops counting at READY. The first `psnr_pair_step` makes one blocking call, the TCP connect and HELLO to the
server, bounded by `connect_ms` (10 s by default); a host name is also resolved there and no timeout bounds that, so give an IPv4
address where it matters. `psnr_pair_wait` caps that call at its own timeout instead and retries it on the next call if the
caller's time ran out first.

## Relay modes

| Mode (`cfg.relay`, `PSNR_PAIR_RELAY=`) | Use it when |
|---|---|
| `PSNR_PAIR_RELAY_FALLBACK` (`fallback`, the default) | Almost always. Punch directly; if nothing came back after `fallback_ms` (6 s) also send hellos through the relay. Once READY the pair moves to the relay when direct goes silent and back when direct answers again (see below). |
| `PSNR_PAIR_RELAY_ONLY` (`only`) | Use it to test the relay or when direct UDP fails. The server must offer relay service or the pair fails with `PSNR_PAIR_E_NO_RELAY`. |
| `PSNR_PAIR_DIRECT_ONLY` (`direct`) | The game must not cost the server's bandwidth. After `fallback_ms` without a hello the pair fails with `E_PUNCH`; raise `fallback_ms` for slow NATs. |

**Address visibility.** Room members can learn each other's IP addresses and ports even when both players
select relay only. Explain this before they join. A relay indicator describes the route used by game packets.
See [protocol limits](protocol.md#147-what-is-not-protected).

Relayed traffic costs the host of the server bandwidth ([Protocol](api.md), "What the relay carries"), and adds the path to the
server and back. `psnr_pair_path` tells the game which path it sends on (`PSNR_PAIR_PATH_DIRECT` or `_RELAY`) so it can show
it. In fallback mode with a relay it can change at any time while READY:

- The pair becomes READY on direct only if both directions are known to work: the peer's hello came directly, and no hello of
  ours went through the relay, so its acknowledgement can only be for one sent directly. Otherwise it starts on the relay.
- On direct, it moves to the relay after 3.5 s without a round trip on the direct path, that is, without a pong over direct to
  one of its own pings sent direct (three ping intervals and half a second for the round trip). Datagrams from the peer that
  arrive directly are not enough: they prove only one direction.
- On the relay, it sends a hello and a ping directly with each of its pings (once a second, more often just after READY:
  see [What goes on the wire](#what-goes-on-the-wire)). The first pong that comes back directly moves it to direct. A direct path that works one way only is never used.

Each side decides for itself and accepts datagrams on both paths at all times, so the two sides may change a moment apart
without losing any. A lockstep game waits for the change and then plays on. `psnr_pair_recv` and `psnr_pair_send` do this
work; nothing is allocated for it. Poll `psnr_pair_path` to show the change. `TestCClientPairPaths` checks it, with the direct
path cut both ways and one way.

## The compat key

`cfg.compat_key` is 32 bytes both players must set identically. Put in it what must match for the two games to stay in
step: a hash of the build (executable or game code and version), of the settings that change the simulation (rules, difficulty,
region, mod list, patch set) and of the data it depends on. Do not put per-player things in it (name, language, graphics
options) and nothing secret: it is compared in clear between the peers. A SHA-256 of a canonical string works well; zeros are
fine for a game with no variants.

The keys are compared in the kit's hello on the pair channel, before READY. A mismatch fails both sides with
`PSNR_PAIR_E_INCOMPATIBLE`, "the other player runs a different build or settings": the side that sees it first tells the
other. A refusal, another kit version or another key counts only from the port the server gave for the other player, or
through the relay; from any other port, one learned from the name included, it is ignored. A player with another build
whose datagrams never come from that port (behind a NAT that changes the port) is therefore refused through the relay
after the fallback time, or in direct-only mode the pair ends with `E_PUNCH` instead. This check is the kit's own and is
separate from the server's room compat key (`psnr_set_compat_key`), which the kit does not set; a game that wants rooms
filtered on the server can set it too.

## Environment variables

`psnr_pair_config_from_env` reads the variables the desktop app's Play sets, and one more:

| Variable | Sets |
|---|---|
| `PSNR_SERVER` | `host` and `port` (`host[:port]`). Unset: the function returns 0, stay offline. |
| `PSNR_TITLE` | `title`, a title ID such as `NPWR00860_00`. Unset: `PAIR00000_00`. |
| `PSNR_ROOM` | The room to join: an 8-character invite code (`code`) or a room ID, 1 to 9007199254740991 (`room`); its presence makes the role guest. |
| `PSNR_PAIR_RELAY` | `fallback`, `only` or `direct`. Anything else gives -1. |

The name and the compat key are the game's to set. A value that is set but invalid gives -1, as with the `psnr_env_*`
helpers.

For a deterministic game that wants input exchange, a resend and a desync report on top of this, see the
[lockstep kit](lockstep-kit.md).

## What goes on the wire

Every datagram on the pair channel starts with one tag byte: `0xC1` hello, `0xC2` ping, `0xC3` pong, `0xC4` game
datagram. A game datagram costs 1 byte directly and 18 relayed (the tag and the relay's 17-byte header); the largest is
`PSNR_PAIR_MAX_PAYLOAD`, 65489 bytes, though anything over about 1200 bytes is fragmented by IP. The kit accepts a
datagram only from the other player's endpoint or from the server. Only a hello naming the other player teaches its
endpoint, from the IP address the server gave: one from the port the server gave comes first and is then fixed;
otherwise the first compatible hello from another port is learned, until one from the server's port arrives. A hello
from the learned port that names anyone else is ignored. Relayed datagrams are unwrapped with `psnr_relay_unwrap_from`
and must come from the other player's user id. `psnr_pair_rtt_ms` is the round trip of the kit's own ping, measured on
the pair channel: the path between the two players, not to the server. The kit pings at READY and, until one is answered
(the room kit does the same on each link), again 100, 300 and 700 ms after READY, then once a second; a pong to any of
its last 16 pings counts. A lost first ping or answer therefore delays the first measurement by a tenth of a second or
so, not a second. The early pings are ordinary 5-byte pings: the wire format is the same, and a peer with an older kit
answers them.
`psnr_pair_measure_rtt(p, count, spacing_ms)` asks for a short measuring burst: `count` more of the same pings (1 to 16),
`spacing_ms` apart (20 to 1000), on the current path (direct or relay), then once a second again. It forgets the earlier
samples, and the pair refuses a burst within 5 seconds of the last one, so a game that retries cannot loop bursts.
`psnr_pair_rtt_samples` gives the round trips measured since then, oldest first, the last 16 at most. The lockstep kit uses
both for its automatic delay ([lockstep-kit.md](lockstep-kit.md#delay)). Ten pings in under a second are a few hundred bytes,
far below the server's UDP and relay limits.
`TestCClientPairCore` checks the schedule and the burst's limits on a simulated clock, and `TestCClientPairPaths` with each
side's first ping, then its first pong, dropped.

## Limits

- Two players, host and guest. A third cannot join; use the client's rooms for more.
- Datagrams only: no streams, no ordering, no resend. A zero-length datagram cannot be sent.
- No NAT type detection. The kit punches and, if nothing arrives within `fallback_ms`, relays; it does not tell a player
  why a punch failed. A router that picks a new port per destination cannot be punched, only relayed.
- Two players behind one router (the same public address) are not supported on the direct path: their hairpin traffic
  depends on the router. Use relay only for them.
- IPv4 only, like the client.
- The pair does not rejoin: if the server connection drops, a direct session goes on but a relayed one ends (`E_SERVER`), and
  if the other player leaves the room both end with `E_PEER_LEFT`.
- The kit never reads the environment on its own, starts no threads and allocates once, in `psnr_pair_start`.

## Known limits

**An invite-only room starts public.** The host sends CREATE_ROOM with `flags` 0 and asks for invite-only access with
SET_ROOM_ACCESS only when ROOM_JOINED has come back. Until the server has applied that change the room is public: SEARCH_ROOMS
lists it and JOIN_ROOM by its ID gets in. The kit never admits a player who joins in that window. It sees the MEMBER_JOINED push
before the access reply and fails with `PSNR_PAIR_E_REFUSED`, and the room kit does the same. A stranger who searches at the
right moment can still make hosting fail, and the room shows in the list for a moment. `TestCClientInviteWindow`
(`client/test_invite_window.c`) shows this for both kits by stepping the host one call at a time. It is an expected failure,
kept strict: it fails once the window is closed, so that it is then turned into a plain check.

Proposed fix (needs a server change, not made yet): a new GET_CAPS bit, "invite-only at creation". With the bit set,
CREATE_ROOM takes one optional byte after `member_data`, `access u8`, where 1 creates the room invite-only, so it is never
listed or joinable by ID. The kits already send GET_CAPS before CREATE_ROOM. They would send the byte only when the bit is set,
then send SET_ROOM_ACCESS as now to get the code. Against a server without the bit they keep today's two requests and the
MEMBER_JOINED check. The room `flags` are not used for this, because games own them and search on them.
