/* test_room_core.c - the room kit's timing helpers, with no network. It includes psnr_room.c to reach the static functions,
 * and links psnr.c and psnr_peer.c.
 *
 * - since() (shared with the pair kit): a stamp later than the caller's clock read must count as no time passed, never as a
 *   wrapped huge value: that wrap made healthy direct-only links fail at once.
 * - The ping schedule of a link after it comes up, on a simulated clock, as in the pair kit: a ping when the link comes up,
 *   early pings 100, 300 and 700 ms after it until a round trip is measured, then one a second; a lost first ping or answer is
 *   measured from an early ping instead of a second later. Each link keeps its own schedule.
 * - Which member the first hello from a new source port is learned under (learn_source): only the one it names at that IP,
 *   never the only member left there; whole names only, UTF-8 names still match, and a hello sent before the sender's join
 *   arrived is learned from the next one (hello_matching). A refusal naming nobody changes nothing (unmatched_refusal). The
 *   port the server listed for a member comes first (advertised_port_first); a refusal or another key decides nothing from a
 *   port that is neither learned nor listed (verdicts_from_known_ports); a hello from a learned port must name its member
 *   (learned_port_names).
 * - A KICKED push for the room ends it with E_KICKED and one ROOM_CLOSED event carrying that reason; one for another room
 *   or too short changes nothing (kicked). The server's error codes map to the kit's, and every error has its own text
 *   (error_codes). The kit is live with no server
 *   connection, no relay and members with no address, so its sends go nowhere and nothing opens a socket. */
#include "psnr_room.c"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define MAX_PINGS 32
#define LOST (-1)

/* A live kit whose first nm members have just linked on direct (maybe_ready, as on_hello calls it). */
static psnr_room_kit* linked_kit(int nm)
{
    psnr_room_kit* r = (psnr_room_kit*)calloc(1, sizeof(*r));
    int i;
    CHECK(r != NULL);
    r->s = BAD_SOCK;
    r->cfg.relay = PSNR_ROOM_DIRECT_ONLY;   /* no relay: links stay direct */
    r->state = PSNR_ROOM_IN_ROOM;
    r->phase = PH_LIVE;
    r->next_probe = UINT64_MAX;             /* no server probe: there is no server connection */
    for (i = 0; i < nm; i++) {
        member* m = &r->m[i];
        m->used = 1;
        m->id = (uint16_t)(i + 2);
        m->link = PSNR_ROOM_LINK_CONNECTING;
        m->rtt = -1;
        m->got_hello = m->peer_acked = m->direct_seen = 1;
        maybe_ready(r, m);
        CHECK(m->ready && m->path == PSNR_ROOM_LINK_DIRECT && m->rtt == -1);
    }
    return r;
}

typedef struct {
    int n;                     /* pings sent */
    long at[MAX_PINGS];        /* when, in ms after the link came up */
    long rtt_at;               /* when rtt was first measured, -1 for never */
    int rtt;                   /* that first measurement */
} trace;

/* Runs the kit's timer from the link coming up (t = 0) to end_ms, for each of the nm members. Ping k (1-based) to member j is
 * answered answer[j][k - 1] ms after it went out, or never (LOST); pings past nanswer are lost, and a member with no answers
 * (answer[j] NULL) never answers. The kit is called every ms except in the stall [stall_from, stall_to). */
static void simulate_links(trace* tr, int nm, int end_ms, const int* const* answer, const int* nanswer, long stall_from, long stall_to)
{
    psnr_room_kit* r = linked_kit(nm);
    uint64_t t0 = r->m[0].t_ready;
    int read[PSNR_ROOMKIT_MAX_MEMBERS][MAX_PINGS];
    long t;
    int j, k;
    memset(read, 0, sizeof(read));
    for (j = 0; j < nm; j++) {
        r->m[j].t_ready = t0;   /* every link came up at t = 0 */
        memset(&tr[j], 0, sizeof(tr[j]));
        tr[j].rtt_at = -1;
    }
    for (t = 0; t <= end_ms; t++) {
        if (t >= stall_from && t < stall_to) continue;
        for (j = 0; j < nm; j++) {
            member* m = &r->m[j];
            for (k = 0; answer[j] && k < tr[j].n && k < nanswer[j]; k++)   /* pongs that have arrived by now */
                if (answer[j][k] != LOST && !read[j][k] && tr[j].at[k] + answer[j][k] <= t) {
                    read[j][k] = 1;
                    ping_answered(m, (uint32_t)(k + 1), t0 + (uint64_t)t);
                }
            if (tr[j].rtt_at < 0 && m->rtt >= 0) { tr[j].rtt_at = t; tr[j].rtt = m->rtt; }
        }
        live_tick(r, t0 + (uint64_t)t);
        CHECK(r->state == PSNR_ROOM_IN_ROOM);
        for (j = 0; j < nm; j++) {
            member* m = &r->m[j];
            CHECK(m->ready && m->ping_seq >= (uint32_t)tr[j].n);
            while ((uint32_t)tr[j].n < m->ping_seq) {
                CHECK(tr[j].n < MAX_PINGS);
                tr[j].at[tr[j].n++] = t;
            }
        }
    }
    free(r);
}

static void simulate(trace* tr, int end_ms, const int* answer, int nanswer, long stall_from, long stall_to)
{
    const int* const a[1] = { answer };
    const int n[1] = { nanswer };
    simulate_links(tr, 1, end_ms, a, n, stall_from, stall_to);
}

static void expect_pings(const char* label, const trace* tr, const long* want, int nwant)
{
    int i, ok = tr->n == nwant;
    for (i = 0; ok && i < nwant; i++) ok = tr->at[i] == want[i];
    if (ok) return;
    fprintf(stderr, "%s: pings at", label);
    for (i = 0; i < tr->n; i++) fprintf(stderr, " %ld", tr->at[i]);
    fprintf(stderr, " ms; want");
    for (i = 0; i < nwant; i++) fprintf(stderr, " %ld", want[i]);
    fprintf(stderr, "\n");
    exit(1);
}

static void ping_schedule(void)
{
    trace tr[2];
    {   /* nothing answers: the ping when the link comes up, the three early ones, then one a second after the last */
        static const long want[] = { 0, 100, 300, 700, 1700, 2700, 3700 };
        simulate(tr, 4000, NULL, 0, -1, -1);
        expect_pings("unanswered", &tr[0], want, 7);
        CHECK(tr[0].rtt_at == -1);
    }
    {   /* the first ping answered at once: no early pings */
        static const int answer[] = { 30, 30, 30, 30 };
        static const long want[] = { 0, 1000, 2000 };
        simulate(tr, 2500, answer, 4, -1, -1);
        expect_pings("answered", &tr[0], want, 3);
        CHECK(tr[0].rtt_at == 30 && tr[0].rtt == 30);
    }
    {   /* the first ping (or its answer) lost: measured from the one 100 ms after, then one a second from that one */
        static const int answer[] = { LOST, 30, 30, 30 };
        static const long want[] = { 0, 100, 1100, 2100 };
        simulate(tr, 2500, answer, 4, -1, -1);
        expect_pings("first lost", &tr[0], want, 4);
        CHECK(tr[0].rtt_at == 130 && tr[0].rtt == 30);
    }
    {   /* the first three lost: measured from the 700 ms one */
        static const int answer[] = { LOST, LOST, LOST, 40, 40 };
        static const long want[] = { 0, 100, 300, 700, 1700 };
        simulate(tr, 2000, answer, 5, -1, -1);
        expect_pings("three lost", &tr[0], want, 5);
        CHECK(tr[0].rtt_at == 740 && tr[0].rtt == 40);
    }
    {   /* a round trip longer than the gap to the next early ping: the late pong of the first still measures it */
        static const int answer[] = { 250, 250, 250, 250 };
        static const long want[] = { 0, 100, 1100 };
        simulate(tr, 1500, answer, 4, -1, -1);
        expect_pings("slow", &tr[0], want, 3);
        CHECK(tr[0].rtt_at == 250 && tr[0].rtt == 250);
    }
    {   /* the game does not call the kit from 50 to 500 ms: one overdue ping at 500, the 300 ms one skipped, not sent late */
        static const long want[] = { 0, 500, 700, 1700 };
        simulate(tr, 2000, NULL, 0, 50, 500);
        expect_pings("stalled", &tr[0], want, 4);
    }
    {   /* two links: the first answers at once, the second loses its first ping; each keeps its own schedule */
        static const int a0[] = { 20, 20, 20 };
        static const int a1[] = { LOST, 50, 50, 50 };
        static const long want0[] = { 0, 1000, 2000 };
        static const long want1[] = { 0, 100, 1100, 2100 };
        const int* const answer[2] = { a0, a1 };
        const int nanswer[2] = { 3, 4 };
        simulate_links(tr, 2, 2500, answer, nanswer, -1, -1);
        expect_pings("two links, first", &tr[0], want0, 3);
        expect_pings("two links, second", &tr[1], want1, 4);
        CHECK(tr[0].rtt_at == 20 && tr[0].rtt == 20);
        CHECK(tr[1].rtt_at == 150 && tr[1].rtt == 50);
    }
}

/* Which pongs measure a link's round trip: one of the last PING_SLOTS pings, once each; not an id never sent, 0, or one
 * pushed out of its slot by a newer ping. */
static void pong_matching(void)
{
    psnr_room_kit* r = linked_kit(1);
    member* m = &r->m[0];
    uint64_t t = m->t_ready;
    uint32_t i;
    for (i = 1; i <= 5; i++) CHECK(ping_next(m, t + i) == i);
    ping_answered(m, 0, t + 10);
    ping_answered(m, 9, t + 10);
    ping_answered(m, 1, t + 10);   /* ping 1's slot now holds ping 5 */
    CHECK(m->rtt == -1);
    ping_answered(m, 2, t + 10);
    CHECK(m->rtt == 8 && m->early == 0);
    m->rtt = -1;
    ping_answered(m, 2, t + 20);   /* answered already */
    CHECK(m->rtt == -1);
    ping_answered(m, 5, t + 20);
    CHECK(m->rtt == 15);
    free(r);
}

/* A member's roster entry, unlearned, at ip, with the advertised port 7000 + i. */
static void put_member(psnr_room_kit* r, int i, const uint8_t ip[4], const char* name)
{
    member* m = &r->m[i];
    memset(m, 0, sizeof(*m));
    m->used = 1;
    m->id = (uint16_t)(i + 2);
    memcpy(m->ip, ip, 4);
    m->port = m->adv_port = (uint16_t)(7000 + i);
    m->link = PSNR_ROOM_LINK_CONNECTING;
    snprintf(m->name, sizeof(m->name), "%s", name);
}

/* The hello a member named name sends. */
static const uint8_t* hello_from(const char* name)
{
    static uint8_t h[PSNR_PEER_HELLO_LEN];
    uint8_t key[PSNR_PEER_KEY_LEN];
    memset(key, 0x5A, sizeof key);
    psnr_peer_hello_build(h, 0, key, name);
    return h;
}

/* The first hello from a new source port teaches that port to the member it names, and to nobody else. Members behind one
 * NAT share an IP, so the name decides. A hello from someone this side has not yet added to its roster (its MEMBER_JOINED
 * still on the way) teaches nothing, even when only one member at that IP is unlearned: given to that member, the other
 * player's datagrams would be delivered as that member's for the whole session. Names are compared as the hello carries
 * them (bytes outside printable ASCII as '?'), so a UTF-8 name still matches; two names that read the same that way are
 * ambiguous and teach nothing (those members relay). */
static void hello_matching(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 }, other[4] = { 198, 51, 100, 8 };
    psnr_room_kit* r = (psnr_room_kit*)calloc(1, sizeof(*r));
    CHECK(r != NULL);
    memset(r->cfg.compat_key, 0x5A, sizeof(r->cfg.compat_key));   /* hello_from's key: only a compatible hello teaches */
    put_member(r, 0, nat, "alpha");
    put_member(r, 1, nat, "bravo");
    r->m[1].learned = 1;                                   /* bravo is linked already: alpha is the only one left at nat */
    CHECK(learn_source(r, nat, 40001, hello_from("charlie"), PSNR_PEER_HELLO_LEN) == NULL);   /* not in the roster yet */
    CHECK(!r->m[0].learned && r->m[0].port == 7000);
    CHECK(learn_source(r, other, 40002, hello_from("alpha"), PSNR_PEER_HELLO_LEN) == NULL);   /* alpha's name, wrong IP */
    CHECK(learn_source(r, nat, 40003, hello_from("alpha"), PSNR_PEER_HELLO_LEN) == &r->m[0]);
    CHECK(r->m[0].learned && r->m[0].port == 40003);
    CHECK(learn_source(r, nat, 40004, hello_from("alpha"), PSNR_PEER_HELLO_LEN) == NULL);     /* learned: not again */
    CHECK(learn_source(r, nat, 40005, (const uint8_t*)"\x01junk", 5) == NULL);                 /* not a hello */

    put_member(r, 0, nat, "Zo\xc3\xab");                   /* a UTF-8 name, with another member unlearned at the same IP */
    put_member(r, 1, nat, "delta");
    CHECK(learn_source(r, nat, 40006, hello_from("Zo\xc3\xab"), PSNR_PEER_HELLO_LEN) == &r->m[0]);
    CHECK(r->m[0].port == 40006 && !r->m[1].learned);
    put_member(r, 0, nat, "Zo\xc3\xab");                   /* alone at that IP */
    r->m[1].learned = 1;
    CHECK(learn_source(r, nat, 40007, hello_from("Zo\xc3\xab"), PSNR_PEER_HELLO_LEN) == &r->m[0]);

    put_member(r, 0, nat, "Zo\xc3\xab");                   /* two names that read "Zo??" in a hello */
    put_member(r, 1, nat, "Zo\xc3\xaa");
    CHECK(learn_source(r, nat, 40008, hello_from("Zo\xc3\xab"), PSNR_PEER_HELLO_LEN) == NULL);
    CHECK(!r->m[0].learned && !r->m[1].learned);

    put_member(r, 0, nat, "alp");                           /* a name is matched whole, not as a prefix either way */
    put_member(r, 1, nat, "alphabet");
    CHECK(learn_source(r, nat, 40009, hello_from("alpha"), PSNR_PEER_HELLO_LEN) == NULL);
    CHECK(!r->m[0].learned && !r->m[1].learned);
    put_member(r, 0, nat, "abcdefghijklmnop");              /* PSNR_ONLINE_ID_MAX bytes: the whole name, no terminator */
    CHECK(strlen(r->m[0].name) == PSNR_ONLINE_ID_MAX);
    CHECK(learn_source(r, nat, 40010, hello_from("abcdefghijklmnop"), PSNR_PEER_HELLO_LEN) == &r->m[0]);

    /* The race itself: a hello that arrives before the sender's MEMBER_JOINED teaches nothing, and its next hello, after it,
     * is learned under the right member. */
    memset(r->m, 0, sizeof(r->m));
    put_member(r, 0, nat, "alpha");
    CHECK(learn_source(r, nat, 40011, hello_from("echo"), PSNR_PEER_HELLO_LEN) == NULL && !r->m[0].learned);
    put_member(r, 1, nat, "echo");                          /* echo's join arrives */
    CHECK(learn_source(r, nat, 40011, hello_from("echo"), PSNR_PEER_HELLO_LEN) == &r->m[1]);
    CHECK(r->m[1].port == 40011 && !r->m[0].learned && r->m[0].port == 7000);
    free(r);
}

/* A live kit with no relay, the compat key 0x5A..., and no members yet; datagrams go in through on_datagram, the path a
 * datagram from the socket takes, and its sends go nowhere. */
static psnr_room_kit* live_kit(void)
{
    psnr_room_kit* r = (psnr_room_kit*)calloc(1, sizeof(*r));
    CHECK(r != NULL);
    r->c = (psnr_client*)(void*)r;           /* never used on this path; on_datagram only needs a connection to be there */
    r->s = BAD_SOCK;
    r->cfg.relay = PSNR_ROOM_DIRECT_ONLY;
    r->state = PSNR_ROOM_IN_ROOM;
    r->phase = PH_LIVE;
    r->next_probe = UINT64_MAX;
    memset(r->cfg.compat_key, 0x5A, sizeof(r->cfg.compat_key));
    return r;
}

/* A hello from ip:port with these flags, key byte and name, through on_datagram. */
static void hello_in(psnr_room_kit* r, const uint8_t ip[4], uint16_t port, unsigned flags, uint8_t key_byte, const char* name)
{
    uint8_t key[PSNR_PEER_KEY_LEN];
    memset(key, key_byte, sizeof key);
    psnr_peer_hello_build(r->rx, flags, key, name);
    on_datagram(r, ip, port, PSNR_PEER_HELLO_LEN);
}

/* The same, with another kit version in the hello. */
static void hello_in_version(psnr_room_kit* r, const uint8_t ip[4], uint16_t port, const char* name, uint8_t version)
{
    uint8_t key[PSNR_PEER_KEY_LEN];
    memset(key, 0x5A, sizeof key);
    psnr_peer_hello_build(r->rx, 0, key, name);
    r->rx[3] = version;
    on_datagram(r, ip, port, PSNR_PEER_HELLO_LEN);
}

/* A refusal from a port nobody has learned, naming nobody in the roster, changes nothing: it is not taken as the only member
 * left at that IP refusing the link. */
static void unmatched_refusal(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 };
    psnr_room_kit* r = live_kit();
    uint8_t key[PSNR_PEER_KEY_LEN];
    int wrong_key;
    put_member(r, 0, nat, "alpha");
    for (wrong_key = 0; wrong_key < 2; wrong_key++) {
        memset(key, wrong_key ? 0x33 : 0x5A, sizeof key);
        psnr_peer_hello_build(r->rx, wrong_key ? 0u : PSNR_PEER_HF_REJECT, key, "foxtrot");
        on_datagram(r, nat, 40020, PSNR_PEER_HELLO_LEN);
        CHECK(r->m[0].link == PSNR_ROOM_LINK_CONNECTING && !r->m[0].learned && r->m[0].port == 7000);
        CHECK(r->ev_count == 0);
    }
    free(r);
}

/* The port the server listed for a member (its advertised P2P port) comes first: a hello from exactly that IP and port that
 * names the member is learned, and replaces a port learned earlier from the name alone; once it is learned, no other port
 * takes its place. */
static void advertised_port_first(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 }, other[4] = { 198, 51, 100, 8 };
    psnr_room_kit* r = live_kit();
    psnr_member mb;
    put_member(r, 0, nat, "alpha");                          /* advertised 7000 */
    put_member(r, 1, nat, "bravo");                          /* advertised 7001 */
    hello_in(r, other, 7000, 0, 0x5A, "alpha");              /* alpha's listed port number from another IP: nothing */
    CHECK(!r->m[0].learned && r->m[0].port == 7000);
    hello_in(r, nat, 40030, 0, 0x5A, "alpha");               /* from another port first: learned by its name */
    CHECK(r->m[0].learned && r->m[0].port == 40030);
    hello_in(r, nat, 7000, 0, 0x5A, "alpha");                /* then from the listed port: that one wins */
    CHECK(r->m[0].learned && r->m[0].port == 7000);
    hello_in(r, nat, 40031, 0, 0x5A, "alpha");               /* no other port replaces it */
    hello_in(r, nat, 40030, 0, 0x5A, "alpha");
    CHECK(r->m[0].port == 7000);
    hello_in(r, nat, 7001, 0, 0x5A, "alpha");                /* bravo's listed port, alpha's name: not bravo's, not alpha's */
    CHECK(!r->m[1].learned && r->m[1].port == 7001 && r->m[0].port == 7000);
    hello_in(r, nat, 7001, 0, 0x5A, "bravo");                /* bravo's own: learned at once */
    CHECK(r->m[1].learned && r->m[1].port == 7001);
    CHECK(r->m[0].link == PSNR_ROOM_LINK_CONNECTING && r->m[1].link == PSNR_ROOM_LINK_CONNECTING);

    /* After the switch the old port is nobody's: a game datagram from it is not delivered as alpha's; one from 7000 is. */
    r->m[0].ready = r->m[0].got_hello = 1;
    r->rx[0] = PSNR_PEER_TAG_DATA; r->rx[1] = 0x42;
    on_datagram(r, nat, 40030, 2);
    CHECK(r->pend_len == 0);
    r->rx[0] = PSNR_PEER_TAG_DATA; r->rx[1] = 0x42;
    on_datagram(r, nat, 7000, 2);
    CHECK(r->pend_len == 1 && r->pend_from == r->m[0].id);
    r->pend_len = 0;

    /* Two entries with one name at one listed address (the same player reconnecting): neither is learned from it. */
    memset(r->m, 0, sizeof(r->m));
    put_member(r, 0, nat, "alpha");
    put_member(r, 1, nat, "alpha");
    r->m[1].port = r->m[1].adv_port = 7000;
    hello_in(r, nat, 7000, 0, 0x5A, "alpha");
    CHECK(!r->m[0].learned && !r->m[1].learned);

    /* add_member keeps the listed port, so a member from the roster is learned from it. */
    memset(r->m, 0, sizeof(r->m));
    r->my_id = 1;
    r->user = 1;
    memset(&mb, 0, sizeof mb);
    mb.member_id = 9;
    mb.user_id = 99;
    snprintf(mb.online_id, sizeof mb.online_id, "%s", "charlie");
    memcpy(mb.ip, nat, 4);
    mb.p2p_port = 7009;
    add_member(r, &mb);
    CHECK(r->m[0].used && r->m[0].adv_port == 7009);
    r->m[0].port = 1;                                        /* even with the advertised value already overwritten */
    hello_in(r, nat, 7009, 0, 0x5A, "charlie");
    CHECK(r->m[0].learned && r->m[0].port == 7009);
    free(r);
}

/* A refusal, another version or another compat key in a hello marks a member INCOMPATIBLE only from the port the server
 * listed for it (or through the relay). From any other port it decides nothing: not from an unknown port, and not from a
 * port learned from the name alone, which the listed port may still replace. */
static void verdicts_from_known_ports(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 }, other[4] = { 198, 51, 100, 8 };
    psnr_room_kit* r = live_kit();
    psnr_room_event ev;
    put_member(r, 0, nat, "alpha");
    hello_in(r, nat, 40040, PSNR_PEER_HF_REJECT, 0x5A, "alpha");   /* alpha's name, a refusal, an unknown port */
    hello_in(r, nat, 40041, 0, 0x33, "alpha");                     /* alpha's name, another key, an unknown port */
    hello_in_version(r, nat, 40043, "alpha", PSNR_PEER_VERSION + 1);   /* another kit version, an unknown port */
    hello_in(r, other, 7000, PSNR_PEER_HF_REJECT, 0x5A, "alpha");  /* alpha's listed port number, another IP */
    CHECK(r->m[0].link == PSNR_ROOM_LINK_CONNECTING && !r->m[0].learned && r->m[0].port == 7000 && r->ev_count == 0);
    hello_in(r, nat, 40042, 0, 0x5A, "alpha");                     /* then a compatible one from that IP is learned */
    CHECK(r->m[0].learned && r->m[0].port == 40042);
    hello_in(r, nat, 40042, PSNR_PEER_HF_REJECT, 0x5A, "alpha");   /* a refusal from that name-learned port: nothing */
    hello_in(r, nat, 40042, 0, 0x33, "alpha");                     /* nor another key */
    CHECK(r->m[0].link == PSNR_ROOM_LINK_CONNECTING && r->ev_count == 0);
    hello_in(r, nat, 7000, 0, 0x5A, "alpha");                      /* the listed port takes over: still connecting */
    CHECK(r->m[0].port == 7000 && r->m[0].link == PSNR_ROOM_LINK_CONNECTING && r->m[0].got_hello && r->ev_count == 0);
    hello_in(r, nat, 7000, PSNR_PEER_HF_REJECT, 0x5A, "alpha");    /* a refusal from the listed port counts */
    CHECK(r->m[0].link == PSNR_ROOM_LINK_INCOMPATIBLE && r->ev_count == 1);
    CHECK(psnr_room_next_event(r, &ev) && ev.type == PSNR_ROOM_EV_MEMBER_INCOMPATIBLE && ev.reason == PSNR_ROOM_WHY_REFUSED);

    put_member(r, 1, nat, "bravo");                                /* another key from bravo's listed port counts */
    hello_in(r, nat, 7001, 0, 0x33, "bravo");
    CHECK(r->m[1].link == PSNR_ROOM_LINK_INCOMPATIBLE);
    CHECK(psnr_room_next_event(r, &ev) && ev.type == PSNR_ROOM_EV_MEMBER_INCOMPATIBLE && ev.reason == PSNR_ROOM_WHY_KEY);
    put_member(r, 2, nat, "charlie");                              /* and another kit version from charlie's */
    hello_in_version(r, nat, 7002, "charlie", PSNR_PEER_VERSION + 1);
    CHECK(r->m[2].link == PSNR_ROOM_LINK_INCOMPATIBLE);

    put_member(r, 3, nat, "delta");                                /* through the relay it counts, whatever port was learned */
    r->m[3].port = 40044;
    r->m[3].learned = 1;
    {
        uint8_t key[PSNR_PEER_KEY_LEN];
        memset(key, 0x5A, sizeof key);
        psnr_peer_hello_build(r->rx, PSNR_PEER_HF_REJECT, key, "delta");
        on_kit(r, &r->m[3], r->rx, PSNR_PEER_HELLO_LEN, 1);
        CHECK(r->m[3].link == PSNR_ROOM_LINK_INCOMPATIBLE);
    }
    free(r);
}

/* A direct hello from a member's learned port must name that member; one naming anyone else is ignored, flags and all. */
static void learned_port_names(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 };
    psnr_room_kit* r = live_kit();
    put_member(r, 0, nat, "alpha");
    put_member(r, 1, nat, "bravo");
    r->m[0].port = 40050;
    r->m[0].learned = 1;
    hello_in(r, nat, 40050, 0, 0x5A, "bravo");                     /* alpha's port, bravo's name */
    hello_in(r, nat, 40050, PSNR_PEER_HF_REJECT, 0x5A, "bravo");
    hello_in(r, nat, 40050, 0, 0x33, "foxtrot");
    CHECK(!r->m[0].got_hello && r->m[0].link == PSNR_ROOM_LINK_CONNECTING && r->ev_count == 0);
    CHECK(!r->m[1].got_hello && !r->m[1].learned);
    hello_in(r, nat, 40050, 0, 0x5A, "alpha");                     /* its own name: taken */
    CHECK(r->m[0].got_hello);

    {   /* through the relay a hello is the member's by the server's user id, whatever name it carries */
        uint8_t key[PSNR_PEER_KEY_LEN];
        memset(key, 0x5A, sizeof key);
        psnr_peer_hello_build(r->rx, 0, key, "someone");
        on_kit(r, &r->m[1], r->rx, PSNR_PEER_HELLO_LEN, 1);
        CHECK(r->m[1].got_hello);
    }
    free(r);
}

/* A KICKED push (room_id u64) for this room: FAILED with E_KICKED, one ROOM_CLOSED event with that reason, the roster
 * retired. One for another room, or one too short to carry a room id, changes nothing. */
static void kicked(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 };
    psnr_room_kit* r = live_kit();
    uint8_t body[8];
    psnr_msg m;
    psnr_room_event ev;
    int closed = 0;
    r->room = 41;
    put_member(r, 0, nat, "alpha");
    memset(&m, 0, sizeof m);
    m.type = PSNR_KICKED;
    m.data = body;
    m.len = 8;
    psnr_put64(body, 42);                                    /* another room */
    on_push(r, &m);
    CHECK(psnr_room_state(r) == PSNR_ROOM_IN_ROOM && psnr_room_error(r) == PSNR_ROOM_E_NONE);
    psnr_put64(body, 41);
    m.len = 7;                                               /* too short */
    on_push(r, &m);
    CHECK(psnr_room_state(r) == PSNR_ROOM_IN_ROOM && psnr_room_error(r) == PSNR_ROOM_E_NONE && r->m[0].used);
    m.len = 8;
    on_push(r, &m);
    CHECK(psnr_room_state(r) == PSNR_ROOM_FAILED && psnr_room_error(r) == PSNR_ROOM_E_KICKED);
    CHECK(!r->m[0].used);
    while (psnr_room_next_event(r, &ev)) {
        if (ev.type == PSNR_ROOM_EV_ROOM_CLOSED) {
            CHECK(ev.reason == PSNR_ROOM_E_KICKED);
            closed++;
        }
    }
    CHECK(closed == 1);
    free(r);
}

/* The server's error codes map to the kit's, anything unknown is E_REFUSED, and each error code has its own text (7 is not
 * used). */
static void error_codes(void)
{
    static const char unknown[] = "unknown room error";
    int i, j;
    CHECK(map_error(PSNR_E_NOT_FOUND) == PSNR_ROOM_E_NOT_FOUND);
    CHECK(map_error(PSNR_E_ROOM_FULL) == PSNR_ROOM_E_FULL);
    CHECK(map_error(PSNR_E_INCOMPATIBLE) == PSNR_ROOM_E_INCOMPATIBLE);
    CHECK(map_error(PSNR_E_NAME_TAKEN) == PSNR_ROOM_E_NAME_TAKEN);
    CHECK(map_error(0xFFFFu) == PSNR_ROOM_E_REFUSED);
    for (i = PSNR_ROOM_E_NONE; i <= PSNR_ROOM_E_SYSTEM; i++) {
        const char* a = psnr_room_error_text(i);
        CHECK(a != NULL && a[0] != 0);
        if (i == 7) { CHECK(strcmp(a, unknown) == 0); continue; }
        CHECK(strcmp(a, unknown) != 0);
        for (j = PSNR_ROOM_E_NONE; j < i; j++) CHECK(j == 7 || strcmp(a, psnr_room_error_text(j)) != 0);
    }
    CHECK(strcmp(psnr_room_error_text(-1), unknown) == 0);
    CHECK(strcmp(psnr_room_error_text(PSNR_ROOM_E_SYSTEM + 1), unknown) == 0);
}

int main(void)
{
    CHECK(since(1000, 400) == 600);
    CHECK(since(1000, 1000) == 0);
    CHECK(since(1000, 1001) == 0);                       /* a stamp 1 ms after the read: no time passed, not 2^64-1 */
    CHECK(since(1000, 1001) < (uint64_t)DEFAULT_FALLBACK_MS);
    CHECK(since(1000, 1001) < (uint64_t)PHASE_WAIT_MS);
    CHECK(since(0, UINT64_MAX) == 0);
    CHECK(since(UINT64_MAX, 0) == UINT64_MAX);
    ping_schedule();
    pong_matching();
    hello_matching();
    unmatched_refusal();
    advertised_port_first();
    verdicts_from_known_ports();
    learned_port_names();
    kicked();
    error_codes();
    printf("native room core passed\n");
    return 0;
}
