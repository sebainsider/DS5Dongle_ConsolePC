"""Host regression: python3 tests/test_led_brightness.py (requires g++ on PATH)."""
import importlib.util
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('config_tool', ROOT / 'tools/config_tool.py')
tool = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tool)

CPP_TEST = r'''
#include <cassert>
#include <cstring>
#include "led_brightness.h"
#include "utils.h"

int main() {
    // 1. Channel scaling: Bright / Medium / Dim / Off
    assert(led_brightness_scale_channel(0, LED_BRIGHTNESS_BRIGHT) == 0);
    assert(led_brightness_scale_channel(255, LED_BRIGHTNESS_BRIGHT) == 255);
    assert(led_brightness_scale_channel(1, LED_BRIGHTNESS_BRIGHT) == 1);

    assert(led_brightness_scale_channel(0, LED_BRIGHTNESS_MEDIUM) == 0);
    assert(led_brightness_scale_channel(255, LED_BRIGHTNESS_MEDIUM) == 102);
    assert(led_brightness_scale_channel(1, LED_BRIGHTNESS_MEDIUM) == 1); // non-zero floor

    assert(led_brightness_scale_channel(0, LED_BRIGHTNESS_DIM) == 0);
    assert(led_brightness_scale_channel(255, LED_BRIGHTNESS_DIM) == 30);
    assert(led_brightness_scale_channel(1, LED_BRIGHTNESS_DIM) == 1); // non-zero floor

    assert(led_brightness_scale_channel(0, LED_BRIGHTNESS_OFF) == 0);
    assert(led_brightness_scale_channel(255, LED_BRIGHTNESS_OFF) == 0);
    assert(led_brightness_scale_channel(1, LED_BRIGHTNESS_OFF) == 0);

    // 2. Initial connect with force_apply=true in DIM mode
    led_brightness_reset();
    SetStateData init{};
    init.AllowLedColor = 1;
    init.LedRed = 0xff;
    init.LedGreen = 0xd7;
    init.LedBlue = 0x00;
    init.AllowLightBrightnessChange = 1;
    init.LightBrightness = LightBrightness::Bright;
    led_brightness_filter(init, LED_BRIGHTNESS_DIM, /*force_apply=*/true);
    assert(init.LightBrightness == LightBrightness::Dim);
    assert(init.LedRed == 30);
    assert(init.LedGreen == led_brightness_scale_channel(0xd7, LED_BRIGHTNESS_DIM));
    assert(init.LedBlue == 0);

    // 3. Host sends RGB + Player 1 LED in MEDIUM mode
    SetStateData host{};
    host.AllowLedColor = 1;
    host.LedRed = 0;
    host.LedGreen = 128;
    host.LedBlue = 255;
    host.AllowPlayerIndicators = 1;
    host.PlayerLight3 = 1;
    host.PlayerLightFade = 1;
    led_brightness_filter(host, LED_BRIGHTNESS_MEDIUM);
    assert(host.AllowLightBrightnessChange == 1);
    assert(host.LightBrightness == LightBrightness::Mid);
    assert(host.LedRed == 0);
    assert(host.LedGreen == led_brightness_scale_channel(128, LED_BRIGHTNESS_MEDIUM));
    assert(host.LedBlue == 102);
    assert(host.PlayerLight3 == 1);

    // 4. Regular rumble-only packet should NOT inject AllowLightBrightnessChange
    SetStateData rumble{};
    rumble.EnableRumbleEmulation = 1;
    rumble.RumbleEmulationLeft = 200;
    led_brightness_filter(rumble, LED_BRIGHTNESS_DIM);
    assert(rumble.AllowLightBrightnessChange == 0);
    assert(rumble.AllowPlayerIndicators == 0);
    assert(rumble.AllowLedColor == 0);

    // 5. Host sends ResetLights=1 in OFF mode -> clears Player LEDs and sets Dim
    SetStateData reset_pkt{};
    reset_pkt.ResetLights = 1;
    led_brightness_filter(reset_pkt, LED_BRIGHTNESS_OFF);
    assert(reset_pkt.AllowLightBrightnessChange == 1);
    assert(reset_pkt.LightBrightness == LightBrightness::Dim);
    assert(reset_pkt.AllowPlayerIndicators == 1);
    assert(reset_pkt.PlayerLight1 == 0 && reset_pkt.PlayerLight2 == 0 &&
           reset_pkt.PlayerLight3 == 0 && reset_pkt.PlayerLight4 == 0 &&
           reset_pkt.PlayerLight5 == 0);

    // 6. Live config switch: OFF -> turns off cached RGB and clears player LEDs
    SetStateData upd_off{};
    led_brightness_build_update(upd_off, LED_BRIGHTNESS_OFF);
    assert(upd_off.AllowLightBrightnessChange == 1);
    assert(upd_off.LightBrightness == LightBrightness::Dim);
    assert(upd_off.AllowLedColor == 1);
    assert(upd_off.LedRed == 0 && upd_off.LedGreen == 0 && upd_off.LedBlue == 0);
    assert(upd_off.AllowPlayerIndicators == 1);
    assert(upd_off.PlayerLight3 == 0);

    // 7. Live config switch: back to BRIGHT -> restores exact original unscaled RGB & player LEDs
    SetStateData upd_bright{};
    led_brightness_build_update(upd_bright, LED_BRIGHTNESS_BRIGHT);
    assert(upd_bright.AllowLightBrightnessChange == 1);
    assert(upd_bright.LightBrightness == LightBrightness::Bright);
    assert(upd_bright.AllowLedColor == 1);
    assert(upd_bright.LedRed == 0 && upd_bright.LedGreen == 128 && upd_bright.LedBlue == 255);
    assert(upd_bright.AllowPlayerIndicators == 1);
    assert(upd_bright.PlayerLight3 == 1);
    assert(upd_bright.PlayerLightFade == 1);

    // 8. Disconnect resets cache so build_update does not emit stale RGB/Player LEDs
    led_brightness_reset();
    SetStateData upd_after_disc{};
    led_brightness_build_update(upd_after_disc, LED_BRIGHTNESS_MEDIUM);
    assert(upd_after_disc.AllowLightBrightnessChange == 1);
    assert(upd_after_disc.LightBrightness == LightBrightness::Mid);
    assert(upd_after_disc.AllowLedColor == 0);
    assert(upd_after_disc.AllowPlayerIndicators == 0);

    return 0;
}
'''


class LedBrightnessTests(unittest.TestCase):
    def test_config_tool_field(self):
        field = next((f for f in tool.FIELDS if f[0] == 'led_brightness'), None)
        self.assertIsNotNone(field)
        _name, kind, validator, _helptext = field
        self.assertEqual(kind, 'u8')
        for v in (0, 1, 2, 3):
            self.assertTrue(validator(v))
        for v in (-1, 4, 255):
            self.assertFalse(validator(v))

        # Round-trip pack/unpack with led_brightness set
        cfg = {name: 0 for name in tool.FIELD_NAMES}
        cfg['haptics_gain'] = 1.0
        cfg['audio_buffer_length'] = 48
        cfg['led_brightness'] = 2
        packed = tool.pack_config(cfg)
        self.assertEqual(len(packed), 32)
        self.assertEqual(packed[31], 2)
        unpacked = tool.unpack_config(packed)
        self.assertEqual(unpacked['led_brightness'], 2)

    def test_configuration_write_preserves_touchpad_and_legacy_brightness(self):
        for version, tail, command in (
            (5, bytes([3, 0, 0, 0, 0, 0, 0]), tool.FUNC_UPDATE),
            (5, bytes([2, 13, 12, 1, 1, 4, 0]), tool.FUNC_UPDATE),
            (6, bytes([2, 13, 12, 1, 1, 4, 2]), tool.FUNC_UPDATE_V6),
        ):
            with self.subTest(version=version, tail=tail):
                defaults = dict.fromkeys(tool.FIELD_NAMES, 0)
                defaults.update(config_version=version, haptics_gain=1.0, audio_buffer_length=48)
                body = bytearray(tool.pack_config(defaults))
                body[25:] = tail
                device = Mock()
                response = (bytes([tool.REPORT_GET_CONFIG]) + body).ljust(tool.FEATURE_REPORT_LEN, b'\x00')
                device.get_feature_report.return_value = response
                cfg = tool.read_config(device)
                cfg['inactive_time'] = 25
                if version == 6:
                    cfg['led_brightness'] = 3
                with patch.object(tool, 'send_feature_report') as send:
                    tool.write_config(device, cfg, save=False)
                _, report, _ = send.call_args.args
                self.assertEqual(report[0], command)
                self.assertEqual(report[9], 25)
                self.assertEqual(report[26:32], tail[:6])
                self.assertEqual(report[32], 3 if version == 6 else 0)

    def test_firmware_logic(self):
        with tempfile.TemporaryDirectory() as directory:
            tmp = Path(directory)
            for name in ('led_brightness.h', 'led_brightness.cpp', 'utils.h'):
                shutil.copyfile(ROOT / 'src' / name, tmp / name)
            (tmp / 'pico' / 'platform').mkdir(parents=True)
            (tmp / 'pico' / 'platform' / 'sections.h').write_text(
                '#pragma once\n#define __not_in_flash(x)\n'
            )
            (tmp / 'hci_cmd.h').write_text(
                '#pragma once\n'
                '#define HCI_OPCODE_HCI_INQUIRY 1\n'
                '#define HCI_OPCODE_HCI_INQUIRY_CANCEL 2\n'
                '#define HCI_OPCODE_HCI_CREATE_CONNECTION 3\n'
                '#define HCI_OPCODE_HCI_ACCEPT_CONNECTION_REQUEST 4\n'
                '#define HCI_OPCODE_HCI_LINK_KEY_REQUEST_REPLY 5\n'
                '#define HCI_OPCODE_HCI_LINK_KEY_REQUEST_NEGATIVE_REPLY 6\n'
                '#define HCI_OPCODE_HCI_REJECT_CONNECTION_REQUEST 7\n'
                '#define HCI_OPCODE_HCI_AUTHENTICATION_REQUESTED 8\n'
                '#define HCI_OPCODE_HCI_SET_CONNECTION_ENCRYPTION 9\n'
                '#define HCI_OPCODE_HCI_READ_REMOTE_SUPPORTED_FEATURES_COMMAND 10\n'
                '#define HCI_OPCODE_HCI_READ_REMOTE_EXTENDED_FEATURES_COMMAND 11\n'
                '#define HCI_OPCODE_HCI_SWITCH_ROLE_COMMAND 12\n'
                '#define HCI_OPCODE_HCI_IO_CAPABILITY_REQUEST_REPLY 13\n'
                '#define HCI_OPCODE_HCI_USER_CONFIRMATION_REQUEST_REPLY 14\n'
                '#define HCI_OPCODE_HCI_DISCONNECT 15\n'
                '#define HCI_OPCODE_HCI_SET_EVENT_MASK 16\n'
                '#define HCI_OPCODE_HCI_RESET 17\n'
                '#define HCI_OPCODE_HCI_WRITE_LOCAL_NAME 18\n'
                '#define HCI_OPCODE_HCI_READ_LOCAL_NAME 19\n'
                '#define HCI_OPCODE_HCI_WRITE_PAGE_TIMEOUT 20\n'
                '#define HCI_OPCODE_HCI_WRITE_SCAN_ENABLE 21\n'
                '#define HCI_OPCODE_HCI_WRITE_CLASS_OF_DEVICE 22\n'
                '#define HCI_OPCODE_HCI_WRITE_INQUIRY_MODE 23\n'
                '#define HCI_OPCODE_HCI_WRITE_EXTENDED_INQUIRY_RESPONSE 24\n'
                '#define HCI_OPCODE_HCI_WRITE_PAGE_SCAN_TYPE 25\n'
                '#define HCI_OPCODE_HCI_WRITE_SIMPLE_PAIRING_MODE 26\n'
                '#define HCI_OPCODE_HCI_SET_EVENT_MASK_2 27\n'
                '#define HCI_OPCODE_HCI_WRITE_LE_HOST_SUPPORTED 28\n'
                '#define HCI_OPCODE_HCI_WRITE_SECURE_CONNECTIONS_HOST_SUPPORT 29\n'
                '#define HCI_OPCODE_HCI_WRITE_DEFAULT_LINK_POLICY_SETTING 30\n'
                '#define HCI_OPCODE_HCI_READ_LOCAL_VERSION_INFORMATION 31\n'
                '#define HCI_OPCODE_HCI_READ_LOCAL_SUPPORTED_COMMANDS 32\n'
                '#define HCI_OPCODE_HCI_READ_LOCAL_SUPPORTED_FEATURES 33\n'
                '#define HCI_OPCODE_HCI_READ_BUFFER_SIZE 34\n'
                '#define HCI_OPCODE_HCI_READ_BD_ADDR 35\n'
                '#define HCI_OPCODE_HCI_READ_ENCRYPTION_KEY_SIZE 36\n'
                '#define HCI_OPCODE_HCI_READ_RSSI 37\n'
            )
            (tmp / 'test.cpp').write_text(CPP_TEST)
            exe = tmp / 'test.exe'
            subprocess.run(
                ['g++', '-std=c++20', '-Wall', '-Wextra', '-I', str(tmp),
                 str(tmp / 'led_brightness.cpp'), str(tmp / 'test.cpp'),
                 '-o', str(exe)],
                check=True,
            )
            subprocess.run([str(exe)], check=True)


if __name__ == '__main__':
    unittest.main()
