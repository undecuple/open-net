/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * test_path_shim.h - a test-side drop shim for the direct path between kit players, shared by test_pair_paths.c and
 * test_room_paths.c (server/client_kit_paths_test.go). The kits' own code is unchanged: the test program is linked with
 * -Wl,--wrap=sendto -Wl,--wrap=recvfrom (GNU ld or lld), so every sendto and recvfrom in it comes through here first.
 *
 * Each player runs on its own thread and names itself once with shim_player(index). The test then cuts that player's direct
 * datagrams per direction with shim_set(index, out, in): out drops what it sends to another player, in drops what it
 * receives from one. Datagrams to or from the server's UDP port (probes, the relay) always pass, so only the direct path
 * between players is cut, as when a router drops a mapping. A dropped send reports success, as a lost datagram does.
 * shim_drop_kit(index, tag, n) instead loses only the next n direct kit datagrams of 5 bytes with that tag byte the player
 * sends: its pings (0xC2) or its pongs (0xC3).
 * Include it in one file of a program. Linux only (the CI runner that runs the C client).
 */
#ifndef TEST_PATH_SHIM_H
#define TEST_PATH_SHIM_H

#include <errno.h>
#include <netinet/in.h>
#include <stdint.h>
#include <sys/socket.h>
#include <sys/types.h>

#define SHIM_PLAYERS 16   /* players a test may name: the room kit's PSNR_ROOMKIT_MAX_MEMBERS */

ssize_t __real_sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen);
ssize_t __real_recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen);
ssize_t __wrap_sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen);
ssize_t __wrap_recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen);

static int shim_server_port;                       /* set once by main before any player starts */
static __thread int shim_me = -1;                  /* this thread's player, -1 for none (main, a third client) */
static int shim_out[SHIM_PLAYERS], shim_in[SHIM_PLAYERS];
static long shim_dropped_out[SHIM_PLAYERS], shim_dropped_in[SHIM_PLAYERS];
static int shim_kit_tag[SHIM_PLAYERS], shim_kit_left[SHIM_PLAYERS];

static void shim_player(int i) { shim_me = i; }

static void shim_set(int i, int out, int in)
{
    __atomic_store_n(&shim_out[i], out, __ATOMIC_SEQ_CST);
    __atomic_store_n(&shim_in[i], in, __ATOMIC_SEQ_CST);
}

/* Set before player i starts sending; shim_clear ends it. */
static void shim_drop_kit(int i, int tag, int n)
{
    __atomic_store_n(&shim_kit_tag[i], tag, __ATOMIC_SEQ_CST);
    __atomic_store_n(&shim_kit_left[i], n, __ATOMIC_SEQ_CST);
}

static void shim_clear(void)
{
    int i;
    for (i = 0; i < SHIM_PLAYERS; i++) { shim_set(i, 0, 0); shim_drop_kit(i, 0, 0); }
}

static long shim_dropped(int i)
{
    return __atomic_load_n(&shim_dropped_out[i], __ATOMIC_SEQ_CST) + __atomic_load_n(&shim_dropped_in[i], __ATOMIC_SEQ_CST);
}

/* 1 for another player's endpoint: IPv4 and not the server's port (every player and the server are on loopback). */
static int shim_direct(const struct sockaddr* sa)
{
    const struct sockaddr_in* in = (const struct sockaddr_in*)(const void*)sa;
    if (!sa || sa->sa_family != AF_INET) return 0;
    return ntohs(in->sin_port) != (uint16_t)shim_server_port;
}

ssize_t __wrap_sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen)
{
    int me = shim_me;
    if (me >= 0 && __atomic_load_n(&shim_out[me], __ATOMIC_SEQ_CST) && shim_direct(to)) {
        __atomic_add_fetch(&shim_dropped_out[me], 1, __ATOMIC_SEQ_CST);
        return (ssize_t)n;   /* lost on the way */
    }
    if (me >= 0 && n == 5 && ((const unsigned char*)buf)[0] == __atomic_load_n(&shim_kit_tag[me], __ATOMIC_SEQ_CST) &&
        __atomic_load_n(&shim_kit_left[me], __ATOMIC_SEQ_CST) > 0 && shim_direct(to)) {
        __atomic_sub_fetch(&shim_kit_left[me], 1, __ATOMIC_SEQ_CST);   /* only this player's thread sends as it */
        __atomic_add_fetch(&shim_dropped_out[me], 1, __ATOMIC_SEQ_CST);
        return (ssize_t)n;
    }
    return __real_sendto(s, buf, n, flags, to, tolen);
}

ssize_t __wrap_recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen)
{
    for (;;) {
        socklen_t keep = fromlen ? *fromlen : 0;
        ssize_t r = __real_recvfrom(s, buf, cap, flags, from, fromlen);
        int me = shim_me;
        if (r < 0 || me < 0 || !__atomic_load_n(&shim_in[me], __ATOMIC_SEQ_CST) || !shim_direct(from)) return r;
        __atomic_add_fetch(&shim_dropped_in[me], 1, __ATOMIC_SEQ_CST);
        if (fromlen) *fromlen = keep;
        /* read on: the kits' sockets are non-blocking, so an empty queue ends this with EAGAIN */
    }
}

#endif /* TEST_PATH_SHIM_H */
