// Package archive crea y lee zip, tar.gz y tar.zst. Al extraer desconfía del archivo:
// rutas, enlaces y tamaños se comprueban siempre.
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/skulls562/colmena/internal/fault"
)

// Format es un formato de archivo comprimido.
type Format string

// Formatos.
const (
	Zip    Format = "zip"
	TarGz  Format = "tar.gz"
	TarZst Format = "tar.zst"
)

const (
	dirPerm  = 0o750
	filePerm = 0o640
	execPerm = 0o750
	// zstdWindow limita la memoria que un archivo ajeno puede pedir para abrirse.
	zstdWindow = 128 << 20
	copyBuffer = 128 << 10
)

// FormatOf deduce el formato por el nombre del archivo.
func FormatOf(name string) (Format, bool) {
	name = strings.ToLower(name)
	for suffix, f := range map[string]Format{".zip": Zip, ".tar.gz": TarGz, ".tgz": TarGz, ".tar.zst": TarZst} {
		if strings.HasSuffix(name, suffix) {
			return f, true
		}
	}
	return "", false
}

// Entry es un elemento de un archivo comprimido.
type Entry struct {
	Name    string
	Dir     bool
	Special bool // enlace, dispositivo u otra cosa que no es archivo ni carpeta
	Exec    bool
	Size    int64
	ModTime time.Time
}

// Writer crea un archivo comprimido.
type Writer struct {
	zip   *zip.Writer
	tar   *tar.Writer
	under io.Closer
	buf   []byte
}

// NewWriter empieza un archivo en w.
func NewWriter(f Format, w io.Writer) (*Writer, error) {
	out := &Writer{buf: make([]byte, copyBuffer)}
	switch f {
	case Zip:
		out.zip = zip.NewWriter(w)
		return out, nil
	case TarGz:
		gz := gzip.NewWriter(w)
		out.under, out.tar = gz, tar.NewWriter(gz)
		return out, nil
	case TarZst:
		zw, err := zstd.NewWriter(w, zstd.WithEncoderConcurrency(2))
		if err != nil {
			return nil, err
		}
		out.under, out.tar = zw, tar.NewWriter(zw)
		return out, nil
	}
	return nil, fmt.Errorf("formato desconocido: %q", f)
}

// Dir añade una carpeta.
func (w *Writer) Dir(name string, mod time.Time) error {
	if w.zip != nil {
		h := &zip.FileHeader{Name: name + "/", Modified: mod}
		h.SetMode(fs.ModeDir | dirPerm)
		_, err := w.zip.CreateHeader(h)
		return err
	}
	return w.tar.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: dirPerm, ModTime: mod, Format: tar.FormatPAX})
}

// File añade un archivo con los size bytes de r, que debe tenerlos.
func (w *Writer) File(name string, size int64, exec bool, mod time.Time, r io.Reader) error {
	perm := fs.FileMode(filePerm)
	if exec {
		perm = execPerm
	}
	var out io.Writer = w.tar
	var err error
	if w.zip != nil {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod}
		h.SetMode(perm)
		out, err = w.zip.CreateHeader(h)
	} else {
		err = w.tar.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: size, Mode: int64(perm), ModTime: mod, Format: tar.FormatPAX})
	}
	if err != nil {
		return err
	}
	n, err := io.CopyBuffer(struct{ io.Writer }{out}, io.LimitReader(r, size), w.buf)
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// Close termina el archivo. No cierra el destino.
func (w *Writer) Close() error {
	if w.zip != nil {
		return w.zip.Close()
	}
	return errors.Join(w.tar.Close(), w.under.Close())
}

// Read recorre un archivo en orden. progress recibe los bytes comprimidos leídos.
func Read(ctx context.Context, f Format, src io.ReaderAt, size int64, progress func(int64), fn func(Entry, io.Reader) error) error {
	return read(ctx, f, &countingReaderAt{ctx: ctx, r: src, progress: progress}, size, fn)
}

func read(ctx context.Context, f Format, counted *countingReaderAt, size int64, fn func(Entry, io.Reader) error) error {
	if f == Zip {
		return readZip(ctx, counted, size, fn)
	}
	counted.index = 0 // un tar no tiene índice: se lee de corrido
	var stream io.Reader = io.NewSectionReader(counted, 0, size)
	if f == TarGz {
		gz, err := gzip.NewReader(stream)
		if err != nil {
			return broken(ctx, err)
		}
		stream = gz
	} else {
		zr, err := zstd.NewReader(stream, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(zstdWindow))
		if err != nil {
			return broken(ctx, err)
		}
		defer zr.Close()
		stream = zr
	}
	return readTar(ctx, tar.NewReader(stream), fn)
}

func readZip(ctx context.Context, src *countingReaderAt, size int64, fn func(Entry, io.Reader) error) error {
	zr, err := zip.NewReader(src, size)
	if err != nil {
		return broken(ctx, err)
	}
	src.index = 0
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		mode := f.Mode()
		e := Entry{Name: f.Name, Dir: mode.IsDir(), Special: !mode.IsDir() && !mode.IsRegular(), Exec: mode&0o100 != 0,
			Size: int64(min(f.UncompressedSize64, 1<<62)), ModTime: f.Modified}
		if e.Dir || e.Special {
			if err := fn(e, strings.NewReader("")); err != nil {
				return err
			}
			continue
		}
		if err := openZip(ctx, f, e, fn); err != nil {
			return err
		}
	}
	return nil
}

func openZip(ctx context.Context, f *zip.File, e Entry, fn func(Entry, io.Reader) error) error {
	r, err := f.Open()
	if errors.Is(err, zip.ErrAlgorithm) {
		return fault.Invalid("path", "el zip usa una compresión o un cifrado que no se admite")
	}
	if err != nil {
		return broken(ctx, err)
	}
	defer r.Close()
	return fn(e, &sourceReader{ctx, r})
}

func readTar(ctx context.Context, tr *tar.Reader, fn func(Entry, io.Reader) error) error {
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return broken(ctx, err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue // metadatos que añade «git archive»
		}
		regular := h.Typeflag == tar.TypeReg || h.Typeflag == tar.TypeGNUSparse
		e := Entry{Name: h.Name, Dir: h.Typeflag == tar.TypeDir, Special: !regular && h.Typeflag != tar.TypeDir,
			Exec: h.Mode&0o100 != 0, Size: h.Size, ModTime: h.ModTime}
		if err := fn(e, &sourceReader{ctx, tr}); err != nil {
			return err
		}
	}
}

// broken distingue una cancelación de un archivo dañado.
func broken(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, ok := fault.As(err); ok {
		return err
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return err // falló el disco, no el archivo
	}
	return fault.Invalid("path", "el archivo comprimido está dañado o no es de ese tipo")
}

// sourceReader traduce los errores de descompresión, para no confundirlos con los del disco
// donde se escribe.
type sourceReader struct {
	ctx context.Context
	r   io.Reader
}

func (s *sourceReader) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := s.r.Read(p)
	if err != nil && err != io.EOF {
		err = broken(s.ctx, err)
	}
	return n, err
}

type countingReaderAt struct {
	ctx      context.Context
	r        io.ReaderAt
	progress func(int64)
	// index es lo que aún se puede leer del índice; 0 no lo limita.
	index int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.ReadAt(p, off)
	if c.index > 0 {
		if c.index -= int64(n); c.index <= 0 {
			return 0, fault.TooLarge("el zip tiene demasiados elementos")
		}
	}
	if c.progress != nil {
		c.progress(int64(n))
	}
	return n, err
}
