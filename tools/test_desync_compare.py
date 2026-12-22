"""Tests for tools/desync_compare.py: the lockstep hash log compare tool."""

import contextlib
import io
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from tools import desync_compare


def log_lines(frames, change=None):
    """A log of frames 0..frames-1 with blocks pos and rng; change maps a frame to {field: value} overrides."""
    lines = ["# frame hash blocks"]
    for frame in range(frames):
        fields = {"hash": f"{frame * 7919 + 1:016x}", "pos": f"{frame * 3:x}", "rng": f"{frame * 5 + 2:x}"}
        fields.update((change or {}).get(frame, {}))
        lines.append(f"{frame} {fields['hash']} pos={fields['pos']} rng={fields['rng']}")
    return "\n".join(lines) + "\n"


class DesyncCompareTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)

    def write(self, name, text):
        path = Path(self.dir.name) / name
        path.write_text(text, encoding="utf-8", newline="")
        return str(path)

    def run_tool(self, a_text, b_text):
        a = self.write("a.log", a_text)
        b = self.write("b.log", b_text)
        out, err = io.StringIO(), io.StringIO()
        status = desync_compare.main([a, b], out=out, err=err)
        return status, out.getvalue(), err.getvalue()

    def test_equal_logs(self):
        status, out, err = self.run_tool(log_lines(100), log_lines(100))
        self.assertEqual(status, 0)
        self.assertIn("match: 100 frames in common", out)
        self.assertIn("last matching frame: 99", out)
        self.assertEqual(err, "")

    def test_difference_in_the_middle(self):
        status, out, _ = self.run_tool(log_lines(100), log_lines(100, {50: {"hash": "dead", "rng": "beef"},
                                                                       51: {"hash": "dead"}}))
        self.assertEqual(status, 1)
        self.assertIn("first difference at frame 50", out)
        self.assertIn("hash:", out)
        self.assertIn("dead", out)
        self.assertRegex(out, r"blocks that differ:\n +rng +\S+a\.log fc +\S+b\.log beef\n")
        self.assertNotRegex(out, r"\n +pos ")
        self.assertIn("last matching frame: 49", out)

    def test_difference_only_in_one_block(self):
        # The frame hash is equal (it does not cover the block), but one block differs: still a difference.
        status, out, _ = self.run_tool(log_lines(20), log_lines(20, {7: {"pos": "ff"}}))
        self.assertEqual(status, 1)
        self.assertIn("first difference at frame 7", out)
        self.assertIn("only blocks differ", out)
        self.assertRegex(out, r"\n +pos +\S+a\.log 15 +\S+b\.log ff\n")
        self.assertNotRegex(out, r"\n +rng ")
        self.assertIn("last matching frame: 6", out)

    def test_one_log_shorter(self):
        for a_frames, b_frames, longer in ((100, 60, "a.log"), (60, 100, "b.log")):
            with self.subTest(a=a_frames, b=b_frames):
                status, out, _ = self.run_tool(log_lines(a_frames), log_lines(b_frames))
                self.assertEqual(status, 0)
                self.assertIn("match: 60 frames in common", out)
                self.assertIn("last matching frame: 59", out)
                self.assertRegex(out, longer.replace(".", r"\.") + r" goes on for 40 more frames \(to frame 99\)")

    def test_shorter_log_with_a_difference(self):
        status, out, _ = self.run_tool(log_lines(100), log_lines(30, {29: {"hash": "1"}}))
        self.assertEqual(status, 1)
        self.assertIn("first difference at frame 29", out)
        self.assertIn("last matching frame: 28", out)

    def test_malformed_line(self):
        # Each bad line is refused for its own reason, not only at its line number.
        cases = {
            "one field": ("3\n", "expected 'FRAME HASH [LABEL=HEX ...]'"),
            "frame not a number": ("x3 00ff\n", "frame 'x3' is not a decimal number"),
            "negative frame": ("-1 00ff\n", "frame '-1' is not a decimal number"),
            "frame too large": ("4294967296 00ff\n", "frame 4294967296 is larger than 4294967295"),
            "hash not hex": ("3 00fg\n", "hash '00fg' is not 1 to 16 hex digits"),
            "hash too long": ("3 00000000000000001\n", "hash '00000000000000001' is not 1 to 16 hex digits"),
            "hash with 0x": ("3 0x1\n", "hash '0x1' is not 1 to 16 hex digits"),
            "block without value": ("3 00ff pos\n", "block 'pos' is not LABEL=HEX"),
            "block value not hex": ("3 00ff pos=zz\n", "block pos value 'zz' is not 1 to 16 hex digits"),
            "block label bad": ("3 00ff 1pos=1\n", "block '1pos=1' is not LABEL=HEX"),
            "block twice": ("3 00ff pos=1 pos=2\n", "block pos appears twice"),
        }
        for name, (bad, reason) in cases.items():
            with self.subTest(name):
                status, out, err = self.run_tool(log_lines(10), "0 1\n1 2\n" + bad)
                self.assertEqual(status, 2)
                self.assertEqual(out, "")
                self.assertRegex(err, r"^desync_compare: .*b\.log:3: ")
                self.assertTrue(err.endswith("b.log:3: " + reason + "\n"), err)

    def test_frames_out_of_order(self):
        for bad in ("0 1\n2 2\n1 3\n", "0 1\n1 2\n1 3\n"):
            with self.subTest(bad=bad):
                status, _, err = self.run_tool(bad, log_lines(3))
                self.assertEqual(status, 2)
                self.assertRegex(err, r"a\.log:3: frame 1 does not come after frame")

    def test_empty_missing_and_binary_input(self):
        status, _, err = self.run_tool("# only a comment\n\n", log_lines(3))
        self.assertEqual(status, 2)
        self.assertIn("a.log: no frames", err)

        b =Path(self.dir.name) / "binary.log"
        b.write_bytes(b"0 1\n1 \xff\n")
        err_io = io.StringIO()
        status = desync_compare.main([self.write("a.log", log_lines(3)), str(b)], out=io.StringIO(), err=err_io)
        self.assertEqual(status, 2)
        self.assertIn("not UTF-8", err_io.getvalue())

        err_io = io.StringIO()
        status = desync_compare.main([self.write("a.log", log_lines(3)), os.path.join(self.dir.name, "missing.log")],
                                     out=io.StringIO(), err=err_io)
        self.assertEqual(status, 2)
        self.assertIn("cannot read", err_io.getvalue())

    def test_cut_off_last_line_is_bad_input(self):
        full = log_lines(300)
        good = full.splitlines()[-1]
        self.assertTrue(good.startswith("299 "))
        cuts = {
            "inside the frame number": "29",
            "after the frame number": "299 ",
            "inside the hash": good[:8],
            "inside a block value": good[:good.index("pos=") + 8],
            "right after the equals sign": good[:good.index("pos=") + 4],
            "complete but for the newline": good,
        }
        for name, last in cuts.items():
            for side in ("a", "b"):
                with self.subTest(name, side=side):
                    cut = "".join(full.splitlines(True)[:-1]) + last
                    status, out, err = self.run_tool(*((cut, full) if side == "a" else (full, cut)))
                    self.assertEqual(status, 2)
                    self.assertEqual(out, "")
                    self.assertRegex(err, rf"^desync_compare: .*{side}\.log:301: last line has no newline")

    def test_no_newline_after_a_comment_or_blank_last_line_is_fine(self):
        for tail in ("# end of log", "   ", "\t"):
            with self.subTest(tail=tail):
                status, out, _ = self.run_tool(log_lines(5) + tail, log_lines(5))
                self.assertEqual(status, 0)
                self.assertIn("match: 5 frames in common", out)

    def test_byte_order_mark_and_crlf(self):
        status, out, _ = self.run_tool("\ufeff# header\r\n" + log_lines(5).replace("\n", "\r\n"), log_lines(5))
        self.assertEqual(status, 0)
        status, out, _ = self.run_tool("\ufeff0 1\n1 2\n", "0 1\n1 3\n")
        self.assertEqual(status, 1)
        self.assertIn("first difference at frame 1", out)

    def test_only_spaces_and_tabs_separate_fields_and_only_newlines_end_lines(self):
        for name, sep in (("form feed", "\x0c"), ("no-break space", "\u00a0"), ("line separator", "\u2028"),
                          ("next line", "\x85"), ("vertical tab", "\x0b"), ("carriage return", "\r")):
            with self.subTest(name):
                status, out, err = self.run_tool(log_lines(3), f"0 1\n1{sep}2\n2 3\n")
                self.assertEqual(status, 2)
                self.assertEqual(out, "")
                self.assertRegex(err, r"b\.log:2: ")   # the line number does not shift
                # The separator does not split the line, so it has one field.
                self.assertTrue(err.endswith("b.log:2: expected 'FRAME HASH [LABEL=HEX ...]'\n"), err)
        status, _, _ = self.run_tool("0 1\n1\t2\n", "0 1\n1 \t 2\n")
        self.assertEqual(status, 0)

    def test_frames_before_the_other_logs_start_are_not_within_its_range(self):
        status, out, _ = self.run_tool("0 1\n1 2\n2 3\n3 4\n", "2 3\n3 4\n")
        self.assertEqual(status, 0)
        self.assertIn("a.log starts earlier: 2 frames (from frame 0) come before the other log starts at frame 2", out)
        self.assertNotIn("within the other log's range", out)
        status, out, _ = self.run_tool("0 1\n3 4\n", "0 1\n1 2\n3 4\n")
        self.assertIn("b.log: 1 frames within the other log's range are not in the other log", out)

    def test_no_frame_in_common(self):
        status, out, _ = self.run_tool("0 1\n1 2\n", "5 1\n6 2\n")
        self.assertEqual(status, 2)
        self.assertIn("no frame in common", out)

    def test_hex_by_value_comments_crlf_and_sparse_frames(self):
        a = "# a comment\r\n\r\n0 00FF rng=0A\r\n30 1 rng=b\r\n60 2\r\n"
        b = "0 ff rng=a\n10 5\n30 01 rng=00b\n60 0002\n"
        status, out, _ = self.run_tool(a, b)
        self.assertEqual(status, 0)
        self.assertIn("match: 3 frames in common", out)
        self.assertRegex(out, r"b\.log: 1 frames within the other log's range are not in the other log")

    def test_block_only_in_one_log_is_listed_not_a_difference(self):
        status, out, _ = self.run_tool("0 1\n1 2 extra=5\n", "0 1\n1 2\n")
        self.assertEqual(status, 0)
        status, out, _ = self.run_tool("0 1\n1 2 extra=5\n", "0 1\n1 3\n")
        self.assertEqual(status, 1)
        self.assertIn("blocks only in", out)
        self.assertIn("extra", out)

    def test_first_common_frame_differs(self):
        status, out, _ = self.run_tool("0 1\n", "0 2\n")
        self.assertEqual(status, 1)
        self.assertIn("last matching frame: none", out)

    def test_usage_error_is_status_2(self):
        usage = io.StringIO()
        with contextlib.redirect_stderr(usage):
            with self.assertRaises(SystemExit) as error:
                desync_compare.main(["only-one.log"])
        self.assertEqual(error.exception.code, 2)
        self.assertIn("error: the following arguments are required: B.log", usage.getvalue())


@unittest.skipUnless(os.name == "posix" and shutil.which("cc"), "needs a C compiler")
class HashLogExampleTest(unittest.TestCase):
    """client/examples/pair/hash_log.c writes logs the tool reads; its documented desync is found."""

    def test_example_logs(self):
        root = Path(__file__).resolve().parents[1]
        with tempfile.TemporaryDirectory() as tmp:
            program = Path(tmp) / "hash_log"
            subprocess.run(["cc", "-std=c99", "-Wall", "-Wextra", "-pedantic", "-Werror",
                            str(root / "client/examples/pair/hash_log.c"), "-o", str(program)], check=True)
            logs = {}
            for name, args in (("a", ["300"]), ("same", ["300"]), ("b", ["300", "170"]), ("short", ["200"])):
                logs[name] = Path(tmp) / f"{name}.log"
                with open(logs[name], "w", encoding="ascii") as f:
                    subprocess.run([str(program)] + args, stdout=f, check=True)

            def compare(x, y):
                out = io.StringIO()
                return desync_compare.main([str(logs[x]), str(logs[y])], out=out, err=out), out.getvalue()

            status, out = compare("a", "same")
            self.assertEqual((status, out.splitlines()[0]),
                             (0, "match: 300 frames in common, all equal; last matching frame: 299"))
            status, out = compare("a", "b")
            self.assertEqual(status, 1)
            self.assertIn("first difference at frame 170", out)
            self.assertRegex(out, r"blocks that differ:\n +rng .*\nlast matching frame: 169\n$")
            status, out = compare("a", "short")
            self.assertEqual(status, 0)
            self.assertIn("goes on for 100 more frames (to frame 299)", out)

            # a desync at frame 0 can be shown, and arguments that are not numbers are refused
            with open(Path(tmp) / "zero.log", "w", encoding="ascii") as f:
                subprocess.run([str(program), "5", "0"], stdout=f, check=True)
            logs["zero"] = Path(tmp) / "zero.log"
            status, out = compare("a", "zero")
            self.assertEqual(status, 1)
            self.assertIn("first difference at frame 0", out)
            for args in (["x"], ["5", "x"], ["5", "3x"], [""]):
                run = subprocess.run([str(program)] + args, capture_output=True, text=True)
                self.assertEqual((run.returncode, run.stdout), (2, ""), args)

            # a run that stopped in the middle of a line is bad input, wherever the line was cut
            whole = logs["a"].read_bytes()
            last = whole.rindex(b"\n", 0, len(whole) - 1) + 1
            for cut in (last + 2, last + 6, last + 25, len(whole) - 1):
                (Path(tmp) / "cut.log").write_bytes(whole[:cut])
                err = io.StringIO()
                self.assertEqual(desync_compare.main([str(logs["a"]), str(Path(tmp) / "cut.log")],
                                                     out=io.StringIO(), err=err), 2, cut - last)
                self.assertIn("last line has no newline", err.getvalue())


if __name__ == "__main__":
    unittest.main()
