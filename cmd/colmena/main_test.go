package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/app"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/internal/update"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

const password = "una clave larga"

func cli(in string, args ...string) (string, error) {
	var out bytes.Buffer
	err := run(context.Background(), args, strings.NewReader(in), &out, &out)
	return out.String(), err
}

func TestVersionHelpAndBadUsage(t *testing.T) {
	if out, err := cli("", "version"); err != nil || !strings.Contains(out, version) {
		t.Errorf("%s, %v", out, err)
	}
	// Lo que «colmena update» le pide a la versión nueva antes de ponerla: que encienda de verdad.
	if out, err := cli("", "version", "--check"); err != nil || strings.TrimSpace(out) != update.VersionLine(version) {
		t.Errorf("%s, %v", out, err)
	}
	if out, err := cli("", "update"); !errors.Is(err, update.ErrNoKey) && !errors.Is(err, update.ErrNotReleased) {
		t.Errorf("una compilación de prueba no se actualiza: %s, %v", out, err)
	}
	if out, err := cli("", "help"); err != nil || !strings.Contains(out, "colmena init") {
		t.Errorf("%s, %v", out, err)
	}
	for _, args := range [][]string{{"volar"}, {"serve", "--nada"}, {"serve", "sobra"}, {"init", "--password=x"}, {"init", "--disable-2fa"}, {"update", "ya"}, {"folder"}, {"version", "--nada"}, {"database"}, {"database", "--save", "--restore"}} {
		if _, err := cli("", args...); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if out, err := cli("", "serve", "-h"); !errors.Is(err, flag.ErrHelp) || !strings.Contains(out, "127.0.0.1:8420") {
		t.Errorf("%s, %v", out, err)
	}
	for _, args := range [][]string{{"--public-url=ftp://x"}, {"--public-url=https://x/ruta"}, {"--listen=no-es-direccion"},
		{"--listen=127.0.0.1:0", "--tls-cert=solo.crt"}, {"--listen=127.0.0.1:0", "--https", "--public-url=http://juegos.ejemplo.com"}} {
		if _, err := cli("", append([]string{"serve", "--data", t.TempDir()}, args...)...); err == nil {
			t.Errorf("%v debía fallar", args)
		}
	}
}

func TestInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "datos nuevos")
	if _, err := cli("admin\ncorta\n", "init", "--data", dir); err == nil {
		t.Error("contraseña corta aceptada")
	}
	if _, err := cli("", "init", "--data", dir); err == nil {
		t.Error("sin respuesta debe fallar")
	}
	out, err := cli("Admin\n"+password+"\n", "init", "--data", dir)
	if err != nil || !strings.Contains(out, "«admin» creada") || strings.Contains(out, password) {
		t.Errorf("%s, %v", out, err)
	}
	if _, err := cli(password, "init", "--data", dir, "--username", "otro"); err == nil || !strings.Contains(err.Error(), "ya hay usuarios") {
		t.Errorf("segundo administrador: %v", err)
	}
	for _, extra := range [][]string{nil, {"--disable-2fa"}} {
		args := append([]string{"init", "--data", dir, "--username", "ADMIN", "--reset"}, extra...)
		if out, err := cli("otra clave larga", args...); err != nil || !strings.Contains(out, "«admin» cambiada") {
			t.Errorf("restablecer %v: %s, %v", extra, out, err)
		}
	}
	if _, err := cli("otra clave larga", "init", "--data", dir, "--username", "nadie", "--reset"); err == nil {
		t.Error("restableció un usuario que no existe")
	}
}

// TestDatabaseCopy: con Colmena abierta no se toca la base; cerrada, la copia vuelve.
func TestDatabaseCopy(t *testing.T) {
	dir := t.TempDir()
	if _, err := cli("", "database", "--save", "--data", dir); err == nil {
		t.Error("copió una base que no existe")
	}
	if _, err := cli("Admin\n"+password+"\n", "init", "--data", dir); err != nil {
		t.Fatal(err)
	}
	if out, err := cli("", "database", "--save", "--data", dir); err != nil {
		t.Fatalf("%s, %v", out, err)
	}
	if _, err := cli("otra clave larga", "init", "--data", dir, "--username", "admin", "--reset"); err != nil {
		t.Fatal(err)
	}
	changed, err := os.ReadFile(filepath.Join(dir, "colmena.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	ready := make(chan struct{})
	go func() {
		done <- app.Run(ctx, app.Config{DataDir: dir, Listen: "127.0.0.1:0", Version: version, Log: slog.New(slog.DiscardHandler),
			Ready: func(net.Addr, bool, string) { close(ready) }})
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	if _, err := cli("", "database", "--restore", "--data", dir); err == nil {
		t.Error("restauró con Colmena abierta")
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out, err := cli("", "database", "--restore", "--data", dir); err != nil {
		t.Fatalf("%s, %v", out, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "colmena.db")); err != nil || bytes.Equal(data, changed) {
		t.Errorf("no volvió la de antes: %v", err)
	}
}

// TestCheckServesNobody: la Colmena de un momento con la que se prueba una versión no deja crear la primera cuenta.
func TestCheckServesNobody(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	asked := 0
	err := app.Run(ctx, app.Config{
		DataDir: t.TempDir(), Listen: "127.0.0.1:0", Closed: true, Version: version, Log: slog.New(slog.DiscardHandler),
		Ready: func(addr net.Addr, _ bool, _ string) {
			defer stop()
			for _, path := range []string{"/", "/api/health", "/api/setup"} {
				resp, err := http.Post("http://"+addr.String()+path, "application/json", strings.NewReader(`{}`))
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
				if asked++; resp.StatusCode != http.StatusNotFound {
					t.Errorf("%s contestó %d", path, resp.StatusCode)
				}
			}
		},
	})
	if err != nil || asked != 3 {
		t.Errorf("%d peticiones, %v", asked, err)
	}
}

type output struct {
	mu sync.Mutex
	b  strings.Builder
}

func (o *output) Write(p []byte) (int, error) { o.mu.Lock(); defer o.mu.Unlock(); return o.b.Write(p) }
func (o *output) String() string              { o.mu.Lock(); defer o.mu.Unlock(); return o.b.String() }

// TestServeEndToEnd recorre el camino completo de un usuario nuevo con el programa real.
func TestServeEndToEnd(t *testing.T) {
	dir := t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var out output
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--listen", "127.0.0.1:0", "--data", dir, "--debug"}, nil, &out, &out)
	}()
	address := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	wait(t, func() bool { return address.MatchString(out.String()) })
	base := address.FindString(out.String())
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	call := func(method, path, body string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("Origin", base)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 400 {
			t.Fatalf("%s %s = %d %s", method, path, resp.StatusCode, data)
		}
		var v map[string]any
		_ = json.Unmarshal(data, &v)
		return v
	}
	if call("GET", "/api/health", "")["setup_required"] != true {
		t.Error("debía pedir la configuración inicial")
	}
	if resp, err := client.Get(base + "/"); err != nil || resp.StatusCode != 200 {
		t.Errorf("interfaz: %v", err)
	}
	wait(t, func() bool { return strings.Contains(out.String(), "Todavía no hay ningún usuario") })
	call("POST", "/api/setup", `{"username":"admin","password":"`+password+`"}`)
	id := call("POST", "/api/instances", `{"name":"Mundo","template":"testgame"}`)["id"].(string)
	path := "/api/instances/" + id
	wait(t, func() bool { return call("GET", path, "")["install"].(map[string]any)["status"] == "ready" })
	call("POST", path+"/start", "")
	wait(t, func() bool { return call("GET", path, "")["state"] == "running" })
	backup := call("POST", path+"/backups", `{"name":"Primera"}`)["ref"].(string)
	wait(t, func() bool { return call("GET", path+"/backups/"+backup, "")["status"] == "ready" })

	if _, err := cli("", "serve", "--data", dir, "--listen", strings.TrimPrefix(base, "http://")); err == nil {
		t.Error("dos Colmena en el mismo puerto")
	}
	if _, err := cli("", "serve", "--data", dir, "--listen", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "otro Colmena") {
		t.Errorf("dos Colmena sobre los mismos datos: %v", err)
	}
	stop() // como Ctrl+C: apaga el juego de forma limpia antes de salir
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no se apagó")
	}
	if log := out.String(); strings.Contains(log, password) || strings.Contains(log, "level=ERROR") {
		t.Errorf("registro: %s", log)
	}
}

func wait(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("tiempo agotado")
		}
	}
}
