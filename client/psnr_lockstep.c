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
#define AUTO_RTT_WAIT_MS 1500   /* the pair pings once a second */
#define SLICE_MS 20
#define DEFAULT_HASH_EVERY 30
#define DEFAULT_WAIT_TIMEOUT_MS 10000
#define MAX_READS 64            /* datagrams read per poll */
#define BYE_COPIES 3

typedef struct { uint32_t frame; uint64_t hash; int valid, compared; } hslot;

struct psnr_lockstep {
    psnr_pair* pair;
    psnr_lockstep_config cfg;
    psnr_lockstep_callbacks cb;
    int host, delay;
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

int psnr_lockstep_delay_for_rtt(int rtt_ms)
{
    if (rtt_ms < 0) return 2;
    if (rtt_ms < 40) return 1;
    if (rtt_ms < 80) return 2;
    if (rtt_ms < 130) return 3;
    return 4;
}

/* ---- core ------------------------------------------------------------------------------------------------------ */

static void emit(psnr_lockstep* ls, int type, uint32_t frame, uint64_t local, uint64_t remote, int waited, int pair_error)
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
    ls->cb.on_event(ls->cb.user, &ev);
}

/* Sets the delay and the neutral frames below it (the rings start zeroed), and wants a first datagram out. */
static void core_begin(psnr_lockstep* ls, int delay)
{
    ls->delay = delay;
    ls->local_next = (uint32_t)delay;
    ls->need_send = 1;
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
    n = core_build(ls, ls->tx);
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
        kind = core_parse(ls, ls->rx, (size_t)n);
        if (kind == 2) { gone(ls, PSNR_LS_EVENT_PEER_LEFT, PSNR_PAIR_E_NONE); return; }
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
    if (cfg->mode == PSNR_LOCKSTEP_ROLLBACK) return PSNR_LS_E_UNSUPPORTED;
    if (cfg->mode != PSNR_LOCKSTEP_DELAY || cfg->input_size < 1 || cfg->input_size > PSNR_LS_MAX_INPUT ||
        cfg->delay < 0 || cfg->delay > PSNR_LS_MAX_DELAY || cfg->hash_every < 0 || cfg->wait_timeout_ms < 0) return PSNR_LS_E_ARG;
    if (psnr_pair_state(pair) != PSNR_PAIR_READY) return PSNR_LS_E_PAIR;
    ls = (psnr_lockstep*)calloc(1, sizeof(*ls));
    if (!ls) return PSNR_LS_E_MEMORY;
    ls->pair = pair;
    ls->cfg = *cfg;
    if (ls->cfg.hash_every == 0) ls->cfg.hash_every = DEFAULT_HASH_EVERY;
    if (ls->cfg.wait_timeout_ms == 0) ls->cfg.wait_timeout_ms = DEFAULT_WAIT_TIMEOUT_MS;
    if (cb) ls->cb = *cb;
    ls->host = psnr_pair_is_host(pair) != 0;
    delay = cfg->delay;
    if (delay == 0) {
        /* Wait for the first round trip, taking in what the peer sends meanwhile (frames wait in the ring). */
        uint64_t end = now_ms() + AUTO_RTT_WAIT_MS;
        while (psnr_pair_rtt_ms(pair) < 0 && now_ms() < end && !ls->peer_gone) pump(ls, SLICE_MS);
        if (ls->peer_gone) { free(ls); return PSNR_LS_E_PAIR; }
        delay = psnr_lockstep_delay_for_rtt(psnr_pair_rtt_ms(pair));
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

int psnr_lockstep_frame_inputs(psnr_lockstep* ls, void* out_p1, void* out_p2, int timeout_ms)
{
    uint64_t end;
    if (!ls || !out_p1 || !out_p2) return PSNR_LS_E_ARG;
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
    return ls && is_hash_frame(ls, ls->frame);
}

void psnr_lockstep_end_frame(psnr_lockstep* ls, uint64_t state_hash)
{
    if (ls) core_end_frame(ls, state_hash);
}

uint32_t psnr_lockstep_frame(const psnr_lockstep* ls) { return ls ? ls->frame : 0; }
int psnr_lockstep_delay(const psnr_lockstep* ls) { return ls ? ls->delay : 0; }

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
    free(ls);
}
