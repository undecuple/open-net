/* test_pair_core.c - the pair kit's timing helpers, with no network. It includes psnr_pair.c to reach the static functions,
 * and links psnr.c and psnr_peer.c.
 *
 * - since(): a stamp later than the caller's clock read must count as no time passed, never as a wrapped huge value: that
 *   wrap made healthy direct-only pairs fail at once and hosts fail before their room code.
 * - The ping schedule after READY, on a simulated clock: a ping at READY, early pings 100, 300 and 700 ms after it until a
 *   round trip is measured, then one a second; a lost first ping or answer is measured from an early ping instead of a second
 *   later. The handle is READY on direct with no peer address, so the kit's sends go nowhere and nothing opens a socket.
 * - Which hellos the peer's address is learned from, through on_datagram (hello_trust): only one naming the peer; the port the
 *   server listed for the peer comes first and replaces one learned from the name; a refusal, another version or another
 *   key fails the pair only from the listed port (or the relay); a hello from the learned port must name the peer.
 * - How a pair ends (punch_failure, timeout_verdicts, error_codes): direct only, no answer within fallback_ms ends with
 *   E_PUNCH, while fallback with a relay moves to RELAYING; at the overall timeout each state gets its own error; the
 *   server's error codes map to the pair's, and every error has its own text. */
#include "psnr_pair.c"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define MAX_PINGS 32
#define LOST (-1)

/* A handle that has just become READY on direct (maybe_ready, as on_hello calls it). */
static psnr_pair* ready_pair(void)
{
    psnr_pair* p = (psnr_pair*)calloc(1, sizeof(*p));
    CHECK(p != NULL);
    p->s = BAD_SOCK;
    p->rtt = -1;
    p->cfg.relay = PSNR_PAIR_DIRECT_ONLY;   /* no relay: the path stays direct */
    p->state = PSNR_PAIR_PUNCHING;
    p->phase = PH_PEER;
    p->got_hello = p->peer_acked = p->direct_seen = 1;
    p->next_probe = UINT64_MAX;             /* no server probe: there is no server connection */
    maybe_ready(p);
    CHECK(p->state == PSNR_PAIR_READY && p->path == PSNR_PAIR_PATH_DIRECT && p->rtt == -1);
    return p;
}

typedef struct {
    int n;                     /* pings sent */
    long at[MAX_PINGS];        /* when, in ms after READY */
    long rtt_at;               /* when rtt was first measured, -1 for never */
    int rtt;                   /* that first measurement */
} trace;

/* Runs the kit's timer from READY (t = 0) to end_ms. Ping k (1-based) is answered answer[k - 1] ms after it went out, or never
 * (LOST); pings past nanswer are lost. The kit is called every ms except in the stall [stall_from, stall_to), when the game
 * does not call it. */
static void simulate(trace* tr, int end_ms, const int* answer, int nanswer, long stall_from, long stall_to)
{
    psnr_pair* p = ready_pair();
    uint64_t t0 = p->t_ready;
    int read[MAX_PINGS] = { 0 };
    long t;
    int k;
    memset(tr, 0, sizeof(*tr));
    tr->rtt_at = -1;
    for (t = 0; t <= end_ms; t++) {
        if (t >= stall_from && t < stall_to) continue;
        for (k = 0; k < tr->n && k < nanswer; k++)   /* pongs that have arrived by now (a stalled game reads them late) */
            if (answer[k] != LOST && !read[k] && tr->at[k] + answer[k] <= t) {
                read[k] = 1;
                ping_answered(p, (uint32_t)(k + 1), t0 + (uint64_t)t);
            }
        if (tr->rtt_at < 0 && p->rtt >= 0) { tr->rtt_at = t; tr->rtt = p->rtt; }
        peer_tick(p, t0 + (uint64_t)t);
        CHECK(p->state == PSNR_PAIR_READY && p->ping_seq >= (uint32_t)tr->n);
        while ((uint32_t)tr->n < p->ping_seq) {
            CHECK(tr->n < MAX_PINGS);
            tr->at[tr->n++] = t;
        }
    }
    free(p);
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
    trace tr;
    {   /* nothing answers: the ping at READY, the three early ones, then one a second after the last */
        static const long want[] = { 0, 100, 300, 700, 1700, 2700, 3700 };
        simulate(&tr, 4000, NULL, 0, -1, -1);
        expect_pings("unanswered", &tr, want, 7);
        CHECK(tr.rtt_at == -1);
    }
    {   /* the first ping answered at once: no early pings */
        static const int answer[] = { 30, 30, 30, 30 };
        static const long want[] = { 0, 1000, 2000 };
        simulate(&tr, 2500, answer, 4, -1, -1);
        expect_pings("answered", &tr, want, 3);
        CHECK(tr.rtt_at == 30 && tr.rtt == 30);
    }
    {   /* the first ping (or its answer) lost: measured from the one 100 ms after READY, then one a second from that one */
        static const int answer[] = { LOST, 30, 30, 30 };
        static const long want[] = { 0, 100, 1100, 2100 };
        simulate(&tr, 2500, answer, 4, -1, -1);
        expect_pings("first lost", &tr, want, 4);
        CHECK(tr.rtt_at == 130 && tr.rtt == 30);
    }
    {   /* the first three lost: measured from the 700 ms one */
        static const int answer[] = { LOST, LOST, LOST, 40, 40 };
        static const long want[] = { 0, 100, 300, 700, 1700 };
        simulate(&tr, 2000, answer, 5, -1, -1);
        expect_pings("three lost", &tr, want, 5);
        CHECK(tr.rtt_at == 740 && tr.rtt == 40);
    }
    {   /* a round trip longer than the gap to the next early ping: the late pong of the first still measures it */
        static const int answer[] = { 250, 250, 250, 250 };
        static const long want[] = { 0, 100, 1100 };
        simulate(&tr, 1500, answer, 4, -1, -1);
        expect_pings("slow", &tr, want, 3);
        CHECK(tr.rtt_at == 250 && tr.rtt == 250);
    }
    {   /* the game does not call the kit from 50 to 500 ms: one overdue ping at 500, the 300 ms one skipped, not sent late */
        static const long want[] = { 0, 500, 700, 1700 };
        simulate(&tr, 2000, NULL, 0, 50, 500);
        expect_pings("stalled", &tr, want, 4);
    }
}

/* Pongs that do not answer a remembered ping measure nothing. */
static void pong_matching(void)
{
    psnr_pair* p = ready_pair();
    uint64_t t0 = p->t_ready;
    int i;
    peer_tick(p, t0);
    CHECK(p->ping_seq == 1);
    ping_answered(p, 0, t0 + 5);                  /* id 0 is never a ping */
    ping_answered(p, 2, t0 + 5);                  /* not sent yet */
    CHECK(p->rtt == -1 && p->early == EARLY_PINGS - 1);   /* the 100 ms ping is next */
    ping_answered(p, 1, t0 + 12);
    CHECK(p->rtt == 12 && p->early == 0 && p->next_ping == t0 + PING_EVERY_MS);
    ping_answered(p, 1, t0 + 90);                 /* a duplicate */
    CHECK(p->rtt == 12);
    {   /* pings 2 to PING_SLOTS + 2, once a second: ping 2's slot is taken by the last one */
        const uint64_t last = (uint64_t)PING_SLOTS + 1u;   /* seconds after t0 of the last ping */
        for (i = 1; (uint64_t)i <= last; i++) peer_tick(p, t0 + (uint64_t)i * PING_EVERY_MS);
        CHECK(p->ping_seq == PING_SLOTS + 2u);
        ping_answered(p, 2, t0 + last * PING_EVERY_MS + 1);   /* older than the last PING_SLOTS pings */
        CHECK(p->rtt == 12);
        ping_answered(p, 3, t0 + last * PING_EVERY_MS + 1);   /* the oldest remembered, sent at t0 + 2 s */
        CHECK(p->rtt == (int)((last - 2u) * PING_EVERY_MS + 1u));
        ping_answered(p, PING_SLOTS + 2u, t0 + last * PING_EVERY_MS + 20);
        CHECK(p->rtt == 20);
    }
    free(p);
}

/* The measuring burst (psnr_pair_measure_rtt): refused for a bad size or spacing, before READY, and within
 * PSNR_PAIR_MEASURE_EVERY_MS of the last burst; otherwise exactly count pings spacing_ms apart, then one a second again. A burst
 * forgets the samples before it, and the ring keeps the last PSNR_PAIR_RTT_SAMPLES round trips and never more. */
static void measure_burst(void)
{
    psnr_pair* p = ready_pair();
    uint64_t t0 = p->t_ready + 5000;   /* the early pings' times are long past */
    int out[PSNR_PAIR_RTT_SAMPLES + 8];
    int i;
    CHECK(!measure_at(p, 0, 80, t0) && !measure_at(p, PSNR_PAIR_RTT_SAMPLES + 1, 80, t0));
    CHECK(!measure_at(p, 10, PSNR_PAIR_MEASURE_MIN_SPACING_MS - 1, t0) && !measure_at(p, 10, 1001, t0));
    p->state = PSNR_PAIR_PUNCHING;
    CHECK(!measure_at(p, 10, 80, t0));
    p->state = PSNR_PAIR_READY;
    CHECK(measure_at(p, 10, 80, t0));
    for (i = 0; i < 10; i++) {
        uint32_t id;
        CHECK(p->next_ping == t0 + 80u * (unsigned)i);
        id = ping_next(p, p->next_ping);
        ping_answered(p, id, t0 + 80u * (unsigned)i + 30u);
    }
    CHECK(p->next_ping == t0 + 80u * 9u + PING_EVERY_MS);   /* ten pings, then one a second */
    CHECK(psnr_pair_rtt_samples(p, out, PSNR_PAIR_RTT_SAMPLES + 8) == 10 && out[0] == 30 && out[9] == 30);
    CHECK(!measure_at(p, 10, 80, t0 + PSNR_PAIR_MEASURE_EVERY_MS - 1));   /* not again so soon: no burst loop */
    CHECK(measure_at(p, 4, PSNR_PAIR_MEASURE_MIN_SPACING_MS, t0 + PSNR_PAIR_MEASURE_EVERY_MS));
    CHECK(psnr_pair_rtt_samples(p, NULL, 0) == 0);                       /* the old samples are forgotten */
    for (i = 0; i < 40; i++) {                                           /* 40 answers: the ring holds the last 16 */
        uint64_t at = t0 + PSNR_PAIR_MEASURE_EVERY_MS + 100u * (unsigned)i;
        ping_answered(p, ping_next(p, at), at + (unsigned)i);
    }
    CHECK(psnr_pair_rtt_samples(p, NULL, 0) == PSNR_PAIR_RTT_SAMPLES);
    CHECK(psnr_pair_rtt_samples(p, out, PSNR_PAIR_RTT_SAMPLES + 8) == PSNR_PAIR_RTT_SAMPLES);
    CHECK(out[0] == 40 - PSNR_PAIR_RTT_SAMPLES && out[PSNR_PAIR_RTT_SAMPLES - 1] == 39);
    CHECK(psnr_pair_rtt_samples(p, out, 3) == PSNR_PAIR_RTT_SAMPLES && out[2] == 40 - PSNR_PAIR_RTT_SAMPLES + 2);
    CHECK(psnr_pair_measure_rtt(NULL, 10, 80) == 0 && psnr_pair_rtt_samples(NULL, out, 3) == 0);
    free(p);
    {   /* a burst at READY, before any answer: it replaces the early pings, so none follows it */
        uint64_t r;
        p = ready_pair();
        r = p->t_ready;
        peer_tick(p, r);   /* the READY ping */
        CHECK(p->early > 0 && measure_at(p, 3, 50, r + 5) && p->early == 0);
        for (i = 0; i < 3; i++) {
            CHECK(p->next_ping == r + 5u + 50u * (unsigned)i);
            ping_next(p, p->next_ping);
        }
        CHECK(p->next_ping == r + 5u + 100u + PING_EVERY_MS);
        free(p);
    }
}

/* A pair in the peer phase with no relay, the compat key 0x5A..., and the peer "peer" listed at 198.51.100.7:7000. */
static psnr_pair* peer_pair(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 };
    psnr_pair* p = (psnr_pair*)calloc(1, sizeof(*p));
    CHECK(p != NULL);
    p->c = (psnr_client*)(void*)p;           /* never used on this path; on_datagram only needs a connection to be there */
    p->s = BAD_SOCK;
    p->rtt = -1;
    p->cfg.relay = PSNR_PAIR_DIRECT_ONLY;
    p->state = PSNR_PAIR_PUNCHING;
    p->phase = PH_PEER;
    p->next_probe = UINT64_MAX;
    memset(p->cfg.compat_key, 0x5A, sizeof(p->cfg.compat_key));
    begin_peer(p, 9, 2, nat, 7000, "peer");
    return p;
}

/* A hello from ip:port with these flags, key byte and name, through on_datagram. */
static void hello_in(psnr_pair* p, const uint8_t ip[4], uint16_t port, unsigned flags, uint8_t key_byte, const char* name)
{
    uint8_t key[PSNR_PEER_KEY_LEN];
    memset(key, key_byte, sizeof key);
    psnr_peer_hello_build(p->rx, flags, key, name);
    on_datagram(p, ip, port, PSNR_PEER_HELLO_LEN);
}

/* The same, with another kit version in the hello. */
static void hello_in_version(psnr_pair* p, const uint8_t ip[4], uint16_t port, const char* name, uint8_t version)
{
    uint8_t key[PSNR_PEER_KEY_LEN];
    memset(key, 0x5A, sizeof key);
    psnr_peer_hello_build(p->rx, 0, key, name);
    p->rx[3] = version;
    on_datagram(p, ip, port, PSNR_PEER_HELLO_LEN);
}

static void hello_trust(void)
{
    static const uint8_t nat[4] = { 198, 51, 100, 7 }, other[4] = { 198, 51, 100, 8 };
    psnr_pair* p = peer_pair();
    hello_in(p, nat, 40060, 0, 0x5A, "foxtrot");               /* the peer's IP, another name: teaches nothing */
    hello_in(p, other, 40060, 0, 0x5A, "peer");                /* the peer's name, another IP */
    hello_in(p, nat, 40060, 0, 0x5A, "pee");                   /* whole names only, not a prefix either way */
    hello_in(p, nat, 40060, 0, 0x5A, "peers");
    CHECK(!p->peer_learned && !p->got_hello && p->peer_port == 7000 && strcmp(p->peer_name, "peer") == 0);
    hello_in(p, nat, 40061, 0, 0x5A, "peer");                  /* learned by its name */
    CHECK(p->peer_learned && p->peer_port == 40061 && p->got_hello);
    hello_in(p, nat, 7000, 0, 0x5A, "peer");                   /* the listed port comes first */
    CHECK(p->peer_learned && p->peer_port == 7000);
    hello_in(p, nat, 40061, 0, 0x5A, "peer");                  /* and no other port replaces it */
    CHECK(p->peer_port == 7000 && p->state == PSNR_PAIR_PUNCHING);
    free(p);

    p = peer_pair();                                           /* verdicts: not from an unknown port */
    hello_in(p, nat, 40070, HF_REJECT, 0x5A, "peer");
    hello_in(p, nat, 40071, 0, 0x33, "peer");
    hello_in_version(p, nat, 40073, "peer", PAIR_VERSION + 1);
    CHECK(p->state == PSNR_PAIR_PUNCHING && !p->peer_learned && !p->got_hello);
    hello_in(p, nat, 7000, HF_REJECT, 0x5A, "peer");           /* from the listed port it counts */
    CHECK(p->state == PSNR_PAIR_FAILED && p->error == PSNR_PAIR_E_INCOMPATIBLE);
    free(p);
    p = peer_pair();
    hello_in(p, nat, 40072, 0, 0x5A, "peer");                  /* not from a port learned from the name alone */
    CHECK(p->peer_learned && p->peer_port == 40072);
    hello_in(p, nat, 40072, 0, 0x33, "peer");
    hello_in(p, nat, 40072, HF_REJECT, 0x5A, "peer");
    CHECK(p->state == PSNR_PAIR_PUNCHING);
    hello_in(p, nat, 7000, 0, 0x5A, "peer");                   /* the listed port takes over, and the pair goes on */
    CHECK(p->peer_port == 7000 && p->state == PSNR_PAIR_PUNCHING);
    hello_in(p, nat, 7000, 0, 0x33, "peer");                   /* where another key counts */
    CHECK(p->state == PSNR_PAIR_FAILED && p->error == PSNR_PAIR_E_INCOMPATIBLE);
    free(p);
    p = peer_pair();                                           /* another kit version from the listed port counts too */
    hello_in_version(p, nat, 7000, "peer", PAIR_VERSION + 1);
    CHECK(p->state == PSNR_PAIR_FAILED && p->error == PSNR_PAIR_E_INCOMPATIBLE);
    free(p);

    p = peer_pair();                                           /* the learned port must name the peer */
    p->peer_port = 40080;
    p->peer_learned = 1;
    hello_in(p, nat, 40080, HF_REJECT, 0x5A, "foxtrot");
    hello_in(p, nat, 40080, 0, 0x5A, "foxtrot");
    CHECK(p->state == PSNR_PAIR_PUNCHING && !p->got_hello && strcmp(p->peer_name, "peer") == 0);
    hello_in(p, nat, 40080, 0, 0x5A, "peer");
    CHECK(p->got_hello);
    free(p);

    p = peer_pair();                                           /* through the relay a hello is the peer's by its user id */
    {
        uint8_t key[PSNR_PEER_KEY_LEN];
        memset(key, 0x5A, sizeof key);
        psnr_peer_hello_build(p->rx, 0, key, "someone");
        on_kit(p, p->rx, PSNR_PEER_HELLO_LEN, 1);
        CHECK(p->got_hello);
        p->peer_port = 40090;                                  /* and a refusal counts there, whatever port was learned */
        p->peer_learned = 1;
        psnr_peer_hello_build(p->rx, HF_REJECT, key, "peer");
        on_kit(p, p->rx, PSNR_PEER_HELLO_LEN, 1);
        CHECK(p->state == PSNR_PAIR_FAILED && p->error == PSNR_PAIR_E_INCOMPATIBLE);
    }
    free(p);
}

/* Direct only: punching with no answer fails with E_PUNCH at fallback_ms, not before. Fallback with a relay relays instead. */
static void punch_failure(void)
{
    psnr_pair* p = peer_pair();               /* direct only, punching since t_punch */
    uint64_t t0 = p->t_punch;
    p->cfg.fallback_ms = 3000;
    p->next_hello = UINT64_MAX;               /* no hellos: nothing is sent */
    peer_tick(p, t0 + 2999);
    CHECK(p->state == PSNR_PAIR_PUNCHING && psnr_pair_error(p) == PSNR_PAIR_E_NONE);
    peer_tick(p, t0 + 3000);
    CHECK(p->state == PSNR_PAIR_FAILED && psnr_pair_error(p) == PSNR_PAIR_E_PUNCH);
    free(p);

    p = peer_pair();
    t0 = p->t_punch;
    p->cfg.fallback_ms = 3000;
    p->cfg.relay = PSNR_PAIR_RELAY_FALLBACK;
    p->relay_avail = 1;
    p->next_hello = UINT64_MAX;
    peer_tick(p, t0 + 3000);
    CHECK(p->state == PSNR_PAIR_RELAYING && psnr_pair_error(p) == PSNR_PAIR_E_NONE);
    free(p);
}

/* At the overall timeout: still connecting is E_SERVER, nobody joined is E_TIMEOUT, punching with no relay to fall back to
 * is E_PUNCH, and anything else (the relay was there) is E_TIMEOUT. */
static void timeout_verdicts(void)
{
    static const struct { int state, relay, relay_avail, want; } c[] = {
        { PSNR_PAIR_CONNECTING_SERVER, PSNR_PAIR_RELAY_FALLBACK, 1, PSNR_PAIR_E_SERVER },
        { PSNR_PAIR_WAITING_FOR_PEER,  PSNR_PAIR_RELAY_FALLBACK, 1, PSNR_PAIR_E_TIMEOUT },
        { PSNR_PAIR_WAITING_FOR_PEER,  PSNR_PAIR_DIRECT_ONLY,    0, PSNR_PAIR_E_TIMEOUT },
        { PSNR_PAIR_PUNCHING,          PSNR_PAIR_DIRECT_ONLY,    1, PSNR_PAIR_E_PUNCH },
        { PSNR_PAIR_PUNCHING,          PSNR_PAIR_RELAY_FALLBACK, 0, PSNR_PAIR_E_PUNCH },
        { PSNR_PAIR_PUNCHING,          PSNR_PAIR_RELAY_FALLBACK, 1, PSNR_PAIR_E_TIMEOUT },
        { PSNR_PAIR_RELAYING,          PSNR_PAIR_RELAY_ONLY,     1, PSNR_PAIR_E_TIMEOUT },
    };
    size_t i;
    for (i = 0; i < sizeof c / sizeof c[0]; i++) {
        psnr_pair* p = (psnr_pair*)calloc(1, sizeof(*p));
        CHECK(p != NULL);
        p->s = BAD_SOCK;
        p->phase = PH_PEER;                   /* fail() keeps the (absent) server connection */
        p->state = c[i].state;
        p->cfg.relay = c[i].relay;
        p->relay_avail = c[i].relay_avail;
        timeout_fail(p);
        if (p->state != PSNR_PAIR_FAILED || p->error != c[i].want)
            fprintf(stderr, "case %d: state %d error %d, want error %d\n", (int)i, p->state, p->error, c[i].want);
        CHECK(p->state == PSNR_PAIR_FAILED && p->error == c[i].want);
        free(p);
    }
}

/* The server's error codes map to the pair's, anything unknown is E_REFUSED, and each error code has its own text. */
static void error_codes(void)
{
    static const char unknown[] = "unknown pair error";
    int i, j;
    CHECK(map_error(PSNR_E_NOT_FOUND) == PSNR_PAIR_E_ROOM);
    CHECK(map_error(PSNR_E_ROOM_FULL) == PSNR_PAIR_E_ROOM_FULL);
    CHECK(map_error(PSNR_E_INCOMPATIBLE) == PSNR_PAIR_E_INCOMPATIBLE);
    CHECK(map_error(PSNR_E_NAME_TAKEN) == PSNR_PAIR_E_NAME_TAKEN);
    CHECK(map_error(0xFFFFu) == PSNR_PAIR_E_REFUSED);
    for (i = PSNR_PAIR_E_NONE; i <= PSNR_PAIR_E_SYSTEM; i++) {
        const char* a = psnr_pair_error_text(i);
        CHECK(a != NULL && a[0] != 0 && strcmp(a, unknown) != 0);
        for (j = PSNR_PAIR_E_NONE; j < i; j++) CHECK(strcmp(a, psnr_pair_error_text(j)) != 0);
    }
    CHECK(strcmp(psnr_pair_error_text(-1), unknown) == 0);
    CHECK(strcmp(psnr_pair_error_text(PSNR_PAIR_E_SYSTEM + 1), unknown) == 0);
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
    hello_trust();
    punch_failure();
    timeout_verdicts();
    error_codes();
    measure_burst();
    printf("native pair core passed\n");
    return 0;
}
