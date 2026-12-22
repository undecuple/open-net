# NAT lab

Players in different homes sit behind routers that translate addresses (NAT).
This lab reproduces that in Docker, on one machine: an open-net server on a pretend
internet, and headless players on home networks behind NATing routers. It
tests the part of open-net that gets players through those routers, with the real
C client and real UDP sockets.

```mermaid
flowchart TB
  subgraph ha["home_a 192.168.10.0/24"]
    alice["alice .10 (hosts)"]
    carol["carol .11 (joins)"]
  end
  subgraph hb["home_b 192.168.20.0/24"]
    bob["bob .10 (joins)"]
  end
  ra["router_a<br/>.2 on the internet side"]
  rb["router_b<br/>.3 on the internet side"]
  subgraph net["internet 10.99.0.0/24 (no way out)"]
    srv[("server .10")]
  end
  alice --- ra
  carol --- ra
  bob --- rb
  ra -- "NAT" --- srv
  rb -- "NAT" --- srv
```

Run it:

```sh
lab/run.sh                 # all scenarios
lab/run.sh cone samelan    # some
```

> [!NOTE]
> It needs Docker with compose (Docker Desktop on Windows and macOS). The exit
> status is non-zero if any scenario doesn't do what it's expected to.

## What a player does

`natcheck` ([natcheck.c](natcheck.c)) does what the runtime does for a title, minus the title:

1. HELLO over TCP, which returns a token.
2. From its P2P socket, a UDP PROBE to the server carrying that token. The
   server answers with the public address and port it saw, and from then on
   hands that endpoint to players on other networks. Players on the same
   network get the LAN address instead.
3. Host or join a room, which gives it the other player's endpoint.
4. PUNCH packets and PINGs to that endpoint until a PONG comes back. If
   nothing arrives from the peer directly within 3 seconds, the pings go
   through the server's relay.
5. A stream from host to joiner, as a title sends its game setup: directly,
   or through the relay when the server's ROUTE push says so.

## Scenarios

| Scenario | Setup | Expected |
|---|---|---|
| `cone` | alice and bob in different homes, ordinary routers | pass: pings go direct; bob can't take a direct stream behind his router, so the stream goes through the relay |
| `symmetric` | bob's router picks a new public port for every destination | pass: the endpoint the server saw is useless to alice, so pings fall back to the relay after 3 seconds, and so does the stream |
| `symmetric-norelay` | the same, with the server run without `-relay` | **fail**: what the relay is for |
| `samelan` | alice and carol in the same home | pass: pings and the stream go direct over their LAN addresses |

The scenario names are labels for these lab setups. On a real network, report the observed mapping, filtering and
direct or relayed result separately: a test against one server cannot classify a router.

## What the routers model

- **Masquerading**, as home routers do. Linux keeps a socket's source port
  for every destination, so a peer can reach the mapping the server saw,
  once this side has sent to that peer. `NAT=symmetric` adds
  `--random-fully`: a random port per destination.
- **Dropping unsolicited traffic from the internet**, also as home routers
  do. This turned out to matter. Linux only records a connection for a packet
  it accepts, and an accepted early punch from the peer holds the port. The
  router's own player's first packet out then gets a different public port,
  not the one the server handed out, and nothing gets through.
- **No real internet.** The internet network is internal. The home networks
  can't be, because Docker drops a packet addressed outside an internal
  network's subnet even on its way to the router. So players route only
  through their router, and routers delete their Docker default route.

## Probe pacing

Before a player can be matched, its kit sends PROBEs from its P2P socket to the server's UDP port until a PROBE_REPLY
comes back, and then one now and then so the router keeps the mapping. The pair and room kits use fixed timers:
`PROBE_RETRY_MS` 250, `PHASE_WAIT_MS` 5000 and `PROBE_EVERY_MS` 15000, at the top of
[psnr_pair.c](../client/psnr_pair.c) and [psnr_room.c](../client/psnr_room.c). [pacing.py](pacing.py) records that
pacing as a baseline and can run the same scenarios with a jittered schedule beside it, so a timer change can be judged
on numbers first. It changes nothing in the kits.

```sh
python3 lab/pacing.py                   # every scenario, checked against the baseline
python3 lab/pacing.py deadline burst    # some
python3 lab/pacing.py --compare         # and a jittered copy of the kits beside it (--jitter 0.25 --seed 1)
```

It needs Go and a C compiler on Linux, not Docker or root. It builds the server and [pacing.c](pacing.c) in a temporary
folder, starts the server on 127.0.0.1 and runs the real kits against it. A shim (the linker's `--wrap` of `sendto` and
`recvfrom`, as in the kits' path tests) loses chosen probes and, for the symmetric model, every direct datagram between
the players. A run takes about a minute, a little over two with `--compare`. The exit status is 1 when a value
leaves its baseline, and the line names it, for example `FAIL pair.setup.interval_ms: measured 403, baseline 240-275`.

| Scenario | Setup | Measures |
|---|---|---|
| `deadline` | a pair host and a room host, every probe lost | the retry interval, probes sent, time from the first probe to giving up |
| `loss3` | the same, the first three probes lost | time from the first probe to the first reply |
| `refresh` | a pair host and a room host stay in their rooms for 40 s | time from the reply to the next probe, the keep-alive interval, the longest gap, and the gap if one keep-alive is lost |
| `cone` | a pair host and guest, direct path open | the first reply, both READY (from the guest's start) and the path |
| `symmetric` | the same, every direct datagram between them lost | the same; the path is the relay, after the 6 s fallback |
| `burst` | eight pair hosts started together, every probe lost | the most probes sent toward the server in any 20 ms, from the first second on (the shim loses them before it) |

This is a model on one machine, not a router. On loopback there is no address translation, so the `samelan` setup
behaves as `cone` and is not run separately, and `symmetric-norelay` has no pacing question (it fails by design). No
router mapping timeout is modelled: mapping survival is read from the keep-alive gaps against the 30-second shortest idle
timeout that [the UDP guide](../docs/api.md#udp) cites. The jittered copy varies each setup retry by up to ±25% and each
keep-alive by 0 to +25% (never sooner than 15 s, as the UDP guide asks), from one seed per run.

### Baseline

Measured on one Linux machine at nightly 7c348f16 (Go 1.27.5, gcc), one run of each scenario. The checked range is what
`pacing.py` holds a run to; rows without one are recorded only. Times are in milliseconds.

| Measure | Pair kit | Room kit | Checked range |
|---|---|---|---|
| Setup retry interval (median; min-max) | 253; 251-256 | 253; 252-256 | 240-275 |
| Probes sent before giving up | 20 | 20 | 19-21 |
| First probe to giving up (`E_SERVER`) | 5003 | 5006 | 4900-5300 |
| First probe to first reply, three probes lost | 755 (4 probes) | 755 (4 probes) | 720-900 |
| Reply to the next probe | 252 | 252 | |
| Keep-alive interval (median) | 15007 | 15004 | 14900-15300 |
| Longest gap between keep-alives | 15009 | 15004 | |
| Gap with one keep-alive lost | 30014 | 30008 | |

| NAT model (pair kit) | First reply | Both READY | Path | Checked |
|---|---|---|---|---|
| `cone` | 11 | 256 | direct | path `direct` |
| `symmetric` | 10 | 6048 | relay | path `relay` |

`burst`: eight hosts sent 160 probes, and from the first second on all 8 fell in a single 20 ms window, every 250 ms:
players that start together stay in step for the whole setup.

Two things the baseline shows. The kits send one more probe about 250 ms after the reply, because the keep-alive timer
starts from the last retry's due time, not from the reply: one extra datagram per setup. And one lost keep-alive leaves
the server's mapping 30 s without traffic, exactly the shortest idle timeout the UDP guide cites.

### Fixed and jittered

`python3 lab/pacing.py --compare` (jitter 0.25, seed 1), same machine and commit:

| Measure | Fixed | Jittered |
|---|---|---|
| Pair setup retry, median; min-max | 253; 251-256 | 251; 203-317 |
| Room setup retry, median; min-max | 253; 252-256 | 237; 192-315 |
| Probes before giving up, pair / room | 20 / 20 | 20 / 21 |
| First reply, three probes lost, pair / room | 755 / 755 | 766 / 727 |
| Keep-alive interval, pair / room | 15007 / 15004 | 17274 / 17318 |
| Longest keep-alive gap, pair / room | 15009 / 15004 | 17993 / 18334 |
| Gap with one keep-alive lost, pair / room | 30014 / 30008 | 34547 / 34637 |
| `cone` READY, path | 256, direct | 257, direct |
| `symmetric` READY, path | 6048, relay | 6304, relay |
| `burst`, most probes in 20 ms | 8 | 4 (seeds 2 and 3: 4 and 3) |

With these numbers, jitter breaks up the bunching of players who start together (8 probes in one 20 ms window down to 3
or 4) and leaves the setup deadline, the probe count and the time to READY where they were; the time to the first reply
after lost probes moves by a few tens of milliseconds either way (seeds 2 and 3: 696 to 870). Keep-alive jitter can only
lengthen the interval, since 15 s is already the floor, so one lost keep-alive then leaves up to about 35 s of silence
against the 30 s timeout. These are one run per seed on loopback; the kits keep their fixed timers until a change is
decided on numbers like these.
