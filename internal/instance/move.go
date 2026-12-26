package instance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/task"
)

// Una mudanza copia, comprueba y solo entonces borra. Lo guardado dice siempre cuál es la buena:
//
//	Move.To    se está copiando ahí; la buena sigue siendo la de antes y lo copiado sobra
//	Move.Old   ya vale la nueva; la de antes está por borrar
//
// Así un apagón en cualquier punto deja el servidor entero en una de las dos (ver finishMove).

// Move es una mudanza sin terminar.
type Move struct {
	To  string `json:"to,omitempty"`
	Old string `json:"old,omitempty"`
}

const (
	moving     = "se está moviendo de carpeta"
	copyBuffer = 1 << 20
	// mapFiles son los dibujos del mapa: se rehacen solos, también mientras dura la mudanza.
	mapFiles = files.Private + "/mapa"
)

// Mover es una mudanza lista para empezar.
type Mover struct {
	m       *Manager
	i       *Instance
	from    string
	to      string
	opened  bool
	release func()
}

// PlanMove reserva una instancia apagada para llevarla a otra carpeta; vacía, a la de los servidores. Hay que llamar a
// Run y después, siempre, a Close.
func (m *Manager) PlanMove(ctx context.Context, id, dir string) (*Mover, error) {
	if m.opts.Places == nil {
		return nil, conflict("en este sistema los servidores van en la carpeta de datos")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	if !ok {
		return nil, errNotFound
	}
	release, err := i.Seize(moving)
	if err != nil {
		return nil, err
	}
	v := &Mover{m: m, i: i, release: release}
	if err := v.plan(ctx, strings.TrimSpace(dir)); err != nil {
		release()
		return nil, err
	}
	return v, nil
}

func (v *Mover) plan(ctx context.Context, dir string) error {
	m, i := v.m, v.i
	i.mu.Lock()
	idle, here, err := i.idle(), i.dir, i.reachable()
	name, unfinished := i.cfg.Name, i.cfg.Move
	i.mu.Unlock()
	if !idle {
		return conflict("apaga el servidor antes de moverlo de carpeta")
	}
	if err != nil {
		return err
	}
	if unfinished != (Move{}) {
		if err := m.finishMove(i); err != nil {
			return conflict("quedan restos de la mudanza anterior en %s: %v", unfinished.To+unfinished.Old, err)
		}
	}
	if dir == "" && filepath.Dir(here) == m.placeRoot() {
		return conflict("el servidor ya está en esa carpeta")
	}
	to, err := m.newPlace(ctx, dir, i.id, name)
	if err != nil {
		return err
	}
	if to == "" {
		to = m.ownDir(i.id)
	}
	if _, err := os.ReadDir(to); err == nil && dir == "" {
		return conflict("ya hay algo en %s", to)
	}
	v.from, v.to = here, to
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.saveMove(i.cfg.Dir, Move{To: to}); err != nil {
		return err
	}
	i.unsleep() // se atendía con los archivos de la carpeta de antes
	return nil
}

func (m *Manager) placeRoot() string {
	if m.servers != "" {
		return m.servers
	}
	return m.instancesDir()
}

// saveMove guarda dónde está la instancia y cómo va su mudanza. Llamar con mu.
func (i *Instance) saveMove(dir string, mv Move) error {
	cfg := i.cfg
	cfg.Dir, cfg.Move = dir, mv
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := i.m.save(ctx, i.id, cfg, i.createdAt, i.updatedAt); err != nil {
		return err
	}
	i.cfg = cfg
	return nil
}

// Close suelta la instancia. Si la mudanza no llegó a valer, quita lo copiado.
func (v *Mover) Close() {
	v.i.mu.Lock()
	half := v.i.cfg.Move.To != ""
	v.i.mu.Unlock()
	if half {
		if !v.opened {
			v.i.mu.Lock()
			err := v.i.saveMove(v.i.cfg.Dir, Move{})
			v.i.mu.Unlock()
			if err != nil {
				v.m.log.Warn("limpiar una mudanza no iniciada", "instance", v.i.id, "folder", v.to, "error", err)
			}
		} else if err := v.m.finishMove(v.i); err != nil {
			v.m.log.Warn("quitar una mudanza a medias", "instance", v.i.id, "folder", v.to, "error", err)
		}
	}
	v.release()
	v.i.mu.Lock()
	defer v.i.mu.Unlock()
	v.i.resleep()
}

// Run hace la mudanza. Si falla o se cancela, la instancia sigue entera donde estaba.
func (v *Mover) Run(ctx context.Context, p *task.Progress) error {
	src, err := os.OpenRoot(v.from)
	if err != nil {
		return fmt.Errorf("abrir la carpeta: %w", err)
	}
	defer src.Close()
	p.StepCoded("Mirando los archivos", "instance.move.step.scan", nil, 0)
	list, size, err := walk(ctx, src)
	if err != nil {
		return err
	}
	if _, err := v.m.openPlace(v.to, v.i.id); err != nil {
		return err
	}
	v.opened = true
	if err := files.Room(v.to, size, files.MinFree); err != nil {
		return err
	}
	dst, err := os.OpenRoot(v.to)
	if err != nil {
		return err
	}
	defer dst.Close()
	p.StepCoded("Copiando", "instance.move.step.copy", nil, size)
	if err := copyTree(ctx, src, dst, list, p); err != nil {
		return err
	}
	p.StepCoded("Comprobando la copia", "instance.move.step.verify", nil, size)
	if err := verifyTree(ctx, src, dst, list, p); err != nil {
		return err
	}
	if err := errors.Join(src.Close(), dst.Close()); err != nil {
		return err
	}
	if err := v.commit(); err != nil {
		return err
	}
	// Desde aquí la buena es la nueva: nada de lo que falle deshace la mudanza.
	p.StepCoded("Borrando la carpeta de antes", "instance.move.step.cleanup", nil, 0)
	if err := v.m.finishMove(v.i); err != nil {
		v.m.log.Warn("borrar la carpeta de antes", "instance", v.i.id, "folder", v.from, "error", err)
		p.MessageCoded("El servidor ya está en su carpeta nueva, pero la de antes no se pudo borrar del todo: "+v.from+". Colmena lo intentará otra vez al arrancar.", "instance.move.msg.leftover", map[string]string{"dir": v.from})
	}
	return nil
}

// commit hace que valga la carpeta nueva.
func (v *Mover) commit() error {
	i := v.i
	i.mu.Lock()
	defer i.mu.Unlock()
	dir := v.to
	if dir == v.m.ownDir(i.id) {
		dir = ""
	}
	if err := i.saveMove(dir, Move{Old: v.from}); err != nil {
		return err
	}
	i.dir = v.to
	return nil
}

// finishMoves termina, al arrancar, las mudanzas que cortó un apagón.
func (m *Manager) finishMoves() {
	for _, i := range m.all() {
		i.mu.Lock()
		pending := i.cfg.Move != (Move{})
		i.mu.Unlock()
		if !pending {
			continue
		}
		release, err := i.Seize(moving)
		if err != nil {
			m.log.Warn("quedan restos de una mudanza", "instance", i.id, "error", err)
			continue
		}
		err = m.finishMove(i)
		release()
		if err != nil {
			m.log.Warn("quedan restos de una mudanza", "instance", i.id, "error", err)
		}
	}
}

// finishMove borra la carpeta que sobra de una mudanza: lo copiado a medias o la de antes.
func (m *Manager) finishMove(i *Instance) error {
	i.mu.Lock()
	mv, dir, reachErr := i.cfg.Move, i.dir, i.reachable()
	i.mu.Unlock()
	if mv == (Move{}) {
		return nil
	}
	spare := mv.To + mv.Old // solo hay una
	if overlap(spare, dir) {
		return errors.New("es la carpeta en uso")
	}
	if mv.Old != "" {
		if reachErr != nil {
			return reachErr
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() || markerOf(dir) != i.id {
			return errors.New("la carpeta nueva no está completa; se conserva la anterior")
		}
	}
	// Un apagón podría deshacer lo último que se guardó, y entonces la buena sería la que se va a borrar.
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := m.opts.Store.Sync(ctx); err != nil {
		return err
	}
	if err := m.sweep(spare, i.id); err != nil {
		return err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.saveMove(i.cfg.Dir, Move{})
}

// sweep borra una carpeta solo si es de esta instancia. La marca se quita la última: si algo queda sin borrar, la
// próxima vez se sigue sabiendo de quién es.
func (m *Manager) sweep(dir, id string) error {
	items, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(filepath.VolumeName(dir) + string(filepath.Separator)); err != nil {
			return errors.New("su disco no está conectado")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return os.Remove(dir)
	}
	if dir != m.ownDir(id) && markerOf(dir) != id {
		return errors.New("la carpeta no tiene la marca de este servidor y no se toca")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	slices.SortStableFunc(items, func(a, b os.DirEntry) int {
		return bytes.Compare([]byte{last(a)}, []byte{last(b)})
	})
	for _, item := range items {
		if err := insist(func() error {
			if err := root.RemoveAll(item.Name()); err != nil {
				makeWritable(root, item.Name())
				return root.RemoveAll(item.Name())
			}
			return nil
		}); err != nil {
			return err
		}
	}
	root.Close()
	return insist(func() error { return removeIfThere(dir) })
}

func makeWritable(root *os.Root, name string) {
	_ = fs.WalkDir(root.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = root.Chmod(p, dirPerm)
		} else if d.Type().IsRegular() {
			_ = root.Chmod(p, 0o640)
		}
		return nil
	})
}

func last(e os.DirEntry) byte {
	if e.Name() == files.Private {
		return 1
	}
	return 0
}

// insist repite un poco: en Windows un antivirus puede tener un archivo abierto durante un instante.
func insist(fn func() error) error {
	for deadline := time.Now().Add(renameWait); ; time.Sleep(100 * time.Millisecond) {
		if err := fn(); err == nil || time.Now().After(deadline) {
			return err
		}
	}
}

// item es algo que hay que copiar.
type item struct {
	name string // con «/»
	info fs.FileInfo
	sum  [sha256.Size]byte
}

func (a item) same(b item) bool {
	return a.name == b.name && a.info.IsDir() == b.info.IsDir() &&
		(a.info.IsDir() || (a.info.Size() == b.info.Size() && a.info.ModTime().Equal(b.info.ModTime())))
}

// walk hace la lista de lo que hay, siempre en el mismo orden. No sigue enlaces: ante uno, no se mueve nada.
func walk(ctx context.Context, root *os.Root) (list []item, size int64, err error) {
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err = errors.Join(err, ctx.Err()); err != nil {
			return err
		}
		if name == "." || name == markerFile || strings.HasPrefix(name, mapFiles) {
			return nil
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return conflict("«%s» es un enlace o un archivo especial, que no se puede mover con seguridad; quítalo antes", name)
		}
		if !info.IsDir() {
			size += info.Size()
		}
		list = append(list, item{name: name, info: info})
		return nil
	})
	return list, size, err
}

func copyTree(ctx context.Context, src, dst *os.Root, list []item, p *task.Progress) error {
	for n := range list {
		it := &list[n]
		if it.info.IsDir() {
			if err := dst.Mkdir(it.name, dirPerm); err != nil && !(errors.Is(err, fs.ErrExist) && it.name == files.Private) {
				return err
			}
			continue
		}
		if err := copyFile(ctx, src, dst, it, p); err != nil {
			return fmt.Errorf("copiar %s: %w", it.name, err)
		}
	}
	for _, it := range slices.Backward(list) {
		if it.info.IsDir() {
			_ = dst.Chtimes(it.name, it.info.ModTime(), it.info.ModTime()) // solo es por orden
		}
	}
	return nil
}

func copyFile(ctx context.Context, src, dst *os.Root, it *item, p *task.Progress) error {
	in, err := src.Open(it.name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dst.OpenFile(it.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.CopyBuffer(io.MultiWriter(out, hash), &counted{ctx, in, p}, make([]byte, copyBuffer))
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	it.sum = [sha256.Size]byte(hash.Sum(nil))
	if err := dst.Chtimes(it.name, it.info.ModTime(), it.info.ModTime()); err != nil {
		return err
	}
	return dst.Chmod(it.name, it.info.Mode().Perm()|0o200)
}

// verifyTree lee lo copiado y comprueba que es igual, que no sobra nada y que nadie tocó el original mientras tanto.
func verifyTree(ctx context.Context, src, dst *os.Root, list []item, p *task.Progress) error {
	for _, it := range list {
		if it.info.IsDir() {
			continue
		}
		f, err := dst.Open(it.name)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.CopyBuffer(hash, &counted{ctx, f, p}, make([]byte, copyBuffer))
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		if [sha256.Size]byte(hash.Sum(nil)) != it.sum {
			return conflict("la copia de «%s» no salió igual; el servidor sigue donde estaba. Revisa el disco", it.name)
		}
	}
	for _, root := range []*os.Root{src, dst} {
		now, _, err := walk(ctx, root)
		if err != nil {
			return err
		}
		if !slices.EqualFunc(list, now, item.same) {
			return conflict("los archivos cambiaron durante la copia; el servidor sigue donde estaba. Cierra lo que los esté usando y repite")
		}
	}
	return nil
}

// counted cuenta lo leído y se corta al cancelar.
type counted struct {
	ctx context.Context
	r   io.Reader
	p   *task.Progress
}

func (c *counted) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(b)
	c.p.Add(int64(n))
	return n, err
}
