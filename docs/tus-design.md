# Design note: per-player storage (TUS-style slots)

**Status: a design, not an implementation and not a promise.** Nothing here exists in the server, the clients or the
protocol. It records what a title's runtime layer needs, what the server could offer, and the choices still open. Sizes of
work are ESTIMATEs.

## What titles ask for

Some titles keep a little data on the network service, per player and per **slot** (a small integer):

- a **save backup**: one blob, about 35 KB in the case studied, written in one call and read back whole;
- **variables**: a signed 64-bit value per slot, slots 1 to 15 or 1 to 26, written by the owner and readable by any player;
- a **short record**: a 64-byte blob per slot;
- a **multi-user read**: the values of one slot for up to 10 players in one call.

The title's runtime layer (the port's NP module) maps its own calls onto whatever the server offers. Two rules come from the
callers: a read of a slot that was never written must be told apart from a read that fails (the runtime reports a different
code for an empty slot, and only on a download), and **every call must finish**: some callers have no timeout and stall the
game if a call is never answered. That second rule already holds for every request the server has (a store call has a 2 s
limit and then ERROR 6, see the server's scores code) and a new store must keep it.

Not covered by this note: blobs over one frame (a frame body is at most 65535 bytes, so about 65,000 bytes of data after the
request fields). A title that stores 250 KB would need a chunked transfer (a `total`, an `offset` and a last-chunk flag per
write) and a server limit on unfinished uploads; that is a separate design and nothing here depends on it.

## What the server has today

No per-player storage. The only per-player data is a score (one number and a 64-byte comment per board, best or, with
[capability bit 13](protocol.md#8-scores) since v0.18.0, latest) in `server/store`, behind an interface with a memory and a file backend, a contract test
(`storetest`) and limits that answer `ErrFull`. TUS fits that shape well: a second interface in the same package, the same
two backends, the same contract-test style, the same error code (ERROR 6 for a full store or a store failure).

## Proposed shape

**Keys.** `(title, owner online ID, kind, slot)`. `kind` is `var` (s64) or `data` (blob). Titles are separate, as for scores.

**Messages** (type numbers to be taken from the free range when it is built; one GET_CAPS bit for the whole family):

| Message | Body | Reply | Rule |
|---|---|---|---|
| TUS_SET_VARS | `n u8` then `n` x (`slot u16`, `value s64`) | OK | the caller's own slots; n at most 26; all or nothing |
| TUS_GET_VARS | `n u8` online IDs (at most 10), `m u8` slots (at most 26) | `n` x `m` entries `found u8`, `value s64` | any player's variables; an unknown player or empty slot is `found` 0, not an error |
| TUS_SET_DATA | `slot u16`, `data blob` (at most 65,000 bytes) | OK | the caller's own slot; replaces the old data |
| TUS_GET_DATA | `owner online_id [16]`, `slot u16` | `found u8`, `data blob` | `found` 0 for an empty slot; the runtime layer compares the size with the one the game asked for (the "serve only when the sizes match" rule belongs there, because only it knows the requested size) |
| TUS_DELETE | `kind u8`, `slot u16` | OK | the caller's own slot |

A data slot may be limited to its owner (a save backup is private) while variables are public by design; the first write
sets which, and the read of a private slot by another player answers as if it were empty.

**Limits** (all new settings with defaults, in the style of the score store's): variable slots per player 32; data slots per
player 4; data bytes per slot 65,000; **total bytes per title** (default 64 MiB) and per player (default 256 KiB); players
with data per title 10,000. Past a limit the request is ERROR 6, as for a full score board. The memory backend counts bytes;
the file backend writes a **second file** (the score file is one JSON document written whole on every change, and 35 KB blobs
would make that write grow a thousandfold). One blob per file, written to a temporary name and renamed, is the simplest
crash-safe layout; a single database file is the alternative and would be a new dependency, which the project avoids.

**Rates.** TUS writes count toward the existing per-connection limit of 200 requests per second, and get their own lower
cap per connection (for example 10 data writes a minute) so a client cannot rewrite a 65 KB blob in a loop.

## Identity: the weak point

The server does not authenticate names. A player's online ID is whatever HELLO said, and a pass (`-require-pass connect`)
proves a login-service account, not ownership of that name. So the owner of a TUS slot is "whoever is connected with that
name": a second player can connect as the same name once the first disconnects, then read or overwrite the first player's
save backup. The score store has the same property, but a lost score matters less than a lost save. Options:

1. **Accept it and say so** (a private server for friends; the data is a convenience backup). Cheapest; the right default for
   a LAN or a small group.
2. **Bind a name to an account** on first use: with a pass, the first TUS write by a name records the account tag the pass
   carries (the `sub`, hashed as the pass code already does), and later writes and private reads need the same tag. A server
   without passes has no account to bind and stays on option 1. This is a new rule and needs its own tests and docs.
3. **Do not offer private slots** on a server without passes: every slot is then public and the runtime layer is told so by the
   capability bits.

ASSUMPTION: option 2 is the target for a public server and option 1 for everything else. Not decided; a decision belongs to the
project owner.

## Testing and rollout

- Contract tests for the store interface, run against both backends (as `storetest` does for scores), including the byte
  limits, a write that fails halfway (no partial slot), a restart round trip, and a name that is not valid UTF-8.
- Server tests per message: own and other slots, the empty case, each limit, the answer when the store fails (always an answer
  within 2 s), another title's data never visible.
- A fuzz target for the new request bodies (the existing wire fuzz targets are the pattern).
- C and Go client calls and tests; docs in `protocol.md`, `api.md`, `integrating.md`, `sdk-guide.md` in the same commits.
- Planted-bug calibration for the fuzz target, and mutation checks on the limit and ownership rules.

ESTIMATE: 3 to 5 days with tests for the server, store and one client; more for the second client and the chunked transfer.

## Open questions

- Is the ownership rule above acceptable, and which option?
- Do any titles need blobs over 65 KB soon enough to design the chunked transfer now?
- Variable slots are numbered from 1 in the callers; the wire form above uses the caller's number unchanged and rejects 0.
