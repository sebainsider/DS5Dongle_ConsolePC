package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Synthetic 3 MHz clock with wrap, variable host delivery time, duplicate
// HID reports and a 120 ms playback offset. The optional phase jump equals
// one skipped 512-frame block. No actual device is used in these tests.
func simulatedContinuity(hz int, dip, skip bool, holes int) []sample {
	var raw []sample
	for i := 0; i < hz*continuitySeconds; i++ {
		t := float64(i) / float64(hz)
		p := sample{T: t + .0009*math.Sin(t*24), Tick: uint32(0xfffc0000 + uint64(math.Round(t*3e6))), XYZ: [3]int16{int16(i%7) - 3, 25, 8180}}
		x := t - .12
		if x >= carrierStart && x < carrierEnd {
			amp, phase := 300., x
			missing := false
			for j, on := range onsets {
				dt := x - on
				if j < holes && math.Abs(dt) < .012 {
					missing = true
				}
				if skip && dt > .016 {
					phase += 512. / rate
				}
				if dip && dt >= .012 && dt < .048 {
					amp *= .25
				}
			}
			if missing {
				continue
			}
			angle := 2 * math.Pi * carrierHz * phase
			p.XYZ[0] += int16(math.Round(amp * math.Sin(angle)))
			p.XYZ[1] += int16(math.Round(.4 * amp * math.Cos(angle)))
			p.XYZ[2] += int16(math.Round(.2 * amp * math.Cos(angle)))
		}
		raw = append(raw, p, p)
	}
	return raw
}

func TestContinuityRouting(t *testing.T) {
	pcm := continuityOp.pcm()
	if len(pcm) != 40*rate*4 || continuityOp.seconds() != 40 {
		t.Fatal("duration")
	}
	seen := map[int]bool{}
	for i, on := range onsets {
		frame := int(math.Round(on * rate))
		if seen[frame%1024] || (i > 0 && on-onsets[i-1]-controlLead < 2+beepMS*.001+.6) {
			t.Fatal("speaker gate or block phase", i)
		}
		seen[frame%1024] = true
	}
	starts := 0
	var loud int16
	for i := 0; i < len(pcm)/4; i++ {
		left, right, h, r := pcm[i*4], pcm[i*4+1], pcm[i*4+2], pcm[i*4+3]
		if left != right || r != 0 || math.Abs(float64(left)) > beepPeak || math.Abs(float64(h)) > carrierPeak {
			t.Fatal("level or channel", i)
		}
		if (i < 2*rate || i >= 39*rate) && h != 0 {
			t.Fatal("idle")
		}
		if i >= 3*rate && i < 38*rate {
			expected := int16(math.Round(carrierPeak * math.Sin(2*math.Pi*carrierHz*float64(i-2*rate)/rate)))
			if h != expected {
				t.Fatal("broken carrier", i)
			}
		}
		if starts < len(onsets) {
			j := i - int(math.Round(onsets[starts]*rate))
			if j >= 0 && j < rate*beepMS/1000 {
				loud = max(loud, left)
				if j == rate*beepMS/1000-1 {
					if loud != beepPeak {
						t.Fatal("missing beep", starts)
					}
					starts++
					loud = 0
				}
				continue
			}
		}
		if left != 0 {
			t.Fatal("unexpected front audio", i)
		}
	}
	if starts != 8 {
		t.Fatal(starts)
	}
}

func TestContinuitySignal(t *testing.T) {
	for _, hz := range []int{250, 500, 750, 1000} {
		a := simulatedContinuity(hz, false, false, 0)
		r, err := analyseContinuity(device{}, a)
		if err != nil || r.Valid != 8 || r.Drop > 2 || r.ControlDrop > 2 || r.Phase > 1 || r.Repeated != hz*40 || len(r.Samples) != r.Repeated || math.Abs(r.StartEdge-2.12) > .012 || math.Abs(r.EndEdge-39.12) > .012 {
			t.Fatalf("steady %d Hz: %v, valid=%d drop=%.2f phase=%.2f edges=%.3f %.3f", hz, err, r.Valid, r.Drop, r.Phase, r.StartEdge, r.EndEdge)
		}
		r, err = analyseContinuity(device{}, simulatedContinuity(hz, true, false, 0))
		if err != nil || r.Drop < 65 || r.Excess < 63 || r.ControlDrop > 2 || r.Phase > 1 {
			t.Fatal("dip", hz, err, r.Drop, r.Excess)
		}
		r, err = analyseContinuity(device{}, simulatedContinuity(hz, false, true, 0))
		if err != nil || math.Abs(r.Phase-91.2) > 1 || r.ControlPhase > 1 {
			t.Fatal("phase", err, r.Phase, r.ControlPhase)
		}
	}
}
func TestContinuityBadData(t *testing.T) {
	r, err := analyseContinuity(device{}, simulatedContinuity(250, false, false, 2))
	if err != nil || r.Valid != 6 || r.Events[0].Valid || !strings.Contains(r.Events[0].Reason, "Hueco") || r.Drop > 2 {
		t.Fatal(err, r.Valid, r.Events[0])
	}
	if _, err := analyseContinuity(device{}, simulatedContinuity(250, false, false, 3)); err == nil {
		t.Fatal("too few valid pairs")
	}
	for _, s := range []string{"silence", "motion", "clock", "lost", "time", "weak", "truncated"} {
		a := simulatedContinuity(500, false, false, 0)
		switch s {
		case "truncated":
			a = a[:len(a)/2]
		case "clock":
			a[1000].Tick = 0
		case "time":
			a[200].T = math.NaN()
		case "lost":
			a = append(a[:8000], a[8500:]...)
		case "motion":
			for i := range a {
				if a[i].T > 2 {
					a[i].XYZ[2] += 1500
				}
			}
		case "silence":
			for i := range a {
				a[i].XYZ = [3]int16{}
			}
		case "weak":
			for i := range a {
				a[i].XYZ = [3]int16{int16(i % 3), 0, 8000}
			}
		}
		if _, err := analyseContinuity(device{}, a); err == nil {
			t.Error("accepted", s)
		}
	}
}

func continuityDevice(k string) device {
	return device{Model: "DualSense", Version: continuityVersions[k], Audio: "Speakers (DualSense Wireless Controller)", Endpoint: "private-ID", Gain: 1, Buffer: 48, Poll: 3, Packet: 0, Speaker: 0, SpeakerGain: 2}
}

func TestContinuityDeviceGuard(t *testing.T) {
	s := newContinuity()
	s.Runs["base"] = continuityRun{Device: continuityDevice("base")}
	if s.accepts("h2", continuityDevice("h2")) != nil {
		t.Fatal("valid pair")
	}
	for _, alter := range []func(*device){
		func(d *device) { d.Version = "USB" }, func(d *device) { d.Version = "71546bd-h1" }, func(d *device) { d.Model = "DualSense Edge" },
		func(d *device) { d.Gain = 1.25 }, func(d *device) { d.Speaker = 3 }, func(d *device) { d.Speaker = 2 }, func(d *device) { d.Speaker = 1 },
		func(d *device) { d.Mic = 1 }, func(d *device) { d.LockVolume = 1 }, func(d *device) { d.SpeakerGain = 3 }, func(d *device) { d.Poll = 1 },
		func(d *device) { d.Packet = 1 }, func(d *device) { d.Buffer = 32 },
	} {
		d := continuityDevice("h2")
		alter(&d)
		if s.copy(false, &d).Blocked == "" || s.accepts("h2", d) == nil {
			t.Errorf("allowed mismatch %+v", d)
		}
	}
}

func continuityMock(d device) driver {
	return func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		if err := check(d); err != nil {
			return d, nil, err
		}
		if op == scanOp {
			return d, nil, nil
		}
		if op != continuityOp || ctx.Value(audioChoiceKey{}) != d.Endpoint {
			panic("incorrect worker setup")
		}
		update(20)
		return d, simulatedContinuity(250, true, false, 1), nil
	}
}

func TestContinuityLifecycle(t *testing.T) {
	dir := t.TempDir()
	a, err := restoreApp(continuityMock(continuityDevice("h2")), dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.action("continuity/h2") == nil {
		t.Fatal("no scan")
	}
	stepThrough(t, a, "scan")
	if a.action("continuity/base") == nil || a.action("continuity/bad") == nil || a.action("h1") == nil || a.action("feel/h1/all") == nil {
		t.Fatal("ignored version")
	}
	stepThrough(t, a, "continuity/h2")
	download := func(a *app, want int) {
		w := httptest.NewRecorder()
		a.handler("localhost", "/").ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/continuidad.zip", nil))
		if want == 0 {
			if w.Code != 409 {
				t.Fatal(w.Code)
			}
			return
		}
		b := w.Body.Bytes()
		z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if e != nil || len(z.File) != want+2 {
			t.Fatal(e)
		}
		raw, e := z.Open("continuidad.json")
		if e != nil {
			t.Fatal(e)
		}
		var payload savedContinuity
		if json.NewDecoder(raw).Decode(&payload) != nil || payload.Protocol != continuityProtocol || len(payload.Runs) != want || len(payload.Runs["h2"].Samples) == 0 || payload.Runs["h2"].Device.Endpoint != "" {
			t.Fatal("bad json")
		}
		raw.Close()
		c, e := z.Open("comparacion.csv")
		if e != nil {
			t.Fatal(e)
		}
		rows, e := csv.NewReader(c).ReadAll()
		if e != nil || len(rows) != 1+want*8 || rows[1][5] != "" || rows[2][5] == "" {
			t.Fatal("bad csv")
		}
		c.Close()
	}
	download(a, 1)
	if r := a.snapshot(false).Continuity.Runs["h2"]; len(r.Samples) != 0 || r.Valid != 7 {
		t.Fatal("state")
	}
	a, err = restoreApp(continuityMock(continuityDevice("base")), dir)
	if err != nil || a.snapshot(false).Found != nil || len(a.snapshot(false).Continuity.Runs) != 1 {
		t.Fatal("restore", err)
	}
	stepThrough(t, a, "scan", "continuity/base", "reset", "reset-sweep", "reset-hand")
	download(a, 2)
	if a.state.Continuity.Unsaved {
		t.Fatal("not saved")
	}
	stepThrough(t, a, "scan")
	a.drive = continuityMock(continuityDevice("h2"))
	if err := a.action("continuity/base"); err != nil {
		t.Fatal(err)
	}
	waitError(t, a)
	download(a, 2)
	stepThrough(t, a, "reset-continuity")
	download(a, 0)
	if _, err := os.Stat(filepath.Join(dir, continuityFile)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestContinuityIsolated(t *testing.T) {
	dir := t.TempDir()
	a, err := restoreApp(fakeChild("h2"), dir)
	if err != nil {
		t.Fatal(err)
	}
	stepThrough(t, a, "scan", "continuity/h2")
	path := filepath.Join(dir, continuityFile)
	prev, err := os.ReadFile(path)
	if err != nil || len(a.snapshot(true).Continuity.Runs["h2"].Samples) == 0 {
		t.Fatal("not persisted", err)
	}
	a.drive = fakeChild("crash-scan")
	if e := a.action("scan"); e != nil {
		t.Fatal(e)
	}
	waitError(t, a)
	a.drive = fakeChild("base")
	stepThrough(t, a, "scan")
	if a.action("continuity/base") != nil || a.action("stop") != nil {
		t.Fatal("cancel")
	}
	waitError(t, a)
	now, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(prev, now) || len(a.snapshot(false).Continuity.Runs) != 1 {
		t.Fatal("data lost on cancellation")
	}
}

func TestContinuitySaveFailure(t *testing.T) {
	dir := t.TempDir()
	s := newContinuity()
	if err := s.complete(filepath.Join(dir, "missing"), "base", continuityRun{}); err == nil || !s.Unsaved || len(s.Runs) != 1 {
		t.Fatal("unsaved data discarded")
	}
	if err := os.WriteFile(filepath.Join(dir, continuityFile), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	recovered := loadContinuity(dir)
	if len(recovered.Runs) != 0 || recovered.Note == "" {
		t.Fatal("silent corrupt session")
	}
}
