//go:build windows && amd64

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func showError(msg string) {
	text, _ := windows.UTF16PtrFromString(msg)
	title, _ := windows.UTF16PtrFromString("DS5 Haptics Lab 1.6")
	windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}

// File locks are released by Windows even after a crash. A second launch
// should reopen the same session rather than create two competing writers.
func acquire(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, "lab.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	var ov windows.Overlapped
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ov)
	if err == windows.ERROR_LOCK_VIOLATION {
		f.Close()
		raw, e := os.ReadFile(filepath.Join(dir, "abrir.txt"))
		addr := strings.TrimSpace(string(raw))
		if e != nil || !localLink(addr) {
			return nil, errors.New("La aplicación se está abriendo. Volvé a intentar en unos segundos.")
		}
		return nil, openBrowser(addr)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
