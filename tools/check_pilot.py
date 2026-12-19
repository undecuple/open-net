"""Check a two-player UDP match worksheet offline. No connection or evidence files are opened."""

import argparse
import csv
from collections import Counter
from decimal import Decimal
from pathlib import Path
import re
import sys


ROUTES = {"direct": "Direct", "automatic_relay_fallback": "Automatic fallback"}
CASES = {
    "direct": 3,
    "automatic_relay_fallback": 3,
    "private_relay_only": 3,
    "no_relay_fail_closed": 1,
    "private_unsupported_fail_closed": 1,
    "expired_invite_refused": 1,
    "disconnect_then_fresh_room": 1,
}
COMBINATION = "title_id mode platform build_a build_b server_revision pair_id".split()
FIELDS = ["case", "expected_route", "status"] + COMBINATION + (
    "host networks_distinct operators_independent setup_help manual_forwarding router_changes "
    "vpn_required automatic_mapping join_seconds policy_a policy_b route_a route_b isolated_counters "
    "relay_datagrams_delta relay_payload_bytes_delta match_completed final_result_agrees "
    "desync_count stalls cleanup_seconds peer_endpoint_seen direct_peer_attempts "
    "failure_reason redacted_evidence"
).split()


class SheetError(ValueError):
    """Report field names and row numbers only. The worksheet is private."""


def read_sheet(path):
    rows = {}
    with path.open(encoding="utf-8-sig", newline="") as stream:
        reader = csv.DictReader(stream, strict=True)
        if sorted(reader.fieldnames or []) != sorted(FIELDS):
            raise SheetError("Use the template headers exactly once.")
        for record in reader:
            if None in record or None in record.values():
                raise SheetError(f"Wrong number of fields at line {reader.line_num}.")
            row = {k: v.strip() for k, v in record.items()}
            case, route, status = row["case"], row["expected_route"], row["status"]
            if route not in CASES or not re.fullmatch(route + r"-[1-9][0-9]*", case) or case in rows:
                raise SheetError(f"Check case, expected_route and uniqueness at line {reader.line_num}.")
            if status not in ("unrun", "blocked", "fail", "pass"):
                raise SheetError(f"Check status at line {reader.line_num}.")
            if status == "unrun" and any(row[k] for k in FIELDS[3:]):
                raise SheetError(f"Observations on an unrun case at line {reader.line_num}.")
            rows[case] = row

    sizes = Counter(row["expected_route"] for row in rows.values())
    for route, required in CASES.items():
        for number in range(1, max(required, sizes[route]) + 1):
            if f"{route}-{number}" not in rows:
                raise SheetError("Keep all 13 cases and number retries consecutively within each route.")
    return rows


def identifier(value):
    return (re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._+-]{0,79}", value)
            and value.casefold() not in {"unknown", "pending", "tbd", "none", "na", "latest", "nightly", "main"})


def issues(row, rows, references):
    problems = []
    for field in COMBINATION + ["redacted_evidence"]:
        if not identifier(row[field]):
            problems.append(field)
    if len(row["title_id"]) > 12:
        problems.append("title_id")
    if row["build_a"] != row["build_b"]:
        problems.append("build mismatch")
    if references[row["redacted_evidence"].casefold()] > 1:
        problems.append("reused evidence")
    if row["host"] not in ("A", "B"):
        problems.append("host")
    route = row["expected_route"]
    if row["case"] == route + "-2" and row["host"] == rows[route + "-1"]["host"]:
        problems.append("host swap")

    for field in ("networks_distinct", "operators_independent", "isolated_counters",
                  "match_completed", "final_result_agrees"):
        if row[field] != "yes":
            problems.append(field)
    for field in ("setup_help", "manual_forwarding", "router_changes", "vpn_required"):
        if row[field] != "no":
            problems.append(field)
    if row["automatic_mapping"] not in ("yes", "no", "unknown"):
        problems.append("automatic_mapping")
    if row["failure_reason"]:
        problems.append("failure_reason")

    direct = route == "direct"
    for player in ("a", "b"):
        if row["policy_" + player] not in (("auto", "direct") if direct else ("auto",)):
            problems.append("policy_" + player)
        if row["route_" + player] != ("direct" if direct else "relay"):
            problems.append("route_" + player)
    for field, limit in (("join_seconds", 60), ("cleanup_seconds", 30)):
        value = row[field]
        if not re.fullmatch(r"[0-9]{1,10}(?:\.[0-9]{1,6})?", value) or Decimal(value) > limit:
            problems.append(field)
    for field in ("desync_count", "stalls", "relay_datagrams_delta", "relay_payload_bytes_delta"):
        value = row[field]
        if not re.fullmatch(r"[0-9]{1,20}", value):
            problems.append(field)
        elif field == "desync_count" and int(value) != 0:
            problems.append(field)
        elif field.startswith("relay_") and (int(value) == 0) != direct:
            problems.append(field)
    return problems


def assess(rows):
    references = Counter(row["redacted_evidence"].casefold() for row in rows.values()
                         if row["redacted_evidence"])
    combinations = set()
    counts = {route: Counter() for route in ROUTES}
    manual = Counter()
    details = []
    for case, row in rows.items():
        route, status = row["expected_route"], row["status"]
        if route not in ROUTES:
            manual[status] += 1
            note = "Separate manual review"
        else:
            group = counts[route]
            group[status] += 1
            if status in ("pass", "fail"):
                combinations.add(tuple(row[k] for k in COMBINATION))
            if status == "pass":
                errors = issues(row, rows, references)
                if errors:
                    note = "Check " + ", ".join(errors)
                else:
                    group["met"] += 1
                    note = "Meets recorded criteria"
            elif status == "unrun":
                note = "Pending"
            else:
                note = "Review reason" if row["failure_reason"] else "Add failure category"
        details.append(f"| {case} | {status} | {note} |")

    ready = len(combinations) == 1 and all(
        group["met"] == group["pass"] and not (group["fail"] or group["blocked"] or group["unrun"])
        for group in counts.values()
    )
    message = "Ready for human review" if ready else "Evidence incomplete or mixed"
    lines = []
    if manual["fail"]:
        if ready:
            message = "Route criteria met"
        lines.extend(["**STOP — A manual check failed. Halt the affected trial and withhold its claims.**", ""])
    lines.extend([f"# Direct and fallback matches — {message}", "",
                  f"Manual checks recorded separately — {manual['fail']} failed, {manual['blocked']} blocked, "
                  f"{manual['unrun']} unrun, {manual['pass']} marked pass.", "",
                  "| Route | Attempted | Met criteria | Failed | Blocked | Unrun |",
                  "|---|---:|---:|---:|---:|---:|"])
    for route, group in counts.items():
        lines.append(f"| {ROUTES[route]} | {group['pass'] + group['fail']} | {group['met']} | "
                     f"{group['fail']} | {group['blocked']} | {group['unrun']} |")
    if len(combinations) > 1:
        lines.extend(["", "Title, mode, platform, builds, server revision or pair differ between attempts."])
    lines.extend(["", "| Case | Recorded | Review |", "|---|---|---|", *details, "",
                  "Check the underlying evidence by hand. This summary grants no compatibility or privacy rating."])
    return "\n".join(lines), ready


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("worksheet", type=Path)
    parser.add_argument("--require-ready", action="store_true",
                        help="exit 1 for incomplete or mixed direct and fallback results")
    args = parser.parse_args(argv)
    try:
        report, ready = assess(read_sheet(args.worksheet))
    except SheetError as exc:
        print(exc, file=sys.stderr)
        return 2
    except (OSError, UnicodeError, csv.Error):
        print("Cannot read worksheet. Check the file and UTF-8 CSV format.", file=sys.stderr)
        return 2
    print(report)
    return 1 if args.require_ready and not ready else 0


if __name__ == "__main__":
    sys.exit(main())
