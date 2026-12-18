/*
 * test_decoders - the typed decoders for the replies and pushes of docs/protocol.md that are not lists: ROOM_ACCESS,
 * SCORE_RECORDED, STREAM_READY, MEMBER_JOINED, MEMBER_LEFT, ROOM_DATA, ROOM_MSG, KICKED, ROUTE, PEER_KEY and STREAM_OFFER.
 * It has no network of its own and two modes:
 *
 *   test_decoders             golden bytes built from the layouts; every one is also cut at each length, given a byte too
 *                             many, and given every other message type, and must then be refused
 *   test_decoders live FILE   decodes the frames in FILE and prints what it read, one line per frame, for the server's
 *                             Go test (TestCClientDecodesLiveFrames) to compare with what the server meant to send. Each line
 *                             of FILE is "<type in hex> <payload in hex>", the payload being what psnr_poll gives in
 *                             psnr_msg.data (after the request id for a reply)
 */
#include "psnr.h"

#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef int (*check_fn)(const psnr_msg*);

static psnr_msg msg(uint8_t type, const uint8_t* data, size_t len)
{
    psnr_msg m;
    m.type = type;
    m.req = 0;
    m.data = (uint8_t*)data;
    m.len = (uint32_t)len;
    return m;
}

/* the decoders as yes/no checks, so one sweep serves them all */
static int ok_room_access(const psnr_msg* m) { psnr_room_access o; return psnr_room_access_parse(m, &o); }
static int ok_score(const psnr_msg* m) { uint32_t r; return psnr_score_recorded_parse(m, &r); }
static int ok_stream_ready(const psnr_msg* m) { return psnr_stream_ready_parse(m); }
static int ok_member_joined(const psnr_msg* m) { psnr_member_joined o; return psnr_member_joined_parse(m, &o); }
static int ok_member_left(const psnr_msg* m) { psnr_member_left o; return psnr_member_left_parse(m, &o); }
static int ok_room_data(const psnr_msg* m) { psnr_room_data o; return psnr_room_data_parse(m, &o); }
static int ok_room_msg(const psnr_msg* m) { psnr_room_msg o; return psnr_room_msg_parse(m, &o); }
static int ok_kicked(const psnr_msg* m) { uint64_t r; return psnr_kicked_parse(m, &r); }
static int ok_route(const psnr_msg* m) { psnr_route o; return psnr_route_parse(m, &o); }
static int ok_peer_key(const psnr_msg* m) { psnr_peer_key o; return psnr_peer_key_parse(m, &o); }
static int ok_stream_offer(const psnr_msg* m) { psnr_stream_offer o; return psnr_stream_offer_parse(m, &o); }

/* The good message must pass; the same bytes must fail cut at any shorter length, with one byte more, under any other type,
 * and with a NULL message. */
static void sweep(const char* name, check_fn ok, uint8_t type, const uint8_t* good, size_t n)
{
    uint8_t* more = (uint8_t*)malloc(n + 1);
    size_t cut;
    unsigned t;
    psnr_msg m = msg(type, good, n);
    if (!ok(&m)) { fprintf(stderr, "%s: the golden message is refused\n", name); exit(1); }
    for (cut = 0; cut < n; cut++) {
        uint8_t* exact = (uint8_t*)malloc(cut ? cut : 1);   /* exactly as long as it claims, so an overread is a sanitizer finding */
        memcpy(exact, good, cut);
        m = msg(type, exact, cut);
        if (ok(&m)) { fprintf(stderr, "%s: accepted when cut to %zu of %zu bytes\n", name, cut, n); exit(1); }
        free(exact);
    }
    memcpy(more, good, n);
    more[n] = 0;
    m = msg(type, more, n + 1);
    if (ok(&m)) { fprintf(stderr, "%s: accepted with a byte too many\n", name); exit(1); }
    for (t = 0; t < 256; t++) {
        if (t == type) continue;
        m = msg((uint8_t)t, good, n);
        if (ok(&m)) { fprintf(stderr, "%s: accepted as type 0x%02X\n", name, t); exit(1); }
    }
    assert(!ok(NULL));
    free(more);
}

static int inside(const uint8_t* p, size_t n, const uint8_t* base, size_t len)
{
    return n == 0 ? (p >= base && p <= base + len) : (p >= base && p + n <= base + len);
}

static void test_room_access(void)
{
    uint8_t b[9];
    psnr_room_access a;
    psnr_msg m;
    b[0] = 1;
    memcpy(b + 1, "K7M2Q9XA", 8);
    m = msg(PSNR_ROOM_ACCESS, b, 9);
    assert(psnr_room_access_parse(&m, &a) && a.mode == 1 && strcmp(a.code, "K7M2Q9XA") == 0);
    sweep("room_access/private", ok_room_access, PSNR_ROOM_ACCESS, b, 9);
    memset(b, 0, 9);
    m = msg(PSNR_ROOM_ACCESS, b, 9);
    assert(psnr_room_access_parse(&m, &a) && a.mode == 0 && a.code[0] == 0);
    sweep("room_access/public", ok_room_access, PSNR_ROOM_ACCESS, b, 9);
    b[0] = 2; memcpy(b + 1, "K7M2Q9XA", 8);                       /* a mode the protocol does not have */
    assert(!ok_room_access(&m));
    b[0] = 0;                                                      /* a public room with a code */
    assert(!ok_room_access(&m));
    b[0] = 1; b[4] = 0;                                            /* an invite-only room with a hole in its code */
    assert(!ok_room_access(&m));
    memset(b + 1, 0, 8);                                           /* or with none */
    assert(!ok_room_access(&m));
    memcpy(b + 1, "AB\x01\x7F\x80\xFFYZ", 8);                      /* bytes that are not printable come out as ? */
    assert(psnr_room_access_parse(&m, &a) && strcmp(a.code, "AB????YZ") == 0 && a.code[8] == 0);
}

static void test_score(void)
{
    uint8_t b[4];
    uint32_t r = 0;
    psnr_msg m;
    psnr_put32(b, 12);
    m = msg(PSNR_SCORE_RECORDED, b, 4);
    assert(psnr_score_recorded_parse(&m, &r) && r == 12);
    sweep("score_recorded", ok_score, PSNR_SCORE_RECORDED, b, 4);
    psnr_put32(b, 0xFFFFFFFFu);
    assert(psnr_score_recorded_parse(&m, &r) && r == 0xFFFFFFFFu);
    psnr_put32(b, 0);                                              /* ranks start at 1 */
    assert(!psnr_score_recorded_parse(&m, &r));
}

static void test_stream_ready(void)
{
    uint8_t b[1] = { 0 };
    psnr_msg m = msg(PSNR_STREAM_READY, NULL, 0);
    assert(psnr_stream_ready_parse(&m));
    m = msg(PSNR_STREAM_READY, b, 0);
    assert(psnr_stream_ready_parse(&m));
    sweep("stream_ready", ok_stream_ready, PSNR_STREAM_READY, b, 0);
    m = msg(PSNR_STREAM_READY, b, 1);
    assert(!psnr_stream_ready_parse(&m));
}

static void put_member(uint8_t* p, uint16_t id, uint32_t user, const char* name, uint16_t port, uint8_t owner, const char* data)
{
    size_t n = strlen(data);
    memset(p, 0, 29);
    psnr_put16(p, id);
    psnr_put32(p + 2, user);
    memcpy(p + 6, name, strlen(name));
    p[22] = 10; p[23] = 1; p[24] = 2; p[25] = 3;
    psnr_put16(p + 26, port);
    p[28] = owner;
    psnr_put16(p + 29, (uint16_t)n);
    memcpy(p + 31, data, n);
}

static void test_member_joined(void)
{
    uint8_t b[8 + 31 + 5];
    psnr_member_joined j;
    psnr_msg m;
    psnr_put64(b, 0x1FFFFFFFFFFFFFull);
    put_member(b + 8, 9, 4242, "bob", 3658, 0, "md-b!");
    m = msg(PSNR_MEMBER_JOINED, b, sizeof b);
    assert(psnr_member_joined_parse(&m, &j));
    assert(j.room_id == 0x1FFFFFFFFFFFFFull && j.member.member_id == 9 && j.member.user_id == 4242 && strcmp(j.member.online_id, "bob") == 0);
    assert(j.member.ip[0] == 10 && j.member.ip[3] == 3 && j.member.p2p_port == 3658 && j.member.owner == 0);
    assert(j.member.data_len == 5 && memcmp(j.member.data, "md-b!", 5) == 0 && inside(j.member.data, 5, b, sizeof b));
    sweep("member_joined", ok_member_joined, PSNR_MEMBER_JOINED, b, sizeof b);
    put_member(b + 8, 1, 1, "x", 0, 1, "");                        /* an empty blob: 8 + 31 bytes */
    m = msg(PSNR_MEMBER_JOINED, b, 8 + 31);
    assert(psnr_member_joined_parse(&m, &j) && j.member.data_len == 0 && j.member.owner == 1);
    sweep("member_joined/empty", ok_member_joined, PSNR_MEMBER_JOINED, b, 8 + 31);
}

static void test_member_left(void)
{
    uint8_t b[12];
    psnr_member_left l;
    psnr_msg m;
    psnr_put64(b, 77); psnr_put16(b + 8, 3); psnr_put16(b + 10, 1);
    m = msg(PSNR_MEMBER_LEFT, b, 12);
    assert(psnr_member_left_parse(&m, &l) && l.room_id == 77 && l.member_id == 3 && l.owner == 1);
    sweep("member_left", ok_member_left, PSNR_MEMBER_LEFT, b, 12);
}

static void test_room_data(void)
{
    uint8_t b[11 + 4];
    psnr_room_data d;
    psnr_msg m;
    psnr_put64(b, 5); b[8] = 0; psnr_put16(b + 9, 2); memcpy(b + 11, "E2", 2);
    m = msg(PSNR_ROOM_DATA, b, 13);
    assert(psnr_room_data_parse(&m, &d) && d.room_id == 5 && d.which == PSNR_ROOM_DATA_EXTERNAL && d.data_len == 2 && memcmp(d.data, "E2", 2) == 0);
    assert(inside(d.data, 2, b, 13));
    sweep("room_data/external", ok_room_data, PSNR_ROOM_DATA, b, 13);
    b[8] = 1; psnr_put16(b + 9, 0);                                /* internal data, emptied */
    m = msg(PSNR_ROOM_DATA, b, 11);
    assert(psnr_room_data_parse(&m, &d) && d.which == PSNR_ROOM_DATA_INTERNAL && d.data_len == 0);
    sweep("room_data/empty", ok_room_data, PSNR_ROOM_DATA, b, 11);
    b[8] = 2; psnr_put16(b + 9, 4); psnr_put32(b + 11, 0x55);      /* flags: four bytes */
    m = msg(PSNR_ROOM_DATA, b, 15);
    assert(psnr_room_data_parse(&m, &d) && d.which == PSNR_ROOM_DATA_FLAGS && d.data_len == 4 && psnr_get32(d.data) == 0x55);
    sweep("room_data/flags", ok_room_data, PSNR_ROOM_DATA, b, 15);
    psnr_put16(b + 9, 3);                                          /* flags of 3 bytes */
    m = msg(PSNR_ROOM_DATA, b, 14);
    assert(!psnr_room_data_parse(&m, &d));
    psnr_put16(b + 9, 2);
    m = msg(PSNR_ROOM_DATA, b, 13);
    assert(!psnr_room_data_parse(&m, &d));
    b[8] = 3; psnr_put16(b + 9, 4);                                /* a `which` the protocol does not have */
    m = msg(PSNR_ROOM_DATA, b, 15);
    assert(!psnr_room_data_parse(&m, &d));
}

static void test_room_msg(void)
{
    uint8_t b[14 + 3];
    psnr_room_msg r;
    psnr_msg m;
    psnr_put64(b, 6); psnr_put16(b + 8, 1); psnr_put16(b + 10, 2); psnr_put16(b + 12, 3); memcpy(b + 14, "hey", 3);
    m = msg(PSNR_ROOM_MSG, b, 17);
    assert(psnr_room_msg_parse(&m, &r) && r.room_id == 6 && r.from == 1 && r.to == 2 && r.data_len == 3 && memcmp(r.data, "hey", 3) == 0);
    assert(inside(r.data, 3, b, 17));
    sweep("room_msg", ok_room_msg, PSNR_ROOM_MSG, b, 17);
    psnr_put16(b + 10, 0); psnr_put16(b + 12, 0);
    m = msg(PSNR_ROOM_MSG, b, 14);
    assert(psnr_room_msg_parse(&m, &r) && r.to == 0 && r.data_len == 0);
    sweep("room_msg/empty", ok_room_msg, PSNR_ROOM_MSG, b, 14);
}

static void test_kicked_route_key_offer(void)
{
    uint8_t k[8], rt[13], pk[28], so[10];
    uint64_t room = 0;
    psnr_route r;
    psnr_peer_key p;
    psnr_stream_offer o;
    psnr_msg m;
    int i;
    psnr_put64(k, 0x0123456789ABCDEFull);
    m = msg(PSNR_KICKED, k, 8);
    assert(psnr_kicked_parse(&m, &room) && room == 0x0123456789ABCDEFull);
    sweep("kicked", ok_kicked, PSNR_KICKED, k, 8);

    psnr_put64(rt, 8); psnr_put32(rt + 8, 99); rt[12] = PSNR_ROUTE_STREAM_RELAY;
    m = msg(PSNR_ROUTE, rt, 13);
    assert(psnr_route_parse(&m, &r) && r.room_id == 8 && r.user == 99 && r.flags == PSNR_ROUTE_STREAM_RELAY);
    sweep("route", ok_route, PSNR_ROUTE, rt, 13);
    rt[12] = 0xFF;                                                 /* bits nobody has defined pass through */
    assert(psnr_route_parse(&m, &r) && r.flags == 0xFF);

    psnr_put64(pk, 8); psnr_put32(pk + 8, 100);
    for (i = 0; i < 16; i++) pk[12 + i] = (uint8_t)(0xA0 + i);
    m = msg(PSNR_PEER_KEY, pk, 28);
    assert(psnr_peer_key_parse(&m, &p) && p.room_id == 8 && p.user == 100 && memcmp(p.key, pk + 12, 16) == 0);
    sweep("peer_key", ok_peer_key, PSNR_PEER_KEY, pk, 28);

    psnr_put32(so, 0xDEADBEEFu); psnr_put32(so + 4, 7); psnr_put16(so + 8, 3658);
    m = msg(PSNR_STREAM_OFFER, so, 10);
    assert(psnr_stream_offer_parse(&m, &o) && o.stream_id == 0xDEADBEEFu && o.from_user == 7 && o.vport == 3658);
    sweep("stream_offer", ok_stream_offer, PSNR_STREAM_OFFER, so, 10);
}

/* a NULL out must be refused, not written through */
static void test_null_out(void)
{
    uint8_t b[64] = { 0 };
    psnr_msg m;
    m = msg(PSNR_ROOM_ACCESS, b, 9);          assert(!psnr_room_access_parse(&m, NULL));
    m = msg(PSNR_SCORE_RECORDED, b, 4);       b[3] = 1; assert(!psnr_score_recorded_parse(&m, NULL));
    m = msg(PSNR_MEMBER_JOINED, b, 39);       assert(!psnr_member_joined_parse(&m, NULL));
    m = msg(PSNR_MEMBER_LEFT, b, 12);         assert(!psnr_member_left_parse(&m, NULL));
    m = msg(PSNR_ROOM_DATA, b, 11);           assert(!psnr_room_data_parse(&m, NULL));
    m = msg(PSNR_ROOM_MSG, b, 14);            assert(!psnr_room_msg_parse(&m, NULL));
    m = msg(PSNR_KICKED, b, 8);               assert(!psnr_kicked_parse(&m, NULL));
    m = msg(PSNR_ROUTE, b, 13);               assert(!psnr_route_parse(&m, NULL));
    m = msg(PSNR_PEER_KEY, b, 28);            assert(!psnr_peer_key_parse(&m, NULL));
    m = msg(PSNR_STREAM_OFFER, b, 10);        assert(!psnr_stream_offer_parse(&m, NULL));
}

/* ---- live mode ---- */

static int hexv(int c)
{
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
}

static void text(const uint8_t* p, size_t n)
{
    size_t i;
    for (i = 0; i < n; i++) putchar(p[i] >= 0x20 && p[i] < 0x7F ? p[i] : '.');
}

static void print_frame(uint8_t type, const uint8_t* data, size_t len)
{
    psnr_msg m = msg(type, data, len);
    switch (type) {
    case PSNR_ROOM_ACCESS: { psnr_room_access a;
        if (!psnr_room_access_parse(&m, &a)) { puts("ROOM_ACCESS BAD"); break; }
        printf("ROOM_ACCESS mode=%u code=%s\n", a.mode, a.code); break; }
    case PSNR_SCORE_RECORDED: { uint32_t r;
        if (!psnr_score_recorded_parse(&m, &r)) { puts("SCORE_RECORDED BAD"); break; }
        printf("SCORE_RECORDED rank=%u\n", (unsigned)r); break; }
    case PSNR_STREAM_READY:
        puts(psnr_stream_ready_parse(&m) ? "STREAM_READY" : "STREAM_READY BAD"); break;
    case PSNR_MEMBER_JOINED: { psnr_member_joined j;
        if (!psnr_member_joined_parse(&m, &j)) { puts("MEMBER_JOINED BAD"); break; }
        printf("MEMBER_JOINED room=%llu member=%u user=%u name=%s owner=%u port=%u data=", (unsigned long long)j.room_id,
               j.member.member_id, (unsigned)j.member.user_id, j.member.online_id, j.member.owner, j.member.p2p_port);
        text(j.member.data, j.member.data_len); putchar('\n'); break; }
    case PSNR_MEMBER_LEFT: { psnr_member_left l;
        if (!psnr_member_left_parse(&m, &l)) { puts("MEMBER_LEFT BAD"); break; }
        printf("MEMBER_LEFT room=%llu member=%u owner=%u\n", (unsigned long long)l.room_id, l.member_id, l.owner); break; }
    case PSNR_ROOM_DATA: { psnr_room_data d;
        if (!psnr_room_data_parse(&m, &d)) { puts("ROOM_DATA BAD"); break; }
        printf("ROOM_DATA room=%llu which=%u data=", (unsigned long long)d.room_id, d.which);
        if (d.which == PSNR_ROOM_DATA_FLAGS) printf("%u", (unsigned)psnr_get32(d.data)); else text(d.data, d.data_len);
        putchar('\n'); break; }
    case PSNR_ROOM_MSG: { psnr_room_msg r;
        if (!psnr_room_msg_parse(&m, &r)) { puts("ROOM_MSG BAD"); break; }
        printf("ROOM_MSG room=%llu from=%u to=%u data=", (unsigned long long)r.room_id, r.from, r.to);
        text(r.data, r.data_len); putchar('\n'); break; }
    case PSNR_KICKED: { uint64_t room;
        if (!psnr_kicked_parse(&m, &room)) { puts("KICKED BAD"); break; }
        printf("KICKED room=%llu\n", (unsigned long long)room); break; }
    case PSNR_ROUTE: { psnr_route r;
        if (!psnr_route_parse(&m, &r)) { puts("ROUTE BAD"); break; }
        printf("ROUTE room=%llu user=%u flags=%u\n", (unsigned long long)r.room_id, (unsigned)r.user, r.flags); break; }
    case PSNR_PEER_KEY: { psnr_peer_key k; int i;
        if (!psnr_peer_key_parse(&m, &k)) { puts("PEER_KEY BAD"); break; }
        printf("PEER_KEY room=%llu user=%u key=", (unsigned long long)k.room_id, (unsigned)k.user);
        for (i = 0; i < PSNR_PEER_PUSH_KEY_LEN; i++) printf("%02x", k.key[i]);
        putchar('\n'); break; }
    case PSNR_STREAM_OFFER: { psnr_stream_offer o;
        if (!psnr_stream_offer_parse(&m, &o)) { puts("STREAM_OFFER BAD"); break; }
        printf("STREAM_OFFER stream=%u from=%u vport=%u\n", (unsigned)o.stream_id, (unsigned)o.from_user, o.vport); break; }
    default:
        printf("0x%02X UNKNOWN\n", type);
    }
}

static int live(const char* path)
{
    FILE* f = fopen(path, "r");
    char line[8192];
    int frames = 0;
    if (!f) { perror(path); return 1; }
    while (fgets(line, sizeof line, f)) {
        unsigned type = 0;
        char* s = line;
        uint8_t* data = (uint8_t*)malloc(sizeof line / 2);
        size_t n = 0;
        int h;
        while ((h = hexv(*s)) >= 0 && hexv(s[1]) >= 0) { type = (unsigned)(h << 4 | hexv(s[1])); s += 2; break; }
        if (*s != ' ') { fprintf(stderr, "bad line: %s", line); return 1; }
        s++;
        while (hexv(s[0]) >= 0 && hexv(s[1]) >= 0) { data[n++] = (uint8_t)(hexv(s[0]) << 4 | hexv(s[1])); s += 2; }
        print_frame((uint8_t)type, data, n);
        free(data);
        frames++;
    }
    fclose(f);
    return frames ? 0 : 1;
}

/* Names keep well-formed UTF-8; ASCII controls and every byte of a malformed sequence become '?'; the name ends at the first
 * NUL and never grows. Checked through a USERS entry, which carries one 16-byte name. */
static void check_name(const char* raw, size_t n, const char* want)
{
    uint8_t body[18];
    psnr_cursor c;
    psnr_user u;
    psnr_msg m;
    memset(body, 0, sizeof(body));
    memcpy(body, raw, n);
    m = msg(PSNR_USERS, body, sizeof(body));
    assert(psnr_users_parse(&m, &c) == 1 && psnr_user_next(&c, &u) == 1);
    if (strcmp(u.online_id, want) != 0) { fprintf(stderr, "name %zu bytes: got \"%s\", want \"%s\"\n", n, u.online_id, want); exit(1); }
}

static void test_names(void)
{
    check_name("bob", 3, "bob");
    check_name("caf\xC3\xA9", 5, "caf\xC3\xA9");                         /* U+00E9 kept */
    check_name("\xE6\x97\xA5\xE6\x9C\xAC", 6, "\xE6\x97\xA5\xE6\x9C\xAC"); /* two CJK characters kept */
    check_name("\xF0\x9F\x8E\xAE", 4, "\xF0\x9F\x8E\xAE");                 /* a 4-byte character kept */
    check_name("a\x01" "b\x7F" "c", 5, "a?b?c");                         /* ASCII controls */
    check_name("\xC0\xAF", 2, "??");                                      /* overlong */
    check_name("\xED\xA0\x80", 3, "???");                                 /* surrogate */
    check_name("\xF4\x90\x80\x80", 4, "????");                            /* above U+10FFFF */
    check_name("\x80x", 2, "?x");                                          /* stray continuation byte */
    check_name("\xC3x", 2, "?x");                                          /* lead byte without its continuation */
    check_name("abcdefghijklmno\xC3", 16, "abcdefghijklmno?");             /* sequence cut by the end of the field */
    check_name("ab\0\x01", 4, "ab");                                       /* ends at the first NUL */
    check_name("\xE0\x80\xAF", 3, "???");                                 /* overlong 3-byte form */
    check_name("\xF0\x80\x80\xAF", 4, "????");                            /* overlong 4-byte form */
    {
        /* A sequence cut by the end of the field must not borrow the next field's bytes: an INVITE's name is followed by
         * the room id, here starting with a continuation byte. */
        uint8_t inv[30];
        psnr_invite v;
        psnr_msg m;
        memset(inv, 0, sizeof(inv));
        memcpy(inv, "abcdefghijklmno\xC3", 16);
        inv[16] = 0xA9;
        m = msg(PSNR_INVITE, inv, sizeof(inv));
        assert(psnr_invite_parse(&m, &v) == 1);
        if (strcmp(v.from, "abcdefghijklmno?") != 0) { fprintf(stderr, "invite name: got \"%s\"\n", v.from); exit(1); }
    }
}

int main(int argc, char** argv)
{
    if (argc == 3 && strcmp(argv[1], "live") == 0) return live(argv[2]);
    if (argc != 1) { fprintf(stderr, "usage: test_decoders [live FILE]\n"); return 2; }
    test_room_access();
    test_score();
    test_stream_ready();
    test_member_joined();
    test_member_left();
    test_room_data();
    test_room_msg();
    test_kicked_route_key_offer();
    test_null_out();
    test_names();
    puts("test_decoders: passed");
    return 0;
}
