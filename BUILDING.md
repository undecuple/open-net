# Building open-net

Use [the build comparison](docs/README.md#which-build-to-use) to match these instructions to your checkout.
For a local integration, start with [the development server](docs/dev-server.md). Build the desktop app
and optional native window separately if your test needs them.

Where to find how to build and test each part. The steps themselves are kept in one place each, so they do not drift;
this page only points to them.

| What | Where | Needs |
|---|---|---|
| The server (`open-net`) | [README, From source](README.md#from-source); `Setup.cmd` (Windows) or `./setup.sh` (Linux, macOS) do it for you | Go 1.22 or newer (`go.mod`; CI tests the server with 1.22, the oldest it supports, and releases are built with 1.26); a C compiler only for the C client and its tests |
| The desktop app (`open-net-app`) | [app/README.md, Build and test](app/README.md#build-and-test) | Go 1.26 or newer (`app/go.mod`); the app is a separate Go module |
| The window (`open-net-window`) | [docs/client-ui.md, The native window](docs/client-ui.md#the-native-window) | Rust 1.99.1 and `cargo build --locked --release` in `app/shell/`, which writes `app/shell/target/release/open-net-shell` (`open-net-shell.exe` on Windows); copy it as `open-net-window` (`open-net-window.exe` on Windows) into the folder that holds `open-net-app`, since the app only looks for that name there (a link does not count); Linux also needs the WebKitGTK 4.1 and GTK 3 development packages; Windows needs the WebView2 runtime (part of Windows 10 and 11) |
| The C client | [client/psnr.c](client/psnr.c), built and tested with the server's tests: [README, From source](README.md#from-source) | a C compiler; to install it as a library see [docs/sdk.md](docs/sdk.md) (`make -C client install` or CMake; `pkg-config` or `cmake` needed for those steps) |
| Optional in-game menu | [RmlUi room overlay and reference host](client/overlay/README.md) | C++17 and RmlUi. The reference host adds SDL2 and OpenGL. The base C client builds independently. |
| The container image | [docker/README.md, Build and run](docker/README.md#build-and-run) | Docker or Podman |
| Release archives and the AppImage | [docs/releasing.md](docs/releasing.md) (`scripts/release-build.sh`, `scripts/build-appimage.sh`) | for maintainers; see that page |

## Tests

- Before a pull request: [CONTRIBUTING.md, Testing](CONTRIBUTING.md#testing) lists what to run.
- Local loopback checks: [docs/testing.md](docs/testing.md).
- The NAT lab (players behind routers in Docker): [lab/README.md](lab/README.md).

If a step here does not work as written, please open an [issue](https://github.com/undecuple/open-net/issues/new/choose).
