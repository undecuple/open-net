/* hash_log.c - writing a lockstep hash log (docs/lockstep-kit.md, "Hash logs"): one line per frame, the frame number, the
 * state hash and a hash of each named block of state, so tools/desync_compare.py can find the first frame where two runs
 * drifted. The "game" here is a toy with no network: two dots and a random generator, advanced by fixed inputs, so two runs
 * write the same log. Pass a frame number as DIVERGE_AT and the random generator is nudged at that frame, as a desync would.
 * C99, standard library only.
 *
 * Build: cc -std=c99 -Wall -Wextra -pedantic hash_log.c -o hash_log        (run from client/examples/pair)
 * Run:   ./hash_log 300 > a.log
 *        ./hash_log 300 170 > b.log
 *        python3 ../../../tools/desync_compare.py a.log b.log     reports frame 170, block rng; exit status 1
 *
 * In a port the same lines come from the frame loop, after the frame is simulated (see hash_log_frame below and the docs). */
#include <inttypes.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

/* The game: pure state, advanced only by the frame's inputs. */
typedef struct {
    int32_t x[2], y[2];
    uint32_t rng;   /* xorshift32 state; seeded from something both sides know */
    uint32_t score[2];
} game;

static uint32_t game_random(game* g)
{
    uint32_t r = g->rng;
    r ^= r << 13;
    r ^= r >> 17;
    r ^= r << 5;
    g->rng = r;
    return r;
}

static void game_step(game* g, uint8_t in1, uint8_t in2)
{
    uint8_t in[2];
    int i;
    in[0] = in1;
    in[1] = in2;
    for (i = 0; i < 2; i++) {
        g->x[i] += (in[i] & 1) - ((in[i] >> 1) & 1);
        g->y[i] += ((in[i] >> 2) & 1) - ((in[i] >> 3) & 1);
        if (game_random(g) % 16 == 0)
            g->score[i]++;
    }
}

/* FNV-1a over a list of 32-bit values, byte by byte in a fixed (little endian) order, so the hash is the same on every
 * machine. Hash values, not a struct's raw bytes: padding is not part of the state. */
static uint64_t fnv1a(const uint32_t* v, size_t n)
{
    uint64_t h = 1469598103934665603ull;
    size_t i;
    int b;
    for (i = 0; i < n; i++)
        for (b = 0; b < 4; b++)
            h = (h ^ ((v[i] >> (8 * b)) & 0xffu)) * 1099511628211ull;
    return h;
}

static uint64_t hash_pos(const game* g)
{
    uint32_t v[4];
    v[0] = (uint32_t)g->x[0]; v[1] = (uint32_t)g->y[0];
    v[2] = (uint32_t)g->x[1]; v[3] = (uint32_t)g->y[1];
    return fnv1a(v, 4);
}

static uint64_t hash_rng(const game* g) { return fnv1a(&g->rng, 1); }
static uint64_t hash_score(const game* g) { return fnv1a(g->score, 2); }

/* One line of the log: "FRAME HASH label=HEX ...". The frame hash covers the whole state; the blocks say which part
 * differs. Flushed per line, so a run that crashes still leaves whole lines. */
static void hash_log_frame(FILE* log, uint32_t frame, uint64_t hash, int n, const char* const* labels, const uint64_t* values)
{
    int i;
    fprintf(log, "%" PRIu32 " %016" PRIx64, frame, hash);
    for (i = 0; i < n; i++)
        fprintf(log, " %s=%016" PRIx64, labels[i], values[i]);
    fputc('\n', log);
    fflush(log);
}

int main(int argc, char** argv)
{
    static const char* const labels[3] = { "pos", "rng", "score" };
    unsigned long frames, diverge_at = 0;
    int diverge = 0;
    char* end;
    uint32_t frame;
    game g = { { 0, 10 }, { 0, 10 }, 2463534242u, { 0, 0 } };

    if (argc < 2 || argc > 3) {
        fprintf(stderr, "usage: %s FRAMES [DIVERGE_AT] > run.log\n", argv[0]);
        return 2;
    }
    frames = strtoul(argv[1], &end, 10);
    if (end == argv[1] || *end != '\0') {
        fprintf(stderr, "%s: FRAMES must be a number, not '%s'\n", argv[0], argv[1]);
        return 2;
    }
    if (argc == 3) {
        diverge_at = strtoul(argv[2], &end, 10);
        if (end == argv[2] || *end != '\0') {
            fprintf(stderr, "%s: DIVERGE_AT must be a number, not '%s'\n", argv[0], argv[2]);
            return 2;
        }
        diverge = 1;
    }

    printf("# hash log: frame hash pos rng score\n");
    for (frame = 0; frame < frames; frame++) {
        uint64_t blocks[3];
        uint32_t parts[6];
        int i;
        game_step(&g, (uint8_t)(frame % 16), (uint8_t)((frame / 3) % 16));   /* the two players' inputs */
        if (diverge && frame == diverge_at)
            g.rng ^= 1;   /* the bug this log is for: one side's state changes without an input */
        blocks[0] = hash_pos(&g);
        blocks[1] = hash_rng(&g);
        blocks[2] = hash_score(&g);
        for (i = 0; i < 3; i++) {   /* the frame hash: over the block hashes, so it covers the whole state */
            parts[2 * i] = (uint32_t)blocks[i];
            parts[2 * i + 1] = (uint32_t)(blocks[i] >> 32);
        }
        hash_log_frame(stdout, frame, fnv1a(parts, 6), 3, labels, blocks);
    }
    return 0;
}
