package main

import (
	"errors"
	"testing"
)

// Byte layout from a packed Config_body (v5) with the HID ID prepended.
func configReport() []byte {
	b := [64]byte{
		0xf7, 5, 0, 0, 0xa0, 0x3f, 0, 0, 6, 0, 0, 3,
		48, 0, 0, 0, 3, 1, 0, 0, 2, 0, 0, 1,
	}
	return b[:]
}

func TestIdentifyFirmwares(t *testing.T) {
	for _, v := range []string{"71546bd", "71546bd-h1", "64564a4", "64564a4-h2"} {
		t.Run(v, func(t *testing.T) {
			version := [64]byte{0xf8}
			copy(version[1:], v)
			reports := map[byte][]byte{0xf8: version[:], 0xf7: configReport()}
			d, err := identifyDevice(func(id byte) []byte { return reports[id] }, nil)
			want := device{Version: v, Gain: 1.25, SpeakerGain: 6, Poll: 3, Buffer: 48,
				Mic: 3, Speaker: 1, LockVolume: 2, Packet: 1}
			if err != nil || d != want {
				t.Fatalf("got %+v, %v, want %+v", d, err, want)
			}
		})
	}
}

func TestBridgeNeverFallsBackToCable(t *testing.T) {
	for _, tc := range []struct {
		name            string
		version, config []byte
	}{
		{"unknown", []byte("\xf8dev"), configReport()},
		{"unknown without config", []byte("\xf8dev"), nil},
		{"suffix", []byte("\xf864564a4-h2-test"), configReport()},
		{"embedded zero", []byte("\xf864564a4\x00-h2"), configReport()},
		{"missing version", nil, configReport()},
		{"empty version", []byte{0xf8, 0}, configReport()},
		{"missing config", []byte("\xf864564a4"), nil},
		{"short config", []byte("\xf864564a4-h2"), configReport()[:23]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reports := map[byte][]byte{0xf8: tc.version, 0xf7: tc.config}
			d, err := identifyDevice(func(id byte) []byte { return reports[id] }, func() error {
				t.Fatal("cable probe on a bridge")
				return nil
			})
			if err == nil || d.Version != "" {
				t.Fatalf("accepted %+v", d)
			}
		})
	}
}

func TestCableNeedsLiveUSBConfirmation(t *testing.T) {
	noReports := func(byte) []byte { return nil }
	d, err := identifyDevice(noReports, func() error { return nil })
	if err != nil || d.Version != "USB" {
		t.Fatalf("wired pad: %+v, %v", d, err)
	}
	failed := errors.New("missing USB data bit")
	d, err = identifyDevice(noReports, func() error { return failed })
	if err != failed || d.Version != "" {
		t.Fatalf("unconfirmed cable: %+v, %v", d, err)
	}
}

func TestInvalidBridgeConfig(t *testing.T) {
	for i, val := range map[int]byte{0: 0xf8, 1: 4, 8: 8, 11: 4, 12: 15, 16: 4, 17: 4, 20: 3, 23: 2} {
		b := configReport()
		b[i] = val
		if _, err := parseSettings("64564a4-h2", b); err == nil {
			t.Errorf("accepted invalid byte %d = %d", i, val)
		}
	}
}
