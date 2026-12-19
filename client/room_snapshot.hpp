// SPDX-License-Identifier: MIT
#pragma once

#include <array>
#include <cstdint>

#include "psnr_room.h"

namespace open_net::rooms {

struct Peer {
    std::uint16_t id{};
    int path{PSNR_ROOM_LINK_CONNECTING};
    int rtt_ms{-1};
    bool owner{};
};

// Value types only. The game can reject a stale copy by comparing session numbers.
struct Snapshot {
    enum class Phase { idle, connecting, active, failed } phase{Phase::idle};
    std::uint64_t session{};
    std::uint16_t self{};
    bool owner{};
    int error{PSNR_ROOM_E_NONE};
    int count{}; // Remote members only.
    std::array<Peer, PSNR_ROOMKIT_MAX_MEMBERS - 1> peers{};
    // Access at admission only. A join by ID alone cannot establish visibility.
    enum class Access { unknown, public_room, invite_only } access{Access::unknown};
};

// Call only on the thread that owns the room, after pumping it.
// This reads the current roster without taking events or receiving game data.
inline Snapshot capture(const psnr_room_kit* room, std::uint64_t session)
{
    Snapshot out{};
    out.session = session;
    if (!room) return out;

    switch (psnr_room_state(room)) {
    case PSNR_ROOM_CONNECTING_SERVER:
        out.phase = Snapshot::Phase::connecting;
        return out;
    case PSNR_ROOM_IN_ROOM:
        out.phase = Snapshot::Phase::active;
        break;
    default:
        out.phase = Snapshot::Phase::failed;
        out.error = psnr_room_error(room);
        return out;
    }

    if (psnr_room_code(room)[0]) out.access = Snapshot::Access::invite_only;
    out.self = psnr_room_my_id(room);
    out.owner = psnr_room_is_owner(room) != 0;
    const int count = psnr_room_member_count(room);
    for (int i = 0; i < count && out.count < PSNR_ROOMKIT_MAX_MEMBERS - 1; ++i) {
        psnr_room_member m{};
        if (psnr_room_member_info(room, i, &m)) {
            out.peers[out.count++] = {m.member_id, m.link, m.rtt_ms, m.is_owner != 0};
        }
    }
    return out;
}

// Only the original host knows it deliberately created a public room.
// Pass the configuration used for this handle, never a pending retry.
inline Snapshot capture(const psnr_room_kit* room, std::uint64_t session, const psnr_room_config& admitted)
{
    Snapshot out = capture(room, session);
    if (out.phase == Snapshot::Phase::active && out.owner && out.access == Snapshot::Access::unknown &&
        admitted.role == PSNR_ROOM_HOST && admitted.public_room)
        out.access = Snapshot::Access::public_room;
    return out;
}

} // namespace open_net::rooms

// A consumer of the original example may put client/ first on its include path.
namespace open_net_demo {
using open_net::rooms::Peer;
using open_net::rooms::Snapshot;
using open_net::rooms::capture;
}
