#!/usr/bin/env python3
"""Privacy scan of a commit range, run before a push and by CI on every pull request.

Checks, for each commit in the range (default origin/nightly..HEAD):
  identity     the author and the committer are listed in tools/privacy_scan.json;
  attribution  no attribution trailer or "Generated with" line (patterns in tools/privacy_scan.json) in the commit
               message or in an added line; trailer_exempt_authors there lets a named author (Dependabot) keep
               named patterns (its Signed-off-by) in its own commit messages, and nothing else;
  private      no private term in the commit message, an added line or an added or renamed file path;
  gitleaks     no secret, when gitleaks is on PATH (run with the repository's .gitleaks.toml and --redact).

The private terms are never in the repository. They come from --terms FILE, else the PRIVACY_TERMS environment
variable (one term per line), else the git-ignored file .privacy-terms at the top of the repository. A term is matched
case-insensitively as a plain substring; a line starting with "re:" is a regular expression. Blank lines and lines
starting with # are ignored. Terms are numbered from 1 in the order they appear, not counting those ignored lines.

Output never contains a term, the text that matched it, a commit message, an author or committer, or a path that
matches a term: a finding names only the commit, the file and line, and the term's number. Everything printed goes
through emit(), which accepts only numbers and the wrapper types below, so other text cannot be formatted in.

Exit status: 0 clean, 1 findings, 2 usage or configuration error.
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

DEFAULT_CONFIG = Path(__file__).resolve().with_name("privacy_scan.json")
DEFAULT_RANGE = "origin/nightly..HEAD"
TERMS_ENV = "PRIVACY_TERMS"
TERMS_FILE = ".privacy-terms"


class Public(str):
    """Text that is safe to print: written in this file or read from the public config."""


class Sha(str):
    """A commit id, checked to be hexadecimal."""

    def __new__(cls, value):
        if not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", value):
            raise UsageError("unexpected commit id from git")
        return super().__new__(cls, value)

    def __format__(self, spec):
        return str.__str__(self)[:12]


class SafePath:
    """A repository path. Printed as is, unless it matches a private term or holds control characters."""

    __slots__ = ("_text",)

    def __init__(self, path, terms):
        index = terms.match(path) if terms else None
        if index is not None:
            self._text = "(a path that matches private term #%d)" % index
        elif any(ord(c) < 32 or ord(c) == 127 for c in path):
            self._text = "(a path with control characters)"
        else:
            self._text = path

    def __format__(self, spec):
        return self._text


SAFE_TYPES = (int, Public, Sha, SafePath)


def safe_format(fmt, args):
    for arg in args:
        if isinstance(arg, bool) or not isinstance(arg, SAFE_TYPES):
            raise TypeError("only numbers, commit ids, checked paths and public text may be printed")
    return fmt.format(*args)


def emit(fmt, *args, stream=None):
    print(safe_format(fmt, args), file=stream or sys.stdout)


class UsageError(Exception):
    """A usage or configuration error. Its message is built by safe_format, like everything else printed."""

    def __init__(self, fmt, *args):
        super().__init__(safe_format(fmt, args))


class Terms:
    """The private terms. The term text stays inside the matchers; callers only ever get a term's number."""

    __slots__ = ("_matchers",)

    def __init__(self, text):
        matchers = []
        for raw in text.splitlines():
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            number = len(matchers) + 1
            if line.startswith("re:"):
                body = line[3:].strip()
                if not body:
                    raise UsageError("private term #{} is an empty regular expression", number)
                try:
                    matchers.append(re.compile(body, re.IGNORECASE).search)
                except Exception:
                    raise UsageError("private term #{} is not a valid regular expression", number) from None
            else:
                folded = line.casefold()
                matchers.append(lambda text, folded=folded: folded in text.casefold())
        self._matchers = tuple(matchers)

    def __repr__(self):
        return "<private terms>"

    __str__ = __repr__

    def __len__(self):
        return len(self._matchers)

    def match(self, text):
        """The number of the first term found in text, or None."""
        for number, matcher in enumerate(self._matchers, 1):
            if matcher(text):
                return number
        return None


def git(top, *args, check=True):
    """Runs git and returns its output as text. Its stderr is never shown, since it can quote what it read."""
    cmd = ["git", "-c", "core.quotePath=false", "-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false",
           "-C", str(top), *args]
    proc = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    if check and proc.returncode != 0:
        raise UsageError("git {} failed (exit code {})", Public(args[0]), proc.returncode)
    return proc.stdout.decode("utf-8", errors="replace")


def load_config(path):
    try:
        data = json.loads(Path(path).read_text(encoding="utf-8"))
        identities = {role: {identity(entry) for entry in data[role]} for role in ("authors", "committers")}
        patterns = [(Public(item["name"]), re.compile(item["re"], re.IGNORECASE)) for item in data["attribution"]]
        names = {name for name, _ in patterns}
        trailer_exempt = {}
        for item in data.get("trailer_exempt_authors", []):
            exempted = set(item["patterns"])
            if not exempted <= names:
                raise ValueError
            trailer_exempt.setdefault(identity(item["author"]), set()).update(exempted)
        exempt = set(data.get("attribution_exempt_paths", []))
    except Exception:
        raise UsageError("cannot read the config file (tools/privacy_scan.json)") from None
    return identities, patterns, trailer_exempt, exempt


def identity(entry):
    """("Name", "email in lower case") from "Name <email>"."""
    match = re.fullmatch(r"(.+) <([^<>]+)>", entry)
    if not match:
        raise ValueError
    return match[1], match[2].lower()


def is_tracked(top, path):
    try:
        rel = Path(path).resolve().relative_to(Path(top).resolve())
    except ValueError:
        return False
    return bool(git(top, "ls-files", "--", str(rel)).strip())


def load_terms(top, terms_arg):
    """Returns (terms or None, a public note on where they came from or why they were skipped)."""
    if terms_arg:
        try:
            text = Path(terms_arg).read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            raise UsageError("the term file given by --terms is not UTF-8") from None
        except OSError:
            raise UsageError("cannot read the term file given by --terms") from None
        if is_tracked(top, terms_arg):
            raise UsageError("the term file given by --terms is tracked by git; it must stay out of the repository")
        source = Public("--terms file")
    elif os.environ.get(TERMS_ENV, "").strip():
        text, source = os.environ[TERMS_ENV], Public(TERMS_ENV)
    else:
        default = Path(top) / TERMS_FILE
        if not default.exists():
            return None, Public("no list (set " + TERMS_ENV + " or create " + TERMS_FILE + ")")
        if is_tracked(top, default):
            raise UsageError("{} is tracked by git; it must stay out of the repository", Public(TERMS_FILE))
        try:
            text = default.read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            raise UsageError("{} is not UTF-8", Public(TERMS_FILE)) from None
        except OSError:
            raise UsageError("cannot read {}", Public(TERMS_FILE)) from None
        source = Public(TERMS_FILE)
    terms = Terms(text)
    if not len(terms):
        return None, Public("the list from " + source + " holds no terms")
    return terms, source


def resolve_range(top, spec):
    parts = spec.split("..")
    if len(parts) != 2 or not parts[0] or not parts[1] or parts[1].startswith("."):
        raise UsageError("--range must have the form BASE..HEAD")
    shas = []
    for part in parts:
        out = git(top, "rev-parse", "--verify", "--quiet", "--end-of-options", part + "^{commit}", check=False).strip()
        if not out:
            raise UsageError("--range: cannot resolve one of its ends to a commit")
        shas.append(Sha(out))
    return shas


def commits(top, base, head):
    out = git(top, "log", "-z", "--reverse", "--format=%H%x1f%P%x1f%an%x1f%ae%x1f%cn%x1f%ce%x1f%B",
              "%s..%s" % (base, head), "--")
    result = []
    for record in out.split("\0"):
        if not record.strip():
            continue
        sha, parents, an, ae, cn, ce, body = record.split("\x1f", 6)
        result.append({"sha": Sha(sha.strip()), "parents": len(parents.split()), "author": (an, ae.lower()),
                       "committer": (cn, ce.lower()), "message": body})
    return result


def unquote(path):
    """Undoes git's C-style quoting of a path."""
    if not (len(path) >= 2 and path[0] == '"' and path[-1] == '"'):
        return path
    out, i, body = bytearray(), 0, path[1:-1]
    simple = {"a": 7, "b": 8, "t": 9, "n": 10, "v": 11, "f": 12, "r": 13, '"': 34, "\\": 92}
    while i < len(body):
        c = body[i]
        if c == "\\" and i + 1 < len(body):
            nxt = body[i + 1]
            if nxt in simple:
                out.append(simple[nxt])
                i += 2
                continue
            if re.fullmatch(r"[0-7]{3}", body[i + 1:i + 4]):
                out.append(int(body[i + 1:i + 4], 8))
                i += 4
                continue
        out += c.encode("utf-8")
        i += 1
    return out.decode("utf-8", errors="replace")


HUNK = re.compile(r"^(@{2,}) (?:-\S+ )+\+(\d+)(?:,\d+)? @{2,}")


def added_lines(diff):
    """(path, line number, text) for each line a commit adds; for a merge, the lines new to every parent."""
    path, width, line_no, in_hunk = None, 1, 0, False
    for line in diff.split("\n"):
        if line.startswith(("diff --git ", "diff --cc ", "diff --combined ")):
            path, in_hunk = None, False
            continue
        hunk = HUNK.match(line)
        if hunk:
            width, line_no, in_hunk = len(hunk[1]) - 1, int(hunk[2]), True
            continue
        if not in_hunk:
            if line.startswith("+++ "):
                name = unquote(line[4:])
                path = None if name == "/dev/null" else name[2:]
            continue
        prefix, text = line[:width], line[width:]
        if len(prefix) < width or line.startswith("\\"):
            continue
        if prefix == "+" * width:
            yield path, line_no, text
            line_no += 1
        elif "-" not in prefix:
            line_no += 1


def new_paths(top, commit):
    if commit["parents"] > 1:
        out = git(top, "diff-tree", "-r", "-z", "--cc", "--name-status", "--no-commit-id", commit["sha"])
        fields = [f for f in out.split("\0")]
        paths = []
        for i in range(0, len(fields) - 1, 2):
            if fields[i] and set(fields[i]) == {"A"}:
                paths.append(fields[i + 1])
        return paths
    out = git(top, "diff-tree", "-r", "-z", "-M", "--name-status", "--no-commit-id", "--root", commit["sha"])
    fields, paths, i = out.split("\0"), [], 0
    while i < len(fields) and fields[i]:
        status = fields[i]
        if status[0] in "RC":
            paths.append(fields[i + 2])
            i += 3
        else:
            if status[0] == "A":
                paths.append(fields[i + 1])
            i += 2
    return paths


def scan_commits(top, base, head, identities, patterns, trailer_exempt, exempt, terms):
    """Returns the number of findings for each check, printing each finding."""
    counts = {"identity": 0, "attribution": 0, "private": 0}
    for commit in commits(top, base, head):
        sha = commit["sha"]
        for role, key in (("author", "authors"), ("committer", "committers")):
            if commit[role] not in identities[key]:
                emit("FAIL identity: the {} of commit {} is not an allowed identity (tools/privacy_scan.json)",
                     Public(role), sha)
                counts["identity"] += 1
        # Only the patterns the config names, only for that exact author, only in the message.
        message_exempt = trailer_exempt.get(commit["author"], set())
        for line_no, line in enumerate(commit["message"].splitlines(), 1):
            for name, pattern in patterns:
                if name not in message_exempt and pattern.search(line):
                    emit("FAIL attribution: commit {} message line {}: {}", sha, line_no, name)
                    counts["attribution"] += 1
            if terms:
                index = terms.match(line)
                if index is not None:
                    emit("FAIL private term #{} in commit {} message line {}", index, sha, line_no)
                    counts["private"] += 1
        if terms:
            for path in new_paths(top, commit):
                index = terms.match(path)
                if index is not None:
                    emit("FAIL private term #{} in the path of a file added or renamed by commit {}", index, sha)
                    counts["private"] += 1
        args = ["show", "--format=", "-p", "-U0", "-M", "--no-color", "--no-ext-diff", "--no-textconv"]
        if commit["parents"] > 1:
            args.append("--cc")
        for path, line_no, text in added_lines(git(top, *args, sha, "--")):
            if path is None:
                continue
            if path not in exempt:
                for name, pattern in patterns:
                    if pattern.search(text):
                        emit("FAIL attribution: {}:{} (commit {}): {}", SafePath(path, terms), line_no, sha, name)
                        counts["attribution"] += 1
            if terms:
                index = terms.match(text)
                if index is not None:
                    emit("FAIL private term #{} at {}:{} (commit {})", index, SafePath(path, terms), line_no, sha)
                    counts["private"] += 1
    return counts


def run_gitleaks(top, base, head, mode, terms):
    """Returns the number of findings, or None when gitleaks was not run."""
    if mode == "off":
        emit("gitleaks: off")
        return None
    exe = shutil.which("gitleaks")
    if not exe:
        if mode == "require":
            raise UsageError("gitleaks is required (--gitleaks require) but is not on PATH")
        emit("gitleaks: not available (install gitleaks to include the secrets check)")
        return None
    with tempfile.TemporaryDirectory() as tmp:
        report = os.path.join(tmp, "gitleaks.json")
        cmd = [exe, "git", "--log-opts", "%s..%s" % (base, head), "--redact", "--no-banner", "--log-level", "error",
               "--exit-code", "3", "--report-format", "json", "--report-path", report, "-i", str(top)]
        config = Path(top) / ".gitleaks.toml"
        if config.exists():
            cmd += ["--config", str(config)]
        cmd.append(str(top))
        # gitleaks' own output can name commit authors, so none of it is shown.
        proc = subprocess.run(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        if proc.returncode not in (0, 3):
            raise UsageError("gitleaks failed (exit code {})", proc.returncode)
        try:
            with open(report, encoding="utf-8") as f:
                leaks = json.load(f)
        except Exception:
            raise UsageError("cannot read the gitleaks report") from None
    for leak in leaks:
        rule = leak.get("RuleID", "")
        rule = Public(rule) if re.fullmatch(r"[A-Za-z0-9_.-]{1,80}", str(rule)) else Public("unknown")
        commit = str(leak.get("Commit", ""))
        where = Sha(commit) if re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", commit) else Public("unknown")
        try:
            line_no = int(leak.get("StartLine", 0))
        except (TypeError, ValueError):
            line_no = 0
        emit("FAIL gitleaks: rule {} at {}:{} (commit {})", rule, SafePath(str(leak.get("File", "")), terms),
             line_no, where)
    if not leaks and proc.returncode == 3:
        raise UsageError("gitleaks reported leaks but its report is empty")
    return len(leaks)


def run(argv):
    parser = argparse.ArgumentParser(description="Privacy scan of a commit range (see CONTRIBUTING.md).")
    parser.add_argument("--range", default=DEFAULT_RANGE, help="commits to scan, BASE..HEAD (default %(default)s)")
    parser.add_argument("--terms", metavar="FILE",
                        help="the private-term list (default: $%s, else %s at the top of the repository)"
                        % (TERMS_ENV, TERMS_FILE))
    parser.add_argument("--require-terms", action="store_true", help="fail (exit 2) when no term list is found")
    parser.add_argument("--gitleaks", choices=("auto", "require", "off"), default="auto",
                        help="auto: run gitleaks when it is on PATH; require: fail (exit 2) without it (CI)")
    parser.add_argument("--repo", default=".", help="the repository to scan (default: the current directory)")
    parser.add_argument("--config", default=str(DEFAULT_CONFIG), help=argparse.SUPPRESS)
    args = parser.parse_args(argv)

    top = git(args.repo, "rev-parse", "--show-toplevel").strip()
    identities, patterns, trailer_exempt, exempt = load_config(args.config)
    terms, source = load_terms(top, args.terms)
    if terms is None and args.require_terms:
        raise UsageError("no private-term list (--require-terms): {}", source)
    base, head = resolve_range(top, args.range)
    count = len(git(top, "rev-list", "%s..%s" % (base, head), "--").split())
    emit("privacy scan: {} commits, {}..{}", count, base, head)
    if terms is None:
        emit("private terms: skipped, {}", source)
    else:
        emit("private terms: from {}", source)
    counts = scan_commits(top, base, head, identities, patterns, trailer_exempt, exempt, terms)
    counts["gitleaks"] = run_gitleaks(top, base, head, args.gitleaks, terms)
    failed = 0
    for check in ("identity", "attribution", "private", "gitleaks"):
        n = counts[check]
        if n is None:
            continue
        if check == "private" and terms is None:
            continue
        failed += n
        emit("{}: {}", Public(check), Public("ok") if n == 0 else Public("%d findings" % n))
    emit("result: {}", Public("clean") if failed == 0 else Public("findings"))
    return 1 if failed else 0


def main(argv=None):
    try:
        return run(argv)
    except UsageError as err:
        print("privacy scan: " + str(err), file=sys.stderr)
        return 2
    except KeyboardInterrupt:
        return 130
    except Exception as err:  # the message could quote what was being read, so only the type is shown
        print("privacy scan: internal error (" + type(err).__name__ + ")", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
