package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

func localLink(addr string) bool {
	u, e := url.Parse(addr)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil {
		return false
	}
	port, e := strconv.ParseUint(u.Port(), 10, 16)
	if e != nil || port == 0 {
		return false
	}
	path := strings.Trim(u.Path, "/")
	_, e = hex.DecodeString(path)
	return e == nil && len(path) == 40 && addr == fmt.Sprintf("http://127.0.0.1:%d/%s/", port, path)
}

func launch() error {
	root, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	dir := filepath.Join(root, "DS5-Haptics-Lab")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	release, e := acquire(dir)
	if e != nil || release == nil {
		return e
	}
	defer release()
	f, e := os.OpenFile(filepath.Join(dir, "diagnostico.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	log.SetOutput(f)
	// The Windows GUI host has no console for a panic or runtime diagnostic.
	if e := debug.SetCrashOutput(f, debug.CrashOptions{}); e != nil {
		log.Printf("No se pudo activar el registro de fallos. %v", e)
	}
	log.Print("Inicio de DS5 Haptics Lab 1.6")
	return runAt(isolated, dir)
}
func (a *app) serve(l net.Listener, base string) error {
	host := l.Addr().String()
	addr := "http://" + host + base
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a.quit = stop
	server := http.Server{Handler: a.handler(host, base), ReadHeaderTimeout: 4 * time.Second, IdleTimeout: 30 * time.Second}
	if a.dir != "" {
		path := filepath.Join(a.dir, "abrir.txt")
		if err := os.WriteFile(path, []byte(addr), 0600); err != nil {
			return err
		}
		defer os.Remove(path)
		go func() {
			if err := openBrowser(addr); err != nil {
				showError("Abrí este enlace local en el navegador para continuar.\n" + addr)
			}
		}()
	} else {
		fmt.Println(addr)
	}
	a.active.Store(time.Now().Unix())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if time.Since(time.Unix(a.active.Load(), 0)) < 30*time.Minute {
					continue
				}
				log.Print("Fin por inactividad")
			case <-ctx.Done():
			}
			grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			server.Shutdown(grace)
			return
		}
	}()
	err := server.Serve(l)
	stop()
	<-ended
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "--device" {
		if err := serveDevice(os.Stdin, os.Stdout, hardware); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	if err := launch(); err != nil {
		showError("No se pudo iniciar DS5 Haptics Lab.\n" + err.Error())
	}
}
