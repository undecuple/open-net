# SPDX-License-Identifier: AGPL-3.0-or-later
"""Check build instructions from the directory named in the pair examples."""
from pathlib import Path
import re
import shlex
import unittest


ROOT = Path(__file__).resolve().parents[1]
PAIR = ROOT / "client/examples/pair"


class PairExampleInstructions(unittest.TestCase):
    def test_build_paths(self):
        for name, kit in (("pair_chat", "pair"), ("room_chat", "room"), ("lockstep_demo", "lockstep")):
            with self.subTest(name=name):
                example = PAIR / (name + ".c")
                text = example.read_text(encoding="utf-8")
                folder = ROOT / re.search(r"\(run from ([^)]+)\)", text).group(1)
                args = shlex.split(re.search(r"\* Build: (cc .+)", text).group(1))
                sources = [(folder / arg).resolve() for arg in args if arg.endswith(".c")]
                expected = ["psnr.c", "psnr_peer.c", "psnr_" + kit + ".c"]
                if kit == "lockstep":
                    expected.append("psnr_pair.c")
                self.assertCountEqual(sources, [example, *(ROOT / "client" / f for f in expected)])
                for path in sources:
                    self.assertTrue(path.is_file(), path)
                includes = [folder / arg[2:] for arg in args if arg.startswith("-I")]
                header = "psnr_" + kit + ".h"
                self.assertTrue(any((path / header).is_file() for path in includes), header)
                self.assertEqual(args[-2:], ["-o", name])
