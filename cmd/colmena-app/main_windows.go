//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --out rsrc --arch amd64

// Command colmena-app es la aplicación de Colmena para Windows: una ventana propia con el panel dentro, que arranca Colmena
// si está apagado. Colmena es otro proceso: cerrar la ventana no toca los servidores.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

const (
	setupCodeFile = "codigo-inicial.txt" // app.SetupCodeFile, sin traerse todo Colmena
	profileDir    = "colmena-app"
	appID         = "Colmena.Panel"
	defaultPort   = 8420
	findWait      = 5 * time.Second
)

type options struct {
	server        server
	browser       bool
	quit, andStop bool
}

func main() {
	text := pickTexts()
	setAppID.Call(ptr(wide(appID)))
	o, err := readOptions(os.Args[1:], text)
	if err != nil {
		say(0, fmt.Sprintf(text.badArgs, err), windows.MB_ICONERROR)
		os.Exit(2)
	}
	if err := run(o, text); err != nil {
		if !o.quit { // al desinstalar en silencio no hay a quién decírselo
			say(0, err.Error(), windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

func readOptions(args []string, text texts) (options, error) {
	fs := flag.NewFlagSet("colmena-app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	self, err := os.Executable()
	if err != nil {
		return options{}, err
	}
	o := options{server: server{say: text}}
	fs.StringVar(&o.server.exe, "exe", filepath.Join(filepath.Dir(self), "colmena.exe"), "colmena.exe")
	fs.StringVar(&o.server.data, "data", "", "carpeta de datos; vacía, la de siempre")
	fs.StringVar(&o.server.listen, "listen", "", "dónde escucha Colmena al arrancarlo; por defecto, solo este equipo")
	fs.IntVar(&o.server.port, "port", defaultPort, "puerto del panel")
	fs.BoolVar(&o.server.https, "https", false, "arrancar Colmena con --https")
	fs.BoolVar(&o.browser, "browser", false, "abrir el panel en el navegador, sin ventana")
	fs.BoolVar(&o.quit, "quit", false, "cerrar la aplicación abierta")
	fs.BoolVar(&o.andStop, "stop", false, "con --quit, apagar también el Colmena de esta carpeta y sus servidores")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if fs.NArg() > 0 {
		return options{}, fmt.Errorf("%q", fs.Arg(0))
	}
	if o.server.listen == "" {
		o.server.listen = net.JoinHostPort("127.0.0.1", strconv.Itoa(o.server.port))
	} else {
		_, port, err := net.SplitHostPort(o.server.listen)
		if err != nil {
			return options{}, err
		}
		if o.server.port, err = strconv.Atoi(port); err != nil {
			return options{}, err
		}
	}
	if o.server.port < 1 || o.server.port > 65535 {
		return options{}, errors.New("--port")
	}
	if o.server.data != "" {
		o.server.data, err = filepath.Abs(o.server.data)
	}
	return o, err
}

func run(o options, text texts) error {
	// La ventana lleva el puerto en su nombre: dos Colmenas distintas pueden estar abiertas a la vez.
	class := fmt.Sprintf("ColmenaApp-%x", sha256.Sum256([]byte(strconv.Itoa(o.server.port))))[:24]
	if o.quit {
		if window := findOther(class); window != 0 {
			postMessage.Call(window, msgQuit, 0, 0)
		}
		if o.andStop && o.server.installed() {
			return o.server.stop(context.Background())
		}
		return nil
	}
	_, err := windows.CreateMutex(nil, false, wide(`Local\`+class)) // lo suelta Windows al terminar
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return wakeOther(class, text)
	}
	if err != nil {
		return err
	}
	version, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if o.browser || err != nil || version == "" {
		at, err := o.server.ensure()
		if err != nil {
			return err
		}
		openOutside(at)
		if !o.browser {
			say(0, text.noWebView, windows.MB_ICONINFORMATION)
		}
		return nil
	}
	data := o.server.data
	if data == "" {
		cache, err := os.UserCacheDir() // %LOCALAPPDATA%, como Colmena
		if err != nil {
			return err
		}
		data = filepath.Join(cache, "Colmena")
	}
	u := &ui{server: &o.server, profile: filepath.Join(data, profileDir), say: text, dark: prefersDark(), status: text.opening}
	if err := u.open(class); err != nil {
		return err
	}
	u.loop()
	return nil
}

func findOther(class string) uintptr {
	window, _, _ := findWindow.Call(ptr(wide(class)), 0)
	return window
}

// wakeOther enseña la ventana que ya está abierta.
func wakeOther(class string, text texts) error {
	for deadline := time.Now().Add(findWait); time.Now().Before(deadline); time.Sleep(pollEvery) {
		if window := findOther(class); window != 0 {
			const anyProcess = 0xffffffff
			allowForeground.Call(anyProcess)
			postMessage.Call(window, msgShow, 0, 0)
			return nil
		}
	}
	return errors.New(strings.TrimSpace(text.alreadyOpen))
}
