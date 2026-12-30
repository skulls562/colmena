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
	account := &syscall.Credential{Uid: 1000, Gid: 1000}
	if err := checkRootOwned(link, account, true); err == nil {
		t.Error("aceptó un enlace simbólico")
	}
	if os.Geteuid() != 0 {
		if err := checkRootOwned(dir, account, true); err == nil {
			t.Error("aceptó una carpeta que no es de root")
		}
	}
}
