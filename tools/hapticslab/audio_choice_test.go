package main

import (
	"context"
	"errors"
	"testing"
)

func TestChooseOutput(t *testing.T) {
	d := func(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
		id, _ := ctx.Value(audioChoiceKey{}).(string)
		if id != "second" {
			return device{Options: `[{"ID":"first","Name":"A"},{"ID":"second","Name":"B"}]`}, nil, errors.New("ambiguous")
		}
		v := device{Version: "USB", Audio: "B", Endpoint: id}
		return v, nil, check(v)
	}
	a := newApp(d)
	if a.action("scan") != nil {
		t.Fatal("scan")
	}
	waitError(t, a)
	if len(a.snapshot(false).AudioChoices) != 2 || a.action("scan/2") == nil {
		t.Fatal("choices")
	}
	stepThrough(t, a, "scan/1", "feel/usb/soft")
	if a.snapshot(false).Found.Endpoint != "second" {
		t.Fatal("lost selection")
	}
}
