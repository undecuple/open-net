/* Two pair-kit handles in one process against a real in-process server (see server/client_pair_test.go).
 * POSIX only: each player runs on its own thread. Usage: test_pair PORT */
#include "psnr_pair.h"

#include <ctype.h>
#include <pthread.h>
#include <time.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define DATAGRAMS 100

typedef struct {
    int port, role, relay, expect_path, expect_error;
    int public_room;                  /* host: keep the room public (guest: unused, it follows what the host published) */
    uint8_t key[PSNR_PAIR_KEY_LEN];
    const char* name;
    int state, error, path;
    char peer[PSNR_ONLINE_ID_MAX + 1];
    int received;
    uint64_t room;                    /* psnr_pair_room once the pair is set up */
    char code[PSNR_PAIR_CODE_LEN + 1];/* psnr_pair_code: the host's code, or the one the guest joined with */
    char text[PSNR_PAIR_ROOM_TEXT_MAX];/* psnr_pair_room_text */
} player;

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
static uint64_t shared_room;   /* the host's room, once it is set up (its code has arrived, if it has one) */
static char shared_code[PSNR_PAIR_CODE_LEN + 1];   /* the host's code, "" for a public room */
static int finished;           /* players that have checked their datagrams */

static size_t length_of(int sender_role, int seq)
{
    if (seq == DATAGRAMS - 1) return 60000;   /* one large datagram, whole, direct or relayed */
    return 5 + (size_t)((seq * 37 + sender_role * 11) % 1400) + 1;
}

static void fill(uint8_t* b, int sender_role, int seq)
{
    size_t n = length_of(sender_role, seq), i;
    psnr_put32(b, (uint32_t)seq);
    b[4] = (uint8_t)sender_role;
    for (i = 5; i < n; i++) b[i] = (uint8_t)(seq * 31 + sender_role * 7 + (int)i * 13);
}

static void settle(void)
{
    pthread_mutex_lock(&mu);
    finished++;
    pthread_cond_broadcast(&cv);
    pthread_mutex_unlock(&mu);
}

/* Keep the pair serviced (hellos, pings) until both players are done, so neither closes under the other. */
static void linger(psnr_pair* p)
{
    uint8_t buf[2048];
    for (;;) {
        int done;
        pthread_mutex_lock(&mu);
        done = finished >= 2;
        pthread_mutex_unlock(&mu);
        if (done) return;
        psnr_pair_recv(p, buf, sizeof(buf), 5);
    }
}

static void exchange(player* pl, psnr_pair* p)
{
    uint8_t* send_buf = (uint8_t*)malloc(PSNR_PAIR_MAX_PAYLOAD);
    uint8_t* recv_buf = (uint8_t*)malloc(PSNR_PAIR_MAX_PAYLOAD);
    uint8_t* want = (uint8_t*)malloc(PSNR_PAIR_MAX_PAYLOAD);
    char seen[DATAGRAMS];
    int peer_role = pl->role == PSNR_PAIR_HOST ? PSNR_PAIR_GUEST : PSNR_PAIR_HOST;
    int sent = 0, got = 0, polls = 0;
    CHECK(send_buf && recv_buf && want);
    memset(seen, 0, sizeof(seen));
    while ((sent < DATAGRAMS || got < DATAGRAMS) && polls < 4000) {
        int n;
        if (sent < DATAGRAMS) {
            /* The last datagram is 60000 bytes. Over the relay both players' copies would reach the server's one UDP socket together,
             * each charging about 64 KB of its 208 KB default receive buffer on top of what is queued, and the kernel drops one when
             * the server reader is a moment late (about 1 run in 8 on an idle machine, counted in the kernel's RcvbufErrors).
             * The guest sends its big datagram a little later so the two never overlap. */
            if (sent == DATAGRAMS - 1 && pl->role == PSNR_PAIR_GUEST) usleep(80000);
            fill(send_buf, pl->role, sent);
            CHECK(psnr_pair_send(p, send_buf, length_of(pl->role, sent)) == 1);
            sent++;
            usleep(3000);   /* far under the server's per-address datagram rate */
        }
        n = psnr_pair_recv(p, recv_buf, PSNR_PAIR_MAX_PAYLOAD, sent < DATAGRAMS ? 0 : 5);
        CHECK(n >= 0);
        if (n == 0) { polls++; continue; }
        {
            int seq = (int)psnr_get32(recv_buf);
            CHECK(seq >= 0 && seq < DATAGRAMS && !seen[seq]);
            CHECK(recv_buf[4] == (uint8_t)peer_role);
            CHECK((size_t)n == length_of(peer_role, seq));
            fill(want, peer_role, seq);
            CHECK(memcmp(want, recv_buf, (size_t)n) == 0);
            seen[seq] = 1;
            got++;
        }
    }
    if (!(sent == DATAGRAMS && got == DATAGRAMS)) {   /* say which ones, so a failure can be read from the log */
        int i;
        fprintf(stderr, "role %d: sent %d, got %d after %d empty polls; missing:", pl->role, sent, got, polls);
        for (i = 0; i < DATAGRAMS; i++) if (!seen[i]) fprintf(stderr, " %d", i);
        fprintf(stderr, "\n");
    }
    CHECK(sent == DATAGRAMS && got == DATAGRAMS);
    pl->received = got;
    free(send_buf); free(recv_buf); free(want);
}

static void* run_player(void* arg)
{
    player* pl = (player*)arg;
    psnr_pair_config cfg;
    psnr_pair* p;
    psnr_pair_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)pl->port;
    snprintf(cfg.title, sizeof(cfg.title), "PAIR-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", pl->name);
    cfg.role = pl->role;
    cfg.relay = pl->relay;
    cfg.public_room = pl->public_room;
    cfg.timeout_ms = 20000;
    memcpy(cfg.compat_key, pl->key, sizeof(cfg.compat_key));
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
        if (shared_code[0]) {   /* an invite-only room: join by its code, typed in lower case */
            for (i = 0; i < sizeof(shared_code); i++) cfg.code[i] = (char)tolower((unsigned char)shared_code[i]);
        } else {
            cfg.room = shared_room;   /* a public room: by its ID */
        }
        pthread_mutex_unlock(&mu);
    }
    p =psnr_pair_start(&cfg);
    CHECK(p != NULL);
    if (pl->role == PSNR_PAIR_HOST) {
        int i;
        /* psnr_pair_room is 0 until the room is set up, and for an invite-only room that includes its code. */
        for (i = 0; i < 400 && psnr_pair_room(p) == 0 && psnr_pair_state(p) != PSNR_PAIR_FAILED; i++)
            psnr_pair_step(p, 25);
        if (psnr_pair_room(p)) {
            pthread_mutex_lock(&mu);
            shared_room = psnr_pair_room(p);
            snprintf(shared_code, sizeof(shared_code), "%s", psnr_pair_code(p));
            pthread_cond_broadcast(&cv);
            pthread_mutex_unlock(&mu);
        }
    }
    pl->state = psnr_pair_wait(p, 20000);
    pl->error = psnr_pair_error(p);
    pl->path = psnr_pair_path(p);
    pl->room = psnr_pair_room(p);
    snprintf(pl->code, sizeof(pl->code), "%s", psnr_pair_code(p));
    psnr_pair_room_text(p, pl->text, sizeof(pl->text));
    snprintf(pl->peer, sizeof(pl->peer), "%s", psnr_pair_peer_name(p));
    if (pl->state == PSNR_PAIR_READY) {
        int i;
        uint8_t scratch[16];
        CHECK(pl->expect_error == 0);
        CHECK(psnr_pair_is_host(p) == (pl->role == PSNR_PAIR_HOST));
        exchange(pl, p);
        for (i = 0; i < 300 && psnr_pair_rtt_ms(p) < 0; i++) psnr_pair_recv(p, scratch, sizeof(scratch), 10); /* wait for a pong */
        CHECK(psnr_pair_rtt_ms(p) >= 0 && psnr_pair_rtt_ms(p) < 1000);
        pl->path = psnr_pair_path(p);
        settle();
        linger(p);
    } else {
        settle();
    }
    psnr_pair_close(p);
    return NULL;
}

static void run_two(player* host, player* guest)
{
    pthread_t a, b;
    pthread_mutex_lock(&mu);
    shared_room = 0;
    shared_code[0] = 0;
    finished = 0;
    pthread_mutex_unlock(&mu);
    CHECK(pthread_create(&a, NULL, run_player, host) == 0);
    CHECK(pthread_create(&b, NULL, run_player, guest) == 0);
    CHECK(pthread_join(a, NULL) == 0);
    CHECK(pthread_join(b, NULL) == 0);
}

static void make(player* pl, int port, int role, int relay, const char* name, uint8_t key_byte)
{
    memset(pl, 0, sizeof(*pl));
    pl->port = port;
    pl->role = role;
    pl->relay = relay;
    pl->name = name;
    memset(pl->key, key_byte, sizeof(pl->key));
}

/* public_room 0: the host's room is invite-only and the guest joins by its code (typed in lower case);
 * public_room 1: the room stays public and the guest joins by its numeric ID. */
static void working(int port, int relay, int expect_path, int public_room, const char* label)
{
    player host, guest;
    make(&host, port, PSNR_PAIR_HOST, relay, "pair-host", 0x5a);
    make(&guest, port, PSNR_PAIR_GUEST, relay, "pair-guest", 0x5a);
    host.public_room = public_room;
    run_two(&host, &guest);
    CHECK(host.state == PSNR_PAIR_READY && guest.state == PSNR_PAIR_READY);
    CHECK(host.path == expect_path && guest.path == expect_path);
    CHECK(strcmp(host.peer, "pair-guest") == 0 && strcmp(guest.peer, "pair-host") == 0);
    CHECK(host.received == DATAGRAMS && guest.received == DATAGRAMS);
    CHECK(host.room != 0 && host.room == guest.room);
    if (public_room) {
        /* no code anywhere: the text is the decimal ID, and the guest got in with JOIN_ROOM */
        CHECK(host.code[0] == 0 && guest.code[0] == 0);
        CHECK(strtoull(host.text, NULL, 10) == host.room && strcmp(host.text, guest.text) == 0);
    } else {
        /* a code: 8 upper-case symbols, shown as the room text, and the guest joined with the same one */
        size_t i;
        CHECK(strlen(host.code) == PSNR_PAIR_CODE_LEN && strcmp(host.code, guest.code) == 0);
        for (i = 0; i < PSNR_PAIR_CODE_LEN; i++) CHECK(host.code[i] == (char)toupper((unsigned char)host.code[i]));
        CHECK(strcmp(host.text, host.code) == 0 && strcmp(guest.text, guest.code) == 0);
    }
    printf("%s: ready, path %s, %d datagrams each way, joined by %s\n", label,
           expect_path == PSNR_PAIR_PATH_DIRECT ? "direct" : "relay", DATAGRAMS, public_room ? "room ID" : "code");
}

/* 1 if a third client's SEARCH_ROOMS lists the room (same title as the pair's). */
static int listed(int port, uint64_t room)
{
    static const uint8_t body[4] = { 0, 0, 0, 100 };   /* start u16, max u16 */
    uint32_t user = 0;
    uint8_t pub[4];
    psnr_client* c = psnr_connect_timeout("127.0.0.1", (uint16_t)port, "PAIR-TEST", "pair-third", 0, &user, pub, 5000);
    psnr_msg reply;
    psnr_cursor cur;
    psnr_room r;
    int found = 0;
    CHECK(c != NULL);
    CHECK(psnr_call(c, PSNR_SEARCH_ROOMS, body, sizeof(body), &reply, 5000) == 1);
    CHECK(psnr_room_list_parse(&reply, &cur, NULL));
    while (psnr_room_next(&cur, &r)) if (r.room_id == room) found = 1;
    psnr_msg_free(&reply);
    psnr_close(c);
    return found;
}

static psnr_pair* start_guest(int port, const char* name, uint64_t room, const char* code)
{
    psnr_pair_config cfg;
    psnr_pair_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)port;
    snprintf(cfg.title, sizeof(cfg.title), "PAIR-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", name);
    cfg.role = PSNR_PAIR_GUEST;
    cfg.room = room;
    if (code) snprintf(cfg.code, sizeof(cfg.code), "%s", code);
    cfg.timeout_ms = 10000;
    return psnr_pair_start(&cfg);
}

/* While an invite-only room is open: a third client's search does not list it (a public room is the control: it is
 * listed), its numeric ID does not open it, and a wrong code gives the room-not-found error. */
static void privacy(int port, int public_room)
{
    psnr_pair_config cfg;
    psnr_pair* host;
    psnr_pair* g;
    char text[PSNR_PAIR_ROOM_TEXT_MAX], tiny[3] = { 'x', 'x', 0 }, wrong[PSNR_PAIR_CODE_LEN + 1];
    uint64_t room;
    int i;
    psnr_pair_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)port;
    snprintf(cfg.title, sizeof(cfg.title), "PAIR-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "pair-private");
    cfg.public_room = public_room;
    cfg.timeout_ms = 30000;
    host = psnr_pair_start(&cfg);
    CHECK(host != NULL);
    for (i = 0; i < 400 && psnr_pair_room(host) == 0 && psnr_pair_state(host) != PSNR_PAIR_FAILED; i++)
        psnr_pair_step(host, 25);
    room = psnr_pair_room(host);
    CHECK(room != 0 && psnr_pair_state(host) != PSNR_PAIR_FAILED);
    CHECK(psnr_pair_room_text(host, tiny, 2) == 0 && tiny[0] == 'x');   /* too small: untouched */
    CHECK(psnr_pair_room_text(host, text, sizeof(text)) > 0);

    if (public_room) {
        CHECK(psnr_pair_code(host)[0] == 0 && strtoull(text, NULL, 10) == room);
        CHECK(listed(port, room) == 1);
        /* A selected public ID left over from an earlier attempt must not
         * turn an unsuccessful invite into a join of the public host. */
        g = start_guest(port, "pair-stale", room, "ABCD2345");
        CHECK(g && psnr_pair_wait(g, 4000) == PSNR_PAIR_FAILED && psnr_pair_error(g) == PSNR_PAIR_E_ROOM);
        CHECK(!psnr_pair_room(g) && !psnr_pair_code(g)[0] && !psnr_pair_room_text(g, text, sizeof(text)));
        psnr_pair_close(g);
        printf("public room: listed by SEARCH_ROOMS, no code\n");
    } else {
        CHECK(strlen(psnr_pair_code(host)) == PSNR_PAIR_CODE_LEN && strcmp(text, psnr_pair_code(host)) == 0);
        CHECK(listed(port, room) == 0);
        printf("invite-only room: not listed by SEARCH_ROOMS\n");

        g = start_guest(port, "pair-byid", room, NULL);   /* the ID alone does not open it */
        CHECK(g != NULL);
        CHECK(psnr_pair_wait(g, 10000) == PSNR_PAIR_FAILED && psnr_pair_error(g) == PSNR_PAIR_E_ROOM);
        psnr_pair_close(g);

        snprintf(wrong, sizeof(wrong), "%s", psnr_pair_code(host));
        wrong[0] = wrong[0] == '2' ? '3' : '2';   /* a different symbol, so a different code */
        g = start_guest(port, "pair-wrong", 0, wrong);
        CHECK(g != NULL);
        CHECK(psnr_pair_wait(g, 10000) == PSNR_PAIR_FAILED);
        CHECK(psnr_pair_error(g) == PSNR_PAIR_E_ROOM);
        psnr_pair_close(g);
        printf("wrong code: %s\n", psnr_pair_error_text(PSNR_PAIR_E_ROOM));
    }
    psnr_pair_close(host);
}

/* psnr_pair_parse_room: codes (case, O/0, I/L, length) and room IDs. */
static void parser(void)
{
    uint64_t room;
    char code[PSNR_PAIR_CODE_LEN + 1];
    CHECK(psnr_pair_parse_room("abcd2345", &room, code) == PSNR_PAIR_ROOM_CODE && strcmp(code, "ABCD2345") == 0 && room == 0);
    CHECK(psnr_pair_parse_room("K7m2qX9a", &room, code) == PSNR_PAIR_ROOM_CODE && strcmp(code, "K7M2QX9A") == 0);
    CHECK(psnr_pair_parse_room("O0Il1LoZ", &room, code) == PSNR_PAIR_ROOM_CODE && strcmp(code, "0011110Z") == 0);   /* O as 0, I and L as 1 */
    CHECK(psnr_pair_parse_room("ABCDEFGH", &room, code) == PSNR_PAIR_ROOM_CODE && strcmp(code, "ABCDEFGH") == 0);
    CHECK(psnr_pair_parse_room("ABCDEFGU", &room, code) == PSNR_PAIR_ROOM_INVALID && code[0] == 0);   /* U is not a symbol */
    CHECK(psnr_pair_parse_room("ABCDEFG", &room, code) == PSNR_PAIR_ROOM_INVALID);                  /* 7 characters */
    CHECK(psnr_pair_parse_room("ABCDEFGHJ", &room, code) == PSNR_PAIR_ROOM_INVALID);                /* 9 characters */
    CHECK(psnr_pair_parse_room("ABCD-234", &room, code) == PSNR_PAIR_ROOM_INVALID);
    CHECK(psnr_pair_parse_room("ABCD 234", &room, code) == PSNR_PAIR_ROOM_INVALID);
    CHECK(psnr_pair_parse_room("", &room, code) == PSNR_PAIR_ROOM_INVALID);
    CHECK(psnr_pair_parse_room(NULL, &room, code) == PSNR_PAIR_ROOM_INVALID);
    /* digits are a room ID */
    CHECK(psnr_pair_parse_room("12345", &room, code) == PSNR_PAIR_ROOM_ID && room == 12345 && code[0] == 0);
    CHECK(psnr_pair_parse_room("9007199254740991", &room, code) == PSNR_PAIR_ROOM_ID && room == PSNR_ROOM_MAX);
    CHECK(psnr_pair_parse_room("0", &room, code) == PSNR_PAIR_ROOM_INVALID);
    CHECK(psnr_pair_parse_room("9007199254740992", &room, code) == PSNR_PAIR_ROOM_INVALID);
    CHECK(psnr_pair_parse_room("123456789", &room, code) == PSNR_PAIR_ROOM_ID && room == 123456789);   /* 9 digits: not a code */
    /* 8 digits are a code that may also be an ID: both come back */
    CHECK(psnr_pair_parse_room("12345678", &room, code) == PSNR_PAIR_ROOM_CODE && strcmp(code, "12345678") == 0 && room == 12345678);
    CHECK(psnr_pair_parse_room("00000000", &room, code) == PSNR_PAIR_ROOM_CODE && room == 0);
    CHECK(psnr_pair_parse_room("1234567O", &room, code) == PSNR_PAIR_ROOM_CODE && strcmp(code, "12345670") == 0 && room == 0);
    CHECK(psnr_pair_parse_room("7", NULL, NULL) == PSNR_PAIR_ROOM_ID && psnr_pair_parse_room("K7M2QX9A", NULL, NULL) == PSNR_PAIR_ROOM_CODE);
}

static void helpers(int port)
{
    char buf[PSNR_PAIR_ROOM_TEXT_MAX];
    psnr_pair_config cfg;
    char server[64];
    parser();
    /* no pair, no text */
    buf[0] = 'x';
    CHECK(psnr_pair_room_text(NULL, buf, sizeof(buf)) == 0 && buf[0] == 0);
    CHECK(psnr_pair_code(NULL)[0] == 0 && psnr_pair_room(NULL) == 0);
    CHECK(strcmp(psnr_pair_error_text(PSNR_PAIR_E_INCOMPATIBLE), "the other player runs a different build or settings") == 0);
    CHECK(PSNR_PAIR_MAX_PAYLOAD + PSNR_PAIR_OVERHEAD_RELAY == PSNR_RELAY_MAX_PAYLOAD + 17);

    unsetenv("PSNR_SERVER"); unsetenv("PSNR_TITLE"); unsetenv("PSNR_ROOM"); unsetenv("PSNR_PAIR_RELAY");
    CHECK(psnr_pair_config_from_env(&cfg) == 0);
    CHECK(cfg.role == PSNR_PAIR_HOST && cfg.relay == PSNR_PAIR_RELAY_FALLBACK && cfg.fallback_ms == 6000);
    snprintf(server, sizeof(server), "127.0.0.1:%d", port);
    setenv("PSNR_SERVER", server, 1);
    setenv("PSNR_TITLE", "NPWR00860_00", 1);
    setenv("PSNR_ROOM", "9007199254740991", 1);
    setenv("PSNR_PAIR_RELAY", "only", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == 1);
    CHECK(strcmp(cfg.host, "127.0.0.1") == 0 && cfg.port == port && strcmp(cfg.title, "NPWR00860_00") == 0);
    CHECK(cfg.role == PSNR_PAIR_GUEST && cfg.room == PSNR_ROOM_MAX && cfg.code[0] == 0 && cfg.relay == PSNR_PAIR_RELAY_ONLY);   /* the desktop app's Play: an ID */
    setenv("PSNR_ROOM", "k7m2qx9a", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == 1);
    CHECK(cfg.role == PSNR_PAIR_GUEST && cfg.room == 0 && strcmp(cfg.code, "K7M2QX9A") == 0);
    setenv("PSNR_ROOM", "ABCDEFGU", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == -1);
    setenv("PSNR_ROOM", "9007199254740991", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == 1 && cfg.public_room == 0);
    setenv("PSNR_PAIR_RELAY", "direct", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == 1 && cfg.relay == PSNR_PAIR_DIRECT_ONLY);
    setenv("PSNR_PAIR_RELAY", "sideways", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == -1);
    unsetenv("PSNR_PAIR_RELAY");
    setenv("PSNR_ROOM", "0", 1);
    CHECK(psnr_pair_config_from_env(&cfg) == -1);
    unsetenv("PSNR_SERVER"); unsetenv("PSNR_TITLE"); unsetenv("PSNR_ROOM");

    /* A config that cannot work still gives a pair, already FAILED. */
    psnr_pair_config_init(&cfg);
    {
        psnr_pair* p = psnr_pair_start(&cfg);
        CHECK(p && psnr_pair_state(p) == PSNR_PAIR_FAILED && psnr_pair_error(p) == PSNR_PAIR_E_ARG);
        CHECK(psnr_pair_send(p, "x", 1) == -1 && psnr_pair_recv(p, buf, sizeof(buf), 0) == -1);
        psnr_pair_close(p);
    }
    printf("helpers: ok\n");
}

int main(int argc, char** argv)
{
    int port;
    player host, guest;
    CHECK(argc == 2);
    port = atoi(argv[1]);
    helpers(port);

    /* The three modes with an invite-only room and a code, then a public room joined by its numeric ID. */
    working(port, PSNR_PAIR_RELAY_FALLBACK, PSNR_PAIR_PATH_DIRECT, 0, "fallback");
    working(port, PSNR_PAIR_RELAY_ONLY, PSNR_PAIR_PATH_RELAY, 0, "relay only");
    working(port, PSNR_PAIR_DIRECT_ONLY, PSNR_PAIR_PATH_DIRECT, 0, "direct only");
    working(port, PSNR_PAIR_RELAY_FALLBACK, PSNR_PAIR_PATH_DIRECT, 1, "public room");
    privacy(port, 0);
    privacy(port, 1);

    /* Different compat keys: both sides refuse, with the same reason. */
    make(&host, port, PSNR_PAIR_HOST, PSNR_PAIR_RELAY_FALLBACK, "pair-host", 0x01);
    make(&guest, port, PSNR_PAIR_GUEST, PSNR_PAIR_RELAY_FALLBACK, "pair-guest", 0x02);
    host.expect_error = guest.expect_error = PSNR_PAIR_E_INCOMPATIBLE;
    run_two(&host, &guest);
    CHECK(host.state == PSNR_PAIR_FAILED && guest.state == PSNR_PAIR_FAILED);
    CHECK(host.error == PSNR_PAIR_E_INCOMPATIBLE && guest.error == PSNR_PAIR_E_INCOMPATIBLE);
    printf("incompatible: both sides refused\n");

    /* A guest joining a room that does not exist. */
    {
        psnr_pair_config cfg;
        psnr_pair* p;
        psnr_pair_config_init(&cfg);
        snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
        cfg.port = (uint16_t)port;
        snprintf(cfg.name, sizeof(cfg.name), "pair-lost");
        cfg.role = PSNR_PAIR_GUEST;
        cfg.room = PSNR_ROOM_MAX;
        cfg.timeout_ms = 10000;
        p = psnr_pair_start(&cfg);
        CHECK(p != NULL);
        CHECK(psnr_pair_wait(p, 10000) == PSNR_PAIR_FAILED);
        CHECK(psnr_pair_error(p) == PSNR_PAIR_E_ROOM);
        psnr_pair_close(p);
        printf("missing room: %s\n", psnr_pair_error_text(PSNR_PAIR_E_ROOM));
    }
    printf("native pair passed\n");
    return 0;
}
