// SPDX-License-Identifier: MIT
#pragma once

#include "room_overlay.hpp"
#include <chrono>
#include <cstring>
#include <future>
#include <memory>
#include <stdexcept>

namespace sample {

using namespace open_net::overlay;
using Room = std::unique_ptr<psnr_room_kit, decltype(&psnr_room_close)>;
using Phase = Snapshot::Phase;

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
        if (cmd.session != snapshot.room.session || admission.valid()) return false;
        if (cmd.action == Action::leave) {
            room.reset();
            linked = received = false;
            snapshot = {capture(nullptr, snapshot.room.session + 1), {}, {}};
            return true;
        }
        if (snapshot.room.phase == Phase::active) return false;
        auto config = base;
        if (cmd.action != Action::host) {
            config.role = PSNR_ROOM_JOIN;
            if (cmd.action == Action::join_code) {
                if (psnr_room_parse_text(cmd.code.c_str(), nullptr, config.code) != PSNR_ROOM_TEXT_CODE)
                    return false;
            } else config.room = cmd.room_id;
        }
        room.reset();
        linked = received = false;
        snapshot = {capture(nullptr, snapshot.room.session + 1), {}, {}};
        snapshot.room.phase = Phase::connecting;
        admission = std::async(std::launch::async, [config]() {
            Room handle(psnr_room_start(&config), psnr_room_close);
            if (handle) psnr_room_wait(handle.get(), config.timeout_ms);
            return handle;
        });
        return true;
    }

    void tick()
    {
        if (admission.valid() && admission.wait_for(std::chrono::seconds(0)) == std::future_status::ready) {
            room = admission.get();
            if (!room) {
                snapshot.room.phase = Phase::failed;
                snapshot.room.error = PSNR_ROOM_E_SYSTEM;
            }
        }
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
    psnr_room_config base{};
    Room room{nullptr, psnr_room_close};
    std::future<Room> admission;
    State snapshot{};
};
} // namespace sample
