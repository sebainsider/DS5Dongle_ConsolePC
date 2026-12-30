package main

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
)

const continuityFile = "continuidad-v1.json"
const continuityProtocol = "DS5 Haptics Lab · Continuidad 1"

var continuityVersions = map[string]string{"base": "64564a4", "h2": "64564a4-h2"}

type continuityState struct {
	Runs                map[string]continuityRun
	Unsaved             bool
	Note, Slot, Blocked string
	Duration            int
	Onsets              [len(onsets)]float64
}

func newContinuity() continuityState {
	return continuityState{Runs: map[string]continuityRun{}, Duration: continuitySeconds, Onsets: onsets}
}

func (s continuityState) copy(raw bool, found *device) continuityState {
	c := newContinuity()
	c.Note, c.Unsaved = s.Note, s.Unsaved
	for k, r := range s.Runs {
		if !raw {
			r.Samples = nil
		}
		c.Runs[k] = r
	}
	if found != nil {
		for k, v := range continuityVersions {
			if found.Version == v {
				c.Slot = k
			}
		}
		if e := s.accepts(c.Slot, *found); e != nil {
			c.Blocked = e.Error()
		}
	}
	return c
}

func (s continuityState) accepts(k string, d device) error {
	if v, ok := continuityVersions[k]; !ok || v != d.Version {
		return fmt.Errorf("Detecté %s. Para Continuidad usá el dongle con 64564a4 o 64564a4-h2.", d.Version)
	}
	if d.Packet != 0 {
		return errors.New("Seleccioná Double Packet en el configurador y volvé a detectar el dongle.")
	}
	if d.Gain != 1 {
		return errors.New("Ajustá la ganancia háptica a 1,0 y volvé a detectar.")
	}
	if d.Speaker != 0 && d.Speaker != 1 {
		return errors.New("Elegí Auto o altavoz integrado para la salida del mando. Guardá y volvé a detectar.")
	}
	for slot, run := range s.Runs {
		if slot == k {
			continue
		}
		old := run.Device
		if d.Model != old.Model {
			return errors.New("Cambió el modelo. Usá el mismo mando en ambas pasadas.")
		}
		if d.Poll != old.Poll || d.Buffer != old.Buffer {
			return fmt.Errorf("Igualá los ajustes de la otra pasada. Usá %s y búfer %d.", pollLabel(old.Poll), old.Buffer)
		}
		if d.Speaker != old.Speaker || d.SpeakerGain != old.SpeakerGain || d.Mic != old.Mic || d.LockVolume != old.LockVolume {
			return errors.New("Difieren los ajustes de audio. Igualá salida, ganancia del altavoz, micrófono y bloqueo de volumen con la otra pasada.")
		}
	}
	return nil
}
func pollLabel(p int) string {
	switch p {
	case 0:
		return "250 Hz"
	case 1:
		return "500 Hz"
	case 2:
		return "1000 Hz"
	case 3:
		return "Real Time"
	}
	return "el mismo polling"
}

type savedContinuity struct {
	Protocol string
	Runs     map[string]continuityRun
}

// Persist only completed runs, never an in-progress operation or HID handle.
func (s *continuityState) complete(dir, k string, r continuityRun) error {
	// The endpoint is needed for reopening WASAPI but does not belong in a
	// portable measurement. The friendly name is retained for troubleshooting.
	r.Device.Endpoint, r.Device.Options = "", ""
	s.Runs[k] = r
	s.Note = ""
	if dir != "" {
		err := writeLocal(filepath.Join(dir, continuityFile), func(w io.Writer) error {
			return json.NewEncoder(w).Encode(savedContinuity{continuityProtocol, s.Runs})
		})
		if err != nil {
			s.Unsaved = true
			return err
		}
	}
	s.Unsaved = false
	return nil
}

func loadContinuity(dir string) continuityState {
	s := newContinuity()
	f, err := os.Open(filepath.Join(dir, continuityFile))
	if os.IsNotExist(err) {
		return s
	}
	warn := func(err error) {
		log.Printf("No se pudo recuperar Continuidad. %v", err)
		s.Note = "Hay mediciones de Continuidad que no se pudieron recuperar. Revisá las pasadas pendientes."
	}
	if err != nil {
		warn(err)
		return s
	}
	defer f.Close()
	var saved savedContinuity
	dec := json.NewDecoder(io.LimitReader(f, 16<<20))
	if dec.Decode(&saved) != nil || dec.Decode(&struct{}{}) != io.EOF || saved.Protocol != continuityProtocol || len(saved.Runs) > 2 {
		warn(errors.New("formato de continuidad inválido"))
		return s
	}
	for _, k := range []string{"base", "h2"} {
		v, ok := saved.Runs[k]
		if !ok {
			continue
		}
		if e := s.accepts(k, v.Device); e != nil {
			warn(e)
			continue
		}
		r, e := analyseContinuity(v.Device, v.Samples)
		if e != nil {
			warn(e)
			continue
		}
		r.Repeated, r.At = v.Repeated, v.At
		s.Runs[k] = r
	}
	if len(s.Runs) != len(saved.Runs) && s.Note == "" {
		warn(errors.New("versión desconocida"))
	}
	return s
}

func (a *app) clearContinuity() error {
	if a.dir != "" {
		if e := os.Remove(filepath.Join(a.dir, continuityFile)); e != nil && !os.IsNotExist(e) {
			return errors.New("No se pudo borrar la prueba de continuidad.")
		}
	}
	a.state.Continuity = newContinuity()
	a.state.Last, a.state.Error = "", ""
	return nil
}

func (s continuityState) export(w io.Writer) error {
	z := zip.NewWriter(w)
	f, err := z.Create("continuidad.json")
	if err != nil {
		return err
	}
	data := map[string]any{"protocol": continuityProtocol, "seconds": continuitySeconds, "sampleRate": rate,
		"carrierHz": carrierHz, "carrierPeak": carrierPeak, "side": "L", "carrierStart": carrierStart, "carrierEnd": carrierEnd,
		"beepHz": beepHz, "beepPeak": beepPeak, "beepMS": beepMS, "onsets": onsets, "controlLead": controlLead, "runs": s.Runs}
	if err = json.NewEncoder(f).Encode(data); err != nil {
		return err
	}
	f, err = z.Create("comparacion.csv")
	if err != nil {
		return err
	}
	c := csv.NewWriter(f)
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 5, 64) }
	c.Write([]string{"version", "par", "inicio_s", "control_s", "valido", "caida_pct", "control_pct", "diferencia_pp", "fase_grados", "fase_control_grados", "motivo"})
	for _, k := range []string{"base", "h2"} {
		r, ok := s.Runs[k]
		if !ok {
			continue
		}
		for i, v := range r.Events {
			row := []string{r.Device.Version, strconv.Itoa(i + 1), num(v.At), num(v.ControlAt), strconv.FormatBool(v.Valid), "", "", "", "", "", v.Reason}
			if v.Valid {
				row[5], row[6], row[7], row[8], row[9] = num(v.Drop), num(v.ControlDrop), num(v.Drop-v.ControlDrop), num(v.Phase), num(v.ControlPhase)
			}
			c.Write(row)
		}
	}
	c.Flush()
	if c.Error() != nil {
		return c.Error()
	}
	for _, k := range []string{"base", "h2"} {
		r, ok := s.Runs[k]
		if !ok {
			continue
		}
		f, err = z.Create(k + "-imu.csv")
		if err != nil {
			return err
		}
		c = csv.NewWriter(f)
		c.Write([]string{"segundos_pc", "tick_3MHz", "accel_x", "accel_y", "accel_z"})
		for _, p := range r.Samples {
			c.Write([]string{num(p.T), strconv.FormatUint(uint64(p.Tick), 10), strconv.Itoa(int(p.XYZ[0])), strconv.Itoa(int(p.XYZ[1])), strconv.Itoa(int(p.XYZ[2]))})
		}
		c.Flush()
		if c.Error() != nil {
			return c.Error()
		}
	}
	return z.Close()
}
