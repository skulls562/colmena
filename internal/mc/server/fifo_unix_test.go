//go:build !windows

package server

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/mc/java"
)

// El juego puede dejar una tubería donde Colmena espera un archivo: abrirla sin cuidado
// esperaría para siempre con la instancia bloqueada.
func TestPipesDoNotHang(t *testing.T) {
	for _, name := range []string{
		"server.properties", "server.properties.nuevo", eulaFile, eulaFile + ".nuevo", LockFile, LockFile + ".nuevo", "whitelist.json", serverJar,
		serverJar + ".descarga", "world/level.dat",
	} {
		f := setup(t)
		f.must(f.install())
		path := filepath.Join(f.dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = f.prepare() // puede fallar; lo que importa es que vuelva
			_ = f.install()
			i := &Inspector{Java: java.New(java.Options{Homes: func() []string { return f.javas }})}
			s := Describe(f.dir, false, f.params, f.limits)
			_, _ = i.Summary(ctx, s)
			_, _ = i.Preflight(ctx, s, false)
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: se quedó colgado", name)
		}
	}
}
