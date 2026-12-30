package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

// Un servidor instalado en otro equipo: si aquí falta con qué arrancarlo, como el archivo de Forge del otro sistema, hay
// que instalar encima.
func TestReadyAfterComingFromAnotherSystem(t *testing.T) {
	java := plantJava(t, 25)
	m := New(Options{DataDir: t.TempDir(), UserAgent: "Colmena/prueba", Installer: install.New(nil, ""), Isolator: &machine{},
		HTTP: mctest.New(t).Client(), JavaHomes: func() []string { return []string{java} }})
	other := map[string]string{"windows": "linux"}[runtime.GOOS]
	if other == "" {
		other = "windows"
	}
	args := expectedArgsDir("forge", "26.3", "1")
	forge := `{"schema":1,"minecraft":{"software":"forge","mc_version":"26.3","build":"1","java_major":25,"launch":{"args_dir":"` + args + `"}},"content":[]}`
	for _, c := range []struct {
		name, lock, file string
		reinstall        bool
	}{
		{"sin instalar", "", "", true},
		{"jar", lock263, "server.jar", false},
		{"sin el jar", lock263, "", true},
		{"forge de este sistema", forge, args + "/" + argsFile(runtime.GOOS), false},
		{"forge del otro sistema", forge, args + "/" + argsFile(other), true},
	} {
		dir := t.TempDir()
		for name, body := range map[string]string{LockFile: c.lock, c.file: "x"} {
			if name == "" || body == "" {
				continue
			}
			full := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, full, body)
		}
		got, err := m.Ready(context.Background(), dir, func(string) {})
		if err != nil || got != c.reinstall {
			t.Errorf("%s: instalar encima = %v, %v", c.name, got, err)
		}
	}
}
