package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/app"
)

// Al apagar, la web se cierra antes que los juegos: una petición a mitad de cierre encendería servidores que ya nadie
// apaga, o cambiaría archivos mientras se sube lo último.
func TestShutdownClosesTheWebFirst(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() {
		done <- app.Run(ctx, app.Config{DataDir: t.TempDir(), Listen: "127.0.0.1:0", Version: version, Log: slog.New(slog.DiscardHandler),
			Ready: func(addr net.Addr, _ bool, _ string) { ready <- addr.String() }})
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	call := func(method, path, body string) (v map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, "http://"+addr+path, strings.NewReader(body))
		req.Header.Set("Origin", "http://"+addr)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || resp.StatusCode >= 400 {
			t.Fatalf("%s %s: %d %v %v", method, path, resp.StatusCode, v, err)
		}
		return v
	}
	call("POST", "/api/setup", `{"username":"admin","password":"`+password+`"}`)
	// Un juego que no hace caso: apagarlo tarda lo que su plantilla espera antes de forzarlo.
	id := call("POST", "/api/instances", `{"name":"Terco","template":"testgame","variables":{"hang":true}}`)["id"].(string)
	path := "/api/instances/" + id
	wait(t, func() bool { return call("GET", path, "")["install"].(map[string]any)["status"] == "ready" })
	call("POST", path+"/start", "")
	wait(t, func() bool { return call("GET", path, "")["state"] == "running" })

	stop()
	wait(t, func() bool {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			conn.Close()
		}
		return err != nil
	})
	select {
	case <-done:
		t.Error("la web siguió abierta hasta después de apagar el juego")
	case <-time.After(time.Second):
	}
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("no se apagó")
	}
}
