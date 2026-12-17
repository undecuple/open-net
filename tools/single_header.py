#!/usr/bin/env python3
"""Write psnr_single.h: the C client and its kits in one stb-style header.

    python3 tools/single_header.py                  # print the header on stdout
    python3 tools/single_header.py --out FILE       # write it to FILE
    python3 tools/single_header.py --check FILE     # write nothing; exit 1 if FILE is not what it would write
    python3 tools/single_header.py --root DIR       # use another repository root (the tests use this)

The header holds the public headers (HEADERS), then the implementation (IMPLEMENTATION) behind
`#ifdef PSNR_IMPLEMENTATION`, in that order. A port defines PSNR_IMPLEMENTATION in exactly one C file before it includes
the header; every other file includes it plainly. The trophy SDK (psnr_app.c, psnr_app.h) is not included.

What the generator does to the sources:

- It drops each file's `/* SPDX-License-Identifier: ... */` first line and writes each distinct one once at the top,
  followed by the text of client/LICENSE. Every input must be MIT, the client's licence.
- It drops every `#include "..."` line. Each one must name a bundled file that comes earlier in the output; anything
  else stops the generator, so the order above is checked, not assumed.
- The .c files were written as separate translation units, so they reuse names: static functions (pump, fail),
  anonymous enum constants (PH_CONNECT), file-local typedefs (sock_t) and private macros (BUF_SIZE). A file-scope
  name that more than one implementation file declares is renamed inside each .c file that declares it with a
  `#define NAME psnr_single_<file>_NAME` before the file and an `#undef` after it. Every object-like or function-like
  macro a .c file defines is `#undef`-ed after it, except reserved names (a leading underscore) and WIN32_* switches.
- On POSIX systems the implementation needs declarations that strict -std=c99 hides (clock_gettime, getaddrinfo,
  getifaddrs), so the header defines _DEFAULT_SOURCE first when PSNR_IMPLEMENTATION is set. That only works if the
  header is the first include of the implementation file.

The output is deterministic: no time stamps, and the same sources give the same bytes.
"""
import argparse
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
OUTPUT_NAME = "psnr_single.h"

# Public part, in include order: each file includes only files above it.
HEADERS = (
    "client/psnr.h",
    "client/psnr_pair.h",
    "client/psnr_lockstep.h",
    "client/psnr_room.h",
)

# Implementation part, behind PSNR_IMPLEMENTATION. psnr_peer_internal.h is not public, so it sits here.
IMPLEMENTATION = (
    "client/psnr.c",
    "client/psnr_peer_internal.h",
    "client/psnr_peer.c",
    "client/psnr_pair.c",
    "client/psnr_lockstep.c",
    "client/psnr_room.c",
)

LICENCE_FILE = "client/LICENSE"
RENAME_PREFIX = "psnr_single_"

SPDX_RE = re.compile(r"/\*\s*SPDX-License-Identifier:\s*(\S+)[^*]*\*/\s*$")
LOCAL_INCLUDE_RE = re.compile(r'^\s*#\s*include\s*"([^"]+)"')
DEFINE_RE = re.compile(r"^\s*#\s*define\s+([A-Za-z_]\w*)")
TOKEN_RE = re.compile(r"[A-Za-z_]\w*|\d\w*|\S")


class GenerateError(Exception):
    """The sources cannot be bundled as they are."""


def read_source(root, rel):
    path = root / rel
    try:
        data = path.read_bytes()
    except OSError as e:
        raise GenerateError(f"{rel}: cannot read ({e.strerror})") from None
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError:
        raise GenerateError(f"{rel}: not UTF-8") from None
    return text.replace("\r\n", "\n")


def split_licence(rel, text):
    """Returns (SPDX identifier, the comment line, text without that line)."""
    first, _, rest = text.partition("\n")
    m = SPDX_RE.match(first)
    if not m:
        raise GenerateError(f"{rel}: first line is not a /* SPDX-License-Identifier: ... */ comment")
    return m.group(1), rest


def strip_includes(rel, text, emitted):
    """Drops the local #include lines; each must name a file emitted earlier. Returns (text, names dropped)."""
    out, dropped = [], []
    for line in text.split("\n"):
        m = LOCAL_INCLUDE_RE.match(line)
        if m:
            name = m.group(1)
            if name not in emitted:
                raise GenerateError(f'{rel}: #include "{name}" is not a bundled file that comes before it')
            dropped.append(name)
            continue
        out.append(line)
    return "\n".join(out), dropped


def blank_comments_and_strings(text):
    """Replaces comments and the insides of string and character literals with spaces, keeping newlines."""
    out = []
    i, n = 0, len(text)
    while i < n:
        c = text[i]
        if text.startswith("/*", i):
            end = text.find("*/", i + 2)
            end = n if end < 0 else end + 2
            out.append("".join(ch if ch == "\n" else " " for ch in text[i:end]))
            i = end
        elif text.startswith("//", i):
            end = text.find("\n", i)
            end = n if end < 0 else end
            out.append(" " * (end - i))
            i = end
        elif c in "\"'":
            j = i + 1
            while j < n and text[j] != c and text[j] != "\n":
                j += 2 if text[j] == "\\" else 1
            j = min(j + 1, n)
            out.append(c + " " * (j - i - 2) + c if j - i >= 2 else c)
            i = j
        else:
            out.append(c)
            i += 1
    return "".join(out)


def code_lines(blanked):
    """The blanked text without preprocessor lines (and their continuations)."""
    out, cont = [], False
    for line in blanked.split("\n"):
        directive = cont or line.lstrip().startswith("#")
        cont = directive and line.rstrip().endswith("\\")
        out.append("" if directive else line)
    return "\n".join(out)


def defined_macros(blanked):
    names = []
    cont = False
    for line in blanked.split("\n"):
        if not cont:
            m = DEFINE_RE.match(line)
            if m and m.group(1) not in names:
                names.append(m.group(1))
        cont = line.rstrip().endswith("\\") and (cont or line.lstrip().startswith("#"))
    return names


def top_level_statements(code):
    """Splits file-scope code into statements: lists of tokens, where a braced body is one nested list."""
    tokens = TOKEN_RE.findall(code)
    statements, stack = [], [[]]
    for tok in tokens:
        if tok == "{":
            stack.append([])
        elif tok == "}":
            if len(stack) == 1:
                raise GenerateError("unbalanced braces")
            body = stack.pop()
            stack[-1].append(body)
            # A function body ends its statement; a struct, union or enum body is followed by declarators and ';'.
            if len(stack) == 1 and len(stack[0]) >= 2 and stack[0][-2] == ")":
                statements.append(stack[0])
                stack[0] = []
        elif tok == ";" and len(stack) == 1:
            statements.append(stack[0])
            stack[0] = []
        else:
            stack[-1].append(tok)
    if len(stack) != 1:
        raise GenerateError("unbalanced braces")
    if stack[0]:
        statements.append(stack[0])
    return statements


def is_ident(tok):
    return isinstance(tok, str) and re.match(r"[A-Za-z_]\w*$", tok) is not None


def declarator_name(stmt):
    """The declared name of a top-level statement: `(*name)` for a function pointer, else the identifier before the
    first '(' (a function), else the last identifier before '=' or '[' or the end."""
    flat = [t for t in stmt if isinstance(t, str)]
    for i in range(len(flat) - 3):
        if flat[i] == "(" and flat[i + 1] == "*" and is_ident(flat[i + 2]) and flat[i + 3] == ")":
            return flat[i + 2]
    for i, tok in enumerate(stmt):
        if tok == "(":
            return stmt[i - 1] if i and is_ident(stmt[i - 1]) else None
        if tok in ("=", "["):
            break
    else:
        i = len(stmt)
    names = [t for t in stmt[:i] if is_ident(t)]
    return names[-1] if names else None


def file_scope_names(text):
    """Names a source file declares at file scope that could clash with another file's: static functions and
    variables, typedef names, struct, union and enum tags, and enumeration constants."""
    statements = top_level_statements(code_lines(blank_comments_and_strings(text)))
    names = set()
    for stmt in statements:
        for i, tok in enumerate(stmt):
            if tok in ("struct", "union", "enum") and i + 1 < len(stmt):
                if is_ident(stmt[i + 1]) and i + 2 < len(stmt) and isinstance(stmt[i + 2], list):
                    names.add(stmt[i + 1])
            if tok == "enum":
                body = next((t for t in stmt[i + 1:i + 3] if isinstance(t, list)), None)
                if body is not None:
                    item = []
                    for t in body + [","]:
                        if t == ",":
                            if item and is_ident(item[0]):
                                names.add(item[0])
                            item = []
                        else:
                            item.append(t)
        head = stmt[:1]
        if head == ["static"] or head == ["typedef"]:
            name = declarator_name(stmt)
            if name:
                names.add(name)
    return names


def unit_name(rel):
    stem = pathlib.PurePosixPath(rel).stem
    return stem[len("psnr_"):] if stem.startswith("psnr_") else stem


def render(root, headers=HEADERS, implementation=IMPLEMENTATION):
    """Returns the header as text. headers and implementation are repository paths in output order."""
    licences, sections = [], []
    emitted = set()
    for rel in headers + implementation:
        text = read_source(root, rel)
        spdx, text = split_licence(rel, text)
        if spdx != "MIT":
            raise GenerateError(f"{rel}: licence {spdx}, but the single header is MIT")
        line = f"/* SPDX-License-Identifier: {spdx} */"
        if line not in licences:
            licences.append(line)
        text, _ = strip_includes(rel, text, emitted)
        emitted.add(pathlib.PurePosixPath(rel).name)
        sections.append((rel, text))

    impl = [(rel, text) for rel, text in sections if rel in implementation]
    declared = {}
    for rel, text in impl:
        for name in file_scope_names(text):
            declared.setdefault(name, []).append(rel)
    renames = {}
    for name, owners in sorted(declared.items()):
        if len(owners) < 2:
            continue
        in_headers = [rel for rel in owners if rel.endswith(".h")]
        if len(in_headers) > 1:
            raise GenerateError(f"{name} is declared in more than one bundled header: {', '.join(in_headers)}")
        for rel in owners:
            if rel.endswith(".c"):
                renames.setdefault(rel, []).append(name)

    licence_text = read_source(root, LICENCE_FILE).strip("\n")
    files = ", ".join(headers + implementation)
    out = []
    out.append(f"/* {OUTPUT_NAME} - the open-net C client in one file (stb style).\n"
               " *\n"
               " * Generated by tools/single_header.py from the open-net repository; do not edit it by hand.\n"
               f" * Sources, in order: {files}.\n"
               " *\n"
               " * In exactly one C file, define PSNR_IMPLEMENTATION and include this header before any other header:\n"
               " *\n"
               " *     #define PSNR_IMPLEMENTATION\n"
               f" *     #include \"{OUTPUT_NAME}\"\n"
               " *\n"
               " * Every other file includes it without the define. The API is the one in psnr.h, psnr_pair.h,\n"
               " * psnr_lockstep.h and psnr_room.h; see docs/sdk.md. On Windows link ws2_32.\n"
               " */")
    out.extend(licences)
    out.append("/*\n" + "\n".join((" * " + l).rstrip() for l in licence_text.split("\n")) + "\n */")
    out.append("")
    out.append("#if defined(PSNR_IMPLEMENTATION) && !defined(_WIN32) && !defined(_DEFAULT_SOURCE)\n"
               "#  define _DEFAULT_SOURCE 1   /* clock_gettime, getaddrinfo, getifaddrs under -std=c99 */\n"
               "#endif")
    out.append("")
    header_macros = set()   # macros of the headers written so far: a later .c file must not #undef them
    for rel, text in sections:
        if rel.endswith(".h"):
            header_macros.update(defined_macros(blank_comments_and_strings(text)))
        if rel == implementation[0]:
            out.append("#if defined(PSNR_IMPLEMENTATION) && !defined(PSNR_SINGLE_IMPLEMENTATION)\n"
                       "#define PSNR_SINGLE_IMPLEMENTATION\n")
        out.append(f"/* ---- begin {rel} ---- */")
        names = sorted(renames.get(rel, []))
        for name in names:
            out.append(f"#define {name} {RENAME_PREFIX}{unit_name(rel)}_{name}")
        out.append(text.strip("\n"))
        if rel.endswith(".c"):
            macros = [m for m in defined_macros(blank_comments_and_strings(text))
                      if not m.startswith("_") and not m.startswith("WIN32_")]
            clash = sorted(set(macros) & header_macros)
            if clash:
                raise GenerateError(f"{rel} defines {', '.join(clash)}, which a bundled header before it also defines")
            for name in names + macros:
                out.append(f"#undef {name}")
        out.append(f"/* ---- end {rel} ---- */")
        out.append("")
    out.append("#endif /* PSNR_IMPLEMENTATION */")
    return "\n".join(out) + "\n"


def main(argv=None):
    ap = argparse.ArgumentParser(description="Write psnr_single.h, the C client in one header.")
    group = ap.add_mutually_exclusive_group()
    group.add_argument("--out", metavar="FILE", help="write the header to FILE (default: stdout)")
    group.add_argument("--check", metavar="FILE", help="write nothing; exit 1 if FILE differs from the output")
    ap.add_argument("--root", metavar="DIR", default=str(ROOT), help="repository root (default: this checkout)")
    args = ap.parse_args(argv)

    try:
        text = render(pathlib.Path(args.root))
    except GenerateError as e:
        print(f"single_header: {e}", file=sys.stderr)
        return 2
    data = text.encode("utf-8")

    if args.check:
        try:
            current = pathlib.Path(args.check).read_bytes()
        except OSError:
            current = None
        if current != data:
            print(f"single_header: {args.check} is out of date; run python3 tools/single_header.py --out {args.check}",
                  file=sys.stderr)
            return 1
        return 0
    if args.out:
        pathlib.Path(args.out).write_bytes(data)
        return 0
    sys.stdout.buffer.write(data)
    return 0


if __name__ == "__main__":
    sys.exit(main())
