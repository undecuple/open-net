# Companion projects for open-net

Choose **Companion projects** in the first-run wizard, on Home or on **Play / connect** in the
desktop client (v0.18.0 or later). Opening the list does not start a program, check a server or contact a project.
Each **Project page** opens the project's GitHub repository. Use **Copy link** if your window blocks it.

| Goal | Use | What you need |
|---|---|---|
| Start an installed game | [RecompLauncher](#recomplauncher) | A catalog ID and either the launcher executable or a registered link handler |
| Play a randomized multiworld | [Archipelago](#archipelago) | A room link or the current server address and a compatible game client |
| Share local multiplayer remotely | [LibreRemotePlay](#libreremoteplay) | A local co-op game, a trusted host and a separate stream |
| Report a trophy from a port | [Achievements](#achievements-and-local-trophies) | A game integration and one reporter per session |

![Companion projects in the desktop app with actions for RecompLauncher, Archipelago and LibreRemotePlay](img/app-projects.png)

## RecompLauncher

Install [RecompLauncher](https://github.com/elripalda/RecompLauncher) and set up your game there first.
Find the **catalog ID** after `--play` in the game's launcher shortcut. For a collection, the ID may be
`parent--game`. You can also paste a `recomplauncher://game/…` or `recomplauncher://launch/…` link.
The desktop app accepts up to 80 ASCII letters, digits and dashes, beginning with a letter or digit.
Use the full identifier, without query strings or extra switches. The open-net title ID is a separate field.

### Save a game for repeated play

1. Open **+ Add game**, edit an existing game or use the game step in the setup wizard.
   Name the game and choose its saved open-net server.
2. Under **Launch through**, choose your installation and enter its executable path.
   Paths are literal. Leave off surrounding quotes even when a directory name contains spaces.
3. Enter the catalog ID. Save the game and choose **Play via RecompLauncher**. Review the executable
   and separate arguments before accepting the first start. Saving alone never launches a game.

| Installation | Executable | Arguments saved automatically |
|---|---|---|
| RecompLauncher on Windows or Linux | Full path to its `.exe`, Linux executable or AppImage | `--play` and the catalog ID |
| RecompLauncher (Linux Flatpak) | Full path to `flatpak`, normally `/usr/bin/flatpak` | `run`, `com.recomplauncher.RecompLauncher`, `--play` and the catalog ID |

The app reuses its [normal program checks](client-ui.md#games-on-play), including confirmation after
argument changes. It stores the path and individual arguments in the existing game format.
Older clients, renamed executables and custom wrappers may show **Play** with ordinary arguments.
Changing the server preserves the command. To switch back, edit the game, choose **Game or other program**,
enter the game executable and save. Keep any custom arguments you need before replacing a launch setup.

![Saved game showing Play via RecompLauncher and a successful server check](img/app-game.png)

### Launch once without a saved server

Choose **Companion projects → Launch or set options** or **RecompLauncher** on Play. Enter the catalog
ID, then choose **Launch through RecompLauncher**. The registered launcher asks for confirmation.
Only the ID is in the `recomplauncher://launch/…` link. **Copy launch link** is available when the system
cannot open it here. If no handler is registered, use the saved executable method or start the game in
RecompLauncher. This screen cannot install or uninstall games.

![RecompLauncher options with an example catalog ID and a separate field for the game server](img/app-launcher.png)

### Set the game server

With a saved game, open-net gives the launcher process `PSNR_SERVER` and any applicable `PSNR_TITLE`
and `PSNR_ROOM` values. A running Linux launcher can accept the game ID while keeping its old connection.

For a saved Linux RecompLauncher executable or Flatpak preset, open-net checks the desktop session
with `dbus-send`. If the launcher is open, save your progress and finish any active games. Choose
**Restart and play** to ask the launcher to quit and wait for it to close before starting the game.
**Cancel** leaves the launcher alone. If it stays open, quit it from the tray and try again.
Open-net never edits the launcher library or its Launch Options.

**The game opens on the wrong server.** Check for a saved address in that game's Launch Options.
A sandbox or wrapper can also change which settings reach the port. Custom commands and one-off links
do not get a restart prompt. To set a fixed address manually, follow these steps.

1. Choose **RecompLauncher** on Play or in **Details** on the game page. Check the server field.
   Editing this copy leaves your saved server unchanged.
2. Use the default for a port that reads `PSNR_SERVER`. Select **ps3recomp** only when the game uses
   its NP bridge and needs `PS3_NET_ONLINE=1`.
3. Copy the launch options and paste them into the game's **Manage → Launch Options** in RecompLauncher.
   Merge existing variables before one `%command%` and preserve game arguments after it. For example,
   `PSNR_SERVER=play.example.org:36100 %command% --fullscreen` uses a placeholder server.
4. If the port reads `PSNR_TITLE`, insert its online title ID before `%command%`. For example, the local
   test game used `PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=NPWR00001_00 %command%`. The copy button
   leaves the title out. The catalog ID identifies an installed game and belongs in the launcher field.
5. Replace the address there if you change hosts. Restore the original options to undo the change.

The clipboard and launcher can retain the server address. Copied options exclude names, grants,
tokens and room IDs. Keep one-time invitations out of persistent settings. If a room invite does
not reach the port, join from its lobby or [launch the game directly](client-ui.md#links).

**For port authors.** Read [adapter settings](runtime-adapter.md#connecting) before network startup.
Use RecompLauncher's [manifest and launch options](https://github.com/elripalda/RecompLauncher/blob/v0.95.0-beta.2/docs/DEVELOPERS.md)
for installation, updates and save locations. Keep grants and local identity files out of cloud saves.
The launch methods follow the upstream [shortcut code](https://github.com/elripalda/RecompLauncher/blob/v0.95.0-beta.2/src-tauri/src/shortcuts.rs),
[Flatpak guide](https://github.com/elripalda/RecompLauncher/blob/v0.95.0-beta.2/docs/FLATPAK.md)
and [link specification](https://github.com/elripalda/RecompLauncher/blob/v0.95.0-beta.2/docs/LINKS.md).

## Archipelago

Choose **Use Archipelago** on the first setup screen, Getting started or **Play / connect**.
Review one of these choices. Reviewing does not contact the host or save a game, server or slot.

| What you have | What to enter | After Review |
|---|---|---|
| An official room link | The full HTTPS link under `archipelago.gg/room/`. Leave game blank. | Open the room page and choose a slot, or copy the link to a browser. |
| An integrated client inside the game | The current `host:port` from your host. Leave game blank. | Copy the address into the game. |
| A separate Archipelago client | The current `host:port` and the exact Archipelago game name from the room. | Choose **Open Archipelago** and allow the installed launcher if prompted. |

Enter the slot name and password only in the game or its client. Never paste a credential-bearing link.
Closing the dialog clears the fields. Opening a link passes its destination to your system, and copying
puts it on your clipboard. Treat room links as private. A restarted room may have a different port.

**If nothing opens**, use the address directly in the client recommended by the game's
[setup guide](https://archipelago.gg/tutorial/). Some webviews block external handlers.
If only Text Client appears, check spelling and installed clients. Text Client alone does not connect
the game. A tracker link, a patch file and an open-net room ID cannot substitute for a server address.

**For port authors.** This is a client handoff. The [launcher](https://github.com/ArchipelagoMW/Archipelago/blob/afedf4e9e0b640a828569f1c68bd5f1a3aed57dd/Launcher.py)
selects clients by the `game` query, and [CommonClient](https://github.com/ArchipelagoMW/Archipelago/blob/afedf4e9e0b640a828569f1c68bd5f1a3aed57dd/CommonClient.py)
accepts a server address. The generated URI omits user information. Follow the game's guide if its
client requires a slot-specific link or generated patch. The app does not host a multiworld,
read a seed, exchange items or translate game traffic. Keep item delivery and save recovery in the
Archipelago integration even if the same port also uses open-net rooms.

## LibreRemotePlay

[LibreRemotePlay](https://github.com/PiterWeb/LibreRemotePlay) runs separately. The host can start a
local co-op game through RecompLauncher, share its window and authorize the guest's controller.
Use **Project page** or **Copy link** for setup. No stream starts from open-net. A direct WebRTC connection
can expose a peer's IP address even when an open-net room requires the relay. Review the
[remote play guidance](alternatives.md#libreremoteplay-for-local-co-op) before sharing.

## Achievements and local trophies

- **RecompLauncher builds** can use [Recomp Achievements](https://github.com/elripalda/RecompAchievements)
  for profile progress, notifications and ranking. Its event API can consume named game events.
  Installing the launcher alone does not import local open-net trophies.
- **Standalone ports** can opt into the [local trophy SDK](app-framework.md#recomp-developer-contract).
  After the player approves a catalog and enables reporting, load a title grant, call `psnr_app_unlock`
  on a genuine game event and read it back with `psnr_app_status`. Keep these blocking calls off the
  frame thread. [Example C adapter](../client/examples/app_trophy.c).
- **Ports with both paths** should choose one reporter per session or offer a clear player choice.
  Preserve local progress when a reporter is unavailable. Never infer ranked credit from a local
  trophy, a server score, an Archipelago item or a location check. Matchmaking works without either reporter.
