/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * psnr_peer.c - the code the pair kit and the room kit share; see psnr_peer_internal.h. The socket layer mirrors psnr.c's
 * (its helpers are static, so they are repeated here).
 */
#ifndef _WIN32
#  if !defined(_POSIX_C_SOURCE)
#    define _POSIX_C_SOURCE 200112L   /* clock_gettime, poll, fcntl under -std=c99 */
#  endif
#endif

#include "psnr_peer_internal.h"

#include <string.h>
#include <time.h>

#ifdef _WIN32
   typedef int sa_len_t;
#  define WOULD_BLOCK() (WSAGetLastError() == WSAEWOULDBLOCK)
#  define poll WSAPoll
   typedef WSAPOLLFD pollfd_t;
#  ifndef SIO_UDP_CONNRESET
#    define SIO_UDP_CONNRESET _WSAIOW(IOC_VENDOR, 12)
#  endif
#else
#  include <fcntl.h>
#  include <unistd.h>
#  include <errno.h>
#  include <poll.h>
   typedef socklen_t sa_len_t;
#  define WOULD_BLOCK() (errno == EAGAIN || errno == EWOULDBLOCK)
   typedef struct pollfd pollfd_t;
#endif

/* The server's code symbols (docs/api.md, "Invite-only rooms"). */
#define CODE_SYMBOLS "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

uint64_t psnr_peer_now_ms(void)
{
#ifdef _WIN32
    return GetTickCount64();
#else
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000u + (uint64_t)ts.tv_nsec / 1000000u;
#endif
}

int psnr_peer_open_socket(sock_t* out, uint16_t* port)
{
    struct sockaddr_in sa;
    sa_len_t len = (sa_len_t)sizeof(sa);
    int rcvbuf = 1 << 20;
    sock_t s;
#ifdef _WIN32
    WSADATA wsa;
    u_long on = 1;
    BOOL off = FALSE;
    DWORD ret = 0;
#endif
    *out = BAD_SOCK;
#ifdef _WIN32
    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) return -1;
#endif
    s = socket(AF_INET, SOCK_DGRAM, 0);
    if (s == BAD_SOCK) return -1;
#ifdef _WIN32
    if (ioctlsocket(s, FIONBIO, &on) != 0) { sock_close(s); return -1; }
    WSAIoctl(s, SIO_UDP_CONNRESET, &off, sizeof(off), NULL, 0, &ret, NULL, NULL); /* an ICMP error is not a read error */
#else
    {
        int fl = fcntl(s, F_GETFL, 0);
        if (fl < 0 || fcntl(s, F_SETFL, fl | O_NONBLOCK) < 0) { sock_close(s); return -1; }
    }
#endif
    setsockopt(s, SOL_SOCKET, SO_RCVBUF, (const char*)&rcvbuf, (int)sizeof(rcvbuf)); /* best effort */
    memset(&sa, 0, sizeof(sa));
    sa.sin_family = AF_INET;
    sa.sin_addr.s_addr = htonl(INADDR_ANY);
    sa.sin_port = 0;
    if (bind(s, (struct sockaddr*)&sa, (int)sizeof(sa)) != 0 || getsockname(s, (struct sockaddr*)&sa, &len) != 0) {
        sock_close(s);
        return -1;
    }
    *port = ntohs(sa.sin_port);
    *out = s;
    return 0;
}

int psnr_peer_sendto(sock_t s, const uint8_t ip[4], uint16_t port, const uint8_t* buf, size_t n)
{
    struct sockaddr_in sa;
    int k;
    if (s == BAD_SOCK) return -1;
    memset(&sa, 0, sizeof(sa));
    sa.sin_family = AF_INET;
    memcpy(&sa.sin_addr, ip, 4);
    sa.sin_port = htons(port);
    k = (int)sendto(s, (const char*)buf, (int)n, 0, (struct sockaddr*)&sa, (int)sizeof(sa));
    if (k >= 0) return 1;
    return WOULD_BLOCK() ? 0 : -1;
}

int psnr_peer_recvfrom(sock_t s, uint8_t* buf, size_t cap, uint8_t ip[4], uint16_t* port, int wait_ms)
{
    int tries;
    if (s == BAD_SOCK) return -1;
    for (tries = 0; tries < 2; tries++) {
        struct sockaddr_in sa;
        sa_len_t sl = (sa_len_t)sizeof(sa);
        int n = (int)recvfrom(s, (char*)buf, (int)cap, 0, (struct sockaddr*)&sa, &sl);
        if (n >= 0) {
            memcpy(ip, &sa.sin_addr, 4);
            *port = ntohs(sa.sin_port);
            return n;
        }
        if (tries > 0 || wait_ms <= 0 || !WOULD_BLOCK()) return -1;
        {
            pollfd_t pf;
            pf.fd = s; pf.events = POLLIN; pf.revents = 0;
            poll(&pf, 1, wait_ms);
        }
    }
    return -1;
}

int psnr_peer_send_relay(psnr_client* c, sock_t s, const uint8_t server_ip[4], uint16_t server_port, uint32_t to_user,
                         const uint8_t* buf, size_t n, uint8_t* wrap, size_t wrap_cap)
{
    size_t w;
    if (!c || !to_user) return -1;
    w = psnr_relay_wrap(c, to_user, buf, n, wrap, wrap_cap);
    if (!w) return -1;
    return psnr_peer_sendto(s, server_ip, server_port, wrap, w);
}

void psnr_peer_hello_build(uint8_t h[PSNR_PEER_HELLO_LEN], unsigned flags, const uint8_t key[PSNR_PEER_KEY_LEN], const char* name)
{
    size_t i;
    h[0] = PSNR_PEER_TAG_HELLO; h[1] = 'P'; h[2] = 'K'; h[3] = PSNR_PEER_VERSION;
    h[4] = (uint8_t)flags;
    memcpy(h + 5, key, PSNR_PEER_KEY_LEN);
    memset(h + 5 + PSNR_PEER_KEY_LEN, 0, PSNR_ONLINE_ID_MAX);
    for (i = 0; i < PSNR_ONLINE_ID_MAX && name[i]; i++) h[5 + PSNR_PEER_KEY_LEN + i] = (uint8_t)name[i];
}

int psnr_peer_hello_parse(const uint8_t* pkt, size_t len, psnr_peer_hello* out)
{
    size_t i;
    if (len != PSNR_PEER_HELLO_LEN || pkt[1] != 'P' || pkt[2] != 'K') return 0;
    out->version = pkt[3];
    out->flags = pkt[4];
    out->key = pkt + 5;
    memset(out->name, 0, sizeof out->name);   /* the callers copy the whole array: no stack bytes after the NUL */
    for (i = 0; i < PSNR_ONLINE_ID_MAX; i++) {
        uint8_t ch = pkt[5 + PSNR_PEER_KEY_LEN + i];
        if (ch == 0) break;
        out->name[i] = (ch >= 0x20 && ch < 0x7F) ? (char)ch : '?';
    }
    out->name[i] = 0;
    return 1;
}

void psnr_peer_ping_build(uint8_t out[PSNR_PEER_PING_LEN], uint32_t id)
{
    out[0] = PSNR_PEER_TAG_PING;
    psnr_put32(out + 1, id);
}

void psnr_peer_pong_from_ping(uint8_t out[PSNR_PEER_PING_LEN], const uint8_t* ping)
{
    memcpy(out, ping, PSNR_PEER_PING_LEN);
    out[0] = PSNR_PEER_TAG_PONG;
}

int psnr_peer_code_normalise(const char* text, size_t len, char out[PSNR_PEER_CODE_LEN + 1])
{
    char tmp[PSNR_PEER_CODE_LEN + 1];
    size_t i;
    if (len != PSNR_PEER_CODE_LEN) return 0;
    for (i = 0; i < len; i++) {
        char ch = text[i];
        if (ch >= 'a' && ch <= 'z') ch = (char)(ch - 'a' + 'A');
        if (ch == 'O') ch = '0';
        else if (ch == 'I' || ch == 'L') ch = '1';
        if (ch == 0 || strchr(CODE_SYMBOLS, ch) == NULL) return 0;
        tmp[i] = ch;
    }
    tmp[len] = 0;
    memcpy(out, tmp, sizeof(tmp));
    return 1;
}

int psnr_peer_host_alone(const psnr_room_joined* joined, uint32_t user)
{
    psnr_cursor members = joined->members;
    psnr_member me;
    return joined->room_id && joined->room_id <= PSNR_ROOM_MAX && joined->my_member == joined->owner &&
        members.count == 1 && psnr_member_next(&members, &me) &&
        me.user_id == user && me.member_id == joined->my_member && me.owner;
}

int psnr_peer_confirm_invite(const psnr_msg* m, char code[PSNR_PEER_CODE_LEN + 1])
{
    psnr_room_access access;
    if (!psnr_room_access_parse(m, &access) || access.mode != 1 ||
        strspn(access.code, CODE_SYMBOLS) != PSNR_PEER_CODE_LEN) return 0;
    memcpy(code, access.code, PSNR_PEER_CODE_LEN + 1);
    return 1;
}

int psnr_peer_parse_room(const char* text, uint64_t* room, char code[PSNR_PEER_CODE_LEN + 1])
{
    uint64_t id = 0;
    char norm[PSNR_PEER_CODE_LEN + 1];
    size_t i, len;
    int digits, id_ok;
    if (room) *room = 0;
    if (code) code[0] = 0;
    if (!text || !text[0]) return PSNR_PEER_ROOM_INVALID;
    len = strlen(text);
    for (i = 0, digits = 1; i < len; i++) if (text[i] < '0' || text[i] > '9') { digits = 0; break; }
    id_ok = digits && psnr_room_parse64(text, &id) == 1 && id >= 1 && id <= PSNR_ROOM_MAX;
    if (psnr_peer_code_normalise(text, len, norm)) {
        if (code) memcpy(code, norm, sizeof(norm));
        if (room && id_ok) *room = id;   /* 8 digits: a room ID as well */
        return PSNR_PEER_ROOM_CODE;
    }
    if (id_ok) {
        if (room) *room = id;
        return PSNR_PEER_ROOM_ID;
    }
    return PSNR_PEER_ROOM_INVALID;
}

size_t psnr_peer_room_text(const char* code, uint64_t room, char* buf, size_t size)
{
    char tmp[17];
    size_t n = 0, i;
    if (!buf || size == 0) return 0;
    if (code && code[0]) {
        if (size < PSNR_PEER_CODE_LEN + 1) return 0;
        memcpy(buf, code, PSNR_PEER_CODE_LEN + 1);
        return PSNR_PEER_CODE_LEN;
    }
    if (room == 0) { buf[0] = 0; return 0; }
    do { tmp[n++] = (char)('0' + (int)(room % 10u)); room /= 10u; } while (room && n < sizeof(tmp) - 1);
    if (n + 1 > size) return 0;
    for (i = 0; i < n; i++) buf[i] = tmp[n - 1 - i];
    buf[n] = 0;
    return n;
}
