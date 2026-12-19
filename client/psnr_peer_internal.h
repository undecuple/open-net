/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * psnr_peer_internal.h - what the pair kit (psnr_pair.c) and the room kit (psnr_room.c) share: the UDP socket layer, the
 * kit framing (tags, hello, ping), the relay send and the room text/code parsing. Internal: not installed, not a public API,
 * and free to change. Include it after defining _POSIX_C_SOURCE (POSIX) before any system header, as the two kits do.
 */
#ifndef PSNR_PEER_INTERNAL_H
#define PSNR_PEER_INTERNAL_H

#include "psnr.h"

#include <stddef.h>
#include <stdint.h>

#ifdef _WIN32
#  if !defined(_WIN32_WINNT) || _WIN32_WINNT < 0x0600
#    undef _WIN32_WINNT
#    define _WIN32_WINNT 0x0600   /* WSAPoll, GetTickCount64 */
#  endif
#  ifndef WIN32_LEAN_AND_MEAN
#    define WIN32_LEAN_AND_MEAN
#  endif
#  include <winsock2.h>
#  include <ws2tcpip.h>
#  ifdef _MSC_VER
#    pragma comment(lib, "ws2_32.lib")
#  endif
   typedef SOCKET sock_t;
#  define BAD_SOCK INVALID_SOCKET
#  define sock_close closesocket
#else
#  include <sys/types.h>
#  include <sys/socket.h>
#  include <netinet/in.h>
#  include <unistd.h>
   typedef int sock_t;
#  define BAD_SOCK (-1)
#  define sock_close close
#endif

#ifdef __cplusplus
extern "C" {
#endif

/* Milliseconds from t to now, 0 if t is later. A stamp can be later than a caller's earlier now_ms(): pump() handles
 * replies and pushes after advance() read the clock, and those set t_punch and t_phase with a fresh now_ms(). Plain
 * unsigned now - t then wrapped to a huge value, so the punch window, the relay fallback and the phase wait looked
 * long over at once (direct-only failed with PSNR_PAIR_E_PUNCH, the host with PSNR_PAIR_E_SERVER before its room).
 * Shared by the pair kit and the room kit, which have the same timers. */
static inline uint64_t since(uint64_t now, uint64_t t)
{
    return now > t ? now - t : 0;
}


/* Framing: every datagram on a kit channel starts with one of these tag bytes (none is 'P'). */
#define PSNR_PEER_TAG_HELLO 0xC1
#define PSNR_PEER_TAG_PING  0xC2
#define PSNR_PEER_TAG_PONG  0xC3
#define PSNR_PEER_TAG_DATA  0xC4

#define PSNR_PEER_VERSION 1
#define PSNR_PEER_KEY_LEN 32
#define PSNR_PEER_HELLO_LEN (5 + PSNR_PEER_KEY_LEN + PSNR_ONLINE_ID_MAX) /* tag, "PK", version, flags, key, name */
#define PSNR_PEER_HF_HOST   1u   /* the sender is the host (pair kit; the room kit leaves it 0) */
#define PSNR_PEER_HF_ACK    2u   /* the sender has seen the receiver's hello */
#define PSNR_PEER_HF_READY  4u   /* the sender's link is READY */
#define PSNR_PEER_HF_REJECT 8u   /* the sender found the keys different */
#define PSNR_PEER_PING_LEN  5    /* tag, id u32 */
#define PSNR_PEER_CODE_LEN  8

enum { PSNR_PEER_ROOM_INVALID = 0, PSNR_PEER_ROOM_ID = 1, PSNR_PEER_ROOM_CODE = 2 };

/** A decoded hello; key points into the packet. */
typedef struct {
    unsigned version, flags;
    const uint8_t* key;                      /* PSNR_PEER_KEY_LEN bytes */
    char name[PSNR_ONLINE_ID_MAX + 1];       /* printable bytes only, '?' for the rest */
} psnr_peer_hello;

/** Monotonic milliseconds. */
uint64_t psnr_peer_now_ms(void);

/** Opens a non-blocking UDP socket bound to an ephemeral port on all IPv4 interfaces (WSAStartup on Windows).
 *  0 and *s, *port set; -1 and *s = BAD_SOCK. */
int psnr_peer_open_socket(sock_t* s, uint16_t* port);

/** 1 sent, 0 would block, -1 error. */
int psnr_peer_sendto(sock_t s, const uint8_t ip[4], uint16_t port, const uint8_t* buf, size_t n);

/** Receives one datagram; if none is waiting, waits up to wait_ms (0 or less: not at all). Returns its length (may be 0),
 *  or -1 when nothing arrived. */
int psnr_peer_recvfrom(sock_t s, uint8_t* buf, size_t cap, uint8_t ip[4], uint16_t* port, int wait_ms);

/** Wraps buf for to_user (psnr_relay_wrap into wrap) and sends it to the server. 1, 0 would block, -1 error. */
int psnr_peer_send_relay(psnr_client* c, sock_t s, const uint8_t server_ip[4], uint16_t server_port, uint32_t to_user,
                         const uint8_t* buf, size_t n, uint8_t* wrap, size_t wrap_cap);

void psnr_peer_hello_build(uint8_t out[PSNR_PEER_HELLO_LEN], unsigned flags, const uint8_t key[PSNR_PEER_KEY_LEN], const char* name);
/** 1 if pkt is shaped like a hello (tag aside: the caller dispatched on it); 0 otherwise. Version and key are the caller's to check. */
int psnr_peer_hello_parse(const uint8_t* pkt, size_t len, psnr_peer_hello* out);

void psnr_peer_ping_build(uint8_t out[PSNR_PEER_PING_LEN], uint32_t id);
void psnr_peer_pong_from_ping(uint8_t out[PSNR_PEER_PING_LEN], const uint8_t* ping);

/** Exactly 8 code symbols, any case, O as 0, I and L as 1, into out (upper case, NUL). 1 if text[0..len) is one. */
int psnr_peer_code_normalise(const char* text, size_t len, char out[PSNR_PEER_CODE_LEN + 1]);
/** Confirm the creator is the only member in the new room before requesting a code. */
int psnr_peer_host_alone(const psnr_room_joined* joined, uint32_t user);
/** Accept only a successful invite-only ROOM_ACCESS with all eight code symbols. */
int psnr_peer_confirm_invite(const psnr_msg* m, char code[PSNR_PEER_CODE_LEN + 1]);
/** psnr_pair_parse_room's contract; returns PSNR_PEER_ROOM_*. */
int psnr_peer_parse_room(const char* text, uint64_t* room, char code[PSNR_PEER_CODE_LEN + 1]);
/** What the host shows: the code, else the room ID in decimal; psnr_pair_room_text's contract. */
size_t psnr_peer_room_text(const char* code, uint64_t room, char* buf, size_t size);

#ifdef __cplusplus
}
#endif

#endif /* PSNR_PEER_INTERNAL_H */
