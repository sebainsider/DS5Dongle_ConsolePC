package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func synthetic(hz int, level float64) []sample { return syntheticTrain(hz, level, tones) }
func syntheticTrain(hz int, level float64, tones [8]tone) []sample {
	var a []sample
	for i := 0; i < int(total*float64(hz)); i++ {
		t := float64(i) / float64(hz)
		tick := uint32(uint64(0xffff0000) + uint64(math.Round(t*3e6)))
		p := sample{T: t + .0004*math.Sin(13*t), Tick: tick, XYZ: [3]int16{int16(i%7 - 3), 10, 8180}}
		j := int(math.Floor((t - lead) / step))
		if j >= 0 && j < repeats*len(tones) && t-lead-float64(j)*step < drive {
			f := tones[j%len(tones)]
			mag := float64(f.Peak) * level
			if f.Peak == 200 && level < .09 {
				mag = 0
			}
			p.XYZ[0] += int16(math.Round(mag * math.Sin(2*math.Pi*float64(f.Hz)*t)))
		}
		a = append(a, p, p)
	}
	return a
}
func TestReference(t *testing.T) {
	for _, hz := range []int{250, 333, 500, 1000} {
		r, e := analyse(device{}, synthetic(hz, .1))
		if e != nil {
			t.Fatal(e)
		}
		if math.Abs(r.Hz-float64(hz)) > 1 || r.Repeated != len(r.Samples) {
			t.Fatalf("rate %v duplicate count %d", r.Hz, r.Repeated)
		}
		for i, v := range r.Values {
			want := float64(tones[i].Peak) * .1 / math.Sqrt2
			if v.Status != "ok" || math.Abs(v.Amplitude-want) > .6 {
				t.Fatalf("hz %d tone %d want %.2f got %+v", hz, i, want, v)
			}
		}
	}
}
func TestFailures(t *testing.T) {
	var a []sample
	for _, mode := range []string{"quiet", "lost", "moving", "incomplete", "clock", "irregular", "floor", "variation"} {
		t.Run(mode, func(t *testing.T) {
			a = synthetic(250, .08)
			for i := range a {
				p := &a[i]
				switch mode {
				case "quiet":
					p.XYZ = [3]int16{5, 1, 8000}
				case "lost":
					p.Tick = 0
				case "moving":
					if p.T > 10 {
						p.XYZ[1] += 1000
					}
				case "incomplete":
					if p.T > 11 {
						p.T += 60
					}
				case "clock":
					p.Tick = uint32(p.T * 900000)
				case "irregular":
					if p.T >= 7.99 && p.T < 8.09 {
						p.Tick = a[i-1].Tick
					}
				case "variation":
					if p.T > 7.7 && p.T < 8.64 {
						p.XYZ[0] *= 4
					}
				}
			}
			r, e := analyse(device{}, a)
			switch mode {
			case "floor":
				if e != nil || r.Values[2].Status != "ruido" {
					t.Fatalf("weak tone not flagged: %v", e)
				}
			case "irregular":
				if e != nil || r.Values[4].Status != "incompleto" {
					t.Fatalf("gap not flagged: %v", e)
				}
			case "variation":
				if e != nil || r.Values[4].Status != "variable" {
					t.Fatalf("variation not flagged: %v", e)
				}
			default:
				if e == nil {
					t.Error("accepted invalid run")
				}
			}
		})
	}
}
func TestStimulus(t *testing.T) {
	x := stimulus()
	if len(x) != 4*rate*total {
		t.Fatal("length")
	}
	for i := 0; i < len(x); i += 4 {
		if x[i] != 0 || x[i+1] != 0 || x[i+2] != 0 && x[i+3] != 0 {
			t.Fatal("crosstalk")
		}
		sec := float64(i/4) / rate
		j := int(math.Floor((sec - lead) / step))
		if j < 0 || j >= repeats*len(tones) || sec-lead-float64(j)*step >= drive+.001 {
			if x[i+2] != 0 || x[i+3] != 0 {
				t.Fatal("expected rest")
			}
			continue
		}
		f := tones[j%len(tones)]
		side := 2
		if f.Side == "R" {
			side = 3
		}
		if x[i+5-side] != 0 || math.Abs(float64(x[i+side])) > float64(f.Peak) {
			t.Fatal("side/peak")
		}
	}
	for i, f := range tones {
		a := int((lead+step*float64(i)+.25)*rate) * 4
		var energy float64
		for j := a; j < a+rate*2; j += 4 {
			energy += math.Pow(float64(x[j+2])+float64(x[j+3]), 2)
		}
		if math.Abs(math.Sqrt(energy/(rate/2))-float64(f.Peak)/math.Sqrt2) > .1 {
			t.Fatal("amplitude")
		}
	}
}
func TestProtocol(t *testing.T) {
	b := make([]byte, 64)
	b[0] = 1
	binary.LittleEndian.PutUint16(b[22:], 65535)
	b[24] = 9
	b[26] = 20
	b[28] = 3
	b[30] = 7
	p, ok := decode(b)
	if !ok || p.XYZ != [3]int16{-1, 9, 20} || p.Tick != 458755 {
		t.Fatal(p)
	}
	if _, ok = decode(b[:60]); ok {
		t.Fatal("short")
	}
	b[0] = 0x31
	if _, ok = decode(b); ok {
		t.Fatal("bluetooth")
	}
	b[0] = 0xf7
	b[1] = 5
	binary.LittleEndian.PutUint32(b[2:], math.Float32bits(1))
	b[11] = 1
	b[12] = 32
	b[23] = 1
	d, e := parseSettings("71546bd-h1", b)
	if e != nil || d.Poll != 1 || d.Buffer != 32 || d.Packet != 1 || validateDevice("h1", d) != nil || validateDevice("usb", d) == nil {
		t.Fatal(d, e)
	}
	other := d
	other.Buffer = 48
	if compatible(d, other) == nil {
		t.Fatal("config mismatch")
	}
	d.Gain = 1.25
	if validateDevice("h1", d) == nil {
		t.Fatal("gain")
	}
}

func mockDriver() driver {
	idx := -1
	return func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		if op == scanOp {
			idx = (idx + 1) % 3
		}
		d := device{Model: "DualSense", Audio: "Simulación", Version: slotVersion(slots[idx])}
		if idx > 0 {
			d.Gain = 1
			d.Buffer = 32
			d.Packet = 1
			d.Poll = 1
		}
		if err := check(d); err != nil {
			return d, nil, err
		}
		if op == scanOp {
			return d, nil, nil
		}
		update(4)
		if os.Getenv("DS5_UI_TEST") == "1" {
			time.Sleep(900 * time.Millisecond)
		}
		if op != measureOp {
			return d, nil, nil
		}
		return d, synthetic(250, []float64{.10, .08, .099}[idx]), nil
	}
}
func wait(t *testing.T, a *app) {
	t.Helper()
	for i := 0; i < 1000; i++ {
		if s := a.snapshot(false); s.Busy == "" {
			if s.Error != "" {
				t.Fatal(s.Error)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}
func TestWorkflow(t *testing.T) {
	a := newApp(mockDriver())
	if a.action("h1") == nil {
		t.Fatal("accepted before scan")
	}
	for _, k := range slots {
		for _, op := range []string{"scan", k} {
			if e := a.action(op); e != nil {
				t.Fatal(op, e)
			}
			wait(t, a)
		}
	}
	if len(a.snapshot(false).Results["usb"].Samples) > 0 {
		t.Fatal("raw in state")
	}
	var b bytes.Buffer
	if err := export(&b, a.snapshot(true)); err != nil {
		t.Fatal(err)
	}
	z, e := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if e != nil || len(z.File) != 5 {
		t.Fatal(e)
	}
	if e = a.action("reset"); e != nil || len(a.snapshot(true).Results) != 0 {
		t.Fatal(e)
	}
}
func TestWeb(t *testing.T) {
	a := newApp(mockDriver())
	h := a.handler("127.0.0.1:60001", "/secret/")
	for _, tt := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/secret/", 200}, {"GET", "/secret/app.js", 200}, {"GET", "/secret/state", 200}, {"GET", "/secret/export", 409}, {"POST", "/secret/scan", 403}, {"GET", "/secret/scan", 404}, {"GET", "/state", 404},
	} {
		r := httptest.NewRequest(tt.method, "http://127.0.0.1:60001"+tt.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tt.code {
			t.Fatal(tt, w.Code)
		}
	}
}
func TestCancel(t *testing.T) {
	a := newApp(func(ctx context.Context, _ operation, _ func(device) error, _ func(float64)) (device, []sample, error) {
		<-ctx.Done()
		return device{}, nil, ctx.Err()
	})
	if a.action("scan") != nil || a.action("scan") == nil || a.action("stop") != nil {
		t.Fatal("unexpected action state")
	}
	for i := 0; i < 100; i++ {
		if a.snapshot(false).Error != "" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("didn't cancel")
}
func TestBrowser(t *testing.T) {
	if os.Getenv("DS5_UI_TEST") != "1" {
		t.Skip("opt-in browser test")
	}
	fmt.Println("Mocked HID data")
	dir := os.Getenv("DS5_TEST_DIR")
	d := mockDriver()
	if dir != "" {
		d = func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
			mode, err := os.ReadFile(filepath.Join(dir, "mode"))
			if err != nil {
				return device{}, nil, err
			}
			return fakeChild(string(mode))(ctx, op, check, update)
		}
	}
	if err := runAt(d, dir); err != nil {
		t.Fatal(err)
	}
}
