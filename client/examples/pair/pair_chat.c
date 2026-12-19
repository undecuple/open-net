/* pair_chat.c - the pair kit (docs/pair-kit.md): one program, run twice. Lines typed on one side print on the other, with
 * the path they took (direct or relay) and the round trip to the other player.
 * POSIX only (it polls stdin); the kit itself also builds on Windows.
 *
 * Build: cc -std=c11 -Wall -Wextra -pedantic -D_POSIX_C_SOURCE=200112L -I../.. pair_chat.c ../../psnr.c ../../psnr_peer.c ../../psnr_pair.c -o pair_chat
 *        (run from client/examples/pair)
 * Run:   PSNR_SERVER=127.0.0.1:36100 ./pair_chat host            prints an 8-character invite code (the room is invite-only)
 *        PSNR_SERVER=127.0.0.1:36100 ./pair_chat join CODE       on the other machine (or terminal)
 * The server must run with -relay for the relay fallback. Force a path with PSNR_PAIR_RELAY=only or direct. */
#include "psnr_pair.h"

#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static const char* path_name(const psnr_pair* p)
{
    return psnr_pair_path(p) == PSNR_PAIR_PATH_RELAY ? "relay" : "direct";
}

int main(int argc, char** argv)
{
    psnr_pair_config cfg;
    psnr_pair* p;
    int state, shown_room = 0;
    char text[PSNR_PAIR_ROOM_TEXT_MAX];

    if (argc < 2 || (strcmp(argv[1], "host") != 0 && !(strcmp(argv[1], "join") == 0 && argc == 3))) {
        fprintf(stderr, "usage: %s host | %s join CODE   (PSNR_SERVER=host:port)\n", argv[0], argv[0]);
        return 2;
    }
    if (psnr_pair_config_from_env(&cfg) != 1) {
        fprintf(stderr, "set PSNR_SERVER to the server, host[:port]\n");
        return 2;
    }
    cfg.role = strcmp(argv[1], "join") == 0 ? PSNR_PAIR_GUEST : PSNR_PAIR_HOST;
    /* CODE is the host's 8-character invite code; a room number (a public room) works too. */
    if (cfg.role == PSNR_PAIR_GUEST && psnr_pair_parse_room(argv[2], &cfg.room, cfg.code) == PSNR_PAIR_ROOM_INVALID) {
        fprintf(stderr, "CODE is the 8-character code the host shows\n");
        return 2;
    }
    /* The server wants a unique name per player. */
    snprintf(cfg.name, sizeof(cfg.name), "chat%d", (int)getpid() % 100000);
    /* The compat key: both sides must put the same 32 bytes. A real game uses its build hash and its settings. */
    memset(cfg.compat_key, 0, sizeof(cfg.compat_key));
    memcpy(cfg.compat_key, "pair_chat 1", 11);

    p = psnr_pair_start(&cfg);
    if (!p) { fprintf(stderr, "out of memory\n"); return 1; }

    /* Step until the pair is ready; show the code as soon as the room exists. */
    while ((state = psnr_pair_step(p, 100)) != PSNR_PAIR_READY && state != PSNR_PAIR_FAILED) {
        if (!shown_room && psnr_pair_is_host(p) && psnr_pair_room_text(p, text, sizeof(text))) {
            /* The code once the room is set up: it is the game's to show, the kit never prints it. */
            printf("room code %s - run: pair_chat join %s\n", text, text);
            fflush(stdout);
            shown_room = 1;
        }
    }
    if (state == PSNR_PAIR_FAILED) {
        fprintf(stderr, "pair failed: %s\n", psnr_pair_error_text(psnr_pair_error(p)));
        psnr_pair_close(p);
        return 1;
    }
    printf("connected to %s over the %s; type a line, Ctrl-D to quit\n", psnr_pair_peer_name(p), path_name(p));

    for (;;) {
        struct pollfd in = { 0, POLLIN, 0 };
        uint8_t buf[PSNR_PAIR_MAX_PAYLOAD];
        int n;

        if (poll(&in, 1, 0) > 0) {
            char line[1024];
            if (!fgets(line, sizeof(line), stdin)) break;   /* end of input */
            line[strcspn(line, "\n")] = 0;
            if (line[0] && psnr_pair_send(p, line, strlen(line)) < 0) { fprintf(stderr, "send failed\n"); break; }
        }
        n = psnr_pair_recv(p, buf, sizeof(buf) - 1, 50);   /* also services the connection: keep calling it */
        if (n < 0) {
            fprintf(stderr, "pair ended: %s\n", psnr_pair_error_text(psnr_pair_error(p)));
            break;
        }
        if (n > 0) {
            buf[n] = 0;
            printf("[%s, %d ms] %s: %s\n", path_name(p), psnr_pair_rtt_ms(p), psnr_pair_peer_name(p), (char*)buf);
            fflush(stdout);
        }
    }
    psnr_pair_close(p);
    return 0;
}
