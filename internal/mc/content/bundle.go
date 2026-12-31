package content

import (
	"context"
	"os"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/task"
)

// InstallAll instala varias cosas de una tienda con todo lo que necesitan, en un solo cambio que se deshace
// de una vez. O entra todo o no cambia nada.
func (s *Service) InstallAll(ctx context.Context, place Place, source string, list []Install, p *task.Progress) (Result, error) {
	src, err := s.usable(source)
	if err != nil {
		return Result{}, err
	}
	wants := make([]want, 0, len(list))
	force := false
	for _, in := range list {
		if !ValidID(in.ID) || in.VersionID != "" && !ValidID(in.VersionID) {
			return Result{}, fault.Invalid("content_id", "ese identificador no es válido")
		}
		wants, force = append(wants, want{id: in.ID, version: in.VersionID}), force || in.Force
	}
	if len(wants) == 0 {
		return Result{}, fault.Conflict("no hay nada que instalar")
	}
	root, t, err := open(place.Dir)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	p.Step("Buscando lo que hace falta", 0)
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return Result{}, err
	}
	pl := &planner{src: src, t: t, force: force}
	pl.have, pl.idle = split(items)
	todo, err := pl.resolve(ctx, wants)
	if err != nil {
		return Result{}, err
	}
	return s.carry(ctx, root, t, place, haul{action: ActionInstall, items: items, plans: []sourcePlan{{src, todo}}, force: force}, p)
}

// Installed busca entre lo instalado y activado un contenido por su id en la tienda o por su nombre.
func Installed(items []Item, source, id string, names ...string) (Item, bool) {
	i := slices.IndexFunc(items, func(x Item) bool { return !x.Missing && !x.Disabled() && x.covers(source, id, names...) })
	if i < 0 {
		return Item{}, false
	}
	return items[i], true
}

// Outlook es lo que pasaría con lo instalado si el servidor pasara a otra versión.
type Outlook struct {
	UpdateResult
	// Stuck es lo que no tiene ninguna versión para el servidor nuevo.
	Stuck []Item
	// Unknown es lo que no salió de una tienda: no se sabe si servirá.
	Unknown []Item
}

// Prospect mira lo instalado en dir como si el servidor fuera t. No cambia nada.
func (s *Service) Prospect(ctx context.Context, dir string, t Target) (Outlook, error) {
	root, now, err := open(dir)
	if err != nil {
		return Outlook{}, err
	}
	defer root.Close()
	if now.Dir != t.Dir {
		return Outlook{}, fault.Conflict("%s y %s no usan la misma clase de contenido", now.Name(), t.Name())
	}
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return Outlook{}, err
	}
	if err := s.updates(ctx, items, t); err != nil {
		return Outlook{}, err
	}
	out := Outlook{}
	if out.UpdateResult, _, err = s.planUpdates(ctx, t, items, func(i Item) bool { return i.Update != nil && !i.Disabled() }); err != nil {
		return Outlook{}, err
	}
	for _, i := range items {
		planned := slices.ContainsFunc(out.Updates, func(u Update) bool { return u.Item.File == i.File })
		switch {
		case i.Missing || planned || i.Disabled():
		case !i.Managed || i.Source == Local || i.Source == Bundled:
			out.Unknown = append(out.Unknown, i)
		case !t.Accepts(i.Loaders) || !t.Matches(i.MCVersions):
			out.Stuck = append(out.Stuck, i)
		}
	}
	return out, nil
}

// RemoveMany quita de una vez lo que diga match, aunque otro lo necesite. Devuelve lo que quitó. El cambio
// se puede deshacer entero.
func (s *Service) RemoveMany(ctx context.Context, place Place, match func(Item) bool) ([]Item, error) {
	root, t, err := open(place.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return nil, err
	}
	if place.Online {
		return nil, errOnline
	}
	c := change{Action: ActionRemove, User: place.User, At: s.now().UTC().Truncate(time.Millisecond), Before: entriesOf(items, true)}
	var gone []Item
	after := []Entry{}
	for _, i := range items {
		if !match(i) {
			if i.Managed {
				after = append(after, i.Entry)
			}
			continue
		}
		gone = append(gone, i)
		c.Names, c.Moved = append(c.Names, i.Name), append(c.Moved, moved{File: i.File})
	}
	if len(gone) == 0 {
		return nil, nil
	}
	return gone, apply(root, c, after, nil)
}

// ForgetSince olvida los cambios que se podían deshacer hechos desde at. Tras restaurar una copia ya no
// corresponden a lo que hay.
func ForgetSince(dir string, at time.Time) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, id := range history(root) {
		if ms, _ := strconv.ParseInt(id[:13], 10, 64); ms < at.UnixMilli() {
			break // van del más nuevo al más viejo
		}
		if err := root.RemoveAll(path.Join(historyDir, id)); err != nil {
			return files.Explain(err)
		}
	}
	return nil
}
