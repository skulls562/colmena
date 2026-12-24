package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openRoot(t *testing.T) (*os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

func TestLockKeepsOtherSections(t *testing.T) {
	root, dir := openRoot(t)
	installed := Installed{Software: "paper", MCVersion: "26.3", Build: "1", JavaMajor: 25, Launch: Launch{Jar: "server.jar"}}
	if err := WriteSections(root, map[string]any{"content": 1}); err == nil {
		t.Error("sin servidor instalado no hay dónde anotar")
	}
	if err := writeLock(root, installed); err != nil {
		t.Fatal(err)
	}
	if err := WriteSections(root, map[string]any{"content": []string{"a"}, "modpack": map[string]string{"name": "x"}}); err != nil {
		t.Fatal(err)
	}
	installed.Build = "2"
	if err := writeLock(root, installed); err != nil { // cada encendido lo reescribe
		t.Fatal(err)
	}
	var content []string
	if found, err := ReadSection(root, "content", &content); !found || err != nil || len(content) != 1 {
		t.Errorf("%v, %v, %v", content, found, err)
	}
	if now, err := ReadLock(root); err != nil || now.Build != "2" {
		t.Errorf("%+v, %v", now, err)
	}
	if err := WriteSections(root, map[string]any{"modpack": nil}); err != nil {
		t.Fatal(err)
	}
	if found, err := ReadSection(root, "modpack", &struct{}{}); found || err != nil {
		t.Errorf("%v, %v", found, err)
	}
	if _, err := ReadSection(root, "content", &struct{ X int }{}); err == nil {
		t.Error("una sección con otra forma es un archivo dañado")
	}
	if err := WriteSections(root, map[string]any{"content": strings.Repeat("a", maxLock)}); err == nil {
		t.Error("un archivo que después no se podría leer")
	}
	if err := os.WriteFile(filepath.Join(dir, LockFile), []byte(`{"schema":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteSections(root, map[string]any{"content": 1}); err == nil {
		t.Error("esquema de otra versión")
	}
	if err := writeLock(root, installed); err != nil { // reinstalar arregla uno dañado
		t.Error(err)
	}
}
