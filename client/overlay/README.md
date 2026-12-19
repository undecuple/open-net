# In-game rooms with RmlUi

Add a controller-operated room menu to a game that already uses [RmlUi](https://github.com/mikke89/RmlUi).
The MIT C++17 target takes a copy of your game's [room state](../../docs/room-kit.md#members-and-links).
Your game owns the renderer, input routing, player identity, server policy and single room connection.
The ordinary C client builds without RmlUi, SDL or a C++ compiler.

## Run the reference host

On Ubuntu 24.04, install a C++17 compiler, CMake, Git, Go (see [BUILDING.md](../../BUILDING.md)),
`libsdl2-dev`, `libsdl2-image-dev`, `libfreetype-dev` and `fonts-dejavu-core`. Use an OpenGL-capable SDL2 driver.
From the repository root, start a disposable loopback server in one terminal.

```sh
go run ./server dev
```

Check that the server printed port 36100. In another terminal, build against the same RmlUi 6.3 revision as CI.

```sh
git clone --branch 6.3 --depth 1 https://github.com/mikke89/RmlUi.git ../RmlUi
test "$(git -C ../RmlUi rev-parse HEAD)" = ba95ffe8bfb6370efb2cdcca927eaad4710c5413
cmake -S client/examples/room-overlay -B build/overlay \
  -DRMLUI_SOURCE_DIR="$PWD/../RmlUi" -DBUILD_SHARED_LIBS=OFF -DCMAKE_BUILD_TYPE=Release
cmake --build build/overlay --target room-overlay --parallel 4
cd build/overlay
SDL_RENDER_DRIVER=opengl ./room-overlay PlayerOne
```

Choose **Host a room**. Wait for **Invite-only at entry**, then choose **Show invite**.
Run a second copy as `PlayerTwo` from the build directory. Select **Enter invite**, choose
all eight characters and confirm. Both windows should show each other. The sample uses
the development title on loopback and requires confirmation of invite-only hosting.
Close the window to exit. The optional second argument is a directory holding DejaVuSans.ttf and DejaVuSans-Bold.ttf.

| Controller | Keyboard | Effect |
| --- | --- | --- |
| Start | Tab | Show or hide the menu while the game continues |
| D-pad or left stick | Arrow keys | Select a row or character, page through a long roster with left and right |
| A | Enter | Choose, confirm or reveal |
| X | Backspace | Erase a character |
| B | Escape | Cancel a pending connection, go back, conceal an invite or close |

While **Connecting** is visible, B or Escape requests cancellation. Start or Tab hides
the menu without cancelling. Unplugging the controller also hides the menu. Press Tab
to reopen it and use the keyboard. A connected player must confirm **Leave room**
to disconnect.

## Integrate the kit

Make `RmlUi::Core` available first. Link your existing room client once.
For a source checkout, the minimal CMake wiring is

```cmake
add_subdirectory(open-net/client)
add_subdirectory(open-net/client/overlay)
target_link_libraries(my_game PRIVATE psnr::psnr open_net::room_overlay)
```

1. Ship [room.rml](room.rml) and [room.rcss](room.rcss) together through your RmlUi file interface.
   Load regular and bold DejaVu Sans or change the stylesheet to a font you ship. The example's
   context uses `min(width / 600.f, height / 600.f)` pixels per dp. Adapt the skin to your scale.
2. Construct [RoomOverlay](room_overlay.hpp) on the UI thread after creating the context. Verify
   `ready()`. Destroy the overlay before its context. The host runs `Update()` and `Render()`.
3. Route press **and** release edges to `input(button, down, source)` before gameplay.
   Use `InputSource::controller` (the default), `InputSource::keyboard` or `InputSource::stick`
   consistently on both edges. The menu updates its hints and tracks overlapping presses.
   Suppress consumed edges even after dismissal, block other gameplay actions while
   `visible()` is true and call `reset_input()` on focus loss or device removal.
4. Keep your game loop pumping `psnr_room_recv` and draining events. On its owning thread call
   `open_net::rooms::capture(room, session)`. Send that copy in a `State` through your existing
   queue. On the UI thread call `publish` with the latest state. An invite is optional. Only
   supply it when the player may share it. Keep it out of logs, telemetry and captures.
5. Drain `take_command()` on the UI thread and send the value back to the room owner. Reject
   stale sessions. Increase the session number for each accepted request, including failure or
   cancellation, and whenever replacing a room. Publish connecting, active, failed or idle as
   appropriate. The menu suppresses repeated submissions until the game acknowledges the request.
   Never sign in a second time to draw the roster.

| Command | Game action |
| --- | --- |
| `host` | Request invite-only hosting with the game's compatibility key and settings |
| `join_code` | Join using the reviewed eight-character `code` |
| `join_public` | Recheck the chosen `room_id` against current discovery results, then join by ID |
| `cancel` | Only while connecting, invalidate the session and publish an idle snapshot. Discard the old worker's result before starting a retry |
| `leave` | Close the active handle, increment the session and publish an idle snapshot |

Cancellation does not interrupt an in-progress TCP connect. The sample queues a retry
until that worker returns and closes its stale handle. This keeps the UI responsive
and avoids a second login. A late cancel must never disconnect an active player.

By default, the menu offers hosting and invite entry. To enable browsing, provide a list of
joinable public rooms from your game's own title-compatible search in `State::public_rooms`.
An empty list displays an empty state. The kit has no discovery connection. Public listings
in the automated UI test are fixtures.

## Read the room state

**Request pending** means the game has yet to acknowledge a command. **Connecting**
means admission is in progress. If the server cannot confirm invite-only hosting,
the attempt fails. A refusal reports `PSNR_ROOM_E_REFUSED`. The sample never retries as a public host. The server
creates a public room before applying invite-only access, so it may briefly be listed.
**Room request failed** lets you retry. **Connection lost** means this menu previously
saw an active room in the same session.

The title comes from `Snapshot::access`. **Invite-only at entry** and **Public at entry**
describe admission only. The server does not report later changes. Joining by ID
alone gives **Access unknown**, even when the room came from a public listing. For a
public host, use `capture(room, session, config)` with the configuration that created this
handle. The two-argument form leaves access unknown without a confirmed invite code.
Only an active owner with confirmed invite-only admission and a valid code can use
**Show invite**. Withdraw the code in `State::invite` when it should no longer be shared.

Each remote player's row shows its current link. **Connecting** means no link yet,
**Direct** sends game packets to the player and **Relay** sends them through the server.
A relay link can switch to direct. Neither room access nor the path label guarantees
that a player's network address stays hidden.

See [game.hpp](../examples/room-overlay/game.hpp) for admission on a worker and single-owner
handoff, [main.cpp](../examples/room-overlay/main.cpp) for SDL input and rendering, and
[tests.cpp](../examples/room-overlay/tests.cpp) for the acceptance test. The sample uses RmlUi's
MIT-licensed SDL backend from the supplied checkout. No font or third-party library is vendored.

## Verify rendering and controls

With the dev server running and no physical controller attached, run
`SDL_RENDER_DRIVER=opengl ./room-overlay --test` from the build directory. The
[Linux check](../../.github/workflows/room-overlay.yml) uses Xvfb and software OpenGL.
It uses an SDL virtual game controller and injected SDL keyboard events. It reads back
pixels before presentation and checks repeated open and close, overlapping buttons, key
repeats, resize, invite editing, focus restoration and teardown of a visible menu.
On both direct and forced relay paths, the test removes the controller during a join,
cancels by keyboard, reconnects the controller and retries. It verifies game delivery
with the menu open and hidden, then confirms leave. Only synthetic frames are saved.
Physical input devices and the target game's own renderer still require a port-specific smoke test.
