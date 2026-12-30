package update

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestReadReady: root lee un archivo que podría haber puesto cualquiera con la cuenta del servicio.
func TestReadReady(t *testing.T) {
	dir := t.TempDir()
	file, link, pipe, long := filepath.Join(dir, "listo"), filepath.Join(dir, "enlace"), filepath.Join(dir, "tubería"), filepath.Join(dir, "largo")
	if err := os.WriteFile(file, []byte("0.2.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(long, []byte(strings.Repeat("a", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{file: "0.2.0", link: "", pipe: "", dir: "", filepath.Join(dir, "no"): "", long: strings.Repeat("a", 64)} {
		if got := readReady(path); got != want {
			t.Errorf("%s: %q; quería %q", filepath.Base(path), got, want)
		}
	}
}

func TestRunServiceOnlyAsRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("aquí sí es root")
	}
	if err := New("0.1.0").RunService(t.Context(), t.TempDir()); err == nil {
		t.Error("corrió sin ser root")
	}
}
