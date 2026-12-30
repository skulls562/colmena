package app

import (
	"context"
	"path/filepath"

	"github.com/skulls562/colmena/internal/store"
)

// SaveDatabase guarda la base de datos antes de instalar otra versión, y RestoreDatabase la devuelve si esa versión no
// funciona («colmena database»). Las dos con Colmena cerrada, y sin abrirla: abrirla cambiaría su forma.
func SaveDatabase(ctx context.Context, dataDir string) error {
	return withClosed(dataDir, func(path string) error { return store.SaveCopy(ctx, path) })
}

// RestoreDatabase deshace lo que la versión nueva hizo en la base de datos.
func RestoreDatabase(ctx context.Context, dataDir string) error {
	return withClosed(dataDir, func(path string) error { return store.RestoreCopy(ctx, path) })
}

func withClosed(dataDir string, act func(path string) error) error {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	unlock, err := lockDir(dir)
	if err != nil {
		return err
	}
	defer unlock()
	return act(filepath.Join(dir, "colmena.db"))
}
