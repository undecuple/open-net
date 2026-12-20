/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * OpenNetLockstep - two-player lockstep or rollback over the pair kit (client/psnr_pair.h, client/psnr_lockstep.h). One
 * player hosts and shows an 8-symbol code, the other joins by it; once the pair is ready the lockstep starts, in delay or
 * rollback mode. The game then runs the kit's frame loop from GDScript: add_local_input, frame_inputs, simulate,
 * end_frame. In rollback mode the kit calls the game's Callables to save, load and replay frames (set_callbacks).
 *
 * poll(), called every frame, moves the pair on and starts the lockstep; the kit's events come out as signals after each
 * call that caused them (never from inside a callback). The blocking steps (the TCP connect, and the lockstep's start, which
 * may wait for a first round trip) run on a worker thread.
 */
#ifndef OPEN_NET_LOCKSTEP_HPP
#define OPEN_NET_LOCKSTEP_HPP

#include "worker.hpp"

#include <godot_cpp/classes/ref_counted.hpp>
#include <godot_cpp/variant/callable.hpp>
#include <godot_cpp/variant/dictionary.hpp>
#include <godot_cpp/variant/packed_byte_array.hpp>
#include <godot_cpp/variant/string.hpp>

#include <chrono>
#include <cstdint>
#include <memory>
#include <vector>

extern "C" {
#include "psnr_lockstep.h"
}

namespace godot {

class OpenNetLockstep : public RefCounted {
    GDCLASS(OpenNetLockstep, RefCounted)

public:
    enum {
        STATE_IDLE = 0,        /* not started, or closed */
        STATE_CONNECTING = 1,  /* the pair is connecting, waiting for the other player, or punching */
        STATE_STARTING = 2,    /* the pair is ready; the lockstep is starting */
        STATE_RUNNING = 3,     /* the frame calls work */
        STATE_FAILED = 4,      /* the pair or the lockstep failed; see get_error */
    };

    /* Local results (the kit's own codes are PSNR_LS_*, 1 to -8). */
    enum {
        E_NOT_RUNNING = -100,
        E_BUSY = -101,
        E_INPUT_SIZE = -102,
    };

    OpenNetLockstep();
    ~OpenNetLockstep() override;

    int host(const String& host, int port, const String& name, const Dictionary& options);
    int join(const String& host, int port, const String& name, const String& code, const Dictionary& options);
    void set_callbacks(const Callable& save_state, const Callable& load_state, const Callable& advance_frame,
                       const Callable& free_state);
    void poll();
    void close();

    int add_local_input(const PackedByteArray& input);
    Dictionary frame_inputs(int timeout_ms);
    void end_frame(int64_t state_hash);
    int service(int timeout_ms);
    bool wants_hash() const;
    int set_window(int frames);

    int get_state() const;
    int get_error() const;
    String get_error_text() const;
    String get_room_text() const;
    String get_peer_name() const;
    bool is_host() const;
    int get_path() const;
    int get_rtt_ms() const;
    int64_t get_frame() const;
    int get_delay() const;
    bool is_predicted() const;
    Dictionary get_status() const;
    Dictionary get_rollback_stats() const;

    static String error_text(int code);

    /* What the C callbacks reach: the game's Callables and the queued events. Shared with the worker so that an event raised
     * while the lockstep starts never touches a freed object. */
    struct Hooks {
        Callable save, load, advance, free_cb;
        std::vector<psnr_lockstep_event> events;
        int input_size = 0;
    };

protected:
    static void _bind_methods();

private:
    int start(const String& host, int port, const String& name, int role, const String& code, const Dictionary& options);
    void flush_events();
    void fail(int error);

    psnr_pair* pair_ = nullptr;
    psnr_lockstep* ls_ = nullptr;
    open_net::Worker worker_;
    struct Job {
        psnr_pair* pair = nullptr;
        psnr_lockstep* ls = nullptr;
        int rc = 0;
    };
    std::shared_ptr<Job> job_;
    std::shared_ptr<Hooks> hooks_;
    psnr_lockstep_config lcfg_{};
    int window_ = PSNR_LS_DEFAULT_WINDOW;
    int state_ = STATE_IDLE;
    int error_ = 0;          /* a PSNR_PAIR_E_* code while connecting, a PSNR_LS_E_* code after */
    bool code_sent_ = false;
    std::chrono::steady_clock::time_point last_stats_{};
};

} // namespace godot

#endif
