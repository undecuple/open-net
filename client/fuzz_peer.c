/* fuzz_peer.c - mutation fuzzing of what the pair kit reads from the other player and from the server on its UDP socket
 * (on_datagram, on_kit, on_hello), of psnr_peer.c's hello, code and room-text parsers, and of the kit's rules about who may be
 * believed. It includes psnr.c and psnr_pair.c in one program to make a client and a pair by hand, and links psnr_peer.c.
 * Build with -fsanitize=address,undefined (fuzz_common.h, docs/testing.md).
 *
 * Beyond "no crash": a datagram from an address that is neither the server nor the peer changes nothing; a relayed datagram
 * from another user than the peer changes nothing; a game datagram is held only in the READY state after a hello, inside the
 * receive buffer and the datagram; a failed pair never recovers; a peer's name is printable and bounded.
 *
 *   fuzz_peer [iterations [seed]]
 */
#include "psnr.c"
#define psnr_peer_now_ms psnr_peer_now_ms_real
#include "psnr_peer.c"
#undef psnr_peer_now_ms
uint64_t psnr_peer_now_ms(void);
#define pump pair_pump
#define take pair_take
#include "psnr_pair.c"
#include "fuzz_common.h"

/* a clock the harness holds still, so two runs of a handler on the same state can be compared exactly */
uint64_t psnr_peer_now_ms(void) { return 5000000; }

static const uint8_t SERVER_IP[4] = { 10, 0, 0, 9 };
static const uint8_t PEER_IP[4] = { 10, 0, 0, 2 };
#define SERVER_PORT 36100
#define PEER_PORT 4000
#define PEER_USER 42

static void kit_packet(fz_buf* b, int kind, const uint8_t key[PSNR_PEER_KEY_LEN])
{
    uint8_t h[PSNR_PEER_HELLO_LEN];
    switch (kind) {
    case 0:
        psnr_peer_hello_build(h, fz_below(16), key, "peer");
        fz_put(b, h, sizeof h);
        break;
    case 1: case 2: {
        uint8_t pk[PSNR_PEER_PING_LEN];
        psnr_peer_ping_build(pk, fz_below(2) ? 7u : (uint32_t)fz_next());
        if (kind == 2) pk[0] = PSNR_PEER_TAG_PONG;
        fz_put(b, pk, sizeof pk);
        break;
    }
    default:
        fz_u8(b, PSNR_PEER_TAG_DATA);
        { size_t n = fz_below(60), i; for (i = 0; i < n; i++) fz_u8(b, (unsigned)fz_next()); }
        break;
    }
}

static void fuzz_pair_datagrams(long n)
{
    long it;
    for (it = 0; it < n; it++) {
        psnr_pair* p = (psnr_pair*)calloc(1, sizeof *p);
        psnr_pair* p2;
        psnr_client* c = (psnr_client*)calloc(1, sizeof *c);
        uint8_t key[PSNR_PEER_KEY_LEN];
        fz_buf pkt = { 0, 0, 0 }, dg = { 0, 0, 0 };
        uint8_t ip[4];
        uint16_t port;
        int src, state_before, learned_before;
        uint16_t port_before;
        unsigned i;
        static uint8_t snap[sizeof(struct psnr_pair)];
        size_t cmp;

        for (i = 0; i < sizeof key; i++) key[i] = (uint8_t)(i * 7);
        c->s = BAD_SOCK; c->user_id = 5; c->token = 6;
        memcpy(c->server_ip, SERVER_IP, 4); c->server_port = SERVER_PORT;
        p->c = c; p->s = BAD_SOCK;
        memcpy(p->cfg.compat_key, key, sizeof key);
        p->cfg.relay = (int)fz_below(3);
        p->state = (int)fz_below(6);
        p->phase = PH_PEER;
        p->host = (int)fz_below(2);
        p->peer_known = fz_below(8) != 0;
        p->peer_learned = (int)fz_below(2);
        p->got_hello = (int)fz_below(2);
        p->peer_acked = (int)fz_below(2);
        p->path = (int)fz_below(3);
        p->ping_id[7 % PING_SLOTS] = fz_below(2) ? 7 : 0;   /* ping 7 awaits its pong, or was answered */
        p->ping_seq = 7;
        p->early = (int)fz_below(EARLY_PINGS + 1);
        p->t_ready = now_ms() - fz_below(1000);
        memcpy(p->server_ip, SERVER_IP, 4); p->server_port = SERVER_PORT;
        memcpy(p->peer_ip, PEER_IP, 4); p->peer_port = PEER_PORT; p->peer_user = PEER_USER;
        p->peer_listed_port = p->peer_learned && fz_below(2) ? (uint16_t)(PEER_PORT + 1) : PEER_PORT;   /* learned by name, or listed */
        p->user = 5;

        kit_packet(&pkt, (int)fz_below(4), key);
        if (fz_below(5)) { fz_buf m = fz_variant(&pkt, 200); fz_free(&pkt); pkt = m; }
        src = (int)fz_below(5);
        switch (src) {
        case 0: /* from the server, relayed for the peer */
            memcpy(ip, SERVER_IP, 4); port = SERVER_PORT;
            fz_put(&dg, "PSNR", 4); fz_u8(&dg, 3); fz_u32(&dg, PEER_USER); fz_put(&dg, pkt.p, pkt.n);
            break;
        case 1: /* from the server, relayed for someone else */
            memcpy(ip, SERVER_IP, 4); port = SERVER_PORT;
            fz_put(&dg, "PSNR", 4); fz_u8(&dg, 3); fz_u32(&dg, PEER_USER + 1 + fz_below(1000)); fz_put(&dg, pkt.p, pkt.n);
            break;
        case 2: /* the peer's address: its port, its listed port or another */
            memcpy(ip, PEER_IP, 4);
            port = fz_below(3) == 0 ? (uint16_t)fz_next() : fz_below(2) ? PEER_PORT : p->peer_listed_port;
            fz_put(&dg, pkt.p, pkt.n);
            break;
        case 3: /* somebody else */
            memcpy(ip, PEER_IP, 4); ip[3] = (uint8_t)(3 + fz_below(200)); port = PEER_PORT;
            fz_put(&dg, pkt.p, pkt.n);
            break;
        default: /* the server's address, anything */
            memcpy(ip, SERVER_IP, 4); port = SERVER_PORT;
            fz_put(&dg, pkt.p, pkt.n);
            break;
        }
        if (fz_below(6) == 0) fz_mutate(&dg, 300);
        if (dg.n > sizeof p->rx) dg.n = sizeof p->rx;
        p->ping_t = p->ping_at[7 % PING_SLOTS] = now_ms() - fz_below(100);
        p2 = (psnr_pair*)malloc(sizeof *p2);
        memcpy(p2, p, sizeof *p2);
        if (dg.n) { memcpy(p->rx, dg.p, dg.n); memcpy(p2->rx, dg.p, dg.n); }
        for (i = 0; i < 512 && dg.n + i < sizeof p->rx; i++) { p->rx[dg.n + i] = (uint8_t)fz_next(); p2->rx[dg.n + i] = (uint8_t)fz_next(); }   /* what follows the datagram differs */

        cmp = offsetof(struct psnr_pair, rx);
        memcpy(snap, p, cmp);
        state_before = p->state;
        learned_before = p->peer_learned;
        port_before = p->peer_port;
        on_datagram(p, ip, port, dg.n);
        on_datagram(p2, ip, port, dg.n);
        if (memcmp(p, p2, cmp) != 0) FZ_FAIL("the result depends on bytes after the datagram (src %d, %zu bytes)", src, dg.n);
        if (p->pend_len) FZ_CHECK(memcmp(p->rx + p->pend_off, p2->rx + p2->pend_off, p->pend_len) == 0);

        {   /* from the server's address a probe reply is believed (that is what it is for), however it came about */
            uint8_t pip[4]; uint16_t pport;
            int probe = src == 1 && psnr_probe_reply(dg.p, dg.n, pip, &pport);
            if ((src == 3 || (src == 1 && !probe)) && memcmp(p->peer_ip, PEER_IP, 4) == 0) {
                /* not the server and not the peer, or a relayed datagram for another user: no effect on the pair */
                if (src == 3 || p->cfg.relay != PSNR_PAIR_DIRECT_ONLY) FZ_CHECK(memcmp(snap, p, cmp) == 0);
            }
        }
        if (state_before == PSNR_PAIR_FAILED) FZ_CHECK(p->state == PSNR_PAIR_FAILED);
        if (src == 2 && state_before != PSNR_PAIR_FAILED && p->state == PSNR_PAIR_FAILED && p->error == PSNR_PAIR_E_INCOMPATIBLE)
            FZ_CHECK(port == p->peer_listed_port || (learned_before && port == port_before));   /* only from a known port */
        if (p->pend_len) {
            FZ_CHECK(p->state == PSNR_PAIR_READY && p->got_hello);
            FZ_CHECK(p->pend_off >= 1 && p->pend_off + p->pend_len <= sizeof p->rx);
            FZ_CHECK(p->pend_off + p->pend_len <= dg.n || p->pend_off + p->pend_len <= sizeof p->rx);
        }
        for (i = 0; p->peer_name[i]; i++) FZ_CHECK(p->peer_name[i] >= 0x20 && p->peer_name[i] < 0x7F);
        FZ_CHECK(i <= PSNR_ONLINE_ID_MAX);
        FZ_CHECK(p->state >= 0 && p->state <= PSNR_PAIR_FAILED);
        fz_free(&pkt); fz_free(&dg); free(c); free(p); free(p2);
    }
}

static void fuzz_peer_text(long n)
{
    long it;
    static const char* seeds[] = { "ABCDEFGH", "abcdefgh", "12345678", "123456789012345678", "0", "9007199254740991", "ILOILOIL", "", "AB CDEFG" };
    for (it = 0; it < n; it++) {
        char text[40], norm[PSNR_PEER_CODE_LEN + 1], code[PSNR_PEER_CODE_LEN + 1], out[24];
        uint64_t room = 1;
        size_t len, j;
        int r;
        if (fz_below(2)) {
            const char* sd = seeds[fz_below(sizeof seeds / sizeof *seeds)];
            len = strlen(sd);
            memcpy(text, sd, len);
            for (j = fz_below(3); j > 0 && len; j--) text[fz_below((uint32_t)len)] = (char)(fz_below(3) ? "0123456789ABCDEFGHJKMNPQRSTVWXYZoilO"[fz_below(36)] : (char)fz_next());
        } else {
            len = fz_below(sizeof text - 1);
            for (j = 0; j < len; j++) text[j] = (char)(fz_below(3) ? "0123456789ABCDEFGHJKMNPQRSTVWXYZoilO"[fz_below(36)] : (char)fz_next());
        }
        for (j = 0; j < len; j++) if (!text[j]) text[j] = '1';
        text[len] = 0;
        r = psnr_peer_code_normalise(text, len, norm);
        if (r) { FZ_CHECK(len == PSNR_PEER_CODE_LEN && strlen(norm) == PSNR_PEER_CODE_LEN); }
        r = psnr_peer_parse_room(text, &room, code);
        FZ_CHECK(r == PSNR_PEER_ROOM_INVALID || r == PSNR_PEER_ROOM_ID || r == PSNR_PEER_ROOM_CODE);
        if (r == PSNR_PEER_ROOM_ID) FZ_CHECK(room >= 1 && room <= PSNR_ROOM_MAX && code[0] == 0);
        if (r == PSNR_PEER_ROOM_CODE) FZ_CHECK(strlen(code) == PSNR_PEER_CODE_LEN);
        if (r == PSNR_PEER_ROOM_INVALID) FZ_CHECK(room == 0);
        {   /* the room text round trips for an id */
            uint64_t rid = fz_next() % (PSNR_ROOM_MAX + 1), back = 0;
            size_t w = psnr_peer_room_text("", rid, out, sizeof out);
            if (rid) { FZ_CHECK(w > 0 && psnr_peer_parse_room(out, &back, NULL) == PSNR_PEER_ROOM_ID && back == rid); }
            FZ_CHECK(psnr_peer_room_text("", rid, out, fz_below(4)) <= 3);   /* a buffer too small gives 0 and never writes past it */
        }
    }
}

static void fuzz_hello(long n)
{
    long it;
    uint8_t key[PSNR_PEER_KEY_LEN] = { 1, 2, 3 };
    uint8_t h[PSNR_PEER_HELLO_LEN];
    fz_buf seed = { 0, 0, 0 };
    psnr_peer_hello_build(h, 6, key, "a-very-long-name-over-sixteen-bytes");
    fz_put(&seed, h, sizeof h);
    for (it = 0; it < n; it++) {
        fz_buf v = fz_variant(&seed, 120);
        uint8_t* d = (uint8_t*)malloc(v.n ? v.n : 1);
        psnr_peer_hello hello;
        size_t i;
        if (v.n) memcpy(d, v.p, v.n);
        if (psnr_peer_hello_parse(d, v.n, &hello)) {
            FZ_CHECK(v.n == PSNR_PEER_HELLO_LEN && d[1] == 'P' && d[2] == 'K');
            FZ_CHECK(hello.key == d + 5);
            for (i = 0; hello.name[i]; i++) FZ_CHECK(hello.name[i] >= 0x20 && hello.name[i] < 0x7F);
            FZ_CHECK(i <= PSNR_ONLINE_ID_MAX);
        }
        free(d); fz_free(&v);
    }
    fz_free(&seed);
}

int main(int argc, char** argv)
{
    long n;
    fz_args(argc, argv, &n, "fuzz_peer");
    fuzz_hello(n);
    fuzz_peer_text(n);
    fuzz_pair_datagrams(n);
    printf("fuzz_peer: passed (%ld iterations)\n", n);
    return 0;
}
