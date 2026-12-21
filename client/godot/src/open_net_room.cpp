/* SPDX-License-Identifier: MIT (see LICENSE) */
#include "open_net_room.hpp"
#include "util.hpp"

#include <godot_cpp/core/class_db.hpp>

#include <cstring>

using namespace godot;
using open_net::bytes;
using open_net::utf8;

OpenNetRoom::OpenNetRoom() : rx_(PSNR_ROOMKIT_MAX_PAYLOAD) {}

OpenNetRoom::~OpenNetRoom()
{
    close();
}

/* ---- starting --------------------------------------------------------------------------------------------------- */

int OpenNetRoom::start(const String& host, int port, const String& name, int role, const String& room,
                       const Dictionary& options)
{
    if (worker_.busy() || r_) return E_BUSY;
    psnr_room_config cfg;
    psnr_room_config_init(&cfg);

    CharString h = host.utf8(), n = name.utf8();
    CharString title = String(options.get("title", String())).utf8();
    if (h.length() == 0 || h.length() > PSNR_HOST_MAX || n.length() == 0 || n.length() > PSNR_ONLINE_ID_MAX ||
        title.length() > PSNR_TITLE_ID_LEN || port < 0 || port > 65535)
        return E_ARG;
    std::memcpy(cfg.host, h.get_data(), static_cast<size_t>(h.length()));
    std::memcpy(cfg.name, n.get_data(), static_cast<size_t>(n.length()));
    std::memcpy(cfg.title, title.get_data(), static_cast<size_t>(title.length()));   /* empty: the kit's default */
    cfg.port = static_cast<uint16_t>(port);
    cfg.role = role;

    if (role == PSNR_ROOM_JOIN) {
        CharString t = room.utf8();
        int kind = psnr_room_parse_text(t.get_data(), &cfg.room, cfg.code);
        if (kind == PSNR_ROOM_TEXT_INVALID) return E_ARG;
    }

    Variant key = options.get("compat_key", Variant());
    if (key.get_type() == Variant::PACKED_BYTE_ARRAY) {
        PackedByteArray k = key;
        if (k.size() != PSNR_ROOMKIT_KEY_LEN) return E_ARG;
        std::memcpy(cfg.compat_key, k.ptr(), PSNR_ROOMKIT_KEY_LEN);
    } else if (key.get_type() != Variant::NIL) {
        return E_ARG;
    }
    int64_t relay = options.get("relay", static_cast<int64_t>(PSNR_ROOM_RELAY_FALLBACK));
    int64_t max_members = options.get("max_members", static_cast<int64_t>(4));
    int64_t fallback = options.get("fallback_ms", static_cast<int64_t>(0));
    int64_t timeout = options.get("timeout_ms", static_cast<int64_t>(0));
    int64_t connect = options.get("connect_ms", static_cast<int64_t>(0));
    int64_t per_poll = options.get("max_per_poll", static_cast<int64_t>(1024));
    if (relay < PSNR_ROOM_RELAY_FALLBACK || relay > PSNR_ROOM_DIRECT_ONLY || max_members < 2 ||
        max_members > PSNR_ROOMKIT_MAX_MEMBERS || fallback < 0 || timeout < 0 || connect < 0 || per_poll < 1 ||
        fallback > 0x7FFFFFFF || timeout > 0x7FFFFFFF || connect > 0x7FFFFFFF)
        return E_ARG;
    cfg.relay = static_cast<int>(relay);
    cfg.max_members = static_cast<int>(max_members);
    cfg.public_room = bool(options.get("public", false)) ? 1 : 0;
    cfg.fallback_ms = static_cast<int>(fallback);
    cfg.timeout_ms = static_cast<int>(timeout);
    cfg.connect_ms = static_cast<int>(connect);
    max_per_poll_ = static_cast<int>(per_poll > 1000000 ? 1000000 : per_poll);

    /* psnr_room_start opens the socket and the first psnr_room_step makes the TCP connect and HELLO, which waits for
     * the network: both run on the worker, which hands the room to poll() once that step returned. */
    auto job = std::make_shared<psnr_room_kit*>(nullptr);
    job_ = job;
    error_ = PSNR_ROOM_E_NONE;
    last_state_ = PSNR_ROOM_CONNECTING_SERVER;
    worker_.start(
        [job, cfg]() {
            *job = psnr_room_start(&cfg);
            if (*job && psnr_room_state(*job) == PSNR_ROOM_CONNECTING_SERVER) psnr_room_step(*job, 0);
        },
        [job]() {
            psnr_room_close(*job);
            *job = nullptr;
        });
    return OK;
}

int OpenNetRoom::host_room(const String& host, int port, const String& name, const Dictionary& options)
{
    return start(host, port, name, PSNR_ROOM_HOST, String(), options);
}

int OpenNetRoom::join_room(const String& host, int port, const String& name, const String& room, const Dictionary& options)
{
    return start(host, port, name, PSNR_ROOM_JOIN, room, options);
}

void OpenNetRoom::close()
{
    worker_.abandon();
    job_.reset();
    if (r_) psnr_room_close(r_);   /* leaves the room, closes the connection and the socket */
    r_ = nullptr;
    last_state_ = STATE_IDLE;
}

/* ---- polling ---------------------------------------------------------------------------------------------------- */

void OpenNetRoom::drain_events()
{
    psnr_room_event ev;
    while (r_ && psnr_room_next_event(r_, &ev)) {
        switch (ev.type) {
        case PSNR_ROOM_EV_MEMBER_JOINED:
            emit_signal("member_joined", ev.member_id, utf8(ev.name));
            break;
        case PSNR_ROOM_EV_MEMBER_LINKED:
            emit_signal("member_linked", ev.member_id, utf8(ev.name), ev.path);
            break;
        case PSNR_ROOM_EV_MEMBER_INCOMPATIBLE:
            emit_signal("member_incompatible", ev.member_id, utf8(ev.name), ev.reason);
            break;
        case PSNR_ROOM_EV_MEMBER_LEFT:
            emit_signal("member_left", ev.member_id, utf8(ev.name));
            break;
        case PSNR_ROOM_EV_OWNER_CHANGED:
            emit_signal("owner_changed", ev.member_id);
            break;
        case PSNR_ROOM_EV_MEMBER_PATH:
            emit_signal("member_path_changed", ev.member_id, utf8(ev.name), ev.path);
            break;
        default:   /* ROOM_CLOSED: reported from the state change in after_step */
            break;
        }
    }
}

void OpenNetRoom::after_step()
{
    if (!r_) return;
    int st = psnr_room_state(r_);
    if (st == last_state_) return;
    int prev = last_state_;
    last_state_ = st;
    if (st == PSNR_ROOM_IN_ROOM) {
        emit_signal("room_ready", get_room_text());
    } else if (st == PSNR_ROOM_FAILED) {
        drain_events();   /* the last member events still go out */
        if (!r_) return;
        error_ = psnr_room_error(r_);
        psnr_room_close(r_);   /* a failed room is finished: free its socket and connection now */
        r_ = nullptr;
        emit_signal(prev == PSNR_ROOM_IN_ROOM ? "room_closed" : "room_failed", error_, error_text(error_));
    }
}

void OpenNetRoom::poll()
{
    if (worker_.busy()) {
        if (!worker_.finished()) return;
        worker_.collect();
        r_ = job_ ? *job_ : nullptr;
        job_.reset();
        if (!r_) {   /* out of memory in psnr_room_start */
            error_ = PSNR_ROOM_E_SYSTEM;
            last_state_ = PSNR_ROOM_FAILED;
            emit_signal("room_failed", error_, error_text(error_));
            return;
        }
    }
    if (!r_) return;
    if (psnr_room_state(r_) == PSNR_ROOM_CONNECTING_SERVER) psnr_room_step(r_, 0);
    after_step();
    drain_events();
    if (r_ && psnr_room_state(r_) == PSNR_ROOM_IN_ROOM) {
        if (auto_receive_) {
            for (int i = 0; i < max_per_poll_ && r_; i++) {
                uint16_t from = 0;
                int n = psnr_room_recv(r_, &from, rx_.data(), rx_.size(), 0);
                drain_events();   /* a member's events before its datagram */
                if (n <= 0 || !r_) break;
                emit_signal("datagram_received", from, bytes(rx_.data(), static_cast<size_t>(n)));
            }
        } else {
            psnr_room_step(r_, 0);   /* the timed work; a datagram waits for receive() */
        }
    }
    drain_events();
    after_step();
}

/* ---- state ------------------------------------------------------------------------------------------------------ */

int OpenNetRoom::get_state() const
{
    if (r_) return psnr_room_state(r_);
    return last_state_;
}

int OpenNetRoom::get_error() const
{
    return r_ ? psnr_room_error(r_) : error_;
}

String OpenNetRoom::get_error_text() const
{
    return error_text(get_error());
}

String OpenNetRoom::get_room_text() const
{
    char buf[PSNR_ROOMKIT_TEXT_MAX];
    if (!r_ || psnr_room_text(r_, buf, sizeof(buf)) == 0) return String();
    return String(buf);
}

String OpenNetRoom::get_code() const
{
    return r_ ? String(psnr_room_code(r_)) : String();
}

int64_t OpenNetRoom::get_room_id() const { return r_ ? static_cast<int64_t>(psnr_room_id(r_)) : 0; }
int OpenNetRoom::get_my_id() const { return r_ ? psnr_room_my_id(r_) : 0; }
int OpenNetRoom::get_owner_id() const { return r_ ? psnr_room_owner_id(r_) : 0; }
bool OpenNetRoom::is_owner() const { return r_ && psnr_room_is_owner(r_); }
int OpenNetRoom::get_member_count() const { return r_ ? psnr_room_member_count(r_) : 0; }
int OpenNetRoom::get_max_members() const { return r_ ? psnr_room_max_members(r_) : 0; }

namespace {
Dictionary member_dict(const psnr_room_member& m)
{
    Dictionary d;
    d["member_id"] = m.member_id;
    d["name"] = utf8(m.name);
    d["link"] = m.link;
    d["path"] = OpenNetRoom::link_name(m.link);
    d["rtt_ms"] = m.rtt_ms;
    d["is_owner"] = m.is_owner != 0;
    return d;
}
} // namespace

Array OpenNetRoom::get_members() const
{
    Array a;
    psnr_room_member m;
    for (int i = 0; r_ && psnr_room_member_info(r_, i, &m); i++) a.push_back(member_dict(m));
    return a;
}

Dictionary OpenNetRoom::get_member(int member_id) const
{
    psnr_room_member m;
    if (!r_ || member_id < 1 || member_id > 0xFFFF || !psnr_room_member_info_by_id(r_, static_cast<uint16_t>(member_id), &m))
        return Dictionary();
    return member_dict(m);
}

int OpenNetRoom::get_link(int member_id) const
{
    psnr_room_member m;
    if (!r_ || member_id < 1 || member_id > 0xFFFF || !psnr_room_member_info_by_id(r_, static_cast<uint16_t>(member_id), &m))
        return PSNR_ROOM_LINK_GONE;
    return m.link;
}

int OpenNetRoom::get_rtt_ms(int member_id) const
{
    psnr_room_member m;
    if (!r_ || member_id < 1 || member_id > 0xFFFF || !psnr_room_member_info_by_id(r_, static_cast<uint16_t>(member_id), &m))
        return -1;
    return m.rtt_ms;
}

/* ---- datagrams -------------------------------------------------------------------------------------------------- */

int OpenNetRoom::send(int member_id, const PackedByteArray& data)
{
    if (data.size() == 0 || member_id < 1 || member_id > 0xFFFF) return E_ARG;
    if (data.size() > PSNR_ROOMKIT_MAX_PAYLOAD) return E_TOO_LARGE;   /* refused here, before the kit */
    if (!r_ || psnr_room_state(r_) != PSNR_ROOM_IN_ROOM) return E_NOT_IN_ROOM;
    int rc = psnr_room_send(r_, static_cast<uint16_t>(member_id), data.ptr(), static_cast<size_t>(data.size()));
    if (rc < 0) return psnr_room_state(r_) == PSNR_ROOM_IN_ROOM ? E_NO_LINK : E_NOT_IN_ROOM;
    return rc;   /* 1 sent, 0 dropped because the socket's buffer was full */
}

int OpenNetRoom::broadcast(const PackedByteArray& data)
{
    if (data.size() == 0) return E_ARG;
    if (data.size() > PSNR_ROOMKIT_MAX_PAYLOAD) return E_TOO_LARGE;
    if (!r_ || psnr_room_state(r_) != PSNR_ROOM_IN_ROOM) return E_NOT_IN_ROOM;
    int rc = psnr_room_broadcast(r_, data.ptr(), static_cast<size_t>(data.size()));
    return rc < 0 ? E_NOT_IN_ROOM : rc;
}

Dictionary OpenNetRoom::receive()
{
    Dictionary d;
    if (!r_ || psnr_room_state(r_) != PSNR_ROOM_IN_ROOM) return d;
    uint16_t from = 0;
    int n = psnr_room_recv(r_, &from, rx_.data(), rx_.size(), 0);
    if (n <= 0) return d;
    d["member"] = from;
    d["data"] = bytes(rx_.data(), static_cast<size_t>(n));
    return d;
}

/* ---- helpers ---------------------------------------------------------------------------------------------------- */

Dictionary OpenNetRoom::parse_room_text(const String& text)
{
    CharString t = text.utf8();
    uint64_t room = 0;
    char code[PSNR_ROOMKIT_CODE_LEN + 1] = {0};
    int kind = psnr_room_parse_text(t.get_data(), &room, code);
    Dictionary d;
    d["kind"] = kind;
    d["room_id"] = static_cast<int64_t>(room);
    d["code"] = String(code);
    return d;
}

String OpenNetRoom::link_name(int link)
{
    switch (link) {
    case PSNR_ROOM_LINK_CONNECTING:   return "connecting";
    case PSNR_ROOM_LINK_DIRECT:       return "direct";
    case PSNR_ROOM_LINK_RELAY:        return "relay";
    case PSNR_ROOM_LINK_INCOMPATIBLE: return "incompatible";
    case PSNR_ROOM_LINK_GONE:         return "gone";
    default:                          return "unknown";
    }
}

String OpenNetRoom::error_text(int code)
{
    switch (code) {
    case E_NOT_IN_ROOM: return "not in a room";
    case E_ARG:         return "a value is out of range";
    case E_TOO_LARGE:   return "the datagram is larger than MAX_PAYLOAD";
    case E_NO_LINK:     return "that member is not linked";
    case E_BUSY:        return "the room is already started";
    default:            return String(psnr_room_error_text(code));
    }
}

String OpenNetRoom::public_host()
{
    return String(open_net::PUBLIC_HOST);
}

/* ---- binding ---------------------------------------------------------------------------------------------------- */

#define ON_CONST(name, value) ClassDB::bind_integer_constant(get_class_static(), "", name, value)

void OpenNetRoom::_bind_methods()
{
    ClassDB::bind_method(D_METHOD("host_room", "host", "port", "name", "options"), &OpenNetRoom::host_room,
                         DEFVAL(Dictionary()));
    ClassDB::bind_method(D_METHOD("join_room", "host", "port", "name", "room", "options"), &OpenNetRoom::join_room,
                         DEFVAL(Dictionary()));
    ClassDB::bind_method(D_METHOD("poll"), &OpenNetRoom::poll);
    ClassDB::bind_method(D_METHOD("close"), &OpenNetRoom::close);
    ClassDB::bind_method(D_METHOD("get_state"), &OpenNetRoom::get_state);
    ClassDB::bind_method(D_METHOD("get_error"), &OpenNetRoom::get_error);
    ClassDB::bind_method(D_METHOD("get_error_text"), &OpenNetRoom::get_error_text);
    ClassDB::bind_method(D_METHOD("get_room_text"), &OpenNetRoom::get_room_text);
    ClassDB::bind_method(D_METHOD("get_code"), &OpenNetRoom::get_code);
    ClassDB::bind_method(D_METHOD("get_room_id"), &OpenNetRoom::get_room_id);
    ClassDB::bind_method(D_METHOD("get_my_id"), &OpenNetRoom::get_my_id);
    ClassDB::bind_method(D_METHOD("get_owner_id"), &OpenNetRoom::get_owner_id);
    ClassDB::bind_method(D_METHOD("is_owner"), &OpenNetRoom::is_owner);
    ClassDB::bind_method(D_METHOD("get_member_count"), &OpenNetRoom::get_member_count);
    ClassDB::bind_method(D_METHOD("get_max_members"), &OpenNetRoom::get_max_members);
    ClassDB::bind_method(D_METHOD("get_members"), &OpenNetRoom::get_members);
    ClassDB::bind_method(D_METHOD("get_member", "member_id"), &OpenNetRoom::get_member);
    ClassDB::bind_method(D_METHOD("get_link", "member_id"), &OpenNetRoom::get_link);
    ClassDB::bind_method(D_METHOD("get_rtt_ms", "member_id"), &OpenNetRoom::get_rtt_ms);
    ClassDB::bind_method(D_METHOD("send", "member_id", "data"), &OpenNetRoom::send);
    ClassDB::bind_method(D_METHOD("broadcast", "data"), &OpenNetRoom::broadcast);
    ClassDB::bind_method(D_METHOD("receive"), &OpenNetRoom::receive);
    ClassDB::bind_method(D_METHOD("set_auto_receive", "on"), &OpenNetRoom::set_auto_receive);
    ClassDB::bind_method(D_METHOD("get_auto_receive"), &OpenNetRoom::get_auto_receive);
    ADD_PROPERTY(PropertyInfo(Variant::BOOL, "auto_receive"), "set_auto_receive", "get_auto_receive");
    ClassDB::bind_static_method("OpenNetRoom", D_METHOD("parse_room_text", "text"), &OpenNetRoom::parse_room_text);
    ClassDB::bind_static_method("OpenNetRoom", D_METHOD("link_name", "link"), &OpenNetRoom::link_name);
    ClassDB::bind_static_method("OpenNetRoom", D_METHOD("error_text", "code"), &OpenNetRoom::error_text);
    ClassDB::bind_static_method("OpenNetRoom", D_METHOD("public_host"), &OpenNetRoom::public_host);

    const PropertyInfo member(Variant::INT, "member_id");
    const PropertyInfo name(Variant::STRING, "name");
    ADD_SIGNAL(MethodInfo("room_ready", PropertyInfo(Variant::STRING, "room_text")));
    ADD_SIGNAL(MethodInfo("room_failed", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("room_closed", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("member_joined", member, name));
    ADD_SIGNAL(MethodInfo("member_linked", member, name, PropertyInfo(Variant::INT, "link")));
    ADD_SIGNAL(MethodInfo("member_path_changed", member, name, PropertyInfo(Variant::INT, "link")));
    ADD_SIGNAL(MethodInfo("member_incompatible", member, name, PropertyInfo(Variant::INT, "reason")));
    ADD_SIGNAL(MethodInfo("member_left", member, name));
    ADD_SIGNAL(MethodInfo("owner_changed", member));
    ADD_SIGNAL(MethodInfo("datagram_received", member, PropertyInfo(Variant::PACKED_BYTE_ARRAY, "data")));

    ON_CONST("DEFAULT_PORT", PSNR_DEFAULT_PORT);

    ON_CONST("STATE_IDLE", STATE_IDLE);
    ON_CONST("STATE_CONNECTING", PSNR_ROOM_CONNECTING_SERVER);
    ON_CONST("STATE_IN_ROOM", PSNR_ROOM_IN_ROOM);
    ON_CONST("STATE_FAILED", PSNR_ROOM_FAILED);

    ON_CONST("RELAY_FALLBACK", PSNR_ROOM_RELAY_FALLBACK);
    ON_CONST("RELAY_ONLY", PSNR_ROOM_RELAY_ONLY);
    ON_CONST("DIRECT_ONLY", PSNR_ROOM_DIRECT_ONLY);

    ON_CONST("LINK_CONNECTING", PSNR_ROOM_LINK_CONNECTING);
    ON_CONST("LINK_DIRECT", PSNR_ROOM_LINK_DIRECT);
    ON_CONST("LINK_RELAY", PSNR_ROOM_LINK_RELAY);
    ON_CONST("LINK_INCOMPATIBLE", PSNR_ROOM_LINK_INCOMPATIBLE);
    ON_CONST("LINK_GONE", PSNR_ROOM_LINK_GONE);

    ON_CONST("WHY_KEY", PSNR_ROOM_WHY_KEY);
    ON_CONST("WHY_REFUSED", PSNR_ROOM_WHY_REFUSED);

    ON_CONST("TEXT_INVALID", PSNR_ROOM_TEXT_INVALID);
    ON_CONST("TEXT_ID", PSNR_ROOM_TEXT_ID);
    ON_CONST("TEXT_CODE", PSNR_ROOM_TEXT_CODE);

    ON_CONST("E_NONE", PSNR_ROOM_E_NONE);
    ON_CONST("E_CONFIG", PSNR_ROOM_E_ARG);
    ON_CONST("E_SERVER", PSNR_ROOM_E_SERVER);
    ON_CONST("E_NOT_FOUND", PSNR_ROOM_E_NOT_FOUND);
    ON_CONST("E_FULL", PSNR_ROOM_E_FULL);
    ON_CONST("E_INCOMPATIBLE", PSNR_ROOM_E_INCOMPATIBLE);
    ON_CONST("E_TIMEOUT", PSNR_ROOM_E_TIMEOUT);
    ON_CONST("E_NO_RELAY", PSNR_ROOM_E_NO_RELAY);
    ON_CONST("E_KICKED", PSNR_ROOM_E_KICKED);
    ON_CONST("E_REFUSED", PSNR_ROOM_E_REFUSED);
    ON_CONST("E_NAME_TAKEN", PSNR_ROOM_E_NAME_TAKEN);
    ON_CONST("E_SYSTEM", PSNR_ROOM_E_SYSTEM);
    ON_CONST("E_NOT_IN_ROOM", E_NOT_IN_ROOM);
    ON_CONST("E_ARG", E_ARG);
    ON_CONST("E_TOO_LARGE", E_TOO_LARGE);
    ON_CONST("E_NO_LINK", E_NO_LINK);
    ON_CONST("E_BUSY", E_BUSY);

    ON_CONST("MAX_PAYLOAD", PSNR_ROOMKIT_MAX_PAYLOAD);
    ON_CONST("MAX_MEMBERS", PSNR_ROOMKIT_MAX_MEMBERS);
    ON_CONST("KEY_LEN", PSNR_ROOMKIT_KEY_LEN);
    ON_CONST("CODE_LEN", PSNR_ROOMKIT_CODE_LEN);
    ON_CONST("OVERHEAD_DIRECT", PSNR_ROOMKIT_OVERHEAD_DIRECT);
    ON_CONST("OVERHEAD_RELAY", PSNR_ROOMKIT_OVERHEAD_RELAY);
}
