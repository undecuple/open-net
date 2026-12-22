/* test_kit_connect_wait.c - the pair and room kits against a server that accepts the connection and never answers HELLO
 * (the Go test's stand-in; its port is argv[1]). The connect and HELLO are one blocking call, so:
 * - psnr_*_wait caps it at the caller's own timeout: when that runs out the kit is still connecting, with no error, and the
 *   next wait tries again (a game polling with a short wait never fails just because the server is slow);
 * - waits that keep running out still end at the overall timeout, with E_SERVER;
 * - psnr_*_step has no budget of its own to cap it with: the connect ends at connect_ms, with E_SERVER. */
#define _POSIX_C_SOURCE 200809L
#include "psnr_pair.h"
#include "psnr_room.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

static long ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long)ts.tv_sec * 1000 + ts.tv_nsec / 1000000;
}

static uint16_t port;

static psnr_pair* pair_to(int connect_ms, int timeout_ms)
{
    psnr_pair_config c;
    psnr_pair* p;
    psnr_pair_config_init(&c);
    snprintf(c.host, sizeof(c.host), "127.0.0.1");
    c.port = port;
    snprintf(c.name, sizeof(c.name), "slow-pair");
    c.connect_ms = connect_ms;
    c.timeout_ms = timeout_ms;
    p = psnr_pair_start(&c);
    CHECK(p != NULL && psnr_pair_state(p) == PSNR_PAIR_CONNECTING_SERVER);
    return p;
}

static psnr_room_kit* room_to(int connect_ms, int timeout_ms)
{
    psnr_room_config c;
    psnr_room_kit* r;
    psnr_room_config_init(&c);
    snprintf(c.host, sizeof(c.host), "127.0.0.1");
    c.port = port;
    snprintf(c.name, sizeof(c.name), "slow-room");
    c.connect_ms = connect_ms;
    c.timeout_ms = timeout_ms;
    r = psnr_room_start(&c);
    CHECK(r != NULL && psnr_room_state(r) == PSNR_ROOM_CONNECTING_SERVER);
    return r;
}

static void pair_checks(void)
{
    psnr_pair* p;
    long t0, took;
    int i;

    p = pair_to(5000, 60000);                       /* the caller's wait runs out first */
    for (i = 0; i < 2; i++) {
        t0 = ms_now();
        CHECK(psnr_pair_wait(p, 200) == PSNR_PAIR_CONNECTING_SERVER);
        took = ms_now() - t0;
        CHECK(psnr_pair_error(p) == PSNR_PAIR_E_NONE && took >= 150 && took < 2000);
    }
    psnr_pair_close(p);

    p = pair_to(5000, 700);                         /* then the overall timeout */
    t0 = ms_now();
    for (i = 0; i < 40 && psnr_pair_wait(p, 200) != PSNR_PAIR_FAILED; i++) {}
    took = ms_now() - t0;
    CHECK(psnr_pair_state(p) == PSNR_PAIR_FAILED && psnr_pair_error(p) == PSNR_PAIR_E_SERVER);
    CHECK(took >= 600 && took < 4000);
    psnr_pair_close(p);

    p = pair_to(300, 60000);                        /* step: connect_ms */
    t0 = ms_now();
    CHECK(psnr_pair_step(p, 0) == PSNR_PAIR_FAILED && psnr_pair_error(p) == PSNR_PAIR_E_SERVER);
    took = ms_now() - t0;
    CHECK(took >= 250 && took < 3000);
    psnr_pair_close(p);
    printf("pair: wait retries, overall timeout and step checked\n");
}

static void room_checks(void)
{
    psnr_room_kit* r;
    long t0, took;
    int i;

    r = room_to(5000, 60000);
    for (i = 0; i < 2; i++) {
        t0 = ms_now();
        CHECK(psnr_room_wait(r, 200) == PSNR_ROOM_CONNECTING_SERVER);
        took = ms_now() - t0;
        CHECK(psnr_room_error(r) == PSNR_ROOM_E_NONE && took >= 150 && took < 2000);
    }
    psnr_room_close(r);

    r = room_to(5000, 700);
    t0 = ms_now();
    for (i = 0; i < 40 && psnr_room_wait(r, 200) != PSNR_ROOM_FAILED; i++) {}
    took = ms_now() - t0;
    CHECK(psnr_room_state(r) == PSNR_ROOM_FAILED && psnr_room_error(r) == PSNR_ROOM_E_SERVER);
    CHECK(took >= 600 && took < 4000);
    psnr_room_close(r);

    r = room_to(300, 60000);
    t0 = ms_now();
    CHECK(psnr_room_step(r, 0) == PSNR_ROOM_FAILED && psnr_room_error(r) == PSNR_ROOM_E_SERVER);
    took = ms_now() - t0;
    CHECK(took >= 250 && took < 3000);
    psnr_room_close(r);
    printf("room: wait retries, overall timeout and step checked\n");
}

int main(int argc, char** argv)
{
    CHECK(argc == 2 && atoi(argv[1]) > 0 && atoi(argv[1]) < 65536);
    port = (uint16_t)atoi(argv[1]);
    pair_checks();
    room_checks();
    printf("native kit connect wait passed\n");
    return 0;
}
