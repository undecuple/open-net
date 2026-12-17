/* Two pair-kit handles in one process against a real in-process server (see server/client_pair_test.go).
 * POSIX only: each player runs on its own thread. Usage: test_pair PORT */
#include "psnr_pair.h"

#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define DATAGRAMS 100

typedef struct {
    int port, role, relay, expect_path, expect_error;
    uint8_t key[PSNR_PAIR_KEY_LEN];
    const char* name;
    int state, error, path;
    char peer[PSNR_ONLINE_ID_MAX + 1];
    int received;
} player;

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
static uint64_t shared_room;   /* the host's room, once it has one */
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
    cfg.timeout_ms = 20000;
    memcpy(cfg.compat_key, pl->key, sizeof(cfg.compat_key));
    if (pl->role == PSNR_PAIR_GUEST) {
        pthread_mutex_lock(&mu);
        while (!shared_room) pthread_cond_wait(&cv, &mu);
        cfg.room = shared_room;
        pthread_mutex_unlock(&mu);
    }
    p =psnr_pair_start(&cfg);
    CHECK(p != NULL);
    if (pl->role == PSNR_PAIR_HOST) {
        int i;
        for (i = 0; i < 400 && psnr_pair_room(p) == 0 && psnr_pair_state(p) != PSNR_PAIR_FAILED; i++)
            psnr_pair_step(p, 25);
        if (psnr_pair_room(p)) {
            pthread_mutex_lock(&mu);
            shared_room = psnr_pair_room(p);
            pthread_cond_broadcast(&cv);
            pthread_mutex_unlock(&mu);
        }
    }
    pl->state = psnr_pair_wait(p, 20000);
    pl->error = psnr_pair_error(p);
    pl->path = psnr_pair_path(p);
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

static void working(int port, int relay, int expect_path, const char* label)
{
    player host, guest;
    make(&host, port, PSNR_PAIR_HOST, relay, "pair-host", 0x5a);
    make(&guest, port, PSNR_PAIR_GUEST, relay, "pair-guest", 0x5a);
    run_two(&host, &guest);
    CHECK(host.state == PSNR_PAIR_READY && guest.state == PSNR_PAIR_READY);
    CHECK(host.path == expect_path && guest.path == expect_path);
    CHECK(strcmp(host.peer, "pair-guest") == 0 && strcmp(guest.peer, "pair-host") == 0);
    CHECK(host.received == DATAGRAMS && guest.received == DATAGRAMS);
    printf("%s: ready, path %s, %d datagrams each way\n", label, expect_path == PSNR_PAIR_PATH_DIRECT ? "direct" : "relay", DATAGRAMS);
}

static void helpers(int port)
{
    char buf[PSNR_PAIR_ROOM_TEXT_MAX], tiny[3];
    psnr_pair_config cfg;
    uint64_t room = 0;
    char server[64];
    CHECK(psnr_pair_room_text(0, buf, sizeof(buf)) == 1 && strcmp(buf, "0") == 0);
    CHECK(psnr_pair_room_text(PSNR_ROOM_MAX, buf, sizeof(buf)) == 16 && strcmp(buf, "9007199254740991") == 0);
    CHECK(psnr_room_parse64(buf, &room) == 1 && room == PSNR_ROOM_MAX);
    CHECK(psnr_pair_room_text(12345, tiny, sizeof(tiny)) == 0);
    CHECK(psnr_pair_room_text(12, tiny, sizeof(tiny)) == 2 && strcmp(tiny, "12") == 0);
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
    CHECK(cfg.role == PSNR_PAIR_GUEST && cfg.room == PSNR_ROOM_MAX && cfg.relay == PSNR_PAIR_RELAY_ONLY);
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

    working(port, PSNR_PAIR_RELAY_FALLBACK, PSNR_PAIR_PATH_DIRECT, "fallback");
    working(port, PSNR_PAIR_RELAY_ONLY, PSNR_PAIR_PATH_RELAY, "relay only");
    working(port, PSNR_PAIR_DIRECT_ONLY, PSNR_PAIR_PATH_DIRECT, "direct only");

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
