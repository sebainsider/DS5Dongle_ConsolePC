package main

import (
	"math"
	"strings"
)

// Operations are sent to the isolated device process. It only accepts the
// built-in sequences, never user-specified amplitudes or arbitrary PCM.
type operation string

const (
	scanOp    operation = "scan"
	measureOp operation = "measure"
	holdLead            = 2
	holdStep            = 4
)

type pattern struct {
	ID, Name, Hint string
	Hz             int
	Peaks          [3]int
}

// Keep protocol 1 stable so saved ratings refer to exactly the same pulses.
var patterns = [...]pattern{
	{"soft", "Muy suave", "¿Distinguís los tres pulsos?", 80, [3]int{200, 500, 1000}},
	{"medium", "Media", "Tres pasos de intensidad creciente", 80, [3]int{2000, 4000, 6000}},
	{"strong", "Fuerte", "Tres pasos hasta el nivel más alto", 80, [3]int{10000, 16000, 24000}},
	{"low", "Frecuencia baja", "Tres pulsos iguales y espaciados", 45, [3]int{6000, 6000, 6000}},
	{"high", "Frecuencia alta", "Mismo nivel que a 45 Hz", 160, [3]int{6000, 6000, 6000}},
	{"hits", "Impactos", "Izquierda, derecha y ambas manos", 70, [3]int{16000, 16000, 16000}},
}

func patternIndex(id string) int {
	for i, p := range patterns {
		if p.ID == id {
			return i
		}
	}
	return -1
}
func (op operation) blocks() []pattern {
	id, ok := strings.CutPrefix(string(op), "feel/")
	if !ok {
		return nil
	}
	if id == "all" {
		return patterns[:]
	}
	i := patternIndex(id)
	if i < 0 {
		return nil
	}
	return patterns[i : i+1]
}

func (op operation) seconds() int {
	if op == continuityOp {
		return continuitySeconds
	}
	if op == measureOp || op.frequency() != 0 {
		return total
	}
	if blocks := op.blocks(); len(blocks) > 0 {
		return holdLead + len(blocks)*holdStep
	}
	return 0
}

// Outside the continuity test, front L/R stay silent. Timings, envelopes and routing are identical for
// cable and dongle, independent of UI polling and of any sensor readings.
func (op operation) pcm() []int16 {
	if op == continuityOp {
		return continuityPCM()
	}
	if op == measureOp {
		return stimulus()
	}
	if hz := op.frequency(); hz != 0 {
		return pulseTrain(frequencyTones(hz))
	}
	pcm := make([]int16, op.seconds()*rate*4)
	for i, p := range op.blocks() {
		for pulse, peak := range p.Peaks {
			start := (holdLead+i*holdStep)*rate + rate/10 + pulse*rate*12/10
			n, attack := rate*7/10, rate/40
			hit := p.ID == "hits"
			if hit {
				n, attack = rate*4/10, rate*8/1000
			}
			for j := 0; j < n; j++ {
				t := float64(j) / rate
				edge := math.Min(1, math.Min(float64(j)/float64(attack), float64(n-1-j)/(rate*.025)))
				env := .5 - .5*math.Cos(math.Pi*edge)
				if hit && j > attack {
					env *= math.Exp(-float64(j-attack) / (rate * .080))
				}
				v := int16(math.Round(float64(peak) * env * math.Sin(2*math.Pi*float64(p.Hz)*t)))
				base := (start + j) * 4
				if !hit || pulse != 1 {
					pcm[base+2] = v
				}
				if !hit || pulse != 0 {
					pcm[base+3] = v
				}
			}
		}
	}
	return pcm
}
