#!/usr/bin/env python3
"""
Reboot the ds5dongle into BOOTSEL (USB bootloader) from the host, so it can be
reflashed without the physical BOOTSEL button.

Use --check to query the capability without rebooting. A reset can interrupt
the HID request. Verify that the boot drive appears before copying the UF2.

Requires: pip install hidapi
Run:      python reboot_bootsel.py
"""
import argparse
import sys

from config_tool import (FEATURE_REPORT_LEN, PIDS, REPORT_SET, VID,
                         _load_hid, is_gamepad_hid, read_version)

REPORT_STATUS = 0xF9
FUNCID_REBOOT_BOOTSEL = 0x04


def supports_bootsel(report, version):
    # hidapi includes the report ID. Payload byte 1 carries the audio
    # marker, bytes 2-3 the speaker diagnostics and byte 4 capabilities.
    if len(report) < 3 or report[0] != REPORT_STATUS or (report[2] & 0xFC) != 0x80:
        return False
    # Older local builds only compiled the command for this exact version.
    # An explicit capability byte always takes priority, including zero.
    if len(report) < 6:
        return version == "dev" and len(report) in (3, 5)
    return bool(report[5] & 1)


def request_bootsel(hid, check_only):
    gamepads = [d for d in hid.enumerate(VID)
                if d["product_id"] in PIDS and is_gamepad_hid(d)]
    if len(gamepads) != 1:
        sys.exit(f"Expected one connected DualSense gamepad interface, found {len(gamepads)}.")
    dev = hid.device()
    dev.open_path(gamepads[0]["path"])
    try:
        version = read_version(dev)
        if not version:
            sys.exit("Could not identify the dongle firmware.")
        report = dev.get_feature_report(REPORT_STATUS, FEATURE_REPORT_LEN)
        if not supports_bootsel(report, version):
            sys.exit(f"{version}: remote BOOTSEL not advertised. Use the physical button.")
        print(f"{version}: remote BOOTSEL available.")
        if check_only:
            return
        payload = bytes([REPORT_SET, FUNCID_REBOOT_BOOTSEL]).ljust(FEATURE_REPORT_LEN, b"\0")
        try:
            written = dev.send_feature_report(payload)
        except (OSError, ValueError) as exc:
            sys.exit(f"HID request interrupted ({exc}). Check for the boot drive before retrying.")
        if written != len(payload):
            sys.exit("Incomplete HID request. Check for the boot drive before retrying.")
        print("Reboot requested. Wait for the boot drive before copying the UF2.")
    finally:
        dev.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="Read status without rebooting")
    args = parser.parse_args()
    try:
        request_bootsel(_load_hid(), args.check)
    except (OSError, ValueError) as exc:
        sys.exit(f"Cannot communicate with the dongle: {exc}")


if __name__ == "__main__":
    main()
