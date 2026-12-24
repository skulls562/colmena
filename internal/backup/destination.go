package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path"

	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
)

const (
	partSuffix = ".parcial"
	// Las copias contienen las claves del juego: solo las lee su dueño.
	backupDirPerm  = 0o700
	backupFilePerm = 0o600
)

// Destination es donde se guardan las copias. Hoy solo hay carpetas locales; un disco remoto
// o S3 se añaden con otra implementación. Las claves usan «/».
type Destination interface {
	// Create empieza un archivo que no existe hasta Commit.
	Create(ctx context.Context, key string) (Upload, error)
	Open(ctx context.Context, key string) (Object, error)
	// Delete no falla si ya no existe.
	Delete(ctx context.Context, key string) error
	// Free devuelve el espacio disponible en bytes.
	Free(ctx context.Context) (int64, error)
	Close() error
}

// Upload es una copia a medio escribir. Abort después de Commit no hace nada.
type Upload interface {
	io.Writer
	Commit() error
	Abort()
}

// Object es una copia guardada.
type Object interface {
	io.ReadSeekCloser
	io.ReaderAt
}

// local guarda las copias en una carpeta del equipo.
type local struct {
	root *os.Root
	dir  string
}

func openLocal(dir string) (Destination, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fault.Conflict("la carpeta de copias no existe; ¿está conectado el disco?")
	}
	if err != nil {
		return nil, err
	}
	return &local{root, dir}, nil
}

func (l *local) Create(_ context.Context, key string) (Upload, error) {
	if err := l.root.MkdirAll(path.Dir(key), backupDirPerm); err != nil {
		return nil, err
	}
	f, err := l.root.OpenFile(key+partSuffix, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, backupFilePerm)
	if err != nil {
		return nil, err
	}
	return &localUpload{File: f, root: l.root, key: key}, nil
}

func (l *local) Open(_ context.Context, key string) (Object, error) {
	f, err := l.root.Open(key)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fault.NotFound("el archivo de la copia ya no está en el disco")
	}
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (l *local) Delete(_ context.Context, key string) error {
	for _, name := range []string{key, key + partSuffix} {
		if err := l.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (l *local) Free(context.Context) (int64, error) { return disk.Free(l.dir) }
func (l *local) Close() error                        { return l.root.Close() }

type localUpload struct {
	*os.File
	root *os.Root
	key  string
	done bool
}

func (u *localUpload) Commit() error {
	u.done = true
	err := errors.Join(u.Sync(), u.Close())
	if err == nil {
		err = u.root.Rename(u.key+partSuffix, u.key)
	}
	if err != nil {
		_ = u.root.Remove(u.key + partSuffix)
	}
	return err
}

func (u *localUpload) Abort() {
	if !u.done {
		u.done = true
		u.Close()
		_ = u.root.Remove(u.key + partSuffix)
	}
}
