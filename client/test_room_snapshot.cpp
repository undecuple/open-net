// SPDX-License-Identifier: MIT
// Run with TestCClientRoomSnapshot against its disposable loopback server.
#include "room_snapshot.hpp"

#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <memory>
#include <stdexcept>
#include <thread>
#include <type_traits>

using open_net_demo::capture;
using open_net_demo::Snapshot;
using Clock = std::chrono::steady_clock;
using Room = std::unique_ptr<psnr_room_kit, decltype(&psnr_room_close)>;
using Phase = Snapshot::Phase;
using Access = Snapshot::Access;
static_assert(std::is_trivially_copyable_v<Snapshot>);
static_assert(std::is_same_v<Snapshot, open_net::rooms::Snapshot>);

static void check(bool ok, const char* label)
{
    if (!ok) throw std::runtime_error(label);
}

template<class Predicate>
static void until(Predicate done, const char* message)
{
    const auto end = Clock::now() + std::chrono::seconds(6);
    while (!done()) {
        check(Clock::now() < end, message);
        std::this_thread::sleep_for(std::chrono::milliseconds(2));
    }
}

static int receive(psnr_room_kit* r)
{
    char b[32]{};
    const int n = psnr_room_recv(r, nullptr, b, sizeof b, 0);
    check(n >= 0, "game receive");
    if (n) check(n == 4 && std::memcmp(b, "sync", 4) == 0, "payload");
    return n;
}

static void exercise(std::uint16_t port, bool relay)
{
    const std::uint64_t session = relay ? 2 : 1;
    psnr_room_config cfg{};
    psnr_room_config_init(&cfg);
    std::strcpy(cfg.host, "127.0.0.1");
    std::strcpy(cfg.title, "ROOM-TEST");
    std::strcpy(cfg.name, relay ? "hostB" : "hostA");
    cfg.port = port;
    cfg.connect_ms = 2000;
    cfg.relay = relay ? PSNR_ROOM_RELAY_ONLY : PSNR_ROOM_DIRECT_ONLY;
    Room host(psnr_room_start(&cfg), psnr_room_close);
    check(capture(host.get(), session).phase == Phase::connecting, "host start");
    check(psnr_room_wait(host.get(), 4000) == PSNR_ROOM_IN_ROOM, "host admission");
    check(std::strlen(psnr_room_code(host.get())) == PSNR_ROOMKIT_CODE_LEN, "invite");

    std::strcpy(cfg.code, psnr_room_code(host.get()));
    cfg.role = PSNR_ROOM_JOIN;
    std::strcpy(cfg.name, relay ? "guestB" : "guestA");
    Room guest(psnr_room_start(&cfg), psnr_room_close);
    check(guest && psnr_room_wait(guest.get(), 4000) == PSNR_ROOM_IN_ROOM, "guest admission");
    const int path = relay ? PSNR_ROOM_LINK_RELAY : PSNR_ROOM_LINK_DIRECT;
    until([&]() {
        receive(host.get());
        receive(guest.get());
        const auto a = capture(host.get(), session);
        const auto b = capture(guest.get(), session);
        return a.count == 1 && b.count == 1 && a.peers[0].path == path && b.peers[0].path == path;
    }, "peer link");
    const auto retained = capture(guest.get(), session);
    const auto owner = capture(host.get(), session);
    check(owner.phase == Phase::active && retained.phase == Phase::active, "active phase");
    check(owner.access == Access::invite_only && retained.access == Access::invite_only, "invite admission");
    check(owner.owner && !retained.owner && retained.peers[0].owner && !owner.peers[0].owner, "ownership");
    check(owner.self && retained.self && owner.self != retained.self, "distinct IDs");
    psnr_room_member info{};
    check(psnr_room_member_info_by_id(guest.get(), owner.self, &info) && retained.peers[0].rtt_ms == info.rtt_ms,
          "round trip");
    check(retained.peers[0].id == owner.self && owner.peers[0].id == retained.self, "member IDs");

    // Leave the events on the host and the datagram for the guest while the menu reads both rosters.
    check(psnr_room_send(host.get(), retained.self, "sync", 4) == 1, "send");
    for (int i = 0; i < 100; ++i) {
        const auto a = capture(host.get(), session);
        const auto b = capture(guest.get(), session);
        check(a.count == 1 && a.session == session && a.peers[0].path == path, "host snapshot");
        check(b.count == 1 && b.session == session && b.peers[0].path == path, "guest snapshot");
    }
    until([&]() { return receive(guest.get()) == 4; }, "data still available to game");
    bool joined = false, linked = false;
    psnr_room_event ev{};
    while (psnr_room_next_event(host.get(), &ev)) {
        if (ev.member_id != retained.self) continue;
        if (ev.type == PSNR_ROOM_EV_MEMBER_JOINED) joined = true;
        if (ev.type == PSNR_ROOM_EV_MEMBER_LINKED && ev.path == path) linked = true;
    }
    check(joined && linked, "events still available to game");

    host.reset();
    until([&]() {
        receive(guest.get());
        const auto s = capture(guest.get(), session);
        return s.owner && s.count == 0;
    }, "ownership transfer");
    guest.reset();
    check(retained.count == 1 && retained.peers[0].id == owner.self && !retained.owner,
          "retained copy after shutdown");
    const auto empty = capture(nullptr, session + 1);
    check(empty.phase == Phase::idle && empty.access == Access::unknown &&
          empty.count == 0 && empty.session != retained.session, "reset");
    std::puts(relay ? "relay snapshot passed" : "direct snapshot passed");
}

static void public_room(std::uint16_t port)
{
    psnr_room_config cfg{};
    psnr_room_config_init(&cfg);
    std::strcpy(cfg.host, "127.0.0.1");
    std::strcpy(cfg.title, "ACCESS-TEST");
    std::strcpy(cfg.name, "owner");
    cfg.port = port;
    cfg.public_room = 1;
    Room host(psnr_room_start(&cfg), psnr_room_close);
    check(capture(host.get(), 1, cfg).access == Access::unknown, "unconfirmed host");
    check(psnr_room_wait(host.get(), 4000) == PSNR_ROOM_IN_ROOM &&
          capture(host.get(), 1).access == Access::unknown &&
          capture(host.get(), 1, cfg).access == Access::public_room, "explicit public host");

    cfg.role = PSNR_ROOM_JOIN;
    cfg.room = psnr_room_id(host.get());
    std::strcpy(cfg.name, "guest");
    std::strcpy(cfg.code, "ABCD2345");
    Room failed(psnr_room_start(&cfg), psnr_room_close);
    check(psnr_room_wait(failed.get(), 4000) == PSNR_ROOM_FAILED &&
          psnr_room_error(failed.get()) == PSNR_ROOM_E_NOT_FOUND, "no retry with stale public ID");
    const auto rejected = capture(failed.get(), 2);
    check(rejected.phase == Phase::failed && rejected.access == Access::unknown &&
          !psnr_room_id(failed.get()) && !psnr_room_code(failed.get())[0], "rejected invite cleared");

    // A fresh, deliberate ID join can succeed. A one-use grant can also admit
    // a player by ID, so the guest cannot infer visibility from that alone.
    cfg.code[0] = 0;
    Room guest(psnr_room_start(&cfg), psnr_room_close);
    check(psnr_room_wait(guest.get(), 4000) == PSNR_ROOM_IN_ROOM &&
          capture(guest.get(), 3, cfg).access == Access::unknown, "ID join leaves visibility unknown");
}

int main(int argc, char** argv) try {
    check(argc == 2, "usage: test_room_snapshot PORT");
    char* end = nullptr;
    const long port = std::strtol(argv[1], &end, 10);
    check(*end == '\0' && port > 0 && port <= 65535, "loopback port");
    psnr_room_config bad{};
    Room failed(psnr_room_start(&bad), psnr_room_close);
    const auto s = capture(failed.get(), 0);
    check(s.phase == Phase::failed && s.error == PSNR_ROOM_E_ARG && s.count == 0, "invalid setup");
    exercise(static_cast<std::uint16_t>(port), false);
    exercise(static_cast<std::uint16_t>(port), true);
    public_room(static_cast<std::uint16_t>(port));
    return 0;
} catch (const std::exception& e) {
    std::fprintf(stderr, "FAIL %s\n", e.what());
    return 1;
}
