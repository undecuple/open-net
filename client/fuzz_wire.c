/* fuzz_wire.c - mutation fuzzing of what the C client reads from the server and from its environment, in the game's own
 * process: the TCP frame reader behind psnr_poll, every payload decoder and cursor, the relay datagram unwrap and the probe
 * reply, and the text parsers for server, title and room. Build with -fsanitize=address,undefined (see fuzz_common.h and
 * docs/testing.md). It includes psnr.c to reach the static frame reader and to make a client without a connect.
 *
 * Checks beyond "no crash": a decoder that returns 1 must then walk its whole cursor, entry by entry, to exactly the end of the
 * payload with every pointer inside it (the documented promise); the frame reader must deliver exactly what an independent
 * model of the framing says, however the bytes are cut into reads; text parsers accept only what their grammar says.
 *
 *   fuzz_wire [iterations [seed]]
 */
#include "psnr.c"
#include "fuzz_common.h"

#include <fcntl.h>

/* ---- seeds ---- */

static void seed_member(fz_buf* b, const char* name, int owner, const void* data, size_t n)
{
    fz_u16(b, 7); fz_u32(b, 1234); fz_name(b, name, 16);
    fz_u8(b, 10); fz_u8(b, 1); fz_u8(b, 2); fz_u8(b, 3);
    fz_u16(b, 3658); fz_u8(b, (unsigned)owner);
    fz_blob(b, data, n);
}

static fz_buf seed_room_joined(void)
{
    fz_buf b = { 0, 0, 0 };
    fz_u64(&b, 123456789ull); fz_u16(&b, 1); fz_u16(&b, 1); fz_u8(&b, 4); fz_u32(&b, 0x55);
    fz_blob(&b, "external", 8); fz_blob(&b, "internal", 8);
    fz_u8(&b, 2);
    seed_member(&b, "alice", 1, "md", 2);
    seed_member(&b, "bob", 0, "", 0);
    return b;
}

static fz_buf seed_room_list(void)
{
    fz_buf b = { 0, 0, 0 };
    int i;
    fz_u16(&b, 3); fz_u16(&b, 2);
    for (i = 0; i < 2; i++) {
        fz_u64(&b, 1000u + (unsigned)i); fz_name(&b, "owner", 16); fz_u8(&b, 1); fz_u8(&b, 4); fz_u32(&b, 9);
        fz_blob(&b, "ext", 3);
    }
    return b;
}

static fz_buf seed_rooms_external(void)
{
    fz_buf b = { 0, 0, 0 };
    fz_u8(&b, 2);
    fz_u64(&b, 11); fz_u8(&b, 0);
    fz_u64(&b, 12); fz_u8(&b, 1); fz_name(&b, "owner", 16); fz_u8(&b, 2); fz_u8(&b, 4); fz_u32(&b, 7); fz_blob(&b, "x", 1);
    return b;
}

static fz_buf seed_users(void)
{
    fz_buf b = { 0, 0, 0 };
    fz_name(&b, "alice", 16); fz_u8(&b, 1); fz_u8(&b, 2);
    fz_name(&b, "bob", 16); fz_u8(&b, 0); fz_u8(&b, 0);
    return b;
}

static fz_buf seed_ranking(void)
{
    fz_buf b = { 0, 0, 0 };
    int i;
    fz_u32(&b, 50); fz_u16(&b, 2);
    for (i = 0; i < 2; i++) {
        fz_u32(&b, (uint32_t)i + 1); fz_name(&b, "p", 16); fz_u64(&b, 1000u - (unsigned)i);
        fz_blob(&b, "cm", 2); fz_u64(&b, 1700000000u);
    }
    return b;
}

/* a blob of n bytes of text, for the seeds whose payload ends in one: n is varied around the limits in run_decoder */
static void text_blob(fz_buf* b, size_t n)
{
    size_t i;
    fz_u16(b, (unsigned)n);
    for (i = 0; i < n; i++) fz_u8(b, 'a' + (unsigned)(i % 26));
}
static fz_buf seed_member_data(size_t n) { fz_buf b = { 0, 0, 0 }; fz_u64(&b, 5); fz_u16(&b, 2); text_blob(&b, n); return b; }
static fz_buf seed_caps(size_t n) { fz_buf b = { 0, 0, 0 }; fz_u32(&b, 0x7FF); text_blob(&b, n); return b; }
static fz_buf seed_notice(size_t n) { fz_buf b = { 0, 0, 0 }; fz_u32(&b, 60); text_blob(&b, n); return b; }

/* ---- decoders ---- */

static int inside(const uint8_t* p, size_t n, const uint8_t* base, size_t len)
{
    return n == 0 ? (p >= base && p <= base + len) : (p >= base && p + n <= base + len);
}

/* every cursor, once its parse returned 1, must run out exactly, entry by entry */
#define WALK(parse_ok, cur, next, out, N, Z, INSIDE_CHECK) do { \
    uint32_t want = (cur).count, got = 0; \
    if (parse_ok) { \
        while ((cur).count) { if (!next(&(cur), &(out))) FZ_FAIL("%s: entry %u of %u failed after a parse that returned 1", N, got, want); INSIDE_CHECK; got++; } \
        FZ_CHECK((cur).left == 0); FZ_CHECK(got == want); \
        FZ_CHECK(!next(&(cur), &(out))); \
    } else { \
        int g = 0; \
        while ((cur).count && next(&(cur), &(out)) && g++ < 70000) { INSIDE_CHECK; } \
    } \
} while (0)

static void run_decoder(unsigned kind, const fz_buf* body, uint8_t type)
{
    psnr_msg m;
    uint8_t* data = (uint8_t*)malloc(body->n ? body->n : 1);   /* exactly the size, so an overread is caught */
    if (body->n) memcpy(data, body->p, body->n);
    m.type = type; m.req = 0; m.data = data; m.len = (uint32_t)body->n;
    switch (kind) {
    case 0: {
        psnr_room_joined rj; psnr_member mb;
        int ok = psnr_room_joined_parse(&m, &rj);
        if (ok) {
            FZ_CHECK(inside(rj.external, rj.external_len, data, body->n));
            FZ_CHECK(inside(rj.internal, rj.internal_len, data, body->n));
            WALK(1, rj.members, psnr_member_next, mb, "room_joined", 0, FZ_CHECK(inside(mb.data, mb.data_len, data, body->n) && mb.online_id[PSNR_ONLINE_ID_MAX] == 0));
        }
        break;
    }
    case 1: {
        psnr_cursor c; uint16_t total; psnr_room r;
        int ok = psnr_room_list_parse(&m, &c, &total);
        if (ok || (type == PSNR_ROOM_LIST && body->n >= 4))
            WALK(ok, c, psnr_room_next, r, "room_list", 0, FZ_CHECK(inside(r.external, r.external_len, data, body->n) && memchr(r.owner, 0, sizeof r.owner)));
        break;
    }
    case 2: {
        psnr_cursor c; psnr_room_external r;
        int ok = psnr_rooms_external_parse(&m, &c);
        if (ok || (type == PSNR_ROOMS_EXTERNAL && body->n >= 1))
            WALK(ok, c, psnr_room_external_next, r, "rooms_external", 0, FZ_CHECK(!r.found || inside(r.room.external, r.room.external_len, data, body->n)));
        break;
    }
    case 3: {
        psnr_cursor c; psnr_user u;
        int ok = psnr_users_parse(&m, &c);
        /* by design (test_matching2.c) the parse checks lengths only and psnr_user_next refuses an entry whose flag is not 0 or 1:
         * so the walk may stop early, and every entry it does return must be a good one */
        if (ok) {
            uint32_t want = c.count, got = 0;
            while (c.count && psnr_user_next(&c, &u)) { FZ_CHECK(u.online <= 1 && u.online_id[PSNR_ONLINE_ID_MAX] == 0); got++; }
            FZ_CHECK(got <= want && c.left <= body->n);
        }
        break;
    }
    case 4: {
        psnr_cursor c; uint32_t total; psnr_rank r;
        int ok = psnr_ranking_parse(&m, &c, &total);
        if (ok || (type == PSNR_RANKING && body->n >= 6))
            WALK(ok, c, psnr_rank_next, r, "ranking", 0, FZ_CHECK(inside(r.comment, r.comment_len, data, body->n)));
        break;
    }
    case 5: {
        psnr_member_data d;
        if (psnr_member_data_parse(&m, &d)) FZ_CHECK(inside(d.data, d.data_len, data, body->n));
        break;
    }
    case 6: {
        psnr_caps cp;
        if (psnr_caps_parse(&m, &cp)) FZ_CHECK(inside(cp.version, cp.version_len, data, body->n));
        break;
    }
    default: {
        psnr_notice nt;
        if (psnr_notice_parse(&m, &nt)) { FZ_CHECK(inside(nt.text, nt.text_len, data, body->n)); FZ_CHECK(nt.text_len >= 1 && nt.text_len <= PSNR_NOTICE_MAX); }
        break;
    }
    }
    free(data);
}

static void fuzz_decoders(long n)
{
    static const uint8_t types[] = { PSNR_ROOM_JOINED, PSNR_ROOM_LIST, PSNR_ROOMS_EXTERNAL, PSNR_USERS, PSNR_RANKING, PSNR_MEMBER_DATA, PSNR_CAPS, PSNR_NOTICE };
    fz_buf seeds[8] = { seed_room_joined(), seed_room_list(), seed_rooms_external(), seed_users(), seed_ranking(), seed_member_data(6), seed_caps(6), seed_notice(12) };
    static const size_t sizes[] = { 0, 1, 2, PSNR_NOTICE_MAX - 1, PSNR_NOTICE_MAX, PSNR_NOTICE_MAX + 1, PSNR_NOTICE_MAX + 2, 255, 256, 300, 500 };
    long i;
    unsigned k;
    for (k = 0; k < 8; k++) run_decoder(k, &seeds[k], types[k]);   /* the seeds themselves must decode */
    fprintf(stderr, "fuzz_wire: the seeds decode\n");
    for (i = 0; i < n; i++) {
        unsigned kind = fz_below(8);
        fz_buf v;
        if (kind >= 5 && fz_below(2)) {   /* a text blob of a size at or around a limit */
            size_t sz = sizes[fz_below(sizeof sizes / sizeof *sizes)];
            fz_buf fresh = kind == 5 ? seed_member_data(sz) : kind == 6 ? seed_caps(sz) : seed_notice(sz);
            v = fz_variant(&fresh, 1200);
            fz_free(&fresh);
        } else {
            v = fz_variant(&seeds[kind], 600);
        }
        run_decoder(kind, &v, fz_below(16) ? types[kind] : (uint8_t)fz_next());
        fz_free(&v);
    }
    for (k = 0; k < 8; k++) fz_free(&seeds[k]);
}

/* ---- the frame reader ---- */

typedef struct { uint8_t type; uint32_t req; fz_buf data; } expect;

/* the framing as the protocol states it, written apart from pump(): frames u8 type | u16 len | payload; replies (not 0xAx)
 * begin with a request id and one shorter than that is dropped; a partial frame at the end waits */
static size_t model_frames(const uint8_t* s, size_t n, expect* out, size_t max)
{
    size_t off = 0, k = 0;
    while (n - off >= 3) {
        uint8_t type = s[off];
        size_t len = ((size_t)s[off + 1] << 8) | s[off + 2];
        int reply = (type & 0xF0) != 0xA0;
        if (n - off < 3 + len) break;
        if (!(reply && len < 4)) {
            if (k == max) return max + 1;
            out[k].type = type;
            out[k].data.p = NULL; out[k].data.n = out[k].data.cap = 0;
            if (reply) { out[k].req = psnr_get32(s + off + 3); fz_put(&out[k].data, s + off + 7, len - 4); }
            else { out[k].req = 0; fz_put(&out[k].data, s + off + 3, len); }
            k++;
        }
        off += 3 + len;
    }
    return k;
}

static void frame(fz_buf* b, unsigned type, const void* body, size_t n)
{
    fz_u8(b, type); fz_u16(b, (unsigned)n); fz_put(b, body, n);
}

static fz_buf seed_stream(void)
{
    fz_buf s = { 0, 0, 0 }, body = { 0, 0, 0 };
    fz_buf rj = seed_room_joined(), rl = seed_room_list();
    fz_u32(&body, 5); fz_put(&body, rj.p, rj.n);
    frame(&s, PSNR_ROOM_JOINED, body.p, body.n);
    body.n = 0; fz_u32(&body, 6); fz_put(&body, rl.p, rl.n);
    frame(&s, PSNR_ROOM_LIST, body.p, body.n);
    body.n = 0; fz_u32(&body, 7);
    frame(&s, PSNR_OK, body.p, body.n);
    frame(&s, 0xA1, "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09", 10);
    frame(&s, 0xA0, "", 0);
    fz_free(&body); fz_free(&rj); fz_free(&rl);
    return s;
}

static void fuzz_frames(long n)
{
    fz_buf seed = seed_stream();
    long i;
    for (i = 0; i < n; i++) {
        fz_buf v = fz_variant(&seed, 3000);
        expect exp[512];
        size_t want = model_frames(v.p, v.n, exp, 512), got = 0, off = 0, k;
        int sv[2];
        psnr_client* c;
        int dead_ok;
        if (socketpair(AF_UNIX, SOCK_STREAM, 0, sv) != 0) FZ_FAIL("socketpair");
        fcntl(sv[0], F_SETFL, fcntl(sv[0], F_GETFL, 0) | O_NONBLOCK);
        c = (psnr_client*)calloc(1, sizeof *c);
        c->s = sv[0];
        c->next_req = 1;
        c->last_send = now_ms();
        dead_ok = want > PSNR_MAX_QUEUED_MSGS;   /* more than the queue holds: the client may rightly give up */
        while (off < v.n) {   /* the same bytes cut into reads of random sizes, polled between */
            size_t k2 = 1 + fz_below(fz_below(4) ? 40 : 3000), r;
            psnr_msg m;
            if (k2 > v.n - off) k2 = v.n - off;
            r = (size_t)write(sv[1], v.p + off, k2);
            if (r != k2) FZ_FAIL("write");
            off += k2;
            while (psnr_poll(c, &m) == 1) {
                FZ_CHECK(got < want || dead_ok);
                if (got < want) {
                    FZ_CHECK(m.type == exp[got].type);
                    FZ_CHECK(m.req == exp[got].req);
                    FZ_CHECK(m.len == exp[got].data.n && (m.len == 0 || memcmp(m.data, exp[got].data.p, m.len) == 0));
                }
                got++;
                psnr_msg_free(&m);
            }
        }
        {
            psnr_msg m;
            while (psnr_poll(c, &m) == 1) { got++; psnr_msg_free(&m); }
        }
        FZ_CHECK(got == want || dead_ok);
        for (k = 0; k < want && k < 512; k++) fz_free(&exp[k].data);
        psnr_close(c);
        close(sv[1]);
        fz_free(&v);
    }
    fz_free(&seed);
}

/* ---- datagrams from the server, and text ---- */

static void fuzz_datagrams(long n)
{
    fz_buf wrap = { 0, 0, 0 }, probe = { 0, 0, 0 };
    long i;
    psnr_client c;
    memset(&c, 0, sizeof c);
    c.server_ip[0] = 10; c.server_ip[3] = 9; c.server_port = 36100;
    fz_put(&wrap, "PSNR", 4); fz_u8(&wrap, 3); fz_u32(&wrap, 77); fz_put(&wrap, "payload", 7);
    fz_put(&probe, "PSNR", 4); fz_u8(&probe, 0x81); fz_u8(&probe, 1); fz_u8(&probe, 2); fz_u8(&probe, 3); fz_u8(&probe, 4); fz_u16(&probe, 4000);
    for (i = 0; i < n; i++) {
        fz_buf v = fz_variant(fz_below(2) ? &wrap : &probe, 100);
        uint8_t* d = (uint8_t*)malloc(v.n ? v.n : 1);
        uint32_t from;
        const uint8_t* pl;
        size_t pn;
        uint8_t ip[4];
        uint16_t port;
        if (v.n) memcpy(d, v.p, v.n);
        if (psnr_relay_unwrap(d, v.n, &from, &pl, &pn)) {
            FZ_CHECK(v.n >= 9 && pl == d + 9 && pn == v.n - 9 && inside(pl, pn, d, v.n));
            FZ_CHECK(psnr_is_control(d, v.n) && d[4] == 3);
        }
        {
            static const uint8_t other[4] = { 10, 0, 0, 8 };
            FZ_CHECK(!psnr_relay_unwrap_from(&c, other, 36100, d, v.n, &from, &pl, &pn));       /* not from the server */
            FZ_CHECK(!psnr_relay_unwrap_from(&c, c.server_ip, 36101, d, v.n, &from, &pl, &pn));
            if (psnr_relay_unwrap_from(&c, c.server_ip, 36100, d, v.n, &from, &pl, &pn)) FZ_CHECK(inside(pl, pn, d, v.n));
        }
        if (psnr_probe_reply(d, v.n, ip, &port)) FZ_CHECK(v.n >= 11 && psnr_is_control(d, v.n) && d[4] == 0x81);
        free(d);
        fz_free(&v);
    }
    fz_free(&wrap); fz_free(&probe);
}

static int all_digits(const char* s) { for (; *s; s++) if (*s < '0' || *s > '9') return 0; return 1; }

static void fuzz_text(long n)
{
    static const char* seeds[] = { "127.0.0.1:36100", "play.example.org", "host:65535", "NPWR00001_00", "123456789", "4294967295", "9007199254740991", "a:b:c", "::1", "" };
    static const char alphabet[] = "0123456789:._-aAzZ NPWR/\\\xff\x01";
    long i;
    for (i = 0; i < n; i++) {
        char s[96];
        size_t len = 0, j;
        char host[64], title[PSNR_TITLE_ID_LEN + 1];
        uint16_t port = 0;
        uint32_t room32;
        uint64_t room64;
        int r;
        if (fz_below(2)) {
            const char* sd = seeds[fz_below(sizeof seeds / sizeof *seeds)];
            len = strlen(sd);
            memcpy(s, sd, len);
            for (j = fz_below(3); j > 0 && len; j--) s[fz_below((uint32_t)len)] = alphabet[fz_below(sizeof alphabet - 1)];
        } else {
            len = fz_below(sizeof s - 1);
            for (j = 0; j < len; j++) s[j] = fz_below(4) ? alphabet[fz_below(sizeof alphabet - 1)] : (char)fz_next();
        }
        for (j = 0; j < len; j++) if (!s[j]) s[j] = '0';   /* the parsers take C strings */
        s[len] = 0;
        r = psnr_server_parse(s, host, sizeof host, &port);
        if (r == 1) { FZ_CHECK(strlen(host) < sizeof host); FZ_CHECK(strlen(host) >= 1); }
        r = psnr_title_parse(s, title);
        if (r == 1) { FZ_CHECK(len == PSNR_TITLE_ID_LEN && title[PSNR_TITLE_ID_LEN] == 0 && title[9] == '_'); }
        r = psnr_room_parse(s, &room32);
        if (r == 1) FZ_CHECK(all_digits(s) && len >= 1);
        r = psnr_room_parse64(s, &room64);
        if (r == 1) { FZ_CHECK(all_digits(s) && len >= 1 && room64 <= PSNR_ROOM_MAX); }
        FZ_CHECK(psnr_server_parse(NULL, host, sizeof host, &port) == 0);
        FZ_CHECK(psnr_server_parse(s, NULL, 0, &port) != 1 || len == 0);
    }
}

int main(int argc, char** argv)
{
    long n;
    fz_args(argc, argv, &n, "fuzz_wire");
    fuzz_decoders(n);
    fuzz_frames(n / 4 + 1);
    fuzz_datagrams(n);
    fuzz_text(n);
    printf("fuzz_wire: passed (%ld iterations)\n", n);
    return 0;
}
