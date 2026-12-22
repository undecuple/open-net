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

#include "psnr_peer_internal.h"   /* the socket layer, framing and hello shared with the room kit */

#define TAG_HELLO PSNR_PEER_TAG_HELLO
#define TAG_PING  PSNR_PEER_TAG_PING
#define TAG_PONG  PSNR_PEER_TAG_PONG
#define TAG_DATA  PSNR_PEER_TAG_DATA

#define PAIR_VERSION PSNR_PEER_VERSION
#define HELLO_LEN PSNR_PEER_HELLO_LEN
#define HF_HOST   PSNR_PEER_HF_HOST
#define HF_ACK    PSNR_PEER_HF_ACK
#define HF_READY  PSNR_PEER_HF_READY
#define HF_REJECT PSNR_PEER_HF_REJECT

#define BUF_SIZE 65536
#define HELLO_EVERY_MS 250
#define HELLO_REPLY_MIN_MS 20
#define PING_EVERY_MS 1000
/* Until a round trip is measured, more pings follow the one at READY this long after READY, so a lost ping or answer delays the
 * first measurement by about a tenth of a second rather than a second. Then once a second. */
static const unsigned early_ping_ms[] = { 100, 300, 700 };
#define EARLY_PINGS ((int)(sizeof(early_ping_ms) / sizeof(early_ping_ms[0])))
/* A pong measures the round trip if it answers one of our last PING_SLOTS pings: the one at READY and the early ones fit, and
 * so does a whole measuring burst. */
#define PING_SLOTS ((unsigned)PSNR_PAIR_RTT_SAMPLES)
/* READY on direct: this long without a round trip on the direct path (a pong over direct to one of our pings sent direct)
 * and the link moves to the relay: three ping intervals and half a second for the round trip. */
#define DIRECT_SILENCE_MS (3 * PING_EVERY_MS + 500)
/* A pong over direct proves the path for any of our last DIRECT_PROBES pings sent on it. */
#define DIRECT_PROBES 3u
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
enum { PH_CONNECT, PH_CAPS, PH_PROBE, PH_ROOM, PH_ACCESS, PH_PEER };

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
    uint32_t room_req;
    int probed;
    int peer_known, peer_learned;
    uint32_t peer_user;
    uint16_t peer_member;
    uint8_t peer_ip[4];
    uint16_t peer_port;                  /* the listed port until a hello teaches the one its datagrams come from */
    uint16_t peer_listed_port;           /* the P2P port the server listed for the peer */
    char peer_name[PSNR_ONLINE_ID_MAX + 1];
    int got_hello, peer_acked, direct_seen;
    int sent_relay;              /* a hello went out on the relay: the peer's ACK no longer proves our direct datagrams arrive */
    int path;
    int rtt;
    int early;                   /* early pings still to send (EARLY_PINGS at READY, 0 once a round trip is measured) */
    int burst;                   /* measuring-burst pings still to send (psnr_pair_measure_rtt), 0 for none */
    unsigned burst_spacing;      /* ms between them */
    uint64_t burst_t;            /* when the last burst started */
    int burst_started;           /* nonzero once a burst has started (burst_t is set) */
    int samples[PSNR_PAIR_RTT_SAMPLES];  /* the round trips measured since the last burst started, oldest first */
    int n_samples;
    uint32_t ping_id[PING_SLOTS];   /* the pings whose pong measures rtt, by id % PING_SLOTS; 0 once answered */
    uint64_t ping_at[PING_SLOTS];   /* when each went out */
    uint32_t ping_seq;           /* the last ping id sent; never 0 */
    uint32_t direct_ping;        /* the id of the last ping sent on the direct path, 0 for none */
    uint64_t ping_t;             /* when the last ping went out */
    uint64_t t_ready;            /* when the pair became READY: the early pings count from it */
    uint64_t direct_ok;          /* READY: the last round trip on the direct path (or READY itself) */
    uint64_t t_start, t_phase, t_punch;
    uint64_t next_probe, next_hello, next_ping, last_hello, last_pump;
    uint8_t punch[PSNR_UDP_PUNCH_LEN];
    size_t pend_off, pend_len;   /* a game datagram waiting in rx for psnr_pair_recv */
    uint8_t rx[BUF_SIZE];
    uint8_t tx[BUF_SIZE];
    uint8_t wrap[BUF_SIZE];
};

#define now_ms psnr_peer_now_ms

const char* psnr_pair_error_text(int error)
{
    switch (error) {
    case PSNR_PAIR_E_NONE:         return "no error";
    case PSNR_PAIR_E_ARG:          return "the pair's settings are not usable (name, server or room)";
    case PSNR_PAIR_E_SERVER:       return "the open-net server is unreachable, did not answer, or the connection was lost";
    case PSNR_PAIR_E_ROOM:         return "the room was not found";
    case PSNR_PAIR_E_ROOM_FULL:    return "the room is full";
    case PSNR_PAIR_E_INCOMPATIBLE: return "the other player runs a different build or settings";
    case PSNR_PAIR_E_TIMEOUT:      return "the other player did not answer in time";
    case PSNR_PAIR_E_PUNCH:        return "no direct connection to the other player could be made";
    case PSNR_PAIR_E_NO_RELAY:     return "the open-net server offers no relay";
    case PSNR_PAIR_E_PEER_LEFT:    return "the other player left the room";
    case PSNR_PAIR_E_REFUSED:      return "the open-net server refused the request";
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

int psnr_pair_parse_room(const char* text, uint64_t* room, char code[PSNR_PAIR_CODE_LEN + 1])
{
    return psnr_peer_parse_room(text, room, code);   /* PSNR_PEER_ROOM_* equal PSNR_PAIR_ROOM_*; see the header */
}

const char* psnr_pair_code(const psnr_pair* p)
{
    return psnr_pair_room(p) ? p->code : "";
}

size_t psnr_pair_room_text(const psnr_pair* p, char* buf, size_t size)
{
    return psnr_peer_room_text(psnr_pair_code(p), psnr_pair_room(p), buf, size);
}

/* ---- socket ---------------------------------------------------------------------------------------------------- */

static int open_socket(psnr_pair* p)
{
    return psnr_peer_open_socket(&p->s, &p->local_port);
}

/* 1 sent, 0 would block, -1 error */
static int send_to(psnr_pair* p, const uint8_t ip[4], uint16_t port, const uint8_t* buf, size_t n)
{
    return psnr_peer_sendto(p->s, ip, port, buf, n);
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
    if (!p->relay_avail) return -1;
    return psnr_peer_send_relay(p->c, p->s, p->server_ip, p->server_port, p->peer_user, buf, n, p->wrap, sizeof(p->wrap));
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
    /* A caller may keep the failed handle for diagnostics. End pending admission
     * now, even if CREATE_ROOM succeeded but its reply or access change was lost. */
    if (p->phase != PH_PEER) {
        psnr_close(p->c);
        p->c = NULL;
    }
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
    p->peer_port = p->peer_listed_port = port;
    memcpy(p->peer_name, name, sizeof(p->peer_name));
    p->t_punch = now_ms();
    p->next_hello = 0;
}

static void send_hello(psnr_pair* p, unsigned flags, int direct, int relay)
{
    uint8_t h[HELLO_LEN];
    psnr_peer_hello_build(h, flags | (p->host ? HF_HOST : 0u) | (p->got_hello ? HF_ACK : 0u) |
                             (p->state == PSNR_PAIR_READY ? HF_READY : 0u), p->cfg.compat_key, p->cfg.name);
    if (direct) send_direct(p, h, sizeof(h));
    if (relay) { send_relay(p, h, sizeof(h)); p->sent_relay = 1; }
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
    /* Direct only if both directions are known to work: the peer's hello came direct, and its ACK can only be for a hello we
     * sent direct (none went on the relay). Otherwise the relay, and the direct probe in peer_tick moves the link to direct
     * once a round trip proves it. */
    p->path = p->direct_seen && !p->sent_relay ? PSNR_PAIR_PATH_DIRECT : PSNR_PAIR_PATH_RELAY;
    p->direct_ok = p->t_ready = now_ms();
    p->next_ping = 0;   /* the first ping goes out at once, the early ones after it */
    p->early = EARLY_PINGS;
    send_hello_all(p, 0);   /* carries READY: the peer needs no more from us */
}

static void incompatible(psnr_pair* p, int tell)
{
    int i;
    if (tell) for (i = 0; i < 3; i++) send_hello_all(p, HF_REJECT);
    fail(p, PSNR_PAIR_E_INCOMPATIBLE);
}

/* ---- pings ----------------------------------------------------------------------------------------------------- */

/* When the ping after one sent at now is due: the next early ping still ahead while no round trip is measured (an early ping
 * whose time passed while the game did not call the kit is skipped, not sent late), then once a second. */
static uint64_t ping_after(psnr_pair* p, uint64_t now)
{
    if (p->burst > 0) return now + p->burst_spacing;
    while (p->early > 0) {
        uint64_t at = p->t_ready + early_ping_ms[EARLY_PINGS - p->early--];
        if (at > now) return at;
    }
    return now + PING_EVERY_MS;
}

/* A new ping id, remembered with its send time; the ping after it is scheduled. */
static uint32_t ping_next(psnr_pair* p, uint64_t now)
{
    if (++p->ping_seq == 0) p->ping_seq = 1;
    p->ping_id[p->ping_seq % PING_SLOTS] = p->ping_seq;
    p->ping_at[p->ping_seq % PING_SLOTS] = now;
    p->ping_t = now;
    if (p->burst > 0) p->burst--;
    p->next_ping = ping_after(p, now);
    return p->ping_seq;
}

/* A pong to one of our last PING_SLOTS pings measures the round trip, and the sample is kept (the last PSNR_PAIR_RTT_SAMPLES).
 * The first measurement ends the early pings; a measuring burst keeps its own schedule. */
static void ping_answered(psnr_pair* p, uint32_t id, uint64_t now)
{
    uint64_t d;
    if (!id || p->ping_id[id % PING_SLOTS] != id) return;
    p->ping_id[id % PING_SLOTS] = 0;
    d = since(now, p->ping_at[id % PING_SLOTS]);
    p->rtt = d > 60000u ? 60000 : (int)d;
    if (p->n_samples == PSNR_PAIR_RTT_SAMPLES) {
        memmove(p->samples, p->samples + 1, (PSNR_PAIR_RTT_SAMPLES - 1) * sizeof(p->samples[0]));
        p->n_samples--;
    }
    p->samples[p->n_samples++] = p->rtt;
    if (p->early) {
        p->early = 0;
        if (!p->burst) p->next_ping = p->ping_t + PING_EVERY_MS;
    }
}

/* psnr_pair_measure_rtt at now: count pings spacing_ms apart from now on, at most one burst every PSNR_PAIR_MEASURE_EVERY_MS. */
static int measure_at(psnr_pair* p, int count, int spacing_ms, uint64_t now)
{
    if (!p || p->state != PSNR_PAIR_READY || count < 1 || count > PSNR_PAIR_RTT_SAMPLES ||
        spacing_ms < PSNR_PAIR_MEASURE_MIN_SPACING_MS || spacing_ms > 1000) return 0;
    if (p->burst_started && since(now, p->burst_t) < PSNR_PAIR_MEASURE_EVERY_MS) return 0;
    p->burst_started = 1;
    p->burst_t = now;
    p->burst = count;
    p->burst_spacing = (unsigned)spacing_ms;
    p->early = 0;   /* the burst measures; no early ping follows it */
    p->n_samples = 0;
    p->next_ping = now;
    return 1;
}

/* ---- incoming datagrams ----------------------------------------------------------------------------------------- */

/* Whether the peer's name reads as hello_name in a hello: psnr_peer_hello_parse keeps printable ASCII and turns any other
 * byte into '?', so a UTF-8 name arrives with a '?' per byte (as in the room kit). */
static int same_hello_name(const char* name, const char* hello_name)
{
    size_t i;
    for (i = 0; i < PSNR_ONLINE_ID_MAX && name[i]; i++) {
        unsigned char ch = (unsigned char)name[i];
        if (hello_name[i] != ((ch >= 0x20 && ch < 0x7F) ? (char)ch : '?')) return 0;
    }
    return hello_name[i] == 0;
}

static void on_hello(psnr_pair* p, const uint8_t* pkt, size_t len, int via_relay)
{
    unsigned flags;
    psnr_peer_hello hello;
    if (!psnr_peer_hello_parse(pkt, len, &hello)) return;
    if (!via_relay && !same_hello_name(p->peer_name, hello.name)) return;   /* from the peer's port, not in its name */
    flags = hello.flags;
    if (hello.version != PAIR_VERSION || (flags & HF_REJECT) || memcmp(hello.key, p->cfg.compat_key, PSNR_PAIR_KEY_LEN) != 0) {
        /* A verdict comes only from the port the server listed for the peer, or through the relay: never from a port
         * learned from the name alone, which the listed port may still replace. */
        if (!via_relay && p->peer_port != p->peer_listed_port) return;
        incompatible(p, !(flags & HF_REJECT));
        return;
    }
    if (!via_relay) p->direct_seen = 1;   /* proves only that the peer reaches us: the path moves to direct on a round trip */
    if (!p->got_hello) {
        memcpy(p->peer_name, hello.name, sizeof(p->peer_name));
        p->got_hello = 1;
    }
    if (flags & (HF_ACK | HF_READY)) p->peer_acked = 1;
    if (!(flags & HF_READY) && since(now_ms(), p->last_hello) >= HELLO_REPLY_MIN_MS)
        send_hello(p, 0, via_relay ? 0 : 1, via_relay ? 1 : 0);   /* answer on the path it came by */
    maybe_ready(p);
}

/* pkt points into p->rx. */
static void on_kit(psnr_pair* p, const uint8_t* pkt, size_t len, int via_relay)
{
    if (len < 1 || p->state == PSNR_PAIR_FAILED) return;
    if (!via_relay && !p->peer_learned && pkt[0] != TAG_HELLO) return;   /* only a hello may teach the peer's port */
    switch (pkt[0]) {
    case TAG_HELLO:
        on_hello(p, pkt, len, via_relay);
        break;
    case TAG_PING:
    case TAG_PONG:
    case TAG_DATA:
        if (!p->got_hello) return;
        if (!via_relay) p->direct_seen = 1;
        p->peer_acked = 1;   /* only a READY peer sends these */
        maybe_ready(p);
        if (pkt[0] == TAG_PING && len == 5) {
            uint8_t pong[PSNR_PEER_PING_LEN];
            psnr_peer_pong_from_ping(pong, pkt);
            send_on(p, via_relay ? PSNR_PAIR_PATH_RELAY : PSNR_PAIR_PATH_DIRECT, pong, sizeof(pong));
        } else if (pkt[0] == TAG_PONG && len == 5) {
            uint32_t id = psnr_get32(pkt + 1);
            ping_answered(p, id, now_ms());
            if (!via_relay && id && p->direct_ping && (uint32_t)(p->direct_ping - id) < DIRECT_PROBES) {
                p->direct_ok = now_ms();   /* a round trip on direct: both directions work */
                if (p->state == PSNR_PAIR_READY && p->path == PSNR_PAIR_PATH_RELAY) p->path = PSNR_PAIR_PATH_DIRECT;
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

/* Whether a datagram from port, at the peer's IP but not from its learned port, teaches that port: only a hello naming the
 * peer does. The port the server listed for the peer comes first: a hello from it is learned even after another port was
 * learned from the name, and a refusal or another key from it counts. From any other port, only while no port is learned,
 * and only a compatible hello: one that refuses, or carries another version or compat key, decides nothing from a port that
 * is neither learned nor listed (a verdict comes only from the listed port or the relay). */
static int teaches_port(const psnr_pair* p, uint16_t port, const uint8_t* pkt, size_t len)
{
    psnr_peer_hello hello;
    if (len < 1 || pkt[0] != TAG_HELLO || !psnr_peer_hello_parse(pkt, len, &hello)) return 0;
    if (!same_hello_name(p->peer_name, hello.name)) return 0;
    if (port == p->peer_listed_port) return 1;
    if (p->peer_learned) return 0;
    return hello.version == PAIR_VERSION && !(hello.flags & HF_REJECT) &&
           memcmp(hello.key, p->cfg.compat_key, PSNR_PAIR_KEY_LEN) == 0;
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
        on_kit(p, payload, payload_len, 1);
        return;
    }
    if (p->cfg.relay == PSNR_PAIR_RELAY_ONLY || !p->peer_known) return;
    if (memcmp(ip, p->peer_ip, 4) != 0) return;
    if (psnr_is_control(p->rx, n)) return;   /* the peer's PUNCH packets */
    if (!(p->peer_learned && port == p->peer_port)) {
        if (!teaches_port(p, port, p->rx, (size_t)n)) return;   /* only a hello may teach the peer's port */
        p->peer_port = port;
        p->peer_learned = 1;
    }
    on_kit(p, p->rx, n, 0);
}

/* Reads what is waiting; waits for the first datagram up to wait_ms. Stops at a game datagram (left in p->pend_*). */
static void io_once(psnr_pair* p, int wait_ms)
{
    int polled = 0, budget = 64;
    if (p->s == BAD_SOCK) return;
    while (!p->pend_len && budget-- > 0 && p->state != PSNR_PAIR_FAILED) {
        uint8_t ip[4];
        uint16_t port;
        int n = psnr_peer_recvfrom(p->s, p->rx, sizeof(p->rx), ip, &port, polled ? 0 : wait_ms);   /* waits once, for the first */
        if (n < 0) return;
        polled = 1;
        if (n > 0) on_datagram(p, ip, port, (size_t)n);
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

static void on_access_reply(psnr_pair* p, const psnr_msg* m)
{
    if (!psnr_peer_confirm_invite(m, p->code)) { fail(p, PSNR_PAIR_E_REFUSED); return; }
    p->phase = PH_PEER;
}

static void on_room_reply(psnr_pair* p, const psnr_msg* m)
{
    psnr_room_joined rj;
    if (m->type == PSNR_ERROR) {
        uint32_t e = m->len >= 4 ? psnr_get32(m->data) : 0;
        if (!p->host && p->code[0] && e == PSNR_E_NOT_FOUND && p->cfg.room != 0) {
            p->code[0] = 0;   /* a numeric join does not confirm the attempted code */
            send_room_request(p, now_ms());
            return;
        }
        fail(p, map_error(e));
        return;
    }
    if (!psnr_room_joined_parse(m, &rj)) { fail(p, PSNR_PAIR_E_SERVER); return; }
    p->room = rj.room_id;
    if (p->host && !p->cfg.public_room) {
        if (!psnr_peer_host_alone(&rj, p->user)) { fail(p, PSNR_PAIR_E_REFUSED); return; }
        send_access_request(p, now_ms());
        return;
    }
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
    /* A join before confirmation may belong to the initial public room. */
    if (p->phase == PH_ACCESS && m->type == PSNR_MEMBER_JOINED && m->len >= 8 && psnr_get64(m->data) == p->room) {
        fail(p, PSNR_PAIR_E_REFUSED);
        return;
    }
    if (m->type == PSNR_MEMBER_JOINED && p->host && !p->peer_known && p->phase == PH_PEER && m->len > 8) {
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
        if (p->phase == PH_CAPS && m.req == p->room_req && m.req != 0) {
            psnr_caps caps;
            if (!psnr_caps_parse(&m, &caps) || !(caps.bits & PSNR_CAP_ROOM_CODES)) fail(p, PSNR_PAIR_E_REFUSED);
            else { p->phase = PH_PROBE; p->t_phase = now_ms(); }
        } else if (p->phase == PH_ROOM && m.req == p->room_req && m.req != 0) on_room_reply(p, &m);
        else if (p->phase == PH_ACCESS && m.req == p->room_req && m.req != 0) on_access_reply(p, &m);
        else on_push(p, &m);
        psnr_msg_free(&m);
        if (p->state == PSNR_PAIR_FAILED) return;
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
    /* Check on this connection before creating anything. Public hosts and
     * joiners keep the original request sequence, including on old servers. */
    if (p->host && !p->cfg.public_room) {
        p->room_req = psnr_send(p->c, PSNR_GET_CAPS, NULL, 0);
        if (!p->room_req) { fail(p, PSNR_PAIR_E_SERVER); return; }
        p->phase = PH_CAPS;
    } else p->phase = PH_PROBE;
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
    else if (p->code[0]) {   /* code [8], empty member_data blob */
        memcpy(body, p->code, PSNR_PAIR_CODE_LEN);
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
        /* The direct path went silent: the relay carries the link from now on, and direct is still probed to come back. */
        if (p->path == PSNR_PAIR_PATH_DIRECT && p->cfg.relay == PSNR_PAIR_RELAY_FALLBACK && p->relay_avail && !p->server_lost &&
            since(now, p->direct_ok) >= DIRECT_SILENCE_MS) {
            p->path = PSNR_PAIR_PATH_RELAY;
            p->next_ping = now;
        }
        if (now >= p->next_ping) {
            uint8_t ping[PSNR_PEER_PING_LEN];
            uint32_t id = ping_next(p, now);
            psnr_peer_ping_build(ping, id);
            send_on(p, p->path, ping, sizeof(ping));
            if (p->path == PSNR_PAIR_PATH_DIRECT) p->direct_ping = id;
            else if (p->cfg.relay == PSNR_PAIR_RELAY_FALLBACK && peer_addr_ok(p)) {
                /* The probe: a hello, so a peer that has never had a direct datagram from us learns our port, and the ping,
                 * whose pong over direct moves the link back (on_kit). */
                send_hello(p, 0, 1, 0);
                send_direct(p, ping, sizeof(ping));
                p->direct_ping = id;
            }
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
    case PH_CAPS:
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
        uint64_t numeric = 0;
        /* Only the same eight digits can designate both a code and an ID.
         * Never retry a failed invite against an unrelated or stale room. */
        if (psnr_peer_parse_room(p->cfg.code, &numeric, p->code) != PSNR_PEER_ROOM_CODE || p->cfg.room != numeric)
            p->cfg.room = 0;
    }
    if (!p->cfg.host[0] || i == 0 || (!p->host && !p->code[0] && (p->cfg.room == 0 || p->cfg.room > PSNR_ROOM_MAX))) {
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
uint64_t psnr_pair_room(const psnr_pair* p) { return p && p->state != PSNR_PAIR_FAILED && p->phase == PH_PEER ? p->room : 0; }
int psnr_pair_path(const psnr_pair* p) { return p && p->state == PSNR_PAIR_READY ? p->path : PSNR_PAIR_PATH_NONE; }
int psnr_pair_rtt_ms(const psnr_pair* p) { return p ? p->rtt : -1; }

int psnr_pair_measure_rtt(psnr_pair* p, int count, int spacing_ms) { return p ? measure_at(p, count, spacing_ms, now_ms()) : 0; }

int psnr_pair_rtt_samples(const psnr_pair* p, int* out, int max)
{
    int i;
    if (!p) return 0;
    for (i = 0; out && i < max && i < p->n_samples; i++) out[i] = p->samples[i];
    return p->n_samples;
}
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
