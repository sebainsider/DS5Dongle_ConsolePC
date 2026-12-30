package main

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"sort"
)

const (
	continuityOp      operation = "continuity"
	continuitySeconds           = 40
	carrierHz                   = 70
	carrierPeak                 = 6000
	carrierStart                = 2.0
	carrierEnd                  = 39.0
	beepHz                      = 1000
	beepPeak                    = 1400
	beepMS                      = 90
	controlLead                 = 1.6
	minPairs                    = 6
)

// 4616 ms advances 384 samples modulo a double packet (1024), covering
// eight distinct nominal positions. 1600 ms is exactly 75 such packets.
// The silent control is also clear of the previous 2 s speaker hangover.
var onsets = func() (v [8]float64) {
	for i := range v {
		v[i] = float64(5400+4616*i) / 1000
	}
	return
}()

func continuityPCM() []int16 {
	pcm := make([]int16, continuitySeconds*rate*4)
	tone := func(start, n, ramp, hz, peak int, front bool) {
		for j := range n {
			edge := float64(min(j, n-1-j, ramp)) / float64(ramp)
			env := .5 - .5*math.Cos(math.Pi*edge)
			v := int16(math.Round(float64(peak) * env * math.Sin(2*math.Pi*float64(hz*j)/rate)))
			i := (start + j) * 4
			if front {
				pcm[i], pcm[i+1] = v, v
			} else {
				pcm[i+2] = v
			}
		}
	}
	// One uninterrupted carrier, including throughout the speaker onsets.
	tone(carrierStart*rate, (carrierEnd-carrierStart)*rate, rate/40, carrierHz, carrierPeak, false)
	for _, t := range onsets {
		tone(int(math.Round(t*rate)), beepMS*rate/1000, rate/200, beepHz, beepPeak, true)
	}
	return pcm
}

type continuityEvent struct {
	At, ControlAt                          float64
	Drop, ControlDrop, Phase, ControlPhase float64
	Valid                                  bool
	Reason                                 string
}
type continuityRun struct {
	Device                                         device
	At                                             string
	Hz, Rest                                       float64
	Repeated, Valid                                int
	Drop, ControlDrop, Excess, Phase, ControlPhase float64
	StartEdge, EndEdge                             float64
	Events                                         [len(onsets)]continuityEvent
	Samples                                        []sample `json:",omitempty"`
}

func median(x []float64) float64 {
	sort.Float64s(x)
	return (x[(len(x)-1)/2] + x[len(x)/2]) / 2
}

// The PC starts capture before WASAPI playback, and the actual audio path
// has its own buffering. Locate each edge on the controller clock instead
// of assuming the nominal WASAPI capacity is the playback delay.
func carrierEdge(a []sample, t, level float64, rising bool) (float64, bool) {
	count := 0
	for i := -50; i <= 100; i++ {
		at := t + float64(i)*.004
		f, ok := fitTone(window(a, at-.03, at+.03), carrierHz, a[0].Tick)
		if !ok || (f.amp >= level/2) != rising {
			count = 0
			continue
		}
		count++
		if count == 4 {
			return at - .012, true
		}
	}
	return 0, false
}

func continuityWindow(a []sample, t float64, gravity [3]float64, floor float64) (drop, phase float64, reason string) {
	// Reject gaps in the sensor, not just low amplitudes. Never interpolate
	// a missing report into a mechanical dropout.
	w := window(a, t-.34, t+.40)
	if len(w) < 148 || w[0].T > t-.325 || w[len(w)-1].T < t+.385 {
		return 0, 0, "Pocas lecturas"
	}
	for j := 1; j < len(w); j++ {
		if w[j].Tick-w[j-1].Tick > 36000 {
			return 0, 0, "Hueco del sensor mayor a 12 ms"
		}
	}
	origin := w[0].Tick
	before, after := window(w, t-.32, t-.08), window(w, t+.15, t+.39)
	for _, part := range [][]sample{before, after} {
		center, _ := moment(part)
		for k, g := range gravity {
			if math.Abs(center[k]-g) > 350 {
				return 0, 0, "Cambió la posición"
			}
		}
	}
	ref, ok1 := fitTone(before, carrierHz, origin)
	post, ok2 := fitTone(after, carrierHz, origin)
	if !ok1 || !ok2 || ref.amp <= max(floor, ref.floor*2) || post.amp <= max(floor, post.floor*2) {
		return 0, 0, "Señal de referencia débil o inestable"
	}
	// Compare the phase of the three-axis response, weighting stronger
	// axes more. This also catches phase jumps with little change in RMS.
	var dot complex128
	for k, z := range ref.axis {
		dot += cmplx.Conj(z) * post.axis[k]
	}
	if cmplx.Abs(dot) < 2*ref.amp*post.amp*.75 {
		return 0, 0, "Dirección de vibración inestable"
	}
	phase = math.Abs(cmplx.Phase(dot)) * 180 / math.Pi
	low := ref.amp
	for i := -10; i <= 45; i++ {
		center := t + float64(i)*.004
		v, ok := fitTone(window(w, center-.018, center+.018), carrierHz, origin)
		if !ok {
			return 0, 0, "Ventana sin suficientes muestras"
		}
		low = min(low, v.amp)
	}
	return 100 * (1 - low/ref.amp), phase, ""
}

func analyseContinuity(d device, raw []sample) (continuityRun, error) {
	r := continuityRun{Device: d}
	a := make([]sample, 0, len(raw))
	for _, p := range raw {
		if !(p.T >= 0 && p.T <= continuitySeconds+1) || (len(a) > 0 && p.T < a[len(a)-1].T) {
			return r, errors.New("Tiempo de captura inválido. Repetí la prueba.")
		}
		if len(a) > 0 {
			dt := p.Tick - a[len(a)-1].Tick // uint32 also handles a clock wrap
			if dt == 0 {
				r.Repeated++
				continue
			}
			if dt > 750000 {
				return r, errors.New("Se interrumpió el sensor. Acercá el mando al dongle y repetí.")
			}
		}
		a = append(a, p)
	}
	if len(a) < continuitySeconds*200 || a[0].T > .25 || a[len(a)-1].T < continuitySeconds-.35 {
		return r, errors.New("Faltan lecturas del acelerómetro. Acercá el mando al dongle, cerrá Steam y volvé a medir.")
	}
	duration := float64(a[len(a)-1].Tick-a[0].Tick) / 3e6
	if math.Abs(duration-(a[len(a)-1].T-a[0].T)) > .2 {
		return r, errors.New("El reloj del sensor se desvió demasiado. Volvé a medir.")
	}
	r.Hz = float64(len(a)-1) / duration
	// Preserve unique reports with unmodified host times for offline analysis.
	r.Samples = append([]sample(nil), a...)
	for i := range a {
		a[i].T = float64(a[i].Tick-a[0].Tick) / 3e6
	}
	idle := window(a, .35, 1.75)
	gravity, rest := moment(idle)
	r.Rest = rest
	if len(idle) < 240 || rest > 150 {
		return r, errors.New("Reposo inestable. Apoyá el mando en una superficie firme y dejalo quieto.")
	}
	quiet, ok := fitTone(idle, carrierHz, a[0].Tick)
	floor := max(2, 3*quiet.amp, 2*quiet.floor)
	first, fok := fitTone(window(a, 2.6, 3.2), carrierHz, a[0].Tick)
	last, lok := fitTone(window(a, 38.25, 38.85), carrierHz, a[0].Tick)
	if !ok || !fok || !lok || first.amp <= max(floor, first.floor*2) || last.amp <= max(floor, last.floor*2) {
		return r, errors.New("No se detectó vibración sostenida a 70 Hz. Comprobá la salida del DualSense, el volumen y la posición del mando.")
	}
	r.StartEdge, fok = carrierEdge(a, carrierStart, first.amp, true)
	r.EndEdge, lok = carrierEdge(a, carrierEnd, last.amp, false)
	if !fok || !lok || math.Abs((r.EndEdge-r.StartEdge)-(carrierEnd-carrierStart)) > .16 {
		return r, errors.New("No se pudo alinear la vibración con el audio. Dejá quieto el mando y repetí.")
	}
	align := func(t float64) float64 {
		return r.StartEdge + (t-carrierStart)*(r.EndEdge-r.StartEdge)/(carrierEnd-carrierStart)
	}
	var drops, controls, excess, phases, controlPhases []float64
	var issue string
	for i, t := range onsets {
		e := &r.Events[i]
		e.At, e.ControlAt = t, t-controlLead
		var onErr, ctlErr string
		e.Drop, e.Phase, onErr = continuityWindow(a, align(t), gravity, floor)
		e.ControlDrop, e.ControlPhase, ctlErr = continuityWindow(a, align(e.ControlAt), gravity, floor)
		if onErr != "" || ctlErr != "" {
			if onErr != "" {
				e.Reason = "Con sonido · " + onErr
				issue = onErr
			}
			if ctlErr != "" {
				if onErr != "" {
					e.Reason += " / "
				}
				e.Reason += "Control · " + ctlErr
				issue = ctlErr
			}
			continue
		}
		e.Valid = true
		r.Valid++
		drops = append(drops, e.Drop)
		controls = append(controls, e.ControlDrop)
		excess = append(excess, e.Drop-e.ControlDrop)
		phases = append(phases, e.Phase)
		controlPhases = append(controlPhases, e.ControlPhase)
	}
	if r.Valid < minPairs {
		return r, fmt.Errorf("Solo %d de 8 pares válidos. %s. Acercá el mando al dongle y repetí sin moverlo.", r.Valid, issue)
	}
	r.Drop, r.ControlDrop, r.Excess = median(drops), median(controls), median(excess)
	r.Phase, r.ControlPhase = median(phases), median(controlPhases)
	return r, nil
}
