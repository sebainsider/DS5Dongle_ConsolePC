package main

import (
	"encoding/csv"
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

const handFile = "subjetiva.json"

type handRun struct {
	Device device
	Played [len(patterns)]bool
	// A missing score is different from a pulse the user could not feel.
	Scores [len(patterns)]*int
}
type handState struct {
	Runs    map[string]handRun
	Unsaved bool
	Warning string
}
type handSession struct {
	Version int
	Runs    map[string]handRun
}

func newHand() handState { return handState{Runs: make(map[string]handRun)} }

func (h handState) accepts(slot string, d device) error {
	if err := validateDevice(slot, d); err != nil {
		return err
	}
	for _, r := range h.Runs {
		if err := compatible(d, r.Device); err != nil {
			return errors.New("El modelo o los ajustes cambiaron. Para comparar, usá el mismo mando y los mismos ajustes, o borrá solo la prueba subjetiva.")
		}
	}
	return nil
}

func (h handState) save(dir string) error {
	if dir == "" {
		return nil
	}
	file := filepath.Join(dir, handFile)
	if len(h.Runs) == 0 {
		err := os.Remove(file)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return writeLocal(file, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(handSession{1, h.Runs})
	})
}

func (h *handState) persist(dir string) {
	err := h.save(dir)
	h.Unsaved = err != nil
	h.Warning = ""
	if err != nil {
		log.Printf("Error al guardar la prueba subjetiva. %v", err)
		h.Warning = "La prueba en mano solo está en memoria. Descargá el CSV antes de salir."
	}
}

func (h *handState) complete(dir, slot string, d device, op operation) {
	r := h.Runs[slot]
	r.Device = d
	for _, p := range op.blocks() {
		r.Played[patternIndex(p.ID)] = true
	}
	h.Runs[slot] = r
	h.persist(dir)
}

func (h *handState) rate(dir, path string) error {
	parts := strings.Split(path, "/")
	bad := errors.New("Reproducí el bloque antes de puntuarlo de 0 a 5.")
	if len(parts) != 4 {
		return bad
	}
	slot, id, text := parts[1], parts[2], parts[3]
	r, ok := h.Runs[slot]
	i := patternIndex(id)
	if !ok || i < 0 || !r.Played[i] {
		return bad
	}
	if text == "clear" {
		r.Scores[i] = nil
	} else {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 || n > 5 {
			return bad
		}
		r.Scores[i] = &n
	}
	h.Runs[slot] = r
	h.persist(dir)
	return nil
}

func parseHand(data []byte) (handState, error) {
	h := newHand()
	var prev handSession
	if json.Unmarshal(data, &prev) != nil || prev.Version != 1 || len(prev.Runs) == 0 {
		return h, errors.New("archivo de puntuaciones inválido")
	}
	for slot, r := range prev.Runs {
		if err := h.accepts(slot, r.Device); err != nil {
			return h, err
		}
		for i, n := range r.Scores {
			if n != nil && (!r.Played[i] || *n < 0 || *n > 5) {
				return h, errors.New("puntuación inválida")
			}
		}
		h.Runs[slot] = r
	}
	return h, nil
}

func restoreHand(dir string) handState {
	h := newHand()
	file := filepath.Join(dir, handFile)
	b, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		return h
	}
	if e == nil {
		saved, err := parseHand(b)
		if err == nil {
			return saved
		}
		e = err
		backup := filepath.Join(dir, fmt.Sprintf("subjetiva-invalida-%d.json", time.Now().UnixNano()))
		if os.Rename(file, backup) == nil {
			h.Warning = "No se pudieron leer las puntuaciones anteriores. Hay una copia aparte en la carpeta de la aplicación."
		}
	}
	log.Printf("Error al recuperar la prueba subjetiva. %v", e)
	if h.Warning == "" {
		h.Warning = "No se pudo abrir el archivo de puntuaciones anterior. Revisá la carpeta antes de iniciar otra prueba."
	}
	return h
}

func (h handState) export(w io.Writer) error {
	c := csv.NewWriter(w)
	c.Write([]string{"conexion", "version", "bloque", "Hz", "pico_1", "pico_2", "pico_3", "intensidad_percibida_0_a_5", "polling", "buffer", "paquete", "ganancia"})
	for _, slot := range slots {
		r, ok := h.Runs[slot]
		if !ok {
			continue
		}
		d := r.Device
		poll, buf, pack, gain := "", "", "", ""
		if slot != "usb" {
			poll = map[int]string{0: "250 Hz", 1: "500 Hz", 2: "1000 Hz", 3: "Real Time"}[d.Poll]
			buf = strconv.Itoa(d.Buffer)
			pack = map[int]string{0: "doble", 1: "simple"}[d.Packet]
			gain = strconv.FormatFloat(d.Gain, 'f', 1, 64)
		}
		for i, p := range patterns {
			if !r.Played[i] {
				continue
			}
			score := ""
			if n := r.Scores[i]; n != nil {
				score = strconv.Itoa(*n)
			}
			c.Write([]string{slot, d.Version, p.Name, strconv.Itoa(p.Hz), strconv.Itoa(p.Peaks[0]), strconv.Itoa(p.Peaks[1]), strconv.Itoa(p.Peaks[2]), score, poll, buf, pack, gain})
		}
	}
	c.Flush()
	return c.Error()
}
