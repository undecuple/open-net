# open-net desktop app

The optional Windows/Linux client opens a private local browser interface for Play, Host or Both, local trophy
management and authenticated friends. Games connect directly to the standalone server without this app, a local
profile or a relay account. Local trophies need no relay registration.

Run `open-net-app` or `open-net-app ui`. On `nightly`, search for a game or server with `/` and use the arrow keys
to move through the sidebar. Select a game to see Play, its saved server and the last check together.
Settings offers Dark, Light, System and [custom colours](../docs/client-ui.md#colours).
The advanced terminal interface remains available as `open-net-app tui`.

This page describes the current source. Previously published app archives can predate these screens and the paired
host component. See the [client guide](../docs/client-ui.md) for normal operation and platform qualifications.

On `nightly`, choose [Companion projects](../docs/integrations.md) on Home, Play or the first setup screen.
**Launch through** in Add game supports RecompLauncher and its Linux Flatpak. The same menu in the setup wizard
saves the launcher path and catalog ID. Archipelago can open a multiworld without saving a game.
LibreRemotePlay is linked for remote couch co-op and runs separately.

![A saved game with Play via RecompLauncher, its server and the latest connection check](../docs/img/app-game.png)

## Contents

- [What is here](#what-is-here)
- [Play, Host and Both](#play-host-and-both)
- [Profiles, trophies and friends](#profiles-trophies-and-friends)
- [Build and test](#build-and-test)
- [The terminal UI](#the-terminal-ui)
- [Optional native HTTP status](#optional-native-http-status)
- [Starting from the desktop](#starting-from-the-desktop)
- [Add-server links](#add-server-links)
- [Join links](#join-links)
- [The check command](#the-check-command)
- [Saved servers file](#saved-servers-file)
- [Games file](#games-file)
- [Settings file](#settings-file)
- [Dependencies](#dependencies)
- [What the client does not do yet](#what-the-client-does-not-do-yet)

## What is here

The app is its own Go 1.26 module, `github.com/undecuple/open-net/app`. The game server's module stays standard-library only.

| Path | Purpose |
|---|---|
| `internal/webui/` | Embedded HTML/CSS/JavaScript and authenticated local actions; no frontend build or dependency; `recent.json` (when each saved game and server was last opened, added or started) |
| `internal/desktop/` | Browser dispatch through a private temporary HTML launch file; advanced Linux terminal launch |
| `internal/host/` | Explicit lifecycle control of this app's own server child |
| `internal/appinstance/` | Per-settings ownership and authenticated reopening of a running UI |
| `internal/addlink/` | Checks `open-net://add` and `open-net://join` links before they fill in the Add server form or preselect Play |
| `internal/client/` | The game protocol client and real-server conformance tests |
| `internal/config/` | Per-user INI settings that preserve unknown keys/comments |
| `internal/tui/` | Bubble Tea terminal views and shared profile session |
| `framework/` | Exported profile/trophy store, scoped local game broker, encrypted backups and mTLS friend service/client |
| `integration/` | Generated-data native SDK and two-host authenticated friendship scenarios |
| `shell/` | Tauri window program (`open-net-window`) |
| `share/` | Desktop entry and icons |
| `internal/servers/` | Saved-servers list (`servers.json`) |
| `internal/games/` | Games list (`games.json`) last-started game per title (`games-last.json`) and trophy list chosen per game (`games-trophies.json`) |
| `internal/history/` | Check history (`check-history.json`) |
| `cmd/open-net-app/` | Browser app, terminal interface and CLI commands |

## Play, Host and Both

The [first-run setup wizard](../docs/client-ui.md#first-run-setup-wizard) saves your workspace, a server
and a game. Type the full program path. Ready opens the game with Play focused and starts nothing.
Host alone offers **Start server** explicitly before showing addresses for friends. Next never starts it.
Skip opens Getting started. Reopen the wizard from Settings or below the glossary. To switch later choose
**Play only**, **Host only** or **Play and host** in **Settings → Workspace**. After setup the app opens on **Home**. The [sidebar](../docs/client-ui.md#sidebar) replaces the tabs.
Search filters saved names locally. Choose a game on Home, in the sidebar or in the Games table for its [game page](../docs/client-ui.md#game-page).
Home's game cards show each game's state and its server's last check, with **▶ Play** (the game page's Play and its confirmation) and **Open game**.
The sidebar shows the 4 most recent games and servers, then **All games (N) ›** and **All servers (N) ›** for list pages with their own search; recency is kept in `recent.json` (see [Sidebar](../docs/client-ui.md#sidebar)).
A server row reads like **✓ Answers · 3 rooms**, with the count only when it is known. Times read "2 min ago", with the full local date and time when you point at them.
A game without a title communication ID offers **Set title communication ID** beside its Rooms hint, which opens Details at that box.
**+ Add game** can save a new server first and opens the game after saving. Choose a server for its
[server page](../docs/client-ui.md#server-page), **Servers** for list actions, or **+ Add server** for a
new entry, a one-time check or confirmed network discovery. **Your server** opens Host. In Host alone, **Home** is beside the app
name. Use **Menu** in a narrow window.

| Workspace | Working actions |
|---|---|
| **Play / connect** | Save a remote game target, explicitly check it, view public snapshots and use optional Profile/Trophies/Friends. A check is not a live game session or game configuration adapter. The Play page can also search the local network: after one confirmation the app broadcasts a discovery message to this computer's subnets, lists the servers that answer (up to 16, with the name, player count and version each reports) and fills the Game server box when you press Use. The list is kept in memory only; nothing is saved and the server you chose is not contacted until you press Save & check server. **Run connection doctor** checks the saved game server step by step (name, TCP game port, UDP probe, the address the server sees, whether the router kept the UDP port, and whether the server relays) and gives plain advice and a report to copy; see [client-ui.md](../docs/client-ui.md#connection-doctor). |
| **Host** | Configure a local literal IP/port and explicitly start/stop the owned server component. No player name or profile is required. While it runs, the page lists this computer's addresses with the port, labelled by kind, for friends to try. The list is a guess read from the network interfaces and nothing is contacted; a loopback bind is flagged as reachable only from this computer. A Host status panel reads the owned host's own status page when you press Refresh status: players, rooms, uptime, limits and refusals, with "not reported" for anything an older host does not send. |
| **Both** | Keep the remote Play target and local host independent. An explicit button can copy the local host address into the Play target. |

On a game page, **Play** starts the saved program after the usual confirmation. **Set the program** opens the
Games form in **Details**. Changing **Server** saves the game. **Check server** includes the saved title ID when
available, so even a server without a status page can return rooms for this game. The app keeps up to 200 complete public room rows per check in memory (32 KiB per server, omitted if the full view
exceeds its limit). The game page filters rooms and trophies by title ID. It compares the last saved-server
check, Play check and watched feed for the same game address and status URL. The newest list covering this
title wins. Checking another title leaves matching watched rooms visible. An empty answer for this game or
the whole server clears older rooms. Check history stores no title filter.

Removing a saved server leaves your games and their settings intact. The confirmation tells you how many
games use that address and status URL. On an affected game, **Choose server** focuses the saved-server
list. If the list is empty, **Add server** opens the address field in Details. Saving a replacement
does not check the server or launch the game. Use **Check server** or **Play** when you are ready.

The server page shows **Server answers**, **No answer at the last check** or **Not checked yet**, plus
history, rooms, leaderboards and links to games. **Check server** posts the saved address pair to
`/api/servers/check`. Protocol filters can add a title and board request. Leaderboards have their own
200-row, 32 KiB limit per saved server. **Check without saving** posts the typed pair to
`/api/play/preview` for a single Play snapshot without a saved reader credential or any change to the
Play target, last Play snapshot, saved list or history. **Use as Play target** is in Settings under Details.

**Run connection doctor on** (the button names the saved server) in game or server **Details** sends the saved pair
`server` and `status_url` with the title to `POST /api/doctor`. Only a matching saved entry can be checked. The doctor contacts its game address and leaves
the Play target alone. On Play the same request omits the pair and still checks the saved Play target.

Choosing a role or saving settings starts no server, broker or registration. Closing a browser tab leaves the controller
and its owned host running; launch the app again to reopen it. Stop server affects only that child. Stop app or
process termination revokes its game grants and stops its owned host. Independently started servers remain untouched.
Switching from active hosting to Play requires confirmation to stop the owned host.

App archives built from this source include `open-net-host` (`.exe` on Windows) beside the app. Keep them together.
App installation preserves a separately installed `open-net` server. New app installers refuse incomplete/older app
archives without the host member. Stop the app and host before updating: two or three executable replacements (app, host, optional window) are not
crash-atomic, although reported replacement failures trigger best-effort rollback. See [client updates](../docs/client-ui.md#install-and-update).

## Profiles, trophies and friends

Use Profile & backup to explicitly create a local identity or restore into an empty profile. In Trophies, choose a
developer catalog file, review/approve it and enable game reporting for its title. Give the resulting private descriptor
path to the recomp's SDK adapter; never share the descriptor contents. Revoke reporting explicitly or stop the app.
Reports and first local receipt times persist; they do not verify achievements and are not uploaded.

In Settings, select a friend companion's HTTPS origin and optional trusted CA file. Saving these settings contacts
nothing. Friends offers explicit registration, refresh and request/accept/decline/cancel/remove/block/unblock.
Snapshots are labeled cached with a timestamp; online presence is not provided. Each host independently owns
registration and friendship consent. Reusing a public identity at multiple hosts makes those registrations linkable.

The browser also downloads encrypted backups and restores an encrypted backup only when no profile exists at the
selected location. CLI commands remain available for automation and a different private profile directory. From the repository root:

```sh
open-net-app profile create --dir /private/player-profile --name 'Player'
open-net-app trophies install --dir /private/player-profile --input client/examples/app_trophies.json
open-net-app ui --profile-dir /private/player-profile
```

An open writer is exclusive: use the running app's actions, or stop that session before a separate mutating CLI
command. Read-only snapshots remain available. The [framework guide](../docs/app-framework.md) preserves the full
C/C++ SDK, broker protocol, TLS companion/allowlist and recovery instructions.

## Build and test

Go 1.26 or newer for the app; the server retains its own minimum in the root `go.mod`. From the repository root:

```sh
go build -o open-net-host ./server
(cd app && go build -mod=readonly -o ../open-net-app ./cmd/open-net-app)
./open-net-app
```

For a Windows browser build, use `open-net-host.exe` beside `open-net-app.exe`; the release builder applies
`-ldflags "-H=windowsgui"` to the app so normal launch does not open a console. A console build is useful for
interactive terminal development. `ui --server-binary PATH` can explicitly select a trusted compatible component;
the page cannot choose the owned server's program or its arguments. The only program the page can have the app start
is a saved game's, and that program and its arguments are set only by you in the wizard, the Games form on Play or in game Details; a link, a server, a
status page or a watched feed cannot set them (see [Play](#play)).

```sh
cd app
go vet ./...
go test -race ./...
```

The conformance tests build and drive the real standalone server. Required Host lifecycle tests fail if their owned
server build fails. The older protocol conformance tests retain their documented optional-tool skip behavior.
No browser automation or actual game is implied by the package test command.

## The terminal UI

```sh
open-net-app tui
open-net-app --profile-dir /private/player-profile  # advanced profile terminal screens
```

The TUI needs a usable terminal on stdin/stdout; Linux can open a supported terminal when needed. Packaged Windows
uses a GUI subsystem for normal browser launch; interactive terminal use may need a console build and is not native
Windows desktop evidence.

The chooser distinguishes Play, Host and Both. Host skips the player name/remote target and asks for a local bind;
Both stores that bind separately. Menus include Overview, Rooms, Leaderboards, Settings, Help, Profile, Trophies,
Friends and Host, with role-appropriate entries. Below 70 columns, menu and content are shown separately.

Use arrows or `j`/`k`, Enter and Esc; `r` refreshes, `s` saves Settings, `t` selects dark/light, `q` or Ctrl+C quits.
Host uses `s`, then `y` to confirm start, and `x` to stop. Quitting this terminal controller stops its owned host.
Trophies uses `g` to grant and `v` to revoke; Friends uses `e` to register, `f` to request, `a` to accept,
`d` to decline/cancel, `u` to remove and `b`/`x` to block/unblock. Friends and catalog/backup automation are also in the CLI.

The Rooms/Leaderboards protocol view uses a throwaway name and closes after each fetch. It does not join a game.
In the browser interface, a protocol check with no title ID lists no rooms (it stops after hello), and the Play page
says so; only a status URL also reports a count of unlisted rooms.
`f` in Settings, or Ctrl+F while entering a server, performs an explicit bounded LAN search; it does not cross subnets.
No server is shipped as a preset. The terminal respects `NO_COLOR`; the browser supports Dark, Light and System, and
custom colours for each mode (see [Colours](../docs/client-ui.md#colours)).

## Optional native HTTP status

The app backend and terminal interface can fetch a server's existing `/api/stats` directly. The listener must already
be enabled; selecting its URL starts no remote service. These reader credentials grant no hosting authority.

```ini
[server]
server = 127.0.0.1:36100
status_url = http://127.0.0.1:36101
status_token_file = /path/to/status-token
```

A token file is optional when the server needs none. It is a bounded regular file, up to 4096 bytes, read on refresh;
empty, oversized or control-containing values are refused. The backend sends the token only in an Authorization
header. Use HTTPS for remote token-bearing requests. URLs cannot contain credentials/query/fragment; redirects
and environment HTTP proxies are disabled. A base path is supported: `/status` becomes `/status/api/stats`.

HTTP has a two-second deadline within the five-second refresh budget. On failure the backend can use the game
protocol within the remaining budget and labels the fallback. A successful HTTP refresh opens no game connection.
Public room/member/age and board leader summaries are read-only; invite-only rooms remain counted without names.

### Server tab

The advanced terminal Server tab shows version, uptime, relay state, limits, refusals/drop counters and relay payload
rate from successive snapshots. Missing fields are labeled unavailable rather than zero; restart detection resets
rate comparisons. Status responses are bounded to 4 MiB, 32 KiB headers and 5000 rooms/boards; text is displayed safely
and large integers preserve precision. Browser Host control remains a separate local capability, not a status page action.

## Starting from the desktop

Normal launch opens an app-owned interface on literal 127.0.0.1 at an ephemeral port. The OS dispatcher receives a
private temporary HTML file, not an authentication secret in process arguments. It redirects to a one-use bootstrap
link valid for one minute; frontend code removes the fragment and exchanges it for a separate in-memory/sessionStorage
API capability. Launch-document cleanup is scheduled after 90 seconds. An interrupted/short-lived launcher can leave
an expired private document; it cannot reuse an already spent/expired bootstrap. Unix creation modes do not prove a
Windows private ACL: use a private per-user location.

Starting the app again with the same settings reopens the existing controller through an authenticated local
exchange; it does not duplicate or stop the owned host. Explicit conflicting profile/server selections are refused.
Shutdown checks the current locator against its last published file identity before removing it. Windows captures
that identity from the open publication file, including after republishing.
The browser interface loads no remote fonts/scripts/assets. Its appearance follows [undecuple/me](https://undecuple.github.io/me/).

For trusted local automation without opening the browser:

```sh
open-net-app ui --no-open --url-file /private/new-launch-link.txt
```

The output file must be new and contains a short-lived private launch link. Protect it; ordinary diagnostics print
only the token-free loopback base. `--window` (with `--no-open` and `--url-file`) is for `open-net-window`: the file then
holds a window key on a second line, and an app started that way takes actions only with a window key. [Client UI](../docs/client-ui.md) covers reopen, shutdown and troubleshooting.

## Add-server links

A server's owner can make the link for their own host: see [Make the link and a QR code for your own server](../docs/servers.md#make-the-link-and-a-qr-code-for-your-own-server) (the Host page, or `open-net-app invite HOST`).

A website can offer a link that adds a server to your Saved servers:

```text
open-net://add?server=play.example.org&port=36100&name=Friends
```

Clicking it starts the app, or the one already running, with **+ Add server** filled in and focused. In a
Host only workspace, or on first run before you choose a workspace, the app only says that Saved servers are on the Play
page; choose Play or Both (at the top of Settings once a workspace is chosen) and open the link again. The link saves nothing and makes no check.
**Add server** saves the entry. **Check without saving** tries the address once. The app still refreshes watched servers.
**Cancel** clears the form. The same works from a
terminal:

```sh
open-net-app open-url 'open-net://add?server=play.example.org'
open-net-app 'open-net://add?server=play.example.org'     # the link as the only argument, as a desktop handler passes it
```

A link is untrusted text from any web page, so the app reads it strictly and refuses anything else. A refused link opens
the app with a note that a link was refused; the note never shows the link's text, nothing is saved, nothing contacts the link's server, and the
reason is written to standard error for a terminal. These are the rules:

- `add` and `join` ([Join links](#join-links)) are the only actions. There is no link that connects, checks a server,
  starts a game, sets a game's program or arguments, or changes a setting.
- `server` (required) is a host name of letters, digits, dots and hyphens (at most 253 characters, 63 per label) whose
  last label starts with a letter, or an IPv4 or IPv6 address. No user name, path, port inside it, odd address forms such
  as `127.1` or `0x7f000001`, labels in hex or octal form. Percent-encoding is decoded first and the decoded value must follow the same rules.
- `port` (optional, default 36100) is a number from 1 to 65535. `name` (optional) is up to 64 printable characters; without
  it the form uses the host. No other settings, repeated settings, fragments or paths are accepted, and the whole link is at
  most 2048 bytes.

When the app is already running, the link goes to it over the same authenticated reopen exchange as a second launch: the
request proof covers the link, the running app checks it again, and only the page opened by that new one-use launch link
gets it. It is never stored.

**Registering the link handler.** `install.sh --app` writes `~/.local/share/applications/open-net.desktop` with
`MimeType=x-scheme-handler/open-net;` and `Exec="…/open-net-app" %u`
([`share/applications/open-net.desktop`](share/applications/open-net.desktop) is the same entry for packagers). If a browser
does not offer to open the link, make the app the handler once:

```sh
xdg-mime default open-net.desktop x-scheme-handler/open-net
```

`install.ps1 -App` registers `HKCU\Software\Classes\open-net` for the current user: `URL Protocol`, and
`shell\open\command` set to `"…\open-net-app.exe" open-url "%1"`.

**Turning links off.** On Linux, install with `--no-links` (the desktop entry then has no `MimeType` line and passes no link to the app), or delete
`~/.local/share/applications/open-net.desktop`, and remove any `x-scheme-handler/open-net` line from
`~/.config/mimeapps.list`. On Windows, install with `-NoLinks`, which removes the key, or run
`Remove-Item -Recurse HKCU:\Software\Classes\open-net`. The handler is the same for join links; game ports never register
one of their own.

## Join links

A website that lists rooms can offer a link per room that opens the app ready to join it:

```text
open-net://join?server=play.example.org:36100&title=NPWR00860_00&room=42
```

Clicking it opens the matching game page and focuses the join panel. The panel uses the last game started
for that title when available. Without a matching title the app opens Play. Either way it prepares the
same controls on Play / connect.

- the **Game server (host and port)** box set to that address. If it is one of your saved servers, its status URL is filled in too and the
  note names it; if not, the note says it is not in your saved servers and **Fill in Add server** fills in the Add server
  form (the same step as an [add link](#add-server-links)), which you then save with **Add server**;
- **Title communication ID** (under Protocol filters, opened) set to the title;
- the Public rooms table set to show only the exact title and room ID, once a successful check of the link's server
  after the link has listed rooms for this title or the whole server. Until then the table shows no rows and says "Room N will be shown after Save & check
  server", so the previous server's rooms are never shown as the link's. If the room is missing, the app says so. Use
  **Show all rooms** to go back to every room. The typed **Filter by game or room** box is left as it was;
- a **Join a room from a link** panel that says what the link asks for and from which server, shows the room ID with
  **Copy room ID**, and **Dismiss**. Dismiss closes the panel, clears the room and puts the Game server, status URL and
  title boxes back to your saved settings (the title to what it held before the link), so a later Enter cannot save or
  check the link's server. A new link replaces the room and the panel.

No server or setting is saved, and nothing contacts the link's server, until you press a button. Starting the app still
does its usual refresh of the servers you chose to watch. **Save & check server** is
the existing Play button: it saves the address as your Play target and asks the server for its rooms for that title. The
panel follows what you do: once the server is in your saved servers it drops **Fill in Add server**, and once you have
saved or checked it no longer says that nothing was saved. While the Play boxes hold unsaved edits, the doctor on Play waits. The game and server pages can still check their own saved server. A link never starts anything.
When a game in your [Games](#games-file) list has the link's title ID and a program, the panel shows **Play** with that game
(a list to choose from when several have it, with the one you last started for that title chosen first) and says in full what Play starts: the program path, its arguments and the
values it is given (see [Play](#play)). Play uses the link's server only once you saved it with **Fill in Add server** and
**Add server**; until then the panel says so. Without such a game the link stops at this preselection and the panel says
so: start the game yourself with this server in its connection settings (if a game in your list has this title on this
server, the panel says to press **Use** on it for the line to give the game), then choose the room in the game's online
lobby. Game ports never register a link handler; the app stays the only one.

A join link is read as strictly as an add link, with all three settings required, each once:

- `server` is `HOST` or `HOST:PORT`, with the same host and port rules as an add link; an IPv6 address with a port goes in
  brackets (`[2001:db8::1]:36100`), and no port means 36100.
- `title` is 1 to 12 letters, digits, `-` or `_`, as a game's title communication ID; it is shown in upper case. Play
  passes a title to a game only in the form 4 capital letters, 5 digits, `_` and 2 digits (`NPWR00860_00`).
- `room` is a decimal number without a sign or leading zero. The link parser accepts 1 through
  18446744073709551615. A room created by open-net fits in 1 through 9007199254740991.
  Play checks that smaller range again before passing `PSNR_ROOM` to a game.

No other settings (not even `port` or `name`), fragments or paths are accepted and the whole link is at most 2048 bytes.
A refused join link is handled like a refused add link: the app opens with the same note, never the link's text, no
server or setting is saved, nothing contacts any server named in the link, and the reason goes to standard error. A valid link reaches a running
app over the same authenticated reopen exchange as an add link (in its own signed `join` field), and only the page opened
by that new launch link gets it. In a Host only workspace, or on first run before you choose a workspace, the app only
shows a message that joining is done from the Play page: choose Play or Both (at the top of Settings once a
workspace is chosen), then open the link again.

```sh
open-net-app open-url 'open-net://join?server=play.example.org&title=NPWR00860_00&room=42'
```

## The check command

```sh
open-net-app check [-timeout 5s] HOST:PORT
open-net-app version
```

`check` uses a throwaway name/title, sends HELLO and SEARCH_ROOMS, prints reachability/round-trip results and closes.
It returns 0 for success, 1 for failure and 2 for malformed command arguments. It does not configure or connect your game.
Canceling a completed/partially sent request does not undo a server-side action; interrupted protocol writes close
the connection because a partial frame cannot safely be reused.

## Saved servers file

`servers.json` sits beside `open-net.ini` and holds the Play screen's saved-servers list:
`{"version": 1, "servers": [{"name": "...", "server": "host:port", "status_url": "..."}]}`. At most 64 entries, names of 1 to
64 characters without control characters, a `host:port` that the settings file would accept, an optional `http://` or
`https://` status URL without a user name or password, and no two entries with the same server and status URL once
host names are lower-cased and default ports dropped. Checking **Show this server's rooms** on any entry writes version 2
with `"partner": true` on each checked entry. This choice requires an HTTPS status URL, or an HTTP status URL on your local
network. With the choice off for every entry, the app writes version 1; older app builds read only version 1 and refuse a version 2 file whole. Export keeps the choice and import clears it for
each imported entry. The file is at most 64 KiB, mode 0600, and written by atomic replacement. The app accepts versions 1
and 2, and the room watching field is allowed only in version 2. Unknown fields and trailing data are refused. An unreadable
file is reported and never overwritten. Last-check results are not stored in this file; see Check history below. See
[Saved servers](../docs/client-ui.md#saved-servers).

Room watching contacts only saved servers with **Show this server's rooms** checked. While the desktop page is active, it
reads each watched server's status page about every 30 seconds, with up to 5 seconds of jitter. It waits 60 seconds after
two identical answers and up to 5 minutes after repeated failures. Each request is a GET from your address with no player
name or access token. Entries that share a status page share its requests and answers. Polling pauses after 15 seconds without
a state read. Results stay in memory. **Other servers you saved** shows the public rooms listed and the server's connected
clients. Each room shows its player count even when only some names are available. One player can occupy a slot in several
rooms. The app marks partial lists and out-of-date results. When an occupied room matches a title ID in Play or your Games
list (ignoring letter case), **Set as default server** lets you change the default for Play. This also works on a game
page. It leaves each game's saved server unchanged and starts no game.

## Check history file

`check-history.json` sits beside `servers.json` and keeps the last 10 finished Check results of each saved server on this
computer: `{"version": 1, "servers": [{"key": "...", "samples": [[time, status, ms, rooms]]}]}`, where `time` is Unix
seconds, `status` is 0 (unavailable) or 1 (reachable), `ms` is the round trip (0 unless reachable) and `rooms` is the room
count, at most 200, or -1 when the server was unavailable or the check read no room list. The `key` is the 64-character lowercase hex SHA-256 of the saved server's address and status URL, so the file holds
no names, room titles, error text, addresses or status URLs, and a long address makes no difference. Nothing is sent
anywhere. At most 64 servers, 64 KiB, mode 0600, written by atomic replacement. Removing a server, or changing its
address or status URL, deletes its history; renaming it keeps it. A file that is damaged or from a newer app is left as it is and
history stays off, and the Saved servers panel says so. The keys cannot be read back, but someone who has the file and already
knows an address can check whether it is in the list.

The server page and Saved servers table show **Recent checks** with one character per kept check, oldest first (a low, middle or
full block for a Fast, OK or Slow ping, a cross for no answer, named in words for screen readers), a line such as
"Answered 9 of last 10 · best 18 ms, worst 240 ms" and how long ago the newest check ran, or a dash with no history. The
page gets only counts, round trips and the newest time in the saved-servers state, never the file. **Clear** on a row, or
**Clear history** under the table after a confirmation step on the page, deletes those results (`POST
/api/servers/clear-history` with `{"server", "status_url"}` or `{"all": true}`, behind the same private session and Play role as
the other saved-server actions) and rewrites the file; `servers.json` and the latest result in the table are not changed.
When a write fails, the results stay cleared in the app, the panel says the history could not be saved, and the next
Check or list change writes the file again.

## Games file

`games.json` sits beside `open-net.ini` and holds the Play screen's games list:
`{"version": 1, "games": [{"name": "...", "server": "host:port", "status_url": "...", "player_name": "..."}]}`, version 2 with a
`"title_id": "..."` on some entries, or version 3 with a `"program"` and `"args"` on some entries. At most 64
entries and no two with the same name; a name of 1 to 64 characters without control or text-direction characters; `server` and `status_url` the
address pair of a saved server, valid as in the saved-servers file, with `server` made only of letters, digits, dots, dashes, underscores, colons and square brackets; an optional `player_name` that the settings file would accept
as an online ID (3 to 16 letters, digits, `-` or `_`), and an optional `title_id`, a title communication ID of up to 12 letters,
digits, `-` or `_`, for matching watched rooms; letters are stored in upper case. While any game has a title ID the file is version 2, which needs this app
version or newer: older builds refuse it whole and report it as unreadable. With no title IDs the app still writes version 1,
and a version 1 file with `title_id` is refused. `program` is the full path of the program **Play** starts for that game
(on Windows a drive-letter path to an `.exe`), and `args` its arguments, 1 to 1024 bytes each, at most 32, without
control, text-direction, line-separator or invisible characters (the same rule as `program`). `allow_shared: true` (written only when on, and only with a `program`) is the per-game option to
allow a program others can change (see [Play](#play)); it, too, needs version 3. `program_confirmed` (the program's resolved path, size, modification time and an identity of the
file: device, inode and change time on Linux, volume serial number, file index and change time on Windows) is written
by the app after you confirm a program at Play. While any game has a program the file is version 3, which needs this app
version or newer; without one the app writes version 2 or 1 as before, and an older version with these fields is refused.
The file is at most 64 KiB, mode 0600, written by atomic replacement,
and read strictly (unknown fields, a different version or trailing data are refused). An unreadable file is reported and never
overwritten. It holds no keys or tokens. The app starts a program from it only when you press Play (below). See
[Games](../docs/client-ui.md#games).

`games-last.json`, beside it, remembers which game you last started with **Play** for each title ID:
`{"version": 1, "last_used": {"NPWR00860_00": "game name"}}`. The join-link panel only uses it to choose that game first
in its list; you still press **Play**, and a program is still confirmed as above. A record whose game was removed,
renamed, or no longer has that title ID or a program is ignored and dropped at the next start; a missing or unreadable
file counts as empty and is replaced at the next start. It is written the same way as `games.json` (mode 0600, atomic
replacement) and holds only title IDs and game names.

`games-trophies.json`, beside it, remembers the trophy list you chose on a game page for a game whose title ID matches
no approved list: `{"version": 1, "trophy_lists": {"game name": "catalog ID"}}`, a catalog ID being 1 to 64 letters,
digits, dots, `-` or `_`. It only picks the list the game page shows; it never changes the title ID sent to a game or
server. It is a separate file so that `games.json` keeps the format older app builds read: they never open this one.
It is written only when a choice changes (mode 0600, atomic replacement); a choice follows its game through a rename
and goes when the game is removed. An unreadable file is left as it is: no choice is shown and a new one is refused.

### Play

**Play** starts a saved game's program, and only when you press it in the app window. The program is set only by you, in
the setup wizard or the Games form (**Add game** or **Edit**, also available in game Details); no link, server, status page, watched feed or import can set or change it or
its arguments.

- Saving a program checks it on this computer. Links in the path are resolved, and the resolved path is what is saved,
  shown, checked, confirmed and started. It must be a full path to an existing regular file (not a directory or
  device). On Linux and macOS the file must be executable, not writable by group or others, and owned by you or by root,
  and so must every folder above it up to `/`: each must belong to you or to root and be writable by no one else,
  unless it has the sticky bit (as `/tmp` does). Someone who can change such a folder could put another file in the
  program's place. A refusal names the file or folder.
- That rule refuses some common setups: a game on a shared NTFS or exFAT drive mounted open to everyone on Linux (as
  dual-boot Proton players often have, mode 777 or `umask=000`), a home folder writable by your group, and macOS
  `/Applications`, which the admin group can change. For such a game, tick **Allow this program even though other users
  can change it or its folders** in **Add game** or **Edit**. It lifts only the owner and write checks on the program
  and its folders, for that game; the file must still exist, be a regular executable file at a full path, and the
  Windows rules are unchanged. Windows has no owner or write check, so there the option lifts nothing; it is still
  saved, and turning it on or off still asks for the confirmation again. The risk, plainly: any other user or program
  on this computer that can write to that file or one of those folders can replace the program or what it runs, and
  Play would then run their code as you. Use it only for a drive or folder no one you do not trust can write to, and
  prefer fixing the mount or the folder when you can: for an NTFS or exFAT drive, mount it as yours with
  `uid=<your uid>,gid=<your gid>,umask=022` (or `fmask=022,dmask=022`) in `/etc/fstab`, which keeps the files
  executable but lets only you change them; for a folder you own, `chmod go-w`. In the app only the Games form sets the option;
  no link, server or import can (a hand edit of `games.json` can, like any other field). While the program or a folder
  above it is still open to others, the option cannot be turned off: saving the game without it is refused, as adding it
  would be. While it is on, the Play confirmation says that other users of this computer may be
  able to change what the program runs, and does not promise to notice a replaced file (another user could swap it
  between the check and the start); turning it on or off asks for the confirmation again.
  On Windows only an `.exe` is accepted (a `.bat` or `.cmd` file would run through `cmd.exe`, a shell), with a drive
  letter, no `:` after the drive, no device name such as `CON` or `COM1` as any part, and no part ending in `.` or a
  space. For a launcher script on Windows, use an `.exe` that runs it. Proton or Wine games use a launcher program you
  pick, such as a script on Linux. The check runs again at every Play; if the saved path has since become a link, Play
  refuses until you save the program again.
- The first Play after a program, its arguments or the option above are set or changed shows the full resolved path and each argument on
  its own line, as entered, and asks you to confirm. The answer is remembered for that game until the resolved path,
  any argument or the option changes, or the file there is replaced or written to: the app compares its size and modification time
  and, on Linux, its device, inode and change time, on Windows its volume serial number, file index and change time. It
  does not check what the program itself runs or reads. The confirmation guards against a program you did not mean to
  run, set by mistake or changed on disk; it is not a protection against someone who holds the session token (see the
  last point), who can confirm as well as you can.
- The app starts the program directly with its own path: no shell, no search of `PATH`. That is only about how Play
  starts it. You can choose a shell or interpreter as the program (`cmd.exe`, `powershell.exe`, `wsl.exe`, `/bin/sh`,
  `python3`), and its arguments then do what they say, such as running a command or a script; choose one only when
  that is what you want. Its arguments are the saved ones, one per box, exactly as typed. Its working folder is the
  program's folder, it gets no input, its output is discarded, and it runs on its own: the app does not wait for it or
  read anything from it. On Linux no open file of the app other than standard input, output and error (descriptors 0
  to 2) reaches it, and on Windows only the standard handles are passed; other Unix systems are not covered by this.
- Its environment is the app's own with every `PSNR_*` variable removed, plus `PSNR_SERVER=host:port` (the game's saved
  server, or a join link's server once you saved it), `PSNR_TITLE` (the title ID, 4 capital letters, 5 digits, `_` and 2
  digits) when the game or link has one, and `PSNR_ROOM` (a room number from 1 to 9007199254740991) only for Play from a join
  link's panel. Each value is checked first; a value that fails its check is not sent, nothing starts, and Play says why.
- The request names the saved game and carries what the page showed (program, a key for the program and its arguments,
  server, title, room). The app refuses it when that no longer matches: after an edit in another tab, or when a newer
  join link has arrived since the page showed the room (then open the newest link). In a join link's panel, Play takes
  no click for about a second after the link is shown.
- Session token: in a browser tab, anyone holding the app's session token can set a program and confirm it, and so run
  a program as you; the app cannot tell a click from a request made with the token, so the confirmation above does not
  stop them. What stops that is how the token is kept: it is handed only to the page through a one-use launch link,
  every request must come from the app's own loopback origin (Host, Origin and Sec-Fetch checks), and the page's
  Content Security Policy allows no outside script. Without the token, that origin gets only the page, its script and
  style, and an empty answer for the browser's tab icon request (`/favicon.ico`).
- Window key: when `open-net-window` started the app (the usual start when the window is installed), the token alone is
  not enough. Every action, Play and program changes included, must also carry a window key that the app hands only to
  the window, through the same private file as the launch link; the window gives it to its own page, which sends it
  with each request and never stores it. A browser tab opened onto that app can look but not change anything; to use a
  browser tab, close the window and start the app with `open-net-app ui --browser`. An app started in a browser keeps the
  token-only rules. See [Client UI](../docs/client-ui.md#window-key) for what the key does and does not cover.

Without a program, a game works as before: **Use** shows the line to give it. A game that does not read `PSNR_ROOM`
still lands on the right server; choose the room in its lobby.

## Settings file

Settings live in `$XDG_CONFIG_HOME/open-net/open-net.ini` when that variable is absolute, else
`~/.config/open-net/open-net.ini`; Windows uses `%APPDATA%\open-net\open-net.ini`. The profile defaults to its `profile/`
subdirectory. `ui --config FILE --profile-dir DIR` selects separate locations; directories containing private state
must be private. INI writes preserve unknown keys/comments and use temporary replacement.

| Section | Key | Meaning |
|---|---|---|
| `[app]` | `mode` | `play`, `host` or `both`; selecting it starts nothing |
| `[app]` | `theme` | `dark`, `light` or `system`; browser defaults to dark |
| `[app]` | `setup_done` | `true` or `false` for the Getting started checklist. An older file with a chosen workspace and no value counts as done. Skipping the wizard opens the checklist. Finishing either setup marks it done. |
| `[app]` | `wizard_seen` | `true` after saving the wizard’s workspace choice or skipping it. A new installation starts with neither flag set. Older INI readers preserve unknown entries when saving. |
| `[player]` | `name` | Optional player display name; Host needs none |
| `[server]` | `server` | Remote game target, `HOST:PORT` |
| `[server]` | `status_url` | Explicit HTTP(S) read-only status base |
| `[server]` | `status_token_file` | Optional local reader-token path; never shown in the frontend |
| `[host]` | `address` | Independent literal game IP:port; defaults to 127.0.0.1:36100 |
| `[host]` | `relay` | `true` or `false`; applied on explicit host start |
| `[social]` | `origin` | Explicit HTTPS friend companion origin |
| `[social]` | `ca_file` | Optional locally trusted CA path; otherwise system trust |
| `[colours]` | `dark_background` ... `light_bad` | The browser's custom colours: `MODE_SLOT`, with mode `dark` or `light` and slot `background`, `surface`, `text`, `muted`, `accent`, `good`, `warn` or `bad`, each `#rrggbb`. A missing or bad value uses the default for that slot and never stops the file loading; Settings writes only colours that differ from the default. See [Colours](../docs/client-ui.md#colours) |

There are no includes, execution, interpolation or `~` expansion. Unknown lines are retained; duplicate known keys
and invalid known values are refused. Credentials are not stored in the shared game networking INI.

## Dependencies

The server module has none. The app module has these, pinned in `go.mod` and `go.sum` (`go mod verify` checks them, CI builds
with `-mod=readonly`, and `govulncheck` runs on the module):

| Module | Version | Why | Licence |
|---|---|---|---|
| [charm.land/bubbletea/v2](https://github.com/charmbracelet/bubbletea) | v2.3.0 | the terminal UI's event loop and renderer | MIT |
| [charm.land/lipgloss/v2](https://github.com/charmbracelet/lipgloss) | v2.1.1 | colours, frames and layout | MIT |
| [github.com/charmbracelet/x/term](https://github.com/charmbracelet/x) | v0.2.2 | the "is this a terminal" check (already needed by the two above) | MIT |

The `open-net-app` archives carry the licence texts of these modules in `THIRD-PARTY-GO.txt`. The program also links the modules those three need: `github.com/bits-and-blooms/bitset` (BSD-3-Clause), `github.com/charmbracelet/colorprofile`, `ultraviolet`, `x/ansi`, `x/termios`
and `x/windows` (MIT), `github.com/clipperhouse/displaywidth` and `uax29/v2` (MIT), `github.com/lucasb-eyer/go-colorful` (MIT),
`github.com/mattn/go-runewidth` (MIT), `github.com/muesli/cancelreader` (MIT), `github.com/rivo/uniseg` (MIT),
`github.com/xo/terminfo` (MIT), and `golang.org/x/sync` and `golang.org/x/sys` (BSD-3-Clause). The framework also uses the
already pinned `golang.org/x/sys` directly for OS writer locks and Windows atomic replacement. No dependency version
is added or changed by the framework. The module graph (`go list -m all`)
also has modules that only their tests or their own dependencies' tests use (`aymanbagabas/go-udiff`, `charm.land/cvt`,
`charmbracelet/x/exp/golden`, `charmbracelet/x/exp/ordered`, `clipperhouse/stringish`, `golang.org/x/exp`); they are not built into the program. None needs cgo. Bubbles is not used.

## What the client does not do yet

The app starts a game only through [Play](#play) and does not join rooms itself; it does not implement a recomp's trophy/HLE semantics, verify earned trophies, award platinum,
upload trophies or provide live friend presence/invitations. It does not authenticate legacy gameplay names or create
GitHub/Discord verification badges. Extra theme presets remain a separate feature, and the terminal UI does not use
the browser's custom colours.

Windows/Linux binaries are built. Linux synthetic browser/host/SDK checks and Windows PE controller/profile/SDK
checks under Wine provide separate evidence; Wine is not native Windows. The Windows server's UDP setup is unsupported
by the tested Wine environment (`WSAIoctl`, error 10045), so native Windows hosting is not established by those runs.
No physical Windows desktop, native Windows game runtime, real title or hosted deployment is certified.
