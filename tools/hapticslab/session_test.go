package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func stepThrough(t *testing.T, a *app, ops ...string) {
	t.Helper()
	for _, op := range ops {
		if e := a.action(op); e != nil {
			t.Fatal(e)
		}
		wait(t, a)
	}
}

func TestRestoreAndReconnect(t *testing.T) {
	dir := t.TempDir()
	d := mockDriver()
	a, err := restoreApp(d, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range slots {
		stepThrough(t, a, "scan", slot)
		if a.snapshot(false).Unsaved {
			t.Fatal("write failed")
		}
		before := a.snapshot(true)
		a, err = restoreApp(d, dir)
		if err != nil {
			t.Fatal(err)
		}
		after := a.snapshot(true)
		if after.Found != nil || after.Last != "restore" || after.Busy != "" || !reflect.DeepEqual(before.Results, after.Results) {
			t.Fatal("incomplete restore", slot, after.Last, after.Error)
		}
	}
	var z bytes.Buffer
	if e := export(&z, a.snapshot(true)); e != nil || z.Len() == 0 {
		t.Fatal("bad export", e)
	}
	stepThrough(t, a, "reset")
	b, e := restoreApp(d, dir)
	if e != nil || len(b.snapshot(true).Results) > 0 {
		t.Fatal("reset failed")
	}
}

func TestSaveFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, sessionName)
	a, e := restoreApp(mockDriver(), dir)
	if e != nil {
		t.Fatal(e)
	}
	stepThrough(t, a, "scan", "usb")
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	fail := errors.New("interrupted")
	e = writeLocal(path, func(w io.Writer) error { w.Write([]byte("partial")); return fail })
	after, e2 := os.ReadFile(path)
	if e != fail || e2 != nil || !bytes.Equal(before, after) {
		t.Fatal("partial write destroyed saved version")
	}
	a.dir = filepath.Join(dir, "missing")
	if err := a.action("usb"); err != nil {
		t.Fatal(err)
	}
	waitError(t, a)
	if s := a.snapshot(true); !s.Unsaved || len(s.Results["usb"].Samples) == 0 {
		t.Fatal("silent save failure")
	}
	if a.action("reset") != nil {
		t.Fatal("reset with missing path")
	}
	if e = os.WriteFile(path, []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	fresh, e := restoreApp(mockDriver(), dir)
	backups, _ := filepath.Glob(filepath.Join(dir, "sesion-invalida-*.json"))
	if e != nil || fresh.state.Error == "" || len(backups) != 1 {
		t.Fatal("missing warning for corrupt session", e)
	}
}

func waitError(t *testing.T, a *app) {
	t.Helper()
	for i := 0; i < 1200; i++ {
		s := a.snapshot(false)
		if s.Busy == "" {
			if s.Error == "" {
				t.Fatal("expected disconnect error")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("device did not return")
}

// Reuse this test executable as a real subprocess, with deterministic HID and
// WASAPI substitutes. An abrupt exit bypasses Go defers, just like a killed worker.
func TestDeviceHelper(t *testing.T) {
	mode := os.Getenv("DS5_HELPER_TEST")
	if mode == "" {
		return
	}
	d := func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		if mode == "crash-scan" {
			os.Exit(29)
		}
		info := device{Model: "DualSense", Audio: "Simulación", Version: slotVersion(mode)}
		if mode == "crash-capture" {
			info.Version = "71546bd"
		}
		if mode != "usb" {
			info.Gain = 1
			info.Buffer = 32
			info.Poll = 1
			info.Packet = 1
		}
		if _, ok := continuityVersions[mode]; ok {
			info = continuityDevice(mode)
		}
		if e := check(info); e != nil {
			return info, nil, e
		}
		if op == scanOp {
			return info, nil, nil
		}
		update(3)
		if mode == "crash-capture" {
			os.Exit(30)
		}
		if op == continuityOp {
			if os.Getenv("DS5_UI_TEST") == "1" {
				update(19)
				time.Sleep(900 * time.Millisecond)
			}
			return info, simulatedContinuity(500, mode == "base", mode == "base", 1), nil
		}
		if hz := op.frequency(); hz != 0 {
			if os.Getenv("DS5_UI_TEST") == "1" {
				time.Sleep(220 * time.Millisecond)
			}
			if mode == "h1" {
				return info, syntheticTrain(750, .105+float64(hz)/5000, frequencyTones(hz)), nil
			}
			return info, syntheticTrain(250, .1, frequencyTones(hz)), nil
		}
		if op != measureOp {
			if os.Getenv("DS5_UI_TEST") == "1" {
				if len(op.pcm()) != rate*4*op.seconds() {
					os.Exit(31)
				}
				time.Sleep(900 * time.Millisecond)
			}
			return info, nil, nil
		}
		return info, synthetic(250, .1), nil
	}
	if e := serveDevice(os.Stdin, os.Stdout, d); e != nil {
		os.Exit(7)
	}
	os.Exit(0)
}
func fakeChild(mode string) driver {
	return func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDeviceHelper$")
		cmd.Env = append(os.Environ(), "DS5_HELPER_TEST="+mode)
		return runChild(ctx, cmd, op, check, update)
	}
}

func TestDeviceCrashSurvival(t *testing.T) {
	dir := t.TempDir()
	a, e := restoreApp(fakeChild("usb"), dir)
	if e != nil {
		t.Fatal(e)
	}
	stepThrough(t, a, "scan", "usb")
	original := a.snapshot(true).Results["usb"]
	if len(original.Samples) != 9000 {
		t.Fatal("missing samples")
	}
	a.drive = fakeChild("crash-scan")
	if e = a.action("scan"); e != nil {
		t.Fatal(e)
	}
	waitError(t, a)
	if !strings.Contains(a.snapshot(false).Error, "interrumpió") {
		t.Fatal("unexpected error")
	}
	a.drive = fakeChild("stable")
	stepThrough(t, a, "scan")
	a.drive = fakeChild("crash-capture")
	if e = a.action("stable"); e != nil {
		t.Fatal(e)
	}
	waitError(t, a)
	if s := a.snapshot(true); len(s.Results) != 1 || !reflect.DeepEqual(s.Results["usb"], original) {
		t.Fatal("lost USB")
	}
	a.drive = fakeChild("stable")
	stepThrough(t, a, "scan", "stable")
	b, e := restoreApp(fakeChild("h1"), dir)
	if e != nil {
		t.Fatal(e)
	}
	stepThrough(t, b, "scan", "h1")
	res := b.snapshot(true).Results
	if len(res) != 3 || !reflect.DeepEqual(original, res["usb"]) {
		t.Fatal("lost data after restart")
	}
}
func TestLocalLink(t *testing.T) {
	raw := "http://127.0.0.1:55555/" + strings.Repeat("a", 40) + "/"
	if !localLink(raw) || localLink(strings.Replace(raw, "127.0.0.1", "example.com", 1)) || localLink(raw+"?run=1") || localLink("file:///C:/test") {
		t.Fatal("invalid instance link validation")
	}
}
