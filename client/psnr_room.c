/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * psnr_room.c - see psnr_room.h. One UDP socket and one psnr_client, driven by the caller, and one link per other member.
 * The transport pieces (socket layer, hello, ping, relay send, code parsing) are psnr_peer.c's, shared with the pair kit.
 *
 * Flow: bind the socket, connect (its port is the P2P port), probe the server until it answers, create or join the room, then
 * stay IN_ROOM. Every other member (ROOM_JOINED's member list, MEMBER_JOINED pushes) gets a link: kit hellos on every allowed
 * path until both sides have seen each other's, exactly as in the pair kit (psnr_pair.c), per member. A hello says: "I have
 * seen yours" (ACK), "my link is READY", "refused" (REJECT), the compat key and the name. A link is READY when it has the
 * member's hello and the member has shown it has ours (ACK or READY, or any later kit datagram).
 * Direct datagrams are matched to a member by source address; the first hello from an address not yet learned is matched by
 * the member's IP and, since members behind one NAT share an IP, by its name in the hello (names are unique on the server),
 * and only by that: a hello naming no unlearned member at that IP teaches nothing (learn_source).
 * A member whose entry has no usable address (withheld: IP and port zero) is never sent anything directly; its link relays
 * from the start.
 */
#ifndef _WIN32
#  if !defined(_POSIX_C_SOURCE)
#    define _POSIX_C_SOURCE 200112L   /* clock_gettime, poll, fcntl under -std=c99 */
#  endif
#endif

#include "psnr_room.h"
#include "psnr_peer_internal.h"

#include <stdlib.h>
#include <string.h>

#if PSNR_ROOMKIT_KEY_LEN != PSNR_PEER_KEY_LEN || PSNR_ROOMKIT_CODE_LEN != PSNR_PEER_CODE_LEN
#  error "psnr_room.h and psnr_peer_internal.h disagree on the key or code length"
#endif

#define BUF_SIZE 65536
#define EV_MAX 128
#define HELLO_EVERY_MS 250
#define HELLO_REPLY_MIN_MS 20
#define PING_EVERY_MS 1000
/* Until a link's round trip is measured, more pings follow the one when it comes up this long after it, so a lost ping or answer
 * delays the first measurement by about a tenth of a second rather than a second. Then once a second. As in the pair kit. */
static const unsigned early_ping_ms[] = { 100, 300, 700 };
#define EARLY_PINGS ((int)(sizeof(early_ping_ms) / sizeof(early_ping_ms[0])))
/* A pong measures the round trip if it answers one of our last PING_SLOTS pings on the link: the first and the early ones fit. */
#define PING_SLOTS 4u
/* A linked member on direct: this long without a round trip on the direct path (a pong over direct to one of our pings sent
 * direct) and the link moves to the relay: three ping intervals and half a second for the round trip. */
#define DIRECT_SILENCE_MS (3 * PING_EVERY_MS + 500)
/* A pong over direct proves the path for any of our last DIRECT_PROBES pings sent on it. */
#define DIRECT_PROBES 3u
#define PROBE_EVERY_MS 15000   /* keeps the server's UDP mapping alive (psnr.h) */
#define PROBE_RETRY_MS 250
#define PHASE_WAIT_MS 5000     /* the probe's answer, the room request's reply */
#define PUMP_EVERY_MS 10
#define DEFAULT_FALLBACK_MS 6000
#define DEFAULT_CONNECT_MS 10000
#define DEFAULT_TIMEOUT_MS 30000
#define DEFAULT_MAX_MEMBERS 4
#define DEFAULT_TITLE "ROOM00000_00"

/* PH_ACCESS: the host's room exists and SET_ROOM_ACCESS is out. PH_LIVE: in the room. */
enum { PH_CONNECT, PH_CAPS, PH_PROBE, PH_ROOM, PH_ACCESS, PH_LIVE };

typedef struct {
    int used;
    int link;                            /* PSNR_ROOM_LINK_CONNECTING, _DIRECT, _RELAY or _INCOMPATIBLE */
    uint16_t id;
    uint32_t user;
    char name[PSNR_ONLINE_ID_MAX + 1];
    uint8_t ip[4];
    uint16_t port;                       /* the advertised P2P port, replaced by the learned source port */
    uint16_t adv_port;                   /* the P2P port the server listed for the member */
    int learned;
    int got_hello, peer_acked, direct_seen, ready;
    int sent_relay;                      /* a hello went out on the relay: the member's ACK no longer proves direct works */
    int path;                            /* PSNR_ROOM_LINK_DIRECT or _RELAY once ready */
    int rtt;
    int early;                           /* early pings still to send (EARLY_PINGS when linked, 0 once a round trip is measured) */
    uint32_t ping_id[PING_SLOTS];        /* the pings whose pong measures rtt, by id % PING_SLOTS; 0 once answered */
    uint64_t ping_at[PING_SLOTS];        /* when each went out */
    uint32_t ping_seq;                   /* the last ping id sent; never 0 */
    uint32_t direct_ping;                /* the id of the last ping sent on the direct path, 0 for none */
    uint64_t ping_t;                     /* when the last ping went out */
    uint64_t t_ready;                    /* when the link came up: the early pings count from it */
    uint64_t next_ping, next_hello, last_hello, t_punch;
    uint64_t direct_ok;                  /* ready: the last round trip on the direct path (or the link coming up) */
} member;

struct psnr_room_kit {
    psnr_room_config cfg;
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
    char code[PSNR_ROOMKIT_CODE_LEN + 1];   /* the invite code, "" for none; only psnr_room_code and psnr_room_text give it out */
    uint32_t room_req;
    int probed;
    uint16_t my_id, owner_id;
    int max;                                /* the room's capacity from ROOM_JOINED (the server may lower the host's ask) */
    member m[PSNR_ROOMKIT_MAX_MEMBERS];
    uint8_t punch[PSNR_UDP_PUNCH_LEN];
    uint64_t t_start, t_phase, next_probe, last_pump;
    size_t pend_off, pend_len;              /* a game datagram waiting in rx for psnr_room_recv */
    uint16_t pend_from;
    psnr_room_event ev[EV_MAX];
    int ev_head, ev_count;
    uint8_t rx[BUF_SIZE];
    uint8_t tx[BUF_SIZE];
    uint8_t wrap[BUF_SIZE];
};

#define now_ms psnr_peer_now_ms

const char* psnr_room_error_text(int error)
{
    switch (error) {
    case PSNR_ROOM_E_NONE:         return "no error";
    case PSNR_ROOM_E_ARG:          return "the room's settings are not usable (name, server, room or size)";
    case PSNR_ROOM_E_SERVER:       return "the open-net server is unreachable, did not answer, or the connection was lost";
    case PSNR_ROOM_E_NOT_FOUND:    return "the room was not found";
    case PSNR_ROOM_E_FULL:         return "the room is full";
    case PSNR_ROOM_E_INCOMPATIBLE: return "the open-net server refused the room's compatibility settings";
    case PSNR_ROOM_E_TIMEOUT:      return "the room was not entered in time";
    case PSNR_ROOM_E_NO_RELAY:     return "the open-net server offers no relay";
    case PSNR_ROOM_E_KICKED:       return "the owner removed this player from the room";
    case PSNR_ROOM_E_REFUSED:      return "the open-net server refused the request";
    case PSNR_ROOM_E_NAME_TAKEN:   return "another player on the server has this name";
    case PSNR_ROOM_E_SYSTEM:       return "no socket or out of memory";
    default:                       return "unknown room error";
    }
}

/* ---- config ---------------------------------------------------------------------------------------------------- */

void psnr_room_config_init(psnr_room_config* cfg)
{
    if (!cfg) return;
    memset(cfg, 0, sizeof(*cfg));
    cfg->port = PSNR_DEFAULT_PORT;
    cfg->role = PSNR_ROOM_HOST;
    cfg->relay = PSNR_ROOM_RELAY_FALLBACK;
    cfg->max_members = DEFAULT_MAX_MEMBERS;
    cfg->fallback_ms = DEFAULT_FALLBACK_MS;
    cfg->timeout_ms = DEFAULT_TIMEOUT_MS;
}

int psnr_room_parse_text(const char* text, uint64_t* room, char code[PSNR_ROOMKIT_CODE_LEN + 1])
{
    return psnr_peer_parse_room(text, room, code);   /* PSNR_PEER_ROOM_* equal PSNR_ROOM_TEXT_* */
}

int psnr_room_config_from_env(psnr_room_config* cfg)
{
    const char* text;
    int server, title;
    if (!cfg) return -1;
    psnr_room_config_init(cfg);
    server = psnr_env_server(cfg->host, sizeof(cfg->host), &cfg->port);
    if (server < 0) return -1;
    title = psnr_env_title(cfg->title);
    if (title < 0) return -1;
    text = getenv("PSNR_ROOM");
    if (text && *text) {
        if (psnr_peer_parse_room(text, &cfg->room, cfg->code) == PSNR_PEER_ROOM_INVALID) return -1;
        cfg->role = PSNR_ROOM_JOIN;
    }
    text = getenv("PSNR_PAIR_RELAY");
    if (text && *text) {
        if (strcmp(text, "only") == 0) cfg->relay = PSNR_ROOM_RELAY_ONLY;
        else if (strcmp(text, "direct") == 0) cfg->relay = PSNR_ROOM_DIRECT_ONLY;
        else if (strcmp(text, "fallback") == 0) cfg->relay = PSNR_ROOM_RELAY_FALLBACK;
        else return -1;
    }
    text = getenv("PSNR_ROOM_MAX");
    if (text && *text) {
        char* end = NULL;
        long n = strtol(text, &end, 10);
        if (end == text || *end != 0 || n < 2 || n > PSNR_ROOMKIT_MAX_MEMBERS) return -1;
        cfg->max_members = (int)n;
    }
    return server == 1 ? 1 : 0;
}

/* ---- events and members ---------------------------------------------------------------------------------------- */

static void push_event(psnr_room_kit* r, int type, uint16_t id, const char* name, int path, int reason)
{
    psnr_room_event* e;
    if (r->ev_count == EV_MAX) { r->ev_head = (r->ev_head + 1) % EV_MAX; r->ev_count--; }   /* drop the oldest */
    e = &r->ev[(r->ev_head + r->ev_count) % EV_MAX];
    r->ev_count++;
    memset(e, 0, sizeof(*e));
    e->type = type;
    e->member_id = id;
    if (name) {   /* e was zeroed above, so the copy stays terminated */
        size_t i;
        for (i = 0; i + 1 < sizeof(e->name) && name[i]; i++) e->name[i] = name[i];
    }
    e->path = path;
    e->reason = reason;
}

int psnr_room_next_event(psnr_room_kit* r, psnr_room_event* ev)
{
    if (!r || !ev || r->ev_count == 0) return 0;
    *ev = r->ev[r->ev_head];
    r->ev_head = (r->ev_head + 1) % EV_MAX;
    r->ev_count--;
    return 1;
}

static member* find_id(psnr_room_kit* r, uint16_t id)
{
    int i;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) if (r->m[i].used && r->m[i].id == id) return &r->m[i];
    return NULL;
}

static member* find_user(psnr_room_kit* r, uint32_t user)
{
    int i;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) if (r->m[i].used && r->m[i].user == user) return &r->m[i];
    return NULL;
}

static void add_member(psnr_room_kit* r, const psnr_member* mb)
{
    member* m;
    int i;
    if (mb->member_id == r->my_id || mb->user_id == r->user || find_id(r, mb->member_id)) return;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS && r->m[i].used; i++) {}
    /* Full only in a room another client made larger than PSNR_ROOMKIT_MAX_MEMBERS (a kit host never does): the extra
     * member gets no link and no event. */
    if (i == PSNR_ROOMKIT_MAX_MEMBERS) return;
    m = &r->m[i];
    memset(m, 0, sizeof(*m));
    m->used = 1;
    m->link = PSNR_ROOM_LINK_CONNECTING;
    m->id = mb->member_id;
    m->user = mb->user_id;
    memcpy(m->name, mb->online_id, sizeof(m->name));
    m->name[sizeof(m->name) - 1] = 0;
    memcpy(m->ip, mb->ip, 4);
    m->port = m->adv_port = mb->p2p_port;
    m->rtt = -1;
    m->t_punch = now_ms();
    push_event(r, PSNR_ROOM_EV_MEMBER_JOINED, m->id, m->name, 0, 0);
}

/* ---- sending --------------------------------------------------------------------------------------------------- */

static int addr_ok(const member* m)
{
    return m->port != 0 && (m->ip[0] | m->ip[1] | m->ip[2] | m->ip[3]) != 0;
}

static int send_direct(psnr_room_kit* r, const member* m, const uint8_t* buf, size_t n)
{
    if (!addr_ok(m)) return -1;   /* a withheld address (all zero): never a datagram to 0.0.0.0 */
    return psnr_peer_sendto(r->s, m->ip, m->port, buf, n);
}

static int send_relay(psnr_room_kit* r, const member* m, const uint8_t* buf, size_t n)
{
    if (!r->relay_avail) return -1;
    return psnr_peer_send_relay(r->c, r->s, r->server_ip, r->server_port, m->user, buf, n, r->wrap, sizeof(r->wrap));
}

static int send_on(psnr_room_kit* r, const member* m, int path, const uint8_t* buf, size_t n)
{
    return path == PSNR_ROOM_LINK_RELAY ? send_relay(r, m, buf, n) : send_direct(r, m, buf, n);
}

/* ---- state ----------------------------------------------------------------------------------------------------- */

static void fail(psnr_room_kit* r, int error)
{
    if (r->state == PSNR_ROOM_FAILED) return;
    if (r->phase == PH_LIVE) {
        push_event(r, PSNR_ROOM_EV_ROOM_CLOSED, 0, NULL, 0, error);
        /* Events own their data. Keep the history, retire the live roster. */
        memset(r->m, 0, sizeof(r->m));
        r->code[0] = 0;
    }
    r->state = PSNR_ROOM_FAILED;
    r->error = error;
    /* A caller may keep the failed handle for diagnostics. End pending admission
     * now, even if CREATE_ROOM succeeded but its reply or access change was lost. */
    if (r->phase != PH_LIVE) {
        psnr_close(r->c);
        r->c = NULL;
    }
}

/* Once the server is lost, nobody can tell this kit that a member left: a member leaves the room here instead, with reason
 * PSNR_ROOM_E_SERVER. With no member left the room is over, as it was before 0.19 for any server loss. */
static void lose_member(psnr_room_kit* r, member* m)
{
    int i;
    push_event(r, PSNR_ROOM_EV_MEMBER_LEFT, m->id, m->name, 0, PSNR_ROOM_E_SERVER);
    m->used = 0;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) if (r->m[i].used) return;
    fail(r, PSNR_ROOM_E_SERVER);
}

/* The server connection was lost in a live room. Direct links that are up stay: the match goes on between them, with no new
 * members, no relay and no owner changes (PSNR_ROOM_EV_SERVER_LOST). Links on the relay, and links not up yet, are gone. */
static void server_gone(psnr_room_kit* r)
{
    int i, kept = 0;
    r->server_lost = 1;
    r->relay_avail = 0;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (m->used && m->ready && m->path == PSNR_ROOM_LINK_DIRECT) kept++;
    }
    if (!kept) { fail(r, PSNR_ROOM_E_SERVER); return; }
    push_event(r, PSNR_ROOM_EV_SERVER_LOST, 0, NULL, 0, PSNR_ROOM_E_SERVER);
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (m->used && !(m->ready && m->path == PSNR_ROOM_LINK_DIRECT)) lose_member(r, m);
    }
}

static int relay_active(const psnr_room_kit* r, const member* m, uint64_t now)
{
    if (r->cfg.relay == PSNR_ROOM_DIRECT_ONLY || !r->relay_avail) return 0;
    if (!addr_ok(m)) return 1;   /* nothing to punch (a withheld address): relay at once rather than after fallback_ms */
    return r->cfg.relay == PSNR_ROOM_RELAY_ONLY || since(now, m->t_punch) >= (uint64_t)r->cfg.fallback_ms;
}

static void send_hello(psnr_room_kit* r, member* m, unsigned flags, int direct, int relay)
{
    uint8_t h[PSNR_PEER_HELLO_LEN];
    psnr_peer_hello_build(h, flags | (m->got_hello ? PSNR_PEER_HF_ACK : 0u) | (m->ready ? PSNR_PEER_HF_READY : 0u),
                          r->cfg.compat_key, r->cfg.name);
    if (direct) send_direct(r, m, h, sizeof(h));
    if (relay) { send_relay(r, m, h, sizeof(h)); m->sent_relay = 1; }
    m->last_hello = now_ms();
}

/* every path that is allowed right now */
static void send_hello_all(psnr_room_kit* r, member* m, unsigned flags)
{
    send_hello(r, m, flags, r->cfg.relay != PSNR_ROOM_RELAY_ONLY, relay_active(r, m, now_ms()));
}

static void maybe_ready(psnr_room_kit* r, member* m)
{
    if (m->ready || m->link == PSNR_ROOM_LINK_INCOMPATIBLE) return;
    if (!m->got_hello || !m->peer_acked) return;
    m->ready = 1;
    /* Direct only if both directions are known to work: the member's hello came direct, and its ACK can only be for a hello
     * we sent direct (none went on the relay). Otherwise the relay, and the direct probe in live_tick moves the link to direct
     * once a round trip proves it. */
    m->path = m->direct_seen && !m->sent_relay ? PSNR_ROOM_LINK_DIRECT : PSNR_ROOM_LINK_RELAY;
    m->link = m->path;
    m->direct_ok = m->t_ready = now_ms();
    m->next_ping = 0;   /* the first ping goes out at once, the early ones after it */
    m->early = EARLY_PINGS;
    push_event(r, PSNR_ROOM_EV_MEMBER_LINKED, m->id, m->name, m->path, 0);
    send_hello_all(r, m, 0);   /* carries READY: the member needs no more from us */
}

/* ---- pings ----------------------------------------------------------------------------------------------------- */

/* When the ping after one sent at now is due: the next early ping still ahead while no round trip is measured (an early ping
 * whose time passed while the game did not call the kit is skipped, not sent late), then once a second. */
static uint64_t ping_after(member* m, uint64_t now)
{
    while (m->early > 0) {
        uint64_t at = m->t_ready + early_ping_ms[EARLY_PINGS - m->early--];
        if (at > now) return at;
    }
    return now + PING_EVERY_MS;
}

/* A new ping id on the link, remembered with its send time; the ping after it is scheduled. */
static uint32_t ping_next(member* m, uint64_t now)
{
    if (++m->ping_seq == 0) m->ping_seq = 1;
    m->ping_id[m->ping_seq % PING_SLOTS] = m->ping_seq;
    m->ping_at[m->ping_seq % PING_SLOTS] = now;
    m->ping_t = now;
    m->next_ping = ping_after(m, now);
    return m->ping_seq;
}

/* A pong to one of our last PING_SLOTS pings measures the link's round trip. The first measurement ends the early pings. */
static void ping_answered(member* m, uint32_t id, uint64_t now)
{
    uint64_t d;
    if (!id || m->ping_id[id % PING_SLOTS] != id) return;
    m->ping_id[id % PING_SLOTS] = 0;
    d = since(now, m->ping_at[id % PING_SLOTS]);
    m->rtt = d > 60000u ? 60000 : (int)d;
    if (m->early) {
        m->early = 0;
        m->next_ping = m->ping_t + PING_EVERY_MS;
    }
}

static void incompatible(psnr_room_kit* r, member* m, int why, int tell)
{
    int i;
    if (m->link == PSNR_ROOM_LINK_INCOMPATIBLE) return;
    if (tell) for (i = 0; i < 3; i++) send_hello_all(r, m, PSNR_PEER_HF_REJECT);
    m->link = PSNR_ROOM_LINK_INCOMPATIBLE;
    m->ready = 0;
    push_event(r, PSNR_ROOM_EV_MEMBER_INCOMPATIBLE, m->id, m->name, 0, why);
}

/* A linked member's path changes: the link follows it, and the game hears of it (PSNR_ROOM_EV_MEMBER_PATH). */
static void set_path(psnr_room_kit* r, member* m, int path)
{
    if (!m->ready || m->path == path) return;
    m->path = path;
    m->link = path;
    push_event(r, PSNR_ROOM_EV_MEMBER_PATH, m->id, m->name, path, 0);
}

/* ---- incoming datagrams ----------------------------------------------------------------------------------------- */

/* Whether a roster name reads as hello_name in a hello: psnr_peer_hello_parse keeps printable ASCII and turns any other byte
 * into '?', so a UTF-8 name arrives with a '?' per byte. */
static int same_hello_name(const char* roster, const char* hello_name)
{
    size_t i;
    for (i = 0; i < PSNR_ONLINE_ID_MAX && roster[i]; i++) {
        unsigned char ch = (unsigned char)roster[i];
        if (hello_name[i] != ((ch >= 0x20 && ch < 0x7F) ? (char)ch : '?')) return 0;
    }
    return hello_name[i] == 0;
}

static void on_hello(psnr_room_kit* r, member* m, const uint8_t* pkt, size_t len, int via_relay)
{
    psnr_peer_hello hello;
    unsigned flags;
    if (!psnr_peer_hello_parse(pkt, len, &hello)) return;
    if (!via_relay && !same_hello_name(m->name, hello.name)) return;   /* from this member's port, but not in its name */
    flags = hello.flags;
    if ((flags & PSNR_PEER_HF_REJECT) || hello.version != PSNR_PEER_VERSION ||
        memcmp(hello.key, r->cfg.compat_key, PSNR_ROOMKIT_KEY_LEN) != 0) {
        /* A verdict comes only from the port the server listed for the member, or through the relay: never from a port
         * learned from the name alone, which the listed port may still replace. */
        if (!via_relay && m->port != m->adv_port) return;
        if (flags & PSNR_PEER_HF_REJECT) incompatible(r, m, PSNR_ROOM_WHY_REFUSED, 0);
        else incompatible(r, m, PSNR_ROOM_WHY_KEY, 1);
        return;
    }
    if (!via_relay) m->direct_seen = 1;   /* proves only that the member reaches us: see the pong in on_kit */
    m->got_hello = 1;
    if (flags & (PSNR_PEER_HF_ACK | PSNR_PEER_HF_READY)) m->peer_acked = 1;
    if (!(flags & PSNR_PEER_HF_READY) && since(now_ms(), m->last_hello) >= HELLO_REPLY_MIN_MS)
        send_hello(r, m, 0, via_relay ? 0 : 1, via_relay ? 1 : 0);   /* answer on the path it came by */
    maybe_ready(r, m);
}

/* pkt points into r->rx. */
static void on_kit(psnr_room_kit* r, member* m, const uint8_t* pkt, size_t len, int via_relay)
{
    if (len < 1 || m->link == PSNR_ROOM_LINK_INCOMPATIBLE) return;
    switch (pkt[0]) {
    case PSNR_PEER_TAG_HELLO:
        on_hello(r, m, pkt, len, via_relay);
        break;
    case PSNR_PEER_TAG_PING:
    case PSNR_PEER_TAG_PONG:
    case PSNR_PEER_TAG_DATA:
        if (!m->got_hello) return;
        if (!via_relay) m->direct_seen = 1;
        m->peer_acked = 1;   /* only a READY member sends these */
        maybe_ready(r, m);
        if (pkt[0] == PSNR_PEER_TAG_PING && len == PSNR_PEER_PING_LEN) {
            uint8_t pong[PSNR_PEER_PING_LEN];
            psnr_peer_pong_from_ping(pong, pkt);
            send_on(r, m, via_relay ? PSNR_ROOM_LINK_RELAY : PSNR_ROOM_LINK_DIRECT, pong, sizeof(pong));
        } else if (pkt[0] == PSNR_PEER_TAG_PONG && len == PSNR_PEER_PING_LEN) {
            uint32_t id = psnr_get32(pkt + 1);
            ping_answered(m, id, now_ms());
            if (!via_relay && id && m->direct_ping && (uint32_t)(m->direct_ping - id) < DIRECT_PROBES) {
                m->direct_ok = now_ms();   /* a round trip on direct: both directions work */
                set_path(r, m, PSNR_ROOM_LINK_DIRECT);
            }
        } else if (pkt[0] == PSNR_PEER_TAG_DATA && len >= 2 && m->ready && !r->pend_len) {
            r->pend_off = (size_t)(pkt - r->rx) + 1;
            r->pend_len = len - 1;
            r->pend_from = m->id;
        }
        break;
    default:
        break;
    }
}

/* A hello from the port the server listed for a member (its advertised P2P port) at that member's IP, naming it: that
 * member, or NULL. The listed port comes first: it is learned even after another port was learned from the name alone, and
 * then no other port replaces it. A refusal or another key from it counts (on_hello). Two entries that both
 * match (one player reconnecting) are ambiguous: NULL, until one leaves. */
static member* listed_source(psnr_room_kit* r, const uint8_t ip[4], uint16_t port, const uint8_t* pkt, size_t len)
{
    psnr_peer_hello hello;
    member* found = NULL;
    int i, count = 0;
    if (len < 1 || pkt[0] != PSNR_PEER_TAG_HELLO || !psnr_peer_hello_parse(pkt, len, &hello)) return NULL;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (!m->used || m->adv_port != port || memcmp(m->ip, ip, 4) != 0 ||
            !same_hello_name(m->name, hello.name)) continue;
        found = m;
        count++;
    }
    if (count != 1) return NULL;
    found->port = port;
    found->learned = 1;
    return found;
}

/* The first hello from an address no member has learned: the member it names at that IP, or NULL. Only the name decides,
 * never "the one member left at that IP": a hello from a member not yet in this side's roster (its JOINED still on the way)
 * would otherwise teach its port to someone else, and its datagrams would be delivered as theirs for the session. A hello
 * that names nobody, or two members whose names read the same in a hello, teaches nothing; the sender's hellos repeat, and
 * a link that never learns relays as usual. Only a compatible hello teaches: one that refuses, or carries another version
 * or compat key, from a port that is neither learned nor listed decides nothing (a verdict comes only from the listed
 * port or the relay). */
static member* learn_source(psnr_room_kit* r, const uint8_t ip[4], uint16_t port, const uint8_t* pkt, size_t len)
{
    psnr_peer_hello hello;
    member* by_name = NULL;
    int i, count = 0;
    if (len < 1 || pkt[0] != PSNR_PEER_TAG_HELLO || !psnr_peer_hello_parse(pkt, len, &hello)) return NULL;
    if ((hello.flags & PSNR_PEER_HF_REJECT) || hello.version != PSNR_PEER_VERSION ||
        memcmp(hello.key, r->cfg.compat_key, PSNR_ROOMKIT_KEY_LEN) != 0) return NULL;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (!m->used || m->learned || memcmp(m->ip, ip, 4) != 0 || !same_hello_name(m->name, hello.name)) continue;
        by_name = m;
        count++;
    }
    if (count != 1) return NULL;
    by_name->port = port;
    by_name->learned = 1;
    return by_name;
}

static void on_datagram(psnr_room_kit* r, const uint8_t ip[4], uint16_t port, size_t n)
{
    int i;
    if (!r->c) return;
    if (memcmp(ip, r->server_ip, 4) == 0 && port == r->server_port) {
        uint8_t pip[4];
        uint16_t pport;
        const uint8_t* payload;
        size_t payload_len;
        uint32_t from;
        member* m;
        if (psnr_probe_reply(r->rx, n, pip, &pport)) { r->probed = 1; return; }
        if (r->cfg.relay == PSNR_ROOM_DIRECT_ONLY) return;
        if (!psnr_relay_unwrap_from(r->c, ip, port, r->rx, n, &from, &payload, &payload_len)) return;
        m = find_user(r, from);
        if (m) on_kit(r, m, payload, payload_len, 1);
        return;
    }
    if (r->cfg.relay == PSNR_ROOM_RELAY_ONLY || r->phase != PH_LIVE) return;
    if (psnr_is_control(r->rx, n)) return;   /* a member's PUNCH packets */
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (m->used && m->learned && m->port == port && memcmp(m->ip, ip, 4) == 0) { on_kit(r, m, r->rx, n, 0); return; }
    }
    {
        member* m = listed_source(r, ip, port, r->rx, n);   /* only a hello may teach a member's port: the listed one first */
        if (!m) m = learn_source(r, ip, port, r->rx, n);
        if (m) on_kit(r, m, r->rx, n, 0);
    }
}

/* Reads what is waiting; waits for the first datagram up to wait_ms. Stops at a game datagram (left in r->pend_*). */
static void io_once(psnr_room_kit* r, int wait_ms)
{
    int polled = 0, budget = 64;
    if (r->s == BAD_SOCK) return;
    while (!r->pend_len && budget-- > 0 && r->state != PSNR_ROOM_FAILED) {
        uint8_t ip[4];
        uint16_t port;
        int n = psnr_peer_recvfrom(r->s, r->rx, sizeof(r->rx), ip, &port, polled ? 0 : wait_ms);   /* waits once, for the first */
        if (n < 0) return;
        polled = 1;
        if (n > 0) on_datagram(r, ip, port, (size_t)n);
    }
}

/* ---- the server connection ---------------------------------------------------------------------------------------- */

static int map_error(uint32_t code)
{
    switch (code) {
    case PSNR_E_NOT_FOUND:    return PSNR_ROOM_E_NOT_FOUND;
    case PSNR_E_ROOM_FULL:    return PSNR_ROOM_E_FULL;
    case PSNR_E_INCOMPATIBLE: return PSNR_ROOM_E_INCOMPATIBLE;
    case PSNR_E_NAME_TAKEN:   return PSNR_ROOM_E_NAME_TAKEN;
    default:                  return PSNR_ROOM_E_REFUSED;
    }
}

static void send_room_request(psnr_room_kit* r, uint64_t now);

static void enter_live(psnr_room_kit* r)
{
    r->phase = PH_LIVE;
    r->state = PSNR_ROOM_IN_ROOM;
}

/* The host's room exists: ask for an invite-only room. */
static void send_access_request(psnr_room_kit* r, uint64_t now)
{
    uint8_t body[9];
    psnr_put64(body, r->room);
    body[8] = 1;   /* mode 1: invite-only */
    r->room_req = psnr_send(r->c, PSNR_SET_ROOM_ACCESS, body, sizeof(body));
    if (!r->room_req) { fail(r, PSNR_ROOM_E_SERVER); return; }
    r->phase = PH_ACCESS;
    r->t_phase = now;
}

static void on_access_reply(psnr_room_kit* r, const psnr_msg* m)
{
    if (!psnr_peer_confirm_invite(m, r->code)) { fail(r, PSNR_ROOM_E_REFUSED); return; }
    enter_live(r);
}

static void on_room_reply(psnr_room_kit* r, const psnr_msg* m)
{
    psnr_room_joined rj;
    if (m->type == PSNR_ERROR) {
        uint32_t e = m->len >= 4 ? psnr_get32(m->data) : 0;
        if (!r->host && r->code[0] && e == PSNR_E_NOT_FOUND && r->cfg.room != 0) {
            r->code[0] = 0;   /* a numeric join does not confirm the attempted code */
            send_room_request(r, now_ms());
            return;
        }
        fail(r, map_error(e));
        return;
    }
    if (!psnr_room_joined_parse(m, &rj)) { fail(r, PSNR_ROOM_E_SERVER); return; }
    r->room = rj.room_id;
    r->my_id = rj.my_member;
    r->owner_id = rj.owner;
    r->max = rj.max;
    if (r->host && !r->cfg.public_room) {
        if (!psnr_peer_host_alone(&rj, r->user)) { fail(r, PSNR_ROOM_E_REFUSED); return; }
        send_access_request(r, now_ms());
        return;
    }
    enter_live(r);
    {
        psnr_cursor cur = rj.members;
        psnr_member mb;
        while (psnr_member_next(&cur, &mb)) add_member(r, &mb);
    }
}

static void on_push(psnr_room_kit* r, const psnr_msg* m)
{
    /* A join before confirmation may belong to the initial public room. */
    if (r->phase == PH_ACCESS && m->type == PSNR_MEMBER_JOINED && m->len >= 8 && psnr_get64(m->data) == r->room) {
        fail(r, PSNR_ROOM_E_REFUSED);
        return;
    }
    if (r->phase != PH_LIVE && r->phase != PH_ACCESS) return;
    if (m->type == PSNR_MEMBER_JOINED && m->len > 8) {
        psnr_member mb;
        if (psnr_get64(m->data) == r->room && psnr_member_parse(m->data + 8, m->len - 8, &mb, NULL)) add_member(r, &mb);
    } else if (m->type == PSNR_MEMBER_LEFT && m->len >= 12) {
        if (psnr_get64(m->data) == r->room) {
            uint16_t id = psnr_get16(m->data + 8);
            uint16_t owner = psnr_get16(m->data + 10);
            member* mem = find_id(r, id);
            if (mem) {
                push_event(r, PSNR_ROOM_EV_MEMBER_LEFT, mem->id, mem->name, 0, 0);
                mem->used = 0;
            }
            if (owner != 0 && owner != r->owner_id) {
                const member* o = find_id(r, owner);
                r->owner_id = owner;
                push_event(r, PSNR_ROOM_EV_OWNER_CHANGED, owner, o ? o->name : NULL, 0, 0);
            }
        }
    } else if (m->type == PSNR_KICKED && m->len >= 8) {
        if (psnr_get64(m->data) == r->room) fail(r, PSNR_ROOM_E_KICKED);
    }
}

static void pump(psnr_room_kit* r, uint64_t now)
{
    int i;
    if (!r->c || r->server_lost || since(now, r->last_pump) < PUMP_EVERY_MS) return;
    r->last_pump = now;
    for (i = 0; i < 64; i++) {   /* a flood of pushes cannot hold the caller here */
        psnr_msg m;
        int k = psnr_poll(r->c, &m);
        if (k == 0) return;
        if (k < 0) {
            if (r->phase == PH_LIVE) server_gone(r);
            else { r->server_lost = 1; fail(r, PSNR_ROOM_E_SERVER); }
            return;
        }
        if (r->phase == PH_CAPS && m.req == r->room_req && m.req != 0) {
            psnr_caps caps;
            if (!psnr_caps_parse(&m, &caps) || !(caps.bits & PSNR_CAP_ROOM_CODES)) fail(r, PSNR_ROOM_E_REFUSED);
            else { r->phase = PH_PROBE; r->t_phase = now_ms(); }
        } else if (r->phase == PH_ROOM && m.req == r->room_req && m.req != 0) on_room_reply(r, &m);
        else if (r->phase == PH_ACCESS && m.req == r->room_req && m.req != 0) on_access_reply(r, &m);
        else on_push(r, &m);
        psnr_msg_free(&m);
        if (r->state == PSNR_ROOM_FAILED) return;
    }
}

/* One blocking call: the TCP connect and HELLO. cap >= 0 is the caller's own budget (psnr_room_wait). */
static void do_connect(psnr_room_kit* r, uint64_t now, int cap)
{
    uint8_t pub[4];
    int full = r->cfg.connect_ms > 0 ? r->cfg.connect_ms : DEFAULT_CONNECT_MS;
    int budget = full;
    int soft = 0;
    uint64_t left = (uint64_t)r->cfg.timeout_ms - since(now, r->t_start);   /* positive: the overall check ran */
    if (cap >= 0 && cap < budget) { budget = cap; soft = 1; }
    if ((uint64_t)budget > left) { budget = (int)left; soft = 0; }
    if (budget < 1) budget = 1;
    r->c = psnr_connect_timeout(r->cfg.host, r->cfg.port, r->cfg.title, r->cfg.name, r->local_port, &r->user, pub, budget);
    if (!r->c) {
        int code = psnr_connect_error();
        if (code == 0 && soft && now_ms() - now + 1 >= (uint64_t)budget) return;   /* out of the caller's time, not ours: retry */
        fail(r, code == PSNR_E_NAME_TAKEN ? PSNR_ROOM_E_NAME_TAKEN : code != 0 ? PSNR_ROOM_E_REFUSED : PSNR_ROOM_E_SERVER);
        return;
    }
    if (r->cfg.server_key[0]) {   /* before CREATE_ROOM or the join, so the server matches rooms by it */
        uint64_t spent = since(now_ms(), r->t_start);
        uint64_t rest = spent < (uint64_t)r->cfg.timeout_ms ? (uint64_t)r->cfg.timeout_ms - spent : 1;   /* at least 1 */
        int rc = psnr_set_compat_key(r->c, r->cfg.server_key, (uint64_t)full < rest ? full : (int)rest);
        if (rc != 0 && rc != (int)PSNR_E_BAD_REQUEST) {   /* BAD_REQUEST: a server from before compat keys, which does not filter */
            fail(r, rc > 0 ? map_error((uint32_t)rc) : PSNR_ROOM_E_SERVER);
            return;
        }
    }
    psnr_report_rtt(r->c, 1);
    psnr_server_addr(r->c, r->server_ip, &r->server_port);
    /* HELLO advertises a path to try. A pass requirement can still prevent a link. */
    r->relay_avail = psnr_relay_available(r->c) != 0;
    psnr_punch_packet(r->c, r->punch);
    if (r->cfg.relay == PSNR_ROOM_RELAY_ONLY && !r->relay_avail) { fail(r, PSNR_ROOM_E_NO_RELAY); return; }
    /* Check on this connection before creating anything. Public hosts and
     * joiners keep the original request sequence, including on old servers. */
    if (r->host && !r->cfg.public_room) {
        r->room_req = psnr_send(r->c, PSNR_GET_CAPS, NULL, 0);
        if (!r->room_req) { fail(r, PSNR_ROOM_E_SERVER); return; }
        r->phase = PH_CAPS;
    } else r->phase = PH_PROBE;
    r->t_phase = now_ms();
    r->next_probe = 0;
}

/* PROBE: "PSNR" 01 | user u32 | token u32 | local_ip [4]. Relay only: the local address is left out (zero), so the server has
 * no LAN address of this player to hand to members on its network: a relay-only player sends nothing direct, so the server
 * has no reason to learn its LAN address. */
static void send_probe(psnr_room_kit* r)
{
    uint8_t pkt[PSNR_UDP_PROBE_LEN];
    psnr_probe_packet(r->c, pkt);
    if (r->cfg.relay == PSNR_ROOM_RELAY_ONLY) memset(pkt + 13, 0, 4);
    psnr_peer_sendto(r->s, r->server_ip, r->server_port, pkt, sizeof(pkt));
}

static void send_room_request(psnr_room_kit* r, uint64_t now)
{
    uint8_t body[11];
    uint32_t len;
    uint8_t type;
    memset(body, 0, sizeof(body));
    if (r->host) { body[0] = (uint8_t)r->cfg.max_members; len = 11; type = PSNR_CREATE_ROOM; }   /* flags 0, empty blobs */
    else if (r->code[0]) {   /* code [8], empty member_data blob */
        memcpy(body, r->code, PSNR_ROOMKIT_CODE_LEN);
        len = 10; type = PSNR_JOIN_BY_CODE;
    } else { psnr_put64(body, r->cfg.room); len = 10; type = PSNR_JOIN_ROOM; }   /* room_id u64, empty member_data blob */
    r->room_req = psnr_send(r->c, type, body, len);
    if (!r->room_req) { fail(r, PSNR_ROOM_E_SERVER); return; }
    r->phase = PH_ROOM;
    r->t_phase = now;
}

static void live_tick(psnr_room_kit* r, uint64_t now)
{
    int i;
    if (!r->server_lost && now >= r->next_probe) { send_probe(r); r->next_probe = now + PROBE_EVERY_MS; }
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (!m->used || m->link == PSNR_ROOM_LINK_INCOMPATIBLE) continue;
        if (m->ready) {
            /* No server: a direct path that went silent is a member that left (or lost its network). */
            if (r->server_lost && since(now, m->direct_ok) >= DIRECT_SILENCE_MS) {
                lose_member(r, m);
                if (r->state == PSNR_ROOM_FAILED) return;
                continue;
            }
            /* The direct path went silent: the relay carries the link from now on, and direct is still probed to come back. */
            if (m->path == PSNR_ROOM_LINK_DIRECT && r->cfg.relay == PSNR_ROOM_RELAY_FALLBACK && r->relay_avail &&
                since(now, m->direct_ok) >= DIRECT_SILENCE_MS) {
                set_path(r, m, PSNR_ROOM_LINK_RELAY);
                m->next_ping = now;
            }
            if (now >= m->next_ping) {
                uint8_t ping[PSNR_PEER_PING_LEN];
                uint32_t id = ping_next(m, now);
                psnr_peer_ping_build(ping, id);
                send_on(r, m, m->path, ping, sizeof(ping));
                if (m->path == PSNR_ROOM_LINK_DIRECT) m->direct_ping = id;
                else if (r->cfg.relay == PSNR_ROOM_RELAY_FALLBACK && addr_ok(m)) {
                    /* The probe: a hello, so a member that has never had a direct datagram from us learns our port, and the
                     * ping, whose pong over direct moves the link back (on_kit). */
                    send_hello(r, m, 0, 1, 0);
                    send_direct(r, m, ping, sizeof(ping));
                    m->direct_ping = id;
                }
            }
            continue;
        }
        if (now >= m->next_hello) {
            m->next_hello = now + HELLO_EVERY_MS;
            if (r->cfg.relay != PSNR_ROOM_RELAY_ONLY) send_direct(r, m, r->punch, sizeof(r->punch));   /* opens this side's router */
            send_hello_all(r, m, 0);
        }
    }
}

/* The timed work: nothing here waits, except the one connect. */
static void advance(psnr_room_kit* r, int cap)
{
    uint64_t now;
    if (r->state == PSNR_ROOM_FAILED) return;
    now = now_ms();
    if (r->phase != PH_LIVE && since(now, r->t_start) >= (uint64_t)r->cfg.timeout_ms) {
        fail(r, r->phase <= PH_PROBE ? PSNR_ROOM_E_SERVER : PSNR_ROOM_E_TIMEOUT);
        return;
    }
    if (r->phase == PH_CONNECT) {
        do_connect(r, now, cap);
        now = now_ms();
        if (r->phase == PH_CONNECT) return;
    }
    if (r->state == PSNR_ROOM_FAILED) return;
    pump(r, now);
    if (r->state == PSNR_ROOM_FAILED) return;
    now = now_ms();   /* pump may have stamped a link's t_punch or t_phase after the read above */
    switch (r->phase) {
    case PH_PROBE:
        if (r->probed) { send_room_request(r, now); break; }
        if (since(now, r->t_phase) >= PHASE_WAIT_MS) { fail(r, PSNR_ROOM_E_SERVER); break; }
        if (now >= r->next_probe) { send_probe(r); r->next_probe = now + PROBE_RETRY_MS; }
        break;
    case PH_CAPS:
    case PH_ROOM:
    case PH_ACCESS:
        if (since(now, r->t_phase) >= PHASE_WAIT_MS) fail(r, PSNR_ROOM_E_SERVER);
        break;
    case PH_LIVE:
        live_tick(r, now);
        break;
    default:
        break;
    }
}

/* live: once IN_ROOM, keep going until the time is up, an event is waiting or a game datagram has arrived. */
static int step_impl(psnr_room_kit* r, int timeout_ms, int cap, int live)
{
    uint64_t end;
    if (!r) return PSNR_ROOM_FAILED;
    end = now_ms() + (timeout_ms > 0 ? (uint64_t)timeout_ms : 0);
    for (;;) {
        uint64_t now;
        int left;
        advance(r, cap);
        if (r->state == PSNR_ROOM_FAILED) break;
        if (r->state == PSNR_ROOM_IN_ROOM && !live) break;
        now = now_ms();
        left = end > now ? (int)(end - now) : 0;
        if (r->phase != PH_CONNECT) io_once(r, left > 25 ? 25 : left);
        if (r->pend_len || r->ev_count > 0) break;
        if (left <= 0) break;
    }
    return r->state;
}

/* ---- public ---------------------------------------------------------------------------------------------------- */

psnr_room_kit* psnr_room_start(const psnr_room_config* cfg)
{
    psnr_room_kit* r;
    size_t i;
    if (!cfg) return NULL;
    r = (psnr_room_kit*)calloc(1, sizeof(*r));
    if (!r) return NULL;
    r->cfg = *cfg;
    r->cfg.host[sizeof(r->cfg.host) - 1] = 0;
    r->cfg.title[sizeof(r->cfg.title) - 1] = 0;
    r->cfg.name[sizeof(r->cfg.name) - 1] = 0;
    r->cfg.code[sizeof(r->cfg.code) - 1] = 0;
    r->cfg.server_key[sizeof(r->cfg.server_key) - 1] = 0;
    r->s = BAD_SOCK;
    r->host = cfg->role != PSNR_ROOM_JOIN;
    r->state = PSNR_ROOM_CONNECTING_SERVER;
    r->phase = PH_CONNECT;
    r->t_start = now_ms();
    if (!r->cfg.port) r->cfg.port = PSNR_DEFAULT_PORT;
    if (!r->cfg.title[0]) memcpy(r->cfg.title, DEFAULT_TITLE, sizeof(DEFAULT_TITLE));
    if (r->cfg.fallback_ms <= 0) r->cfg.fallback_ms = DEFAULT_FALLBACK_MS;
    if (r->cfg.timeout_ms <= 0) r->cfg.timeout_ms = DEFAULT_TIMEOUT_MS;
    if (r->cfg.max_members == 0) r->cfg.max_members = DEFAULT_MAX_MEMBERS;
    if (r->cfg.relay != PSNR_ROOM_RELAY_ONLY && r->cfg.relay != PSNR_ROOM_DIRECT_ONLY) r->cfg.relay = PSNR_ROOM_RELAY_FALLBACK;
    r->cfg.public_room = r->cfg.public_room != 0;
    for (i = 0; r->cfg.server_key[i]; i++) {
        unsigned char ch = (unsigned char)r->cfg.server_key[i];
        if (ch < 0x21 || ch > 0x7E) { fail(r, PSNR_ROOM_E_ARG); return r; }   /* psnr_set_compat_key's rule */
    }
    for (i = 0; i < sizeof(r->cfg.name) - 1 && r->cfg.name[i]; i++) {}
    if (!r->host && r->cfg.code[0]) {
        uint64_t numeric = 0;
        /* Only the same eight digits can designate both a code and an ID.
         * Never retry a failed invite against an unrelated or stale room. */
        if (psnr_peer_parse_room(r->cfg.code, &numeric, r->code) != PSNR_PEER_ROOM_CODE || r->cfg.room != numeric)
            r->cfg.room = 0;
    }
    if (!r->cfg.host[0] || i == 0 || r->cfg.max_members < 2 || r->cfg.max_members > PSNR_ROOMKIT_MAX_MEMBERS ||
        (!r->host && !r->code[0] && (r->cfg.room == 0 || r->cfg.room > PSNR_ROOM_MAX))) {
        fail(r, PSNR_ROOM_E_ARG);
        return r;
    }
    if (psnr_peer_open_socket(&r->s, &r->local_port) != 0) fail(r, PSNR_ROOM_E_SYSTEM);
    return r;
}

int psnr_room_step(psnr_room_kit* r, int timeout_ms)
{
    return step_impl(r, timeout_ms, -1, r && r->state == PSNR_ROOM_IN_ROOM);
}

int psnr_room_wait(psnr_room_kit* r, int timeout_ms)
{
    return step_impl(r, timeout_ms, timeout_ms > 0 ? timeout_ms : 0, 0);
}

int psnr_room_state(const psnr_room_kit* r) { return r ? r->state : PSNR_ROOM_FAILED; }
uint64_t psnr_room_id(const psnr_room_kit* r) { return r && r->state == PSNR_ROOM_IN_ROOM ? r->room : 0; }
const char* psnr_room_code(const psnr_room_kit* r) { return r && r->state == PSNR_ROOM_IN_ROOM ? r->code : ""; }
uint16_t psnr_room_my_id(const psnr_room_kit* r) { return r && r->state == PSNR_ROOM_IN_ROOM ? r->my_id : 0; }
uint16_t psnr_room_owner_id(const psnr_room_kit* r) { return r && r->state == PSNR_ROOM_IN_ROOM ? r->owner_id : 0; }
int psnr_room_max_members(const psnr_room_kit* r) { return r && r->state == PSNR_ROOM_IN_ROOM ? r->max : 0; }
int psnr_room_is_owner(const psnr_room_kit* r) { return r && r->state == PSNR_ROOM_IN_ROOM && r->owner_id == r->my_id; }
int psnr_room_error(const psnr_room_kit* r) { return r ? r->error : PSNR_ROOM_E_NONE; }

size_t psnr_room_text(const psnr_room_kit* r, char* buf, size_t size)
{
    return psnr_peer_room_text(r ? psnr_room_code(r) : "", psnr_room_id(r), buf, size);
}

int psnr_room_member_count(const psnr_room_kit* r)
{
    int i, n = 0;
    if (!r) return 0;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) if (r->m[i].used) n++;
    return n;
}

static void fill_info(const psnr_room_kit* r, const member* m, psnr_room_member* info)
{
    memset(info, 0, sizeof(*info));
    info->member_id = m->id;
    memcpy(info->name, m->name, sizeof(info->name));
    info->link = m->link;
    info->rtt_ms = m->rtt;
    info->is_owner = m->id == r->owner_id;
}

int psnr_room_member_info(const psnr_room_kit* r, int index, psnr_room_member* info)
{
    int i, n = 0;
    if (!r || !info || index < 0) return 0;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        if (!r->m[i].used) continue;
        if (n++ == index) { fill_info(r, &r->m[i], info); return 1; }
    }
    return 0;
}

int psnr_room_member_info_by_id(const psnr_room_kit* r, uint16_t member_id, psnr_room_member* info)
{
    int i;
    if (!r || !info) return 0;
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        if (r->m[i].used && r->m[i].id == member_id) { fill_info(r, &r->m[i], info); return 1; }
    }
    return 0;
}

int psnr_room_send(psnr_room_kit* r, uint16_t member_id, const void* data, size_t len)
{
    member* m;
    if (!r || r->state != PSNR_ROOM_IN_ROOM || !data || len == 0 || len > PSNR_ROOMKIT_MAX_PAYLOAD) return -1;
    advance(r, -1);
    if (r->state != PSNR_ROOM_IN_ROOM) return -1;
    m = find_id(r, member_id);
    if (!m || !m->ready) return -1;
    r->tx[0] = PSNR_PEER_TAG_DATA;
    memcpy(r->tx + 1, data, len);
    return send_on(r, m, m->path, r->tx, len + 1);
}

int psnr_room_broadcast(psnr_room_kit* r, const void* data, size_t len)
{
    int i, sent = 0;
    if (!r || r->state != PSNR_ROOM_IN_ROOM || !data || len == 0 || len > PSNR_ROOMKIT_MAX_PAYLOAD) return -1;
    advance(r, -1);
    if (r->state != PSNR_ROOM_IN_ROOM) return -1;
    r->tx[0] = PSNR_PEER_TAG_DATA;
    memcpy(r->tx + 1, data, len);
    for (i = 0; i < PSNR_ROOMKIT_MAX_MEMBERS; i++) {
        member* m = &r->m[i];
        if (m->used && m->ready && send_on(r, m, m->path, r->tx, len + 1) == 1) sent++;
    }
    return sent;
}

int psnr_room_recv(psnr_room_kit* r, uint16_t* from_member, void* buf, size_t cap, int timeout_ms)
{
    uint64_t end;
    if (!r || r->state != PSNR_ROOM_IN_ROOM || !buf) return -1;
    end = now_ms() + (timeout_ms > 0 ? (uint64_t)timeout_ms : 0);
    for (;;) {
        uint64_t now;
        advance(r, -1);
        if (r->state != PSNR_ROOM_IN_ROOM) return -1;
        if (!r->pend_len) {
            int left;
            now = now_ms();
            left = end > now ? (int)(end - now) : 0;
            io_once(r, left > 25 ? 25 : left);
            if (r->state != PSNR_ROOM_IN_ROOM) return -1;
        }
        if (r->pend_len) {
            size_t n = r->pend_len;
            const uint8_t* src = r->rx + r->pend_off;
            r->pend_len = 0;
            if (n > cap) continue;   /* longer than the caller's buffer: dropped */
            memcpy(buf, src, n);
            if (from_member) *from_member = r->pend_from;
            return (int)n;
        }
        now = now_ms();
        if (now >= end) return 0;
    }
}

void psnr_room_close(psnr_room_kit* r)
{
    if (!r) return;
    if (r->c) {
        if (r->room && !r->server_lost && r->state != PSNR_ROOM_FAILED) {
            uint8_t body[8];
            psnr_put64(body, r->room);
            psnr_send(r->c, PSNR_LEAVE_ROOM, body, sizeof(body));   /* no reply awaited: the connection closes next */
        }
        psnr_close(r->c);
    }
    if (r->s != BAD_SOCK) sock_close(r->s);
    free(r);
}
