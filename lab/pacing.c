/*
 * pacing - the probe pacing scenario of the NAT lab (lab/README.md, "Probe pacing"). It runs the real pair and room kits
 * against a real server on loopback and records when each kit sends a PROBE to the server's UDP port and when the
 * PROBE_REPLY comes back. A test-side shim (the GNU linker's --wrap of sendto and recvfrom, as in client/test_path_shim.h)
 * loses chosen probes and, for the symmetric model, every direct datagram between the players. lab/pacing.py builds it,
 * starts the server, reads the events and checks them; this program checks nothing itself.
 *
 *   pacing PORT SCENARIO [JITTER SEED]
 *
 *   deadline   a pair host and a room host, every probe lost: each retries until its setup deadline and fails
 *   loss3      a pair host and a room host, the first three probes lost: the time to the first reply
 *   refresh    a pair host and a room host stay in their rooms for REFRESH_RUN_MS: the keep-alive probes
 *   cone       a pair host and guest with the direct path open (on loopback, the lab's samelan setup is the same)
 *   symmetric  a pair host and guest, every direct datagram between them lost: the endpoint the server saw is useless
 *   burst      BURST_PLAYERS pair hosts started together, every probe lost: how the probes bunch up at the server
 *
 * Output: one line per event, "ev T_MS PLAYER KIND [DETAIL]", T_MS from the scenario's start, sorted by time.
 * JITTER (a fraction) and SEED drive lab_setup_ms and lab_refresh_ms, which only the jittered build of the kits calls
 * (pacing.py --compare rewrites the kits' two probe timer lines in a copy; the kits in client/ are never changed).
 * Linux only: the wrap needs GNU ld or lld.
 */
#include "../client/psnr.h"
#include "../client/psnr_pair.h"
#include "../client/psnr_room.h"

#include <ctype.h>
#include <netinet/in.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <time.h>

#define MAX_PLAYERS 8
#define BURST_PLAYERS 8
#define REFRESH_RUN_MS 40000   /* the setup probe, then two keep-alive intervals, jittered ones too (2 x 18.75 s) */
#define TWO_PLAYER_RUN_MS 20000
#define SETUP_RUN_MS 9000      /* past the 5 s setup deadline */
#define MAX_EVENTS 4096
#define TITLE "PACING-LAB"

enum { KIT_PAIR, KIT_ROOM };

/* ---- events ------------------------------------------------------------------------------------------------------------ */

typedef struct { long t; int seq, player; char kind[12]; char detail[64]; } event;

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
static event events[MAX_EVENTS];
static int n_events;
static long epoch;

static long ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long)ts.tv_sec * 1000L + (long)(ts.tv_nsec / 1000000L);
}

static void note(int player, const char* kind, const char* detail)
{
    long t = ms_now() - epoch;
    pthread_mutex_lock(&mu);
    if (n_events < MAX_EVENTS) {
        event* e = &events[n_events++];
        e->t = t;
        e->seq = n_events;
        e->player = player;
        snprintf(e->kind, sizeof(e->kind), "%s", kind);
        snprintf(e->detail, sizeof(e->detail), "%s", detail ? detail : "");
    }
    pthread_mutex_unlock(&mu);
}

/* ---- the shim ---------------------------------------------------------------------------------------------------------- */

ssize_t __real_sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen);
ssize_t __real_recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen);
ssize_t __wrap_sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen);
ssize_t __wrap_recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen);

static int server_port;
static int cut_direct;                     /* the symmetric model: direct datagrams between players are lost */
static __thread int me = -1;               /* this thread's player */
static int drop_left[MAX_PLAYERS];         /* probes still to lose: -1 for all of them */

static int port_of(const struct sockaddr* sa)
{
    if (!sa || sa->sa_family != AF_INET) return -1;
    return ntohs(((const struct sockaddr_in*)(const void*)sa)->sin_port);
}

ssize_t __wrap_sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen)
{
    const unsigned char* b = (const unsigned char*)buf;
    int port = port_of(to);
    if (me >= 0 && port == server_port && n == PSNR_UDP_PROBE_LEN && memcmp(b, "PSNR", 4) == 0 && b[4] == 0x01) {
        int left = __atomic_load_n(&drop_left[me], __ATOMIC_SEQ_CST), lose = left != 0;
        if (left > 0) __atomic_sub_fetch(&drop_left[me], 1, __ATOMIC_SEQ_CST);   /* only this player's thread sends as it */
        note(me, "probe", lose ? "lost" : "sent");
        if (lose) return (ssize_t)n;   /* lost on the way, as a datagram is */
    } else if (me >= 0 && cut_direct && port >= 0 && port != server_port) {
        return (ssize_t)n;
    }
    return __real_sendto(s, buf, n, flags, to, tolen);
}

ssize_t __wrap_recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen)
{
    for (;;) {
        socklen_t keep = fromlen ? *fromlen : 0;
        ssize_t r = __real_recvfrom(s, buf, cap, flags, from, fromlen);
        int port;
        uint8_t ip[4];
        uint16_t seen;
        if (r < 0 || me < 0) return r;
        port = port_of(from);
        if (port == server_port && psnr_probe_reply(buf, (size_t)r, ip, &seen)) note(me, "reply", NULL);
        if (!cut_direct || port < 0 || port == server_port) return r;
        if (fromlen) *fromlen = keep;   /* lost; read on: the kits' sockets are non-blocking */
    }
}

/* ---- the jittered timers (called only by the rewritten copy of the kits) ----------------------------------------------- */

static double jitter;
static unsigned seed;
static __thread uint32_t rng;

static double unit(void)   /* xorshift32, per player thread: [0, 1) */
{
    rng ^= rng << 13;
    rng ^= rng >> 17;
    rng ^= rng << 5;
    return (double)(rng >> 8) / (double)(1u << 24);
}

/* A setup retry: base times 1 - jitter to 1 + jitter. */
uint64_t lab_setup_ms(uint64_t base)
{
    return (uint64_t)((double)base * (1.0 + jitter * (2.0 * unit() - 1.0)) + 0.5);
}

/* A keep-alive: base times 1 to 1 + jitter, never sooner than base (docs/api.md: no more often than every 15 s). */
uint64_t lab_refresh_ms(uint64_t base)
{
    return (uint64_t)((double)base * (1.0 + jitter * unit()) + 0.5);
}

/* ---- players ----------------------------------------------------------------------------------------------------------- */

typedef struct { int idx, kit, guest, drop; long run_ms; } player;

static int n_players, done, released;
static char shared_code[PSNR_PAIR_CODE_LEN + 1];

static void wait_release(void)
{
    pthread_mutex_lock(&mu);
    while (!released) pthread_cond_wait(&cv, &mu);
    pthread_mutex_unlock(&mu);
}

static int all_done(void) { return __atomic_load_n(&done, __ATOMIC_SEQ_CST) >= n_players; }

static void finish(int* counted)
{
    if (!*counted) { __atomic_add_fetch(&done, 1, __ATOMIC_SEQ_CST); *counted = 1; }
}

static void run_pair(player* pl)
{
    psnr_pair_config cfg;
    psnr_pair* p;
    int last = -1, counted = 0;
    long until;
    psnr_pair_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)server_port;
    snprintf(cfg.title, sizeof(cfg.title), "%s", TITLE);
    snprintf(cfg.name, sizeof(cfg.name), "pace-%d", pl->idx);
    cfg.relay = PSNR_PAIR_RELAY_FALLBACK;
    cfg.timeout_ms = 60000;
    memset(cfg.compat_key, 0x5a, sizeof(cfg.compat_key));
    if (pl->guest) {
        size_t i;
        long give_up = ms_now() + 10000;
        cfg.role = PSNR_PAIR_GUEST;
        for (;;) {   /* the host publishes its invite code once its room exists */
            pthread_mutex_lock(&mu);
            if (shared_code[0]) {
                for (i = 0; i < sizeof(shared_code); i++) cfg.code[i] = (char)tolower((unsigned char)shared_code[i]);
                pthread_mutex_unlock(&mu);
                break;
            }
            pthread_mutex_unlock(&mu);
            if (ms_now() > give_up) { note(pl->idx, "failed", "no invite code from the host"); finish(&counted); return; }
            struct timespec ts = { 0, 5 * 1000000L };
            nanosleep(&ts, NULL);
        }
    }
    note(pl->idx, "start", pl->guest ? "pair-guest" : "pair-host");
    p = psnr_pair_start(&cfg);
    if (!p) { note(pl->idx, "failed", "start"); finish(&counted); return; }
    until = ms_now() + pl->run_ms;
    while (ms_now() < until) {
        int st = psnr_pair_step(p, 10);
        if (!pl->guest && psnr_pair_code(p)[0]) {
            pthread_mutex_lock(&mu);
            if (!shared_code[0]) snprintf(shared_code, sizeof(shared_code), "%s", psnr_pair_code(p));
            pthread_mutex_unlock(&mu);
        }
        if (st != last) {
            if (st == PSNR_PAIR_READY) {
                note(pl->idx, "ready", psnr_pair_path(p) == PSNR_PAIR_PATH_DIRECT ? "direct" : "relay");
                finish(&counted);
            } else if (st == PSNR_PAIR_FAILED) {
                note(pl->idx, "failed", psnr_pair_error_text(psnr_pair_error(p)));
                finish(&counted);
                break;
            } else if (st == PSNR_PAIR_WAITING_FOR_PEER) {
                note(pl->idx, "inroom", NULL);
            }
            last = st;
        }
        if (pl->run_ms != REFRESH_RUN_MS && all_done()) break;
    }
    finish(&counted);
    psnr_pair_close(p);
}

static void run_room(player* pl)
{
    psnr_room_config cfg;
    psnr_room_kit* r;
    psnr_room_event ev;
    int last = -1, counted = 0;
    long until;
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)server_port;
    snprintf(cfg.title, sizeof(cfg.title), "%s", TITLE);
    snprintf(cfg.name, sizeof(cfg.name), "pace-%d", pl->idx);
    cfg.role = PSNR_ROOM_HOST;
    memset(cfg.compat_key, 0x5a, sizeof(cfg.compat_key));
    note(pl->idx, "start", "room-host");
    r = psnr_room_start(&cfg);
    if (!r) { note(pl->idx, "failed", "start"); finish(&counted); return; }
    until = ms_now() + pl->run_ms;
    while (ms_now() < until) {
        int st = psnr_room_step(r, 10);
        while (psnr_room_next_event(r, &ev)) {}
        if (st != last) {
            if (st == PSNR_ROOM_IN_ROOM) {
                note(pl->idx, "inroom", NULL);
                finish(&counted);
            } else if (st == PSNR_ROOM_FAILED) {
                note(pl->idx, "failed", psnr_room_error_text(psnr_room_error(r)));
                finish(&counted);
                break;
            }
            last = st;
        }
        if (pl->run_ms != REFRESH_RUN_MS && all_done()) break;
    }
    finish(&counted);
    psnr_room_close(r);
}

static void* run_player(void* arg)
{
    player* pl = (player*)arg;
    me = pl->idx;
    rng = seed * 2654435761u + (uint32_t)pl->idx * 40503u + 1u;
    if (!rng) rng = 1;
    wait_release();
    if (pl->kit == KIT_PAIR) run_pair(pl);
    else run_room(pl);
    return NULL;
}

static int by_time(const void* a, const void* b)
{
    const event* x = (const event*)a;
    const event* y = (const event*)b;
    if (x->t != y->t) return x->t < y->t ? -1 : 1;
    return x->seq < y->seq ? -1 : x->seq > y->seq;
}

int main(int argc, char** argv)
{
    player pl[MAX_PLAYERS];
    pthread_t th[MAX_PLAYERS];
    const char* sc;
    int i;
    if (argc < 3) {
        fprintf(stderr, "usage: pacing PORT deadline|loss3|refresh|cone|symmetric|burst [JITTER SEED]\n");
        return 2;
    }
    server_port = atoi(argv[1]);
    sc = argv[2];
    if (argc > 4) { jitter = atof(argv[3]); seed = (unsigned)strtoul(argv[4], NULL, 10); }
    memset(pl, 0, sizeof(pl));
    if (!strcmp(sc, "deadline") || !strcmp(sc, "loss3") || !strcmp(sc, "refresh")) {
        int drop = !strcmp(sc, "deadline") ? -1 : !strcmp(sc, "loss3") ? 3 : 0;
        long run = !strcmp(sc, "refresh") ? REFRESH_RUN_MS : SETUP_RUN_MS;
        n_players = 2;
        pl[0] = (player){ 0, KIT_PAIR, 0, drop, run };
        pl[1] = (player){ 1, KIT_ROOM, 0, drop, run };
    } else if (!strcmp(sc, "cone") || !strcmp(sc, "symmetric")) {
        cut_direct = !strcmp(sc, "symmetric");
        n_players = 2;
        pl[0] = (player){ 0, KIT_PAIR, 0, 0, TWO_PLAYER_RUN_MS };
        pl[1] = (player){ 1, KIT_PAIR, 1, 0, TWO_PLAYER_RUN_MS };
    } else if (!strcmp(sc, "burst")) {
        n_players = BURST_PLAYERS;
        for (i = 0; i < n_players; i++) pl[i] = (player){ i, KIT_PAIR, 0, -1, SETUP_RUN_MS };
    } else {
        fprintf(stderr, "pacing: unknown scenario %s\n", sc);
        return 2;
    }
    for (i = 0; i < n_players; i++) {
        drop_left[i] = pl[i].drop;
        if (pthread_create(&th[i], NULL, run_player, &pl[i]) != 0) { fprintf(stderr, "pacing: no thread\n"); return 2; }
    }
    pthread_mutex_lock(&mu);
    epoch = ms_now();
    released = 1;
    pthread_cond_broadcast(&cv);
    pthread_mutex_unlock(&mu);
    for (i = 0; i < n_players; i++) pthread_join(th[i], NULL);
    qsort(events, (size_t)n_events, sizeof(events[0]), by_time);
    printf("scenario %s players %d jitter %.3f seed %u\n", sc, n_players, jitter, seed);
    for (i = 0; i < n_events; i++)
        printf("ev %ld %d %s%s%s\n", events[i].t, events[i].player, events[i].kind, events[i].detail[0] ? " " : "",
               events[i].detail);
    return 0;
}
