/*
 * test_invites - DRAFT: SEND_INVITE and the INVITE push: the decoder on hand-built payloads, then the request against a
 * live server. The server's Go test (TestCClientInvites) starts this:
 *
 *   test_invites <port>
 */
#include "psnr.h"

#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#  include <windows.h>
#  define sleep_ms(n) Sleep(n)
#else
#  include <unistd.h>
#  define sleep_ms(n) usleep((n) * 1000)
#endif

#define COMM "NPWR00001_00"

static psnr_msg make_msg(uint8_t type, uint8_t* data, uint32_t len)
{
    psnr_msg m;
    m.type = type;
    m.req = 0;
    m.data = data;
    m.len = len;
    return m;
}

/* An INVITE body: from [16] | room u64 | subject | body | data (each a u16 length and bytes). Returns its length. */
static uint32_t invite_body(uint8_t* b, const char* from, uint64_t room, const char* subject, const char* body,
                            const char* data, uint16_t data_len)
{
    uint32_t at = 24;
    memset(b, 0, 16);
    memcpy(b, from, strlen(from));
    psnr_put64(b + 16, room);
    psnr_put16(b + at, (uint16_t)strlen(subject));
    memcpy(b + at + 2, subject, strlen(subject));
    at += 2u + (uint32_t)strlen(subject);
    psnr_put16(b + at, (uint16_t)strlen(body));
    memcpy(b + at + 2, body, strlen(body));
    at += 2u + (uint32_t)strlen(body);
    psnr_put16(b + at, data_len);
    if (data_len) memcpy(b + at + 2, data, data_len);
    return at + 2u + data_len;
}

static void decoder_tests(void)
{
    uint8_t b[24 + 3 * 2 + PSNR_INVITE_SUBJECT_MAX + PSNR_INVITE_BODY_MAX + PSNR_INVITE_DATA_MAX + 4];
    uint8_t big[PSNR_INVITE_DATA_MAX + 1];
    psnr_invite inv;
    psnr_msg m;
    uint32_t n;

    memset(big, 7, sizeof big);
    n = invite_body(b, "alice", 77, "join me", "a game", "\x01\x02\x03", 3);
    m = make_msg(PSNR_INVITE, b, n);
    assert(psnr_invite_parse(&m, &inv));
    assert(strcmp(inv.from, "alice") == 0 && inv.room_id == 77);
    assert(inv.subject_len == 7 && memcmp(inv.subject, "join me", 7) == 0);
    assert(inv.body_len == 6 && memcmp(inv.body, "a game", 6) == 0);
    assert(inv.data_len == 3 && inv.data[0] == 1 && inv.data[2] == 3);

    n = invite_body(b, "alice", 0, "", "", "", 0);
    m = make_msg(PSNR_INVITE, b, n);
    assert(psnr_invite_parse(&m, &inv) && inv.room_id == 0 && inv.subject_len == 0 && inv.body_len == 0 && inv.data_len == 0);

    /* every cut is refused, and so are a byte left over and another type */
    n = invite_body(b, "alice", 5, "s", "b", "d", 1);
    for (uint32_t cut = 0; cut < n; cut++) {
        m = make_msg(PSNR_INVITE, b, cut);
        assert(!psnr_invite_parse(&m, &inv));
    }
    m = make_msg(PSNR_INVITE, b, n + 1);
    b[n] = 0;
    assert(!psnr_invite_parse(&m, &inv));
    m = make_msg(PSNR_NOTICE, b, n);
    assert(!psnr_invite_parse(&m, &inv));
    assert(!psnr_invite_parse(NULL, &inv));

    /* a name with bytes outside printable ASCII is shown with '?', as everywhere in the SDK */
    n = invite_body(b, "al\x01ice", 1, "", "", "", 0);
    m = make_msg(PSNR_INVITE, b, n);
    assert(psnr_invite_parse(&m, &inv) && strcmp(inv.from, "al?ice") == 0);

    /* limits: exactly at the limit decodes, one over does not */
    {
        uint8_t* p = (uint8_t*)calloc(1, 24 + 6 + PSNR_INVITE_DATA_MAX + 1 + 2);
        assert(p);
        psnr_put16(p + 24, 0);
        psnr_put16(p + 26, 0);
        psnr_put16(p + 28, PSNR_INVITE_DATA_MAX);
        memcpy(p + 30, big, PSNR_INVITE_DATA_MAX);
        m = make_msg(PSNR_INVITE, p, 30 + PSNR_INVITE_DATA_MAX);
        assert(psnr_invite_parse(&m, &inv) && inv.data_len == PSNR_INVITE_DATA_MAX);
        psnr_put16(p + 28, PSNR_INVITE_DATA_MAX + 1);
        memcpy(p + 30, big, PSNR_INVITE_DATA_MAX + 1);
        m = make_msg(PSNR_INVITE, p, 30 + PSNR_INVITE_DATA_MAX + 1);
        assert(!psnr_invite_parse(&m, &inv));
        /* the same for the subject and the body */
        psnr_put16(p + 24, PSNR_INVITE_SUBJECT_MAX + 1);
        memset(p + 26, 'x', PSNR_INVITE_SUBJECT_MAX + 1);
        psnr_put16(p + 26 + PSNR_INVITE_SUBJECT_MAX + 1, 0);
        psnr_put16(p + 28 + PSNR_INVITE_SUBJECT_MAX + 1, 0);
        m = make_msg(PSNR_INVITE, p, 30 + PSNR_INVITE_SUBJECT_MAX + 1);
        assert(!psnr_invite_parse(&m, &inv));
        psnr_put16(p + 24, 0);
        psnr_put16(p + 26, PSNR_INVITE_BODY_MAX + 1);
        memset(p + 28, 'x', PSNR_INVITE_BODY_MAX + 1);
        psnr_put16(p + 28 + PSNR_INVITE_BODY_MAX + 1, 0);
        m = make_msg(PSNR_INVITE, p, 30 + PSNR_INVITE_BODY_MAX + 1);
        assert(!psnr_invite_parse(&m, &inv));
        free(p);
    }
}

/* Polls c for up to ms milliseconds for a push of the given type; 1 with *out filled, 0 if none came. */
static int wait_push(psnr_client* c, uint8_t type, int ms, psnr_msg* out)
{
    for (; ms > 0; ms -= 10) {
        int r = psnr_poll(c, out);
        assert(r >= 0);
        if (r == 0) {
            sleep_ms(10);
            continue;
        }
        if (out->type == type) return 1;
        psnr_msg_free(out);
    }
    return 0;
}

/* 1 if no push of the given type reaches c within ms, nor before the reply to a GET_CAPS sent after that. The server
 * queues a push to c ahead of any reply it sends c later, so one on its way, however late, is read before that reply.
 * Other pushes are skipped. Otherwise prints a FAIL line naming the check and returns 0. */
static int no_push(psnr_client* c, uint8_t type, int ms, const char* check)
{
    psnr_msg m;
    uint32_t req = 0;   /* the GET_CAPS, once the wait is over */
    int left = ms;
    for (;;) {
        int r = psnr_poll(c, &m);
        if (r < 0) {
            fprintf(stderr, "FAIL %s: the connection ended %s\n", check, req ? "before the GET_CAPS reply" : "during the wait");
            return 0;
        }
        if (r == 1) {
            int mine = req && m.req == req, caps = m.type == PSNR_CAPS, pushed = !mine && m.type == type;
            psnr_msg_free(&m);
            if (pushed) {
                fprintf(stderr, "FAIL %s: a push of type 0x%02X came %s\n", check, type,
                        req ? "before the GET_CAPS reply" : "during the wait");
                return 0;
            }
            if (mine && !caps) fprintf(stderr, "FAIL %s: the GET_CAPS reply is not CAPS\n", check);
            if (mine) return caps;
            continue;
        }
        if (left <= 0) {
            if (req) {
                fprintf(stderr, "FAIL %s: no GET_CAPS reply within 2000 ms\n", check);
                return 0;
            }
            req = psnr_send(c, PSNR_GET_CAPS, NULL, 0);   /* no want field: what c asked for stays as it is */
            if (!req) {
                fprintf(stderr, "FAIL %s: the GET_CAPS was not sent\n", check);
                return 0;
            }
            left = 2000;
            continue;
        }
        sleep_ms(10);
        left -= 10;
    }
}

/* GET_CAPS with the want field; returns the CAPS bits. */
static uint32_t caps(psnr_client* c, uint32_t want)
{
    uint8_t body[4];
    psnr_msg m;
    psnr_caps cp;
    uint32_t bits;
    psnr_put32(body, want);
    assert(psnr_call(c, PSNR_GET_CAPS, body, 4, &m, 2000) == 1);
    assert(psnr_caps_parse(&m, &cp));
    bits = cp.bits;
    psnr_msg_free(&m);
    return bits;
}

int main(int argc, char** argv)
{
    uint16_t port = (uint16_t)(argc > 1 ? atoi(argv[1]) : 36100);
    uint32_t id;
    uint8_t ip[4];
    uint8_t body[16];
    uint8_t big[PSNR_INVITE_DATA_MAX + 1];
    psnr_client *a, *b, *x;
    psnr_msg m;
    psnr_invite inv;
    psnr_room_joined rj;
    uint64_t room;
    int i;

    decoder_tests();
    a = psnr_connect("127.0.0.1", port, COMM, "alice", 0, &id, ip);
    b = psnr_connect("127.0.0.1", port, COMM, "bob", 0, &id, ip);
    x = psnr_connect("127.0.0.1", port, COMM, "xavier", 0, &id, ip);
    assert(a && b && x);
    memset(big, 1, sizeof big);

    /* the capability bit: bit 11 on the wire */
    assert(PSNR_CAP_INVITES == 0x800u && PSNR_WANT_INVITE == 2u);
    assert(caps(b, PSNR_WANT_INVITE) & PSNR_CAP_INVITES);
    assert(caps(x, 0) & PSNR_CAP_INVITES);       /* xavier sees the bit but did not ask for pushes */

    /* alice hosts a room and makes it invite-only */
    {
        uint8_t cr[1 + 4 + 2 + 2 + 2];
        cr[0] = 4;
        psnr_put32(cr + 1, 0);
        psnr_put16(cr + 5, 0);
        psnr_put16(cr + 7, 0);
        psnr_put16(cr + 9, 0);
        assert(psnr_call(a, PSNR_CREATE_ROOM, cr, sizeof cr, &m, 2000) == 1);
        assert(psnr_room_joined_parse(&m, &rj));
        room = rj.room_id;
        psnr_msg_free(&m);
    }
    psnr_put64(body, room);
    body[8] = 1; /* access: by code */
    assert(psnr_call(a, PSNR_SET_ROOM_ACCESS, body, 9, &m, 2000) == 1 && m.type == PSNR_ROOM_ACCESS);
    psnr_msg_free(&m);

    /* bob cannot join by id without an invite */
    psnr_put64(body, room);
    psnr_put16(body + 8, 0);
    assert(psnr_call(b, PSNR_JOIN_ROOM, body, 10, &m, 2000) == 1 && m.type == PSNR_ERROR && psnr_get32(m.data) == PSNR_E_NOT_FOUND);
    psnr_msg_free(&m);

    /* the invite arrives with the three blobs unchanged */
    assert(psnr_send_invite(a, "bob", room, "join me", 7, "a game", 6, "\x09\x08\x07", 3, 2000) == 0);
    assert(wait_push(b, PSNR_INVITE, 2000, &m));
    assert(psnr_invite_parse(&m, &inv) && strcmp(inv.from, "alice") == 0 && inv.room_id == room);
    assert(inv.subject_len == 7 && memcmp(inv.subject, "join me", 7) == 0 && inv.body_len == 6 && inv.data_len == 3 &&
           inv.data[0] == 9);
    psnr_msg_free(&m);

    /* and now bob can join the invite-only room by id */
    assert(psnr_call(b, PSNR_JOIN_ROOM, body, 10, &m, 2000) == 1 && m.type == PSNR_ROOM_JOINED);
    psnr_msg_free(&m);

    /* the same answer, and no push, for a player who did not ask, one who is not here, and oneself */
    assert(psnr_send_invite(a, "xavier", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == 0);
    assert(psnr_send_invite(a, "nobody", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == 0);
    assert(psnr_send_invite(a, "alice", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == 0);
    assert(no_push(x, PSNR_INVITE, 200, "no INVITE for xavier, who did not ask"));

    /* the server's refusals: a room the sender is not in */
    assert(psnr_send_invite(x, "bob", room, "s", 1, "b", 1, NULL, 0, 2000) == PSNR_E_NOT_IN_ROOM);

    /* the SDK's own argument checks send nothing */
    assert(psnr_send_invite(NULL, "bob", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, NULL, 0, NULL, 0, NULL, 0, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "01234567890123456", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "bob", 0, NULL, 1, NULL, 0, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "bob", 0, big, PSNR_INVITE_SUBJECT_MAX + 1, NULL, 0, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "bob", 0, NULL, 0, big, PSNR_INVITE_BODY_MAX + 1, NULL, 0, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "bob", 0, NULL, 0, NULL, 0, big, PSNR_INVITE_DATA_MAX + 1, 2000) == PSNR_AUTH_E_ARG);
    assert(psnr_send_invite(a, "bob", 0, NULL, 0, NULL, 0, NULL, 0, 0) == PSNR_AUTH_E_ARG);

    /* the largest invite goes through */
    assert(psnr_send_invite(a, "bob", 0, big, PSNR_INVITE_SUBJECT_MAX, big, PSNR_INVITE_BODY_MAX, big, PSNR_INVITE_DATA_MAX, 2000) == 0);
    assert(wait_push(b, PSNR_INVITE, 2000, &m));
    assert(psnr_invite_parse(&m, &inv) && inv.subject_len == PSNR_INVITE_SUBJECT_MAX && inv.body_len == PSNR_INVITE_BODY_MAX &&
           inv.data_len == PSNR_INVITE_DATA_MAX);
    psnr_msg_free(&m);

    /* 10 a minute: alice has sent 5 that count (bob, xavier, nobody, alice, the largest), so five more pass and the next is refused */
    for (i = 0; i < 5; i++) assert(psnr_send_invite(a, "bob", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == 0);
    assert(psnr_send_invite(a, "bob", 0, NULL, 0, NULL, 0, NULL, 0, 2000) == PSNR_E_LIMIT);

    psnr_close(a);
    psnr_close(b);
    psnr_close(x);
    printf("invites test passed\n");
    return 0;
}
