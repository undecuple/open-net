/* SPDX-License-Identifier: MIT (see LICENSE) */
#include "open_net_lockstep.hpp"
#include "util.hpp"

#include <godot_cpp/core/class_db.hpp>

#include <cstdlib>
#include <cstring>

using namespace godot;
using open_net::bytes;
using open_net::utf8;

namespace {

/* A snapshot is the bytes GDScript returned, after a small header that keeps its frame for free_state. The kit gets a
 * pointer to the bytes themselves, because it hashes them for the desync check. */
constexpr size_t SNAP_HEADER = 16;

/* The kit names the snapshot taken before frame 0 frame 0xFFFFFFFF; GDScript sees -1. */
int64_t gd_frame(uint32_t frame)
{
    return frame == 0xFFFFFFFFu ? -1 : static_cast<int64_t>(frame);
}

void* cb_save(void* user, uint32_t frame, size_t* size)
{
    auto* h = static_cast<OpenNetLockstep::Hooks*>(user);
    Variant v = h->save.call(gd_frame(frame));
    if (v.get_type() != Variant::PACKED_BYTE_ARRAY) return nullptr;
    PackedByteArray data = v;
    if (data.size() == 0) return nullptr;
    auto* base = static_cast<uint8_t*>(std::malloc(SNAP_HEADER + static_cast<size_t>(data.size())));
    if (!base) return nullptr;
    std::memcpy(base, &frame, sizeof(frame));
    std::memcpy(base + SNAP_HEADER, data.ptr(), static_cast<size_t>(data.size()));
    *size = static_cast<size_t>(data.size());
    return base + SNAP_HEADER;
}

int cb_load(void* user, uint32_t frame, const void* state, size_t size)
{
    auto* h = static_cast<OpenNetLockstep::Hooks*>(user);
    Variant r = h->load.call(gd_frame(frame), bytes(static_cast<const uint8_t*>(state), size));
    return (r.get_type() == Variant::BOOL && !bool(r)) ? -1 : 0;   /* false is a failure; anything else, even nothing, is fine */
}

void cb_free(void* user, void* state)
{
    auto* h = static_cast<OpenNetLockstep::Hooks*>(user);
    uint8_t* base = static_cast<uint8_t*>(state) - SNAP_HEADER;
    if (h->free_cb.is_valid()) {
        uint32_t frame;
        std::memcpy(&frame, base, sizeof(frame));
        h->free_cb.call(gd_frame(frame));
    }
    std::free(base);
}

void cb_advance(void* user, uint32_t frame, const void* p1, const void* p2, int predicted)
{
    auto* h = static_cast<OpenNetLockstep::Hooks*>(user);
    size_t n = static_cast<size_t>(h->input_size);
    h->advance.call(static_cast<int64_t>(frame), bytes(static_cast<const uint8_t*>(p1), n),
                    bytes(static_cast<const uint8_t*>(p2), n), predicted != 0);
}

void cb_event(void* user, const psnr_lockstep_event* ev)
{
    static_cast<OpenNetLockstep::Hooks*>(user)->events.push_back(*ev);   /* emitted as signals once the kit's call returns */
}

int64_t as_signed(uint64_t v)
{
    int64_t s;
    std::memcpy(&s, &v, sizeof(s));
    return s;
}

} // namespace

OpenNetLockstep::OpenNetLockstep() : hooks_(std::make_shared<Hooks>()) {}

OpenNetLockstep::~OpenNetLockstep()
{
    close();
}

/* ---- starting --------------------------------------------------------------------------------------------------- */

int OpenNetLockstep::start(const String& host, int port, const String& name, int role, const String& code,
                           const Dictionary& options)
{
    if (worker_.busy() || pair_ || ls_) return E_BUSY;
    psnr_pair_config cfg;
    psnr_pair_config_init(&cfg);

    CharString h = host.utf8(), n = name.utf8();
    CharString title = String(options.get("title", String())).utf8();
    if (h.length() == 0 || h.length() > PSNR_HOST_MAX || n.length() == 0 || n.length() > PSNR_ONLINE_ID_MAX ||
        title.length() > PSNR_TITLE_ID_LEN || port < 0 || port > 65535)
        return PSNR_LS_E_ARG;
    std::memcpy(cfg.host, h.get_data(), static_cast<size_t>(h.length()));
    std::memcpy(cfg.name, n.get_data(), static_cast<size_t>(n.length()));
    std::memcpy(cfg.title, title.get_data(), static_cast<size_t>(title.length()));
    cfg.port = static_cast<uint16_t>(port);
    cfg.role = role;
    if (role == PSNR_PAIR_GUEST) {
        CharString t = code.utf8();
        if (psnr_pair_parse_room(t.get_data(), &cfg.room, cfg.code) == PSNR_PAIR_ROOM_INVALID) return PSNR_LS_E_ARG;
    }
    Variant key = options.get("compat_key", Variant());
    if (key.get_type() == Variant::PACKED_BYTE_ARRAY) {
        PackedByteArray k = key;
        if (k.size() != PSNR_PAIR_KEY_LEN) return PSNR_LS_E_ARG;
        std::memcpy(cfg.compat_key, k.ptr(), PSNR_PAIR_KEY_LEN);
    } else if (key.get_type() != Variant::NIL) {
        return PSNR_LS_E_ARG;
    }
    int64_t relay = options.get("relay", static_cast<int64_t>(PSNR_PAIR_RELAY_FALLBACK));
    int64_t timeout = options.get("timeout_ms", static_cast<int64_t>(0));
    int64_t connect = options.get("connect_ms", static_cast<int64_t>(0));
    if (relay < PSNR_PAIR_RELAY_FALLBACK || relay > PSNR_PAIR_DIRECT_ONLY || timeout < 0 || connect < 0 ||
        timeout > 0x7FFFFFFF || connect > 0x7FFFFFFF)
        return PSNR_LS_E_ARG;
    cfg.relay = static_cast<int>(relay);
    cfg.timeout_ms = static_cast<int>(timeout);
    cfg.connect_ms = static_cast<int>(connect);

    /* The lockstep's settings are checked now, so a mistake is not found only after the other player joined. */
    psnr_lockstep_config lc;
    psnr_lockstep_config_init(&lc);
    int64_t input_size = options.get("input_size", static_cast<int64_t>(0));
    int64_t mode = options.get("mode", static_cast<int64_t>(PSNR_LOCKSTEP_DELAY));
    int64_t delay = options.get("delay", static_cast<int64_t>(0));
    int64_t hash_every = options.get("hash_every", static_cast<int64_t>(0));
    int64_t wait_timeout = options.get("wait_timeout_ms", static_cast<int64_t>(0));
    int64_t window = options.get("window", static_cast<int64_t>(PSNR_LS_DEFAULT_WINDOW));
    int64_t frame_rate = options.get("frame_rate", static_cast<int64_t>(0));
    if (input_size < 1 || input_size > PSNR_LS_MAX_INPUT || (mode != PSNR_LOCKSTEP_DELAY && mode != PSNR_LOCKSTEP_ROLLBACK) ||
        delay < 0 || delay > PSNR_LS_MAX_DELAY || hash_every < 0 || hash_every > 0x7FFFFFFF || wait_timeout < 0 ||
        wait_timeout > 0x7FFFFFFF || window < 1 || window > PSNR_LS_MAX_WINDOW || frame_rate < 0 || frame_rate > 1000)
        return PSNR_LS_E_ARG;
    if (mode == PSNR_LOCKSTEP_ROLLBACK &&
        (!hooks_->save.is_valid() || !hooks_->load.is_valid() || !hooks_->advance.is_valid()))
        return PSNR_LS_E_ARG;   /* set_callbacks first */
    lc.input_size = static_cast<int>(input_size);
    lc.mode = static_cast<int>(mode);
    lc.delay = static_cast<int>(delay);
    lc.hash_every = static_cast<int>(hash_every);
    lc.wait_timeout_ms = static_cast<int>(wait_timeout);
    lc.frame_rate = static_cast<int>(frame_rate);
    lcfg_ = lc;
    window_ = static_cast<int>(window);
    hooks_->input_size = lc.input_size;
    hooks_->events.clear();

    auto job = std::make_shared<Job>();
    job_ = job;
    error_ = 0;
    code_sent_ = false;
    state_ = STATE_CONNECTING;
    worker_.start(
        [job, cfg]() {
            job->pair = psnr_pair_start(&cfg);
            if (job->pair) psnr_pair_step(job->pair, 0);   /* the blocking connect */
        },
        [job]() {
            psnr_pair_close(job->pair);
            job->pair = nullptr;
        });
    return OK;
}

int OpenNetLockstep::host(const String& host, int port, const String& name, const Dictionary& options)
{
    return start(host, port, name, PSNR_PAIR_HOST, String(), options);
}

int OpenNetLockstep::join(const String& host, int port, const String& name, const String& code, const Dictionary& options)
{
    return start(host, port, name, PSNR_PAIR_GUEST, code, options);
}

void OpenNetLockstep::set_callbacks(const Callable& save_state, const Callable& load_state, const Callable& advance_frame,
                                    const Callable& free_state)
{
    hooks_->save = save_state;
    hooks_->load = load_state;
    hooks_->advance = advance_frame;
    hooks_->free_cb = free_state;
}

void OpenNetLockstep::close()
{
    worker_.abandon();   /* a running start closes what it made when it returns */
    job_.reset();
    if (ls_) psnr_lockstep_close(ls_);   /* goodbye to the peer; frees the snapshots (free_state) */
    ls_ = nullptr;
    if (pair_) psnr_pair_close(pair_);
    pair_ = nullptr;
    hooks_->events.clear();
    if (state_ != STATE_FAILED) state_ = STATE_IDLE;
}

void OpenNetLockstep::fail(int error)
{
    error_ = error;
    if (ls_) psnr_lockstep_close(ls_);
    ls_ = nullptr;
    if (pair_) psnr_pair_close(pair_);
    pair_ = nullptr;
    state_ = STATE_FAILED;
    emit_signal("failed", error, error_text(error));
}

/* ---- polling ---------------------------------------------------------------------------------------------------- */

void OpenNetLockstep::poll()
{
    if (worker_.busy()) {
        if (!worker_.finished()) return;
        worker_.collect();
        std::shared_ptr<Job> job = job_;
        job_.reset();
        if (state_ == STATE_CONNECTING) {
            pair_ = job ? job->pair : nullptr;
            if (!pair_) {
                state_ = STATE_FAILED;
                error_ = PSNR_PAIR_E_SYSTEM;
                emit_signal("failed", error_, error_text(error_));
                return;
            }
        } else if (state_ == STATE_STARTING) {
            ls_ = job ? job->ls : nullptr;
            if (!ls_) {
                fail(job ? job->rc : PSNR_LS_E_MEMORY);
                return;
            }
            if (lcfg_.mode == PSNR_LOCKSTEP_ROLLBACK) psnr_lockstep_set_window(ls_, window_);
            state_ = STATE_RUNNING;
            emit_signal("started", psnr_lockstep_delay(ls_));
            last_stats_ = std::chrono::steady_clock::now();
            flush_events();
            return;
        }
    }
    if (state_ == STATE_CONNECTING && pair_) {
        int st = psnr_pair_step(pair_, 0);
        if (!code_sent_ && psnr_pair_is_host(pair_) && psnr_pair_room(pair_) != 0) {
            code_sent_ = true;
            emit_signal("code_ready", get_room_text());
        }
        if (st == PSNR_PAIR_FAILED) {
            int e = psnr_pair_error(pair_);
            psnr_pair_close(pair_);
            pair_ = nullptr;
            error_ = e;
            state_ = STATE_FAILED;
            emit_signal("failed", e, error_text(e));
            return;
        }
        if (st == PSNR_PAIR_READY) {
            emit_signal("pair_ready", psnr_pair_path(pair_), utf8(psnr_pair_peer_name(pair_)));
            /* psnr_lockstep_open may wait up to 1.5 s measuring the round trip (delay 0): on the worker. It reads the pair, which
             * the main thread leaves alone until poll() collects the job. */
            state_ = STATE_STARTING;
            auto job = std::make_shared<Job>();
            job_ = job;
            psnr_pair* pair = pair_;
            psnr_lockstep_config lc = lcfg_;
            std::shared_ptr<Hooks> hooks = hooks_;
            worker_.start(
                [job, pair, lc, hooks]() {
                    psnr_lockstep_callbacks cb;
                    std::memset(&cb, 0, sizeof(cb));
                    cb.user = hooks.get();
                    cb.on_event = cb_event;
                    if (lc.mode == PSNR_LOCKSTEP_ROLLBACK) {
                        cb.save_state = cb_save;
                        cb.load_state = cb_load;
                        cb.free_state = cb_free;
                        cb.advance_frame = cb_advance;
                    }
                    job->rc = psnr_lockstep_open(pair, &lc, &cb, &job->ls);
                },
                [job]() {
                    psnr_lockstep_close(job->ls);   /* the pair belongs to the object, which closes it */
                    job->ls = nullptr;
                });
        }
        return;
    }
    if (state_ == STATE_RUNNING && ls_) {
        psnr_lockstep_service(ls_, 0);   /* reads the socket and resends, so a game that only polls keeps the session alive */
        if (lcfg_.mode == PSNR_LOCKSTEP_ROLLBACK) {
            auto now = std::chrono::steady_clock::now();
            if (now - last_stats_ >= std::chrono::seconds(1)) {
                last_stats_ = now;
                emit_signal("rollback_stats", get_rollback_stats());
            }
        }
        flush_events();
    }
}

void OpenNetLockstep::flush_events()
{
    /* Signals go out after the kit's call returned: a handler may call close() or the frame calls. */
    std::vector<psnr_lockstep_event> evs;
    evs.swap(hooks_->events);
    for (const psnr_lockstep_event& ev : evs) {
        int64_t frame = static_cast<int64_t>(ev.frame);
        switch (ev.type) {
        case PSNR_LS_EVENT_WAITING: emit_signal("waiting", frame, ev.waited_ms); break;
        case PSNR_LS_EVENT_RESUMED: emit_signal("resumed", frame, ev.waited_ms); break;
        case PSNR_LS_EVENT_DESYNC:
            emit_signal("desync", frame, as_signed(ev.local_hash), as_signed(ev.remote_hash));
            break;
        case PSNR_LS_EVENT_PEER_TIMEOUT: emit_signal("peer_timeout", frame, ev.waited_ms); break;
        case PSNR_LS_EVENT_PEER_LEFT:
            emit_signal("peer_left", ev.pair_error, String(psnr_pair_error_text(ev.pair_error)));
            break;
        case PSNR_LS_EVENT_STALLED: emit_signal("stalled", frame, ev.frames); break;
        case PSNR_LS_EVENT_ROLLBACK: emit_signal("rolled_back", frame, ev.frames); break;
        default: break;
        }
    }
}

/* ---- the frame loop --------------------------------------------------------------------------------------------- */

int OpenNetLockstep::add_local_input(const PackedByteArray& input)
{
    if (!ls_ || state_ != STATE_RUNNING) return E_NOT_RUNNING;
    if (input.size() != lcfg_.input_size) return E_INPUT_SIZE;
    int r = psnr_lockstep_add_local_input(ls_, input.ptr());
    flush_events();
    return r;
}

Dictionary OpenNetLockstep::frame_inputs(int timeout_ms)
{
    Dictionary d;
    if (!ls_ || state_ != STATE_RUNNING) {
        d["result"] = E_NOT_RUNNING;
        return d;
    }
    uint8_t p1[PSNR_LS_MAX_INPUT], p2[PSNR_LS_MAX_INPUT];
    int64_t frame = static_cast<int64_t>(psnr_lockstep_frame(ls_));
    int r = psnr_lockstep_frame_inputs(ls_, p1, p2, timeout_ms);   /* may call the save, load and advance Callables */
    d["result"] = r;
    d["frame"] = frame;
    if (r == PSNR_LS_OK) {
        d["p1"] = bytes(p1, static_cast<size_t>(lcfg_.input_size));
        d["p2"] = bytes(p2, static_cast<size_t>(lcfg_.input_size));
        d["predicted"] = psnr_lockstep_predicted(ls_) != 0;
    }
    flush_events();
    return d;
}

void OpenNetLockstep::end_frame(int64_t state_hash)
{
    if (!ls_ || state_ != STATE_RUNNING) return;
    uint64_t h;
    std::memcpy(&h, &state_hash, sizeof(h));
    psnr_lockstep_end_frame(ls_, h);   /* rollback: calls the save Callable */
    flush_events();
}

int OpenNetLockstep::service(int timeout_ms)
{
    if (!ls_ || state_ != STATE_RUNNING) return E_NOT_RUNNING;
    int r = psnr_lockstep_service(ls_, timeout_ms);
    flush_events();
    return r;
}

bool OpenNetLockstep::wants_hash() const { return ls_ && psnr_lockstep_wants_hash(ls_); }

int OpenNetLockstep::set_window(int frames)
{
    if (frames < 1 || frames > PSNR_LS_MAX_WINDOW) return PSNR_LS_E_ARG;
    if (!ls_) {
        window_ = frames;   /* used when the lockstep starts */
        return PSNR_LS_OK;
    }
    int r = psnr_lockstep_set_window(ls_, frames);
    if (r == PSNR_LS_OK) window_ = frames;
    return r;
}

/* ---- state ------------------------------------------------------------------------------------------------------ */

int OpenNetLockstep::get_state() const { return state_; }
int OpenNetLockstep::get_error() const { return error_; }
String OpenNetLockstep::get_error_text() const { return error_text(error_); }

String OpenNetLockstep::get_room_text() const
{
    char buf[PSNR_PAIR_ROOM_TEXT_MAX];
    if (!pair_ || psnr_pair_room_text(pair_, buf, sizeof(buf)) == 0) return String();
    return String(buf);
}

String OpenNetLockstep::get_peer_name() const { return pair_ ? utf8(psnr_pair_peer_name(pair_)) : String(); }
bool OpenNetLockstep::is_host() const { return pair_ && psnr_pair_is_host(pair_); }
int OpenNetLockstep::get_path() const { return pair_ ? psnr_pair_path(pair_) : PSNR_PAIR_PATH_NONE; }
int OpenNetLockstep::get_rtt_ms() const { return pair_ ? psnr_pair_rtt_ms(pair_) : -1; }
int64_t OpenNetLockstep::get_frame() const { return ls_ ? static_cast<int64_t>(psnr_lockstep_frame(ls_)) : 0; }
int OpenNetLockstep::get_delay() const { return ls_ ? psnr_lockstep_delay(ls_) : 0; }
bool OpenNetLockstep::is_predicted() const { return ls_ && psnr_lockstep_predicted(ls_); }

Dictionary OpenNetLockstep::get_status() const
{
    Dictionary d;
    psnr_lockstep_status_t st;
    if (!ls_ || psnr_lockstep_status(ls_, &st) != PSNR_LS_OK) return d;
    d["frame"] = static_cast<int64_t>(st.frame);
    d["delay"] = st.delay;
    d["rtt_ms"] = st.rtt_ms;
    d["path"] = st.path;
    d["waiting_ms"] = st.waiting_ms;
    d["desync_frame"] = static_cast<int64_t>(st.desync_frame);
    d["peer_gone"] = st.peer_gone != 0;
    d["hashes_compared"] = static_cast<int64_t>(st.hashes_compared);
    d["delay_samples"] = st.delay_samples;
    d["delay_rtt_ms"] = st.delay_rtt_ms;
    d["delay_jitter_ms"] = st.delay_jitter_ms;
    return d;
}

Dictionary OpenNetLockstep::get_rollback_stats() const
{
    Dictionary d;
    psnr_lockstep_rollback_stats_t rs;
    if (!ls_ || psnr_lockstep_rollback_stats(ls_, &rs) != PSNR_LS_OK) return d;
    d["confirmed_frame"] = static_cast<int64_t>(rs.confirmed_frame);
    d["frames_ahead"] = rs.frames_ahead;
    d["window"] = rs.window;
    d["frame_advantage"] = rs.frame_advantage;
    d["idle_hint"] = rs.idle_hint != 0;
    d["rollbacks"] = static_cast<int64_t>(rs.rollbacks);
    d["frames_resimulated"] = static_cast<int64_t>(rs.frames_resimulated);
    d["max_rollback"] = rs.max_rollback;
    d["predicted_frames"] = static_cast<int64_t>(rs.predicted_frames);
    d["stalls"] = static_cast<int64_t>(rs.stalls);
    d["snapshots"] = rs.snapshots;
    return d;
}

String OpenNetLockstep::error_text(int code)
{
    switch (code) {
    case E_NOT_RUNNING:          return "the lockstep is not running";
    case E_BUSY:                 return "already started";
    case E_INPUT_SIZE:           return "the input is not input_size bytes";
    case PSNR_LS_OK:             return "no error";
    case PSNR_LS_E_ARG:          return "a value is out of range, or a rollback callback is missing";
    case PSNR_LS_E_PAIR:         return "the pair failed while the lockstep started";
    case PSNR_LS_E_PEER_GONE:    return "the other player left or timed out";
    case PSNR_LS_E_ORDER:        return "called out of order";
    case PSNR_LS_E_FULL:         return "the other player has not answered for too long";
    case PSNR_LS_E_MEMORY:       return "out of memory";
    case PSNR_LS_E_STATE:        return "a snapshot could not be saved or loaded";
    default:                     return String(psnr_pair_error_text(code));
    }
}

/* ---- binding ---------------------------------------------------------------------------------------------------- */

#define ON_CONST(name, value) ClassDB::bind_integer_constant(get_class_static(), "", name, value)

void OpenNetLockstep::_bind_methods()
{
    ClassDB::bind_method(D_METHOD("host", "host", "port", "name", "options"), &OpenNetLockstep::host, DEFVAL(Dictionary()));
    ClassDB::bind_method(D_METHOD("join", "host", "port", "name", "code", "options"), &OpenNetLockstep::join,
                         DEFVAL(Dictionary()));
    ClassDB::bind_method(D_METHOD("set_callbacks", "save_state", "load_state", "advance_frame", "free_state"),
                         &OpenNetLockstep::set_callbacks, DEFVAL(Callable()));
    ClassDB::bind_method(D_METHOD("poll"), &OpenNetLockstep::poll);
    ClassDB::bind_method(D_METHOD("close"), &OpenNetLockstep::close);
    ClassDB::bind_method(D_METHOD("add_local_input", "input"), &OpenNetLockstep::add_local_input);
    ClassDB::bind_method(D_METHOD("frame_inputs", "timeout_ms"), &OpenNetLockstep::frame_inputs, DEFVAL(0));
    ClassDB::bind_method(D_METHOD("end_frame", "state_hash"), &OpenNetLockstep::end_frame, DEFVAL(0));
    ClassDB::bind_method(D_METHOD("service", "timeout_ms"), &OpenNetLockstep::service, DEFVAL(0));
    ClassDB::bind_method(D_METHOD("wants_hash"), &OpenNetLockstep::wants_hash);
    ClassDB::bind_method(D_METHOD("set_window", "frames"), &OpenNetLockstep::set_window);
    ClassDB::bind_method(D_METHOD("get_state"), &OpenNetLockstep::get_state);
    ClassDB::bind_method(D_METHOD("get_error"), &OpenNetLockstep::get_error);
    ClassDB::bind_method(D_METHOD("get_error_text"), &OpenNetLockstep::get_error_text);
    ClassDB::bind_method(D_METHOD("get_room_text"), &OpenNetLockstep::get_room_text);
    ClassDB::bind_method(D_METHOD("get_peer_name"), &OpenNetLockstep::get_peer_name);
    ClassDB::bind_method(D_METHOD("is_host"), &OpenNetLockstep::is_host);
    ClassDB::bind_method(D_METHOD("get_path"), &OpenNetLockstep::get_path);
    ClassDB::bind_method(D_METHOD("get_rtt_ms"), &OpenNetLockstep::get_rtt_ms);
    ClassDB::bind_method(D_METHOD("get_frame"), &OpenNetLockstep::get_frame);
    ClassDB::bind_method(D_METHOD("get_delay"), &OpenNetLockstep::get_delay);
    ClassDB::bind_method(D_METHOD("is_predicted"), &OpenNetLockstep::is_predicted);
    ClassDB::bind_method(D_METHOD("get_status"), &OpenNetLockstep::get_status);
    ClassDB::bind_method(D_METHOD("get_rollback_stats"), &OpenNetLockstep::get_rollback_stats);
    ClassDB::bind_static_method("OpenNetLockstep", D_METHOD("error_text", "code"), &OpenNetLockstep::error_text);

    const PropertyInfo frame(Variant::INT, "frame");
    ADD_SIGNAL(MethodInfo("code_ready", PropertyInfo(Variant::STRING, "room_text")));
    ADD_SIGNAL(MethodInfo("pair_ready", PropertyInfo(Variant::INT, "path"), PropertyInfo(Variant::STRING, "peer_name")));
    ADD_SIGNAL(MethodInfo("started", PropertyInfo(Variant::INT, "delay")));
    ADD_SIGNAL(MethodInfo("failed", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("waiting", frame, PropertyInfo(Variant::INT, "waited_ms")));
    ADD_SIGNAL(MethodInfo("resumed", frame, PropertyInfo(Variant::INT, "waited_ms")));
    ADD_SIGNAL(MethodInfo("stalled", frame, PropertyInfo(Variant::INT, "frames_ahead")));
    ADD_SIGNAL(MethodInfo("rolled_back", frame, PropertyInfo(Variant::INT, "frames")));
    ADD_SIGNAL(MethodInfo("desync", frame, PropertyInfo(Variant::INT, "local_hash"), PropertyInfo(Variant::INT, "remote_hash")));
    ADD_SIGNAL(MethodInfo("peer_timeout", frame, PropertyInfo(Variant::INT, "waited_ms")));
    ADD_SIGNAL(MethodInfo("peer_left", PropertyInfo(Variant::INT, "code"), PropertyInfo(Variant::STRING, "message")));
    ADD_SIGNAL(MethodInfo("rollback_stats", PropertyInfo(Variant::DICTIONARY, "stats")));

    ON_CONST("STATE_IDLE", STATE_IDLE);
    ON_CONST("STATE_CONNECTING", STATE_CONNECTING);
    ON_CONST("STATE_STARTING", STATE_STARTING);
    ON_CONST("STATE_RUNNING", STATE_RUNNING);
    ON_CONST("STATE_FAILED", STATE_FAILED);

    ON_CONST("MODE_DELAY", PSNR_LOCKSTEP_DELAY);
    ON_CONST("MODE_ROLLBACK", PSNR_LOCKSTEP_ROLLBACK);

    ON_CONST("RELAY_FALLBACK", PSNR_PAIR_RELAY_FALLBACK);
    ON_CONST("RELAY_ONLY", PSNR_PAIR_RELAY_ONLY);
    ON_CONST("DIRECT_ONLY", PSNR_PAIR_DIRECT_ONLY);
    ON_CONST("PATH_NONE", PSNR_PAIR_PATH_NONE);
    ON_CONST("PATH_DIRECT", PSNR_PAIR_PATH_DIRECT);
    ON_CONST("PATH_RELAY", PSNR_PAIR_PATH_RELAY);

    ON_CONST("OK", PSNR_LS_OK);
    ON_CONST("WAITING", PSNR_LS_WAITING);
    ON_CONST("E_ARG", PSNR_LS_E_ARG);
    ON_CONST("E_PAIR", PSNR_LS_E_PAIR);
    ON_CONST("E_PEER_GONE", PSNR_LS_E_PEER_GONE);
    ON_CONST("E_ORDER", PSNR_LS_E_ORDER);
    ON_CONST("E_FULL", PSNR_LS_E_FULL);
    ON_CONST("E_MEMORY", PSNR_LS_E_MEMORY);
    ON_CONST("E_STATE", PSNR_LS_E_STATE);
    ON_CONST("E_NOT_RUNNING", E_NOT_RUNNING);
    ON_CONST("E_BUSY", E_BUSY);
    ON_CONST("E_INPUT_SIZE", E_INPUT_SIZE);

    ON_CONST("MAX_INPUT", PSNR_LS_MAX_INPUT);
    ON_CONST("MAX_DELAY", PSNR_LS_MAX_DELAY);
    ON_CONST("DEFAULT_WINDOW", PSNR_LS_DEFAULT_WINDOW);
    ON_CONST("MAX_WINDOW", PSNR_LS_MAX_WINDOW);
    ON_CONST("KEY_LEN", PSNR_PAIR_KEY_LEN);
}
