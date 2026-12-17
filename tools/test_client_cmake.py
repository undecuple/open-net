"""Build the FetchContent example from this checkout without network access."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


@unittest.skipUnless(os.name == "posix" and all(shutil.which(t) for t in ("cmake", "make", "cc")),
                     "needs CMake, make and a C compiler")
class ClientCMakeTest(unittest.TestCase):
    def test_source_consumer(self):
        version = subprocess.check_output(["cmake", "--version"], text=True).split()[2]
        if tuple(map(int, version.split(".")[:2])) < (3, 28):
            self.skipTest("FetchContent EXCLUDE_FROM_ALL needs CMake 3.28")

        with tempfile.TemporaryDirectory() as tmp:
            build = Path(tmp) / "example build"
            subprocess.run([
                "cmake", "-S", ROOT / "client/examples/fetchcontent", "-B", build,
                "-G", "Unix Makefiles", f"-DFETCHCONTENT_SOURCE_DIR_OPEN_NET={ROOT}",
                "-DFETCHCONTENT_FULLY_DISCONNECTED=ON",
                "-DCMAKE_C_STANDARD=11", "-DCMAKE_C_EXTENSIONS=OFF",
            ], check=True)
            subprocess.run(["cmake", "--build", build], check=True)

            # The executable compiles psnr.c once, without the trophy SDK or archive.
            self.assertCountEqual([p.name for p in build.rglob("*.c.o")],
                                  ["minimal.c.o", "psnr.c.o"])
            self.assertFalse(list(build.rglob("libpsnr.a")))
            result = subprocess.run([build / "psnr_minimal"], capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn("HOST PORT NAME", result.stderr)
