// SPDX-License-Identifier: MIT
#include "host.hpp"
#include "../pair/room_snapshot.hpp"
#include <cmath>
#include <cstdio>
#include <vector>

namespace sample {
namespace {

using Access = Snapshot::Access;

void check(bool ok, const char* message)
{
    if (!ok) throw std::runtime_error(message);
}

struct Pad {
    Host& host;
    int index;
    SDL_Joystick* stick;

    explicit Pad(Host& h) : host(h) { attach(); }

    void attach()
    {
        index = SDL_JoystickAttachVirtual(SDL_JOYSTICK_TYPE_GAMECONTROLLER,
            SDL_CONTROLLER_AXIS_MAX, SDL_CONTROLLER_BUTTON_MAX, 0);
        check(index >= 0, "SDL attach virtual controller");
        host.poll();
        check(host.pad && SDL_GameControllerGetJoystick(host.pad) == SDL_JoystickFromInstanceID(
            SDL_JoystickGetDeviceInstanceID(index)), "SDL controller device added");
        stick = SDL_GameControllerGetJoystick(host.pad);
    }

    void edge(int id, bool down)
    {
        check(!SDL_JoystickSetVirtualButton(stick, id, down), "SDL virtual button");
        SDL_JoystickUpdate();
        host.poll();
    }

    void tap(int id)
    {
        int before = host.presses;
        int up = host.releases;
        edge(id, true);
        edge(id, false);
        check(host.presses == before + 1 && host.releases == up + 1, "controller press/release routing");
    }

    void axis(int value)
    {
        check(!SDL_JoystickSetVirtualAxis(stick, SDL_CONTROLLER_AXIS_LEFTY, value), "SDL virtual axis");
        SDL_JoystickUpdate();
        host.poll();
    }

    void detach()
    {
        check(!SDL_JoystickDetachVirtual(index), "SDL controller detach");
        host.poll();
        check(!host.pad && !host.overlay.visible(), "disconnect closes menu");
    }
};

constexpr int start = SDL_CONTROLLER_BUTTON_START, a = SDL_CONTROLLER_BUTTON_A;
constexpr int b = SDL_CONTROLLER_BUTTON_B, x = SDL_CONTROLLER_BUTTON_X;
constexpr int down = SDL_CONTROLLER_BUTTON_DPAD_DOWN, right = SDL_CONTROLLER_BUTTON_DPAD_RIGHT;

std::string focused(Host& host)
{
    auto* node = host.context.GetFocusElement();
    check(node && node->GetId() == "picked", "RmlUi selected element lacks focus");
    return node->GetInnerRML();
}

bool contains(Host& host, const std::string& label)
{
    auto* focus = host.context.GetFocusElement();
    auto* doc = focus ? focus->GetOwnerDocument() : nullptr;
    auto* panel = doc ? doc->GetElementById("panel") : nullptr;
    return panel && panel->GetInnerRML().find(label) != std::string::npos;
}

// A rendered highlight alone cannot catch an inline roster or a shifted grid.
// Check the positions calculated by RmlUi after layout, at each tested scale.
void check_layout(Rml::Element& card)
{
    auto* content = card.QuerySelector(".content");
    auto* footer = card.QuerySelector(".footer");
    check(content && footer, "skin content and footer");
    Rml::ElementList keys;
    content->GetElementsByClassName(keys, "key");
    check(keys.empty() || keys.size() == 32, "invite grid size");
    float bottom = content->GetAbsoluteTop();
    for (int i = 0; i < content->GetNumChildren(); ++i) {
        auto* row = content->GetChild(i);
        if (row->IsClassSet("key")) continue;
        check(row->GetOffsetWidth() > 0.9f * content->GetOffsetWidth() &&
            row->GetAbsoluteTop() >= bottom - 1, "menu rows overlap or wrap");
        bottom = row->GetAbsoluteTop() + row->GetOffsetHeight();
        if (auto* status = row->QuerySelector("span")) {
            check(status->GetAbsoluteTop() >= row->GetAbsoluteTop() - 1 &&
                status->GetAbsoluteTop() + status->GetOffsetHeight() <= bottom + 1,
                "member status outside its row");
        }
    }
    for (size_t i = 0; i < keys.size(); ++i) {
        auto* key = keys[i];
        check(key->GetAbsoluteTop() >= bottom - 1 &&
            std::abs(key->GetAbsoluteTop() - keys[i / 8 * 8]->GetAbsoluteTop()) < 1 &&
            std::abs(key->GetAbsoluteLeft() - keys[i % 8]->GetAbsoluteLeft()) < 1, "invite grid alignment");
        if (i % 8) check(key->GetAbsoluteLeft() >= keys[i - 1]->GetAbsoluteLeft() +
            keys[i - 1]->GetOffsetWidth(), "overlapping keys");
        if (i >= 8) check(key->GetAbsoluteTop() >= keys[i - 8]->GetAbsoluteTop() +
            keys[i - 8]->GetOffsetHeight(), "overlapping grid rows");
    }
    if (!keys.empty()) bottom = keys.back()->GetAbsoluteTop() + keys.back()->GetOffsetHeight();
    check(bottom < footer->GetAbsoluteTop(), "controls overlap hints");
}

using Pixels = std::vector<unsigned char>;
void enter_invite(Pad& pad, const std::string& code);
void invite_changes(Host& host, Pad& pad, State state);
void recovery(Host& host, Pad& pad, State state, const Pixels& roster);

Pixels capture_frame(Host& host, const char* file = nullptr, bool expect_selection = true)
{
    int w{}, h{};
    SDL_GetRendererOutputSize(host.renderer, &w, &h);
    Pixels pixels(w * h * 4);
    std::unique_ptr<SDL_Surface, decltype(&SDL_FreeSurface)> surface(
        SDL_CreateRGBSurfaceWithFormatFrom(pixels.data(), w, h, 32, w * 4, SDL_PIXELFORMAT_RGBA32),
        SDL_FreeSurface);
    check(bool(surface), "SDL capture surface");
    host.frame(surface.get());
    if (file) check(IMG_SavePNG(surface.get(), file) == 0, "PNG export");

    if (host.overlay.visible()) {
        auto* focus = host.context.GetFocusElement();
        check(focus && (expect_selection ? focus->GetId() == "picked" : focus == focus->GetOwnerDocument()),
            "expected control focus or a busy document");
        auto* card = focus->GetOwnerDocument()->GetElementById("card");
        check(card && card->GetAbsoluteLeft() >= 0 && card->GetAbsoluteTop() >= 0 &&
            card->GetAbsoluteLeft() + card->GetOffsetWidth() <= w &&
            card->GetAbsoluteTop() + card->GetOffsetHeight() <= h, "overlay outside viewport");
        check_layout(*card);
        int glyphs = 0, highlight = 0;
        for (int y = 0; y < h; ++y) for (int col = 0; col < w; ++col) {
            const auto* p = &pixels[(w * y + col) * 4];
            if (p[0] > 200 && p[1] > 230 && p[2] > 205) ++glyphs;
            if (expect_selection && p[0] == 167 && p[1] == 216 && p[2] == 176 &&
                col >= focus->GetAbsoluteLeft() && col < focus->GetAbsoluteLeft() + focus->GetOffsetWidth() &&
                y >= focus->GetAbsoluteTop() && y < focus->GetAbsoluteTop() + focus->GetOffsetHeight()) ++highlight;
        }
        check(glyphs > 75 && (!expect_selection || highlight > 300), "missing rendered text or selection pixels");
        if (file) std::printf("%s %dx%d text=%d selection=%d\n", file, w, h, glyphs, highlight);
    }
    return pixels;
}

// Keyboard events are injected into SDL's queue. The controller instead
// uses SDL's virtual joystick API. Both go through the interactive adapter.
void tap_key(Host& host, SDL_Keycode key)
{
    const int presses = host.key_presses, releases = host.key_releases;
    for (int i = 0; i < 3; ++i) {
        SDL_Event event{};
        event.type = i == 2 ? SDL_KEYUP : SDL_KEYDOWN;
        event.key.windowID = SDL_GetWindowID(host.window);
        event.key.state = i == 2 ? SDL_RELEASED : SDL_PRESSED;
        event.key.repeat = i == 1;
        event.key.keysym.sym = key;
        check(SDL_PushEvent(&event) == 1, "queue keyboard event");
    }
    host.poll();
    check(host.key_presses == presses + 1 && host.key_releases == releases + 1,
        "keyboard repeat or release routed incorrectly");
}

void keyboard(Host& host)
{
    const auto background = capture_frame(host);
    auto* game = host.context.GetFocusElement();
    Pixels first;
    for (int i = 0; i < 3; ++i) {
        tap_key(host, SDLK_TAB);
        tap_key(host, SDLK_DOWN);
        tap_key(host, SDLK_RETURN);
        tap_key(host, SDLK_RIGHT);
        tap_key(host, SDLK_RETURN);
        tap_key(host, SDLK_BACKSPACE);
        tap_key(host, SDLK_LEFT);
        tap_key(host, SDLK_UP);
        check(focused(host) == "R" && contains(host, "Backspace") && !contains(host, "1___"),
            "keyboard grid controls or hints");
        if (!i) first = capture_frame(host, "open-net-overlay-keyboard.png");
        else check(first == capture_frame(host), "keyboard reopen changed pixels");
        tap_key(host, SDLK_ESCAPE);
        check(focused(host) == "Host a room" && !host.overlay.take_command(), "cancel invite");
        tap_key(host, i == 1 ? SDLK_TAB : SDLK_ESCAPE);
        check(!host.overlay.visible() && background == capture_frame(host) &&
            host.context.GetFocusElement() == game, "keyboard close did not restore game");
    }
    std::puts("PASS injected SDL keyboard, repeat suppression, reopen and focus return");
}

void fixtures(Host& host, Pad& pad)
{
    auto& menu = host.overlay;
    auto background = capture_frame(host);
    auto* previous = host.context.GetFocusElement();
    check(previous && !menu.visible(), "initial game focus");
    pad.edge(a, true);
    pad.edge(a, false);
    check(host.presses == 0 && host.releases == 0, "hidden menu stole input");
    State state{};
    state.public_rooms = std::vector<PublicRoom>{{35, 1, 4}, {36, 4, 4}, {37, 2, 8}};
    menu.publish(state);
    pad.tap(start);
    auto open = capture_frame(host, "open-net-overlay-home.png");
    check(open != background && open == capture_frame(host) && focused(host) == "Host a room",
        "deterministic open frame");
    // A keyboard tap must not release a controller direction still held.
    const int releases = host.releases;
    pad.edge(down, true);
    tap_key(host, SDLK_DOWN);
    pad.edge(down, false);
    check(focused(host) == "Enter invite" && host.releases == releases + 1, "overlapping input releases");
    pad.tap(SDL_CONTROLLER_BUTTON_DPAD_UP);
    pad.axis(6000);
    pad.axis(23000);
    pad.axis(12000);
    pad.axis(24000);
    pad.axis(0);
    check(host.axes == 1 && focused(host) == "Enter invite" && open != capture_frame(host), "stick hysteresis");
    pad.tap(a);
    pad.tap(right);
    pad.tap(a);
    pad.tap(x);
    pad.tap(down);
    pad.tap(a);
    pad.tap(right);
    pad.tap(a);
    pad.tap(right);
    pad.tap(a);
    check(contains(host, "9AB_"), "entered symbols");
    capture_frame(host, "open-net-overlay-invite.png");
    for (int i = 0; i < 5; ++i) pad.tap(a);
    check(focused(host) == "Join room" && !menu.take_command(), "invite requires review");
    capture_frame(host);
    pad.tap(b);
    pad.tap(a);
    pad.tap(a);
    auto join = menu.take_command();
    check(join && join->action == Action::join_code && join->code == "9ABBBBB0", "invite edit");
    pad.tap(a);
    check(!menu.take_command(), "duplicate submission");
    state.room.session++;
    state.room.phase = Phase::failed;
    state.room.error = PSNR_ROOM_E_FULL;
    menu.publish(state);
    check(contains(host, "room is full"), "error state");
    capture_frame(host);
    pad.tap(down);
    pad.tap(down);
    pad.tap(a);
    pad.tap(down);
    check(focused(host).find("37") != std::string::npos, "skip full public rooms");
    capture_frame(host);
    pad.tap(a);
    state.public_rooms->pop_back();
    menu.publish(state);
    check(focused(host) == "Host a room" && !menu.take_command(), "expired public room");
    pad.tap(down);
    pad.tap(down);
    pad.tap(a);
    pad.tap(a);
    pad.tap(a);
    auto pub = menu.take_command();
    check(pub && pub->action == Action::join_public && pub->room_id == 35, "public room ID");

    state.room.session++;
    state.room.phase = Phase::active;
    state.room.error = PSNR_ROOM_E_NONE;
    state.room.access = Access::public_room;
    state.room.owner = true;
    state.room.count = 3;
    state.room.peers[0] = {2, PSNR_ROOM_LINK_DIRECT, 18, false};
    state.room.peers[1] = {3, PSNR_ROOM_LINK_RELAY, 56, false};
    state.room.peers[2] = {4, PSNR_ROOM_LINK_CONNECTING, -1, false};
    state.invite = "ABCD1234";
    menu.publish(state);
    menu.publish({});
    check(contains(host, "Public at entry") && !contains(host, "Show invite") && !contains(host, "ABCD"),
        "stale snapshot or code affected public access");
    const auto public_view = capture_frame(host, "open-net-overlay-public.png");
    state.room.access = Access::unknown;
    menu.publish(state);
    check(contains(host, "Access unknown") && !contains(host, "Show invite") && !contains(host, "ABCD") &&
        public_view != capture_frame(host, "open-net-overlay-unknown.png"), "code implied access");
    state.room.access = Access::invite_only;
    state.invite.clear();
    menu.publish(state);
    check(contains(host, "Invite-only at entry") && !contains(host, "Show invite"), "missing code changed access");
    state.invite = "ABCD1234";
    menu.publish(state);
    check(contains(host, "Direct") && contains(host, "Relay") && contains(host, "Connecting") &&
        contains(host, "Show invite") && !contains(host, "ABCD"), "mixed paths or invite leak");
    capture_frame(host, "open-net-overlay-roster.png");
    SDL_SetWindowSize(host.window, 640, 480);
    SDL_PumpEvents();
    capture_frame(host, "open-net-overlay-compact.png");
    check(host.context.GetDimensions() == Rml::Vector2i(640, 480), "resize did not reach RmlUi");
    SDL_SetWindowSize(host.window, 1280, 720);
    SDL_PumpEvents();
    const auto roster = capture_frame(host);
    check(host.context.GetDimensions() == Rml::Vector2i(1280, 720), "window size not restored");
    invite_changes(host, pad, state);
    state.room.count = 7;
    state.room.peers[6] = {8, PSNR_ROOM_LINK_INCOMPATIBLE, -1, false};
    menu.publish(state);
    pad.tap(right);
    check(contains(host, "Player 8") && contains(host, "Wrong build"), "second roster page");
    // A full room of PSNR_ROOMKIT_MAX_MEMBERS: four rows to a page, left and right wrap.
    state.room.count = PSNR_ROOMKIT_MAX_MEMBERS - 1;
    for (int i = 7; i < state.room.count; ++i)
        state.room.peers[i] = {std::uint16_t(i + 2), PSNR_ROOM_LINK_RELAY, 40 + i, false};
    menu.publish(state);
    check(contains(host, "Page 2 of 4"), "full roster page count");
    pad.tap(right);
    pad.tap(right);
    check(contains(host, "Player 16") && contains(host, "Page 4 of 4"), "last roster page");
    pad.tap(right);
    check(contains(host, "Page 1 of 4"), "roster pages wrap forward");
    pad.tap(SDL_CONTROLLER_BUTTON_DPAD_LEFT);
    check(contains(host, "Page 4 of 4") && contains(host, "Player 16"), "roster pages wrap back");
    state.room.count = 7;
    menu.publish(state);
    check(contains(host, "Page 2 of 2") && contains(host, "Player 8"), "page kept within a smaller roster");
    pad.tap(down);
    pad.tap(a);
    check(contains(host, "ABCD"), "reveal");
    pad.tap(b);
    check(!contains(host, "ABCD"), "conceal");
    pad.tap(SDL_CONTROLLER_BUTTON_DPAD_UP);
    pad.tap(a);
    check(focused(host) == "Stay in room", "safe leave default");
    capture_frame(host);
    pad.tap(a);
    check(!menu.take_command(), "cancel leave");
    pad.tap(b);
    check(capture_frame(host) == background && host.context.GetFocusElement() == previous, "game focus or pixels not restored");
    recovery(host, pad, state, roster);
    pad.detach();
    std::puts("PASS render, keyboard grid, public results, focus, resize, controller disconnect");
}

void invite_changes(Host& host, Pad& pad, State state)
{
    auto& menu = host.overlay;
    pad.tap(down);
    pad.tap(a);
    check(contains(host, "ABCD"), "owner reveal");
    state.room.owner = false;
    menu.publish(state);
    check(contains(host, "Invite-only at entry") && !contains(host, "Show invite") && !contains(host, "ABCD"),
        "former owner retained an invite");
    capture_frame(host);
    state.room.owner = true;
    menu.publish(state);
    check(contains(host, "Show invite") && !contains(host, "ABCD"), "ownership restored a reveal");
    pad.tap(a);
    state.room.self++;
    menu.publish(state);
    check(!contains(host, "ABCD"), "local player changed while revealed");
    pad.tap(a);
    state.invite = "WXYZ6789";
    menu.publish(state);
    check(!contains(host, "ABCD") && !contains(host, "WXYZ"), "code rotation retained a reveal");
    pad.tap(a);
    check(contains(host, "WXYZ"), "new code reveal");
    state.room.access = Access::unknown;
    menu.publish(state);
    check(!contains(host, "Show invite") && !contains(host, "WXYZ"), "access change retained an invite");
    pad.tap(SDL_CONTROLLER_BUTTON_DPAD_UP);
}

void recovery(Host& host, Pad& pad, State state, const Pixels& roster)
{
    auto& menu = host.overlay;
    // A late state from an earlier attempt cannot revive its pending join.
    State reconnect{};
    reconnect.room.session = 3;
    menu.publish(reconnect);
    pad.tap(start);
    pad.tap(a);
    check(contains(host, "Request pending") && !contains(host, "Invite-only"), "pending request promised access");
    const auto pending = capture_frame(host, nullptr, false);
    reconnect.room.session = 4;
    reconnect.room.phase = Phase::connecting;
    menu.publish(reconnect);
    menu.publish(state);
    check(!menu.take_command() && contains(host, "Connecting"), "reconnect invalidates pending action");
    check(pending != capture_frame(host, "open-net-overlay-connecting.png", false), "missing connection progress");
    reconnect.room.phase = Phase::failed;
    reconnect.room.error = PSNR_ROOM_E_REFUSED;
    menu.publish(reconnect);
    check(contains(host, "Room request failed") && contains(host, "Server refused access") &&
        !contains(host, "Show invite"), "missing invite rejection");
    const auto rejected = capture_frame(host, "open-net-overlay-rejected.png");
    pad.tap(a);
    auto retry = menu.take_command();
    check(retry && retry->action == Action::host && retry->session == 4, "retry after rejection");
    state.room.session = 5;
    state.room.count = 3;
    menu.publish(state);
    check(roster == capture_frame(host, "open-net-overlay-recovered.png"),
        "recovery did not restore the confirmed roster");
    pad.tap(down);
    pad.tap(a);
    check(contains(host, "ABCD"), "recovered owner reveal");
    state.room.phase = Phase::failed;
    state.room.error = PSNR_ROOM_E_SERVER;
    menu.publish(state);
    menu.publish(state);
    check(contains(host, "Connection lost") && !contains(host, "Direct") && !contains(host, "ABCD") &&
        !contains(host, "Show invite"), "lost session retained a roster or invite");
    check(rejected != capture_frame(host, "open-net-overlay-lost.png"), "loss and rejection rendered alike");
    pad.tap(a);
    state.room.session++;
    menu.publish(state);
    check(contains(host, "Room request failed") && !contains(host, "Connection lost"),
        "new admission inherited a lost connection");
    capture_frame(host);

    // All eight digits are still an invite here. A public ID requires its own selection.
    enter_invite(pad, "12345678");
    auto digits = menu.take_command();
    check(digits && digits->session == state.room.session && digits->action == Action::join_code &&
        digits->code == "12345678" && !digits->room_id, "numeric invite leaked into public join");
    psnr_room_config config{};
    config.room = 12345678;
    check(configure_join(config, *digits) && config.role == PSNR_ROOM_JOIN && config.room == 0 &&
        std::string(config.code) == "12345678", "dedicated invite armed numeric fallback");
    Command listed{Action::join_public, digits->session, {}, 12345678};
    check(configure_join(config, listed) && config.room == 12345678 && !config.code[0],
        "public selection retained an invite");
    state.room.session++;
    state.room.error = PSNR_ROOM_E_NOT_FOUND;
    menu.publish(state);
    check(focused(host) == "Host a room" && !menu.take_command(), "invite miss retried without input");
    pad.tap(b);
    std::puts("PASS numeric invite stayed code-only after recovery");
}

void enter_invite(Pad& pad, const std::string& code)
{
    pad.tap(down);
    pad.tap(a);
    const std::string alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
    int cursor = 0;
    for (char letter : code) {
        const auto next = alphabet.find(letter);
        check(next != std::string::npos, "unexpected invite symbol");
        for (int i = 0; i < (int(next) / 8 - cursor / 8 + 4) % 4; ++i) pad.tap(down);
        for (int i = 0; i < (int(next) % 8 - cursor % 8 + 8) % 8; ++i) pad.tap(right);
        pad.tap(a);
        cursor = int(next);
    }
    pad.tap(a);
}

void live(Host& host, Pad& pad, bool relay)
{
    // Separate simulated games. Each menu drives its game's sole room handle.
    const int mode = relay ? PSNR_ROOM_RELAY_ONLY : PSNR_ROOM_DIRECT_ONLY;
    const std::uint64_t session = relay ? 7 : 0;
    Game owner(relay ? "RelayHost" : "DirectHost", mode, session);
    Game guest(relay ? "RelayGuest" : "DirectGuest", mode, session + 2);
    auto& menu = host.overlay;
    auto wait = [&](Game& game, auto ready) {
        const auto end = SDL_GetTicks64() + 9000;
        do {
            host.poll();
            owner.tick();
            guest.tick();
            menu.publish(game.state());
            host.frame();
            check(game.state().room.phase != Phase::failed, "loopback admission failed");
            if (ready()) return;
            SDL_Delay(4);
        } while (SDL_GetTicks64() < end);
        throw std::runtime_error("live room timeout");
    };
    auto apply = [&](Game& game, Action expected) {
        auto cmd = menu.take_command();
        check(cmd && cmd->action == expected && game.apply(*cmd), "live command rejected");
        check(!game.apply(*cmd), "stale command accepted");
    };
    menu.publish(owner.state());
    pad.tap(start);
    pad.tap(a);
    apply(owner, Action::host);
    wait(owner, [&] { return !owner.state().invite.empty(); });
    check(owner.state().room.access == Access::invite_only && contains(host, "Invite-only at entry") &&
        contains(host, "Show invite"), "live host admission");
    // Transfer this test window to a second game with a higher session number.
    menu.publish(guest.state());
    enter_invite(pad, owner.state().invite);
    apply(guest, Action::join_code);
    // Before tick accepts the admission result, lose the controller. Reopen
    // by keyboard and cancel. The retry must retire the old worker first.
    const State joining = guest.state();
    menu.publish(joining);
    host.frame();
    check(contains(host, "Connecting"), "join progress");
    pad.detach();
    tap_key(host, SDLK_TAB);
    check(contains(host, "Cancel") && contains(host, "Esc"), "keyboard fallback on disconnect");
    if (relay) {
        // A replacement controller can overlap the keyboard fallback.
        pad.attach();
        pad.edge(b, true);
        apply(guest, Action::cancel);
        tap_key(host, SDLK_ESCAPE);
        pad.edge(b, false);
        check(menu.visible() && !menu.take_command(), "held B and Escape cancelled twice");
    } else {
        tap_key(host, SDLK_ESCAPE);
        apply(guest, Action::cancel);
        pad.attach();
    }
    menu.publish(guest.state());
    menu.publish(joining);
    State late = joining;
    late.room.phase = Phase::active;
    late.room.access = Access::invite_only;
    menu.publish(late);
    check(focused(host) == "Host a room" && !menu.take_command(),
        "late admission revived a cancelled attempt");
    enter_invite(pad, owner.state().invite);
    apply(guest, Action::join_code);
    wait(guest, [&] { return owner.linked && guest.linked; });
    check(menu.visible() && contains(host, relay ? "Relay" : "Direct") && contains(host, "Host"), "live roster");
    check(guest.state().room.access == Access::invite_only && contains(host, "Invite-only at entry") &&
        !contains(host, "Show invite") && !contains(host, relay ? "Direct" : "Relay"), "live guest admission");
    capture_frame(host); // Check actual roster pixels without exporting a live frame.
    for (bool visible : {true, false}) {
        if (!visible) pad.tap(b);
        guest.received = false;
        check(owner.send_ping(), "send game packet");
        wait(guest, [&] { return guest.received; });
        check(menu.visible() == visible, "game traffic changed overlay visibility");
    }
    pad.tap(start);
    pad.tap(down);
    pad.tap(a);
    pad.tap(down);
    pad.tap(a);
    apply(guest, Action::leave);
    wait(guest, [&] { return owner.state().room.count == 0; });
    check(focused(host) == "Host a room", "live leave");
    pad.tap(b);
    std::printf("PASS %s cancel during join, reconnect, roster, visible and hidden game packets, confirmed leave\n",
        relay ? "relay" : "direct");
}

} // namespace

void test(Host& host)
{
    SDL_RendererInfo info{};
    SDL_GetRendererInfo(host.renderer, &info);
    std::printf("SDL renderer %s, virtual game controller\n", info.name);
    keyboard(host);
    Pad pad(host);
    fixtures(host, pad);
    const auto background = capture_frame(host);
    auto* game = host.context.GetFocusElement();
    const auto documents = host.context.GetNumDocuments();
    {
        RoomOverlay fresh(host.context, "room.rml");
        Host playing{host.window, host.renderer, host.backend, host.context, fresh};
        Pad live_pad(playing);
        live(playing, live_pad, false);
        live(playing, live_pad, true);
        live_pad.detach();
        tap_key(playing, SDLK_TAB);
        capture_frame(playing); // Destroy a visible modal while the game stays alive.
        std::printf("Controller %d presses, %d releases, %d stick movements. Keyboard %d presses, %d releases.\n",
            host.presses + playing.presses, host.releases + playing.releases, host.axes + playing.axes,
            host.key_presses + playing.key_presses, host.key_releases + playing.key_releases);
    }
    check(background == capture_frame(host) && host.context.GetFocusElement() == game &&
        host.context.GetNumDocuments() == documents, "modal teardown changed game document or focus");
    std::puts("PASS visible modal teardown");
}
} // namespace sample
