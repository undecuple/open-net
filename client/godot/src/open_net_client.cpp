/* SPDX-License-Identifier: MIT (see LICENSE) */
#include "open_net_client.hpp"
#include "util.hpp"

#include <godot_cpp/core/class_db.hpp>

#include <cstring>
#include <utility>

using namespace godot;
using open_net::bytes;
using open_net::utf8;

/* ---- the worker's job ------------------------------------------------------------------------------------------- */

/* Everything here is plain C++: the worker never touches a Godot type. */
struct OpenNetClient::Job {
    enum Type { CONNECT, SIGN_IN } type = CONNECT;
    /* in */
    std::string host, title, name;
    uint16_t port = PSNR_DEFAULT_PORT;
    uint16_t p2p_port = 0;
    int timeout_ms = 10000;
    int step_ms = 5000;
    std::vector<uint8_t> pass;   /* wiped once sent */
    std::string compat_key;
    bool compat_key_set = false; /* already set on this connection */
    uint32_t want = 0;
    bool report_rtt = true;
    /* in for SIGN_IN, out for both */
    psnr_client* c = nullptr;
    /* out */
    int fail = 0;                /* CONNECT: why there is no connection */
    uint32_t user_id = 0;
    bool pass_hint = false;
    bool signed_in = false;
    int sign_in_error = 0;       /* 0, or why the pass was not accepted */
    bool caps_ok = false;
    uint32_t caps = 0;
    std::string version;
    int compat_error = 0;
    bool compat_set = false;
};

namespace {

void wipe(std::vector<uint8_t>& v)
{
    volatile uint8_t* p = v.data();
    for (size_t i = 0; i < v.size(); i++) p[i] = 0;
    v.clear();
}

/* A psnr_auth or psnr_set_compat_key result as one of the extension's codes: positive codes are the server's. */
int call_code(int rc)
{
    switch (rc) {
    case PSNR_AUTH_E_ARG:     return OpenNetClient::E_ARG;
    case PSNR_AUTH_E_TIMEOUT: return OpenNetClient::E_TIMEOUT;
    case PSNR_AUTH_E_REPLY:   return OpenNetClient::E_BAD_REPLY;
    case PSNR_AUTH_E_IO:
    case PSNR_AUTH_E_NOMEM:   return OpenNetClient::E_IO;
    default:                  return rc;
    }
}

bool query_caps(psnr_client* c, uint32_t want, int ms, uint32_t* bits, std::string* version)
{
    uint8_t body[4];
    psnr_msg m;
    psnr_caps caps;
    bool ok = false;
    psnr_put32(body, want);   /* always sent: a GET_CAPS with want sets which optional pushes this client reads */
    if (psnr_call(c, PSNR_GET_CAPS, body, sizeof(body), &m, ms) != 1) return false;
    if (psnr_caps_parse(&m, &caps)) {
        *bits = caps.bits;
        version->assign(reinterpret_cast<const char*>(caps.version), caps.version_len);
        ok = true;
    } else if (m.type == PSNR_ERROR) {   /* a server from before GET_CAPS: nothing reported */
        *bits = 0;
        version->clear();
        ok = true;
    }
    psnr_msg_free(&m);
    return ok;
}

/* On the worker thread. */
void run_job(OpenNetClient::Job& j)
{
    if (j.type == OpenNetClient::Job::CONNECT) {
        uint8_t pub[4];
        j.c = psnr_connect_timeout(j.host.c_str(), j.port, j.title.c_str(), j.name.c_str(), j.p2p_port, &j.user_id, pub,
                                   j.timeout_ms);
        if (!j.c) {
            int e = psnr_connect_error();   /* per thread: this one's */
            j.fail = e ? e : OpenNetClient::E_UNREACHABLE;
            wipe(j.pass);
            return;
        }
        j.pass_hint = psnr_pass_hint(j.c) != 0;
        psnr_report_rtt(j.c, j.report_rtt ? 1 : 0);
    }
    if (!j.pass.empty()) {
        int rc = psnr_auth(j.c, j.pass.data(), j.pass.size(), j.step_ms);
        wipe(j.pass);
        if (rc == PSNR_AUTH_OK) j.signed_in = true;
        else j.sign_in_error = call_code(rc);
    }
    if (psnr_dead_reason(j.c) != PSNR_DEAD_NONE) return;   /* poll() reports the loss */
    j.caps_ok = query_caps(j.c, j.want, j.step_ms, &j.caps, &j.version);
    if (!j.compat_key.empty() && !j.compat_key_set && (!j.pass_hint || j.signed_in)) {
        int rc = psnr_set_compat_key(j.c, j.compat_key.c_str(), j.step_ms);
        if (rc == 0) j.compat_set = true;
        else j.compat_error = call_code(rc);
    }
}
} // namespace

/* ---- life ------------------------------------------------------------------------------------------------------- */

OpenNetClient::OpenNetClient()
{
    body_.reserve(4096);
}

OpenNetClient::~OpenNetClient()
{
    worker_.abandon();
    close_client();
}

void OpenNetClient::close_client()
{
    if (c_) psnr_close(c_);
    c_ = nullptr;
    pending_.clear();
    state_ = STATE_DISCONNECTED;
    signed_in_ = false;
    pass_hint_ = false;
    compat_key_set_ = false;
    caps_ = 0;
}

void OpenNetClient::start_job(const std::shared_ptr<Job>& job)
{
    job_ = job;
    worker_.start([job]() { run_job(*job); },
                  [job]() {
                      wipe(job->pass);
                      if (job->c) psnr_close(job->c);
                      job->c = nullptr;
                  });
}

int OpenNetClient::connect_to_server(const String& host, int port, const String& title, const String& online_id,
                                     const Dictionary& options)
{
    if (worker_.busy() || c_) return E_BUSY;
    CharString h = host.utf8(), t = title.utf8(), n = online_id.utf8();
    if (h.length() == 0 || h.length() > PSNR_HOST_MAX || t.length() == 0 || t.length() > PSNR_COMM_ID_MAX ||
        n.length() == 0 || n.length() > PSNR_ONLINE_ID_MAX || port < 1 || port > 65535)
        return E_ARG;
    auto job = std::make_shared<Job>();
    job->type = Job::CONNECT;
    job->host.assign(h.get_data(), h.length());
    job->title.assign(t.get_data(), t.length());
    job->name.assign(n.get_data(), n.length());
    job->port = static_cast<uint16_t>(port);
    int64_t p2p = options.get("p2p_port", 0);
    int64_t timeout = options.get("timeout_ms", 10000);
    int64_t step = options.get("step_ms", 5000);
    if (p2p < 0 || p2p > 65535 || timeout < 1 || step < 1) return E_ARG;
    job->p2p_port = static_cast<uint16_t>(p2p);
    job->timeout_ms = static_cast<int>(timeout);
    job->step_ms = step_ms_ = static_cast<int>(step);
    job->report_rtt = options.get("report_rtt", true);
    want_ = 0;
    if (bool(options.get("notices", false))) want_ |= PSNR_WANT_NOTICE;
    if (bool(options.get("invites", false))) want_ |= PSNR_WANT_INVITE;
    job->want = want_;
    Variant pass = options.get("pass", Variant());
    if (pass.get_type() == Variant::PACKED_BYTE_ARRAY) {
        PackedByteArray b = pass;
        if (b.size() > PSNR_PASS_MAX) return E_ARG;
        job->pass.assign(b.ptr(), b.ptr() + b.size());
    } else if (pass.get_type() == Variant::STRING) {
        CharString b = String(pass).utf8();
        if (b.length() > PSNR_PASS_MAX) return E_ARG;
        job->pass.assign(b.get_data(), b.get_data() + b.length());
    } else if (pass.get_type() != Variant::NIL) {
        return E_ARG;
    }
    CharString key = String(options.get("compat_key", String())).utf8();
    if (key.length() > PSNR_COMPAT_KEY_MAX) return E_ARG;
    compat_key_.assign(key.get_data(), key.length());
    job->compat_key = compat_key_;
    state_ = STATE_CONNECTING;
    start_job(job);
    return OK;
}

int OpenNetClient::sign_in(const PackedByteArray& pass)
{
    if (worker_.busy()) return E_BUSY;
    if (!c_) return E_NOT_CONNECTED;
    if (pass.size() == 0 || pass.size() > PSNR_PASS_MAX) return E_ARG;
    auto job = std::make_shared<Job>();
    job->type = Job::SIGN_IN;
    job->pass.assign(pass.ptr(), pass.ptr() + pass.size());
    job->step_ms = step_ms_;
    job->want = want_;
    job->compat_key = compat_key_;
    job->compat_key_set = compat_key_set_;
    job->pass_hint = pass_hint_;
    job->c = c_;   /* the worker owns the connection until poll() collects the job */
    c_ = nullptr;
    start_job(job);
    return OK;
}

void OpenNetClient::disconnect_from_server()
{
    worker_.abandon();   /* a connect or sign-in under way: its thread closes what it made */
    job_.reset();
    close_client();
}

void OpenNetClient::finish_job()
{
    std::shared_ptr<Job> j = std::move(job_);
    if (!j) return;
    if (j->type == Job::CONNECT) {
        if (!j->c) {
            state_ = STATE_DISCONNECTED;
            emit_signal("connect_failed", j->fail, error_text(j->fail));
            return;
        }
        if (j->pass_hint && j->sign_in_error != 0) {   /* connect mode and the pass was refused: nothing would work */
            psnr_close(j->c);
            state_ = STATE_DISCONNECTED;
            emit_signal("connect_failed", j->sign_in_error, error_text(j->sign_in_error));
            return;
        }
    }
    c_ = j->c;
    state_ = STATE_CONNECTED;
    if (j->type == Job::CONNECT) {
        user_id_ = j->user_id;
        pass_hint_ = j->pass_hint;
    }
    if (j->signed_in) signed_in_ = true;
    if (j->caps_ok) {
        caps_ = j->caps;
        version_ = j->version;
    }
    if (j->compat_set) compat_key_set_ = true;

    Dictionary info;
    info["user_id"] = static_cast<int64_t>(user_id_);
    info["server_version"] = get_server_version();
    info["caps"] = static_cast<int64_t>(caps_);
    info["sign_in_required"] = pass_hint_;
    info["signed_in"] = signed_in_;
    info["sign_in_error"] = j->sign_in_error;
    info["online_play_available"] = is_online_play_available();
    info["compat_key_set"] = compat_key_set_;
    info["compat_key_error"] = j->compat_error;
    if (j->type == Job::CONNECT) {
        emit_signal("connected", info);
    } else if (j->signed_in) {
        emit_signal("signed_in", info);
    } else {
        int code = j->sign_in_error ? j->sign_in_error : E_IO;
        emit_signal("sign_in_failed", code, error_text(code));
    }
}

void OpenNetClient::poll()
{
    if (worker_.busy()) {
        if (!worker_.finished()) return;
        worker_.collect();
        finish_job();
    }
    for (int i = 0; i < 256 && c_; i++) {   /* bounded, so a flood cannot hold the frame */
        psnr_msg m;
        int k = psnr_poll(c_, &m);
        if (k == 0) break;
        if (k < 0) {
            int reason = psnr_dead_reason(c_);
            close_client();
            emit_signal("disconnected", reason, open_net::dead_text(reason));
            break;
        }
        dispatch(m);
        psnr_msg_free(&m);
    }
}

/* ---- state ------------------------------------------------------------------------------------------------------ */

bool OpenNetClient::is_online_play_available() const
{
    return c_ && (!pass_hint_ || signed_in_);
}

String OpenNetClient::get_server_version() const
{
    return utf8(version_.data(), version_.size());
}

int OpenNetClient::get_rtt_ms() const
{
    return c_ ? psnr_rtt_ms(c_) : -1;
}

/* ---- requests --------------------------------------------------------------------------------------------------- */

namespace {

struct Body {
    std::vector<uint8_t>& b;
    explicit Body(std::vector<uint8_t>& v) : b(v) { b.clear(); }
    void u8(uint32_t v) { b.push_back(static_cast<uint8_t>(v)); }
    void u16(uint32_t v) { u8(v >> 8); u8(v); }
    void u32(uint32_t v) { u16(v >> 16); u16(v & 0xFFFF); }
    void u64(uint64_t v) { u32(static_cast<uint32_t>(v >> 32)); u32(static_cast<uint32_t>(v)); }
    void raw(const uint8_t* p, size_t n) { b.insert(b.end(), p, p + n); }
    void blob(const PackedByteArray& a) { u16(static_cast<uint32_t>(a.size())); raw(a.ptr(), static_cast<size_t>(a.size())); }
    void fixed(const CharString& s, size_t n)
    {
        size_t len = static_cast<size_t>(s.length());
        raw(reinterpret_cast<const uint8_t*>(s.get_data()), len);
        for (size_t i = len; i < n; i++) u8(0);
    }
};

constexpr int64_t ROOM_BLOB_MAX = 4096;
constexpr int64_t COMMENT_MAX = 64;

bool room_id_ok(int64_t id) { return id >= 1 && static_cast<uint64_t>(id) <= PSNR_ROOM_MAX; }
bool name_ok(const CharString& s) { return s.length() >= 1 && s.length() <= PSNR_ONLINE_ID_MAX; }

} // namespace

int64_t OpenNetClient::ready_for_request() const
{
    if (worker_.busy()) return E_BUSY;
    if (!c_) return E_NOT_CONNECTED;
    if (pass_hint_ && !signed_in_) return E_SIGN_IN_REQUIRED;   /* the server would answer ERROR 10 until it closes */
    return 0;
}

int64_t OpenNetClient::send(uint8_t type, Kind kind, const std::vector<uint8_t>& body)
{
    int64_t r = ready_for_request();
    if (r) return r;
    uint32_t id = psnr_send(c_, type, body.data(), static_cast<uint32_t>(body.size()));
    if (!id) return E_IO;   /* the connection is dead: the next poll() reports it */
    pending_[id] = kind;
    return id;
}

int64_t OpenNetClient::get_server_caps()
{
    if (worker_.busy()) return E_BUSY;
    if (!c_) return E_NOT_CONNECTED;
    Body b(body_);
    b.u32(want_);   /* keeps the notice and invite choice of connect_to_server */
    uint32_t id = psnr_send(c_, PSNR_GET_CAPS, body_.data(), static_cast<uint32_t>(body_.size()));
    if (!id) return E_IO;
    pending_[id] = K_CAPS;
    return id;
}

int64_t OpenNetClient::create_room(int max_members, int64_t flags, const PackedByteArray& external,
                                   const PackedByteArray& internal, const PackedByteArray& member_data)
{
    if (max_members < 1 || max_members > 255 || flags < 0 || flags > 0xFFFFFFFFLL || external.size() > ROOM_BLOB_MAX ||
        internal.size() > ROOM_BLOB_MAX || member_data.size() > ROOM_BLOB_MAX)
        return E_ARG;
    Body b(body_);
    b.u8(static_cast<uint32_t>(max_members));
    b.u32(static_cast<uint32_t>(flags));
    b.blob(external);
    b.blob(internal);
    b.blob(member_data);
    return send(PSNR_CREATE_ROOM, K_ROOM, body_);
}

int64_t OpenNetClient::search_rooms(int start, int max, int64_t flag_mask, int64_t flag_value)
{
    if (start < 0 || start > 0xFFFF || max < 0 || max > 0xFFFF || flag_mask < 0 || flag_mask > 0xFFFFFFFFLL ||
        flag_value < 0 || flag_value > 0xFFFFFFFFLL || (flag_value & ~flag_mask) != 0)
        return E_ARG;
    Body b(body_);
    b.u16(static_cast<uint32_t>(start));
    b.u16(static_cast<uint32_t>(max));
    if (flag_mask != 0) {   /* GET_CAPS bit 12; a server without it ignores the 8 bytes and lists every room */
        b.u32(static_cast<uint32_t>(flag_mask));
        b.u32(static_cast<uint32_t>(flag_value));
    }
    return send(PSNR_SEARCH_ROOMS, K_LIST, body_);
}

int64_t OpenNetClient::join_room(int64_t room_id, const PackedByteArray& member_data)
{
    if (!room_id_ok(room_id) || member_data.size() > ROOM_BLOB_MAX) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    b.blob(member_data);
    return send(PSNR_JOIN_ROOM, K_ROOM, body_);
}

int64_t OpenNetClient::join_by_code(const String& code, const PackedByteArray& member_data)
{
    CharString c = code.utf8();
    uint64_t room = 0;
    char norm[PSNR_ROOM_CODE_LEN + 1];
    /* the room kit's reader of codes: 8 symbols, any case, O read as 0 and I or L as 1 */
    if (member_data.size() > ROOM_BLOB_MAX || psnr_room_parse_text(c.get_data(), &room, norm) != PSNR_ROOM_TEXT_CODE)
        return E_ARG;
    Body b(body_);
    b.raw(reinterpret_cast<const uint8_t*>(norm), PSNR_ROOM_CODE_LEN);
    b.blob(member_data);
    return send(PSNR_JOIN_BY_CODE, K_ROOM, body_);
}

int64_t OpenNetClient::leave_room(int64_t room_id)
{
    if (!room_id_ok(room_id)) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    return send(PSNR_LEAVE_ROOM, K_OK, body_);
}

int64_t OpenNetClient::set_room_data(int64_t room_id, int which, const PackedByteArray& data)
{
    if (!room_id_ok(room_id) || which < PSNR_ROOM_DATA_EXTERNAL || which > PSNR_ROOM_DATA_FLAGS ||
        data.size() > ROOM_BLOB_MAX || (which == PSNR_ROOM_DATA_FLAGS && data.size() != 4))
        return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    b.u8(static_cast<uint32_t>(which));
    b.blob(data);
    return send(PSNR_SET_ROOM_DATA, K_OK, body_);
}

int64_t OpenNetClient::set_room_flags(int64_t room_id, int64_t flags)
{
    if (flags < 0 || flags > 0xFFFFFFFFLL) return E_ARG;
    PackedByteArray d;
    d.resize(4);
    psnr_put32(d.ptrw(), static_cast<uint32_t>(flags));
    return set_room_data(room_id, PSNR_ROOM_DATA_FLAGS, d);
}

int64_t OpenNetClient::send_room_message(int64_t room_id, const PackedByteArray& data, int to_member)
{
    if (!room_id_ok(room_id) || to_member < 0 || to_member > 0xFFFF || data.size() > ROOM_BLOB_MAX) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    b.u16(static_cast<uint32_t>(to_member));
    b.blob(data);
    return send(PSNR_ROOM_MESSAGE, K_OK, body_);
}

int64_t OpenNetClient::kick_member(int64_t room_id, int member_id)
{
    if (!room_id_ok(room_id) || member_id < 1 || member_id > 0xFFFF) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    b.u16(static_cast<uint32_t>(member_id));
    return send(PSNR_KICK_MEMBER, K_OK, body_);
}

int64_t OpenNetClient::set_room_access(int64_t room_id, bool invite_only)
{
    if (!room_id_ok(room_id)) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    b.u8(invite_only ? 1 : 0);
    return send(PSNR_SET_ROOM_ACCESS, K_ACCESS, body_);
}

int64_t OpenNetClient::get_room_access(int64_t room_id)
{
    if (!room_id_ok(room_id)) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    return send(PSNR_GET_ROOM_ACCESS, K_ACCESS, body_);
}

int64_t OpenNetClient::set_member_data(int64_t room_id, const PackedByteArray& data)
{
    if (!room_id_ok(room_id) || data.size() > ROOM_BLOB_MAX) return E_ARG;
    Body b(body_);
    b.u64(static_cast<uint64_t>(room_id));
    b.blob(data);
    return send(PSNR_SET_MEMBER_DATA, K_OK, body_);
}

int64_t OpenNetClient::get_rooms(const PackedInt64Array& room_ids)
{
    if (room_ids.size() < 1 || room_ids.size() > 20) return E_ARG;
    Body b(body_);
    b.u8(static_cast<uint32_t>(room_ids.size()));
    for (int64_t i = 0; i < room_ids.size(); i++) {
        if (!room_id_ok(room_ids[i])) return E_ARG;
        b.u64(static_cast<uint64_t>(room_ids[i]));
    }
    return send(PSNR_GET_ROOMS_EXTERNAL, K_EXTERNAL, body_);
}

int64_t OpenNetClient::get_users(const PackedStringArray& names, bool with_room)
{
    if (names.size() < 1 || names.size() > 20) return E_ARG;
    Body b(body_);
    b.u8(static_cast<uint32_t>(names.size()));
    for (int64_t i = 0; i < names.size(); i++) {
        CharString n = names[i].utf8();
        if (!name_ok(n)) return E_ARG;
        b.fixed(n, PSNR_ONLINE_ID_MAX);
    }
    if (with_room) b.u8(1);   /* GET_CAPS bit 14: one room id per player */
    return send(PSNR_GET_USERS, with_room ? K_USERS_ROOM : K_USERS, body_);
}

int64_t OpenNetClient::send_invite(const String& to, int64_t room_id, const PackedByteArray& subject,
                                   const PackedByteArray& body, const PackedByteArray& data)
{
    CharString n = to.utf8();
    if (!name_ok(n) || room_id < 0 || (room_id != 0 && !room_id_ok(room_id)) || subject.size() > PSNR_INVITE_SUBJECT_MAX ||
        body.size() > PSNR_INVITE_BODY_MAX || data.size() > PSNR_INVITE_DATA_MAX)
        return E_ARG;
    Body b(body_);
    b.fixed(n, PSNR_ONLINE_ID_MAX);
    b.u64(static_cast<uint64_t>(room_id));
    b.blob(subject);
    b.blob(body);
    b.blob(data);
    return send(PSNR_SEND_INVITE, K_OK, body_);
}

int64_t OpenNetClient::record_score(int64_t board, int64_t score, int order, const PackedByteArray& comment)
{
    if (board < 0 || board > 0xFFFFFFFFLL || order < 0 || order > 3 || comment.size() > COMMENT_MAX) return E_ARG;
    Body b(body_);
    b.u32(static_cast<uint32_t>(board));
    b.u8(static_cast<uint32_t>(order));
    b.u64(static_cast<uint64_t>(score));
    b.blob(comment);
    return send(PSNR_RECORD_SCORE, K_SCORE, body_);
}

int64_t OpenNetClient::get_ranking(int64_t board, int64_t start, int count)
{
    if (board < 0 || board > 0xFFFFFFFFLL || start < 1 || start > 0xFFFFFFFFLL || count < 0 || count > 100) return E_ARG;
    Body b(body_);
    b.u32(static_cast<uint32_t>(board));
    b.u32(static_cast<uint32_t>(start));
    b.u16(static_cast<uint32_t>(count));
    return send(PSNR_GET_RANKING, K_RANKING, body_);
}

int64_t OpenNetClient::get_ranking_by_id(int64_t board, const PackedStringArray& names)
{
    if (board < 0 || board > 0xFFFFFFFFLL || names.size() < 1 || names.size() > 100) return E_ARG;
    Body b(body_);
    b.u32(static_cast<uint32_t>(board));
    b.u16(static_cast<uint32_t>(names.size()));
    for (int64_t i = 0; i < names.size(); i++) {
        CharString n = names[i].utf8();
        if (!name_ok(n)) return E_ARG;
        b.fixed(n, PSNR_ONLINE_ID_MAX);
    }
    return send(PSNR_GET_RANKING_BY_ID, K_RANKING, body_);
}

/* ---- replies and pushes ----------------------------------------------------------------------------------------- */

namespace {

Dictionary member_dict(const psnr_member& mb)
{
    Dictionary d;
    d["member_id"] = mb.member_id;
    d["user_id"] = static_cast<int64_t>(mb.user_id);
    d["name"] = utf8(mb.online_id);
    d["owner"] = mb.owner != 0;
    d["data"] = bytes(mb.data, mb.data_len);
    return d;
}

Dictionary room_entry(const psnr_room& r)
{
    Dictionary d;
    d["room_id"] = static_cast<int64_t>(r.room_id);
    d["owner"] = utf8(r.owner);
    d["members"] = r.cur;
    d["max"] = r.max;
    d["flags"] = static_cast<int64_t>(r.flags);
    d["external"] = bytes(r.external, r.external_len);
    return d;
}

} // namespace

void OpenNetClient::dispatch(const psnr_msg& m)
{
    if (m.req == 0) {
        dispatch_push(m);
        return;
    }
    auto it = pending_.find(m.req);
    if (it == pending_.end()) return;   /* not ours to report (HEARTBEAT has no reply; the worker took its own) */
    Kind kind = it->second;
    pending_.erase(it);
    dispatch_reply(m, kind);
}

void OpenNetClient::dispatch_reply(const psnr_msg& m, Kind kind)
{
    const int64_t id = m.req;
    if (m.type == PSNR_ERROR) {
        int code = m.len >= 4 ? static_cast<int>(psnr_get32(m.data)) : E_BAD_REPLY;
        if (code <= 0) code = E_BAD_REPLY;
        emit_signal("error", id, code, error_text(code));
        return;
    }
    bool ok = false;
    switch (kind) {
    case K_CAPS: {
        psnr_caps caps;
        if ((ok = psnr_caps_parse(&m, &caps) != 0)) {
            caps_ = caps.bits;
            version_.assign(reinterpret_cast<const char*>(caps.version), caps.version_len);
            emit_signal("caps_received", id, static_cast<int64_t>(caps_), get_server_version());
        }
        break;
    }
    case K_ROOM: {
        psnr_room_joined rj;
        if ((ok = psnr_room_joined_parse(&m, &rj) != 0)) {
            Dictionary d;
            Array members;
            psnr_member mb;
            d["room_id"] = static_cast<int64_t>(rj.room_id);
            d["my_member"] = rj.my_member;
            d["owner"] = rj.owner;
            d["max"] = rj.max;
            d["flags"] = static_cast<int64_t>(rj.flags);
            d["external"] = bytes(rj.external, rj.external_len);
            d["internal"] = bytes(rj.internal, rj.internal_len);
            while (psnr_member_next(&rj.members, &mb)) members.push_back(member_dict(mb));
            d["members"] = members;
            emit_signal("room_joined", id, d);
        }
        break;
    }
    case K_LIST: {
        psnr_cursor cur;
        uint16_t total = 0;
        if ((ok = psnr_room_list_parse(&m, &cur, &total) != 0)) {
            Array rooms;
            psnr_room r;
            while (psnr_room_next(&cur, &r)) rooms.push_back(room_entry(r));
            emit_signal("rooms_found", id, rooms, total);
        }
        break;
    }
    case K_OK:
        if ((ok = m.type == PSNR_OK)) emit_signal("request_completed", id);
        break;
    case K_ACCESS: {
        psnr_room_access a;
        if ((ok = psnr_room_access_parse(&m, &a) != 0)) emit_signal("room_access", id, a.mode == 1, String(a.code));
        break;
    }
    case K_SCORE: {
        uint32_t rank = 0;
        if ((ok = psnr_score_recorded_parse(&m, &rank) != 0)) emit_signal("score_recorded", id, static_cast<int64_t>(rank));
        break;
    }
    case K_RANKING: {
        psnr_cursor cur;
        uint32_t total = 0;
        if ((ok = psnr_ranking_parse(&m, &cur, &total) != 0)) {
            Array rows;
            psnr_rank r;
            while (psnr_rank_next(&cur, &r)) {
                Dictionary d;
                d["rank"] = static_cast<int64_t>(r.rank);
                d["name"] = utf8(r.online_id);
                d["score"] = static_cast<int64_t>(r.score);
                d["comment"] = bytes(r.comment, r.comment_len);
                d["recorded_unix"] = static_cast<int64_t>(r.recorded_unix);
                rows.push_back(d);
            }
            emit_signal("ranking_received", id, static_cast<int64_t>(total), rows);
        }
        break;
    }
    case K_USERS:
    case K_USERS_ROOM: {
        psnr_cursor cur;
        Array users;
        if (kind == K_USERS_ROOM && psnr_users_room_parse(&m, &cur)) {
            psnr_user_room u;
            ok = true;
            while (psnr_user_room_next(&cur, &u)) {
                Dictionary d;
                d["name"] = utf8(u.user.online_id);
                d["online"] = u.user.online != 0;
                d["in_room_count"] = u.user.in_room_count;
                d["room_id"] = static_cast<int64_t>(u.room_id);
                users.push_back(d);
            }
        } else if (psnr_users_parse(&m, &cur)) {   /* also a server from before the room byte */
            psnr_user u;
            ok = true;
            while (psnr_user_next(&cur, &u)) {
                Dictionary d;
                d["name"] = utf8(u.online_id);
                d["online"] = u.online != 0;
                d["in_room_count"] = u.in_room_count;
                d["room_id"] = 0;
                users.push_back(d);
            }
        }
        if (ok) emit_signal("users_found", id, users);
        break;
    }
    case K_EXTERNAL: {
        psnr_cursor cur;
        if ((ok = psnr_rooms_external_parse(&m, &cur) != 0)) {
            Array rooms;
            psnr_room_external e;
            while (psnr_room_external_next(&cur, &e)) {
                Dictionary d = e.found ? room_entry(e.room) : Dictionary();
                d["room_id"] = static_cast<int64_t>(e.room_id);
                d["found"] = e.found != 0;
                rooms.push_back(d);
            }
            emit_signal("rooms_received", id, rooms);
        }
        break;
    }
    }
    if (!ok) emit_signal("error", id, static_cast<int>(E_BAD_REPLY), error_text(E_BAD_REPLY));
}

void OpenNetClient::dispatch_push(const psnr_msg& m)
{
    switch (m.type) {
    case PSNR_MEMBER_JOINED: {
        psnr_member_joined j;
        if (psnr_member_joined_parse(&m, &j)) emit_signal("member_joined", static_cast<int64_t>(j.room_id), member_dict(j.member));
        break;
    }
    case PSNR_MEMBER_LEFT: {
        psnr_member_left l;
        if (psnr_member_left_parse(&m, &l)) emit_signal("member_left", static_cast<int64_t>(l.room_id), l.member_id, l.owner);
        break;
    }
    case PSNR_ROOM_DATA: {
        psnr_room_data d;
        if (psnr_room_data_parse(&m, &d))
            emit_signal("room_data", static_cast<int64_t>(d.room_id), d.which, bytes(d.data, d.data_len));
        break;
    }
    case PSNR_ROOM_MSG: {
        psnr_room_msg r;
        if (psnr_room_msg_parse(&m, &r))
            emit_signal("room_message", static_cast<int64_t>(r.room_id), r.from, r.to, bytes(r.data, r.data_len));
        break;
    }
    case PSNR_MEMBER_DATA: {
        psnr_member_data d;
        if (psnr_member_data_parse(&m, &d))
            emit_signal("member_data", static_cast<int64_t>(d.room_id), d.member_id, bytes(d.data, d.data_len));
        break;
    }
    case PSNR_KICKED: {
        uint64_t room = 0;
        if (psnr_kicked_parse(&m, &room)) emit_signal("kicked", static_cast<int64_t>(room));
        break;
    }
    case PSNR_INVITE: {
        psnr_invite inv;
        if (psnr_invite_parse(&m, &inv)) {
            Dictionary d;
            d["from"] = utf8(inv.from);
            d["room_id"] = static_cast<int64_t>(inv.room_id);
            d["subject"] = bytes(inv.subject, inv.subject_len);
            d["body"] = bytes(inv.body, inv.body_len);
            d["data"] = bytes(inv.data, inv.data_len);
            emit_signal("invite", d);
        }
        break;
    }
    case PSNR_NOTICE: {
        psnr_notice n;
        if (psnr_notice_parse(&m, &n))
            emit_signal("notice", utf8(reinterpret_cast<const char*>(n.text), n.text_len), static_cast<int64_t>(n.seconds));
        break;
    }
    default:   /* ROUTE, PEER_KEY and STREAM_OFFER are for a game's own peer code; unknown pushes are ignored (protocol 3) */
        break;
    }
}

/* ---- errors ----------------------------------------------------------------------------------------------------- */

String OpenNetClient::error_text(int code)
{
    switch (code) {
    case 0:                    return "no error";
    case PSNR_E_BAD_REQUEST:   return "the server could not use the request (bad request)";
    case PSNR_E_NOT_FOUND:     return "not found";
    case PSNR_E_ROOM_FULL:     return "the room is full";
    case PSNR_E_NOT_OWNER:     return "only the room's owner can do that";
    case PSNR_E_NOT_IN_ROOM:   return "not in that room";
    case PSNR_E_LIMIT:         return "a server limit was reached";
    case PSNR_E_NO_HELLO:      return "the server got a request before HELLO";
    case PSNR_E_NAME_TAKEN:    return "another player on the server has this name";
    case PSNR_E_NO_RELAY:      return "the server offers no relay";
    case PSNR_E_PASS:          return "online play is unavailable: the server needs a sign-in, or refused the pass";
    case PSNR_E_INCOMPATIBLE:  return "the room needs a different version or mods";
    case PSNR_E_POLICY:        return "the host's connect policy refused the connection";
    case E_NOT_CONNECTED:      return "not connected";
    case E_ARG:                return "a value is out of range";
    case E_BUSY:               return "a connect or sign-in is under way, or the client is already connected";
    case E_SIGN_IN_REQUIRED:   return "online play is unavailable on this server without a sign-in";
    case E_TIMEOUT:            return "the server did not answer in time";
    case E_IO:                 return "the connection to the server failed";
    case E_UNREACHABLE:        return "the open-net server is unreachable or did not answer";
    case E_BAD_REPLY:          return "the server's reply could not be read";
    default:                   return "unknown error";
    }
}

/* ---- server text ------------------------------------------------------------------------------------------------ */

String OpenNetClient::public_host()
{
    return String(open_net::PUBLIC_HOST);
}

/* Reads server text a player typed or a game saved, with psnr_server_parse (the rules of PSNR_SERVER), and says why it
 * was refused in words a settings screen can show. Opens nothing and reads no environment variable. */
Dictionary OpenNetClient::parse_server(const String& text)
{
    Dictionary d;
    d["ok"] = false;
    d["host"] = String();
    d["port"] = 0;
    String t = text.strip_edges();
    CharString s = t.utf8();
    char host[PSNR_HOST_MAX + 1];
    uint16_t port = 0;
    int r = psnr_server_parse(s.get_data(), host, sizeof(host), &port);
    if (r == 1) {
        d["ok"] = true;
        d["host"] = utf8(host);
        d["port"] = static_cast<int64_t>(port);
        d["error"] = String();
        return d;
    }
    if (r == 0) {
        d["error"] = "no server given";
    } else if (t.begins_with("[") || t.count(":") > 1) {
        d["error"] = "IPv6 addresses are not supported: the client connects over IPv4 only; use a host name or an IPv4 address";
    } else if (t.contains(":")) {
        CharString hs = t.get_slice(":", 0).utf8();
        uint16_t ignored = 0;
        if (psnr_server_parse(hs.get_data(), host, sizeof(host), &ignored) == 1)
            d["error"] = "the port must be a number from 1 to 65535";
        else
            d["error"] = "not a host name or IPv4 address";
    } else {
        d["error"] = "not a host name or IPv4 address";
    }
    return d;
}

/* ---- binding ---------------------------------------------------------------------------------------------------- */

#define ON_CONST(name, value) ClassDB::bind_integer_constant(get_class_static(), "", name, value)

void OpenNetClient::_bind_methods()
{
    ClassDB::bind_method(D_METHOD("connect_to_server", "host", "port", "title", "online_id", "options"),
                         &OpenNetClient::connect_to_server, DEFVAL(Dictionary()));
    ClassDB::bind_method(D_METHOD("sign_in", "pass"), &OpenNetClient::sign_in);
    ClassDB::bind_method(D_METHOD("disconnect_from_server"), &OpenNetClient::disconnect_from_server);
    ClassDB::bind_method(D_METHOD("poll"), &OpenNetClient::poll);
    ClassDB::bind_method(D_METHOD("get_state"), &OpenNetClient::get_state);
    ClassDB::bind_method(D_METHOD("is_busy"), &OpenNetClient::is_busy);
    ClassDB::bind_method(D_METHOD("is_online_play_available"), &OpenNetClient::is_online_play_available);
    ClassDB::bind_method(D_METHOD("is_signed_in"), &OpenNetClient::is_signed_in);
    ClassDB::bind_method(D_METHOD("has_cap", "bit"), &OpenNetClient::has_cap);
    ClassDB::bind_method(D_METHOD("get_caps"), &OpenNetClient::get_caps);
    ClassDB::bind_method(D_METHOD("get_server_version"), &OpenNetClient::get_server_version);
    ClassDB::bind_method(D_METHOD("get_user_id"), &OpenNetClient::get_user_id);
    ClassDB::bind_method(D_METHOD("get_rtt_ms"), &OpenNetClient::get_rtt_ms);

    ClassDB::bind_method(D_METHOD("get_server_caps"), &OpenNetClient::get_server_caps);
    ClassDB::bind_method(D_METHOD("create_room", "max_members", "flags", "external", "internal", "member_data"),
                         &OpenNetClient::create_room, DEFVAL(0), DEFVAL(PackedByteArray()), DEFVAL(PackedByteArray()),
                         DEFVAL(PackedByteArray()));
    ClassDB::bind_method(D_METHOD("search_rooms", "start", "max", "flag_mask", "flag_value"), &OpenNetClient::search_rooms,
                         DEFVAL(0), DEFVAL(20), DEFVAL(0), DEFVAL(0));
    ClassDB::bind_method(D_METHOD("join_room", "room_id", "member_data"), &OpenNetClient::join_room,
                         DEFVAL(PackedByteArray()));
    ClassDB::bind_method(D_METHOD("join_by_code", "code", "member_data"), &OpenNetClient::join_by_code,
                         DEFVAL(PackedByteArray()));
    ClassDB::bind_method(D_METHOD("leave_room", "room_id"), &OpenNetClient::leave_room);
    ClassDB::bind_method(D_METHOD("set_room_data", "room_id", "which", "data"), &OpenNetClient::set_room_data);
    ClassDB::bind_method(D_METHOD("set_room_flags", "room_id", "flags"), &OpenNetClient::set_room_flags);
    ClassDB::bind_method(D_METHOD("send_room_message", "room_id", "data", "to_member"), &OpenNetClient::send_room_message,
                         DEFVAL(0));
    ClassDB::bind_method(D_METHOD("kick_member", "room_id", "member_id"), &OpenNetClient::kick_member);
    ClassDB::bind_method(D_METHOD("set_room_access", "room_id", "invite_only"), &OpenNetClient::set_room_access);
    ClassDB::bind_method(D_METHOD("get_room_access", "room_id"), &OpenNetClient::get_room_access);
    ClassDB::bind_method(D_METHOD("set_member_data", "room_id", "data"), &OpenNetClient::set_member_data);
    ClassDB::bind_method(D_METHOD("get_rooms", "room_ids"), &OpenNetClient::get_rooms);
    ClassDB::bind_method(D_METHOD("get_users", "names", "with_room"), &OpenNetClient::get_users, DEFVAL(false));
    ClassDB::bind_method(D_METHOD("send_invite", "to", "room_id", "subject", "body", "data"), &OpenNetClient::send_invite,
                         DEFVAL(PackedByteArray()), DEFVAL(PackedByteArray()), DEFVAL(PackedByteArray()));
    ClassDB::bind_method(D_METHOD("record_score", "board", "score", "order", "comment"), &OpenNetClient::record_score,
                         DEFVAL(0), DEFVAL(PackedByteArray()));
    ClassDB::bind_method(D_METHOD("get_ranking", "board", "start", "count"), &OpenNetClient::get_ranking, DEFVAL(1),
                         DEFVAL(10));
    ClassDB::bind_method(D_METHOD("get_ranking_by_id", "board", "names"), &OpenNetClient::get_ranking_by_id);
    ClassDB::bind_static_method("OpenNetClient", D_METHOD("error_text", "code"), &OpenNetClient::error_text);
    ClassDB::bind_static_method("OpenNetClient", D_METHOD("public_host"), &OpenNetClient::public_host);
    ClassDB::bind_static_method("OpenNetClient", D_METHOD("parse_server", "text"), &OpenNetClient::parse_server);

    const PropertyInfo id(Variant::INT, "request_id");
    const PropertyInfo room(Variant::INT, "room_id");
    ADD_SIGNAL(MethodInfo("connected", PropertyInfo(Variant::DICTIONARY, "info")));
    ADD_SIGNAL(MethodInfo("connect_failed", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("signed_in", PropertyInfo(Variant::DICTIONARY, "info")));
    ADD_SIGNAL(MethodInfo("sign_in_failed", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("disconnected", PropertyInfo(Variant::INT, "reason"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("error", id, PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("request_completed", id));
    ADD_SIGNAL(MethodInfo("caps_received", id, PropertyInfo(Variant::INT, "caps"), PropertyInfo(Variant::STRING, "version")));
    ADD_SIGNAL(MethodInfo("room_joined", id, PropertyInfo(Variant::DICTIONARY, "room")));
    ADD_SIGNAL(MethodInfo("rooms_found", id, PropertyInfo(Variant::ARRAY, "rooms"), PropertyInfo(Variant::INT, "total")));
    ADD_SIGNAL(MethodInfo("rooms_received", id, PropertyInfo(Variant::ARRAY, "rooms")));
    ADD_SIGNAL(MethodInfo("room_access", id, PropertyInfo(Variant::BOOL, "invite_only"), PropertyInfo(Variant::STRING, "code")));
    ADD_SIGNAL(MethodInfo("users_found", id, PropertyInfo(Variant::ARRAY, "users")));
    ADD_SIGNAL(MethodInfo("score_recorded", id, PropertyInfo(Variant::INT, "rank")));
    ADD_SIGNAL(MethodInfo("ranking_received", id, PropertyInfo(Variant::INT, "total"), PropertyInfo(Variant::ARRAY, "rows")));
    ADD_SIGNAL(MethodInfo("member_joined", room, PropertyInfo(Variant::DICTIONARY, "member")));
    ADD_SIGNAL(MethodInfo("member_left", room, PropertyInfo(Variant::INT, "member_id"), PropertyInfo(Variant::INT, "owner_id")));
    ADD_SIGNAL(MethodInfo("room_data", room, PropertyInfo(Variant::INT, "which"), PropertyInfo(Variant::PACKED_BYTE_ARRAY, "data")));
    ADD_SIGNAL(MethodInfo("room_message", room, PropertyInfo(Variant::INT, "from_member"), PropertyInfo(Variant::INT, "to_member"),
                          PropertyInfo(Variant::PACKED_BYTE_ARRAY, "data")));
    ADD_SIGNAL(MethodInfo("member_data", room, PropertyInfo(Variant::INT, "member_id"), PropertyInfo(Variant::PACKED_BYTE_ARRAY, "data")));
    ADD_SIGNAL(MethodInfo("kicked", room));
    ADD_SIGNAL(MethodInfo("invite", PropertyInfo(Variant::DICTIONARY, "invite")));
    ADD_SIGNAL(MethodInfo("notice", PropertyInfo(Variant::STRING, "text"), PropertyInfo(Variant::INT, "seconds")));

    ON_CONST("STATE_DISCONNECTED", STATE_DISCONNECTED);
    ON_CONST("STATE_CONNECTING", STATE_CONNECTING);
    ON_CONST("STATE_CONNECTED", STATE_CONNECTED);

    ON_CONST("E_BAD_REQUEST", PSNR_E_BAD_REQUEST);
    ON_CONST("E_NOT_FOUND", PSNR_E_NOT_FOUND);
    ON_CONST("E_ROOM_FULL", PSNR_E_ROOM_FULL);
    ON_CONST("E_NOT_OWNER", PSNR_E_NOT_OWNER);
    ON_CONST("E_NOT_IN_ROOM", PSNR_E_NOT_IN_ROOM);
    ON_CONST("E_LIMIT", PSNR_E_LIMIT);
    ON_CONST("E_NO_HELLO", PSNR_E_NO_HELLO);
    ON_CONST("E_NAME_TAKEN", PSNR_E_NAME_TAKEN);
    ON_CONST("E_NO_RELAY", PSNR_E_NO_RELAY);
    ON_CONST("E_PASS", PSNR_E_PASS);
    ON_CONST("E_INCOMPATIBLE", PSNR_E_INCOMPATIBLE);
    ON_CONST("E_POLICY", PSNR_E_POLICY);
    ON_CONST("E_NOT_CONNECTED", E_NOT_CONNECTED);
    ON_CONST("E_ARG", E_ARG);
    ON_CONST("E_BUSY", E_BUSY);
    ON_CONST("E_SIGN_IN_REQUIRED", E_SIGN_IN_REQUIRED);
    ON_CONST("E_TIMEOUT", E_TIMEOUT);
    ON_CONST("E_IO", E_IO);
    ON_CONST("E_UNREACHABLE", E_UNREACHABLE);
    ON_CONST("E_BAD_REPLY", E_BAD_REPLY);

    ON_CONST("DEAD_PEER_CLOSED", PSNR_DEAD_PEER_CLOSED);
    ON_CONST("DEAD_IO_ERROR", PSNR_DEAD_IO_ERROR);
    ON_CONST("DEAD_NOMEM", PSNR_DEAD_NOMEM);
    ON_CONST("DEAD_SEND_TIMEOUT", PSNR_DEAD_SEND_TIMEOUT);
    ON_CONST("DEAD_QUEUE_FULL", PSNR_DEAD_QUEUE_FULL);

    ON_CONST("ROOM_DATA_EXTERNAL", PSNR_ROOM_DATA_EXTERNAL);
    ON_CONST("ROOM_DATA_INTERNAL", PSNR_ROOM_DATA_INTERNAL);
    ON_CONST("ROOM_DATA_FLAGS", PSNR_ROOM_DATA_FLAGS);

    ON_CONST("ORDER_HIGHER_BEST", 0);
    ON_CONST("ORDER_LOWER_BEST", 1);
    ON_CONST("ORDER_HIGHER_LATEST", 2);
    ON_CONST("ORDER_LOWER_LATEST", 3);

    ON_CONST("CAP_ROOMS", PSNR_CAP_ROOMS);
    ON_CONST("CAP_SCORES", PSNR_CAP_SCORES);
    ON_CONST("CAP_ROOM_CODES", PSNR_CAP_ROOM_CODES);
    ON_CONST("CAP_PEER_KEYS", PSNR_CAP_PEER_KEYS);
    ON_CONST("CAP_PROBE", PSNR_CAP_PROBE);
    ON_CONST("CAP_RELAY", PSNR_CAP_RELAY);
    ON_CONST("CAP_DISCOVER", PSNR_CAP_DISCOVER);
    ON_CONST("CAP_PASS_RELAY", PSNR_CAP_PASS_RELAY);
    ON_CONST("CAP_COMPAT_KEY", PSNR_CAP_COMPAT_KEY);
    ON_CONST("CAP_NOTICE", PSNR_CAP_NOTICE);
    ON_CONST("CAP_MATCHING2", PSNR_CAP_MATCHING2);
    ON_CONST("CAP_INVITES", PSNR_CAP_INVITES);
    ON_CONST("CAP_SEARCH_FILTER", PSNR_CAP_SEARCH_FILTER);
    ON_CONST("CAP_SCORE_LATEST", PSNR_CAP_SCORE_LATEST);
    ON_CONST("CAP_USERS_ROOM", PSNR_CAP_USERS_ROOM);

    ON_CONST("DEFAULT_PORT", PSNR_DEFAULT_PORT);
    ON_CONST("PASS_MAX", PSNR_PASS_MAX);
    ON_CONST("ROOM_BLOB_MAX", ROOM_BLOB_MAX);
}
