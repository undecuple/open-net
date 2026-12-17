/* test_pair_core.c - the pair kit's elapsed-time helper, with no network. It includes psnr_pair.c to reach the static
 * since(), and links psnr.c. A stamp later than the caller's clock read must count as no time passed, never as a wrapped
 * huge value: that wrap made healthy direct-only pairs fail at once and hosts fail before their room code. */
#include "psnr_pair.c"

#include <stdio.h>
#include <stdlib.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

int main(void)
{
    CHECK(since(1000, 400) == 600);
    CHECK(since(1000, 1000) == 0);
    CHECK(since(1000, 1001) == 0);                       /* a stamp 1 ms after the read: no time passed, not 2^64-1 */
    CHECK(since(1000, 1001) < (uint64_t)DEFAULT_FALLBACK_MS);
    CHECK(since(1000, 1001) < (uint64_t)PHASE_WAIT_MS);
    CHECK(since(0, UINT64_MAX) == 0);
    CHECK(since(UINT64_MAX, 0) == UINT64_MAX);
    printf("native pair core passed\n");
    return 0;
}
