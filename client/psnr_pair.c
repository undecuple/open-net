/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * psnr_pair.c - see psnr_pair.h. One UDP socket and one psnr_client, driven by the caller. The socket layer mirrors
 * psnr.c's (its helpers are static, so they are repeated here).
 *
 * Flow: bind the socket, connect (its port is the P2P port), probe the server until it answers, create or join the room,
 * learn the peer, then exchange kit hellos on every allowed path until both sides have seen each other's.
 * A hello says: host flag, "I have seen yours" (ACK), "I am ready" (READY), "refused" (REJECT), the compat key and the name.
 * A side is READY when it has the peer's hello and the peer has shown it has ours (ACK or READY, or any later kit datagram).
 */
#ifndef _WIN32
#  if !defined(_POSIX_C_SOURCE)
#    define _POSIX_C_SOURCE 200112L   /* clock_gettime, poll, fcntl under -std=c99 */
#  endif
#endif

#include "psnr_pair.h"

#include <stdlib.h>
#include <string.h>
#include <time.h>

#ifdef _WIN32
#  if !defined(_WIN32_WINNT) || _WIN32_WINNT < 0x0600
#    undef _WIN32_WINNT
#    define _WIN32_WINNT 0x0600   /* WSAPoll, GetTickCount64 */
#  endif
#  define WIN32_LEAN_AND_MEAN
#  include <winsock2.h>
#  include <ws2tcpip.h>
#  ifdef _MSC_VER
#    pragma comment(lib, "ws2_32.lib")
#  endif
   typedef SOCKET sock_t;
   typedef int sa_len_t;
#  define BAD_SOCK INVALID_SOCKET
#  define sock_close closesocket
#  define WOULD_BLOCK() (WSAGetLastError() == WSAEWOULDBLOCK)
#  define poll WSAPoll
   typedef WSAPOLLFD pollfd_t;
#  ifndef SIO_UDP_CONNRESET
#    define SIO_UDP_CONNRESET _WSAIOW(IOC_VENDOR, 12)
#  endif
#else
#  include <sys/types.h>
#  include <sys/socket.h>
#  include <netinet/in.h>
#  include <fcntl.h>
#  include <unistd.h>
#  include <errno.h>
#  include <poll.h>
   typedef int sock_t;
   typedef socklen_t sa_len_t;
#  define BAD_SOCK (-1)
#  define sock_close close
#  define WOULD_BLOCK() (errno == EAGAIN || errno == EWOULDBLOCK)
   typedef struct pollfd pollfd_t;
#endif

#define TAG_HELLO 0xC1
#define TAG_PING  0xC2
#define TAG_PONG  0xC3
#define TAG_DATA  0xC4

#define PAIR_VERSION 1
#define HELLO_LEN (5 + PSNR_PAIR_KEY_LEN + PSNR_ONLINE_ID_MAX) /* tag, "PK", version, flags, key, name */
#define HF_HOST   1u   /* the sender is the host */
#define HF_ACK    2u   /* the sender has seen the receiver's hello */
#define HF_READY  4u   /* the sender is READY */
#define HF_REJECT 8u   /* the sender found the keys different */

#define BUF_SIZE 65536
#define HELLO_EVERY_MS 250
#define HELLO_REPLY_MIN_MS 20
#define PING_EVERY_MS 1000
#define PROBE_EVERY_MS 15000   /* keeps the server's UDP mapping alive (psnr.h) */
#define PROBE_RETRY_MS 250
#define PHASE_WAIT_MS 5000     /* the probe's answer, the room request's reply */
#define PUMP_EVERY_MS 10
#define DEFAULT_FALLBACK_MS 6000
#define DEFAULT_CONNECT_MS 10000
#define DEFAULT_HOST_TIMEOUT_MS 120000
#define DEFAULT_GUEST_TIMEOUT_MS 30000
#define DEFAULT_TITLE "PAIR00000_00"

/* PH_ACCESS: the host's room exists and SET_ROOM_ACCESS is out. */
enum { PH_CONNECT, PH_PROBE, PH_ROOM, PH_ACCESS, PH_PEER };

/* The server's code symbols (docs/api.md, "Invite-only rooms"). */
#define CODE_SYMBOLS "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

struct psnr_pair {
    psnr_pair_config cfg;
    int state, error, phase;
    int host;
    psnr_client* c;
    sock_t s;
    uint16_t local_port;
    uint32_t user;
    int relay_avail;
    int server_lost;
    uint8_t server_ip[4];
    uint16_t server_port;
    uint64_t room;
    char code[PSNR_PAIR_CODE_LEN + 1];   /* the invite code, "" for none; only psnr_pair_code and room_text give it out */
    int id_tried;                        /* guest: the room ID was tried after the code missed */
    uint32_t room_req;
    int probed;
    int peer_known, peer_learned;
    uint32_t peer_user;
    uint16_t peer_member;
    uint8_t peer_ip[4];
    uint16_t peer_port;
    char peer_name[PSNR_ONLINE_ID_MAX + 1];
    int got_hello, peer_acked, direct_seen;
    int path;
    int rtt;
    uint32_t ping_id;
    uint64_t ping_t;
    uint64_t t_start, t_phase, t_punch;
    uint64_t next_probe, next_hello, next_ping, last_hello, last_pump;
    uint8_t punch[PSNR_UDP_PUNCH_LEN];
    size_t pend_off, pend_len;   /* a game datagram waiting in rx for psnr_pair_recv */
    uint8_t rx[BUF_SIZE];
    uint8_t tx[BUF_SIZE];
    uint8_t wrap[BUF_SIZE];
};

static uint64_t now_ms(void)
{
#ifdef _WIN32
    return GetTickCount64();
#else
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000u + (uint64_t)ts.tv_nsec / 1000000u;
#endif
}

const char* psnr_pair_error_text(int error)
{
    switch (error) {
    case PSNR_PAIR_E_NONE:         return "no error";
    case PSNR_PAIR_E_ARG:          return "the pair's settings are not usable (name, server or room)";
    case PSNR_PAIR_E_SERVER:       return "the re-psn server is unreachable, did not answer, or the connection was lost";
    case PSNR_PAIR_E_ROOM:         return "the room was not found";
    case PSNR_PAIR_E_ROOM_FULL:    return "the room is full";
    case PSNR_PAIR_E_INCOMPATIBLE: return "the other player runs a different build or settings";
    case PSNR_PAIR_E_TIMEOUT:      return "the other player did not answer in time";
    case PSNR_PAIR_E_PUNCH:        return "no direct connection to the other player could be made";
    case PSNR_PAIR_E_NO_RELAY:     return "the re-psn server offers no relay";
    case PSNR_PAIR_E_PEER_LEFT:    return "the other player left the room";
    case PSNR_PAIR_E_REFUSED:      return "the re-psn server refused the request";
    case PSNR_PAIR_E_NAME_TAKEN:   return "another player on the server has this name";
    case PSNR_PAIR_E_SYSTEM:       return "no socket or out of memory";
    default:                       return "unknown pair error";
    }
}

/* ---- config ---------------------------------------------------------------------------------------------------- */

void psnr_pair_config_init(psnr_pair_config* cfg)
{
    if (!cfg) return;
    memset(cfg, 0, sizeof(*cfg));
    cfg->port = PSNR_DEFAULT_PORT;
    cfg->role = PSNR_PAIR_HOST;
    cfg->relay = PSNR_PAIR_RELAY_FALLBACK;
    cfg->fallback_ms = DEFAULT_FALLBACK_MS;
}

int psnr_pair_config_from_env(psnr_pair_config* cfg)
{
    const char* mode;
    const char* room_text;
    int server, title;
    if (!cfg) return -1;
    psnr_pair_config_init(cfg);
    server = psnr_env_server(cfg->host, sizeof(cfg->host), &cfg->port);
    if (server < 0) return -1;
    title = psnr_env_title(cfg->title);
    if (title < 0) return -1;
    room_text = getenv("PSNR_ROOM");
    if (room_text && *room_text) {
        if (psnr_pair_parse_room(room_text, &cfg->room, cfg->code) == PSNR_PAIR_ROOM_INVALID) return -1;
        cfg->role = PSNR_PAIR_GUEST;
    }
    mode = getenv("PSNR_PAIR_RELAY");
    if (mode && *mode) {
        if (strcmp(mode, "only") == 0) cfg->relay = PSNR_PAIR_RELAY_ONLY;
        else if (strcmp(mode, "direct") == 0) cfg->relay = PSNR_PAIR_DIRECT_ONLY;
        else if (strcmp(mode, "fallback") == 0) cfg->relay = PSNR_PAIR_RELAY_FALLBACK;
        else return -1;
    }
    return server == 1 ? 1 : 0;
}

/* Exactly 8 code symbols, any case, O as 0, I and L as 1, into out (upper case, NUL). 1 if text[0..len) is one. */
static int code_normalise(const char* text, size_t len, char out[PSNR_PAIR_CODE_LEN + 1])
{
    char tmp[PSNR_PAIR_CODE_LEN + 1];
    size_t i;
    if (len != PSNR_PAIR_CODE_LEN) return 0;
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

int psnr_pair_parse_room(const char* text, uint64_t* room, char code[PSNR_PAIR_CODE_LEN + 1])
{
    uint64_t id = 0;
    char norm[PSNR_PAIR_CODE_LEN + 1];
    size_t i, len;
    int digits, id_ok;
    if (room) *room = 0;
    if (code) code[0] = 0;
    if (!text || !text[0]) return PSNR_PAIR_ROOM_INVALID;
    len = strlen(text);
    for (i = 0, digits = 1; i < len; i++) if (text[i] < '0' || text[i] > '9') { digits = 0; break; }
    id_ok = digits && psnr_room_parse64(text, &id) == 1 && id >= 1 && id <= PSNR_ROOM_MAX;
    if (code_normalise(text, len, norm)) {
        if (code) memcpy(code, norm, sizeof(norm));
        if (room && id_ok) *room = id;   /* 8 digits: a room ID as well; see the header */
        return PSNR_PAIR_ROOM_CODE;
    }
    if (id_ok) {
        if (room) *room = id;
        return PSNR_PAIR_ROOM_ID;
    }
    return PSNR_PAIR_ROOM_INVALID;
}

const char* psnr_pair_code(const psnr_pair* p)
{
    return p ? p->code : "";
}

size_t psnr_pair_room_text(const psnr_pair* p, char* buf, size_t size)
{
    char tmp[PSNR_PAIR_ROOM_TEXT_MAX];
    uint64_t room;
    size_t n = 0, i;
    if (!buf || size == 0) return 0;
    if (p && p->code[0]) {
        if (size < PSNR_PAIR_CODE_LEN + 1) return 0;
        memcpy(buf, p->code, PSNR_PAIR_CODE_LEN + 1);
        return PSNR_PAIR_CODE_LEN;
    }
    room = psnr_pair_room(p);
    if (room == 0) { buf[0] = 0; return 0; }
    do { tmp[n++] = (char)('0' + (int)(room % 10u)); room /= 10u; } while (room && n < sizeof(tmp) - 1);
    if (n + 1 > size) return 0;
    for (i = 0; i < n; i++) buf[i] = tmp[n - 1 - i];
    buf[n] = 0;
    return n;
}

/* ---- socket ---------------------------------------------------------------------------------------------------- */

static int open_socket(psnr_pair* p)
{
    struct sockaddr_in sa;
    sa_len_t len = (sa_len_t)sizeof(sa);
    int rcvbuf = 1 << 20;
#ifdef _WIN32
    WSADATA wsa;
    u_long on = 1;
    BOOL off = FALSE;
    DWORD ret = 0;
    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) return -1;
#endif
    p->s = socket(AF_INET, SOCK_DGRAM, 0);
    if (p->s == BAD_SOCK) return -1;
#ifdef _WIN32
    if (ioctlsocket(p->s, FIONBIO, &on) != 0) return -1;
    WSAIoctl(p->s, SIO_UDP_CONNRESET, &off, sizeof(off), NULL, 0, &ret, NULL, NULL); /* an ICMP error is not a read error */
#else
    {
        int fl = fcntl(p->s, F_GETFL, 0);
        if (fl < 0 || fcntl(p->s, F_SETFL, fl | O_NONBLOCK) < 0) return -1;
    }
#endif
    setsockopt(p->s, SOL_SOCKET, SO_RCVBUF, (const char*)&rcvbuf, (int)sizeof(rcvbuf)); /* best effort */
    memset(&sa, 0, sizeof(sa));
    sa.sin_family = AF_INET;
    sa.sin_addr.s_addr = htonl(INADDR_ANY);
    sa.sin_port = 0;
    if (bind(p->s, (struct sockaddr*)&sa, (int)sizeof(sa)) != 0) return -1;
    if (getsockname(p->s, (struct sockaddr*)&sa, &len) != 0) return -1;
    p->local_port = ntohs(sa.sin_port);
    return 0;
}

/* 1 sent, 0 would block, -1 error */
static int send_to(psnr_pair* p, const uint8_t ip[4], uint16_t port, const uint8_t* buf, size_t n)
{
    struct sockaddr_in sa;
    int k;
    if (p->s == BAD_SOCK) return -1;
    memset(&sa, 0, sizeof(sa));
    sa.sin_family = AF_INET;
    memcpy(&sa.sin_addr, ip, 4);
    sa.sin_port = htons(port);
    k = (int)sendto(p->s, (const char*)buf, (int)n, 0, (struct sockaddr*)&sa, (int)sizeof(sa));
    if (k >= 0) return 1;
    return WOULD_BLOCK() ? 0 : -1;
}

/* Milliseconds from t to now, 0 if t is later. A stamp can be later than a caller's earlier now_ms(): pump() handles
 * replies and pushes after advance() read the clock, and those set t_punch and t_phase with a fresh now_ms(). Plain
 * unsigned now - t then wrapped to a huge value, so the punch window, the relay fallback and the phase wait looked
 * long over at once (direct-only failed with PSNR_PAIR_E_PUNCH, the host with PSNR_PAIR_E_SERVER before its room). */
static uint64_t since(uint64_t now, uint64_t t)
{
    return now > t ? now - t : 0;
}

static int peer_addr_ok(const psnr_pair* p)
{
    return p->peer_known && p->peer_port != 0 && (p->peer_ip[0] | p->peer_ip[1] | p->peer_ip[2] | p->peer_ip[3]) != 0;
}

static int send_direct(psnr_pair* p, const uint8_t* buf, size_t n)
{
    if (!peer_addr_ok(p)) return -1;
    return send_to(p, p->peer_ip, p->peer_port, buf, n);
}

static int send_relay(psnr_pair* p, const uint8_t* buf, size_t n)
{
    size_t w;
    if (!p->c || !p->relay_avail || !p->peer_user) return -1;
    w = psnr_relay_wrap(p->c, p->peer_user, buf, n, p->wrap, sizeof(p->wrap));
    if (!w) return -1;
    return send_to(p, p->server_ip, p->server_port, p->wrap, w);
}

static int send_on(psnr_pair* p, int path, const uint8_t* buf, size_t n)
{
    return path == PSNR_PAIR_PATH_RELAY ? send_relay(p, buf, n) : send_direct(p, buf, n);
}

/* ---- state ----------------------------------------------------------------------------------------------------- */

static void fail(psnr_pair* p, int error)
{
    if (p->state == PSNR_PAIR_FAILED) return;
    p->state = PSNR_PAIR_FAILED;
    p->error = error;
}

static int relay_active(const psnr_pair* p, uint64_t now)
{
    if (p->cfg.relay == PSNR_PAIR_DIRECT_ONLY || !p->relay_avail || !p->peer_known) return 0;
    return p->cfg.relay == PSNR_PAIR_RELAY_ONLY || since(now, p->t_punch) >= (uint64_t)p->cfg.fallback_ms;
}

static void begin_peer(psnr_pair* p, uint32_t user, uint16_t member, const uint8_t ip[4], uint16_t port, const char* name)
{
    p->peer_known = 1;
    p->peer_user = user;
    p->peer_member = member;
    memcpy(p->peer_ip, ip, 4);
    p->peer_port = port;
    memcpy(p->peer_name, name, sizeof(p->peer_name));
    p->t_punch = now_ms();
    p->next_hello = 0;
}

static void send_hello(psnr_pair* p, unsigned flags, int direct, int relay)
{
    uint8_t h[HELLO_LEN];
    size_t i;
    h[0] = TAG_HELLO; h[1] = 'P'; h[2] = 'K'; h[3] = PAIR_VERSION;
    h[4] = (uint8_t)(flags | (p->host ? HF_HOST : 0u) | (p->got_hello ? HF_ACK : 0u) |
                     (p->state == PSNR_PAIR_READY ? HF_READY : 0u));
    memcpy(h + 5, p->cfg.compat_key, PSNR_PAIR_KEY_LEN);
    memset(h + 5 + PSNR_PAIR_KEY_LEN, 0, PSNR_ONLINE_ID_MAX);
    for (i = 0; i < PSNR_ONLINE_ID_MAX && p->cfg.name[i]; i++) h[5 + PSNR_PAIR_KEY_LEN + i] = (uint8_t)p->cfg.name[i];
    if (direct) send_direct(p, h, sizeof(h));
    if (relay) send_relay(p, h, sizeof(h));
    p->last_hello = now_ms();
}

/* every path that is allowed right now */
static void send_hello_all(psnr_pair* p, unsigned flags)
{
    send_hello(p, flags, p->cfg.relay != PSNR_PAIR_RELAY_ONLY, relay_active(p, now_ms()));
}

static void maybe_ready(psnr_pair* p)
{
    if (p->state == PSNR_PAIR_READY || p->state == PSNR_PAIR_FAILED) return;
    if (!p->got_hello || !p->peer_acked) return;
    p->state = PSNR_PAIR_READY;
    p->path = p->direct_seen ? PSNR_PAIR_PATH_DIRECT : PSNR_PAIR_PATH_RELAY;
    p->next_ping = 0;
    send_hello_all(p, 0);   /* carries READY: the peer needs no more from us */
}

static void incompatible(psnr_pair* p, int tell)
{
    int i;
    if (tell) for (i = 0; i < 3; i++) send_hello_all(p, HF_REJECT);
    fail(p, PSNR_PAIR_E_INCOMPATIBLE);
}

/* ---- incoming datagrams ----------------------------------------------------------------------------------------- */

static void on_hello(psnr_pair* p, const uint8_t* pkt, size_t len, int via_relay, uint16_t src_port)
{
    unsigned flags;
    if (len != HELLO_LEN || pkt[1] != 'P' || pkt[2] != 'K') return;
    flags = pkt[4];
    if (pkt[3] != PAIR_VERSION || (flags & HF_REJECT) || memcmp(pkt + 5, p->cfg.compat_key, PSNR_PAIR_KEY_LEN) != 0) {
        incompatible(p, !(flags & HF_REJECT));
        return;
    }
    if (!via_relay) {
        p->direct_seen = 1;
        if (!p->peer_learned) { p->peer_port = src_port; p->peer_learned = 1; }
        if (p->path == PSNR_PAIR_PATH_RELAY) p->path = PSNR_PAIR_PATH_DIRECT;
    }
    if (!p->got_hello) {
        size_t i;
        for (i = 0; i < PSNR_ONLINE_ID_MAX; i++) {
            uint8_t ch = pkt[5 + PSNR_PAIR_KEY_LEN + i];
            if (ch == 0) break;
            p->peer_name[i] = (ch >= 0x20 && ch < 0x7F) ? (char)ch : '?';
        }
        p->peer_name[i] = 0;
        p->got_hello = 1;
    }
    if (flags & (HF_ACK | HF_READY)) p->peer_acked = 1;
    if (!(flags & HF_READY) && since(now_ms(), p->last_hello) >= HELLO_REPLY_MIN_MS)
        send_hello(p, 0, via_relay ? 0 : 1, via_relay ? 1 : 0);   /* answer on the path it came by */
    maybe_ready(p);
}

/* pkt points into p->rx. */
static void on_kit(psnr_pair* p, const uint8_t* pkt, size_t len, int via_relay, uint16_t src_port)
{
    if (len < 1 || p->state == PSNR_PAIR_FAILED) return;
    if (!via_relay && !p->peer_learned && pkt[0] != TAG_HELLO) return;   /* only a hello may teach the peer's port */
    switch (pkt[0]) {
    case TAG_HELLO:
        on_hello(p, pkt, len, via_relay, src_port);
        break;
    case TAG_PING:
    case TAG_PONG:
    case TAG_DATA:
        if (!p->got_hello) return;
        if (!via_relay) {
            p->direct_seen = 1;
            if (p->path == PSNR_PAIR_PATH_RELAY) p->path = PSNR_PAIR_PATH_DIRECT;
        }
        p->peer_acked = 1;   /* only a READY peer sends these */
        maybe_ready(p);
        if (pkt[0] == TAG_PING && len == 5) {
            uint8_t pong[5];
            memcpy(pong, pkt, 5);
            pong[0] = TAG_PONG;
            send_on(p, via_relay ? PSNR_PAIR_PATH_RELAY : PSNR_PAIR_PATH_DIRECT, pong, sizeof(pong));
        } else if (pkt[0] == TAG_PONG && len == 5) {
            if (psnr_get32(pkt + 1) == p->ping_id && p->ping_id) {
                uint64_t d = since(now_ms(), p->ping_t);
                p->rtt = d > 60000u ? 60000 : (int)d;
                p->ping_id = 0;
            }
        } else if (pkt[0] == TAG_DATA && len >= 2 && p->state == PSNR_PAIR_READY && !p->pend_len) {
            p->pend_off = (size_t)(pkt - p->rx) + 1;
            p->pend_len = len - 1;
        }
        break;
    default:
        break;
    }
}

static void on_datagram(psnr_pair* p, const uint8_t ip[4], uint16_t port, size_t n)
{
    if (!p->c) return;
    if (memcmp(ip, p->server_ip, 4) == 0 && port == p->server_port) {
        uint8_t pip[4];
        uint16_t pport;
        const uint8_t* payload;
        size_t payload_len;
        uint32_t from;
        if (psnr_probe_reply(p->rx, n, pip, &pport)) { p->probed = 1; return; }
        if (p->cfg.relay == PSNR_PAIR_DIRECT_ONLY || !p->peer_known) return;
        if (!psnr_relay_unwrap_from(p->c, ip, port, p->rx, n, &from, &payload, &payload_len)) return;
        if (from != p->peer_user) return;
        on_kit(p, payload, payload_len, 1, 0);
        return;
    }
    if (p->cfg.relay == PSNR_PAIR_RELAY_ONLY || !p->peer_known) return;
    if (memcmp(ip, p->peer_ip, 4) != 0) return;
    if (p->peer_learned && port != p->peer_port) return;
    if (psnr_is_control(p->rx, n)) return;   /* the peer's PUNCH packets */
    on_kit(p, p->rx, n, 0, port);
}

/* Reads what is waiting; waits for the first datagram up to wait_ms. Stops at a game datagram (left in p->pend_*). */
static void io_once(psnr_pair* p, int wait_ms)
{
    int polled = 0, budget = 64;
    if (p->s == BAD_SOCK) return;
    while (!p->pend_len && budget-- > 0 && p->state != PSNR_PAIR_FAILED) {
        struct sockaddr_in sa;
        sa_len_t sl = (sa_len_t)sizeof(sa);
        int n = (int)recvfrom(p->s, (char*)p->rx, (int)sizeof(p->rx), 0, (struct sockaddr*)&sa, &sl);
        if (n < 0) {
            pollfd_t pf;
            if (polled || wait_ms <= 0 || !WOULD_BLOCK()) return;
            pf.fd = p->s; pf.events = POLLIN; pf.revents = 0;
            poll(&pf, 1, wait_ms);
            polled = 1;
            continue;
        }
        polled = 1;
        if (n > 0) {
            uint8_t ip[4];
            memcpy(ip, &sa.sin_addr, 4);
            on_datagram(p, ip, ntohs(sa.sin_port), (size_t)n);
        }
    }
}

/* ---- the server connection ---------------------------------------------------------------------------------------- */

static int map_error(uint32_t code)
{
    switch (code) {
    case PSNR_E_NOT_FOUND:    return PSNR_PAIR_E_ROOM;
    case PSNR_E_ROOM_FULL:    return PSNR_PAIR_E_ROOM_FULL;
    case PSNR_E_INCOMPATIBLE: return PSNR_PAIR_E_INCOMPATIBLE;
    case PSNR_E_NAME_TAKEN:   return PSNR_PAIR_E_NAME_TAKEN;
    default:                  return PSNR_PAIR_E_REFUSED;
    }
}

static void send_room_request(psnr_pair* p, uint64_t now);

/* The host's room exists: ask for an invite-only room. */
static void send_access_request(psnr_pair* p, uint64_t now)
{
    uint8_t body[9];
    psnr_put64(body, p->room);
    body[8] = 1;   /* mode 1: invite-only */
    p->room_req = psnr_send(p->c, PSNR_SET_ROOM_ACCESS, body, sizeof(body));
    if (!p->room_req) { fail(p, PSNR_PAIR_E_SERVER); return; }
    p->phase = PH_ACCESS;
    p->t_phase = now;
}

/* ROOM_ACCESS: mode u8, code [8]. */
static void on_access_reply(psnr_pair* p, const psnr_msg* m)
{
    if (m->type == PSNR_ERROR) {
        uint32_t e = m->len >= 4 ? psnr_get32(m->data) : 0;
        if (e == PSNR_E_BAD_REQUEST) { p->phase = PH_PEER; return; }   /* a server without invite-only rooms: stay public */
        fail(p, map_error(e));
        return;
    }
    if (m->type != PSNR_ROOM_ACCESS || m->len != 1 + PSNR_PAIR_CODE_LEN || m->data[0] != 1 ||
        !code_normalise((const char*)m->data + 1, PSNR_PAIR_CODE_LEN, p->code)) {
        fail(p, PSNR_PAIR_E_SERVER);
        return;
    }
    p->phase = PH_PEER;
}

static void on_room_reply(psnr_pair* p, const psnr_msg* m)
{
    psnr_room_joined rj;
    if (m->type == PSNR_ERROR) {
        uint32_t e = m->len >= 4 ? psnr_get32(m->data) : 0;
        if (!p->host && p->cfg.code[0] && !p->id_tried && e == PSNR_E_NOT_FOUND && p->cfg.room != 0) {
            p->id_tried = 1;   /* an 8-digit text can be a room ID rather than a code */
            send_room_request(p, now_ms());
            return;
        }
        fail(p, map_error(e));
        return;
    }
    if (!psnr_room_joined_parse(m, &rj)) { fail(p, PSNR_PAIR_E_SERVER); return; }
    p->room = rj.room_id;
    if (p->host && !p->cfg.public_room) { send_access_request(p, now_ms()); return; }
    if (!p->host) {
        psnr_cursor cur = rj.members;
        psnr_member mb;
        while (psnr_member_next(&cur, &mb)) {
            if (mb.user_id == p->user) continue;
            begin_peer(p, mb.user_id, mb.member_id, mb.ip, mb.p2p_port, mb.online_id);
            break;
        }
        if (!p->peer_known) { fail(p, PSNR_PAIR_E_ROOM); return; }
    }
    p->phase = PH_PEER;
}

static void on_push(psnr_pair* p, const psnr_msg* m)
{
    if (m->type == PSNR_MEMBER_JOINED && p->host && !p->peer_known && (p->phase == PH_PEER || p->phase == PH_ACCESS) && m->len > 8) {
        psnr_member mb;
        if (psnr_get64(m->data) == p->room && psnr_member_parse(m->data + 8, m->len - 8, &mb, NULL) && mb.user_id != p->user)
            begin_peer(p, mb.user_id, mb.member_id, mb.ip, mb.p2p_port, mb.online_id);
    } else if (m->type == PSNR_MEMBER_LEFT && p->peer_known && m->len >= 10) {
        if (psnr_get64(m->data) == p->room && psnr_get16(m->data + 8) == p->peer_member) fail(p, PSNR_PAIR_E_PEER_LEFT);
    }
}

static void pump(psnr_pair* p, uint64_t now)
{
    int i;
    if (!p->c || p->server_lost || since(now, p->last_pump) < PUMP_EVERY_MS) return;
    p->last_pump = now;
    for (i = 0; i < 64; i++) {   /* a flood of pushes cannot hold the caller here */
        psnr_msg m;
        int r = psnr_poll(p->c, &m);
        if (r == 0) return;
        if (r < 0) {
            p->server_lost = 1;
            if (p->state != PSNR_PAIR_READY || p->path == PSNR_PAIR_PATH_RELAY) fail(p, PSNR_PAIR_E_SERVER);
            return;
        }
        if (p->phase == PH_ROOM && m.req == p->room_req && m.req != 0) on_room_reply(p, &m);
        else if (p->phase == PH_ACCESS && m.req == p->room_req && m.req != 0) on_access_reply(p, &m);
        else on_push(p, &m);
        psnr_msg_free(&m);
    }
}

/* One blocking call: the TCP connect and HELLO. cap >= 0 is the caller's own budget (psnr_pair_wait). */
static void do_connect(psnr_pair* p, uint64_t now, int cap)
{
    uint8_t pub[4];
    int full = p->cfg.connect_ms > 0 ? p->cfg.connect_ms : DEFAULT_CONNECT_MS;
    int budget = full;
    int soft = 0;
    uint64_t left = (uint64_t)p->cfg.timeout_ms - since(now, p->t_start);   /* positive: the overall check ran */
    if (cap >= 0 && cap < budget) { budget = cap; soft = 1; }
    if ((uint64_t)budget > left) { budget = (int)left; soft = 0; }
    if (budget < 1) budget = 1;
    p->c = psnr_connect_timeout(p->cfg.host, p->cfg.port, p->cfg.title, p->cfg.name, p->local_port, &p->user, pub, budget);
    if (!p->c) {
        int code = psnr_connect_error();
        if (code == 0 && soft && now_ms() - now + 1 >= (uint64_t)budget) return;   /* out of the caller's time, not ours: retry */
        fail(p, code == PSNR_E_NAME_TAKEN ? PSNR_PAIR_E_NAME_TAKEN : code != 0 ? PSNR_PAIR_E_REFUSED : PSNR_PAIR_E_SERVER);
        return;
    }
    psnr_report_rtt(p->c, 1);
    psnr_server_addr(p->c, p->server_ip, &p->server_port);
    p->relay_avail = psnr_relay_available(p->c) != 0;
    psnr_punch_packet(p->c, p->punch);
    if (p->cfg.relay == PSNR_PAIR_RELAY_ONLY && !p->relay_avail) { fail(p, PSNR_PAIR_E_NO_RELAY); return; }
    p->phase = PH_PROBE;
    p->t_phase = now_ms();
    p->next_probe = 0;
}

static void send_probe(psnr_pair* p)
{
    uint8_t pkt[PSNR_UDP_PROBE_LEN];
    psnr_probe_packet(p->c, pkt);
    send_to(p, p->server_ip, p->server_port, pkt, sizeof(pkt));
}

static void send_room_request(psnr_pair* p, uint64_t now)
{
    uint8_t body[11];
    uint32_t len;
    uint8_t type;
    memset(body, 0, sizeof(body));
    if (p->host) { body[0] = 2; len = 11; type = PSNR_CREATE_ROOM; }   /* two players, flags 0, empty blobs */
    else if (p->cfg.code[0] && !p->id_tried) {   /* code [8], empty member_data blob */
        memcpy(body, p->cfg.code, PSNR_PAIR_CODE_LEN);
        len = 10; type = PSNR_JOIN_BY_CODE;
    } else { psnr_put64(body, p->cfg.room); len = 10; type = PSNR_JOIN_ROOM; }   /* room_id u64, empty member_data blob */
    p->room_req = psnr_send(p->c, type, body, len);
    if (!p->room_req) { fail(p, PSNR_PAIR_E_SERVER); return; }
    p->phase = PH_ROOM;
    p->t_phase = now;
}

static void peer_tick(psnr_pair* p, uint64_t now)
{
    if (now >= p->next_probe) { send_probe(p); p->next_probe = now + PROBE_EVERY_MS; }
    if (p->state == PSNR_PAIR_READY) {
        if (now >= p->next_ping) {
            uint8_t ping[5];
            p->next_ping = now + PING_EVERY_MS;
            p->ping_id++;
            if (!p->ping_id) p->ping_id = 1;
            p->ping_t = now;
            ping[0] = TAG_PING;
            psnr_put32(ping + 1, p->ping_id);
            send_on(p, p->path, ping, sizeof(ping));
        }
        return;
    }
    if (!p->peer_known) { p->state = PSNR_PAIR_WAITING_FOR_PEER; return; }
    p->state = relay_active(p, now) ? PSNR_PAIR_RELAYING : PSNR_PAIR_PUNCHING;
    if (p->cfg.relay == PSNR_PAIR_DIRECT_ONLY && since(now, p->t_punch) >= (uint64_t)p->cfg.fallback_ms) {
        fail(p, PSNR_PAIR_E_PUNCH);
        return;
    }
    if (now >= p->next_hello) {
        p->next_hello = now + HELLO_EVERY_MS;
        if (p->cfg.relay != PSNR_PAIR_RELAY_ONLY) send_direct(p, p->punch, sizeof(p->punch));   /* opens this side's router */
        send_hello_all(p, 0);
    }
}

static void timeout_fail(psnr_pair* p)
{
    switch (p->state) {
    case PSNR_PAIR_CONNECTING_SERVER: fail(p, PSNR_PAIR_E_SERVER); break;
    case PSNR_PAIR_WAITING_FOR_PEER:  fail(p, PSNR_PAIR_E_TIMEOUT); break;
    default:
        fail(p, (p->cfg.relay == PSNR_PAIR_DIRECT_ONLY || !p->relay_avail) ? PSNR_PAIR_E_PUNCH : PSNR_PAIR_E_TIMEOUT);
        break;
    }
}

/* The timed work: nothing here waits, except the one connect. */
static void advance(psnr_pair* p, int cap)
{
    uint64_t now;
    if (p->state == PSNR_PAIR_FAILED) return;
    now = now_ms();
    if (p->state != PSNR_PAIR_READY && since(now, p->t_start) >= (uint64_t)p->cfg.timeout_ms) { timeout_fail(p); return; }
    if (p->phase == PH_CONNECT) {
        do_connect(p, now, cap);
        now = now_ms();
        if (p->phase == PH_CONNECT) return;
    }
    if (p->state == PSNR_PAIR_FAILED) return;
    pump(p, now);
    if (p->state == PSNR_PAIR_FAILED) return;
    now = now_ms();   /* pump may have stamped t_punch or t_phase after the read above */
    switch (p->phase) {
    case PH_PROBE:
        if (p->probed) { send_room_request(p, now); break; }
        if (since(now, p->t_phase) >= PHASE_WAIT_MS) { fail(p, PSNR_PAIR_E_SERVER); break; }
        if (now >= p->next_probe) { send_probe(p); p->next_probe = now + PROBE_RETRY_MS; }
        break;
    case PH_ROOM:
    case PH_ACCESS:
        if (since(now, p->t_phase) >= PHASE_WAIT_MS) fail(p, PSNR_PAIR_E_SERVER);
        break;
    case PH_PEER:
        peer_tick(p, now);
        break;
    default:
        break;
    }
}

static int step_impl(psnr_pair* p, int timeout_ms, int cap)
{
    uint64_t end;
    if (!p) return PSNR_PAIR_FAILED;
    end = now_ms() + (timeout_ms > 0 ? (uint64_t)timeout_ms : 0);
    for (;;) {
        uint64_t now;
        int left;
        advance(p, cap);
        if (p->state == PSNR_PAIR_READY || p->state == PSNR_PAIR_FAILED) break;
        now = now_ms();
        left = end > now ? (int)(end - now) : 0;
        if (p->phase != PH_CONNECT) io_once(p, left > 25 ? 25 : left);
        if (left <= 0) break;
    }
    return p->state;
}

/* ---- public ---------------------------------------------------------------------------------------------------- */

psnr_pair* psnr_pair_start(const psnr_pair_config* cfg)
{
    psnr_pair* p;
    size_t i;
    if (!cfg) return NULL;
    p = (psnr_pair*)calloc(1, sizeof(*p));
    if (!p) return NULL;
    p->cfg = *cfg;
    p->cfg.host[sizeof(p->cfg.host) - 1] = 0;
    p->cfg.title[sizeof(p->cfg.title) - 1] = 0;
    p->cfg.name[sizeof(p->cfg.name) - 1] = 0;
    p->s = BAD_SOCK;
    p->host = cfg->role != PSNR_PAIR_GUEST;
    p->rtt = -1;
    p->state = PSNR_PAIR_CONNECTING_SERVER;
    p->phase = PH_CONNECT;
    p->t_start = now_ms();
    if (!p->cfg.port) p->cfg.port = PSNR_DEFAULT_PORT;
    if (!p->cfg.title[0]) memcpy(p->cfg.title, DEFAULT_TITLE, sizeof(DEFAULT_TITLE));
    if (p->cfg.fallback_ms <= 0) p->cfg.fallback_ms = DEFAULT_FALLBACK_MS;
    if (p->cfg.timeout_ms <= 0) p->cfg.timeout_ms = p->host ? DEFAULT_HOST_TIMEOUT_MS : DEFAULT_GUEST_TIMEOUT_MS;
    if (p->cfg.relay != PSNR_PAIR_RELAY_ONLY && p->cfg.relay != PSNR_PAIR_DIRECT_ONLY) p->cfg.relay = PSNR_PAIR_RELAY_FALLBACK;
    for (i = 0; i < sizeof(p->cfg.name) - 1 && p->cfg.name[i]; i++) {}
    p->cfg.code[sizeof(p->cfg.code) - 1] = 0;
    p->cfg.public_room = p->cfg.public_room != 0;
    if (!p->host && p->cfg.code[0]) {
        if (code_normalise(p->cfg.code, strlen(p->cfg.code), p->cfg.code)) memcpy(p->code, p->cfg.code, sizeof(p->code));
        else { p->cfg.code[0] = 0; p->cfg.room = 0; }   /* not a code: no room either, so the check below fails */
        if (p->cfg.room > PSNR_ROOM_MAX) p->cfg.room = 0;   /* only a fallback after the code: ignore a bad one */
    }
    if (!p->cfg.host[0] || i == 0 || (!p->host && !p->cfg.code[0] && (p->cfg.room == 0 || p->cfg.room > PSNR_ROOM_MAX))) {
        fail(p, PSNR_PAIR_E_ARG);
        return p;
    }
    if (open_socket(p) != 0) {
        if (p->s != BAD_SOCK) { sock_close(p->s); p->s = BAD_SOCK; }
        fail(p, PSNR_PAIR_E_SYSTEM);
    }
    return p;
}

int psnr_pair_step(psnr_pair* p, int timeout_ms)
{
    return step_impl(p, timeout_ms, -1);
}

int psnr_pair_wait(psnr_pair* p, int timeout_ms)
{
    return step_impl(p, timeout_ms, timeout_ms > 0 ? timeout_ms : 0);
}

int psnr_pair_state(const psnr_pair* p) { return p ? p->state : PSNR_PAIR_FAILED; }
uint64_t psnr_pair_room(const psnr_pair* p) { return p && p->phase == PH_PEER ? p->room : 0; }
int psnr_pair_path(const psnr_pair* p) { return p && p->state == PSNR_PAIR_READY ? p->path : PSNR_PAIR_PATH_NONE; }
int psnr_pair_rtt_ms(const psnr_pair* p) { return p ? p->rtt : -1; }
int psnr_pair_is_host(const psnr_pair* p) { return p ? p->host : 0; }
const char* psnr_pair_peer_name(const psnr_pair* p) { return p && p->got_hello ? p->peer_name : ""; }
int psnr_pair_error(const psnr_pair* p) { return p ? p->error : PSNR_PAIR_E_NONE; }

int psnr_pair_send(psnr_pair* p, const void* data, size_t len)
{
    if (!p || p->state != PSNR_PAIR_READY || !data || len == 0 || len > PSNR_PAIR_MAX_PAYLOAD) return -1;
    advance(p, -1);
    if (p->state != PSNR_PAIR_READY) return -1;
    if (p->server_lost && p->path == PSNR_PAIR_PATH_RELAY) { fail(p, PSNR_PAIR_E_SERVER); return -1; }
    p->tx[0] = TAG_DATA;
    memcpy(p->tx + 1, data, len);
    return send_on(p, p->path, p->tx, len + 1);
}

int psnr_pair_recv(psnr_pair* p, void* buf, size_t cap, int timeout_ms)
{
    uint64_t end;
    if (!p || p->state != PSNR_PAIR_READY || !buf) return -1;
    end = now_ms() + (timeout_ms > 0 ? (uint64_t)timeout_ms : 0);
    for (;;) {
        uint64_t now;
        int left;
        advance(p, -1);
        if (p->state != PSNR_PAIR_READY) return -1;
        if (!p->pend_len) {
            now = now_ms();
            left = end > now ? (int)(end - now) : 0;
            io_once(p, left > 25 ? 25 : left);
            if (p->state != PSNR_PAIR_READY) return -1;
        }
        if (p->pend_len) {
            size_t n = p->pend_len;
            const uint8_t* src = p->rx + p->pend_off;
            p->pend_len = 0;
            if (n > cap) continue;   /* longer than the caller's buffer: dropped */
            memcpy(buf, src, n);
            return (int)n;
        }
        now = now_ms();
        if (now >= end) return 0;
    }
}

void psnr_pair_close(psnr_pair* p)
{
    if (!p) return;
    if (p->c) {
        if (p->room && !p->server_lost) {
            uint8_t body[8];
            psnr_put64(body, p->room);
            psnr_send(p->c, PSNR_LEAVE_ROOM, body, sizeof(body));   /* no reply awaited: the connection closes next */
        }
        psnr_close(p->c);
    }
    if (p->s != BAD_SOCK) sock_close(p->s);
    free(p);
}
