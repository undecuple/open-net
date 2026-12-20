/* room_chat.c - the room kit (docs/room-kit.md): up to 4 terminals (8 at most) in one room. A line typed in one is broadcast to
 * every linked member; "/who" lists each member with its link (direct or relay) and round trip. Members joining, linking,
 * leaving and the owner changing are printed as they happen.
 * POSIX only (it polls stdin); the kit itself also builds on Windows.
 *
 * Build: cc -std=c11 -Wall -Wextra -pedantic -D_POSIX_C_SOURCE=200112L -I../.. room_chat.c ../../psnr.c ../../psnr_peer.c ../../psnr_room.c -o room_chat
 *        (run from client/examples/pair)
 * Run:   PSNR_SERVER=127.0.0.1:36100 ./room_chat host            prints an 8-character invite code (the room is invite-only)
 *        PSNR_SERVER=127.0.0.1:36100 ./room_chat join CODE       in each other terminal (or on other machines)
 * The server must run with -relay for the relay fallback. Force a path with PSNR_PAIR_RELAY=only or direct; PSNR_ROOM_MAX sets
 * the size the host asks for (default 4). */
#include "psnr_room.h"

#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static const char* link_name(int link)
{
    switch (link) {
    case PSNR_ROOM_LINK_CONNECTING:   return "connecting";
    case PSNR_ROOM_LINK_DIRECT:       return "direct";
    case PSNR_ROOM_LINK_RELAY:        return "relay";
    case PSNR_ROOM_LINK_INCOMPATIBLE: return "incompatible";
    default:                          return "gone";
    }
}

static void who(const psnr_room_kit* r)
{
    psnr_room_member m;
    int i;
    for (i = 0; psnr_room_member_info(r, i, &m); i++)
        printf("  %-16s %-12s %d ms%s\n", m.name, link_name(m.link), m.rtt_ms, m.is_owner ? "  (owner)" : "");
    if (i == 0) printf("  nobody else is here yet\n");
    fflush(stdout);
}

static void show_event(const psnr_room_event* ev)
{
    switch (ev->type) {
    case PSNR_ROOM_EV_MEMBER_JOINED:       printf("* %s joined\n", ev->name); break;
    case PSNR_ROOM_EV_MEMBER_LINKED:       printf("* %s linked (%s)\n", ev->name, link_name(ev->path)); break;
    case PSNR_ROOM_EV_MEMBER_INCOMPATIBLE: printf("* %s runs another build, ignored\n", ev->name); break;
    case PSNR_ROOM_EV_MEMBER_LEFT:         printf("* %s left\n", ev->name); break;
    case PSNR_ROOM_EV_OWNER_CHANGED:       printf("* the owner is now member %u\n", (unsigned)ev->member_id); break;
    case PSNR_ROOM_EV_ROOM_CLOSED:         printf("* out of the room: %s\n", psnr_room_error_text(ev->reason)); break;
    case PSNR_ROOM_EV_MEMBER_PATH:         printf("* %s now on %s\n", ev->name, link_name(ev->path)); break;
    default: break;
    }
    fflush(stdout);
}

int main(int argc, char** argv)
{
    psnr_room_config cfg;
    psnr_room_kit* r;
    int state, shown_room = 0;
    char text[PSNR_ROOMKIT_TEXT_MAX];
    psnr_room_event ev;

    if (argc < 2 || (strcmp(argv[1], "host") != 0 && !(strcmp(argv[1], "join") == 0 && argc == 3))) {
        fprintf(stderr, "usage: %s host | %s join CODE   (PSNR_SERVER=host:port)\n", argv[0], argv[0]);
        return 2;
    }
    if (psnr_room_config_from_env(&cfg) != 1) {
        fprintf(stderr, "set PSNR_SERVER to the server, host[:port] (and check PSNR_ROOM_MAX and PSNR_PAIR_RELAY)\n");
        return 2;
    }
    cfg.role = strcmp(argv[1], "join") == 0 ? PSNR_ROOM_JOIN : PSNR_ROOM_HOST;
    /* CODE is the host's 8-character invite code; a room number (a public room) works too. */
    if (cfg.role == PSNR_ROOM_JOIN && psnr_room_parse_text(argv[2], &cfg.room, cfg.code) == PSNR_ROOM_TEXT_INVALID) {
        fprintf(stderr, "CODE is the 8-character code the host shows\n");
        return 2;
    }
    /* The server wants a unique name per player. */
    snprintf(cfg.name, sizeof(cfg.name), "chat%d", (int)getpid() % 100000);
    /* The compat key: every member must put the same 32 bytes. A real game uses its build hash and its settings. */
    memset(cfg.compat_key, 0, sizeof(cfg.compat_key));
    memcpy(cfg.compat_key, "room_chat 1", 11);

    r = psnr_room_start(&cfg);
    if (!r) { fprintf(stderr, "out of memory\n"); return 1; }

    while ((state = psnr_room_step(r, 100)) == PSNR_ROOM_CONNECTING_SERVER) {}
    if (state == PSNR_ROOM_FAILED) {
        fprintf(stderr, "could not enter the room: %s\n", psnr_room_error_text(psnr_room_error(r)));
        psnr_room_close(r);
        return 1;
    }
    if (psnr_room_is_owner(r) && psnr_room_text(r, text, sizeof(text)) && !shown_room) {
        /* The code is the game's to show, the kit never prints it. */
        printf("room code %s - run: room_chat join %s\n", text, text);
        shown_room = 1;
    }
    printf("in the room as member %u; type a line to send it to everyone, /who to list, Ctrl-D to quit\n", (unsigned)psnr_room_my_id(r));
    fflush(stdout);

    for (;;) {
        struct pollfd in = { 0, POLLIN, 0 };
        uint8_t buf[PSNR_ROOMKIT_MAX_PAYLOAD];
        uint16_t from;
        int n;

        if (poll(&in, 1, 0) > 0) {
            char line[1024];
            if (!fgets(line, sizeof(line), stdin)) break;   /* end of input */
            line[strcspn(line, "\n")] = 0;
            if (strcmp(line, "/who") == 0) who(r);
            else if (line[0] && psnr_room_broadcast(r, line, strlen(line)) < 0) { fprintf(stderr, "send failed\n"); break; }
        }
        n = psnr_room_recv(r, &from, buf, sizeof(buf) - 1, 50);   /* also services the room: keep calling it */
        while (psnr_room_next_event(r, &ev)) show_event(&ev);
        if (n < 0) {
            fprintf(stderr, "room ended: %s\n", psnr_room_error_text(psnr_room_error(r)));
            break;
        }
        if (n > 0) {
            psnr_room_member m;
            buf[n] = 0;
            if (psnr_room_member_info_by_id(r, from, &m))
                printf("[%s, %d ms] %s: %s\n", link_name(m.link), m.rtt_ms, m.name, (char*)buf);
            fflush(stdout);
        }
    }
    psnr_room_close(r);
    return 0;
}
