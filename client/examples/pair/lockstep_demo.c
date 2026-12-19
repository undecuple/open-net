/* lockstep_demo.c - the lockstep kit (docs/lockstep-kit.md): a tiny two-player "game" for two terminals. Each player moves a dot
 * on a small grid with the arrow keys or WASD; the game state is only the two positions, advanced by the two players' inputs,
 * so both copies stay equal. The status line shows the frame, the input delay, the ping, the path and the desync state.
 * Without a terminal on stdin (a pipe, a script) a counter drives the dot instead and the program stops after 200 frames.
 * POSIX only (terminal input); the kits themselves also build on Windows. Press q to quit.
 *
 * Build: cc -std=c11 -Wall -Wextra -pedantic -D_POSIX_C_SOURCE=200112L -I../.. lockstep_demo.c ../../psnr.c ../../psnr_peer.c ../../psnr_pair.c ../../psnr_lockstep.c -o lockstep_demo
 *        (run from client/examples/pair)
 * Run:   PSNR_SERVER=127.0.0.1:36100 ./lockstep_demo host            prints an 8-character invite code (the room is invite-only)
 *        PSNR_SERVER=127.0.0.1:36100 ./lockstep_demo join CODE       on the other machine (or terminal)
 * The server must run with -relay for the relay fallback. Force a path with PSNR_PAIR_RELAY=only or direct. */
#include "psnr_lockstep.h"

#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <termios.h>
#include <time.h>
#include <unistd.h>

#define W 24
#define H 9
#define FPS 20
#define MAX_UNATTENDED 200   /* frames without a terminal */

enum { UP = 1, DOWN = 2, LEFT = 4, RIGHT = 8 };   /* the input: one byte, the keys pressed during the frame */

/* The game: pure state, advanced only by the two inputs of a frame. Nothing reads a clock or a random source. */
typedef struct { int x[2], y[2]; } game;

static void game_init(game* g)
{
    g->x[0] = 3;  g->y[0] = H / 2;
    g->x[1] = W - 4; g->y[1] = H / 2;
}

static void game_step(game* g, uint8_t in1, uint8_t in2)
{
    uint8_t in[2];
    int i;
    in[0] = in1;
    in[1] = in2;
    for (i = 0; i < 2; i++) {
        if ((in[i] & UP) && g->y[i] > 0) g->y[i]--;
        if ((in[i] & DOWN) && g->y[i] < H - 1) g->y[i]++;
        if ((in[i] & LEFT) && g->x[i] > 0) g->x[i]--;
        if ((in[i] & RIGHT) && g->x[i] < W - 1) g->x[i]++;
    }
}

/* The state hash: FNV-1a over the positions. It need only be the same function on both sides. */
static uint64_t game_hash(const game* g)
{
    uint64_t h = 1469598103934665603ull;
    int i;
    for (i = 0; i < 2; i++) {
        h = (h ^ (uint64_t)g->x[i]) * 1099511628211ull;
        h = (h ^ (uint64_t)g->y[i]) * 1099511628211ull;
    }
    return h;
}

static struct termios saved_tty;
static int raw_on;

static void restore_tty(void)
{
    if (raw_on) tcsetattr(0, TCSANOW, &saved_tty);
}

static void raw_mode(void)
{
    struct termios t;
    if (tcgetattr(0, &saved_tty) != 0) return;
    t = saved_tty;
    t.c_lflag &= (tcflag_t)~(ICANON | ECHO);
    t.c_cc[VMIN] = 0;
    t.c_cc[VTIME] = 0;
    if (tcsetattr(0, TCSANOW, &t) == 0) { raw_on = 1; atexit(restore_tty); }
}

/* The keys pressed since the last call, as an input byte; *quit is set for q. */
static uint8_t read_keys(int* quit)
{
    uint8_t in = 0;
    unsigned char buf[64];
    struct pollfd p = { 0, POLLIN, 0 };
    while (poll(&p, 1, 0) > 0) {
        ssize_t n = read(0, buf, sizeof(buf)), i;
        if (n <= 0) break;
        for (i = 0; i < n; i++) {
            int c = buf[i];
            if (c == 27 && i + 2 < n && buf[i + 1] == '[') {   /* arrow keys: ESC [ A/B/C/D */
                c = buf[i + 2];
                i += 2;
                if (c == 'A') in |= UP; else if (c == 'B') in |= DOWN; else if (c == 'C') in |= RIGHT; else if (c == 'D') in |= LEFT;
            } else if (c == 'w' || c == 'W') in |= UP;
            else if (c == 's' || c == 'S') in |= DOWN;
            else if (c == 'a' || c == 'A') in |= LEFT;
            else if (c == 'd' || c == 'D') in |= RIGHT;
            else if (c == 'q' || c == 'Q') *quit = 1;
        }
    }
    return in;
}

/* Events from the kit: remember them for the status line. */
typedef struct { int desync, waiting, gone; uint32_t desync_frame; } ui_state;

static void on_event(void* user, const psnr_lockstep_event* ev)
{
    ui_state* ui = (ui_state*)user;
    switch (ev->type) {
    case PSNR_LS_EVENT_WAITING: ui->waiting = 1; break;
    case PSNR_LS_EVENT_RESUMED: ui->waiting = 0; break;
    case PSNR_LS_EVENT_DESYNC: ui->desync = 1; ui->desync_frame = ev->frame; break;
    case PSNR_LS_EVENT_PEER_TIMEOUT:
    case PSNR_LS_EVENT_PEER_LEFT: ui->gone = ev->type; break;
    default: break;
    }
}

static void draw(const game* g, const psnr_lockstep* ls, int host, int tty)
{
    char screen[(W + 3) * H + 512];
    char* o = screen;
    psnr_lockstep_status_t st;
    int x, y;
    psnr_lockstep_status(ls, &st);
    if (!tty && st.frame % 20 != 0) return;
    if (tty) o += sprintf(o, "\x1b[H\x1b[2J");
    for (y = 0; y < H && tty; y++) {
        for (x = 0; x < W; x++) {
            char c = '.';
            if (g->x[1] == x && g->y[1] == y) c = '2';
            if (g->x[0] == x && g->y[0] == y) c = (g->x[1] == x && g->y[1] == y) ? '*' : '1';
            *o++ = c;
        }
        *o++ = '\r';
        *o++ = '\n';
    }
    o += sprintf(o, "you are player %d | frame %u | delay %d | ping %d ms | %s | %s",
                 host ? 1 : 2, (unsigned)st.frame, st.delay, st.rtt_ms,
                 st.path == PSNR_PAIR_PATH_RELAY ? "relay" : "direct",
                 st.desync_frame ? "DESYNC" : "in sync");
    if (st.desync_frame) o += sprintf(o, " (first at frame %u)", (unsigned)st.desync_frame);
    if (st.waiting_ms > 0) o += sprintf(o, " | waiting %d ms", st.waiting_ms);
    if (!tty) o += sprintf(o, " | p1 %d,%d p2 %d,%d", g->x[0], g->y[0], g->x[1], g->y[1]);
    if (tty) o += sprintf(o, "\r\n(arrows or WASD move, q quits)\r\n");
    else *o++ = '\n';
    fwrite(screen, 1, (size_t)(o - screen), stdout);
    fflush(stdout);
}

static uint64_t ms_now(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000u + (uint64_t)ts.tv_nsec / 1000000u;
}

int main(int argc, char** argv)
{
    psnr_pair_config pc;
    psnr_pair* pair;
    psnr_lockstep_config lc;
    psnr_lockstep_callbacks cb;
    psnr_lockstep* ls;
    ui_state ui;
    game g;
    int state, shown_room = 0, quit = 0, tty = isatty(0), host, r;
    char text[PSNR_PAIR_ROOM_TEXT_MAX];
    uint64_t next;

    if (argc < 2 || (strcmp(argv[1], "host") != 0 && !(strcmp(argv[1], "join") == 0 && argc == 3))) {
        fprintf(stderr, "usage: %s host | %s join CODE   (PSNR_SERVER=host:port)\n", argv[0], argv[0]);
        return 2;
    }
    if (psnr_pair_config_from_env(&pc) != 1) {
        fprintf(stderr, "set PSNR_SERVER to the server, host[:port]\n");
        return 2;
    }
    pc.role = strcmp(argv[1], "join") == 0 ? PSNR_PAIR_GUEST : PSNR_PAIR_HOST;
    if (pc.role == PSNR_PAIR_GUEST && psnr_pair_parse_room(argv[2], &pc.room, pc.code) == PSNR_PAIR_ROOM_INVALID) {
        fprintf(stderr, "CODE is the 8-character code the host shows\n");
        return 2;
    }
    snprintf(pc.name, sizeof(pc.name), "ls%d", (int)getpid() % 100000);
    memset(pc.compat_key, 0, sizeof(pc.compat_key));
    memcpy(pc.compat_key, "lockstep_demo 1", 15);   /* both sides must put the same 32 bytes: the game's build and settings */

    pair = psnr_pair_start(&pc);
    if (!pair) { fprintf(stderr, "out of memory\n"); return 1; }
    while ((state = psnr_pair_step(pair, 100)) != PSNR_PAIR_READY && state != PSNR_PAIR_FAILED) {
        if (!shown_room && psnr_pair_is_host(pair) && psnr_pair_room_text(pair, text, sizeof(text))) {
            printf("room code %s - run: lockstep_demo join %s\n", text, text);
            fflush(stdout);
            shown_room = 1;
        }
    }
    if (state == PSNR_PAIR_FAILED) {
        fprintf(stderr, "pair failed: %s\n", psnr_pair_error_text(psnr_pair_error(pair)));
        psnr_pair_close(pair);
        return 1;
    }

    /* One input byte per frame; the delay is chosen from the round trip; a state hash every 30 frames. */
    memset(&ui, 0, sizeof(ui));
    psnr_lockstep_config_init(&lc);
    lc.input_size = 1;
    memset(&cb, 0, sizeof(cb));
    cb.user = &ui;
    cb.on_event = on_event;
    ls = psnr_lockstep_start(pair, &lc, &cb);
    if (!ls) { fprintf(stderr, "lockstep did not start\n"); psnr_pair_close(pair); return 1; }
    host = psnr_pair_is_host(pair);
    game_init(&g);
    if (tty) raw_mode();

    next = ms_now();
    while (!quit) {
        uint8_t mine, p1, p2;
        uint32_t frame = psnr_lockstep_frame(ls);

        if (tty) mine = read_keys(&quit);
        else mine = (uint8_t)(1u << ((frame / 5) % 4));   /* no keyboard: the dot walks in a square */
        if (quit || (!tty && frame >= MAX_UNATTENDED)) break;

        if (psnr_lockstep_add_local_input(ls, &mine) != PSNR_LS_OK) break;
        while ((r = psnr_lockstep_frame_inputs(ls, &p1, &p2, 50)) == PSNR_LS_WAITING) {
            draw(&g, ls, host, tty);   /* shows how long the frame has waited */
            if (tty) { int q = 0; read_keys(&q); if (q) quit = 1; }
            if (quit) break;
        }
        if (quit || r != PSNR_LS_OK) break;
        game_step(&g, p1, p2);
        psnr_lockstep_end_frame(ls, psnr_lockstep_wants_hash(ls) ? game_hash(&g) : 0);
        draw(&g, ls, host, tty);

        /* Pace the frames, and keep the connection serviced while waiting for the next one. */
        next += 1000 / FPS;
        for (;;) {
            uint64_t now = ms_now();
            if (now >= next) { if (now > next + 500) next = now; break; }
            if (psnr_lockstep_service(ls, (int)(next - now)) != PSNR_LS_OK) break;
        }
    }
    restore_tty();
    if (ui.gone) printf("\nthe other player %s\n", ui.gone == PSNR_LS_EVENT_PEER_TIMEOUT ? "stopped answering" : "left");
    printf("\nplayed %u frames%s\n", (unsigned)psnr_lockstep_frame(ls), ui.desync ? ", the two copies DESYNCED" : "");
    psnr_lockstep_close(ls);
    psnr_pair_close(pair);
    return 0;
}
