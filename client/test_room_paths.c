/* Path changes of the room kit's links after they are up, against a real in-process server (server/client_kit_paths_test.go).
 * POSIX only: three members (a host and two joiners) on threads of one process, and test_path_shim.h cuts one member's direct
 * datagrams per direction (link with -Wl,--wrap=sendto -Wl,--wrap=recvfrom). Every member broadcasts 50 datagrams a second.
 * Usage: test_room_paths PORT [SCENARIO]
 *
 *   both      All six directed links up on direct, then the host's direct datagrams are dropped both ways for 6.5 s. The four
 *             links to and from the host move to the relay within FAILOVER_LIMIT_MS, the two joiners stay direct with each
 *             other, datagrams keep flowing on all six, and the host's links are back on direct within RETURN_LIMIT_MS of the
 *             path opening again.
 *   oneway    The same with only the host's direct sends dropped.
 *   start     The second joiner's direct sends are dropped from the start (fallback_ms 1000): its links must never report
 *             the direct path while it works one way only, datagrams flow on all six links, and once direct works both ways
 *             its links move to it within RETURN_LIMIT_MS.
 * With no SCENARIO all three run in this order. */
#include "psnr_room.h"

#include <pthread.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "test_path_shim.h"

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define N 3
#define FAILOVER_LIMIT_MS 5000   /* the kit: 3.5 s without a direct round trip (psnr_room.h); 1.5 s more for a loaded machine */
#define RETURN_LIMIT_MS 3000     /* the kit: one ping interval and a round trip */
#define OUTAGE_MS 6500
#define SEND_EVERY_MS 20
#define FLOW 20
#define FLOW_LIMIT_MS 3000

static int port;
static const char* names[N] = { "rpaths-host", "rpaths-one", "rpaths-two" };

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

static const char* link_name(int link)
{
    switch (link) {
    case PSNR_ROOM_LINK_CONNECTING: return "connecting";
    case PSNR_ROOM_LINK_DIRECT: return "direct";
    case PSNR_ROOM_LINK_RELAY: return "relay";
    case PSNR_ROOM_LINK_INCOMPATIBLE: return "incompatible";
    default: return "none";
    }
}

/* ---- the members ------------------------------------------------------------------------------------------------------- */

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
static char shared_code[PSNR_ROOMKIT_CODE_LEN + 1];
static uint16_t ids[N];            /* each member's id, once it is in the room */
static int stop_all;

typedef struct {
    int idx, fallback_ms;
    pthread_t th;
    /* written by the member's thread under mu */
    int state, error, bad;
    int link[N];                   /* this member's view of its link to member i */
    long got[N];                   /* datagrams received from member i */
    int path_ev[N], path_last[N];  /* PSNR_ROOM_EV_MEMBER_PATH events about member i, and the last one's path */
} member;

static member mem[N];

static int slot_of(uint16_t id)
{
    int i;
    for (i = 0; i < N; i++) if (ids[i] == id) return i;
    return -1;
}

static void* run_member(void* arg)
{
    member* me = (member*)arg;
    psnr_room_config cfg;
    psnr_room_kit* r;
    uint8_t out[16], buf[256];
    uint32_t seq = 0;
    long next_send = 0;
    int state;
    shim_player(me->idx);
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)port;
    snprintf(cfg.title, sizeof(cfg.title), "RPATHS-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", names[me->idx]);
    cfg.role = me->idx == 0 ? PSNR_ROOM_HOST : PSNR_ROOM_JOIN;
    cfg.max_members = N;
    cfg.fallback_ms = me->fallback_ms;
    cfg.timeout_ms = 20000;
    memset(cfg.compat_key, 0x52, sizeof(cfg.compat_key));
    if (me->idx != 0) {
        struct timespec until;
        pthread_mutex_lock(&mu);
        clock_gettime(CLOCK_REALTIME, &until);
        until.tv_sec += 30;
        while (!shared_code[0] && pthread_cond_timedwait(&cv, &mu, &until) == 0) {}
        if (!shared_code[0]) { pthread_mutex_unlock(&mu); fail(names[me->idx], "the host published no code within 30 s"); }
        snprintf(cfg.code, sizeof(cfg.code), "%s", shared_code);
        pthread_mutex_unlock(&mu);
    }
    r = psnr_room_start(&cfg);
    CHECK(r != NULL);
    state = psnr_room_wait(r, 20000);
    if (state != PSNR_ROOM_IN_ROOM) fail(names[me->idx], "not in the room: %s", psnr_room_error_text(psnr_room_error(r)));
    pthread_mutex_lock(&mu);
    me->state = state;
    ids[me->idx] = psnr_room_my_id(r);
    if (me->idx == 0) snprintf(shared_code, sizeof(shared_code), "%s", psnr_room_code(r));
    pthread_cond_broadcast(&cv);
    pthread_mutex_unlock(&mu);

    while (state == PSNR_ROOM_IN_ROOM && !__atomic_load_n(&stop_all, __ATOMIC_SEQ_CST)) {
        psnr_room_event ev;
        uint16_t from = 0;
        long now = ms_now();
        int n, i;
        if (now >= next_send) {
            memset(out, 0, sizeof(out));
            out[0] = 'R';
            out[1] = (uint8_t)me->idx;
            psnr_put32(out + 2, seq++);
            if (psnr_room_broadcast(r, out, sizeof(out)) < 0) break;
            next_send = now + SEND_EVERY_MS;
        }
        n = psnr_room_recv(r, &from, buf, sizeof(buf), 5);
        if (n < 0) break;
        pthread_mutex_lock(&mu);
        while (psnr_room_next_event(r, &ev)) {
            int s = slot_of(ev.member_id);
            if (ev.type != PSNR_ROOM_EV_MEMBER_PATH) continue;
            if (s < 0 || s == me->idx || (ev.path != PSNR_ROOM_LINK_DIRECT && ev.path != PSNR_ROOM_LINK_RELAY)) { me->bad++; continue; }
            me->path_ev[s]++;
            me->path_last[s] = ev.path;
        }
        if (n > 0) {
            int s = slot_of(from);
            if (n == (int)sizeof(out) && buf[0] == 'R' && s >= 0 && s != me->idx && buf[1] == (uint8_t)s) me->got[s]++;
            else me->bad++;
        }
        for (i = 0; i < N; i++) {
            psnr_room_member info;
            if (i == me->idx) continue;
            me->link[i] = ids[i] && psnr_room_member_info_by_id(r, ids[i], &info) ? info.link : -1;
        }
        me->state = state = psnr_room_state(r);
        me->error = psnr_room_error(r);
        pthread_mutex_unlock(&mu);
    }
    pthread_mutex_lock(&mu);
    me->state = psnr_room_state(r);
    me->error = psnr_room_error(r);
    pthread_mutex_unlock(&mu);
    while (!__atomic_load_n(&stop_all, __ATOMIC_SEQ_CST)) usleep(5000);
    psnr_room_close(r);
    return NULL;
}

static void start_all(int fallback_ms)
{
    int i;
    pthread_mutex_lock(&mu);
    shared_code[0] = 0;
    memset(ids, 0, sizeof(ids));
    pthread_mutex_unlock(&mu);
    __atomic_store_n(&stop_all, 0, __ATOMIC_SEQ_CST);
    for (i = 0; i < N; i++) {
        memset(&mem[i], 0, sizeof(mem[i]));
        mem[i].idx = i;
        mem[i].fallback_ms = fallback_ms;
        mem[i].state = -1;
        CHECK(pthread_create(&mem[i].th, NULL, run_member, &mem[i]) == 0);
    }
}

static void stop_all_members(void)
{
    int i;
    __atomic_store_n(&stop_all, 1, __ATOMIC_SEQ_CST);
    for (i = 0; i < N; i++) CHECK(pthread_join(mem[i].th, NULL) == 0);
    shim_clear();
    for (i = 0; i < N; i++) CHECK(mem[i].bad == 0);
}

/* A copy of every member's view, taken under the lock. */
typedef struct { int state[N], error[N], link[N][N]; long got[N][N]; } view;

static void look(view* v)
{
    int i, j;
    pthread_mutex_lock(&mu);
    for (i = 0; i < N; i++) {
        v->state[i] = mem[i].state;
        v->error[i] = mem[i].error;
        for (j = 0; j < N; j++) { v->link[i][j] = mem[i].link[j]; v->got[i][j] = mem[i].got[j]; }
    }
    pthread_mutex_unlock(&mu);
}

static void describe(const view* v, char* out, size_t cap)
{
    int i, j;
    size_t k = 0;
    out[0] = 0;
    for (i = 0; i < N; i++)
        for (j = 0; j < N; j++)
            if (i != j && k < cap)
                k += (size_t)snprintf(out + k, cap - k, "%s%d->%d %s (got %ld)", k ? ", " : "", i, j, link_name(v->link[i][j]), v->got[i][j]);
}

/* Members still entering are -1; one that has FAILED ends the test. */
static void require_in_room(const char* label, const view* v)
{
    int i;
    for (i = 0; i < N; i++)
        if (v->state[i] == PSNR_ROOM_FAILED) fail(label, "member %d left IN_ROOM: %s", i, psnr_room_error_text(v->error[i]));
}

/* 1 if the link i->j involves the member `who` (either end). */
static int touches(int i, int j, int who) { return i == who || j == who; }

/* Waits until every link touching `who` reports want (the others: other_want, or anything if 0). Returns the time it took,
 * or -1 after wait_ms. Sets *other_broke if a link not touching who left other_want meanwhile. */
static long wait_links(const char* label, int who, int want, int other_want, long since, long wait_ms, int* other_broke)
{
    for (;;) {
        view v;
        int i, j, all = 1;
        long now = ms_now();
        look(&v);
        require_in_room(label, &v);
        for (i = 0; i < N; i++)
            for (j = 0; j < N; j++) {
                if (i == j) continue;
                if (touches(i, j, who)) { if (v.link[i][j] != want) all = 0; }
                else if (other_want && v.link[i][j] != other_want) { if (other_broke) *other_broke = 1; all = 0; }
            }
        if (all) return now - since;
        if (now - since > wait_ms) return -1;
        usleep(2000);
    }
}

/* Waits for FLOW more datagrams on each of the six directed links; 1 if they came within FLOW_LIMIT_MS. */
static int wait_flow(const char* label, long* least)
{
    view v0;
    long t0 = ms_now();
    look(&v0);
    for (;;) {
        view v;
        int i, j;
        long lo = -1;
        look(&v);
        require_in_room(label, &v);
        for (i = 0; i < N; i++)
            for (j = 0; j < N; j++)
                if (i != j && (lo < 0 || v.got[i][j] - v0.got[i][j] < lo)) lo = v.got[i][j] - v0.got[i][j];
        *least = lo;
        if (lo >= FLOW) return 1;
        if (ms_now() - t0 > FLOW_LIMIT_MS) return 0;
        usleep(5000);
    }
}

static void report(const char* label, const char* what, long waited)
{
    view v;
    char text[1024];
    look(&v);
    describe(&v, text, sizeof(text));
    fail(label, "%s %ld ms after the change: %s (dropped direct datagrams: %ld/%ld/%ld)", what, waited, text, shim_dropped(0),
         shim_dropped(1), shim_dropped(2));
}

static void wait_linked(const char* label, int need_direct)
{
    long t;
    if (need_direct) {
        long least;
        t = wait_links(label, 0, PSNR_ROOM_LINK_DIRECT, PSNR_ROOM_LINK_DIRECT, ms_now(), 25000, NULL);
        if (t < 0) report(label, "the links did not come up on direct", 25000);
        if (!wait_flow(label, &least)) report(label, "no datagrams on every link", FLOW_LIMIT_MS);
    }
}

/* Every link touching `who` had at least `least` MEMBER_PATH events, the last one to direct; the others had none. */
static void check_path_events(const char* label, int who, int least)
{
    int i, j;
    for (i = 0; i < N; i++)
        for (j = 0; j < N; j++) {
            if (i == j) continue;
            if (touches(i, j, who) ? mem[i].path_ev[j] < least || mem[i].path_last[j] != PSNR_ROOM_LINK_DIRECT : mem[i].path_ev[j] != 0)
                fail(label, "member %d saw %d MEMBER_PATH events about member %d, the last to %s", i, mem[i].path_ev[j], j,
                     link_name(mem[i].path_last[j]));
        }
}

/* The host's direct datagrams are cut (both ways, or its sends only) once every link is up on direct. */
static void cut_after_linked(const char* label, int both_ways)
{
    long t_cut, t_open, fo, back, least, total = 0;
    int broke = 0;
    start_all(6000);
    wait_linked(label, 1);

    t_cut = ms_now();
    shim_set(0, 1, both_ways);
    fo = wait_links(label, 0, PSNR_ROOM_LINK_RELAY, PSNR_ROOM_LINK_DIRECT, t_cut, FAILOVER_LIMIT_MS + 3000, &broke);
    if (fo < 0) {
        long l2 = 0;
        int flowing = wait_flow(label, &l2);
        fprintf(stderr, "%s: after the cut the least-served link received %ld datagrams in %d ms (flowing: %s)\n", label, l2,
                FLOW_LIMIT_MS, flowing ? "yes" : "no");
        report(label, "the host's links are not all on the relay", FAILOVER_LIMIT_MS + 3000);
    }
    if (fo > FAILOVER_LIMIT_MS) fail(label, "the host's links were on the relay after %ld ms, over the %d ms limit", fo, FAILOVER_LIMIT_MS);
    if (broke) report(label, "the joiners' own link left direct", fo);
    if (!wait_flow(label, &least)) report(label, "not every link carries datagrams on the relay", FLOW_LIMIT_MS);
    total = least;
    if (both_ways) {
        while (ms_now() - t_cut < OUTAGE_MS) {
            if (!wait_flow(label, &least)) report(label, "the flow stopped during the outage", FLOW_LIMIT_MS);
            total += least;
        }
        if (wait_links(label, 0, PSNR_ROOM_LINK_RELAY, PSNR_ROOM_LINK_DIRECT, ms_now(), 0, &broke) < 0 || broke)
            report(label, "the links changed during the outage", ms_now() - t_cut);
    }

    t_open = ms_now();
    shim_clear();
    back = wait_links(label, 0, PSNR_ROOM_LINK_DIRECT, PSNR_ROOM_LINK_DIRECT, t_open, RETURN_LIMIT_MS + 3000, NULL);
    if (back < 0) report(label, "the host's links are not back on direct", RETURN_LIMIT_MS + 3000);
    if (back > RETURN_LIMIT_MS) fail(label, "back on direct after %ld ms, over the %d ms limit", back, RETURN_LIMIT_MS);
    if (!wait_flow(label, &least)) report(label, "back on direct, but not every link carries datagrams", FLOW_LIMIT_MS);
    stop_all_members();
    check_path_events(label, 0, 2);
    printf("%s: the host's 4 links on the relay after %ld ms (limit %d), the joiners' link stayed direct, at least %ld datagrams on every link%s, direct again after %ld ms (limit %d), MEMBER_PATH both times\n",
           label, fo, FAILOVER_LIMIT_MS, total, both_ways ? " during the outage" : "", back, RETURN_LIMIT_MS);
}

/* The second joiner's direct sends are lost from the start: its direct path works one way only (to it). */
static void cut_from_start(void)
{
    const char* label = "one way from the start";
    long t, t_open, back, least = 0;
    int saw_direct = 0, flowing;
    shim_set(2, 1, 0);
    start_all(1000);
    t = ms_now();
    /* every link up (relay or direct), for 25 s at most */
    for (;;) {
        view v;
        int i, j, up = 1;
        look(&v);
        for (i = 0; i < N; i++)
            for (j = 0; j < N; j++)
                if (i != j && v.link[i][j] != PSNR_ROOM_LINK_DIRECT && v.link[i][j] != PSNR_ROOM_LINK_RELAY) up = 0;
        if (up) break;
        if (ms_now() - t > 25000) report(label, "the links did not come up", 25000);
        usleep(5000);
    }
    t = ms_now();
    while (ms_now() - t < 2000) {   /* for two seconds no link of member 2 may report direct */
        view v;
        int i;
        look(&v);
        require_in_room(label, &v);
        for (i = 0; i < 2; i++) if (v.link[i][2] == PSNR_ROOM_LINK_DIRECT || v.link[2][i] == PSNR_ROOM_LINK_DIRECT) saw_direct = 1;
        usleep(2000);
    }
    flowing = wait_flow(label, &least);
    if (saw_direct || !flowing) {
        view v;
        char text[1024];
        look(&v);
        describe(&v, text, sizeof(text));
        fail(label, "while only datagrams to member 2 arrive directly: a link of member 2 reported direct: %s; least-served link "
             "received %ld datagrams in %d ms (flowing: %s): %s", saw_direct ? "yes" : "no", least, FLOW_LIMIT_MS,
             flowing ? "yes" : "no", text);
    }
    t_open = ms_now();
    shim_clear();
    back = wait_links(label, 2, PSNR_ROOM_LINK_DIRECT, PSNR_ROOM_LINK_DIRECT, t_open, RETURN_LIMIT_MS + 3000, NULL);
    if (back < 0) report(label, "member 2's links are not on direct once it works both ways", RETURN_LIMIT_MS + 3000);
    if (back > RETURN_LIMIT_MS) fail(label, "on direct after %ld ms, over the %d ms limit", back, RETURN_LIMIT_MS);
    {
        long l2;
        if (!wait_flow(label, &l2)) report(label, "on direct, but not every link carries datagrams", FLOW_LIMIT_MS);
    }
    stop_all_members();
    check_path_events(label, 2, 1);
    printf("%s: member 2's links stayed on the relay while direct worked one way, at least %ld datagrams on every link, direct after %ld ms (limit %d), MEMBER_PATH reported it\n",
           label, least, back, RETURN_LIMIT_MS);
}

int main(int argc, char** argv)
{
    const char* only = argc > 2 ? argv[2] : "";
    CHECK(argc == 2 || argc == 3);
    port = atoi(argv[1]);
    shim_server_port = port;
    if (!*only || strcmp(only, "both") == 0) cut_after_linked("both ways", 1);
    if (!*only || strcmp(only, "oneway") == 0) cut_after_linked("one way", 0);
    if (!*only || strcmp(only, "start") == 0) cut_from_start();
    printf("native room paths passed\n");
    return 0;
}
