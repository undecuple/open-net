/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * pathcut.c - a test-only LD_PRELOAD library that cuts the direct UDP path between players in a running process, on
 * command, so a harness can test the kits' direct-to-relay failover in a real game (a Godot process with the open-net
 * extension, or any program linked with the C client). It is never built into the C library or the extension.
 *
 * It wraps sendto and recvfrom (and __recvfrom_chk, which fortified builds call instead). The kits use only these two on
 * their UDP sockets; recvmsg, sendmsg, recv, send, read and write pass untouched. The rules are those of
 * client/test_path_shim.h, the C tests' --wrap shim:
 *   - Datagrams to or from PATHCUT_SERVER_PORT always pass: the server's probes and the relay.
 *   - Datagrams to or from any other port (another player) are cut by the mode: "none", "out" (what this process sends),
 *     "in" (what it receives) or "both". The mode is the content of the file PATHCUT_CONTROL, re-read at most every
 *     100 ms; a missing file means "none", and an empty or unknown content keeps the last mode.
 *   - A dropped send reports success, as a datagram lost on the way does. A dropped receive is swallowed and the call
 *     reads on: on a non-blocking socket (all the kits' sockets) an empty queue ends it with -1 and EAGAIN, as if
 *     nothing had arrived; a blocking call keeps waiting, as it would have.
 *   - Only UDP sockets (SOCK_DGRAM), IPv4 or IPv6; TCP is untouched.
 * At exit a process that went through the wrappers prints the dropped counts per direction to stderr.
 *
 * A library loaded with RTLD_DEEPBIND (Godot loads every GDExtension so) binds sendto and recvfrom to libc's directly,
 * past LD_PRELOAD. So this library also wraps dlopen and, after each library is opened, points that library's slots for
 * these three symbols at the wrappers (see patch_object): x86_64 and aarch64.
 *
 * Build (Linux, glibc):
 *   cc -shared -fPIC -O2 -Wall -Wextra -o libpathcut.so pathcut.c -ldl
 * Use:
 *   PATHCUT_SERVER_PORT=36100 PATHCUT_CONTROL=/tmp/cut LD_PRELOAD=$PWD/libpathcut.so godot ...
 *   echo both > /tmp/cut.new && mv /tmp/cut.new /tmp/cut     # rename, so the reader never sees a half-written file
 * See README.md beside this file.
 */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <elf.h>
#include <errno.h>
#include <fcntl.h>
#include <link.h>
#include <netinet/in.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <time.h>
#include <unistd.h>

#define MODE_OUT 1
#define MODE_IN 2
#define REREAD_MS 100

typedef ssize_t (*sendto_fn)(int, const void*, size_t, int, const struct sockaddr*, socklen_t);
typedef ssize_t (*recvfrom_fn)(int, void*, size_t, int, struct sockaddr*, socklen_t*);
typedef ssize_t (*recvfrom_chk_fn)(int, void*, size_t, size_t, int, struct sockaddr*, socklen_t*);

static sendto_fn real_sendto;
static recvfrom_fn real_recvfrom;
static recvfrom_chk_fn real_recvfrom_chk;

static int server_port = -1;          /* -1: none set, every peer port can be cut */
static char control[4096];            /* the control file's path, empty for none */
static int mode;                      /* MODE_OUT | MODE_IN, read and written atomically */
static uint64_t next_read;            /* monotonic ms of the next allowed read of the control file */
static unsigned long dropped_out, dropped_in;
static int used;                      /* the process went through a wrapper: print the counts at exit */

static uint64_t now_ms(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000u + (uint64_t)ts.tv_nsec / 1000000u;
}

static void resolve(void)
{
    if (!__atomic_load_n(&real_sendto, __ATOMIC_ACQUIRE))
        __atomic_store_n(&real_sendto, (sendto_fn)dlsym(RTLD_NEXT, "sendto"), __ATOMIC_RELEASE);
    if (!__atomic_load_n(&real_recvfrom, __ATOMIC_ACQUIRE))
        __atomic_store_n(&real_recvfrom, (recvfrom_fn)dlsym(RTLD_NEXT, "recvfrom"), __ATOMIC_RELEASE);
    if (!__atomic_load_n(&real_recvfrom_chk, __ATOMIC_ACQUIRE))
        __atomic_store_n(&real_recvfrom_chk, (recvfrom_chk_fn)dlsym(RTLD_NEXT, "__recvfrom_chk"), __ATOMIC_RELEASE);
}

/* Reads the control file into mode: no allocation, one open and read on a stack buffer. */
static void read_control(void)
{
    char buf[16];
    ssize_t n;
    int fd, m, i;
    if (!control[0]) return;
    fd = open(control, O_RDONLY | O_CLOEXEC);
    if (fd < 0) { __atomic_store_n(&mode, 0, __ATOMIC_RELEASE); return; }   /* no file: nothing cut */
    n = read(fd, buf, sizeof(buf) - 1);
    close(fd);
    if (n <= 0) return;                                                     /* empty: keep the last mode */
    buf[n] = 0;
    for (i = 0; i < n; i++)
        if (buf[i] == '\n' || buf[i] == '\r' || buf[i] == ' ' || buf[i] == '\t') { buf[i] = 0; break; }
    if (strcmp(buf, "none") == 0) m = 0;
    else if (strcmp(buf, "out") == 0) m = MODE_OUT;
    else if (strcmp(buf, "in") == 0) m = MODE_IN;
    else if (strcmp(buf, "both") == 0) m = MODE_OUT | MODE_IN;
    else return;                                                            /* unknown: keep the last mode */
    __atomic_store_n(&mode, m, __ATOMIC_RELEASE);
}

/* The current mode; one caller at a time re-reads the file, at most every REREAD_MS, the others use the last value. */
static int current_mode(void)
{
    uint64_t now = now_ms(), due = __atomic_load_n(&next_read, __ATOMIC_ACQUIRE);
    if (now >= due && __atomic_compare_exchange_n(&next_read, &due, now + REREAD_MS, 0, __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE))
        read_control();
    return __atomic_load_n(&mode, __ATOMIC_ACQUIRE);
}

/* The port of an IPv4 or IPv6 address, -1 for anything else (or too short to hold one). */
static int port_of(const struct sockaddr* sa, socklen_t len)
{
    if (!sa || len < (socklen_t)sizeof(sa_family_t)) return -1;
    if (sa->sa_family == AF_INET && len >= (socklen_t)sizeof(struct sockaddr_in))
        return ntohs(((const struct sockaddr_in*)(const void*)sa)->sin_port);
    if (sa->sa_family == AF_INET6 && len >= (socklen_t)sizeof(struct sockaddr_in6))
        return ntohs(((const struct sockaddr_in6*)(const void*)sa)->sin6_port);
    return -1;
}

static int is_udp(int s)
{
    int type = 0;
    socklen_t len = sizeof(type);
    return getsockopt(s, SOL_SOCKET, SO_TYPE, &type, &len) == 0 && type == SOCK_DGRAM;
}

/* 1 when a datagram to or from this address, in direction dir, is cut right now. The socket type is asked last, and
 * only for a datagram that would be cut, so a passing datagram costs no extra system call. */
static int cut(int s, const struct sockaddr* sa, socklen_t len, int dir)
{
    int port = port_of(sa, len);
    if (!__atomic_load_n(&used, __ATOMIC_RELAXED)) __atomic_store_n(&used, 1, __ATOMIC_RELAXED);
    if (port < 0 || port == server_port) return 0;
    if (!(current_mode() & dir)) return 0;
    return is_udp(s);
}

ssize_t sendto(int s, const void* buf, size_t n, int flags, const struct sockaddr* to, socklen_t tolen)
{
    resolve();
    if (cut(s, to, tolen, MODE_OUT)) {
        __atomic_add_fetch(&dropped_out, 1, __ATOMIC_RELAXED);
        return (ssize_t)n;   /* lost on the way */
    }
    return real_sendto(s, buf, n, flags, to, tolen);
}

ssize_t recvfrom(int s, void* buf, size_t cap, int flags, struct sockaddr* from, socklen_t* fromlen)
{
    resolve();
    for (;;) {
        struct sockaddr_storage ss;   /* the sender, even when the caller does not ask for it */
        socklen_t len = sizeof(ss);
        ssize_t r = real_recvfrom(s, buf, cap, flags, (struct sockaddr*)&ss, &len);
        if (r < 0 || !cut(s, (struct sockaddr*)&ss, len, MODE_IN)) {
            if (r >= 0 && from && fromlen) {   /* as the kernel does: copy what fits, report the full length */
                memcpy(from, &ss, len < *fromlen ? len : *fromlen);
                *fromlen = len;
            }
            return r;
        }
        __atomic_add_fetch(&dropped_in, 1, __ATOMIC_RELAXED);
        if (flags & MSG_PEEK) {   /* a peeked datagram is still queued: take it off, or the next read sees it again */
            char one;
            real_recvfrom(s, &one, 1, (flags & ~MSG_PEEK) | MSG_DONTWAIT, NULL, NULL);
        }
        /* read on: on a non-blocking socket an empty queue ends this with -1 and EAGAIN */
    }
}

/* A fortified build (_FORTIFY_SOURCE) calls this in place of recvfrom; glibc's own copy would bypass the wrapper. */
ssize_t __recvfrom_chk(int s, void* buf, size_t cap, size_t buflen, int flags, struct sockaddr* from, socklen_t* fromlen)
{
    resolve();
    if (cap > buflen && real_recvfrom_chk) return real_recvfrom_chk(s, buf, cap, buflen, flags, from, fromlen);   /* aborts */
    return recvfrom(s, buf, cap, flags, from, fromlen);
}

/*
 * Libraries loaded with RTLD_DEEPBIND look symbols up in their own dependencies first, so their sendto and recvfrom bind
 * to libc's and never reach the wrappers above, LD_PRELOAD or not. Godot loads every GDExtension that way. So after each
 * dlopen of a path, and once at start, every loaded object's relocation slots (JUMP_SLOT and GLOB_DAT) for these symbols
 * that still hold libc's function are pointed at the wrappers: the same effect LD_PRELOAD has on a normal library, and no
 * other symbol changes. x86_64 and aarch64 (64-bit RELA) only; elsewhere such a library is not cut.
 */
#if defined(__x86_64__)
#define SLOT_JUMP R_X86_64_JUMP_SLOT
#define SLOT_DATA R_X86_64_GLOB_DAT
#elif defined(__aarch64__)
#define SLOT_JUMP R_AARCH64_JUMP_SLOT
#define SLOT_DATA R_AARCH64_GLOB_DAT
#endif

#ifdef SLOT_JUMP
static uintptr_t self_base;   /* this library's load address: its own slots are left alone */

static void point_slot(void** slot, void* fn, uintptr_t relro_lo, uintptr_t relro_hi)
{
    long page = sysconf(_SC_PAGESIZE);
    uintptr_t at = (uintptr_t)slot & ~(uintptr_t)(page - 1);
    int ro = (uintptr_t)slot >= relro_lo && (uintptr_t)slot < relro_hi;   /* RELRO: read-only once relocated */
    if (ro && mprotect((void*)at, (size_t)page, PROT_READ | PROT_WRITE) != 0) return;
    __atomic_store_n(slot, fn, __ATOMIC_RELEASE);
    if (ro) mprotect((void*)at, (size_t)page, PROT_READ);
}

static int patch_object(struct dl_phdr_info* info, size_t size, void* data)
{
    const ElfW(Dyn)* d = NULL;
    const ElfW(Sym)* symtab = NULL;
    const char* strtab = NULL;
    const ElfW(Rela)* tables[2] = { NULL, NULL };
    size_t sizes[2] = { 0, 0 };
    uintptr_t base = info->dlpi_addr, relro_lo = 0, relro_hi = 0;
    int i, t, rela = 1, hooked = 0;
    (void)size; (void)data;
    if (base == self_base) return 0;
    for (i = 0; i < info->dlpi_phnum; i++) {
        const ElfW(Phdr)* ph = &info->dlpi_phdr[i];
        if (ph->p_type == PT_DYNAMIC) d = (const ElfW(Dyn)*)(base + ph->p_vaddr);
        if (ph->p_type == PT_GNU_RELRO) { relro_lo = base + ph->p_vaddr; relro_hi = relro_lo + ph->p_memsz; }
    }
    if (!d) return 0;
    for (; d->d_tag != DT_NULL; d++) {
        /* ld.so has already made these absolute on most targets; a value below the base is still an offset */
        uintptr_t p = (uintptr_t)d->d_un.d_ptr;
        if (p && p < base) p += base;
        switch (d->d_tag) {
        case DT_SYMTAB:   symtab = (const ElfW(Sym)*)p; break;
        case DT_STRTAB:   strtab = (const char*)p; break;
        case DT_JMPREL:   tables[0] = (const ElfW(Rela)*)p; break;
        case DT_PLTRELSZ: sizes[0] = (size_t)d->d_un.d_val; break;
        case DT_RELA:     tables[1] = (const ElfW(Rela)*)p; break;
        case DT_RELASZ:   sizes[1] = (size_t)d->d_un.d_val; break;
        case DT_PLTREL:   rela = d->d_un.d_val == DT_RELA; break;
        default: break;
        }
    }
    if (!symtab || !strtab || !rela) return 0;
    for (t = 0; t < 2; t++) {
        size_t k, n = tables[t] ? sizes[t] / sizeof(ElfW(Rela)) : 0;
        for (k = 0; k < n; k++) {
            const ElfW(Rela)* r = &tables[t][k];
            unsigned long type = ELF64_R_TYPE(r->r_info);
            const char* name;
            void** slot;
            void* fn;
            void* real;
            if ((type != SLOT_JUMP && type != SLOT_DATA) || ELF64_R_SYM(r->r_info) == 0) continue;
            name = strtab + symtab[ELF64_R_SYM(r->r_info)].st_name;
            if (strcmp(name, "sendto") == 0) { fn = (void*)sendto; real = (void*)real_sendto; }
            else if (strcmp(name, "recvfrom") == 0) { fn = (void*)recvfrom; real = (void*)real_recvfrom; }
            else if (strcmp(name, "__recvfrom_chk") == 0) { fn = (void*)__recvfrom_chk; real = (void*)real_recvfrom_chk; }
            else continue;
            slot = (void**)(base + r->r_offset);
            if (!real || *slot != real) continue;   /* already ours, or bound to someone else's on purpose */
            point_slot(slot, fn, relro_lo, relro_hi);
            hooked++;
        }
    }
    if (hooked) {
        const char* slash = info->dlpi_name ? strrchr(info->dlpi_name, '/') : NULL;
        fprintf(stderr, "pathcut: %d slot(s) in %s now go through the wrappers\n", hooked,
                slash ? slash + 1 : (info->dlpi_name && *info->dlpi_name ? info->dlpi_name : "the program"));
    }
    return 0;
}

static void patch_all(void)
{
    resolve();
    dl_iterate_phdr(patch_object, NULL);
}

typedef void* (*dlopen_fn)(const char*, int);
static dlopen_fn real_dlopen;

void* dlopen(const char* file, int mode)
{
    void* h;
    if (!__atomic_load_n(&real_dlopen, __ATOMIC_ACQUIRE))
        __atomic_store_n(&real_dlopen, (dlopen_fn)dlsym(RTLD_NEXT, "dlopen"), __ATOMIC_RELEASE);
    /* A bare name is searched in the caller's run path, and the caller glibc sees is the code that called it: pass it
     * straight on as a tail call so that stays the program's. A path with a slash does not depend on the caller. */
    if (!file || !strchr(file, '/'))
#if defined(__has_attribute)
#if __has_attribute(musttail)
        __attribute__((musttail))
#endif
#endif
        return real_dlopen(file, mode);
    h = real_dlopen(file, mode);
    if (h) patch_all();
    return h;
}
#else
static void patch_all(void) {}
#endif

static void report(void)
{
    if (!__atomic_load_n(&used, __ATOMIC_RELAXED)) return;
    fprintf(stderr, "pathcut: dropped out=%lu in=%lu\n", __atomic_load_n(&dropped_out, __ATOMIC_RELAXED),
            __atomic_load_n(&dropped_in, __ATOMIC_RELAXED));
}

__attribute__((constructor)) static void init(void)
{
    const char* port = getenv("PATHCUT_SERVER_PORT");
    const char* path = getenv("PATHCUT_CONTROL");
#ifdef SLOT_JUMP
    Dl_info self;
    if (dladdr((void*)read_control, &self)) self_base = (uintptr_t)self.dli_fbase;
#endif
    resolve();
    if (port && *port) {
        const char* p = port;
        long v = 0;
        while (*p >= '0' && *p <= '9' && v <= 65535) v = v * 10 + (*p++ - '0');   /* by hand: no newer strtol symbol */
        if (*p || v < 1 || v > 65535) fprintf(stderr, "pathcut: PATHCUT_SERVER_PORT %s is not a port; none is exempt\n", port);
        else server_port = (int)v;
    } else {
        fprintf(stderr, "pathcut: PATHCUT_SERVER_PORT is not set; the server's datagrams can be cut too\n");
    }
    if (path && strlen(path) < sizeof(control)) strcpy(control, path);
    else fprintf(stderr, "pathcut: PATHCUT_CONTROL is not set (or too long); nothing is cut\n");
    read_control();
    __atomic_store_n(&next_read, now_ms() + REREAD_MS, __ATOMIC_RELEASE);
    atexit(report);
    patch_all();   /* objects loaded before this one, such as a DEEPBIND library opened by a constructor */
}
