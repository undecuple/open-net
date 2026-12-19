# Design note: friends lists and presence

**This note proposes game-facing friends and presence.** The [desktop social companion](app-framework.md)
already handles friend relationships for opted-in profiles. The game protocol has a limited
[visible-room lookup](api.md#matching2-calls) and [online invitations](api.md#invites). Neither is a general
account directory. A port still needs its own identity mapping and consent model.

## What titles ask for

A title's friends layer (the port's NP "basic" module) wants, per player:

- a **friend list** and a **block list**, read by index, with a title-specific maximum (50, 100 or 256 friends; 50 or 256
  blocked, among the titles studied) and a count that always succeeds;
- per friend: an identity, and a **state** (offline or online; some titles also "in a session");
- for a few titles, **32 bytes of opaque presence data** the game sets for itself and reads for each friend who is online;
- **events**: a friend came online, went offline, changed presence data, was added or removed, and a one-time "list changed"
  event after the first load; events are delivered only for real friends and carry no data beyond what was asked;
- a **friends search** that finds a friend's session and joins it (the room id: see GET_USERS with capability bit 14 on `nightly`).

## What exists today

- The desktop app's social service (`app/framework/social.go`): accounts, friend requests, accept, decline, cancel, remove and
  blocks, kept per host, behind mutual TLS, with at most 64 entries a list. It has **no presence** and knows people by
  account ID.
- The game server (`server/`): people by **online ID** (a name from HELLO, not authenticated), rooms, GET_USERS (online if the
  player shares a room with the caller or owns a listed one), invites, and nothing about friends.
- A clamp (`SocialState.ClampFor`) that cuts a list to a title's array size. A bridge to a title must use it: 64 entries
  overrun a 50-entry array.

The two halves do not know each other, and an account ID is not an online ID. That mapping is the main design question.

## The mapping problem

The server cannot tell which account a name belongs to. A pass proves an account to the server but the name is chosen at
HELLO. Presence about a **name** would let anyone connect as a friend's name and appear as that friend (to the friend's friends)
or read what is meant for them. Options:

1. **Mutual listing, names only.** Each player sends their friend list to the server as online IDs. Player X sees player Y's
   presence only when X lists Y **and** Y lists X. Both sides must have said yes, so nobody sees a stranger's presence by listing
   them. The server needs no account store and no link to the social service. It does not stop name squatting (someone who
   connects as Y's friend name appears as that friend), so it fits a group that trusts its names; it is also **simple, small and
   private by construction**.
2. **Bind names to accounts.** A pass-authenticated connection claims a name by first use, as in the [storage design note](tus-design.md); presence is
   then about an account, and the friend graph is the social service's. The server must read that graph (same host, shared
   state, or a call to the service), which couples two components that are separate today.
3. **Both**: mutual listing, plus the name binding where passes exist.

ASSUMPTION: option 1 first, option 3 later. Not decided.

## Proposed shape (option 1)

One GET_CAPS bit, a few new messages (type numbers taken from the free range when built):

| Message | Body | Rule |
|---|---|---|
| SET_FRIENDS | `n u16` (at most 256) `online_id [16]` x n | replaces the caller's friend list for the title; counts against a per-connection rate limit |
| SET_BLOCKED | `n u16` (at most 256) `online_id [16]` x n | the caller's block list; a blocked name never sees the caller's presence and the caller never sees theirs |
| SET_PRESENCE | `state u8`, `data [32]` (opaque) | the caller's state and data; cleared on disconnect |
| GET_FRIENDS | none | one entry per **mutual** friend: `online_id`, `state`, `data` (only when online) |
| FRIEND_EVENT (push) | `kind u8`, `online_id [16]`, `state u8` | sent to mutual friends only when a friend goes online or offline, or lists or unlists the caller; presence data is read with GET_FRIENDS, not pushed |

Rules that make it safe: lists are replaced whole (no partial states to reason about); a name that is not online is simply
absent; the reply and the push never name a player who has not listed the receiver; a list of 256 costs 4 KB and is
rate-limited; everything is per title; nothing is stored (a restart empties the presence, and the client re-sends its lists
on reconnect, as it does for rooms).

**Caps.** The server holds up to 256 on each list (the largest title's size) and the runtime layer clamps to the title's own
maximum with `ClampFor` before it sends or reads, so a 50-entry title is never given 64. The runtime layer is also where
the title's "unknown sender counts" rule and the one-time list-changed event live: they are about the game's own state and need
no server message.

**Friends search.** The runtime layer asks GET_USERS for the friends' names with the room byte (GET_USERS with capability bit 14 on `nightly`),
and may try a nonzero room id. Visibility and space can change before joining. GET_USERS takes 20 names, a title sends up to 25 or 100, so the layer splits the batch.

**Where the list comes from.** On a desktop with the app, the runtime layer reads the account's friends from the social
service and sends each as an online ID. How an account ID becomes an online ID is not solved here: the social service holds a
label per contact, not a game name. Either the user chooses the in-game name per friend in the app, or the app uses the label as the
name. **Decided (2026-12-18 09:07, the project manager, relayed by the host2 coordinator): the user picks the in-game name per friend,
with the label prefilled.** The app suggests the contact's label, and the user confirms or changes the in-game name once for each
friend. A private label therefore never reaches a game unchecked, and the runtime layer sends only names the user has confirmed.

## Not covered

Messages between friends (the server has room messages, which no title uses), clans, a "findable" setting, and friends across
servers (each host has its own list, as the app framework already says).

## Testing and rollout

- Server tests: mutual and one-sided listing, block, a friend going online and offline, presence data only for mutual online
  friends, cleared on disconnect, a list of 256 and one of 257 (ERROR 1), another title's players never seen, the push
  reaching only mutual friends, the rate limit.
- A fuzz target for the new bodies; a model test that runs random sequences of SET_FRIENDS, SET_BLOCKED, connect and
  disconnect against a plain map and compares what each player may see. This is the part most worth the effort: the whole
  point of the feature is who is allowed to see whom.
- C and Go client calls; docs in the same commits.

ESTIMATE: 1 to 2 weeks with tests, option 1 on the server and one client; the app-side bridge and the name mapping extra.

## Open questions

- Option 1, 2 or 3 for names. (How an app contact gets an in-game name is decided: the user picks it per friend, label prefilled,
  see "Where the list comes from".) A confirmed name is still only a name: with option 1 nothing stops another player from using it.
- Whether presence data should also be offered to non-mutual lists (no: it would let a listing reveal a stranger).
- Whether a private server should be able to turn friends off (a setting, off by default like the other optional features).
