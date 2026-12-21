/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * OpenNetClient - the lobby: one connection to an open-net server (client/psnr.h) for rooms, room data and messages,
 * scores and invites. Requests go out at once and their replies, like the server's pushes, come back as signals from
 * poll(), which the game calls every frame. Connecting and signing in run on a worker thread (see worker.hpp).
 */
#ifndef OPEN_NET_CLIENT_HPP
#define OPEN_NET_CLIENT_HPP

#include "worker.hpp"

#include <godot_cpp/classes/ref_counted.hpp>
#include <godot_cpp/variant/array.hpp>
#include <godot_cpp/variant/dictionary.hpp>
#include <godot_cpp/variant/packed_byte_array.hpp>
#include <godot_cpp/variant/packed_int64_array.hpp>
#include <godot_cpp/variant/packed_string_array.hpp>
#include <godot_cpp/variant/string.hpp>

#include <cstdint>
#include <memory>
#include <string>
#include <unordered_map>
#include <vector>

extern "C" {
#include "psnr.h"
#include "psnr_room.h"
}

namespace godot {

class OpenNetClient : public RefCounted {
    GDCLASS(OpenNetClient, RefCounted)

public:
    enum {
        STATE_DISCONNECTED = 0,
        STATE_CONNECTING = 1,
        STATE_CONNECTED = 2,
    };

    /* Local error codes (the server's ERROR codes are 1 to 11, and PSNR_E_POLICY is 1000). */
    enum {
        E_NOT_CONNECTED = -1,
        E_ARG = -2,
        E_BUSY = -3,
        E_SIGN_IN_REQUIRED = -4,
        E_TIMEOUT = -5,
        E_IO = -6,
        E_UNREACHABLE = -7,
        E_BAD_REPLY = -8,
    };

    OpenNetClient();
    ~OpenNetClient() override;

    /* Session. */
    int connect_to_server(const String& host, int port, const String& title, const String& online_id,
                          const Dictionary& options);
    int sign_in(const PackedByteArray& pass);
    void disconnect_from_server();
    void poll();

    int get_state() const { return state_; }
    bool is_busy() const { return worker_.busy(); }
    bool is_online_play_available() const;
    bool is_signed_in() const { return signed_in_; }
    bool has_cap(int64_t bit) const { return (caps_ & static_cast<uint32_t>(bit)) != 0; }
    int64_t get_caps() const { return caps_; }
    String get_server_version() const;
    int64_t get_user_id() const { return user_id_; }
    int get_rtt_ms() const;

    /* Requests: each returns the request id (above 0), or a negative E_* code when nothing was sent. */
    int64_t get_server_caps();
    int64_t create_room(int max_members, int64_t flags, const PackedByteArray& external, const PackedByteArray& internal,
                        const PackedByteArray& member_data);
    int64_t search_rooms(int start, int max, int64_t flag_mask, int64_t flag_value);
    int64_t join_room(int64_t room_id, const PackedByteArray& member_data);
    int64_t join_by_code(const String& code, const PackedByteArray& member_data);
    int64_t leave_room(int64_t room_id);
    int64_t set_room_data(int64_t room_id, int which, const PackedByteArray& data);
    int64_t set_room_flags(int64_t room_id, int64_t flags);
    int64_t send_room_message(int64_t room_id, const PackedByteArray& data, int to_member);
    int64_t kick_member(int64_t room_id, int member_id);
    int64_t set_room_access(int64_t room_id, bool invite_only);
    int64_t get_room_access(int64_t room_id);
    int64_t set_member_data(int64_t room_id, const PackedByteArray& data);
    int64_t get_rooms(const PackedInt64Array& room_ids);
    int64_t get_users(const PackedStringArray& names, bool with_room);
    int64_t send_invite(const String& to, int64_t room_id, const PackedByteArray& subject, const PackedByteArray& body,
                        const PackedByteArray& data);
    int64_t record_score(int64_t board, int64_t score, int order, const PackedByteArray& comment);
    int64_t get_ranking(int64_t board, int64_t start, int count);
    int64_t get_ranking_by_id(int64_t board, const PackedStringArray& names);

    static String error_text(int code);

    /* The public server a game may preset (play.undecuple.com; DEFAULT_PORT is its port), and a reader for server
     * text: "host", "host:port" or an IPv4 address, giving {ok, host, port, error}. Neither opens anything: only
     * connect_to_server contacts the network. A string cannot be a class constant in GDExtension, hence a method. */
    static String public_host();
    static Dictionary parse_server(const String& text);

    struct Job;   /* a connect or sign-in on the worker; defined in the .cpp */

protected:
    static void _bind_methods();

private:
    enum Kind : uint8_t {
        K_CAPS, K_ROOM, K_LIST, K_OK, K_ACCESS, K_SCORE, K_RANKING, K_USERS, K_USERS_ROOM, K_EXTERNAL
    };

    int64_t send(uint8_t type, Kind kind, const std::vector<uint8_t>& body);
    int64_t ready_for_request() const;
    void start_job(const std::shared_ptr<Job>& job);
    void finish_job();
    void dispatch(const psnr_msg& m);
    void dispatch_reply(const psnr_msg& m, Kind kind);
    void dispatch_push(const psnr_msg& m);
    void close_client();

    psnr_client* c_ = nullptr;
    int state_ = STATE_DISCONNECTED;
    open_net::Worker worker_;
    std::shared_ptr<Job> job_;
    std::unordered_map<uint32_t, Kind> pending_;
    std::vector<uint8_t> body_;   /* reused for every request body */

    uint32_t user_id_ = 0;
    uint32_t caps_ = 0;
    std::string version_;
    bool pass_hint_ = false;
    bool signed_in_ = false;
    uint32_t want_ = 0;
    std::string compat_key_;
    bool compat_key_set_ = false;
    int step_ms_ = 5000;
};

} // namespace godot

#endif
