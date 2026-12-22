/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * psnr_lockstep.c - see psnr_lockstep.h. The core (rings, wire, acks, hashes) is pure: it never touches the pair or a clock,
 * so test_lockstep_core.c includes this file and drives it directly. The I/O layer (pump, send, waiting, timeouts) is at the end.
 *
 * Frames. Player inputs are indexed by frame. A local input added during frame F is for frame F + delay; the frames below the
 * delay hold zero inputs that are sent like any other, so the two sides may use different delays. A frame is playable when
 * the peer's input for it has arrived; end_frame then frees it.
 * Acks. `remote_next` is the first frame of the peer that has not arrived (all below it have); it goes out as `ack`. The peer's
 * ack, `peer_ack`, says which local frames need no more resends. Each datagram carries local frames [peer_ack, local_next),
 * oldest first, so a lost datagram is repaired by the next one, and the resend timer repeats it when the game adds nothing.
 * Rollback (the rb_ functions; docs/lockstep-kit.md#rollback). `base` is the first frame that is not confirmed: frames below it
 * had both inputs and were played with them. The game plays frames [base, frame) with guesses where the peer's input was
 * missing (`pring` keeps the input each frame was played with), at most `window` of them. `snaps` holds the snapshots after
 * frames base - 1 to frame - 1 (base - 1 is where a rollback starts). A peer input that arrives for a played frame and differs
 * from `pring` sets `rb_from`; the next frame_inputs loads the snapshot before it and replays up to `frame`. Then `base`
 * moves to min(remote_next, frame), hashing the snapshots of hash frames on the way and freeing the ones no longer needed.
 * The remote ring holds frames [base, base + RING), so nothing a replay needs is overwritten.
 */
#ifndef _WIN32
#  if !defined(_POSIX_C_SOURCE)
#    define _POSIX_C_SOURCE 200112L   /* clock_gettime under -std=c99 */
#  endif
#endif

#ifdef _WIN32
#  if !defined(_WIN32_WINNT) || _WIN32_WINNT < 0x0600
#    undef _WIN32_WINNT
#    define _WIN32_WINNT 0x0600   /* GetTickCount64, as in psnr_pair.c */
#  endif
#  ifndef WIN32_LEAN_AND_MEAN
#    define WIN32_LEAN_AND_MEAN
#  endif
#  include <winsock2.h>
#endif

#include "psnr_lockstep.h"

#include <stdlib.h>
#include <string.h>
#include <time.h>

#define RING 64                 /* frames of input kept per player (a power of two is not needed; this is the window) */
#define HSLOTS 16               /* hash reports kept per side */
#define HASH_PER_PACKET 2
#define HASH_LEN 12
#define HEADER_LEN 12
#define MAX_PAYLOAD 1100        /* soft limit of a datagram, under the path MTU */
#define RX_CAP 2112             /* HEADER_LEN + 32 * 64 + 2 * 12 fits */
#define T_INPUT 1
#define T_BYE 2
#define RESEND_MS 40
#define WAITING_EVENT_MS 250
#define AUTO_RTT_WAIT_MS 1500   /* the longest an automatic start waits for its round trips */
#define AUTO_PINGS 16           /* the measuring burst: 16 pings 50 ms apart (psnr_pair_measure_rtt) ... */
#define AUTO_SPACING_MS 50
#define AUTO_WAIT_ANSWERS 14    /* ... waits for 14 answers ... */
#define AUTO_KEEP 10            /* ... and the delay comes from the last 10, so late first answers (a peer that opened late) drop out */
#define AUTO_UNKNOWN_DELAY 3    /* the delay when nothing could be measured */
#define AUTO_MIN_MARGIN_MS 10
#define SLICE_MS 20
#define DEFAULT_HASH_EVERY 30
#define DEFAULT_WAIT_TIMEOUT_MS 10000
#define MAX_READS 64            /* datagrams read per poll */
#define BYE_COPIES 3
#define T_RB_INPUT 3
#define RB_HEADER_LEN 18
#define SNAPS (PSNR_LS_MAX_WINDOW + 2)   /* snapshots after frames base - 1 .. frame, at most window + 2 at once */
#define LEAD_SAMPLES 16
#define IDLE_SPACING 4                   /* frames between two idle hints */
#define FRAME_BEFORE_0 0xFFFFFFFFu       /* the frame number of the snapshot taken before frame 0 */

typedef struct { uint32_t frame; uint64_t hash; int valid, compared; } hslot;
typedef struct { void* state; size_t size; uint32_t frame; int used; } snapslot;

struct psnr_lockstep {
    psnr_pair* pair;
    psnr_lockstep_config cfg;
    psnr_lockstep_callbacks cb;
    int host, delay;
    int auto_rtt[PSNR_PAIR_RTT_SAMPLES], auto_n;   /* the round trips an automatic delay came from */
    uint32_t frame;          /* the current frame */
    uint32_t local_next;     /* local frames below this one have an input */
    uint32_t peer_ack;       /* local frames below this one reached the peer */
    uint32_t remote_next;    /* peer frames below this one have all arrived */
    int need_send;           /* a new ack or hash since the last datagram */
    int waiting, wait_event; /* the frame is waiting; WAITING was raised for it */
    int peer_gone, left_sent;
    uint64_t t_send, t_wait;
    uint32_t desync_frame, compared;
    hslot lh[HSLOTS], rh[HSLOTS];
    uint8_t lring[RING][PSNR_LS_MAX_INPUT];
    uint8_t rring[RING][PSNR_LS_MAX_INPUT];
    uint8_t rhave[RING];
    uint8_t rx[RX_CAP];
    uint8_t tx[RX_CAP];
    /* rollback mode only */
    int rb, window;
    int rb_init;             /* the snapshot before frame 0 is taken */
    int played, predicted;   /* frame_inputs handed out the current frame's inputs; the peer's was a guess */
    int state_error;         /* a snapshot failed: the session is over */
    int rb_pending;          /* a played frame had a wrong guess: replay from rb_from */
    uint32_t rb_from, base;
    int peer_frame_known, peer_lead_q, idle_hint;
    uint32_t peer_frame, last_idle;
    int lead[LEAD_SAMPLES], lead_sum;
    unsigned lead_n, lead_i;
    uint32_t rollbacks, resimulated, predicted_frames, stalls;
    int max_rollback, nsnaps;
    snapslot snaps[SNAPS];
    uint8_t pring[RING][PSNR_LS_MAX_INPUT];   /* the peer input each played frame was played with */
    uint8_t rlast[PSNR_LS_MAX_INPUT];         /* the peer's newest known input: the guess */
};

static uint64_t now_ms(void)
{
#ifdef _WIN32
    return GetTickCount64();
#else
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000u + (uint64_t)ts.tv_nsec / 1000000u;
#endif
}

void psnr_lockstep_config_init(psnr_lockstep_config* cfg)
{
    if (!cfg) return;
    memset(cfg, 0, sizeof(*cfg));
    cfg->hash_every = DEFAULT_HASH_EVERY;
    cfg->wait_timeout_ms = DEFAULT_WAIT_TIMEOUT_MS;
    cfg->mode = PSNR_LOCKSTEP_DELAY;
}

/* The usable samples (at most PSNR_PAIR_RTT_SAMPLES, none negative), sorted into s; their 90th percentile and jitter (the
 * percentile minus the fastest). Returns how many; with none, *p90 and *jitter are -1. */
static int rtt_spread(const int* rtt_ms, int count, int* s, int* p90, int* jitter)
{
    int n = 0, i, j;
    for (i = 0; rtt_ms && i < count && i < PSNR_PAIR_RTT_SAMPLES; i++) {
        int v = rtt_ms[i];
        if (v < 0) continue;
        for (j = n; j > 0 && s[j - 1] > v; j--) s[j] = s[j - 1];
        s[j] = v;
        n++;
    }
    *p90 = *jitter = -1;
    if (n == 0) return 0;
    *p90 = s[(9 * n + 9) / 10 - 1];   /* the ceil(0.9 n)-th smallest */
    *jitter = *p90 - s[0];
    return n;
}

int psnr_lockstep_delay_for_samples(const int* rtt_ms, int count, int frame_rate)
{
    int s[PSNR_PAIR_RTT_SAMPLES], p90, jitter;
    long long d, margin;
    if (rtt_spread(rtt_ms, count, s, &p90, &jitter) == 0) return AUTO_UNKNOWN_DELAY;
    if (frame_rate <= 0) frame_rate = 60;
    margin = 2LL * jitter > AUTO_MIN_MARGIN_MS ? 2LL * jitter : AUTO_MIN_MARGIN_MS;
    /* ceil((p90 / 2 + margin) / (1000 / frame_rate)) = ceil((p90 + 2 margin) * frame_rate / 2000), in integers */
    d = ((long long)p90 + 2 * margin) * frame_rate;   /* at most about 3 * 2^31 * 2^31: fits */
    d = (d + 1999) / 2000;
    if (d < 1) d = 1;
    if (d > PSNR_LS_MAX_DELAY) d = PSNR_LS_MAX_DELAY;
    return (int)d;
}

int psnr_lockstep_delay_for_rtt(int rtt_ms) { return psnr_lockstep_delay_for_samples(&rtt_ms, rtt_ms < 0 ? 0 : 1, 60); }

/* Rollback's automatic delay, as before the measured margin: from the median round trip, 0 frames under 40 ms, 1 under 80, 2
 * under 130, else 3; 1 when nothing was measured. Prediction covers a late input, so jitter is not added as delay. */
static int rollback_delay_for_samples(const int* rtt_ms, int count)
{
    int s[PSNR_PAIR_RTT_SAMPLES], p90, jitter, n = rtt_spread(rtt_ms, count, s, &p90, &jitter), median;
    if (n == 0) return 1;
    median = s[(n - 1) / 2];
    return median < 40 ? 0 : median < 80 ? 1 : median < 130 ? 2 : 3;
}

/* The automatic delay from the round trips the start's burst measured, oldest first: the last AUTO_KEEP of them, so the first
 * answers, late when the peer opened after this side, drop out; with none, pair_rtt (the pair's own measurement, -1 if none).
 * Kept in ls for psnr_lockstep_delay_samples and the status. */
static int auto_delay(psnr_lockstep* ls, const int* got, int n, int pair_rtt)
{
    int from = n > AUTO_KEEP ? n - AUTO_KEEP : 0, i;
    ls->auto_n = 0;
    for (i = from; got && i < n && ls->auto_n < PSNR_PAIR_RTT_SAMPLES; i++) ls->auto_rtt[ls->auto_n++] = got[i];
    if (ls->auto_n == 0 && pair_rtt >= 0) ls->auto_rtt[ls->auto_n++] = pair_rtt;
    return ls->rb ? rollback_delay_for_samples(ls->auto_rtt, ls->auto_n)   /* prediction covers the rest */
                  : psnr_lockstep_delay_for_samples(ls->auto_rtt, ls->auto_n, ls->cfg.frame_rate);
}

/* ---- core ------------------------------------------------------------------------------------------------------ */

static void emit_frames(psnr_lockstep* ls, int type, uint32_t frame, uint64_t local, uint64_t remote, int waited, int pair_error,
                        int frames)
{
    psnr_lockstep_event ev;
    if (!ls->cb.on_event) return;
    memset(&ev, 0, sizeof(ev));
    ev.type = type;
    ev.frame = frame;
    ev.local_hash = local;
    ev.remote_hash = remote;
    ev.waited_ms = waited;
    ev.pair_error = pair_error;
    ev.frames = frames;
    ls->cb.on_event(ls->cb.user, &ev);
}

static void emit(psnr_lockstep* ls, int type, uint32_t frame, uint64_t local, uint64_t remote, int waited, int pair_error)
{
    emit_frames(ls, type, frame, local, remote, waited, pair_error, 0);
}

/* Sets the delay and the neutral frames below it (the rings start zeroed), and wants a first datagram out. */
static void core_begin(psnr_lockstep* ls, int delay)
{
    ls->delay = delay;
    ls->local_next = (uint32_t)delay;
    ls->need_send = 1;
}

/* Whether psnr_lockstep_open, choosing the delay, still waits for round trips (samples: how many the pair holds). Rollback stops
 * waiting once the peer's first inputs arrive: the peer's frames run from then on, and every moment more is a stall once its
 * window is full. The delay is then the one for the samples so far (or an unknown round trip), which rollback absorbs. Delay
 * mode keeps waiting: its delay is the session's lag. */
static int core_rtt_wait(const psnr_lockstep* ls, int samples)
{
    return samples < AUTO_WAIT_ANSWERS && !(ls->rb && ls->remote_next != 0);
}

static int is_hash_frame(const psnr_lockstep* ls, uint32_t frame)
{
    return frame != 0 && frame % (uint32_t)ls->cfg.hash_every == 0;
}

static unsigned hash_slot(const psnr_lockstep* ls, uint32_t frame)
{
    return (unsigned)((frame / (uint32_t)ls->cfg.hash_every) % HSLOTS);
}

/* Compares the two hashes of one slot if both sides reported the same frame; the first difference raises DESYNC. */
static void compare_slot(psnr_lockstep* ls, unsigned idx)
{
    hslot* l = &ls->lh[idx];
    hslot* r = &ls->rh[idx];
    if (!l->valid || !r->valid || r->compared || l->frame != r->frame) return;
    r->compared = 1;
    ls->compared++;
    if (l->hash != r->hash && ls->desync_frame == 0) {
        ls->desync_frame = l->frame;
        emit(ls, PSNR_LS_EVENT_DESYNC, l->frame, l->hash, r->hash, 0, 0);
    }
}

static void remote_hash(psnr_lockstep* ls, uint32_t frame, uint64_t hash)
{
    unsigned idx;
    hslot* r;
    if (!is_hash_frame(ls, frame)) return;   /* not a frame this build would hash: ignore */
    idx = hash_slot(ls, frame);
    r = &ls->rh[idx];
    if (r->valid && (int32_t)(frame - r->frame) <= 0) return;   /* known, or older than what the slot holds */
    r->frame = frame;
    r->hash = hash;
    r->valid = 1;
    r->compared = 0;
    compare_slot(ls, idx);
}

static int core_add_local(psnr_lockstep* ls, const void* input)
{
    uint32_t target = ls->frame + (uint32_t)ls->delay;
    if (ls->local_next != target) return PSNR_LS_E_ORDER;   /* already added for this frame */
    if ((uint32_t)(ls->local_next - ls->peer_ack) >= RING) return PSNR_LS_E_FULL;
    memcpy(ls->lring[target % RING], input, (size_t)ls->cfg.input_size);
    ls->local_next++;
    ls->need_send = 1;
    return PSNR_LS_OK;
}

/* PSNR_LS_OK and the inputs, PSNR_LS_WAITING, or PSNR_LS_E_ORDER if the local input of this frame was never added. */
static int core_frame_inputs(psnr_lockstep* ls, void* p1, void* p2)
{
    uint32_t f = ls->frame;
    size_t n = (size_t)ls->cfg.input_size;
    const uint8_t* mine;
    const uint8_t* theirs;
    if ((int32_t)(ls->local_next - f) <= 0) return PSNR_LS_E_ORDER;
    if (!ls->rhave[f % RING]) return PSNR_LS_WAITING;
    mine = ls->lring[f % RING];
    theirs = ls->rring[f % RING];
    memcpy(p1, ls->host ? mine : theirs, n);
    memcpy(p2, ls->host ? theirs : mine, n);
    return PSNR_LS_OK;
}

/* Returns 1 if the frame advanced. */
static int core_end_frame(psnr_lockstep* ls, uint64_t hash)
{
    uint32_t f = ls->frame;
    if (!ls->rhave[f % RING] || (int32_t)(ls->local_next - f) <= 0) return 0;
    if (is_hash_frame(ls, f)) {
        unsigned idx = hash_slot(ls, f);
        hslot* l = &ls->lh[idx];
        l->frame = f;
        l->hash = hash;
        l->valid = 1;
        l->compared = 0;
        ls->need_send = 1;
        compare_slot(ls, idx);
    }
    ls->rhave[f % RING] = 0;
    ls->frame = f + 1;
    ls->waiting = 0;
    ls->wait_event = 0;
    return 1;
}

static size_t max_frames_per_datagram(const psnr_lockstep* ls)
{
    size_t room = MAX_PAYLOAD - HEADER_LEN - HASH_PER_PACKET * HASH_LEN;
    size_t n = room / (size_t)ls->cfg.input_size;
    return n > PSNR_LS_MAX_FRAMES ? PSNR_LS_MAX_FRAMES : n;
}

/* Writes an INPUT datagram: the unacknowledged local frames from the oldest, the ack and the newest hashes. Returns its length. */
static size_t core_build(const psnr_lockstep* ls, uint8_t* out)
{
    size_t sz = (size_t)ls->cfg.input_size, count = (size_t)(ls->local_next - ls->peer_ack), i, off, nh = 0;
    const hslot* best[HASH_PER_PACKET] = { NULL, NULL };
    if (count > max_frames_per_datagram(ls)) count = max_frames_per_datagram(ls);
    for (i = 0; i < HSLOTS; i++) {   /* the two newest local hashes */
        const hslot* h = &ls->lh[i];
        if (!h->valid) continue;
        if (!best[0] || (int32_t)(h->frame - best[0]->frame) > 0) { best[1] = best[0]; best[0] = h; }
        else if (!best[1] || (int32_t)(h->frame - best[1]->frame) > 0) best[1] = h;
    }
    for (i = 0; i < HASH_PER_PACKET; i++) if (best[i]) nh++;
    out[0] = T_INPUT;
    out[1] = (uint8_t)count;
    out[2] = (uint8_t)nh;
    out[3] = (uint8_t)sz;
    psnr_put32(out + 4, ls->peer_ack);
    psnr_put32(out + 8, ls->remote_next);
    off = HEADER_LEN;
    for (i = 0; i < count; i++, off += sz) memcpy(out + off, ls->lring[(ls->peer_ack + (uint32_t)i) % RING], sz);
    for (i = 0; i < nh; i++, off += HASH_LEN) {
        psnr_put32(out + off, best[i]->frame);
        psnr_put64(out + off + 4, best[i]->hash);
    }
    return off;
}

/* Takes one datagram of the peer. Returns 1 for an INPUT, 2 for a BYE, 0 for anything this kit does not understand. */
static int core_parse(psnr_lockstep* ls, const uint8_t* d, size_t n)
{
    size_t sz = (size_t)ls->cfg.input_size, nf, nh, i, off;
    uint32_t first, ack;
    int any = 0;
    if (n < 1) return 0;
    if (d[0] == T_BYE) return n == 1 ? 2 : 0;
    if (d[0] != T_INPUT || n < HEADER_LEN) return 0;
    nf = d[1];
    nh = d[2];
    if (d[3] != sz || nf > PSNR_LS_MAX_FRAMES || nh > HASH_PER_PACKET || n != HEADER_LEN + nf * sz + nh * HASH_LEN) return 0;
    first = psnr_get32(d + 4);
    ack = psnr_get32(d + 8);
    if ((uint32_t)(ack - ls->peer_ack) <= (uint32_t)(ls->local_next - ls->peer_ack)) ls->peer_ack = ack;   /* forward, never past what was sent */
    off = HEADER_LEN;
    for (i = 0; i < nf; i++, off += sz) {
        uint32_t f = first + (uint32_t)i;
        any = 1;
        if ((uint32_t)(f - ls->frame) >= RING) continue;   /* played already, or too far ahead */
        if (!ls->rhave[f % RING]) {
            memcpy(ls->rring[f % RING], d + off, sz);
            ls->rhave[f % RING] = 1;
        }
    }
    while ((uint32_t)(ls->remote_next - ls->frame) < RING && ls->rhave[ls->remote_next % RING]) ls->remote_next++;
    for (i = 0; i < nh; i++, off += HASH_LEN) remote_hash(ls, psnr_get32(d + off), psnr_get64(d + off + 4));
    if (any) ls->need_send = 1;   /* the peer is still sending frames: tell it what arrived (the resend timer paces it) */
    return 1;
}

/* ---- rollback core --------------------------------------------------------------------------------------------- */

static void rb_release(psnr_lockstep* ls, snapslot* s)
{
    if (!s->used) return;
    if (ls->cb.free_state) ls->cb.free_state(ls->cb.user, s->state);
    s->used = 0;
    s->state = NULL;
    ls->nsnaps--;
}

/* Saves the game's state after `frame` in its slot, replacing (and freeing) an older snapshot there. 0 on failure. */
static int rb_save(psnr_lockstep* ls, uint32_t frame)
{
    size_t size = 0;
    void* state = ls->cb.save_state(ls->cb.user, frame, &size);
    snapslot* s = &ls->snaps[(frame + 1u) % SNAPS];
    if (!state) return 0;
    rb_release(ls, s);
    s->state = state;
    s->size = size;
    s->frame = frame;
    s->used = 1;
    ls->nsnaps++;
    return 1;
}

static uint64_t rb_hash(const void* p, size_t n)
{
    const uint8_t* b = (const uint8_t*)p;
    uint64_t h = 1469598103934665603ull;   /* 64-bit FNV-1a */
    size_t i;
    for (i = 0; i < n; i++) h = (h ^ b[i]) * 1099511628211ull;
    return h;
}

/* Writes the two players' inputs of a frame: the local one from the ring, the peer's as given. */
static void rb_inputs(const psnr_lockstep* ls, uint32_t f, const uint8_t* remote, void* p1, void* p2)
{
    size_t n = (size_t)ls->cfg.input_size;
    const uint8_t* mine = ls->lring[f % RING];
    memcpy(p1, ls->host ? mine : remote, n);
    memcpy(p2, ls->host ? remote : mine, n);
}

/* The peer's input for frame f: the real one if it arrived, else the guess. Records what f is played with. */
static const uint8_t* rb_remote(psnr_lockstep* ls, uint32_t f, int* known)
{
    unsigned slot = f % RING;
    *known = ls->rhave[slot] != 0;
    memcpy(ls->pring[slot], *known ? ls->rring[slot] : ls->rlast, (size_t)ls->cfg.input_size);
    return ls->pring[slot];
}

/* Plays frames [rb_from, frame) again from the snapshot before rb_from. PSNR_LS_OK or PSNR_LS_E_STATE. */
static int rb_replay(psnr_lockstep* ls)
{
    uint32_t g = ls->rb_from, f, n = ls->frame - g;
    const snapslot* s = &ls->snaps[g % SNAPS];   /* the snapshot after g - 1 */
    uint8_t p1[PSNR_LS_MAX_INPUT], p2[PSNR_LS_MAX_INPUT];
    ls->rb_pending = 0;
    if ((int32_t)(ls->frame - g) <= 0) return PSNR_LS_OK;   /* the current frame: not played yet */
    if (!s->used || s->frame != g - 1u || n > (uint32_t)ls->window) return PSNR_LS_E_STATE;   /* cannot happen */
    if (ls->cb.load_state(ls->cb.user, g - 1u, s->state, s->size) != 0) return PSNR_LS_E_STATE;
    for (f = g; f != ls->frame; f++) {   /* at most window frames */
        int known;
        const uint8_t* remote = rb_remote(ls, f, &known);
        rb_inputs(ls, f, remote, p1, p2);
        ls->cb.advance_frame(ls->cb.user, f, p1, p2, !known);
        if (!rb_save(ls, f)) return PSNR_LS_E_STATE;
    }
    ls->rollbacks++;
    ls->resimulated += n;
    if ((int)n > ls->max_rollback) ls->max_rollback = (int)n;
    emit_frames(ls, PSNR_LS_EVENT_ROLLBACK, g, 0, 0, 0, 0, (int)n);
    return PSNR_LS_OK;
}

/* Moves base up to min(remote_next, frame): hashes confirmed hash frames, frees the snapshots before the newest confirmed one. */
static void rb_confirm(psnr_lockstep* ls)
{
    uint32_t nb = (int32_t)(ls->remote_next - ls->frame) < 0 ? ls->remote_next : ls->frame;
    while (ls->base != nb) {   /* at most window + 1 frames */
        uint32_t f = ls->base;
        const snapslot* s = &ls->snaps[(f + 1u) % SNAPS];
        if (is_hash_frame(ls, f) && s->used && s->frame == f) {
            unsigned idx = hash_slot(ls, f);
            hslot* l = &ls->lh[idx];
            l->frame = f;
            l->hash = rb_hash(s->state, s->size);
            l->valid = 1;
            l->compared = 0;
            ls->need_send = 1;
            compare_slot(ls, idx);
        }
        rb_release(ls, &ls->snaps[f % SNAPS]);   /* the snapshot after f - 1 */
        ls->rhave[f % RING] = 0;
        ls->base = f + 1u;
    }
}

/* PSNR_LS_OK and the inputs of the current frame, PSNR_LS_WAITING if the window is full, PSNR_LS_E_ORDER or PSNR_LS_E_STATE. */
static int rb_frame_inputs(psnr_lockstep* ls, void* p1, void* p2)
{
    uint32_t f = ls->frame;
    const uint8_t* remote;
    int known;
    if ((int32_t)(ls->local_next - f) <= 0) return PSNR_LS_E_ORDER;
    if (ls->state_error) return PSNR_LS_E_STATE;
    if (!ls->rb_init) {
        if (!rb_save(ls, FRAME_BEFORE_0)) { ls->state_error = 1; return PSNR_LS_E_STATE; }
        ls->rb_init = 1;
    }
    if (ls->rb_pending && rb_replay(ls) != PSNR_LS_OK) { ls->state_error = 1; return PSNR_LS_E_STATE; }
    rb_confirm(ls);
    if ((uint32_t)(f - ls->base) >= (uint32_t)ls->window) return PSNR_LS_WAITING;
    remote = rb_remote(ls, f, &known);
    rb_inputs(ls, f, remote, p1, p2);
    if (!known && !ls->played) ls->predicted_frames++;
    ls->played = 1;
    ls->predicted = !known;
    return PSNR_LS_OK;
}

/* The smoothed lead (this side's frame minus the newest peer frame heard) in quarter frames. */
static int rb_lead_q(const psnr_lockstep* ls)
{
    return ls->lead_n ? ls->lead_sum * 4 / (int)ls->lead_n : 0;
}

/* How far this side runs ahead of the peer, in quarter frames. */
static int rb_advantage_q(const psnr_lockstep* ls)
{
    return ls->peer_frame_known ? (rb_lead_q(ls) - ls->peer_lead_q) / 2 : 0;
}

/* Returns 1 if the frame advanced. */
static int rb_end_frame(psnr_lockstep* ls)
{
    if (!ls->played) return 0;
    if (!rb_save(ls, ls->frame)) ls->state_error = 1;
    ls->played = 0;
    ls->frame++;
    ls->waiting = 0;
    ls->wait_event = 0;
    if (ls->peer_frame_known) {
        int32_t d = (int32_t)(ls->frame - ls->peer_frame);
        if (d > 127) d = 127;
        if (d < -127) d = -127;
        if (ls->lead_n == LEAD_SAMPLES) ls->lead_sum -= ls->lead[ls->lead_i];
        else ls->lead_n++;
        ls->lead[ls->lead_i] = (int)d;
        ls->lead_sum += (int)d;
        ls->lead_i = (ls->lead_i + 1u) % LEAD_SAMPLES;
    }
    ls->idle_hint = 0;
    if (rb_advantage_q(ls) >= 4 && ls->frame - ls->last_idle >= IDLE_SPACING) {
        ls->idle_hint = 1;
        ls->last_idle = ls->frame;
    }
    return 1;
}

static size_t rb_max_frames(const psnr_lockstep* ls)
{
    size_t room = MAX_PAYLOAD - RB_HEADER_LEN - HASH_PER_PACKET * HASH_LEN;
    size_t n = room / (size_t)ls->cfg.input_size;
    return n > PSNR_LS_MAX_FRAMES ? PSNR_LS_MAX_FRAMES : n;
}

/* Writes an RB_INPUT datagram: as core_build, with the current frame and the lead after the INPUT header. */
static size_t rb_build(const psnr_lockstep* ls, uint8_t* out)
{
    size_t sz = (size_t)ls->cfg.input_size, count = (size_t)(ls->local_next - ls->peer_ack), i, off, nh = 0;
    const hslot* best[HASH_PER_PACKET] = { NULL, NULL };
    int lead = rb_lead_q(ls);
    if (count > rb_max_frames(ls)) count = rb_max_frames(ls);
    for (i = 0; i < HSLOTS; i++) {
        const hslot* h = &ls->lh[i];
        if (!h->valid) continue;
        if (!best[0] || (int32_t)(h->frame - best[0]->frame) > 0) { best[1] = best[0]; best[0] = h; }
        else if (!best[1] || (int32_t)(h->frame - best[1]->frame) > 0) best[1] = h;
    }
    for (i = 0; i < HASH_PER_PACKET; i++) if (best[i]) nh++;
    out[0] = T_RB_INPUT;
    out[1] = (uint8_t)count;
    out[2] = (uint8_t)nh;
    out[3] = (uint8_t)sz;
    psnr_put32(out + 4, ls->peer_ack);
    psnr_put32(out + 8, ls->remote_next);
    psnr_put32(out + 12, ls->frame);
    psnr_put16(out + 16, (uint16_t)(int16_t)lead);
    off = RB_HEADER_LEN;
    for (i = 0; i < count; i++, off += sz) memcpy(out + off, ls->lring[(ls->peer_ack + (uint32_t)i) % RING], sz);
    for (i = 0; i < nh; i++, off += HASH_LEN) {
        psnr_put32(out + off, best[i]->frame);
        psnr_put64(out + off + 4, best[i]->hash);
    }
    return off;
}

/* Takes one datagram of the peer in rollback mode. Returns 1 for an RB_INPUT, 2 for a BYE, 3 for a delay-mode INPUT (the peer
 * runs the other mode), 0 for anything else. */
static int rb_parse(psnr_lockstep* ls, const uint8_t* d, size_t n)
{
    size_t sz = (size_t)ls->cfg.input_size, nf, nh, i, off;
    uint32_t first, ack, sender, old_next = ls->remote_next;
    int any = 0;
    if (n < 1) return 0;
    if (d[0] == T_BYE) return n == 1 ? 2 : 0;
    if (d[0] == T_INPUT) return n >= HEADER_LEN ? 3 : 0;
    if (d[0] != T_RB_INPUT || n < RB_HEADER_LEN) return 0;
    nf = d[1];
    nh = d[2];
    if (d[3] != sz || nf > PSNR_LS_MAX_FRAMES || nh > HASH_PER_PACKET || n != RB_HEADER_LEN + nf * sz + nh * HASH_LEN) return 0;
    first = psnr_get32(d + 4);
    ack = psnr_get32(d + 8);
    sender = psnr_get32(d + 12);
    if ((uint32_t)(ack - ls->peer_ack) <= (uint32_t)(ls->local_next - ls->peer_ack)) ls->peer_ack = ack;
    if (!ls->peer_frame_known || (int32_t)(sender - ls->peer_frame) >= 0) {   /* the newest datagram's lead */
        ls->peer_frame = sender;
        ls->peer_frame_known = 1;
        ls->peer_lead_q = (int16_t)psnr_get16(d + 16);
    }
    off = RB_HEADER_LEN;
    for (i = 0; i < nf; i++, off += sz) {
        uint32_t f = first + (uint32_t)i;
        unsigned slot = f % RING;
        any = 1;
        if ((uint32_t)(f - ls->base) >= RING || ls->rhave[slot]) continue;   /* confirmed already, known, or too far ahead */
        memcpy(ls->rring[slot], d + off, sz);
        ls->rhave[slot] = 1;
        if ((int32_t)(f - ls->frame) < 0 || (f == ls->frame && ls->played)) {   /* played with a guess: was it right? */
            if (memcmp(ls->rring[slot], ls->pring[slot], sz) != 0 && (!ls->rb_pending || (int32_t)(f - ls->rb_from) < 0)) {
                ls->rb_from = f;
                ls->rb_pending = 1;
            }
        }
    }
    while ((uint32_t)(ls->remote_next - ls->base) < RING && ls->rhave[ls->remote_next % RING]) ls->remote_next++;
    if (ls->remote_next != old_next) memcpy(ls->rlast, ls->rring[(ls->remote_next - 1u) % RING], sz);
    for (i = 0; i < nh; i++, off += HASH_LEN) remote_hash(ls, psnr_get32(d + off), psnr_get64(d + off + 4));
    if (any) ls->need_send = 1;
    return 1;
}

/* ---- I/O ------------------------------------------------------------------------------------------------------- */

static void gone(psnr_lockstep* ls, int type, int pair_error)
{
    ls->peer_gone = 1;
    if (ls->left_sent) return;
    ls->left_sent = 1;
    emit(ls, type, ls->frame, 0, 0, 0, pair_error);
}

static void send_input(psnr_lockstep* ls)
{
    size_t n;
    int r;
    if (ls->peer_gone) return;
    n = ls->rb ? rb_build(ls, ls->tx) : core_build(ls, ls->tx);
    ls->t_send = now_ms();
    ls->need_send = 0;
    r = psnr_pair_send(ls->pair, ls->tx, n);
    if (r < 0) gone(ls, PSNR_LS_EVENT_PEER_LEFT, psnr_pair_error(ls->pair));
}

/* Reads what the peer sent (waiting up to timeout_ms for the first datagram) and runs the resend timer. */
static void pump(psnr_lockstep* ls, int timeout_ms)
{
    int reads = 0;
    if (ls->peer_gone) return;
    for (;;) {
        int n = psnr_pair_recv(ls->pair, ls->rx, sizeof(ls->rx), timeout_ms);
        int kind;
        if (n < 0) { gone(ls, PSNR_LS_EVENT_PEER_LEFT, psnr_pair_error(ls->pair)); return; }
        if (n == 0) break;
        kind = ls->rb ? rb_parse(ls, ls->rx, (size_t)n) : core_parse(ls, ls->rx, (size_t)n);
        if (kind == 2) { gone(ls, PSNR_LS_EVENT_PEER_LEFT, PSNR_PAIR_E_NONE); return; }
        if (kind == 3) {   /* the peer runs delay mode: tell it goodbye now rather than let it time out */
            static const uint8_t bye = T_BYE;
            int i;
            for (i = 0; i < BYE_COPIES; i++) psnr_pair_send(ls->pair, &bye, 1);
            gone(ls, PSNR_LS_EVENT_PEER_LEFT, PSNR_PAIR_E_INCOMPATIBLE);
            return;
        }
        timeout_ms = 0;
        if (++reads >= MAX_READS) break;
    }
    if ((ls->need_send || ls->peer_ack != ls->local_next) && now_ms() - ls->t_send >= RESEND_MS) send_input(ls);
}

int psnr_lockstep_open(psnr_pair* pair, const psnr_lockstep_config* cfg, const psnr_lockstep_callbacks* cb, psnr_lockstep** out)
{
    psnr_lockstep* ls;
    int delay;
    if (out) *out = NULL;
    if (!pair || !cfg || !out) return PSNR_LS_E_ARG;
    if ((cfg->mode != PSNR_LOCKSTEP_DELAY && cfg->mode != PSNR_LOCKSTEP_ROLLBACK) || cfg->input_size < 1 || cfg->input_size > PSNR_LS_MAX_INPUT ||
        cfg->delay < 0 || cfg->delay > PSNR_LS_MAX_DELAY || cfg->hash_every < 0 || cfg->wait_timeout_ms < 0) return PSNR_LS_E_ARG;
    if (cfg->mode == PSNR_LOCKSTEP_ROLLBACK && (!cb || !cb->save_state || !cb->load_state || !cb->advance_frame)) return PSNR_LS_E_ARG;
    if (psnr_pair_state(pair) != PSNR_PAIR_READY) return PSNR_LS_E_PAIR;
    ls = (psnr_lockstep*)calloc(1, sizeof(*ls));
    if (!ls) return PSNR_LS_E_MEMORY;
    ls->pair = pair;
    ls->cfg = *cfg;
    if (ls->cfg.hash_every == 0) ls->cfg.hash_every = DEFAULT_HASH_EVERY;
    if (ls->cfg.wait_timeout_ms == 0) ls->cfg.wait_timeout_ms = DEFAULT_WAIT_TIMEOUT_MS;
    if (cb) ls->cb = *cb;
    ls->host = psnr_pair_is_host(pair) != 0;
    ls->rb = cfg->mode == PSNR_LOCKSTEP_ROLLBACK;
    ls->window = PSNR_LS_DEFAULT_WINDOW;
    delay = cfg->delay;
    if (delay == 0) {
        /* Measure the round trip with one burst of pings, taking in what the peer sends meanwhile (frames wait in the ring). A
         * burst the pair refuses (one ran in the last few seconds) leaves the samples since that one. */
        uint64_t end = now_ms() + AUTO_RTT_WAIT_MS;
        int got[PSNR_PAIR_RTT_SAMPLES], n;
        psnr_pair_measure_rtt(pair, AUTO_PINGS, AUTO_SPACING_MS);
        while (core_rtt_wait(ls, psnr_pair_rtt_samples(pair, NULL, 0)) && now_ms() < end && !ls->peer_gone) pump(ls, SLICE_MS);
        if (ls->peer_gone) { free(ls); return PSNR_LS_E_PAIR; }
        n = psnr_pair_rtt_samples(pair, got, PSNR_PAIR_RTT_SAMPLES);
        if (n > PSNR_PAIR_RTT_SAMPLES) n = PSNR_PAIR_RTT_SAMPLES;
        delay = auto_delay(ls, got, n, psnr_pair_rtt_ms(pair));   /* the burst does not clear the pair's last round trip */
    }
    core_begin(ls, delay);
    send_input(ls);
    *out = ls;
    return PSNR_LS_OK;
}

psnr_lockstep* psnr_lockstep_start(psnr_pair* pair, const psnr_lockstep_config* cfg, const psnr_lockstep_callbacks* cb)
{
    psnr_lockstep* ls = NULL;
    return psnr_lockstep_open(pair, cfg, cb, &ls) == PSNR_LS_OK ? ls : NULL;
}

int psnr_lockstep_add_local_input(psnr_lockstep* ls, const void* input)
{
    int r;
    if (!ls || !input) return PSNR_LS_E_ARG;
    r = core_add_local(ls, input);
    if (r == PSNR_LS_OK) send_input(ls);
    return r;
}

/* frame_inputs in rollback mode: the same waiting and timeouts as delay mode, but it waits only when the window is full. */
static int rb_frame_inputs_io(psnr_lockstep* ls, void* out_p1, void* out_p2, int timeout_ms)
{
    uint64_t end = now_ms() + (timeout_ms > 0 ? (uint64_t)timeout_ms : 0);
    pump(ls, 0);
    for (;;) {
        uint64_t t;
        int r, waited, slice;
        /* once the peer is gone, only frames whose input arrived still play */
        if (ls->peer_gone && (int32_t)(ls->frame - ls->remote_next) >= 0 && (int32_t)(ls->local_next - ls->frame) > 0)
            return PSNR_LS_E_PEER_GONE;
        r = rb_frame_inputs(ls, out_p1, out_p2);
        if (r == PSNR_LS_OK) {
            if (ls->waiting) emit(ls, PSNR_LS_EVENT_RESUMED, ls->frame, 0, 0, (int)(now_ms() - ls->t_wait), 0);
            ls->waiting = 0;
            ls->wait_event = 0;
            return PSNR_LS_OK;
        }
        if (r < 0) return r;
        if (ls->peer_gone) return PSNR_LS_E_PEER_GONE;
        t = now_ms();
        if (!ls->waiting) {
            ls->waiting = 1;
            ls->wait_event = 0;
            ls->t_wait = t;
            ls->stalls++;
            emit_frames(ls, PSNR_LS_EVENT_STALLED, ls->frame, 0, 0, 0, 0, (int)(ls->frame - ls->base));
        }
        waited = (int)(t - ls->t_wait);
        if (waited >= WAITING_EVENT_MS && !ls->wait_event) {
            ls->wait_event = 1;
            emit(ls, PSNR_LS_EVENT_WAITING, ls->frame, 0, 0, waited, 0);
        }
        if (waited >= ls->cfg.wait_timeout_ms) {
            emit(ls, PSNR_LS_EVENT_PEER_TIMEOUT, ls->frame, 0, 0, waited, 0);
            ls->peer_gone = 1;
            ls->left_sent = 1;
            return PSNR_LS_E_PEER_GONE;
        }
        if (t >= end) return PSNR_LS_WAITING;
        slice = (int)(end - t);
        if (slice > SLICE_MS) slice = SLICE_MS;
        if (slice > ls->cfg.wait_timeout_ms - waited) slice = ls->cfg.wait_timeout_ms - waited;
        pump(ls, slice);
    }
}

int psnr_lockstep_frame_inputs(psnr_lockstep* ls, void* out_p1, void* out_p2, int timeout_ms)
{
    uint64_t end;
    if (!ls || !out_p1 || !out_p2) return PSNR_LS_E_ARG;
    if (ls->rb) return rb_frame_inputs_io(ls, out_p1, out_p2, timeout_ms);
    end = now_ms() + (timeout_ms > 0 ? (uint64_t)timeout_ms : 0);
    pump(ls, 0);
    for (;;) {
        uint64_t t;
        int r = core_frame_inputs(ls, out_p1, out_p2), waited, slice;
        if (r == PSNR_LS_OK) {   /* known input wins over a goodbye: the peer's last frames still play */
            if (ls->waiting && ls->wait_event) emit(ls, PSNR_LS_EVENT_RESUMED, ls->frame, 0, 0, (int)(now_ms() - ls->t_wait), 0);
            ls->waiting = 0;
            ls->wait_event = 0;
            return PSNR_LS_OK;
        }
        if (r < 0) return r;
        if (ls->peer_gone) return PSNR_LS_E_PEER_GONE;
        t = now_ms();
        if (!ls->waiting) { ls->waiting = 1; ls->wait_event = 0; ls->t_wait = t; }
        waited = (int)(t - ls->t_wait);
        if (waited >= WAITING_EVENT_MS && !ls->wait_event) {
            ls->wait_event = 1;
            emit(ls, PSNR_LS_EVENT_WAITING, ls->frame, 0, 0, waited, 0);
        }
        if (waited >= ls->cfg.wait_timeout_ms) {
            emit(ls, PSNR_LS_EVENT_PEER_TIMEOUT, ls->frame, 0, 0, waited, 0);
            ls->peer_gone = 1;
            ls->left_sent = 1;   /* one terminal event only */
            return PSNR_LS_E_PEER_GONE;
        }
        if (t >= end) return PSNR_LS_WAITING;
        slice = (int)(end - t);
        if (slice > SLICE_MS) slice = SLICE_MS;
        if (slice > ls->cfg.wait_timeout_ms - waited) slice = ls->cfg.wait_timeout_ms - waited;
        pump(ls, slice);
    }
}

int psnr_lockstep_service(psnr_lockstep* ls, int timeout_ms)
{
    if (!ls) return PSNR_LS_E_ARG;
    pump(ls, timeout_ms > 0 ? timeout_ms : 0);
    return ls->peer_gone ? PSNR_LS_E_PEER_GONE : PSNR_LS_OK;
}

int psnr_lockstep_wants_hash(const psnr_lockstep* ls)
{
    return ls && !ls->rb && is_hash_frame(ls, ls->frame);
}

void psnr_lockstep_end_frame(psnr_lockstep* ls, uint64_t state_hash)
{
    if (!ls) return;
    if (ls->rb) rb_end_frame(ls);
    else core_end_frame(ls, state_hash);
}

uint32_t psnr_lockstep_frame(const psnr_lockstep* ls) { return ls ? ls->frame : 0; }
int psnr_lockstep_delay(const psnr_lockstep* ls) { return ls ? ls->delay : 0; }

int psnr_lockstep_delay_samples(const psnr_lockstep* ls, int* out, int max)
{
    int i;
    if (!ls) return 0;
    for (i = 0; out && i < max && i < ls->auto_n; i++) out[i] = ls->auto_rtt[i];
    return ls->auto_n;
}

int psnr_lockstep_status(const psnr_lockstep* ls, psnr_lockstep_status_t* out)
{
    if (!ls || !out) return PSNR_LS_E_ARG;
    memset(out, 0, sizeof(*out));
    out->frame = ls->frame;
    out->delay = ls->delay;
    out->rtt_ms = psnr_pair_rtt_ms(ls->pair);
    out->path = psnr_pair_path(ls->pair);
    out->waiting_ms = ls->waiting ? (int)(now_ms() - ls->t_wait) : 0;
    out->desync_frame = ls->desync_frame;
    out->peer_gone = ls->peer_gone;
    out->hashes_compared = ls->compared;
    {
        int s[PSNR_PAIR_RTT_SAMPLES];
        out->delay_samples = rtt_spread(ls->auto_rtt, ls->auto_n, s, &out->delay_rtt_ms, &out->delay_jitter_ms);
    }
    return PSNR_LS_OK;
}

int psnr_lockstep_set_window(psnr_lockstep* ls, int frames)
{
    if (!ls || !ls->rb || frames < 1 || frames > PSNR_LS_MAX_WINDOW) return PSNR_LS_E_ARG;
    ls->window = frames;
    return PSNR_LS_OK;
}

int psnr_lockstep_predicted(const psnr_lockstep* ls)
{
    return ls && ls->rb && ls->predicted;
}

int psnr_lockstep_rollback_stats(const psnr_lockstep* ls, psnr_lockstep_rollback_stats_t* out)
{
    if (!ls || !out || !ls->rb) return PSNR_LS_E_ARG;
    memset(out, 0, sizeof(*out));
    out->confirmed_frame = ls->base;
    out->frames_ahead = (int)(ls->frame - ls->base);
    out->window = ls->window;
    out->frame_advantage = rb_advantage_q(ls) / 4;
    out->idle_hint = ls->idle_hint;
    out->rollbacks = ls->rollbacks;
    out->frames_resimulated = ls->resimulated;
    out->max_rollback = ls->max_rollback;
    out->predicted_frames = ls->predicted_frames;
    out->stalls = ls->stalls;
    out->snapshots = ls->nsnaps;
    return PSNR_LS_OK;
}

void psnr_lockstep_close(psnr_lockstep* ls)
{
    int i;
    if (!ls) return;
    if (!ls->peer_gone && psnr_pair_state(ls->pair) == PSNR_PAIR_READY) {
        static const uint8_t bye = T_BYE;
        for (i = 0; i < BYE_COPIES; i++) psnr_pair_send(ls->pair, &bye, 1);
    }
    for (i = 0; i < SNAPS; i++) rb_release(ls, &ls->snaps[i]);
    free(ls);
}
