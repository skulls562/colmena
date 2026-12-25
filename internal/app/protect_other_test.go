//go:build !windows

package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func openToEveryone(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func closedToOthers(t *testing.T, path string) bool { return mode(t, path)&othersPerm == 0 }

func mode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestSecureModes(t *testing.T) {
	dir := t.TempDir()
	openToEveryone(t, dir)
	db := filepath.Join(dir, "colmena.db")
	write(t, db, "")
	if err := os.Chmod(db, 0o666); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if warning, err := protectDataDir(dir); warning != "" || err != nil {
			t.Error(warning, err)
		}
		if warning, err := protectDataFiles(dir); warning != "" || err != nil {
			t.Error(warning, err)
		}
		if d, f := mode(t, dir), mode(t, db); d != 0o700 || f != 0o600 {
			t.Errorf("carpeta %o, base de datos %o", d, f)
		}
	}
	// Más cerrado de lo que pide Colmena también vale: no se abre.
	if err := os.Chmod(db, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := secureFile(db); err != nil || mode(t, db) != 0o400 {
		t.Errorf("%o, %v", mode(t, db), err)
	}
}

func TestSharedDirIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o777|fs.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if err := secureDir(dir); err == nil || mode(t, dir) != 0o777 {
		t.Errorf("%o, %v", mode(t, dir), err)
	}
}

func TestOtherOwnerIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	openToEveryone(t, dir)
	if os.Geteuid() != 0 {
		t.Skip("solo root puede cambiar el dueño")
	}
	if err := os.Chown(dir, 12345, 12345); err != nil {
		t.Fatal(err)
	}
	if err := secureDir(dir); err != errOtherOwner || mode(t, dir) != 0o755 {
		t.Errorf("%o, %v", mode(t, dir), err)
	}
}
