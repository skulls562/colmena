// Package files es el explorador de archivos de una instancia. Todo pasa por safepath y por
// os.Root: ninguna ruta ni enlace puede llegar fuera de su carpeta.
package files

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// Private es la carpeta que Colmena se reserva dentro de cada instancia: papelera y
	// archivos a medias. No se ve ni se toca desde la API, y no entra en las copias.
	Private = ".colmena"

	tmpDir     = Private + "/tmp"
	trashDir   = Private + "/trash"
	maxEntries = 5000
	dirPerm    = 0o750
	filePerm   = 0o640
	execPerm   = 0o750
	// MinFree es el espacio que siempre se deja libre en el disco.
	MinFree = 256 << 20
)

// Folder es la carpeta de una instancia.
type Folder struct {
	root *os.Root
	dir  string
}

// Open abre la carpeta de una instancia.
func Open(dir string) (*Folder, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Folder{root, dir}, nil
}

// Close suelta la carpeta.
func (f *Folder) Close() { f.root.Close() }

// Root da acceso a quien necesita recorrer la carpeta entera, como las copias.
func (f *Folder) Root() *os.Root { return f.root }

// Recover borra lo que quedó a medias si Colmena se cerró de golpe, pero respeta los
// mundos apartados («viejo-*») por si falló una marcha atrás.
func Recover(dir string) error {
	f, err := Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	items, err := archive.ReadDir(f.root, tmpDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	kept := false
	var errs []error
	for _, item := range items {
		name := item.Name()
		full := path.Join(tmpDir, name)
		if strings.HasPrefix(name, "viejo-") {
			kept = true
			continue
		}
		if item.IsDir() {
			preserve, err := hasPreserved(f.root, full)
			if err != nil {
				kept = true
				errs = append(errs, err)
				continue
			}
			if preserve {
				kept = true
				continue
			}
		}
		if err := f.root.RemoveAll(full); err != nil {
			kept = true
			errs = append(errs, err)
		}
	}
	if !kept {
		if err := f.root.Remove(tmpDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func hasPreserved(root *os.Root, dir string) (bool, error) {
	items, err := archive.ReadDir(root, dir)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(items, func(i fs.FileInfo) bool { return strings.HasPrefix(i.Name(), "viejo-") }), nil
}

// clean valida una ruta que viene de un cliente. "" es la propia carpeta.
func (f *Folder) clean(field, p string) (string, error) {
	name, err := safepath.Clean(cmp.Or(p, "."))
	if err != nil {
		return "", fault.Invalid(field, "%v", err)
	}
	first, _, _ := strings.Cut(name, "/")
	if strings.EqualFold(first, Private) || IsPrivateAlias(f.root, first) {
		return "", fault.Invalid(field, "la carpeta %s es de uso interno", Private)
	}
	if err := f.checkNoLinks(field, name, false); err != nil {
		return "", err
	}
	return name, nil
}

func isLink(info fs.FileInfo) bool {
	return info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

// checkNoLinks rechaza enlaces simbólicos (o uniones de Windows) en los segmentos intermedios
// de name y, si includeLeaf es true, también en el último segmento. Así un enlace interno a
// .colmena no permite leer ni sobrescribir la papelera ni los temporales.
func (f *Folder) checkNoLinks(field, name string, includeLeaf bool) error {
	if name == "." {
		return nil
	}
	parts := strings.Split(name, "/")
	limit := len(parts) - 1
	if includeLeaf {
		limit = len(parts)
	}
	cur := ""
	for i := range limit {
		if cur == "" {
			cur = parts[i]
		} else {
			cur += "/" + parts[i]
		}
		info, err := f.root.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return Explain(err)
		}
		if isLink(info) {
			return fault.Invalid(field, "la ruta pasa por un enlace simbólico")
		}
	}
	return nil
}

// IsPrivateAlias detecta el nombre corto que Windows inventa para la carpeta interna (COLMEN~1).
func IsPrivateAlias(root *os.Root, first string) bool {
	if runtime.GOOS != "windows" || root == nil || !strings.Contains(first, "~") {
		return false
	}
	a, err1 := root.Stat(first)
	b, err2 := root.Stat(Private)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

// item valida una ruta que debe estar dentro de la carpeta y no ser la propia carpeta.
func (f *Folder) item(field, p string) (string, error) {
	name, err := f.clean(field, p)
	if err == nil && name == "." {
		return "", fault.Invalid(field, "elige un archivo o una carpeta dentro de la instancia")
	}
	return name, err
}

// Códigos de Windows sin equivalente en io/fs.
const (
	errSharing  = syscall.Errno(32)
	errLock     = syscall.Errno(33)
	errDiskFull = syscall.Errno(112)
)

// Explain convierte un error del sistema en uno que se puede mostrar, sin rutas del equipo.
func Explain(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if _, ok := fault.As(err); ok {
		return err
	}
	windows := runtime.GOOS == "windows"
	var pe *fs.PathError
	var le *os.LinkError
	escapes := (errors.As(err, &pe) && strings.Contains(pe.Err.Error(), "escapes")) || (errors.As(err, &le) && strings.Contains(le.Err.Error(), "escapes"))
	switch {
	case escapes:
		return fault.Invalid("path", "la ruta pasa por un enlace que sale de la carpeta de la instancia")
	case errors.Is(err, archive.ErrNotRegular):
		return fault.Invalid("path", "eso no es un archivo normal")
	case errors.Is(err, fs.ErrNotExist):
		return fault.NotFound("ese archivo o carpeta no existe")
	case errors.Is(err, fs.ErrExist):
		return fault.Conflict("ya existe algo con ese nombre")
	case errors.Is(err, syscall.ENOSPC) || (windows && errors.Is(err, errDiskFull)):
		return fault.NoSpace("no queda espacio en el disco")
	case windows && (errors.Is(err, errSharing) || errors.Is(err, errLock)):
		return fault.Conflict("otro programa está usando ese archivo; apaga la instancia y vuelve a intentarlo")
	case errors.Is(err, fs.ErrPermission):
		return fault.Conflict("el sistema no permite tocar ese archivo; puede que el juego lo esté usando")
	case errors.Is(err, syscall.ENOTDIR):
		return fault.Invalid("path", "una parte de la ruta es un archivo, no una carpeta")
	}
	return err
}

// Room comprueba que quepan need bytes dejando el margen.
func Room(dir string, need, margin int64) error {
	free, err := disk.Free(dir)
	if err != nil {
		return err
	}
	if free-margin < need {
		return fault.NoSpace("no hay espacio suficiente en el disco: hacen falta %d MB y quedan %d MB", (need+margin)>>20, free>>20)
	}
	return nil
}

// Tipos de elemento.
const (
	TypeFile  = "file"
	TypeDir   = "dir"
	TypeLink  = "link"
	TypeOther = "other"
)

// Entry es un elemento de la carpeta.
type Entry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Type       string    `json:"type"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

func entry(name string, info fs.FileInfo) Entry {
	e := Entry{Name: path.Base(name), Path: name, Type: TypeOther, ModifiedAt: info.ModTime().UTC().Truncate(time.Millisecond)}
	switch mode := info.Mode(); {
	case mode.IsDir():
		e.Type = TypeDir
	case mode.IsRegular():
		e.Type, e.Size = TypeFile, info.Size()
	case isLink(info): // irregular: uniones de Windows
		e.Type = TypeLink
	}
	return e
}

// Listing es el contenido de una carpeta.
type Listing struct {
	Path      string  `json:"path"`
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

// List enseña una carpeta: primero las carpetas y luego los archivos, por nombre.
func (f *Folder) List(p string) (Listing, error) {
	name, err := f.clean("path", p)
	if err != nil {
		return Listing{}, err
	}
	info, err := f.root.Lstat(name)
	if err != nil {
		return Listing{}, Explain(err)
	}
	if isLink(info) {
		return Listing{}, fault.Invalid("path", "los enlaces simbólicos no se pueden abrir")
	}
	if !info.IsDir() {
		return Listing{}, fault.Invalid("path", "eso es un archivo, no una carpeta")
	}
	items, err := archive.ReadDir(f.root, name)
	if err != nil {
		return Listing{}, Explain(err)
	}
	out := Listing{Path: name, Entries: []Entry{}, Truncated: len(items) > maxEntries}
	for _, info := range items[:min(len(items), maxEntries)] {
		if name != "." || !strings.EqualFold(info.Name(), Private) {
			out.Entries = append(out.Entries, entry(path.Join(name, info.Name()), info))
		}
	}
	slices.SortStableFunc(out.Entries, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out, nil
}

func rank(e Entry) int {
	if e.Type == TypeDir {
		return 0
	}
	return 1
}

// temp prepara una ruta nueva para un archivo o carpeta a medias.
func (f *Folder) temp() (string, error) {
	if err := f.root.MkdirAll(tmpDir, dirPerm); err != nil {
		return "", Explain(err)
	}
	return path.Join(tmpDir, task.NewID()), nil
}

// room devuelve cuánto se puede escribir sin tocar el margen.
func room(dir string) (int64, error) {
	free, err := disk.Free(dir)
	return max(0, free-MinFree), err
}
