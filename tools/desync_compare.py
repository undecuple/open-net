#!/usr/bin/env python3
"""Compare two lockstep hash logs and print the first frame where the two runs drifted.

Run: python3 tools/desync_compare.py A.log B.log

A hash log is plain text, one line per frame (docs/lockstep-kit.md, "Hash logs"):

    FRAME HASH [LABEL=HEX ...]

FRAME is a decimal frame number (0 to 2^32 - 1), HASH the frame's state hash in hex (1 to 16 digits), and each optional
LABEL=HEX a named block of state (a label of letters, digits, '_', '.' or '-', starting with a letter or '_'; its hash in
1 to 16 hex digits). Fields are separated by spaces or tabs. Blank lines and lines starting with '#' are ignored. Lines end
with LF or CRLF, and a UTF-8 byte order mark at the start of the file is skipped. Every frame line must end with a
newline: a last line without one is taken to be cut off (a run that stopped while writing) and is bad input. Frames
must increase from line to line; a label may appear once per line. Hex is compared by value, so 00ff equals FF.

The two logs are compared on the frames both contain. A frame differs when its hash differs or a block both lines name
differs; a block only one line names is listed but does not make a difference by itself. The tool prints the first
frame that differs, the blocks that differ there, and the last frame before it that matched.

Exit status: 0 when every common frame matches, 1 at a difference, 2 on bad input (a missing or unreadable file, a
malformed or cut-off line, frames out of order, an empty log or no frame in common). Standard library only.
"""

import argparse
import re
import sys


FRAME_MAX = 2**32 - 1
LABEL = re.compile(r"[A-Za-z_][A-Za-z0-9_.-]*\Z")
HEX = re.compile(r"[0-9A-Fa-f]{1,16}\Z")


class LogError(Exception):
    """A log that cannot be compared: the message names the file and, for a bad line, its number."""


class Entry:
    """One frame of a hash log: the hash and the named blocks, as text (for printing) and as numbers (for comparing)."""

    __slots__ = ("frame", "line", "hash_text", "hash", "blocks")

    def __init__(self, frame, line, hash_text, blocks):
        self.frame = frame
        self.line = line
        self.hash_text = hash_text
        self.hash = int(hash_text, 16)
        self.blocks = blocks  # label -> hex text, in the order of the line


def parse_line(text):
    """Parse one non-blank, non-comment line into (frame, hash text, blocks); raise ValueError with the reason."""
    fields = re.split(r"[ \t]+", text)
    if len(fields) < 2:
        raise ValueError("expected 'FRAME HASH [LABEL=HEX ...]'")
    frame_text, hash_text = fields[0], fields[1]
    if not frame_text.isascii() or not frame_text.isdigit():
        raise ValueError(f"frame {frame_text!r} is not a decimal number")
    frame = int(frame_text)
    if frame > FRAME_MAX:
        raise ValueError(f"frame {frame_text} is larger than {FRAME_MAX}")
    if not HEX.match(hash_text):
        raise ValueError(f"hash {hash_text!r} is not 1 to 16 hex digits")
    blocks = {}
    for field in fields[2:]:
        label, sep, value = field.partition("=")
        if not sep or not LABEL.match(label):
            raise ValueError(f"block {field!r} is not LABEL=HEX")
        if not HEX.match(value):
            raise ValueError(f"block {label} value {value!r} is not 1 to 16 hex digits")
        if label in blocks:
            raise ValueError(f"block {label} appears twice")
        blocks[label] = value
    return frame, hash_text, blocks


def read_log(path):
    """Read a hash log into a list of Entry in frame order; raise LogError for anything that is not a valid log."""
    try:
        with open(path, "rb") as f:
            data = f.read()
    except OSError as exc:
        raise LogError(f"{path}: cannot read: {exc.strerror or exc}") from None
    try:
        text = data.decode("utf-8-sig")
    except UnicodeDecodeError as exc:
        raise LogError(f"{path}: not UTF-8 text (byte {exc.start})") from None
    entries = []
    lines = text.split("\n")
    for number, line in enumerate(lines, 1):
        if line.endswith("\r"):
            line = line[:-1]
        stripped = line.strip(" \t")
        if not stripped or stripped.startswith("#"):
            continue
        if number == len(lines):   # the text after the last newline: a frame line that was not finished
            raise LogError(f"{path}:{number}: last line has no newline (cut off?)")
        try:
            frame, hash_text, blocks = parse_line(stripped)
        except ValueError as exc:
            raise LogError(f"{path}:{number}: {exc}") from None
        if entries and frame <= entries[-1].frame:
            raise LogError(f"{path}:{number}: frame {frame} does not come after frame {entries[-1].frame}")
        entries.append(Entry(frame, number, hash_text, blocks))
    if not entries:
        raise LogError(f"{path}: no frames")
    return entries


def differing_blocks(a, b):
    """The blocks of two entries: (label, a text, b text) for those that differ, and the labels only in a, only in b."""
    differ = [(label, text, b.blocks[label]) for label, text in a.blocks.items()
              if label in b.blocks and int(text, 16) != int(b.blocks[label], 16)]
    only_a = [label for label in a.blocks if label not in b.blocks]
    only_b = [label for label in b.blocks if label not in a.blocks]
    return differ, only_a, only_b


def compare(a_entries, b_entries):
    """Walk the frames both logs contain. Return (first differing pair or None, last matching frame or None, frames compared)."""
    b_by_frame = {e.frame: e for e in b_entries}
    last_match = None
    compared = 0
    for a in a_entries:
        b = b_by_frame.get(a.frame)
        if b is None:
            continue
        compared += 1
        differ, _, _ = differing_blocks(a, b)
        if a.hash != b.hash or differ:
            return (a, b), last_match, compared
        last_match = a.frame
    return None, last_match, compared


def report(a_name, b_name, a_entries, b_entries, out):
    """Compare two parsed logs, print the result to out and return the exit status (0 match, 1 difference, 2 nothing to compare)."""
    first, last_match, compared = compare(a_entries, b_entries)
    width = max(len(a_name), len(b_name))
    if first is not None:
        a, b = first
        print(f"first difference at frame {a.frame} ({a_name} line {a.line}, {b_name} line {b.line})", file=out)
        if a.hash != b.hash:
            print(f"  hash: {a_name:<{width}} {a.hash_text}", file=out)
            print(f"        {b_name:<{width}} {b.hash_text}", file=out)
        else:
            print(f"  hash: equal ({a.hash_text}); only blocks differ", file=out)
        differ, only_a, only_b = differing_blocks(a, b)
        if differ:
            print("  blocks that differ:", file=out)
            label_width = max(len(label) for label, _, _ in differ)
            for label, a_text, b_text in differ:
                print(f"    {label:<{label_width}}  {a_name} {a_text}  {b_name} {b_text}", file=out)
        elif a.blocks or b.blocks:
            print("  blocks that differ: none (the difference is outside the named blocks)", file=out)
        if only_a:
            print(f"  blocks only in {a_name}: {' '.join(only_a)}", file=out)
        if only_b:
            print(f"  blocks only in {b_name}: {' '.join(only_b)}", file=out)
        if last_match is None:
            print("last matching frame: none (the first frame in common already differs)", file=out)
        else:
            print(f"last matching frame: {last_match}", file=out)
        return 1
    if compared == 0:
        print(f"no frame in common: {a_name} has frames {a_entries[0].frame} to {a_entries[-1].frame}, "
              f"{b_name} has {b_entries[0].frame} to {b_entries[-1].frame}", file=out)
        return 2
    print(f"match: {compared} frames in common, all equal; last matching frame: {last_match}", file=out)
    for name, entries, other in ((a_name, a_entries, b_entries), (b_name, b_entries, a_entries)):
        extra = sum(1 for e in entries if e.frame > other[-1].frame)
        if extra:
            print(f"  {name} goes on for {extra} more frames (to frame {entries[-1].frame}) after the other log "
                  f"ends at frame {other[-1].frame}; they were not compared", file=out)
    for name, entries, other in ((a_name, a_entries, b_entries), (b_name, b_entries, a_entries)):
        before = sum(1 for e in entries if e.frame < other[0].frame)
        if before:
            print(f"  {name} starts earlier: {before} frames (from frame {entries[0].frame}) come before the other log "
                  f"starts at frame {other[0].frame}; they were not compared", file=out)
    for name, entries, other in ((a_name, a_entries, b_entries), (b_name, b_entries, a_entries)):
        other_frames = {e.frame for e in other}
        missing = sum(1 for e in entries
                      if other[0].frame <= e.frame <= other[-1].frame and e.frame not in other_frames)
        if missing:
            print(f"  {name}: {missing} frames within the other log's range are not in the other log; they were not "
                  f"compared", file=out)
    return 0


def main(argv=None, out=None, err=None):
    out = sys.stdout if out is None else out
    err = sys.stderr if err is None else err
    parser = argparse.ArgumentParser(
        description="Print the first frame where two lockstep hash logs differ (docs/lockstep-kit.md).",
        epilog="Exit status: 0 the logs match, 1 they differ, 2 bad input.")
    parser.add_argument("a", metavar="A.log", help="the first hash log")
    parser.add_argument("b", metavar="B.log", help="the second hash log")
    args = parser.parse_args(argv)
    try:
        a_entries = read_log(args.a)
        b_entries = read_log(args.b)
    except LogError as exc:
        print(f"desync_compare: {exc}", file=err)
        return 2
    return report(args.a, args.b, a_entries, b_entries, out)


if __name__ == "__main__":
    sys.exit(main())
