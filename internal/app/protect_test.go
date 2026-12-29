package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyOurs(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "instances", "a", "lo que sea.jar"), "")
	for _, name := range []string{"colmena.db", "colmena.lock", "session.key", ".DS_Store"} {
		write(t, filepath.Join(dir, name), "")
	}
	if err := onlyOurs(dir); err != nil {
		t.Error(err)
	}
	write(t, filepath.Join(dir, "fotos", "playa.jpg"), "")
	if err := onlyOurs(dir); err == nil || !strings.Contains(err.Error(), "fotos") {
		t.Errorf("una carpeta compartida con otras cosas no se toca: %v", err)
	}
	root := filepath.VolumeName(dir) + string(filepath.Separator)
	if err := onlyOurs(root); err == nil || !strings.Contains(err.Error(), "raíz") {
		t.Errorf("la raíz de un disco no se toca: %v", err)
	}
}

func TestProtectReportsInsteadOfFailing(t *testing.T) {
	warning, err := protectDataDir(filepath.Join(t.TempDir(), "no existe"))
	if warning != unprotectedWarning || err == nil {
		t.Errorf("%q, %v", warning, err)
	}
	if warning, err := protectDataFiles(t.TempDir()); warning != "" || err != nil {
		t.Errorf("que falten archivos es normal: %q, %v", warning, err)
	}
}

// TestOpenWarnsAndWorks abre Colmena en una carpeta que no se debe tocar: arranca igual, avisa y
// protege al menos sus archivos.
func TestOpenWarnsAndWorks(t *testing.T) {
	dir := t.TempDir()
	openToEveryone(t, dir)
	write(t, filepath.Join(dir, "fotos", "playa.jpg"), "")
	var out bytes.Buffer
	for range 2 {
		out.Reset()
		c, err := open(dir, slog.New(slog.NewTextHandler(&out, nil)))
		if err != nil {
			t.Fatal(err)
		}
		if c.warning != unprotectedWarning || strings.Count(out.String(), unprotectedWarning) != 1 || !strings.Contains(out.String(), "fotos") {
			t.Errorf("aviso %q, registro %s", c.warning, out.String())
		}
		for _, name := range []string{"session.key", "colmena.db"} {
			if !closedToOthers(t, filepath.Join(dir, name)) {
				t.Errorf("%s queda abierto", name)
			}
		}
		if closedToOthers(t, filepath.Join(dir, "fotos", "playa.jpg")) {
			t.Error("se cambiaron archivos ajenos")
		}
		if err := c.store.Close(); err != nil {
			t.Error(err)
		}
	}
}

// TestOpenProtects abre dos veces una carpeta que ya existía, abierta a todos y con datos dentro.
func TestOpenProtects(t *testing.T) {
	dir := t.TempDir()
	openToEveryone(t, dir)
	jar := filepath.Join(dir, "instances", "a", "server.jar")
	write(t, jar, "jar")
	write(t, filepath.Join(dir, "session.key"), strings.Repeat("k", 32))
	var out bytes.Buffer
	for range 2 {
		c, err := open(dir, slog.New(slog.NewTextHandler(&out, nil)))
		if err != nil {
			t.Fatal(err)
		}
		if c.warning != "" || out.Len() != 0 {
			t.Errorf("aviso %q, registro %s", c.warning, out.String())
		}
		for _, name := range []string{"", "session.key", "colmena.db"} {
			if !closedToOthers(t, filepath.Join(dir, name)) {
				t.Errorf("%q queda abierto", name)
			}
		}
		if err := c.store.Close(); err != nil {
			t.Error(err)
		}
	}
	if text, err := os.ReadFile(jar); err != nil || string(text) != "jar" {
		t.Errorf("el dueño perdió el acceso: %q, %v", text, err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "instances")); err != nil {
		t.Errorf("el dueño no puede borrar: %v", err)
	}
}

func TestOnlyOursAndOpenProtectNewDataDirs(t *testing.T) {
	dir := t.TempDir()
	openToEveryone(t, dir)
	write(t, filepath.Join(dir, "covers", "a.png"), "png")
	write(t, filepath.Join(dir, "items", "26.3.json"), "[]")
	write(t, filepath.Join(dir, "playit", "a", "playit.toml"), "secret_key = \"x\"\n")
	if err := onlyOurs(dir); err != nil {
		t.Fatalf("carpetas propias rechazadas por onlyOurs: %v", err)
	}
	var out bytes.Buffer
	c, err := open(dir, slog.New(slog.NewTextHandler(&out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.store.Close()
	if c.warning != "" || out.Len() != 0 {
		t.Errorf("aviso %q, registro %s", c.warning, out.String())
	}
	if !closedToOthers(t, dir) {
		t.Error("la carpeta de datos quedó abierta al tener covers/items/playit")
	}
}

// TestOpenDropsTheOldSetupCode: el archivo que dejaban las versiones anteriores se borra y no cuenta como ajeno.
func TestOpenDropsTheOldSetupCode(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "codigo-inicial.txt")
	write(t, old, "ABCD-EFGH-IJKL\n")
	var out bytes.Buffer
	c, err := open(dir, slog.New(slog.NewTextHandler(&out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.store.Close()
	if _, err := os.Stat(old); !os.IsNotExist(err) || c.warning != "" {
		t.Errorf("%v, aviso %q", err, c.warning)
	}
}
