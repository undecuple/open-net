/* fuzz_room.c - mutation fuzzing of what the room kit reads on its UDP socket from the other members and from the server
 * (on_datagram, on_kit, on_hello, learn_source), with a room and several members made by hand. It includes psnr.c and
 * psnr_room.c in one program and links psnr_peer.c. Build with -fsanitize=address,undefined (fuzz_common.h, docs/testing.md).
 *
 * Beyond "no crash": a datagram from an address that no member has and that is not the server changes nothing; a relayed
 * datagram from a user who is not in the room changes nothing; an incompatible member stays ignored; a member's game datagram
 * is held only for a ready member, inside the receive buffer and tagged with that member's id; the event queue never passes its
 * size; a member's name is printable and bounded. A room has 1 to PSNR_ROOMKIT_MAX_MEMBERS - 1 other members, so a full room
 * of the largest size is covered.
 *
 *   fuzz_room [iterations [seed]]
 */
#include "psnr.c"
#define psnr_peer_now_ms psnr_peer_now_ms_real
#include "psnr_peer.c"
#undef psnr_peer_now_ms
uint64_t psnr_peer_now_ms(void);
#define pump room_pump
#define take room_take
#include "psnr_room.c"
#include "fuzz_common.h"

/* a clock the harness holds still, so two runs of a handler on the same state can be compared exactly */
uint64_t psnr_peer_now_ms(void) { return 5000000; }

static const uint8_t SERVER_IP[4] = { 10, 0, 0, 9 };
#define SERVER_PORT 36100

static void kit_packet(fz_buf* b, int kind, const uint8_t key[PSNR_PEER_KEY_LEN], const char* name)
{
    uint8_t h[PSNR_PEER_HELLO_LEN];
    switch (kind) {
    case 0:
        psnr_peer_hello_build(h, fz_below(16), key, name);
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

int main(int argc, char** argv)
{
    long n, it;
    static uint8_t snap[sizeof(struct psnr_room_kit)];
    fz_args(argc, argv, &n, "fuzz_room");
    for (it = 0; it < n; it++) {
        psnr_room_kit* r = (psnr_room_kit*)calloc(1, sizeof *r);
        psnr_room_kit* r2;
        psnr_client* c = (psnr_client*)calloc(1, sizeof *c);
        uint8_t key[PSNR_PEER_KEY_LEN];
        fz_buf pkt = { 0, 0, 0 }, dg = { 0, 0, 0 };
        uint8_t ip[4];
        uint16_t port;
        int src, nm = 1 + (int)fz_below(PSNR_ROOMKIT_MAX_MEMBERS - 1), i, target;   /* 1 to 15 others */
        size_t cmp;
        int incompatible_before[PSNR_ROOMKIT_MAX_MEMBERS], learned_before[PSNR_ROOMKIT_MAX_MEMBERS];
        uint16_t port_before[PSNR_ROOMKIT_MAX_MEMBERS];
        char name[16];

        for (i = 0; i < (int)sizeof key; i++) key[i] = (uint8_t)(i * 7);
        c->s = BAD_SOCK; c->user_id = 5; c->token = 6;
        memcpy(c->server_ip, SERVER_IP, 4); c->server_port = SERVER_PORT;
        r->c = c; r->s = BAD_SOCK;
        memcpy(r->cfg.compat_key, key, sizeof key);
        r->cfg.relay = (int)fz_below(3);
        r->state = fz_below(8) ? PSNR_ROOM_IN_ROOM : (int)fz_below(3);
        r->phase = fz_below(8) ? PH_LIVE : (int)fz_below(5);
        memcpy(r->server_ip, SERVER_IP, 4); r->server_port = SERVER_PORT;
        r->my_id = 1; r->owner_id = 1; r->user = 5;
        for (i = 0; i < nm; i++) {
            member* m = &r->m[i];
            m->used = 1;
            m->id = (uint16_t)(10 + i);
            m->user = 100u + (uint32_t)i;
            snprintf(m->name, sizeof m->name, "mem%d", i);
            m->ip[0] = 10; m->ip[3] = (uint8_t)(20 + (fz_below(3) == 0 ? 0 : i));   /* two members may share an address */
            m->port = (uint16_t)(5000 + i);
            m->learned = (int)fz_below(2);
            m->adv_port = m->learned && fz_below(2) ? (uint16_t)(6000 + i) : m->port;   /* learned from the name, or listed */
            m->link = (int)fz_below(4);
            m->got_hello = (int)fz_below(2);
            m->peer_acked = (int)fz_below(2);
            m->ready = (int)fz_below(2);
            m->path = fz_below(2) ? PSNR_ROOM_LINK_DIRECT : PSNR_ROOM_LINK_RELAY;
            m->ping_id[7 % PING_SLOTS] = fz_below(2) ? 7 : 0;   /* ping 7 awaits its pong, or was answered */
            m->ping_t = m->ping_at[7 % PING_SLOTS] = now_ms() - fz_below(100);
        }
        for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
            incompatible_before[i] = r->m[i].used && r->m[i].link == PSNR_ROOM_LINK_INCOMPATIBLE;
            learned_before[i] = r->m[i].learned;
            port_before[i] = r->m[i].port;
        }

        target = (int)fz_below((uint32_t)nm);
        snprintf(name, sizeof name, "%s", fz_below(4) ? r->m[target].name : "stranger");
        kit_packet(&pkt, (int)fz_below(4), key, name);
        if (fz_below(5)) { fz_buf m = fz_variant(&pkt, 200); fz_free(&pkt); pkt = m; }
        src = (int)fz_below(5);
        switch (src) {
        case 0: /* relayed for a member */
            memcpy(ip, SERVER_IP, 4); port = SERVER_PORT;
            fz_put(&dg, "PSNR", 4); fz_u8(&dg, 3); fz_u32(&dg, r->m[target].user); fz_put(&dg, pkt.p, pkt.n);
            break;
        case 1: /* relayed for a user who is not in the room */
            memcpy(ip, SERVER_IP, 4); port = SERVER_PORT;
            fz_put(&dg, "PSNR", 4); fz_u8(&dg, 3); fz_u32(&dg, 900u + fz_below(100)); fz_put(&dg, pkt.p, pkt.n);
            break;
        case 2: /* from a member's address: its port, its listed port or another */
            memcpy(ip, r->m[target].ip, 4);
            port = fz_below(3) == 0 ? (uint16_t)fz_next() : fz_below(2) ? r->m[target].port : r->m[target].adv_port;
            fz_put(&dg, pkt.p, pkt.n);
            break;
        case 3: /* an address no member has, from any port or a member's listed port number */
            ip[0] = 10; ip[1] = 0; ip[2] = 7; ip[3] = (uint8_t)fz_next();
            port = fz_below(2) ? (uint16_t)fz_next() : r->m[target].adv_port;
            fz_put(&dg, pkt.p, pkt.n);
            break;
        default: /* the server's address, anything */
            memcpy(ip, SERVER_IP, 4); port = SERVER_PORT;
            fz_put(&dg, pkt.p, pkt.n);
            break;
        }
        if (fz_below(6) == 0) fz_mutate(&dg, 300);
        if (dg.n > sizeof r->rx) dg.n = sizeof r->rx;
        for (i = 0; i < nm; i++) r->m[i].ping_t = r->m[i].ping_at[7 % PING_SLOTS] = now_ms() - fz_below(100);
        r2 = (psnr_room_kit*)malloc(sizeof *r2);
        memcpy(r2, r, sizeof *r2);
        if (dg.n) { memcpy(r->rx, dg.p, dg.n); memcpy(r2->rx, dg.p, dg.n); }
        for (i = 0; i < 512 && dg.n + (size_t)i < sizeof r->rx; i++) { r->rx[dg.n + (size_t)i] = (uint8_t)fz_next(); r2->rx[dg.n + (size_t)i] = (uint8_t)fz_next(); }

        cmp = offsetof(struct psnr_room_kit, rx);
        memcpy(snap, r, cmp);
        on_datagram(r, ip, port, dg.n);
        on_datagram(r2, ip, port, dg.n);
        if (memcmp(r, r2, cmp) != 0) FZ_FAIL("the result depends on bytes after the datagram (src %d, %zu bytes)", src, dg.n);
        if (r->pend_len) FZ_CHECK(memcmp(r->rx + r->pend_off, r2->rx + r2->pend_off, r->pend_len) == 0);

        {   /* from the server's address a probe reply is believed, however it came about */
            uint8_t pip[4]; uint16_t pport;
            int probe = src == 1 && psnr_probe_reply(dg.p, dg.n, pip, &pport);
            if (src == 3 || (src == 1 && !probe)) {
                if (src == 3 || r->cfg.relay != PSNR_ROOM_DIRECT_ONLY) FZ_CHECK(memcmp(snap, r, cmp) == 0);
            }
        }
        for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++)
            if (incompatible_before[i]) FZ_CHECK(r->m[i].link == PSNR_ROOM_LINK_INCOMPATIBLE);   /* never relinked */
        if (src == 2)   /* a direct verdict comes only from the member's learned port or its listed one */
            for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++)
                if (!incompatible_before[i] && r->m[i].used && r->m[i].link == PSNR_ROOM_LINK_INCOMPATIBLE)
                    FZ_CHECK(memcmp(r->m[i].ip, ip, 4) == 0 &&
                             (port == r->m[i].adv_port || (learned_before[i] && port_before[i] == port)));
        FZ_CHECK(r->ev_count >= 0 && r->ev_count <= EV_MAX && r->ev_head >= 0 && r->ev_head < EV_MAX);
        if (r->pend_len) {
            int found = 0;
            FZ_CHECK(r->pend_off >= 1 && r->pend_off + r->pend_len <= sizeof r->rx);
            for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++)
                if (r->m[i].used && r->m[i].id == r->pend_from) { found = 1; FZ_CHECK(r->m[i].ready && r->m[i].got_hello); }
            FZ_CHECK(found);
        }
        for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
            size_t k;
            if (!r->m[i].used) continue;
            for (k = 0; r->m[i].name[k]; k++) FZ_CHECK(r->m[i].name[k] >= 0x20 && r->m[i].name[k] < 0x7F);
            FZ_CHECK(k <= PSNR_ONLINE_ID_MAX);
        }
        fz_free(&pkt); fz_free(&dg); free(c); free(r); free(r2);
    }
    printf("fuzz_room: passed (%ld iterations)\n", n);
    return 0;
}
