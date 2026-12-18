"""Run Go JSON tests and require named conformance tests to pass.

Local test skips remain useful without optional compilers or server source.
CI uses this wrapper to reject skipped or filtered-out required tests.
Unrelated platform-specific skips are allowed.

--require PACKAGE:TEST names one test. --require-prefix PACKAGE:PREFIX:MIN covers a family: every top-level test of PACKAGE whose
name starts with PREFIX must pass (none failed or skipped, in any repetition) and at least MIN of them must have passed, so a new
TestConformance... test is held to the same rule without a new line, and deleting or renaming a family's tests below MIN fails.
"""

import argparse
import json
import subprocess
import sys


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--require", action="append", default=[], metavar="PACKAGE:TEST")
    parser.add_argument("--require-prefix", action="append", default=[], metavar="PACKAGE:PREFIX:MIN",
                        help="every top-level test of PACKAGE starting with PREFIX passes, and at least MIN of them ran")
    parser.add_argument("command", nargs=argparse.REMAINDER,
                        help="-- go test -json [other go test options]")
    args = parser.parse_args(argv)
    if not args.require and not args.require_prefix:
        parser.error("give at least one --require or --require-prefix")
    required = set()
    for spec in args.require:
        package, sep, test = spec.rpartition(":")
        if not sep or not package or not test:
            parser.error("--require must be PACKAGE:TEST")
        required.add((package, test))
    families = []
    for spec in args.require_prefix:
        head, sep, count = spec.rpartition(":")
        package, sep2, prefix = head.rpartition(":")
        if not sep or not sep2 or not package or not prefix or not count.isdigit() or int(count) < 1:
            parser.error("--require-prefix must be PACKAGE:PREFIX:MIN with MIN of 1 or more")
        families.append((package, prefix, int(count)))
    command = args.command
    if command[:1] == ["--"]:
        command = command[1:]
    if not command:
        parser.error("provide a command after --")
    try:
        child = subprocess.Popen(command, stdout=subprocess.PIPE, text=True,
                                 encoding="utf-8", errors="replace")
    except OSError as exc:
        print(f"conformance: cannot start command: {exc}", file=sys.stderr)
        return 1

    passed, rejected = set(), set()
    family_passed = [set() for _ in families]
    family_rejected = [set() for _ in families]
    invalid = False
    with child.stdout:
        for line in child.stdout:
            try:
                event = json.loads(line)
                if not isinstance(event, dict) or not isinstance(event.get("Action"), str):
                    raise ValueError("not a Go test event")
                if any(field in event and not isinstance(event[field], str)
                       for field in ("Package", "Test")):
                    raise ValueError("invalid package or test field")
                output = event.get("Output", "")
                if not isinstance(output, str):
                    raise ValueError("invalid Output field")
            except (ValueError, TypeError):
                invalid = True
                print("conformance: invalid Go JSON test output", file=sys.stderr)
                continue
            print(output, end="", flush=True)
            key = (event.get("Package"), event.get("Test"))
            if key in required:
                if event["Action"] == "pass":
                    passed.add(key)
                elif event["Action"] in ("skip", "fail"):
                    rejected.add(key)
            for i, (package, prefix, _) in enumerate(families):
                name = event.get("Test")
                if event.get("Package") == package and name and "/" not in name and name.startswith(prefix):
                    if event["Action"] == "pass":
                        family_passed[i].add(name)
                    elif event["Action"] in ("skip", "fail"):
                        family_rejected[i].add(name)
    status = child.wait()
    missing = required - passed - rejected
    for package, test in sorted(rejected):
        print(f"conformance: required test skipped or failed: {package}:{test}", file=sys.stderr)
    for package, test in sorted(missing):
        print(f"conformance: required test did not pass: {package}:{test}", file=sys.stderr)
    short = False
    for i, (package, prefix, minimum) in enumerate(families):
        for name in sorted(family_rejected[i]):
            print(f"conformance: test of the {package}:{prefix}* family skipped or failed: {name}", file=sys.stderr)
        # A test that passed in one repetition and was skipped in another counts as rejected, not as passed.
        ok = family_passed[i] - family_rejected[i]
        if len(ok) < minimum:
            short = True
            print(f"conformance: {package}:{prefix}* family: {len(ok)} tests passed, at least {minimum} required", file=sys.stderr)
    family_bad = any(family_rejected)
    if status:
        print(f"conformance: test command exited {status}", file=sys.stderr)
    if status or invalid or rejected or missing or short or family_bad:
        return 1
    print((f"conformance: all {len(required)} required tests passed" if required else "conformance:") +
          "".join(f"; {prefix}* {len(family_passed[i])} of at least {m}" for i, (_, prefix, m) in enumerate(families)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
