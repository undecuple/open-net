# Playing with RecompLauncher and Archipelago

You can use either tool independently. A port needs built-in support for the network it uses.
An entry in a launcher or a working server check alone cannot add multiplayer to a game.

| I want to… | Start here | What to expect |
|---|---|---|
| Keep my usual library and Play button | [RecompLauncher](#recomplauncher) | Copy the server setting once per port. RecompLauncher starts and updates the game. |
| Find other players, check a host or use a relay | [open-net](client-ui.md#play-and-read-only-snapshots) | Choose a compatible server and title. Join through the game. |
| Join a randomized multiworld | [Archipelago](#archipelago) | The game or its client handles locations, items and reconnects. No open-net server is required. |
| Play couch co-op remotely | [LibreRemotePlay and other streaming tools](alternatives.md#libreremoteplay-for-local-co-op) | One host runs the game. Screen sharing and controller access stay separate from open-net. |
| Report a trophy from a port | [Achievements](#achievements-and-local-trophies) | Pick one owner for each unlock and notification. |

## RecompLauncher

1. Open **Play / connect** in the open-net desktop app. Enter a trusted game server such as
   `play.example.org:36100` or fill it from a saved server. You can check it separately.
   A saved game's **Details** also offers **RecompLauncher options**.
2. Choose **RecompLauncher options**. Use the default for a port that reads `PSNR_SERVER`.
   Only choose **ps3recomp** if the port uses its NP bridge and needs `PS3_NET_ONLINE=1`.
3. Copy the line. In RecompLauncher open the game's **Manage** tab and edit **Launch Options**.
   If there are already options, merge the variables before a single `%command%` and keep your
   arguments after it. This is launcher syntax. Do not paste it into a terminal.
4. Press Play in RecompLauncher. Check the in-game lobby. To switch servers, replace the address
   there. To undo, restore the original options. If a port ignores environment variables, use its
   own network menu or ask its developer which settings it supports.

Example with an existing game argument, using a placeholder address and an IPv4-capable port:

```text
PSNR_SERVER=play.example.org:36100 %command% --fullscreen
```

The copy action includes only the address and, if selected, the bridge switch. It never writes
launcher settings or copies a name, account, grant, private room code, executable or status URL.
The clipboard and launcher can retain the address. Choose the in-game room each session.
For a one-time room invite, use [open-net's join flow](client-ui.md#links) with a compatible port.

**For port authors.** Read the [adapter settings](runtime-adapter.md#connecting) before network startup.
Keep installation, updates, input files, controller support and cloud save configuration in your
[RecompLauncher manifest](https://github.com/elripalda/RecompLauncher/blob/v0.95.0-beta.2/docs/DEVELOPERS.md).
The [desktop launch options parser](https://github.com/elripalda/RecompLauncher/blob/v0.95.0-beta.2/src-tauri/src/launch_options.rs)
accepts player overrides. Do not ship a private host or credentials as defaults. Keep grants and local
identity files out of save sync. A launcher flag such as `RECOMPLAUNCHER=1` is a UI hint and conveys no authority.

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
