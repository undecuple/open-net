# Design note: storing invites for players who are not online

**Offline delivery is a proposal.** Since v0.18.0 the [online carrier](protocol.md#77-invites)
delivers to a connected player who opted in. A private room can grant one join for ten minutes.
That in-memory permission is separate from an inbox. No message is queued for a disconnected player.

## The gap

The carrier moves an invite to the named player **only if that player is connected at that moment and asked for invites**.
Otherwise the invite is dropped and the sender still gets OK (the same answer in every case, so a caller cannot find out who
is online). On the platform being replaced, an invite is a stored message: the recipient reads it later, from a list, even if
they were away when it was sent. A title's invite screen also lists the ones already received. So today:

- a friend who starts the game a minute after the invite never sees it;
- an invite that arrives while a title is loading, before it asked for pushes, is lost;
- a title that reads its inbox on sign-in finds it empty.

Some of this is fine (a party invite is useless an hour later). The question is how much storage is worth its cost.

## What storing would mean

A per-recipient **mailbox**, keyed by (title, recipient online ID, compared without regard to case), holding invites that
could not be pushed, until they are delivered, expire or are dropped for room.

| Rule | Proposal |
|---|---|
| What is kept | the same fields the carrier moves: sender name, room id, subject, body, data (all unchanged), plus an arrival time |
| When | only when the recipient is not connected, or has not asked for invites; a pushed invite is not kept |
| Size | at most 16 per recipient (the oldest is dropped), 1,000 per title and 10,000 in all; past the totals the invite is dropped as it is today |
| Life | 10 minutes by default, setting `-invite-ttl` up to 24 hours; expired entries are dropped on the next touch and by a sweep |
| Delivery | when the recipient next signs in and asks for invites (the want bit): the stored invites arrive as pushes, oldest first, then are removed. Unacknowledged re-delivery is **not** offered: one delivery, then gone |
| Duplicates | a second invite from the same sender for the same room replaces the first |
| Rooms | a stored invite to an invite-only room gets its join grant when it is **delivered**, not when it is sent, and only if the room still exists and the sender is still in it; a stored invite whose room is gone is dropped silently |
| Memory only | not written to the score file or any file; a restart empties every mailbox |

**Privacy and abuse.** The sender's reply stays OK in every case, so storing adds no oracle for who is online, who exists or
who has asked for invites. Two new limits keep the store from being a way to fill the server: the per-recipient cap above, and
a per-sender cap of storing at most 5 undelivered invites at a time. Invites to names that never connect are the obvious
filler; the totals and the short default life bound them. Nothing in an invite is logged except its sizes, as now. A
**stored** invite is held in server memory for its life; the operator can read it with a debugger, and that is the one new
exposure, so the setting is off by default (`-invite-ttl 0`, the carrier as it is today).

**Identity.** Names are not authenticated (see the storage and friends notes). A stored invite goes to whoever connects with the
recipient's name next. For a party invite that is a small leak; for a private room it hands a join grant to a stranger who took
the name. The mitigation is the same as for the other notes (bind a name to an account on first use where passes are in
force), and until then the grant given at delivery is the existing 10-minute one.

## Wire

No change to the existing messages. When delivery of stored invites is on, the INVITE push is the same one the carrier sends,
with a new GET_CAPS bit saying the server stores; a client that sets the want bit and finds the bit gets the stored ones as
pushes at sign-in, in order, before any other push. A title that reads a message list (rather than reacting to pushes) is
served by the runtime layer from what it received since sign-in; **no list request is proposed**, because a list that can be
read twice needs acknowledgement, expiry of read entries and a second set of limits, and the titles read so far do not need it.

If a later title needs a readable inbox, the extension is two messages (INVITE_LIST with a page, INVITE_DELETE with ids) and a
read flag; the mailbox above already has the shape for it.

## Testing and rollout

- Unit tests of the mailbox: caps per recipient, sender, title and in all; expiry by time (an injected clock, as the invite rate
  tests use); replace on duplicate; oldest first; case-insensitive names.
- Server tests: an invite to an offline player is delivered at sign-in, once; one to a player who has not asked is delivered
  when they do; one to a room that has gone is dropped; the join grant is made at delivery and not before; the reply to the
  sender is OK in every case, byte for byte; with the setting off nothing is stored (the carrier's tests still pass unchanged).
- A model test: random sends, connects, disconnects and room changes against a plain map of what each player may receive.
- A fuzz target for the mailbox operations; docs in the same commits (protocol, api, integrating, operating for the setting).

ESTIMATE: 2 to 3 days with tests, on top of the carrier.

## Open questions

- Is a 10-minute default right, or should the feature stay off until an operator asks for it? (Proposed: off.)
- Does any title need to read invites it has already seen? (None of the reads so far.)
- Should delivery wait for the player to be in the lobby rather than at sign-in? The server cannot tell; the runtime layer can
  hold the push until its screen is ready.
