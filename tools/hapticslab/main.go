package main

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web
var assets embed.FS
var slots = []string{"usb", "stable", "h1"}

type audioChoice struct{ ID, Name string }

type status struct {
	Busy, Error, Last string
	Unsaved           bool
	Seconds           float64
	Found             *device
	Results           map[string]result
	Hand              handState
	Sweep             sweepState
	Continuity        continuityState
	AudioChoices      []audioChoice
}
type driver func(context.Context, operation, func(device) error, func(float64)) (device, []sample, error)
type app struct {
	mu     sync.Mutex
	state  status
	cancel context.CancelFunc
	drive  driver
	dir    string
	quit   func()
	active atomic.Int64
}

func newApp(d driver) *app {
	return &app{drive: d, state: status{Results: map[string]result{}, Hand: newHand(), Sweep: newSweep(), Continuity: newContinuity()}}
}
func (a *app) snapshot(raw bool) status {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.state
	s.Hand.Runs = maps.Clone(a.state.Hand.Runs)
	s.Sweep = a.state.Sweep.copy(raw)
	s.Continuity = a.state.Continuity.copy(raw, s.Found)
	s.Results = make(map[string]result)
	for k, v := range a.state.Results {
		if !raw {
			v.Samples = nil
		}
		s.Results[k] = v
	}
	return s
}
func (a *app) action(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := &a.state
	if name == "stop" {
		if a.cancel != nil {
			a.cancel()
		}
		return nil
	}
	if s.Busy != "" {
		return errors.New("Ya hay una medición en curso.")
	}
	if name == "quit" && a.quit != nil {
		log.Print("Cierre solicitado desde la página")
		a.quit()
		return nil
	}
	if name == "reset" {
		old := *s
		*s = status{Results: map[string]result{}, Hand: old.Hand, Sweep: old.Sweep, Continuity: old.Continuity}
		if e := a.saveLocked(); e != nil {
			*s = old
			return errors.New("No se pudo borrar la sesión anterior. Se conservaron los datos.")
		}
		return nil
	}
	if name == "reset-continuity" {
		return a.clearContinuity()
	}
	if name == "reset-sweep" {
		return a.clearSweep()
	}
	if strings.HasPrefix(name, "sweep/") {
		return a.startSweep(name)
	}
	if name == "reset-hand" {
		fresh := newHand()
		if err := fresh.save(a.dir); err != nil {
			return errors.New("No se pudieron borrar las puntuaciones.")
		}
		s.Hand = fresh
		if strings.HasPrefix(s.Last, "feel/") {
			s.Last = ""
		}
		return nil
	}
	if strings.HasPrefix(name, "rate/") {
		return s.Hand.rate(a.dir, name)
	}
	id := ""
	if name == "scan-default" {
		id = "default"
		name = "scan"
	}
	if raw, ok := strings.CutPrefix(name, "scan/"); ok {
		i, err := strconv.Atoi(raw)
		if err != nil || i < 0 || i >= len(s.AudioChoices) {
			return errors.New("Volvé a detectar las salidas de audio.")
		}
		id = s.AudioChoices[i].ID
		name = "scan"
	}
	op, slot := scanOp, name
	var expected device
	if name != "scan" {
		op = measureOp
		if path, ok := strings.CutPrefix(name, "feel/"); ok {
			k, id, _ := strings.Cut(path, "/")
			slot, op = k, operation("feel/"+id)
			if len(op.blocks()) == 0 {
				return errors.New("Bloque desconocido.")
			}
		}
		if k, ok := strings.CutPrefix(name, "continuity/"); ok {
			slot, op = k, continuityOp
		}
		if (op != continuityOp && slotVersion(slot) == "") || s.Found == nil {
			return errors.New("Detectá el mando antes de iniciar la prueba.")
		}
		expected = *s.Found
		id = expected.Endpoint
		if op == continuityOp {
			if err := s.Continuity.accepts(slot, expected); err != nil {
				return err
			}
		} else if op == measureOp {
			if e := validateDevice(slot, expected); e != nil {
				return e
			}
			if _, ok := s.Results["usb"]; !ok && slot != "usb" {
				return errors.New("Primero medí la referencia con el cable directo.")
			}
			for k, r := range s.Results {
				if k != slot {
					if e := compatible(expected, r.Device); e != nil {
						return e
					}
				}
			}
		} else if e := s.Hand.accepts(slot, expected); e != nil {
			return e
		}
	}
	s.AudioChoices = nil
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), audioChoiceKey{}, id))
	a.cancel = cancel
	s.Busy = name
	s.Error = ""
	s.Last = ""
	s.Seconds = 0
	s.Found = nil
	go func() {
		defer cancel()
		log.Printf("Inicio %s", name)
		info, x, err := a.drive(ctx, op, func(d device) error {
			if op != scanOp && d != expected {
				return errors.New("Cambió el dispositivo o algún ajuste. Detectá el mando de nuevo.")
			}
			return nil
		}, func(t float64) {
			a.mu.Lock()
			s.Seconds = t
			a.mu.Unlock()
		})
		var r result
		var run continuityRun
		if err == nil && op == continuityOp {
			run, err = analyseContinuity(info, x)
			run.At = time.Now().UTC().Format(time.RFC3339)
		} else if err == nil && op == measureOp {
			r, err = analyse(info, x)
			r.At = time.Now().UTC().Format(time.RFC3339)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cancel = nil
		s.Busy = ""
		if ctx.Err() != nil {
			s.Error = "Prueba cancelada. Se conservaron las mediciones anteriores."
			return
		}
		if err != nil {
			log.Printf("Error en %s. %v", name, err)
			s.Error = err.Error()
			if op == scanOp && info.Options != "" {
				var choices []audioChoice
				if json.Unmarshal([]byte(info.Options), &choices) == nil {
					s.AudioChoices = choices
				}
			}
			return
		}
		s.Found = &info
		s.Last = name
		if op == continuityOp {
			if err := s.Continuity.complete(a.dir, slot, run); err != nil {
				log.Printf("Error guardando Continuidad. %v", err)
				s.Error = "La pasada solo está en memoria. Descargá el ZIP antes de desconectar o salir."
				return
			}
		} else if op == measureOp {
			s.Results[name] = r
			if err := a.saveLocked(); err != nil {
				log.Printf("No se pudo guardar la sesión. %v", err)
				s.Unsaved = true
				s.Error = "La medición solo está en memoria. Descargá el ZIP antes de desconectar o salir."
				return
			}
			s.Unsaved = false
		} else if op != scanOp {
			s.Hand.complete(a.dir, slot, info, op)
		}
		log.Printf("Completado %s", name)
	}()
	return nil
}

func export(dst io.Writer, s status) error {
	z := zip.NewWriter(dst)
	f, e := z.Create("resultados.json")
	if e != nil {
		return e
	}
	data := map[string]interface{}{"protocol": "DS5 Haptics Lab 1", "tones": tones, "seconds": total, "lead": lead, "step": step, "drive": drive, "results": s.Results}
	if e = json.NewEncoder(f).Encode(data); e != nil {
		return e
	}
	file, e := z.Create("resumen.csv")
	if e != nil {
		return e
	}
	c := csv.NewWriter(file)
	c.Write([]string{"conexion", "version", "lado", "Hz", "pico_PCM", "amplitud_RMS", "umbral", "estado", "rep1", "rep2", "rep3", "lecturas_hz", "repetidas"})
	n := func(f float64) string { return strconv.FormatFloat(f, 'f', 5, 64) }
	for _, k := range slots {
		r, ok := s.Results[k]
		if !ok {
			continue
		}
		for i, v := range r.Values {
			t := tones[i]
			c.Write([]string{k, r.Device.Version, t.Side, strconv.Itoa(t.Hz), strconv.Itoa(t.Peak), n(v.Amplitude), n(v.Limit), v.Status, n(v.Reps[0]), n(v.Reps[1]), n(v.Reps[2]), n(r.Hz), strconv.Itoa(r.Repeated)})
		}
	}
	c.Flush()
	if e = c.Error(); e != nil {
		return e
	}
	for _, k := range slots {
		r, ok := s.Results[k]
		if !ok {
			continue
		}
		f, e = z.Create(k + "-imu.csv")
		if e != nil {
			return e
		}
		c = csv.NewWriter(f)
		c.Write([]string{"segundos_pc", "tick_3MHz", "accel_x", "accel_y", "accel_z"})
		for _, p := range r.Samples {
			c.Write([]string{n(p.T), strconv.FormatUint(uint64(p.Tick), 10), strconv.Itoa(int(p.XYZ[0])), strconv.Itoa(int(p.XYZ[1])), strconv.Itoa(int(p.XYZ[2]))})
		}
		c.Flush()
		if e = c.Error(); e != nil {
			return e
		}
	}
	return z.Close()
}

func (a *app) handler(host, base string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || !strings.HasPrefix(r.URL.Path, base) {
			http.NotFound(w, r)
			return
		}
		a.active.Store(time.Now().Unix())
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		route := strings.TrimPrefix(r.URL.Path, base)
		if r.Method == "POST" {
			if r.Header.Get("Origin") != "http://"+host || r.Header.Get("X-DS5-Lab") != "1" {
				http.Error(w, "Origen inválido", 403)
				return
			}
			if e := a.action(route); e != nil {
				http.Error(w, e.Error(), 409)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.Method != "GET" {
			http.Error(w, "Método inválido", 405)
			return
		}
		switch route {
		case "", "continuidad.js", "frecuencia.js", "app.js", "app.css", "icon.svg":
			if route == "" {
				route = "index.html"
			}
			h.Set("Content-Type", map[string]string{"continuidad.js": "text/javascript; charset=utf-8", "frecuencia.js": "text/javascript; charset=utf-8", "icon.svg": "image/svg+xml", "index.html": "text/html; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "app.css": "text/css; charset=utf-8"}[route])
			b, e := assets.ReadFile("web/" + route)
			if e != nil {
				http.NotFound(w, r)
				return
			}
			w.Write(b)
		case "ping":
			w.WriteHeader(204)
		case "state":
			h.Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(struct {
				status
				Tones              [len(tones)]tone
				Total, Lead, Step  float64
				Patterns           [len(patterns)]pattern
				HoldLead, HoldStep int
			}{a.snapshot(false), tones, total, lead, step, patterns, holdLead, holdStep})
		case "continuidad.zip":
			s := a.snapshot(true)
			if len(s.Continuity.Runs) == 0 || s.Busy != "" {
				http.Error(w, "Esperá a que termine una pasada de Continuidad.", 409)
				return
			}
			h.Set("Content-Type", "application/zip")
			h.Set("Content-Disposition", `attachment; filename="DualSense-continuidad.zip"`)
			if err := s.Continuity.export(w); err != nil {
				log.Print(err)
			}
		case "frecuencia.zip":
			s := a.snapshot(true)
			if s.Busy != "" || s.Sweep.count() == 0 {
				http.Error(w, "Esperá a que termine el barrido.", 409)
				return
			}
			h.Set("Content-Type", "application/zip")
			h.Set("Content-Disposition", `attachment; filename="DualSense-frecuencia.zip"`)
			if err := s.Sweep.export(w); err != nil {
				log.Print(err)
			}
		case "subjetiva.csv":
			s := a.snapshot(false)
			if len(s.Hand.Runs) == 0 || s.Busy != "" {
				http.Error(w, "Todavía no hay una prueba subjetiva disponible.", 409)
				return
			}
			h.Set("Content-Type", "text/csv; charset=utf-8")
			h.Set("Content-Disposition", `attachment; filename="DualSense-subjetiva.csv"`)
			if e := s.Hand.export(w); e != nil {
				log.Print(e)
			}
		case "export":
			s := a.snapshot(true)
			if len(s.Results) == 0 || s.Busy != "" {
				http.Error(w, "No hay una prueba terminada disponible.", 409)
				return
			}
			h.Set("Content-Type", "application/zip")
			h.Set("Content-Disposition", `attachment; filename="DualSense-mediciones.zip"`)
			if e := export(w, s); e != nil {
				log.Print(e)
			}
		default:
			http.NotFound(w, r)
		}
	})
}

func runAt(d driver, dir string) error {
	a, err := restoreApp(d, dir)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	var id [20]byte
	if _, err = rand.Read(id[:]); err != nil {
		return err
	}
	return a.serve(l, "/"+hex.EncodeToString(id[:])+"/")
}
