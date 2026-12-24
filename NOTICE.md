# Third-party components and credits

open-net began as a fork of [sp00nznet/psnr](https://github.com/sp00nznet/psnr) (MIT), written by sp00nz, and is maintained by [undecuple](https://github.com/undecuple),
who wrote the changes since the fork. The server, the C client and the protocol are upstream's work, and open-net's changes are listed in
[CHANGELOG.md](CHANGELOG.md).

## Licences

| Part | Licence | Text |
|---|---|---|
| The C client: everything in `client/` (`psnr.c`, `psnr.h`, `psnr_app.c`, `psnr_app.h`, the pair, room and lockstep kits `psnr_peer.c`, `psnr_pair.*`, `psnr_room.*`, `psnr_lockstep.*`, their tests and examples) | MIT for the whole folder; every library source also says `SPDX-License-Identifier: MIT` | [client/LICENSE](client/LICENSE) |
| Everything else (the server, the desktop app and window, tools, scripts, workflows, docs and the website), as changed since 2026-12-15 | AGPL-3.0-or-later | [LICENSE](LICENSE) |
| Code and text from upstream psnr (sp00nz and its contributors, up to upstream commit `78f4a72`) wherever it remains, and open-net's changes made before 2026-12-15 | MIT, which still applies to those parts | [LICENSE-MIT](LICENSE-MIT) |

open-net's changes were MIT until 2026-12-15 and are AGPL-3.0-or-later from then on, apart from `client/`. Earlier releases
stay under the licence they shipped with. A copy of open-net that includes upstream code keeps upstream's copyright line and
MIT notice, which [LICENSE-MIT](LICENSE-MIT) and [client/LICENSE](client/LICENSE) carry. Release archives hold `LICENSE`,
`LICENSE-MIT` and this file.

Contributors to open-net since the fork: undecuple, and [Tzeentchnet](https://github.com/Tzeentchnet) (room kick tests and
Medius scope notes, 2026-11-06, contributed under MIT and still available under MIT in the commits that added them).

Feature page generator adapted from Project Helghast (https://github.com/undecuple/project-helghast, MIT, Copyright (c) 2026 undecuple): tools/features.py.
Art generator (tools/art/make_art.py) adapted from Project Helghast (https://github.com/undecuple/project-helghast, MIT, Copyright (c) 2026 undecuple): tools/release/installer_art.py, tools/features.py.
Website, README art and desktop-app dark colours follow the page at https://undecuple.github.io/me/, whose stylesheet credits the guts.nvim colour scheme (https://github.com/vossenwout/guts.nvim); that repository has no licence file, so no licence is stated for it here and the credit names the source only.
Light colours of the desktop app and the status page from gruvbox-material (https://github.com/sainnhe/gruvbox-material, MIT, Copyright (c) 2020 sainnhe).

| Component | Use | Licence |
|---|---|---|
| Go standard library | the server (`server/`) uses nothing else | BSD-3-Clause (Go) |
| [Bubble Tea](https://github.com/charmbracelet/bubbletea) v2.4.1, [Lip Gloss](https://github.com/charmbracelet/lipgloss) v2.1.1, `github.com/charmbracelet/x/term` and the modules they need ([list](app/README.md#dependencies)) | the desktop app's terminal UI, built into `open-net-app` (`app/`); not in the server | MIT (Charmbracelet, Inc. and the authors of each module); `golang.org/x/sync` and `golang.org/x/sys`: BSD-3-Clause (Go); `github.com/bits-and-blooms/bitset`: BSD-3-Clause (the bitset authors) |
| `client/psnr.c`, `client/psnr.h`, `client/psnr_app.c`, `client/psnr_app.h` and the kits (`psnr_peer.c`, `psnr_pair.*`, `psnr_room.*`, `psnr_lockstep.*`) | the C client, its local trophy SDK and the pair, room and lockstep kits, with no dependencies; `psnr.c` and `psnr.h` were written for upstream psnr | MIT ([client/LICENSE](client/LICENSE)); stays MIT under open-net |
| [godot-cpp](https://github.com/godotengine/godot-cpp) 10.0.1-stable, commit `7d69bf214ce5f4bd2a75ce9047f606bdd536e679` | the C++ bindings the Godot extension (`client/godot/`) is built with; fetched by `client/godot/fetch-godot-cpp.sh` and checked against that commit, never committed; compiled into the extension library | MIT (Godot Engine contributors); its notice is in `client/godot/addons/open_net/LICENSE.md` |
| [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) | the font in the images in `docs/img/`; fetched by `tools/art/make_art.py`, not committed or shipped | SIL Open Font License 1.1, JetBrains |
| [Pillow](https://python-pillow.org/) | runs `tools/art/make_art.py`; in CI only, not shipped | MIT-CMU |
| [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck), [gitleaks](https://github.com/gitleaks/gitleaks) | run in CI only; not shipped | BSD-3-Clause, MIT |
| [appimagetool](https://github.com/AppImage/appimagetool) 1.9.1, `appimagetool-x86_64.AppImage` from its [GitHub release](https://github.com/AppImage/appimagetool/releases/tag/1.9.1), SHA-256 `ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0` | packs the AppImage in the release workflow; downloaded at build time and checked against that hash, never committed, not shipped | MIT; the helper programs it carries have their own licences (mksquashfs and desktop-file-validate: GPL-2.0-or-later) |
| [AppImage type-2 runtime](https://github.com/AppImage/type2-runtime) 20251108, `runtime-x86_64` from its [GitHub release](https://github.com/AppImage/type2-runtime/releases/tag/20251108), SHA-256 `2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d` | the start of every open-net AppImage (it mounts or extracts the rest); downloaded at build time and checked against that hash, never committed | MIT; statically linked with libfuse 3 (LGPL-2.1), squashfuse (BSD-2-Clause), zstd (BSD-3-Clause), zlib (Zlib), mimalloc (MIT) and musl (MIT) |

From the first release after v0.9.0, every server and app archive (and the AppImage) holds `THIRD-PARTY-GO.txt`: the licence text of the Go standard library, taken from the Go toolchain that built the release, and the licence files of each Go module linked into the programs (the app's modules from the table above; the server links none). `tools/third_party_go.py` writes it in the release workflow from `go list -deps -json` of each shipped system and architecture, and fails when a module has no licence file or its licence is not MIT, BSD-3-Clause, BSD-2-Clause or Apache-2.0. Modules that only tests or another system need are not listed.

From the first release after v0.9.0, the app archives that hold `open-net-window` also hold `THIRD-PARTY-WINDOW.txt`, which holds the licence texts of the Rust crates compiled into the window (`app/shell/`), each with its declared licence. Where a crate ships no licence file, the standard text of the licence it declares is used, with the authors from its Cargo.toml as the copyright holder.

PlayStation, PS3 and PSN are trademarks of Sony Interactive Entertainment. This project is not affiliated with or endorsed by
Sony or any game publisher. The names are used only to say what the server stands in for; no logos or other marks are used.

**No game content is distributed.** This repository contains no game files, keys or firmware.
