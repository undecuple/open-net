# Standards check

The docs and code name a number of RFCs. This page checks each one against what the code on this branch does: what we
checked, what we found, and what is still open. It is a review for the maintainers and for anyone writing a second client
or server. It is not a claim that open-net as a whole conforms to any of these documents. Nothing here was submitted to the
IETF, and "RFC-style" in [protocol.md](protocol.md) means only that the page follows the layout conventions of an RFC.

How to read the tables:

- **Verdict**: *meets* (the code does what the cited section asks, for the use the repo makes of it), *partly* (it does in
  the case that matters, with a difference listed), *not met* (it does not), or *not applicable*.
- **Evidence**: a test in the repository (run with `go test`), a one-off check run for this page and not kept (marked
  *probe*), or code read for this page (marked *read*).
- `file:line` references are to the commit that added this page; search for the symbol named if a line has moved.
- Findings marked **decision** change how a listener answers a request for credentials or a method. They are left to the
  maintainers and nothing about them was changed here.

## Summary

| Standard | Used for | Verdict |
|---|---|---|
| [RFC 8032](#rfc-8032-ed25519) Ed25519 | sign-in pass signature | meets (with one decoding note) |
| [RFC 4648](#rfc-4648-base64url) base64url | sign-in pass encoding, pass key file | meets |
| [RFC 8259](#rfc-8259-json) JSON | sign-in pass payload, admin API bodies, title rules file, app web UI | meets what it asks of a parser; the pass and admin readers are more lenient than the repo's own docs, as api.md says |
| [RFC 3339](#rfc-3339-timestamps) timestamps | two times shown by the terminal UI | meets; no doc names it |
| [RFC 4787](#rfc-4787-nat-behaviour) NAT behaviour | keepalive interval advice, NAT words in the docs and the NAT lab | meets (timer); partly (the docs use the older "cone" and "symmetric" words, always explained) |
| [RFC 2119, RFC 8174](#rfc-2119-and-rfc-8174-requirement-words) (BCP 14) | requirement words in protocol.md | meets after this change |
| [RFC 9110](#rfc-9110-http) HTTP | status listener, admin API, the app's local web UI | partly: several findings for the maintainers |
| [RFC 5737](#rfc-5737-documentation-addresses) documentation addresses | the website's simulated page, protocol.md's worked bytes | meets |
| [RFC 1918, RFC 6598, RFC 3927](#address-ranges) address ranges | which sources count as local | meets |

## RFC 8032: Ed25519

The sign-in pass is signed with Ed25519 ([api.md](api.md#the-pass-format-exactly), [protocol.md](protocol.md#143-the-sign-in-pass)).
The server checks it with Go's `crypto/ed25519` (`server/pass.go:139`, `ed25519.Verify`).

| Rule | Where the repo relies on it | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 7.1, TEST 1 to 3: the published vectors | `server/pass.go:139` | `crypto/ed25519` makes the RFC's public keys from its secret keys, signs to the RFC's exact signatures, verifies them, and refuses a changed bit or a longer message | meets | `TestEd25519RFC8032Section71` (new, `server/standards_test.go`); `TestPassVerifiesWithRFC8032Key` runs TEST 1's key through `checkPass` itself | none |
| `server/testdata/pass_vectors.jsonl` | the pass vectors other implementations read | The file's key is **derived**: its seed is the SHA-256 of a public sentence, and its signatures are made by Go's own `Sign` (`server/pass_vectors_gen_test.go:53`). The file checks the pass format; it was never a check of Ed25519 itself | not applicable (by design) | read | none: the RFC vectors above now cover Ed25519 |
| Section 5.1.7: S is in `0 <= S < L`, otherwise the signature is invalid | `server/pass.go:139` | a signature whose S has L added is refused | meets | `TestEd25519RefusesUnreducedS` (new) | none |
| Section 5.1.7: the group equation, with or without the factor 8 | `server/pass.go:139` | Go checks `[S]B = R + [k]A'`, which the section allows | meets | read | none |
| Section 5.1.3: decoding a point fails when the y-coordinate is not reduced (`>= p`) | the public keys in `-pass-key-file` (`server/pass.go:277`) | Go decodes such an encoding instead of refusing it; this is documented Go behaviour and common across Ed25519 libraries. It matters only for a key, since the R value of a valid signature is compared in its canonical form | partly | probe: a key and its unreduced encoding both verified the same signature | **decision**: whether `loadPassKeys` should refuse a key file entry whose encoding is not canonical. The key file is the operator's own, so this is a check on operator input, not on players |

## RFC 4648: base64url

[api.md](api.md#the-pass-format-exactly) says: the alphabet of section 5 (`A-Z a-z 0-9 - _`), no `=`, unused bits of the
last character zero, `+`, `/` and `=` refused.

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 5: URL and filename safe alphabet | `server/pass.go:118`, `:122`, `:277` | `base64.RawURLEncoding.Strict()` for the payload, the signature and each key in the key file | meets | `TestPassBase64IsRFC4648Section5` (new): a payload in the section 4 alphabet, signed as sent, is refused as `format`; vector `enc-sig-standard-alphabet` | none |
| Section 3.2: padding unless the referring document says otherwise | same | api.md says no padding; a padded part is refused | meets | `TestPassBase64IsRFC4648Section5` (padded payload); vectors `enc-sig-padded`, `enc-payload-padded`; `TestCheckPassRefusals` "padded base64" | none |
| Section 3.5: canonical encoding (pad bits zero) | same | `Strict()` refuses non-zero pad bits | meets | vectors `enc-payload-noncanonical-tail`, `enc-sig-noncanonical-tail` | none |
| Section 3.3: characters outside the alphabet | `server/pass.go:111` | Go's decoder skips CR and LF, so the checker refuses them before decoding; anything else outside the alphabet is a decode error | meets | `TestCheckPassRefusals` "newline in the pass"; vectors `enc-newline-inside`, `enc-trailing-newline` | none |

## RFC 8259: JSON

[api.md](api.md#the-pass-format-exactly) says the pass payload is "one JSON object (RFC 8259) in UTF-8, with no byte order
mark and nothing after it but whitespace", and lists where the Go server is more lenient than that. RFC 8259 itself puts
the UTF-8 rule on JSON text that is exchanged (section 8.1) and lets a parser accept more (section 9).

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 2: one value, whitespace around it | pass payload, `server/pass.go:126`-`134` | one `Decode`, then `Token` must be end of input: trailing whitespace is allowed, anything else refused | meets | vectors `json-trailing-garbage`, `json-two-objects`, `valid-whitespace` | none |
| Section 4: names SHOULD be unique | pass payload | a repeated name is accepted and the last one wins; names also match without regard to case | meets the RFC (a SHOULD on the sender); more lenient than api.md, which says so | vectors `lenient-dup-*`, `lenient-case-*`, `dup-aud-last-evil` | none here: api.md already tells strict checkers to refuse these |
| Section 8.1: UTF-8; no byte order mark | pass payload | a byte order mark is refused. A byte that is not UTF-8 inside a string is read as U+FFFD, not refused; every string in a pass is then compared exactly with a configured ASCII value, so such a pass is still refused | partly (refused, but by the value check, not as bad JSON) | `TestPassPayloadNotUTF8IsRefused` (new); vector `json-bom` | none needed; api.md could say that a strict checker refuses it as bad JSON |
| Sections 4, 8.1 | admin API bodies, `server/moderation.go:318`-`331` | unknown names and trailing data refused (400). A repeated name, a name in capitals and a string byte that is not UTF-8 are accepted, as Go's decoder reads them | partly | probe: `{"text":"hello","text":"x"}`, `{"TEXT":"hello"}` and a `0xFF` byte in `text` were each answered 200 on `/admin/v1/notice` | **decision**: whether to read admin bodies as strictly as the app's web UI does (below) |
| Sections 4, 8.1 | title rules file, `server/title_rules.go:76`-`126` | own token reader: a repeated name is refused, names compared exactly, trailing data refused | meets (stricter than required) | read; `server/title_rules_test.go` | none |
| Sections 4, 8.1 | app web UI actions, `app/internal/webui/server.go:668`-`672` | refuses input that is not UTF-8, repeated names and names that differ only by case | meets (stricter than required) | read | none |

## RFC 3339: timestamps

No doc names RFC 3339. The code uses Go's `time.RFC3339` layout in two places, both text for a person to read.

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 5.6: `date-time` | `app/internal/tui/profile.go:599` (time of a cached friends snapshot), `app/internal/tui/host.go:43` (start time of the hosted server) | UTC, whole seconds, `Z` offset, for example `2026-03-04T05:06:07Z` | meets | `TestCachedSnapshotTimeIsRFC3339` (new, `app/internal/tui/rfc3339_test.go`) checks the profile line against the section 5.6 grammar; host.go uses the same call (read) | none |
| Section 5.6 | `server/store/file.go:78`, `:95` (`saved`, `at` in the score file) | `time.Time` fields, which Go's JSON encoder writes as RFC 3339 with a fraction of a second | meets | read, not run for this page | none |

## RFC 4787: NAT behaviour

RFC 4787 states what a NAT should do for UDP. open-net is not a NAT; the repo cites it for advice and uses NAT words.

| Rule | Where | What the repo says or does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 4.3, REQ-5: a UDP mapping timer MUST NOT expire in less than two minutes | `client/psnr.h:410`, `docs/api.md:560` ("RFC 4787 asks for at least 2 minutes") | the wording matches REQ-5; the advice to send a PROBE every 15 s stays inside both REQ-5 and the shorter timers the cited study found | meets | read | none |
| Section 3: the RFC replaces the "cone" and "symmetric" words of RFC 3489 with named behaviours | `docs/architecture.md:122`, `:133`, `docs/api.md:584`, `docs/sdk-guide.md:3231`, `lab/README.md`, `lab/router.sh` | the docs say "symmetric NAT" and the lab has a `cone` scenario, but every use explains itself in plain words ("picks a new public port for every destination"; architecture.md now says "a different mapping per destination", close to the RFC's own terms); none uses a term in a way that contradicts the RFC | partly | read | optional docs change: name the behaviours as in the mapping below |
| Section 6, REQ-9: hairpinning | `docs/pair-kit.md:168` | says hairpin traffic "depends on the router", which is true of routers that do not meet REQ-9 | meets | read | none |

The repo's words in RFC 4787 terms (section 4.1 for mapping, section 5 for filtering):

| Repo word | Where | RFC 4787 behaviour |
|---|---|---|
| "symmetric NAT", "a new public port for every destination" | docs, lab scenario `symmetric` (`MASQUERADE --random-fully`) | address and port-dependent mapping |
| lab scenario `cone` | `lab/router.sh` (`MASQUERADE`, which keeps a socket's source port when it is free, and a rule that drops unsolicited new traffic) | endpoint-independent mapping in practice, with address and port-dependent filtering |
| "carrier-grade NAT" | docs, `server/discover.go:44` | not an RFC 4787 term; the address range is RFC 6598's ([below](#address-ranges)) |

## RFC 2119 and RFC 8174: requirement words

| Rule | Where | What we found | Verdict | Evidence | Change made |
|---|---|---|---|---|---|
| BCP 14 boilerplate (RFC 8174 section 2) | [protocol.md](protocol.md#1-status-and-scope), section 1 | the page cited BCP 14, RFC 2119 and RFC 8174 and said the words count only in uppercase, in its own words, without the key-word list of the RFC 8174 text | meets after this change | read | the first sentence is now the RFC 8174 text; the page's own explanation of each word follows it unchanged |
| Capital words only in normative statements | protocol.md | every line with a capital keyword (68 lines) read one by one. Two optional fields were described with a lowercase "may" that is a protocol permission; three capital words were advice or project process, not requirements on an implementation | meets after this change | read | the five changes are listed below |

protocol.md already opens with a status note (the project maintains it; it has no IETF publication status or RFC number),
which serves the purpose of RFC 7841's "Status of This Memo", so it is left as it is. It now also has
[references](protocol.md#17-references) split into normative and informative, as section 17, after the existing sections;
no section was renumbered and every existing heading is unchanged, so links into the page still resolve.

Keyword changes in protocol.md (apart from the BCP 14 sentence, no other wording changed):

| Section | Before | After | Why |
|---|---|---|---|
| 7.2 SEARCH_ROOMS | "a caller may add exactly 8 bytes" | "a caller MAY add exactly 8 bytes" | defines an optional request field |
| 7.6 GET_USERS | "the body may end with exactly one `flags u8`" | "the body MAY end with exactly one `flags u8`" | defines an optional request field |
| 10.1 ROUTE | "A title that needs a current answer MUST work it out itself." | "... has to work it out itself." | a consequence, not a requirement |
| 14.7 | "a player who does not want ... SHOULD NOT join a room with them" | "... should not join a room with them" | advice to a person, not to an implementation |
| 15.1 | "A change to wire behavior MUST update the tests in the same commit." | "... must update the tests ..." | a project rule, not a protocol requirement |

## RFC 9110: HTTP

Three HTTP listeners: the server's status listener (`-http`: the page, `/api/stats`, `/api/rooms`, `/metrics`,
`/healthz`; `server/api.go`, `server/metrics.go`), the admin API (`-admin`; `server/admin.go`,
`server/moderation.go`, [admin-api.md](admin-api.md)), and the desktop app's local web UI, which listens on 127.0.0.1 only
(`app/internal/webui/server.go`).

### Status listener

Since `checkedStatusAddr` (`server/api.go:370`), a status listener outside loopback starts only with `-http-token` set, so
the token rules below apply to every status listener that other machines can reach. The answers themselves are unchanged.

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 15.5.2: a 401 MUST carry `WWW-Authenticate` with a challenge | `server/api.go`, the status page's token check | 401 `token required` with `WWW-Authenticate: Bearer` (decided by the maintainers: as the admin API does) | meets | `TestStatusPageOn` checks the header on a 401 from `/api/stats` | none |
| Section 11.1: the auth scheme is case-insensitive | `server/api.go:409` | only `Bearer ` with that exact case is read; `bearer x` is not, and the request falls back to `?token=` | not met | probe: `Bearer <token>` 200, `bearer <token>` and `BEARER <token>` 401 | **decision**: compare the scheme without regard to case, as `server/admin.go:345` does |
| Section 11.4: `credentials = auth-scheme [ 1*SP ... ]` (one or more spaces) | `server/api.go:409`, `server/admin.go:345` | exactly one space; with two, the token read starts with a space and does not match | partly | probe: `Bearer  <token>` (two spaces) 401 on both listeners | **decision**: low value; clients send one space |
| Section 15.5.6: a 405 MUST carry `Allow` | `server/api.go:438`, `:460`, `server/metrics.go:114` | `/api/rooms`, `/healthz` and `/metrics` answer other methods 405 with `Allow: GET, HEAD` | meets | `TestPublicRoomsMethods`, `server/metrics_test.go`; probe for `/metrics` | none |
| Section 9.3: method semantics | `server/api.go:473`, `:480` | `/api/stats` and the page answer any method (POST, PUT, DELETE) like GET, with 200 | partly (not forbidden, but not what the methods mean) | probe | **decision**: answer 405 with `Allow: GET, HEAD` as the other status paths do |
| Section 9.3.2: HEAD has no content and the same header fields | all status paths | Go's server sends no content for HEAD; `/api/stats` gave the same `Content-Type` and `Content-Length` as GET | meets | probe (real listener) | none |

### Admin API

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 15.5.2 | `server/admin.go:367`-`369`, `:585`; `server/moderation.go:260` | every 401 carries `WWW-Authenticate: Bearer` | meets | probe (no test pins the header) | none |
| Section 11.1 | `server/admin.go:345` | `strings.EqualFold` on `Bearer `; admin-api.md says the scheme is case-insensitive | meets | probe: `bearer` and `BEARER` accepted | none |
| Section 15.5.6 | `server/admin.go:417`-`419` | write-token paths answer a wrong method 405 with `Allow` | meets | probe; `server/moderation_test.go:350` | none |
| Section 15.5.6 vs 15.5.4 (403) | `server/admin.go:431`-`438` | `/admin/v1/state` and the kick and ban paths answer a method they do not support with 403 and an `Allow` header, as admin-api.md documents. RFC 9110 has 405 for "method not supported by the target resource" | partly | probe: read token, `POST /admin/v1/state` 403 with `Allow: GET, HEAD` | **decision**: 405 for a method the path never supports, 403 only for a token without the right scope |
| Section 9.1: general-purpose servers MUST support GET and HEAD | `server/admin.go:417` | `/admin/v1/connections` and `/admin/v1/bans` refuse HEAD (405, `Allow: GET`) while `/admin/v1/state` accepts it | partly (an API listener, not a general-purpose server) | probe | **decision**: accept HEAD where GET is accepted |
| Section 15.5.16: 415 for content in a format the resource does not support | `server/moderation.go:318`-`331` | `Content-Type` is not checked; a body that is not a JSON object is 400; a body over the cap is 413 | meets (400 for a malformed body is right; 415 is only for refusing a media type, which the server does not do) | probe: a JSON body sent as `text/plain` accepted | none |

### The app's local web UI

The page and its API are reachable only from 127.0.0.1, by the app's own page. Interoperability does not depend on these
answers, but they are HTTP and the same rules apply.

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 15.5.2 | `app/internal/webui/server.go`, `fail` | every 401 carries a JSON error and `WWW-Authenticate: Bearer` (decided by the maintainers; the token is sent as `Bearer`) | meets | every web UI test that expects a 401 checks the header (`callUIHeaders`) | none |
| Section 11.1 | `app/internal/webui/server.go:558`, `:570`, `:598` | compares the whole header with `"Bearer " + token`, so the scheme's case matters | not met (no effect in practice: only the app's own page sends it) | read | **decision** |
| Section 15.5.6 | `app/internal/webui/server.go:449`, `:476`, `:554`, `:608` | 405 with no `Allow` header | not met | read | **decision**: add `Allow` (`GET, HEAD` for the page files, `POST` for the API paths) |
| Section 15.5.16 | `app/internal/webui/server.go:476`, `:554` (wrong `Content-Type` answered 405), `:619` (answered 400) | a request with the right method and the wrong media type is 405 on two paths and 400 on the action path | partly | read | **decision**: 415 for a wrong `Content-Type` |
| Section 9.1 | `app/internal/webui/server.go:448`, `:602` | the page files accept HEAD; `/api/state` accepts only GET and answers HEAD 405 | partly (a private API) | read | none needed |

## RFC 5737: documentation addresses

| Rule | Where | What the repo does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| Section 3: three ranges reserved for documentation | `tools/site_action.py:3` ("the addresses are the ones reserved for documentation (RFC 5737)"); the client address in protocol.md's [Appendix A](protocol.md#appendix-a-worked-bytes) | the three addresses in `tools/site_action.py` and the one in Appendix A are each in one of the three ranges | meets | probe: every IPv4 address in the two files checked against the ranges with Python's `ipaddress` | none |

## Address ranges

protocol.md sections 7.4 and 9.3 treat private, carrier-grade NAT, link-local and loopback sources as local. protocol.md cites the
RFCs that define those ranges in its [informative references](protocol.md#172-informative-references).

| Rule | Where | What the code does | Verdict | Evidence | Fix or decision |
|---|---|---|---|---|---|
| RFC 1918 section 3 (private), RFC 6598 (shared address space), RFC 3927 (IPv4 link-local) | `server/discover.go:44`-`51` (`discoverSource`), `server/udp.go:185` (`isLANAddr`) | discover.go: `netip.Addr.IsPrivate` (RFC 1918, and RFC 4193 for IPv6), a `/10` prefix check for RFC 6598, `IsLinkLocalUnicast`, `IsLoopback`; udp.go: byte comparisons for the same IPv4 ranges | meets | read; `TestDiscoverSourceClasses` | none |

## What we did not check

- Standards the repo uses without naming an RFC: the PROXY protocol header (a HAProxy specification), the Prometheus text
  format of `/metrics`, the Content Security Policy headers, Keep a Changelog and Semantic Versioning.
- TCP, UDP and IPv4 themselves (RFC 9293, RFC 768, RFC 791): the server uses Go's network stack and the operating system's.
- The HTTPS side of the app framework ([app-framework-api.md](app-framework-api.md)) and its relay contracts.
- RFC 6750 (bearer tokens) beyond the scheme name and the challenge.
- The app's local web UI findings were read from the source only; no probe ran against a live app.
- Line-by-line conformance to any RFC beyond the sections cited.
