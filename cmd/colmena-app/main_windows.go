//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --out rsrc --arch amd64

// Command colmena-app es la aplicación de Colmena para Windows: una ventana propia con el panel dentro, que arranca Colmena
// si está apagado. Colmena es otro proceso: cerrar la ventana no toca los servidores.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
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
	tokenFile     = "ventana.token"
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
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self = canonicalPath(self)
	data := o.server.data
	if data == "" {
		cache, err := os.UserCacheDir() // %LOCALAPPDATA%, como Colmena
		if err != nil {
			return err
		}
		data = filepath.Join(cache, "Colmena")
	}
	profile := filepath.Join(data, profileDir)
	// La ventana y el mutex dependen del usuario, ejecutable, carpeta de datos y puerto.
	sid := ""
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		sid = user.User.Sid.String()
	}
	key := fmt.Sprintf("%s\x00%s\x00%s\x00%d", sid, strings.ToLower(self), strings.ToLower(canonicalPath(data)), o.server.port)
	class := fmt.Sprintf("ColmenaApp-%x", sha256.Sum256([]byte(key)))[:27]
	if o.quit {
		if window, _ := findOther(class, self); window != 0 {
			if tok, ok := readWindowToken(profile); ok {
				var res uintptr
				sendMessageTimeout.Call(window, msgQuit, uintptr(windows.GetCurrentProcessId()), tok, 0x0002, 2000, ptr(&res))
			}
		}
		if o.andStop && o.server.installed() {
			return o.server.stop(context.Background())
		}
		return nil
	}
	_, err = windows.CreateMutex(nil, false, wide(`Local\`+class)) // lo suelta Windows al terminar
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return wakeOther(class, self, profile, text)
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
	u := &ui{server: &o.server, self: self, profile: profile, say: text, dark: prefersDark(), status: text.opening}
	if err := u.open(class); err != nil {
		return err
	}
	u.loop()
	return nil
}

func findOther(class, self string) (uintptr, uint32) {
	for prev := uintptr(0); ; {
		window, _, _ := findWindowEx.Call(0, prev, ptr(wide(class)), 0)
		if window == 0 {
			return 0, 0
		}
		var pid uint32
		getWindowPID.Call(window, ptr(&pid))
		if pid != 0 && pid != windows.GetCurrentProcessId() {
			if _, ok := sameProgram(pid, self); ok {
				return window, pid
			}
		}
		prev = window
	}
}

// wakeOther enseña la ventana que ya está abierta, solo si pertenece a este mismo programa y cuenta.
func wakeOther(class, self, profile string, text texts) error {
	for deadline := time.Now().Add(findWait); time.Now().Before(deadline); time.Sleep(pollEvery) {
		if window, pid := findOther(class, self); window != 0 {
			allowForeground.Call(uintptr(pid))
			if tok, ok := readWindowToken(profile); ok {
				var res uintptr
				sendMessageTimeout.Call(window, msgShow, uintptr(windows.GetCurrentProcessId()), tok, 0x0002, 2000, ptr(&res))
			}
			return nil
		}
	}
	return errors.New(strings.TrimSpace(text.alreadyOpen))
}

func writeWindowToken(profile string) (uintptr, error) {
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return 0, err
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	tok := uintptr(binary.LittleEndian.Uint64(b[:]))
	if tok == 0 {
		tok = 1
	}
	return tok, os.WriteFile(filepath.Join(profile, tokenFile), []byte(strconv.FormatUint(uint64(tok), 16)), 0o600)
}

func readWindowToken(profile string) (uintptr, bool) {
	data, err := os.ReadFile(filepath.Join(profile, tokenFile))
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(data)), 16, 64)
	return uintptr(v), err == nil && v != 0
}
