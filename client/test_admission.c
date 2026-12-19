/* SPDX-License-Identifier: MIT */
/* Host admission against server/client_admission_test.go. Keep a failed handle until a fresh one succeeds. */
#include "psnr_pair.h"
#include "psnr_room.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

enum { DENIED, DROPPED, SILENT, PUBLIC, INVITE };

static void check_room(int mode, uint64_t id, const char* code, const char* text)
{
    if (mode == PUBLIC) CHECK(id == 42 && !code[0] && !strcmp(text, "42"));
    else if (mode == INVITE) CHECK(id == 42 && !strcmp(code, "ABCD2345") && !strcmp(text, code));
    else CHECK(!id && !code[0] && !text[0]);
}

static psnr_pair* pair_host(uint16_t port, int mode)
{
    psnr_pair_config cfg = {.host = "127.0.0.1", .port = port, .name = "host", .public_room = mode == PUBLIC,
        .timeout_ms = mode == SILENT ? 1200 : 0};
    char text[PSNR_PAIR_ROOM_TEXT_MAX];
    psnr_pair* p = psnr_pair_start(&cfg);
    CHECK(p);
    int state;
    do {
        state = psnr_pair_step(p, 10);
        psnr_pair_room_text(p, text, sizeof(text));
        check_room(state == PSNR_PAIR_CONNECTING_SERVER ? DENIED : mode, psnr_pair_room(p), psnr_pair_code(p), text);
        CHECK(!psnr_pair_peer_name(p)[0] && psnr_pair_path(p) == PSNR_PAIR_PATH_NONE);
    } while (state == PSNR_PAIR_CONNECTING_SERVER);
    if (mode == PUBLIC || mode == INVITE) CHECK(state == PSNR_PAIR_WAITING_FOR_PEER);
    else {
        CHECK(state == PSNR_PAIR_FAILED);
        CHECK(psnr_pair_error(p) == (mode == DROPPED || mode == SILENT ? PSNR_PAIR_E_SERVER : PSNR_PAIR_E_REFUSED));
        CHECK(psnr_pair_send(p, "x", 1) == -1);
    }
    return p;
}

static psnr_room_kit* room_host(uint16_t port, int mode)
{
    psnr_room_config cfg = {.host = "127.0.0.1", .port = port, .name = "host", .public_room = mode == PUBLIC,
        .timeout_ms = mode == SILENT ? 1200 : 0};
    psnr_room_event event;
    char text[PSNR_ROOMKIT_TEXT_MAX];
    psnr_room_kit* r = psnr_room_start(&cfg);
    CHECK(r);
    int state;
    do {
        state = psnr_room_step(r, 10);
        psnr_room_text(r, text, sizeof(text));
        check_room(state == PSNR_ROOM_CONNECTING_SERVER ? DENIED : mode, psnr_room_id(r), psnr_room_code(r), text);
        CHECK(!psnr_room_member_count(r) && !psnr_room_next_event(r, &event));
    } while (state == PSNR_ROOM_CONNECTING_SERVER);
    if (mode == PUBLIC || mode == INVITE) {
        CHECK(state == PSNR_ROOM_IN_ROOM && psnr_room_is_owner(r));
    } else {
        CHECK(state == PSNR_ROOM_FAILED);
        CHECK(psnr_room_error(r) == (mode == DROPPED ? PSNR_ROOM_E_SERVER :
            mode == SILENT ? PSNR_ROOM_E_TIMEOUT : PSNR_ROOM_E_REFUSED));
        CHECK(!psnr_room_my_id(r) && !psnr_room_owner_id(r) && !psnr_room_is_owner(r));
        CHECK(psnr_room_broadcast(r, "x", 1) == -1);
    }
    return r;
}

int main(int argc, char** argv)
{
    CHECK(argc == 4);
    uint16_t port = (uint16_t)atoi(argv[1]);
    int mode = !strcmp(argv[3], "public") ? PUBLIC : !strcmp(argv[3], "drop") ? DROPPED :
        !strcmp(argv[3], "silent") ? SILENT : DENIED;
    if (!strcmp(argv[2], "pair")) {
        psnr_pair* p = pair_host(port, mode);
        if (mode != PUBLIC) psnr_pair_close(pair_host(port, INVITE));
        psnr_pair_close(p);
    } else {
        psnr_room_kit* r = room_host(port, mode);
        if (mode != PUBLIC) psnr_room_close(room_host(port, INVITE));
        psnr_room_close(r);
    }
    return 0;
}
