# Design note: clans (NP Clans style)

**Status: a design, not an implementation and not a promise.** Nothing here exists in the server, the clients or the protocol.
It records what one title's clan feature asks of a server, a data model that would answer it, and the scope questions the
project owner has to settle first. Sizes of work are ESTIMATEs.

## What the title uses

Read from the title's own code, not from a server: 25 calls of the platform's clan library (plus two clan-related score
calls), all made through one game class with blocking calls, one request handle per call. A player joins a clan only by
invitation. Features:

| Feature | What it does |
|---|---|
| Own clan | list the player's clans (page 0, 10 entries; only entry 0 is read); role 4 is leader, 0 or 1 means no clan |
| Create, disband, hand over | create a clan, disband it, change a member's role to 4 |
| Rosters | members, and invitations sent, in pages of 64 entries of 0x14C bytes |
| Invitations | send (a subject and the player's text), cancel, accept |
| Kick and leave | kick a member, leave a clan |
| Message board | post (7 days), retrieve in pages of 10 entries of 0x678 bytes, bodies up to 1200 bytes read |
| Challenges | post a challenge (602 s, no data) with a marker announcement (602 s, or 6 h in a sibling title), retrieve and remove, received and posted |
| Lookups | clan info, search by name, clans of a player |

Six lists are re-read every 15 s while their screen is open, so a read must be cheap.

## What the server would have to hold

- **Clan:** an id (never 0 and never 0xFFFFFFFF), a name unique among clans (up to 64 bytes), a tag unique among clans (up to 8).
- **Membership:** by online ID, role 2 to 4, status 1 (joined) or 2 (invited). An invited entry must carry role 0 or 1, or the
  game shows the player as a member. At most one joined clan per player.
- **Messages:** an id, a subject (up to 54 bytes), a body (up to 1536; **truncate, do not reject**), an expiry.
- **Challenges:** from, to, a subject, a body, an expiry.
- **Struct sizes the title expects:** 0x60, 0x54, 0x238, 0x14C and 0x678 bytes (the runtime layer fills them; the server holds
  the fields, not the structs).
- **Errors the title reacts to:** only the three that create-clan can return: a duplicate name (0x8002283A), a duplicate tag
  (0x8002283F) and a refused word (0x80022844). Every other failure shows a generic error and is harmless.

**Quirks to tolerate:** send-message and modify-message never write the subject bytes, so the subject is truncated, not
trusted; a sibling title leaves stack garbage in the options word of its challenge posts, which the server ignores; a marker
announcement can arrive without its challenge; and if the clan library fails to start, the title tears down all its online
services, so a server that is not ready should answer, not stay silent.

## Proposed shape

A new request family behind one GET_CAPS bit, in the style of the existing messages (a 4-byte request id first, one reply per
request, answered within a second, ERROR 6 for a full or failing store, as for scores). The server stores fields; the runtime
layer builds the title's structs and maps the three error codes.

| Message | Body (summary) | Notes |
|---|---|---|
| CLAN_LIST_MINE | none | the caller's clan id, role and status |
| CLAN_CREATE | name, tag | ERROR code for a duplicate name or tag (new codes, mapped by the runtime layer) |
| CLAN_INFO / CLAN_SEARCH | id, or a name prefix and a page | read only, capped page size |
| CLAN_MEMBERS | clan id, page | members and pending invitations |
| CLAN_INVITE, CLAN_ACCEPT, CLAN_CANCEL | clan id, online ID, subject, text | invitations are the only way in |
| CLAN_ROLE, CLAN_KICK, CLAN_LEAVE, CLAN_DISBAND | clan id, member, role | leader-only rules enforced by the server |
| CLAN_POST, CLAN_BOARD, CLAN_CHALLENGE_* | clan id, subject, body | expiry set by the server from its clock; expired entries dropped |

Limits as new settings with defaults, in the style of the score store: clans per title, members per clan, messages per clan,
challenges per clan, bytes per body; a store that is full answers ERROR 6. Storage is a third interface in `server/store` with
a memory and a file backend and a shared contract test. A refused word is a list the host supplies (a file, off by default); the
server ships no word list.

**Identity.** The same weak point as the storage and presence notes: names are not authenticated, so a clan leader is "whoever
connects with the name". Clans make it worse, because a squatter could disband a clan. The options are the same (accept it on a
private server, or bind names to a pass account on first use), and the decision belongs to the owner.

## Scope questions for the project owner

1. **The title's own web stats service** (a separate HTTP service plus a ticket check, used by a different title for its
   leaderboards and profiles): it is not the platform's network, and a small replacement HTTP service would be reachable
   without patching the game. It is also a publisher-style service, and ROADMAP.md rules those out; a decision is needed before
   anyone writes it. Its text formats are now recorded, so it would be a small separate service, not part of the game
   protocol server.
2. **The Medius side of the same title family:** the multiplayer of two titles runs over the Medius protocol, not over this
   server. The Medius scope note already scopes a named-profile front end; whether these two titles join that design (keeping
   the games' own client and running a compatible server) or not is a decision for the owner, and this note builds nothing
   toward it. What stays here either way: the ticket, scores, per-player storage, friends and these clans.
3. **A synthetic local ticket** for any of this (see the ticket gap report): not decided, and clans do not need one on the
   server side, since the ticket is checked by other servers.

## Testing and rollout

- Store contract tests on both backends (uniqueness of name and tag, one joined clan per player, role rules, expiry, limits, a
  restart round trip, names that are not valid UTF-8).
- Server tests per message including every refusal, the truncation of long bodies, the three error cases, and that a read
  never blocks behind a write.
- A fuzz target for the request bodies and a model test of the membership rules against a plain map.
- Client calls (C and Go) and docs in the same commits.

ESTIMATE: 4 to 6 days with tests for the server and store, more with the clients and the runtime layer's struct mapping.
