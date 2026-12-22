/* Path changes of the pair kit after READY, and lockstep play across them, against a real in-process server
 * (server/client_kit_paths_test.go). POSIX only: each player runs on its own thread, and test_path_shim.h cuts the direct path
 * between them per direction (link with -Wl,--wrap=sendto -Wl,--wrap=recvfrom). Usage: test_pair_paths PORT [SCENARIO]
 *
 *   both      READY on direct, then every direct datagram is dropped, both ways, for 6.5 s. Both sides move to the relay
 *             within FAILOVER_LIMIT_MS, datagrams keep flowing both ways, and both are back on direct within RETURN_LIMIT_MS
 *             of the path opening again.
 *   oneway    The same with only the host's direct datagrams dropped: the guest's still arrive, but nothing the host sends
 *             directly does, so both sides must move to the relay.
 *   start     The host's direct datagrams are dropped from the start (fallback_ms 1000). The guest's direct hellos reach the
 *             host, nothing direct comes back. Neither side may report the direct path while it works one way only; once it
 *             opens both ways, both move to it within RETURN_LIMIT_MS.
 *   lockstep  Two lockstep kits on pairs that are READY on direct. From the host's frame 150 the direct path is cut for good.
 *             Play resumes over the relay and both reach frame 600 with identical inputs and no PEER_TIMEOUT.
 *   firstping Each side's first ping is lost, then (a new pair) each side's first pong: both sides still measure the round
 *             trip within FIRST_RTT_LIMIT_MS of READY, from the pings the kit sends 100, 300 and 700 ms after READY, not a
 *             second later. Then two delay-mode lockstep kits with an automatic delay, each side's first ping lost: both
 *             open within AUTO_OPEN_LIMIT_MS with a delay from the last 10 round trips of the measuring burst (the guest's
 *             at 30 frames a second), and play 60 frames with identical inputs. Then again with no loss but the guest
 *             opening LATE_OPEN_MS after READY: its first answers to the host's burst are late, and the host's delay must
 *             not be raised by them.
 * With no SCENARIO all five run in this order. */
#include "psnr_lockstep.h"
#include "psnr_pair.h"

#include <ctype.h>
#include <pthread.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "test_path_shim.h"

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

/* The kit moves to the relay after 3.5 s without a direct round trip (psnr_pair.h); the test allows 1.5 s more for a
 * loaded machine. Back to direct takes one ping interval (1 s) and a round trip; the test allows 3 s. */
#define FAILOVER_LIMIT_MS 5000
#define RETURN_LIMIT_MS 3000
#define OUTAGE_MS 6500          /* the length of the direct outage of the both-ways scenario */
#define SEND_EVERY_MS 20        /* 50 game datagrams a second each way */
#define FLOW 25                 /* datagrams each way that show the traffic flows (half a second) */
#define FLOW_LIMIT_MS 3000
/* The first ping or pong lost: the round trip is measured from the next early ping, 100 ms after READY, and one more round
 * trip on loopback; the limit leaves room for a loaded machine and stays well under the one-second ping interval. */
#define FIRST_RTT_LIMIT_MS 450
#define AUTO_OPEN_LIMIT_MS 1400   /* the measuring burst: 14 answers from 16 pings 50 ms apart, under the kit's 1.5 s cap */
#define LATE_OPEN_MS 200          /* the late-open case: the guest opens this long after READY */
#define TAG_PING 0xC2
#define TAG_PONG 0xC3

static int port;

static long ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long)ts.tv_sec * 1000L + (long)(ts.tv_nsec / 1000000L);
}

static void fail(const char* scenario, const char* fmt, ...)
{
    va_list ap;
    fprintf(stderr, "%s: FAILED: ", scenario);
    va_start(ap, fmt);
    vfprintf(stderr, fmt, ap);
    va_end(ap);
    fprintf(stderr, "\n");
    exit(1);
}

static const char* path_name(int path)
{
    return path == PSNR_PAIR_PATH_DIRECT ? "direct" : path == PSNR_PAIR_PATH_RELAY ? "relay" : "none";
}

/* ---- the room the two players share ---------------------------------------------------------------------------------- */

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
static uint64_t shared_room;
static char shared_code[PSNR_PAIR_CODE_LEN + 1];
static int stop_all;   /* atomic: the main thread ends the players' loops */

/* Starts this thread's pair: the host publishes its code, the guest waits for it and joins by it. */
static psnr_pair* open_pair(int role, const char* name, int fallback_ms, const char* title)
{
    psnr_pair_config cfg;
    psnr_pair* p;
    psnr_pair_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)port;
    snprintf(cfg.title, sizeof(cfg.title), "%s", title);
    snprintf(cfg.name, sizeof(cfg.name), "%s", name);
    cfg.role = role;
    cfg.relay = PSNR_PAIR_RELAY_FALLBACK;
    cfg.fallback_ms = fallback_ms;
    cfg.timeout_ms = 20000;
    memset(cfg.compat_key, 0x3c, sizeof(cfg.compat_key));
    if (role == PSNR_PAIR_GUEST) {
        struct timespec until;
        size_t i;
        pthread_mutex_lock(&mu);
        clock_gettime(CLOCK_REALTIME, &until);
        until.tv_sec += 30;
        while (!shared_room && pthread_cond_timedwait(&cv, &mu, &until) == 0) {}
        if (!shared_room) { pthread_mutex_unlock(&mu); fail(name, "the host published no room within 30 s"); }
        for (i = 0; i < sizeof(shared_code); i++) cfg.code[i] = (char)tolower((unsigned char)shared_code[i]);
        pthread_mutex_unlock(&mu);
    }
    p = psnr_pair_start(&cfg);
    CHECK(p != NULL);
    if (role == PSNR_PAIR_HOST) {
        int i;
        for (i = 0; i < 400 && psnr_pair_room(p) == 0 && psnr_pair_state(p) != PSNR_PAIR_FAILED; i++) psnr_pair_step(p, 25);
        if (!psnr_pair_room(p)) fail(name, "no room: %s", psnr_pair_error_text(psnr_pair_error(p)));
        pthread_mutex_lock(&mu);
        shared_room = psnr_pair_room(p);
        snprintf(shared_code, sizeof(shared_code), "%s", psnr_pair_code(p));
        pthread_cond_broadcast(&cv);
        pthread_mutex_unlock(&mu);
    }
    return p;
}

static void reset_room(void)
{
    pthread_mutex_lock(&mu);
    shared_room = 0;
    shared_code[0] = 0;
    pthread_mutex_unlock(&mu);
    __atomic_store_n(&stop_all, 0, __ATOMIC_SEQ_CST);
}

/* ---- the datagram scenarios ------------------------------------------------------------------------------------------- */

typedef struct {
    int idx, role, fallback_ms;
    const char* name;
    /* written by the player's thread under mu */
    int state, path, error;
    long sent, got, bad;
    long rtt_after;   /* ms from READY to the first round trip measurement, -1 before it */
    int rtt;
} player;

typedef struct { int state, path, error; long got; } view;

static void look(player* pl, view* v)
{
    pthread_mutex_lock(&mu);
    v->state = pl->state;
    v->path = pl->path;
    v->error = pl->error;
    v->got = pl->got;
    pthread_mutex_unlock(&mu);
}

static void* run_player(void* arg)
{
    player* pl = (player*)arg;
    psnr_pair* p;
    uint8_t buf[256], out[24];
    long next_send = 0, t_ready;
    int state;
    shim_player(pl->idx);
    p = open_pair(pl->role, pl->name, pl->fallback_ms, "PATHS-TEST");
    state = psnr_pair_wait(p, 20000);
    t_ready = ms_now();
    pthread_mutex_lock(&mu);
    pl->state = state;
    pl->error = psnr_pair_error(p);
    pl->path = psnr_pair_path(p);
    pthread_mutex_unlock(&mu);
    while (state == PSNR_PAIR_READY && !__atomic_load_n(&stop_all, __ATOMIC_SEQ_CST)) {
        long now = ms_now();
        int n;
        if (pl->rtt_after < 0 && psnr_pair_rtt_ms(p) >= 0) {
            pthread_mutex_lock(&mu);
            pl->rtt_after = now - t_ready;
            pl->rtt = psnr_pair_rtt_ms(p);
            pthread_mutex_unlock(&mu);
        }
        if (now >= next_send) {
            memset(out, 0, sizeof(out));
            out[0] = (uint8_t)(pl->role == PSNR_PAIR_HOST ? 'H' : 'G');
            psnr_put32(out + 1, (uint32_t)pl->sent);
            if (psnr_pair_send(p, out, sizeof(out)) < 0) break;
            pl->sent++;
            next_send = now + SEND_EVERY_MS;
        }
        n = psnr_pair_recv(p, buf, sizeof(buf), 5);
        if (n < 0) break;
        pthread_mutex_lock(&mu);
        if (n > 0) {
            if (n == (int)sizeof(out) && buf[0] == (pl->role == PSNR_PAIR_HOST ? 'G' : 'H')) pl->got++;
            else pl->bad++;
        }
        pl->path = psnr_pair_path(p);
        pl->state = state = psnr_pair_state(p);
        pl->error = psnr_pair_error(p);
        pthread_mutex_unlock(&mu);
    }
    pthread_mutex_lock(&mu);
    pl->state = psnr_pair_state(p);
    pl->error = psnr_pair_error(p);
    pthread_mutex_unlock(&mu);
    while (!__atomic_load_n(&stop_all, __ATOMIC_SEQ_CST)) usleep(5000);
    psnr_pair_close(p);
    return NULL;
}

typedef struct {
    const char* label;
    player h, g;
    pthread_t th[2];
} pairrun;

static void start_two(pairrun* r, const char* label, int fallback_ms)
{
    memset(r, 0, sizeof(*r));
    r->label = label;
    r->h.idx = 0; r->h.role = PSNR_PAIR_HOST; r->h.name = "paths-host"; r->h.fallback_ms = fallback_ms;
    r->g.idx = 1; r->g.role = PSNR_PAIR_GUEST; r->g.name = "paths-guest"; r->g.fallback_ms = fallback_ms;
    r->h.state = r->g.state = -1;
    r->h.rtt_after = r->g.rtt_after = -1;
    reset_room();
    CHECK(pthread_create(&r->th[0], NULL, run_player, &r->h) == 0);
    CHECK(pthread_create(&r->th[1], NULL, run_player, &r->g) == 0);
}

static void stop_two(pairrun* r)
{
    __atomic_store_n(&stop_all, 1, __ATOMIC_SEQ_CST);
    CHECK(pthread_join(r->th[0], NULL) == 0);
    CHECK(pthread_join(r->th[1], NULL) == 0);
    shim_clear();
    CHECK(r->h.bad == 0 && r->g.bad == 0);
}

static void require_ready(pairrun* r, const view* h, const view* g)
{
    if (h->state != PSNR_PAIR_READY || g->state != PSNR_PAIR_READY)
        fail(r->label, "a pair left READY: host state %d (%s), guest state %d (%s)", h->state, psnr_pair_error_text(h->error),
             g->state, psnr_pair_error_text(g->error));
}

/* Waits until both players are READY (and, if want_path is set, both on it) and, if need_flow, have exchanged FLOW datagrams. */
static void wait_ready(pairrun* r, int want_path, int need_flow)
{
    long t0 = ms_now();
    for (;;) {
        view h, g;
        look(&r->h, &h);
        look(&r->g, &g);
        if (h.state == PSNR_PAIR_READY && g.state == PSNR_PAIR_READY && (!need_flow || (h.got >= FLOW && g.got >= FLOW)) &&
            (!want_path || (h.path == want_path && g.path == want_path)))
            return;
        if (h.state == PSNR_PAIR_FAILED || g.state == PSNR_PAIR_FAILED || ms_now() - t0 > 25000)
            fail(r->label, "no READY pair: host state %d path %s got %ld, guest state %d path %s got %ld", h.state,
                 path_name(h.path), h.got, g.state, path_name(g.path), g.got);
        usleep(5000);
    }
}

/* Waits up to wait_ms for both players to report want. Sets the time each first did (-1 if not) and whether either reported
 * the direct path meanwhile (*saw_direct). 1 if both got there. */
static int wait_paths(pairrun* r, int want, long since, long wait_ms, long* t_h, long* t_g, int* saw_direct)
{
    *t_h = *t_g = -1;
    if (saw_direct) *saw_direct = 0;
    for (;;) {
        view h, g;
        long now = ms_now();
        look(&r->h, &h);
        look(&r->g, &g);
        require_ready(r, &h, &g);
        if (saw_direct && (h.path == PSNR_PAIR_PATH_DIRECT || g.path == PSNR_PAIR_PATH_DIRECT)) *saw_direct = 1;
        if (*t_h < 0 && h.path == want) *t_h = now - since;
        if (*t_g < 0 && g.path == want) *t_g = now - since;
        if (*t_h >= 0 && *t_g >= 0) return 1;
        if (now - since > wait_ms) return 0;
        usleep(2000);
    }
}

/* Waits for FLOW more datagrams each way; 1 if they came within FLOW_LIMIT_MS. *dh and *dg get how many came. */
static int wait_flow(pairrun* r, long* dh, long* dg)
{
    view h0, g0;
    long t0 = ms_now();
    look(&r->h, &h0);
    look(&r->g, &g0);
    for (;;) {
        view h, g;
        look(&r->h, &h);
        look(&r->g, &g);
        require_ready(r, &h, &g);
        *dh = h.got - h0.got;
        *dg = g.got - g0.got;
        if (*dh >= FLOW && *dg >= FLOW) return 1;
        if (ms_now() - t0 > FLOW_LIMIT_MS) return 0;
        usleep(5000);
    }
}

static void report_paths(pairrun* r, const char* when, long wait_ms)
{
    view h, g;
    look(&r->h, &h);
    look(&r->g, &g);
    fail(r->label, "%s: host path %s, guest path %s %ld ms after the change (dropped direct datagrams: host %ld, guest %ld)",
         when, path_name(h.path), path_name(g.path), wait_ms, shim_dropped(0), shim_dropped(1));
}

/* The direct path is cut (both ways, or only the host's sends) once the pair is READY on it, then opened again. */
static void cut_after_ready(const char* label, int both_ways)
{
    pairrun r;
    long t_cut, t_open, rh, rg, bh, bg, dh, dg, held = 0;
    start_two(&r, label, 6000);
    wait_ready(&r, PSNR_PAIR_PATH_DIRECT, 1);

    t_cut = ms_now();
    shim_set(0, 1, 0);                  /* the host's direct sends are lost */
    if (both_ways) shim_set(1, 1, 0);   /* and the guest's */
    if (!wait_paths(&r, PSNR_PAIR_PATH_RELAY, t_cut, FAILOVER_LIMIT_MS + 3000, &rh, &rg, NULL)) {
        long dh2, dg2;
        int flowing = wait_flow(&r, &dh2, &dg2);
        fprintf(stderr, "%s: in the %d ms after the cut the host received %ld and the guest %ld datagrams in the last %d ms (flowing: %s)\n",
                label, FAILOVER_LIMIT_MS + 3000, dh2, dg2, FLOW_LIMIT_MS, flowing ? "yes" : "no");
        report_paths(&r, "still not on the relay", FAILOVER_LIMIT_MS + 3000);
    }
    if (rh > FAILOVER_LIMIT_MS || rg > FAILOVER_LIMIT_MS)
        fail(label, "on the relay after %ld ms (host) and %ld ms (guest), over the %d ms limit", rh, rg, FAILOVER_LIMIT_MS);
    if (!wait_flow(&r, &dh, &dg)) fail(label, "on the relay, but only %ld and %ld datagrams arrived in %d ms", dh, dg, FLOW_LIMIT_MS);
    if (both_ways) {   /* hold the outage for OUTAGE_MS in all, still READY and still flowing */
        while (ms_now() - t_cut < OUTAGE_MS) {
            long a, b;
            if (!wait_flow(&r, &a, &b)) fail(label, "the flow stopped during the outage: %ld and %ld datagrams in %d ms", a, b, FLOW_LIMIT_MS);
            dh += a; dg += b;
        }
        held = ms_now() - t_cut;
    }

    t_open = ms_now();
    shim_clear();
    if (!wait_paths(&r, PSNR_PAIR_PATH_DIRECT, t_open, RETURN_LIMIT_MS + 3000, &bh, &bg, NULL))
        report_paths(&r, "not back on direct", RETURN_LIMIT_MS + 3000);
    if (bh > RETURN_LIMIT_MS || bg > RETURN_LIMIT_MS)
        fail(label, "back on direct after %ld ms (host) and %ld ms (guest), over the %d ms limit", bh, bg, RETURN_LIMIT_MS);
    {
        long a, b;
        if (!wait_flow(&r, &a, &b)) fail(label, "back on direct, but only %ld and %ld datagrams arrived in %d ms", a, b, FLOW_LIMIT_MS);
    }
    stop_two(&r);
    printf("%s: relay after %ld/%ld ms (limit %d), %ld/%ld datagrams received on it%s, direct again after %ld/%ld ms (limit %d)\n",
           label, rh, rg, FAILOVER_LIMIT_MS, dh, dg, both_ways ? " during the outage" : "", bh, bg, RETURN_LIMIT_MS);
    if (both_ways) printf("%s: the outage lasted %ld ms, both pairs stayed READY\n", label, held);
}

/* The host's direct sends are lost from the start: direct works one way only (guest to host). */
static void cut_from_start(void)
{
    const char* label = "one way from the start";
    pairrun r;
    long t, t_open, bh, bg, dh, dg;
    int saw_direct = 0;
    view h, g;
    shim_set(0, 1, 0);
    start_two(&r, label, 1000);
    wait_ready(&r, 0, 0);
    look(&r.h, &h);
    look(&r.g, &g);
    if (h.path == PSNR_PAIR_PATH_DIRECT || g.path == PSNR_PAIR_PATH_DIRECT) saw_direct = 1;
    t = ms_now();
    /* For two seconds: neither side may report the direct path, and datagrams flow both ways. */
    while (ms_now() - t < 2000) {
        look(&r.h, &h);
        look(&r.g, &g);
        require_ready(&r, &h, &g);
        if (h.path == PSNR_PAIR_PATH_DIRECT || g.path == PSNR_PAIR_PATH_DIRECT) saw_direct = 1;
        usleep(2000);
    }
    if (saw_direct || !wait_flow(&r, &dh, &dg)) {
        long a = 0, b = 0;
        int flowing = wait_flow(&r, &a, &b);
        look(&r.h, &h);
        look(&r.g, &g);
        fail(label, "while only the guest's direct datagrams arrive: host path %s, guest path %s, a side reported direct: %s; "
             "%ld (host) and %ld (guest) datagrams received in %d ms (flowing: %s)", path_name(h.path), path_name(g.path),
             saw_direct ? "yes" : "no", a, b, FLOW_LIMIT_MS, flowing ? "yes" : "no");
    }
    t_open = ms_now();
    shim_clear();
    if (!wait_paths(&r, PSNR_PAIR_PATH_DIRECT, t_open, RETURN_LIMIT_MS + 3000, &bh, &bg, NULL))
        report_paths(&r, "not on direct once it works both ways", RETURN_LIMIT_MS + 3000);
    if (bh > RETURN_LIMIT_MS || bg > RETURN_LIMIT_MS)
        fail(label, "on direct after %ld ms (host) and %ld ms (guest), over the %d ms limit", bh, bg, RETURN_LIMIT_MS);
    {
        long a, b;
        if (!wait_flow(&r, &a, &b)) fail(label, "on direct, but only %ld and %ld datagrams arrived in %d ms", a, b, FLOW_LIMIT_MS);
    }
    stop_two(&r);
    printf("%s: relay on both sides while direct worked one way, %ld/%ld datagrams received, direct after %ld/%ld ms (limit %d)\n",
           label, dh, dg, bh, bg, RETURN_LIMIT_MS);
}

/* Each side's first datagram with this tag (its first ping, or its first pong) is lost on the direct path. */
static void first_lost(const char* label, int tag)
{
    pairrun r;
    long t0, after[2], d0 = shim_dropped(0), d1 = shim_dropped(1);
    int rtt[2];
    shim_drop_kit(0, tag, 1);
    shim_drop_kit(1, tag, 1);
    start_two(&r, label, 6000);
    wait_ready(&r, PSNR_PAIR_PATH_DIRECT, 0);
    t0 = ms_now();
    for (;;) {
        view h, g;
        look(&r.h, &h);
        look(&r.g, &g);
        require_ready(&r, &h, &g);
        pthread_mutex_lock(&mu);
        after[0] = r.h.rtt_after; after[1] = r.g.rtt_after;
        rtt[0] = r.h.rtt; rtt[1] = r.g.rtt;
        pthread_mutex_unlock(&mu);
        if (after[0] >= 0 && after[1] >= 0) break;
        if (ms_now() - t0 > 5000) fail(label, "no round trip measured within 5 s: host %ld, guest %ld", after[0], after[1]);
        usleep(2000);
    }
    if (shim_dropped(0) - d0 != 1 || shim_dropped(1) - d1 != 1)
        fail(label, "dropped %ld (host) and %ld (guest) datagrams, want one each", shim_dropped(0) - d0, shim_dropped(1) - d1);
    stop_two(&r);
    if (after[0] > FIRST_RTT_LIMIT_MS || after[1] > FIRST_RTT_LIMIT_MS)
        fail(label, "round trip measured %ld ms (host) and %ld ms (guest) after READY, over the %d ms limit", after[0], after[1],
             FIRST_RTT_LIMIT_MS);
    printf("%s: round trip measured %ld/%ld ms after READY (limit %d), rtt %d/%d ms\n", label, after[0], after[1],
           FIRST_RTT_LIMIT_MS, rtt[0], rtt[1]);
}

/* ---- lockstep ------------------------------------------------------------------------------------------------------- */

#define FRAMES 600
#define IN 4
#define CUT_AT 150

typedef struct {
    int idx, role;
    const char* name;
    int frames_done, waiting, resumed, timeouts, left, desyncs;
    long longest_ms;
    int path_end;
    uint8_t log[FRAMES][2][IN];
    psnr_lockstep_status_t st;
} lsplayer;

static int ls_finished;

static void ls_event(void* user, const psnr_lockstep_event* ev)
{
    lsplayer* pl = (lsplayer*)user;
    switch (ev->type) {
    case PSNR_LS_EVENT_WAITING: pl->waiting++; break;
    case PSNR_LS_EVENT_RESUMED: pl->resumed++; break;
    case PSNR_LS_EVENT_DESYNC: pl->desyncs++; break;
    case PSNR_LS_EVENT_PEER_TIMEOUT: if (pl->frames_done < FRAMES) pl->timeouts++; break;
    case PSNR_LS_EVENT_PEER_LEFT: if (pl->frames_done < FRAMES) pl->left++; break;
    default: break;
    }
}

static void input_for(int role, uint32_t frame, uint8_t out[IN])
{
    out[0] = (uint8_t)(frame * 7u + (uint32_t)role * 3u);
    out[1] = (uint8_t)((frame >> 8) + (uint32_t)role);
    out[2] = (uint8_t)((frame * frame) >> 3);
    out[3] = (uint8_t)(0xB0 + role);
}

static int ls_done_count(void)
{
    int n;
    pthread_mutex_lock(&mu);
    n = ls_finished;
    pthread_mutex_unlock(&mu);
    return n;
}

static void* run_ls_player(void* arg)
{
    lsplayer* pl = (lsplayer*)arg;
    psnr_lockstep_config cfg;
    psnr_lockstep_callbacks cb;
    psnr_lockstep* ls;
    psnr_pair* p;
    uint64_t state = 1469598103934665603ull;
    long last = 0;
    uint32_t f;
    int i;
    shim_player(pl->idx);
    p = open_pair(pl->role, pl->name, 6000, "PATHS-LS-TEST");
    if (psnr_pair_wait(p, 20000) != PSNR_PAIR_READY) fail("lockstep", "%s: no READY pair: %s", pl->name, psnr_pair_error_text(psnr_pair_error(p)));
    for (i = 0; i < 200 && psnr_pair_path(p) != PSNR_PAIR_PATH_DIRECT; i++) {   /* start play on direct */
        uint8_t scratch[16];
        psnr_pair_recv(p, scratch, sizeof(scratch), 10);
    }
    CHECK(psnr_pair_path(p) == PSNR_PAIR_PATH_DIRECT);
    psnr_lockstep_config_init(&cfg);
    cfg.input_size = IN;
    cfg.delay = 2;
    memset(&cb, 0, sizeof(cb));
    cb.user = pl;
    cb.on_event = ls_event;
    ls = psnr_lockstep_start(p, &cfg, &cb);
    CHECK(ls != NULL);
    last = ms_now();
    for (f = 0; f < FRAMES; f++) {
        uint8_t in[IN], p1[IN], p2[IN];
        int r, k;
        if (pl->role == PSNR_PAIR_HOST && f == CUT_AT) { shim_set(0, 1, 1); shim_set(1, 1, 1); }   /* direct is gone, both ways */
        input_for(pl->role, f, in);
        CHECK(psnr_lockstep_add_local_input(ls, in) == PSNR_LS_OK);
        for (;;) {
            r = psnr_lockstep_frame_inputs(ls, p1, p2, 50);
            if (r == PSNR_LS_OK || r != PSNR_LS_WAITING) break;
        }
        if (r != PSNR_LS_OK) break;   /* the peer is gone: the checks below say so */
        memcpy(pl->log[f][0], p1, IN);
        memcpy(pl->log[f][1], p2, IN);
        for (k = 0; k < IN; k++) state = (state ^ p1[k]) * 1099511628211ull;
        for (k = 0; k < IN; k++) state = (state ^ p2[k]) * 1099511628211ull;
        psnr_lockstep_end_frame(ls, psnr_lockstep_wants_hash(ls) ? state : 0);
        pl->frames_done = (int)f + 1;
        {
            long now = ms_now();
            if (now - last > pl->longest_ms) pl->longest_ms = now - last;
            last = now;
        }
        usleep(10000);   /* about 100 frames a second */
    }
    psnr_lockstep_status(ls, &pl->st);
    pl->path_end = psnr_pair_path(p);
    pthread_mutex_lock(&mu);
    ls_finished++;
    pthread_mutex_unlock(&mu);
    while (ls_done_count() < 2) {   /* keep answering resends until both have all the frames */
        if (psnr_lockstep_service(ls, 5) != PSNR_LS_OK) break;
    }
    psnr_lockstep_close(ls);
    psnr_pair_close(p);
    return NULL;
}

static void lockstep(void)
{
    static lsplayer h, g;
    pthread_t a, b;
    int f;
    memset(&h, 0, sizeof(h));
    memset(&g, 0, sizeof(g));
    h.idx = 0; h.role = PSNR_PAIR_HOST; h.name = "paths-ls-host";
    g.idx = 1; g.role = PSNR_PAIR_GUEST; g.name = "paths-ls-guest";
    reset_room();
    ls_finished = 0;
    CHECK(pthread_create(&a, NULL, run_ls_player, &h) == 0);
    CHECK(pthread_create(&b, NULL, run_ls_player, &g) == 0);
    CHECK(pthread_join(a, NULL) == 0);
    CHECK(pthread_join(b, NULL) == 0);
    shim_clear();
    if (h.frames_done != FRAMES || g.frames_done != FRAMES || h.timeouts || g.timeouts || h.left || g.left)
        fail("lockstep", "frames %d/%d of %d, PEER_TIMEOUT %d/%d, PEER_LEFT %d/%d, path at the end %s/%s, longest frame %ld/%ld ms",
             h.frames_done, g.frames_done, FRAMES, h.timeouts, g.timeouts, h.left, g.left, path_name(h.path_end),
             path_name(g.path_end), h.longest_ms, g.longest_ms);
    for (f = 0; f < FRAMES; f++) {
        uint8_t e1[IN], e2[IN], zero[IN] = { 0, 0, 0, 0 };
        if (f < 2) { memcpy(e1, zero, IN); memcpy(e2, zero, IN); }
        else { input_for(PSNR_PAIR_HOST, (uint32_t)(f - 2), e1); input_for(PSNR_PAIR_GUEST, (uint32_t)(f - 2), e2); }
        CHECK(memcmp(h.log[f][0], e1, IN) == 0 && memcmp(h.log[f][1], e2, IN) == 0);
        CHECK(memcmp(g.log[f][0], e1, IN) == 0 && memcmp(g.log[f][1], e2, IN) == 0);
    }
    CHECK(h.desyncs == 0 && g.desyncs == 0);
    CHECK(h.path_end == PSNR_PAIR_PATH_RELAY && g.path_end == PSNR_PAIR_PATH_RELAY);
    CHECK(h.longest_ms < FAILOVER_LIMIT_MS + 1000 && g.longest_ms < FAILOVER_LIMIT_MS + 1000);
    printf("lockstep: direct cut at frame %d, play resumed on the relay, %d frames with identical inputs, longest frame %ld/%ld ms, no PEER_TIMEOUT\n",
           CUT_AT, FRAMES, h.longest_ms, g.longest_ms);
}

/* ---- a delay-mode start with an automatic delay, each side's first ping lost ------------------------------------------- */

#define START_FRAMES 60

typedef struct {
    int idx, role;
    const char* name;
    long open_ms;     /* psnr_lockstep_open's wait for the round trip */
    int rtt, delay, frames_done;
    int samples[PSNR_PAIR_RTT_SAMPLES], n_samples;   /* the round trips the automatic delay came from */
    int late_ms, frame_rate;                         /* sleep this long after READY before opening; the config's frame_rate */
    psnr_lockstep_status_t st;                       /* the status right after open */
    uint8_t log[START_FRAMES][2][IN];
} startplayer;

static void* run_start_player(void* arg)
{
    startplayer* pl = (startplayer*)arg;
    psnr_lockstep_config cfg;
    psnr_lockstep* ls;
    psnr_pair* p;
    long t0;
    uint32_t f;
    shim_player(pl->idx);
    p = open_pair(pl->role, pl->name, 6000, "PATHS-ST-TEST");
    if (psnr_pair_wait(p, 20000) != PSNR_PAIR_READY) fail("lockstep start", "%s: no READY pair: %s", pl->name, psnr_pair_error_text(psnr_pair_error(p)));
    psnr_lockstep_config_init(&cfg);
    cfg.input_size = IN;
    cfg.delay = 0;   /* from the round trip */
    cfg.frame_rate = pl->frame_rate;
    if (pl->late_ms) usleep((useconds_t)pl->late_ms * 1000u);   /* the pair kit is not called meanwhile: no answers */
    t0 = ms_now();
    CHECK(psnr_lockstep_open(p, &cfg, NULL, &ls) == PSNR_LS_OK);
    pl->open_ms = ms_now() - t0;
    pl->rtt = psnr_pair_rtt_ms(p);
    pl->delay = psnr_lockstep_delay(ls);
    pl->n_samples = psnr_lockstep_delay_samples(ls, pl->samples, PSNR_PAIR_RTT_SAMPLES);
    CHECK(psnr_lockstep_status(ls, &pl->st) == PSNR_LS_OK);
    for (f = 0; f < START_FRAMES; f++) {
        uint8_t in[IN], p1[IN], p2[IN];
        int r;
        input_for(pl->role, f, in);
        CHECK(psnr_lockstep_add_local_input(ls, in) == PSNR_LS_OK);
        do r = psnr_lockstep_frame_inputs(ls, p1, p2, 50); while (r == PSNR_LS_WAITING);
        if (r != PSNR_LS_OK) break;
        memcpy(pl->log[f][0], p1, IN);
        memcpy(pl->log[f][1], p2, IN);
        psnr_lockstep_end_frame(ls, 0);
        pl->frames_done = (int)f + 1;
        usleep(10000);
    }
    pthread_mutex_lock(&mu);
    ls_finished++;
    pthread_mutex_unlock(&mu);
    while (ls_done_count() < 2) {
        if (psnr_lockstep_service(ls, 5) != PSNR_LS_OK) break;
    }
    psnr_lockstep_close(ls);
    psnr_pair_close(p);
    return NULL;
}

/* The p90 and jitter psnr_lockstep_status should report for these samples. */
static void spread_of(const int* s, int n, int* p90, int* jitter)
{
    int v[PSNR_PAIR_RTT_SAMPLES], i, j, lo;
    for (i = 0; i < n; i++) v[i] = s[i];
    for (i = 1; i < n; i++)
        for (j = i; j > 0 && v[j - 1] > v[j]; j--) { int x = v[j]; v[j] = v[j - 1]; v[j - 1] = x; }
    lo = n ? v[0] : -1;
    *p90 = n ? v[(9 * n + 9) / 10 - 1] : -1;
    *jitter = n ? *p90 - lo : -1;
}

static void lockstep_start(int late_ms)
{
    static startplayer h, g;
    pthread_t a, b;
    long d0 = shim_dropped(0), d1 = shim_dropped(1);
    int f, p90, jitter;
    const startplayer* both[2];
    memset(&h, 0, sizeof(h));
    memset(&g, 0, sizeof(g));
    h.idx = 0; h.role = PSNR_PAIR_HOST; h.name = "paths-st-host";
    g.idx = 1; g.role = PSNR_PAIR_GUEST; g.name = "paths-st-guest";
    g.frame_rate = 30;
    g.late_ms = late_ms;
    reset_room();
    ls_finished = 0;
    if (!late_ms) {
        shim_drop_kit(0, TAG_PING, 1);
        shim_drop_kit(1, TAG_PING, 1);
    }
    CHECK(pthread_create(&a, NULL, run_start_player, &h) == 0);
    CHECK(pthread_create(&b, NULL, run_start_player, &g) == 0);
    CHECK(pthread_join(a, NULL) == 0);
    CHECK(pthread_join(b, NULL) == 0);
    shim_clear();
    if (!late_ms && (shim_dropped(0) - d0 != 1 || shim_dropped(1) - d1 != 1))
        fail("lockstep start", "dropped %ld (host) and %ld (guest) pings, want one each", shim_dropped(0) - d0, shim_dropped(1) - d1);
    if (h.rtt < 0 || g.rtt < 0 || h.open_ms > AUTO_OPEN_LIMIT_MS || g.open_ms > AUTO_OPEN_LIMIT_MS)
        fail("lockstep start", "open waited %ld ms (host) and %ld ms (guest), limit %d, round trip %d/%d ms", h.open_ms, g.open_ms,
             AUTO_OPEN_LIMIT_MS, h.rtt, g.rtt);
    if (h.n_samples != 10 || g.n_samples != 10)   /* the burst measured, not the first answer alone */
        fail("lockstep start", "the delay came from %d (host) and %d (guest) round trips, want the last 10", h.n_samples, g.n_samples);
    CHECK(h.delay == psnr_lockstep_delay_for_samples(h.samples, h.n_samples, 60) &&
          g.delay == psnr_lockstep_delay_for_samples(g.samples, g.n_samples, 30));
    both[0] = &h;
    both[1] = &g;
    for (f = 0; f < 2; f++) {   /* the status reports what the delay came from */
        spread_of(both[f]->samples, both[f]->n_samples, &p90, &jitter);
        CHECK(both[f]->st.delay_samples == both[f]->n_samples && both[f]->st.delay_rtt_ms == p90 &&
              both[f]->st.delay_jitter_ms == jitter && both[f]->st.delay == both[f]->delay);
    }
    if (late_ms && h.delay > 2)   /* loopback: a round trip of a millisecond or so is 1 frame, 2 with scheduling noise */
        fail("lockstep start", "the guest opened %d ms late and the host's delay became %d (round trips %d..%d ms)", late_ms,
             h.delay, h.samples[0], h.samples[h.n_samples - 1]);
    CHECK(h.frames_done == START_FRAMES && g.frames_done == START_FRAMES);
    for (f = 0; f < START_FRAMES; f++) {
        uint8_t e1[IN], e2[IN];
        memset(e1, 0, IN);
        memset(e2, 0, IN);
        if (f >= h.delay) input_for(PSNR_PAIR_HOST, (uint32_t)(f - h.delay), e1);
        if (f >= g.delay) input_for(PSNR_PAIR_GUEST, (uint32_t)(f - g.delay), e2);
        CHECK(memcmp(h.log[f][0], e1, IN) == 0 && memcmp(h.log[f][1], e2, IN) == 0);
        CHECK(memcmp(g.log[f][0], e1, IN) == 0 && memcmp(g.log[f][1], e2, IN) == 0);
    }
    printf("lockstep start: %s, open waited %ld/%ld ms (limit %d) for %d/%d round trips (last %d/%d ms), "
           "delay %d/%d, %d frames with identical inputs\n", late_ms ? "the guest opens late" : "first pings lost", h.open_ms, g.open_ms, AUTO_OPEN_LIMIT_MS, h.n_samples, g.n_samples,
           h.rtt, g.rtt, h.delay, g.delay, START_FRAMES);
}

int main(int argc, char** argv)
{
    const char* only = argc > 2 ? argv[2] : "";
    CHECK(argc == 2 || argc == 3);
    port = atoi(argv[1]);
    shim_server_port = port;
    if (!*only || strcmp(only, "both") == 0) cut_after_ready("both ways", 1);
    if (!*only || strcmp(only, "oneway") == 0) cut_after_ready("one way", 0);
    if (!*only || strcmp(only, "start") == 0) cut_from_start();
    if (!*only || strcmp(only, "lockstep") == 0) lockstep();
    if (!*only || strcmp(only, "firstping") == 0) {
        first_lost("first ping lost", TAG_PING);
        first_lost("first pong lost", TAG_PONG);
        lockstep_start(0);
        lockstep_start(LATE_OPEN_MS);
    }
    printf("native pair paths passed\n");
    return 0;
}
