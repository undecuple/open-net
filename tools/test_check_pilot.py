"""Exercise the recorded-evidence checks with synthetic observations only."""

import contextlib
import csv
import io
from pathlib import Path
import tempfile
import unittest

from tools import check_pilot


TEMPLATE = Path(__file__).resolve().parents[1] / "lab" / "pilot-runs.csv"


def observations():
    rows = check_pilot.read_sheet(TEMPLATE)
    for case, row in rows.items():
        if row["expected_route"] not in check_pilot.ROUTES:
            continue
        direct = row["expected_route"] == "direct"
        row.update(status="pass", title_id="DEMO", mode="versus", platform="linux",
                   build_a="demo-1", build_b="demo-1", server_revision="server-3", pair_id="pair-1",
                   host="B" if case.endswith("-2") else "A",
                   networks_distinct="yes", operators_independent="yes", setup_help="no",
                   manual_forwarding="no", router_changes="no", vpn_required="no",
                   automatic_mapping="unknown", join_seconds="60", policy_a="auto", policy_b="auto",
                   route_a="direct" if direct else "relay", route_b="direct" if direct else "relay",
                   isolated_counters="yes", relay_datagrams_delta="0" if direct else "10",
                   relay_payload_bytes_delta="0" if direct else "400", match_completed="yes",
                   final_result_agrees="yes", desync_count="0", stalls="1", cleanup_seconds="30",
                   redacted_evidence="sample-" + case)
    return rows


MIXED = "Title, mode, platform, builds, server revision or pair differ between attempts."
UNREADABLE = "Cannot read worksheet. Check the file and UTF-8 CSV format.\n"


class PilotTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.path = Path(directory.name) / "private-sheet.csv"

    def run_check(self, rows=None, strict=True):
        if rows is not None:
            with self.path.open("w", encoding="utf-8-sig", newline="") as f:
                writer = csv.DictWriter(f, list(reversed(check_pilot.FIELDS)))
                writer.writeheader()
                writer.writerows(rows)
        args = [str(self.path)] + (["--require-ready"] if strict else [])
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            status = check_pilot.main(args)
        return status, out.getvalue(), err.getvalue()

    def test_template_is_empty(self):
        rows = check_pilot.read_sheet(TEMPLATE)
        self.assertEqual(len(rows), 13)
        self.assertTrue(all(r["status"] == "unrun" for r in rows.values()))
        status, report, _ = self.run_check(rows.values())
        self.assertEqual(status, 1)
        self.assertIn("Direct | 0 | 0 | 0 | 0 | 3", report)
        self.assertEqual(self.run_check(strict=False)[0], 0)

    def test_six_matches_only_advance_to_manual_review(self):
        rows = observations()
        status, report, err = self.run_check(reversed(list(rows.values())))
        self.assertEqual(status, 0, err)
        self.assertIn("Ready for human review", report)
        self.assertIn("Automatic fallback | 3 | 3", report)
        self.assertEqual(report.count("Separate manual review"), 7)
        for private in ("demo-1", "server-3", "pair-1", "sample-direct-1"):
            self.assertNotIn(private, report)

    def test_manual_failure_stops_trial_even_when_routes_qualify(self):
        rows = observations()
        rows["expired_invite_refused-1"].update(status="fail", failure_reason="private-reason",
                                                redacted_evidence="private-reference")
        rows["expired_invite_refused-2"] = dict(rows["expired_invite_refused-1"],
                                                case="expired_invite_refused-2", status="pass",
                                                failure_reason="", redacted_evidence="private-retry")
        rows["no_relay_fail_closed-1"]["status"] = "blocked"
        for strict in (False, True):
            status, report, err = self.run_check(rows.values(), strict=strict)
            self.assertEqual(status, 0, err)
            self.assertTrue(report.startswith("**STOP"))
            self.assertNotIn("Ready for human review", report)
            self.assertIn("Route criteria met", report)
            self.assertIn("1 failed, 1 blocked, 5 unrun, 1 marked pass", report)
            self.assertIn("| expired_invite_refused-1 | fail |", report)
            self.assertNotIn("private-", report + err)

    def test_manual_stop_is_independent_of_route_failure(self):
        rows = observations()
        rows["direct-1"]["status"] = "fail"
        status, report, err = self.run_check(rows.values())
        self.assertEqual(status, 1, err)
        self.assertNotIn("STOP", report)

        rows["no_relay_fail_closed-1"]["status"] = "fail"
        status, report, err = self.run_check(rows.values())
        self.assertEqual(status, 1, err)
        self.assertTrue(report.startswith("**STOP"))

    def test_blocked_and_unrun_manual_checks_do_not_trigger_stop(self):
        rows = observations()
        rows["no_relay_fail_closed-1"]["status"] = "blocked"
        status, report, err = self.run_check(rows.values())
        self.assertEqual(status, 0, err)
        self.assertNotIn("STOP", report)
        self.assertIn("0 failed, 1 blocked, 6 unrun, 0 marked pass", report)

    def assert_not_ready(self, rows, *lines):
        """Not ready, and for the planted reason: the report must carry each named line."""
        report, ready = check_pilot.assess(rows)
        self.assertFalse(ready)
        for line in lines:
            self.assertIn(line, report.splitlines())

    def test_mixed_builds_and_pairs(self):
        for field in check_pilot.COMBINATION:
            with self.subTest(field=field):
                rows = observations()
                rows["direct-3"][field] = "another"
                self.assert_not_ready(rows, MIXED)
        rows = observations()
        for r in rows.values():
            if r["status"] == "pass":
                r["build_b"] = "other-build"
        self.assert_not_ready(rows, *(f"| {case} | pass | Check build mismatch |" for case in
                                      ("direct-1", "direct-3", "automatic_relay_fallback-2")))

    def test_both_routes_and_both_policies_required(self):
        for kind, wrong in (("direct", "relay"), ("automatic_relay_fallback", "direct")):
            for field, value in (("route_a", wrong), ("route_b", wrong), ("policy_b", "forced"),
                                 ("policy_a", ""), ("isolated_counters", "no"),
                                 ("relay_datagrams_delta", "1" if kind == "direct" else "0"),
                                 ("relay_payload_bytes_delta", "1" if kind == "direct" else "0")):
                with self.subTest(kind=kind, field=field):
                    rows = observations()
                    rows[kind + "-1"][field] = value
                    self.assert_not_ready(rows, f"| {kind}-1 | pass | Check {field} |")

    def test_basic_pass_requirements(self):
        # The report names the field it rejects; a few rules have their own names.
        named = {("host", "A"): "host swap", ("redacted_evidence", "SAMPLE-DIRECT-1"): "reused evidence"}
        for field, value in (("server_revision", "nightly"), ("host", "A"), ("match_completed", "no"),
                             ("setup_help", "yes"), ("manual_forwarding", "yes"), ("router_changes", "yes"),
                             ("vpn_required", "yes"), ("operators_independent", "no"), ("networks_distinct", "no"),
                             ("automatic_mapping", ""), ("final_result_agrees", "no"), ("desync_count", "1"),
                             ("stalls", "1.5"), ("join_seconds", "60.000001"), ("cleanup_seconds", "30.01"),
                             ("cleanup_seconds", "NaN"), ("join_seconds", "-1"), ("failure_reason", "stopped"),
                             ("redacted_evidence", ""), ("redacted_evidence", "SAMPLE-DIRECT-1")):
            with self.subTest(field=field, value=value):
                rows = observations()
                rows["automatic_relay_fallback-2"][field] = value
                name = named.get((field, value), field)
                self.assert_not_ready(rows, f"| automatic_relay_fallback-2 | pass | Check {name} |")

    def test_reuse_cannot_count_as_six_observations(self):
        rows = observations()
        for row in rows.values():
            if row["status"] == "pass":
                row["redacted_evidence"] = "same-ref"
        status, report, _ = self.run_check(rows.values())
        self.assertEqual(status, 1)
        self.assertEqual(report.count("reused evidence"), 6)
        self.assertNotIn("same-ref", report)

    def test_successful_retry_keeps_failure_or_block_visible(self):
        for status in ("fail", "blocked"):
            rows = observations()
            rows["direct-4"] = dict(rows["direct-3"], case="direct-4", redacted_evidence="retry")
            rows["direct-3"].update(status=status, failure_reason="private-category")
            code, out, _ = self.run_check(rows.values())
            self.assertEqual(code, 1)
            self.assertIn(f"| direct-3 | {status} |", out)
            self.assertIn("| direct-4 | pass |", out)
            self.assertNotIn("private-category", out)

    def test_reject_missing_cases_duplicates_bad_routes_or_hidden_attempts(self):
        rows = list(observations().values())
        # Every SheetError exits 2; the message says which rule refused the sheet.
        missing = "Keep all 13 cases and number retries consecutively within each route.\n"
        last = len(rows) + 2
        for bad, message in ((rows[1:], missing), (rows[:-1], missing),
                             (rows + [rows[0]], f"Check case, expected_route and uniqueness at line {last}.\n"),
                             (rows + [dict(rows[0], case="direct-5")], missing),
                             (rows + [dict(rows[0], case="direct-4", status="unrun")],
                              f"Observations on an unrun case at line {last}.\n"),
                             (rows + [dict(rows[0], case="direct-4", status="private-value")],
                              f"Check status at line {last}.\n"),
                             (rows + [dict(rows[0], case="private-value")],
                              f"Check case, expected_route and uniqueness at line {last}.\n")):
            with self.subTest(message=message):
                status, out, err = self.run_check(bad)
                self.assertEqual(status, 2)
                self.assertFalse(out)
                self.assertEqual(err, message)

    def test_invalid_files_do_not_leak_private_fields_or_paths(self):
        header = ",".join(check_pilot.FIELDS)
        for data, message in ((b"private-column", "Use the template headers exactly once.\n"),
                              (b"\xff", UNREADABLE),
                              ((header + "\nprivate-value").encode(), "Wrong number of fields at line 2.\n"),
                              ((header + '\n"private-value').encode(), UNREADABLE)):
            with self.subTest(data=data):
                self.path.write_bytes(data)
                status, out, err = self.run_check()
                self.assertEqual(status, 2)
                self.assertFalse(out)
                self.assertEqual(err, message)
        self.path.unlink()
        status, _, err = self.run_check()
        self.assertEqual(status, 2)
        self.assertEqual(err, UNREADABLE)


if __name__ == "__main__":
    unittest.main()
