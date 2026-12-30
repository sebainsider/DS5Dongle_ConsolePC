package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	rate    = 48000
	repeats = 3
	lead    = 2.0
	step    = 1.4
	drive   = 1.05
	total   = 36.0 // lead + repeats * len(tones) * step + 0.4
)

type tone struct {
	Side     string
	Hz, Peak int
}

// Never sum the actuators. A node in the shell can hide their combined response.
var tones = [...]tone{
	{"L", 80, 6000}, {"R", 80, 6000}, {"L", 80, 200}, {"R", 80, 200},
	{"L", 80, 500}, {"L", 80, 1600}, {"L", 45, 4000}, {"L", 100, 4000},
}

type device struct {
	Model, Version, Audio    string
	Endpoint                 string `json:",omitempty"`
	Options                  string `json:",omitempty"`
	Gain                     float64
	Poll, Buffer, Packet     int
	Speaker, Mic, LockVolume int
	SpeakerGain              float64
}
type sample struct {
	T    float64 // seconds since the capture began, monotonic host clock
	Tick uint32  // controller clock, 3 MHz
	XYZ  [3]int16
	// Tentative HapticLowPassFilter status. Missing in pre-1.6 recordings.
	LPF *uint8 `json:",omitempty"`
}

func decode(buf []byte) (sample, bool) {
	if len(buf) < 64 || buf[0] != 1 {
		return sample{}, false
	}
	var s sample
	for i := range s.XYZ {
		s.XYZ[i] = int16(binary.LittleEndian.Uint16(buf[22+i*2:]))
	}
	s.Tick = binary.LittleEndian.Uint32(buf[28:])
	// Report ID precedes the payload. Input byte 54, bit 1 in src/utils.h.
	bit := (buf[55] >> 1) & 1
	s.LPF = &bit
	return s, true
}

// The bridge and the wired controller share Sony's VID/PID. A response to
// either bridge report rules out the cable fallback, even if the other fails.
func identifyDevice(feature func(byte) []byte, confirmCable func() error) (device, error) {
	version, config := feature(0xf8), feature(0xf7)
	if version == nil && config == nil {
		if err := confirmCable(); err != nil {
			return device{}, err
		}
		return device{Version: "USB"}, nil
	}
	if len(version) < 2 || version[0] != 0xf8 || version[1] == 0 {
		return device{}, errors.New("No pude leer la versión del dongle. Cerrá el configurador y reconectalo.")
	}
	v := strings.TrimRight(string(version[1:]), "\x00")
	switch v {
	case "71546bd", "71546bd-h1", "64564a4", "64564a4-h2":
		return parseSettings(v, config)
	default:
		return device{}, fmt.Errorf("El firmware %q del dongle no es compatible con esta versión de Haptics Lab.", v)
	}
}

func parseSettings(v string, b []byte) (device, error) {
	if len(b) < 24 || b[0] != 0xf7 || b[1] != 5 {
		return device{}, errors.New("No se pudo leer el protocolo v5 del dongle. Reconectalo y cerrá el configurador.")
	}
	// Packed Config_body in src/config.h starts immediately after ID 0xf7.
	d := device{
		Version: v, Gain: float64(math.Float32frombits(binary.LittleEndian.Uint32(b[2:]))),
		SpeakerGain: float64(b[8]), Poll: int(b[11]), Buffer: int(b[12]),
		Mic: int(b[16]), Speaker: int(b[17]), LockVolume: int(b[20]), Packet: int(b[23]),
	}
	if !(d.Gain >= 1 && d.Gain <= 2) || d.Poll > 3 || d.Buffer < 16 || d.Buffer > 128 || d.Packet > 1 ||
		d.SpeakerGain > 7 || d.Mic > 3 || d.Speaker > 3 || d.LockVolume > 2 {
		return device{}, errors.New("Configuración del dongle inválida. Revisá los ajustes de audio.")
	}
	return d, nil
}
func slotVersion(k string) string {
	switch k {
	case "usb":
		return "USB"
	case "stable":
		return "71546bd"
	case "h1":
		return "71546bd-h1"
	}
	return ""
}
func validateDevice(slot string, d device) error {
	if d.Version != slotVersion(slot) || d.Version == "" {
		return fmt.Errorf("Detecté %s. Para esta prueba conectá %s y volvé a detectar.", d.Version, slotVersion(slot))
	}
	if slot != "usb" && d.Gain != 1 {
		return errors.New("Ajustá Haptics gain a 1,0 en la web, guardá el cambio y volvé a detectar.")
	}
	return nil
}
func compatible(d, prev device) error {
	if d.Model != prev.Model {
		return errors.New("El modelo cambió. Usá el mismo DualSense en las tres pruebas.")
	}
	if prev.Version != "USB" && d.Version != "USB" && (d.Buffer != prev.Buffer || d.Packet != prev.Packet || d.Poll != prev.Poll || d.Gain != prev.Gain) {
		return errors.New("Los ajustes del dongle difieren. Igualá ganancia, polling, búfer y modo de paquete o iniciá una serie nueva.")
	}
	return nil
}

func stimulus() []int16 { return pulseTrain(tones) }

func pulseTrain(tones [8]tone) []int16 {
	pcm := make([]int16, int(total*rate)*4)
	for i := 0; i < len(tones)*repeats; i++ {
		t := tones[i%len(tones)]
		ch := 2
		if t.Side == "R" {
			ch = 3
		}
		begin := int(lead*rate) + i*int(step*rate)
		n := int(drive * rate)
		for j := 0; j < n; j++ {
			f := float64(j) / rate
			edge := math.Min(1, float64(min(j, n-1-j))/(0.025*rate))
			env := 0.5 - 0.5*math.Cos(math.Pi*edge)
			pcm[(begin+j)*4+ch] = int16(math.Round(float64(t.Peak) * env * math.Sin(2*math.Pi*float64(t.Hz)*f)))
		}
	}
	return pcm
}

type reading struct {
	Amplitude, Limit, Range float64
	Status                  string
	Reps                    [repeats]float64
}
type result struct {
	Device    device
	At        string
	Hz, Rest  float64
	Repeated  int
	LPFCounts [2]int
	Values    [len(tones)]reading
	Samples   []sample `json:",omitempty"`
}

func window(a []sample, lo, hi float64) []sample {
	i := sort.Search(len(a), func(i int) bool { return a[i].T >= lo })
	j := sort.Search(len(a), func(i int) bool { return a[i].T >= hi })
	return a[i:j]
}
func moment(a []sample) (mean [3]float64, noise float64) {
	n := float64(len(a))
	for _, s := range a {
		for k, x := range s.XYZ {
			mean[k] += float64(x) / n
		}
	}
	for _, s := range a {
		for k, x := range s.XYZ {
			v := float64(x) - mean[k]
			noise += v * v / n
		}
	}
	return mean, math.Sqrt(noise)
}

// Least squares at the known frequency using sensor time. Include a separate
// offset per axis (gravity). Never calculate a spectrum of the vector norm.
func fit(a []sample, hz int) (amp, errFloor float64, ok bool) {
	n := float64(len(a))
	if n < 100 {
		return
	}
	span := float64(a[len(a)-1].Tick-a[0].Tick) / 3e6
	if span < .52 || span > .72 || (n-1)/span < 2.15*float64(hz) {
		return
	}
	for j := 1; j < len(a); j++ {
		if a[j].Tick-a[j-1].Tick > 120000 {
			return
		}
	}
	f, ok := fitTone(a, hz, a[0].Tick)
	return f.amp, f.floor, ok
}

type toneFit struct {
	amp, floor float64
	axis       [3]complex128
}

// The legacy bench and the continuity test use the same sinusoidal model.
// A common time origin keeps phase comparable across disjoint windows.
func fitTone(a []sample, hz int, origin uint32) (f toneFit, ok bool) {
	if len(a) < 6 {
		return
	}
	n := float64(len(a))
	mean, noise := moment(a)
	var c, s, cc, ss, cs float64
	var xc, xs [3]float64
	for _, p := range a {
		v, u := math.Sincos(2 * math.Pi * float64(hz) * float64(p.Tick-origin) / 3e6)
		c += u
		s += v
		cc += u * u
		ss += v * v
		cs += u * v
		for k, x := range p.XYZ {
			d := float64(x) - mean[k]
			xc[k] += d * u
			xs[k] += d * v
		}
	}
	cc -= c * c / n
	ss -= s * s / n
	cs -= c * s / n
	det := cc*ss - cs*cs
	if det < .04*n*n {
		return
	}
	var energy, explained float64
	for k := range xc {
		ac := (xc[k]*ss - xs[k]*cs) / det
		as := (xs[k]*cc - xc[k]*cs) / det
		f.axis[k] = complex(ac, -as)
		energy += (ac*ac + as*as) / 2
		explained += (ac*xc[k] + as*xs[k]) / n
	}
	f.amp = math.Sqrt(energy)
	f.floor = 4 * math.Sqrt(math.Max(0, noise*noise-explained)/n)
	return f, true
}
func analyse(d device, raw []sample) (result, error) {
	return analyseTrain(d, raw, tones, true)
}
func analyseTrain(d device, raw []sample, tones [8]tone, requireControl bool) (result, error) {
	r := result{Device: d}
	a := make([]sample, 0, len(raw))
	for _, p := range raw {
		if p.T < 0 || p.T > total {
			continue
		}
		if len(a) > 0 {
			last := a[len(a)-1]
			if p.Tick == last.Tick {
				r.Repeated++
				continue
			}
			if p.T < last.T || p.Tick-last.Tick > 750000 {
				return r, errors.New("Se interrumpió la captura del sensor. Revisá el USB o acercá el dongle.")
			}
		}
		if p.LPF != nil && *p.LPF <= 1 {
			r.LPFCounts[*p.LPF]++
		}
		a = append(a, p)
	}
	if len(a) < int(160*total) || a[0].T > .25 || a[len(a)-1].T < total-.35 {
		return r, errors.New("Faltan lecturas del acelerómetro. Cerrá Steam y DSX, reconectá y repetí.")
	}
	elapsed := a[len(a)-1].T - a[0].T
	r.Hz = float64(len(a)-1) / elapsed
	if math.Abs(float64(a[len(a)-1].Tick-a[0].Tick)/3e6-elapsed) > .2 {
		return r, errors.New("El reloj del sensor no coincide con la duración. Repetí con una conexión estable.")
	}
	idle := window(a, .35, 1.85)
	if len(idle) < 220 {
		return r, errors.New("Faltan muestras de reposo.")
	}
	gravity, noise := moment(idle)
	r.Rest = noise
	if noise > 150 {
		return r, errors.New("Hubo demasiado movimiento durante el reposo. Dejá el mando quieto y repetí.")
	}
	for i, t := range tones {
		v := &r.Values[i]
		floor := 1.0
		for _, offset := range []float64{.4, 1.15} {
			a0, n0, ok := fit(window(a, offset, offset+.60), t.Hz)
			if ok {
				floor = max(floor, 2*a0, n0)
			}
		}
		for j := 0; j < repeats; j++ {
			start := lead + float64(j*len(tones)+i)*step
			w := window(a, start+.31, start+.91)
			x, lim, ok := fit(w, t.Hz)
			if !ok {
				v.Status = "incompleto"
				break
			}
			center, _ := moment(w)
			for k, g := range gravity {
				if math.Abs(g-center[k]) > 350 {
					return r, errors.New("El mando cambió de posición. Dejalo apoyado sin tocarlo durante toda la prueba.")
				}
			}
			v.Reps[j] = x
			floor = max(floor, lim)
		}
		if v.Status != "" {
			continue
		}
		sorted := v.Reps
		sort.Float64s(sorted[:])
		v.Amplitude = sorted[1]
		v.Range = sorted[2] - sorted[0]
		v.Limit = floor
		switch {
		case v.Amplitude <= floor:
			v.Status = "ruido"
		case v.Range > max(floor, .35*v.Amplitude):
			v.Status = "variable"
		default:
			v.Status = "ok"
		}
	}
	// Low-frequency response can genuinely fall below the IMU noise floor.
	// Only the 80 Hz control block must have two clearly detected actuators.
	if !requireControl {
		for _, v := range r.Values {
			if v.Status != "incompleto" {
				r.Samples = a
				return r, nil
			}
		}
		return r, errors.New("Bloque sin ventanas válidas. Revisá el USB y retomá la prueba.")
	}
	for _, v := range r.Values[:2] {
		if v.Status == "incompleto" {
			return r, errors.New("Muestreo insuficiente en los pulsos de control. Probá 500 Hz y acercá el mando.")
		}
		if v.Status == "ruido" {
			return r, errors.New("El sensor no detectó ambos pulsos de control. Revisá la salida de cuatro canales del mando, el volumen y la conexión.")
		}
		if v.Status != "ok" {
			return r, errors.New("Los pulsos de control variaron demasiado. Comprobá que el mando esté inmóvil y repetí.")
		}
	}
	r.Samples = a
	return r, nil
}
