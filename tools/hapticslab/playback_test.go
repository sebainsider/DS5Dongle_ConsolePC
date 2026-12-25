package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestHandPCM(t *testing.T) {
	const full operation = "feel/all"
	x := full.pcm()
	if len(x) != 26*rate*4 || full.seconds() != 26 {
		t.Fatal("full playback duration")
	}
	for _, v := range x[:2*rate*4] {
		if v != 0 {
			t.Fatal("missing grip delay")
		}
	}
	wantHz := []int{80, 80, 80, 45, 160, 70}
	wantPeaks := [][3]int{{200, 500, 1000}, {2000, 4000, 6000}, {10000, 16000, 24000}, {6000, 6000, 6000}, {6000, 6000, 6000}, {16000, 16000, 16000}}
	for i, p := range patterns {
		single := operation("feel/" + p.ID).pcm()
		start := (2 + 4*i) * 4 * rate
		if len(single) != 6*rate*4 || !slices.Equal(single[2*rate*4:], x[start:start+4*rate*4]) {
			t.Fatalf("single playback changed %s", p.ID)
		}
		var peaks, up [3]int
		for j := 0; j < len(single); j += 4 {
			if single[j] != 0 || single[j+1] != 0 {
				t.Fatal("front outputs must stay silent")
			}
			left, right := single[j+2], single[j+3]
			offset := j/4 - 2*rate - rate/10
			k := offset / (rate * 12 / 10)
			pos := offset % (rate * 12 / 10)
			n := rate * 7 / 10
			if i == 5 {
				n = rate * 4 / 10
			}
			if offset < 0 || k >= 3 || pos >= n-1 || pos == 0 {
				if left != 0 || right != 0 {
					t.Fatal("expected silent gap", p.ID, j)
				}
				continue
			}
			if i == 5 && k == 0 {
				if right != 0 {
					t.Fatal("right leaked")
				}
			} else if i == 5 && k == 1 {
				if left != 0 {
					t.Fatal("left leaked")
				}
			} else if left != right {
				t.Fatal("mismatched channels")
			}
			channel := j + 2
			if i == 5 && k == 1 {
				channel++
			}
			val := single[channel]
			if val > 0 && single[channel-4] <= 0 {
				up[k]++
			}
			peaks[k] = max(peaks[k], int(math.Abs(float64(val))))
			if i == 5 && pos >= rate*3/10 && math.Abs(float64(val)) > 450 {
				t.Fatal("hit did not decay")
			}
		}
		for k, v := range peaks {
			limit := wantPeaks[i][k]
			if v > limit || v < 95*limit/100 {
				t.Fatal("peak", p.ID, k, v, limit)
			}
			duration := .7
			if i == 5 {
				duration = .4
			}
			if math.Abs(float64(up[k])-float64(wantHz[i])*duration) > 1 {
				t.Fatal("frequency", p.ID, k, up[k])
			}
		}
	}
	if operation("feel/missing").seconds() != 0 || scanOp.seconds() != 0 || !slices.Equal(measureOp.pcm(), stimulus()) {
		t.Fatal("operation selection")
	}
	var out bytes.Buffer
	if serveDevice(strings.NewReader(`"feel/missing"`), &out, nil) == nil {
		t.Fatal("worker accepted malformed request")
	}
}

func TestIndependentRatings(t *testing.T) {
	dir := t.TempDir()
	a, e := restoreApp(fakeChild("stable"), dir)
	if e != nil {
		t.Fatal(e)
	}
	if a.action("feel/stable/all") == nil {
		t.Fatal("play without scan")
	}
	stepThrough(t, a, "scan", "feel/stable/strong", "rate/stable/strong/5")
	if len(a.snapshot(false).Results) != 0 || a.action("stable") == nil {
		t.Fatal("subjective result substituted for objective USB")
	}
	for _, op := range []string{"feel/usb/soft", "feel/stable/missing", "rate/stable/soft/0", "rate/stable/strong/6", "rate/usb/strong/2", "rate/stable/strong/-1"} {
		if a.action(op) == nil {
			t.Fatal("accepted", op)
		}
	}
	stepThrough(t, a, "feel/stable/all", "rate/stable/soft/0")
	old := a.snapshot(false).Hand
	a.drive = fakeChild("crash-capture")
	if e := a.action("feel/stable/strong"); e != nil {
		t.Fatal(e)
	}
	waitError(t, a)
	if !reflect.DeepEqual(old, a.snapshot(false).Hand) {
		t.Fatal("worker failure changed ratings")
	}
	a, e = restoreApp(fakeChild("usb"), dir)
	if e != nil || !reflect.DeepEqual(old, a.snapshot(false).Hand) {
		t.Fatal("hand restore", e)
	}
	stepThrough(t, a, "scan", "usb")
	path := filepath.Join(dir, sessionName)
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	stepThrough(t, a, "feel/usb/all", "rate/usb/strong/4", "rate/usb/soft/1", "rate/usb/soft/clear")
	after, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("objective file changed")
	}
	s := a.snapshot(true)
	if *s.Hand.Runs["stable"].Scores[2] != 5 || *s.Hand.Runs["stable"].Scores[0] != 0 || s.Hand.Runs["usb"].Scores[0] != nil {
		t.Fatal("incorrect ratings")
	}
	var b bytes.Buffer
	if err := s.Hand.export(&b); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&b).ReadAll()
	if err != nil || len(rows) != 13 || rows[1][7] != "" || rows[3][7] != "4" || rows[7][7] != "0" || rows[9][7] != "5" {
		t.Fatal("CSV", err, rows)
	}
	stepThrough(t, a, "reset")
	a, e = restoreApp(fakeChild("usb"), dir)
	if e != nil || len(a.state.Results) != 0 || !reflect.DeepEqual(a.state.Hand, s.Hand) {
		t.Fatal("desk reset crossed modes")
	}
	stepThrough(t, a, "scan", "usb", "reset-hand")
	a, e = restoreApp(fakeChild("usb"), dir)
	if e != nil || len(a.state.Results) != 1 || len(a.state.Hand.Runs) != 0 {
		t.Fatal("hand reset crossed modes")
	}
}

func TestHandStopAndSettings(t *testing.T) {
	a := newApp(mockDriver())
	stepThrough(t, a, "scan", "feel/usb/soft", "scan", "feel/stable/all", "rate/stable/high/3")
	prev := a.snapshot(false).Hand
	bad := *a.state.Found
	bad.Gain = 1.5
	if prev.accepts("stable", bad) == nil {
		t.Fatal("gain must be one")
	}
	bad.Gain = 1
	bad.Buffer = 48
	if prev.accepts("stable", bad) == nil {
		t.Fatal("mixed settings")
	}
	a.drive = func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		<-ctx.Done()
		return device{}, nil, ctx.Err()
	}
	if a.action("feel/stable/strong") != nil || a.action("usb") == nil || a.action("reset-hand") == nil || a.action("stop") != nil {
		t.Fatal("did not respect busy state")
	}
	waitError(t, a)
	if !reflect.DeepEqual(prev, a.snapshot(false).Hand) {
		t.Fatal("cancel lost scores")
	}
}

func TestHandSaveError(t *testing.T) {
	a := newApp(mockDriver())
	a.dir = filepath.Join(t.TempDir(), "missing")
	stepThrough(t, a, "scan", "feel/usb/all", "rate/usb/hits/5")
	h := a.snapshot(false).Hand
	if !h.Unsaved || h.Warning == "" || h.export(io.Discard) != nil {
		t.Fatal("missing save warning or export")
	}
}

func TestHandWorkerOperation(t *testing.T) {
	// Exercise the exact parent/worker wire format, including the block ID.
	var b bytes.Buffer
	d := func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		if op != "feel/strong" {
			t.Fatal("wrong playback requested")
		}
		if e := check(device{Version: "USB"}); e != nil {
			t.Fatal(e)
		}
		update(3)
		return device{Version: "USB"}, nil, nil
	}
	if err := serveDevice(strings.NewReader("\"feel/strong\"\ntrue\n"), &b, d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"Seconds":3`) || strings.Contains(b.String(), "Samples") {
		t.Fatal("hand protocol", b.String())
	}
}
