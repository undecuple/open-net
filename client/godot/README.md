# open-net for Godot 4 (GDExtension)

A Godot 4 GDExtension around the open-net C client: `OpenNetClient` for the lobby (rooms, room data and messages,
scores, invites) and `OpenNetRoom` for game traffic through the room kit (up to 8 players, unreliable datagrams). The C
client is compiled into the extension, so a game installs nothing else. MIT, the same terms as the rest of `client/`
([LICENSE](../LICENSE)).

Build (Linux, from this folder):

```sh
sh fetch-godot-cpp.sh      # godot-cpp 10.0.1-stable, checked against its commit
scons                      # addons/open_net/bin/libopen_net.linux.template_debug.x86_64.so
```

The full guide (API, examples, tests and limits) follows in this file.

Tests: `tests/run.sh` builds the extension, builds the server from this checkout and runs the headless tests on
loopback (lobby, sign-in, room-kit traffic direct and relayed, errors). On NixOS:
`nix shell nixpkgs#godot_4 nixpkgs#scons -c client/godot/tests/run.sh`.

Demo: `demo/` is a Godot project with a lobby scene (`lobby.tscn`, OpenNetClient) and a game-traffic scene
(`game.tscn`, OpenNetRoom, with an "Add a bot" button that joins from the same process). Start `open-net dev`, build,
then open `demo/project.godot` in Godot or run `godot --path client/godot/demo`.
