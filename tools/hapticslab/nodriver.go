//go:build !windows || !amd64

package main

import (
	"context"
	"errors"
)

func hardware(context.Context, operation, func(device) error, func(float64)) (device, []sample, error) {
	return device{}, nil, errors.New("Para medir usá la versión Windows x64.")
}
func openBrowser(string) error       { return nil }
func showError(msg string)           { println(msg) }
func acquire(string) (func(), error) { return func() {}, nil }
