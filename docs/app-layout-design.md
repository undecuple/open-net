# Design note: a library-style layout for the desktop client

**Steps a to c are built.** The [sidebar](client-ui.md#sidebar) opens a [game page](client-ui.md#game-page) or a [server page](client-ui.md#server-page). Home stays the start page.
For current behaviour, start on a game to play or on a saved server to check connectivity.
[Hosting](client-ui.md) remains an optional workspace. The separate [status dashboard](running.md#status-page-appearance)
is read-only.

The four-item lists in decision 9 are built: the sidebar shows the 4 most recent games and servers, then All links.
Step d remains a proposal ([decisions](#8-decisions)). Sizes of work are ESTIMATEs. “Today” below describes
the [desktop client](client-ui.md) before step a.

[Bottles](https://usebottles.com/) inspired the searchable sidebar, grouped settings and primary action on
each game page. The client still runs in `open-net-window` or a browser on Windows and Linux. It uses
system fonts and the project palette, with [custom colours](client-ui.md#colours). The read-only
[server page](running.md#status-page-appearance) uses the same layout conventions.

## Contents

- [What we take from Bottles](#what-we-take-from-bottles)
- [1. Today's layout and where a new player gets stuck](#1-todays-layout-and-where-a-new-player-gets-stuck)
- [2. The proposed layout](#2-the-proposed-layout)
- [3. Feature map](#3-feature-map)
- [4. Wording](#4-wording)
- [5. Accessibility and keyboard](#5-accessibility-and-keyboard)
- [6. What it costs](#6-what-it-costs)
- [7. How to check it is friendlier](#7-how-to-check-it-is-friendlier)
- [8. Decisions](#8-decisions)

## What we take from Bottles

Bottles is GPL-3.0 ([repository](https://github.com/bottlesdevs/Bottles)) and built with GTK4 and libadwaita. We take
the **structure only**: no code, artwork, icons or wording are copied, and our interface stays HTML, CSS and plain
script. What its documentation shows:

- **First run:** a short onboarding wizard, then an empty bottles view; you press the **+** button at the top left to
  create the first bottle ([First run](https://docs.usebottles.com/getting-started/first-run)).
- **One main action per item:** on a bottle's page, "under the bottle name" sits a **Run executable** button; an arrow
  beside it opens **Run with arguments**
  ([Run .exe files](https://docs.usebottles.com/bottles/run-.exe-.msi-.bat-.lnk-files)).
- **Details tucked away:** each program in a bottle has a play button on its right; its options (launch options and
  more) are in a three-dot menu ([Programs](https://docs.usebottles.com/bottles/programs)). Per-bottle preferences are
  grouped in sections ([Bottle preferences](https://docs.usebottles.com/bottles/preferences)); app-wide preferences are a
  separate page from the main menu ([App preferences](https://docs.usebottles.com/bottles/app-preferences)).

The list of items with search is the maintainers' summary of Bottles' main window; the documentation pages above do not
describe it, so this note does not rely on how Bottles draws it.

## 1. Today's layout and where a new player gets stuck

Today the client is a header (Play, Host and Both buttons, **Refresh local view**), an activity line (Play, Host,
Trophies, **Stop app**), a row of tabs (Home, Play / connect, Host server, Trophies, Friends, Profile & backup, Settings)
and one page per tab. The Play page holds almost everything a player needs, stacked in this order
([Play](client-ui.md#play-and-read-only-snapshots), [Saved servers](client-ui.md#saved-servers), [Games](client-ui.md#games)):

1. Join a room from a link (only after a join link)
2. Game server (the Play target form: saved-server picker, address, status URL, Protocol filters, **Save & check server**)
3. Copy address, and hints after a failed check
4. Connection doctor
5. Find on your network
6. Other servers you saved (only when you watch rooms)
7. Saved servers (form and table)
8. Games (form and table, with **Play** on each row)
9. Public rooms, Leaderboards

**Steps from opening the app to pressing Play on a saved game** (a game with a program, setup finished):

| Today | Proposed |
|---|---|
| 1. The app opens on **Home**, which has no Play button | 1. The app opens on the game you last started (or the only one) |
| 2. Press the **Play / connect** tab | 2. Press **Play** |
| 3. Scroll past six panels to **Games** | |
| 4. Press **Play** on the game's row | |
| 2 presses and a long scroll; plus **Start it** the first time | 1 press; plus **Start it** the first time |

**From a fresh install to the first Play** (one server, one game):

| Today | Proposed |
|---|---|
| Choose a workspace card; the Getting started checklist's first row sends you to the **Game server** form, which sets the Play target but does not add a saved server; scroll down to **Saved servers** and add it; scroll down to **Games**, add the game choosing that server and typing the program path; press **Play**; **Start it** | Choose "Play games"; press **+ Add game** in the empty Games list; type the game's name, the server address (or pick a saved server) and the program path; **Add game** opens the game page; press **Play**; **Start it** |
| 7 presses, 4 typed boxes, 2 long scrolls, and one likely wrong turn (the Play target form) | 5 presses, 3 or 4 typed boxes, no scroll |

Pain points, with where they are:

- **Three places take a server address** that mean different things: the Play page's Game server form (the Play target),
  the Saved servers form, and Settings' Play target panel. A game can only use a *saved* server, but the checklist
  points at the Play target form first ([Choose a workspace](client-ui.md#choose-a-workspace)).
- **Play is at the bottom of the Play page.** The page is named after the action, but the action is in the eighth panel.
- **The first screens are full of terms** a player has not met: workspace, Play / connect, Host, Both, Play target,
  status URL, Protocol filters, title communication ID, Reachable, read-only snapshot, owned host, relay, friend relay,
  game reporting, catalog, Refresh local view, "Trophies · local service off", "Player workspace", "Personal extras /
  offline". The glossary explains them, but at the bottom of the page.
- **Long safety text sits above the controls** (for example the Games panel's note and the doctor's paragraph). It is
  right and must stay, but it is the first thing a player reads.
- **Home repeats** the Play and Host summaries but cannot start a game.
- **Per-game things are spread out:** the game's server is in Saved servers, its rooms are in Public rooms or Other
  servers you saved, its title ID is in the Games form and again in Protocol filters, and its trophies are on Trophies.

## 2. The proposed layout

A sidebar on the left lists what you have; the page on the right shows the one item you chose. The header keeps the
brand, the version and a search box. The activity line becomes small status marks in the sidebar.

### Sidebar

| Section | Shown | Items | Add |
|---|---|---|---|
| Search | always | finds games and servers by name as you type, including those not shown in the short lists; contacts nothing | |
| **Games** | Play, Both | the **4 most recent** saved games (by last opened or played; a newly added game counts as recent), each with its name and a status mark (`▶ ready`, `! no program`, `✕ server removed`); then **All games (N) ›** when there are more than 4 | **+ Add game** |
| **Servers** | Play, Both | the **4 most recent** saved servers (by last opened or checked; a newly added server counts as recent), each with its name and the last check in words (`✓ Answers`, `✕ No answer`, `– Not checked`), with the room count when known (`✓ Answers · 3 rooms`) or `Watching` when you watch it (built); then **All servers (N) ›** when there are more than 4 | **+ Add server** |
| **Your server** | Host, Both | one row: `● running` or `○ stopped` | |
| (below a rule) | | **Trophies** (count), **Friends** (count), **Profile & backup**, **Settings** | |
| (bottom) | | **What do these words mean?**, **Stop app** | |

In a Host only workspace the sidebar shows Your server, then Settings, as today's Host workspace hides the player pages.

**Short lists ([decision 9](#8-decisions)).** So the sidebar stays short with many saved items, Games and Servers show
only the 4 most recent. **All games (N) ›** opens the Games list page: every saved game with its own search, sorting
(recent, name) and **+ Add game**; **All servers (N) ›** is the Servers section page, which also holds the list-wide
actions. With 4 or fewer there is no All link. Opening an item that is not among the 4 shows it on its page and makes
it recent, so it joins the short list. The sidebar search covers every saved item, not just the 4 shown.

### Game page

The page of one saved game. One big **Play** button; everything else is quieter.

- **Play** (only when the game has a program; otherwise **Set the program** opens Details with the program box focused).
  It runs today's Play with its confirmation unchanged.
- **Server:** the saved server the game uses, as a drop-down of saved servers. Changing it saves the game (the same
  request as Edit today).
- **Status in plain words:** "Server answers · checked 2 min ago · 18 ms", "No answer at the last check", or "Not checked
  yet", with **Check server** (today's saved-server Check).
- **Your name in this game** (the game's online ID, or "your default name").
- **Rooms for this game** on its server, when a check or a watched feed listed some (today's Public rooms filtered by the
  game's title ID, and **Set as default server**).
- **Trophies for this game** when a trophy list with the same title ID is approved; otherwise a link to Trophies.
  **Friends**: a link to Friends. The app has no online presence, so the page does not claim to know which friends play.
- **Details** (closed by default): program path, arguments, **Allow this program even though other users can change it
  or its folders**, title communication ID, the line to give your game with **Copy line**, board ID and leaderboard
  request (today's Protocol filters), the **Connection doctor** with **Copy report**, the reminder that a check is not a
  game session, **Edit**, **Remove**.

### Server page

One saved server. Main action: **Check server**.

- Address and status page address, each with **Copy**; the "local network address" tag.
- Last check in plain words, Ping, Rooms, and **Recent checks** with **Clear**.
- **Show this server's rooms** (watching), and the rooms and leaderboards from the last check or feed, with the room
  filter, Members and the display-name rule unchanged.
- **Games that use this server**, each linking to its game page.
- **Details:** **Connection doctor**, Protocol filters, **Edit**, **Remove**. "Use as Play target" moves to
  Settings → Details ([decision 3](#8-decisions)).
- The Servers section's own page (its heading in the sidebar) holds the list-wide actions: **Check all**,
  **Export list**, **Import a list**, **Clear history**, and the count "3 of 64".
- **+ Add server** opens a form with **Find nearby servers** under it (the broadcast keeps its confirmation), and a
  **Check without saving** that is today's Play target check for an address you only want to try.

### Host page

Shown in Host and Both. Main action: **Start server** or **Stop server**.

- Status: "Running on 192.0.2.10:36100 since 14:02" or "Stopped".
- **What to give friends** (today's panel, unchanged) right under the button.
- **Host status** with **Refresh status**.
- **Details:** listen address, relay, **Add as a saved server** (the Play target is no longer a player-facing idea,
  [decision 3](#8-decisions)), the ownership note, and the terminal command.

### Empty states and first run

- **First run** keeps today's three choices, in plain words: "Play games online", "Run a server for friends", "Both". The
  choice still starts nothing and is changed later in Settings. The header's Play / Host / Both buttons move to
  Settings.
- **Getting started** becomes the empty Games page rather than a separate page: three numbered rows ("Add a server",
  "Add a game", "Press Play") with the same done marks, read only from saved settings, and **Skip setup** / **Finish
  setup** as today (`setup_done` is unchanged). For Host it is the empty Host page: "Choose who can join", "Start
  server", "Give friends the address".
- **Empty Servers:** "No saved servers yet." with **+ Add server**, **Find nearby servers** and a link to
  [Servers you can try](servers.md).
- **A join or add-server link** opens the game page of a matching game (join), or **+ Add server** filled in (add), with
  today's notes; in a Host only workspace it says where to go, as today.

### First-run setup wizard

On first run the app opens a short setup wizard instead of leaving a new player to find the forms. It does the setup
with the player, one full screen at a time, and every screen can be skipped. It is the same work the Getting started rows
describe; a player who skips lands on those rows, so nothing is lost by leaving early.

| Screen | Asks | Does when you press Next |
|---|---|---|
| 1 of 4: What do you want to do? | The three first-run choices ("Play games online", "Run a server for friends", "Both") | Saves the workspace; starts nothing |
| 2 of 4: Add the server you play on (Play, Both) | Address and a name; **Find nearby servers** with its existing question before the broadcast; a line saying a friend or community gives you the address, and a link to [Servers you can try](servers.md) | Saves the server with today's request; contacts it only if you press **Check it** |
| 3 of 4: Add your game (Play, Both) | Game name, the server from screen 2 (or another saved one), the program path | Saves the game with today's request; title ID and the rest stay in the game's Details |
| 4 of 4: Ready | A short summary of what was saved, and where things are now (the sidebar) | Opens the new game's page with **Play** focused; does not start the game |

- **Host only:** screens 2 and 3 become "Choose who can join" (listen address and relay, today's host settings) and
  "Start your server?" with **Start server** as an explicit button (Next alone starts nothing); screen 4 shows the
  address to give friends.
- **Rules:** **Skip** on any screen ends the wizard and marks it seen; **Back** keeps what was typed; nothing is sent to
  any server, and no broadcast goes out, unless the player presses the button that says so; a value that fails today's
  checks shows today's message on that screen. The wizard is shown once per settings file (a new `wizard_seen` next to
  `setup_done`); a settings file that already has `setup_done` never shows it. **Run the setup wizard again** sits
  under the glossary and in Settings.
- **Keyboard and screen reader:** each screen is a dialog with its heading focused on open, "2 of 4" in the heading,
  Enter for Next only when the screen's fields are valid, Escape for Skip after a confirmation, and focus returned to the
  game page's **Play** at the end.
- **Tests** (node, in `tools/client_ui.test.js`): the wizard shows once on a new settings file and never with
  `setup_done`; Skip on each screen marks it seen and lands on Getting started; Next saves with today's requests and no
  other request is sent (fetch recorded); Find nearby servers still asks first; Host only never starts the server on
  Next; Back keeps typed values; the end focuses Play; Run the setup wizard again reopens it. Each with a must-fail control.

```
┌ open-net · first run ─────────────── 2 of 4 ┐
│ Add the server you play on                  │
│                                             │
│ Address  [ 192.0.2.10:36100              ]  │
│ Name     [ Friends' server               ]  │
│ [ Find nearby servers ]                     │
│                                             │
│ A friend or community gives you this        │
│ address. Servers you can try ›              │
│                                             │
│ [ Skip ]                 [ Back ] [ Next ▶ ]│
└─────────────────────────────────────────────┘
```

### Wireframes

First run (unchanged in what it does):

```text
╔══════════════════════════════════════════════════════════════════╗
║ >_ open-net                                        v0.x · local  ║
╠══════════════════════════════════════════════════════════════════╣
║  What do you want to do?                                         ║
║  ┌──────────────────┐ ┌──────────────────┐ ┌──────────────────┐  ║
║  │ 01 PLAY GAMES    │ │ 02 RUN A SERVER  │ │ 03 BOTH          │  ║
║  │ Add your games   │ │ Start a server   │ │ Play, and run a  │  ║
║  │ and press Play.  │ │ for friends.     │ │ server too.      │  ║
║  └──────────────────┘ └──────────────────┘ └──────────────────┘  ║
║  Choosing starts nothing and signs you into nothing.             ║
╚══════════════════════════════════════════════════════════════════╝
```

Games list (empty), the Getting started rows:

```text
╔═════════════════════╦════════════════════════════════════════════╗
║ [ search        ]   ║  Games                                     ║
║ GAMES        [+]    ║  No games yet. Three steps:                ║
║  (none)             ║   [ ] 1. Add a server   [ + Add server ]   ║
║ SERVERS      [+]    ║   [ ] 2. Add a game     [ + Add game ]     ║
║  (none)             ║   [ ] 3. Press Play                        ║
║ ─────────────────   ║  Nothing is contacted until you press a    ║
║ Trophies 0          ║  button.                  [ Skip setup ]   ║
║ Friends 0           ║                                            ║
║ Profile & backup    ║                                            ║
║ Settings            ║                                            ║
║ ─────────────────   ║                                            ║
║ ? Words   Stop app  ║                                            ║
╚═════════════════════╩════════════════════════════════════════════╝
```

Games list and a game page:

```text
╔═════════════════════╦════════════════════════════════════════════╗
║ [ search        ]   ║  My game                                   ║
║ GAMES        [+]    ║  ┌────────────┐                            ║
║ > My game  ▶ ready  ║  │  ▶ PLAY    │                            ║
║   Other    ! prog.  ║  └────────────┘                            ║
║ SERVERS      [+]    ║  Server    [ Friends' server        v ]    ║
║   Friends' ✓ answers║  Status    ✓ Server answers · 2 min ago    ║
║   Test     – not ch.║            18 ms (fast)   [ Check server ] ║
║ YOUR SERVER         ║  Your name Gamer_9                         ║
║   Local    ○ stopped║  Rooms     1 room, 2 players  [ Show ]     ║
║ ─────────────────   ║  Trophies  3 of 12   ·   Friends →         ║
║ Trophies 3          ║  ▸ Details  program, arguments, game ID,   ║
║ Friends 2           ║             line for your game, connection ║
║ Profile & backup    ║             doctor, edit, remove           ║
║ Settings            ║                                            ║
╚═════════════════════╩════════════════════════════════════════════╝
```

Server page:

```text
╔═════════════════════╦════════════════════════════════════════════╗
║ ...                 ║  Friends' server          [ Check server ] ║
║ SERVERS      [+]    ║  Address  play.example.org:36100  [ Copy ] ║
║ > Friends' ✓ answers║  Status   https://play.example.org/status  ║
║   Test     – not ch.║  Last     ✓ Server answers · 18 ms · 1 room║
║ [ Check all ] ...   ║  Recent   ▂▂▂▄▂▂▂▂▂▂ Answered 10 of last 10║
║                     ║  [x] Show this server's rooms              ║
║                     ║  Rooms    Room 7 · NPWR00001_00 · 2 of 4   ║
║                     ║  Games    My game →                        ║
║                     ║  ▸ Details  connection doctor, protocol    ║
║                     ║             filters, edit, remove          ║
╚═════════════════════╩════════════════════════════════════════════╝
```

Host page:

```text
╔═════════════════════╦════════════════════════════════════════════╗
║ ...                 ║  Your server                               ║
║ YOUR SERVER         ║  ● Running on 192.0.2.10:36100 since 14:02 ║
║ > Local   ● running ║  ┌────────────────┐                        ║
║                     ║  │  ■ STOP SERVER │                        ║
║                     ║  └────────────────┘                        ║
║                     ║  Give friends                              ║
║                     ║   192.0.2.10:36100  private network [Copy] ║
║                     ║  Status   2 players · 1 room [ Refresh ]   ║
║                     ║  ▸ Details  listen address, relay, use as  ║
║                     ║             Play target, terminal command  ║
╚═════════════════════╩════════════════════════════════════════════╝
```

Narrow window (under 720 px): the sidebar and the page take turns.

```text
┌───────────────────────────┐     ┌───────────────────────────┐
│ >_ open-net        [≡]    │     │ < Games          My game  │
│ [ search            ]     │     │ ┌───────────────────────┐ │
│ GAMES              [+]    │ ──> │ │       ▶ PLAY          │ │
│  My game      ▶ ready     │     │ └───────────────────────┘ │
│  Other        ! prog.     │     │ Server  Friends' server v │
│ SERVERS            [+]    │     │ ✓ Server answers · 2 min  │
│  Friends'     ✓ answers   │     │ ▸ Details                 │
│ Trophies · Friends · ...  │     │                           │
└───────────────────────────┘     └───────────────────────────┘
```

## 3. Feature map

Every current control keeps a place. "Details" means the closed **Details** part of a page.

| Today (page: control) | Proposed place |
|---|---|
| Header: Play / Host / Both buttons | Settings (first group); first run |
| Header: **Refresh local view** | Footer, beside the session line |
| Activity line: Play, Host, Trophies status | Sidebar marks on games, servers, Your server and Trophies |
| Activity line: **Stop app** | Sidebar bottom |
| Welcome: three role cards | First run, reworded |
| Getting started checklist, **Skip setup** / **Finish setup** | Empty Games page (Play, Both) or empty Host page (Host) |
| Tabs | Sidebar |
| Home: Play card, **Check**, now playing (built: replaced by each game card's server status and **▶ Play**) | Game page status and **Check server**; server page |
| Home: Host card, **Stop host** | Host page; sidebar mark |
| Home: Trophies and Friends cards | Sidebar counts; Trophies and Friends pages |
| Home: "The client is optional" callout | Empty Games page; glossary |
| Play: server notice banner | Server page and the game pages that use it |
| Play: Join a room from a link (room ID, **Copy room ID**, **Fill in Add server**, **Dismiss**, game choice, **Play**) | Game page of the matching game; **+ Add server** when the server is not saved |
| Play: Game server form, **Save & check server**, check time, age, next step | **+ Add server** → **Check without saving**; game and server status lines |
| Play: **Fill from a saved server**, **Manage saved servers** | Game page server drop-down; Servers section |
| Play: Protocol filters (title ID, board ID, leaderboard request) | Details on game and server pages |
| Play: **Copy address**, failure hints | Server page (**Copy**; hints under a failed status) |
| Play: Connection doctor, **Copy report** | Details on game and server pages |
| Play: Find on your network (confirm, **Use**) | **+ Add server** page |
| Play: Other servers you saved (rooms, Members, **Set as default server**) | Each server page; game page "Rooms for this game" |
| Play: Saved servers form (name, address, status URL, **Show this server's rooms**, **Add server**, **Cancel**) | **+ Add server**; Edit in server Details |
| Play: Saved servers table (status, last check, Ping, Rooms, Recent checks) | Sidebar mark; server page |
| Saved server row: **Copy address**, **Check**, **Use**, **Edit**, **Remove**, **Clear** | Server page (Check, Copy, Clear); Details (Use, Edit, Remove) |
| **Check all**, **Export list**, **Import a list**, **Clear history** | Servers section page |
| Play: Games form (name, saved server, online ID, title ID, program, arguments, allow option, **Add game**, **Cancel edit**) | **+ Add game** (name, server, program); the rest in game Details |
| Games row: **Play**, **Use**, **Edit**, **Remove**; "Server removed" | Game page **Play**; Details (line to give your game replaces Use's visible result, Edit, Remove); sidebar mark |
| Give your game this line, **Copy line** | Game Details |
| "A successful check is ... not a live game session" | Details on game and server pages; glossary |
| Public rooms (filter, Has free slots, linked room, **Show all rooms**), Leaderboards | Server page; game page filtered to its title ID |
| Host: owned server facts, What to give friends, Host status, form, **Save & start host**, **Stop owned host**, **Use this host as Play target**, ownership callout | Host page; listen address, relay, Use and callout in Details |
| Trophies, Friends, Profile & backup pages | Unchanged pages under the sidebar rule |
| Settings: workspace, appearance, display name | Settings (workspace reworded) |
| Settings: Play target panel | Settings → Details ("Advanced: Play target") |
| Settings: friend relay, local host, Colours (all controls) | Settings, unchanged |
| Glossary | Sidebar bottom, opens in place; also a "?" beside each first-level word |
| Footer, confirm dialog, `noscript` | Unchanged |
| Add-server and join links | As in the join row above; texts unchanged |

Nothing is dropped. What moves behind Details: program and arguments, the allow option, title ID, the game line,
Protocol filters, the doctor, Edit and Remove, Use, and the Settings Play target.

## 4. Wording

First-level words become plain; the exact wording stays one click away (Details, the "?" beside a word, or the
glossary).

| Today | First level | Kept in Details or the glossary |
|---|---|---|
| Workspace: Play / connect, Host, Both | Play games online, Run a server for friends, Both | "Workspace" and the role rules |
| Play target | The server this game uses | Play target (for the terminal UI and `check`) |
| Reachable | Server answers | The last check completed; it is not a game session |
| Unavailable | No answer | The failure kind and the hints |
| Save & check server | Check server | Saving and checking are separate steps |
| Status URL | Status page (optional) | Status URL, and what it is read for |
| Protocol filters, title communication ID | Game ID (optional) | Title communication ID, board ID |
| Online ID for this game | Your name in this game | Not checked, not protected by a password |
| Owned host, owned local server | Your server | Owned host; a server you started yourself is never touched |
| Save & start host / Stop owned host | Start server / Stop server | What stopping drops (rooms and scores in memory) |
| Listen on | Who can join (this computer, your network, the internet) | The literal listen address |
| Enable game traffic relay | Pass traffic for players who cannot connect directly | Relay (on a host) |
| Friend relay | Friends service | Friend relay, HTTPS origin, CA file |
| Enable game reporting / grant | Let this game record trophies | Grant, descriptor path |
| Approve a developer catalog | Add a trophy list | Catalog, validation rules |
| Refresh local view | Refresh | Reads local state only |
| Read-only snapshot | Last check | Snapshot |

`TestPageHasPlainWordsGlossary` lists today's glossary terms. The glossary keeps them all, with the new words added as
entries that point to them.

## 5. Accessibility and keyboard

- **Sidebar:** a `nav` with one heading per section and a list of links or buttons; the open item has
  `aria-current="page"`. Tab enters the sidebar once; Up and Down move within it, Home and End jump to its first and last
  item, and Enter opens the page and moves focus to its heading (as tabs do today). `/` focuses search when focus is not
  in a text box; Escape clears it. The search says how many items match in a status line.
- **Focus order:** skip link → header search → sidebar → page heading → main action → status → Details → the rest.
  Opening Details keeps focus on its summary. After **Add game** focus goes to the new game's heading; after **Remove**,
  to the next item in the sidebar.
- **Screen readers:** each sidebar row reads as one label, such as "My game, ready to play" or "Friends' server, server
  answers, checked 2 minutes ago". Marks are glyph plus word, never colour alone (today's rule). The Play button names the
  game ("Play My game"), as the table button does now.
- **Contrast with custom colours:** the selected sidebar row and the big Play button use the text colour as background and
  the background colour as text, the same pair the contrast check already covers, so a custom palette that passes today
  passes here. Status marks use good, warn and bad on surface, which the check also lists. Forced-colours mode keeps the
  system colours, as today.
- **Narrow window** (under 720 px, or a narrow native window): the sidebar is its own screen and the page has a "< Games"
  (or "< Servers") back button that returns focus to the item you left. Buttons stay at least 44 px high, as now.
  Between 720 and 1050 px the sidebar narrows to names and marks only.

## 6. What it costs

**Files touched.** `app/internal/webui/assets/index.html`, `app.js` and `app.css` carry nearly all of it. The Go
handlers need no change for steps a to d if the game and server pages use today's routes (`/api/servers/check`,
`/api/games/add`, `/api/games/play`, `/api/games/use`). Two small Go changes follow from the [decisions](#8-decisions):
letting `/api/doctor` check a named saved server instead of only the Play target (`doctor.go`; limited to saved servers, with a Go test), and remembering the last
started game for the start page (`gamelist.go` or `games/lastused.go`). The terminal UI is untouched.

**Tests to change.** In `tools/client_ui.test.js`, the tests that pin today's places: "the games panel has the ids the
script uses, sits after the saved servers, and runs nothing", "Home is the first page, every nav button has its page,
and the status words carry a glyph", "Clear history is on the Saved servers page with an in-page step, and Home has
none", "the doctor markup sits on the Play page with real buttons, a labelled report and status roles", "the picker
markup sits in the Play form, starts empty and hidden-safe, and the heading it focuses is the saved-servers one",
"Manage saved servers moves focus to the heading and contacts nothing", "Home has a Check button and a Stop host button
that reuse the Play and Host handlers", "other saved servers is a hidden Play panel until there is a watched feed", "the
join panel sits hidden above the Play form with a copy button for the room ID", "an add-server link in a host-only
workspace only says where Saved servers are", "the link note sits in the Saved servers form panel as a hidden status",
"setupSteps computes rows from state alone for each role", and "every static id that app.js looks up exists in
index.html". In Go, `TestPageHasPlainWordsGlossary` (`server_test.go`) for the added entries.

**Tests to add** (names as they would read): "the sidebar lists games, servers and your server by workspace, each with
its page"; "arrow keys move in the sidebar and Enter opens the page with focus on its heading"; "search filters the
sidebar by name, says how many match and contacts nothing"; "the game page Play uses playGame and its confirmation";
"the game page says Server answers only for a reachable check and keeps the exact words in Details"; "Add game with a new
server adds the server, then the game, and stops at the first refusal"; "the empty Games page shows the setup rows and
contacts nothing"; "the narrow layout shows the list or the page, with a back button that restores focus"; "every old
page stays reachable until the old tabs are retired"; and, if the doctor change is taken, a Go test that `/api/doctor`
checks only a server that is in the saved list.

**Current screenshots.** The [desktop guide](client-ui.md) shows the setup wizard, Home, Play, saved servers,
a server page, a game at desktop and narrow widths, hosting and profile backup.
The [companion guide](integrations.md) shows the project picker and launcher options.
The [code map](code-map.md) lists the capture commands. The proposed standalone empty Games page is still
a design item. On this branch the Games section lives on Play.

**Docs to rewrite.** In [client-ui.md](client-ui.md): the intro, Choose a workspace, Play and read-only snapshots, the
Connection doctor's place, What the words mean, Saved servers (its "below the Play target", "On Play" and picker
paragraphs), Games ("below the saved servers"), Own a local host, the page names in Local trophies and Authenticated
friends, the Colours table (the edge mark of the current page and chosen workspace), and Close, reopen and stop. In
[app/README.md](../app/README.md): Play, Host and Both; Add-server links and Join links (where they open). The
[code map](code-map.md) row for the web controller if functions are renamed.

**Step plan.** Each step ships on its own and keeps every action working.

| Step | What ships | ESTIMATE |
|---|---|---|
| a. Navigation shell **(built)** | The searchable sidebar opens saved rows and forms on Play. Workspace buttons moved to Settings. Home and all other pages stay reachable. | 2 to 3 days |
| b. Game page **(built)** | Play, server choice, status, rooms, trophies and Details. **+ Add game** can save a server first. Empty Games has setup rows. Home remains the start page until step d. | 3 to 4 days |
| c. Server page and setup wizard **(built)** | [Server page](client-ui.md#server-page), Servers, **+ Add server**, join and add links and the [first-run wizard](client-ui.md#first-run-setup-wizard) | 2 to 3 days |
| d. Retire the old tabs | Remove Home and the old Play page once every control is on a new page (the feature map is the checklist); Host page reworked; screenshots and docs | 2 to 3 days |

ESTIMATE in total: about two and a half weeks of one person (two weeks before the setup wizard was added), most of it in `app.js` and its tests.

## 7. How to check it is friendlier

A small first-time-user test, run on today's build and again after step b and step d.

- **People:** five or more who have not used the app, some on Windows and some on Linux, each on one build only (or the
  order switched between people).
- **Setup:** a local server (`open-net dev`, see [The development server](dev-server.md)) and a harmless stand-in program
  as the "game". No game files.
- **Tasks:** (1) from first run, add the server address and the program you are given, and start the game; (2) with a
  game already saved, start it; (3) find out whether the server answers; (4) run the connection doctor and copy its
  report; (5) Host or Both only: start your own server and find the address to give a friend.
- **Measure:** time to the first Play in tasks 1 and 2; presses; wrong turns (a page or form opened that does not lead
  to the task, or a step undone); questions asked; tasks given up. At the end, ask which words were unclear.
- **Target** (ASSUMPTION, to be agreed): task 2 in one press and under 10 seconds with no wrong turns; task 1 with fewer
  wrong turns than today and no one entering the server in the Play target form by mistake.

## 8. Decisions

The maintainers decided these on 2026-12-18. They approved steps a to c.

1. **First run keeps three choices:** Play games, Run a server, or Both.
2. **The doctor checks the page's own server.** The game and server pages run the connection doctor on their own saved
   server: a small `/api/doctor` change, limited to saved servers, with a Go test.
3. **The Play target stops being a player-facing idea.** It stays only in Settings, behind Details, for the terminal UI
   and `check`.
4. **Home goes in step d.** The game you last started is the start page.
5. **A native file chooser comes later,** after step d. Until then the program path is typed.
6. **Each game row gets a letter mark** in our style. No game art.
7. **Trophy lists are matched by title ID.** When none matches, the game page offers a choice of trophy list.
8. **A first-run setup wizard**, not a guided tour: a few skippable screens that do the setup, built with step c
   ([First-run setup wizard](#first-run-setup-wizard)).
9. **Short sidebar lists (built):** the 4 most recent games and servers, then an All link to a full list page with its own
   search; built right after step c, before step d ([Short lists](#sidebar)). Recency is kept in `recent.json`, a file
   of its own, so no file an older app reads changes format.
