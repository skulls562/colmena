package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunLocksBeforeOpeningTheDatabase(t *testing.T) {
	dir := t.TempDir()
	unlock, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	err = Run(context.Background(), Config{DataDir: dir, Listen: "127.0.0.1:0", Log: slog.New(slog.DiscardHandler)})
	if err == nil {
		t.Fatal("Run arrancó con la carpeta ocupada por otro Colmena")
	}
	if _, err := os.Stat(filepath.Join(dir, "colmena.db")); !os.IsNotExist(err) {
		t.Fatalf("se abrió colmena.db sin tener el candado: %v", err)
	}
}

// Las órdenes de la terminal tampoco abren la base con otro Colmena en marcha: la migrarían y pisarían lo que escribe.
func TestTerminalCommandsNeedTheLock(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	unlock, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string]func() error{
		"init":         func() error { _, err := CreateAdmin(ctx, dir, "admin", "una clave inicial larga"); return err },
		"init --reset": func() error { _, err := ResetPassword(ctx, dir, "admin", "otra clave distinta", false); return err },
		"folder":       func() error { _, err := SetServersDir(ctx, dir, "", "prueba"); return err },
	}
	for name, run := range commands {
		if err := run(); err == nil || !strings.Contains(err.Error(), "otro Colmena") {
			t.Errorf("%s con la carpeta ocupada: %v", name, err)
		}
	}
	for _, name := range []string{"colmena.db", "session.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("se tocó %s sin tener el candado: %v", name, err)
		}
	}
	unlock()
	for range 2 { // y lo sueltan al terminar
		if _, err := CreateAdmin(ctx, dir, "admin", "corta"); err == nil || strings.Contains(err.Error(), "otro Colmena") {
			t.Errorf("la carpeta quedó cogida: %v", err)
		}
	}
}
