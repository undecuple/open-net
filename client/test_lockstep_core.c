/* The lockstep kit's pure core, no network: the input ring and delay, acks and resend selection, the hash schedule and
 * comparison, parsing, and the RTT-to-delay table. It includes psnr_lockstep.c to reach the core's static functions, and links
 * psnr.c, psnr_peer.c and psnr_pair.c for the symbols the I/O layer names (nothing here opens a socket). Run by server/client_lockstep_test.go. */
#include "psnr_lockstep.c"

#include <limits.h>
#include <stdio.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define SIZE 3
#define FRAMES 400

static int ev_desync, ev_other;
static uint32_t ev_frame;
static uint64_t ev_local, ev_remote;

static void on_event(void* user, const psnr_lockstep_event* ev)
{
    (void)user;
    if (ev->type == PSNR_LS_EVENT_DESYNC) {
        ev_desync++;
        ev_frame = ev->frame;
        ev_local = ev->local_hash;
        ev_remote = ev->remote_hash;
    } else {
        ev_other++;
    }
}

static psnr_lockstep* make(int host, int delay, int every)
{
    psnr_lockstep* ls = (psnr_lockstep*)calloc(1, sizeof(*ls));
    CHECK(ls);
    psnr_lockstep_config_init(&ls->cfg);
    ls->cfg.input_size = SIZE;
    ls->cfg.hash_every = every;
    ls->host = host;
    ls->cb.on_event = on_event;
    core_begin(ls, delay);
    return ls;
}

static void input_of(int side, uint32_t frame, uint8_t out[SIZE])
{
    out[0] = (uint8_t)(frame * 3u + (uint32_t)side);
    out[1] = (uint8_t)(frame >> 8);
    out[2] = (uint8_t)(0x40 + side);
}

static uint32_t rng = 12345;
static int chance(int percent)
{
    rng = rng * 1103515245u + 12345u;
    return (int)((rng >> 16) % 100u) < percent;
}

/* One datagram from a to b, lost with `loss` percent. Returns the datagram's length. */
static size_t deliver(psnr_lockstep* a, psnr_lockstep* b, int loss)
{
    uint8_t buf[RX_CAP];
    size_t n = core_build(a, buf);
    a->need_send = 0;
    if (!chance(loss)) CHECK(core_parse(b, buf, n) == 1);
    return n;
}

static int one_rtt(int rtt, int rate) { return psnr_lockstep_delay_for_samples(&rtt, 1, rate); }

static void tables(void)
{
    /* The automatic delay: ceil((p90 / 2 + margin) / frame time), margin = max(10 ms, 2 x jitter), jitter = p90 - fastest, no
     * extra frame; clamped to 1..PSNR_LS_MAX_DELAY; 3 when nothing was measured. One sample has no jitter. */
    CHECK(one_rtt(20, 60) == 2 && one_rtt(40, 60) == 2 && one_rtt(60, 60) == 3);
    CHECK(one_rtt(85, 60) == 4 && one_rtt(120, 60) == 5 && one_rtt(200, 60) == 7);
    CHECK(one_rtt(0, 60) == 1 && one_rtt(5000, 60) == PSNR_LS_MAX_DELAY);
    CHECK(one_rtt(85, 30) == 2 && one_rtt(85, 0) == 4);                  /* a 30 Hz game; 0 means 60 */
    CHECK(psnr_lockstep_delay_for_samples(NULL, 0, 60) == 3);
    {
        int none[3] = { -1, -1, -1 };
        CHECK(psnr_lockstep_delay_for_samples(none, 3, 60) == 3);         /* unknown */
    }
    CHECK(psnr_lockstep_delay_for_rtt(-1) == 3 && psnr_lockstep_delay_for_rtt(85) == 4 && psnr_lockstep_delay_for_rtt(120) == 5);
    {
        int calm[10] = { 60, 61, 60, 62, 60, 61, 60, 62, 61, 60 };      /* p90 62, jitter 2: margin 10 */
        int jittery[10] = { 60, 62, 61, 95, 63, 60, 64, 61, 90, 62 };   /* p90 90, jitter 30: margin 60 */
        int one_late[10] = { 30, 30, 30, 30, 30, 30, 30, 30, 30, 400 }; /* one late answer of ten is past p90 */
        int rev[10];
        int i;
        CHECK(psnr_lockstep_delay_for_samples(calm, 10, 60) == 3);
        CHECK(psnr_lockstep_delay_for_samples(jittery, 10, 60) == 7);
        for (i = 0; i < 10; i++) rev[i] = jittery[9 - i];
        CHECK(psnr_lockstep_delay_for_samples(rev, 10, 60) == 7);       /* the order does not matter */
        CHECK(psnr_lockstep_delay_for_samples(one_late, 10, 60) == 2);
        {
            int huge[2] = { 0, INT_MAX };   /* the margin, twice the jitter, does not overflow */
            CHECK(psnr_lockstep_delay_for_samples(huge, 2, 60) == PSNR_LS_MAX_DELAY);
            CHECK(psnr_lockstep_delay_for_samples(huge, 2, INT_MAX) == PSNR_LS_MAX_DELAY);
        }
    }
    {
        psnr_lockstep_config c;
        psnr_lockstep_config_init(&c);
        CHECK(c.hash_every == 30 && c.wait_timeout_ms == 10000 && c.delay == 0 && c.mode == PSNR_LOCKSTEP_DELAY && c.frame_rate == 0);
    }
    {   /* rollback mode without its callbacks is refused before the pair is looked at (test_rollback_core.c covers the mode) */
        psnr_lockstep_config c;
        psnr_lockstep* out = (psnr_lockstep*)&c;
        psnr_lockstep_config_init(&c);
        c.input_size = 4;
        c.mode = PSNR_LOCKSTEP_ROLLBACK;
        CHECK(psnr_lockstep_open((psnr_pair*)&c, &c, NULL, &out) == PSNR_LS_E_ARG && out == NULL);
        CHECK(psnr_lockstep_start((psnr_pair*)&c, &c, NULL) == NULL);
        CHECK(psnr_lockstep_open(NULL, &c, NULL, &out) == PSNR_LS_E_ARG);
    }
    printf("tables: ok\n");
}

static void hash_schedule(void)
{
    psnr_lockstep* a = make(1, 2, 30);
    psnr_lockstep* b = make(1, 2, 1);
    CHECK(!is_hash_frame(a, 0) && is_hash_frame(a, 30) && !is_hash_frame(a, 31) && is_hash_frame(a, 300) && is_hash_frame(a, 60));
    CHECK(!is_hash_frame(b, 0) && is_hash_frame(b, 1) && is_hash_frame(b, 12345));
    a->frame = 29;
    CHECK(!psnr_lockstep_wants_hash(a));
    a->frame = 30;
    CHECK(psnr_lockstep_wants_hash(a) && !psnr_lockstep_wants_hash(NULL));
    CHECK(max_frames_per_datagram(a) == 32);
    a->cfg.input_size = 64;
    CHECK(max_frames_per_datagram(a) == 16);
    free(a); free(b);
    printf("hash schedule: ok\n");
}

/* Two cores, different delays, a lossy link in both directions: both see the same inputs for every frame. */
static void exchange(int loss, int delay_a, int delay_b)
{
    psnr_lockstep* s[2];
    uint8_t seen[2][FRAMES][2][SIZE];   /* [side][frame][player] */
    int played[2] = { 0, 0 }, tick, side, f;
    int maxlen = 0;
    s[0] = make(1, delay_a, 10);
    s[1] = make(0, delay_b, 10);
    for (tick = 0; tick < 20000 && (played[0] < FRAMES || played[1] < FRAMES); tick++) {
        for (side = 0; side < 2; side++) {
            psnr_lockstep* me = s[side];
            uint8_t in[SIZE], p1[SIZE], p2[SIZE];
            int r;
            if (me->frame >= FRAMES) continue;
            input_of(side, me->frame, in);
            r = core_add_local(me, in);
            CHECK(r == PSNR_LS_OK || r == PSNR_LS_E_ORDER);
            r = core_frame_inputs(me, p1, p2);
            CHECK(r == PSNR_LS_OK || r == PSNR_LS_WAITING);
            if (r == PSNR_LS_OK) {
                uint8_t* want = seen[side][me->frame][0];
                memcpy(want, p1, SIZE);
                memcpy(seen[side][me->frame][1], p2, SIZE);
                CHECK(core_end_frame(me, is_hash_frame(me, me->frame) ? 77u : 0u) == 1);
                played[side]++;
            }
        }
        for (side = 0; side < 2; side++) {
            size_t n = deliver(s[side], s[1 - side], loss);
            if ((int)n > maxlen) maxlen = (int)n;
        }
    }
    CHECK(played[0] == FRAMES && played[1] == FRAMES);
    for (f = 0; f < FRAMES; f++) {
        uint8_t z[SIZE] = { 0, 0, 0 }, e1[SIZE], e2[SIZE];
        if (f < delay_a) memcpy(e1, z, SIZE); else input_of(0, (uint32_t)(f - delay_a), e1);   /* host's input of frame f */
        if (f < delay_b) memcpy(e2, z, SIZE); else input_of(1, (uint32_t)(f - delay_b), e2);
        for (side = 0; side < 2; side++) {
            CHECK(memcmp(seen[side][f][0], e1, SIZE) == 0);
            CHECK(memcmp(seen[side][f][1], e2, SIZE) == 0);
        }
    }
    CHECK(s[0]->desync_frame == 0 && s[1]->desync_frame == 0 && ev_desync == 0);
    CHECK(s[0]->compared > 30 && s[1]->compared > 30);   /* a hash every 10 frames of 400, even with loss */
    CHECK(maxlen <= MAX_PAYLOAD);
    free(s[0]); free(s[1]);
    printf("exchange: delays %d/%d, %d%% loss: ok\n", delay_a, delay_b, loss);
}

/* Which frames go in a datagram: everything above the peer's ack, oldest first; acks move the window; junk acks do not. */
static void acks_and_resend(void)
{
    psnr_lockstep* a = make(1, 3, 30);
    psnr_lockstep* b = make(0, 3, 30);
    uint8_t buf[RX_CAP], in[SIZE];
    size_t n;
    /* Fresh: the 3 neutral frames 0..2 are pending. */
    n = core_build(a, buf);
    CHECK(buf[0] == T_INPUT && buf[1] == 3 && buf[2] == 0 && buf[3] == SIZE && psnr_get32(buf + 4) == 0 && psnr_get32(buf + 8) == 0);
    CHECK(n == HEADER_LEN + 3 * SIZE);
    input_of(0, 0, in);
    CHECK(core_add_local(a, in) == PSNR_LS_OK && a->local_next == 4);
    CHECK(core_add_local(a, in) == PSNR_LS_E_ORDER && a->local_next == 4);   /* once per frame */
    n = core_build(a, buf);
    CHECK(buf[1] == 4 && n == HEADER_LEN + 4 * SIZE && memcmp(buf + HEADER_LEN + 3 * SIZE, in, SIZE) == 0);
    /* b receives it: its ack says frames 0..3 arrived; it learns the frames and stays at frame 0 */
    CHECK(core_parse(b, buf, n) == 1 && b->remote_next == 4 && b->rhave[3] == 1);
    n = core_build(b, buf);
    CHECK(psnr_get32(buf + 8) == 4 && buf[1] == 3);   /* b's own 3 neutral frames are still unacknowledged by a */
    /* a gets b's ack for 0..3: the window starts at 3 of a's... a's next datagram carries only frame 3 */
    CHECK(core_parse(a, buf, n) == 1 && a->peer_ack == 4 && a->remote_next == 3);
    n = core_build(a, buf);
    CHECK(buf[1] == 0 && psnr_get32(buf + 4) == 4 && psnr_get32(buf + 8) == 3 && n == HEADER_LEN);   /* nothing to resend, ack only */
    /* an ack past what was sent, or one that goes back, is ignored */
    {
        uint8_t junk[HEADER_LEN];
        memset(junk, 0, sizeof(junk));
        junk[0] = T_INPUT; junk[3] = SIZE;
        psnr_put32(junk + 8, 9999);
        CHECK(core_parse(a, junk, sizeof(junk)) == 1 && a->peer_ack == 4);
        psnr_put32(junk + 8, 1);
        CHECK(core_parse(a, junk, sizeof(junk)) == 1 && a->peer_ack == 4);
    }
    /* a lost datagram: frame 4 added, datagram dropped, frame 5 added: the next datagram holds 4 and 5 */
    a->frame = 1; a->local_next = 4;   /* pretend frames advanced: next add is for frame 4 */
    input_of(0, 1, in);
    CHECK(core_add_local(a, in) == PSNR_LS_OK);
    core_build(a, buf);                 /* lost */
    a->frame = 2;
    input_of(0, 2, in);
    CHECK(core_add_local(a, in) == PSNR_LS_OK);
    n = core_build(a, buf);
    CHECK(buf[1] == 2 && psnr_get32(buf + 4) == 4);   /* frames 4 and 5, from the first one the peer lacks */
    /* the window is bounded: a peer that never acks fills the ring */
    a->frame = a->local_next - 3;   /* so the next add is the one for local_next */
    while (core_add_local(a, in) == PSNR_LS_OK) a->frame++;
    CHECK(core_add_local(a, in) == PSNR_LS_E_FULL && a->local_next - a->peer_ack == RING);
    CHECK(core_build(a, buf) == HEADER_LEN + 32 * SIZE && buf[1] == 32);   /* but a datagram stays at the 32 frame limit */
    free(a); free(b);
    printf("acks and resend: ok\n");
}

static void parsing(void)
{
    psnr_lockstep* a = make(1, 1, 30);
    uint8_t buf[RX_CAP], in[SIZE];
    size_t n;
    input_of(1, 0, in);
    n = core_build(a, buf);
    CHECK(core_parse(a, buf, n) == 1);
    CHECK(core_parse(a, buf, n - 1) == 0 && core_parse(a, buf, n + 1) == 0 && core_parse(a, buf, 0) == 0 && core_parse(a, buf, 5) == 0);
    buf[3] = SIZE + 1;
    CHECK(core_parse(a, buf, n) == 0);   /* a different input_size */
    buf[3] = SIZE; buf[1] = 33;
    CHECK(core_parse(a, buf, n) == 0);
    buf[0] = 9;
    CHECK(core_parse(a, buf, n) == 0);
    buf[0] = T_BYE;
    CHECK(core_parse(a, buf, 1) == 2 && core_parse(a, buf, 2) == 0);
    /* frames outside the window are dropped without a write */
    {
        uint8_t d[HEADER_LEN + SIZE];
        memset(d, 0, sizeof(d));
        d[0] = T_INPUT; d[1] = 1; d[3] = SIZE;
        psnr_put32(d + 4, RING + 5);   /* too far ahead */
        CHECK(core_parse(a, d, sizeof(d)) == 1 && a->remote_next == 1 && a->rhave[(RING + 5) % RING] == 0);
        psnr_put32(d + 4, RING - 1);   /* the last slot of the window: kept, but not contiguous */
        CHECK(core_parse(a, d, sizeof(d)) == 1 && a->remote_next == 1 && a->rhave[RING - 1] == 1);
    }
    free(a);
    printf("parsing: ok\n");
}

/* Hash comparison in either arrival order, one DESYNC, the first mismatch kept, a repeated report ignored. */
static void hashes(void)
{
    psnr_lockstep* a = make(1, 1, 10);
    ev_desync = 0;
    /* remote first, then local */
    remote_hash(a, 10, 111);
    remote_hash(a, 10, 111);   /* repeated in every datagram: compared once */
    a->frame = 10; a->rhave[10 % RING] = 1; a->local_next = 11;
    CHECK(core_end_frame(a, 111) == 1 && a->compared == 1 && a->desync_frame == 0);
    /* local first, then remote, equal */
    a->frame = 20; a->rhave[20 % RING] = 1; a->local_next = 21;
    CHECK(core_end_frame(a, 222) == 1 && a->compared == 1);
    remote_hash(a, 20, 222);
    CHECK(a->compared == 2 && a->desync_frame == 0 && ev_desync == 0);
    /* a mismatch at frame 30 raises DESYNC once; a later one does not replace it */
    a->frame = 30; a->rhave[30 % RING] = 1; a->local_next = 31;
    CHECK(core_end_frame(a, 333) == 1);
    remote_hash(a, 30, 999);
    CHECK(a->desync_frame == 30 && ev_desync == 1 && ev_frame == 30 && ev_local == 333 && ev_remote == 999);
    remote_hash(a, 30, 998);   /* a repeat with another value: slot already holds frame 30 */
    a->frame = 40; a->rhave[40 % RING] = 1; a->local_next = 41;
    CHECK(core_end_frame(a, 1) == 1);
    remote_hash(a, 40, 2);
    CHECK(a->desync_frame == 30 && ev_desync == 1 && a->compared == 4);
    /* frames that are not hash frames are ignored, and a hash older than its slot is dropped */
    remote_hash(a, 41, 5);
    remote_hash(a, 0, 5);
    CHECK(a->compared == 4);
    remote_hash(a, 40 + 10 * HSLOTS, 7);
    remote_hash(a, 40, 8);
    CHECK(a->rh[hash_slot(a, 40)].frame == 40 + 10 * HSLOTS);
    /* the datagram carries the newest two */
    {
        uint8_t buf[RX_CAP];
        size_t n = core_build(a, buf);
        CHECK(buf[2] == 2 && n == HEADER_LEN + (size_t)buf[1] * SIZE + 2 * HASH_LEN);
        CHECK(psnr_get32(buf + n - 2 * HASH_LEN) == 40 && psnr_get32(buf + n - HASH_LEN) == 30);
    }
    free(a);
    printf("hashes: ok\n");
}

int main(void)
{
    tables();
    hash_schedule();
    exchange(0, 2, 2);
    exchange(30, 2, 2);
    exchange(30, 1, 4);   /* the delay is per side */
    exchange(30, 2, 7);   /* the automatic delays for 40 ms on one side and 200 ms on the other (2 and 7 frames) */
    acks_and_resend();
    parsing();
    hashes();
    printf("native lockstep core passed\n");
    return 0;
}
