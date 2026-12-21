/* test_room_core.c - the room kit's timing helpers, with no network. It includes psnr_room.c to reach the static functions,
 * and links psnr.c and psnr_peer.c.
 *
 * - since() (shared with the pair kit): a stamp later than the caller's clock read must count as no time passed, never as a
 *   wrapped huge value: that wrap made healthy direct-only links fail at once.
 * - The ping schedule of a link after it comes up, on a simulated clock, as in the pair kit: a ping when the link comes up,
 *   early pings 100, 300 and 700 ms after it until a round trip is measured, then one a second; a lost first ping or answer is
 *   measured from an early ping instead of a second later. Each link keeps its own schedule. The kit is live with no server
 *   connection, no relay and members with no address, so its sends go nowhere and nothing opens a socket. */
#include "psnr_room.c"

#include <stdio.h>
#include <stdlib.h>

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
    printf("native room core passed\n");
    return 0;
}
