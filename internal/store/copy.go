package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	// BeforeUpgrade es lo que se añade al nombre de la base para la copia que se guarda antes de cambiar su forma.
	BeforeUpgrade = ".antes-de-actualizar"
	// BeforeInstall, para la que se guarda antes de instalar una versión nueva desde el panel. Va aparte: la versión
	// nueva reescribe la otra cada vez que arranca, también si se quedó a medias.
	BeforeInstall = ".antes-de-instalar"
)

// SaveCopy guarda la base tal como está, sin cambiar su forma. Colmena tiene que estar cerrada.
func SaveCopy(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return err // SQLite la crearía vacía
	}
	db, err := openRaw(path)
	if err != nil {
		return err
	}
	return errors.Join(copyTo(ctx, db, path+BeforeInstall), db.Close())
}

// RestoreCopy pone la copia de SaveCopy en el sitio de la base. Colmena tiene que estar cerrada.
func RestoreCopy(ctx context.Context, path string) error {
	saved := path + BeforeInstall
	tmpDir, err := os.MkdirTemp(filepath.Dir(path), ".colmena-restaurar-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	next := filepath.Join(tmpDir, "copia.db")
	if err := duplicate(saved, next); err != nil {
		return err
	}
	if err := check(ctx, next); err != nil {
		return fmt.Errorf("la copia no sirve: %w", err)
	}
	// Primero los restos de la versión nueva: SQLite se los aplicaría a la base de antes.
	for _, name := range []string{path + "-wal", path + "-shm", path + "-journal"} {
		if err := removeIfThere(name); err != nil {
			return err
		}
	}
	return os.Rename(next, path)
}

// check comprueba que es una base entera de Colmena. En modo inmutable no deja archivos al lado.
func check(ctx context.Context, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New("la copia está vacía")
	}
	db, err := sql.Open("sqlite", dsn(path, "immutable=1"))
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New(result)
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version <= 0 {
		return errors.New("la copia no tiene el formato de Colmena")
	}
	return nil
}

func duplicate(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}

// copyTo guarda la base entera en dest dentro de una carpeta privada para no exponerla antes de fijar permisos.
// Solo se conserva la última.
func copyTo(ctx context.Context, db *sql.DB, dest string) error {
	tmpDir, err := os.MkdirTemp(filepath.Dir(dest), ".colmena-copia-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	next := filepath.Join(tmpDir, "copia.db")
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", next); err != nil {
		return err
	}
	if err := os.Chmod(next, 0o600); err != nil {
		return err
	}
	if err := syncFile(next); err != nil {
		return err
	}
	return os.Rename(next, dest)
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func removeIfThere(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
