package files

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

const (
	trashItem = "item"
	trashInfo = "info.json"
	// maxTrashInfo es el tamaño de una ficha; lo que pase de ahí no la escribió Colmena.
	maxTrashInfo = 8 << 10
)

var idPattern = regexp.MustCompile(`^[a-z0-9]{10}$`)

// Mkdir crea una carpeta y las que falten por encima.
func (f *Folder) Mkdir(p string) (Entry, error) {
	name, err := f.item("path", p)
	if err != nil {
		return Entry{}, err
	}
	if _, err := f.root.Lstat(name); err == nil {
		return Entry{}, fault.Conflict("ya existe algo con ese nombre")
	}
	if err := f.root.MkdirAll(name, dirPerm); err != nil {
		return Entry{}, Explain(err)
	}
	return f.stat(name)
}

func (f *Folder) stat(name string) (Entry, error) {
	info, err := f.root.Lstat(name)
	if err != nil {
		return Entry{}, Explain(err)
	}
	return entry(name, info), nil
}

// pair valida un origen y un destino.
func (f *Folder) pair(from, to string) (src, dst string, info fs.FileInfo, err error) {
	if src, err = f.item("from", from); err != nil {
		return "", "", nil, err
	}
	if dst, err = f.item("to", to); err != nil {
		return "", "", nil, err
	}
	if info, err = f.root.Lstat(src); err != nil {
		return "", "", nil, Explain(err)
	}
	if strings.HasPrefix(dst+"/", src+"/") && dst != src {
		return "", "", nil, fault.Invalid("to", "una carpeta no puede ir dentro de sí misma")
	}
	if parent, err := f.root.Lstat(path.Dir(dst)); err != nil || isLink(parent) || !parent.IsDir() {
		return "", "", nil, fault.Invalid("to", "la carpeta de destino no existe")
	}
	return src, dst, info, nil
}

// Move mueve o renombra. Solo puede reemplazar un archivo por otro archivo.
func (f *Folder) Move(from, to string, overwrite bool) (Entry, error) {
	src, dst, info, err := f.pair(from, to)
	if err != nil {
		return Entry{}, err
	}
	// En Windows «a» y «A» son el mismo archivo: cambiar mayúsculas no es reemplazar.
	existing, err := f.root.Lstat(dst)
	if err != nil || !os.SameFile(existing, info) {
		if err := f.target(dst, overwrite && !info.IsDir()); err != nil {
			return Entry{}, err
		}
	}
	if err := f.root.Rename(src, dst); err != nil {
		return Entry{}, Explain(err)
	}
	return f.stat(dst)
}

// Copy copia un archivo o una carpeta entera. El destino no puede existir.
func (f *Folder) Copy(ctx context.Context, from, to string, p *task.Progress) error {
	src, dst, _, err := f.pair(from, to)
	if err != nil {
		return err
	}
	if _, err := f.root.Lstat(dst); err == nil {
		return fault.Conflict("ya existe algo con ese nombre")
	}
	size, err := f.size(ctx, []string{src})
	if err != nil {
		return err
	}
	if err := Room(f.dir, size, MinFree); err != nil {
		return err
	}
	p.StepCoded("Copiando", "files.step.copy", nil, size)
	tmp, err := f.temp()
	if err != nil {
		return err
	}
	defer f.root.RemoveAll(tmp) //nolint:errcheck // tras colocarlo ya no existe
	err = archive.Walk(ctx, f.root, src, func(name string, info fs.FileInfo) error {
		return f.copyOne(ctx, name, path.Join(tmp, relative(src, name)), info, p)
	})
	if err != nil {
		return Explain(err)
	}
	if _, err := f.root.Lstat(tmp); err != nil {
		return fault.Invalid("from", "los enlaces no se copian")
	}
	return Explain(f.root.Rename(tmp, dst))
}

func (f *Folder) copyOne(ctx context.Context, from, to string, info fs.FileInfo, p *task.Progress) (err error) {
	if info.IsDir() {
		return f.root.Mkdir(to, dirPerm)
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	in, _, err := archive.OpenRegular(f.root, from)
	if err != nil {
		return err
	}
	defer in.Close()
	perm := fs.FileMode(filePerm)
	if info.Mode().Perm()&0o100 != 0 {
		perm = execPerm
	}
	out, err := f.root.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, &tracked{ctx, in, p})
	return errors.Join(err, out.Close())
}

// size suma lo que ocupan varias rutas.
func (f *Folder) size(ctx context.Context, names []string) (int64, error) {
	var total int64
	for _, name := range names {
		err := archive.Walk(ctx, f.root, name, func(full string, info fs.FileInfo) error {
			if strings.EqualFold(full, Private) {
				return fs.SkipDir
			}
			if info.Mode().IsRegular() {
				total += info.Size()
			}
			return nil
		})
		if err != nil {
			return 0, Explain(err)
		}
	}
	return total, nil
}

// TrashEntry es algo borrado que se puede recuperar.
type TrashEntry struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Type      string    `json:"type"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`
	DeletedBy string    `json:"deleted_by"`
}

// Trash mueve algo a la papelera de la instancia.
func (f *Folder) Trash(p, user string) (TrashEntry, error) {
	name, err := f.item("path", p)
	if err != nil {
		return TrashEntry{}, err
	}
	return Discard(f.root, name, name, user)
}

// Discard mueve name a la papelera como si se hubiera borrado de original.
func Discard(root *os.Root, name, original, user string) (TrashEntry, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return TrashEntry{}, Explain(err)
	}
	what := entry(original, info)
	e := TrashEntry{task.NewID(), original, what.Type, what.Size, time.Now().UTC().Truncate(time.Millisecond), user}
	data, err := json.Marshal(e)
	if err != nil {
		return TrashEntry{}, err
	}
	dir := path.Join(trashDir, e.ID)
	if err := root.MkdirAll(dir, dirPerm); err != nil {
		return TrashEntry{}, Explain(err)
	}
	err = root.WriteFile(path.Join(dir, trashInfo), data, filePerm)
	if err == nil {
		err = root.Rename(name, path.Join(dir, trashItem))
	}
	if err != nil {
		return TrashEntry{}, Explain(errors.Join(err, root.RemoveAll(dir)))
	}
	return e, nil
}

// TrashList enseña la papelera, lo último borrado primero.
func (f *Folder) TrashList() ([]TrashEntry, error) {
	out := []TrashEntry{}
	items, err := archive.ReadDir(f.root, trashDir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, Explain(err)
	}
	for _, item := range items {
		if e, err := f.trashed(item.Name()); err == nil {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b TrashEntry) int { return b.DeletedAt.Compare(a.DeletedAt) })
	return out[:min(len(out), maxEntries)], nil
}

// trashed lee la ficha de algo borrado. El juego puede escribir en su carpeta, así que la
// ficha se valida como si viniera de fuera.
func (f *Folder) trashed(id string) (TrashEntry, error) {
	missing := fault.NotFound("eso ya no está en la papelera")
	if !idPattern.MatchString(id) {
		return TrashEntry{}, missing
	}
	file, _, err := archive.OpenRegular(f.root, path.Join(trashDir, id, trashInfo))
	if err != nil {
		return TrashEntry{}, missing
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTrashInfo))
	var e TrashEntry
	if err != nil || json.Unmarshal(data, &e) != nil {
		return TrashEntry{}, missing
	}
	if e.Path, err = f.item("path", e.Path); err != nil {
		return TrashEntry{}, missing
	}
	e.ID = id
	return e, nil
}

// Untrash devuelve algo a su sitio.
func (f *Folder) Untrash(id string) (Entry, error) {
	e, err := f.trashed(id)
	if err != nil {
		return Entry{}, err
	}
	if _, err := f.root.Lstat(e.Path); err == nil {
		return Entry{}, fault.Conflict("ya hay algo en %s; muévelo antes de restaurar", e.Path)
	}
	if err := f.root.MkdirAll(path.Dir(e.Path), dirPerm); err != nil {
		return Entry{}, Explain(err)
	}
	dir := path.Join(trashDir, id)
	if err := f.root.Rename(path.Join(dir, trashItem), e.Path); err != nil {
		return Entry{}, Explain(err)
	}
	if err := f.root.RemoveAll(dir); err != nil {
		return Entry{}, Explain(err)
	}
	return f.stat(e.Path)
}

// EmptyTrash borra la papelera para siempre.
func (f *Folder) EmptyTrash() error { return Explain(f.root.RemoveAll(trashDir)) }

// Compress crea un archivo comprimido; el formato lo da su extensión.
func (f *Folder) Compress(ctx context.Context, paths []string, to string, p *task.Progress) error {
	dst, format, err := f.archiveTarget(to)
	if err != nil {
		return err
	}
	if len(paths) == 0 || len(paths) > maxEntries {
		return fault.Invalid("paths", "elige entre 1 y %d elementos", maxEntries)
	}
	names := make([]string, 0, len(paths))
	for _, one := range paths {
		name, err := f.clean("paths", one)
		if err != nil {
			return err
		}
		names = append(names, name)
	}
	size, err := f.size(ctx, names)
	if err != nil {
		return err
	}
	if err := Room(f.dir, size, MinFree); err != nil {
		return err
	}
	p.StepCoded("Comprimiendo", "files.step.compress", nil, size)
	tmp, err := f.temp()
	if err != nil {
		return err
	}
	defer f.root.Remove(tmp) //nolint:errcheck // tras colocarlo ya no existe
	out, err := f.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return Explain(err)
	}
	err = f.pack(ctx, out, format, names, commonParent(names), p)
	if err := errors.Join(err, out.Close()); err != nil {
		return Explain(err)
	}
	return f.place(tmp, dst, false)
}

func (f *Folder) archiveTarget(to string) (string, archive.Format, error) {
	dst, err := f.item("to", to)
	if err != nil {
		return "", "", err
	}
	format, ok := archive.FormatOf(dst)
	if !ok {
		return "", "", fault.Invalid("to", "el nombre debe terminar en .zip, .tar.gz o .tar.zst")
	}
	return dst, format, f.target(dst, false)
}

// commonParent devuelve la carpeta que contiene todas las rutas, o "." si no comparten.
func commonParent(names []string) string {
	parent := path.Dir(names[0])
	for _, name := range names[1:] {
		if path.Dir(name) != parent {
			return "."
		}
	}
	return parent
}

// Extract descomprime un archivo en la carpeta to, que se crea si falta. Primero lo
// descomprime entero aparte: si algo está mal, la instancia no se toca.
func (f *Folder) Extract(ctx context.Context, from, to string, overwrite bool, p *task.Progress) error {
	dst, err := f.clean("to", to)
	if err != nil {
		return err
	}
	if err := f.checkNoLinks("to", dst, true); err != nil {
		return err
	}
	format, ok := archive.FormatOf(from)
	if !ok {
		return fault.Invalid("path", "solo se pueden extraer archivos .zip, .tar.gz y .tar.zst")
	}
	src, info, err := f.OpenFile(from)
	if err != nil {
		return err
	}
	if src == nil {
		return fault.Invalid("path", "eso es una carpeta, no un archivo")
	}
	defer src.Close()
	if err := Room(f.dir, 1, MinFree); err != nil {
		return err
	}
	limit, err := room(f.dir)
	if err != nil {
		return err
	}
	tmp, err := f.temp()
	if err != nil {
		return err
	}
	defer f.root.RemoveAll(tmp) //nolint:errcheck // lo que quede se borra al arrancar
	if err := f.root.Mkdir(tmp, dirPerm); err != nil {
		return Explain(err)
	}
	p.StepCoded("Extrayendo", "files.step.extract", nil, info.Size())
	summary, err := archive.Extract(ctx, f.root, tmp, format, src, info.Size(), archive.Limits{Bytes: limit}, safepath.Clean, p.Add, nil)
	if err != nil {
		return Explain(err)
	}
	if summary.Skipped > 0 {
		p.MessageCoded("Se omitieron enlaces o archivos especiales del archivo comprimido", "files.msg.skipped_special", nil)
	}
	return f.merge(ctx, tmp, dst, overwrite)
}

// merge coloca el árbol tmp sobre dst. Comprueba todos los choques antes de mover nada.
func (f *Folder) merge(ctx context.Context, tmp, dst string, overwrite bool) error {
	place := func(name string) string { return path.Join(dst, relative(tmp, name)) }
	err := archive.Walk(ctx, f.root, tmp, func(name string, info fs.FileInfo) error {
		target := place(name)
		if _, err := f.clean("path", target); err != nil {
			return err // la carpeta interna, también por su nombre corto de Windows
		}
		if !info.IsDir() {
			if err := f.target(target, overwrite); err != nil {
				if fault.Is(err, fault.KindInvalid) {
					return err
				}
				return fault.Conflict("%s: %s", target, fault.Text(err))
			}
			return nil
		}
		if there, err := f.root.Lstat(target); err == nil {
			if isLink(there) {
				return fault.Invalid("path", "%s: hay un enlace simbólico en esa ruta", target)
			}
			if !there.IsDir() {
				return fault.Conflict("%s: ya hay un archivo con ese nombre", target)
			}
		}
		return nil
	})
	if err != nil {
		return Explain(err)
	}
	return Explain(archive.Walk(context.WithoutCancel(ctx), f.root, tmp, func(name string, info fs.FileInfo) error {
		target := place(name)
		if info.IsDir() {
			if _, err := f.root.Lstat(target); err == nil {
				return nil
			}
			if err := f.root.MkdirAll(path.Dir(target), dirPerm); err != nil {
				return err
			}
			if err := f.root.Rename(name, target); err != nil {
				return err
			}
			return fs.SkipDir
		}
		return f.root.Rename(name, target)
	}))
}
