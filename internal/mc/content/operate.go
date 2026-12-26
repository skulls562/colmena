package content

import (
	"context"
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/task"
)

var errOnline = fault.Conflict("apaga el servidor antes: no se puede cambiar un plugin o mod que está en uso")

// Install es un contenido que instalar.
type Install struct {
	Source string
	ID     string
	// VersionID pide una versión concreta; vacío elige la mejor para el servidor.
	VersionID string
	// Force instala aunque conste que es solo para el cliente o para otro cargador.
	Force bool
}

// Install instala algo de una tienda con todo lo que necesita. O entra todo o no cambia nada.
func (s *Service) Install(ctx context.Context, place Place, in Install, p *task.Progress) (Result, error) {
	src, err := s.usable(in.Source)
	if err != nil {
		return Result{}, err
	}
	if !ValidID(in.ID) || in.VersionID != "" && !ValidID(in.VersionID) {
		return Result{}, fault.Invalid("content_id", "ese identificador no es válido")
	}
	root, t, err := open(place.Dir)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	p.StepCoded("Buscando lo que hace falta", "content.step.resolve", nil, 0)
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return Result{}, err
	}
	planner := &planner{src: src, t: t, have: entriesOf(items, false), force: in.Force}
	todo, err := planner.resolve(ctx, []want{{id: in.ID, version: in.VersionID}})
	if err != nil {
		return Result{}, err
	}
	return s.carry(ctx, root, t, place, ActionInstall, items, []sourcePlan{{src, todo}}, in.Force, p)
}

// sourcePlan es lo que hay que traer de una tienda.
type sourcePlan struct {
	src  Source
	plan plan
}

// carry descarga lo planeado, lo comprueba y hace el cambio.
func (s *Service) carry(ctx context.Context, root *os.Root, t Target, place Place, action string, items []Item, plans []sourcePlan, force bool, p *task.Progress) (Result, error) {
	var size int64
	count := 0
	for _, x := range plans {
		count += len(x.plan.picks)
		for _, one := range x.plan.picks {
			size += one.version.File.Size
		}
	}
	if err := files.Room(place.Dir, size, files.MinFree); err != nil {
		return Result{}, err
	}
	p.StepCoded(fmt.Sprintf("Descargando %s", plural(count, "archivo", "archivos")), "content.step.download", map[string]string{"n": strconv.Itoa(count)}, size)
	tmp, clean, err := TempDir(root)
	if err != nil {
		return Result{}, err
	}
	defer clean()
	c := change{Action: action, User: place.User, At: s.now().UTC().Truncate(time.Millisecond)}
	kept := entriesOf(items, true)
	c.Before = slices.Clone(kept)
	present := slices.Clone(items)
	var out Result
	var add []staged
	var fresh []Entry
	var brought []Item
	progress := &meter{p: p}
	bring := func(x sourcePlan, dir string) error {
		entries, jars, err := s.stage(ctx, root, dir, t, x.src, x.plan.picks, progress)
		if err != nil {
			return err
		}
		out.Warnings = append(out.Warnings, x.plan.warnings...)
		out.Optional = append(out.Optional, x.plan.optional...)
		for i, e := range entries {
			one := x.plan.picks[i]
			if one.replaces != nil {
				same := func(o Entry) bool { return o.File == one.replaces.File }
				kept = slices.DeleteFunc(kept, same)
				present = slices.DeleteFunc(present, func(o Item) bool { return same(o.Entry) })
				c.Moved = append(c.Moved, moved{File: one.replaces.File})
			}
			warning, err := check(e, jars[i], t, force || !one.requested || one.replaces != nil)
			if err != nil {
				return err
			}
			if warning != "" {
				out.Warnings = append(out.Warnings, warning)
			}
			e.InstalledBy, e.InstalledAt = tidy(place.User), c.At
			fresh = append(fresh, e)
			brought = append(brought, Item{Entry: e, Managed: true, jar: jars[i]})
			add = append(add, staged{path.Join(dir, fmt.Sprintf("%s%d%s", x.src.Info().ID, i, jarSuffix)), e.File})
		}
		return nil
	}
	for _, x := range plans {
		if err := bring(x, tmp); err != nil {
			return Result{}, err
		}
	}
	// Lo que dice cada jar solo se sabe después de descargarlo.
	extra, err := s.fabricAPI(ctx, t, slices.Concat(present, brought))
	if err != nil {
		return Result{}, err
	}
	if extra != nil {
		dir := path.Join(tmp, "extra")
		if err := root.MkdirAll(dir, dirPerm); err != nil {
			return Result{}, files.Explain(err)
		}
		if err := bring(*extra, dir); err != nil {
			return Result{}, err
		}
	}
	for _, e := range fresh {
		if other, ok := twin(e, present); ok {
			return Result{}, fault.Conflict("«%s» ya está en %s; quítalo antes de instalar otro", e.Name, other.File)
		}
		c.Names = append(c.Names, e.Name)
	}
	if err := unique(add); err != nil {
		return Result{}, err
	}
	if len(c.Moved) > 0 && place.Online {
		return Result{}, errOnline
	}
	p.StepCoded("Colocando los archivos", "content.step.place", nil, 0)
	if err := apply(root, c, append(kept, fresh...), add); err != nil {
		return Result{}, err
	}
	for _, e := range fresh {
		out.Installed = append(out.Installed, Item{Entry: e, Managed: true})
	}
	out.RestartRequired = place.Online
	return out, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// check compara lo que dice el jar con el servidor. Con lenient solo avisa.
func check(e Entry, j Jar, t Target, lenient bool) (warning string, err error) {
	d, ok := j.For(t)
	switch {
	case ok && d.ClientOnly:
		err = problem(CodeClientOnly, "«%s» es solo para el cliente, según su propio archivo: en el servidor no hace nada. Tus jugadores lo instalan en su juego", e.Name)
	case !ok && !j.supports(t):
		err = problem(CodeWrongFile, "«%s» no es para %s: %s", e.Name, t.Name(), j.describe())
	}
	if err != nil && lenient {
		return err.Error(), nil
	}
	return "", err
}

// supports indica si es un jar de apoyo sin ficha, de los que usan Forge y NeoForge.
func (j Jar) supports(t Target) bool {
	return j.Library && (slices.Contains(t.Loaders, "forge") || slices.Contains(t.Loaders, "neoforge"))
}

func (j Jar) describe() string {
	if loaders := j.Loaders(); len(loaders) > 0 {
		return "está hecho para " + joinAnd(loaders)
	}
	return "no trae la ficha de ningún plugin ni mod"
}

func joinAnd(list []string) string {
	out := ""
	for i, x := range list {
		switch {
		case i == 0:
		case i == len(list)-1:
			out += " y "
		default:
			out += ", "
		}
		out += x
	}
	return out
}

// twin busca otro jar que el servidor conocería por el mismo nombre.
func twin(e Entry, items []Item) (Item, bool) {
	i := slices.IndexFunc(items, func(o Item) bool {
		return !o.Missing && len(e.Declares) > 0 && len(o.Declares) > 0 && is(e.Declares[0], o.Declares[0])
	})
	if i < 0 {
		return Item{}, false
	}
	return items[i], true
}

func unique(add []staged) error {
	seen := map[string]bool{}
	for _, s := range add {
		if seen[fold(s.file)] {
			return fault.Conflict("hay dos archivos distintos que se llaman %s", s.file)
		}
		seen[fold(s.file)] = true
	}
	return nil
}

// find busca un contenido por su id. source sirve para distinguir dos tiendas con el mismo.
func find(items []Item, source, id string) (Item, error) {
	found := slices.DeleteFunc(slices.Clone(items), func(i Item) bool { return i.ID != id || source != "" && i.Source != source })
	switch len(found) {
	case 0:
		return Item{}, fault.NotFound("eso no está instalado")
	case 1:
		return found[0], nil
	}
	return Item{}, fault.Invalid("source", "hay dos con ese identificador; di de qué tienda es")
}

// Remove quita un contenido. Si otro lo necesita, hace falta force. Su configuración se queda.
func (s *Service) Remove(ctx context.Context, place Place, source, id string, force bool) (Item, error) {
	root, t, err := open(place.Dir)
	if err != nil {
		return Item{}, err
	}
	defer root.Close()
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return Item{}, err
	}
	gone, err := find(items, source, id)
	if err != nil {
		return Item{}, err
	}
	if place.Online {
		return Item{}, errOnline
	}
	if users := dependents(gone, items, t); len(users) > 0 && !force {
		return Item{}, fault.Conflict("«%s» hace falta para %s; quítalo también o confirma que quieres seguir", gone.Name, joinAnd(users))
	}
	before := entriesOf(items, true)
	after := slices.DeleteFunc(slices.Clone(before), func(e Entry) bool { return e.File == gone.File })
	c := change{Action: ActionRemove, User: place.User, At: s.now().UTC().Truncate(time.Millisecond), Names: []string{gone.Name}, Before: before, Moved: []moved{{File: gone.File}}}
	return gone, apply(root, c, after, nil)
}

// dependents son los nombres de lo que necesita x y se quedaría sin ello.
func dependents(x Item, items []Item, t Target) []string {
	var out []string
	for _, o := range items {
		if o.File == x.File {
			continue
		}
		needs := slices.ContainsFunc(o.Dependencies, func(d Dependency) bool {
			return d.Kind == Required && x.covers(o.Source, d.ID, d.Name)
		})
		if d, ok := o.jar.For(t); ok {
			covered := func(id string) bool { return x.covers("", "", id) }
			// La tienda no dice en qué lado hace falta; el jar, sí.
			needs = needs && !slices.ContainsFunc(d.ClientDepends, covered) || slices.ContainsFunc(d.Depends, covered)
		}
		if needs {
			out = append(out, "«"+o.Name+"»")
		}
	}
	return out
}

// Update es una actualización posible o hecha.
type Update struct {
	Item Item
	To   Version
}

// Skipped es algo que no se puede actualizar.
type Skipped struct {
	Name, Reason string
}

// UpdateResult es lo que hizo, o lo que haría, una actualización.
type UpdateResult struct {
	Result
	Updates []Update
	Skipped []Skipped
	// Adds son dependencias nuevas que traen las actualizaciones.
	Adds []string
}

// Update actualiza lo que tenga versión nueva: todo o, si ids no está vacío, solo eso. Con dry
// solo dice qué haría.
func (s *Service) Update(ctx context.Context, place Place, ids []string, dry bool, p *task.Progress) (UpdateResult, error) {
	root, t, err := open(place.Dir)
	if err != nil {
		return UpdateResult{}, err
	}
	defer root.Close()
	if place.Online && !dry {
		return UpdateResult{}, errOnline
	}
	p.StepCoded("Buscando versiones nuevas", "content.step.check_updates", nil, 0)
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return UpdateResult{}, err
	}
	for _, id := range ids {
		if !slices.ContainsFunc(items, func(i Item) bool { return i.ID == id }) {
			return UpdateResult{}, fault.NotFound("«%s» no está instalado", tidy(id))
		}
	}
	if err := s.updates(ctx, items, t); err != nil {
		return UpdateResult{}, err
	}
	chosen := func(i Item) bool { return i.Update != nil && (len(ids) == 0 || slices.Contains(ids, i.ID)) }
	out, plans, err := s.planUpdates(ctx, t, items, chosen)
	if err != nil || dry || len(out.Updates) == 0 {
		return out, err
	}
	out.Result, err = s.carry(ctx, root, t, place, ActionUpdate, items, plans, false, p)
	return out, err
}

// planUpdates planea cada actualización por separado: la que no se pueda hacer no frena a las
// demás.
func (s *Service) planUpdates(ctx context.Context, t Target, items []Item, chosen func(Item) bool) (UpdateResult, []sourcePlan, error) {
	out := UpdateResult{Updates: []Update{}, Skipped: []Skipped{}, Adds: []string{}}
	have := entriesOf(items, false)
	var plans []sourcePlan
	for _, src := range s.sources {
		var mine []want
		var list []Item
		for _, i := range items {
			if i.Source == src.Info().ID && chosen(i) {
				list = append(list, i)
				mine = append(mine, want{id: i.ID, chosen: i.Update, replaces: &i.Entry})
			}
		}
		if len(mine) == 0 {
			continue
		}
		pl := &planner{src: src, t: t, have: have, force: true, projects: map[string]Project{}}
		if err := pl.load(ctx, mine); err != nil {
			return UpdateResult{}, nil, err
		}
		var all plan
		for n, w := range mine {
			pl.have = have
			one, err := pl.resolve(ctx, []want{w})
			if ctx.Err() != nil {
				return UpdateResult{}, nil, ctx.Err()
			}
			if err != nil {
				out.Skipped = append(out.Skipped, Skipped{list[n].Name, fault.Text(err)})
				continue
			}
			out.Updates = append(out.Updates, Update{list[n], *list[n].Update})
			for _, x := range one.picks {
				if x.replaces == nil {
					out.Adds = append(out.Adds, tidy(x.project.Name))
				}
				have = append(slices.DeleteFunc(slices.Clone(have), func(e Entry) bool { return x.replaces != nil && e.File == x.replaces.File }),
					entryFor(src.Info().ID, t, x.project, x.version, sums{}))
			}
			all.picks = append(all.picks, one.picks...)
			for _, w := range one.warnings {
				all.warn(w)
			}
		}
		if len(all.picks) > 0 {
			plans = append(plans, sourcePlan{src, all})
		}
	}
	return out, plans, nil
}

// Rollback deshace el último cambio: instalar, actualizar o quitar. Repetido, el anterior a ese.
func (s *Service) Rollback(ctx context.Context, place Place) (Undo, error) {
	root, t, err := open(place.Dir)
	if err != nil {
		return Undo{}, err
	}
	defer root.Close()
	if place.Online {
		return Undo{}, errOnline
	}
	id, c, ok := lastChange(root, t)
	if !ok {
		return Undo{}, fault.Conflict("no hay ningún cambio que deshacer")
	}
	undo := *undoOf(root, t)
	// Un jar guardado que ya no es el que se guardó no vuelve al servidor.
	for _, m := range c.Moved {
		i := slices.IndexFunc(c.Before, func(e Entry) bool { return e.File == m.File })
		if i < 0 {
			continue // lo copió alguien a mano: no hay con qué comparar
		}
		if sum, err := hashFile(root, m.Stored); err == nil && sum.sha512 != c.Before[i].SHA512 {
			return Undo{}, fault.Conflict("la copia guardada de «%s» cambió o está dañada; instálalo otra vez desde la tienda", c.Before[i].Name)
		}
	}
	if err := ctx.Err(); err != nil {
		return Undo{}, err
	}
	if err := revert(root, c); err != nil {
		return Undo{}, err
	}
	return undo, files.Explain(root.RemoveAll(path.Join(historyDir, id)))
}
