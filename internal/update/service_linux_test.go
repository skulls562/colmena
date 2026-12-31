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

func TestLockUpdateRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "objetivo")
	if err := os.WriteFile(target, []byte("intacto"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ".lock")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if unlock, err := lockUpdate(link); err == nil {
		unlock()
		t.Fatal("lockUpdate siguió un enlace simbólico")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "intacto" {
		t.Errorf("tocó el destino del enlace: %q %v", data, err)
	}
}

func TestSystemBinIgnoresPATH(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "sh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	got, err := systemBin("sh")
	if err != nil {
		t.Fatal(err)
	}
	if got == fake {
		t.Errorf("systemBin usó PATH (%s)", got)
	}
}

func TestCheckRootOwnedRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "enlace")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := checkRootOwned(link, true); err == nil {
		t.Error("aceptó un enlace simbólico")
	}
	if os.Geteuid() != 0 {
		if err := checkRootOwned(dir, true); err == nil {
			t.Error("aceptó una carpeta que no es de root")
		}
	}
}

func TestCheckRootOwnedMode(t *testing.T) {
	cases := []struct {
		name    string
		mode    os.FileMode
		uid     uint32
		gid     uint32
		wantDir bool
		wantOK  bool
	}{
		{"binario root:root 0755", 0o755, 0, 0, false, true},
		{"binario root:root 0775", 0o775, 0, 0, false, true},
		{"binario root:staff 0755", 0o755, 0, 50, false, true},
		{"binario root:staff 0775", 0o775, 0, 50, false, false},
		{"carpeta root:staff 2775", os.ModeDir | os.ModeSetgid | 0o775, 0, 50, true, false},
		{"carpeta root:colmena 0775", os.ModeDir | 0o775, 0, 1000, true, false},
		{"carpeta root:root 0755", os.ModeDir | 0o755, 0, 0, true, true},
		{"carpeta root:root 0777", os.ModeDir | 0o777, 0, 0, true, false},
		{"binario no root", 0o755, 1000, 0, false, false},
		{"enlace simbólico", os.ModeSymlink | 0o777, 0, 0, false, false},
		{"carpeta cuando se pide archivo", os.ModeDir | 0o755, 0, 0, false, false},
		{"archivo cuando se pide carpeta", 0o755, 0, 0, true, false},
	}
	for _, c := range cases {
		err := checkRootOwnedMode("/usr/local/bin/colmena", c.mode, c.uid, c.gid, c.wantDir)
		if (err == nil) != c.wantOK {
			t.Errorf("%s: err=%v, quería ok=%v", c.name, err, c.wantOK)
		}
	}
}
