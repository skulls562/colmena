package tandem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
)

// stat es lo que se mira de un archivo sin leerlo.
type stat struct {
	size, mtime int64
	exec        bool
}

// listing es el contenido de la carpeta de un servidor que viaja: lo mismo que entra en una copia de seguridad.
type listing struct {
	files   map[string]stat
	dirs    []string
	skipped []string
}

// scan recorre la carpeta sin leer los archivos.
func scan(ctx context.Context, dir string, exclude []string) (listing, error) {
	out := listing{files: map[string]stat{}, skipped: []string{}, dirs: []string{}}
	match, err := glob.Parse(exclude)
	if err != nil {
		return out, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out, err
	}
	defer root.Close()
	err = archive.Walk(ctx, root, ".", func(name string, info fs.FileInfo) error {
		switch {
		case name == ".":
			return nil
		case strings.EqualFold(name, files.Private) || match.Match(name):
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		case !utf8.ValidString(name):
			out.skipped = append(out.skipped, strings.ToValidUTF8(name, "?"))
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		case info.IsDir():
			out.dirs = append(out.dirs, name)
			return nil
		case !info.Mode().IsRegular():
			out.skipped = append(out.skipped, name)
			return nil
		}
		if info, err = fresh(dir, name, info); errors.Is(err, fs.ErrNotExist) {
			return nil // se borró mientras tanto
		} else if err != nil {
			return err
		}
		out.files[name] = statOf(info)
		return nil
	})
	return out, err
}

func statOf(info fs.FileInfo) stat {
	return stat{info.Size(), info.ModTime().UnixNano(), runtime.GOOS != "windows" && info.Mode().Perm()&0o100 != 0}
}

// fresh vuelve a mirar un archivo por su ruta. En Windows el listado de una carpeta guarda el tamaño y la fecha de un
// archivo abierto tal como estaban al abrirlo: con el juego encendido, los de las regiones del mundo que está
// escribiendo parecerían no haber cambiado.
func fresh(dir, name string, info fs.FileInfo) (fs.FileInfo, error) {
	if runtime.GOOS != "windows" {
		return info, nil
	}
	return os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
}

// hashIn calcula la huella de un archivo de la carpeta.
func hashIn(ctx context.Context, root *os.Root, name string) (string, int64, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, reader{ctx, f})
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// reader corta una lectura larga si se cancela.
type reader struct {
	ctx context.Context
	r   io.Reader
}

func (r reader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

// snapshot es la tabla de la carpeta tal como está ahora, con todas las huellas.
func snapshot(ctx context.Context, dir string, exclude []string) (table, error) {
	now, err := scan(ctx, dir, exclude)
	if err != nil {
		return table{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return table{}, err
	}
	defer root.Close()
	t := table{Exclude: exclude, Dirs: now.dirs, Files: map[string]saved{}, Packs: map[string]packInfo{}}
	for name, s := range now.files {
		sum, n, err := hashIn(ctx, root, name)
		if err != nil {
			return table{}, err
		}
		t.Files[name] = saved{Size: n, SHA256: sum, MTime: s.mtime, Exec: s.exec}
	}
	return t, nil
}
