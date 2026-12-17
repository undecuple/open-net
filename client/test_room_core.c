/* test_room_core.c - the room kit's elapsed-time helper (shared with the pair kit), with no network. It includes
 * psnr_room.c to reach the static since(), and links psnr.c and psnr_peer.c. A stamp later than the caller's clock read
 * must count as no time passed, never as a wrapped huge value: that wrap made healthy direct-only links fail at once. */
#include "psnr_room.c"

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
    printf("native room core passed\n");
    return 0;
}
