// SPDX-License-Identifier: MIT
#include "room_overlay.hpp"

#include <RmlUi/Core.h>
#include <algorithm>
#include <utility>

namespace open_net::overlay {

using Access = Snapshot::Access;
using Phase = Snapshot::Phase;
using std::string;
using std::to_string;

namespace {
constexpr char alphabet[] = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
constexpr int rows = 4;

string access_label(Access access)
{
    switch (access) {
    case Access::invite_only: return "Invite-only at entry";
    case Access::public_room: return "Public at entry";
    default: return "Access unknown";
    }
}

string path_label(int link)
{
    switch (link) {
    case PSNR_ROOM_LINK_CONNECTING: return "Connecting";
    case PSNR_ROOM_LINK_DIRECT: return "Direct";
    case PSNR_ROOM_LINK_RELAY: return "Relay";
    case PSNR_ROOM_LINK_INCOMPATIBLE: return "Wrong build";
    case PSNR_ROOM_LINK_GONE: return "Left room";
    default: return "Unknown";
    }
}

string error_label(int error)
{
    switch (error) {
    case PSNR_ROOM_E_TIMEOUT: return "Joining timed out. Please retry.";
    case PSNR_ROOM_E_SERVER: return "Check the server connection and retry.";
    case PSNR_ROOM_E_NO_RELAY: return "This server has no relay.";
    case PSNR_ROOM_E_FULL: return "That room is full.";
    case PSNR_ROOM_E_NOT_FOUND: return "Room not found. Check the invite.";
    case PSNR_ROOM_E_INCOMPATIBLE: return "Check your game version and settings.";
    case PSNR_ROOM_E_NAME_TAKEN: return "Choose a different player name.";
    case PSNR_ROOM_E_KICKED: return "The host removed you from the room.";
    case PSNR_ROOM_E_REFUSED: return "Server refused access. Check room settings.";
    default: return "Check the server and retry.";
    }
}

string group_code(string code)
{
    code.resize(PSNR_ROOMKIT_CODE_LEN, '_');
    return code.insert(4, "  ");
}
} // namespace

RoomOverlay::RoomOverlay(Rml::Context& context, const string& path)
    : document(context.LoadDocument(path))
{
    if (document && !document->GetElementById("panel")) {
        document->Close();
        document = nullptr;
    }
}

RoomOverlay::~RoomOverlay()
{
    show(false);
    if (document) document->Close();
}

void RoomOverlay::show(bool open)
{
    if (!document || shown == open) return;
    shown = open;
    select(Page::home);
    if (open) {
        document->Show(Rml::ModalFlag::Modal, Rml::FocusFlag::Document);
        draw();
    } else {
        document->Hide();
        document->GetElementById("panel")->SetInnerRML("");
        markup.clear();
    }
}

void RoomOverlay::reset_input()
{
    held.fill(0);
    show(false);
}

bool RoomOverlay::input(Button button, bool down, InputSource source)
{
    const auto index = static_cast<unsigned>(button);
    if (!document || index >= held.size()) return false;
    // One logical press can span a key, a D-pad button and the stick. Only
    // release it when all consumed sources let go, even after dismissal.
    const auto bit = static_cast<unsigned>(source);
    if (!down) {
        const bool consumed = (held[index] & bit) != 0;
        held[index] &= ~bit;
        return consumed;
    }
    if (held[index]) {
        held[index] |= bit;
        return true;
    }
    if (!shown && button != Button::toggle) return false;
    held[index] = bit;
    keyboard = source == InputSource::keyboard;
    if (button == Button::toggle) show(!shown);
    else {
        press(button);
        if (shown) draw();
    }
    return true;
}

bool RoomOverlay::active() const { return state.room.phase == Phase::active; }
bool RoomOverlay::busy() const { return pending || state.room.phase == Phase::connecting; }

void RoomOverlay::publish(State next)
{
    if (next.room.session < state.room.session) return;
    next.room.count = std::clamp(next.room.count, 0, int(next.room.peers.size()));
    // A code alone says nothing about admission or permission to share.
    if (next.room.phase != Phase::active || next.room.access != Access::invite_only ||
        !next.room.owner || next.invite.size() != PSNR_ROOMKIT_CODE_LEN ||
        next.invite.find_first_not_of(alphabet) != string::npos)
        next.invite.clear();

    if (next.public_rooms) {
        auto& list = *next.public_rooms;
        list.erase(std::remove_if(list.begin(), list.end(), [](const PublicRoom& r) {
            return !r.id || r.id > PSNR_ROOM_MAX || r.players < 1 ||
                r.players >= r.capacity || r.capacity > PSNR_ROOMKIT_MAX_MEMBERS;
        }), list.end());
    }
    if (next.room.session != state.room.session || next.room.phase != state.room.phase) {
        // The same server error can mean failed admission or a lost session.
        // Keep the distinction when the game republishes a failed snapshot.
        connection_lost = next.room.session == state.room.session && active() &&
            next.room.phase == Phase::failed;
        command.reset();
        pending = false;
        select(Page::home);
    }
    if (next.invite != state.invite || next.room.self != state.room.self) revealed = false;
    if (selected_room && (!next.public_rooms || std::none_of(next.public_rooms->begin(),
        next.public_rooms->end(), [&](const PublicRoom& r) { return r.id == selected_room; })))
        select(Page::home);
    if (page == Page::rooms && !next.public_rooms) select(Page::home);
    state = std::move(next);
    cursor = std::min(cursor, std::max(0, choices() - 1));
    roster_page = std::min(roster_page, state.room.count / rows);
    if (shown) draw();
}

std::optional<Command> RoomOverlay::take_command()
{
    return std::exchange(command, std::nullopt);
}

void RoomOverlay::select(Page next)
{
    page = next;
    cursor = roster_page = 0;
    revealed = false;
    if (page == Page::home) {
        typed.clear();
        selected_room = 0;
    }
}

void RoomOverlay::submit(Action action)
{
    command = Command{action, state.room.session, typed, selected_room};
    pending = true;
    select(Page::home);
}

int RoomOverlay::choices() const
{
    if (busy()) return 0;
    switch (page) {
    case Page::code: return 32;
    case Page::review:
    case Page::leave: return 2;
    case Page::rooms: return int(state.public_rooms->size());
    case Page::home:
        if (active()) return state.invite.empty() ? 2 : 3;
        return state.public_rooms ? 3 : 2;
    }
    return 0;
}

void RoomOverlay::press(Button b)
{
    if (b == Button::back) {
        if (!pending && state.room.phase == Phase::connecting) submit(Action::cancel);
        else if (page == Page::home && !revealed) show(false);
        else if (page == Page::review && !selected_room) {
            select(Page::code);
            typed.pop_back();
        } else select(Page::home);
        return;
    }
    const int n = choices();
    if (!n) return;
    if (b == Button::erase && page == Page::code && !typed.empty()) typed.pop_back();
    if (b == Button::up || b == Button::down) {
        const int step = page == Page::code ? 8 : 1;
        cursor = (cursor + n + (b == Button::up ? -step : step)) % n;
    }
    if (b == Button::left || b == Button::right) {
        if (page == Page::code)
            cursor = cursor / 8 * 8 + (cursor + (b == Button::left ? 7 : 1)) % 8;
        else if (active() && page == Page::home && state.room.count >= rows) {
            const int pages = state.room.count / rows + 1;   // this player and the others, rows to a page
            roster_page = (roster_page + (b == Button::left ? pages - 1 : 1)) % pages;
        }
    }
    if (b != Button::accept) return;
    switch (page) {
    case Page::home:
        if (active()) {
            if (cursor == 0) show(false);
            else if (cursor == n - 1) select(Page::leave);
            else revealed = !revealed;
        } else if (cursor == 0) submit(Action::host);
        else select(cursor == 1 ? Page::code : Page::rooms);
        break;
    case Page::rooms:
        selected_room = (*state.public_rooms)[cursor].id;
        select(Page::review);
        break;
    case Page::code:
        typed += alphabet[cursor];
        if (typed.size() == PSNR_ROOMKIT_CODE_LEN) select(Page::review);
        break;
    case Page::review:
        if (!cursor) submit(selected_room ? Action::join_public : Action::join_code);
        else select(Page::home);
        break;
    case Page::leave:
        if (cursor) submit(Action::leave);
        else select(Page::home);
        break;
    }
}

void RoomOverlay::draw()
{
    // Only fixed labels, numbers and alphabet-checked codes enter RML.
    const string select_hint = keyboard ? "Enter   Select        Esc   " : "A   Select        B   ";
    string title, detail, body, footer = select_hint + "Back";
    auto item = [&](int index, const string& label, const string& kind = "option") {
        const bool focus = cursor == index;
        body += "<div class=\"" + kind + (focus ? " selected\" id=\"picked" : "") +
            "\">" + label + "</div>";
    };
    auto code = [&](const string& value) {
        body += "<div class=\"code\">" + group_code(value) + "</div>";
    };

    if (busy()) {
        title = pending ? "Request pending" : "Connecting";
        detail = "You can return to the game while you wait.";
        if (pending) footer = keyboard ? "Esc   Close" : "B   Close";
        else footer = keyboard ? "Esc   Cancel        Tab   Hide" : "B   Cancel        Start   Hide";
    } else if (page == Page::leave) {
        title = "Leave this room?";
        detail = "You will disconnect from the other players.";
        item(0, "Stay in room");
        item(1, "Leave room");
    } else if (page == Page::code) {
        title = "Enter invite";
        detail = keyboard ? "Use the arrow keys to pick each character." :
            "Use the directional pad to pick each character.";
        code(typed);
        for (int i = 0; i < 32; ++i) item(i, string(1, alphabet[i]), "key");
        footer = keyboard ? "Enter   Pick      Backspace   Erase      Esc   Cancel" :
            "A   Enter        X   Erase        B   Cancel";
    } else if (page == Page::review) {
        title = "Join this room?";
        detail = selected_room ? "Public room " + to_string(selected_room) : "Check the invite before joining.";
        if (!selected_room) code(typed);
        item(0, "Join room");
        item(1, "Cancel");
        if (!selected_room) footer = select_hint + "Edit invite";
    } else if (page == Page::rooms) {
        title = "Public rooms";
        detail = choices() ? to_string(cursor + 1) + " of " + to_string(choices()) + " available" :
            "No open rooms for this game.";
        if (!choices()) footer = keyboard ? "Esc   Back" : "B   Back";
        for (int i = cursor / rows * rows; i < std::min(choices(), (cursor / rows + 1) * rows); ++i) {
            const auto& r = (*state.public_rooms)[i];
            item(i, "Room " + to_string(r.id) + "<span>" + to_string(r.players) + " / " +
                to_string(r.capacity) + "</span>");
        }
    } else if (active()) {
        const auto& room = state.room;
        title = access_label(room.access);
        detail = to_string(room.count + 1) + (room.count ? " players" : " player");
        if (room.count >= rows) {
            detail += "     /     Page " + to_string(roster_page + 1) + " of " + to_string(room.count / rows + 1);
            footer += "        Left / Right   Page";
        }
        if (revealed) detail = "Invite     " + group_code(state.invite);
        else if (room.count < rows) footer = select_hint + "Close";
        for (int i = roster_page * rows; i <= std::min(room.count, (roster_page + 1) * rows - 1); ++i) {
            string label = "You", path = "Local";
            bool owner = room.owner;
            if (i) {
                const auto& peer = room.peers[i - 1];
                owner = peer.owner;
                label = "Player " + to_string(peer.id);
                path = path_label(peer.path);
                if (peer.rtt_ms >= 0 && (peer.path == PSNR_ROOM_LINK_DIRECT || peer.path == PSNR_ROOM_LINK_RELAY))
                    path += "   " + to_string(peer.rtt_ms) + " ms";
            }
            body += "<div class=\"member\">" + label + (owner ? "   /   Host" : "") +
                "<span>" + path + "</span></div>";
        }
        body += "<div class=\"gap\"></div>";
        item(0, "Return to game", "compact");
        if (!state.invite.empty()) item(1, revealed ? "Hide invite" : "Show invite", "compact");
        item(choices() - 1, "Leave room", "compact");
    } else {
        if (state.room.phase == Phase::failed) {
            if (state.room.error == PSNR_ROOM_E_KICKED) title = "Removed from room";
            else title = connection_lost ? "Connection lost" : "Room request failed";
            detail = error_label(state.room.error);
        } else {
            title = "Play together";
            detail = "Host a room or join friends.";
        }
        item(0, "Host a room");
        item(1, "Enter invite");
        if (state.public_rooms) item(2, "Browse public rooms");
        footer = select_hint + "Close";
    }
    string next = "<div class=\"title\">" + title + "</div><div class=\"detail\">" + detail +
        "</div><div class=\"content\">" + body + "</div><div class=\"footer\">" + footer + "</div>";
    if (markup == next) return;
    markup = std::move(next);
    document->GetElementById("panel")->SetInnerRML(markup);
    if (auto* picked = document->GetElementById("picked")) picked->Focus();
    else document->Focus();
}

} // namespace open_net::overlay
