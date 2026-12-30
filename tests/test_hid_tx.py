"""Exercise the actual USB audio packetizer and the HID transmit queue together."""
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class HidTxTests(unittest.TestCase):
    def test_audio_and_control_backpressure(self):
        with tempfile.TemporaryDirectory() as directory:
            tmp = Path(directory)
            audio = (ROOT / "src/audio.cpp").read_text(encoding="utf-8")
            # Same host harness as transitions.sh. Inject completed Opus blocks
            # so this test needs WDL but no host build of the Opus library.
            (tmp / "audio.inc").write_text(
                audio[audio.index("#define INPUT_CHANNELS"):audio.index("static OpusEncoder")],
                encoding="utf-8")
            exe = tmp / "tx.exe"
            subprocess.run([
                "g++", "-std=c++20", "-O2", "-DWDL_RESAMPLE_TYPE=float",
                "-I", str(tmp), "-Isrc", "-Itools/haptics-bench", "-Ilib/WDL/WDL",
                "tests/hid_tx_test.cpp", "src/wdl_resample.cpp", "-o", str(exe),
            ], cwd=ROOT, check=True)
            subprocess.run([str(exe)], check=True, timeout=10)


if __name__ == "__main__":
    unittest.main()
