package tandem

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
)

// bring pone en la carpeta el punto target. Lo que hubiera aquí y no esté en él se guarda antes como un servidor aparte.
func (j *job) bring(ctx context.Context, remote cloud.Remote, target ref) error {
	s, sv := j.s, j.sv
	work := s.work(sv.id)
	t := readTable(s.Sealer, work)
	if target.none() || (t.Point == target && !t.Aside) {
		return nil // lo de aquí parte de lo último: se enciende y, si cambió, se sube
	}
	p, err := s.fetchPoint(ctx, remote, sv, target)
	if err != nil {
		return err
	}
	if err := fits(p); err != nil {
		return err
	}
	j.step(PhaseReading, "Comparando los archivos", "sync.step.compare", 0)
	local, err := snapshot(ctx, j.inst.Dir(), cmpExclude(t.Exclude, j.inst.Template().Backup.Exclude))
	if err != nil {
		return files.Explain(err)
	}
	if !sameFiles(local.Files, p.Files) || !sameDirs(local, p) {
		if err := j.aside(ctx, t, local, p.Ref, p.Lineage); err != nil {
			return err
		}
		if err := j.place(ctx, remote, p, local); err != nil {
			return err
		}
	}
	if err := s.Manager.Adopt(ctx, sv.id, p.Server); err != nil {
		return err
	}
	next, err := settled(ctx, j.inst.Dir(), p)
	if err != nil {
		return files.Explain(err)
	}
	return files.Explain(writeTable(s.Sealer, work, next))
}

// ready deja el servidor en condiciones de encenderse en este equipo, que puede tener otro sistema.
func (j *job) ready(ctx context.Context) error {
	if j.s.Ready == nil {
		return nil
	}
	return j.s.Ready(ctx, j.inst, func(step string) { j.p.Step(step, 0) })
}

func cmpExclude(have, want []string) []string {
	if have != nil {
		return have
	}
	return want
}

func sameFiles(a, b map[string]saved) bool {
	if len(a) != len(b) {
		return false
	}
	for name, x := range a {
		if y, ok := b[name]; !ok || x.SHA256 != y.SHA256 {
			return false
		}
	}
	return true
}

func sameDirs(local table, p point) bool {
	return slices.Equal(slices.Sorted(slices.Values(local.Dirs)), slices.Sorted(slices.Values(p.Dirs)))
}

// settled es la tabla de un punto que ya está en la carpeta, con las fechas de este disco.
func settled(ctx context.Context, dir string, p point) (table, error) {
	t := p.table()
	now, err := scan(ctx, dir, p.Exclude)
	if err != nil {
		return table{}, err
	}
	for name, f := range t.Files {
		f.MTime = 0
		if s, ok := now.files[name]; ok && s.size == f.Size {
			f.MTime = s.mtime
		}
		t.Files[name] = f
	}
	t.Dirs = now.dirs
	return t, nil
}

// fits comprueba que los nombres de un punto quepan en este sistema sin pisarse: ni Windows ni macOS distinguen
// mayúsculas (un disco de Mac que sí las distinga es la excepción y aquí se trata igual).
func fits(p point) error {
	seen := map[string]bool{}
	check := func(name string) error {
		bad := !utf8.ValidString(name) || name == "." || !fs.ValidPath(name) || !filepath.IsLocal(filepath.FromSlash(name)) ||
			(runtime.GOOS == "windows" && strings.ContainsAny(name, `<>:"|?*\`))
		key := name
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			key = strings.ToLower(name)
		}
		if bad || seen[key] {
			return conflict("sync.names", "hay archivos con nombres que este sistema no admite; no se tocó nada", map[string]string{"name": strings.ToValidUTF8(name, "?")})
		}
		seen[key] = true
		return nil
	}
	for name := range p.Files {
		if err := check(name); err != nil {
			return err
		}
	}
	for _, name := range p.Dirs {
		if err := check(name); err != nil {
			return err
		}
	}
	return nil
}

// aside guarda lo de esta carpeta como un servidor nuevo, si tiene algo que no está en el punto at.
func (j *job) aside(ctx context.Context, t, local table, at ref, lineage []ref) error {
	if len(local.Files) == 0 || (sameFiles(local.Files, t.Files) && (t.Aside || follows(at, lineage, t.Point))) {
		return nil
	}
	j.step(PhaseCopying, "Guardando aparte lo de este equipo", "sync.step.aside", 0)
	made, err := j.separate(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		j.s.Log.Error("guardar una copia aparte", "instance", j.sv.id, "error", err)
		return conflict("sync.copy_failed", "no se pudo guardar aparte lo de este equipo; no se tocó nada: "+fault.Text(files.Explain(err)), nil)
	}
	local.Aside, local.Point, local.Lineage, local.Server = true, t.Point, t.Lineage, t.Server
	err = j.s.change(j.sv, func(l *link) {
		l.Copies = append(l.Copies, made)
		l.Copies = l.Copies[max(0, len(l.Copies)-maxCopies):]
	})
	j.s.Audit("", "sync.copy", j.sv.id, made.Instance, nil)
	return errors.Join(err, files.Explain(writeTable(j.s.Sealer, j.s.work(j.sv.id), local)))
}

// separate crea el servidor aparte y comprueba cada archivo. Queda apagado, con otro puerto y sin sincronizar.
func (j *job) separate(ctx context.Context) (SeparateCopy, error) {
	s := j.s
	now := s.Now()
	device := s.deviceName(s.account(j.sv.owner))
	tail := " (copia de «" + shorten(device, 20) + "» del " + now.UTC().Format("02/01 15:04 UTC") + ")"
	name := shorten(j.inst.View().Name, max(1, maxServerName-utf8.RuneCountInString(tail))) + tail
	made, done, err := s.Manager.DuplicatePrivate(ctx, j.sv.id, instance.Input{Name: &name})
	if err != nil {
		return SeparateCopy{}, err
	}
	b, err := s.Backups.Take(ctx, j.inst, backup.Request{Name: "Copia aparte", Reason: backup.ReasonSync}, j.p)
	if err == nil {
		err = s.Backups.Unpack(ctx, j.sv.id, b.ID, made.Dir(), j.p)
		if err == nil && s.Detach != nil {
			err = s.Detach(made)
		}
		j.drop(b.ID)
	}
	done(err)
	if err != nil {
		return SeparateCopy{}, errors.Join(err, s.Manager.Purge(context.WithoutCancel(ctx), made.ID()))
	}
	return SeparateCopy{made.ID(), name, now.UTC().Truncate(time.Second)}, nil
}

const maxServerName = 60

func shorten(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return strings.TrimSpace(string(r[:max(0, n-1)])) + "…"
}

// drop borra una copia de paso.
func (j *job) drop(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), startWait)
	defer cancel()
	if _, err := j.s.Backups.Delete(ctx, j.sv.id, id); err != nil {
		j.s.Log.Warn("borrar una copia de paso", "instance", j.sv.id, "error", err)
	}
}

// place monta una copia normal con el punto, la comprueba entera y la coloca como cualquier restauración.
func (j *job) place(ctx context.Context, remote cloud.Remote, p point, local table) error {
	dir := filepath.Join(j.s.work(j.sv.id), "incoming")
	if err := errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, dirPerm)); err != nil {
		return files.Explain(err)
	}
	defer os.RemoveAll(dir)
	// La copia montada, la admitida, lo extraído y lo de antes: se mira al principio para no quedarse a la mitad.
	if err := files.Room(dir, max(3*p.size(), p.packsSize()), files.MinFree); err != nil {
		return err
	}
	name := filepath.Join(dir, "copia.tar.zst")
	if err := j.assemble(ctx, remote, dir, name, p, local); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return files.Explain(err)
	}
	j.step(PhaseFetching, "Colocando los archivos", "sync.step.place", 0)
	b, err := j.s.Backups.ImportSync(ctx, j.sv.id, name, j.p)
	if err != nil {
		return files.Explain(err)
	}
	if err := os.Remove(name); err != nil {
		j.s.Log.Warn("borrar un archivo de paso", "error", err)
	}
	defer j.drop(b.ID)
	j.blocked, err = j.s.Backups.RestoreSync(ctx, j.inst, b.ID, j.p)
	return files.Explain(err)
}

// piece es un sitio de la carpeta en el que va un contenido.
type piece struct {
	name string
	saved
}

func (j *job) assemble(ctx context.Context, remote cloud.Remote, dir, name string, p point, local table) error {
	out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	defer out.Close()
	a, err := backup.NewAssembler(out, backup.Manifest{ID: p.Ref.ID, Instance: j.sv.id, InstanceName: p.Server.Name, Template: p.Server.Template,
		CreatedAt: p.SavedAt, Exclude: p.Exclude, Skipped: p.Skipped}, p.Dirs)
	if err != nil {
		return err
	}
	// Lo que ya está igual en este disco no se baja otra vez.
	here := map[string]string{}
	for n, f := range local.Files {
		here[f.SHA256] = n
	}
	wanted, total := map[string][]piece{}, int64(0)
	root, err := os.OpenRoot(j.inst.Dir())
	if err != nil {
		return err
	}
	defer root.Close()
	for n, f := range p.Files {
		if from, ok := here[f.SHA256]; ok {
			if err := addLocal(a, root, from, piece{n, f}); err != nil {
				return err
			}
			continue
		}
		if len(wanted[f.Pack]) == 0 {
			total += p.Packs[f.Pack].Size
		}
		wanted[f.Pack] = append(wanted[f.Pack], piece{n, f})
	}
	j.step(PhaseFetching, "Trayendo lo último de la nube", "sync.step.download", total)
	for id, pieces := range wanted {
		if err := j.unpack(ctx, remote, dir, id, p.Packs[id], pieces, a); err != nil {
			return err
		}
	}
	return errors.Join(a.Close(), out.Sync(), out.Close())
}

func (x piece) manifest() backup.ManifestFile {
	return backup.ManifestFile{Path: x.name, Size: x.Size, SHA256: x.SHA256}
}

func addLocal(a *backup.Assembler, root *os.Root, from string, x piece) error {
	f, _, err := archive.OpenRegular(root, from)
	if err != nil {
		return err
	}
	defer f.Close()
	return a.Add(x.manifest(), x.Exec, time.Unix(0, x.MTime), f)
}

// unpack baja un paquete, comprueba que es el que dice el punto y reparte sus archivos.
func (j *job) unpack(ctx context.Context, remote cloud.Remote, dir, id string, info packInfo, pieces []piece, a *backup.Assembler) error {
	name := filepath.Join(dir, id)
	if err := j.download(ctx, remote, packName(j.s.read(j.sv).Server, id), name, info); err != nil {
		return err
	}
	defer os.Remove(name)
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	byItem := map[string]piece{}
	for _, x := range pieces {
		byItem[strconv.Itoa(x.Item)] = x
	}
	left, entries, contentLeft := len(pieces), 0, info.Content
	err = archive.Read(ctx, archive.TarZst, f, info.Size, func(int64) {}, func(e archive.Entry, r io.Reader) error {
		entries++
		if e.Dir || e.Special || e.Size < 0 || e.Size > contentLeft || entries > maxFiles {
			return errPoint
		}
		contentLeft -= e.Size
		x, ok := byItem[e.Name]
		if !ok {
			return nil
		}
		if e.Size != x.Size {
			return errPoint
		}
		delete(byItem, e.Name)
		left--
		return a.Add(x.manifest(), x.Exec, time.Unix(0, x.MTime), r)
	})
	if err == nil && left != 0 {
		err = errPoint
	}
	return err
}

// capped corta una bajada que manda más de lo que decía.
type capped struct {
	w    io.Writer
	left int64
	done int64
	add  func(int64)
}

func (c *capped) Write(b []byte) (int, error) {
	if c.left -= int64(len(b)); c.left < 0 {
		return 0, errPoint
	}
	n, err := c.w.Write(b)
	c.done += int64(n)
	c.add(int64(n))
	return n, err
}

func (c *capped) Reset() error {
	switch x := c.w.(type) {
	case interface{ Reset() }:
		x.Reset()
	case *os.File:
		if err := x.Truncate(0); err != nil {
			return err
		}
		if _, err := x.Seek(0, io.SeekStart); err != nil {
			return err
		}
	default:
		return errors.New("el destino no se puede reiniciar")
	}
	if c.done > 0 {
		c.add(-c.done)
	}
	c.left += c.done
	c.done = 0
	return nil
}

var _ cloud.Resetter = (*capped)(nil)

func (j *job) download(ctx context.Context, remote cloud.Remote, from, to string, info packInfo) error {
	f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	w := &capped{w: f, left: info.Size, add: j.add}
	err = remote.Get(ctx, from, w)
	if cerr := f.Close(); err == nil && cerr != nil {
		return cerr
	}
	if w.left < 0 {
		return errPoint
	}
	if err != nil {
		return j.s.Cloud.Explain(ctx, err)
	}
	if sum, n, err := sumFile(to); err != nil || n != info.Size || sum != info.SHA256 {
		return cmp.Or(err, errPoint)
	}
	return nil
}

const pointsDir = "points"

func (s *Service) pointFile(sv *server, r ref) string {
	return filepath.Join(s.work(sv.id), pointsDir, r.String()+".json.gz")
}

// fetchPoint lee un punto, de este disco si ya se había bajado.
func (s *Service) fetchPoint(ctx context.Context, remote cloud.Remote, sv *server, r ref) (point, error) {
	name := s.pointFile(sv, r)
	if data, err := readSealed(s.Sealer, name); err == nil {
		if p, err := decodePoint(data, r); err == nil {
			return p, nil
		}
	}
	p, err := s.readPoint(ctx, remote, s.read(sv).Server, r)
	if err != nil {
		return point{}, err
	}
	data, err := p.encode()
	if err != nil {
		return point{}, err
	}
	return p, s.savePoint(sv, r, data)
}

// readPoint baja un punto y lo comprueba.
func (s *Service) readPoint(ctx context.Context, remote cloud.Remote, server string, r ref) (point, error) {
	var buf bytes.Buffer
	w := &capped{w: &buf, left: maxPoint, add: func(int64) {}}
	if err := remote.Get(ctx, pointName(server, r), w); err != nil {
		if w.left < 0 {
			return point{}, errPoint
		}
		return point{}, s.Cloud.Explain(ctx, err)
	}
	return decodePoint(buf.Bytes(), r)
}

func (s *Service) savePoint(sv *server, r ref, data []byte) error {
	name := s.pointFile(sv, r)
	if err := os.MkdirAll(filepath.Dir(name), dirPerm); err != nil {
		return err
	}
	return writeSealed(s.Sealer, name, data)
}
