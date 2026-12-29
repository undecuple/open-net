/* SPDX-License-Identifier: MIT (see LICENSE) */
/**
 * @file psnr_room.h
 * @brief psnr_room.h - the room kit: up to 16 players, one session, unreliable datagrams to any member (docs/room-kit.md).
 *
 * The pair kit (psnr_pair.h) generalised: one player hosts an invite-only room and shows its code, the others join by it,
 * and every member gets its own link to every other member: a hello carrying a 32-byte compat key, UDP punching, a fall back
 * to the server's relay, and a round-trip measurement. Datagrams then move to one member (psnr_room_send) or all
 * (psnr_room_broadcast) without the game caring which path each link uses. Members come and go at any time while the room
 * exists; what happens is reported as events (psnr_room_next_event), never by callback.
 *
 * The room owns ONE UDP socket (the P2P socket, psnr.h) and one psnr_client. Everything is driven by the caller: no threads,
 * nothing happens between calls. Call psnr_room_step (or psnr_room_wait) until IN_ROOM, then keep calling psnr_room_recv: it
 * is what reads the socket (hellos, pings, the server's pushes and the members' datagrams are handled there), so call it
 * regularly even when the game has nothing to read. Both psnr_room_step and psnr_room_recv leave a received game datagram
 * for the next psnr_room_recv and read no further until it is taken.
 *
 * Not thread-safe: one thread per psnr_room_kit at a time. IPv4 only, whole datagrams only, no reliability, no ordering.
 *
 * Framing: the same as the pair kit's. Every datagram on the channel starts with one tag byte the game never sees:
 * 0xC1 hello, 0xC2 ping, 0xC3 pong, 0xC4 game datagram. A game datagram grows by 1 byte direct
 * (PSNR_ROOMKIT_OVERHEAD_DIRECT) or by 1 byte and the relay's 17-byte header relayed (PSNR_ROOMKIT_OVERHEAD_RELAY); the
 * largest is PSNR_ROOMKIT_MAX_PAYLOAD (65489) bytes on either path, so the relayed form is exactly the largest IPv4 UDP
 * datagram (65507 bytes). psnr_room_send and psnr_room_broadcast refuse a longer one with -1 and send nothing; the kit never
 * splits a datagram. Keep it far below the path MTU (about 1200 bytes, less the overhead) unless you accept IP fragmentation,
 * where losing any fragment loses the whole datagram. A datagram is accepted only from a linked member's learned address, or
 * relayed from the server.
 *
 * Member addresses: the server gives each member's address and P2P port in the room's member list. An entry with both zero
 * (withheld, as relay-only rooms will send them) is accepted: the kit never punches or sends
 * to it and starts its relay hellos at once; that member is reachable through the relay only (never with
 * PSNR_ROOM_DIRECT_ONLY, where its link stays CONNECTING).
 *
 * What it touches: one UDP socket bound to an ephemeral port on all IPv4 interfaces; on Windows psnr_room_start calls
 * WSAStartup (2.2) and the library never calls WSACleanup. The room makes the psnr_client connection itself
 * (psnr_connect_timeout), so the host's connect policy (psnr_set_connect_policy) applies to it. Memory is allocated once,
 * in psnr_room_start; nothing is allocated per packet.
 */
#ifndef PSNR_ROOM_H
#define PSNR_ROOM_H

#include "psnr.h"

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/**
 * @defgroup psnr_room_kit Room kit
 * @brief Up to 16 players: rooms, per-member punching with relay fallback, a build check and datagrams.
 * @{
 */

/** @brief Length of the compatibility key in bytes (the same as the pair kit's). */
#define PSNR_ROOMKIT_KEY_LEN 32
/** @brief Length of an invite code in characters, without the NUL (psnr_room_config::code has one more byte for it). */
#define PSNR_ROOMKIT_CODE_LEN 8
/** @brief Largest room: members including this player. Traffic grows with its square (docs/room-kit.md, Cost per member). */
#define PSNR_ROOMKIT_MAX_MEMBERS 16
/** @brief Bytes a game datagram grows by on the direct path (the tag byte). */
#define PSNR_ROOMKIT_OVERHEAD_DIRECT 1
/** @brief Bytes a game datagram grows by on the relay path (the tag byte and the relay's 17-byte header). */
#define PSNR_ROOMKIT_OVERHEAD_RELAY 18
/**
 * @brief Largest datagram psnr_room_send and psnr_room_broadcast take, in bytes (65489): what the relay carries less the tag byte.
 *
 * Relayed, it becomes 65507 bytes, the largest IPv4 UDP datagram; direct, 65490. One byte more is refused with -1 and nothing
 * is sent. A datagram this large is fragmented by IP on any real path (keep game datagrams under about 1200 bytes), and one
 * over the server's -relay-rate burst (1 MiB by default) is dropped by the relay.
 */
#define PSNR_ROOMKIT_MAX_PAYLOAD (PSNR_RELAY_MAX_PAYLOAD - 1)
/** @brief Size of the buffer psnr_room_text needs: the code or up to 16 digits of a room ID, and the NUL. */
#define PSNR_ROOMKIT_TEXT_MAX 17

/** @brief What psnr_room_parse_text found in a room text. */
enum {
    PSNR_ROOM_TEXT_INVALID = 0, /**< neither a room ID nor an invite code */
    PSNR_ROOM_TEXT_ID = 1,      /**< decimal digits: a room ID, 1 to PSNR_ROOM_MAX */
    PSNR_ROOM_TEXT_CODE = 2     /**< an 8-character invite code (normalised to upper case) */
};

/** @brief Which side this player is (psnr_room_config::role). */
enum {
    PSNR_ROOM_HOST = 0,  /**< creates the room and shows psnr_room_text() to the others (the default) */
    PSNR_ROOM_JOIN = 1   /**< joins the room named by psnr_room_config::code, else psnr_room_config::room */
};

/** @brief How the members reach each other (psnr_room_config::relay). */
enum {
    PSNR_ROOM_RELAY_FALLBACK = 0,    /**< punch directly; after fallback_ms also relay, per link (the default) */
    /** never punch: everything goes through the relay (the server must run -relay). The kit then sends nothing to a member's
         address (no punch, no hello, no ping), ignores every datagram that does not come from the server, and zeroes the
         local address in its probe to the server. It is a route, not address privacy: the server still learns this
         player's public address and port and hands them (and the P2P port) to every member in the member list, as it
         hands theirs to this player, until relay-only rooms exist. */
    PSNR_ROOM_RELAY_ONLY = 1,
    PSNR_ROOM_DIRECT_ONLY = 2        /**< never relay: a link whose punch fails stays CONNECTING */
};

/** @brief The states psnr_room_step and psnr_room_wait return. */
enum {
    PSNR_ROOM_CONNECTING_SERVER = 0, /**< connecting, probing the server's UDP port, entering the room */
    PSNR_ROOM_IN_ROOM = 1,           /**< in the room: members come and go, links form, datagrams move */
    PSNR_ROOM_FAILED = 2             /**< see psnr_room_error; the room is finished (events can still be read) */
};

/** @brief The state of the link to one member (psnr_room_member_info::link). */
enum {
    PSNR_ROOM_LINK_CONNECTING = 0,   /**< hello, punch and (after fallback_ms) relay are under way; no datagrams yet */
    PSNR_ROOM_LINK_DIRECT = 1,       /**< linked, datagrams go straight to the member; RELAY after 3.5 s without a direct round trip */
    PSNR_ROOM_LINK_RELAY = 2,        /**< linked, datagrams go through the server; DIRECT again once a direct round trip works */
    PSNR_ROOM_LINK_INCOMPATIBLE = 3, /**< the member's compat key differs: never linked, everything from it is ignored */
    PSNR_ROOM_LINK_GONE = 4          /**< the member left; only seen in an event, not in psnr_room_member_info */
};

/** @brief Event types (psnr_room_event::type).
 *
 * Server loss in a live room: members whose link is DIRECT and up stay, and the game keeps sending to them. Members on the
 * relay, or not linked yet, leave (MEMBER_LEFT, reason PSNR_ROOM_E_SERVER). From then on no member joins, the relay is gone,
 * owner changes are not heard, and a member whose direct path stays silent for about 3.5 s leaves the same way. When no member
 * is left, or none was linked directly, the room closes as before (ROOM_CLOSED, PSNR_ROOM_E_SERVER). Before entering the room
 * a server loss still fails it. */
enum {
    PSNR_ROOM_EV_NONE = 0,
    PSNR_ROOM_EV_MEMBER_JOINED = 1,       /**< a member is in the room; its link is CONNECTING */
    PSNR_ROOM_EV_MEMBER_LINKED = 2,       /**< the link came up; path is PSNR_ROOM_LINK_DIRECT or _RELAY */
    PSNR_ROOM_EV_MEMBER_INCOMPATIBLE = 3, /**< the member's build differs; reason is a PSNR_ROOM_WHY_* */
    PSNR_ROOM_EV_MEMBER_LEFT = 4,         /**< the member left the room (or was kicked) */
    PSNR_ROOM_EV_OWNER_CHANGED = 5,       /**< the room's owner is now member_id (maybe this player) */
    PSNR_ROOM_EV_ROOM_CLOSED = 6,         /**< this player is out of the room: reason is a PSNR_ROOM_E_* code; the room is FAILED */
    PSNR_ROOM_EV_MEMBER_PATH = 7,         /**< a linked member's path changed; path is the new one, PSNR_ROOM_LINK_DIRECT or _RELAY */
    PSNR_ROOM_EV_SERVER_LOST = 8          /**< the server connection was lost; the room stays IN_ROOM with its direct links (see below) */
};

/** @brief Why a member is incompatible (psnr_room_event::reason of PSNR_ROOM_EV_MEMBER_INCOMPATIBLE). */
enum {
    PSNR_ROOM_WHY_KEY = 1,      /**< its hello carries a different compat key (or protocol version) */
    PSNR_ROOM_WHY_REFUSED = 2   /**< it found our key different and told us so */
};

/** @brief Error codes of psnr_room_error and the reason of a ROOM_CLOSED event (0 is no error); text from psnr_room_error_text. */
enum {
    PSNR_ROOM_E_NONE = 0,
    PSNR_ROOM_E_ARG = 1,          /**< the config is not usable (a missing name, host, or room for a joiner) */
    PSNR_ROOM_E_SERVER = 2,       /**< the server is unreachable, did not answer, or the connection was lost */
    PSNR_ROOM_E_NOT_FOUND = 3,    /**< the room was not found */
    PSNR_ROOM_E_FULL = 4,         /**< the room is full */
    PSNR_ROOM_E_INCOMPATIBLE = 5, /**< the server refused the room's compat settings: its server key differs from server_key */
    PSNR_ROOM_E_TIMEOUT = 6,      /**< the room was not entered within the timeout */
    PSNR_ROOM_E_NO_RELAY = 8,     /**< the relay was asked for but the server does not offer it */
    PSNR_ROOM_E_KICKED = 9,       /**< the owner removed this player from the room */
    PSNR_ROOM_E_REFUSED = 10,     /**< the server refused the title, the sign-in or the request */
    PSNR_ROOM_E_NAME_TAKEN = 11,  /**< another player on the server has this name */
    PSNR_ROOM_E_SYSTEM = 12       /**< no socket, or out of memory */
};

/**
 * @brief What psnr_room_start needs. Zero it, or call psnr_room_config_init / psnr_room_config_from_env.
 *
 * A zeroed struct is valid apart from host, name and (to join) code or room: role 0 is host, relay 0 is fallback,
 * public_room 0 requires invite-only access, and a zero max_members, timeout or fallback_ms means the default.
 */
typedef struct psnr_room_config {
    char     host[PSNR_HOST_MAX + 1];            /**< server host name or IPv4 address */
    uint16_t port;                               /**< server port (TCP and UDP); 0 means PSNR_DEFAULT_PORT */
    char     title[PSNR_TITLE_ID_LEN + 1];       /**< title ID (comm_id); empty means "ROOM00000_00" */
    char     name[PSNR_ONLINE_ID_MAX + 1];       /**< this player's name, 1 to 16 bytes; the server needs it unique */
    int      role;                               /**< PSNR_ROOM_HOST or PSNR_ROOM_JOIN */
    uint64_t room;                               /**< join: the room ID, 1 to PSNR_ROOM_MAX; clear this for invite-only input */
    char     code[PSNR_ROOMKIT_CODE_LEN + 1];    /**< join: the invite code (JOIN_BY_CODE), 8 characters, any case; empty: use room */
    int      public_room;                        /**< host: 1 lists the room and joins it by ID; 0 requires confirmed invite-only access (default) */
    int      max_members;                        /**< host: room capacity asked for, including the host, 2 to 16; 0 = 4. The server may give less: see psnr_room_max_members */
    uint8_t  compat_key[PSNR_ROOMKIT_KEY_LEN];   /**< the game's build and settings hash; members with another key are not linked */
    int      relay;                              /**< PSNR_ROOM_RELAY_FALLBACK, _ONLY or PSNR_ROOM_DIRECT_ONLY */
    int      fallback_ms;                        /**< per link: punch this long before relaying; 0 = 6000 */
    int      timeout_ms;                         /**< limit from psnr_room_start to IN_ROOM; 0 = 30000 */
    int      connect_ms;                         /**< budget of the blocking TCP connect and HELLO, and of SET_COMPAT_KEY; 0 = 10000 */
    /** Optional: the server-side compatibility key (psnr_set_compat_key), 1 to PSNR_COMPAT_KEY_MAX bytes from 0x21 to 0x7E, for
     *  example the compat key in hex. When set, the kit sends it right after connecting, before CREATE_ROOM or the join, so
     *  the server refuses a join between different keys (PSNR_ROOM_E_INCOMPATIBLE) before the player takes a seat, and lists
     *  a public room only to players with the same key. Empty (the default): no key is sent, as before; such a player joins
     *  only rooms without one. A server from before compat keys does not filter, and the kit goes on (compat_key is still
     *  checked per link). A key with a byte outside the range is PSNR_ROOM_E_ARG. */
    char     server_key[PSNR_COMPAT_KEY_MAX + 1];
} psnr_room_config;

/** @brief A room (opaque); made by psnr_room_start, freed by psnr_room_close. */
typedef struct psnr_room_kit psnr_room_kit;

/** @brief One member as psnr_room_member_info reports it. */
typedef struct psnr_room_member {
    uint16_t member_id;                          /**< the member's id in the room: what psnr_room_send takes */
    char     name[PSNR_ONLINE_ID_MAX + 1];       /**< the member's name */
    int      link;                               /**< PSNR_ROOM_LINK_CONNECTING, _DIRECT, _RELAY or _INCOMPATIBLE */
    int      rtt_ms;                             /**< round trip to the member over the link in milliseconds, -1 before the first answer */
    int      is_owner;                           /**< nonzero if the member owns the room */
} psnr_room_member;

/** @brief One event from psnr_room_next_event. Fields not named for the type are 0. */
typedef struct psnr_room_event {
    int      type;                               /**< PSNR_ROOM_EV_* */
    uint16_t member_id;                          /**< the member concerned (for OWNER_CHANGED, the new owner) */
    char     name[PSNR_ONLINE_ID_MAX + 1];       /**< the member's name (JOINED, LINKED, INCOMPATIBLE, LEFT) */
    int      path;                               /**< LINKED, MEMBER_PATH: PSNR_ROOM_LINK_DIRECT or PSNR_ROOM_LINK_RELAY */
    int      reason;                             /**< INCOMPATIBLE: PSNR_ROOM_WHY_*; ROOM_CLOSED, SERVER_LOST: PSNR_ROOM_E_*;
                                                      MEMBER_LEFT: PSNR_ROOM_E_SERVER if the kit dropped it after a server loss, else 0 */
} psnr_room_event;

/** @brief Fills cfg with the defaults: PSNR_DEFAULT_PORT, host role, fallback mode, 4 members, fallback_ms 6000, timeout 30000. */
void psnr_room_config_init(psnr_room_config* cfg);

/**
 * @brief psnr_room_config_init, then PSNR_SERVER, PSNR_TITLE, PSNR_ROOM, PSNR_PAIR_RELAY and PSNR_ROOM_MAX from the environment.
 *
 * PSNR_SERVER, PSNR_TITLE and PSNR_ROOM are the variables the desktop app's Play sets (see psnr_env_server); a valid PSNR_ROOM
 * (a code or decimal digits, psnr_room_parse_text) makes the role PSNR_ROOM_JOIN. PSNR_PAIR_RELAY (the pair kit's name, kept so
 * one setting forces a path for both kits) is "fallback", "only" or "direct". PSNR_ROOM_MAX is the member count, 2 to 16, for a
 * host (this is an environment variable; it is not the PSNR_ROOM_MAX macro of psnr.h). The name and the compat key are the
 * game's to set. getenv is not thread-safe: call it before starting threads.
 *
 * @return 1 if PSNR_SERVER was set and every variable valid; 0 if PSNR_SERVER is unset (the other values are still filled in);
 *         -1 if a variable is set but invalid, or cfg is NULL.
 */
int psnr_room_config_from_env(psnr_room_config* cfg);

/**
 * @brief Reads what a player typed (or PSNR_ROOM held) as a room ID or an invite code; the pair kit's psnr_pair_parse_room.
 *
 * A code is exactly 8 characters from `0123456789ABCDEFGHJKMNPQRSTVWXYZ`, read case-insensitively with O as 0 and I or L as 1.
 * All decimal digits are a room ID. An 8-digit text is both: it is returned as a code and room is also set to the ID.
 *
 * @param text The text; NULL or anything else gives PSNR_ROOM_TEXT_INVALID.
 * @param room Receives the ID (also in the 8-digit case), else 0; may be NULL.
 * @param code Receives the normalised code and a NUL for PSNR_ROOM_TEXT_CODE, else ""; may be NULL.
 * @return PSNR_ROOM_TEXT_ID, PSNR_ROOM_TEXT_CODE or PSNR_ROOM_TEXT_INVALID.
 */
int psnr_room_parse_text(const char* text, uint64_t* room, char code[PSNR_ROOMKIT_CODE_LEN + 1]);

/**
 * @brief Starts a room: opens the UDP socket and makes the first state, without waiting for anything.
 *
 * The connection to the server is made by the first psnr_room_step. A config that cannot work (PSNR_ROOM_E_ARG) still gives a
 * room, already FAILED, so one check of psnr_room_error covers every failure.
 *
 * @param cfg The config; copied.
 * @return The room, or NULL if cfg is NULL or memory ran out.
 */
psnr_room_kit* psnr_room_start(const psnr_room_config* cfg);

/**
 * @brief Moves the room on and returns its state; waits at most timeout_ms.
 *
 * Does the timed work (probes, hellos, punches, pings, the room request, the fallback) and reads the UDP socket. It returns
 * early once IN_ROOM or FAILED. The first call's TCP connect and HELLO is one blocking call of at most config.connect_ms (a
 * host name is also looked up there; give an IPv4 address to avoid that, or use psnr_room_wait).
 *
 * @param r          The room.
 * @param timeout_ms The longest to wait, in milliseconds; 0 or less does not wait.
 * @return A PSNR_ROOM_* state; PSNR_ROOM_FAILED for a NULL room.
 */
int psnr_room_step(psnr_room_kit* r, int timeout_ms);

/** @brief Steps until IN_ROOM or FAILED, or until timeout_ms has passed (the connect is capped at that too). */
int psnr_room_wait(psnr_room_kit* r, int timeout_ms);

/** @brief The current state, as psnr_room_step returned it. */
int psnr_room_state(const psnr_room_kit* r);

/** @brief The room's ID while IN_ROOM (for an invite-only host, after confirmation), otherwise 0. */
uint64_t psnr_room_id(const psnr_room_kit* r);

/** @brief The invite code on entry (8 upper-case characters), or "" without one or outside IN_ROOM. The kit never prints it. */
const char* psnr_room_code(const psnr_room_kit* r);

/**
 * @brief Writes what the host shows the others: the code when there is one, else the room ID in decimal digits.
 *
 * @return The length written without the NUL. 0 with buf "" if there is no room yet; 0 with buf untouched if it does not fit.
 */
size_t psnr_room_text(const psnr_room_kit* r, char* buf, size_t size);

/** @brief This player's member id in the room; 0 until IN_ROOM. */
uint16_t psnr_room_my_id(const psnr_room_kit* r);

/** @brief The owner's member id (this player's own if it owns the room); 0 until IN_ROOM. Changes with PSNR_ROOM_EV_OWNER_CHANGED. */
uint16_t psnr_room_owner_id(const psnr_room_kit* r);

/** @brief The room's capacity, this player included, as the server's ROOM_JOINED gave it; 0 until IN_ROOM. A server may give a
 * host a smaller room than psnr_room_config::max_members asked for (open-net lowers it to its -max-room-members), so show and
 * plan for this, not the size asked. A room another client made can be larger than PSNR_ROOMKIT_MAX_MEMBERS. */
int psnr_room_max_members(const psnr_room_kit* r);

/** @brief Nonzero if this player is the owner. */
int psnr_room_is_owner(const psnr_room_kit* r);

/** @brief How many OTHER members are in the room now (not this player; not members that left). Their links may be in any state. */
int psnr_room_member_count(const psnr_room_kit* r);

/**
 * @brief Describes the other member at index, 0 to psnr_room_member_count - 1, in the order they were noticed.
 *
 * The index is only stable until the next call that moves the room on (a member can leave); use member_id to name a member.
 *
 * @return 1 and *info filled, or 0 if index is out of range.
 */
int psnr_room_member_info(const psnr_room_kit* r, int index, psnr_room_member* info);

/** @brief The same, by member id: 1 and *info filled, or 0 if no such member is in the room. */
int psnr_room_member_info_by_id(const psnr_room_kit* r, uint16_t member_id, psnr_room_member* info);

/**
 * @brief Takes the oldest event, if any. Events stay readable after FAILED. At most 128 wait; if the caller does not poll,
 * the oldest are dropped.
 *
 * @return 1 and *ev filled, or 0 if there is none.
 */
int psnr_room_next_event(psnr_room_kit* r, psnr_room_event* ev);

/**
 * @brief Sends one game datagram to a linked member, direct or relayed as its link says. UDP semantics: nothing is queued,
 * acknowledged or resent.
 *
 * @param r         The room; it must be IN_ROOM.
 * @param member_id The member (psnr_room_member_info::member_id); its link must be DIRECT or RELAY.
 * @param data      The datagram, 1 to PSNR_ROOMKIT_MAX_PAYLOAD bytes.
 * @param len       Its length in bytes.
 * @return 1 sent, 0 dropped because the socket's buffer was full, -1 on an error (not IN_ROOM, bad length, no such member,
 *         link not up, a lost relay).
 */
int psnr_room_send(psnr_room_kit* r, uint16_t member_id, const void* data, size_t len);

/**
 * @brief Sends one game datagram to every linked member.
 *
 * @return How many members it was sent to (0 when none is linked, which is not an error), -1 on an error (not IN_ROOM, bad length).
 */
int psnr_room_broadcast(psnr_room_kit* r, const void* data, size_t len);

/**
 * @brief Receives the next game datagram from any linked member, waiting at most timeout_ms.
 *
 * Reads the UDP socket and handles every kit datagram itself; only game datagrams come out, from a linked member's learned
 * address or unwrapped from the server (psnr_relay_unwrap_from). A datagram longer than cap is dropped. It also keeps the server
 * connection alive and does the room's timed work, so call it regularly.
 *
 * @param r           The room; it must be IN_ROOM.
 * @param from_member Receives the sender's member id; may be NULL.
 * @param buf         Receives the datagram.
 * @param cap         Size of buf in bytes; PSNR_ROOMKIT_MAX_PAYLOAD always fits.
 * @param timeout_ms  The longest to wait, in milliseconds; 0 or less does not wait.
 * @return The datagram's length (1 or more), 0 if none arrived in time, -1 on an error (not IN_ROOM, or the room FAILED since).
 */
int psnr_room_recv(psnr_room_kit* r, uint16_t* from_member, void* buf, size_t cap, int timeout_ms);

/** @brief The reason the room FAILED (a PSNR_ROOM_E_* code); PSNR_ROOM_E_NONE otherwise. */
int psnr_room_error(const psnr_room_kit* r);

/** @brief A short sentence for an error code, a static string, never NULL. */
const char* psnr_room_error_text(int error);

/** @brief Leaves the room, closes the server connection and the UDP socket, and frees the room. NULL does nothing. */
void psnr_room_close(psnr_room_kit* r);

/** @} */

#ifdef __cplusplus
}
#endif

#endif /* PSNR_ROOM_H */
