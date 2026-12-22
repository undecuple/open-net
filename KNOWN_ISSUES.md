# Known issues

Use the [build comparison](docs/README.md#which-build-to-use) when a command, filename or screen differs from your installation.
For bugs, include the tag or commit and steps to reproduce in an [issue](https://github.com/undecuple/open-net/issues/new/choose).
Report security concerns [privately](SECURITY.md#reporting-a-vulnerability).

## Early software

- A port needs an adapter. A successful connection, launcher handoff or room join alone cannot establish a working match. See [title evidence](docs/title-requests.md#what-tested-means).
- Gameplay names are self-asserted by default. Hosts can require a pass from their own issuer. The optional desktop profile and friend accounts have separate trust rules.
- The [xlive listener](docs/xlive.md) covers sessions. [Medius](docs/medius-scope.md) remains research. [Hub discovery](docs/hubs.md) is a proposal.

## Platform and deployment evidence

- **Desktop.** Play launches a configured executable or hands off to RecompLauncher. The game joins the room. Review [switching servers](docs/integrations.md#set-the-game-server) and [platform evidence](docs/client-ui.md#platform-evidence) for the tested launcher and operating systems.
- **Packages.** Building an ARM64 archive or exercising code on a hosted Windows runner does not verify a physical desktop or a particular game. The AppImage is unsigned and x86-64 only. Installer tests cover PowerShell 7. Windows PowerShell 5.1 remains unverified.
- **Operations.** The [proxy tests](deploy/README.md#behind-a-reverse-proxy) cover loopback. The offline fail2ban checks do not establish live firewall enforcement. Test the actual proxy, source addresses, token protection and recovery procedure before inviting players. The [admin API](docs/admin-api.md) is experimental.

## Dependency advisories

- **Linux native window.** The lockfile includes `glib` 0.18.5 through GTK 0.18 and WebKitGTK 2.0.
  [GHSA-wrw7-89jp-8q8g](https://github.com/advisories/GHSA-wrw7-89jp-8q8g) affects `VariantStrIter`
  in this version. The fix starts in 0.20, outside the current bindings’ dependency range.
  There is no direct use in `app/shell/src`. Transitive use has not been ruled out. To avoid the native
  window, use `open-net-app --browser` or the terminal UI. See [browser session safeguards](SECURITY.md#what-to-know-before-you-run-it).

- **Maintenance warnings.** RustSec flags [chrono](https://rustsec.org/advisories/RUSTSEC-2026-0543.html)
  and [proc-macro-error](https://rustsec.org/advisories/RUSTSEC-2024-0370.html) as unmaintained.
  Track the parent crates with `cargo tree --locked -i chrono` and `cargo tree --locked -i proc-macro-error`
  from `app/shell/` when updating Tauri. The advisory job reports these warnings even when it passes.

## Limits by design

- The relay is off by default (`-relay`). Without it, two players who cannot reach each other directly cannot play; they need a
  port forward or a shared VPN ([connecting.md](docs/connecting.md)).
- [Peer keys](docs/api.md#peer-keys) travel over plain TCP. The SDK does not automatically secure game packets.
- [UDP limits](docs/udp-guardrails.md) apply per source. Players behind a NAT share the budget. The receive loop has fuzz coverage. Separate server payload limits and repeated-failure blocking remain open.
- The [Go client](app/internal/client/) and [Python client](docs/sdk.md#python-client) handle control messages, including codes, kicks and member updates (from v0.18.0). Use the [C SDK](docs/sdk-guide.md) or the port’s transport for gameplay.
- [Lockstep](docs/lockstep-kit.md) supports two deterministic simulations, in delay mode or, from v0.18.0, with [rollback](docs/lockstep-kit.md#rollback). Rollback is for two players only, with no spectators. It has been tested on loopback and through `open-net netem`, not yet in a game port or across the internet. The kit does not limit snapshot sizes.

Check the [CHANGELOG](CHANGELOG.md) and the [releases page](https://github.com/undecuple/open-net/releases).
