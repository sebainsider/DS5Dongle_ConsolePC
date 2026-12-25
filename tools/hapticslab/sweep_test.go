package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"testing"
)

// Feed the actual generated rear-channel PCM back as a virtual 250 Hz IMU.
// No independent copy of the stimulus oscillator is used here.
func TestSweepSignals(t *testing.T) {
	seen := map[tone]bool{}
	for _, hz := range sweepOrder {
		op := operation(fmt.Sprintf("freq/%d", hz))
		pcm := op.pcm()
		if len(pcm) != 4*rate*total || op.seconds() != total {
			t.Fatal("duration", hz)
		}
		ts := frequencyTones(hz)
		var imu []sample
		for j := 0; j < total*rate; j++ {
			frame := pcm[j*4 : j*4+4]
			if frame[0] != 0 || frame[1] != 0 || frame[2] != 0 && frame[3] != 0 {
				t.Fatal("routing", j)
			}
			if j%(rate/250) == 0 {
				imu = append(imu, sample{T: float64(j) / rate, Tick: uint32(0xffff0000 + uint64(j/192)*12000), XYZ: [3]int16{frame[2], frame[3], 8192}})
			}
		}
		r, err := analyseTrain(device{}, imu, ts, hz == 80)
		if err != nil {
			t.Fatal(hz, err)
		}
		for i, v := range r.Values {
			p := ts[i]
			if seen[p] || p.Hz != hz || v.Status != "ok" {
				t.Fatal(p, v)
			}
			seen[p] = true
			for j, a := range v.Reps {
				if math.Abs(a-float64(p.Peak)/math.Sqrt2) > .55 {
					t.Fatal(p, j, a)
				}
				start := int(lead*rate) + (i+8*j)*int(step*rate)
				ch := 2
				if p.Side == "R" {
					ch = 3
				}
				for n := start; n < start+step*rate; n++ {
					if pcm[n*4+5-ch] != 0 || math.Abs(float64(pcm[n*4+ch])) > float64(p.Peak) {
						t.Fatal("wrong side or amplitude", p)
					}
				}
			}
		}
	}
	for f := 20; f <= 100; f += 10 {
		for _, p := range []int{500, 1600, 4000, 6000} {
			for _, side := range []string{"L", "R"} {
				if !seen[tone{side, f, p}] {
					t.Fatal("missing combination", side, f, p)
				}
			}
		}
	}
	if len(seen) != 72 || operation("freq/110").seconds() != 0 {
		t.Fatal("unexpected plan")
	}
}

func TestSweepComparison(t *testing.T) {
	s := newSweep()
	for _, hz := range sweepOrder {
		ts := frequencyTones(hz)
		for _, k := range []string{"usb", "h1"} {
			rate, scale := 250, .1
			if k == "h1" {
				rate, scale = 745, .117
			}
			raw := syntheticTrain(rate, scale, ts)
			if hz == 20 && k == "h1" {
				raw = syntheticTrain(rate, 0, ts)
			}
			r, err := analyseTrain(device{}, raw, ts, hz == 80)
			if err != nil {
				t.Fatal(err)
			}
			r.Samples = nil
			s.Runs[k][hz] = r
		}
	}
	var buf bytes.Buffer
	if err := s.export(&buf); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("comparacion.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 73 {
		t.Fatal(err, len(rows))
	}
	for _, row := range rows[1:] {
		if row[0] == "20" {
			if row[3] != "" || row[12] != "ruido" {
				t.Fatal("published ratio for noise", row)
			}
		} else {
			// The simulated accelerometer rounds to integer counts. Check
			// absolute RMS error in counts before checking the exact ratio.
			var v, peak, u, h float64
			if n, err := fmt.Sscan(row[2]+" "+row[3]+" "+row[5]+" "+row[13], &peak, &v, &u, &h); err != nil || n != 4 {
				t.Fatal(row)
			}
			if math.Abs(u-peak*.1/math.Sqrt2) > .5 || math.Abs(h-peak*.117/math.Sqrt2) > .5 || math.Abs(v-100*(h/u-1)) > .00001 {
				t.Fatal(row)
			}
		}
	}
}

func TestSweepRecovery(t *testing.T) {
	dir := t.TempDir()
	d := device{Model: "DualSense", Version: "USB"}
	fails := true
	var calls []int
	drive := func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		if err := check(d); err != nil {
			return device{}, nil, err
		}
		if op == scanOp {
			return d, nil, nil
		}
		hz := op.frequency()
		if hz == 0 {
			return d, synthetic(250, .1), nil
		}
		calls = append(calls, hz)
		if fails && hz == 30 {
			return d, nil, errors.New("disconnect")
		}
		return d, syntheticTrain(250, .1, frequencyTones(hz)), nil
	}
	a := newApp(drive)
	a.dir = dir
	stepThrough(t, a, "scan", "usb")
	if a.action("sweep/usb/pending") != nil {
		t.Fatal("start")
	}
	waitError(t, a)
	if a.snapshot(false).Sweep.count() != 2 {
		t.Fatal("partial loss")
	}
	fails = false
	a, err := restoreApp(drive, dir)
	if err != nil || a.state.Sweep.count() != 2 {
		t.Fatal("restore", err)
	}
	calls = nil
	stepThrough(t, a, "scan", "sweep/usb/pending")
	if len(calls) != 7 || calls[0] != 30 || len(a.snapshot(false).Sweep.Runs["usb"][20].Samples) > 0 {
		t.Fatal(calls)
	}
	d.Version = "71546bd-h1"
	d.Gain = 1
	d.Buffer = 48
	d.Poll = 3
	if a.action("sweep/usb/80") != nil {
		t.Fatal("repeat")
	}
	waitError(t, a)
	stepThrough(t, a, "scan", "sweep/h1/pending")
	if a.snapshot(false).Sweep.count() != 18 {
		t.Fatal("not complete")
	}
	d.Buffer = 32
	stepThrough(t, a, "scan")
	if a.action("sweep/h1/30") == nil {
		t.Fatal("changed settings")
	}
	if err = os.WriteFile(blockFile(dir, "usb", 20), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err = restoreApp(drive, dir)
	if err != nil || a.state.Sweep.count() != 17 || a.state.Sweep.Warning == "" {
		t.Fatal("damage recovery", err, a.state.Sweep.count())
	}
	stepThrough(t, a, "reset-sweep")
	if len(a.snapshot(false).Results) != 1 || loadSweep(dir).count() != 0 {
		t.Fatal("reset crossed modes")
	}
}
