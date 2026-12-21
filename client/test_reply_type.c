/* SPDX-License-Identifier: MIT (see LICENSE) */
/* Exercise psnr_call down to the frame reader without a socket. Link with --wrap=send,--wrap=recv.
 * Each reply is waiting in the receive buffer, as if a read had already brought it in. */
#include <assert.h>
#ifndef PSNR_SOURCE
#define PSNR_SOURCE "psnr.c"
#endif
#include PSNR_SOURCE
#include "examples/guide/psnr_util.h"

ssize_t __wrap_send(int s, const void* p, size_t n, int flags)
{
    (void)s; (void)p; (void)flags;
    return (ssize_t)n;
}

ssize_t __wrap_recv(int s, void* p, size_t n, int flags)
{
    (void)s; (void)p; (void)n; (void)flags;
    errno = EAGAIN;
    return -1;
}

static psnr_client c;

static void answer(uint8_t type)
{
    assert(c.rx_len == 0);
    c.rx[0] = type;
    psnr_put16(c.rx + 1, 8);
    psnr_put32(c.rx + 3, c.next_req + 1);
    psnr_put32(c.rx + 7, PSNR_E_BAD_REQUEST);
    c.rx_len = 11;
}

static void check(uint8_t request, uint8_t want)
{
    psnr_msg m;
    answer(want == PSNR_OK ? PSNR_CAPS : PSNR_OK);
    assert(psnr_call(&c, request, NULL, 0, &m, 0) == PSNR_AUTH_E_REPLY);
    assert(!m.data && !c.dead && !c.q_n && !c.q_bytes);

    answer(want);
    assert(psnr_call(&c, request, NULL, 0, &m, 0) == 1 && m.type == want);
    psnr_msg_free(&m);

    answer(PSNR_ERROR);
    assert(psnr_call(&c, request, NULL, 0, &m, 0) == 1 && m.type == PSNR_ERROR);
    assert(m.len == 4 && psnr_get32(m.data) == PSNR_E_BAD_REQUEST);
    psnr_msg_free(&m);
}

int main(void)
{
    psnr_msg m;
    uint32_t err;
    c.s = BAD_SOCK;
    c.rx_cap = 8192;
    c.rx = (uint8_t*)malloc(c.rx_cap);
    assert(c.rx);

    check(PSNR_HELLO, PSNR_HELLO_ACK);
    check(PSNR_PEER_AUTH, PSNR_OK);
    check(PSNR_GET_CAPS, PSNR_CAPS);
    check(PSNR_AUTH, PSNR_OK);
    check(PSNR_SET_COMPAT_KEY, PSNR_OK);
    check(PSNR_CREATE_ROOM, PSNR_ROOM_JOINED);
    check(PSNR_SEARCH_ROOMS, PSNR_ROOM_LIST);
    check(PSNR_JOIN_ROOM, PSNR_ROOM_JOINED);
    check(PSNR_LEAVE_ROOM, PSNR_OK);
    check(PSNR_SET_ROOM_DATA, PSNR_OK);
    check(PSNR_ROOM_MESSAGE, PSNR_OK);
    check(PSNR_KICK_MEMBER, PSNR_OK);
    check(PSNR_SET_ROOM_ACCESS, PSNR_ROOM_ACCESS);
    check(PSNR_JOIN_BY_CODE, PSNR_ROOM_JOINED);
    check(PSNR_GET_ROOM_ACCESS, PSNR_ROOM_ACCESS);
    check(PSNR_SET_MEMBER_DATA, PSNR_OK);
    check(PSNR_GET_ROOMS_EXTERNAL, PSNR_ROOMS_EXTERNAL);
    check(PSNR_GET_USERS, PSNR_USERS);
    check(PSNR_SEND_INVITE, PSNR_OK);
    check(PSNR_RECORD_SCORE, PSNR_SCORE_RECORDED);
    check(PSNR_GET_RANKING, PSNR_RANKING);
    check(PSNR_GET_RANKING_BY_ID, PSNR_RANKING);
    check(PSNR_STREAM_CONNECT, PSNR_STREAM_READY);
    check(PSNR_STREAM_ACCEPT, PSNR_STREAM_READY);

    /* A bad reply is distinct from a failed send in every blocking helper. */
    answer(PSNR_CAPS);
    assert(psnr_auth(&c, "x", 1, 1) == PSNR_AUTH_E_REPLY);
    answer(PSNR_CAPS);
    assert(psnr_set_compat_key(&c, "x", 1) == PSNR_AUTH_E_REPLY);
    answer(PSNR_CAPS);
    assert(psnr_set_member_data(&c, 1, NULL, 0, 1) == PSNR_AUTH_E_REPLY);
    answer(PSNR_CAPS);
    assert(psnr_send_invite(&c, "a", 1, NULL, 0, NULL, 0, NULL, 0, 1) == PSNR_AUTH_E_REPLY);

    answer(PSNR_OK);
    assert(call_ok(&c, PSNR_GET_CAPS, NULL, 0, PSNR_CAPS, &m, &err) == CALL_ODD);

    /* A push and a reply to a different id still belong to psnr_poll. */
    answer(PSNR_OK);
    memmove(c.rx + 10, c.rx, c.rx_len);
    c.rx[0] = PSNR_NOTICE;
    psnr_put16(c.rx + 1, 0);
    c.rx[3] = PSNR_OK;
    psnr_put16(c.rx + 4, 4);
    psnr_put32(c.rx + 6, 77);
    c.rx_len += 10;
    assert(psnr_call(&c, PSNR_GET_CAPS, NULL, 0, &m, 0) == PSNR_AUTH_E_REPLY);
    assert(psnr_poll(&c, &m) == 1 && m.type == PSNR_NOTICE && m.req == 0);
    psnr_msg_free(&m);
    assert(psnr_poll(&c, &m) == 1 && m.type == PSNR_OK && m.req == 77);
    psnr_msg_free(&m);
    assert(psnr_poll(&c, &m) == 0);

    free(c.rx);
    puts("test_reply_type: passed");
    return 0;
}
