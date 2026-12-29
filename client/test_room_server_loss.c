/* The room kit when the server goes away mid-match (server/client_room_server_loss_test.go drives it).
 *
 * Five players in one room on 127.0.0.1: four link to each other directly, the fifth is relay-only. The test prints LINKED,
 * the Go side shuts the server down and writes DOWN on stdin, and then: the four keep the room, hear SERVER_LOST and lose the
 * relayed member (MEMBER_LEFT, PSNR_ROOM_E_SERVER); the relay-only player's room closes; datagrams still cross between the
 * four; and a player who leaves with no server to say so is dropped by the others once its direct path is silent. */
#include "psnr_room.h"

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CHECK(c) do { if (!(c)) { fprintf(stderr, "%s:%d: CHECK failed: %s\n", __FILE__, __LINE__, #c); exit(1); } } while (0)

#define DIRECT 4
#define ALL (DIRECT + 1)

static int g_port;

typedef struct {
    int server_lost;        /* SERVER_LOST events */
    int lost_members;       /* MEMBER_LEFT with reason PSNR_ROOM_E_SERVER */
    int other_left;         /* MEMBER_LEFT with any other reason */
    int closed;             /* ROOM_CLOSED */
    int closed_reason;
} tally;

static psnr_room_kit* kit(const char* name, int role, const char* code, int relay)
{
    psnr_room_config cfg;
    psnr_room_config_init(&cfg);
    snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
    cfg.port = (uint16_t)g_port;
    snprintf(cfg.title, sizeof(cfg.title), "ROOM-TEST");
    snprintf(cfg.name, sizeof(cfg.name), "%s", name);
    if (code) snprintf(cfg.code, sizeof(cfg.code), "%s", code);
    cfg.role = role;
    cfg.max_members = ALL;
    cfg.relay = relay;
    cfg.timeout_ms = 10000;
    return psnr_room_start(&cfg);
}

static void drain(psnr_room_kit* r, tally* t)
{
    psnr_room_event ev;
    while (psnr_room_next_event(r, &ev)) {
        if (!t) continue;
        if (ev.type == PSNR_ROOM_EV_SERVER_LOST) t->server_lost++;
        else if (ev.type == PSNR_ROOM_EV_MEMBER_LEFT && ev.reason == PSNR_ROOM_E_SERVER) t->lost_members++;
        else if (ev.type == PSNR_ROOM_EV_MEMBER_LEFT) t->other_left++;
        else if (ev.type == PSNR_ROOM_EV_ROOM_CLOSED) { t->closed++; t->closed_reason = ev.reason; }
    }
}

static int links(psnr_room_kit* r, int want, int link)
{
    int i, n = 0;
    psnr_room_member m;
    for (i = 0; i < psnr_room_member_count(r); i++) if (psnr_room_member_info(r, i, &m) && m.link == link) n++;
    return n == want;
}

static void step_all(psnr_room_kit** k, int n, tally* t, int rounds)
{
    int i, j;
    for (j = 0; j < rounds; j++)
        for (i = 0; i < n; i++) if (k[i]) { psnr_room_step(k[i], 2); drain(k[i], t ? &t[i] : NULL); }
}

int main(int argc, char** argv)
{
    psnr_room_kit* k[ALL];
    tally t[ALL];
    char line[16];
    int i, j, round;
    if (argc != 2) { fprintf(stderr, "usage: test_room_server_loss PORT\n"); return 2; }
    g_port = atoi(argv[1]);
    memset(t, 0, sizeof(t));

    k[0] = kit("loss-host", PSNR_ROOM_HOST, NULL, PSNR_ROOM_RELAY_FALLBACK);
    CHECK(k[0] && psnr_room_wait(k[0], 10000) == PSNR_ROOM_IN_ROOM);
    for (i = 1; i < ALL; i++) {
        char name[16];
        snprintf(name, sizeof(name), "loss-%d", i);
        k[i] = kit(name, PSNR_ROOM_JOIN, psnr_room_code(k[0]), i == DIRECT ? PSNR_ROOM_RELAY_ONLY : PSNR_ROOM_RELAY_FALLBACK);
        CHECK(k[i] && psnr_room_wait(k[i], 10000) == PSNR_ROOM_IN_ROOM);
    }
    /* up to about 20 s: every direct player has DIRECT-1 direct links and one relayed; the relay-only one has DIRECT relayed */
    for (round = 0; round < 2000; round++) {
        int ok = 1;
        step_all(k, ALL, NULL, 1);
        for (i = 0; i < DIRECT; i++) ok = ok && links(k[i], DIRECT - 1, PSNR_ROOM_LINK_DIRECT) && links(k[i], 1, PSNR_ROOM_LINK_RELAY);
        ok = ok && links(k[DIRECT], DIRECT, PSNR_ROOM_LINK_RELAY);
        if (ok) break;
    }
    CHECK(round < 2000);
    printf("before: %d members, %d links direct, %d relayed\n", ALL, DIRECT * (DIRECT - 1), 2 * DIRECT);
    printf("LINKED\n");
    fflush(stdout);

    /* The Go side shuts the server down, then writes DOWN. Keep the links alive while waiting. */
    CHECK(fgets(line, sizeof(line), stdin) != NULL && strncmp(line, "DOWN", 4) == 0);
    for (round = 0; round < 1000; round++) {   /* up to about 10 s for every kit to notice */
        int done = psnr_room_state(k[DIRECT]) == PSNR_ROOM_FAILED;
        step_all(k, ALL, t, 1);
        for (i = 0; i < DIRECT; i++) done = done && t[i].server_lost == 1 && t[i].lost_members == 1;
        if (done) break;
    }
    for (i = 0; i < ALL; i++)
        fprintf(stderr, "player %d: server_lost %d, lost %d, other left %d, closed %d (reason %d), state %d, members %d\n", i,
                t[i].server_lost, t[i].lost_members, t[i].other_left, t[i].closed, t[i].closed_reason,
                psnr_room_state(k[i]), psnr_room_member_count(k[i]));
    for (i = 0; i < DIRECT; i++) {
        CHECK(t[i].server_lost == 1 && t[i].lost_members == 1 && t[i].other_left == 0 && t[i].closed == 0);
        CHECK(psnr_room_state(k[i]) == PSNR_ROOM_IN_ROOM && psnr_room_member_count(k[i]) == DIRECT - 1);
        CHECK(links(k[i], DIRECT - 1, PSNR_ROOM_LINK_DIRECT));
    }
    CHECK(psnr_room_state(k[DIRECT]) == PSNR_ROOM_FAILED && psnr_room_error(k[DIRECT]) == PSNR_ROOM_E_SERVER);
    CHECK(t[DIRECT].closed == 1 && t[DIRECT].closed_reason == PSNR_ROOM_E_SERVER);
    printf("server lost: the %d direct players stay in the room with %d direct links; the relayed player left them, its room closed\n",
           DIRECT, DIRECT * (DIRECT - 1));

    /* 50 datagrams from each of the four to each other one, after the loss */
    for (j = 0; j < 50; j++) {
        for (i = 0; i < DIRECT; i++) {
            uint8_t msg[8];
            msg[0] = (uint8_t)i; msg[1] = (uint8_t)j; memset(msg + 2, 0xA5, 6);
            CHECK(psnr_room_broadcast(k[i], msg, sizeof(msg)) == DIRECT - 1);
        }
    }
    {
        int got[DIRECT];
        memset(got, 0, sizeof(got));
        for (round = 0; round < 1000; round++) {   /* up to about 10 s */
            int done = 1;
            for (i = 0; i < DIRECT; i++) {
                uint8_t buf[64];
                uint16_t from;
                int n;
                while ((n = psnr_room_recv(k[i], &from, buf, sizeof(buf), 0)) > 0) {
                    CHECK(n == 8 && buf[0] < DIRECT && buf[0] != i && buf[2] == 0xA5);
                    got[i]++;
                }
                CHECK(n >= 0);
                psnr_room_step(k[i], 2);
                drain(k[i], &t[i]);
                done = done && got[i] == 50 * (DIRECT - 1);
            }
            if (done) break;
        }
        for (i = 0; i < DIRECT; i++) CHECK(got[i] == 50 * (DIRECT - 1));
    }
    printf("after the loss: 50 datagrams from each direct player to each other one, all arrived\n");

    /* One player leaves with no server to say so: the others drop it once its direct path is silent (about 3.5 s). */
    psnr_room_close(k[DIRECT - 1]);
    k[DIRECT - 1] = NULL;
    psnr_room_close(k[DIRECT]);
    k[DIRECT] = NULL;
    for (round = 0; round < 1000; round++) {   /* up to about 10 s */
        int done = 1;
        step_all(k, DIRECT - 1, t, 1);
        for (i = 0; i < DIRECT - 1; i++) done = done && t[i].lost_members == 2;
        if (done) break;
    }
    for (i = 0; i < DIRECT - 1; i++) {
        CHECK(t[i].lost_members == 2 && psnr_room_state(k[i]) == PSNR_ROOM_IN_ROOM);
        CHECK(psnr_room_member_count(k[i]) == DIRECT - 2 && links(k[i], DIRECT - 2, PSNR_ROOM_LINK_DIRECT));
    }
    printf("a player left without a server: the other %d dropped it after its direct path went silent, and kept the room\n",
           DIRECT - 1);

    /* The last two: when one goes, the other has nobody left and its room closes. */
    psnr_room_close(k[DIRECT - 2]);
    k[DIRECT - 2] = NULL;
    for (round = 0; round < 1000; round++) {
        step_all(k, DIRECT - 2, t, 1);
        if (t[0].lost_members == 3 && t[1].lost_members == 3) break;
    }
    CHECK(t[0].lost_members == 3 && t[1].lost_members == 3);
    CHECK(psnr_room_state(k[0]) == PSNR_ROOM_IN_ROOM && psnr_room_state(k[1]) == PSNR_ROOM_IN_ROOM);
    printf("two players left: they keep the room between them\n");
    psnr_room_close(k[1]);
    k[1] = NULL;
    for (round = 0; round < 1000 && psnr_room_state(k[0]) != PSNR_ROOM_FAILED; round++) {   /* up to about 10 s */
        psnr_room_step(k[0], 10);
        drain(k[0], &t[0]);
    }
    CHECK(psnr_room_state(k[0]) == PSNR_ROOM_FAILED && psnr_room_error(k[0]) == PSNR_ROOM_E_SERVER);
    CHECK(t[0].closed == 1 && t[0].closed_reason == PSNR_ROOM_E_SERVER);
    printf("the last player alone: its room closed with PSNR_ROOM_E_SERVER\n");
    psnr_room_close(k[0]);
    printf("room server loss passed\n");
    return 0;
}
