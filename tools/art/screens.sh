#!/bin/sh
# Release-quality screenshots. Cold-start two independent browser profiles and loopback fixtures.
# No output reaches the tracked tree until every named PNG has matched byte for byte.
set -eu
cd "$(dirname "$0")/../.."
case "${1:---check}" in
  --check|--write) mode=${1:---check} ;;
  *) echo 'Usage: sh tools/art/screens.sh [--check|--write]' >&2; exit 2 ;;
esac
if [ -n "${ART_SYSTEM_BROWSER:-}${ART_PREBUILT_PINS:-}${ART_LAUNCHER:-}" ]; then
  echo 'Unset browser, prebuilt and launcher overrides for canonical screenshots.' >&2
  exit 2
fi
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
for pass in first second; do
  export ART_SCREEN_DIR="$scratch/$pass"
  sh tools/art/capture-status.sh
  sh tools/art/capture-app.sh
done
count=0
while IFS= read -r dst; do
  name=${dst##*/}
  test -s "$scratch/first/$name"
  cmp "$scratch/first/$name" "$scratch/second/$name" || {
    echo "Non-repeatable screenshot: $name" >&2
    exit 1
  }
  count=$((count+1))
done < tools/art/screens.txt
for pass in first second; do
  set -- "$scratch/$pass/"*.png
  test "$#" -eq "$count" || { echo 'Unexpected screenshot. Update tools/art/screens.txt.' >&2; exit 1; }
done
echo "$count screenshots matched across two independent runs."
while IFS= read -r dst; do
  image="$scratch/first/${dst##*/}"
  if [ "$mode" = --write ]; then cp "$image" "$dst"; else cmp "$image" "$dst"; fi
done < tools/art/screens.txt
