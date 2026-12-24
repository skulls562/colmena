package instance

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Reproduce el fallo del primer CI de Windows: TEMP viene como «C:\Users\RUNNER~1\...» y las rutas
// resueltas llevan el nombre largo.
func TestContainsShortNames(t *testing.T) {
	long := filepath.Join(t.TempDir(), "carpeta-de-datos-con-nombre-largo")
	if err := os.MkdirAll(filepath.Join(long, "instances", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	from, err := syscall.UTF16PtrFromString(long)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, syscall.MAX_PATH)
	n, err := syscall.GetShortPathName(from, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Skip("el volumen no tiene nombres cortos 8.3:", err)
	}
	short := syscall.UTF16ToString(buf[:n])
	if short == long {
		t.Skip("el volumen no tiene nombres cortos 8.3")
	}
	m := &Manager{opts: Options{DataDir: short}}
	for _, path := range []string{filepath.Join(long, "instances"), filepath.Join(long, "instances", "x")} {
		if !m.Contains(path) {
			t.Errorf("Contains(%s) con datos en %s debía ser verdadero", path, short)
		}
	}
	// Rutas que aún no existen, con mayúsculas distintas y con «..».
	for _, path := range []string{
		filepath.Join(long, "instances", "nueva", "honda"),
		strings.ToUpper(filepath.Join(long, "instances", "nueva")),
		filepath.Join(long, "instances", "x", "..", "nueva"),
		filepath.Join(short, "instances", "nueva"),
	} {
		if !m.Contains(path) {
			t.Errorf("Contains(%s) con datos en %s debía ser verdadero", path, short)
		}
	}
	for _, path := range []string{
		filepath.Join(long, "instances", ".."),
		filepath.Join(short, "instances", "..", "copias"),
		filepath.Join(long, "copias", "nueva"),
	} {
		if m.Contains(path) {
			t.Errorf("Contains(%s) debía ser falso", path)
		}
	}
	if m.Contains(long) {
		t.Error("la carpeta de datos no está dentro de las instancias")
	}
}
