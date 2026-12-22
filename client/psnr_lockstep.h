/* SPDX-License-Identifier: MIT (see LICENSE) */
/**
 * @file psnr_lockstep.h
 * @brief psnr_lockstep.h - the lockstep kit: delay-based or rollback input exchange for a deterministic two-player game (docs/lockstep-kit.md).
 *
 * It sits on top of the pair kit (psnr_pair.h) and does what every deterministic netplay port writes again: each frame's input
 * is sent with a fixed input delay, lost inputs are resent, the game waits (with a timeout) when the other player is late, and
 * a state hash is compared now and then so the first frame where the two copies differ is reported.
 *
 * Two modes. PSNR_LOCKSTEP_DELAY waits for the peer's input of every frame. PSNR_LOCKSTEP_ROLLBACK plays a frame whose peer
 * input is late with a guess (the peer's last input repeated), keeps a snapshot of every frame in the rollback window
 * (save_state), and when the real input differs restores the snapshot before it (load_state) and plays the frames again
 * (advance_frame). The frame loop is the same four calls in both modes.
 *
 * A frame, in the order the game calls things:
 *   psnr_lockstep_add_local_input   this player's input, scheduled for frame + delay;
 *   psnr_lockstep_frame_inputs      both players' inputs for this frame, or PSNR_LS_WAITING;
 *   (the game simulates the frame)
 *   psnr_lockstep_end_frame         the frame is done; the state hash goes in on hash frames.
 *
 * Driven by the caller, like the pair kit: no threads, nothing happens between calls. The kit reads the pair's socket itself
 * (inside psnr_lockstep_frame_inputs), so once a lockstep runs on a pair the game must not call psnr_pair_recv or psnr_pair_send
 * on it. The kit never looks at the game's clock: frames advance only through psnr_lockstep_end_frame. (It does read the
 * monotonic system clock for its own timers: resends and wait timeouts. Nothing the game simulates depends on it.)
 *
 * Not thread-safe: one thread per psnr_lockstep (and its pair) at a time. Callbacks run on the caller's thread, inside the call
 * that caused them.
 *
 * Wire. Every datagram is an ordinary pair game datagram (psnr_pair.h): the pair kit's tag byte, then this kit's one type byte.
 *   INPUT (type 1), big endian, 12 bytes of header:
 *     u8 type, u8 frames (0..32), u8 hashes (0..2), u8 input_size, u32 first_frame, u32 ack,
 *     then frames * input_size bytes (the sender's inputs for first_frame, first_frame + 1, ...),
 *     then hashes * (u32 frame, u64 hash).
 *   BYE (type 2): the single type byte; the sender is leaving.
 *   RB_INPUT (type 3), rollback mode only, 18 bytes of header: the INPUT header, then u32 frame (the sender's current frame)
 *     and i16 lead (the sender's frame minus the newest peer frame it heard, averaged, in quarter frames); then as INPUT.
 *     A rollback kit that receives an INPUT (type 1) answers with BYE and reports PEER_LEFT with PSNR_PAIR_E_INCOMPATIBLE.
 * Every INPUT carries all of the sender's inputs the receiver has not acknowledged (oldest first, as many as fit in about
 * 1100 bytes, at most 32) and the sender's ack: every frame of the receiver's player below it has arrived. A lost datagram is
 * therefore covered by the next one. The overhead of one frame's input is 12 + input_size bytes (plus 12 per hash, plus the pair
 * kit's 1 byte direct or 18 relayed): with a 4-byte input and 2 frames in flight, 20 bytes.
 */
#ifndef PSNR_LOCKSTEP_H
#define PSNR_LOCKSTEP_H

#include "psnr_pair.h"

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/**
 * @defgroup psnr_lockstep Lockstep kit
 * @brief Delay-based or rollback lockstep input exchange with desync detection.
 * @{
 */

/** @brief Largest input of one player for one frame, in bytes (psnr_lockstep_config::input_size). */
#define PSNR_LS_MAX_INPUT 64
/** @brief Largest input delay in frames. */
#define PSNR_LS_MAX_DELAY 8
/** @brief Most frames of input one datagram carries (fewer when input_size is large, to stay near 1100 bytes). */
#define PSNR_LS_MAX_FRAMES 32
/** @brief The default rollback window: frames the game may run past the last confirmed frame (psnr_lockstep_set_window). */
#define PSNR_LS_DEFAULT_WINDOW 8
/** @brief The largest rollback window. */
#define PSNR_LS_MAX_WINDOW 16

/** @brief Return codes. 0 and PSNR_LS_WAITING are not errors; errors are negative. */
enum {
    PSNR_LS_OK = 0,               /**< done */
    PSNR_LS_WAITING = 1,          /**< psnr_lockstep_frame_inputs: the peer's input for this frame has not arrived yet */
    PSNR_LS_E_ARG = -1,           /**< a NULL pointer, a bad input_size or delay, an unknown mode */
    PSNR_LS_E_UNSUPPORTED = -2,   /**< not returned any more (builds before rollback returned it for PSNR_LOCKSTEP_ROLLBACK) */
    PSNR_LS_E_PAIR = -3,          /**< the pair is not READY (or failed while the lockstep started) */
    PSNR_LS_E_PEER_GONE = -4,     /**< the peer left, timed out or the pair failed, and the frame's input never arrived */
    PSNR_LS_E_ORDER = -5,         /**< called out of order: input added twice for a frame, or frame_inputs before add_local_input */
    PSNR_LS_E_FULL = -6,          /**< too many unacknowledged inputs (the peer has not answered for a long time) */
    PSNR_LS_E_MEMORY = -7,        /**< out of memory */
    PSNR_LS_E_STATE = -8          /**< rollback: save_state returned NULL or load_state failed; the session cannot go on */
};

/** @brief psnr_lockstep_config::mode. */
enum {
    PSNR_LOCKSTEP_DELAY = 0,     /**< delay-based lockstep: wait for the peer's input of every frame (the default) */
    PSNR_LOCKSTEP_ROLLBACK = 1   /**< rollback: play ahead with predicted inputs, restore and replay on a wrong guess */
};

/** @brief psnr_lockstep_event::type. */
enum {
    PSNR_LS_EVENT_WAITING = 1,       /**< the current frame has waited more than 250 ms for the peer (once per wait) */
    PSNR_LS_EVENT_RESUMED = 2,       /**< the wait that raised WAITING is over: the input arrived */
    PSNR_LS_EVENT_DESYNC = 3,        /**< the two state hashes of a frame differ (once; frame and both hashes are set) */
    PSNR_LS_EVENT_PEER_TIMEOUT = 4,  /**< the peer sent nothing needed for wait_timeout_ms; the lockstep is over */
    PSNR_LS_EVENT_PEER_LEFT = 5,     /**< the peer said goodbye, or the pair failed (pair_error says why); the lockstep is over */
    PSNR_LS_EVENT_STALLED = 6,       /**< rollback: the window is full, frame_inputs returns WAITING (once per stall; frames: frames ahead) */
    PSNR_LS_EVENT_ROLLBACK = 7       /**< rollback: frames were played again from `frame` with corrected inputs (frames: how many) */
};

/** @brief What on_event receives. Only the fields named for the type are set; the rest are 0. */
typedef struct psnr_lockstep_event {
    int      type;          /**< PSNR_LS_EVENT_* */
    uint32_t frame;         /**< DESYNC: the first frame whose hashes differ; WAITING, RESUMED, PEER_TIMEOUT: the frame being waited for */
    uint64_t local_hash;    /**< DESYNC: this side's hash of that frame */
    uint64_t remote_hash;   /**< DESYNC: the peer's hash of that frame */
    int      waited_ms;     /**< WAITING, RESUMED, PEER_TIMEOUT: how long the frame has waited */
    int      pair_error;    /**< PEER_LEFT: psnr_pair_error of the pair (PSNR_PAIR_E_NONE for a goodbye) */
    int      frames;        /**< ROLLBACK: frames played again; STALLED: frames played past the last confirmed one (added with rollback) */
} psnr_lockstep_event;

/**
 * @brief The game's hooks. All of them are optional in delay mode except that on_event is the way to learn of events.
 *
 * Rollback mode needs save_state, load_state and advance_frame (free_state may be NULL). It calls save_state after every
 * frame the game plays (in psnr_lockstep_end_frame) and once before frame 0 with frame 0xFFFFFFFF; load_state to go back to
 * the frame before the first wrong guess; advance_frame to play the frames after it again; free_state when a snapshot is no
 * longer needed (the frame before the newest confirmed one, a replaced snapshot, or at close). The callbacks run inside
 * psnr_lockstep_frame_inputs and psnr_lockstep_end_frame and must not call the kit. advance_frame must do exactly what the
 * game's own frame step does, with no side effects. Equal states must give equal snapshot bytes: the desync check hashes them.
 */
typedef struct psnr_lockstep_callbacks {
    void* user;   /**< passed back as the first argument of every callback */
    /** Rollback: snapshot the whole game state after `frame`; return it (the kit owns it until free_state) and set *size; NULL on failure. */
    void* (*save_state)(void* user, uint32_t frame, size_t* size);
    /** Rollback: restore a snapshot made by save_state for `frame`. Return 0 on success. */
    int (*load_state)(void* user, uint32_t frame, const void* state, size_t size);
    /** Rollback: release a snapshot save_state returned. */
    void (*free_state)(void* user, void* state);
    /** Rollback: simulate `frame` again with these inputs (player 1 is the host); predicted is nonzero if the peer's input is a guess. */
    void (*advance_frame)(void* user, uint32_t frame, const void* p1, const void* p2, int predicted);
    /** Events (see psnr_lockstep_event); may be NULL. */
    void (*on_event)(void* user, const psnr_lockstep_event* ev);
} psnr_lockstep_callbacks;

/** @brief What psnr_lockstep_start needs. Call psnr_lockstep_config_init, then set input_size; or zero it and set input_size. */
typedef struct psnr_lockstep_config {
    int input_size;       /**< bytes of one player's input for one frame, 1 to PSNR_LS_MAX_INPUT; both players must use the same */
    int delay;            /**< input delay in frames, 1 to PSNR_LS_MAX_DELAY; 0 = measured at start (psnr_lockstep_delay_for_samples; rollback: from the median round trip, 0 under 40 ms, 1 under 80, 2 under 130, else 3) */
    int hash_every;       /**< a state hash every this many frames (frames that are multiples of it, never frame 0); 0 = 30. Rollback hashes the confirmed snapshots of those frames */
    int wait_timeout_ms;  /**< give up on a peer that is late this long: PEER_TIMEOUT; 0 = 10000 */
    int mode;             /**< PSNR_LOCKSTEP_DELAY or PSNR_LOCKSTEP_ROLLBACK */
    int frame_rate;       /**< frames per second the game runs at, for the automatic delay; 0 = 60 */
} psnr_lockstep_config;

/** @brief What psnr_lockstep_status fills in, for a status line. */
typedef struct psnr_lockstep_status_t {
    uint32_t frame;            /**< the current frame (the next one end_frame completes) */
    int      delay;            /**< this side's input delay in frames */
    int      rtt_ms;           /**< round trip to the peer from the pair kit, -1 until measured */
    int      path;             /**< PSNR_PAIR_PATH_DIRECT or PSNR_PAIR_PATH_RELAY */
    int      waiting_ms;       /**< how long the current frame has waited for the peer's input, 0 if it is not waiting */
    uint32_t desync_frame;     /**< the first frame whose state hashes differed, 0 for none */
    int      peer_gone;        /**< nonzero once the peer left or timed out, or the pair failed */
    uint32_t hashes_compared;  /**< state hashes compared so far (all equal unless desync_frame is set) */
    int      delay_samples;    /**< automatic delay: the round trips measured at start (psnr_lockstep_delay_samples); 0 if delay was given or none came */
    int      delay_rtt_ms;     /**< automatic delay: their 90th percentile (the round trip delay mode covers; rollback uses the median); -1 if none */
    int      delay_jitter_ms;  /**< automatic delay: that percentile minus the fastest sample; -1 if none */
} psnr_lockstep_status_t;

/** @brief What psnr_lockstep_rollback_stats fills in (rollback mode). */
typedef struct psnr_lockstep_rollback_stats_t {
    uint32_t confirmed_frame;     /**< frames below this one are confirmed: both inputs known and played with them */
    int      frames_ahead;        /**< frames played past confirmed_frame, 0 to window */
    int      window;              /**< the rollback window in frames */
    int      frame_advantage;     /**< how many frames this side runs ahead of the peer, from both sides' leads; negative: behind */
    int      idle_hint;           /**< 1: this side runs ahead, skip one tick now (set by end_frame, at most once every 4 frames) */
    uint32_t rollbacks;           /**< rollbacks done */
    uint32_t frames_resimulated;  /**< frames played again, in all */
    int      max_rollback;        /**< the most frames one rollback played again */
    uint32_t predicted_frames;    /**< frames first played with a guessed peer input */
    uint32_t stalls;              /**< times frame_inputs found the window full */
    int      snapshots;           /**< snapshots held now (at most window + 1) */
} psnr_lockstep_rollback_stats_t;

/** @brief A lockstep session (opaque); made by psnr_lockstep_start, freed by psnr_lockstep_close. */
typedef struct psnr_lockstep psnr_lockstep;

/**
 * @brief Fills cfg with the defaults: input_size 0 (you set it), delay 0 (automatic), hash_every 30, wait_timeout_ms 10000, delay mode.
 *
 * @param cfg The config; NULL does nothing.
 */
void psnr_lockstep_config_init(psnr_lockstep_config* cfg);

/**
 * @brief The automatic input delay for measured round trips: ceil((p90 / 2 + margin) / frame time), where p90 is the 90th
 * percentile of the samples, margin is the larger of 10 ms and twice the jitter (p90 minus the fastest sample), and the frame
 * time is 1000 / frame_rate ms; no extra frame is added. The result is clamped to 1..PSNR_LS_MAX_DELAY, and is 3 when no
 * sample is usable. At 60 Hz with steady round trips: 20 and 40 ms give 2 frames, 60 ms 3, 85 ms 4, 120 ms 5, 200 ms 7.
 *
 * @param rtt_ms The round trips in milliseconds, in any order; negative ones are skipped. NULL with count 0 is "none".
 * @param count How many; at most PSNR_PAIR_RTT_SAMPLES are read.
 * @param frame_rate Frames per second; 0 or less means 60.
 * @return A delay from 1 to PSNR_LS_MAX_DELAY.
 */
int psnr_lockstep_delay_for_samples(const int* rtt_ms, int count, int frame_rate);

/**
 * @brief psnr_lockstep_delay_for_samples for one round trip at 60 Hz (no jitter); 3 if rtt_ms is negative (unknown).
 *
 * @param rtt_ms The round trip in milliseconds.
 * @return A delay from 1 to PSNR_LS_MAX_DELAY.
 */
int psnr_lockstep_delay_for_rtt(int rtt_ms);

/**
 * @brief Starts a lockstep on a READY pair and reports why it could not. psnr_lockstep_start is the same without the reason.
 *
 * With delay 0 it first measures the round trip: it asks the pair for a burst of 16 pings 50 ms apart
 * (psnr_pair_measure_rtt) and waits, up to 1.5 seconds, for 14 answers (reading the peer's early datagrams meanwhile), then
 * takes psnr_lockstep_delay_for_samples of the last 10 (the first answers are late if the peer opened later; with no answer
 * at all, the pair's last round trip); in rollback mode the wait also ends when the peer's first inputs arrive,
 * since the peer is playing by then. psnr_lockstep_status and psnr_lockstep_delay_samples report the measurement, for a log
 * line at start. Give a delay to start without waiting. The first INPUT (the neutral inputs of frames below the delay) is sent here.
 * Rollback mode needs save_state, load_state and advance_frame in cb, else PSNR_LS_E_ARG.
 *
 * @param pair The pair; it must be READY and must not be used for game datagrams by anything else. It is not closed by psnr_lockstep_close.
 * @param cfg  The config; copied.
 * @param cb   The callbacks; copied; NULL means none.
 * @param out  Receives the lockstep on success, NULL otherwise.
 * @return 0 (PSNR_LS_OK) or PSNR_LS_E_ARG, PSNR_LS_E_PAIR, PSNR_LS_E_MEMORY.
 */
int psnr_lockstep_open(psnr_pair* pair, const psnr_lockstep_config* cfg, const psnr_lockstep_callbacks* cb, psnr_lockstep** out);

/** @brief psnr_lockstep_open without the reason: the lockstep, or NULL for any failure. */
psnr_lockstep* psnr_lockstep_start(psnr_pair* pair, const psnr_lockstep_config* cfg, const psnr_lockstep_callbacks* cb);

/**
 * @brief Submits this player's input for frame (current frame + delay) and sends it, with everything the peer has not acknowledged yet.
 *
 * Call it once per frame, before psnr_lockstep_frame_inputs. A second call in the same frame changes nothing and returns PSNR_LS_E_ORDER.
 *
 * @param ls    The lockstep.
 * @param input input_size bytes.
 * @return PSNR_LS_OK, PSNR_LS_E_ARG, PSNR_LS_E_ORDER or PSNR_LS_E_FULL.
 */
int psnr_lockstep_add_local_input(psnr_lockstep* ls, const void* input);

/**
 * @brief The inputs of the current frame: player 1 is the host, player 2 the guest. Reads the socket while it waits.
 *
 * Both outputs are input_size bytes; they are written only when PSNR_LS_OK is returned. Frames below the delay have all-zero
 * (neutral) inputs for both players. It never blocks longer than timeout_ms, and never longer than the wait timeout in total
 * for one frame. Call it again with the same frame after PSNR_LS_WAITING. Inputs that already arrived are returned even if the
 * peer has left since.
 *
 * Rollback mode: first plays frames again if a guess was wrong (load_state, advance_frame, save_state), then returns the
 * peer's input or a guess (psnr_lockstep_predicted), and PSNR_LS_WAITING only when the window is full.
 *
 * @param ls         The lockstep.
 * @param out_p1     Receives the host's input.
 * @param out_p2     Receives the guest's input.
 * @param timeout_ms The longest to wait for the peer, in milliseconds; 0 or less only polls.
 * @return PSNR_LS_OK, PSNR_LS_WAITING (not here yet; the time ran out), PSNR_LS_E_PEER_GONE (will not come), PSNR_LS_E_ORDER,
 *         PSNR_LS_E_ARG, or PSNR_LS_E_STATE (rollback: a snapshot could not be made or restored).
 */
int psnr_lockstep_frame_inputs(psnr_lockstep* ls, void* out_p1, void* out_p2, int timeout_ms);

/**
 * @brief Reads the socket for up to timeout_ms and resends what the peer lacks, without touching any frame.
 *
 * Call it while the game is not stepping frames but the session goes on (a pause screen, a loading hitch, the moments after
 * the last frame, so that the peer receives the final inputs): the peer's resends are answered and the peer's own late
 * input is stored for the next psnr_lockstep_frame_inputs.
 *
 * @param ls         The lockstep.
 * @param timeout_ms The longest to wait for a datagram, in milliseconds; 0 or less only polls.
 * @return PSNR_LS_OK, PSNR_LS_E_PEER_GONE once the peer left, timed out or the pair failed, or PSNR_LS_E_ARG.
 */
int psnr_lockstep_service(psnr_lockstep* ls, int timeout_ms);

/**
 * @brief Whether the current frame is a hash frame: the one whose state hash psnr_lockstep_end_frame will compare.
 *
 * @param ls The lockstep.
 * @return Nonzero if end_frame wants the game's state hash for the current frame; always 0 in rollback mode (the kit hashes snapshots).
 */
int psnr_lockstep_wants_hash(const psnr_lockstep* ls);

/**
 * @brief Finishes the current frame and advances to the next one. Call it after the game simulated the frame.
 *
 * Ignored (nothing advances) if psnr_lockstep_frame_inputs has not returned PSNR_LS_OK for this frame. In rollback mode it calls
 * save_state for the frame, and state_hash is ignored.
 *
 * @param ls         The lockstep.
 * @param state_hash A hash of the game state after the frame. Used when psnr_lockstep_wants_hash is true; pass 0 on other frames.
 */
void psnr_lockstep_end_frame(psnr_lockstep* ls, uint64_t state_hash);

/** @brief The current frame, 0 for the first. Frames count up to 2^32 - 1 (more than two years at 60 Hz); 0 for a NULL lockstep. */
uint32_t psnr_lockstep_frame(const psnr_lockstep* ls);

/** @brief This side's input delay in frames; 0 for a NULL lockstep. */
int psnr_lockstep_delay(const psnr_lockstep* ls);

/**
 * @brief The round trips the automatic delay was chosen from, oldest first.
 *
 * @param out Where up to max samples go, in milliseconds; NULL to count only.
 * @param max The room in out.
 * @return How many there were (0 if the delay was given, or nothing was measured, or for a NULL lockstep).
 */
int psnr_lockstep_delay_samples(const psnr_lockstep* ls, int* out, int max);

/**
 * @brief Fills out with the numbers a status line shows.
 *
 * @param ls  The lockstep.
 * @param out Receives the status.
 * @return PSNR_LS_OK, or PSNR_LS_E_ARG if either is NULL.
 */
int psnr_lockstep_status(const psnr_lockstep* ls, psnr_lockstep_status_t* out);

/**
 * @brief Sets the rollback window: how many frames the game may play past the last confirmed frame.
 *
 * @param ls     The lockstep, in rollback mode.
 * @param frames 1 to PSNR_LS_MAX_WINDOW (the default is PSNR_LS_DEFAULT_WINDOW).
 * @return PSNR_LS_OK, or PSNR_LS_E_ARG (out of range, delay mode, or a NULL lockstep).
 */
int psnr_lockstep_set_window(psnr_lockstep* ls, int frames);

/**
 * @brief Whether the inputs the last psnr_lockstep_frame_inputs returned hold a guess of the peer's input (rollback mode).
 *
 * @param ls The lockstep.
 * @return Nonzero for a guess; 0 for a real input, in delay mode, or for a NULL lockstep.
 */
int psnr_lockstep_predicted(const psnr_lockstep* ls);

/**
 * @brief Fills out with the rollback numbers: confirmed frame, frames ahead, time sync, rollbacks and stalls.
 *
 * @param ls  The lockstep, in rollback mode.
 * @param out Receives the numbers.
 * @return PSNR_LS_OK, or PSNR_LS_E_ARG if either is NULL or the lockstep is in delay mode.
 */
int psnr_lockstep_rollback_stats(const psnr_lockstep* ls, psnr_lockstep_rollback_stats_t* out);

/**
 * @brief Tells the peer goodbye (a few BYE datagrams, no waiting), frees the snapshots it holds (free_state) and the lockstep. The pair stays open.
 *
 * @param ls The lockstep; NULL does nothing.
 */
void psnr_lockstep_close(psnr_lockstep* ls);

/** @} */

#ifdef __cplusplus
}
#endif

#endif /* PSNR_LOCKSTEP_H */
