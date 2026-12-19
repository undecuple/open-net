// SPDX-License-Identifier: MIT
#pragma once

#include "room_overlay.hpp"
#include <chrono>
#include <cstring>
#include <future>
#include <memory>
#include <stdexcept>
#include <utility>

namespace sample {

using namespace open_net::overlay;
using Room = std::unique_ptr<psnr_room_kit, decltype(&psnr_room_close)>;
using Phase = Snapshot::Phase;

// A dedicated invite never inherits an ID from a previous public selection.
inline bool configure_join(psnr_room_config& config, const Command& cmd)
{
    config.role = PSNR_ROOM_JOIN;
    config.room = 0;
    config.code[0] = 0;
    if (cmd.action == Action::join_code)
        return psnr_room_parse_text(cmd.code.c_str(), nullptr, config.code) == PSNR_ROOM_TEXT_CODE;
    if (cmd.action != Action::join_public || !cmd.room_id || cmd.room_id > PSNR_ROOM_MAX) return false;
    config.room = cmd.room_id;
    return true;
}

// The sample game owns the network connection. Only admission moves to a
// worker, since the first step can block. The future transfers sole ownership.
class Game {
public:
    explicit Game(const char* name, int relay = PSNR_ROOM_RELAY_FALLBACK, std::uint64_t session = 0)
    {
        if (!*name || std::strlen(name) > PSNR_ONLINE_ID_MAX)
            throw std::runtime_error("Choose a player name of 1 to 16 bytes");
        psnr_room_config_init(&base);
        snapshot.room.session = session;
        std::strcpy(base.host, "127.0.0.1");
        std::strcpy(base.title, "DEVL00001_00");
        std::strcpy(base.name, name);
        base.port = 36100;
        base.relay = relay;
        base.timeout_ms = 5000;
    }

    bool apply(const Command& cmd)
    {
        if (cmd.session != snapshot.room.session) return false;
        if (cmd.action == Action::leave || cmd.action == Action::cancel) {
            const auto expected = cmd.action == Action::leave ? Phase::active : Phase::connecting;
            if (snapshot.room.phase != expected) return false;
            queued.reset();
            room.reset();
            linked = received = false;
            snapshot = {capture(nullptr, snapshot.room.session + 1), {}, {}};
            return true;
        }
        if (snapshot.room.phase == Phase::active || snapshot.room.phase == Phase::connecting) return false;
        auto config = base;
        if (cmd.action != Action::host && !configure_join(config, cmd)) return false;
        room.reset();
        linked = received = false;
        snapshot = {capture(nullptr, snapshot.room.session + 1), {}, {}};
        snapshot.room.phase = Phase::connecting;
        queued = config;
        start_queued();
        return true;
    }

    void tick()
    {
        // Drop a cancelled worker's handle before any retry can sign in.
        if (admission.valid() && admission.wait_for(std::chrono::seconds(0)) == std::future_status::ready) {
            auto result = admission.get();
            if (admission_session == snapshot.room.session) {
                room = std::move(result);
                if (!room) {
                    snapshot.room.phase = Phase::failed;
                    snapshot.room.error = PSNR_ROOM_E_SYSTEM;
                }
            }
        }
        start_queued();
        if (!room) return;
        if (psnr_room_state(room.get()) == PSNR_ROOM_CONNECTING_SERVER) psnr_room_step(room.get(), 0);
        // The game continues to handle its own packets and events while the menu is open.
        char packet[PSNR_ROOMKIT_MAX_PAYLOAD];
        for (int i = 0; i < 16 && psnr_room_state(room.get()) == PSNR_ROOM_IN_ROOM; ++i) {
            int n = psnr_room_recv(room.get(), nullptr, packet, sizeof packet, 0);
            if (n <= 0) break;
            if (n == 4 && !std::memcmp(packet, "ping", 4)) received = true;
        }
        psnr_room_event event{};
        while (psnr_room_next_event(room.get(), &event))
            if (event.type == PSNR_ROOM_EV_MEMBER_LINKED) linked = true;
        snapshot.room = capture(room.get(), snapshot.room.session);
        if (snapshot.room.phase == Phase::active && snapshot.room.owner)
            snapshot.invite = psnr_room_code(room.get());
        else snapshot.invite.clear();
    }

    const State& state() const { return snapshot; }
    bool send_ping() { return psnr_room_broadcast(room.get(), "ping", 4) == 1; }
    bool received{}, linked{};

private:
    void start_queued()
    {
        // Replacing a running async future can block the UI and start a second
        // login. Wait for tick() to retire it first, then start the latest retry.
        if (admission.valid() || !queued) return;
        admission_session = snapshot.room.session;
        admission = std::async(std::launch::async, [config = *queued]() {
            Room handle(psnr_room_start(&config), psnr_room_close);
            // Only the first step can block. Complete the rest in tick().
            if (handle) psnr_room_step(handle.get(), 0);
            return handle;
        });
        queued.reset();
    }

    psnr_room_config base{};
    std::optional<psnr_room_config> queued;
    std::uint64_t admission_session{};
    Room room{nullptr, psnr_room_close};
    std::future<Room> admission;
    State snapshot{};
};
} // namespace sample
