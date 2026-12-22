"""The NAT lab's probe pacing check (lab/pacing.py) on synthetic events; the lab run itself is not part of this suite."""

import importlib.util
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("lab_pacing", ROOT / "lab" / "pacing.py")
pacing = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(pacing)


def deadline_run(every_ms, count=20, deadline_ms=5004):
    """A pair host (player 0) and a room host (1) that send `count` probes `every_ms` apart, all lost, then fail."""
    lines = ["ev 0 0 start pair-host", "ev 0 1 start room-host"]
    for i in range(count):
        lines += ["ev %d 0 probe lost" % (10 + i * every_ms), "ev %d 1 probe lost" % (10 + i * every_ms)]
    lines += ["ev %d 0 failed server" % (10 + deadline_ms), "ev %d 1 failed server" % (10 + deadline_ms)]
    return pacing.parse("\n".join(lines))


class PacingCheckTests(unittest.TestCase):
    def test_current_pacing_passes(self):
        got = pacing.measure("deadline", deadline_run(252))
        self.assertEqual(got["pair.setup.interval_ms"], 252)
        self.assertEqual(got["room.setup.probes"], 20)
        self.assertEqual(pacing.check(got), [])

    def test_planted_interval_fails_by_name(self):
        got = pacing.measure("deadline", deadline_run(400, count=13))
        failures = pacing.check(got)
        self.assertTrue(any(f.startswith("FAIL pair.setup.interval_ms: measured 400,") for f in failures), failures)
        self.assertTrue(any(f.startswith("FAIL room.setup.probes:") for f in failures), failures)

    def test_refresh_and_paths(self):
        events = pacing.parse("\n".join([
            "ev 0 0 start pair-host", "ev 10 0 probe sent", "ev 11 0 reply", "ev 262 0 probe sent",
            "ev 15265 0 probe sent", "ev 30270 0 probe sent"]))
        got = pacing.measure("refresh", events)
        self.assertEqual(got["pair.refresh.first_after_reply_ms"], 251)
        self.assertEqual(got["pair.refresh.gap_one_lost_ms"], 30008)
        self.assertEqual(pacing.check({"symmetric.path": "direct"}),
                         ["FAIL symmetric.path: measured direct, baseline relay"])

    def test_burst_peak(self):
        self.assertEqual(pacing.peak([1000, 1005, 1019, 1020, 1300], 20), 3)

    def test_jitter_points_appear_once_in_each_kit(self):
        for kit in pacing.KITS:
            text = (ROOT / "client" / kit).read_text()
            out = pacing.jitter_copy(text, kit)
            for old, new in pacing.JITTER_POINTS:
                self.assertNotIn(old, out)
                self.assertEqual(out.count(new), 1)

    def test_missing_jitter_point_is_named(self):
        with self.assertRaisesRegex(pacing.LabError, "PROBE_RETRY_MS.*client/psnr_pair.c"):
            pacing.jitter_copy("nothing here", "psnr_pair.c")


if __name__ == "__main__":
    unittest.main()
