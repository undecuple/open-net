#!/usr/bin/env python3
"""The mechanical part of the re-psn -> open-net rename (2026-12-17). Re-run it on the parent tree to check the
commit that applies it: `python3 tools/rename_open_net.py && git diff --stat` must match that commit exactly.

What it does, in this order, on every tracked text file except the ones in KEEP_FILES:
  1. Protects the strings in KEEP (live addresses and the RePSN disclaimers that are rewritten by hand).
  2. Replaces RE_PSN_ -> OPEN_NET_ (server settings), re_psn_ -> open_net_ (metric names),
     re-psn -> open-net and re:psn -> open-net (names, paths, URLs, the URL scheme).
  3. Renames every tracked path that contains "re-psn" (git mv).
Upper-case RE-PSN (an internal 12-byte check title, URL-scheme case tests) is left alone on purpose; those spots are
changed by hand where they need to change. Aliases for the old names (RE_PSN_* and PSNR_* settings until 1.0, re_psn_*
metrics for one release, the re-psn:// scheme) are hand-written in later commits, not here.
"""
import subprocess
import sys

KEEP_FILES = {"CHANGELOG.md", "tools/rename_open_net.py"}  # release history stays as written
KEEP = ["re-psn.undecuple.com", "RePSN", "repsn.org"]
RULES = [("RE_PSN_", "OPEN_NET_"), ("re_psn_", "open_net_"), ("re-psn", "open-net"), ("re:psn", "open-net")]


def tracked():
    out = subprocess.run(["git", "ls-files", "-z"], check=True, capture_output=True).stdout
    return [p for p in out.decode().split("\0") if p]


def is_text(path):
    try:
        data = open(path, "rb").read()
    except OSError:
        return None
    if b"\0" in data:
        return None
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        return None


def main():
    changed = 0
    for path in tracked():
        if path in KEEP_FILES:
            continue
        text = is_text(path)
        if text is None:
            continue
        new = text
        for i, k in enumerate(KEEP):
            new = new.replace(k, f"\0KEEP{i}\0")
        for old, rep in RULES:
            new = new.replace(old, rep)
        for i, k in enumerate(KEEP):
            new = new.replace(f"\0KEEP{i}\0", k)
        if new != text:
            with open(path, "w", encoding="utf-8", newline="") as f:
                f.write(new)
            changed += 1
    moved = 0
    for path in tracked():
        if "re-psn" in path and path not in KEEP_FILES:
            dest = path.replace("re-psn", "open-net")
            subprocess.run(["mkdir", "-p", dest.rsplit("/", 1)[0]], check=True) if "/" in dest else None
            subprocess.run(["git", "mv", path, dest], check=True)
            moved += 1
    print(f"rename_open_net: {changed} files edited, {moved} paths moved", file=sys.stderr)


if __name__ == "__main__":
    main()
