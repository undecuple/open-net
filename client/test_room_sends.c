/* test_room_sends.c - what the room kit sends and where, with no network (server/client_room_test.go runs it). It includes
 * psnr.c, psnr_peer.c and psnr_room.c in one program, as fuzz_room.c does, builds a room and its members by hand, and records
 * every datagram psnr_room.c hands to the socket layer instead of sending it. The clock is the real one.
 *
 *   relay only: nothing goes to a member's address (no PUNCH, no hello, ping or game datagram), a direct hello from a member is
 *     ignored, everything reaches the members through the relay, and the probe to the server carries no local address. The
 *     fallback mode, run the same way, does send to the members' addresses: the recorder sees direct traffic when there is any.
 *   withheld addresses: a member entry with IP and port zero gets no datagram to 0.0.0.0, in any mode; in fallback and relay-only
 *     mode its relay hellos start at once (not after fallback_ms) and the link comes up on the relay; in direct-only mode it
 *     gets nothing and stays CONNECTING.
 *   size: PSNR_ROOMKIT_MAX_PAYLOAD bytes go out as one datagram of that size plus the overhead on each path; one byte more is
 *     refused with -1 by psnr_room_send and psnr_room_broadcast and nothing goes out.
 *
 * Build (from client/): cc -std=gnu11 -Wall -Wextra test_room_sends.c -o test_room_sends */
#include "psnr.c"
#include "psnr_peer.c"

static int rec_sendto(sock_t s, const uint8_t ip[4], uint16_t port, const uint8_t* buf, size_t n);
static int rec_send_relay(psnr_client* c, sock_t s, const uint8_t server_ip[4], uint16_t server_port, uint32_t to_user,
                          const uint8_t* buf, size_t n, uint8_t* wrap, size_t wrap_cap);
#define psnr_peer_sendto rec_sendto
#define psnr_peer_send_relay rec_send_relay
#define pump room_pump
#define take room_take
#include "psnr_room.c"
#undef psnr_peer_sendto
#undef psnr_peer_send_relay

#include <stdio.h>
#include <stdlib.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

/* Documentation addresses (RFC 5737) only. */
static const uint8_t SERVER_IP[4] = { 192, 0, 2, 1 };
#define SERVER_PORT 36100
static const uint8_t LOCAL_IP[4] = { 198, 51, 100, 20 };   /* what psnr_connect read from its socket: the player's LAN side */
static const uint8_t ANN_IP[4] = { 192, 0, 2, 10 };
static const uint8_t BOB_IP[4] = { 203, 0, 113, 7 };
static const uint8_t ZERO_IP[4] = { 0, 0, 0, 0 };
static const uint8_t KEY[PSNR_ROOMKIT_KEY_LEN] = { 9, 8, 7, 6, 5, 4, 3, 2, 1 };
#define MY_USER 5u

/* ---- the recorder ------------------------------------------------------------------------------------------------ */

typedef struct {
    uint8_t ip[4];
    uint16_t port;
    size_t n;
    uint8_t head[24];   /* the first bytes */
} sent_dg;

static sent_dg g_sent[512];
static int g_n;

static int rec_sendto(sock_t s, const uint8_t ip[4], uint16_t port, const uint8_t* buf, size_t n)
{
    sent_dg* d;
    (void)s;
    CHECK(g_n < (int)(sizeof g_sent / sizeof g_sent[0]));
    d = &g_sent[g_n++];
    memcpy(d->ip, ip, 4);
    d->port = port;
    d->n = n;
    memset(d->head, 0, sizeof d->head);
    memcpy(d->head, buf, n < sizeof d->head ? n : sizeof d->head);
    return 1;
}

/* psnr_peer_send_relay, with its datagram going to the recorder. */
static int rec_send_relay(psnr_client* c, sock_t s, const uint8_t server_ip[4], uint16_t server_port, uint32_t to_user,
                          const uint8_t* buf, size_t n, uint8_t* wrap, size_t wrap_cap)
{
    size_t w;
    if (!c || !to_user) return -1;
    w = psnr_relay_wrap(c, to_user, buf, n, wrap, wrap_cap);
    if (!w) return -1;
    return rec_sendto(s, server_ip, server_port, wrap, w);
}

static int to_server(const sent_dg* d) { return memcmp(d->ip, SERVER_IP, 4) == 0 && d->port == SERVER_PORT; }
static int is_probe(const sent_dg* d) { return to_server(d) && d->n == PSNR_UDP_PROBE_LEN && memcmp(d->head, "PSNR\x01", 5) == 0; }
static int is_relay(const sent_dg* d) { return to_server(d) && d->n >= 17 && memcmp(d->head, "PSNR\x03", 5) == 0; }
static uint32_t relay_to(const sent_dg* d) { return psnr_get32(d->head + 13); }
static uint8_t relay_tag(const sent_dg* d) { return d->n > 17 ? d->head[17] : 0; }

static int count_direct(void)
{
    int i, k = 0;
    for (i = 0; i < g_n; i++) if (!to_server(&g_sent[i])) k++;
    return k;
}

static int count_to(const uint8_t ip[4])
{
    int i, k = 0;
    for (i = 0; i < g_n; i++) if (memcmp(g_sent[i].ip, ip, 4) == 0) k++;
    return k;
}

static int count_relay(uint32_t user, uint8_t tag)
{
    int i, k = 0;
    for (i = 0; i < g_n; i++) if (is_relay(&g_sent[i]) && relay_to(&g_sent[i]) == user && relay_tag(&g_sent[i]) == tag) k++;
    return k;
}

static int count_punch(void)
{
    int i, k = 0;
    for (i = 0; i < g_n; i++) if (g_sent[i].n == PSNR_UDP_PUNCH_LEN && memcmp(g_sent[i].head, "PSNR\x02", 5) == 0) k++;
    return k;
}

/* Every probe carries local (1) or zeros (0) as its local address; at least one probe went out. */
static void check_probes(int local)
{
    int i, k = 0;
    for (i = 0; i < g_n; i++) {
        if (!is_probe(&g_sent[i])) continue;
        k++;
        CHECK(memcmp(g_sent[i].head + 13, local ? LOCAL_IP : ZERO_IP, 4) == 0);
    }
    CHECK(k > 0);
}

/* ---- a room made by hand ------------------------------------------------------------------------------------------- */

static psnr_room_kit* make_room(int relay)
{
    psnr_room_kit* r = (psnr_room_kit*)calloc(1, sizeof *r);
    psnr_client* c = (psnr_client*)calloc(1, sizeof *c);
    CHECK(r && c);
    c->s = BAD_SOCK; c->user_id = MY_USER; c->token = 6; c->relay = 1;
    memcpy(c->server_ip, SERVER_IP, 4); c->server_port = SERVER_PORT;
    memcpy(c->local_ip, LOCAL_IP, 4);
    r->c = c;
    r->s = BAD_SOCK;   /* never used: the recorder takes every datagram */
    snprintf(r->cfg.name, sizeof r->cfg.name, "me");
    memcpy(r->cfg.compat_key, KEY, sizeof KEY);
    r->cfg.relay = relay;
    r->cfg.fallback_ms = DEFAULT_FALLBACK_MS;
    r->cfg.timeout_ms = DEFAULT_TIMEOUT_MS;
    r->state = PSNR_ROOM_IN_ROOM;
    r->phase = PH_LIVE;
    r->relay_avail = 1;
    memcpy(r->server_ip, SERVER_IP, 4); r->server_port = SERVER_PORT;
    r->room = 77; r->my_id = 1; r->owner_id = 1; r->user = MY_USER;
    r->last_pump = UINT64_MAX;   /* there is no server connection to read: pump never runs */
    psnr_punch_packet(c, r->punch);
    return r;
}

static void free_room(psnr_room_kit* r)
{
    free(r->c);
    free(r);
}

static void add(psnr_room_kit* r, uint16_t id, uint32_t user, const char* name, const uint8_t ip[4], uint16_t port)
{
    psnr_member mb;
    memset(&mb, 0, sizeof mb);
    mb.member_id = id;
    mb.user_id = user;
    snprintf(mb.online_id, sizeof mb.online_id, "%s", name);
    memcpy(mb.ip, ip, 4);
    mb.p2p_port = port;
    add_member(r, &mb);
}

/* A hello from the member named name (ACK set: it has seen ours), relayed by the server. */
static void relayed_hello(psnr_room_kit* r, uint32_t from, const char* name)
{
    uint8_t h[PSNR_PEER_HELLO_LEN];
    psnr_peer_hello_build(h, PSNR_PEER_HF_ACK, KEY, name);
    memcpy(r->rx, "PSNR\x03", 5);
    psnr_put32(r->rx + 5, from);
    memcpy(r->rx + 9, h, sizeof h);
    on_datagram(r, SERVER_IP, SERVER_PORT, 9 + sizeof h);
}

/* The same hello, straight from the member's address. */
static void direct_hello(psnr_room_kit* r, const uint8_t ip[4], uint16_t port, const char* name)
{
    uint8_t h[PSNR_PEER_HELLO_LEN];
    psnr_peer_hello_build(h, PSNR_PEER_HF_ACK, KEY, name);
    memcpy(r->rx, h, sizeof h);
    on_datagram(r, ip, port, sizeof h);
}

/* Hello rounds: each member's next hello is due now. */
static void ticks(psnr_room_kit* r, int rounds)
{
    int i, k;
    for (k = 0; k < rounds; k++) {
        for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) r->m[i].next_hello = 0;
        advance(r, -1);
    }
}

static int link_of(psnr_room_kit* r, uint16_t id)
{
    psnr_room_member m;
    CHECK(psnr_room_member_info_by_id(r, id, &m));
    return m.link;
}

/* ---- relay only sends nothing direct ------------------------------------------------------------------------------- */

static void route(int relay)
{
    static const uint8_t data[40] = { 1, 2, 3 };
    psnr_room_kit* r = make_room(relay);
    psnr_room_event ev;
    g_n = 0;
    add(r, 10, 100, "ann", ANN_IP, 40000);
    add(r, 11, 101, "bob", BOB_IP, 40001);
    ticks(r, 5);
    check_probes(relay != PSNR_ROOM_RELAY_ONLY);
    if (relay != PSNR_ROOM_RELAY_ONLY) {
        /* the control: fallback punches and says hello to each address, and keeps the relay back for fallback_ms */
        CHECK(count_to(ANN_IP) >= 10 && count_to(BOB_IP) >= 10 && count_punch() >= 10);
        CHECK(count_relay(100, PSNR_PEER_TAG_HELLO) == 0 && count_relay(101, PSNR_PEER_TAG_HELLO) == 0);
        free_room(r);
        return;
    }
    CHECK(count_relay(100, PSNR_PEER_TAG_HELLO) >= 5 && count_relay(101, PSNR_PEER_TAG_HELLO) >= 5);
    relayed_hello(r, 100, "ann");                  /* ann's link comes up on the relay */
    CHECK(link_of(r, 10) == PSNR_ROOM_LINK_RELAY);
    direct_hello(r, BOB_IP, 40001, "bob");         /* a direct hello is not read: bob stays CONNECTING */
    CHECK(link_of(r, 11) == PSNR_ROOM_LINK_CONNECTING && !r->m[1].learned && !r->m[1].got_hello);
    direct_hello(r, ANN_IP, 40000, "ann");         /* nor is one from a linked member: ann stays on the relay */
    CHECK(link_of(r, 10) == PSNR_ROOM_LINK_RELAY && !r->m[0].direct_seen);
    ticks(r, 3);
    CHECK(psnr_room_send(r, 10, data, sizeof data) == 1);
    CHECK(psnr_room_broadcast(r, data, sizeof data) == 1);
    CHECK(count_relay(100, PSNR_PEER_TAG_DATA) == 2 && count_relay(100, PSNR_PEER_TAG_PING) >= 1);
    CHECK(count_direct() == 0 && count_punch() == 0);
    check_probes(0);
    while (psnr_room_next_event(r, &ev)) CHECK(ev.type != PSNR_ROOM_EV_MEMBER_LINKED || (ev.member_id == 10 && ev.path == PSNR_ROOM_LINK_RELAY));
    free_room(r);
}

/* ---- withheld addresses -------------------------------------------------------------------------------------------- */

static void withheld(int relay)
{
    static const uint8_t data[8] = { 4, 5, 6 };
    psnr_room_kit* r = make_room(relay);
    g_n = 0;
    add(r, 12, 102, "cy", ZERO_IP, 0);
    add(r, 13, 103, "di", ANN_IP, 40002);          /* an ordinary member beside it */
    advance(r, -1);                                /* the first round, at once */
    CHECK(count_to(ZERO_IP) == 0);
    if (relay == PSNR_ROOM_DIRECT_ONLY) {
        int i;
        for (i = 0; i < g_n; i++) CHECK(!is_relay(&g_sent[i]));
        ticks(r, 5);
        CHECK(count_to(ZERO_IP) == 0 && count_relay(102, PSNR_PEER_TAG_HELLO) == 0);
        CHECK(link_of(r, 12) == PSNR_ROOM_LINK_CONNECTING);
        free_room(r);
        return;
    }
    CHECK(count_relay(102, PSNR_PEER_TAG_HELLO) == 1);   /* relayed at once, well before fallback_ms */
    if (relay == PSNR_ROOM_RELAY_FALLBACK) CHECK(count_relay(103, PSNR_PEER_TAG_HELLO) == 0 && count_to(ANN_IP) >= 2);
    ticks(r, 4);
    relayed_hello(r, 102, "cy");
    CHECK(link_of(r, 12) == PSNR_ROOM_LINK_RELAY);
    ticks(r, 2);
    CHECK(psnr_room_send(r, 12, data, sizeof data) == 1);
    CHECK(count_relay(102, PSNR_PEER_TAG_DATA) == 1);
    CHECK(count_to(ZERO_IP) == 0);
    free_room(r);
}

/* ---- the size limit ------------------------------------------------------------------------------------------------ */

static void size_limit(void)
{
    static uint8_t big[PSNR_ROOMKIT_MAX_PAYLOAD + 1];
    psnr_room_kit* r;
    int i;
    for (i = 0; i < (int)sizeof big; i++) big[i] = (uint8_t)(i * 7);

    /* relay */
    r = make_room(PSNR_ROOM_RELAY_ONLY);
    add(r, 10, 100, "ann", ANN_IP, 40000);
    ticks(r, 1);
    relayed_hello(r, 100, "ann");
    ticks(r, 1);
    g_n = 0;
    CHECK(psnr_room_send(r, 10, big, PSNR_ROOMKIT_MAX_PAYLOAD) == 1);
    CHECK(g_n == 1 && is_relay(&g_sent[0]) && relay_tag(&g_sent[0]) == PSNR_PEER_TAG_DATA);
    CHECK(g_sent[0].n == 17 + PSNR_ROOMKIT_OVERHEAD_DIRECT + PSNR_ROOMKIT_MAX_PAYLOAD && g_sent[0].n == 65507);
    CHECK(PSNR_ROOMKIT_OVERHEAD_RELAY == 17 + PSNR_ROOMKIT_OVERHEAD_DIRECT);
    g_n = 0;
    CHECK(psnr_room_send(r, 10, big, PSNR_ROOMKIT_MAX_PAYLOAD + 1) == -1);
    CHECK(psnr_room_broadcast(r, big, PSNR_ROOMKIT_MAX_PAYLOAD + 1) == -1);
    CHECK(g_n == 0);
    CHECK(psnr_room_broadcast(r, big, PSNR_ROOMKIT_MAX_PAYLOAD) == 1);
    CHECK(count_relay(100, PSNR_PEER_TAG_DATA) == 1);
    free_room(r);

    /* direct: ann's hello from her address teaches it and makes the link DIRECT */
    r = make_room(PSNR_ROOM_RELAY_FALLBACK);
    add(r, 10, 100, "ann", ANN_IP, 40000);
    ticks(r, 1);
    direct_hello(r, ANN_IP, 40000, "ann");
    CHECK(link_of(r, 10) == PSNR_ROOM_LINK_DIRECT);
    ticks(r, 1);
    g_n = 0;
    CHECK(psnr_room_send(r, 10, big, PSNR_ROOMKIT_MAX_PAYLOAD) == 1);
    CHECK(g_n == 1 && memcmp(g_sent[0].ip, ANN_IP, 4) == 0 && g_sent[0].head[0] == PSNR_PEER_TAG_DATA);
    CHECK(g_sent[0].n == PSNR_ROOMKIT_OVERHEAD_DIRECT + PSNR_ROOMKIT_MAX_PAYLOAD && g_sent[0].n == 65490);
    g_n = 0;
    CHECK(psnr_room_send(r, 10, big, PSNR_ROOMKIT_MAX_PAYLOAD + 1) == -1);
    CHECK(psnr_room_broadcast(r, big, PSNR_ROOMKIT_MAX_PAYLOAD + 1) == -1);
    CHECK(g_n == 0);
    free_room(r);
}

int main(void)
{
    CHECK(PSNR_ROOMKIT_MAX_PAYLOAD == 65489);
    route(PSNR_ROOM_RELAY_FALLBACK);
    route(PSNR_ROOM_RELAY_ONLY);
    printf("relay only: no datagram to a member's address, no PUNCH, no local address in the probe\n");
    withheld(PSNR_ROOM_RELAY_FALLBACK);
    withheld(PSNR_ROOM_RELAY_ONLY);
    withheld(PSNR_ROOM_DIRECT_ONLY);
    printf("withheld addresses: nothing sent to 0.0.0.0, relayed at once, direct only sends nothing\n");
    size_limit();
    printf("size: %d bytes sent on both paths, one more refused\n", PSNR_ROOMKIT_MAX_PAYLOAD);
    printf("native room paths passed\n");
    return 0;
}
