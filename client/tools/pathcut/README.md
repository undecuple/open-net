# pathcut: cut the direct path of a running game (test-only)

`libpathcut.so` is an `LD_PRELOAD` library for tests. In a running process it drops the UDP datagrams between this player
and the other players on command, and lets the server's datagrams through. Use it to test what a game does when the
direct path between players breaks: the room and pair kits move the link to the relay, and back once direct works again.
It works with a Godot game using the [open-net extension](../../godot/README.md) and with any program linked with the C
client. It follows the same rules as `client/test_path_shim.h`, the drop shim the C tests link in with `--wrap`.

It is a test tool only. Nothing builds it into the C library or the extension, and a game never ships it.

## Build

Linux with glibc, from this folder:

```sh
make                          # ./libpathcut.so
make LIB=/tmp/libpathcut.so   # somewhere else
```

That is the same as `cc -shared -fPIC -O2 -Wall -Wextra -o libpathcut.so pathcut.c -ldl`.

## Use

```sh
echo none > /tmp/cut
PATHCUT_SERVER_PORT=36100 PATHCUT_CONTROL=/tmp/cut LD_PRELOAD=$PWD/libpathcut.so godot --path mygame
# later, from the harness:
echo both > /tmp/cut.new && mv /tmp/cut.new /tmp/cut
```

| Variable | Meaning |
|---|---|
| `PATHCUT_SERVER_PORT` | The open-net server's UDP port (the game's server port, 36100 by default). Datagrams to or from this port always pass: the server's probes and the relay. Without it every port can be cut, the server's too, and a line on stderr says so |
| `PATHCUT_CONTROL` | A file whose content sets the mode. Without it nothing is cut |

The control file holds one word:

| Mode | What is dropped |
|---|---|
| `none` | Nothing |
| `out` | What this process sends to another player |
| `in` | What this process receives from another player |
| `both` | Both directions |

The library re-reads the file at most every 100 ms, so a change takes effect within about 100 ms. A missing file means
`none`. An empty file or an unknown word keeps the last mode, so a reader that catches a half-written file does nothing
wrong. Still, write the new word to another file and rename it over the control file.

What a cut looks like to the game:

- A dropped send reports success, as a datagram lost on the way does.
- A dropped receive is swallowed and the call reads on. On a non-blocking socket, which is what the kits use, an empty
  queue then ends the call with -1 and `EAGAIN`, as if nothing had arrived. A blocking call keeps waiting, as it would
  have. A dropped datagram read with `MSG_PEEK` is taken off the queue.
- TCP and everything else that is not a UDP socket pass untouched.

At exit, a process that sent or received through the wrapped calls prints the counts to stderr:

```
pathcut: dropped out=299 in=150
```

## Godot and RTLD_DEEPBIND

Godot opens every GDExtension with `RTLD_DEEPBIND`. A library opened that way binds `sendto` and `recvfrom` to libc's own
functions, so `LD_PRELOAD` alone never sees its calls. pathcut therefore also wraps `dlopen`. After each library is opened
by path, it points that library's relocation slots for `sendto`, `recvfrom` and `__recvfrom_chk` at its wrappers. A slot is
changed only if it still holds libc's function. No other symbol changes. When it does this, it prints a line:

```
pathcut: 2 slot(s) in libopen_net.linux.template_debug.x86_64.so now go through the wrappers
```

If that line is missing in a Godot run, nothing is cut. A `dlopen` of a bare name (no `/`) goes straight to libc's as a
tail call, so the library search still uses the program's run path.

## In the Godot tests

`client/godot/tests/run.sh` builds the library into its work folder and runs `test_failover.gd` with the host under it.
See [Testing failover](../../godot/README.md#testing-failover).

## Limits

- Linux with glibc only. The slot patching for `RTLD_DEEPBIND` libraries covers x86_64 and aarch64. On other CPUs the
  wrappers still work for normally linked programs.
- Only `sendto`, `recvfrom` and `__recvfrom_chk` (what a fortified build calls) are wrapped, which is everything the kits
  use on their UDP sockets. A program that moves UDP with `sendmsg`, `recvmsg`, `sendmmsg`, `recvmmsg`, `send`, `recv`,
  `read` or `write` is not cut.
- It tells the server from players by port alone, as the C tests' shim does. A player on the server's port number at
  another address is never cut.
- A statically linked program, or one that makes the system calls itself, is not affected.
- It cuts every peer of the process at once. To cut one player off from one other, run that player alone under the
  library. For per-direction cuts between named players inside one program, see `client/test_path_shim.h`.
