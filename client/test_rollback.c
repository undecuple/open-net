/* SPDX-License-Identifier: MIT (see LICENSE) */
/* One player of a rollback session over the pair kit, against a real server (see server/client_rollback_test.go, which
 * starts the host and the guest as two processes). POSIX only.
 *
 * Usage: test_rollback PORT host|guest SCENARIO DIR
 *   SCENARIO direct   the direct path, 640 frames at 60 Hz, delay from the round trip
 *            relay    the same through the server's relay
 *            netem    the relay, the guest behind a bad-network proxy (the driver points the guest's PORT at it)
 *            desync   direct; the guest's game differs from frame 300 on
 *            mixed    the host in rollback mode, the guest in delay mode: both must see PEER_LEFT at once
 *   DIR     a folder shared by both: the host writes its invite code to DIR/code; each side writes DIR/<role>.hashes (one
 *           line per confirmed frame, in the format tools/desync_compare.py reads: frame, the state hash, and the inputs as
 *           in=<p1 p2>) and DIR/<role>.done when it has played every frame.
 * It plays the toy game of test_rollback_game.h, checks what it can alone (the window is never exceeded, a stall only ever
 * starts with a full window, snapshots are freed) and prints one "result" line of numbers for the driver to compare. */
#include "psnr_lockstep.h"
#include "test_rollback_game.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #cond); exit(1); } } while (0)

#define FRAMES 640
#define TICK_NS 16666667L
#define DIVERGE_AT 300

typedef struct {
    rbg_state g;
    uint32_t diverge_at;
    uint64_t hash[FRAMES + 8];
    uint8_t used[FRAMES + 8][2][RBG_INPUT];   /* the inputs each frame was last played with */
    int live, max_live;
    int window;
    /* events */
    int stalled, resumed, waiting, rollback_events, desync, left, left_error, timeout, after_end, late;
    uint32_t desync_frame;
    uint64_t desync_local, desync_remote;
    long stall_start, stall_ms_max;
} game;

static game G;

static long ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long)ts.tv_sec * 1000L + (long)(ts.tv_nsec / 1000000L);
}

static void* cb_save(void* user, uint32_t frame, size_t* size)
{
    game* g = (game*)user;
    rbg_state* copy = (rbg_state*)malloc(sizeof(*copy));
    CHECK(copy != NULL);
    *copy = g->g;
    *size = sizeof(*copy);
    CHECK(g->g.frame == frame + 1u);
    if (++g->live > g->max_live) g->max_live = g->live;
    if (frame < FRAMES + 8) g->hash[frame] = rbg_hash(&g->g);
    return copy;
}

static int cb_load(void* user, uint32_t frame, const void* state, size_t size)
{
    game* g = (game*)user;
    CHECK(size == sizeof(rbg_state));
    memcpy(&g->g, state, size);
    CHECK(g->g.frame == frame + 1u);
    return 0;
}

static void cb_free(void* user, void* state)
{
    game* g = (game*)user;
    CHECK(g->live > 0);
    g->live--;
    free(state);
}

static void play_frame(game* g, uint32_t frame, const uint8_t* p1, const uint8_t* p2)
{
    CHECK(g->g.frame == frame);
    if (frame < FRAMES + 8) {
        memcpy(g->used[frame][0], p1, RBG_INPUT);
        memcpy(g->used[frame][1], p2, RBG_INPUT);
    }
    rbg_step(&g->g, p1, p2, g->diverge_at);
}

static void cb_advance(void* user, uint32_t frame, const void* p1, const void* p2, int predicted)
{
    (void)predicted;
    play_frame((game*)user, frame, (const uint8_t*)p1, (const uint8_t*)p2);
}

static void cb_event(void* user, const psnr_lockstep_event* ev)
{
    game* g = (game*)user;
    if (g->after_end && (ev->type == PSNR_LS_EVENT_PEER_LEFT || ev->type == PSNR_LS_EVENT_PEER_TIMEOUT)) {
        g->late++;   /* the other side finished first and closed */
        return;
    }
    switch (ev->type) {
    case PSNR_LS_EVENT_STALLED:
        CHECK(ev->frames == g->window);   /* a stall starts only with a full window */
        g->stalled++;
        g->stall_start = ms_now();
        break;
    case PSNR_LS_EVENT_RESUMED: {
        long d = ms_now() - g->stall_start;
        g->resumed++;
        if (d > g->stall_ms_max) g->stall_ms_max = d;
        break;
    }
    case PSNR_LS_EVENT_WAITING: g->waiting++; break;
    case PSNR_LS_EVENT_ROLLBACK:
        CHECK(ev->frames >= 1 && ev->frames <= g->window);
        g->rollback_events++;
        break;
    case PSNR_LS_EVENT_DESYNC:
        g->desync++;
        g->desync_frame = ev->frame;
        g->desync_local = ev->local_hash;
        g->desync_remote = ev->remote_hash;
        break;
    case PSNR_LS_EVENT_PEER_LEFT: g->left++; g->left_error = ev->pair_error; break;
    case PSNR_LS_EVENT_PEER_TIMEOUT: g->timeout++; break;
    default: CHECK(0);
    }
}

static int exists(const char* path)
{
    struct stat st;
    return stat(path, &st) == 0;
}

static void write_file(const char* dir, const char* name, const char* text)
{
    char tmp[1024], path[1024];
    FILE* f;
    snprintf(tmp, sizeof(tmp), "%s/.%s.tmp", dir, name);
    snprintf(path, sizeof(path), "%s/%s", dir, name);
    f = fopen(tmp, "w");
    CHECK(f != NULL);
    fputs(text, f);
    CHECK(fclose(f) == 0);
    CHECK(rename(tmp, path) == 0);   /* the other process never sees half a file */
}

static void sleep_until(const struct timespec* t)
{
    while (clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME, t, NULL) == EINTR) {}
}

static void add_ns(struct timespec* t, long ns)
{
    t->tv_nsec += ns;
    while (t->tv_nsec >= 1000000000L) { t->tv_nsec -= 1000000000L; t->tv_sec++; }
}

static long ms_until(const struct timespec* t)
{
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return (long)(t->tv_sec - now.tv_sec) * 1000L + (t->tv_nsec - now.tv_nsec) / 1000000L;
}

/* Reads the socket until the next tick. */
static void service_until(psnr_lockstep* ls, const struct timespec* t)
{
    long ms;
    while ((ms = ms_until(t)) > 0) {
        if (psnr_lockstep_service(ls, (int)ms) != PSNR_LS_OK) break;
    }
    sleep_until(t);
}

int main(int argc, char** argv)
{
    psnr_pair_config pc;
    psnr_pair* pair;
    psnr_lockstep_config lc;
    psnr_lockstep_callbacks cb;
    psnr_lockstep_rollback_stats_t rs;
    psnr_lockstep_status_t st;
    psnr_lockstep* ls;
    const char *role, *scen, *dir;
    char path[1024], text[256];
    int host, rollback = 1, port, played = 0, stall_ticks = 0, idles = 0, max_ahead = 0, gone_rc = 0, i;
    long t0, left_ms = -1;
    uint32_t seed;
    struct timespec next;
    FILE* f;

    CHECK(argc == 5);
    port = atoi(argv[1]);
    role = argv[2];
    scen = argv[3];
    dir = argv[4];
    host = strcmp(role, "host") == 0;
    CHECK(host || strcmp(role, "guest") == 0);
    CHECK(!strcmp(scen, "direct") || !strcmp(scen, "relay") || !strcmp(scen, "netem") || !strcmp(scen, "desync") ||
          !strcmp(scen, "mixed"));
    if (!strcmp(scen, "mixed") && !host) rollback = 0;
    memset(&G, 0, sizeof(G));
    rbg_init(&G.g);
    if (!strcmp(scen, "desync") && !host) G.diverge_at = DIVERGE_AT;
    seed = host ? 0x1234567u : 0x7654321u;

    psnr_pair_config_init(&pc);
    snprintf(pc.host, sizeof(pc.host), "127.0.0.1");
    pc.port = (uint16_t)port;
    snprintf(pc.title, sizeof(pc.title), "ROLLBACK-TST");
    snprintf(pc.name, sizeof(pc.name), "rb-%s", role);
    pc.role = host ? PSNR_PAIR_HOST : PSNR_PAIR_GUEST;
    pc.relay = (!strcmp(scen, "relay") || !strcmp(scen, "netem")) ? PSNR_PAIR_RELAY_ONLY : PSNR_PAIR_DIRECT_ONLY;
    pc.timeout_ms = 30000;
    memset(pc.compat_key, 0x52, sizeof(pc.compat_key));
    if (!host) {
        char code[64] = { 0 };
        snprintf(path, sizeof(path), "%s/code", dir);
        for (i = 0; i < 3000 && !exists(path); i++) usleep(10000);   /* at most 30 s */
        CHECK(exists(path));
        f = fopen(path, "r");
        CHECK(f != NULL && fgets(code, sizeof(code), f) != NULL);
        fclose(f);
        code[strcspn(code, "\r\n")] = 0;
        CHECK(strlen(code) == PSNR_PAIR_CODE_LEN);
        memcpy(pc.code, code, PSNR_PAIR_CODE_LEN + 1);
    }
    pair = psnr_pair_start(&pc);
    CHECK(pair != NULL);
    if (host) {
        for (i = 0; i < 1200 && psnr_pair_room(pair) == 0 && psnr_pair_state(pair) != PSNR_PAIR_FAILED; i++) psnr_pair_step(pair, 25);
        CHECK(psnr_pair_room(pair) != 0);
        snprintf(text, sizeof(text), "%s\n", psnr_pair_code(pair));
        write_file(dir, "code", text);
    }
    if (psnr_pair_wait(pair, 30000) != PSNR_PAIR_READY) {
        fprintf(stderr, "pair not ready: %s\n", psnr_pair_error_text(psnr_pair_error(pair)));
        return 1;
    }

    psnr_lockstep_config_init(&lc);
    lc.input_size = RBG_INPUT;
    lc.mode = rollback ? PSNR_LOCKSTEP_ROLLBACK : PSNR_LOCKSTEP_DELAY;
    lc.delay = !strcmp(scen, "mixed") ? 2 : 0;   /* 0: from the round trip */
    memset(&cb, 0, sizeof(cb));
    cb.user = &G;
    cb.on_event = cb_event;
    if (rollback) {
        cb.save_state = cb_save;
        cb.load_state = cb_load;
        cb.free_state = cb_free;
        cb.advance_frame = cb_advance;
    }
    CHECK(psnr_lockstep_open(pair, &lc, &cb, &ls) == PSNR_LS_OK);
    G.window = rollback ? PSNR_LS_DEFAULT_WINDOW : 0;
    t0 = ms_now();

    clock_gettime(CLOCK_MONOTONIC, &next);
    {
        int added = 0, idle = 0;
        uint8_t in[RBG_INPUT] = { 0, 0, 0, 0 };
        while (played < FRAMES) {
            uint8_t p1[RBG_INPUT], p2[RBG_INPUT];
            int r;
            add_ns(&next, TICK_NS);
            if (idle) {   /* the idle hint: this side runs ahead, skip a tick */
                idle = 0;
                idles++;
                service_until(ls, &next);
                continue;
            }
            if (!added) {
                rbg_next_input(&seed, in);
                if (psnr_lockstep_add_local_input(ls, in) != PSNR_LS_OK) { gone_rc = -100; break; }
                added = 1;
            }
            r = psnr_lockstep_frame_inputs(ls, p1, p2, rollback ? 0 : 50);
            if (r == PSNR_LS_WAITING) {
                stall_ticks++;
                if (rollback) {
                    CHECK(psnr_lockstep_rollback_stats(ls, &rs) == PSNR_LS_OK && rs.frames_ahead == rs.window);
                    service_until(ls, &next);
                }
                continue;
            }
            if (r != PSNR_LS_OK) {
                gone_rc = r;
                left_ms = ms_now() - t0;
                break;
            }
            play_frame(&G, psnr_lockstep_frame(ls), p1, p2);
            psnr_lockstep_end_frame(ls, 0);
            added = 0;
            played++;
            if (rollback) {
                CHECK(psnr_lockstep_rollback_stats(ls, &rs) == PSNR_LS_OK);
                CHECK(rs.frames_ahead >= 0 && rs.frames_ahead <= rs.window && rs.snapshots == G.live);
                CHECK(G.live <= rs.window + 2);
                if (rs.frames_ahead > max_ahead) max_ahead = rs.frames_ahead;
                idle = rs.idle_hint;
            }
            service_until(ls, &next);
        }
    }

    psnr_lockstep_status(ls, &st);
    if (rollback) CHECK(psnr_lockstep_rollback_stats(ls, &rs) == PSNR_LS_OK);
    else memset(&rs, 0, sizeof(rs));
    if (played == FRAMES) {
        /* keep answering until the other side has every frame too (at most 20 s), then say goodbye */
        char peer_done[1024];
        G.after_end = 1;
        write_file(dir, host ? "host.done" : "guest.done", "ok\n");
        snprintf(peer_done, sizeof(peer_done), "%s/%s", dir, host ? "guest.done" : "host.done");
        for (i = 0; i < 2000 && !exists(peer_done); i++)
            if (psnr_lockstep_service(ls, 10) != PSNR_LS_OK) break;
        for (i = 0; i < 20; i++) psnr_lockstep_service(ls, 10);
    }
    if (rollback) {
        /* the confirmed frames: their newest snapshot is the one played with both real inputs */
        snprintf(path, sizeof(path), "%s/%s.hashes", dir, role);
        f = fopen(path, "w");
        CHECK(f != NULL);
        fprintf(f, "# %s, %s: frame, state hash, the inputs (host, guest)\n", scen, role);
        for (i = 0; i < (int)rs.confirmed_frame && i < FRAMES; i++) {
            const uint8_t* a = G.used[i][0];
            const uint8_t* b = G.used[i][1];
            fprintf(f, "%d %016llx in=%02x%02x%02x%02x%02x%02x%02x%02x\n", i, (unsigned long long)G.hash[i], a[0], a[1], a[2], a[3],
                    b[0], b[1], b[2], b[3]);
        }
        CHECK(fclose(f) == 0);
    }
    psnr_lockstep_close(ls);
    CHECK(G.live == 0);   /* every snapshot freed */
    psnr_pair_close(pair);

    printf("result role=%s mode=%s played=%d confirmed=%u rollbacks=%u resimulated=%u max_rollback=%d predicted=%u "
           "stalls=%u stall_ticks=%d stall_ms_max=%ld max_ahead=%d max_snapshots=%d idles=%d advantage=%d delay=%d path=%d "
           "rtt=%d desync=%d desync_frame=%u desync_local=%016llx desync_remote=%016llx left=%d left_error=%d timeout=%d "
           "gone_rc=%d left_ms=%ld rollback_events=%d stalled_events=%d resumed=%d hashes=%u\n",
           role, rollback ? "rollback" : "delay", played, rs.confirmed_frame, rs.rollbacks, rs.frames_resimulated, rs.max_rollback,
           rs.predicted_frames, rs.stalls, stall_ticks, G.stall_ms_max, max_ahead, G.max_live, idles, rs.frame_advantage, st.delay,
           st.path, st.rtt_ms, G.desync, G.desync_frame, (unsigned long long)G.desync_local, (unsigned long long)G.desync_remote,
           G.left, G.left_error, G.timeout, gone_rc, left_ms, G.rollback_events, G.stalled, G.resumed, st.hashes_compared);
    return 0;
}
