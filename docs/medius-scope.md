# Medius scope and candidate profile

This is a scope and evidence record, not an implementation or a compatibility claim. The first candidate is **Killzone
3 US `BCUS98234`, update `1.14`, Medius application ID `23044`**. Compatibility is **not tested and not supported**.
The optional [listener](running.md#medius-listener-limits) has address and port controls. It does not
implement Medius messages or a playable profile. Opening a socket is insufficient evidence of compatibility.

A second candidate, **Killzone 2 US `BCUS98116`, update `1.29`**, is recorded below at a lower evidence level. Neither
candidate is tested, implemented or supported.

## Source observations

- The existing open-net path uses the psnr protocol for rooms and leaderboards; the proposed Medius frontend is separate
  (see [architecture](architecture.md#planned-title-profile-specific-medius-frontend)).
- [Project Helghast's network evidence at a pinned revision](https://github.com/undecuple/project-helghast/blob/221f690330b2761e4cd2b7052737b680921f2348/docs/NETWORK-EVIDENCE.md)
  names the candidate and app ID. Its game-free host tests use generated inputs and substituted sockets and transport,
  not a game, real ticket, certificate, capture or server. The reported earlier multiplayer menu was not reproduced
  there and did not identify a title version. These are source reports, not an open-net interoperability test.
- That evidence describes a diagnostic with modelled responses, not a verified exchange with a 1.14 client. The app ID
  is named by the source, not established from a verified 1.14 network exchange.

## Model and scope assumptions

- A selected title/build profile could use separate discovery, session/login and lobby sockets, possibly with a data
  connection. A logical session may span them; service order, state transfer and data-plane requirements need evidence.
- The [roadmap scope](../ROADMAP.md#scope) permits only explicitly enabled, private self-hosted Medius-compatible
  endpoints. Initial synthetic tests are loopback-only. A future host must explicitly select reachable local/private
  endpoints and reject invalid or unapproved addresses; loopback cannot be advertised as reachable from another host.
  Existing psnr behavior stays unchanged.
- Only a locally generated, explicitly unauthenticated synthetic TicketLogin envelope for a named, selected profile is
  permitted. It is not a real PSN ticket or authentication, and a participant can claim another name. A synthetic marker
  cannot prove origin; controlled inputs are required. Do not accept real tickets or ticket files. The Medius path must
  not log or persist ticket contents, session grants, player identifiers, packet bodies or their hashes.
- SVO is outside open-net. If evidence shows it is needed, a synthetic companion needs a separate scope decision and
  review; neither component may contact or proxy live Sony or publisher services.
- DNAS-bearing requests, including mixed or compound requests, must be rejected in full before any operation or state
  change; there is no DNAS emulation or fake success.
- Future implementations must explicitly fail for unknown or unsupported profiles, versions, application IDs and
  messages. Where a wire layout is not established, do not claim to validate its version or identity.

## Unknowns and gates

- The candidate's real-client protocol version, app-ID encoding, handshake, encryption, service order and TicketLogin
  request layout have not been independently established. Synthetic tests cannot establish any of them.
- Whether 1.14 needs SVO, DNAS, genuine PSN authentication, a publisher service or real secrets is unknown. If an
  excluded item is required, the real-client path is out of scope, not something to fake or bypass.
- The data plane, world and membership semantics, authorization, NAT and any DME or peer-to-peer requirement are
  unknown. Do not equate Medius worlds with psnr rooms or assume reuse of psnr NAT traversal or relay.
- A controlled, authorized exact-build run and separately evidenced two-client lifecycle, isolation and data path
  would be needed before any compatibility claim. Until then, the candidate remains not tested and not supported.

## Second candidate: Killzone 2 US `BCUS98116`, update `1.29`

This entry records what a separate project reports from **static reading** of the game's client strings and imports. It
is a model-level source report on that project's word: no capture, no live exchange, nothing run, nothing kept.

- The client is reported as `rt_msg_client` 3.03.01 with `svoclient-ntly` 3.03.01, with SCE-RT1 framing named, about 60
  `Medius*` status names, SVO/SVML requests over HTTP with `X-SVOMac` and `X-SVONonce` headers, a ticket-login URI, UPnP
  port mapping, and a lobby host that the game names itself, with port 10071.
- The imports include the PSN ticket request and HTTP calls, and no `sceNpMatching2`, `sceNpScore` or `cellRudp`.
- **Not established:** the Medius application ID, any message layout, the handshake, the service order, encryption and
  checksum use, and whether the build needs SVO, DNAS or real PSN authentication. If an excluded item is required, this
  build's real-client path is out of scope, as for the first candidate.
- Compatibility is **not tested and not supported**, and every rule above applies to this candidate unchanged.

### Allowed first observation: a passive loopback listener

The first real evidence for either candidate can be a listener that only observes the first exchange, on loopback, run
by the title's own project on its own decision; open-net runs and keeps nothing of it. The listener sends
nothing. It records only:

- per connection: an order number, relative start and end time, the port, TCP or UDP, the byte counts each way and which
  side closed;
- per frame, client to listener only: the message id byte and its encryption-flag bit, the declared two-byte length, and
  whether a checksum field is present (yes or no).

It never records payload bytes, checksum values, tickets, names, hashes of any of these, or any address other than
loopback. If the first bytes do not fit the assumed framing it records the total length and "unknown framing", then
stops. A synthetic responder for a first message is considered only after a layout is established from such records, and
needs its own review.

## Proposal, not decided: a third candidate family (two collection titles, "DLHD" and "RC3")

**This section is a proposal.** It records what a separate static reading of the games' code reports about two games of a console
collection, which this page calls DLHD and RC3 (the abbreviations of those reading notes; no serial number, version or
application ID is recorded here). It has **not been accepted**: the project owner has not decided whether these titles join
the Medius work, and until they do nothing in it changes the scope above, the roadmap or the code. Compatibility is **not
tested and not supported**, every rule above applies unchanged, and every item below is a source report, not something
observed on a live exchange.

### What the reading reports

- **Servers.** The two games use an authentication server (TCP, one port, up to four attempts), a lobby server named in the
  authentication answer, and a game-world server reached over client-server UDP (host type 5, with an auxiliary UDP link),
  not peer to peer. A UPnP port mapping is also attempted. No HTTP or HTTPS client is used, so there are no certificates.
- **Framing (reported).** A message is an id byte, a two-byte length and a payload; encrypted ids carry a flag bit and a 4-byte
  tag; several messages may share one TCP read or UDP datagram; message and packet sizes are bounded (about 0x578 and 0x643
  bytes). The handshake reported is a HELLO, a CONNECT, one more client message and the Medius traffic proper, with a 15 s
  keep-alive echo and a drop after 30 s of silence.
- **Encryption (reported, to be verified).** The client accepts plaintext frames on every link and starts encrypting only if
  the server hands it a 512-bit key; it also discards the result of checking the server's key. If a controlled run confirms
  this, a compatible endpoint would need no console vendor key. The connection information the server hands out would have to
  carry a zero server key.
- **Lobby surface (reported).** About 17 request kinds need an answer (channel and game lists, create and join for channels
  and games, a text filter that must pass, server time, player names and info, session end) and a few are fire-and-forget (user
  state and periodic reports). A request the server ignores costs the player a 15 s wait and an error box. Several message
  kinds the game's library can start (internal file and upload replies) must never be sent.
- **What stays on the platform side.** The ticket the authentication server checks, the end-of-match scores and per-player
  values, friends and block lists, and the clan feature are platform services, not Medius ones.

### Gates this proposal would have to pass first

1. **DNAS.** The reported authentication flow includes one DNAS item: a signature post that the client sends once, fire and
   forget, with no callback; the client ignores the result and its ticket login does not depend on it. Everything in this
   item is a source report, not observed on a live exchange. The handling this proposal would use is to read the post and
   **drop it silently**: no reply, nothing kept, and the link stays open. The post carries a console identifier, which an
   endpoint would not read, log or store. That is neither emulation nor a fake success, because nothing is answered. Whether a
   silent drop meets the rule above (DNAS-bearing requests "rejected in full") and the roadmap's wording on DNAS is **not
   settled here: it is for the maintainer to decide**, and if it does not, this family is out of scope like any
   other excluded requirement. A controlled run would still have to confirm that the real client behaves as reported (that it
   sends the post once and carries on without an answer).
2. **The ticket.** The authentication server receives the game's ticket. Only the locally generated, explicitly unauthenticated
   synthetic envelope for a named profile is permitted above, and what the runtime may hand the game as a ticket is itself an
   open decision. Neither is settled here.
3. **Evidence.** The same first observation as for the other candidates (a passive loopback listener, kept by the title's own
   project) would be needed for the handshake, the framing, the plaintext claim and the DNAS step before any responder is
   written. The data plane, authorization and world semantics are unknown, and Medius worlds are not psnr rooms.
4. **Two titles, two binaries.** The reading reports that the two games differ in their lobby kinds and in their server
   tables, so a profile would be named per title and per build, as the rules above require, never shared silently.

### Options the owner would choose between

| | Keep the game's own Medius client and run a compatible endpoint | Cut Medius in the port and rebuild the networking |
|---|---|---|
| Game changes | none, if the plaintext reading holds | hooks per binary |
| Server work | an authentication, lobby and game-world endpoint on this page's rules | a new backend plus emulating the game-world server's behaviour in the client |
| Fit | the page's existing approach (a named profile, off by default) | outside it |

The reading recommends the first; **that is a recommendation from the reading, not a decision of this project.** ESTIMATE for
the first, after the gates: not given here, because the evidence gate comes first and nothing is estimated before a controlled
run has confirmed the plaintext and DNAS readings.
