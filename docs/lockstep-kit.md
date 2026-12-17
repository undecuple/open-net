# The lockstep kit: netplay for a deterministic game

A game port that wants two-player online play needs the same netplay core every time: send each frame's input with a fixed
input delay, resend what is lost, wait (with a timeout) when the other player is late, and compare a state hash now and then
so the first frame where the two copies differ is reported. The lockstep kit, `client/psnr_lockstep.h` and `psnr_lockstep.c`
(MIT, C99, POSIX and Windows), is that core. It sits on the [pair kit](pair-kit.md), which connects the two players and moves
datagrams; the lockstep kit moves inputs.

It ships delay-based lockstep now. The API is shaped like GGPO (save, load and advance callbacks, input prediction) so that
rollback can be switched on later without changing a port's integration; see [Rollback later](#rollback-later).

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
- `delay = 0` (the default) chooses from the pair's round trip, measured at start: 1 frame under 40 ms, 2 under 80, 3 under
  130, else 4 (`psnr_lockstep_delay_for_rtt`; 2 if there is no measurement). The pair pings once a second, so an automatic start
  may wait up to 1.5 seconds for the first answer. Give a delay to start at once.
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
`waited_ms` or `pair_error`). It runs on the caller's thread inside the call that caused it (`frame_inputs`, `end_frame`,
`service`), so it may touch the game's UI state without a lock. `PSNR_LS_EVENT_WAITING`, `RESUMED`, `DESYNC`, `PEER_TIMEOUT` and
`PEER_LEFT` are the five types.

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
- The buffers are fixed: 64 frames of input per player, 16 hashes per side, no allocation after `psnr_lockstep_start`. If the
  peer stops acknowledging for 64 frames, `add_local_input` returns `PSNR_LS_E_FULL`.

## Rollback later

`PSNR_LOCKSTEP_ROLLBACK` is declared in the config; today `psnr_lockstep_open` returns `PSNR_LS_E_UNSUPPORTED` for it
(`psnr_lockstep_start` returns NULL). The callbacks are the interface rollback will use, so a port can write them now:

| Callback | What rollback will do with it |
| --- | --- |
| `save_state(user, frame, &size)` | take a snapshot of the whole game state after `frame`; the kit keeps it for the rollback window |
| `load_state(user, frame, state, size)` | restore the snapshot of the last frame both inputs were known for |
| `advance_frame(user, frame, p1, p2, predicted)` | re-simulate a frame with the corrected inputs; `predicted` is nonzero when the peer's input is a guess |
| `free_state(user, state)` | release a snapshot that left the window |

In rollback mode the kit will predict the peer's missing input by repeating its last known input, let the game simulate ahead
with it, and when the real input differs, load the older snapshot and advance again. The port's loop stays the same four calls.
Delay mode needs none of the callbacks except, optionally, `on_event`.

What a port should prepare:

- **Fast save and load.** Rollback saves a snapshot every frame and may load one and re-simulate several frames within a single
  display frame, so the state must be small and copyable (a flat struct is ideal) and the simulation must run several times
  faster than real time. Separate what is simulated from what is only drawn or heard (particles, sound, screen shake), so that
  a re-simulation does not repeat effects.
- **No hidden state.** Anything the simulation reads must be in the snapshot, including random generator state and timers.
- **Cheap, side-effect-free frames.** `simulate` must not play sounds, write files or talk to the network.

## Limits

- Two players: the host is player 1, the guest player 2. Both sides use the same `input_size` (a mismatching peer's datagrams
  are ignored and it will time out).
- Delay-based lockstep only; rollback is declared, not implemented. A late peer stalls the game for as long as it is late, up
  to the wait timeout.
- Inputs are up to 64 bytes a frame. Frame numbers run to 2^32 - 1 (more than two years at 60 Hz).
- The kit detects a desync, it does not recover from one, and it does not pace frames: the game decides how often to call it
  (the demo sleeps 50 ms between frames).
- A frame's wait timeout is measured with the system's monotonic clock; nothing the game simulates depends on it.
- Not thread-safe: one thread per lockstep and its pair. IPv4 only, like the pair kit.
- The datagrams are not authenticated or encrypted; a peer is trusted with its inputs, as in any lockstep game.
