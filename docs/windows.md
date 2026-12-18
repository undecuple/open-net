# Windows: what is checked and what is not

This page says in plain words what is established on Windows today and what is not, and gives a checklist for the first
real test on a Windows PC. It adds no new claim: every line comes from CI files and pages linked below. When something
here says "not checked", nobody has run it on Windows; it may well work.

## What is checked on Windows

| What | How | Where it is stated |
|---|---|---|
| The server builds for Windows and its Go tests pass on a Windows runner | CI runs `go test -v ./...` on `windows-latest` (without the race detector: it needs a C compiler the runner lacks) | `.github/workflows/ci.yml`, [code-map.md](code-map.md) |
| The desktop app builds for Windows and its unit tests pass | CI runs the app module's tests on Windows (12 required tests, without `-race`) | `ci.yml` job `app`, [code-map.md](code-map.md) |
| The window program's unit tests pass | CI builds it and runs its unit tests on Windows | `ci.yml` job `shell` |
| The C client compiles and links with MSVC | CI compiles and links `psnr.c` and samples | `ci.yml` job `test` (Windows) |
| The release zips exist with matching checksums | `release.yml` builds them and `SHA256SUMS` lists them; `install.ps1` checks the hash before installing | [installing.md](installing.md) |
| `install.ps1` works | tested by the authors on PowerShell 7 only | [installing.md](installing.md) |

## What is not checked on Windows

- **Running the server.** The Windows server binary is cross-built and has not been run by the authors as a real server;
  only its tests run on Windows ([public-server.md](public-server.md)). Under Wine, the tested server failed to set up UDP
  (unsupported `WSAIoctl`, error 10045); Wine is not Windows, so that says nothing either way about Windows itself
  ([app-framework.md](app-framework.md)).
- **Running the C client.** It is compiled and linked on Windows, never run there. Its Windows build sends the LAN
  discovery request only to `255.255.255.255`, which may miss some adapters, such as a VPN or a virtual switch
  ([connecting.md](connecting.md)).
- **The app's window and links on Windows.** The window's behaviour is tested on Linux on a virtual display only. The
  `open-net://` link handler written to `HKCU\Software\Classes\open-net` by `install.ps1 -App` has not been tried by clicking a
  link in a browser. The window uses the WebView2 runtime that ships with Windows 10 and 11
  (`.github/workflows/release.yml`).
- **A real game online from Windows**, including hosting, and a Windows firewall prompt appearing and being answered
  ([running.md](running.md#firewall)).
- **Private file permissions.** Windows file mode bits do not make a file private; the framework's profile directory and
  the admin token file need per-user ACLs chosen by the person running them ([app-framework.md](app-framework.md)). The
  token file's "no access for group or others" check is not done on Windows ([running.md](running.md)).
- **Code signing.** The `.exe` files are not signed, so SmartScreen may warn when a downloaded `.exe` is run
  ([installing.md](installing.md)).
- **Anything on macOS.** There are no macOS builds.

## Checklist for a real Windows test run

Run it on a real Windows 10 or 11 PC (not Wine, not a container) and write down the result of each line, pass or fail, with
the release version and the date. A line you did not run stays "not run"; a skipped line is not a pass.

1. **Install the server.** `install.ps1 -DryRun`, then `install.ps1`; the script says the hash matched; `open-net.exe -h` prints
   the flags. Result: ____
2. **Start the server** with the example settings; it says it is listening on TCP and UDP 36100. Windows asks about the firewall
   (or `Setup.cmd` offers the rules): note which of the two happened. Result: ____
3. **Reach it from the same PC.** `open-net.exe` is running; the Python client or the C sample connects, joins a room,
   leaves. Result: ____
4. **Reach it from another PC** on the same network (this needs the firewall rules): the same steps. Result: ____
5. **Stop it** with Ctrl-C; the server exits with its own message and, if you set a scores file (see [running.md](running.md)), it is
   intact after a restart. Result: ____
6. **Install the app:** `install.ps1 -App`; start `open-net-app.exe`; it opens in the window or, without
   `open-net-window.exe`, in the browser. Result: ____
7. **Click an `open-net://add?...` link** in a browser: the app opens on Play with the Add server form filled in, and nothing is saved
   until you press the button. Result: ____
8. **Run the C client** built with MSVC (`minimal.c`): it finds a LAN server or connects by address. Note which network
   adapters the machine has. Result: ____
9. **Private files.** Look at the ACL of the profile and token file folders (`icacls`): who can read them. Result: ____
10. **A real game online**, if you have one: write down title, version, what worked (sign-in, room list, create/join, a
    match), and what did not. Result: ____

Send the results as a list of line numbers with pass, fail or not run, plus the release version, the Windows build number
and anything the screen said. Do not include IP addresses, host names, keys or tokens in the notes.
