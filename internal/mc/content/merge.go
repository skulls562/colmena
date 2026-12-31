package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/task"
)

// Mark es un jar en un momento dado: lo justo para saber después si cambió.
type Mark struct {
	Source  string `json:"source"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	File    string `json:"file"`
	SHA512  string `json:"sha512"`
}

func (m Mark) same(o Mark) bool { return m.Source == o.Source && m.ID == o.ID }

// equals indica si es el mismo jar y está igual de activado.
func (m Mark) equals(o Mark) bool { return m.SHA512 == o.SHA512 && m.Disabled() == o.Disabled() }

// Disabled indica si estaba desactivado.
func (m Mark) Disabled() bool { return isOff(m.File) }

// Marks anota todos los jar de una instancia con su huella de ahora mismo.
func (s *Service) Marks(ctx context.Context, dir string) ([]Mark, error) {
	root, t, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	list, _, err := s.marks(ctx, root, t)
	return list, err
}

func (s *Service) marks(ctx context.Context, root *os.Root, t Target) ([]Mark, []Item, error) {
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return nil, nil, err
	}
	out := []Mark{}
	for _, i := range items {
		if i.Missing {
			continue
		}
		c, err := s.inspect(ctx, root, i.File, t, true)
		if err != nil {
			return nil, nil, files.Explain(err)
		}
		out = append(out, Mark{i.Source, i.ID, i.Name, i.Version, i.File, c.sums.sha512})
	}
	return out, items, nil
}

func markOf(list []Mark, m Mark) (Mark, bool) {
	i := slices.IndexFunc(list, m.same)
	if i < 0 {
		return Mark{}, false
	}
	return list[i], true
}

// Swap es un jar que cambia por otro. From va vacío si es nuevo.
type Swap struct{ From, To Mark }

// Delta es lo que cambió en una copia desde que se hizo, para llevarlo a la original.
type Delta struct {
	Put    []Swap
	Remove []Mark
	// Clash son los que mientras tanto también cambiaron en la original: gana la copia.
	Clash []string
	// Kept son los que se quitaron en la copia, pero en la original ya son otros: se quedan.
	Kept []string
}

// Empty indica que no hay nada que llevar.
func (d Delta) Empty() bool { return len(d.Put) == 0 && len(d.Remove) == 0 }

func compare(base, copied, real []Mark) Delta {
	var d Delta
	for _, now := range copied {
		before, known := markOf(base, now)
		if known && before.equals(now) {
			continue // no se tocó en la copia
		}
		there, ok := markOf(real, now)
		if ok && there.equals(now) {
			continue
		}
		if ok && (!known || !there.equals(before)) {
			d.Clash = append(d.Clash, there.Name)
		}
		d.Put = append(d.Put, Swap{there, now})
	}
	for _, before := range base {
		if _, still := markOf(copied, before); still {
			continue
		}
		there, ok := markOf(real, before)
		switch {
		case !ok:
		case there.equals(before):
			d.Remove = append(d.Remove, there)
		default:
			d.Kept = append(d.Kept, there.Name)
		}
	}
	return d
}

// Compare dice qué cambió en la copia respecto a base, lo que tenía al hacerla, y habría que llevar a la
// original. No cambia nada.
func (s *Service) Compare(ctx context.Context, base []Mark, copied, original string) (Delta, error) {
	theirs, err := s.Marks(ctx, copied)
	if err != nil {
		return Delta{}, err
	}
	mine, err := s.Marks(ctx, original)
	if err != nil {
		return Delta{}, err
	}
	return compare(base, theirs, mine), nil
}

// Merge lleva a place lo que cambió en la copia desde base. Los jar se copian de su carpeta y se comprueba
// que llegan enteros. O entra todo o no cambia nada.
func (s *Service) Merge(ctx context.Context, place Place, copied string, base []Mark, p *task.Progress) (Delta, error) {
	from, theirs, err := open(copied)
	if err != nil {
		return Delta{}, err
	}
	defer from.Close()
	root, t, err := open(place.Dir)
	if err != nil {
		return Delta{}, err
	}
	defer root.Close()
	if place.Online {
		return Delta{}, errOnline
	}
	if theirs.Software != t.Software || theirs.MCVersion != t.MCVersion {
		return Delta{}, fault.Conflict("la copia es de %s y este servidor es %s", theirs.Name(), t.Name())
	}
	p.Step("Comparando con la copia", 0)
	marks, items, err := s.marks(ctx, from, theirs)
	if err != nil {
		return Delta{}, err
	}
	mine, here, err := s.marks(ctx, root, t)
	if err != nil {
		return Delta{}, err
	}
	d := compare(base, marks, mine)
	if d.Empty() {
		return d, nil
	}
	tmp, clean, err := TempDir(root)
	if err != nil {
		return Delta{}, err
	}
	defer clean()
	c := change{Action: ActionUpdate, User: place.User, At: s.now().UTC().Truncate(time.Millisecond), Before: entriesOf(here, true)}
	leaving := func(m Mark) { c.Moved = append(c.Moved, moved{File: m.File}) }
	var add []staged
	var fresh []Entry
	p.Step(fmt.Sprintf("Copiando %s", plural(len(d.Put), "archivo", "archivos")), 0)
	for n, x := range d.Put {
		if err := ctx.Err(); err != nil {
			return Delta{}, err
		}
		dest := path.Join(tmp, strconv.Itoa(n)+jarSuffix)
		if err := copyJar(from, x.To, root, dest); err != nil {
			return Delta{}, err
		}
		if x.From.File != "" {
			leaving(x.From)
		}
		add, c.Names = append(add, staged{dest, x.To.File}), append(c.Names, x.To.Name)
		i := slices.IndexFunc(items, func(i Item) bool { return i.File == x.To.File })
		if e := items[i].Entry; items[i].Managed { // los copiados a mano siguen sin anotar
			e.SHA512, e.InstalledBy, e.InstalledAt = x.To.SHA512, tidy(place.User), c.At
			fresh = append(fresh, e)
		}
	}
	for _, m := range d.Remove {
		leaving(m)
		c.Names = append(c.Names, m.Name)
	}
	after := slices.DeleteFunc(slices.Clone(c.Before), func(e Entry) bool {
		return slices.ContainsFunc(c.Moved, func(m moved) bool { return m.File == e.File })
	})
	if err := unique(add); err != nil {
		return Delta{}, err
	}
	p.Step("Colocando los archivos", 0)
	return d, apply(root, c, append(after, fresh...), add)
}

// copyJar copia un jar entre dos instancias y comprueba que es el que se miró.
func copyJar(from *os.Root, m Mark, to *os.Root, dest string) error {
	in, info, err := archive.OpenRegular(from, m.File)
	if err != nil {
		return files.Explain(err)
	}
	defer in.Close()
	if info.Size() > maxJar {
		return fault.TooLarge("%s es demasiado grande", m.File)
	}
	out, err := to.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return files.Explain(err)
	}
	_, err = io.Copy(out, io.LimitReader(in, maxJar))
	if err = errors.Join(err, out.Close()); err != nil {
		return files.Explain(err)
	}
	sum, err := hashFile(to, dest)
	if err != nil {
		return files.Explain(err)
	}
	if sum.sha512 != m.SHA512 {
		return fault.Conflict("«%s» cambió mientras se copiaba; vuelve a intentarlo", m.Name)
	}
	return nil
}

// PackOf lee el modpack anotado en una carpeta, sin ponerle pegas a que no haya ninguno.
func PackOf(dir string) *Pack {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	p, err := ReadPack(root)
	if err != nil {
		return nil
	}
	return p
}

// SetPack anota el modpack del que sale el contenido; nil lo quita.
func SetPack(dir string, p *Pack) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var value any
	if p != nil {
		value = *p
	}
	return server.WriteSections(root, map[string]any{keyModpack: value})
}
