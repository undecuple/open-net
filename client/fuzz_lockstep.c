/* fuzz_lockstep.c - mutation fuzzing of the lockstep kit's parsers for the peer's datagrams (core_parse, and rb_parse in rollback
 * mode), which run in the
 * game process on bytes any peer can send. Includes psnr_lockstep.c to reach the static parser and a state made by hand; link
 * psnr_pair.c, psnr_peer.c and psnr.c. Build with -fsanitize=address,undefined (fuzz_common.h, docs/testing.md).
 *
 * Beyond "no crash": the ack only moves forward and never past what was sent, the next expected frame only moves forward and
 * never past the window, every stored frame is the bytes the peer sent for it, and a datagram of the wrong size or type
 * changes nothing at all. In rollback mode also: a delay-mode INPUT is named (3) and changes nothing, frames below the
 * confirmed base are never taken, and a replay is asked for exactly when a played frame's real input differs from its
 * guess, never before the base.
 *
 *   fuzz_lockstep [iterations [seed]]
 */
#include "psnr_lockstep.c"
#include "fuzz_common.h"

static int events;
static void on_event(void* user, const psnr_lockstep_event* ev) { (void)user; (void)ev; events++; }

static fz_buf seed_input(size_t sz, unsigned frames, unsigned hashes, uint32_t first, uint32_t ack)
{
    fz_buf b = { 0, 0, 0 };
    unsigned i;
    size_t j;
    fz_u8(&b, T_INPUT); fz_u8(&b, frames); fz_u8(&b, hashes); fz_u8(&b, (unsigned)sz);
    fz_u32(&b, first); fz_u32(&b, ack);
    for (i = 0; i < frames; i++) for (j = 0; j < sz; j++) fz_u8(&b, (unsigned)(first + i + j));
    for (i = 0; i < hashes; i++) { fz_u32(&b, 30u * (i + 1)); fz_u64(&b, 0x1122334455667788ull * (i + 1)); }
    return b;
}

static fz_buf seed_rb_input(size_t sz, unsigned frames, unsigned hashes, uint32_t first, uint32_t ack, uint32_t sender)
{
    fz_buf b = { 0, 0, 0 };
    unsigned i;
    size_t j;
    fz_u8(&b, T_RB_INPUT); fz_u8(&b, frames); fz_u8(&b, hashes); fz_u8(&b, (unsigned)sz);
    fz_u32(&b, first); fz_u32(&b, ack); fz_u32(&b, sender); fz_u8(&b, 0xFF); fz_u8(&b, (unsigned)fz_below(256));
    for (i = 0; i < frames; i++) for (j = 0; j < sz; j++) fz_u8(&b, (unsigned)(fz_below(4) ? (first + i + j) & 3u : fz_below(256)));
    for (i = 0; i < hashes; i++) { fz_u32(&b, 30u * (i + 1)); fz_u64(&b, 0x1122334455667788ull * (i + 1)); }
    return b;
}

/* One rollback-mode iteration: a kit part way through a session, with played frames and guesses, and one datagram. */
static void rb_iteration(void)
{
    psnr_lockstep* ls = (psnr_lockstep*)calloc(1, sizeof *ls);
    uint8_t* snap = (uint8_t*)malloc(sizeof *ls);
    psnr_lockstep before;
    size_t sz = fz_below(3) == 0 ? 1 + fz_below(4) : 1 + fz_below(PSNR_LS_MAX_INPUT);
    unsigned frames = fz_below(4) ? fz_below(PSNR_LS_MAX_FRAMES + 1) : fz_below(PSNR_LS_MAX_FRAMES + 40), hashes = fz_below(3), i;
    fz_buf seed, v;
    uint8_t* d;
    int kind;
    ls->rb = 1;
    ls->window = 1 + (int)fz_below(PSNR_LS_MAX_WINDOW);
    ls->cfg.input_size = (int)sz;
    ls->cfg.hash_every = 30;
    ls->cb.on_event = on_event;
    ls->frame = fz_below(2) ? fz_below(200) : (uint32_t)fz_next();
    ls->base = ls->frame - fz_below((unsigned)ls->window + 1);
    ls->played = (int)fz_below(2);
    ls->local_next = ls->frame + fz_below(8);
    ls->peer_ack = ls->local_next - fz_below(8);
    ls->remote_next = ls->base + fz_below(RING / 2);
    if (fz_below(3) == 0) { ls->rb_pending = 1; ls->rb_from = ls->base + fz_below((unsigned)(ls->frame - ls->base) + 1); }
    for (i = 0; i < RING; i++) {
        size_t j;
        uint32_t f = ls->base + i;
        ls->rhave[f % RING] = (uint8_t)((int32_t)(f - ls->remote_next) < 0 ? 1 : fz_below(4) == 0);
        for (j = 0; j < sz; j++) ls->pring[f % RING][j] = (uint8_t)(fz_below(2) ? (f + j) & 3u : fz_below(256));
    }
    seed = fz_below(10) ? seed_rb_input(fz_below(8) ? sz : 1 + fz_below(PSNR_LS_MAX_INPUT), frames, hashes,
                                       fz_below(2) ? ls->base + fz_below(80) - 8 : (uint32_t)fz_next(),
                                       fz_below(2) ? ls->peer_ack + fz_below(10) : (uint32_t)fz_next(), ls->frame + fz_below(20) - 10)
                        : seed_input(sz, frames, hashes, ls->frame, ls->peer_ack);
    v = fz_variant(&seed, RX_CAP);
    if (fz_below(40) == 0) { fz_free(&v); fz_put(&v, "\x02", 1); if (fz_below(2)) fz_u8(&v, 0); }
    d = (uint8_t*)malloc(v.n ? v.n : 1);
    if (v.n) memcpy(d, v.p, v.n);
    before = *ls;
    memcpy(snap, ls, sizeof *ls);
    kind = rb_parse(ls, d, v.n);

    FZ_CHECK(kind >= 0 && kind <= 3);
    if (kind != 1) FZ_CHECK(memcmp(snap, ls, sizeof *ls) == 0);   /* not a rollback INPUT: nothing changed */
    if (kind == 3) FZ_CHECK(d[0] == T_INPUT && v.n >= HEADER_LEN);
    if (kind == 1) {
        uint32_t nframes = d[1], nh = d[2], first = psnr_get32(d + 4), k, want_from = 0;
        int want = before.rb_pending;
        if (want) want_from = before.rb_from;
        FZ_CHECK(d[0] == T_RB_INPUT && d[3] == sz && v.n == RB_HEADER_LEN + nframes * sz + nh * HASH_LEN);
        FZ_CHECK((uint32_t)(ls->peer_ack - before.peer_ack) <= (uint32_t)(ls->local_next - before.peer_ack));
        FZ_CHECK((uint32_t)(ls->remote_next - before.remote_next) <= RING && (uint32_t)(ls->remote_next - ls->base) <= RING);
        FZ_CHECK(ls->base == before.base && ls->frame == before.frame);
        for (k = 0; k < nframes; k++) {
            uint32_t f = first + k;
            unsigned slot = f % RING;
            const uint8_t* sent = d + RB_HEADER_LEN + k * sz;
            if ((uint32_t)(f - ls->base) >= RING) {
                FZ_CHECK(ls->rhave[slot] == before.rhave[slot]);   /* below the base or too far ahead: not taken */
                continue;
            }
            FZ_CHECK(ls->rhave[slot] == 1);
            if (before.rhave[slot]) {
                FZ_CHECK(memcmp(ls->rring[slot], before.rring[slot], sizeof before.rring[0]) == 0);
                continue;
            }
            FZ_CHECK(memcmp(ls->rring[slot], sent, sz) == 0);
            if (((int32_t)(f - ls->frame) < 0 || (f == ls->frame && ls->played)) && memcmp(sent, ls->pring[slot], sz) != 0 &&
                (!want || (int32_t)(f - want_from) < 0)) {
                want = 1;
                want_from = f;
            }
        }
        FZ_CHECK(ls->rb_pending == want && (!want || ls->rb_from == want_from));
        if (ls->rb_pending) FZ_CHECK((uint32_t)(ls->rb_from - ls->base) <= (uint32_t)(ls->frame - ls->base));
    }
    free(d); free(snap); fz_free(&v); fz_free(&seed); free(ls);
}

int main(int argc, char** argv)
{
    long n, it;
    fz_args(argc, argv, &n, "fuzz_lockstep");
    for (it = 0; it < n; it++) {
        psnr_lockstep* ls = (psnr_lockstep*)calloc(1, sizeof *ls);
        size_t sz = 1 + fz_below(PSNR_LS_MAX_INPUT);
        if (fz_below(3) == 0) sz = 1 + fz_below(8);   /* small inputs, so a datagram can carry more frames than the limit */
        uint8_t* snap = (uint8_t*)malloc(sizeof *ls);
        psnr_lockstep before;
        unsigned frames = fz_below(4) ? fz_below(PSNR_LS_MAX_FRAMES + 1) : fz_below(PSNR_LS_MAX_FRAMES + 40), hashes = fz_below(3);
        fz_buf seed, v;
        uint8_t* d;
        int kind;
        ls->cfg.input_size = (int)sz;
        ls->cfg.hash_every = fz_below(2) ? 30 : 1 + (int)fz_below(40);
        if (fz_below(2)) {   /* local hashes for the frames the seed's hash reports name, equal or not */
            unsigned k;
            for (k = 1; k <= 2; k++) {
                uint32_t fr = (uint32_t)ls->cfg.hash_every * k;
                hslot* h = &ls->lh[(fr / (uint32_t)ls->cfg.hash_every) % HSLOTS];
                h->frame = fr; h->valid = 1; h->hash = fz_below(2) ? 0x1122334455667788ull * k : fz_next();
            }
        }
        ls->cb.on_event = on_event;
        ls->frame = fz_below(2) ? fz_below(200) : (uint32_t)fz_next();
        ls->local_next = ls->frame + fz_below(8);
        ls->peer_ack = ls->local_next - fz_below(8);
        ls->remote_next = ls->frame + fz_below(RING);
        { unsigned i; for (i = 0; i < RING; i++) ls->rhave[i] = (uint8_t)fz_below(2); }
        seed = seed_input(fz_below(8) ? sz : 1 + fz_below(PSNR_LS_MAX_INPUT), frames, hashes,
                          fz_below(2) ? ls->frame + fz_below(80) - 8 : (uint32_t)fz_next(),
                          fz_below(2) ? ls->peer_ack + fz_below(10) : (uint32_t)fz_next());
        v = fz_variant(&seed, RX_CAP);
        if (fz_below(40) == 0) { fz_free(&v); fz_put(&v, "\x02", 1); if (fz_below(2)) fz_u8(&v, 0); }   /* a BYE, with and without trailer */
        d = (uint8_t*)malloc(v.n ? v.n : 1);   /* exactly the size */
        if (v.n) memcpy(d, v.p, v.n);
        before = *ls;
        memcpy(snap, ls, sizeof *ls);
        kind = core_parse(ls, d, v.n);

        FZ_CHECK(kind == 0 || kind == 1 || kind == 2);
        if (kind == 0 || kind == 2) {
            /* not an INPUT: nothing of the state may have changed */
            FZ_CHECK(memcmp(snap, ls, sizeof *ls) == 0);
        }
        if (kind == 2) FZ_CHECK(v.n == 1 && d[0] == T_BYE);
        if (kind == 1) {
            uint32_t nframes = d[1], nh = d[2];
            FZ_CHECK(d[0] == T_INPUT && d[3] == sz && v.n == HEADER_LEN + nframes * sz + nh * HASH_LEN);
            FZ_CHECK(nframes <= PSNR_LS_MAX_FRAMES && nh <= HASH_PER_PACKET);
            FZ_CHECK((uint32_t)(ls->peer_ack - before.peer_ack) <= (uint32_t)(ls->local_next - before.peer_ack));   /* forward, within what was sent */
            FZ_CHECK((uint32_t)(ls->remote_next - before.remote_next) <= RING);
            FZ_CHECK((uint32_t)(ls->remote_next - ls->frame) <= RING || (uint32_t)(before.remote_next - ls->frame) > RING);
            {
                uint32_t first = psnr_get32(d + 4), i;
                for (i = 0; i < nframes; i++) {
                    uint32_t f = first + i;
                    if ((uint32_t)(f - ls->frame) < RING && !before.rhave[f % RING]) {
                        FZ_CHECK(ls->rhave[f % RING] == 1);
                        FZ_CHECK(memcmp(ls->rring[f % RING], d + HEADER_LEN + i * sz, sz) == 0);
                    }
                    if (before.rhave[f % RING]) FZ_CHECK(memcmp(ls->rring[f % RING], before.rring[f % RING], sizeof before.rring[0]) == 0);   /* a frame already held is never overwritten */
                }
            }
        }
        free(d); free(snap); fz_free(&v); fz_free(&seed); free(ls);
        rb_iteration();
    }
    printf("fuzz_lockstep: passed (%ld iterations, %d events raised)\n", n, events);
    return 0;
}
