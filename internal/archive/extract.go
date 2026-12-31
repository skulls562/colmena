package archive

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	defaultEntries = 500_000
	defaultBytes   = 256 << 30
	// Un archivo puede crecer hasta freeGrowth; a partir de ahí, como mucho maxRatio veces lo
	// que ocupaba. Una bomba de compresión supera las dos cosas.
	freeGrowth = 1 << 30
	maxRatio   = 200
	// maxZipIndex acota lo que se lee al abrir un zip ajeno: su índice va entero a memoria
	// antes de poder contar los elementos.
	maxZipIndex = 64 << 20
)

// Limits acota una extracción. Cero usa los valores normales.
type Limits struct {
	Entries int
	Bytes   int64
	// ZipIndex acota lo que se lee del índice central de un zip; cero usa maxZipIndex.
	ZipIndex int64
	// Trusted quita el tope por proporción y por número: el archivo lo hizo Colmena y Bytes ya
	// dice cuánto ocupa.
	Trusted bool
	// NoExec crea todos los archivos sin permiso de ejecución.
	NoExec bool
}

// Summary es el resultado de una extracción.
type Summary struct {
	Files   int
	Bytes   int64
	Skipped int // enlaces y archivos especiales que no se crearon
}

// MaxBytes es lo máximo que puede crecer un archivo ajeno de size bytes comprimidos.
func MaxBytes(size int64) int64 {
	if size <= 0 {
		return freeGrowth
	}
	if size > math.MaxInt64/maxRatio {
		return math.MaxInt64
	}
	return max(freeGrowth, size*maxRatio)
}

// Extract crea en dir, una carpeta nueva dentro de root, el contenido del archivo. clean
// valida cada nombre. visit, si no es nil, puede quedarse con una entrada (true) para que no
// se escriba, y envolver lo que se lee de las demás.
func Extract(ctx context.Context, root *os.Root, dir string, f Format, src io.ReaderAt, size int64, l Limits,
	clean func(string) (string, error), progress func(int64), visit func(Entry, string, io.Reader) (io.Reader, bool, error)) (Summary, error) {
	if l.Entries == 0 {
		l.Entries = defaultEntries
	}
	if l.Bytes == 0 {
		l.Bytes = defaultBytes
	}
	if !l.Trusted {
		l.Bytes = min(l.Bytes, MaxBytes(size))
	}
	var s Summary
	entries := 0
	source := &countingReaderAt{ctx: ctx, r: src, progress: progress}
	if !l.Trusted {
		source.entries = l.Entries
		source.index = maxZipIndex
		if l.ZipIndex > 0 {
			source.index = l.ZipIndex
		}
	}
	err := read(ctx, f, source, size, func(e Entry, r io.Reader) error {
		if entries++; entries > l.Entries && !l.Trusted {
			return fault.TooLarge("el archivo comprimido tiene más de %d elementos", l.Entries)
		}
		name, err := clean(e.Name)
		if err != nil {
			return fault.Invalid("path", "el archivo comprimido tiene una ruta no permitida (%q): %v", shorten(e.Name), err)
		}
		if e.Special {
			s.Skipped++
			return nil
		}
		if name == "." {
			return nil
		}
		if visit != nil {
			var mine bool
			if r, mine, err = visit(e, name, r); mine || err != nil {
				return err
			}
		}
		if l.NoExec {
			e.Exec = false
		}
		target := path.Join(dir, name)
		if e.Dir {
			return existing(root.MkdirAll(target, dirPerm))
		}
		n, err := writeFile(root, target, e, r, l.Bytes-s.Bytes)
		s.Files++
		s.Bytes += n
		return err
	})
	return s, err
}

func shorten(s string) string {
	if len(s) > 80 {
		return s[:80] + "…"
	}
	return s
}

func existing(err error) error {
	if errors.Is(err, fs.ErrExist) {
		return fault.Invalid("path", "el archivo comprimido tiene elementos repetidos")
	}
	return err
}

func writeFile(root *os.Root, name string, e Entry, r io.Reader, limit int64) (n int64, err error) {
	if err := root.MkdirAll(path.Dir(name), dirPerm); err != nil {
		return 0, existing(err)
	}
	perm := fs.FileMode(filePerm)
	if e.Exec {
		perm = execPerm
	}
	out, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return 0, existing(err)
	}
	// No se cree el tamaño que declara el archivo: se cuenta lo que sale de verdad.
	n, err = io.Copy(out, io.LimitReader(r, limit+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return n, err
	}
	if n > limit {
		return n, fault.TooLarge("el contenido descomprimido es demasiado grande")
	}
	if e.ModTime.Year() >= 1980 && e.ModTime.Before(time.Now().Add(24*time.Hour)) {
		_ = root.Chtimes(name, e.ModTime, e.ModTime) // solo es informativo
	}
	return n, nil
}

// Walk recorre un árbol en orden sin seguir enlaces. fn recibe rutas con «/» desde root;
// si devuelve fs.SkipDir en una carpeta, no entra. Lo que desaparece mientras tanto se ignora.
func Walk(ctx context.Context, root *os.Root, name string, fn func(name string, info fs.FileInfo) error) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	return walk(ctx, root, name, info, fn)
}

func walk(ctx context.Context, root *os.Root, name string, info fs.FileInfo, fn func(string, fs.FileInfo) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := fn(name, info)
	if !info.IsDir() || err != nil {
		if errors.Is(err, fs.SkipDir) {
			return nil
		}
		return err
	}
	items, err := ReadDir(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := walk(ctx, root, path.Join(name, item.Name()), item, fn); err != nil {
			return err
		}
	}
	return nil
}

// ReadDir lee una carpeta ordenada por nombre, sin seguir enlaces ni abrir los archivos: en
// Windows un archivo que el juego tiene en exclusiva no se deja abrir ni para ver su tamaño.
func ReadDir(root *os.Root, name string) ([]fs.FileInfo, error) {
	dir, err := root.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	infos := make([]fs.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if runtime.GOOS != "windows" {
			info, err = root.Lstat(path.Join(name, e.Name()))
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue // se borró mientras tanto
		}
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}
