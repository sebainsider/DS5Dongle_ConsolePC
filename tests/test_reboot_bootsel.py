"""No USB access. Exercise the development reboot client with hidapi reports."""
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tools"))
import reboot_bootsel


class BootselTests(unittest.TestCase):
    def setUp(self):
        self.hid = Mock()
        self.keyboard = dict(product_id=0x0CE6, usage_page=1, usage=6, path=b"kbd")
        self.pad = dict(product_id=0x0CE6, usage_page=1, usage=5, path=b"pad")
        self.hid.enumerate.return_value = [self.keyboard, self.pad]
        self.dev = self.hid.device.return_value
        self.reports = {0xF8: b"\xf8dev-test\0", 0xF9: bytes([0xF9, 192, 0x82, 1, 100, 1])}
        self.dev.get_feature_report.side_effect = lambda key, size: self.reports[key]
        self.dev.send_feature_report.return_value = 64

    def request(self, check=False):
        with redirect_stdout(StringIO()):
            reboot_bootsel.request_bootsel(self.hid, check)

    def test_check_only_reads(self):
        self.request(check=True)
        self.dev.open_path.assert_called_once_with(b"pad")
        self.dev.send_feature_report.assert_not_called()
        self.dev.close.assert_called_once()

    def test_legacy_or_invalid_report_does_not_reboot(self):
        for status in ([], [0xF9, 192, 0x80, 1, 100], [0xF9, 192, 0x80, 1, 100, 0],
                       [0xF9, 192, 0, 0, 0, 1], [0xF7, 192, 0x80, 0, 0, 1]):
            with self.subTest(status=status), self.assertRaises(SystemExit):
                self.reports[0xF9] = bytes(status)
                self.request()
        self.dev.send_feature_report.assert_not_called()

    def test_no_unique_gamepad(self):
        for devices in ([self.keyboard], [self.pad, self.pad]):
            self.hid.enumerate.return_value = devices
            with self.assertRaises(SystemExit):
                self.request()
        self.hid.device.assert_not_called()

    def test_old_dev_only_when_capabilities_are_absent(self):
        self.reports[0xF8] = b"\xf8dev\0"
        self.reports[0xF9] = bytes([0xF9, 192, 0x80])
        self.request(check=True)
        self.reports[0xF9] += bytes(3)
        with self.assertRaises(SystemExit):
            self.request()
        self.dev.send_feature_report.assert_not_called()

    def test_only_bootsel_report_sent(self):
        self.request()
        self.dev.send_feature_report.assert_called_once_with(b"\xf6\x04" + bytes(62))
        self.dev.close.assert_called_once()

    def test_interrupted_write_is_unconfirmed(self):
        self.dev.send_feature_report.side_effect = OSError("disconnect")
        with self.assertRaisesRegex(SystemExit, "Check for the boot drive"):
            self.request()
        self.dev.close.assert_called_once()
