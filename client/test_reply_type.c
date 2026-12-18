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

static const uint8_t* stream_bytes;
static size_t stream_left;

ssize_t __wrap_recv(int s, void* p, size_t n, int flags)
{
    (void)s; (void)flags;
    if (stream_left && n) {
        *(uint8_t*)p = *stream_bytes++;   /* split even the echoed id across reads */
        stream_left--;
        return 1;
    }
    errno = EAGAIN;
    return -1;
}

static psnr_client c;

static void answer_body(uint8_t type, uint16_t len)
{
    assert(c.rx_len == 0);
    c.rx[0] = type;
    psnr_put16(c.rx + 1, (uint16_t)(4 + len));
    psnr_put32(c.rx + 3, c.next_req + 1);
    c.rx_len = 7u + len;
}

static void answer(uint8_t type)
{
    answer_body(type, 4);
    psnr_put32(c.rx + 7, PSNR_E_BAD_REQUEST);
}

static void check_ready(uint8_t request, uint8_t reply, uint16_t len, uint32_t id, int ok)
{
    uint8_t frame[8];   /* a header, four bytes and the first raw byte */
    frame[0] = reply;
    psnr_put16(frame + 1, len);
    psnr_put32(frame + 3, id);
    frame[7] = 'x';
    stream_bytes = frame;
    stream_left = sizeof frame;
    assert(stream_ready(BAD_SOCK, request, 1, 0, -1) == ok);
    if (ok) assert(stream_left == 1 && *stream_bytes == 'x');
    stream_left = 0;
}

static void check_leg(uint8_t request)
{
    check_ready(request, PSNR_STREAM_READY, 4, 1, 1);
    check_ready(request, PSNR_STREAM_READY, 0, 1, 0);   /* raw bytes must not supply a missing id */
    check_ready(request, PSNR_STREAM_READY, 5, 1, 0);
    check_ready(request, PSNR_STREAM_READY, 4, 2, 0);
    check_ready(request, PSNR_OK, 4, 1, 0);
}

static void check_relay_hint(void)
{
    psnr_msg m;
    psnr_caps caps;
    c.relay = 1;   /* HELLO_ACK bit 0 with -require-pass relay */
    for (int signed_in = 0; signed_in <= 1; signed_in++) {
        if (signed_in) {
            answer_body(PSNR_OK, 0);
            assert(psnr_auth(&c, "x", 1, 100) == PSNR_AUTH_OK);
        }
        answer_body(PSNR_CAPS, 6);
        psnr_put32(c.rx + 7, signed_in ? 0xA0 : 0x80);   /* bit 7, plus bit 5 after AUTH */
        psnr_put16(c.rx + 11, 0);
        assert(psnr_call(&c, PSNR_GET_CAPS, NULL, 0, &m, 100) == 1 && psnr_caps_parse(&m, &caps));
        assert(psnr_relay_available(&c) == 1);
        assert(!!(caps.bits & PSNR_CAP_RELAY) == signed_in);
        psnr_msg_free(&m);
    }
}

static void check_limits(void)
{
    uint8_t data[10 + 4097] = {0};
    const char* names[101];
    blob_t comment = { data, 65 };
    psnr_msg m;
    uint32_t rank, err, before = c.next_req;
    for (int i = 0; i < 101; i++) names[i] = "a";

    /* Leave a reply queued so a missing check fails immediately, even on the guide's 3 s calls. */
    answer(PSNR_ERROR);
    assert(psnr_set_member_data(&c, 1, data, 4097, 100) == PSNR_AUTH_E_ARG);
    assert(score_record(&c, 1, 0, 0, comment, &rank, &err) == CALL_ODD && err == PSNR_E_BAD_REQUEST);
    assert(score_top(&c, 1, 1, 101, &err) == -1 && err == PSNR_E_BAD_REQUEST && c.next_req == before);
    assert(score_top(&c, 1, 0, 1, &err) == -1 && err == PSNR_E_BAD_REQUEST && c.next_req == before);
    assert(score_by_names(&c, 1, names, 101, &err) == CALL_ODD && err == PSNR_E_BAD_REQUEST);
    assert(c.next_req == before);

    /* At the limits, server errors still reach the caller. Zero rows are also legal. */
    psnr_put32(c.rx + 7, PSNR_E_LIMIT);
    assert(psnr_set_member_data(&c, 1, data, 4096, 100) == PSNR_E_LIMIT);
    answer(PSNR_SCORE_RECORDED);
    comment.n = 64;
    assert(score_record(&c, 1, 0, 0, comment, &rank, &err) == CALL_OK);
    answer_body(PSNR_RANKING, 6);
    memset(c.rx + 7, 0, 6);
    assert(score_top(&c, 1, 1, 100, &err) == 0);
    answer_body(PSNR_RANKING, 6);
    memset(c.rx + 7, 0, 6);
    assert(score_top(&c, 1, 1, 0, &err) == 0);
    answer(PSNR_ERROR);
    assert(score_by_names(&c, 1, names, 100, &err) == CALL_REFUSED);

    /* The raw API still passes through ERROR 1 for an oversized member blob. */
    psnr_put16(psnr_put64(data, 1), 4097);
    answer(PSNR_ERROR);
    assert(psnr_call(&c, PSNR_SET_MEMBER_DATA, data, sizeof data, &m, 100) == 1);
    assert(m.type == PSNR_ERROR && psnr_get32(m.data) == PSNR_E_BAD_REQUEST);
    psnr_msg_free(&m);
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
    check_leg(PSNR_STREAM_CONNECT);
    check_leg(PSNR_STREAM_ACCEPT);
    check_relay_hint();
    check_limits();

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
