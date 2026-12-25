//go:build windows && amd64

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

var (
	hidDLL       = windows.NewLazySystemDLL("hid.dll")
	prep         = hidDLL.NewProc("HidD_GetPreparsedData")
	freePrep     = hidDLL.NewProc("HidD_FreePreparsedData")
	capsProc     = hidDLL.NewProc("HidP_GetCaps")
	getFeature   = hidDLL.NewProc("HidD_GetFeature")
	flushQueue   = hidDLL.NewProc("HidD_FlushQueue")
	getProperty  = windows.NewLazySystemDLL("setupapi.dll").NewProc("SetupDiGetDevicePropertyW")
	hidClass     = guid("4d1e55b2-f16f-11cf-88cb-001111000030")
	containerKey = key{guid("8c7ed206-3f8a-4827-b3ab-ae9e1faefc6c"), 2}
)

type pad struct {
	h, event  windows.Handle
	container windows.GUID
	info      device
	out       int
}

func (p *pad) close() {
	windows.CloseHandle(p.h)
	windows.CloseHandle(p.event)
}
func caps(h windows.Handle) (a [32]uint16) {
	var desc uintptr
	if ok, _, _ := prep.Call(uintptr(h), uintptr(unsafe.Pointer(&desc))); byte(ok) == 0 {
		return
	}
	defer freePrep.Call(desc)
	if r, _, _ := capsProc.Call(desc, uintptr(unsafe.Pointer(&a[0]))); uint32(r) != 0x110000 {
		return [32]uint16{}
	}
	return
}
func openPad() (*pad, error) {
	set, err := windows.SetupDiGetClassDevsEx(&hidClass, "", 0, windows.DIGCF_PRESENT|windows.DIGCF_DEVICEINTERFACE, 0, "")
	if err != nil {
		return nil, err
	}
	defer set.Close()
	var match *pad
	for i := uint32(0); ; i++ {
		dev, err := set.EnumDeviceInfo(int(i))
		if err == windows.ERROR_NO_MORE_ITEMS {
			break
		}
		if err != nil {
			if match != nil {
				match.close()
			}
			return nil, err
		}
		id, err := set.DeviceInstanceID(dev)
		if err != nil {
			continue
		}
		upper := strings.ToUpper(id)
		model := "DualSense"
		if strings.HasPrefix(upper, `HID\VID_054C&PID_0DF2`) {
			model = "DualSense Edge"
		} else if !strings.HasPrefix(upper, `HID\VID_054C&PID_0CE6`) {
			continue
		}
		paths, _ := windows.CM_Get_Device_Interface_List(id, &hidClass, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
		for _, path := range paths {
			name, _ := windows.UTF16PtrFromString(path)
			h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
			if err != nil {
				continue
			}
			c := caps(h)
			// Usage=Game Pad, page Generic Desktop, USB report 01 / 02.
			// Excludes the optional keyboard and mouse collections as well as native BT.
			if c[0] != 5 || c[1] != 1 || c[2] != 64 || c[3] < 48 || c[3] > 64 {
				windows.CloseHandle(h)
				continue
			}
			if match != nil {
				match.close()
				windows.CloseHandle(h)
				return nil, errors.New("Hay dos mandos USB activos. Dejá conectado solo el que vas a medir y cerrá los emuladores.")
			}
			ev, err := windows.CreateEvent(nil, 1, 0, nil)
			if err != nil {
				windows.CloseHandle(h)
				return nil, err
			}
			match = &pad{h: h, event: ev, out: int(c[3])}
			var typ uint32
			ok, _, _ := getProperty.Call(uintptr(set), uintptr(unsafe.Pointer(dev)), uintptr(unsafe.Pointer(&containerKey)), uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&match.container)), 16, 0, 0)
			if ok == 0 || typ != 13 {
				match.container = windows.GUID{}
			}
			match.info.Model = model
		}
	}
	if match == nil {
		return nil, errors.New("No encontré un DualSense USB disponible. Conectá el cable de datos o el dongle enlazado. Cerrá Steam, DSX y otros programas del mando.")
	}
	if err = match.identify(); err != nil {
		match.close()
		return nil, err
	}
	return match, nil
}
func (p *pad) feature(id byte) []byte {
	var f [64]byte
	f[0] = id
	ok, _, _ := getFeature.Call(uintptr(p.h), uintptr(unsafe.Pointer(&f[0])), uintptr(len(f)))
	if byte(ok) == 0 || f[0] != id {
		return nil
	}
	return f[:]
}
func (p *pad) identify() error {
	ver := ""
	// Both devices use Sony's VID/PID. Only this bridge supplies a matching
	// version string AND a v5 configuration. Never write feature reports.
	if f := p.feature(0xf8); f != nil {
		ver = string(bytes.SplitN(f[1:], []byte{0}, 2)[0])
	}
	if ver == "71546bd" || ver == "71546bd-h1" {
		d, err := parseSettings(ver, p.feature(0xf7))
		if err != nil {
			return err
		}
		d.Model = p.info.Model
		p.info = d
	} else {
		flushQueue.Call(uintptr(p.h))
		// Check the live USB data bit on the pad, not the common VID/PID.
		var b [64]byte
		for range 5 {
			if err := p.transfer(b[:], false); err != nil {
				return fmt.Errorf("Sin lecturas del mando USB. %w", err)
			}
			if b[0] == 1 && b[54]&8 != 0 {
				p.info.Version = "USB"
				return nil
			}
		}
		return errors.New("No pude confirmar el cable directo ni la versión del dongle. Usá un cable de datos o uno de los dos UF2 indicados y reconectá.")
	}
	return nil
}

// One outstanding request per handle. Never release the buffer before a
// cancelled operation has actually completed.
func (p *pad) transfer(b []byte, write bool) error {
	if err := windows.ResetEvent(p.event); err != nil {
		return err
	}
	ov := &windows.Overlapped{HEvent: p.event}
	var pin runtime.Pinner
	pin.Pin(ov)
	pin.Pin(&b[0])
	defer pin.Unpin()
	var n uint32
	var err error
	if write {
		err = windows.WriteFile(p.h, b, &n, ov)
	} else {
		err = windows.ReadFile(p.h, b, &n, ov)
	}
	if err == windows.ERROR_IO_PENDING {
		status, e := windows.WaitForSingleObject(p.event, 700)
		if e != nil || status != windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(p.h, ov)
			windows.GetOverlappedResult(p.h, ov, &n, true)
			return errors.New("El mando dejó de responder. Revisá la conexión.")
		}
		err = windows.GetOverlappedResult(p.h, ov, &n, true)
	}
	if err != nil {
		return err
	}
	if int(n) != len(b) {
		return errors.New("El mando devolvió un reporte incompleto.")
	}
	return nil
}
func (p *pad) enableHaptics() error {
	// USB SetStateData: rumble emulation and UseRumbleNotHaptics both cleared.
	// No trigger, LED, volume or other optional update flags are set.
	b := make([]byte, p.out)
	b[0] = 2
	return p.transfer(b, true)
}

type capture struct {
	samples []sample
	err     error
}

func (p *pad) read(ctx context.Context, origin time.Time, done chan<- capture, cancel context.CancelFunc) {
	defer cancel()
	var b [64]byte
	data := make([]sample, 0, 40000)
	for ctx.Err() == nil {
		if err := p.transfer(b[:], false); err != nil {
			done <- capture{nil, fmt.Errorf("Se perdió la lectura HID. %w", err)}
			return
		}
		if s, ok := decode(b[:]); ok {
			s.T = time.Since(origin).Seconds()
			data = append(data, s)
		}
	}
	done <- capture{data, nil}
}
