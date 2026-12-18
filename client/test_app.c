/* Tests for psnr_app.c, the local trophy SDK: loading a grant file and the unlock/status calls against a fake app.
 * POSIX only (fork, mkfifo, symlink). Build and run: server/client_app_test.go, or by hand:
 *
 *   cc -std=gnu11 -Wall -Wextra -Werror -I. psnr_app.c test_app.c -o test_app && ./test_app
 *
 * Grant files: the one good file, then each way a file can be wrong (missing, not a regular file, a link, too big, a bad
 * header, port, token or line ending); the client must come back zeroed. Calls: a forked fake app accepts one connection,
 * checks the 48-byte request byte for byte (so a change to the request layout fails here), and answers with a scripted
 * frame; the client must accept exactly the frames the header allows, and report each status, each malformed frame, a
 * silent app, an app that never closes, and nothing listening.
 */
#include "psnr_app.h"
#include <arpa/inet.h>
#include <errno.h>
#include <netinet/in.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static int failures;
static int checks;

#define CHECK(cond, ...) do { \
    checks++; \
    if (!(cond)) { failures++; printf("FAIL %s:%d: ", __FILE__, __LINE__); printf(__VA_ARGS__); printf("\n"); } \
} while (0)

#define GRANT_HEADER "re-psn-app-grant-v1\nport="
#define TOKEN "00112233445566778899aabbccddeeff00112233445566778899AABBCCDDEEFF"

static char dir[256];

static const uint8_t cap[32] = {
    0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff,
    0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff,
};

static void write_file(const char* name, const void* data, size_t n, char* path, size_t pathlen)
{
    FILE* f;
    snprintf(path, pathlen, "%s/%s", dir, name);
    f = fopen(path, "wb");
    if (!f || (n && fwrite(data, 1, n, f) != n)) { perror("write_file"); exit(2); }
    fclose(f);
}

static int load_text(const char* text, psnr_app_client* c)
{
    char path[300];
    write_file("grant", text, strlen(text), path, sizeof(path));
    memset(c, 0x5a, sizeof(*c)); /* garbage: a failure must clear it */
    return psnr_app_load_grant(c, path);
}

static int is_zero(const psnr_app_client* c)
{
    const unsigned char* p = (const unsigned char*)c;
    size_t i;
    for (i = 0; i < sizeof(*c); i++) if (p[i]) return 0;
    return 1;
}

static void bad_grant(const char* what, const char* text, int want)
{
    psnr_app_client c;
    int rc = load_text(text, &c);
    CHECK(rc == want, "%s: got %d, want %d", what, rc, want);
    CHECK(is_zero(&c), "%s: client not zeroed", what);
}

static void test_grant_files(void)
{
    psnr_app_client c;
    char path[300], big[600], nul[128];
    unsigned i;
    int rc;

    rc = load_text(GRANT_HEADER "36100\ntoken=" TOKEN "\n", &c);
    CHECK(rc == PSNR_APP_OK, "good grant: got %d", rc);
    CHECK(c.port == 36100 && c.timeout_ms == 2000, "good grant: port %u timeout %d", c.port, c.timeout_ms);
    for (i = 0; i < 32; i++) {
        CHECK(c.capability[i] == cap[i], "capability[%u] = %02x, want %02x (lower and upper case hex)", i, c.capability[i], cap[i]);
    }
    rc = load_text(GRANT_HEADER "65535\ntoken=" TOKEN "\n", &c);
    CHECK(rc == PSNR_APP_OK && c.port == 65535, "port 65535: got %d port %u", rc, c.port);
    rc = load_text(GRANT_HEADER "1\ntoken=" TOKEN "\n", &c);
    CHECK(rc == PSNR_APP_OK && c.port == 1, "port 1: got %d port %u", rc, c.port);

    CHECK(psnr_app_load_grant(NULL, "x") == PSNR_APP_INVALID_ARGUMENT, "NULL client");
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, NULL) == PSNR_APP_INVALID_ARGUMENT, "NULL path");

    /* the file itself */
    snprintf(path, sizeof(path), "%s/missing", dir);
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, path) == PSNR_APP_UNAVAILABLE && is_zero(&c), "missing file");
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, dir) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "a directory");
    {
        char fifo[300], link[300], target[300];
        snprintf(fifo, sizeof(fifo), "%s/fifo", dir);
        if (mkfifo(fifo, 0600)) { perror("mkfifo"); exit(2); }
        memset(&c, 0x5a, sizeof(c));
        CHECK(psnr_app_load_grant(&c, fifo) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "a fifo");
        write_file("target", GRANT_HEADER "36100\ntoken=" TOKEN "\n", strlen(GRANT_HEADER "36100\ntoken=" TOKEN "\n"),
                   target, sizeof(target));
        snprintf(link, sizeof(link), "%s/link", dir);
        if (symlink(target, link)) { perror("symlink"); exit(2); }
        memset(&c, 0x5a, sizeof(c));
        CHECK(psnr_app_load_grant(&c, link) == PSNR_APP_UNAVAILABLE && is_zero(&c), "a symbolic link is not followed");
    }

    /* size: 512 bytes may be read, 513 never */
    memset(big, 'x', sizeof(big));
    memcpy(big, GRANT_HEADER, strlen(GRANT_HEADER));
    write_file("big513", big, 513, path, sizeof(path));
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, path) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "513 bytes");
    write_file("big512", big, 512, path, sizeof(path));
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, path) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "512 bytes of the wrong shape");
    write_file("empty", "", 0, path, sizeof(path));
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, path) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "an empty file");

    /* a NUL anywhere in the text */
    memcpy(nul, GRANT_HEADER "36100\ntoken=" TOKEN "\n", sizeof(GRANT_HEADER "36100\ntoken=" TOKEN "\n"));
    nul[30] = 0;
    write_file("nul", nul, strlen(GRANT_HEADER "36100\ntoken=" TOKEN "\n"), path, sizeof(path));
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, path) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "a NUL byte in the text");

    /* a NUL after a good text, which a string function would not see */
    memcpy(nul, GRANT_HEADER "36100\ntoken=" TOKEN "\n", sizeof(GRANT_HEADER "36100\ntoken=" TOKEN "\n")); /* ends with its NUL */
    write_file("nul", nul, sizeof(GRANT_HEADER "36100\ntoken=" TOKEN "\n"), path, sizeof(path));
    memset(&c, 0x5a, sizeof(c));
    CHECK(psnr_app_load_grant(&c, path) == PSNR_APP_INVALID_ARGUMENT && is_zero(&c), "a NUL byte after the text");

    /* the text */
    bad_grant("another header", "open-net-app-grant-v1\nport=36100\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("no header", "port=36100\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("port 0", GRANT_HEADER "0\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("port 65536", GRANT_HEADER "65536\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a huge port", GRANT_HEADER "99999999999999999999999\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a negative port", GRANT_HEADER "-1\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a spaced port", GRANT_HEADER " 36100\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a signed port", GRANT_HEADER "+36100\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a letter in the port", GRANT_HEADER "361x0\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("no port", GRANT_HEADER "\ntoken=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("no token line", GRANT_HEADER "36100\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a renamed token line", GRANT_HEADER "36100\nkey=" TOKEN "\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a token of 63 digits", GRANT_HEADER "36100\ntoken=" "00112233445566778899aabbccddeeff00112233445566778899AABBCCDDEEF" "\n",
              PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a token of 65 digits", GRANT_HEADER "36100\ntoken=" TOKEN "0\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a non-hex token", GRANT_HEADER "36100\ntoken=" "g0112233445566778899aabbccddeeff00112233445566778899AABBCCDDEEFF" "\n",
              PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a last byte that is not a newline", GRANT_HEADER "36100\ntoken=" TOKEN "X", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a carriage return for the last newline", GRANT_HEADER "36100\ntoken=" TOKEN "\r", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("no final newline", GRANT_HEADER "36100\ntoken=" TOKEN, PSNR_APP_INVALID_ARGUMENT);
    bad_grant("text after the token", GRANT_HEADER "36100\ntoken=" TOKEN "\nmore\n", PSNR_APP_INVALID_ARGUMENT);
    bad_grant("a CRLF line ending", GRANT_HEADER "36100\r\ntoken=" TOKEN "\r\n", PSNR_APP_INVALID_ARGUMENT);
}

/* ---- the fake app ---- */

enum { STAY_OPEN = 1 << 0, HOLD_SILENT = 1 << 1 };

struct script {
    const char* name;
    uint8_t operation;   /* what the request must say: 1 unlock, 2 status */
    uint32_t id;
    const uint8_t* reply;
    size_t reply_len;
    int flags;           /* STAY_OPEN: do not close after the reply; HOLD_SILENT: send nothing, keep the connection */
    int want;            /* the client's return value */
    int unlocked;        /* with PSNR_APP_OK: the state it must report */
    uint64_t unlocked_at;
    int timeout_ms;
    int max_ms;          /* the call must return within this */
};

static int read_all(int fd, uint8_t* buf, size_t n)
{
    size_t done = 0;
    while (done < n) {
        ssize_t k = read(fd, buf + done, n - done);
        if (k > 0) done += (size_t)k;
        else if (k == 0) return (int)done;
        else if (errno != EINTR) return -1;
    }
    return (int)done;
}

/* Runs in the child. Exit status 0: the request was exactly right and the script ran. */
static void fake_app(int listener, const struct script* s)
{
    uint8_t req[64], want[48] = {'R', 'P', 'T', '1'};
    int fd, n, i;
    fd = accept(listener, NULL, NULL);
    if (fd < 0) _exit(10);
    /* the client shuts down its sending side after the request, so reading to EOF shows the request is exactly 48 bytes */
    n = read_all(fd, req, sizeof(req));
    want[4] = s->operation;
    want[11] = 36;
    memcpy(want + 12, cap, 32);
    for (i = 0; i < 4; i++) want[44 + i] = (uint8_t)(s->id >> (24 - 8 * i));
    if (n != 48 || memcmp(req, want, 48)) _exit(11);
    if (s->flags & HOLD_SILENT) { sleep(2); _exit(0); }
    if (s->reply_len && write(fd, s->reply, s->reply_len) != (ssize_t)s->reply_len) _exit(12);
    if (s->flags & STAY_OPEN) { sleep(2); _exit(0); }
    close(fd);
    _exit(0);
}

static uint64_t now_ms(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000 + (uint64_t)ts.tv_nsec / 1000000;
}

static int listen_local(uint16_t* port)
{
    struct sockaddr_in a;
    socklen_t len = sizeof(a);
    int one = 1, fd = socket(AF_INET, SOCK_STREAM, 0);
    memset(&a, 0, sizeof(a));
    a.sin_family = AF_INET;
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (fd < 0 || setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &one, sizeof(one)) ||
        bind(fd, (struct sockaddr*)&a, sizeof(a)) || listen(fd, 1) || getsockname(fd, (struct sockaddr*)&a, &len)) {
        perror("listen_local");
        exit(2);
    }
    *port = ntohs(a.sin_port);
    return fd;
}

static void run(const struct script* s)
{
    uint16_t port;
    int listener = listen_local(&port), status = 0, rc;
    pid_t pid;
    psnr_app_client c;
    psnr_app_trophy t;
    uint64_t t0, took;

    memset(&c, 0, sizeof(c));
    c.port = port;
    memcpy(c.capability, cap, 32);
    c.timeout_ms = s->timeout_ms ? s->timeout_ms : 2000;
    pid = fork();
    if (pid < 0) { perror("fork"); exit(2); }
    if (pid == 0) fake_app(listener, s);
    close(listener);
    memset(&t, 0x5a, sizeof(t));
    t0 = now_ms();
    rc = s->operation == 1 ? psnr_app_unlock(&c, s->id, &t) : psnr_app_status(&c, s->id, &t);
    took = now_ms() - t0;
    if (s->flags & (STAY_OPEN | HOLD_SILENT)) kill(pid, SIGKILL); /* a held connection must not make the test wait */
    waitpid(pid, &status, 0);
    if (WIFEXITED(status)) CHECK(WEXITSTATUS(status) == 0, "%s: the fake app saw a wrong request (exit %d)", s->name, WEXITSTATUS(status));
    CHECK(rc == s->want, "%s: got %d, want %d", s->name, rc, s->want);
    if (rc == PSNR_APP_OK) {
        CHECK(t.unlocked == s->unlocked && t.unlocked_at == s->unlocked_at, "%s: state %d at %llu, want %d at %llu", s->name, t.unlocked,
              (unsigned long long)t.unlocked_at, s->unlocked, (unsigned long long)s->unlocked_at);
    } else {
        CHECK(t.unlocked == 0 && t.unlocked_at == 0, "%s: result not cleared after an error", s->name);
    }
    if (s->max_ms) CHECK(took < (uint64_t)s->max_ms, "%s: took %llu ms, want under %d", s->name, (unsigned long long)took, s->max_ms);
}

/* A reply frame: "RPR1", status, six zero bytes, the length byte, then (when ok) state and a big-endian time. */
#define OK_HEAD 'R', 'P', 'R', '1', 0, 0, 0, 0, 0, 0, 0, 9
#define T1234 0x00, 0x00, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab
static const uint8_t r_unlocked[] = {OK_HEAD, 1, T1234};
static const uint8_t r_locked[] = {OK_HEAD, 0, 0, 0, 0, 0, 0, 0, 0, 0};
static const uint8_t r_state2[] = {OK_HEAD, 2, T1234};
static const uint8_t r_locked_time[] = {OK_HEAD, 0, T1234};
static const uint8_t r_unlocked_no_time[] = {OK_HEAD, 1, 0, 0, 0, 0, 0, 0, 0, 0};
static const uint8_t r_extra[] = {OK_HEAD, 1, T1234, 0};
static const uint8_t r_cut_head[] = {'R', 'P', 'R', '1', 0, 0};
static const uint8_t r_cut_value[] = {OK_HEAD, 1, 0, 0, 0};
static const uint8_t r_magic[] = {'R', 'P', 'R', '2', 0, 0, 0, 0, 0, 0, 0, 9, 1, T1234};
static const uint8_t r_status7[] = {'R', 'P', 'R', '1', 7, 0, 0, 0, 0, 0, 0, 0};
static const uint8_t r_err_len9[] = {'R', 'P', 'R', '1', 1, 0, 0, 0, 0, 0, 0, 9, 1, T1234};
static const uint8_t r_ok_len0[] = {'R', 'P', 'R', '1', 0, 0, 0, 0, 0, 0, 0, 0};
static const uint8_t r_err[6][12] = {
    {'R', 'P', 'R', '1', 1, 0, 0, 0, 0, 0, 0, 0}, {'R', 'P', 'R', '1', 2, 0, 0, 0, 0, 0, 0, 0},
    {'R', 'P', 'R', '1', 3, 0, 0, 0, 0, 0, 0, 0}, {'R', 'P', 'R', '1', 4, 0, 0, 0, 0, 0, 0, 0},
    {'R', 'P', 'R', '1', 5, 0, 0, 0, 0, 0, 0, 0}, {'R', 'P', 'R', '1', 6, 0, 0, 0, 0, 0, 0, 0},
};

#define SCRIPT(name, op, id, reply, flags, want, unlocked, at) \
    { name, op, id, reply, sizeof(reply), flags, want, unlocked, at, 0, 0 }

static void test_calls(void)
{
    static const struct script scripts[] = {
        SCRIPT("unlock", 1, 0x01020304u, r_unlocked, 0, PSNR_APP_OK, 1, 0x0123456789abULL),
        SCRIPT("status of an unlocked trophy", 2, 7, r_unlocked, 0, PSNR_APP_OK, 1, 0x0123456789abULL),
        SCRIPT("status of a locked trophy", 2, 0xffffffffu, r_locked, 0, PSNR_APP_OK, 0, 0),
        SCRIPT("trophy id 0", 2, 0, r_locked, 0, PSNR_APP_OK, 0, 0),
        SCRIPT("status 1 (unauthorized)", 1, 5, r_err[0], 0, PSNR_APP_UNAUTHORIZED, 0, 0),
        SCRIPT("status 2 (unknown trophy)", 1, 5, r_err[1], 0, PSNR_APP_UNKNOWN_TROPHY, 0, 0),
        SCRIPT("status 3 (busy)", 2, 5, r_err[2], 0, PSNR_APP_BUSY, 0, 0),
        SCRIPT("status 4 (malformed)", 2, 5, r_err[3], 0, PSNR_APP_MALFORMED, 0, 0),
        SCRIPT("status 5 (storage error)", 2, 5, r_err[4], 0, PSNR_APP_STORAGE_ERROR, 0, 0),
        SCRIPT("status 6 (rate limited)", 2, 5, r_err[5], 0, PSNR_APP_RATE_LIMITED, 0, 0),
        SCRIPT("status 7 is not one of ours", 2, 5, r_status7, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("another magic", 2, 5, r_magic, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("an error that carries a value", 2, 5, r_err_len9, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("success with no value", 2, 5, r_ok_len0, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("state 2", 2, 5, r_state2, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("locked with a time", 2, 5, r_locked_time, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("unlocked without a time", 2, 5, r_unlocked_no_time, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("an unlock that answers locked", 1, 5, r_locked, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("a byte after the value", 2, 5, r_extra, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("a reply cut in its head", 2, 5, r_cut_head, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        SCRIPT("a reply cut in its value", 2, 5, r_cut_value, 0, PSNR_APP_INVALID_RESPONSE, 0, 0),
        { "a closed connection with no reply", 2, 5, NULL, 0, 0, PSNR_APP_INVALID_RESPONSE, 0, 0, 0, 0 },
        { "an app that never answers", 2, 5, NULL, 0, HOLD_SILENT, PSNR_APP_TIMEOUT, 0, 0, 150, 1500 },
        { "an app that never closes", 2, 5, r_locked, sizeof(r_locked), STAY_OPEN, PSNR_APP_TIMEOUT, 0, 0, 150, 1500 },
    };
    size_t i;
    for (i = 0; i < sizeof(scripts) / sizeof(scripts[0]); i++) run(&scripts[i]);

    /* each of the six bytes that must be zero */
    for (i = 0; i < 6; i++) {
        uint8_t bad[sizeof(r_unlocked)];
        struct script s = SCRIPT("a reserved byte", 2, 5, r_unlocked, 0, PSNR_APP_INVALID_RESPONSE, 0, 0);
        memcpy(bad, r_unlocked, sizeof(bad));
        bad[5 + i] = 1;
        s.reply = bad;
        run(&s);
    }
}

static void test_no_listener_and_arguments(void)
{
    uint16_t port;
    int listener = listen_local(&port);
    psnr_app_client c;
    psnr_app_trophy t;
    int rc;

    close(listener); /* nothing listens on that port now */
    memset(&c, 0, sizeof(c));
    c.port = port;
    c.timeout_ms = 1000;
    memset(&t, 0x5a, sizeof(t));
    rc = psnr_app_status(&c, 1, &t);
    CHECK(rc == PSNR_APP_UNAVAILABLE, "nothing listening: got %d", rc);
    CHECK(t.unlocked == 0 && t.unlocked_at == 0, "nothing listening: result not cleared");

    c.port = 36100;
    c.timeout_ms = 1000;
    memset(&t, 0x5a, sizeof(t));
    CHECK(psnr_app_status(NULL, 1, &t) == PSNR_APP_INVALID_ARGUMENT, "NULL client");
    CHECK(t.unlocked == 0 && t.unlocked_at == 0, "NULL client: result not cleared");
    CHECK(psnr_app_unlock(&c, 1, NULL) == PSNR_APP_INVALID_ARGUMENT, "NULL result");
    c.port = 0;
    CHECK(psnr_app_status(&c, 1, &t) == PSNR_APP_INVALID_ARGUMENT, "port 0");
    c.port = 36100;
    c.timeout_ms = 0;
    CHECK(psnr_app_status(&c, 1, &t) == PSNR_APP_INVALID_ARGUMENT, "timeout 0");
    c.timeout_ms = -5;
    CHECK(psnr_app_status(&c, 1, &t) == PSNR_APP_INVALID_ARGUMENT, "a negative timeout");
    c.timeout_ms = 60001;
    CHECK(psnr_app_status(&c, 1, &t) == PSNR_APP_INVALID_ARGUMENT, "timeout over 60000");
}

static void cleanup(void)
{
    static const char* const files[] = {"grant", "target", "link", "fifo", "big513", "big512", "empty", "nul"};
    char path[300];
    size_t i;
    for (i = 0; i < sizeof(files) / sizeof(files[0]); i++) {
        snprintf(path, sizeof(path), "%s/%s", dir, files[i]);
        unlink(path);
    }
    rmdir(dir);
}

int main(void)
{
    signal(SIGPIPE, SIG_IGN);
    {
        const char* tmp = getenv("TMPDIR");
        snprintf(dir, sizeof(dir), "%s/psnr_app_test_XXXXXX", tmp && *tmp ? tmp : "/tmp");
    }
    if (!mkdtemp(dir)) { perror("mkdtemp"); return 2; }
    test_grant_files();
    test_calls();
    test_no_listener_and_arguments();
    cleanup();
    if (failures) { printf("%d of %d checks failed\n", failures, checks); return 1; }
    printf("app sdk test passed (%d checks)\n", checks);
    return 0;
}
