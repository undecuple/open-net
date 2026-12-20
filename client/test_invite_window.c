/* The window between CREATE_ROOM and SET_ROOM_ACCESS of an invite-only host, for the pair kit and the room kit, against a real
 * in-process server (server/client_kit_paths_test.go, TestCClientInviteWindow). Usage: test_invite_window PORT
 *
 * Both kits create the room public (CREATE_ROOM flags 0) and make it invite-only with SET_ROOM_ACCESS once the reply has
 * come. The kits are driven by the caller, so the test steps the host one call at a time and, between calls, lets a third
 * client look for the room with SEARCH_ROOMS and join it by its ID. A host that is never stepped cannot send
 * SET_ROOM_ACCESS, so this is deterministic.
 *
 * Today the window is open: the third client finds the room and joins it, and the host's kit then sees MEMBER_JOINED before
 * its access reply and fails with E_REFUSED (it never admits the stranger). The test prints "invite window open" for each kit
 * and exits 0; the Go test treats that as the expected result of a known limit (docs/pair-kit.md, "Known limits"). Once the
 * kits create the room invite-only (a CAPS-gated CREATE_ROOM flag, a server change), the third client finds nothing, the
 * host gets its code, and the test prints "invite window closed"; the Go test then fails so that it is made strict. */
#include "psnr_pair.h"
#include "psnr_room.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define TITLE "WINDOW-TEST"

static int port;

/* The third client's look: the ID of a room SEARCH_ROOMS lists for the title, or 0. */
static uint64_t search(psnr_client* c)
{
    static const uint8_t body[4] = { 0, 0, 0, 100 };   /* start u16, max u16 */
    psnr_msg reply;
    psnr_cursor cur;
    psnr_room room;
    uint64_t found = 0;
    CHECK(psnr_call(c, PSNR_SEARCH_ROOMS, body, sizeof(body), &reply, 5000) == 1);
    CHECK(psnr_room_list_parse(&reply, &cur, NULL));
    while (psnr_room_next(&cur, &room)) if (!found) found = room.room_id;
    psnr_msg_free(&reply);
    return found;
}

/* 1 if the third client got into the room by its ID. */
static int join(psnr_client* c, uint64_t room)
{
    uint8_t body[10];
    psnr_msg reply;
    int ok;
    memset(body, 0, sizeof(body));
    psnr_put64(body, room);   /* room_id u64, empty member_data blob */
    CHECK(psnr_call(c, PSNR_JOIN_ROOM, body, sizeof(body), &reply, 5000) == 1);
    ok = reply.type == PSNR_ROOM_JOINED;
    psnr_msg_free(&reply);
    return ok;
}

/* Between two calls of the host: up to 300 ms of searching, then a join if the room is listed. 1 if the third client is in. */
static int look_and_join(psnr_client* c, uint64_t* room)
{
    int i;
    for (i = 0; i < 30; i++) {
        uint64_t id = search(c);
        if (id) { *room = id; return join(c, id); }
        usleep(10000);
    }
    return 0;
}

typedef struct {
    int (*step)(void* h);            /* one call of the host's kit, without waiting; returns nonzero once it is FAILED */
    int (*admitted)(void* h);        /* nonzero once the host has its room (and code) */
    int (*error)(void* h);
    const char* (*error_text)(int e);
    int refused;                     /* the kit's E_REFUSED */
} kit;

static int pair_step(void* h) { return psnr_pair_step((psnr_pair*)h, 0) == PSNR_PAIR_FAILED; }
static int pair_admitted(void* h) { return psnr_pair_room((psnr_pair*)h) != 0 && psnr_pair_code((psnr_pair*)h)[0] != 0; }
static int pair_error(void* h) { return psnr_pair_error((psnr_pair*)h); }
static int room_step(void* h) { return psnr_room_step((psnr_room_kit*)h, 0) == PSNR_ROOM_FAILED; }
static int room_admitted(void* h) { return psnr_room_id((psnr_room_kit*)h) != 0 && psnr_room_code((psnr_room_kit*)h)[0] != 0; }
static int room_error(void* h) { return psnr_room_error((psnr_room_kit*)h); }

/* 1: open (the third client got in, the host failed with E_REFUSED); 0: closed (nobody found it, the host has its code). */
static int window(const char* label, const kit* k, void* host)
{
    uint32_t user = 0;
    uint8_t pub[4];
    uint64_t room = 0;
    psnr_client* third = psnr_connect_timeout("127.0.0.1", (uint16_t)port, TITLE, "window-third", 0, &user, pub, 5000);
    int i, joined = 0, failed = 0;
    CHECK(third != NULL);
    for (i = 0; i < 200 && !joined && !failed && !k->admitted(host); i++) {
        failed = k->step(host);
        if (!failed && !k->admitted(host)) joined = look_and_join(third, &room);
    }
    for (i = 0; i < 200 && !failed && !k->admitted(host); i++) {   /* let the host go on: up to 5 s */
        failed = k->step(host);
        usleep(25000);
    }
    psnr_close(third);
    if (joined && failed && k->error(host) == k->refused) {
        printf("%s: invite window open: a third client found the room with SEARCH_ROOMS and joined it by ID before SET_ROOM_ACCESS; "
               "the host failed: %s\n", label, k->error_text(k->error(host)));
        return 1;
    }
    if (!joined && !failed && k->admitted(host)) {
        printf("%s: invite window closed: SEARCH_ROOMS never listed the room and the host has its code\n", label);
        return 0;
    }
    fprintf(stderr, "%s: unexpected: third client joined %d, host failed %d (%s), host admitted %d\n", label, joined, failed,
            k->error_text(k->error(host)), k->admitted(host));
    exit(1);
}

int main(int argc, char** argv)
{
    kit pk = { pair_step, pair_admitted, pair_error, psnr_pair_error_text, PSNR_PAIR_E_REFUSED };
    kit rk = { room_step, room_admitted, room_error, psnr_room_error_text, PSNR_ROOM_E_REFUSED };
    CHECK(argc == 2);
    port = atoi(argv[1]);
    {
        psnr_pair_config cfg;
        psnr_pair* host;
        psnr_pair_config_init(&cfg);
        snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
        cfg.port = (uint16_t)port;
        snprintf(cfg.title, sizeof(cfg.title), TITLE);
        snprintf(cfg.name, sizeof(cfg.name), "window-pair");
        cfg.timeout_ms = 20000;
        host = psnr_pair_start(&cfg);
        CHECK(host != NULL);
        window("pair kit", &pk, host);
        psnr_pair_close(host);
    }
    {
        psnr_room_config cfg;
        psnr_room_kit* host;
        psnr_room_config_init(&cfg);
        snprintf(cfg.host, sizeof(cfg.host), "127.0.0.1");
        cfg.port = (uint16_t)port;
        snprintf(cfg.title, sizeof(cfg.title), TITLE);
        snprintf(cfg.name, sizeof(cfg.name), "window-room");
        cfg.timeout_ms = 20000;
        host = psnr_room_start(&cfg);
        CHECK(host != NULL);
        window("room kit", &rk, host);
        psnr_room_close(host);
    }
    printf("native invite window done\n");
    return 0;
}
