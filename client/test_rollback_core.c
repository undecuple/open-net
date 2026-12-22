/* SPDX-License-Identifier: MIT (see LICENSE) */
/* The lockstep kit's rollback core, no network: two kits exchange datagrams through a simulated network with latency, jitter
 * and loss, one tick per frame, and play the toy game of test_rollback_game.h. Checks that both sides' confirmed states are
 * equal frame by frame and equal to a reference run from the true inputs, that rollbacks happen and stay within the window,
 * that snapshots are freed, that a planted difference is reported as a desync, that the idle hint lets a fast side wait
 * for a slow one, that a side whose round trip is measured late still starts with its peer, and the rollback API's refusals. It includes psnr_lockstep.c to reach the core's static functions, and
 * links psnr.c, psnr_peer.c and psnr_pair.c for the symbols the I/O layer names (nothing here opens a socket). Run by
 * server/client_rollback_test.go. */
#include "psnr_lockstep.c"
#include "test_rollback_game.h"

#include <stdio.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define MAXF 1200
#define QCAP 8192

typedef struct {
    psnr_lockstep* ls;
    rbg_state g;
    uint32_t seed, diverge_at;
    uint8_t in[RBG_INPUT];
    uint8_t sent[MAXF + 64][RBG_INPUT];   /* this side's input of each frame */
    uint64_t hash[MAXF];                  /* the state hash after each frame, from its newest snapshot */
    int added, played, idle_pending, use_idle, slow_every;
    int live, max_live, loads, advances, idles, stall_ticks, max_ahead;
    uint32_t fail_save_at;
    int fail_load;
    int desync, rollback_events, max_event_frames;
    uint32_t desync_frame;
    uint64_t desync_local, desync_remote;
} side;

static side A, B;

/* ---- the game's callbacks ---- */

static void* cb_save(void* user, uint32_t frame, size_t* size)
{
    side* s = (side*)user;
    rbg_state* copy;
    if (s->fail_save_at && frame == s->fail_save_at) return NULL;
    copy = (rbg_state*)malloc(sizeof(*copy));
    CHECK(copy != NULL);
    *copy = s->g;
    *size = sizeof(*copy);
    CHECK(s->g.frame == frame + 1u);
    if (++s->live > s->max_live) s->max_live = s->live;
    if (frame < MAXF) s->hash[frame] = rbg_hash(&s->g);
    return copy;
}

static int cb_load(void* user, uint32_t frame, const void* state, size_t size)
{
    side* s = (side*)user;
    if (s->fail_load) return -1;
    CHECK(size == sizeof(rbg_state));
    memcpy(&s->g, state, size);
    CHECK(s->g.frame == frame + 1u);
    s->loads++;
    return 0;
}

static void cb_free(void* user, void* state)
{
    side* s = (side*)user;
    CHECK(state != NULL && s->live > 0);
    s->live--;
    free(state);
}

static void cb_advance(void* user, uint32_t frame, const void* p1, const void* p2, int predicted)
{
    side* s = (side*)user;
    (void)predicted;
    CHECK(s->g.frame == frame);
    rbg_step(&s->g, (const uint8_t*)p1, (const uint8_t*)p2, s->diverge_at);
    s->advances++;
}

static void cb_event(void* user, const psnr_lockstep_event* ev)
{
    side* s = (side*)user;
    if (ev->type == PSNR_LS_EVENT_DESYNC) {
        s->desync++;
        s->desync_frame = ev->frame;
        s->desync_local = ev->local_hash;
        s->desync_remote = ev->remote_hash;
    } else if (ev->type == PSNR_LS_EVENT_ROLLBACK) {
        s->rollback_events++;
        if (ev->frames > s->max_event_frames) s->max_event_frames = ev->frames;
    } else {
        CHECK(0);   /* the core raises nothing else */
    }
}

static psnr_lockstep* make(side* s, int host, int delay, int window)
{
    psnr_lockstep* ls = (psnr_lockstep*)calloc(1, sizeof(*ls));
    CHECK(ls != NULL);
    psnr_lockstep_config_init(&ls->cfg);
    ls->cfg.input_size = RBG_INPUT;
    ls->cfg.mode = PSNR_LOCKSTEP_ROLLBACK;
    ls->host = host;
    ls->rb = 1;
    ls->window = window;
    ls->cb.user = s;
    ls->cb.save_state = cb_save;
    ls->cb.load_state = cb_load;
    ls->cb.free_state = cb_free;
    ls->cb.advance_frame = cb_advance;
    ls->cb.on_event = cb_event;
    core_begin(ls, delay);
    return ls;
}

static void side_open(side* s, int host, int delay, int window, uint32_t seed)
{
    memset(s, 0, sizeof(*s));
    s->ls = make(s, host, delay, window);
    rbg_init(&s->g);
    s->seed = seed;
}

/* ---- the simulated network ---- */

typedef struct { int due, to; size_t n; uint8_t d[RX_CAP]; } packet;
static packet q[QCAP];
static int qn, lat_lo, lat_hi, loss_pct, sent_count, lost_count;
static uint32_t net_rng = 99;

static uint32_t net_rand(void)
{
    net_rng = net_rng * 1103515245u + 12345u;
    return net_rng >> 16;
}

static void send_from(side* s, int to, int now)
{
    packet* p;
    size_t n;
    CHECK(qn < QCAP);
    p = &q[qn];
    n = rb_build(s->ls, p->d);
    s->ls->need_send = 0;
    sent_count++;
    if ((int)(net_rand() % 100u) < loss_pct) { lost_count++; return; }
    p->n = n;
    p->to = to;
    p->due = now + lat_lo + (int)(net_rand() % (unsigned)(lat_hi - lat_lo + 1));
    qn++;
}

static void deliver(int now)
{
    int i = 0;
    while (i < qn) {
        if (q[i].due <= now) {
            side* s = q[i].to ? &B : &A;
            CHECK(rb_parse(s->ls, q[i].d, q[i].n) == 1);
            q[i] = q[--qn];
        } else {
            i++;
        }
    }
}

/* One tick of one side: play a frame if it can, then send. */
static void tick(side* s, int to, int now, int frames)
{
    uint8_t p1[RBG_INPUT], p2[RBG_INPUT];
    psnr_lockstep_rollback_stats_t st;
    int r;
    if (s->played < frames && !(s->slow_every && now % s->slow_every == 0)) {
        if (s->idle_pending) {
            s->idle_pending = 0;
            s->idles++;
        } else {
            if (!s->added) {
                uint32_t target = s->ls->frame + (uint32_t)s->ls->delay;
                rbg_next_input(&s->seed, s->in);
                CHECK(core_add_local(s->ls, s->in) == PSNR_LS_OK);
                CHECK(target < MAXF + 64);
                memcpy(s->sent[target], s->in, RBG_INPUT);
                s->added = 1;
            }
            r = rb_frame_inputs(s->ls, p1, p2);
            if (r == PSNR_LS_WAITING) {
                s->stall_ticks++;
                CHECK(s->ls->frame - s->ls->base == (uint32_t)s->ls->window);   /* only a full window stalls */
            } else {
                CHECK(r == PSNR_LS_OK);
                CHECK(s->g.frame == s->ls->frame);
                rbg_step(&s->g, p1, p2, s->diverge_at);
                CHECK(rb_end_frame(s->ls) == 1);
                s->added = 0;
                s->played++;
                CHECK(psnr_lockstep_rollback_stats(s->ls, &st) == PSNR_LS_OK);
                CHECK(st.frames_ahead >= 0 && st.frames_ahead <= st.window);
                if (st.frames_ahead > s->max_ahead) s->max_ahead = st.frames_ahead;
                CHECK(st.snapshots == s->live && s->live <= st.window + 2);
                if (s->use_idle && st.idle_hint) s->idle_pending = 1;
            }
        }
    }
    send_from(s, to, now);
}

/* The reference: the game run once from the true inputs (each side's own, zeros below its delay). */
static void check_reference(uint32_t n, int delay_a, int delay_b)
{
    rbg_state ref;
    uint32_t f;
    static const uint8_t zero[RBG_INPUT] = { 0, 0, 0, 0 };
    rbg_init(&ref);
    for (f = 0; f < n; f++) {
        rbg_step(&ref, f < (uint32_t)delay_a ? zero : A.sent[f], f < (uint32_t)delay_b ? zero : B.sent[f], 0);
        CHECK(A.hash[f] == rbg_hash(&ref));
        CHECK(B.hash[f] == A.hash[f]);
    }
}

typedef struct {
    const char* label;
    int delay_a, delay_b, window, lo, hi, loss, frames;
    int slow_b, idle_a;
    uint32_t diverge_at;
} scen;

static void finish(side* s)
{
    psnr_lockstep* ls = s->ls;
    s->ls = NULL;
    psnr_lockstep_close(ls);   /* no pair: no goodbye; frees the snapshots */
    CHECK(s->live == 0);
}

/* Runs a scenario and returns the confirmed frame count both sides agree on. */
static uint32_t run(const scen* c)
{
    int now = 0, limit = c->frames * 20 + 4000;
    uint32_t n;
    psnr_lockstep_rollback_stats_t sa, sb;
    side_open(&A, 1, c->delay_a, c->window, 0x1234567u);
    side_open(&B, 0, c->delay_b, c->window, 0x7654321u);
    B.diverge_at = c->diverge_at;
    B.slow_every = c->slow_b;
    A.use_idle = c->idle_a;
    qn = 0;
    lat_lo = c->lo;
    lat_hi = c->hi;
    loss_pct = c->loss;
    sent_count = lost_count = 0;
    for (now = 0; now < limit && (A.played < c->frames || B.played < c->frames); now++) {
        deliver(now);
        tick(&A, 1, now, c->frames);
        tick(&B, 0, now, c->frames);
    }
    CHECK(A.played == c->frames && B.played == c->frames);
    CHECK(psnr_lockstep_rollback_stats(A.ls, &sa) == PSNR_LS_OK && psnr_lockstep_rollback_stats(B.ls, &sb) == PSNR_LS_OK);
    n = sa.confirmed_frame < sb.confirmed_frame ? sa.confirmed_frame : sb.confirmed_frame;
    CHECK(n + (uint32_t)c->window >= (uint32_t)c->frames);
    CHECK(sa.max_rollback <= c->window && sb.max_rollback <= c->window);
    CHECK(A.max_event_frames == sa.max_rollback && (int)sa.rollbacks == A.rollback_events);
    CHECK(A.advances == (int)sa.frames_resimulated && A.loads == (int)sa.rollbacks);
    if (!c->diverge_at) {
        check_reference(n, c->delay_a, c->delay_b);
        CHECK(A.desync == 0 && B.desync == 0 && sa.confirmed_frame > 0);
        CHECK(A.ls->compared >= n / 30u - 2u && B.ls->compared >= n / 30u - 2u);
    }
    printf("%s: %d frames, %u confirmed on both, rollbacks %u/%u, frames replayed %u/%u, max %d/%d, predicted %u/%u, "
           "stall ticks %d/%d, idles %d, lost %d of %d\n",
           c->label, c->frames, n, sa.rollbacks, sb.rollbacks, sa.frames_resimulated, sb.frames_resimulated, sa.max_rollback,
           sb.max_rollback, sa.predicted_frames, sb.predicted_frames, A.stall_ticks, B.stall_ticks, A.idles, lost_count, sent_count);
    return n;
}

static void scenarios(void)
{
    scen c;
    memset(&c, 0, sizeof(c));
    /* no latency at all: every input arrives before it is needed */
    c.label = "instant"; c.delay_a = c.delay_b = 1; c.window = 8; c.lo = 0; c.hi = 0; c.frames = 600;
    run(&c);
    CHECK(A.ls->rollbacks == 0 && B.ls->rollbacks == 0 && A.stall_ticks == 0 && B.stall_ticks == 0);
    finish(&A); finish(&B);

    /* 2 to 5 frames of latency each way (30 to 80 ms at 60 Hz), 5% loss, no delay */
    c.label = "jitter+loss"; c.delay_a = c.delay_b = 0; c.lo = 2; c.hi = 5; c.loss = 5; c.frames = 700;
    run(&c);
    CHECK(A.ls->rollbacks > 50 && B.ls->rollbacks > 50 && A.ls->max_rollback >= 3);
    CHECK(A.stall_ticks < 20 && B.stall_ticks < 20);
    finish(&A); finish(&B);

    /* different delays on the two sides */
    c.label = "delays 2/0"; c.delay_a = 2; c.delay_b = 0; c.lo = 1; c.hi = 4; c.loss = 10;
    run(&c);
    CHECK(A.ls->rollbacks > 0 && B.ls->rollbacks > 0);
    finish(&A); finish(&B);

    /* latency longer than the window: stalls, never more than window frames ahead, still the same states */
    c.label = "stalls"; c.delay_a = c.delay_b = 0; c.window = 4; c.lo = 6; c.hi = 9; c.loss = 5; c.frames = 400;
    run(&c);
    CHECK(A.stall_ticks > 50 && B.stall_ticks > 50 && A.max_ahead == 4 && B.max_ahead == 4);
    CHECK(A.ls->max_rollback == 4);
    finish(&A); finish(&B);

    /* the largest window */
    c.label = "window 16"; c.window = PSNR_LS_MAX_WINDOW; c.lo = 8; c.hi = 14; c.loss = 5; c.frames = 500;
    run(&c);
    CHECK(A.max_ahead > 8 && A.max_ahead <= 16 && A.max_live <= 18);
    finish(&A); finish(&B);
}

/* A slower guest (it misses every 8th tick): with the idle hint the host waits for it instead of filling its window. */
static void time_sync(void)
{
    scen c;
    int stalls_without, stalls_with;
    memset(&c, 0, sizeof(c));
    c.label = "slow guest, no idle"; c.window = 6; c.lo = 2; c.hi = 3; c.frames = 800; c.slow_b = 8;
    run(&c);
    stalls_without = A.stall_ticks;
    CHECK(A.ls->rb && rb_advantage_q(A.ls) >= 0);
    finish(&A); finish(&B);
    c.label = "slow guest, idle hint"; c.idle_a = 1;
    run(&c);
    stalls_with = A.stall_ticks;
    CHECK(A.idles >= 50);
    CHECK(stalls_with * 2 < stalls_without);
    {
        psnr_lockstep_rollback_stats_t st;
        CHECK(psnr_lockstep_rollback_stats(A.ls, &st) == PSNR_LS_OK && st.frame_advantage >= -1 && st.frame_advantage <= 2);
    }
    finish(&A); finish(&B);
    printf("time sync: host stall ticks %d without the idle hint, %d with it\n", stalls_without, stalls_with);
}

/* The automatic delay's choice from what the burst measured (ls->rb says which mode). The burst is 16 pings and the delay
 * comes from the last 10 answers, so a peer that opened late (its first answers held back, so late) does not set it; with no
 * answer at all, the pair's round trip from before the burst is used. */
static void auto_choice(psnr_lockstep* ls)
{
    int late[16] = { 120, 50, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30 };
    int ninety[12] = { 0, 0, 30, 30, 30, 30, 30, 30, 30, 35, 35, 130 };   /* the last 10: one outlier among ten */
    int steady[10] = { 85, 85, 85, 85, 85, 85, 85, 85, 85, 85 };
    int few[3] = { 60, 70, 80 };
    CHECK(AUTO_PINGS <= PSNR_PAIR_RTT_SAMPLES && AUTO_WAIT_ANSWERS <= AUTO_PINGS && AUTO_KEEP >= 10 && AUTO_KEEP <= AUTO_WAIT_ANSWERS);
    CHECK((AUTO_PINGS - 1) * AUTO_SPACING_MS <= 1000);   /* the burst is sent within a second of open */
    if (ls->rb) {
        CHECK(auto_delay(ls, late, 16, -1) == 0 && ls->auto_n == AUTO_KEEP && ls->auto_rtt[0] == 30);
        CHECK(auto_delay(ls, NULL, 0, 150) == 3 && ls->auto_n == 1 && ls->auto_rtt[0] == 150);   /* the pair's round trip */
        CHECK(auto_delay(ls, NULL, 0, -1) == 1 && ls->auto_n == 0);
    } else {
        CHECK(auto_delay(ls, late, 16, -1) == psnr_lockstep_delay_for_samples(late + 6, 10, 60));
        CHECK(auto_delay(ls, late, 16, -1) == 2 && ls->auto_n == AUTO_KEEP);
        CHECK(auto_delay(ls, ninety, 12, -1) == 2);   /* the same as with 35 for the 130 */
        CHECK(auto_delay(ls, NULL, 0, 85) == 4 && ls->auto_n == 1);
        CHECK(auto_delay(ls, NULL, 0, -1) == 3 && ls->auto_n == 0);
        CHECK(auto_delay(ls, few, 3, 500) == psnr_lockstep_delay_for_samples(few, 3, 60) && ls->auto_n == 3);
        ls->cfg.frame_rate = 30;   /* the game's frame rate reaches the choice */
        CHECK(auto_delay(ls, steady, 10, -1) == 2);
        ls->cfg.frame_rate = 0;
        CHECK(auto_delay(ls, steady, 10, -1) == 4);
    }
}

/* A late start. The host's pair measures the round trip at once; the guest's first two pings are lost, so its round trip is
 * known only 1.5 s (90 ticks) later. The guest is inside psnr_lockstep_open with delay 0 meanwhile, reading the host's
 * datagrams. If it waited for the round trip, the host would play its window and stall about 85 ticks; it starts when the
 * host's first inputs arrive instead, with the delay for an unknown round trip. Delay mode still waits. */
static void late_start(void)
{
    const int frames = 300, lat = 3, rtt_at = 90;
    int now, opened_at = -1;
    uint32_t n;
    psnr_lockstep_rollback_stats_t sa, sb;
    side_open(&A, 1, 1, 8, 0x1234567u);
    side_open(&B, 0, 0, 8, 0x7654321u);   /* delay 0 leaves the frames as before open: none */
    B.ls->need_send = 0;
    qn = 0;
    lat_lo = lat_hi = lat;
    loss_pct = 0;
    sent_count = lost_count = 0;
    for (now = 0; now < 2000 && (A.played < frames || B.played < frames); now++) {
        deliver(now);
        tick(&A, 1, now, frames);
        if (opened_at < 0) {   /* the guest's open loop: wait, read and acknowledge, as pump does */
            int samples = now >= rtt_at ? AUTO_WAIT_ANSWERS : 0;   /* the burst's answers, all at once here */
            if (core_rtt_wait(B.ls, samples)) {
                if (B.ls->need_send) send_from(&B, 0, now);
                continue;
            }
            {
                int rtt[1] = { 110 };
                core_begin(B.ls, auto_delay(B.ls, rtt, samples ? 1 : 0, -1));
            }
            opened_at = now;
        }
        tick(&B, 0, now, frames);
    }
    CHECK(A.played == frames && B.played == frames);
    CHECK(A.stall_ticks <= 4 && B.stall_ticks <= 4);
    CHECK(opened_at >= 0 && opened_at <= lat + 1);   /* when the host's first datagram arrived */
    CHECK(B.ls->delay == 1);                         /* nothing measured yet: rollback's delay for an unknown round trip */
    CHECK(psnr_lockstep_rollback_stats(A.ls, &sa) == PSNR_LS_OK && psnr_lockstep_rollback_stats(B.ls, &sb) == PSNR_LS_OK);
    n = sa.confirmed_frame < sb.confirmed_frame ? sa.confirmed_frame : sb.confirmed_frame;
    CHECK(n + 8u >= (uint32_t)frames);
    check_reference(n, 1, 1);
    {   /* rollback's automatic delay: the median round trip, no jitter margin (prediction covers late inputs) */
        int calm[3] = { 39, 39, 39 }, mid[5] = { 60, 400, 79, 70, 75 }, slow[2] = { 129, 200 }, none[1] = { -1 };
        int jittery[10] = { 60, 62, 61, 95, 63, 60, 64, 61, 90, 62 };
        CHECK(rollback_delay_for_samples(calm, 3) == 0 && rollback_delay_for_samples(mid, 5) == 1);
        CHECK(rollback_delay_for_samples(slow, 2) == 2 && rollback_delay_for_samples(none, 1) == 1);
        CHECK(rollback_delay_for_samples(jittery, 10) == 1 && psnr_lockstep_delay_for_samples(jittery, 10, 60) == 7);
    }
    B.ls->rb = 0;   /* delay mode: the same arrived inputs do not end the wait */
    CHECK(core_rtt_wait(B.ls, 0) == 1 && core_rtt_wait(B.ls, AUTO_WAIT_ANSWERS - 1) == 1 && core_rtt_wait(B.ls, AUTO_WAIT_ANSWERS) == 0);
    auto_choice(B.ls);
    B.ls->rb = 0;
    auto_choice(B.ls);
    B.ls->rb = 1;
    printf("late start: the guest starts at tick %d (round trips known at %d), stall ticks %d/%d\n", opened_at, rtt_at,
           A.stall_ticks, B.stall_ticks);
    finish(&A); finish(&B);
}

static void desync(void)
{
    scen c;
    memset(&c, 0, sizeof(c));
    c.label = "desync at 300"; c.window = 8; c.lo = 2; c.hi = 5; c.loss = 5; c.frames = 500; c.diverge_at = 300;
    run(&c);
    CHECK(A.desync == 1 && B.desync == 1 && A.desync_frame == 300 && B.desync_frame == 300);
    CHECK(A.desync_local == B.desync_remote && A.desync_remote == B.desync_local && A.desync_local != A.desync_remote);
    CHECK(A.hash[299] == B.hash[299] && A.hash[300] != B.hash[300]);
    CHECK(A.ls->desync_frame == 300);
    finish(&A); finish(&B);
    printf("desync: a difference planted at frame 300 is reported by both sides at frame 300, once\n");
}

static void failures(void)
{
    uint8_t p1[RBG_INPUT], p2[RBG_INPUT], in[RBG_INPUT] = { 1, 2, 3, 4 };
    int f;
    /* save_state failing ends the session */
    side_open(&A, 1, 0, 8, 5);
    A.fail_save_at = 3;
    for (f = 0; f < 3; f++) {
        CHECK(core_add_local(A.ls, in) == PSNR_LS_OK);
        CHECK(rb_frame_inputs(A.ls, p1, p2) == PSNR_LS_OK);
        CHECK(psnr_lockstep_predicted(A.ls));   /* nothing arrived: every peer input is a guess */
        rbg_step(&A.g, p1, p2, 0);
        CHECK(rb_end_frame(A.ls) == 1);
    }
    CHECK(core_add_local(A.ls, in) == PSNR_LS_OK);
    CHECK(rb_frame_inputs(A.ls, p1, p2) == PSNR_LS_OK);
    rbg_step(&A.g, p1, p2, 0);
    CHECK(rb_end_frame(A.ls) == 1);   /* the save of frame 3 fails */
    CHECK(core_add_local(A.ls, in) == PSNR_LS_OK);
    CHECK(rb_frame_inputs(A.ls, p1, p2) == PSNR_LS_E_STATE);
    finish(&A);

    /* load_state failing ends it too, at the first rollback */
    side_open(&A, 1, 0, 8, 5);
    side_open(&B, 0, 0, 8, 6);
    A.fail_load = 1;
    for (f = 0; f < 3; f++) {
        CHECK(core_add_local(A.ls, in) == PSNR_LS_OK);
        CHECK(rb_frame_inputs(A.ls, p1, p2) == PSNR_LS_OK);
        rbg_step(&A.g, p1, p2, 0);
        CHECK(rb_end_frame(A.ls) == 1);
        CHECK(core_add_local(B.ls, in) == PSNR_LS_OK);   /* B's input differs from the guess (zeros) */
        B.ls->frame++;                                   /* only its sending matters here */
    }
    {
        uint8_t d[RX_CAP];
        size_t n = rb_build(B.ls, d);
        CHECK(rb_parse(A.ls, d, n) == 1 && A.ls->rb_pending && A.ls->rb_from == 0);
    }
    CHECK(core_add_local(A.ls, in) == PSNR_LS_OK);
    CHECK(rb_frame_inputs(A.ls, p1, p2) == PSNR_LS_E_STATE);
    finish(&A);
    B.ls->frame = 0;
    finish(&B);

    /* the API's refusals */
    side_open(&A, 1, 0, 8, 5);
    CHECK(psnr_lockstep_set_window(A.ls, 0) == PSNR_LS_E_ARG && psnr_lockstep_set_window(A.ls, PSNR_LS_MAX_WINDOW + 1) == PSNR_LS_E_ARG);
    CHECK(psnr_lockstep_set_window(A.ls, PSNR_LS_MAX_WINDOW) == PSNR_LS_OK && A.ls->window == PSNR_LS_MAX_WINDOW);
    CHECK(psnr_lockstep_set_window(NULL, 4) == PSNR_LS_E_ARG && psnr_lockstep_rollback_stats(A.ls, NULL) == PSNR_LS_E_ARG);
    CHECK(psnr_lockstep_wants_hash(A.ls) == 0);
    A.ls->rb = 0;   /* as if in delay mode */
    {
        psnr_lockstep_rollback_stats_t st;
        CHECK(psnr_lockstep_set_window(A.ls, 4) == PSNR_LS_E_ARG && psnr_lockstep_rollback_stats(A.ls, &st) == PSNR_LS_E_ARG);
        CHECK(psnr_lockstep_predicted(A.ls) == 0);
    }
    A.ls->rb = 1;
    finish(&A);
    {   /* open: rollback needs save, load and advance */
        psnr_lockstep_config c;
        psnr_lockstep_callbacks cb;
        psnr_lockstep* out = NULL;
        psnr_lockstep_config_init(&c);
        c.input_size = 4;
        c.mode = PSNR_LOCKSTEP_ROLLBACK;
        memset(&cb, 0, sizeof(cb));
        cb.save_state = cb_save;
        cb.load_state = cb_load;
        CHECK(psnr_lockstep_open((psnr_pair*)&c, &c, &cb, &out) == PSNR_LS_E_ARG && out == NULL);
        cb.advance_frame = cb_advance;
        CHECK(psnr_lockstep_open(NULL, &c, &cb, &out) == PSNR_LS_E_ARG);
        c.mode = 2;
        CHECK(psnr_lockstep_open((psnr_pair*)&c, &c, &cb, &out) == PSNR_LS_E_ARG);
    }
    printf("failures: a failed save or load ends the session with PSNR_LS_E_STATE; the API refuses bad values\n");
}

/* The two modes do not mix: each ignores, or names, the other's input datagram. */
static void mixed(void)
{
    uint8_t d[RX_CAP], in[RBG_INPUT] = { 9, 9, 9, 9 };
    psnr_lockstep* delay_ls = (psnr_lockstep*)calloc(1, sizeof(*delay_ls));
    size_t n;
    CHECK(delay_ls != NULL);
    psnr_lockstep_config_init(&delay_ls->cfg);
    delay_ls->cfg.input_size = RBG_INPUT;
    core_begin(delay_ls, 2);
    side_open(&A, 1, 0, 8, 5);
    CHECK(core_add_local(A.ls, in) == PSNR_LS_OK);
    n = core_build(delay_ls, d);
    CHECK(rb_parse(A.ls, d, n) == 3);
    n = rb_build(A.ls, d);
    CHECK(n == RB_HEADER_LEN + RBG_INPUT && d[0] == T_RB_INPUT);
    CHECK(core_parse(delay_ls, d, n) == 0 && delay_ls->remote_next == 0);
    d[0] = T_BYE;
    CHECK(rb_parse(A.ls, d, 1) == 2 && rb_parse(A.ls, d, 2) == 0);
    d[0] = T_RB_INPUT;
    CHECK(rb_parse(A.ls, d, n - 1) == 0 && rb_parse(A.ls, d, RB_HEADER_LEN - 1) == 0);
    free(delay_ls);
    finish(&A);
    printf("mixed modes: a rollback kit names a delay-mode datagram, a delay-mode kit ignores a rollback one\n");
}

int main(void)
{
    scenarios();
    time_sync();
    late_start();
    desync();
    failures();
    mixed();
    printf("native rollback core passed\n");
    return 0;
}
