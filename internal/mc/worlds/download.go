package worlds

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
)

// WriteZip envía un mundo entero, con el Nether y el End que tenga aparte, en un zip que se puede
// volver a subir. still se consulta antes de cada archivo y corta si devuelve un error: un mundo que
// se está usando saldría a medias. Los enlaces no se incluyen.
func (w World) WriteZip(ctx context.Context, root *os.Root, out io.Writer, still func() error) error {
	if !w.Exists {
		return fault.Conflict("ese mundo todavía no se ha creado")
	}
	zip, err := archive.NewWriter(archive.Zip, out)
	if err != nil {
		return err
	}
	for _, dir := range w.Folders {
		err := archive.Walk(ctx, root, dir, func(name string, info fs.FileInfo) error {
			switch {
			case info.IsDir():
				return zip.Dir(name, info.ModTime())
			case !info.Mode().IsRegular() || path.Base(name) == lockFile:
				return nil
			}
			if err := still(); err != nil {
				return err
			}
			return pack(ctx, root, zip, name)
		})
		if err != nil {
			return files.Explain(err)
		}
	}
	return zip.Close()
}

func pack(ctx context.Context, root *os.Root, zip *archive.Writer, name string) error {
	in, info, err := archive.OpenRegular(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // se borró mientras tanto
	}
	if err != nil {
		return err
	}
	defer in.Close()
	return zip.File(name, info.Size(), false, info.ModTime(), files.Exactly(&cancelable{ctx, in}, info.Size()))
}

// cancelable deja de leer cuando se cancela ctx.
type cancelable struct {
	ctx context.Context
	r   io.Reader
}

func (c *cancelable) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}
