package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// One 36-second acquisition per frequency. Check the known 80 Hz reference
// first so an unusable output is discovered before the longer sweep.
var sweepOrder = [...]int{80, 20, 30, 40, 50, 60, 70, 90, 100}

const sweepDir = "frecuencia-v1"

func (op operation) frequency() int {
	id, ok := strings.CutPrefix(string(op), "freq/")
	if !ok {
		return 0
	}
	for _, hz := range sweepOrder {
		if id == strconv.Itoa(hz) {
			return hz
		}
	}
	return 0
}
func frequencyTones(hz int) [8]tone {
	var ts [8]tone
	for i, p := range []int{6000, 500, 1600, 4000} {
		ts[2*i] = tone{"L", hz, p}
		ts[2*i+1] = tone{"R", hz, p}
	}
	return ts
}

type sweepState struct {
	Runs    map[string]map[int]result
	Order   [len(sweepOrder)]int
	Tones   [8]tone
	Current int
	Warning string
}

func newSweep() sweepState {
	return sweepState{Runs: map[string]map[int]result{"usb": {}, "h1": {}}, Order: sweepOrder, Tones: frequencyTones(80)}
}
func (s sweepState) count() int { return len(s.Runs["usb"]) + len(s.Runs["h1"]) }
func (s sweepState) copy(raw bool) sweepState {
	c := newSweep()
	c.Current, c.Warning = s.Current, s.Warning
	for k, m := range s.Runs {
		for hz, r := range m {
			if !raw {
				r.Samples = nil
			}
			c.Runs[k][hz] = r
		}
	}
	return c
}
func (s sweepState) accepts(k string, d device) error {
	if k != "usb" && k != "h1" {
		return errors.New("Para este barrido usá el cable o H1 (71546bd-h1).")
	}
	if err := validateDevice(k, d); err != nil {
		return err
	}
	for _, m := range s.Runs {
		for _, r := range m {
			if err := compatible(d, r.Device); err != nil {
				return err
			}
		}
	}
	return nil
}

type savedBlock struct {
	Slot      string
	Frequency int
	Result    result
}

func blockFile(dir, k string, hz int) string {
	return filepath.Join(dir, sweepDir, fmt.Sprintf("%s-%d.json", k, hz))
}
func saveBlock(dir, k string, hz int, r result) error {
	if dir == "" {
		return nil
	}
	file := blockFile(dir, k, hz)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	return writeLocal(file, func(w io.Writer) error { return json.NewEncoder(w).Encode(savedBlock{k, hz, r}) })
}
func (s sweepState) readBlock(dir, k string, hz int) error {
	f, err := os.Open(blockFile(dir, k, hz))
	if err != nil {
		return err
	}
	defer f.Close()
	var b savedBlock
	dec := json.NewDecoder(io.LimitReader(f, 8<<20))
	if err = dec.Decode(&b); err != nil {
		return err
	}
	if b.Slot != k || b.Frequency != hz || dec.Decode(&struct{}{}) != io.EOF {
		return errors.New("bloque incorrecto")
	}
	r := b.Result
	if err = s.accepts(k, r.Device); err != nil {
		return err
	}
	checked, err := analyseTrain(r.Device, r.Samples, frequencyTones(hz), hz == 80)
	if err != nil {
		return err
	}
	checked.At, checked.Repeated = r.At, r.Repeated
	s.Runs[k][hz] = checked
	return nil
}
func loadSweep(dir string) sweepState {
	s := newSweep()
	for _, k := range []string{"usb", "h1"} {
		for _, hz := range sweepOrder {
			if err := s.readBlock(dir, k, hz); err != nil && !os.IsNotExist(err) {
				log.Printf("Bloque de frecuencia no recuperado %s %d Hz. %v", k, hz, err)
				s.Warning = "No se pudieron recuperar todos los bloques. Verificá los pendientes antes de continuar."
			}
		}
	}
	return s
}

// Called with a.mu held. Clear only this protocol's files.
func (a *app) clearSweep() error {
	if a.dir != "" {
		for _, k := range []string{"h1", "usb"} {
			for _, hz := range sweepOrder {
				if err := os.Remove(blockFile(a.dir, k, hz)); err != nil && !os.IsNotExist(err) {
					a.state.Sweep = loadSweep(a.dir)
					return errors.New("No se pudieron borrar todos los bloques. Revisá la carpeta de la aplicación.")
				}
			}
		}
	}
	a.state.Sweep = newSweep()
	a.state.Last = ""
	a.state.Error = ""
	return nil
}

// Called with a.mu held. Each worker gets a fresh deadline and must confirm
// the exact controller, settings and playback endpoint before emitting PCM.
func (a *app) startSweep(name string) error {
	s := &a.state
	parts := strings.Split(name, "/")
	if len(parts) != 3 || s.Found == nil {
		return errors.New("Volvé a detectar el mando.")
	}
	k := parts[1]
	d := *s.Found
	if err := s.Sweep.accepts(k, d); err != nil {
		return err
	}
	if k == "h1" && len(s.Sweep.Runs["usb"]) != len(sweepOrder) {
		return errors.New("Completá primero los nueve bloques por cable.")
	}
	var plan []int
	if parts[2] == "pending" {
		for _, hz := range sweepOrder {
			if _, ok := s.Sweep.Runs[k][hz]; !ok {
				plan = append(plan, hz)
			}
		}
	} else if hz := operation("freq/" + parts[2]).frequency(); hz != 0 {
		if _, ok := s.Sweep.Runs[k][hz]; ok {
			plan = []int{hz}
		}
	}
	if len(plan) == 0 {
		return errors.New("No hay bloques pendientes o el bloque elegido no existe.")
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), audioChoiceKey{}, d.Endpoint))
	a.cancel = cancel
	s.Busy, s.Error, s.Last = name, "", ""
	s.Found = nil
	s.Sweep.Current = plan[0]
	s.Seconds = 0
	go func() {
		defer cancel()
		err := a.runBlocks(ctx, k, d, plan)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cancel = nil
		s.Busy = ""
		s.Sweep.Current = 0
		if err != nil {
			log.Printf("Barrido detenido. %v", err)
			if ctx.Err() != nil {
				s.Error = "Barrido detenido. Se conservaron los bloques completos. Volvé a detectar y retomá."
			} else {
				s.Error = err.Error()
			}
			return
		}
		s.Found = &d
		s.Last = name
		s.Sweep.Warning = ""
	}()
	return nil
}
func (a *app) runBlocks(ctx context.Context, k string, d device, plan []int) error {
	for _, hz := range plan {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a.mu.Lock()
		a.state.Sweep.Current = hz
		a.state.Seconds = 0
		a.mu.Unlock()
		op := operation(fmt.Sprintf("freq/%d", hz))
		info, x, err := a.drive(ctx, op, func(actual device) error {
			if actual != d {
				return errors.New("Cambió el mando, la salida o la configuración. Volvé a detectar.")
			}
			return ctx.Err()
		}, func(t float64) { a.mu.Lock(); a.state.Seconds = t; a.mu.Unlock() })
		if err != nil {
			return fmt.Errorf("%d Hz · %w", hz, err)
		}
		if info != d {
			return errors.New("Cambió la conexión durante el barrido.")
		}
		r, err := analyseTrain(d, x, frequencyTones(hz), hz == 80)
		if err != nil {
			return fmt.Errorf("%d Hz · %w", hz, err)
		}
		r.At = time.Now().UTC().Format(time.RFC3339)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = saveBlock(a.dir, k, hz, r); err != nil {
			log.Printf("No se guardó %d Hz. %v", hz, err)
			return fmt.Errorf("No se pudo guardar el bloque de %d Hz. Revisá el espacio en disco y retomá.", hz)
		}
		a.mu.Lock()
		a.state.Sweep.Runs[k][hz] = r
		a.mu.Unlock()
		log.Printf("Guardado barrido %s %d Hz", k, hz)
	}
	return nil
}
