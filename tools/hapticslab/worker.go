package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"time"
)

// Every scan or capture runs in its own process. The HTTP server never loads
// the device interfaces and stays usable even if a native driver terminates
// the worker. The parent approves the device before the worker can play audio.
type audioChoiceKey struct{}

type deviceMsg struct {
	Type    string
	Device  device   `json:",omitempty"`
	Seconds float64  `json:",omitempty"`
	Samples []sample `json:",omitempty"`
	Error   string   `json:",omitempty"`
}

func serveDevice(in io.Reader, out io.Writer, d driver) error {
	dec, enc := json.NewDecoder(in), json.NewEncoder(out)
	var op operation
	if err := dec.Decode(&op); err != nil {
		return err
	}
	if op != scanOp && op.seconds() == 0 {
		return errors.New("operación desconocida")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var last float64
	info, samples, err := d(ctx, op, func(dev device) error {
		if e := enc.Encode(deviceMsg{Type: "check", Device: dev}); e != nil {
			return e
		}
		var allow bool
		if e := dec.Decode(&allow); e != nil {
			return e
		}
		if !allow {
			return errors.New("Cambió el dispositivo. Volvé a detectarlo.")
		}
		return nil
	}, func(t float64) {
		if t-last < .15 {
			return
		}
		last = t
		if enc.Encode(deviceMsg{Type: "progress", Seconds: t}) != nil {
			cancel()
		}
	})
	final := deviceMsg{Type: "done", Device: info, Samples: samples}
	if err != nil {
		final.Error = err.Error()
		final.Samples = nil
	}
	return enc.Encode(final)
}

func isolated(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
	exe, err := os.Executable()
	if err != nil {
		return device{}, nil, err
	}
	timeout := 15 * time.Second
	timeout += time.Duration(op.seconds()) * time.Second
	child, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(child, exe, "--device")
	id, _ := ctx.Value(audioChoiceKey{}).(string)
	cmd.Env = append(os.Environ(), "DS5_LAB_ENDPOINT="+id)
	return runChild(child, cmd, op, check, update)
}

func runChild(ctx context.Context, cmd *exec.Cmd, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return device{}, nil, err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return device{}, nil, err
	}
	defer stdout.Close()
	cmd.Stderr = log.Writer()
	if err = cmd.Start(); err != nil {
		return device{}, nil, fmt.Errorf("No se pudo abrir el proceso del mando. %w", err)
	}
	enc, dec := json.NewEncoder(stdin), json.NewDecoder(stdout)
	err = enc.Encode(op)
	var answer deviceMsg
	var refused error
	var checked bool
	for err == nil {
		var msg deviceMsg
		if err = dec.Decode(&msg); err != nil {
			break
		}
		if msg.Type == "done" {
			answer = msg
			break
		}
		switch msg.Type {
		case "check":
			refused = check(msg.Device)
			checked = refused == nil
			err = enc.Encode(checked)
		case "progress":
			update(msg.Seconds)
		default:
			err = errors.New("mensaje inesperado del proceso del mando")
		}
	}
	stdin.Close()
	if err != nil {
		stdout.Close()
	}
	exit := cmd.Wait()
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return device{}, nil, errors.New("El mando tardó demasiado en responder. Verificá la conexión y pulsá Detectar mando.")
	case ctx.Err() != nil:
		return device{}, nil, ctx.Err()
	case refused != nil:
		return device{}, nil, refused
	case exit != nil || err != nil:
		log.Printf("Proceso del mando interrumpido. Salida %v. Lectura %v.", exit, err)
		return device{}, nil, errors.New("Se interrumpió la conexión con el mando. Esperá a que Windows lo reconozca y pulsá Detectar mando. Las pruebas anteriores se conservan.")
	case answer.Error != "":
		return answer.Device, nil, errors.New(answer.Error)
	case !checked:
		return device{}, nil, errors.New("No se pudo validar el mando.")
	}
	return answer.Device, answer.Samples, nil
}
