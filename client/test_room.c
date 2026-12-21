/* Four room-kit handles (and a fifth, incompatible one) in one process against a real in-process server (see
 * server/client_room_test.go). POSIX only: each member runs on its own thread, a conductor (main) moves them through stages.
 * Usage: test_room PORT
 *
 * Per relay mode (fallback, relay only): one hosts, three join by the code; all 12 directed links come up (DIRECT on loopback
 * in fallback mode, RELAY in relay-only mode); each member sends 50 datagrams to each other member and one broadcast; a fifth
 * member with another compat key is MEMBER_INCOMPATIBLE to the four and linked with none; one member leaves and the rest keep
 * working; the owner leaves, OWNER_CHANGED reaches the rest, and the last two still exchange datagrams.
 * Before that, with kits stepped in turn on the main thread: the server key (psnr_room_config::server_key) keeps players with
 * another key, or none, out of a room before they take a seat, by code, by ID and in a search; and a datagram of
 * PSNR_ROOMKIT_MAX_PAYLOAD bytes crosses intact on the direct path and through the server's relay, while one byte more is
 * refused. */
#include "psnr_room.h"

#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define PLAYERS 4
#define N_DIR 50              /* directed datagrams to each member in epoch 1 */
#define PACE_US 12000         /* one send per 12 ms per member: 4 members stay near 330/s, far under the server's per-address rate */

enum { S_START, S_LINK, S_EXCH, S_LEAVE, S_OWNER, S_FINISH };

typedef struct {
    int idx;
    const char* name;
    psnr_room_kit* room;
    int linked, leave_stage, left_room;
    int got[4];                       /* datagrams accepted per epoch */
    unsigned char seen[4][PLAYERS + 1][N_DIR + 1];   /* epoch, sender slot, seq (N_DIR = the broadcast) */
    uint16_t left_ids[8]; int left_n;
    uint16_t inc_ids[8]; int inc_n;
    uint16_t linked_ids[16]; int linked_n;
    uint16_t owner_new; int owner_changed_n;
    int closed_n;
    int sent_epoch[4], done_epoch[4];
} player;

static int g_port, g_relay, g_expect_link;
static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static int stage, linked_count, done_count[4], saw_incompat, intruder_ok, e_release, code_ready;
static uint16_t ids[PLAYERS + 1];     /* member ids: players 0..3, the intruder at 4 */
static char shared_code[PSNR_ROOMKIT_CODE_LEN + 1];
static const uint8_t KEY_A[PSNR_ROOMKIT_KEY_LEN] = { 1, 2, 3, 4, 5, 6, 7, 8 };
static const uint8_t KEY_B[PSNR_ROOMKIT_KEY_LEN] = { 1, 2, 3, 4, 5, 6, 7, 9 };

static int get_stage(void) { int s; pthread_mutex_lock(&mu); s = stage; pthread_mutex_unlock(&mu); return s; }
static void set_stage(int s) { pthread_mutex_lock(&mu); stage = s; pthread_mutex_unlock(&mu); }
static void bump(int* counter) { pthread_mutex_lock(&mu); (*counter)++; pthread_mutex_unlock(&mu); }

/* Waits until *counter >= target; 1 if it did within ms. */
static int wait_count(const int* counter, int target, int ms)
{
    int i, v = 0;
    for (i = 0; i < ms / 2; i++) {
        pthread_mutex_lock(&mu);
        v = *counter;
        pthread_mutex_unlock(&mu);
        if (v >= target) return 1;
        usleep(2000);
    }
    return 0;
}

static int in_epoch(int e, int idx) { return e == 1 ? idx < 4 : e == 2 ? idx < 3 : (idx == 1 || idx == 2); }
static int n_dir(int e) { return e == 1 ? N_DIR : 1; }
static int members_in(int e) { return e == 1 ? 4 : e == 2 ? 3 : 2; }

static size_t length_of(int e, int kind, int seq) { return 8 + (size_t)((seq * 37 + e * 11 + kind * 53) % 400); }

static void fill(uint8_t* b, int e, uint16_t sender, int kind, int seq)
{
    size_t n = length_of(e, kind, seq), i;
    b[0] = (uint8_t)e; b[1] = (uint8_t)(sender >> 8); b[2] = (uint8_t)sender; b[3] = (uint8_t)kind;
    psnr_put32(b + 4, (uint32_t)seq);
    for (i = 8; i < n; i++) b[i] = (uint8_t)(i * 13 + (size_t)seq * 31 + (size_t)e + (size_t)kind);
}

static int slot_of(uint16_t id)
{
    int i, s = -1;
    pthread_mutex_lock(&mu);
    for (i = 0; i < PLAYERS; i++) if (ids[i] == id) s = i;
    pthread_mutex_unlock(&mu);
    return s;
}

static int has_id(const uint16_t* list, int n, uint16_t id)
{
    int i;
    for (i = 0; i < n; i++) if (list[i] == id) return 1;
    return 0;
}

static void drain_events(player* pl)
{
    psnr_room_event ev;
    while (psnr_room_next_event(pl->room, &ev)) {
        switch (ev.type) {
        case PSNR_ROOM_EV_MEMBER_LINKED:
            CHECK(ev.path == g_expect_link);
            CHECK(!has_id(pl->inc_ids, pl->inc_n, ev.member_id));   /* never linked with the incompatible member */
            CHECK(pl->linked_n < 16);
            pl->linked_ids[pl->linked_n++] = ev.member_id;
            break;
        case PSNR_ROOM_EV_MEMBER_INCOMPATIBLE:
            CHECK(ev.reason == PSNR_ROOM_WHY_KEY || ev.reason == PSNR_ROOM_WHY_REFUSED);
            CHECK(!has_id(pl->linked_ids, pl->linked_n, ev.member_id));
            CHECK(pl->inc_n < 8);
            if (pl->inc_n == 0) bump(&saw_incompat);
            pl->inc_ids[pl->inc_n++] = ev.member_id;
            break;
        case PSNR_ROOM_EV_MEMBER_LEFT:
            CHECK(pl->left_n < 8);
            pl->left_ids[pl->left_n++] = ev.member_id;
            break;
        case PSNR_ROOM_EV_OWNER_CHANGED:
            pl->owner_new = ev.member_id;
            pl->owner_changed_n++;
            break;
        case PSNR_ROOM_EV_ROOM_CLOSED:
            pl->closed_n++;
            break;
        default:
            break;
        }
    }
}

static void verify(player* pl, uint16_t from, const uint8_t* b, int n)
{
    int e, kind, seq, slot = slot_of(from);
    uint8_t want[512];
    CHECK(slot >= 0 && slot != pl->idx && n >= 8);
    e = b[0]; kind = b[3]; seq = (int)psnr_get32(b + 4);
    CHECK(e >= 1 && e <= 3 && in_epoch(e, pl->idx) && in_epoch(e, slot));
    CHECK((kind == 0 && seq >= 0 && seq < n_dir(e)) || (kind == 1 && seq == 0));
    CHECK((uint16_t)(b[1] << 8 | b[2]) == from);
    CHECK((size_t)n == length_of(e, kind, seq) && n <= (int)sizeof(want));
    fill(want, e, from, kind, seq);
    CHECK(memcmp(want, b, (size_t)n) == 0);
    {
        unsigned char* flag = &pl->seen[e][slot][kind ? N_DIR : seq];
        CHECK(*flag == 0);
        *flag = 1;
    }
    pl->got[e]++;
}

/* Services the room once: events, then one datagram waiting up to wait_ms. */
static void service(player* pl, int wait_ms)
{
    uint8_t buf[2048];
    uint16_t from = 0;
    int n;
    drain_events(pl);
    n = psnr_room_recv(pl->room, &from, buf, sizeof(buf), wait_ms);
    CHECK(n >= 0);
    if (n > 0) verify(pl, from, buf, n);
    drain_events(pl);
}

static int links_ok(player* pl, int expect_count)
{
    psnr_room_member m;
    int i;
    if (psnr_room_member_count(pl->room) != expect_count) return 0;
    for (i = 0; i < expect_count; i++) {
        if (!psnr_room_member_info(pl->room, i, &m) || m.link != g_expect_link) return 0;
    }
    return 1;
}

static void send_epoch(player* pl, int e)
{
    uint8_t b[512];
    int seq, p;
    uint16_t me = psnr_room_my_id(pl->room);
    for (seq = 0; seq < n_dir(e); seq++) {
        for (p = 0; p < PLAYERS; p++) {
            if (p == pl->idx || !in_epoch(e, p)) continue;
            fill(b, e, me, 0, seq);
            CHECK(psnr_room_send(pl->room, ids[p], b, length_of(e, 0, seq)) == 1);
            usleep(PACE_US);
            service(pl, 0);
        }
    }
    fill(b, e, me, 1, 0);
    CHECK(psnr_room_broadcast(pl->room, b, length_of(e, 1, 0)) == members_in(e) - 1);
    usleep(PACE_US);
}

static void* run_player(void* arg)
{
    player* pl = (player*)arg;
    psnr_room_config cfg;
    int e;
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)g_port;
    snprintf(cfg.title, sizeof(cfg.title), "ROOM-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", pl->name);
    cfg.relay = g_relay;
    cfg.max_members = 5;   /* four players and the intruder */
    cfg.timeout_ms = 20000;
    memcpy(cfg.compat_key, KEY_A, sizeof(cfg.compat_key));
    if (pl->idx == 0) {
        cfg.role = PSNR_ROOM_HOST;
    } else {
        cfg.role = PSNR_ROOM_JOIN;
        CHECK(wait_count(&code_ready, 1, 20000));
        pthread_mutex_lock(&mu);
        memcpy(cfg.code, shared_code, sizeof(cfg.code));
        pthread_mutex_unlock(&mu);
    }
    pl->room = psnr_room_start(&cfg);
    CHECK(pl->room != NULL);
    CHECK(psnr_room_wait(pl->room, 20000) == PSNR_ROOM_IN_ROOM);
    pthread_mutex_lock(&mu);
    ids[pl->idx] = psnr_room_my_id(pl->room);
    if (pl->idx == 0) {
        CHECK(strlen(psnr_room_code(pl->room)) == PSNR_ROOMKIT_CODE_LEN && psnr_room_is_owner(pl->room));
        memcpy(shared_code, psnr_room_code(pl->room), sizeof(shared_code));
        code_ready = 1;
    } else {
        CHECK(strcmp(psnr_room_code(pl->room), shared_code) == 0 && !psnr_room_is_owner(pl->room));
    }
    pthread_mutex_unlock(&mu);
    CHECK(ids[pl->idx] != 0 && psnr_room_id(pl->room) != 0);

    for (;;) {
        int st = get_stage();
        if (st >= S_FINISH) break;
        if (pl->leave_stage && st >= pl->leave_stage) {   /* this member's turn to go */
            psnr_room_close(pl->room);
            pl->room = NULL;
            pl->left_room = 1;
            return NULL;
        }
        service(pl, 5);
        if (st == S_LINK && !pl->linked && links_ok(pl, PLAYERS - 1)) { pl->linked = 1; bump(&linked_count); }
        for (e = 1; e <= 3; e++) {
            int want_stage = e == 1 ? S_EXCH : e == 2 ? S_LEAVE : S_OWNER;
            int total = (n_dir(e) + 1) * (members_in(e) - 1);
            if (st != want_stage || !in_epoch(e, pl->idx)) continue;
            if (e == 2) CHECK(psnr_room_owner_id(pl->room) == ids[0] && pl->owner_changed_n == 0);   /* a plain leave keeps the owner */
            if (!pl->sent_epoch[e]) {
                /* a broadcast must not still count the member that is leaving: wait until its departure has been seen */
                if (e == 2 && !has_id(pl->left_ids, pl->left_n, ids[3])) continue;
                if (e == 3 && !(has_id(pl->left_ids, pl->left_n, ids[0]) && pl->owner_changed_n >= 1)) continue;
                pl->sent_epoch[e] = 1;
                send_epoch(pl, e);
            }
            if (pl->done_epoch[e] || pl->got[e] < total) continue;
            if (e == 2) CHECK(has_id(pl->left_ids, pl->left_n, ids[3]));
            if (e == 3) {
                CHECK(pl->owner_changed_n >= 1 && (pl->owner_new == ids[1] || pl->owner_new == ids[2]));
                CHECK(psnr_room_owner_id(pl->room) == pl->owner_new);
                CHECK(psnr_room_is_owner(pl->room) == (pl->owner_new == ids[pl->idx]));
                CHECK(has_id(pl->left_ids, pl->left_n, ids[0]));
            }
            if (e == 1) {   /* every member answered a ping over its link */
                psnr_room_member m;
                int i;
                for (i = 0; i < PLAYERS - 1; i++) CHECK(psnr_room_member_info(pl->room, i, &m) && m.rtt_ms >= 0 && m.rtt_ms < 5000);
                CHECK(pl->got[1] == total && pl->linked_n == PLAYERS - 1);
            }
            pl->done_epoch[e] = 1;
            bump(&done_count[e]);
        }
    }
    psnr_room_close(pl->room);
    pl->room = NULL;
    return NULL;
}

static void* run_intruder(void* arg)
{
    player pl;
    psnr_room_config cfg;
    psnr_room_event ev;
    psnr_room_member m;
    int i, spins;
    (void)arg;
    memset(&pl, 0, sizeof(pl));
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)g_port;
    snprintf(cfg.title, sizeof(cfg.title), "ROOM-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "intruder");
    cfg.relay = g_relay;
    cfg.role = PSNR_ROOM_JOIN;
    cfg.timeout_ms = 20000;
    memcpy(cfg.code, shared_code, sizeof(cfg.code));
    memcpy(cfg.compat_key, KEY_B, sizeof(cfg.compat_key));
    pl.room = psnr_room_start(&cfg);
    CHECK(pl.room != NULL);
    CHECK(psnr_room_wait(pl.room, 20000) == PSNR_ROOM_IN_ROOM);
    pthread_mutex_lock(&mu);
    ids[PLAYERS] = psnr_room_my_id(pl.room);
    pthread_mutex_unlock(&mu);
    for (spins = 0; spins < 2000; spins++) {
        int released;
        psnr_room_step(pl.room, 20);
        while (psnr_room_next_event(pl.room, &ev)) {
            CHECK(ev.type != PSNR_ROOM_EV_MEMBER_LINKED);
            if (ev.type == PSNR_ROOM_EV_MEMBER_INCOMPATIBLE) pl.inc_ids[pl.inc_n++ % 8] = ev.member_id;
        }
        pthread_mutex_lock(&mu);
        released = e_release;
        pthread_mutex_unlock(&mu);
        if (pl.inc_n == PLAYERS && !pl.linked) { pl.linked = 1; bump(&intruder_ok); }
        if (released) break;
    }
    CHECK(pl.inc_n == PLAYERS && psnr_room_member_count(pl.room) == PLAYERS);
    for (i = 0; i < PLAYERS; i++) CHECK(psnr_room_member_info(pl.room, i, &m) && m.link == PSNR_ROOM_LINK_INCOMPATIBLE);
    psnr_room_close(pl.room);
    return NULL;
}

static void run_mode(const char* label, int relay)
{
    static const char* names[PLAYERS] = { "ann", "bob", "cy", "di" };
    pthread_t th[PLAYERS], ith;
    player* pl = (player*)calloc(PLAYERS, sizeof(player));
    int i;
    CHECK(pl != NULL);
    pthread_mutex_lock(&mu);
    stage = S_START; linked_count = 0; saw_incompat = 0; intruder_ok = 0; e_release = 0; code_ready = 0;
    memset(done_count, 0, sizeof(done_count)); memset(ids, 0, sizeof(ids)); shared_code[0] = 0;
    pthread_mutex_unlock(&mu);
    g_relay = relay;
    g_expect_link = relay == PSNR_ROOM_RELAY_ONLY ? PSNR_ROOM_LINK_RELAY : PSNR_ROOM_LINK_DIRECT;
    for (i = 0; i < PLAYERS; i++) {
        pl[i].idx = i;
        pl[i].name = names[i];
        pl[i].leave_stage = i == 3 ? S_LEAVE : i == 0 ? S_OWNER : 0;
        CHECK(pthread_create(&th[i], NULL, run_player, &pl[i]) == 0);
    }
    CHECK(wait_count(&code_ready, 1, 20000));
    set_stage(S_LINK);
    CHECK(wait_count(&linked_count, PLAYERS, 30000));
    printf("%s: 4 members, 12 links %s\n", label, relay == PSNR_ROOM_RELAY_ONLY ? "relay" : "direct");
    set_stage(S_EXCH);
    CHECK(wait_count(&done_count[1], PLAYERS, 60000));
    printf("%s: 50 datagrams to each member and one broadcast, all intact\n", label);

    CHECK(pthread_create(&ith, NULL, run_intruder, NULL) == 0);
    CHECK(wait_count(&saw_incompat, PLAYERS, 20000));
    CHECK(wait_count(&intruder_ok, 1, 20000));
    pthread_mutex_lock(&mu); e_release = 1; pthread_mutex_unlock(&mu);
    pthread_join(ith, NULL);
    printf("%s: the member with another compat key is incompatible to all four and linked with none\n", label);

    set_stage(S_LEAVE);
    CHECK(wait_count(&done_count[2], PLAYERS - 1, 30000));
    printf("%s: one member left, MEMBER_LEFT reached the others, the rest keep working\n", label);
    set_stage(S_OWNER);
    CHECK(wait_count(&done_count[3], PLAYERS - 2, 30000));
    printf("%s: the owner left, OWNER_CHANGED reached the others, the last two keep working\n", label);
    set_stage(S_FINISH);
    for (i = 0; i < PLAYERS; i++) pthread_join(th[i], NULL);
    for (i = 0; i < PLAYERS; i++) CHECK(pl[i].room == NULL && pl[i].closed_n == 0);
    free(pl);
}

static void unit_checks(void)
{
    psnr_room_config cfg;
    psnr_room_kit* r;
    uint64_t room = 0;
    char code[PSNR_ROOMKIT_CODE_LEN + 1];
    char text[PSNR_ROOMKIT_TEXT_MAX];
    CHECK(psnr_room_parse_text("abcd2345", &room, code) == PSNR_ROOM_TEXT_CODE && strcmp(code, "ABCD2345") == 0);
    CHECK(psnr_room_parse_text("0lO1ZZZZ", &room, code) == PSNR_ROOM_TEXT_CODE && strcmp(code, "0101ZZZZ") == 0);
    CHECK(psnr_room_parse_text("12345", &room, code) == PSNR_ROOM_TEXT_ID && room == 12345 && code[0] == 0);
    CHECK(psnr_room_parse_text("", &room, code) == PSNR_ROOM_TEXT_INVALID && psnr_room_parse_text(NULL, NULL, NULL) == PSNR_ROOM_TEXT_INVALID);
    CHECK(psnr_room_parse_text("0", &room, code) == PSNR_ROOM_TEXT_INVALID);

    /* the environment (this runs before any thread starts) */
    unsetenv("PSNR_SERVER"); unsetenv("PSNR_TITLE"); unsetenv("PSNR_ROOM"); unsetenv("PSNR_PAIR_RELAY"); unsetenv("PSNR_ROOM_MAX");
    CHECK(psnr_room_config_from_env(&cfg) == 0 && cfg.role == PSNR_ROOM_HOST && cfg.max_members == 4);
    setenv("PSNR_SERVER", "127.0.0.1:4000", 1);
    setenv("PSNR_ROOM", "abcd2345", 1);
    setenv("PSNR_PAIR_RELAY", "only", 1);
    setenv("PSNR_ROOM_MAX", "6", 1);
    CHECK(psnr_room_config_from_env(&cfg) == 1 && cfg.port == 4000 && cfg.role == PSNR_ROOM_JOIN && strcmp(cfg.code, "ABCD2345") == 0);
    CHECK(cfg.relay == PSNR_ROOM_RELAY_ONLY && cfg.max_members == 6);
    setenv("PSNR_ROOM_MAX", "16", 1);
    CHECK(psnr_room_config_from_env(&cfg) == 1 && cfg.max_members == PSNR_ROOMKIT_MAX_MEMBERS && PSNR_ROOMKIT_MAX_MEMBERS == 16);
    setenv("PSNR_ROOM_MAX", "17", 1);
    CHECK(psnr_room_config_from_env(&cfg) == -1);
    setenv("PSNR_ROOM_MAX", "1", 1);
    CHECK(psnr_room_config_from_env(&cfg) == -1);
    setenv("PSNR_ROOM_MAX", "2", 1);
    setenv("PSNR_PAIR_RELAY", "bogus", 1);
    CHECK(psnr_room_config_from_env(&cfg) == -1);
    unsetenv("PSNR_SERVER"); unsetenv("PSNR_ROOM"); unsetenv("PSNR_PAIR_RELAY"); unsetenv("PSNR_ROOM_MAX");
    CHECK(psnr_room_config_from_env(NULL) == -1);

    /* configs that cannot work give a FAILED room, not NULL */
    psnr_room_config_init(&cfg);
    CHECK(psnr_room_start(NULL) == NULL);
    r = psnr_room_start(&cfg);   /* no host, no name */
    CHECK(r != NULL && psnr_room_state(r) == PSNR_ROOM_FAILED && psnr_room_error(r) == PSNR_ROOM_E_ARG);
    CHECK(psnr_room_step(r, 0) == PSNR_ROOM_FAILED && psnr_room_send(r, 1, "x", 1) == -1 && psnr_room_broadcast(r, "x", 1) == -1);
    CHECK(psnr_room_text(r, text, sizeof(text)) == 0 && text[0] == 0 && psnr_room_code(r)[0] == 0 && psnr_room_member_count(r) == 0);
    psnr_room_close(r);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    snprintf(cfg.name, sizeof(cfg.name), "x");
    cfg.max_members = PSNR_ROOMKIT_MAX_MEMBERS + 1;   /* 17 */
    r = psnr_room_start(&cfg);
    CHECK(r != NULL && psnr_room_error(r) == PSNR_ROOM_E_ARG);
    psnr_room_close(r);
    cfg.max_members = 1;
    r = psnr_room_start(&cfg);
    CHECK(r != NULL && psnr_room_error(r) == PSNR_ROOM_E_ARG);
    psnr_room_close(r);
    cfg.max_members = PSNR_ROOMKIT_MAX_MEMBERS;   /* 16 is accepted: the handle starts, nothing is sent until a step */
    r = psnr_room_start(&cfg);
    CHECK(r != NULL && psnr_room_state(r) == PSNR_ROOM_CONNECTING_SERVER && psnr_room_error(r) == PSNR_ROOM_E_NONE);
    psnr_room_close(r);
    cfg.max_members = 4; cfg.role = PSNR_ROOM_JOIN;   /* a joiner with neither code nor room */
    r = psnr_room_start(&cfg);
    CHECK(r != NULL && psnr_room_error(r) == PSNR_ROOM_E_ARG && psnr_room_error_text(PSNR_ROOM_E_ARG)[0] != 0);
    psnr_room_close(r);
    CHECK(psnr_room_state(NULL) == PSNR_ROOM_FAILED && psnr_room_my_id(NULL) == 0 && psnr_room_next_event(NULL, NULL) == 0);
    psnr_room_close(NULL);
    printf("room kit: parsing, environment and argument checks\n");
}

static void missing_room(void)
{
    psnr_room_config cfg;
    psnr_room_kit* r;
    char text[16];
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)g_port;
    snprintf(cfg.title, sizeof(cfg.title), "ROOM-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "lost");
    cfg.role = PSNR_ROOM_JOIN;
    snprintf(cfg.code, sizeof(cfg.code), "ZZZZZZZZ");
    cfg.timeout_ms = 10000;
    r = psnr_room_start(&cfg);
    CHECK(r != NULL);
    CHECK(psnr_room_wait(r, 10000) == PSNR_ROOM_FAILED && psnr_room_error(r) == PSNR_ROOM_E_NOT_FOUND);
    CHECK(psnr_room_recv(r, NULL, text, sizeof(text), 0) == -1);   /* not in a room */
    psnr_room_close(r);
    printf("missing room: the room was not found\n");
}

/* ---- kits stepped in turn on this thread --------------------------------------------------------------------------- */

static psnr_room_kit* kit(const char* name, int role, const char* server_key, const char* code, uint64_t room, int public_room,
                          int max_members, int relay)
{
    psnr_room_config cfg;
    psnr_room_kit* r;
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)g_port;
    snprintf(cfg.title, sizeof(cfg.title), "ROOM-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", name);
    snprintf(cfg.server_key, sizeof(cfg.server_key), "%s", server_key);
    cfg.role = role;
    if (code) snprintf(cfg.code, sizeof(cfg.code), "%s", code);
    cfg.room = room;
    cfg.public_room = public_room;
    cfg.max_members = max_members;
    cfg.relay = relay;
    cfg.timeout_ms = 10000;
    memcpy(cfg.compat_key, KEY_A, sizeof(cfg.compat_key));
    r = psnr_room_start(&cfg);
    CHECK(r != NULL);
    return r;
}

/* Joins and expects a refusal with error; the refused kit is closed. */
static void join_refused(const char* name, const char* server_key, const char* code, uint64_t room, int error)
{
    psnr_room_kit* r = kit(name, PSNR_ROOM_JOIN, server_key, code, room, 0, 2, PSNR_ROOM_RELAY_FALLBACK);
    CHECK(psnr_room_wait(r, 10000) == PSNR_ROOM_FAILED);
    if (psnr_room_error(r) != error) fprintf(stderr, "%s: error %d, want %d\n", name, psnr_room_error(r), error);
    CHECK(psnr_room_error(r) == error && psnr_room_my_id(r) == 0);
    psnr_room_close(r);
}

/* Steps r for about ms, draining its events; returns how many MEMBER_JOINED it saw. */
static int settle(psnr_room_kit* r, int ms)
{
    psnr_room_event ev;
    int i, joined = 0;
    for (i = 0; i < ms / 10; i++) {
        psnr_room_step(r, 10);
        while (psnr_room_next_event(r, &ev)) if (ev.type == PSNR_ROOM_EV_MEMBER_JOINED) joined++;
    }
    return joined;
}

/* SEARCH_ROOMS by a plain connection with the given server key: 1 if room is listed. */
static int search_sees(const char* name, const char* server_key, uint64_t room)
{
    uint8_t body[4], pub[4];
    uint32_t user = 0;
    psnr_msg m;
    psnr_cursor cur;
    psnr_room rm;
    uint16_t total;
    int seen = 0;
    psnr_client* c = psnr_connect("127.0.0.1", (uint16_t)g_port, "ROOM-TEST", name, 0, &user, pub);
    CHECK(c != NULL);
    CHECK(psnr_set_compat_key(c, server_key, 2000) == 0);
    psnr_put16(body, 0);
    psnr_put16(body + 2, 50);
    CHECK(psnr_call(c, PSNR_SEARCH_ROOMS, body, sizeof(body), &m, 2000) == 1);
    CHECK(psnr_room_list_parse(&m, &cur, &total));
    while (psnr_room_next(&cur, &rm)) if (rm.room_id == room) seen = 1;
    psnr_msg_free(&m);
    psnr_close(c);
    return seen;
}

static void server_keys(void)
{
    psnr_room_kit *host, *pub, *ok, *bad;
    psnr_room_member mem;
    char code[PSNR_ROOMKIT_CODE_LEN + 1];
    uint64_t pub_id;

    /* an invite-only room of two whose host set "build-A" */
    host = kit("keyhost", PSNR_ROOM_HOST, "build-A", NULL, 0, 0, 2, PSNR_ROOM_RELAY_FALLBACK);
    CHECK(psnr_room_wait(host, 10000) == PSNR_ROOM_IN_ROOM);
    memcpy(code, psnr_room_code(host), sizeof(code));
    CHECK(strlen(code) == PSNR_ROOMKIT_CODE_LEN);
    join_refused("keyb", "build-B", code, 0, PSNR_ROOM_E_INCOMPATIBLE);   /* another key */
    join_refused("keynone", "", code, 0, PSNR_ROOM_E_INCOMPATIBLE);       /* no key */
    CHECK(settle(host, 300) == 0 && psnr_room_member_count(host) == 0);    /* neither took a seat: the room is not full */
    ok = kit("keya", PSNR_ROOM_JOIN, "build-A", code, 0, 0, 2, PSNR_ROOM_RELAY_FALLBACK);
    CHECK(psnr_room_wait(ok, 10000) == PSNR_ROOM_IN_ROOM);
    CHECK(settle(host, 300) == 1 && psnr_room_member_count(host) == 1);
    CHECK(psnr_room_member_info(host, 0, &mem) && strcmp(mem.name, "keya") == 0);
    join_refused("keyb2", "build-B", code, 0, PSNR_ROOM_E_INCOMPATIBLE);  /* the room is full now; the key is checked first */
    psnr_room_close(ok);
    psnr_room_close(host);

    /* a public room with "build-A": listed only to "build-A", joined by ID only with it */
    pub = kit("keypub", PSNR_ROOM_HOST, "build-A", NULL, 0, 1, 4, PSNR_ROOM_RELAY_FALLBACK);
    CHECK(psnr_room_wait(pub, 10000) == PSNR_ROOM_IN_ROOM);
    pub_id = psnr_room_id(pub);
    CHECK(pub_id != 0);
    CHECK(!search_sees("seekb", "build-B", pub_id));
    CHECK(search_sees("seeka", "build-A", pub_id));
    join_refused("keyb3", "build-B", NULL, pub_id, PSNR_ROOM_E_INCOMPATIBLE);
    CHECK(settle(pub, 300) == 0 && psnr_room_member_count(pub) == 0);
    psnr_room_close(pub);

    /* a key the server would refuse never leaves the kit */
    bad = kit("keybad", PSNR_ROOM_HOST, "has space", NULL, 0, 0, 2, PSNR_ROOM_RELAY_FALLBACK);
    CHECK(psnr_room_state(bad) == PSNR_ROOM_FAILED && psnr_room_error(bad) == PSNR_ROOM_E_ARG);
    psnr_room_close(bad);
    printf("server key: another key or none is refused before taking a seat (by code, by ID, in a search); the same key joins\n");
}

/* Two kits in one room: a datagram of PSNR_ROOMKIT_MAX_PAYLOAD bytes each way, intact; one byte more is refused. */
static void size_limit(const char* label, int relay)
{
    static uint8_t big[PSNR_ROOMKIT_MAX_PAYLOAD + 1], got[PSNR_ROOMKIT_MAX_PAYLOAD + 1];
    int want = relay == PSNR_ROOM_RELAY_ONLY ? PSNR_ROOM_LINK_RELAY : PSNR_ROOM_LINK_DIRECT;
    psnr_room_kit *h, *j;
    psnr_room_member hm, jm;
    uint16_t from = 0;
    int i, n = 0, dir;
    for (i = 0; i < (int)sizeof(big); i++) big[i] = (uint8_t)(i * 31 + 7);
    h = kit(relay == PSNR_ROOM_RELAY_ONLY ? "bigh-r" : "bigh-d", PSNR_ROOM_HOST, "", NULL, 0, 0, 2, relay);
    CHECK(psnr_room_wait(h, 10000) == PSNR_ROOM_IN_ROOM);
    j = kit(relay == PSNR_ROOM_RELAY_ONLY ? "bigj-r" : "bigj-d", PSNR_ROOM_JOIN, "", psnr_room_code(h), 0, 0, 2, relay);
    CHECK(psnr_room_wait(j, 10000) == PSNR_ROOM_IN_ROOM);
    for (i = 0; i < 1500; i++) {   /* up to about 15 s */
        psnr_room_event ev;
        psnr_room_step(h, 5);
        psnr_room_step(j, 5);
        while (psnr_room_next_event(h, &ev)) {}
        while (psnr_room_next_event(j, &ev)) {}
        if (psnr_room_member_info(h, 0, &hm) && hm.link == want && psnr_room_member_info(j, 0, &jm) && jm.link == want) break;
    }
    CHECK(psnr_room_member_info(h, 0, &hm) && hm.link == want && psnr_room_member_info(j, 0, &jm) && jm.link == want);
    for (dir = 0; dir < 2; dir++) {
        psnr_room_kit* from_kit = dir == 0 ? h : j;
        psnr_room_kit* to_kit = dir == 0 ? j : h;
        uint16_t to_id = dir == 0 ? hm.member_id : jm.member_id;
        if (dir == 0) CHECK(psnr_room_send(from_kit, to_id, big, PSNR_ROOMKIT_MAX_PAYLOAD) == 1);
        else CHECK(psnr_room_broadcast(from_kit, big, PSNR_ROOMKIT_MAX_PAYLOAD) == 1);
        for (i = 0, n = 0; i < 300 && n == 0; i++) {   /* up to about 3 s */
            n = psnr_room_recv(to_kit, &from, got, sizeof(got), 10);
            CHECK(n >= 0);
            psnr_room_step(from_kit, 0);
        }
        CHECK(n == PSNR_ROOMKIT_MAX_PAYLOAD && from == psnr_room_my_id(from_kit) && memcmp(got, big, (size_t)n) == 0);
        CHECK(psnr_room_send(from_kit, to_id, big, PSNR_ROOMKIT_MAX_PAYLOAD + 1) == -1);
        CHECK(psnr_room_broadcast(from_kit, big, PSNR_ROOMKIT_MAX_PAYLOAD + 1) == -1);
    }
    psnr_room_close(j);
    psnr_room_close(h);
    printf("%s: %d bytes crossed intact both ways, one byte more refused\n", label, PSNR_ROOMKIT_MAX_PAYLOAD);
}

int main(int argc, char** argv)
{
    if (argc != 2) { fprintf(stderr, "usage: test_room PORT\n"); return 2; }
    g_port = atoi(argv[1]);
    unit_checks();
    missing_room();
    server_keys();
    size_limit("size, direct", PSNR_ROOM_RELAY_FALLBACK);
    size_limit("size, relay", PSNR_ROOM_RELAY_ONLY);
    run_mode("fallback", PSNR_ROOM_RELAY_FALLBACK);
    run_mode("relay only", PSNR_ROOM_RELAY_ONLY);
    printf("native room passed\n");
    return 0;
}
