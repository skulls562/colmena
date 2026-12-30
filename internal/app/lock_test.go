package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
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
