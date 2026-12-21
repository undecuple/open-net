# Renamed from re-psn

Downloads through v0.17.0 used the previous name. Source builds now use `open-net` and `open-net-app`.
Match the installer and checksums to the release you downloaded. The rename itself leaves the game protocol unchanged.

## What still works, and until when

| Old | New | Old name works until |
|---|---|---|
| `RE_PSN_<FLAG>` server settings | `OPEN_NET_<FLAG>` | 1.0 (a warning names each old variable at start) |
| `PSNR_<FLAG>` server settings (before re-psn), for flags that had one ([lookup order](running.md#environment-variables)) | `OPEN_NET_<FLAG>` | 1.0 |
| `re-psn://add` and `re-psn://join` links | `open-net://` | 1.0 (the app opens and registers both) |
| `re_psn_*` metrics on `/metrics` | `open_net_*` | served alongside in 0.18.x only; move dashboards and alerts now |
| `ghcr.io/undecuple/re-psn` image | `ghcr.io/undecuple/open-net` | tagged with each 0.18.x release only |
| App settings `re-psn/re-psn.ini` | `open-net/open-net.ini` | moved automatically on the app's first start |
| systemd unit `re-psn.service`, settings `/etc/re-psn/re-psn.env` | `open-net.service`, `/etc/open-net/open-net.env` | the new unit still reads the old env file (before the new one), until 1.0; stop and disable the old unit first |
| Docker Compose public settings `docker/re-psn.public.env` | `docker/open-net.public.env` | rename the file when you update the compose file; Compose stops with an error if it is missing |
| `github.com/undecuple/re-psn` | `github.com/undecuple/open-net` | GitHub redirects the repository, clones and links |
| Project site `undecuple.github.io/re-psn/` | `undecuple.github.io/open-net/` | not redirected: update bookmarks |
| Public server page `re-psn.undecuple.com` | `open-net.undecuple.com` | the old name still works as an alias |

## What does not change

- The game side: `PSNR_SERVER`, `PSNR_TITLE`, `PSNR_ROOM` and the other variables a game reads, the C API (`psnr_*`), the
  Python client and the wire protocol. Ports need no change.
- The app grant file header (`re-psn-app-grant-v1`): it is a file format, so games built with an older client keep working.
- Release tags and assets keep their original filenames. Use the installer and `SHA256SUMS` from the same release.
  For example, [v0.17.0](https://github.com/undecuple/open-net/releases/tag/v0.17.0) uses `re-psn-v0.17.0-…` for
  the server and `re-psn-app-v0.17.0-…` for the desktop app. The programs are `re-psn` and `re-psn-app`
  (add `.exe` on Windows). Their names in the current source are `open-net` and `open-net-app`.

## What to do

- **Server hosts:** rename `RE_PSN_` (or `PSNR_`) to `OPEN_NET_` in your environment file when convenient, and point
  dashboards and alerts at the `open_net_*` metrics before 0.19.0. The binary is now `open-net`; a systemd unit or script
  that names `re-psn` needs the new path.
- **Players:** install the new app; it brings your settings, profile and saved servers along.
- **Windows installs:** the installer now uses `%LOCALAPPDATA%\open-net\`. The old `%LOCALAPPDATA%\re-psn\` folder and its PATH entry stay until you remove them; the old binaries have different names, so they don't get in the way.
- **Container users:** use the [image name for your release](#container-tags).

## Container tags

From v0.18.0 the image is published under the new name and reads `OPEN_NET_*` settings (the older `RE_PSN_*` names are
still read until 1.0):

```sh
docker pull ghcr.io/undecuple/open-net:0.18.0
```

The [v0.17.0 workflow](https://github.com/undecuple/open-net/blob/v0.17.0/.github/workflows/container.yml)
published under the previous name. Pin that image explicitly for a v0.17.0 host.

```sh
docker pull ghcr.io/undecuple/re-psn:0.17.0
```

That build reads `RE_PSN_*` settings. Follow the [guide at the tag](https://github.com/undecuple/open-net/blob/v0.17.0/docker/README.md)
for runtime options. In particular, the older build can start with an exposed status page and no token.
Keep status private and set `RE_PSN_HTTP_TOKEN` if you enable it.

The [current workflow](../.github/workflows/container.yml) uses `ghcr.io/undecuple/open-net:X.Y.Z`.
Use an exact published version in place of `X.Y.Z`. Pre-releases have no `latest` tag.
For a development build, [build the image from the checkout](../docker/README.md#build-and-run).
