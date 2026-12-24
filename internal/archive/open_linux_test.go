package archive

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestPipesDoNotHang(t *testing.T) {
	root := openRoot(t)
	if err := syscall.Mkfifo(filepath.Join(root.Name(), "tubo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenRegular(root, "tubo"); !errors.Is(err, ErrNotRegular) {
		t.Errorf("%v", err)
	}
	if _, err := ReadDir(root, "tubo"); err == nil {
		t.Error("una tubería no es una carpeta")
	}
}

func TestOpenDirDoesNotHangOnAPipe(t *testing.T) {
	root := openRoot(t)
	if err := syscall.Mkfifo(filepath.Join(root.Name(), "tubo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDir(root, "tubo"); !errors.Is(err, ErrNotDir) {
		t.Errorf("%v", err)
	}
	d, err := OpenDir(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
}
