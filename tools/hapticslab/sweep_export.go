package main

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"io"
	"strconv"
)

func (s sweepState) export(w io.Writer) error {
	z := zip.NewWriter(w)
	f, err := z.Create("frecuencia.json")
	if err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(map[string]any{
		"protocol": "DS5 Haptics Lab frecuencia 1", "seconds_per_block": total, "lead": lead, "step": step, "drive": drive, "repeats": repeats,
		"sensor_clock_hz": 3000000, "fit_start": .31, "fit_end": .91, "frequency_order": s.Order, "results": s.Runs,
		"tones_by_hz": s.toneMap(),
	}); err != nil {
		return err
	}
	f, err = z.Create("comparacion.csv")
	if err != nil {
		return err
	}
	c := csv.NewWriter(f)
	header := []string{"Hz", "lado", "pico_PCM", "H1_vs_cable_pct"}
	for _, k := range []string{"usb", "h1"} {
		for _, col := range []string{"estado", "RMS", "umbral", "rango", "rep1", "rep2", "rep3", "muestras_s"} {
			header = append(header, k+"_"+col)
		}
	}
	c.Write(header)
	n := func(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }
	for hz := 20; hz <= 100; hz += 10 {
		u, usb := s.Runs["usb"][hz]
		h, h1 := s.Runs["h1"][hz]
		for i, t := range frequencyTones(hz) {
			a, b := u.Values[i], h.Values[i]
			pct := ""
			if a.Status == "ok" && b.Status == "ok" && a.Amplitude > 0 {
				pct = n(100 * (b.Amplitude/a.Amplitude - 1))
			}
			row := []string{strconv.Itoa(hz), t.Side, strconv.Itoa(t.Peak), pct}
			add := func(ok bool, r result) {
				v := r.Values[i]
				if !ok {
					row = append(row, "pendiente", "", "", "", "", "", "", "")
					return
				}
				if v.Status == "incompleto" {
					row = append(row, v.Status, "", "", "", "", "", "", n(r.Hz))
					return
				}
				row = append(row, v.Status, n(v.Amplitude), n(v.Limit), n(v.Range), n(v.Reps[0]), n(v.Reps[1]), n(v.Reps[2]), n(r.Hz))
			}
			add(usb, u)
			add(h1, h)
			c.Write(row)
		}
	}
	c.Flush()
	if err = c.Error(); err != nil {
		return err
	}
	for _, k := range []string{"usb", "h1"} {
		if len(s.Runs[k]) == 0 {
			continue
		}
		f, err = z.Create(k + "-imu.csv")
		if err != nil {
			return err
		}
		c = csv.NewWriter(f)
		c.Write([]string{"bloque_Hz", "segundos_bloque", "tick_3MHz", "accel_x", "accel_y", "accel_z"})
		for _, hz := range s.Order {
			for _, p := range s.Runs[k][hz].Samples {
				c.Write([]string{strconv.Itoa(hz), n(p.T), strconv.FormatUint(uint64(p.Tick), 10), strconv.Itoa(int(p.XYZ[0])), strconv.Itoa(int(p.XYZ[1])), strconv.Itoa(int(p.XYZ[2]))})
			}
		}
		c.Flush()
		if err = c.Error(); err != nil {
			return err
		}
	}
	return z.Close()
}
func (s sweepState) toneMap() map[int][8]tone {
	m := make(map[int][8]tone)
	for _, hz := range s.Order {
		m[hz] = frequencyTones(hz)
	}
	return m
}
