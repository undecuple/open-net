#!/bin/sh
# SPDX-License-Identifier: MIT (see LICENSE)
# Fetches godot-cpp, the C++ bindings the extension is built with, at one pinned tag into client/godot/godot-cpp
# (git-ignored), and checks that the tag still names the pinned commit. Run it once before the first build:
#
#   sh client/godot/fetch-godot-cpp.sh
#
# godot-cpp is MIT (Copyright (c) 2017-present Godot Engine contributors); its licence goes into the addon's
# LICENSE.md because the bindings are linked into the library a game ships.
set -eu

TAG=10.0.1-stable
COMMIT=7d69bf214ce5f4bd2a75ce9047f606bdd536e679
URL=https://github.com/godotengine/godot-cpp

dir=$(cd "$(dirname "$0")" && pwd)/godot-cpp

if [ -d "$dir/.git" ]; then
    have=$(git -C "$dir" rev-parse HEAD)
    if [ "$have" = "$COMMIT" ]; then
        echo "godot-cpp $TAG ($COMMIT) is already there"
        exit 0
    fi
    echo "godot-cpp in $dir is at $have, not $COMMIT ($TAG); remove the folder and run this again" >&2
    exit 1
fi

git clone --quiet --depth 1 --branch "$TAG" "$URL" "$dir"
have=$(git -C "$dir" rev-parse HEAD)
if [ "$have" != "$COMMIT" ]; then
    echo "godot-cpp tag $TAG is commit $have, not the pinned $COMMIT: refusing to build with it" >&2
    rm -rf "$dir"
    exit 1
fi
echo "godot-cpp $TAG ($COMMIT) fetched"
