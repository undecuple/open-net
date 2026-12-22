/*
 * test_matching2 - SET_MEMBER_DATA, GET_ROOMS_EXTERNAL and GET_USERS: the decoders on hand-built payloads, then the
 * requests against a live server. The server's Go test (TestCClientMatching2) starts this:
 *
 *   test_matching2 <port>   (or --decoders for just the hand-built payloads)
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

static void decoder_tests(void)
{
    uint8_t b[128];
    psnr_msg m;
    psnr_member_data md;
    psnr_cursor c;
    psnr_room_external re;
    psnr_user u;

    /* MEMBER_DATA: room u64 | member u16 | blob */
    memset(b, 0, sizeof b);
    psnr_put64(b, 0x1122334455ull);
    psnr_put16(b + 8, 7);
    psnr_put16(b + 10, 3);
    memcpy(b + 12, "abc", 3);
    m = make_msg(PSNR_MEMBER_DATA, b, 15);
    assert(psnr_member_data_parse(&m, &md) && md.room_id == 0x1122334455ull && md.member_id == 7 && md.data_len == 3 &&
           memcmp(md.data, "abc", 3) == 0);
    m.len = 14;
    assert(!psnr_member_data_parse(&m, &md));     /* blob cut short */
    m.len = 16;
    assert(!psnr_member_data_parse(&m, &md));     /* a byte left over */
    m.len = 9;
    assert(!psnr_member_data_parse(&m, &md));     /* no room for the member */
    m = make_msg(PSNR_ROOM_DATA, b, 15);
    assert(!psnr_member_data_parse(&m, &md));     /* another type */

    /* ROOMS_EXTERNAL: count u8, then room u64 | found u8 [| owner [16] | cur | max | flags u32 | blob] */
    memset(b, 0, sizeof b);
    b[0] = 2;
    psnr_put64(b + 1, 99);
    b[9] = 1;
    memcpy(b + 10, "alice", 5);
    b[26] = 2;
    b[27] = 4;
    psnr_put32(b + 28, 0x0A0B0C0Du);
    psnr_put16(b + 32, 2);
    memcpy(b + 34, "ex", 2);
    psnr_put64(b + 36, 5);                        /* second entry: not found */
    b[44] = 0;
    m = make_msg(PSNR_ROOMS_EXTERNAL, b, 45);
    assert(psnr_rooms_external_parse(&m, &c) && c.count == 2);
    assert(psnr_room_external_next(&c, &re) && re.room_id == 99 && re.found == 1 && re.room.room_id == 99 &&
           strcmp(re.room.owner, "alice") == 0 && re.room.cur == 2 && re.room.max == 4 && re.room.flags == 0x0A0B0C0Du &&
           re.room.external_len == 2 && memcmp(re.room.external, "ex", 2) == 0);
    assert(psnr_room_external_next(&c, &re) && re.room_id == 5 && re.found == 0 && re.room.external_len == 0);
    assert(!psnr_room_external_next(&c, &re));    /* the end */
    m.len = 44;
    assert(!psnr_rooms_external_parse(&m, &c));   /* the last entry cut short */
    m.len = 46;
    assert(!psnr_rooms_external_parse(&m, &c));   /* a byte left over */
    m.len = 35;
    b[0] = 1;
    assert(!psnr_rooms_external_parse(&m, &c));   /* blob cut short */
    m.len = 36;
    assert(psnr_rooms_external_parse(&m, &c) && c.count == 1);   /* the first entry alone */
    m.len = 37;
    assert(!psnr_rooms_external_parse(&m, &c));   /* a byte left over after one entry */
    m.len = 36;
    b[9] = 2;
    assert(!psnr_rooms_external_parse(&m, &c));   /* found is 0 or 1 */
    m = make_msg(PSNR_USERS, b, 0);
    assert(!psnr_rooms_external_parse(&m, &c));   /* another type */

    /* USERS: 18 bytes per name, no count */
    memset(b, 0, sizeof b);
    memcpy(b, "alice", 5);
    b[16] = 1;
    b[17] = 3;
    memcpy(b + 18, "zed", 3);
    m = make_msg(PSNR_USERS, b, 36);
    assert(psnr_users_parse(&m, &c) && c.count == 2);
    assert(psnr_user_next(&c, &u) && strcmp(u.online_id, "alice") == 0 && u.online == 1 && u.in_room_count == 3);
    assert(psnr_user_next(&c, &u) && strcmp(u.online_id, "zed") == 0 && u.online == 0 && u.in_room_count == 0);
    assert(!psnr_user_next(&c, &u));
    m.len = 35;
    assert(!psnr_users_parse(&m, &c));            /* not a whole number of entries */
    m.len = 0;
    assert(!psnr_users_parse(&m, &c));            /* the server never sends none */
    m = make_msg(PSNR_ROOMS_EXTERNAL, b, 36);
    assert(!psnr_users_parse(&m, &c));            /* another type */
    b[16] = 2;
    m = make_msg(PSNR_USERS, b, 36);
    assert(psnr_users_parse(&m, &c) && !psnr_user_next(&c, &u)); /* online is 0 or 1 */

    /* Same length, different layouts. Only the requested count distinguishes the two. */
    {
        uint8_t rows[13 * 18] = {0};
        psnr_user_room ur;
        for (int i = 0; i < 13; i++) rows[i * 18] = (uint8_t)('a' + i);
        m = make_msg(PSNR_USERS, rows, sizeof rows);
        assert(!psnr_users_parse_count(&m, 13, 1, &c));
        assert(psnr_users_parse_count(&m, 13, 0, &c));
        for (int i = 0; i < 13; i++) assert(psnr_user_next(&c, &u) && u.online_id[0] == 'a' + i);
        assert(!c.count && !c.left);

        memset(rows, 0, sizeof rows);
        for (int i = 0; i < 9; i++) {
            rows[i * 26] = (uint8_t)('a' + i);
            rows[i * 26 + 16] = rows[i * 26 + 17] = 1;
            psnr_put64(rows + i * 26 + 18, (uint64_t)i + 1);
        }
        assert(!psnr_users_parse_count(&m, 9, 0, &c));
        assert(psnr_users_parse_count(&m, 9, 1, &c));
        for (int i = 0; i < 9; i++) assert(psnr_user_room_next(&c, &ur) && ur.room_id == (uint64_t)i + 1);
        assert(!c.count && !c.left);
        assert(!psnr_users_parse_count(&m, 0, 1, &c));
        assert(!psnr_users_parse_count(&m, 9, 1, NULL));
        m.len--;
        assert(!psnr_users_parse_count(&m, 9, 1, &c));
    }

    /* arguments */
    assert(psnr_set_member_data(NULL, 1, "x", 1, 1000) == PSNR_AUTH_E_ARG);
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

/* CREATE_ROOM with the given external blob and no internal or member data; returns the room id. */
static uint64_t create_room(psnr_client* c, uint8_t max, const char* external)
{
    uint8_t body[64];
    size_t n = strlen(external);
    psnr_msg m;
    psnr_room_joined rj;
    uint64_t id;
    body[0] = max;
    psnr_put32(body + 1, 0);
    psnr_put16(body + 5, (uint16_t)n);
    memcpy(body + 7, external, n);
    psnr_put16(body + 7 + n, 0);
    psnr_put16(body + 9 + n, 0);
    assert(psnr_call(c, PSNR_CREATE_ROOM, body, (uint32_t)(11 + n), &m, 2000) == 1);
    assert(psnr_room_joined_parse(&m, &rj));
    id = rj.room_id;
    psnr_msg_free(&m);
    return id;
}

int main(int argc, char** argv)
{
    uint16_t port = (uint16_t)(argc > 1 ? atoi(argv[1]) : 36100);
    uint32_t id;
    uint8_t ip[4];
    uint8_t body[8 + 2 + 3 * 16 + 1];
    psnr_client *a, *b, *x;
    psnr_msg m;
    psnr_caps caps;
    psnr_member_data md;
    psnr_cursor cur;
    psnr_room_external re;
    psnr_user u;
    psnr_room_joined rj;
    uint64_t room;

    decoder_tests();
    if (argc == 2 && strcmp(argv[1], "--decoders") == 0) return 0;
    a = psnr_connect("127.0.0.1", port, COMM, "alice", 0, &id, ip);
    b = psnr_connect("127.0.0.1", port, COMM, "bob", 0, &id, ip);
    x = psnr_connect("127.0.0.1", port, COMM, "xavier", 0, &id, ip);
    assert(a && b && x);

    /* the capability bit: bit 10 on the wire */
    assert(PSNR_CAP_MATCHING2 == 0x400u);
    assert(psnr_call(a, PSNR_GET_CAPS, NULL, 0, &m, 2000) == 1);
    assert(psnr_caps_parse(&m, &caps) && (caps.bits & PSNR_CAP_MATCHING2));
    psnr_msg_free(&m);

    /* alice hosts, bob joins; alice reads the MEMBER_JOINED */
    room = create_room(a, 4, "stage");
    psnr_put64(body, room);
    psnr_put16(body + 8, 2);
    memcpy(body + 10, "b0", 2);
    assert(psnr_call(b, PSNR_JOIN_ROOM, body, 12, &m, 2000) == 1);
    assert(psnr_room_joined_parse(&m, &rj));
    psnr_msg_free(&m);
    assert(wait_push(a, PSNR_MEMBER_JOINED, 2000, &m));
    psnr_msg_free(&m);

    /* bob changes his data: alice gets the push, bob does not */
    assert(psnr_set_member_data(b, room, "new data", 8, 2000) == 0);
    assert(wait_push(a, PSNR_MEMBER_DATA, 2000, &m));
    assert(psnr_member_data_parse(&m, &md) && md.room_id == room && md.member_id != 0 && md.data_len == 8 &&
           memcmp(md.data, "new data", 8) == 0);
    psnr_msg_free(&m);
    assert(no_push(b, PSNR_MEMBER_DATA, 200, "no MEMBER_DATA for bob about his own change"));
    assert(psnr_set_member_data(b, room, NULL, 0, 2000) == 0);   /* empty is allowed */

    /* someone who is not a member cannot */
    assert(psnr_set_member_data(x, room, "no", 2, 2000) == PSNR_E_NOT_IN_ROOM);

    /* xavier looks at alice's room by id: found, with its external data; an unknown id is not found */
    body[0] = 2;
    psnr_put64(body + 1, room);
    psnr_put64(body + 9, 424242);
    assert(psnr_call(x, PSNR_GET_ROOMS_EXTERNAL, body, 17, &m, 2000) == 1);
    assert(psnr_rooms_external_parse(&m, &cur) && cur.count == 2);
    assert(psnr_room_external_next(&cur, &re) && re.found && re.room_id == room && strcmp(re.room.owner, "alice") == 0 &&
           re.room.cur == 2 && re.room.max == 4 && re.room.external_len == 5 && memcmp(re.room.external, "stage", 5) == 0);
    assert(psnr_room_external_next(&cur, &re) && re.room_id == 424242 && !re.found);
    psnr_msg_free(&m);

    /* xavier asks who is around: alice owns a public room, bob is only a member of it, zed does not exist */
    body[0] = 3;
    memset(body + 1, 0, 3 * 16);
    memcpy(body + 1, "alice", 5);
    memcpy(body + 17, "bob", 3);
    memcpy(body + 33, "zed", 3);
    assert(psnr_call(x, PSNR_GET_USERS, body, 1 + 3 * 16, &m, 2000) == 1);
    assert(psnr_users_parse_count(&m, 3, 0, &cur) && cur.count == 3);
    assert(psnr_user_next(&cur, &u) && strcmp(u.online_id, "alice") == 0 && u.online == 1 && u.in_room_count == 1);
    assert(psnr_user_next(&cur, &u) && strcmp(u.online_id, "bob") == 0 && u.online == 0 && u.in_room_count == 0);
    assert(psnr_user_next(&cur, &u) && strcmp(u.online_id, "zed") == 0 && u.online == 0);
    psnr_msg_free(&m);

    /* the same names with the room byte: alice's room id comes back, bob and zed get 0 (bit 0 of the last byte is what counts) */
    {
        psnr_user_room ur;
        body[1 + 3 * 16] = 3;
        assert(psnr_call(x, PSNR_GET_USERS, body, 1 + 3 * 16 + 1, &m, 2000) == 1);
        assert(psnr_users_parse_count(&m, 3, 1, &cur) && cur.count == 3);
        assert(!psnr_users_parse(&m, &cur));      /* 26-byte entries are not 18-byte ones: 78 is 4.33 of them */
        assert(psnr_user_room_next(&cur, &ur) && strcmp(ur.user.online_id, "alice") == 0 && ur.user.online == 1 && ur.room_id == room);
        assert(psnr_user_room_next(&cur, &ur) && strcmp(ur.user.online_id, "bob") == 0 && ur.user.online == 0 && ur.room_id == 0);
        assert(psnr_user_room_next(&cur, &ur) && strcmp(ur.user.online_id, "zed") == 0 && ur.room_id == 0);
        assert(!psnr_user_room_next(&cur, &ur));
        psnr_msg_free(&m);
        assert(PSNR_CAP_USERS_ROOM == 0x4000u);
        /* the decoder on hand-built entries: a short one, an online byte over 1 and the wrong type are refused */
        {
            uint8_t e[26];
            memset(e, 0, sizeof e);
            memcpy(e, "x", 1);
            e[16] = 1;
            e[17] = 1;
            e[25] = 7;
            m = make_msg(PSNR_USERS, e, 26);
            assert(psnr_users_room_parse(&m, &cur) && psnr_user_room_next(&cur, &ur) && ur.room_id == 7 && ur.user.in_room_count == 1);
            m.len = 18;
            assert(!psnr_users_room_parse(&m, &cur));
            m.len = 0;
            assert(!psnr_users_room_parse(&m, &cur));
            e[16] = 2;
            m = make_msg(PSNR_USERS, e, 26);
            assert(psnr_users_room_parse(&m, &cur) && !psnr_user_room_next(&cur, &ur));
            m = make_msg(PSNR_ROOMS_EXTERNAL, e, 26);
            assert(!psnr_users_room_parse(&m, &cur));
        }
    }

    /* SEARCH_ROOMS with a flags filter (bit 12): alice's room has flags 0 and one free slot */
    {
        uint8_t sb[12];
        uint16_t total;
        psnr_room rm;
        assert(PSNR_CAP_SEARCH_FILTER == 0x1000u);
        assert(psnr_call(x, PSNR_GET_CAPS, NULL, 0, &m, 2000) == 1 && psnr_caps_parse(&m, &caps) && (caps.bits & PSNR_CAP_SEARCH_FILTER));
        psnr_msg_free(&m);
        psnr_put16(sb, 0);
        psnr_put16(sb + 2, 10);
        psnr_put32(sb + 4, 0x10000000u);   /* mask: leave out the rooms with this bit */
        psnr_put32(sb + 8, 0);
        assert(psnr_call(x, PSNR_SEARCH_ROOMS, sb, 12, &m, 2000) == 1);
        assert(psnr_room_list_parse(&m, &cur, &total) && total == 1 && cur.count == 1);
        assert(psnr_room_next(&cur, &rm) && rm.flags == 0);
        psnr_msg_free(&m);
        psnr_put32(sb + 8, 0x10000000u);   /* only the rooms with this bit: none */
        assert(psnr_call(x, PSNR_SEARCH_ROOMS, sb, 12, &m, 2000) == 1);
        assert(psnr_room_list_parse(&m, &cur, &total) && total == 0 && cur.count == 0);
        psnr_msg_free(&m);
        psnr_put32(sb + 4, 0);             /* a value outside the mask is refused */
        assert(psnr_call(x, PSNR_SEARCH_ROOMS, sb, 12, &m, 2000) == 1 && m.type == PSNR_ERROR && psnr_get32(m.data) == PSNR_E_BAD_REQUEST);
        psnr_msg_free(&m);
    }

    psnr_close(a);
    psnr_close(b);
    psnr_close(x);
    printf("matching2 test passed\n");
    return 0;
}
