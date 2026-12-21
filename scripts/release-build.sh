#!/usr/bin/env bash
# Build the release into dist/: archives of static server binaries (no cgo) for the three targets, archives of the desktop
# app (app/, a Go module of its own, also no cgo) for the same three targets, copies of
# scripts/install.sh and scripts/install.ps1 (byte for byte, under those names), and one SHA256SUMS (LF, no BOM) listing
# them. With --shell-dir DIR the app archives also hold the native window program open-net-window (open-net-window.exe on
# Windows): DIR holds open-net-window-windows-amd64.exe, open-net-window-linux-amd64 and open-net-window-linux-arm64, each built
# natively by release.yml, since the window needs a native toolchain and cannot be cross-built from here; all three must be
# there. With --shell-dir, --licence-file FILE is required: FILE (THIRD-PARTY-WINDOW.txt, written by tools/third_party.py in
# release.yml) is copied into each app archive beside open-net-window, so no archive ships the window without the licence
# texts of its Rust crates. Without --shell-dir the app archives are as before. With --appimage-tools DIR it also builds open-net-vX.Y.Z-x86_64.AppImage with scripts/build-appimage.sh (DIR holds
# the pinned files from `scripts/build-appimage.sh fetch DIR`), SHA256SUMS lists it too, and
# `scripts/check-release.sh --assets` then checks that dist/ holds exactly the ten release assets.
# --go-licence-file FILE is always required: FILE (THIRD-PARTY-GO.txt, written by tools/third_party_go.py in release.yml)
# holds the licence texts of the Go standard library and of the Go modules in the programs; it is copied into every server
# archive and every app archive, and the build fails when an archive lacks it.
# Used by .github/workflows/release.yml and runnable locally.
# The nightly build (.github/workflows/nightly-build.yml) passes the tag `nightly` with --version VERSION+nightly.YYYYMMDD.SHA
# (the commit's date and 7 to 12 hex digits of its hash): the archives are named open-net-nightly-..., the programs report that
# version, and no AppImage is built (--appimage-tools is refused with it).
# usage: scripts/release-build.sh vX.Y.Z --go-licence-file FILE [--appimage-tools DIR] [--shell-dir DIR --licence-file FILE]
#        scripts/release-build.sh nightly --version V --go-licence-file FILE [--shell-dir DIR --licence-file FILE]
set -euo pipefail
usage="usage: scripts/release-build.sh vX.Y.Z|nightly [--version V] --go-licence-file FILE [--appimage-tools DIR] [--shell-dir DIR --licence-file FILE]"
tag="${1:?$usage}"
shift
tools=''
nightly_version=''
shells=''
licence=''
golicence=''
while [ "$#" -gt 0 ]; do
  [ "$#" -ge 2 ] && [ -n "$2" ] || { echo "$usage" >&2; exit 2; }
  if [ "$1" = --licence-file ] || [ "$1" = --go-licence-file ]; then
    [ -s "$2" ] || { echo "release-build: $2 is missing or empty" >&2; exit 2; }
  elif [ "$1" = --version ]; then
    :
  else
    [ -d "$2" ] || { echo "$2 is not a directory" >&2; exit 2; }
  fi
  case "$1" in
    --appimage-tools) tools="$(cd "$2" && pwd)" ;;
    --shell-dir) shells="$(cd "$2" && pwd)" ;;
    --licence-file) licence="$(cd "$(dirname "$2")" && pwd)/$(basename "$2")" ;;
    --go-licence-file) golicence="$(cd "$(dirname "$2")" && pwd)/$(basename "$2")" ;;
    --version) nightly_version="$2" ;;
    *) echo "$usage" >&2; exit 2 ;;
  esac
  shift 2
done
if [ "$tag" = nightly ]; then
  # bash's =~ matches the whole string (a grep -x would pass a value with a second line).
  [[ "$nightly_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+\+nightly\.[0-9]{8}\.[0-9a-f]{7,12}$ ]] ||
    { echo "release-build: nightly needs --version X.Y.Z+nightly.YYYYMMDD.SHA, not '$nightly_version'" >&2; exit 2; }
  [ -z "$tools" ] || { echo "release-build: the nightly build has no AppImage; drop --appimage-tools" >&2; exit 2; }
  version="$nightly_version"
else
  [ -z "$nightly_version" ] || { echo "release-build: --version is only for the nightly build" >&2; exit 2; }
  case "$tag" in v[0-9]*.[0-9]*.[0-9]*) ;; *) echo "tag '$tag' is not vMAJOR.MINOR.PATCH" >&2; exit 1 ;; esac
  case "$tag" in *[!0-9v.]*) echo "tag '$tag' has odd characters" >&2; exit 1 ;; esac
  version="${tag#v}"
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
dist="$root/dist"
if [ -n "$shells" ]; then
  for f in open-net-window-windows-amd64.exe open-net-window-linux-amd64 open-net-window-linux-arm64; do
    [ -s "$shells/$f" ] || { echo "release-build: $shells/$f is missing or empty" >&2; exit 1; }
  done
  [ -n "$licence" ] || { echo "release-build: --shell-dir needs --licence-file (THIRD-PARTY-WINDOW.txt)" >&2; exit 2; }
elif [ -n "$licence" ]; then
  echo "release-build: --licence-file is only used with --shell-dir" >&2; exit 2
fi
[ -n "$golicence" ] || { echo "release-build: --go-licence-file (THIRD-PARTY-GO.txt) is required" >&2; exit 2; }
rm -rf "$dist" && mkdir -p "$dist"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

"$root/scripts/check-deploy.sh"
"$root/scripts/check-release.sh"

for target in windows/amd64 linux/amd64 linux/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  exe=open-net; [ "$os" = windows ] && exe=open-net.exe
  name="open-net-$tag-$os-$arch"
  d="$stage/$name"; mkdir -p "$d"
  (cd "$root" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$d/$exe" ./server)
  cp "$root/LICENSE" "$root/LICENSE-MIT" "$root/NOTICE.md" "$d/"
  cp "$golicence" "$d/THIRD-PARTY-GO.txt"
  cp -r "$root/deploy" "$d/examples"
  if [ "$os" = windows ]; then
    (cd "$stage" && zip -qrX "$dist/$name.zip" "$name")
  else
    tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C "$stage" -czf "$dist/$name.tar.gz" "$name"
  fi
done

# The desktop app: open-net-app-vX.Y.Z-OS-ARCH, with the app's own module and version variable.
for target in windows/amd64 linux/amd64 linux/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  exe=open-net-app; [ "$os" = windows ] && exe=open-net-app.exe
  name="open-net-app-$tag-$os-$arch"
  d="$stage/$name"; mkdir -p "$d"
  app_ldflags="-s -w -X main.version=$version"
  host_exe=open-net-host
  server_exe=open-net
  if [ "$os" = windows ]; then
    app_ldflags="$app_ldflags -H=windowsgui"
    host_exe=open-net-host.exe
    server_exe=open-net.exe
  fi
  (cd "$root/app" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -mod=readonly -trimpath -ldflags "$app_ldflags" -o "$d/$exe" ./cmd/open-net-app)
  # Copy the already-built server bytes. Its distinct installed name keeps an
  # app update from replacing the user's independent standalone server.
  cp "$stage/open-net-$tag-$os-$arch/$server_exe" "$d/$host_exe"
  cp "$root/LICENSE" "$root/LICENSE-MIT" "$root/NOTICE.md" "$d/"
  cp "$golicence" "$d/THIRD-PARTY-GO.txt"
  cp "$root/app/README.md" "$d/README.md"
  if [ -n "$shells" ]; then
    if [ "$os" = windows ]; then
      cp "$shells/open-net-window-$os-$arch.exe" "$d/open-net-window.exe"
    else
      cp "$shells/open-net-window-$os-$arch" "$d/open-net-window"
      chmod 0755 "$d/open-net-window"
    fi
    cp "$licence" "$d/THIRD-PARTY-WINDOW.txt"
  fi
  if [ "$os" = windows ]; then
    (cd "$stage" && zip -qrX "$dist/$name.zip" "$name")
  else
    tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C "$stage" -czf "$dist/$name.tar.gz" "$name"
  fi
done

# The archive checks below read a listing with `grep -x ... >/dev/null`, never `grep -q`: grep -q stops at the first match, the
# lister then dies on the closed pipe, and with pipefail a name that is present is reported as missing.
# Every server and app archive must hold the Go licence texts.
for target in windows/amd64 linux/amd64 linux/arm64; do
  os="${target%/*}"; arch="${target#*/}"
  for prefix in open-net open-net-app; do
    name="$prefix-$tag-$os-$arch"
    if [ "$os" = windows ]; then
      unzip -Z1 "$dist/$name.zip" | grep -x "$name/THIRD-PARTY-GO.txt" >/dev/null || { echo "release-build: $name.zip lacks THIRD-PARTY-GO.txt" >&2; exit 1; }
    else
      tar -tzf "$dist/$name.tar.gz" | grep -x "$name/THIRD-PARTY-GO.txt" >/dev/null || { echo "release-build: $name.tar.gz lacks THIRD-PARTY-GO.txt" >&2; exit 1; }
    fi
  done
done

# With --shell-dir, every app archive must hold the window program and its licence texts next to the app.
if [ -n "$shells" ]; then
  for target in windows/amd64 linux/amd64 linux/arm64; do
    os="${target%/*}"; arch="${target#*/}"
    name="open-net-app-$tag-$os-$arch"
    if [ "$os" = windows ]; then
      unzip -Z1 "$dist/$name.zip" | grep -x "$name/open-net-window.exe" >/dev/null || { echo "release-build: $name.zip lacks open-net-window.exe" >&2; exit 1; }
      unzip -Z1 "$dist/$name.zip" | grep -x "$name/THIRD-PARTY-WINDOW.txt" >/dev/null || { echo "release-build: $name.zip lacks THIRD-PARTY-WINDOW.txt" >&2; exit 1; }
    else
      tar -tzf "$dist/$name.tar.gz" | grep -x "$name/open-net-window" >/dev/null || { echo "release-build: $name.tar.gz lacks open-net-window" >&2; exit 1; }
      tar -tzf "$dist/$name.tar.gz" | grep -x "$name/THIRD-PARTY-WINDOW.txt" >/dev/null || { echo "release-build: $name.tar.gz lacks THIRD-PARTY-WINDOW.txt" >&2; exit 1; }
    fi
  done
fi

cp "$root/scripts/install.sh" "$root/scripts/install.ps1" "$dist/"

cd "$dist"
sha256sum open-net-*.zip open-net-*.tar.gz install.sh install.ps1 > SHA256SUMS
sha256sum -c SHA256SUMS
if [ -n "$tools" ]; then
  "$root/scripts/build-appimage.sh" build "$tag" "$tools"
  "$root/scripts/check-release.sh" --assets "$tag" "$dist"
fi
