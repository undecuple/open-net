/* fuzz_common.h - the mutation engine shared by the fuzz_*.c harnesses. Not part of the library and not installed.
 *
 * There is no libFuzzer or AFL here, so each harness is a plain program: it builds valid seeds by hand, mutates them with a
 * seeded generator (bit flips, byte and word replacement, insertion, deletion, truncation, splicing, repeats, boundary
 * values) and feeds the results to the code under test, built with -fsanitize=address,undefined. The same seed gives the same
 * run, so a failure is replayed with "fuzz_x N SEED". Usage of every harness: fuzz_x [iterations [seed]]. */
#ifndef PSNR_FUZZ_COMMON_H
#define PSNR_FUZZ_COMMON_H

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static uint64_t fz_state = 88172645463325252ull;

static uint64_t fz_next(void)
{
    uint64_t x = fz_state;
    x ^= x >> 12; x ^= x << 25; x ^= x >> 27;
    fz_state = x;
    return x * 2685821657736338717ull;
}

static uint32_t fz_below(uint32_t n) { return n ? (uint32_t)(fz_next() % n) : 0; }

#define FZ_FAIL(...) do { fprintf(stderr, "%s:%d: ", __FILE__, __LINE__); fprintf(stderr, __VA_ARGS__); fputc('\n', stderr); abort(); } while (0)
#define FZ_CHECK(cond) do { if (!(cond)) FZ_FAIL("check failed: %s", #cond); } while (0)

/* a growable byte buffer for building seeds */
typedef struct { uint8_t* p; size_t n, cap; } fz_buf;

static void fz_put(fz_buf* b, const void* d, size_t n)
{
    if (b->n + n > b->cap) {
        b->cap = (b->n + n) * 2 + 64;
        b->p = (uint8_t*)realloc(b->p, b->cap);
        if (!b->p) abort();
    }
    if (n) memcpy(b->p + b->n, d, n);
    b->n += n;
}
static void fz_u8(fz_buf* b, unsigned v) { uint8_t x = (uint8_t)v; fz_put(b, &x, 1); }
static void fz_u16(fz_buf* b, unsigned v) { fz_u8(b, v >> 8); fz_u8(b, v); }
static void fz_u32(fz_buf* b, uint32_t v) { fz_u16(b, v >> 16); fz_u16(b, v & 0xFFFF); }
static void fz_u64(fz_buf* b, uint64_t v) { fz_u32(b, (uint32_t)(v >> 32)); fz_u32(b, (uint32_t)v); }
static void fz_blob(fz_buf* b, const void* d, size_t n) { fz_u16(b, (unsigned)n); fz_put(b, d, n); }
static void fz_name(fz_buf* b, const char* s, size_t width)
{
    size_t i;
    for (i = 0; i < width; i++) fz_u8(b, i < strlen(s) ? (unsigned char)s[i] : 0);
}
static void fz_free(fz_buf* b) { free(b->p); b->p = NULL; b->n = b->cap = 0; }

static const uint32_t fz_interesting[] = { 0, 1, 2, 3, 4, 7, 8, 15, 16, 17, 28, 29, 30, 31, 36, 0x7F, 0x80, 0xFF, 0x100, 0x7FFF, 0x8000,
                                           0xFFFF, 0x10000, 0x7FFFFFFF, 0x80000000u, 0xFFFFFFFFu };

/* Mutates b in place (a few operations at random), keeping it at most max bytes. */
static void fz_mutate(fz_buf* b, size_t max)
{
    int rounds = 1 + (int)fz_below(4);
    while (rounds--) {
        size_t pos = b->n ? fz_below((uint32_t)b->n) : 0;
        switch (fz_below(10)) {
        case 0: if (b->n) b->p[pos] ^= (uint8_t)(1u << fz_below(8)); break;                       /* flip a bit */
        case 1: if (b->n) b->p[pos] = (uint8_t)fz_next(); break;                                  /* a random byte */
        case 2: if (b->n) b->p[pos] = (uint8_t)fz_interesting[fz_below(sizeof fz_interesting / sizeof *fz_interesting)]; break;
        case 3:                                                                                    /* a 16 or 32 bit boundary value */
            if (b->n >= 4 && pos + 4 <= b->n) {
                uint32_t v = fz_interesting[fz_below(sizeof fz_interesting / sizeof *fz_interesting)];
                if (fz_below(2)) { b->p[pos] = (uint8_t)(v >> 8); b->p[pos + 1] = (uint8_t)v; }
                else { b->p[pos] = (uint8_t)(v >> 24); b->p[pos + 1] = (uint8_t)(v >> 16); b->p[pos + 2] = (uint8_t)(v >> 8); b->p[pos + 3] = (uint8_t)v; }
            }
            break;
        case 4: {                                                                                  /* insert bytes */
            size_t k = 1 + fz_below(8), i;
            if (b->n + k <= max) {
                fz_buf t = { 0, 0, 0 };
                fz_put(&t, b->p, pos);
                for (i = 0; i < k; i++) fz_u8(&t, (unsigned)fz_next());
                fz_put(&t, b->p + pos, b->n - pos);
                free(b->p); *b = t;
            }
            break;
        }
        case 5: {                                                                                  /* delete bytes */
            size_t k = 1 + fz_below(8);
            if (pos + k > b->n) k = b->n - pos;
            if (k) { memmove(b->p + pos, b->p + pos + k, b->n - pos - k); b->n -= k; }
            break;
        }
        case 6: if (b->n) b->n = pos; break;                                                       /* truncate */
        case 7: {                                                                                  /* repeat a piece */
            size_t k = 1 + fz_below(16);
            if (pos + k <= b->n && b->n + k <= max) {
                fz_buf t = { 0, 0, 0 };
                fz_put(&t, b->p, pos + k);
                fz_put(&t, b->p + pos, k);
                fz_put(&t, b->p + pos + k, b->n - pos - k);
                free(b->p); *b = t;
            }
            break;
        }
        case 8: if (b->n >= 2) { size_t j = fz_below((uint32_t)b->n); uint8_t t = b->p[pos]; b->p[pos] = b->p[j]; b->p[j] = t; } break;
        default: if (b->n) b->p[pos] = (uint8_t)(b->p[pos] + (fz_below(2) ? 1 : -1)); break;      /* off by one */
        }
    }
    if (b->n > max) b->n = max;
}

/* A copy of src that is mutated with probability 7 in 8 and, 1 in 16, replaced by random bytes. */
static fz_buf fz_variant(const fz_buf* src, size_t max)
{
    fz_buf v = { 0, 0, 0 };
    if (fz_below(16) == 0) {
        size_t n = fz_below(80), i;
        for (i = 0; i < n; i++) fz_u8(&v, (unsigned)fz_next());
        return v;
    }
    fz_put(&v, src->p, src->n);
    if (fz_below(8)) fz_mutate(&v, max);
    return v;
}

static void fz_args(int argc, char** argv, long* iterations, const char* what)
{
    long seed = 1;
    *iterations = 20000;
    if (argc > 1) *iterations = atol(argv[1]);
    if (argc > 2) seed = atol(argv[2]);
    if (*iterations < 1) *iterations = 1;
    fz_state ^= (uint64_t)seed * 0x9E3779B97F4A7C15ull;
    fz_next(); fz_next();
    fprintf(stderr, "%s: %ld iterations, seed %ld\n", what, *iterations, seed);
}

#endif
