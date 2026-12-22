/* test_kit_names.c - a pair and a room kit started against a server that refuses the player's name at HELLO end with
 * their own name-taken error, not "refused" or "unreachable". The server is the Go test's stand-in (TestCClientKitNames),
 * which answers every HELLO with ERROR name taken; its port is argv[1]. */
#include "psnr_pair.h"
#include "psnr_room.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

int main(int argc, char** argv)
{
    psnr_pair_config pc;
    psnr_room_config rc;
    psnr_pair* p;
    psnr_room_kit* r;
    int i;
    CHECK(argc == 2 && atoi(argv[1]) > 0 && atoi(argv[1]) < 65536);

    psnr_pair_config_init(&pc);
    snprintf(pc.host, sizeof(pc.host), "127.0.0.1");
    pc.port = (uint16_t)atoi(argv[1]);
    snprintf(pc.name, sizeof(pc.name), "taken");
    pc.connect_ms = 5000;
    pc.timeout_ms = 10000;
    p = psnr_pair_start(&pc);
    CHECK(p != NULL);
    for (i = 0; i < 200 && psnr_pair_state(p) != PSNR_PAIR_FAILED; i++) psnr_pair_step(p, 50);
    CHECK(psnr_pair_state(p) == PSNR_PAIR_FAILED);
    printf("pair: %s\n", psnr_pair_error_text(psnr_pair_error(p)));
    CHECK(psnr_pair_error(p) == PSNR_PAIR_E_NAME_TAKEN);
    psnr_pair_close(p);

    psnr_room_config_init(&rc);
    snprintf(rc.host, sizeof(rc.host), "127.0.0.1");
    rc.port = (uint16_t)atoi(argv[1]);
    snprintf(rc.name, sizeof(rc.name), "taken");
    rc.connect_ms = 5000;
    rc.timeout_ms = 10000;
    r = psnr_room_start(&rc);
    CHECK(r != NULL);
    for (i = 0; i < 200 && psnr_room_state(r) != PSNR_ROOM_FAILED; i++) psnr_room_step(r, 50);
    CHECK(psnr_room_state(r) == PSNR_ROOM_FAILED);
    printf("room: %s\n", psnr_room_error_text(psnr_room_error(r)));
    CHECK(psnr_room_error(r) == PSNR_ROOM_E_NAME_TAKEN);
    psnr_room_close(r);

    printf("native kit names passed\n");
    return 0;
}
