// SPDX-License-Identifier: MIT
#pragma once

#include "../room_snapshot.hpp"

#include <array>
#include <optional>
#include <string>
#include <vector>

namespace Rml { class Context; class ElementDocument; }

namespace open_net::overlay {

using rooms::Snapshot;
using rooms::capture;

enum class Button { toggle, up, down, left, right, accept, back, erase, count };
enum class InputSource : unsigned { controller = 1, stick = 2, keyboard = 4 };
enum class Action { host, join_code, join_public, leave, cancel };

struct Command {
    Action action;
    std::uint64_t session; // Reject at the game boundary if the session has advanced.
    std::string code;
    std::uint64_t room_id{};
};

struct PublicRoom {
    std::uint64_t id;
    int players;
    int capacity;
};

struct State {
    Snapshot room;
    std::string invite; // Optional, only visible after an explicit reveal.
    // Supply only title-compatible, joinable entries from the game's own search.
    std::optional<std::vector<PublicRoom>> public_rooms;
};

// One instance per menu. Construct and destroy on the UI thread inside the
// lifetime of the host context. The host owns Context::Update and Render.
class RoomOverlay {
public:
    RoomOverlay(Rml::Context& context, const std::string& document_path);
    ~RoomOverlay();
    RoomOverlay(const RoomOverlay&) = delete;
    RoomOverlay& operator=(const RoomOverlay&) = delete;

    bool ready() const { return document != nullptr; }
    bool visible() const { return shown; }
    void show(bool open);
    void reset_input(); // Focus loss or controller removal. Hides the menu.
    // True consumes this edge, including the release following dismissal.
    bool input(Button button, bool down, InputSource source = InputSource::controller);

    // Publish on the UI thread. Increase room.session on every command result
    // (including failure) and every reconnect. Older snapshots are ignored.
    void publish(State next);
    std::optional<Command> take_command();

private:
    enum class Page { home, code, review, rooms, leave };
    void press(Button button);
    void select(Page next);
    void submit(Action action);
    void draw();
    int choices() const;
    bool active() const;
    bool busy() const;

    Rml::ElementDocument* document{};
    State state{};
    bool connection_lost{};
    Page page{Page::home};
    int cursor{};
    int roster_page{};
    bool shown{}, revealed{}, pending{}, keyboard{true};
    std::array<unsigned, static_cast<unsigned>(Button::count)> held{};
    std::string typed, markup;
    std::uint64_t selected_room{};
    std::optional<Command> command;
};

} // namespace open_net::overlay
