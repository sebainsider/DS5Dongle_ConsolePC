#!/usr/bin/env python3
"""Read Dock Events v1 from one dongle. Requires the hidapi Python package."""
import struct
import sys

from config_tool import PIDS, VID, _load_hid


def decode(report):
    if len(report) != 8:
        return None
    report_id, version, state, reserved, seq = struct.unpack('<BBBBI', bytes(report))
    if report_id != 0xFC or version != 1 or state > 1 or reserved:
        return None
    return seq, 'DOCKED' if state else 'UNDOCKED'


def listen(hid):
    paths = {d['path'] for d in hid.enumerate(VID)
             if d['product_id'] in PIDS and d.get('usage_page') == 0xFF31 and d.get('usage') == 0x74}
    if len(paths) != 1:
        sys.exit(f'Found {len(paths)} Dock Events interfaces. Enable Dock Events on one dongle and reconnect USB.')
    device = hid.device()
    device.open_path(paths.pop())
    try:
        print('Listening for dock changes. Press Ctrl+C to stop.', flush=True)
        last = None
        while True:
            # Block on incoming reports. A shared hidraw interface may also
            # carry media keys and mouse movement. Never log those reports.
            event = decode(device.read(64))
            if event is not None and event[0] != last:
                last = event[0]
                print(f'{last} {event[1]}', flush=True)
    finally:
        device.close()


if __name__ == '__main__':
    try:
        listen(_load_hid())
    except KeyboardInterrupt:
        pass
    except (OSError, ValueError) as exc:
        sys.exit(f'Dock Events connection ended ({exc}). Reopen after USB reconnects.')
