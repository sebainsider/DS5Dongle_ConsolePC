package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
)

const sessionName = "sesion.json"

// Only validated, completed measurements belong on disk. Transient USB handles,
// device detection, progress and cancellation must never survive a restart.
type savedSession struct {
	Version int
	Results map[string]result
}

func writeLocal(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".lab-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (a *app) saveLocked() error {
	if a.dir == "" {
		return nil
	} // in-memory test harness
	file := filepath.Join(a.dir, sessionName)
	if len(a.state.Results) == 0 {
		err := os.Remove(file)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return writeLocal(file, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(savedSession{1, a.state.Results})
	})
}

func readSession(file string) (map[string]result, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 24<<20))
	if err != nil {
		return nil, err
	}
	var prev savedSession
	if e := json.Unmarshal(b, &prev); e != nil {
		return nil, e
	}
	ref, ok := prev.Results["usb"]
	if prev.Version != 1 || !ok || len(prev.Results) > len(slots) {
		return nil, errors.New("formato de sesión desconocido")
	}
	for k, r := range prev.Results {
		if err := validateDevice(k, r.Device); err != nil {
			return nil, err
		}
		if err := compatible(r.Device, ref.Device); err != nil {
			return nil, err
		}
		if orig, ok := prev.Results["stable"]; ok {
			if err := compatible(r.Device, orig.Device); err != nil {
				return nil, err
			}
		}
		// Validate the raw sensor sequence again before using it as a reference.
		checked, e := analyse(r.Device, r.Samples)
		if e != nil {
			return nil, e
		}
		checked.At, checked.Repeated = r.At, r.Repeated
		prev.Results[k] = checked
	}
	return prev.Results, nil
}

func restoreApp(d driver, dir string) (*app, error) {
	a := newApp(d)
	a.dir = dir
	if dir == "" {
		return a, nil
	}
	a.state.Hand = restoreHand(dir)
	a.state.Sweep = loadSweep(dir)
	a.state.Continuity = loadContinuity(dir)
	path := filepath.Join(dir, sessionName)
	saved, err := readSession(path)
	if os.IsNotExist(err) {
		return a, nil
	}
	if err != nil {
		backup := filepath.Join(dir, fmt.Sprintf("sesion-invalida-%d.json", time.Now().UnixNano()))
		if e := os.Rename(path, backup); e != nil {
			return nil, fmt.Errorf("no se pudo resguardar la sesión anterior: %w", e)
		}
		log.Printf("Sesión no válida. %v", err)
		a.state.Error = "No se pudo leer la sesión anterior. Conservé una copia aparte. Volvé a medir por cable."
		return a, nil
	}
	a.state.Results = saved
	a.state.Last = "restore"
	log.Printf("Recuperadas %d mediciones", len(saved))
	return a, nil
}
