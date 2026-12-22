/* SPDX-License-Identifier: MIT (see LICENSE) */
/**
 * @file psnr_pair.h
 * @brief psnr_pair.h - the pair kit: two players, one game session, in a few calls (docs/pair-kit.md).
 *
 * It sits on top of psnr.h and does what every two-player port writes again: the host creates a room and shows its code,
 * the guest joins by that code, both learn the other's address, punch UDP directly, fall back to the server's relay when
 * that fails, refuse a peer with a different build, and then move game datagrams without caring which path is in use.
 *
 * The pair owns ONE UDP socket (the P2P socket, psnr.h) and one psnr_client. Everything is driven by the caller:
 * no threads, nothing happens between calls. Call psnr_pair_step (or psnr_pair_wait) until READY, then
 * psnr_pair_send and psnr_pair_recv; psnr_pair_recv is also what reads the socket, so keep calling it (heartbeats, pings
 * and the peer's control datagrams are handled there).
 *
 * Not thread-safe: one thread per psnr_pair at a time. IPv4 only, two players, whole datagrams only.
 *
 * Framing. Every datagram on the pair channel starts with one tag byte the game never sees:
 *   0xC1 hello, 0xC2 ping, 0xC3 pong, 0xC4 game datagram.
 * A game datagram is therefore the payload plus 1 byte directly, and plus 1 byte and the relay's 17-byte header
 * (psnr.h, PSNR_RELAY_MAX_PAYLOAD) when relayed: the overhead is PSNR_PAIR_OVERHEAD_DIRECT (1) or PSNR_PAIR_OVERHEAD_RELAY
 * (18) bytes. The largest game datagram is PSNR_PAIR_MAX_PAYLOAD (65489) bytes on either path; keep it far below the
 * path MTU (about 1200 bytes) unless you accept IP fragmentation. No tag byte is 'P', so the kit's datagrams never look
 * like the library's own "PSNR" control packets.
 *
 * What it touches. The pair opens one UDP socket, binds it to an ephemeral port on all IPv4 interfaces and owns it. On
 * Windows psnr_pair_start calls WSAStartup (2.2) and the library never calls WSACleanup. It makes the psnr_client
 * connection itself (psnr_connect_timeout), so the host's connect policy (psnr_set_connect_policy) applies to it.
 */
#ifndef PSNR_PAIR_H
#define PSNR_PAIR_H

#include "psnr.h"

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/**
 * @defgroup psnr_pair Pair kit
 * @brief Two players, one session: rooms, punching, relay fallback, build check and datagrams.
 * @{
 */

/** @brief Length of the compatibility key in bytes. */
#define PSNR_PAIR_KEY_LEN 32
/** @brief Bytes a game datagram grows by on the direct path (the tag byte). */
#define PSNR_PAIR_OVERHEAD_DIRECT 1
/** @brief Bytes a game datagram grows by on the relay path (the tag byte and the relay's 17-byte header). */
#define PSNR_PAIR_OVERHEAD_RELAY 18
/** @brief Largest datagram psnr_pair_send takes, in bytes: what the relay carries less the tag byte. */
#define PSNR_PAIR_MAX_PAYLOAD (PSNR_RELAY_MAX_PAYLOAD - 1)
/** @brief Size of the buffer psnr_pair_room_text needs: the 8-character code or up to 16 digits of a room ID, and the NUL. */
#define PSNR_PAIR_ROOM_TEXT_MAX 17
/** @brief Length of an invite code in characters, without the NUL (psnr_pair_config::code has one more byte for it). */
#define PSNR_PAIR_CODE_LEN 8

/** @brief What psnr_pair_parse_room found in a room text. */
enum {
    PSNR_PAIR_ROOM_INVALID = 0, /**< neither a room ID nor an invite code */
    PSNR_PAIR_ROOM_ID = 1,      /**< decimal digits: a room ID, 1 to PSNR_ROOM_MAX */
    PSNR_PAIR_ROOM_CODE = 2     /**< an 8-character invite code (normalised to upper case) */
};

/** @brief Which side of the pair this player is (psnr_pair_config::role). */
enum {
    PSNR_PAIR_HOST = 0,  /**< creates an invite-only room and waits; show psnr_pair_room_text() to the other player (the default) */
    PSNR_PAIR_GUEST = 1  /**< joins the room named by psnr_pair_config::code, else psnr_pair_config::room */
};

/** @brief How the peers reach each other (psnr_pair_config::relay). */
enum {
    /** punch directly; after psnr_pair_config::fallback_ms also send through the server's relay; once READY, move to the relay
     *  when direct goes silent and back when it answers again (psnr_pair_path; the default) */
    PSNR_PAIR_RELAY_FALLBACK = 0,
    PSNR_PAIR_RELAY_ONLY = 1,   /**< never punch: everything goes through the relay (the server must run -relay) */
    PSNR_PAIR_DIRECT_ONLY = 2   /**< never relay: a failed punch fails the pair with PSNR_PAIR_E_PUNCH */
};

/** @brief The states psnr_pair_step and psnr_pair_wait return. */
enum {
    PSNR_PAIR_CONNECTING_SERVER = 0, /**< connecting, probing the server's UDP port, entering the room */
    PSNR_PAIR_WAITING_FOR_PEER = 1,  /**< host: in the room, nobody has joined yet */
    PSNR_PAIR_PUNCHING = 2,          /**< both known: punching and exchanging hellos directly */
    PSNR_PAIR_RELAYING = 3,          /**< the relay is in use too (fallback after fallback_ms, or relay only) */
    PSNR_PAIR_READY = 4,             /**< hellos exchanged, build matches: send and recv work */
    PSNR_PAIR_FAILED = 5             /**< see psnr_pair_error; the pair is finished */
};

/** @brief The path datagrams take (psnr_pair_path). */
enum {
    PSNR_PAIR_PATH_NONE = 0,    /**< not READY yet */
    PSNR_PAIR_PATH_DIRECT = 1,  /**< straight to the peer's UDP endpoint */
    PSNR_PAIR_PATH_RELAY = 2    /**< wrapped and sent through the server */
};

/** @brief Error codes of psnr_pair_error (0 is no error); text from psnr_pair_error_text. */
enum {
    PSNR_PAIR_E_NONE = 0,
    PSNR_PAIR_E_ARG = 1,          /**< the config is not usable (a missing name, host, or room for a guest) */
    PSNR_PAIR_E_SERVER = 2,       /**< the server is unreachable, did not answer, or the connection was lost */
    PSNR_PAIR_E_ROOM = 3,         /**< the room was not found (or has no other player) */
    PSNR_PAIR_E_ROOM_FULL = 4,    /**< the room is full */
    PSNR_PAIR_E_INCOMPATIBLE = 5, /**< the other player runs a different build or settings (the compat key differs) */
    PSNR_PAIR_E_TIMEOUT = 6,      /**< nobody joined, or the peer never answered, within the overall timeout */
    PSNR_PAIR_E_PUNCH = 7,        /**< no direct path could be opened, and the relay is off or not allowed */
    PSNR_PAIR_E_NO_RELAY = 8,     /**< the relay was asked for but the server does not offer it */
    PSNR_PAIR_E_PEER_LEFT = 9,    /**< the other player left the room */
    PSNR_PAIR_E_REFUSED = 10,     /**< the server refused the title, the sign-in or the request */
    PSNR_PAIR_E_NAME_TAKEN = 11,  /**< another player on the server has this name */
    PSNR_PAIR_E_SYSTEM = 12       /**< no socket, or out of memory */
};

/**
 * @brief What psnr_pair_start needs. Zero it, or call psnr_pair_config_init / psnr_pair_config_from_env.
 *
 * A zeroed struct is valid apart from host, port, name and (for a guest) code or room: role 0 is host, relay 0 is fallback,
 * public_room 0 requires invite-only access, and a zero timeout or fallback_ms means the default.
 */
typedef struct psnr_pair_config {
    char     host[PSNR_HOST_MAX + 1];            /**< server host name or IPv4 address */
    uint16_t port;                               /**< server port (TCP and UDP); 0 means PSNR_DEFAULT_PORT */
    char     title[PSNR_TITLE_ID_LEN + 1];       /**< title ID (comm_id); empty means "PAIR00000_00" */
    char     name[PSNR_ONLINE_ID_MAX + 1];       /**< this player's name, 1 to 16 bytes; the server needs it unique */
    int      role;                               /**< PSNR_PAIR_HOST or PSNR_PAIR_GUEST */
    uint64_t room;                               /**< guest: the room ID to join, 1 to PSNR_ROOM_MAX; clear this for invite-only input */
    char     code[PSNR_PAIR_CODE_LEN + 1];       /**< guest: the invite code to join with (JOIN_BY_CODE), 8 characters, any case; empty: use room */
    int      public_room;                        /**< host: 1 keeps the room public (listed, joined by ID); 0 requires confirmed invite-only access (default) */
    uint8_t  compat_key[PSNR_PAIR_KEY_LEN];      /**< the game's build and settings hash; both sides must match exactly */
    int      relay;                              /**< PSNR_PAIR_RELAY_FALLBACK, _ONLY or PSNR_PAIR_DIRECT_ONLY */
    int      fallback_ms;                        /**< fallback: punch this long before relaying; direct only: before giving up; 0 = 6000 */
    int      timeout_ms;                         /**< overall limit from psnr_pair_start; 0 = 120000 (host) or 30000 (guest) */
    int      connect_ms;                         /**< budget of the one blocking TCP connect and HELLO; 0 = 10000 */
} psnr_pair_config;

/** @brief A pair (opaque); made by psnr_pair_start, freed by psnr_pair_close. */
typedef struct psnr_pair psnr_pair;

/**
 * @brief Fills cfg with the defaults: PSNR_DEFAULT_PORT, host role, fallback relay mode, fallback_ms 6000, and the
 * timeouts of the zero values above. host, name and compat_key stay empty/zero.
 *
 * @param cfg The config; NULL does nothing.
 */
void psnr_pair_config_init(psnr_pair_config* cfg);

/**
 * @brief psnr_pair_config_init, then PSNR_SERVER, PSNR_TITLE, PSNR_ROOM and PSNR_PAIR_RELAY from the environment.
 *
 * PSNR_SERVER, PSNR_TITLE and PSNR_ROOM are the variables the desktop app's Play sets (see psnr_env_server); a valid
 * PSNR_ROOM makes the role PSNR_PAIR_GUEST, otherwise it stays host. PSNR_ROOM goes through psnr_pair_parse_room: an invite
 * code fills code, decimal digits (the desktop app's Play) fill room. PSNR_PAIR_RELAY is "fallback", "only" or "direct"
 * (lower case, nothing else), for a player or a test that wants to force a path. The name and the compat key are the
 * game's to set. getenv is not thread-safe: call it before starting threads.
 *
 * @param cfg The config to fill.
 * @return 1 if PSNR_SERVER was set and every variable valid; 0 if PSNR_SERVER is unset (stay offline: the other values are
 *         still filled in); -1 if a variable is set but invalid, or cfg is NULL.
 */
int psnr_pair_config_from_env(psnr_pair_config* cfg);

/**
 * @brief Reads what a player typed (or PSNR_ROOM held) as a room ID or an invite code.
 *
 * A code is exactly 8 characters from `0123456789ABCDEFGHJKMNPQRSTVWXYZ`, read case-insensitively with O as 0 and I or L as 1,
 * as the server does. All decimal digits are a room ID (1 to PSNR_ROOM_MAX). An 8-digit text is both: it is returned as a code
 * and room is also set to the ID if it is a valid one, so a guest tries the code first and the ID after a miss (psnr_pair_start).
 *
 * @param text The text; NULL or anything else gives PSNR_PAIR_ROOM_INVALID.
 * @param room Receives the ID for PSNR_PAIR_ROOM_ID (and for the 8-digit case), else 0; may be NULL.
 * @param code Receives the normalised upper-case code and a NUL for PSNR_PAIR_ROOM_CODE, else ""; may be NULL.
 * @return PSNR_PAIR_ROOM_ID, PSNR_PAIR_ROOM_CODE or PSNR_PAIR_ROOM_INVALID.
 */
int psnr_pair_parse_room(const char* text, uint64_t* room, char code[PSNR_PAIR_CODE_LEN + 1]);

/**
 * @brief Starts a pair: opens the UDP socket and makes the first state, without waiting for anything.
 *
 * The connection to the server is made by the first psnr_pair_step. A config that cannot work (see PSNR_PAIR_E_ARG) still
 * gives a pair, already FAILED, so one check of psnr_pair_error covers every failure.
 *
 * @param cfg The config; copied.
 * @return The pair, or NULL if cfg is NULL or memory ran out.
 */
psnr_pair* psnr_pair_start(const psnr_pair_config* cfg);

/**
 * @brief Moves the pair on and returns its state; waits at most timeout_ms.
 *
 * Reads the UDP socket until READY or FAILED and, before that, does the timed work (probes, punches, hellos, the room
 * request, the fallback). timeout_ms 0 never waits. Once READY it does nothing and does not read the socket (psnr_pair_recv
 * does), so no game datagram is lost.
 *
 * The one thing it cannot slice is the first call's TCP connect and HELLO to the server: that is one blocking call of at
 * most config.connect_ms (and the overall timeout). A host name is also looked up there, which no timeout bounds; give an
 * IPv4 address to avoid it, or use psnr_pair_wait, which caps the connect at its own timeout.
 *
 * @param p          The pair.
 * @param timeout_ms The longest to wait, in milliseconds; 0 or less does not wait.
 * @return A PSNR_PAIR_* state; PSNR_PAIR_FAILED for a NULL pair.
 */
int psnr_pair_step(psnr_pair* p, int timeout_ms);

/**
 * @brief Steps until READY or FAILED, or until timeout_ms has passed.
 *
 * @param p          The pair.
 * @param timeout_ms The longest to wait in total, in milliseconds.
 * @return The state at that point: PSNR_PAIR_READY, PSNR_PAIR_FAILED, or an earlier state if the time ran out.
 */
int psnr_pair_wait(psnr_pair* p, int timeout_ms);

/** @brief The current state, as psnr_pair_step returned it. */
int psnr_pair_state(const psnr_pair* p);

/**
 * @brief The room's ID. 0 until the room is set up (for an invite-only room that is after its code has arrived, so the ID
 * is never there before the code), after failure and for a NULL pair.
 *
 * The ID alone does not open an invite-only room; the guest needs the code (psnr_pair_code).
 *
 * @param p The pair.
 * @return The room, 1 to PSNR_ROOM_MAX.
 */
uint64_t psnr_pair_room(const psnr_pair* p);

/**
 * @brief The invite code on entry, or "" without one, before admission or after failure.
 * A guest gets the code only after joining with it.
 *
 * The kit never prints or logs it: this is the one way it leaves the kit.
 */
const char* psnr_pair_code(const psnr_pair* p);

/**
 * @brief Writes what the host shows the other player: the 8-character code when there is one, else the room ID in decimal
 * digits (the form psnr_room_parse64 and psnr_pair_parse_room read back).
 *
 * @param p    The pair.
 * @param buf  Receives the text and a NUL; PSNR_PAIR_ROOM_TEXT_MAX bytes always fit.
 * @param size Size of buf in bytes.
 * @return The length written without the NUL. 0 with buf set to "" if there is no room yet (or p is NULL); 0 with buf
 *         untouched if it does not fit (or size is 0).
 */
size_t psnr_pair_room_text(const psnr_pair* p, char* buf, size_t size);

/**
 * @brief Sends one game datagram to the peer, direct or through the relay (see psnr_pair_path).
 *
 * UDP semantics: nothing is queued, acknowledged or resent.
 *
 * @param p    The pair; it must be READY.
 * @param data The datagram, 1 to PSNR_PAIR_MAX_PAYLOAD bytes.
 * @param len  Its length in bytes.
 * @return 1 sent, 0 dropped because the socket's buffer was full, -1 on an error (not READY, bad length, a lost relay).
 */
int psnr_pair_send(psnr_pair* p, const void* data, size_t len);

/**
 * @brief Receives the next game datagram from the peer, waiting at most timeout_ms.
 *
 * Reads the UDP socket and handles every kit datagram itself (hellos, pings, pongs, the server's replies and pushes);
 * only the peer's game datagrams come out, from the learned peer address or unwrapped from the server (psnr_relay_unwrap_from).
 * A datagram longer than cap is dropped. Call it regularly even when the game has nothing to read: it also keeps the
 * connection to the server alive (psnr_poll's heartbeat) and measures the round trip.
 *
 * @param p          The pair; it must be READY.
 * @param buf        Receives the datagram.
 * @param cap        Size of buf in bytes; PSNR_PAIR_MAX_PAYLOAD always fits.
 * @param timeout_ms The longest to wait, in milliseconds; 0 or less does not wait.
 * @return The datagram's length (1 or more), 0 if none arrived in time, -1 on an error (not READY, or the pair FAILED
 *         since: the peer left, or the relay's server connection was lost).
 */
int psnr_pair_recv(psnr_pair* p, void* buf, size_t cap, int timeout_ms);

/**
 * @brief PSNR_PAIR_PATH_DIRECT or PSNR_PAIR_PATH_RELAY once READY, PSNR_PAIR_PATH_NONE before. It is the path this side sends on.
 *
 * It changes both ways while READY, in fallback mode with a relay (psnr_pair_recv and psnr_pair_send do the work, so keep
 * calling them). Direct is used only while a round trip proves it: a pong over direct to one of this side's own pings sent
 * direct. After 3.5 s on direct without one (three ping intervals and half a second) the pair moves to the relay and keeps
 * probing direct once a second (a hello and a ping); the first answered probe moves it back. A direct path that works one way
 * only is never used. Datagrams are accepted on both paths at all times, so nothing is lost while the two sides change.
 */
int psnr_pair_path(const psnr_pair* p);

/**
 * @brief The round trip to the peer in milliseconds, from the kit's own pings on the pair channel (sent by psnr_pair_recv), or
 * -1 before the first answer. The pair pings at READY and, until one is answered, again 100, 300 and 700 ms after READY, so a
 * lost ping or answer delays the first measurement by a fraction of a second; then once a second. A pong to any of the last
 * PSNR_PAIR_RTT_SAMPLES pings counts. This is the path between the two players, not psnr_rtt_ms's trip to the server.
 */
int psnr_pair_rtt_ms(const psnr_pair* p);

/** @brief The most round trips psnr_pair_rtt_samples keeps, and the most pings in one measuring burst. */
#define PSNR_PAIR_RTT_SAMPLES 16
/** @brief The shortest spacing between the pings of a measuring burst, in milliseconds. */
#define PSNR_PAIR_MEASURE_MIN_SPACING_MS 20
/** @brief The least time between the starts of two measuring bursts on one pair, in milliseconds. */
#define PSNR_PAIR_MEASURE_EVERY_MS 5000

/**
 * @brief Starts a short burst of pings that measures the round trip more closely than the one ping a second: count pings,
 * spacing_ms apart, from the next psnr_pair_recv on, on the pair's current path, with the kit's own ping messages; then one a
 * second again. The samples measured before it are forgotten. The lockstep kit calls it once when it chooses an automatic
 * delay (docs/lockstep-kit.md).
 *
 * @param count 1 to PSNR_PAIR_RTT_SAMPLES.
 * @param spacing_ms PSNR_PAIR_MEASURE_MIN_SPACING_MS to 1000.
 * @return 1 if the burst starts; 0 for a NULL pair, a count or spacing out of range, a pair that is not READY, or a burst
 * started less than PSNR_PAIR_MEASURE_EVERY_MS ago (so a game that retries cannot loop bursts).
 */
int psnr_pair_measure_rtt(psnr_pair* p, int count, int spacing_ms);

/**
 * @brief The round trips measured since the last measuring burst started (or since READY), oldest first: every answered
 * ping, the last PSNR_PAIR_RTT_SAMPLES of them. An answer to a ping sent just before the burst counts too (its round trip is
 * measured from its own send time).
 *
 * @param out Where up to max samples go, in milliseconds; NULL to count only.
 * @param max The room in out.
 * @return How many samples the pair holds (it may be more than max); 0 for a NULL pair.
 */
int psnr_pair_rtt_samples(const psnr_pair* p, int* out, int max);

/** @brief Nonzero if this player is the host. */
int psnr_pair_is_host(const psnr_pair* p);

/** @brief The other player's name from the hello, NUL-terminated; "" until known. Valid until psnr_pair_close. */
const char* psnr_pair_peer_name(const psnr_pair* p);

/** @brief The reason the pair FAILED (a PSNR_PAIR_E_* code); PSNR_PAIR_E_NONE otherwise. */
int psnr_pair_error(const psnr_pair* p);

/**
 * @brief A short sentence for an error code, such as "the other player runs a different build or settings".
 *
 * @param error A PSNR_PAIR_E_* code.
 * @return A static string, never NULL.
 */
const char* psnr_pair_error_text(int error);

/**
 * @brief Leaves the room, closes the server connection and the UDP socket, and frees the pair.
 *
 * @param p The pair; NULL does nothing.
 */
void psnr_pair_close(psnr_pair* p);

/** @} */

#ifdef __cplusplus
}
#endif

#endif /* PSNR_PAIR_H */
