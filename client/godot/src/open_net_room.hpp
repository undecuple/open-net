/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * OpenNetRoom - game traffic through the room kit (client/psnr_room.h): up to 16 players, one hosts and shows an
 * 8-symbol code, the others join by it, and every member gets its own link to every other (direct UDP, or the server's
 * relay). Datagrams are unreliable and unordered. poll(), called every frame, moves the room on and turns the kit's
 * events and received datagrams into signals. The kit's one blocking step, the TCP connect, runs on a worker thread.
 */
#ifndef OPEN_NET_ROOM_HPP
#define OPEN_NET_ROOM_HPP

#include "worker.hpp"

#include <godot_cpp/classes/ref_counted.hpp>
#include <godot_cpp/variant/array.hpp>
#include <godot_cpp/variant/dictionary.hpp>
#include <godot_cpp/variant/packed_byte_array.hpp>
#include <godot_cpp/variant/string.hpp>

#include <cstdint>
#include <memory>
#include <vector>

extern "C" {
#include "psnr_room.h"
}

namespace godot {

class OpenNetRoom : public RefCounted {
    GDCLASS(OpenNetRoom, RefCounted)

public:
    enum {
        STATE_IDLE = -1,   /* not started, or closed */
        /* the kit's own states follow: PSNR_ROOM_CONNECTING_SERVER, _IN_ROOM, _FAILED */
    };

    /* Local results of send and broadcast (the kit's errors, 1 to 12, are PSNR_ROOM_E_*). */
    enum {
        E_NOT_IN_ROOM = -1,
        E_ARG = -2,
        E_TOO_LARGE = -3,
        E_NO_LINK = -4,
        E_BUSY = -5,
    };

    OpenNetRoom();
    ~OpenNetRoom() override;

    int host_room(const String& host, int port, const String& name, const Dictionary& options);
    int join_room(const String& host, int port, const String& name, const String& room, const Dictionary& options);
    void poll();
    void close();

    int get_state() const;
    int get_error() const;
    String get_error_text() const;
    String get_room_text() const;
    String get_code() const;
    int64_t get_room_id() const;
    int get_my_id() const;
    int get_owner_id() const;
    bool is_owner() const;
    int get_member_count() const;
    int get_max_members() const;
    Array get_members() const;
    Dictionary get_member(int member_id) const;
    int get_link(int member_id) const;
    int get_rtt_ms(int member_id) const;

    int send(int member_id, const PackedByteArray& data);
    int broadcast(const PackedByteArray& data);
    Dictionary receive();

    void set_auto_receive(bool on) { auto_receive_ = on; }
    bool get_auto_receive() const { return auto_receive_; }

    static Dictionary parse_room_text(const String& text);
    static String link_name(int link);
    static String error_text(int code);
    static String public_host();   /* the same as OpenNetClient.public_host(); DEFAULT_PORT is its port */

protected:
    static void _bind_methods();

private:
    int start(const String& host, int port, const String& name, int role, const String& room, const Dictionary& options);
    void drain_events();
    void after_step();

    psnr_room_kit* r_ = nullptr;
    open_net::Worker worker_;
    std::shared_ptr<psnr_room_kit*> job_;
    int last_state_ = STATE_IDLE;
    int error_ = PSNR_ROOM_E_NONE;
    bool auto_receive_ = true;
    int max_per_poll_ = 1024;
    std::vector<uint8_t> rx_;   /* one receive buffer, allocated once */
};

} // namespace godot

#endif
