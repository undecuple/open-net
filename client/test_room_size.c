/* Large rooms: N room-kit handles (2 to PSNR_ROOMKIT_MAX_MEMBERS) on threads of one process against a real in-process server
 * (server/client_room_size_test.go). POSIX only.
 * Usage: test_room_size PORT N fallback|relay [ASK]
 *
 * One member hosts an invite-only room of exactly N and the others join by its code. With ASK, the host asks for a room of
 * ASK (more than N) and the server, started with -max-room-members N, lowers it to N. Then:
 *   - every member reads the room's capacity N from psnr_room_max_members (ROOM_JOINED's max), never the host's ask;
 *   - all N * (N - 1) directed links come up, DIRECT on loopback in fallback mode, RELAY in relay-only mode, and every member
 *     saw MEMBER_LINKED once for each other member;
 *   - one more player's join is refused with PSNR_ROOM_E_FULL (the server's ROOM_FULL), and nobody sees it join;
 *   - every member sends one datagram to each other member and one broadcast, and each arrives, intact, at its receiver;
 *   - one member (not the host) leaves: every other member sees MEMBER_LEFT, the owner stays, the N - 1 left keep all their
 *     links on the same path, and the same exchange works among them.
 * A datagram can be lost even on loopback, so a sender repeats what a receiver still misses every RESEND_MS (bounded by
 * EXCHANGE_LIMIT_MS); the number of repeats is printed. The time from the code being published to all N in
 * the room, and from the last member's entry to every link up, are printed for the Go test to log. */
#include "psnr_room.h"

#include <pthread.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define MAXN PSNR_ROOMKIT_MAX_MEMBERS
#define ENTER_LIMIT_MS 30000
#define LINK_LIMIT_MS 30000
#define EXCHANGE_LIMIT_MS 20000
#define LEAVE_LIMIT_MS 20000
#define RESEND_MS 500
#define PACE_US 1000
#define LEAVER 1                     /* the member that leaves: a joiner, so the owner stays */

enum { S_START, S_LINK, S_EXCH1, S_LEAVE, S_EXCH2, S_FINISH };

typedef struct {
    int idx;
    pthread_t th;
    psnr_room_kit* room;
    /* written by the member's thread under mu */
    int in_room, linked, bad, closed;
    char first_bad[200];             /* what the first unexpected event or datagram was, for the failure message */
    int count, all_expected;         /* the member's roster as its own thread last read it: size, and all on the expected path */
    uint16_t owner;                  /* the owner it last saw */
    int linked_ev[MAXN];             /* MEMBER_LINKED events about member i */
    int joined_ev, left_ev[MAXN], owner_ev;
    unsigned char got[3][2][MAXN];   /* epoch 1 or 2, kind (0 directed, 1 broadcast), sender */
    int complete[3];
    long t_in;                       /* when this member entered the room */
    int rounds[3];                   /* rounds of each exchange this member sent */
} player;

static int g_port, g_n, g_ask, g_relay, g_expect;
static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static int stage;
static uint16_t ids[MAXN];
static char shared_code[PSNR_ROOMKIT_CODE_LEN + 1];
static player pl[MAXN];
static int resent;                   /* datagrams and broadcasts sent again because a receiver missed them */
static const uint8_t KEY[PSNR_ROOMKIT_KEY_LEN] = { 0x16, 0x10, 3, 4 };

static long ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long)ts.tv_sec * 1000L + (long)(ts.tv_nsec / 1000000L);
}

static int get_stage(void) { int s; pthread_mutex_lock(&mu); s = stage; pthread_mutex_unlock(&mu); return s; }
static void set_stage(int s) { pthread_mutex_lock(&mu); stage = s; pthread_mutex_unlock(&mu); }

/* Members in epoch e: everyone in epoch 1, everyone but LEAVER in epoch 2. */
static int in_epoch(int e, int idx) { return e == 1 || idx != LEAVER; }

static int slot_of(uint16_t id)   /* call with mu held */
{
    int i;
    for (i = 0; i < g_n; i++) if (ids[i] && ids[i] == id) return i;
    return -1;
}

static void config(psnr_room_config* cfg, const char* name)
{
    psnr_room_config_init(cfg);
    snprintf(cfg->host, sizeof(cfg->host), "127.0.0.1");
    cfg->port = (uint16_t)g_port;
    snprintf(cfg->title, sizeof(cfg->title), "RSIZE-TEST");
    snprintf(cfg->name, sizeof(cfg->name), "%s", name);
    cfg->relay = g_relay;
    cfg->max_members = g_ask;
    cfg->timeout_ms = ENTER_LIMIT_MS;
    memcpy(cfg->compat_key, KEY, sizeof(cfg->compat_key));
}

/* datagram: 'Z', epoch, kind, sender slot, receiver slot (0xFF for a broadcast), then 11 bytes that follow from them */
#define DG_LEN 16
static void fill(uint8_t* b, int e, int kind, int from, int to)
{
    int i;
    b[0] = 'Z'; b[1] = (uint8_t)e; b[2] = (uint8_t)kind; b[3] = (uint8_t)from; b[4] = (uint8_t)to;
    for (i = 5; i < DG_LEN; i++) b[i] = (uint8_t)(i * 29 + e * 7 + kind * 3 + from * 11 + to);
}

static const char* stage_name(int s)
{
    static const char* const names[] = { "start", "link", "first exchange", "leave", "second exchange", "finish" };
    return s >= S_START && s <= S_FINISH ? names[s] : "?";
}

static const char* event_name(int type)
{
    switch (type) {
    case PSNR_ROOM_EV_MEMBER_JOINED: return "MEMBER_JOINED";
    case PSNR_ROOM_EV_MEMBER_LINKED: return "MEMBER_LINKED";
    case PSNR_ROOM_EV_MEMBER_INCOMPATIBLE: return "MEMBER_INCOMPATIBLE";
    case PSNR_ROOM_EV_MEMBER_LEFT: return "MEMBER_LEFT";
    case PSNR_ROOM_EV_OWNER_CHANGED: return "OWNER_CHANGED";
    case PSNR_ROOM_EV_ROOM_CLOSED: return "ROOM_CLOSED";
    case PSNR_ROOM_EV_MEMBER_PATH: return "MEMBER_PATH";
    default: return "an unknown event";
    }
}

/* Counts something unexpected and keeps a description of the first one (mu held). */
static void note_bad(player* p, const char* fmt, ...)
{
    if (p->bad++ == 0) {
        va_list ap;
        int n = snprintf(p->first_bad, sizeof(p->first_bad), "at stage %s: ", stage_name(stage));
        va_start(ap, fmt);
        if (n > 0 && (size_t)n < sizeof(p->first_bad)) vsnprintf(p->first_bad + n, sizeof(p->first_bad) - (size_t)n, fmt, ap);
        va_end(ap);
    }
}

/* The unexpected event ev, described (mu held). */
static void bad_event(player* p, const psnr_room_event* ev, int s)
{
    note_bad(p, "%s about member slot %d (id %u), path %d (want %d), reason %d", event_name(ev->type), s,
             (unsigned)ev->member_id, ev->path, g_expect, ev->reason);
}

static void on_datagram(player* p, uint16_t from_id, const uint8_t* b, int n)   /* mu held */
{
    uint8_t want[DG_LEN];
    int from = slot_of(from_id), e, kind, to;
    if (n != DG_LEN || from < 0 || from == p->idx || b[0] != 'Z') {
        note_bad(p, "a datagram of %d bytes from slot %d (id %u) starting 0x%02x", n, from, (unsigned)from_id, n > 0 ? b[0] : 0);
        return;
    }
    e = b[1]; kind = b[2]; to = kind ? -1 : b[4];
    if ((e != 1 && e != 2) || kind > 1 || b[3] != from || (kind == 0 && to != p->idx) || (kind == 1 && b[4] != 0xFF) ||
        !in_epoch(e, from) || !in_epoch(e, p->idx)) {
        note_bad(p, "a datagram from slot %d with header epoch %d, kind %d, from %d, to %d", from, e, kind, b[3], b[4]);
        return;
    }
    fill(want, e, kind, from, kind ? 0xFF : p->idx);
    if (memcmp(want, b, DG_LEN) != 0) {
        note_bad(p, "a datagram from slot %d (epoch %d, kind %d) whose body differs", from, e, kind);
        return;
    }
    p->got[e][kind][from] = 1;   /* repeats are expected: the exchange is resent until everyone has it */
}

static int has_all(const player* p, int e)   /* mu held */
{
    int i, k;
    for (i = 0; i < g_n; i++) {
        if (i == p->idx || !in_epoch(e, i)) continue;
        for (k = 0; k < 2; k++) if (!p->got[e][k][i]) return 0;
    }
    return 1;
}

static void drain(player* p)   /* mu held */
{
    psnr_room_event ev;
    while (psnr_room_next_event(p->room, &ev)) {
        int s = slot_of(ev.member_id);
        switch (ev.type) {
        case PSNR_ROOM_EV_MEMBER_JOINED:
            p->joined_ev++;
            break;
        case PSNR_ROOM_EV_MEMBER_LINKED:
            if (s < 0 || s == p->idx || ev.path != g_expect) bad_event(p, &ev, s);
            else p->linked_ev[s]++;
            break;
        case PSNR_ROOM_EV_MEMBER_LEFT:
            if (s < 0) bad_event(p, &ev, s);
            else p->left_ev[s]++;
            break;
        case PSNR_ROOM_EV_OWNER_CHANGED:
            p->owner_ev++;
            break;
        case PSNR_ROOM_EV_MEMBER_PATH:   /* nothing changes paths on loopback */
        case PSNR_ROOM_EV_MEMBER_INCOMPATIBLE:
        case PSNR_ROOM_EV_ROOM_CLOSED:
        default:
            bad_event(p, &ev, s);
            break;
        }
    }
}

/* every remaining member is listed and on the expected path */
static int links_ok(const player* p, int expect_count)   /* mu held */
{
    psnr_room_member m;
    int i;
    if (psnr_room_member_count(p->room) != expect_count) return 0;
    for (i = 0; i < expect_count; i++)
        if (!psnr_room_member_info(p->room, i, &m) || m.link != g_expect || slot_of(m.member_id) < 0) return 0;
    return 1;
}

/* One round of this member's part of exchange e: a datagram to each member still missing it, and the broadcast while any
 * member misses that (the test reads the receivers' records; a game would need acks). Sends are paced PACE_US apart, as a
 * game's are spread over a frame. */
static void send_round(player* p, int e)
{
    uint8_t b[DG_LEN];
    int i, sent, need_dir[MAXN], need_bc = 0;
    pthread_mutex_lock(&mu);
    for (i = 0; i < g_n; i++) {
        need_dir[i] = i != p->idx && in_epoch(e, i) && !pl[i].got[e][0][p->idx];
        if (i != p->idx && in_epoch(e, i) && !pl[i].got[e][1][p->idx]) need_bc = 1;
    }
    p->rounds[e]++;
    pthread_mutex_unlock(&mu);
    for (i = 0; i < g_n; i++) {
        if (!need_dir[i]) continue;
        if (p->rounds[e] > 1) __atomic_add_fetch(&resent, 1, __ATOMIC_SEQ_CST);
        fill(b, e, 0, p->idx, i);
        CHECK(psnr_room_send(p->room, ids[i], b, DG_LEN) == 1);
        usleep(PACE_US);
    }
    if (!need_bc) return;
    if (p->rounds[e] > 1) __atomic_add_fetch(&resent, 1, __ATOMIC_SEQ_CST);
    fill(b, e, 1, p->idx, 0xFF);
    sent = psnr_room_broadcast(p->room, b, DG_LEN);
    CHECK(sent == (e == 1 ? g_n - 1 : g_n - 2));
}

static void* run_player(void* arg)
{
    player* p = (player*)arg;
    psnr_room_config cfg;
    char name[PSNR_ONLINE_ID_MAX + 1];
    long next_send[3] = { 0, 0, 0 };
    snprintf(name, sizeof(name), "size-%02d", p->idx);
    config(&cfg, name);
    if (p->idx == 0) {
        cfg.role = PSNR_ROOM_HOST;
    } else {
        long t = ms_now();
        cfg.role = PSNR_ROOM_JOIN;
        for (;;) {
            pthread_mutex_lock(&mu);
            if (shared_code[0]) { memcpy(cfg.code, shared_code, sizeof(cfg.code)); pthread_mutex_unlock(&mu); break; }
            pthread_mutex_unlock(&mu);
            CHECK(ms_now() - t < ENTER_LIMIT_MS);
            usleep(2000);
        }
    }
    p->room = psnr_room_start(&cfg);
    CHECK(p->room != NULL);
    if (psnr_room_wait(p->room, ENTER_LIMIT_MS) != PSNR_ROOM_IN_ROOM) {
        fprintf(stderr, "member %d: not in the room: %s\n", p->idx, psnr_room_error_text(psnr_room_error(p->room)));
        exit(1);
    }
    pthread_mutex_lock(&mu);
    ids[p->idx] = psnr_room_my_id(p->room);
    if (psnr_room_max_members(p->room) != g_n) {
        fprintf(stderr, "member %d: room capacity %d, want %d (the host asked for %d)\n", p->idx, psnr_room_max_members(p->room), g_n, g_ask);
        exit(1);
    }
    p->t_in = ms_now();
    p->in_room = 1;
    if (p->idx == 0) {
        CHECK(strlen(psnr_room_code(p->room)) == PSNR_ROOMKIT_CODE_LEN && psnr_room_is_owner(p->room));
        memcpy(shared_code, psnr_room_code(p->room), sizeof(shared_code));
    }
    pthread_mutex_unlock(&mu);

    for (;;) {
        uint8_t buf[256];
        uint16_t from = 0;
        int st = get_stage(), n, e;
        if (st >= S_FINISH) break;
        if (p->idx == LEAVER && st >= S_LEAVE) {
            psnr_room_close(p->room);
            pthread_mutex_lock(&mu);
            p->room = NULL;
            p->closed = 1;
            pthread_mutex_unlock(&mu);
            return NULL;
        }
        n = psnr_room_recv(p->room, &from, buf, sizeof(buf), 5);
        CHECK(n >= 0 && psnr_room_state(p->room) == PSNR_ROOM_IN_ROOM);
        pthread_mutex_lock(&mu);
        drain(p);
        if (n > 0) on_datagram(p, from, buf, n);
        p->count = psnr_room_member_count(p->room);
        p->all_expected = links_ok(p, p->count);
        p->owner = psnr_room_owner_id(p->room);
        if (st == S_LINK && !p->linked && p->count == g_n - 1 && p->all_expected) p->linked = 1;
        e = st == S_EXCH1 ? 1 : st == S_EXCH2 ? 2 : 0;
        if (e && !p->complete[e] && has_all(p, e)) p->complete[e] = 1;
        pthread_mutex_unlock(&mu);
        /* Resend until the conductor moves on: a receiver may still be missing this sender's copy. */
        if (e && ms_now() >= next_send[e]) { send_round(p, e); next_send[e] = ms_now() + RESEND_MS; }
    }
    psnr_room_close(p->room);
    pthread_mutex_lock(&mu);
    p->room = NULL;
    p->closed = 1;
    pthread_mutex_unlock(&mu);
    return NULL;
}

/* Waits until test(i) holds for every member in epoch e; returns ms waited, or exits after limit_ms. */
typedef int (*member_test)(const player* p, int e);
static int t_in_room(const player* p, int e) { (void)e; return p->in_room; }
static int t_all_linked(const player* p, int e) { (void)e; return p->linked; }
static int t_complete(const player* p, int e) { return p->complete[e]; }
static int t_saw_leave(const player* p, int e)
{
    (void)e;
    return p->left_ev[LEAVER] == 1 && p->count == g_n - 2 && p->all_expected;
}

static long wait_all(const char* what, member_test test, int e, long limit_ms)
{
    long t0 = ms_now();
    for (;;) {
        int i, all = 1, missing = -1;
        pthread_mutex_lock(&mu);
        for (i = 0; i < g_n; i++) {
            if (!in_epoch(e ? e : 1, i)) continue;
            if (pl[i].bad) {
                fprintf(stderr, "member %d: %d unexpected events or datagrams; the first %s\n", i, pl[i].bad, pl[i].first_bad);
                pthread_mutex_unlock(&mu);
                exit(1);
            }
            if (!test(&pl[i], e)) { all = 0; missing = i; }
        }
        pthread_mutex_unlock(&mu);
        if (all) return ms_now() - t0;
        if (ms_now() - t0 > limit_ms) { fprintf(stderr, "%s: member %d not there after %ld ms\n", what, missing, limit_ms); exit(1); }
        usleep(2000);
    }
}

/* The (N+1)th player: refused with ROOM_FULL, and the room's members do not hear of it. */
static void one_too_many(void)
{
    psnr_room_config cfg;
    psnr_room_kit* r;
    int i;
    config(&cfg, "size-extra");
    cfg.role = PSNR_ROOM_JOIN;
    pthread_mutex_lock(&mu);
    memcpy(cfg.code, shared_code, sizeof(cfg.code));
    pthread_mutex_unlock(&mu);
    r = psnr_room_start(&cfg);
    CHECK(r != NULL);
    CHECK(psnr_room_wait(r, ENTER_LIMIT_MS) == PSNR_ROOM_FAILED);
    if (psnr_room_error(r) != PSNR_ROOM_E_FULL) {
        fprintf(stderr, "the extra join failed with \"%s\", not \"the room is full\"\n", psnr_room_error_text(psnr_room_error(r)));
        exit(1);
    }
    psnr_room_close(r);
    usleep(300000);   /* a MEMBER_JOINED push would have arrived by now */
    pthread_mutex_lock(&mu);
    /* every member heard of each other member once (the room's list on entry, then pushes), and of nobody more */
    for (i = 0; i < g_n; i++) CHECK(pl[i].joined_ev == g_n - 1 && pl[i].count == g_n - 1 && pl[i].all_expected);
    pthread_mutex_unlock(&mu);
}

int main(int argc, char** argv)
{
    const char* label;
    long t_start, t_code, t_last_in, t_linked, t_x1, t_leave, t_x2;
    int i, j;
    if (argc != 4 && argc != 5) { fprintf(stderr, "usage: test_room_size PORT N fallback|relay [ASK]\n"); return 2; }
    g_port = atoi(argv[1]);
    g_n = atoi(argv[2]);
    g_ask = argc == 5 ? atoi(argv[4]) : g_n;
    CHECK(g_n >= 3 && g_n <= MAXN && g_ask >= g_n && g_ask <= MAXN);
    if (strcmp(argv[3], "relay") == 0) { g_relay = PSNR_ROOM_RELAY_ONLY; g_expect = PSNR_ROOM_LINK_RELAY; label = "relay only"; }
    else { CHECK(strcmp(argv[3], "fallback") == 0); g_relay = PSNR_ROOM_RELAY_FALLBACK; g_expect = PSNR_ROOM_LINK_DIRECT; label = "fallback"; }

    t_start = ms_now();
    for (i = 0; i < g_n; i++) {
        pl[i].idx = i;
        CHECK(pthread_create(&pl[i].th, NULL, run_player, &pl[i]) == 0);
    }
    wait_all("in the room", t_in_room, 0, ENTER_LIMIT_MS);   /* every member: the host first, the others by its code */
    pthread_mutex_lock(&mu);
    t_code = pl[0].t_in;
    t_last_in = 0;
    for (i = 0; i < g_n; i++) if (pl[i].t_in > t_last_in) t_last_in = pl[i].t_in;
    pthread_mutex_unlock(&mu);
    printf("%s: the host asked for %d, every member read the room's capacity %d\n", label, g_ask, g_n);
    set_stage(S_LINK);
    wait_all("all links up", t_all_linked, 0, LINK_LIMIT_MS);
    t_linked = ms_now();
    pthread_mutex_lock(&mu);
    for (i = 0; i < g_n; i++)
        for (j = 0; j < g_n; j++)
            if (i != j) CHECK(pl[i].linked_ev[j] == 1);
    pthread_mutex_unlock(&mu);
    printf("%s: %d members, %d links %s; code to all in the room %ld ms, last entry to all linked %ld ms, start to all linked %ld ms\n",
           label, g_n, g_n * (g_n - 1), g_expect == PSNR_ROOM_LINK_RELAY ? "relay" : "direct", t_last_in - t_code,
           t_linked - t_last_in, t_linked - t_start);

    one_too_many();
    printf("%s: player %d refused: the room is full; nobody saw it join\n", label, g_n + 1);

    set_stage(S_EXCH1);
    t_x1 = wait_all("first exchange", t_complete, 1, EXCHANGE_LIMIT_MS);
    printf("%s: every member's datagram reached each other member, and every broadcast all %d others, intact (%ld ms, %d repeats)\n", label,
           g_n - 1, t_x1, __atomic_load_n(&resent, __ATOMIC_SEQ_CST));

    set_stage(S_LEAVE);
    t_leave = wait_all("leave seen", t_saw_leave, 2, LEAVE_LIMIT_MS);
    pthread_mutex_lock(&mu);
    for (i = 0; i < g_n; i++) {
        if (i == LEAVER) continue;
        CHECK(pl[i].owner_ev == 0 && pl[i].owner == ids[0]);
        for (j = 0; j < g_n; j++) if (j != i && j != LEAVER) CHECK(pl[i].linked_ev[j] == 1 && pl[i].left_ev[j] == 0);
    }
    pthread_mutex_unlock(&mu);
    set_stage(S_EXCH2);
    t_x2 = wait_all("second exchange", t_complete, 2, EXCHANGE_LIMIT_MS);
    printf("%s: one member left, MEMBER_LEFT reached the other %d, their %d links stayed %s and carried the exchange again (%ld ms, %ld ms, %d repeats in all)\n",
           label, g_n - 1, (g_n - 1) * (g_n - 2), g_expect == PSNR_ROOM_LINK_RELAY ? "relay" : "direct", t_leave, t_x2,
           __atomic_load_n(&resent, __ATOMIC_SEQ_CST));

    set_stage(S_FINISH);
    for (i = 0; i < g_n; i++) CHECK(pthread_join(pl[i].th, NULL) == 0);
    for (i = 0; i < g_n; i++) {
        if (pl[i].bad) {
            fprintf(stderr, "member %d: %d unexpected events or datagrams; the first %s\n", i, pl[i].bad, pl[i].first_bad);
            exit(1);
        }
        CHECK(pl[i].closed);
    }
    printf("native room size passed\n");
    return 0;
}
