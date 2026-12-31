package loan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
)

// have es un archivo de un servidor de este equipo. Sent es la huella con la que sale: distinta de Local si al salir se le
// vacían las claves.
type have struct {
	Size  int64  `json:"size"` // la que sale
	Local string `json:"local"`
	Sent  string `json:"sent"`
}

func (h have) cleared() bool { return h.Sent != h.Local }

// tree es la carpeta de un servidor vista desde fuera.
type tree struct {
	Files map[string]have `json:"files"`
	Dirs  []string        `json:"dirs"`
	// Stay es lo que no sale: claves enteras, el programa del servidor y nombres que otro sistema no admite.
	Stay []string `json:"stay"`
	// Odd son los de Stay que saldrían si no fuera por su nombre: hay que decirlo.
	Odd []string `json:"odd"`
}

// look recorre la carpeta de un servidor apagado y calcula todas las huellas.
func look(ctx context.Context, inst *instance.Instance, secrets []string) (tree, error) {
	out := tree{Files: map[string]have{}, Dirs: []string{}, Stay: []string{}}
	exclude, err := glob.Parse(inst.Template().Backup.Exclude)
	if err != nil {
		return out, err
	}
	folder, err := files.Open(inst.Dir())
	if err != nil {
		return out, err
	}
	defer folder.Close()
	root := folder.Root()
	err = archive.Walk(ctx, root, ".", func(name string, info fs.FileInfo) error {
		skip := func() error {
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case name == ".":
			return nil
		case strings.EqualFold(name, files.Private) || exclude.Match(name):
			return skip()
		case !usable(name):
			out.Stay = append(out.Stay, name)
			if backup.Travels(name) && !backup.SecretFile(name) {
				out.Odd = append(out.Odd, strings.ToValidUTF8(name, "?"))
			}
			return skip()
		case info.IsDir():
			out.Dirs = append(out.Dirs, name)
			return nil
		case !info.Mode().IsRegular():
			return nil // los enlaces no salen, y al restaurar se quedan
		}
		body, _, err := outgoing(root, name, secrets)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer body.Close()
		sent := sha256.New()
		n, err := io.Copy(sent, reader{ctx, body})
		h := have{Size: n, Sent: hex.EncodeToString(sent.Sum(nil))}
		if h.Local = h.Sent; body.raw != nil {
			h.Local = sumOf(body.raw)
		}
		out.Files[name] = h
		return err
	})
	return out, err
}

func sumOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// body es un archivo tal como sale. raw es su contenido de verdad si se le vació algo.
type body struct {
	io.Reader
	io.Closer
	raw []byte
}

// outgoing abre un archivo para mandarlo, con las claves conocidas vacías.
func outgoing(root *os.Root, name string, secrets []string) (body, time.Time, error) {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return body{}, time.Time{}, err
	}
	if info.Size() > backup.MaxRedacted {
		return body{Reader: f, Closer: f}, info.ModTime(), nil
	}
	data, err := io.ReadAll(io.LimitReader(f, backup.MaxRedacted+1))
	if err != nil {
		return body{}, time.Time{}, errors.Join(err, f.Close())
	}
	if clean, changed := backup.Redact(name, data, secrets); changed {
		return body{bytes.NewReader(clean), f, data}, info.ModTime(), nil
	}
	return body{Reader: bytes.NewReader(data), Closer: f}, info.ModTime(), nil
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

// locals son las huellas de lo que hay en este equipo.
func (t tree) locals() map[string]string {
	out := map[string]string{}
	for name, f := range t.Files {
		out[name] = f.Local
	}
	return out
}

// digest resume una carpeta entera en una huella.
func digest(sums map[string]string) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(sums)) {
		io.WriteString(h, name+"\x00"+sums[name]+"\n") //nolint:errcheck // una huella no falla
	}
	return hex.EncodeToString(h.Sum(nil))
}
