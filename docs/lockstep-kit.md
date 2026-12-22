# The lockstep kit: netplay for a deterministic game

A game port that wants two-player online play needs the same netplay core every time: send each frame's input with a fixed
input delay, resend what is lost, wait (with a timeout) when the other player is late, and compare a state hash now and then
so the first frame where the two copies differ is reported. The lockstep kit, `client/psnr_lockstep.h` and `psnr_lockstep.c`
(MIT, C99, POSIX and Windows), is that core. It sits on the [pair kit](pair-kit.md), which connects the two players and moves
datagrams; the lockstep kit moves inputs.

It runs delay-based lockstep, or rollback with input prediction for two players ([Rollback](#rollback)): the game
supplies save, load and advance callbacks, and the frame loop stays the same.

## What lockstep needs from a game

- **Determinism.** Given the same state and the same two inputs, a frame must produce the same new state on both machines, bit
  for bit: no wall clock, no uninitialised memory, no unseeded random numbers (seed from something both sides know, such as the
  frame number or a value the host sends), no dependence on thread timing or on floating-point modes that differ between builds.
  The kit never looks at the game's clock; frames advance only through `psnr_lockstep_end_frame`.
- **Inputs only on the wire.** Only each player's input of a frame travels (up to 64 bytes, the same size on both sides). The
  game state never does. Both copies must therefore start from the same state: same build and same settings (put them in the
  pair's compat key), same save, same seed.
- **A state hash.** A function of the whole simulated state, equal on both sides while the copies agree. It is asked for only
  every `hash_every` frames (30 by default), so it may cost a little. A weak hash misses a difference that a strong one finds.

## A minimal loop

```c
psnr_lockstep_config lc;
psnr_lockstep_config_init(&lc);
lc.input_size = sizeof(pad_t);                        /* your input for one frame */
psnr_lockstep* ls = psnr_lockstep_start(pair, &lc, &cb);   /* the pair must be READY; cb may be NULL */
if (!ls) return;

for (;;) {
    pad_t mine = read_pad(), p1, p2;                  /* p1 is the host's input, p2 the guest's */
    int r;
    if (psnr_lockstep_add_local_input(ls, &mine) != PSNR_LS_OK) break;
    while ((r = psnr_lockstep_frame_inputs(ls, &p1, &p2, 50)) == PSNR_LS_WAITING)
        draw_waiting_screen(ls);                      /* keep the window alive, show the status */
    if (r != PSNR_LS_OK) break;                       /* PSNR_LS_E_PEER_GONE: left, timed out, pair failed */
    simulate(&game, &p1, &p2);                        /* the same code on both sides */
    psnr_lockstep_end_frame(ls, psnr_lockstep_wants_hash(ls) ? hash_state(&game) : 0);
    render(&game);
    sleep_until_next_frame(ls);                       /* psnr_lockstep_service(ls, ms) while you wait */
}
psnr_lockstep_close(ls);                              /* the pair stays open */
```

The order inside a frame is fixed: `add_local_input`, `frame_inputs`, simulate, `end_frame`. `psnr_lockstep_open` is
`psnr_lockstep_start` with the reason for a failure (`PSNR_LS_E_*`). A working program is
[`client/examples/pair/lockstep_demo.c`](../client/examples/pair/lockstep_demo.c): `lockstep_demo host` prints an invite code,
`lockstep_demo join CODE` joins, and each player moves a dot with the arrow keys or WASD. Build and run lines are in its header.

Once a lockstep runs on a pair, it owns the pair's game datagrams: do not call `psnr_pair_send` or `psnr_pair_recv` on it. All
reading of the socket happens inside `psnr_lockstep_frame_inputs` and `psnr_lockstep_service`, so keep calling one of them
(a pause screen, a loading hitch: `psnr_lockstep_service(ls, ms)`), and call `service` for a moment after the last frame so
the peer receives the final inputs.

## Delay

An input sampled during frame F is played at frame F + delay, which gives the network that many frames to deliver it. The
frames below the delay play with all-zero inputs. Each side sends those too, so the two sides may even use different delays
(each is only the lead of its own input), but there is no reason to.

- `delay` in the config is 1 to 8 frames.
- `delay = 0` (the default) measures the round trip at start and adds a margin. `psnr_lockstep_start` asks the pair for a
  burst of 16 pings 50 ms apart, waits for 14 answers (about 0.7 seconds plus a round trip; 1.5 seconds at most), and keeps
  the last 10 round trips. The first answers drop out because they are the ones a slow start delays: the peer answers a
  ping only while its game is inside the kit, so a peer that opens later than this side answers the first pings late, all
  at once. If the burst brings no answer at all, the pair's last round trip is used. Then
  `delay = ceil((p90 / 2 + margin) / frame time)`: p90 is the 90th percentile of the round trips, the margin is the larger of
  10 ms and twice the jitter (p90 minus the fastest round trip), and the frame time is 1000 / `frame_rate` ms (`frame_rate` in
  the config, 0 = 60). No extra frame is added. The result is clamped to 1..8, and is 3 when nothing could be measured
  (`psnr_lockstep_delay_for_samples`; `psnr_lockstep_delay_for_rtt` is the same for one round trip). At 60 Hz on a steady
  link:

  | Round trip | 20 ms | 40 ms | 60 ms | 85 ms | 120 ms | 200 ms |
  |---|---|---|---|---|---|---|
  | Delay (frames) | 2 | 2 | 3 | 4 | 5 | 7 |
  | Before 0.19 | 1 | 2 | 2 | 3 | 3 | 4 |

  Jitter raises it: round trips of 60 to 95 ms (p90 90, jitter 30) give 7. The limit of 8 clamps only steady round trips above about
  250 ms; the old table stopped at 4. A player on a slow or jittery link therefore gets a higher delay (controls answer a few
  frames later) instead of a game that stalls every few frames waiting for the other player's input. One late answer among
  the ten is past the p90 and does not count. Call `psnr_lockstep_start` (or `psnr_lockstep_open`) on both sides as soon as
  the pair is READY, or keep calling the pair kit until then: a side that is busy elsewhere for more than about a quarter
  of a second answers late enough to raise the other side's delay. If the pair falls back to the relay during the burst,
  the samples mix the direct and relayed round trips and the margin grows with the difference; that is rare and errs
  high.
- Each side measures and chooses its own delay; nothing about it is sent. The two sides may end up with different delays,
  which the kit supports (each delay is only the lead of its own input; `TestCClientLockstepCore` plays 1 against 4 and 2
  against 7 over a lossy link). A side whose delay is too short makes the other side wait; it never desyncs.
- `psnr_lockstep_status` reports what the delay came from (`delay_samples`, `delay_rtt_ms` for their p90, `delay_jitter_ms`),
  and `psnr_lockstep_delay_samples` the round trips themselves: log them once at start. Give a delay to start at once,
  without measuring.
- The delay is fixed for the session. Controls feel `delay` frames late: at 60 Hz, 1 frame is 17 ms. If the round trip rises
  above what the delay covers, the game waits (below) rather than skipping input.

## Waiting and timeouts

`psnr_lockstep_frame_inputs(ls, p1, p2, timeout_ms)` returns `PSNR_LS_OK` with both inputs, or `PSNR_LS_WAITING` when the
peer's input for this frame has not arrived and `timeout_ms` ran out (0 only polls). It never blocks longer than `timeout_ms`;
call it again for the same frame. While it waits it reads the socket and resends.

- After 250 ms of waiting the `PSNR_LS_EVENT_WAITING` event fires once; when the input arrives, `PSNR_LS_EVENT_RESUMED`.
  `psnr_lockstep_status_t::waiting_ms` is how long the current frame has waited, for an on-screen "waiting for player 2".
- After `wait_timeout_ms` (10 seconds by default) of waiting for one frame, `PSNR_LS_EVENT_PEER_TIMEOUT` fires, and
  `frame_inputs` returns `PSNR_LS_E_PEER_GONE` from then on. The game should end the session.
- If the direct path goes silent, the pair moves to the relay within 3.5 s ([Relay modes](pair-kit.md#relay-modes) in the pair
  kit's page) and the resends bring the missing inputs, so a frame waits about that long and play goes on. Keep
  `wait_timeout_ms` well above it; the default 10 s is.
- If the peer closes its lockstep, the pair's other end gets `PSNR_LS_EVENT_PEER_LEFT`; the same event comes if the pair fails
  (the other player left the room, a relayed session lost its server): `pair_error` of the event says which. Inputs that had
  already arrived are still returned first, so the peer's last frames play.

## Desync reports

Every `hash_every` frames (the multiples of it, never frame 0) `psnr_lockstep_wants_hash` is true, and the hash passed to
`psnr_lockstep_end_frame` is kept and sent in the next datagrams (the newest two hashes ride in every datagram, so a lost
datagram does not lose a hash). When both sides have a hash for the same frame they are compared. The first mismatch sets
`desync_frame` and fires `PSNR_LS_EVENT_DESYNC` once, with `frame`, `local_hash` and `remote_hash`; both sides report the same
frame. The hash is of the state after the frame was simulated, so the report names the first checked frame at or after the
real divergence: if the states first differ in frame 300 and hashes are every 40 frames, the report is for frame 320. To
narrow it down, lower `hash_every` while debugging. Play continues after a report; whether to carry on, show a message or end
the session is the game's decision. The kit does not repair a desync.

## Hash logs: where two runs drifted

A desync report gives one frame and two numbers. To see where the copies first drifted and which part of the state did, each
side writes a hash log, a plain-text file with one line per frame, and `tools/desync_compare.py` compares two of them. The kit
does not write the log; the game does, from its frame loop. The same tool compares any two runs of the same build: the
two players of a session, or a run and its replay from the same inputs.

### The format

```text
# comment lines and blank lines are ignored
0 7fa3a382b017fd65 pos=9d1ec924524a7da3 rng=0f78117bbc14a6be score=47fe0d7eaf8e51e3
1 6167ec6e7f813e09 pos=4e20b35c3f356562 rng=99fa25989266d9fa score=29034675a49f07c2
```

Each line is `FRAME HASH [LABEL=HEX ...]`, fields separated by spaces or tabs:

| Field | What it is |
| --- | --- |
| `FRAME` | the frame number in decimal, 0 to 2^32 - 1, as `psnr_lockstep_frame` gives it; frames increase from line to line |
| `HASH` | the state hash after that frame was simulated, 1 to 16 hex digits (`printf("%016" PRIx64, hash)` writes it); the value `end_frame` gets on hash frames |
| `LABEL=HEX` | optional named blocks: a hash of one part of the state (positions, the random generator, a player's inventory). A label starts with a letter or `_` and holds letters, digits, `_`, `.` and `-`; each label once per line; the value is 1 to 16 hex digits |

Hex is compared by value, upper or lower case, with or without leading zeros. Windows line endings are fine, and so is a UTF-8 byte order mark at the start. Only spaces and tabs separate fields; other white space (a form feed, a no-break space) is an error. Every frame line, the last one too, ends with a newline. A log may skip
frames (only hash frames, say); the tool compares the frames both logs have. The blocks are what makes a log useful: a frame
hash says that the copies differ, the blocks say where. Pick a few blocks that split the state by subsystem, and use the same
labels on both sides.

### Writing the log from the frame loop

The line for a frame is written after the frame is simulated and before `psnr_lockstep_end_frame`, while
`psnr_lockstep_frame` still names that frame. This is the loop of [A minimal loop](#a-minimal-loop) with a log
(`#include <inttypes.h>` for the `PRI` macros):

```c
FILE* hlog = NULL;
const char* path = getenv("MYGAME_HASH_LOG");          /* a debug setting of the game; each side names its own file */
if (path) hlog = fopen(path, "w");

for (;;) {
    /* ... add_local_input and frame_inputs as before ... */
    simulate(&game, &p1, &p2);
    uint32_t frame = psnr_lockstep_frame(ls);           /* the frame just simulated */
    uint64_t h = psnr_lockstep_wants_hash(ls) || hlog ? hash_state(&game) : 0;
    if (hlog) {
        fprintf(hlog, "%" PRIu32 " %016" PRIx64 " pos=%016" PRIx64 " rng=%016" PRIx64 "\n",
                frame, h, hash_positions(&game), hash_rng(&game));
        fflush(hlog);                                   /* a crash still leaves whole lines */
    }
    psnr_lockstep_end_frame(ls, psnr_lockstep_wants_hash(ls) ? h : 0);
    /* ... render, sleep ... */
}
if (hlog) fclose(hlog);
```

- Log the same `HASH` the kit gets on hash frames, so the log and a `PSNR_LS_EVENT_DESYNC` report agree.
- Hash values, not the raw bytes of a struct (padding is not state), in a fixed byte order, so the hash does not depend on the
  machine. Make the frame hash cover the blocks, or hash the blocks and then their hashes, as the example does.
- Hashing every frame costs time; a port can log every frame only while debugging, or log only hash frames (and lower
  `hash_every`). Writing the log must not change the simulation.
- The tool refuses a log whose last frame line has no newline at its end (exit 2, "last line has no newline (cut off?)"), because a run that stopped in the middle of a write would otherwise show up as a false desync at its last frame. That is why the example writes a whole line and flushes it each frame. A log that ends in a blank or comment line without a newline is fine.

A whole program is [`client/examples/pair/hash_log.c`](../client/examples/pair/hash_log.c) (C99, no network): a toy game that
writes a log with three blocks, and with a second argument nudges its random generator at that frame so the tool has a desync
to find. Build and run lines are in its header; the output below is from it.

### Comparing two logs

```text
$ python3 tools/desync_compare.py host.log guest.log
first difference at frame 170 (host.log line 172, guest.log line 172)
  hash: host.log  a7ba779009713312
        guest.log 450b4b350b0b297d
  blocks that differ:
    rng  host.log d13633a07b289f7a  guest.log 833bdf9a969d986f
last matching frame: 169
```

- It prints the first frame both logs have that differs, the blocks that differ at that frame, and the last frame before it
  that matched. A frame differs when its hash differs or a block both lines name differs (so a block outside the frame hash
  still counts). A block only one line names is listed under "blocks only in" but is not a difference by itself.
- When all frames in common match it says so, and says if one log goes on after the other ends (a run that stopped early) or
  has frames the other lacks; those frames are not compared.
- Exit status: **0** every frame in common matches, **1** a difference, **2** bad input: a missing or unreadable file, a
  malformed line (the message names the file and line), frames that do not increase, a log with no frames, or no frame in
  common. The tool uses the Python standard library only.

The first differing frame of the log is the frame the bug ran in when the game logs every frame; with only hash frames it is
the first logged frame at or after it, as with the kit's own report. The blocks that differ there point at the subsystem; the
inputs of that frame (the same on both sides, since the kit delivered them) and the code that ran in it are where to look.

## The status struct

```c
psnr_lockstep_status_t st;
psnr_lockstep_status(ls, &st);
snprintf(line, sizeof(line), "frame %u | delay %d | %d ms | %s%s",
         (unsigned)st.frame, st.delay, st.rtt_ms,
         st.path == PSNR_PAIR_PATH_RELAY ? "relay" : "direct",
         st.desync_frame ? " | DESYNC" : "");
```

| Field | Meaning |
| --- | --- |
| `frame` | the current frame |
| `delay` | this side's input delay in frames |
| `rtt_ms` | round trip to the peer from the pair kit, -1 until measured |
| `path` | `PSNR_PAIR_PATH_DIRECT` or `PSNR_PAIR_PATH_RELAY` |
| `waiting_ms` | how long the current frame has waited for the peer's input, 0 if not waiting |
| `desync_frame` | the first frame whose hashes differed, 0 for none |
| `peer_gone` | nonzero once the peer left or timed out, or the pair failed |
| `hashes_compared` | state hashes compared so far |

## Events

`psnr_lockstep_callbacks::on_event` receives a `psnr_lockstep_event` (`type`, and for the type the `frame`, both hashes,
`waited_ms`, `pair_error` or `frames`). It runs on the caller's thread inside the call that caused it (`frame_inputs`, `end_frame`,
`service`), so it may touch the game's UI state without a lock. `PSNR_LS_EVENT_WAITING`, `RESUMED`, `DESYNC`, `PEER_TIMEOUT` and
`PEER_LEFT` come in both modes; rollback adds `PSNR_LS_EVENT_STALLED` (the window is full) and `PSNR_LS_EVENT_ROLLBACK`
(frames replayed). `frames` is the last field of the event, added with rollback; the kit fills the event, so a game built
against the older header reads it unchanged.

## On the wire

Every datagram is an ordinary pair game datagram, so it costs the pair kit's 1 byte direct or 18 relayed on top of this.
The kit's own datagram is one type byte (`1` input, `2` goodbye) and, for an input, a 12-byte header (the number of frames, the
number of hashes, the input size, the first frame, the ack), the inputs, and 12 bytes per hash:

- Each datagram carries every local input the peer has not acknowledged, oldest first, at most 32 frames and about 1100 bytes.
  A lost datagram is therefore covered by the next one, and the datagram size stays at a few dozen bytes for small inputs (a
  4-byte input with 2 frames in flight is 20 bytes).
- The ack is the first frame of the peer that has not arrived: everything below it has. It frees the peer's resend window.
- A datagram goes out whenever the game adds an input, and, when the game adds nothing (it is waiting, or paused), every 40 ms
  while there is something the peer lacks (inputs, an ack, a hash).
- The buffers are fixed: 64 frames of input per player, 16 hashes per side, no allocation after `psnr_lockstep_start` (in
  rollback mode, only the snapshots `save_state` returns, at most `window + 1` held). If the peer stops acknowledging for 64
  frames, `add_local_input` returns `PSNR_LS_E_FULL`.

## Rollback

`mode = PSNR_LOCKSTEP_ROLLBACK` lets the game run ahead of the network: a frame whose peer input has not arrived is played
with a guess, and when the real input differs, the kit restores an older snapshot and plays the frames again. The game's loop
is the same four calls as in delay mode; it adds three callbacks. This section is the design; the [API](#rollback-api)
follows it.

### The design

- **Prediction.** A missing peer input is the peer's last known input repeated (all zeros before the first one arrives).
  `psnr_lockstep_predicted` says whether the inputs `frame_inputs` just returned hold a guess, and `advance_frame` gets the
  same flag as `predicted`.
- **The window.** A frame is *confirmed* once both inputs are known and it was simulated with them. The game may run at most
  `window` frames past the last confirmed frame: 8 by default, 1 to 16 (`PSNR_LS_MAX_WINDOW`), set with
  `psnr_lockstep_set_window`. The window bounds the frames one rollback replays and the snapshots held.
- **Saving.** A snapshot after every frame in the window: `end_frame` calls `save_state(frame)`, and the first `frame_inputs`
  saves the starting state as frame `0xFFFFFFFF` (frame -1). Saving every frame keeps a rollback to one `load_state`; at most
  `window + 1` snapshots are held. There is no cadence setting: a sparser cadence would trade fewer saves for longer replays.
- **Confirming and freeing.** When frames become confirmed, the snapshots before the newest confirmed one are released with
  `free_state` (the newest stays: it is where the next rollback starts). `psnr_lockstep_close` frees the rest.
- **Re-simulation.** When a peer input arrives for a frame already played and differs from the guess, the next
  `frame_inputs` loads the snapshot before that frame, calls `advance_frame` for it and every later played frame (with the
  real inputs, and new guesses where inputs are still missing), and saves each one again, replacing the old snapshot. An input
  that matches the guess costs nothing. Each rollback raises `PSNR_LS_EVENT_ROLLBACK` (`frame`: the first frame replayed,
  `frames`: how many).
- **Time sync.** Each datagram carries the sender's current frame and its *lead*: its own frame minus the newest frame it
  heard from the peer, averaged over 16 frames. Both sides see the same network delay, so half the difference of the two
  leads is how far this side runs ahead: `frame_advantage` in `psnr_lockstep_rollback_stats`. The kit never sleeps: when the
  advantage is 1 frame or more, it sets `idle_hint` at most once every 4 frames, and the game skips one tick (calling
  `psnr_lockstep_service` instead of the frame calls). A side that never idles still plays correctly; it only rolls back more.
- **Stalling.** When the window is full, `frame_inputs` returns `PSNR_LS_WAITING` (it never plays a frame it cannot later
  correct) and raises `PSNR_LS_EVENT_STALLED` at once, with `frames` set to the frames ahead; `WAITING` follows after 250 ms
  and `PEER_TIMEOUT` after `wait_timeout_ms`, as in delay mode, and `RESUMED` when play goes on. Once the peer has left,
  frames whose input arrived still play; the first frame that would need a guess returns `PSNR_LS_E_PEER_GONE`.
- **Desync check.** On a hash frame (`hash_every`), once it is confirmed, the kit hashes that frame's snapshot (64-bit
  FNV-1a over its bytes) and compares it with the peer's through the same reports as delay mode (`PSNR_LS_EVENT_DESYNC`,
  `desync_frame`). The hash passed to `end_frame` is ignored in rollback mode, and `psnr_lockstep_wants_hash` is 0.
- **Redundancy.** As in delay mode, every datagram carries every input the peer has not acknowledged (up to 32 frames), so a
  lost datagram is covered by the next one, one frame later.
- **Delay.** Rollback can still add input delay, which trades a little latency for fewer rollbacks. `delay` 1 to 8 is used as
  given; 0 measures as delay mode does but adds no jitter margin, since prediction covers a late input: from the median round
  trip, 0 frames under 40 ms, 1 under 80, 2 under 130, else 3 (1 when nothing was measured). With the margin, a 55 ms link
  with 25 ms of jitter would get 7 frames and almost never roll back.
- **Starting together.** With `delay = 0`, `psnr_lockstep_start` waits for its measuring burst: lost pings or answers
  would start this side later than the peer (up to 1.5 s), and the peer would play its window and stall for that long. So in
  rollback mode the wait also ends as soon as the peer's first inputs arrive (the peer is playing by then), with the delay
  for the round trips measured so far, or for the pair's last round trip if the burst has brought none yet (1 if there is
  none at all). The two
  sides then start about one trip apart, as with a measured start. Delay mode keeps waiting for the measurement: its delay is
  the input lag of the whole session.

### What the game must guarantee

- **Determinism**, as in delay mode, and the same starting state on both sides when the first `frame_inputs` is called.
- **A pure `advance_frame`.** It must do exactly what the loop's own simulate step does for those inputs, and nothing else:
  no sound, no effects, no file or network writes. A replayed frame must not repeat side effects; draw and play sounds from
  the state after the loop's frame instead.
- **A complete snapshot.** `save_state` must capture everything the simulation reads (random generator, timers), and
  `load_state` must restore it exactly. Equal states must give equal snapshot bytes on both machines (no pointers, no
  uninitialised padding, one byte order), because the desync check hashes them.
- **Speed.** One display frame may replay up to `window` frames and save as many snapshots; keep the state small.

### Rollback API

```c
psnr_lockstep_callbacks cb = {0};
cb.user = &game;
cb.save_state = save;          /* return a copy of the state after `frame` (malloc), set *size */
cb.load_state = load;          /* restore it; return 0 */
cb.free_state = release;       /* free(state); may be NULL if the snapshots need no freeing */
cb.advance_frame = advance;    /* simulate(&game, p1, p2), nothing else */

psnr_lockstep_config lc;
psnr_lockstep_config_init(&lc);
lc.input_size = sizeof(pad_t);
lc.mode = PSNR_LOCKSTEP_ROLLBACK;
lc.delay = 1;                                          /* or 0: from the round trip */
psnr_lockstep* ls = psnr_lockstep_start(pair, &lc, &cb);

for (;;) {
    psnr_lockstep_rollback_stats_t rs;
    pad_t mine = read_pad(), p1, p2;
    int r;
    if (psnr_lockstep_add_local_input(ls, &mine) != PSNR_LS_OK) break;
    while ((r = psnr_lockstep_frame_inputs(ls, &p1, &p2, 0)) == PSNR_LS_WAITING)
        wait_one_tick(ls);                             /* the window is full: draw, then try again */
    if (r != PSNR_LS_OK) break;                        /* PSNR_LS_E_PEER_GONE, or PSNR_LS_E_STATE */
    simulate(&game, &p1, &p2);                         /* the same code advance_frame runs */
    psnr_lockstep_end_frame(ls, 0);                    /* saves the snapshot of this frame */
    render(&game);
    psnr_lockstep_rollback_stats(ls, &rs);
    if (rs.idle_hint) wait_one_tick(ls);               /* running ahead: let the peer catch up */
    wait_one_tick(ls);                                 /* psnr_lockstep_service(ls, ms) until the next tick */
}
psnr_lockstep_close(ls);                               /* frees the snapshots it still holds */
```

- `psnr_lockstep_open` refuses rollback mode without `save_state`, `load_state` and `advance_frame` (`PSNR_LS_E_ARG`).
- `psnr_lockstep_set_window(ls, frames)`: 1 to `PSNR_LS_MAX_WINDOW`; returns `PSNR_LS_E_ARG` otherwise, or in delay mode.
- `psnr_lockstep_predicted(ls)`: nonzero when the inputs the last `frame_inputs` returned hold a guess.
- `psnr_lockstep_rollback_stats(ls, &rs)` fills `psnr_lockstep_rollback_stats_t`:

| Field | Meaning |
| --- | --- |
| `confirmed_frame` | frames below it are confirmed |
| `frames_ahead` | frames played past `confirmed_frame` (0 to `window`) |
| `window` | the rollback window |
| `frame_advantage` | how many frames this side runs ahead of the peer (negative: behind), from the leads |
| `idle_hint` | 1 when the game should skip one tick now; valid until the next `end_frame` |
| `rollbacks`, `frames_resimulated`, `max_rollback` | rollbacks done, frames replayed in all, the most in one |
| `predicted_frames` | frames first played with a guessed input |
| `stalls` | times the window was full |
| `snapshots` | snapshots held now |

- `save_state` or `load_state` failing (NULL, or nonzero) ends the session: `frame_inputs` returns `PSNR_LS_E_STATE`.
- The callbacks run inside `frame_inputs` and `end_frame`, on the caller's thread; they must not call the kit.

### Rollback on the wire

Rollback sends its own input datagram, type `3`, with an 18-byte header: the INPUT header of delay mode, then `u32 frame`
(the sender's current frame) and `i16 lead` (in quarter frames, big endian). Inputs, acks and hashes are as in delay mode.
The two modes do not mix: a delay-mode kit ignores type 3, and a rollback kit that receives a type 1 datagram sends goodbyes
and raises `PSNR_LS_EVENT_PEER_LEFT` with `pair_error` `PSNR_PAIR_E_INCOMPATIBLE`, so the delay-mode side sees
`PEER_LEFT` at once instead of a timeout. Put the mode in the pair's compat key as well, so mismatched builds never pair.

## Limits

- Two players: the host is player 1, the guest player 2. Both sides use the same `input_size` (a mismatching peer's datagrams
  are ignored and it will time out).
- In delay mode a late peer stalls the game for as long as it is late, up to the wait timeout; in rollback mode only once
  the game is `window` frames ahead of the last confirmed frame.
- Rollback is for two players only: no spectators, no third player. Snapshot sizes are not limited by the kit; each one is
  whatever `save_state` returns. The kit does not pace frames for time sync, it only gives the hint.
- Inputs are up to 64 bytes a frame. Frame numbers run to 2^32 - 1 (more than two years at 60 Hz).
- The kit detects a desync, it does not recover from one, and it does not pace frames: the game decides how often to call it
  (the demo sleeps 50 ms between frames).
- A frame's wait timeout is measured with the system's monotonic clock; nothing the game simulates depends on it.
- Not thread-safe: one thread per lockstep and its pair. IPv4 only, like the pair kit.
- The datagrams are not authenticated or encrypted; a peer is trusted with its inputs, as in any lockstep game.
