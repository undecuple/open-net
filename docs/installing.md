# Installing with the scripts

Two optional scripts install the open-net server from a GitHub release for the current user: `scripts/install.sh` on Linux
(amd64, arm64) and `scripts/install.ps1` on Windows (amd64). They do what the
[release archives](../README.md#release-archives) section of the README says to do by hand. They download the archive and
`SHA256SUMS`, check the one against the other, and put the binary in a folder of your own. macOS is not supported: there are
no macOS builds, and the Linux script says so and stops.

> [!NOTE]
> Use the scripts, checksums and archive from **one release**. [Through v0.17.0](renamed.md#what-does-not-change),
> the executable names, install paths and configuration prefix differ from current source. The scripts in
> a current checkout expect the new archive names. Use the scripts attached to the release you selected.
>
> For the desktop app, add `--app` (Linux) or `-App` (Windows). App archives first shipped in v0.5.0,
> the matching host in v0.7.0 and the window in v0.8.0. The current installer requires the matching host.
> Stop the app and its host before updating. The installer attempts to recover from a failed replacement.
> An interruption can leave a partial update. Retain any recovery folder the installer reports.

## Contents

- [Install, step by step](#install-step-by-step)
- [Get the script, then read it](#get-the-script-then-read-it)
- [Linux](#linux)
- [Windows](#windows)
- [What the scripts never do](#what-the-scripts-never-do)
- [Tests](#tests)

## Install, step by step

Replace every `vX.Y.Z` below with the same tag from the [releases page](https://github.com/undecuple/open-net/releases).
For the newest release, use the tag named in the README's [release archives](../README.md#release-archives) note.
Use the executable name and path printed by its installer.

**Linux**

1. Download the script and the checksum list:

   ```sh
   curl -fsSL --proto '=https' --tlsv1.2 -O https://github.com/undecuple/open-net/releases/download/vX.Y.Z/install.sh
   curl -fsSL --proto '=https' --tlsv1.2 -O https://github.com/undecuple/open-net/releases/download/vX.Y.Z/SHA256SUMS
   ```

   You see nothing printed; `install.sh` and `SHA256SUMS` are now in the current folder.
2. Check the script: `sha256sum -c SHA256SUMS --ignore-missing`. It must print `install.sh: OK`. Stop if it does not.
3. Read the script: `less install.sh`. Press `q` to leave.
4. Run `sh install.sh --version vX.Y.Z`. Check the version, checksum and installed path it prints.
5. If the folder is missing from `PATH`, follow the printed instructions for your shell.
6. Start the installed server with the command the script prints. Its default game port is 36100 over TCP and UDP.

For a preview, use `sh install.sh --version vX.Y.Z --dry-run`. This makes no downloads or writes.

**Windows (PowerShell)**

1. Download the script and the checksum list:

   ```powershell
   Invoke-WebRequest -UseBasicParsing -OutFile install.ps1 https://github.com/undecuple/open-net/releases/download/vX.Y.Z/install.ps1
   Invoke-WebRequest -UseBasicParsing -OutFile SHA256SUMS https://github.com/undecuple/open-net/releases/download/vX.Y.Z/SHA256SUMS
   ```

   You see nothing printed; the two files are now in the current folder.
2. Check the script with the `Get-FileHash` command in the next section. It must print `True`. Stop if it does not.
3. Read the script: `notepad install.ps1`.
4. Run `pwsh -NoProfile -File install.ps1 -Version vX.Y.Z` in PowerShell 7. Check the version, checksum and installed path.
5. If needed, add the installation directory to your user `PATH` using the printed instructions.
6. Open a new PowerShell window and run the printed server command. The default game port is 36100 over TCP and UDP.

## Get the script, then read it

Download the script and `SHA256SUMS` from a release, check the script's hash, read it, then run it. Do not pipe it into a
shell.

> [!NOTE]
> The scripts are release assets, listed in `SHA256SUMS`, from v0.4.0; v0.3.0 and earlier do not
> carry them. Use the versioned link below, with a release from the
> [releases page](https://github.com/undecuple/open-net/releases) in place of `vX.Y.Z`. Every release so far is a pre-release,
> and GitHub's `releases/latest/download/...` link does not point at pre-releases, so it gives a 404.

Linux:

```sh
curl -fsSL --proto '=https' --tlsv1.2 -O https://github.com/undecuple/open-net/releases/download/vX.Y.Z/install.sh
curl -fsSL --proto '=https' --tlsv1.2 -O https://github.com/undecuple/open-net/releases/download/vX.Y.Z/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing   # must print "install.sh: OK"
less install.sh
```

Windows (the third command prints `True` when the hash matches the one in `SHA256SUMS`; continue only if it does):

```powershell
Invoke-WebRequest -UseBasicParsing -OutFile install.ps1 https://github.com/undecuple/open-net/releases/download/vX.Y.Z/install.ps1
Invoke-WebRequest -UseBasicParsing -OutFile SHA256SUMS https://github.com/undecuple/open-net/releases/download/vX.Y.Z/SHA256SUMS
(Get-FileHash install.ps1 -Algorithm SHA256).Hash -eq (Select-String -Path SHA256SUMS -Pattern '  install\.ps1$').Line.Split(' ')[0]
notepad install.ps1
```

The release's `install.sh` and `install.ps1` are byte for byte the files in [scripts/](../scripts/) at the release's tag. The
release workflow checks that before the draft is made, and again once it is published. `SHA256SUMS` is unsigned, so a match
shows the script is the one the release lists, not who made the release: read it before running it. What the script then
downloads is checked against the same `SHA256SUMS`. From a clone, `git show vX.Y.Z:scripts/install.sh > install.sh` gives the
same file.

The current release workflow creates a build provenance attestation for every file in `SHA256SUMS`.
The v0.17.0 workflow predates this step. With the [GitHub CLI](https://cli.github.com/), `gh attestation verify install.sh --repo undecuple/open-net` shows
that the file was built by this repository's release workflow, and from which commit. It does not replace reading the script.

## Linux

These options and paths describe the [current script](../scripts/install.sh). Use the matching version of the
script for the [older archive names](renamed.md#what-does-not-change). Omitting the version selects the newest
published release whose tag is exactly vX.Y.Z, including pre-releases; nightly builds are skipped. Scripts from v0.17.0
and earlier pick the newest release of any tag and stop on a nightly build, so pin the version with those. Pin it when
following the instructions above.

```sh
sh install.sh                     # the newest vX.Y.Z release (pre-releases included, nightly builds skipped), into ~/.local/bin
sh install.sh --version vX.Y.Z    # a pinned release (or set OPEN_NET_VERSION)
sh install.sh --dir ~/bin         # another folder (or OPEN_NET_INSTALL_DIR)
sh install.sh --appimage          # open-net.AppImage instead of the binary (x86_64 only)
sh install.sh --app               # the desktop app (open-net-app) instead of the server; v0.7.0 or later
sh install.sh --app --no-links    # the same, without opening open-net:// links in the app
sh install.sh --dry-run           # print the steps; download and write nothing
```

It runs under dash, bash and BusyBox ash, and needs curl (or GNU wget), tar, gzip and one of `sha256sum`, `shasum` or `openssl`.
It reads the release list from `api.github.com` only when no version is pinned, and downloads only from
`https://github.com/undecuple/open-net/releases/download/`, over HTTPS with TLS 1.2 or newer; GitHub redirects downloads to its own
file servers. BusyBox wget is refused, since it cannot be limited to HTTPS.

The binary goes to `~/.local/bin/open-net` with mode 0755. It is written under a temporary name in the same folder and then
renamed over the old one, so a running server keeps its file and a failed run leaves nothing half-written.

The archive's `LICENSE`, `LICENSE-MIT`, `NOTICE.md` and `examples/` go to `~/.local/share/open-net/vX.Y.Z/` (under `XDG_DATA_HOME` if set).
The examples are the settings file, the systemd unit and the proxy examples. An existing folder for that version is kept as it
is. When the folder is not on `PATH`, the script prints the line to add to `~/.profile`, for example:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

Then `open-net` starts the server; `open-net -http 127.0.0.1:36101` also turns on the status page. See
[running.md](running.md) for the flags.

With `--app` the installer stages `open-net-app` and `open-net-host` together. It leaves the standalone
server alone. Run the script twice if you need both products. The `--appimage` and `--app` options
are mutually exclusive. The installer refuses an app archive missing its matching host.
It copies the licences, notice and README to `~/.local/share/open-net-app/vX.Y.Z/` by default.

If the archive includes `open-net-window`, the installer puts it beside the app and host.
If a replacement fails, it attempts to restore the original files. An archive without a window
leaves an existing one in place and the installer tells you. Run `open-net-app` to start the app.
The [native window](client-ui.md#the-native-window) needs WebKitGTK 4.1 on Linux.
Use `open-net-app --browser` to open a browser tab.

The app installer also writes the desktop entry
`~/.local/share/applications/open-net.desktop`, which opens `open-net://add` and `open-net://join` links in the app (they only fill in its Add server form or
preselect Play); `--no-links` leaves that handler out. See [Add-server links](../app/README.md#add-server-links) and
[Join links](../app/README.md#join-links).

## Windows

These examples use PowerShell 7 and the paths from the [current script](../scripts/install.ps1).
Pin the same version as the downloaded script. See [earlier filenames](renamed.md#what-does-not-change).
What is and is not checked on Windows, and a checklist for a real test run, are in [windows.md](windows.md).

```powershell
pwsh -NoProfile -File install.ps1               # the newest vX.Y.Z release (nightly builds skipped), into %LOCALAPPDATA%\open-net\bin
pwsh -NoProfile -File install.ps1 -Version vX.Y.Z
pwsh -NoProfile -File install.ps1 -AddToPath    # also add that folder to the user PATH
pwsh -NoProfile -File install.ps1 -App           # the desktop app (open-net-app.exe) instead of the server
pwsh -NoProfile -File install.ps1 -App -NoLinks  # the same, without opening open-net:// links in the app
pwsh -NoProfile -File install.ps1 -DryRun
```

It is written for Windows PowerShell 5.1 and PowerShell 7 (`pwsh -File install.ps1`), but it has been tested on PowerShell 7
only. It needs no administrator rights, turns on TLS 1.2, and checks the zip with `Get-FileHash` against `SHA256SUMS`. `-Dir` picks another folder. `open-net.exe` is copied under a
temporary name and moved over the old one; a running server has to be stopped first, and the script says so. `LICENSE`,
`LICENSE-MIT`, `NOTICE.md` and `examples\` go to `%LOCALAPPDATA%\open-net\vX.Y.Z\`. Without `-AddToPath` it changes no PATH and prints the
command that would add the folder to the user PATH. `-AddToPath` rewrites the user PATH as plain text, so an entry that used `%VARIABLE%` references loses its expansion.

With `-App` the script installs `open-net-app.exe` (from `open-net-app-vX.Y.Z-windows-amd64.zip`) the same way, into the same folder,
and copies `LICENSE`, `LICENSE-MIT`, `NOTICE.md` and `README.md` to `%LOCALAPPDATA%\open-net-app\vX.Y.Z\`. It installs the app instead of the server and
needs v0.7.0 or later. If the zip also holds `open-net-window.exe` (v0.8.0 and later do), it is installed beside the app and its host and
the installer attempts to restore the set if a replacement fails. An older release without it leaves an installed window alone and the script says so. Run `open-net-app.exe`: it opens in the window when `open-net-window.exe` is beside it, and in your browser otherwise
(`open-net-app --browser` forces a browser tab). `-App` also registers `open-net://add` and `open-net://join` links for the current user under
`HKCU\Software\Classes\open-net`; `-NoLinks` removes that key instead. The app is not code-signed,
so Windows SmartScreen may warn about a downloaded `.exe`; the script checks the zip against `SHA256SUMS` first.

## What the scripts never do

- Use sudo or ask for administrator rights. The Linux script refuses to run as root unless `--allow-root` is given.
- Edit a shell profile, or change PATH (on Windows, only the user PATH and only with `-AddToPath`).
- Change system-wide file or link associations: the app's link handler is per user (with `--app`/`-App`, unless
  `--no-links`/`-NoLinks`).
- Install anything when the checksum does not match or `SHA256SUMS` has no line for the download.
- Download from any address other than the ones above, or run anything they download.

## Tests

`sh scripts/test-install.sh [SHELL]` runs the Linux script against a fake release, with stub `curl`, `uname` and `id` commands
and no network. It covers both CPUs, a checksum mismatch, a missing line, macOS and an unknown CPU, `--dry-run`, `--dir`, the PATH hint,
root, an existing binary replaced by a rename, the AppImage, `--app` (both CPUs, an old release without app archives, the dry run), and the `shasum` and `openssl` fallbacks.
`pwsh -NoProfile -File scripts/test-install.ps1` does the same for the Windows script, with the downloads and the user PATH
replaced by test functions.
