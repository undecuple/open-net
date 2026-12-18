/* Two lockstep kits over two pair-kit handles in one process, against a real in-process server (see server/client_lockstep_test.go).
 * POSIX only: each player runs on its own thread. Usage: test_lockstep PORT
 *
 * It includes psnr_lockstep.c so that psnr_pair_send can be replaced by a function that drops a share of one side's datagrams
 * (the kit's own code is unchanged otherwise). Link psnr.c, psnr_peer.c and psnr_pair.c, not psnr_lockstep.c. */
#include "psnr_lockstep.h"

#include <ctype.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

/* ---- the test-only send hook: drops drop_percent of drop_pair's outgoing datagrams ---- */
static psnr_pair* drop_pair;
static int drop_percent, dropped;
static uint32_t drop_state = 777;

static int test_pair_send(psnr_pair* p, const void* data, size_t len)
{
    if (p == drop_pair && drop_percent > 0) {   /* only the thread that owns drop_pair gets here with it */
        drop_state = drop_state * 1103515245u + 12345u;
        if ((int)((drop_state >> 16) % 100u) < drop_percent) { dropped++; return 1; }
    }
    return psnr_pair_send(p, data, len);
}
#define psnr_pair_send test_pair_send
#include "psnr_lockstep.c"
#undef psnr_pair_send

#define FRAMES 600
#define IN 4

typedef struct {
    int waiting, resumed, desync, timeout, left;
    uint32_t desync_frame;
    uint64_t desync_local, desync_remote;
    int timeout_waited, left_error;
    int after_end, late;   /* set once this player has played every frame: a goodbye or timeout after that is the normal end */
} evlog;

typedef struct {
    int port, role, relay;
    const char* name;
    int delay_cfg;
    int state, path, delay, frames_done, gone_at, dropped_here;
    long gap_ms;                         /* the stuck frame: first WAITING to PEER_GONE */
    uint8_t log[FRAMES + 64][2][IN];     /* [frame][player]: what frame_inputs returned */
    evlog ev;
    psnr_lockstep_status_t st;
} player;

typedef struct {
    int every, diverge_from, drop_percent, stop_at, stop_mode, wait_timeout;   /* stop_mode: 0 none, 1 silent, 2 leaves */
} scenario;

static scenario sc;
static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
static uint64_t shared_room;
static char shared_code[PSNR_PAIR_CODE_LEN + 1];
static int finished;

static long ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long)ts.tv_sec * 1000L + (long)(ts.tv_nsec / 1000000L);
}

static void on_event(void* user, const psnr_lockstep_event* ev)
{
    evlog* l = (evlog*)user;
    if (l->after_end && (ev->type == PSNR_LS_EVENT_PEER_LEFT || ev->type == PSNR_LS_EVENT_PEER_TIMEOUT)) {
        l->late++;   /* the other side finished first and closed while this side was still answering resends */
        return;
    }
    switch (ev->type) {
    case PSNR_LS_EVENT_WAITING: l->waiting++; break;
    case PSNR_LS_EVENT_RESUMED: l->resumed++; break;
    case PSNR_LS_EVENT_DESYNC:
        l->desync++;
        l->desync_frame = ev->frame;
        l->desync_local = ev->local_hash;
        l->desync_remote = ev->remote_hash;
        break;
    case PSNR_LS_EVENT_PEER_TIMEOUT: l->timeout++; l->timeout_waited = ev->waited_ms; break;
    case PSNR_LS_EVENT_PEER_LEFT: l->left++; l->left_error = ev->pair_error; break;
    default: CHECK(0);
    }
}

static void input_for(int role, uint32_t frame, uint8_t out[IN])
{
    out[0] = (uint8_t)(frame * 7u + (uint32_t)role * 3u);
    out[1] = (uint8_t)((frame >> 8) + (uint32_t)role);
    out[2] = (uint8_t)((frame * frame) >> 3);
    out[3] = (uint8_t)(0xA0 + role);
}

static void settle(void)
{
    pthread_mutex_lock(&mu);
    finished++;
    pthread_cond_broadcast(&cv);
    pthread_mutex_unlock(&mu);
}

static int finished_count(void)
{
    int n;
    pthread_mutex_lock(&mu);
    n = finished;
    pthread_mutex_unlock(&mu);
    return n;
}

static void play(player* pl, psnr_pair* pair)
{
    psnr_lockstep_config cfg;
    psnr_lockstep_callbacks cb;
    psnr_lockstep* ls;
    uint64_t state = 1469598103934665603ull;
    long waiting_since = 0;
    uint32_t f;
    int guest = pl->role == PSNR_PAIR_GUEST;

    psnr_lockstep_config_init(&cfg);
    cfg.input_size = IN;
    cfg.delay = pl->delay_cfg;
    cfg.hash_every = sc.every;
    cfg.wait_timeout_ms = sc.wait_timeout;
    memset(&cb, 0, sizeof(cb));
    cb.user = &pl->ev;
    cb.on_event = on_event;
    if (guest && sc.drop_percent) { drop_pair = pair; drop_percent = sc.drop_percent; }
    ls = psnr_lockstep_start(pair, &cfg, &cb);
    CHECK(ls != NULL);
    pl->delay = psnr_lockstep_delay(ls);
    CHECK(pl->delay >= 1 && pl->delay <= PSNR_LS_MAX_DELAY);
    CHECK(pl->delay_cfg == 0 || pl->delay == pl->delay_cfg);

    for (f = 0; f < FRAMES; f++) {
        uint8_t in[IN], p1[IN], p2[IN];
        int r, k;
        if (guest && sc.stop_mode && (int)f == sc.stop_at) break;   /* silent, or leaving */
        input_for(pl->role, f, in);
        CHECK(psnr_lockstep_add_local_input(ls, in) == PSNR_LS_OK);
        CHECK(psnr_lockstep_add_local_input(ls, in) == PSNR_LS_E_ORDER);
        for (;;) {
            r = psnr_lockstep_frame_inputs(ls, p1, p2, 50);
            if (r == PSNR_LS_OK) break;
            if (r == PSNR_LS_WAITING) {
                if (!waiting_since) waiting_since = ms_now();
                continue;
            }
            CHECK(r == PSNR_LS_E_PEER_GONE);
            pl->gap_ms = waiting_since ? ms_now() - waiting_since : 0;
            pl->gone_at = (int)f;
            goto out;
        }
        waiting_since = 0;
        memcpy(pl->log[f][0], p1, IN);
        memcpy(pl->log[f][1], p2, IN);
        CHECK(psnr_lockstep_frame(ls) == f);
        for (k = 0; k < IN; k++) state = (state ^ p1[k]) * 1099511628211ull;
        for (k = 0; k < IN; k++) state = (state ^ p2[k]) * 1099511628211ull;
        state = (state ^ f) * 1099511628211ull;
        if (guest && sc.diverge_from && (int)f == sc.diverge_from) state ^= 0xdeadbeefull;   /* this side's copy of the game state differs from here on */
        CHECK(psnr_lockstep_wants_hash(ls) == (f != 0 && f % (uint32_t)sc.every == 0));
        psnr_lockstep_end_frame(ls, psnr_lockstep_wants_hash(ls) ? state : 0);
        pl->frames_done = (int)f + 1;
        usleep(5000);   /* about 200 frames a second: both players share one source IP, and the server admits 1000 datagrams a second per IP */
    }
out:
    psnr_lockstep_status(ls, &pl->st);
    pl->dropped_here = guest ? dropped : 0;
    if (guest && sc.stop_mode == 1) {
        /* silent: the kit is not called at all until the host has given up */
        while (finished_count() < 1) usleep(5000);
    } else if (guest && sc.stop_mode == 2) {
        psnr_lockstep_close(ls);
        ls = NULL;
        while (finished_count() < 1) usleep(5000);
    } else {
        pl->ev.after_end = 1;
        settle();   /* keep answering resends until both have all the frames */
        while (finished_count() < 2) {
            if (psnr_lockstep_service(ls, 5) != PSNR_LS_OK) break;
        }
    }
    if (ls) psnr_lockstep_close(ls);
    if (guest) { drop_pair = NULL; drop_percent = 0; }
}

static void* run_player(void* arg)
{
    player* pl = (player*)arg;
    psnr_pair_config cfg;
    psnr_pair* p;
    psnr_pair_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)pl->port;
    snprintf(cfg.title, sizeof(cfg.title), "%.*s", PSNR_COMM_ID_MAX, "LOCKSTEP-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", pl->name);
    cfg.role = pl->role;
    cfg.relay = pl->relay;
    cfg.timeout_ms = 20000;
    memset(cfg.compat_key, 0x4c, sizeof(cfg.compat_key));
    if (pl->role == PSNR_PAIR_GUEST) {
        size_t i;
        pthread_mutex_lock(&mu);
        {
            /* a deadline, so a host that never publishes its room ends the test with a message instead of a hang */
            struct timespec until;
            clock_gettime(CLOCK_REALTIME, &until);
            until.tv_sec += 30;
            while (!shared_room && pthread_cond_timedwait(&cv, &mu, &until) == 0) {}
            if (!shared_room) {
                fprintf(stderr, "guest: the host published no room within 30 s\n");
                pthread_mutex_unlock(&mu);
            }
            CHECK(shared_room != 0);
        }
        for (i = 0; i < sizeof(shared_code); i++) cfg.code[i] = (char)tolower((unsigned char)shared_code[i]);
        pthread_mutex_unlock(&mu);
    }
    p = psnr_pair_start(&cfg);
    CHECK(p != NULL);
    if (pl->role == PSNR_PAIR_HOST) {
        int i;
        for (i = 0; i < 400 && psnr_pair_room(p) == 0 && psnr_pair_state(p) != PSNR_PAIR_FAILED; i++) psnr_pair_step(p, 25);
        CHECK(psnr_pair_room(p) != 0);
        pthread_mutex_lock(&mu);
        shared_room = psnr_pair_room(p);
        snprintf(shared_code, sizeof(shared_code), "%s", psnr_pair_code(p));
        pthread_cond_broadcast(&cv);
        pthread_mutex_unlock(&mu);
    }
    pl->state = psnr_pair_wait(p, 20000);
    CHECK(pl->state == PSNR_PAIR_READY);
    pl->path = psnr_pair_path(p);
    play(pl, p);
    psnr_pair_close(p);
    return NULL;
}

static void run_two(player* host, player* guest, int port, int relay, int delay)
{
    pthread_t a, b;
    memset(host, 0, sizeof(*host));
    memset(guest, 0, sizeof(*guest));
    host->port = guest->port = port;
    host->relay = guest->relay = relay;
    host->delay_cfg = guest->delay_cfg = delay;
    host->role = PSNR_PAIR_HOST;
    guest->role = PSNR_PAIR_GUEST;
    host->name = "ls-host";
    guest->name = "ls-guest";
    pthread_mutex_lock(&mu);
    shared_room = 0;
    shared_code[0] = 0;
    finished = 0;
    pthread_mutex_unlock(&mu);
    dropped = 0;
    CHECK(pthread_create(&a, NULL, run_player, host) == 0);
    CHECK(pthread_create(&b, NULL, run_player, guest) == 0);
    CHECK(pthread_join(a, NULL) == 0);
    CHECK(pthread_join(b, NULL) == 0);
}

static void set_scenario(int every, int diverge_from, int drop_percent, int stop_mode, int stop_at, int wait_timeout)
{
    sc.every = every;
    sc.diverge_from = diverge_from;
    sc.drop_percent = drop_percent;
    sc.stop_mode = stop_mode;
    sc.stop_at = stop_at;
    sc.wait_timeout = wait_timeout;
}

/* Both sides saw the same two inputs for every frame, and they are the inputs the players gave (neutral below the delay). */
static void check_inputs(const player* h, const player* g, int frames)
{
    int f;
    CHECK(h->frames_done == frames && g->frames_done == frames);
    for (f = 0; f < frames; f++) {
        uint8_t zero[IN] = { 0, 0, 0, 0 }, e1[IN], e2[IN];
        if (f < h->delay) memcpy(e1, zero, IN); else input_for(PSNR_PAIR_HOST, (uint32_t)(f - h->delay), e1);
        if (f < g->delay) memcpy(e2, zero, IN); else input_for(PSNR_PAIR_GUEST, (uint32_t)(f - g->delay), e2);
        CHECK(memcmp(h->log[f][0], g->log[f][0], IN) == 0 && memcmp(h->log[f][1], g->log[f][1], IN) == 0);
        CHECK(memcmp(h->log[f][0], e1, IN) == 0 && memcmp(h->log[f][1], e2, IN) == 0);
    }
}

static void clean(const player* h, const player* g)
{
    CHECK(h->ev.desync == 0 && g->ev.desync == 0 && h->st.desync_frame == 0 && g->st.desync_frame == 0);
    CHECK(h->ev.timeout == 0 && g->ev.timeout == 0 && h->ev.left == 0 && g->ev.left == 0);
    CHECK(h->st.hashes_compared >= (uint32_t)(FRAMES / sc.every) - 3 && g->st.hashes_compared >= (uint32_t)(FRAMES / sc.every) - 3);
    CHECK(!h->st.peer_gone && !g->st.peer_gone);
}

static void normal(int port, int relay, int expect_path, int delay, const char* label)
{
    player h, g;
    set_scenario(30, 0, 0, 0, 0, 0);
    run_two(&h, &g, port, relay, delay);
    CHECK(h.path == expect_path && g.path == expect_path && h.st.path == expect_path);
    check_inputs(&h, &g, FRAMES);
    clean(&h, &g);
    CHECK(h.st.frame == FRAMES && g.st.frame == FRAMES && h.st.delay == h.delay);
    if (delay == 0) CHECK(h.st.rtt_ms >= 0 && g.st.rtt_ms >= 0);   /* the automatic delay waited for the first round trip */
    printf("%s: %d frames, identical inputs, delay %d/%d, %u hashes compared, no desync\n", label, FRAMES, h.delay, g.delay, h.st.hashes_compared);
}

static void desync(int port)
{
    player h, g;
    int every = 40, from = 300, first = ((from + every - 1) / every) * every;
    set_scenario(every, from, 0, 0, 0, 0);
    run_two(&h, &g, port, PSNR_PAIR_DIRECT_ONLY, 2);
    check_inputs(&h, &g, FRAMES);   /* play went on to the end */
    CHECK(h.ev.desync == 1 && g.ev.desync == 1);
    CHECK(h.ev.desync_frame == (uint32_t)first && g.ev.desync_frame == (uint32_t)first);
    CHECK(h.st.desync_frame == (uint32_t)first && g.st.desync_frame == (uint32_t)first);
    CHECK(h.ev.desync_local != h.ev.desync_remote);
    CHECK(h.ev.desync_local == g.ev.desync_remote && h.ev.desync_remote == g.ev.desync_local);
    printf("desync: both sides report frame %d, once, and play on to frame %d\n", first, FRAMES);
}

static void lossy(int port)
{
    player h, g;
    set_scenario(30, 0, 20, 0, 0, 0);
    run_two(&h, &g, port, PSNR_PAIR_DIRECT_ONLY, 2);
    CHECK(g.dropped_here > 50);
    check_inputs(&h, &g, FRAMES);
    clean(&h, &g);
    printf("loss: %d frames with %d of the guest's datagrams dropped, identical inputs\n", FRAMES, g.dropped_here);
}

static void silent(int port)
{
    player h, g;
    set_scenario(30, 0, 0, 1, 100, 1500);
    run_two(&h, &g, port, PSNR_PAIR_DIRECT_ONLY, 2);
    CHECK(h.ev.timeout == 1 && h.ev.left == 0 && h.ev.waiting >= 1 && h.ev.resumed == 0);
    CHECK(h.ev.timeout_waited >= 1500 && h.ev.timeout_waited < 1500 + 400);
    CHECK(h.gap_ms >= 1400 && h.gap_ms < 1500 + 600);   /* from the first WAITING of the stuck frame */
    CHECK(h.st.peer_gone && h.frames_done == 100 + 2 && h.gone_at == h.frames_done);
    check_inputs(&h, &h, h.frames_done);
    printf("timeout: PEER_TIMEOUT after %ld ms of waiting (limit 1500), WAITING raised first\n", h.gap_ms);
}

static void leaving(int port)
{
    player h, g;
    set_scenario(30, 0, 0, 2, 100, 5000);
    run_two(&h, &g, port, PSNR_PAIR_DIRECT_ONLY, 2);
    CHECK(h.ev.left == 1 && h.ev.timeout == 0 && h.ev.left_error == PSNR_PAIR_E_NONE);
    CHECK(h.st.peer_gone && h.frames_done == 100 + 2 && h.gap_ms < 1000);
    printf("peer left: PEER_LEFT through the goodbye, %d frames played\n", h.frames_done);
}

int main(int argc, char** argv)
{
    int port;
    CHECK(argc == 2);
    port = atoi(argv[1]);
    normal(port, PSNR_PAIR_DIRECT_ONLY, PSNR_PAIR_PATH_DIRECT, 0, "direct");
    normal(port, PSNR_PAIR_RELAY_ONLY, PSNR_PAIR_PATH_RELAY, 2, "relay only");
    desync(port);
    lossy(port);
    silent(port);
    leaving(port);
    printf("native lockstep passed\n");
    return 0;
}
