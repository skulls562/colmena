package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/task"
)

// MaxText es el tamaño máximo de un archivo que se edita en el navegador.
const MaxText = 2 << 20

// Text es un archivo de texto entero. SHA256 sirve para detectar si otro lo cambió mientras
// tanto (ver WriteText).
type Text struct {
	Path       string    `json:"path"`
	Content    string    `json:"content"`
	SHA256     string    `json:"sha256"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// OpenFile abre un archivo normal para leerlo. info.IsDir() indica que es una carpeta y
// entonces el archivo es nil.
func (f *Folder) OpenFile(p string) (*os.File, fs.FileInfo, error) {
	name, err := f.clean("path", p)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.root.Lstat(name)
	if err != nil {
		return nil, nil, Explain(err)
	}
	if isLink(info) {
		return nil, nil, fault.Invalid("path", "no se pueden abrir enlaces simbólicos")
	}
	if info.IsDir() {
		return nil, info, nil
	}
	file, info, err := archive.OpenRegular(f.root, name)
	return file, info, Explain(err)
}

// ReadText lee un archivo de texto UTF-8.
func (f *Folder) ReadText(p string) (Text, error) {
	file, info, err := f.OpenFile(p)
	if err != nil {
		return Text{}, err
	}
	if file == nil {
		return Text{}, fault.Invalid("path", "eso es una carpeta, no un archivo")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxText+1))
	if err != nil {
		return Text{}, Explain(err)
	}
	if len(data) > MaxText {
		return Text{}, fault.TooLarge("el archivo supera %d MB; descárgalo para verlo", MaxText>>20)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return Text{}, &fault.Error{Kind: fault.KindNotText, Field: "path", Message: "el archivo no es texto UTF-8; descárgalo para verlo"}
	}
	name, _ := f.clean("path", p)
	return Text{name, string(data), digest(data), info.Size(), info.ModTime().UTC().Truncate(time.Millisecond)}, nil
}

// Same indica si dos rutas son el mismo archivo, aunque se escriban distinto: Windows no
// distingue mayúsculas y además inventa nombres cortos.
func (f *Folder) Same(a, b string) bool {
	x, err1 := f.root.Stat(a)
	y, err2 := f.root.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// WriteText guarda un archivo de texto, nuevo o existente. Si expected no está vacío, falla
// cuando el contenido actual ya no es el que se leyó.
func (f *Folder) WriteText(ctx context.Context, p, content, expected string) (Entry, error) {
	if len(content) > MaxText {
		return Entry{}, fault.TooLarge("el archivo supera %d MB", MaxText>>20)
	}
	if expected != "" {
		current, err := f.hash(p)
		if err != nil {
			return Entry{}, err
		}
		if !strings.EqualFold(current, expected) {
			return Entry{}, fault.Conflict("el archivo cambió desde que lo abriste; vuelve a cargarlo")
		}
	}
	return f.Save(ctx, p, strings.NewReader(content), SaveOptions{Overwrite: true, Limit: MaxText})
}

func (f *Folder) hash(p string) (string, error) {
	file, _, err := f.OpenFile(p)
	if err != nil {
		return "", err
	}
	if file == nil {
		return "", fault.Invalid("path", "eso es una carpeta, no un archivo")
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", Explain(err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SaveOptions controla cómo se guarda un archivo.
type SaveOptions struct {
	Overwrite bool
	// Limit es el tamaño máximo en bytes.
	Limit int64
	// SHA256, si no está vacío, debe coincidir con lo recibido.
	SHA256   string
	Progress *task.Progress
}

// Save escribe un archivo desde r. Hasta que no está completo no aparece en su sitio.
func (f *Folder) Save(ctx context.Context, p string, r io.Reader, o SaveOptions) (Entry, error) {
	name, err := f.item("path", p)
	if err != nil {
		return Entry{}, err
	}
	// Se comprueba antes de recibir, para no hacer subir gigas en balde, y otra vez al final.
	if err := f.target(name, o.Overwrite); err != nil {
		return Entry{}, err
	}
	free, err := room(f.dir)
	if err != nil {
		return Entry{}, err
	}
	tmp, err := f.temp()
	if err != nil {
		return Entry{}, err
	}
	defer f.root.Remove(tmp) //nolint:errcheck // tras colocarlo ya no existe
	sum, err := f.receive(ctx, tmp, r, o.Limit, free, o.Progress)
	if err != nil {
		return Entry{}, Explain(err)
	}
	if o.SHA256 != "" && !strings.EqualFold(sum, o.SHA256) {
		return Entry{}, fault.Invalid("sha256", "la huella SHA-256 no coincide; el archivo se descartó")
	}
	if err := f.place(tmp, name, o.Overwrite); err != nil {
		return Entry{}, err
	}
	info, err := f.root.Lstat(name)
	if err != nil {
		return Entry{}, Explain(err)
	}
	return entry(name, info), nil
}

func (f *Folder) receive(ctx context.Context, tmp string, r io.Reader, limit, free int64, p *task.Progress) (sum string, err error) {
	out, err := f.root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, filePerm)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(&tracked{ctx, r, p}, min(limit, free)+1))
	switch {
	case err != nil:
		return "", err
	case n > limit:
		return "", fault.TooLarge("el archivo supera el máximo de %d MB", limit>>20)
	case n > free:
		return "", fault.NoSpace("no queda espacio en el disco")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// tracked cuenta lo leído y se detiene si se cancela.
type tracked struct {
	ctx context.Context
	r   io.Reader
	p   *task.Progress
}

func (t *tracked) Read(b []byte) (int, error) {
	if err := t.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := t.r.Read(b)
	t.p.Add(int64(n))
	return n, err
}

// target comprueba que se pueda escribir un archivo en name.
func (f *Folder) target(name string, overwrite bool) error {
	if err := f.checkNoLinks("path", name, false); err != nil {
		return err
	}
	info, err := f.root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return Explain(err)
	case isLink(info):
		return fault.Invalid("path", "no se puede escribir sobre un enlace simbólico")
	case info.IsDir():
		return fault.Conflict("ya hay una carpeta con ese nombre")
	case !overwrite:
		return &fault.Error{Kind: fault.KindConflict, Field: "overwrite", Message: "ya existe un archivo con ese nombre"}
	}
	return nil
}

// place pone en su sitio un archivo terminado y conserva los permisos del que reemplaza.
func (f *Folder) place(tmp, name string, overwrite bool) error {
	if err := f.target(name, overwrite); err != nil {
		return err
	}
	if info, err := f.root.Lstat(name); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
		if err := f.root.Chmod(tmp, execPerm); err != nil {
			return Explain(err)
		}
	}
	if err := f.root.MkdirAll(path.Dir(name), dirPerm); err != nil {
		return Explain(err)
	}
	return Explain(f.root.Rename(tmp, name))
}

// WriteZip envía una carpeta (o un archivo) como zip. Los enlaces no se incluyen.
func (f *Folder) WriteZip(ctx context.Context, w io.Writer, p string) error {
	name, err := f.clean("path", p)
	if err != nil {
		return err
	}
	return f.pack(ctx, w, archive.Zip, []string{name}, name, nil)
}

// pack añade varias rutas a un archivo comprimido, con nombres relativos a base.
func (f *Folder) pack(ctx context.Context, w io.Writer, format archive.Format, names []string, base string, p *task.Progress) error {
	out, err := archive.NewWriter(format, w)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := archive.Walk(ctx, f.root, name, func(full string, info fs.FileInfo) error {
			return f.packOne(ctx, out, full, relative(base, full), info, p)
		}); err != nil {
			return Explain(err)
		}
	}
	return out.Close()
}

func relative(base, full string) string {
	if base == "." {
		return full
	}
	return strings.TrimPrefix(strings.TrimPrefix(full, base), "/")
}

func (f *Folder) packOne(ctx context.Context, out *archive.Writer, full, name string, info fs.FileInfo, p *task.Progress) error {
	switch {
	case strings.EqualFold(full, Private):
		return fs.SkipDir
	case info.IsDir():
		if name == "" || name == "." {
			return nil
		}
		return out.Dir(name, info.ModTime())
	case !info.Mode().IsRegular():
		return nil
	}
	file, info, err := archive.OpenRegular(f.root, full)
	if err != nil {
		return err
	}
	defer file.Close()
	if name == "" {
		name = path.Base(full)
	}
	return out.File(name, info.Size(), info.Mode().Perm()&0o100 != 0, info.ModTime(), Exactly(&tracked{ctx, file, p}, info.Size()))
}

// Exactly da siempre size bytes: si el juego recorta un archivo mientras se copia, rellena
// con ceros para no romper el archivo comprimido entero.
func Exactly(r io.Reader, size int64) io.Reader {
	return io.LimitReader(io.MultiReader(r, zeros{}), size)
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }
