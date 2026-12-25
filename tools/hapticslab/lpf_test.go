package main

import (
	"encoding/json"
	"testing"
)

func TestPassiveLPF(t *testing.T) {
	buf := make([]byte, 64)
	buf[0], buf[54], buf[56] = 1, 255, 255
	var samples []sample
	for _, b := range []byte{0xfd, 2, 255, 0} {
		buf[55] = b
		p, ok := decode(buf)
		if !ok {
			t.Fatal("invalid report")
		}
		samples = append(samples, p)
	}
	samples = append(samples, sample{}) // pre-1.6 JSON
	data, err := json.Marshal(samples)
	if err != nil {
		t.Fatal(err)
	}
	var got []sample
	if err = json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []uint8{0, 1, 1, 0} {
		if got[i].LPF == nil || *got[i].LPF != want {
			t.Fatalf("report %d", i)
		}
	}
	if got[4].LPF != nil {
		t.Fatal("legacy must remain unknown")
	}
	raw := synthetic(250, .1)
	old, e := analyse(device{}, raw)
	if e != nil || old.LPFCounts != [2]int{} {
		t.Fatal("old recording", e)
	}
	for i := range raw {
		raw[i].LPF = got[i%4].LPF
	}
	next, e := analyse(device{}, raw)
	if e != nil || next.LPFCounts != [2]int{4500, 4500} || old.Values != next.Values {
		t.Fatal("counts, duplicates or changed measurements", next.LPFCounts, e)
	}
}
