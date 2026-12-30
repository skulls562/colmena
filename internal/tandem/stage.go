package tandem

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Lo que se va a subir se prepara entero en este disco, en pending/, y solo entonces se sube. Así el juego solo espera
// a que se lean sus archivos, y un corte a media subida se retoma donde iba.
const (
	pendingDir = "pending"
	batchFile  = "batch.json" // se escribe el último: sin él, lo preparado no vale
	pointFile  = "point.json.gz"

	// packLimit es lo que se junta en un paquete. Un archivo más grande va solo en el suyo.
	packLimit = 256 << 20
	// wholeRead es hasta dónde se lee un archivo a memoria para que su tamaño no pueda cambiar a mitad.
	wholeRead = 16 << 20
)

// batch es un punto preparado, a medio subir.
type batch struct {
	Ref   ref      `json:"ref"`
	Packs []string `json:"packs"`
	Sent  []string `json:"sent"`
}

// readBatch da lo que quedó preparado, si lo hay entero.
func readBatch(dir string) (batch, bool) {
	var b batch
	data, err := os.ReadFile(filepath.Join(dir, pendingDir, batchFile))
	if err != nil || json.Unmarshal(data, &b) != nil || b.Ref.none() {
		return batch{}, false
	}
	return b, true
}

func (b batch) write(dir string) error {
	return writeJSON(filepath.Join(dir, pendingDir, batchFile), b)
}

func dropBatch(dir string) error { return os.RemoveAll(filepath.Join(dir, pendingDir)) }

// stager prepara un punto.
type stager struct {
	ctx  context.Context
	seal Sealer
	dir  string // la del servidor
	work string // la de tandem para este servidor
	old  table
	// hot indica que el juego está encendido: un archivo que no deja leer se queda como estaba en el punto anterior.
	hot bool
	// full compara todas las huellas y no solo tamaños y fechas.
	full bool

	server  instance.Travel
	exclude []string
	claim   claim
	device  string

	root *os.Root
	next point
	out  *packer
}

// suspects lee toda la carpeta y da los archivos que cambiaron sin que se note en su tamaño ni en su fecha. Se hace
// antes de parar el guardado del juego, que así espera poco.
func suspects(ctx context.Context, dir string, t table) (map[string]bool, error) {
	now, err := scan(ctx, dir, t.Exclude)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := map[string]bool{}
	for name, s := range now.files {
		old, ok := t.Files[name]
		if !ok || old.Size != s.size || old.MTime != s.mtime {
			continue
		}
		if sum, _, err := hashIn(ctx, root, name); err == nil && sum != old.SHA256 {
			out[name] = true
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return out, nil
}

// stage deja en pending/ lo que cambió desde la tabla. Con none no hay nada nuevo que subir.
func (g *stager) stage(force map[string]bool) (none bool, err error) {
	if err := dropBatch(g.work); err != nil {
		return false, err
	}
	now, err := scan(g.ctx, g.dir, g.exclude)
	if err != nil {
		return false, err
	}
	if g.root, err = os.OpenRoot(g.dir); err != nil {
		return false, err
	}
	defer g.root.Close()

	g.next = point{Schema: pointSchema, Ref: g.ref(), Lineage: extend(g.old.Point, g.old.Lineage, g.claim.Nonce), Device: g.device,
		SavedAt: time.Now().UTC().Truncate(time.Second), Server: g.server, Exclude: g.exclude, Skipped: now.skipped, Dirs: now.dirs,
		Files: map[string]saved{}, Packs: map[string]packInfo{}}
	send, moved, err := g.compare(now, force)
	if err != nil {
		return false, err
	}
	same := len(send) == 0 && len(g.next.Files) == len(g.old.Files) && slices.Equal(now.dirs, g.old.Dirs) && sameTravel(g.server, g.old.Server)
	if same && !g.old.Point.none() && !g.old.Aside {
		if moved { // solo cambiaron fechas: se apuntan para no volver a leerlos
			t := g.old
			t.Files = g.next.Files
			return true, writeTable(g.seal, g.work, t)
		}
		return true, nil
	}
	send = append(send, g.sparse(now)...)
	if err := g.pack(now, send); err != nil {
		return false, errors.Join(err, dropBatch(g.work))
	}
	return false, nil
}

func (g *stager) ref() ref {
	n := 1
	if g.old.Point.Nonce == g.claim.Nonce {
		n = g.old.Point.N + 1
	}
	return ref{g.claim.Epoch, n, g.claim.Nonce, task.NewID()}
}

func sameTravel(a, b instance.Travel) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// compare apunta en next lo que sigue igual y devuelve lo que hay que subir.
func (g *stager) compare(now listing, force map[string]bool) (send []string, moved bool, err error) {
	for name, s := range now.files {
		old, ok := g.old.Files[name]
		if !ok || old.Pack == "" || old.Size != s.size || force[name] {
			send = append(send, name)
			continue
		}
		if old.MTime != s.mtime || g.full {
			sum, _, err := hashIn(g.ctx, g.root, name)
			if g.ctx.Err() != nil {
				return nil, false, g.ctx.Err()
			}
			if err != nil || sum != old.SHA256 {
				send = append(send, name) // si no se deja leer, pack decide
				continue
			}
			moved = moved || old.MTime != s.mtime
			old.MTime = s.mtime
		}
		old.Exec = g.exec(name, s)
		g.next.Files[name] = old
	}
	return send, moved, nil
}

// exec dice si un archivo se puede ejecutar. Windows no lo guarda: ahí vale lo que dijera el otro equipo.
func (g *stager) exec(name string, s stat) bool {
	return s.exec || (runtime.GOOS == "windows" && g.old.Files[name].Exec)
}

// sparse da los archivos que siguen vivos en paquetes medio vacíos: viajan otra vez para poder borrar el viejo.
func (g *stager) sparse(now listing) (send []string) {
	live := map[string]int64{}
	for _, f := range g.next.Files {
		live[f.Pack] += f.Size
	}
	for name, f := range g.next.Files {
		if live[f.Pack]*2 < g.old.Packs[f.Pack].Content {
			send = append(send, name)
		}
	}
	for _, name := range send {
		delete(g.next.Files, name)
	}
	return send
}

func (g *stager) pack(now listing, send []string) error {
	var need int64
	for _, name := range send {
		need += now.files[name].size
	}
	dir := filepath.Join(g.work, pendingDir)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	if err := files.Room(dir, need, files.MinFree); err != nil {
		return err
	}
	slices.Sort(send)
	g.out = &packer{dir: dir, packs: g.next.Packs}
	defer g.out.abort()
	for _, name := range send {
		err := g.file(name, now.files[name])
		switch {
		case err == nil, errors.Is(err, fs.ErrNotExist): // se borró mientras tanto
		case g.hot && g.ctx.Err() == nil && errors.Is(err, errUnreadable):
			// El juego lo tiene para él: vale el del punto anterior y se intentará otra vez.
			if old, ok := g.old.Files[name]; ok && old.Pack != "" {
				old.MTime = 0
				g.next.Files[name] = old
			} else {
				g.next.Skipped = append(g.next.Skipped, name)
			}
		default:
			return files.Explain(err)
		}
	}
	if err := g.out.close(); err != nil {
		return files.Explain(err)
	}
	for _, f := range g.next.Files { // los paquetes de antes que siguen haciendo falta
		if _, ok := g.next.Packs[f.Pack]; !ok {
			g.next.Packs[f.Pack] = g.old.Packs[f.Pack]
		}
	}
	data, err := g.next.encode()
	if err != nil {
		return err
	}
	if _, err := decodePoint(data, g.next.Ref); err != nil {
		return err // un punto que no se va a poder leer no se sube
	}
	if err := writeSealed(g.seal, filepath.Join(dir, pointFile), data); err != nil {
		return files.Explain(err)
	}
	if err := writeTable(g.seal, dir, g.next.table()); err != nil {
		return files.Explain(err)
	}
	return files.Explain(batch{Ref: g.next.Ref, Packs: g.out.made, Sent: []string{}}.write(g.work))
}

var errUnreadable = errors.New("no se deja leer")

// file mete un archivo en el paquete y apunta su huella, que es la de lo que se guardó de verdad.
func (g *stager) file(name string, s stat) error {
	f, info, err := archive.OpenRegular(g.root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err != nil {
		return errors.Join(errUnreadable, err)
	}
	defer f.Close()
	size := info.Size()
	var body io.Reader = reader{g.ctx, f}
	if size <= wholeRead {
		data, err := io.ReadAll(io.LimitReader(body, wholeRead+1))
		if err != nil {
			return cmp.Or(g.ctx.Err(), errors.Join(errUnreadable, err))
		}
		body, size = bytes.NewReader(data), int64(len(data))
	}
	h := sha256.New()
	pack, item, err := g.out.add(size, info.ModTime(), io.TeeReader(body, h))
	if err != nil {
		return err
	}
	g.next.Files[name] = saved{Size: size, SHA256: hex.EncodeToString(h.Sum(nil)), MTime: s.mtime, Exec: g.exec(name, s), Pack: pack, Item: item}
	return nil
}

// packer reparte archivos en paquetes numerados.
type packer struct {
	dir   string
	packs map[string]packInfo
	made  []string

	id    string
	file  *os.File
	w     *archive.Writer
	items int
	n     int64
}

func (p *packer) add(size int64, mod time.Time, r io.Reader) (id string, item int, err error) {
	if p.w != nil && p.n+size > packLimit {
		if err := p.close(); err != nil {
			return "", 0, err
		}
	}
	if p.w == nil {
		p.id, p.items, p.n = task.NewID(), 0, 0
		if p.file, err = os.OpenFile(filepath.Join(p.dir, p.id), os.O_CREATE|os.O_EXCL|os.O_RDWR, filePerm); err != nil {
			return "", 0, err
		}
		if p.w, err = archive.NewWriter(archive.TarZst, p.file); err != nil {
			return "", 0, err
		}
	}
	item = p.items
	p.items++
	p.n += size
	return p.id, item, p.w.File(strconv.Itoa(item), size, false, mod, r)
}

func (p *packer) close() error {
	if p.w == nil {
		return nil
	}
	err := errors.Join(p.w.Close(), p.file.Sync(), p.file.Close())
	p.w, p.file = nil, nil
	if err != nil {
		return err
	}
	sum, size, err := sumFile(filepath.Join(p.dir, p.id))
	if err != nil {
		return err
	}
	p.packs[p.id] = packInfo{Size: size, SHA256: sum, Content: p.n}
	p.made = append(p.made, p.id)
	return nil
}

func (p *packer) abort() {
	if p.file != nil {
		p.file.Close()
	}
}

// finishBatch da por subido lo preparado: su tabla pasa a ser la de la carpeta.
func finishBatch(k Sealer, work string, b batch) error {
	if _, err := os.Stat(filepath.Join(work, pendingDir, tableFile)); errors.Is(err, fs.ErrNotExist) && readTable(k, work).Point == b.Ref {
		return dropBatch(work) // un corte justo aquí ya la había puesto
	}
	if err := os.Rename(filepath.Join(work, pendingDir, tableFile), filepath.Join(work, tableFile)); err != nil {
		return err
	}
	return dropBatch(work)
}
