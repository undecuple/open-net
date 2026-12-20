/* SPDX-License-Identifier: MIT (see LICENSE) */
/* test_rollback_game.h - the deterministic toy game of the rollback tests (test_rollback_core.c, test_rollback.c).
 *
 * Two players move in a box with integer physics: inputs push them, gravity pulls, walls and the floor bounce, and a
 * collision swaps their speeds and stirs a random generator. Every field is a 32-bit integer, so the struct has no padding
 * and its bytes are the snapshot the kit hashes. An input is 4 bytes; rbg_next_input changes it on about a third of the
 * frames, from a generator seeded per side, so a guess (the last input repeated) is often wrong. */
#ifndef TEST_ROLLBACK_GAME_H
#define TEST_ROLLBACK_GAME_H

#include <stdint.h>
#include <string.h>

#define RBG_INPUT 4

typedef struct {
    int32_t x[2], y[2], vx[2], vy[2];
    uint32_t rng, frame;
    int32_t hits;
} rbg_state;

static void rbg_init(rbg_state* g)
{
    memset(g, 0, sizeof(*g));
    g->x[0] = -4000;
    g->x[1] = 4000;
    g->rng = 0x9e3779b9u;
}

static int32_t rbg_axis(const uint8_t* in, int neg_bit, int pos_bit)
{
    int32_t a = 0, k = (int32_t)(in[1] % 8u) + 1;
    if (in[0] & neg_bit) a -= k;
    if (in[0] & pos_bit) a += k;
    return a;
}

static void rbg_bounce(int32_t* p, int32_t* v, int32_t lo, int32_t hi)
{
    if (*p < lo) { *p = lo; *v = -*v / 2; }
    if (*p > hi) { *p = hi; *v = -*v / 2; }
}

/* One frame. diverge_at: nonzero on one side only to plant a difference at that frame (the desync test). */
static void rbg_step(rbg_state* g, const uint8_t* p1, const uint8_t* p2, uint32_t diverge_at)
{
    int i;
    int32_t dx, dy;
    for (i = 0; i < 2; i++) {
        const uint8_t* in = i ? p2 : p1;
        g->vx[i] += rbg_axis(in, 1, 2) * 16 + (int32_t)(in[2] & 7u) - (int32_t)(in[3] & 7u);
        g->vy[i] += rbg_axis(in, 4, 8) * 16 - 3;
        g->vx[i] -= g->vx[i] / 16;
        g->vy[i] -= g->vy[i] / 16;
        g->x[i] += g->vx[i];
        g->y[i] += g->vy[i];
        rbg_bounce(&g->x[i], &g->vx[i], -10000, 10000);
        rbg_bounce(&g->y[i], &g->vy[i], 0, 8000);
    }
    dx = g->x[0] - g->x[1];
    dy = g->y[0] - g->y[1];
    if (dx > -600 && dx < 600 && dy > -600 && dy < 600) {
        int32_t t = g->vx[0];
        g->vx[0] = g->vx[1];
        g->vx[1] = t;
        g->hits++;
    }
    g->rng = (g->rng * 1664525u + 1013904223u) ^ (uint32_t)(g->x[0] ^ g->y[1]);
    if (diverge_at && g->frame == diverge_at) g->rng ^= 1u;
    g->frame++;
}

static uint64_t rbg_hash(const rbg_state* g)
{
    const uint8_t* b = (const uint8_t*)g;
    uint64_t h = 1469598103934665603ull;
    size_t i;
    for (i = 0; i < sizeof(*g); i++) h = (h ^ b[i]) * 1099511628211ull;
    return h;
}

/* The next input of one side: kept, or a new one on about 35% of the frames. */
static void rbg_next_input(uint32_t* seed, uint8_t in[RBG_INPUT])
{
    uint32_t r;
    *seed ^= *seed << 13;
    *seed ^= *seed >> 17;
    *seed ^= *seed << 5;
    r = *seed;
    if (r % 100u < 35u) {
        in[0] = (uint8_t)(r >> 8);
        in[1] = (uint8_t)(r >> 16);
        in[2] = (uint8_t)(r >> 24);
        in[3] = (uint8_t)(r >> 4);
    }
}

#endif
