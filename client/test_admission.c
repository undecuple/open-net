/* SPDX-License-Identifier: MIT */
/* Host and guest admission against server/client_admission_test.go. Keep a failed handle until a fresh one succeeds. */
#include "psnr_pair.h"
#include "psnr_room.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

enum { DENIED, DROPPED, SILENT, LOST, PUBLIC, INVITE };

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
        int live = state != PSNR_PAIR_CONNECTING_SERVER && state != PSNR_PAIR_FAILED;
        check_room(live ? (mode == LOST ? INVITE : mode) : DENIED, psnr_pair_room(p), psnr_pair_code(p), text);
        CHECK(!psnr_pair_peer_name(p)[0] && psnr_pair_path(p) == PSNR_PAIR_PATH_NONE);
    } while (state == PSNR_PAIR_CONNECTING_SERVER || (mode == LOST && state != PSNR_PAIR_FAILED));
    if (mode == PUBLIC || mode == INVITE) CHECK(state == PSNR_PAIR_WAITING_FOR_PEER);
    else {
        CHECK(state == PSNR_PAIR_FAILED);
        CHECK(psnr_pair_error(p) == (mode == DENIED ? PSNR_PAIR_E_REFUSED : PSNR_PAIR_E_SERVER));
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
        int live = state == PSNR_ROOM_IN_ROOM;
        check_room(live ? (mode == LOST ? INVITE : mode) : DENIED, psnr_room_id(r), psnr_room_code(r), text);
        if (mode != LOST) CHECK(!psnr_room_member_count(r) && !psnr_room_next_event(r, &event));
    } while (state == PSNR_ROOM_CONNECTING_SERVER || (mode == LOST && state != PSNR_ROOM_FAILED));
    if (mode == PUBLIC || mode == INVITE) {
        CHECK(state == PSNR_ROOM_IN_ROOM && psnr_room_is_owner(r));
    } else {
        CHECK(state == PSNR_ROOM_FAILED);
        CHECK(psnr_room_error(r) == (mode == DENIED ? PSNR_ROOM_E_REFUSED :
            mode == SILENT ? PSNR_ROOM_E_TIMEOUT : PSNR_ROOM_E_SERVER));
        if (mode == LOST) {
            psnr_room_member info;
            CHECK(psnr_room_next_event(r, &event) && event.type == PSNR_ROOM_EV_MEMBER_JOINED && event.member_id == 2);
            CHECK(psnr_room_next_event(r, &event) && event.type == PSNR_ROOM_EV_ROOM_CLOSED && event.reason == PSNR_ROOM_E_SERVER);
            CHECK(!psnr_room_member_count(r) && !psnr_room_member_info(r, 0, &info) && !psnr_room_member_info_by_id(r, 2, &info));
        }
        CHECK(!psnr_room_my_id(r) && !psnr_room_owner_id(r) && !psnr_room_is_owner(r));
        CHECK(psnr_room_broadcast(r, "x", 1) == -1);
    }
    return r;
}

/* A full-room response marks the numeric request in the mixed case. The
 * dedicated and stale cases must stop after the first code miss. */
static void numeric_guest(uint16_t port, const char* kit, const char* mode)
{
    uint64_t id = !strcmp(mode, "digits-only") ? 0 : !strcmp(mode, "digits-stale") ? 87654321 : 12345678;
    int admitted = !strcmp(mode, "digits-admitted");
    int full = !strcmp(mode, "digits-mixed") || !strcmp(mode, "digits-full");
    if (!strcmp(kit, "pair")) {
        psnr_pair_config cfg = {.host = "127.0.0.1", .port = port, .role = PSNR_PAIR_GUEST,
            .name = "guest", .code = "12345678", .room = id};
        psnr_pair* p = psnr_pair_start(&cfg);
        CHECK(p);
        int state;
        do { state = psnr_pair_step(p, 10); } while (state == PSNR_PAIR_CONNECTING_SERVER);
        if (admitted) {
            CHECK(state == PSNR_PAIR_PUNCHING && psnr_pair_room(p) == 12345678 && !psnr_pair_code(p)[0]);
        } else {
            CHECK(state == PSNR_PAIR_FAILED && psnr_pair_error(p) == (full ? PSNR_PAIR_E_ROOM_FULL : PSNR_PAIR_E_ROOM));
            CHECK(!psnr_pair_room(p) && !psnr_pair_code(p)[0]);
        }
        psnr_pair_close(p);
    } else {
        psnr_room_config cfg = {.host = "127.0.0.1", .port = port, .role = PSNR_ROOM_JOIN,
            .name = "guest", .code = "12345678", .room = id};
        psnr_room_kit* r = psnr_room_start(&cfg);
        CHECK(r);
        int state;
        do { state = psnr_room_step(r, 10); } while (state == PSNR_ROOM_CONNECTING_SERVER);
        if (admitted) {
            CHECK(state == PSNR_ROOM_IN_ROOM && psnr_room_id(r) == 12345678 && !psnr_room_code(r)[0]);
        } else {
            CHECK(state == PSNR_ROOM_FAILED && psnr_room_error(r) == (full ? PSNR_ROOM_E_FULL : PSNR_ROOM_E_NOT_FOUND));
            CHECK(!psnr_room_id(r) && !psnr_room_code(r)[0]);
        }
        psnr_room_close(r);
    }
}

int main(int argc, char** argv)
{
    CHECK(argc == 4);
    uint16_t port = (uint16_t)atoi(argv[1]);
    if (!strncmp(argv[3], "digits-", 7)) {
        numeric_guest(port, argv[2], argv[3]);
        return 0;
    }
    int mode = !strcmp(argv[3], "public") ? PUBLIC : !strcmp(argv[3], "drop") ? DROPPED :
        !strcmp(argv[3], "silent") ? SILENT : !strcmp(argv[3], "lost") ? LOST : DENIED;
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
