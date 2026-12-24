package assistant

import (
	"archive/zip"
	"bytes"
	"testing"
)

// jarNamed es un plugin de Bukkit con ese nombre.
func jarNamed(t testing.TB, name string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create("plugin.yml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("name: " + quoted(name) + "\nversion: '1'\nmain: x\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
