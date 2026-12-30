//go:build windows && amd64

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Core Audio, x64 ABI. Bind only the IMMDevice and WASAPI calls we use.
// All operations including Release run on the same COM-initialized thread.
type key struct {
	ID  windows.GUID
	PID uint32
}
type variant struct {
	Kind  uint16
	_     [3]uint16
	Data  unsafe.Pointer
	Extra uintptr
}
type object struct{ vt *[20]uintptr }

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return g
}

var (
	ole           = windows.NewLazySystemDLL("ole32.dll")
	createCOM     = ole.NewProc("CoCreateInstance")
	clearProp     = ole.NewProc("PropVariantClear")
	clsEnumerator = guid("BCDE0395-E52F-467C-8E3D-C4579291692E")
	iidEnumerator = guid("A95664D2-9614-4F35-A746-DE8DB63617E6")
	iidClient     = guid("1CB9AD4C-DBFA-4c32-B178-C2F568A703B2")
	iidRender     = guid("F294ACFC-3146-4483-A7BF-ADDCA7C260E2")
	friendly      = key{guid("a45c254e-df1c-4efd-8020-67d146a850e0"), 14}
	instKey       = key{guid("78c34fc8-104a-4aca-9ea4-524d52996e57"), 256}
	pcmSubtype    = guid("00000001-0000-0010-8000-00aa00389b71")
)

//go:uintptrescapes
func (o *object) call(index int, args ...uintptr) uint32 {
	v := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	r, _, _ := syscall.SyscallN(o.vt[index], v...)
	return uint32(r)
}
func (o *object) release() {
	if o != nil {
		o.call(2)
	}
}
func (o *object) property(k *key) string {
	var v variant
	if o.call(5, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(&v))) != 0 {
		return ""
	}
	defer clearProp.Call(uintptr(unsafe.Pointer(&v)))
	if v.Data == nil {
		return ""
	}
	switch v.Kind {
	case 31:
		return windows.UTF16PtrToString((*uint16)(v.Data))
	case 72:
		return (*windows.GUID)(v.Data).String()
	}
	return ""
}

type endpoint struct {
	obj         *object
	name, id    string
	exact, sony bool
}

func endpointID(dev *object) string {
	var raw *uint16
	if dev.call(5, uintptr(unsafe.Pointer(&raw))) != 0 || raw == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(raw))
	return windows.UTF16PtrToString(raw)
}

func selectAudio(p *pad) (*object, error) {
	for attempt := 0; ; attempt++ {
		p.info.Options = ""
		dev, err := lookupAudio(p)
		if err == nil || attempt == 4 || os.Getenv("DS5_LAB_ENDPOINT") != "" {
			return dev, err
		}
		time.Sleep(550 * time.Millisecond)
	}
}

func lookupAudio(p *pad) (*object, error) {
	var enumerator, list *object
	h, _, _ := createCOM.Call(uintptr(unsafe.Pointer(&clsEnumerator)), 0, 1, uintptr(unsafe.Pointer(&iidEnumerator)), uintptr(unsafe.Pointer(&enumerator)))
	if int32(h) < 0 || enumerator == nil {
		return nil, fmt.Errorf("Windows Audio no está disponible (%08x).", uint32(h))
	}
	defer enumerator.release()
	preferred := os.Getenv("DS5_LAB_ENDPOINT")
	// Resolve the multimedia default independently from property-based enumeration.
	var def *object
	defaultID := ""
	if enumerator.call(4, 0, 1, uintptr(unsafe.Pointer(&def))) == 0 && def != nil {
		defaultID = endpointID(def)
		if defaultID != "" && (preferred == "default" || preferred == defaultID) {
			var props *object
			if def.call(4, 0, uintptr(unsafe.Pointer(&props))) == 0 && props != nil {
				p.info.Audio = props.property(&friendly)
				props.release()
			}
			if p.info.Audio == "" {
				p.info.Audio = "Salida de Windows verificada por ID"
			}
			p.info.Endpoint = defaultID
			log.Printf("Salida predeterminada seleccionada %q", p.info.Audio)
			return def, nil
		}
		def.release()
	}
	if preferred == "default" {
		return nil, errors.New("No se pudo identificar la salida predeterminada. Volvé a detectar el mando.")
	}

	if enumerator.call(3, 0, 1, uintptr(unsafe.Pointer(&list))) != 0 || list == nil {
		return nil, errors.New("No se pudieron consultar las salidas de audio.")
	}
	defer list.release()
	var n uint32
	if list.call(3, uintptr(unsafe.Pointer(&n))) != 0 {
		return nil, errors.New("Error al enumerar las salidas de audio.")
	}
	var all []endpoint
	var keep *object
	defer func() {
		for _, e := range all {
			if e.obj != keep {
				e.obj.release()
			}
		}
	}()
	log.Printf("Windows informa %d salidas activas", n)
	for i := uint32(0); i < n; i++ {
		var dev, props *object
		if list.call(4, uintptr(i), uintptr(unsafe.Pointer(&dev))) != 0 || dev == nil {
			continue
		}
		uid := endpointID(dev)
		if uid == "" {
			dev.release()
			continue
		}
		var name, id, inst string
		if dev.call(4, 0, uintptr(unsafe.Pointer(&props))) == 0 && props != nil {
			name, id, inst = props.property(&friendly), props.property(&containerKey), props.property(&instKey)
			props.release()
		}
		if name == "" {
			name = fmt.Sprintf("Salida activa %d", i+1)
		}
		log.Printf("Salida activa %q predeterminada=%v", name, uid == defaultID)
		low := strings.ToLower(name + " " + inst)
		sony := false
		for _, tag := range []string{"dualsense", "wireless controller", "mando inalámbrico", "controlador inalámbrico", "ds5 dongle", "vid_054c&pid_0ce6", "vid_054c&pid_0df2"} {
			if strings.Contains(low, tag) {
				sony = true
				break
			}
		}
		exact := p.container != (windows.GUID{}) && strings.EqualFold(id, p.container.String())
		all = append(all, endpoint{dev, name, uid, exact, sony})
	}
	choose := func(e endpoint) (*object, error) {
		keep = e.obj
		p.info.Audio = e.name
		p.info.Endpoint = e.id
		return keep, nil
	}
	var exact, named []endpoint
	for _, e := range all {
		if preferred != "" && e.id == preferred {
			return choose(e)
		}
		if e.exact {
			exact = append(exact, e)
		}
		if e.sony {
			named = append(named, e)
		}
	}
	if preferred != "" {
		return nil, errors.New("La salida elegida dejó de estar activa. Volvé a detectar el mando.")
	}
	if len(exact) == 1 {
		return choose(exact[0])
	}
	if len(exact) == 0 && len(named) == 1 {
		return choose(named[0])
	}
	// An ambiguous or generic endpoint must be explicitly chosen. Never play a test sound to discover a device.
	var options []audioChoice
	for _, e := range all {
		if e.id == defaultID {
			e.name += " (predeterminada)"
		}
		options = append(options, audioChoice{e.id, e.name})
	}
	if len(options) > 0 {
		raw, _ := json.Marshal(options)
		p.info.Options = string(raw)
		return nil, errors.New("Elegí la salida del DualSense. Si solo ves los altavoces de la PC, revisá las salidas deshabilitadas en mmsys.cpl.")
	}
	return nil, fmt.Errorf("No pude identificar las salidas activas que informó Windows (%d). Si el DualSense figura como predeterminado, usá el botón para comprobarlo.", n)
}

// WAVEFORMATEXTENSIBLE (ksmedia.h), KSAUDIO_SPEAKER_QUAD. Two
// front channels followed by the native left and right actuators.
type wave struct {
	Tag, Channels                 uint16
	Rate, Bytes                   uint32
	Align, Bits, Extension, Valid uint16
	Mask                          uint32
	Subtype                       windows.GUID
}

var quad = wave{0xfffe, 4, rate, rate * 8, 8, 16, 22, 16, 0x33, pcmSubtype}

type stream struct {
	client, render *object
	capacity       uint32
}

func (s *stream) close() { s.render.release(); s.client.release() }
func openStream(dev *object) (*stream, error) {
	// Exclusive timer-driven WASAPI. No Windows stereo fallback or APO mixer.
	// A 100 ms queue avoids relying on sub-millisecond polling. Only compare
	// steady-state amplitudes, not time from the button click to the vibration.
	duration := uintptr(1000000)
	for attempt := 0; attempt < 2; attempt++ {
		s := &stream{}
		if h := dev.call(3, uintptr(unsafe.Pointer(&iidClient)), 23, 0, uintptr(unsafe.Pointer(&s.client))); h != 0 || s.client == nil {
			return nil, fmt.Errorf("No se pudo abrir el audio del mando (%08x).", h)
		}
		h := s.client.call(3, 1, 0, duration, 100000, uintptr(unsafe.Pointer(&quad)), 0)
		if h == 0x88890019 && attempt == 0 && s.client.call(4, uintptr(unsafe.Pointer(&s.capacity))) == 0 {
			duration = (uintptr(s.capacity)*10000000 + rate/2) / rate
			s.close()
			continue
		}
		if h != 0 {
			s.close()
			if h == 0x88890008 {
				return nil, errors.New("La salida elegida no permite 4 canales PCM de 16 bits a 48 kHz. Revisá el controlador USB y desactivá el sonido espacial.")
			}
			return nil, fmt.Errorf("WASAPI exclusivo no está disponible (%08x). Cerrá juegos, Steam y apps de audio. Habilitá el modo exclusivo en las propiedades de Sonido del mando.", h)
		}
		if s.client.call(4, uintptr(unsafe.Pointer(&s.capacity))) != 0 || s.capacity == 0 || s.capacity > rate ||
			s.client.call(14, uintptr(unsafe.Pointer(&iidRender)), uintptr(unsafe.Pointer(&s.render))) != 0 || s.render == nil {
			s.close()
			return nil, errors.New("Windows no entregó un búfer de audio válido.")
		}
		return s, nil
	}
	return nil, errors.New("No se pudo alinear el búfer de audio.")
}

func (s *stream) write(pcm []int16) error {
	count := uintptr(len(pcm) / 4)
	var ptr *int16
	if hr := s.render.call(3, count, uintptr(unsafe.Pointer(&ptr))); hr != 0 || ptr == nil {
		return fmt.Errorf("Error al reservar audio (%08x).", hr)
	}
	copy(unsafe.Slice(ptr, len(pcm)), pcm)
	if hr := s.render.call(4, count, 0); hr != 0 {
		return fmt.Errorf("Error al enviar audio (%08x).", hr)
	}
	return nil
}
func (s *stream) play(ctx context.Context, pcm []int16, origin time.Time, update func(float64)) error {
	used := int(s.capacity) * 4
	if err := s.write(pcm[:used]); err != nil {
		return err
	}
	if hr := s.client.call(10); hr != 0 {
		return fmt.Errorf("No se pudo iniciar el audio (%08x).", hr)
	}
	defer s.client.call(11)
	ticker := time.NewTicker(4 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		sec := time.Since(origin).Seconds()
		if sec > float64(len(pcm))/(4*rate)+1 {
			return errors.New("El audio no avanzó a tiempo. Cerrá otras aplicaciones y repetí.")
		}
		var pending uint32
		if s.client.call(6, uintptr(unsafe.Pointer(&pending))) != 0 || pending > s.capacity {
			return errors.New("Se perdió la salida del mando.")
		}
		if pending == 0 && used == len(pcm) {
			return nil
		}
		if pending == 0 && used < len(pcm) {
			return errors.New("Se interrumpió el audio. Cerrá otras aplicaciones y repetí la medición.")
		}
		end := min(used+int(s.capacity-pending)*4, len(pcm))
		if used < end {
			if err := s.write(pcm[used:end]); err != nil {
				return err
			}
			used = end
		}
		update(sec)
	}
}

func hardware(ctx context.Context, op operation, check func(device) error, update func(float64)) (device, []sample, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if e := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); e != nil && e != syscall.Errno(1) {
		return device{}, nil, e
	}
	defer windows.CoUninitialize()
	p, e := openPad()
	if e != nil {
		return device{}, nil, e
	}
	defer p.close()
	dev, e := selectAudio(p)
	if e != nil {
		return p.info, nil, e
	}
	defer dev.release()
	if e = check(p.info); e != nil {
		return p.info, nil, e
	}
	s, e := openStream(dev)
	if e != nil {
		return p.info, nil, e
	}
	defer s.close()
	if op == scanOp {
		return p.info, nil, nil
	}
	pcm := op.pcm()
	if len(pcm) < rate*4 {
		return p.info, nil, errors.New("Secuencia inválida.")
	}
	if e = ctx.Err(); e != nil {
		return p.info, nil, e
	}
	if op == continuityOp {
		// USBGetStateData byte 53, plus the USB report ID. Check before
		// starting the audible sequence, even if the output is forced.
		flushQueue.Call(uintptr(p.h))
		var b [64]byte
		if err := p.transfer(b[:], false); err != nil || b[0] != 1 {
			return p.info, nil, errors.New("No pude verificar el estado del mando. Volvé a detectar.")
		}
		if b[54]&1 != 0 {
			return p.info, nil, errors.New("Desenchufá los auriculares del mando antes de medir Continuidad.")
		}
	}
	if e = p.enableHaptics(); e != nil {
		return p.info, nil, fmt.Errorf("Error al preparar los hápticos. %w", e)
	}
	// Playback in the hands uses no IMU capture or motion checks.
	if len(op.blocks()) != 0 {
		return p.info, nil, s.play(ctx, pcm, time.Now(), update)
	}
	flushQueue.Call(uintptr(p.h))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan capture, 1)
	start := time.Now()
	go p.read(ctx, start, done, cancel)
	e = s.play(ctx, pcm, start, update)
	cancel()
	c := <-done
	if c.err != nil {
		return p.info, nil, c.err
	}
	return p.info, c.samples, e
}
func openBrowser(url string) error {
	address, _ := windows.UTF16PtrFromString(url)
	return windows.ShellExecute(0, nil, address, nil, nil, 1)
}
