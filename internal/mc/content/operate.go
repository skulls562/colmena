package content

import (
	"cmp"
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
	planner := &planner{src: src, t: t, force: in.Force}
	planner.have, planner.idle = split(items)
	todo, err := planner.resolve(ctx, []want{{id: in.ID, version: in.VersionID}})
	if err != nil {
		return Result{}, err
	}
	return s.carry(ctx, root, t, place, haul{action: ActionInstall, items: items, plans: []sourcePlan{{src, todo}}, force: in.Force}, p)
}

// sourcePlan es lo que hay que traer de una tienda.
type sourcePlan struct {
	src  Source
	plan plan
}

// haul es un cambio planeado sobre lo que hay.
type haul struct {
	action string
	items  []Item
	plans  []sourcePlan
	force  bool
	// drops es lo que se quita y turns, lo que cambia entre activado y desactivado.
	drops, turns []Item
	// lenient deja fuera lo que al descargarlo resulta que no sirve, en vez de renunciar a todo.
	lenient bool
}

// carry descarga lo planeado, lo comprueba y hace el cambio.
func (s *Service) carry(ctx context.Context, root *os.Root, t Target, place Place, h haul, p *task.Progress) (Result, error) {
	if place.Online && slices.ContainsFunc(h.plans, func(x sourcePlan) bool { return len(x.plan.wake) > 0 }) {
		return Result{}, errOnline
	}
	if err := s.download(place, h.plans, p); err != nil {
		return Result{}, err
	}
	tmp, clean, err := TempDir(root)
	if err != nil {
		return Result{}, err
	}
	defer clean()
	b := &bringing{
		s: s, root: root, t: t, place: place, force: h.force, lenient: h.lenient, drops: h.drops, meter: &meter{p: p}, present: slices.Clone(h.items),
		c: change{Action: h.action, User: place.User, At: s.now().UTC().Truncate(time.Millisecond), Before: entriesOf(h.items, true)},
	}
	for _, i := range h.turns {
		b.turn(i.Entry, i.Disabled())
		b.c.Names = append(b.c.Names, i.Name)
	}
	for _, x := range h.plans {
		if err := b.bring(ctx, x, tmp); err != nil {
			return Result{}, err
		}
	}
	b.drop()
	// Lo que dice cada jar solo se sabe después de descargarlo.
	extra, err := s.fabricAPI(ctx, t, slices.Concat(b.present, b.fresh))
	if err != nil {
		return Result{}, err
	}
	if extra != nil {
		dir := path.Join(tmp, "extra")
		if err := root.MkdirAll(dir, dirPerm); err != nil {
			return Result{}, files.Explain(err)
		}
		if err := b.bring(ctx, *extra, dir); err != nil {
			return Result{}, err
		}
	}
	return b.finish(p)
}

// download mira si cabe lo que hay que descargar y lo anuncia.
func (s *Service) download(place Place, plans []sourcePlan, p *task.Progress) error {
	var size int64
	count := 0
	for _, x := range plans {
		count += len(x.plan.picks)
		for _, one := range x.plan.picks {
			size += one.version.File.Size
		}
	}
	if err := files.Room(place.Dir, size, files.MinFree); err != nil {
		return err
	}
	p.StepCoded(fmt.Sprintf("Descargando %s", plural(count, "archivo", "archivos")), "content.step.download", map[string]string{"n": strconv.Itoa(count)}, size)
	return nil
}

// bringing es un cambio a medio preparar: nada de la instancia se toca hasta finish.
type bringing struct {
	s     *Service
	root  *os.Root
	t     Target
	place Place
	force bool
	// lenient deja fuera lo que no sirve en vez de fallar.
	lenient bool
	drops   []Item // lo que sobra
	meter   *meter

	c change
	// present es lo que se queda de lo que había y fresh, lo que llega.
	present, fresh []Item
	add            []staged
	out            Result
}

// leave apunta que un jar se va.
func (b *bringing) leave(file string) {
	b.present = slices.DeleteFunc(b.present, func(o Item) bool { return o.File == file })
	b.c.Moved = append(b.c.Moved, moved{File: file})
}

// turn apunta que un jar se activa o se desactiva. Con el nombre que ya tiene no hace nada.
func (b *bringing) turn(e Entry, on bool) {
	i := slices.IndexFunc(b.present, func(o Item) bool { return o.File == e.File })
	if i < 0 || turned(e.File, on) == e.File {
		return
	}
	b.c.turn(e, on)
	b.present[i].Entry = b.present[i].turn(on)
	b.out.Switched = append(b.out.Switched, b.present[i])
}

// drop quita lo que sobra, salvo lo que necesita algo recién llegado: eso solo lo dice su jar.
func (b *bringing) drop() {
	for n := 0; n < len(b.drops); n++ {
		x, stay := b.drops[n], b.staying()
		names := append([]string{x.Name, x.Slug}, x.Declares...)
		if x.byHand() || x.Missing || x.Disabled() || slices.ContainsFunc(stay, func(i Item) bool { return !i.Disabled() && i.covers(x.Source, x.ID, names...) }) {
			continue
		}
		if users := dependents(x, stay, b.t); len(users) > 0 {
			b.out.Warnings = append(b.out.Warnings, "«"+x.Name+"» se queda: hace falta para "+joinAnd(users))
			b.drops = slices.Delete(slices.Clone(b.drops), n, n+1)
			n = -1 // puede que a su vez necesite algo de lo ya mirado
		}
	}
	b.out.Removed = b.drops
	for _, x := range b.drops {
		b.leave(x.File)
		b.c.Names = append(b.c.Names, x.Name)
	}
}

// staying es lo que habrá al final.
func (b *bringing) staying() []Item {
	return slices.DeleteFunc(slices.Concat(b.present, b.fresh), func(i Item) bool {
		return slices.ContainsFunc(b.drops, func(d Item) bool { return d.File == i.File })
	})
}

// bring descarga a dir lo planeado para una tienda.
func (b *bringing) bring(ctx context.Context, x sourcePlan, dir string) error {
	entries, jars, err := b.s.stage(ctx, b.root, dir, b.t, x.src, x.plan.picks, b.meter)
	if err != nil {
		return err
	}
	b.out.Warnings = append(b.out.Warnings, x.plan.warnings...)
	b.out.Optional = append(b.out.Optional, x.plan.optional...)
	for _, e := range x.plan.wake {
		b.turn(e, true)
	}
	for i, e := range entries {
		one := x.plan.picks[i]
		file := path.Join(dir, fmt.Sprintf("%s%d%s", x.src.Info().ID, i, jarSuffix))
		if b.lenient && one.replaces == nil {
			if why := b.unfit(e, jars[i], one.requested); why != "" {
				b.out.Warnings = append(b.out.Warnings, "No se puso «"+e.Name+"»: "+why)
				continue
			}
		}
		if one.replaces != nil {
			b.leave(one.replaces.File)
		}
		warning, err := check(e, jars[i], b.t, b.force || one.off || !one.requested || one.replaces != nil)
		if err != nil {
			return err
		}
		if warning != "" {
			b.out.Warnings = append(b.out.Warnings, warning)
		}
		e.InstalledBy, e.InstalledAt = tidy(b.place.User), b.c.At
		b.fresh = append(b.fresh, Item{Entry: e, Managed: true, jar: jars[i]})
		b.add = append(b.add, staged{file, e.File})
	}
	return nil
}

// unfit dice por qué no conviene poner algo ya descargado; vacío si sirve.
func (b *bringing) unfit(e Entry, j Jar, requested bool) string {
	if _, err := check(e, j, b.t, !requested); err != nil {
		return fault.Text(err)
	}
	active := slices.DeleteFunc(b.staying(), func(i Item) bool { return i.Disabled() })
	if other, ok := twin(e, active); ok && !e.Disabled() {
		return "es lo mismo que " + other.File
	}
	return ""
}

// finish hace el cambio.
func (b *bringing) finish(p *task.Progress) (Result, error) {
	for _, i := range b.fresh {
		if other, ok := twin(i.Entry, b.present); ok && !i.Disabled() {
			return Result{}, fault.Conflict("«%s» ya está en %s; quítalo antes de instalar otro", i.Name, other.File)
		}
		b.c.Names = append(b.c.Names, i.Name)
	}
	if err := unique(b.add); err != nil {
		return Result{}, err
	}
	if b.c.disturbs() && b.place.Online {
		return Result{}, errOnline
	}
	p.StepCoded("Colocando los archivos", "content.step.place", nil, 0)
	if err := apply(b.root, b.c, entriesOf(slices.Concat(b.present, b.fresh), true), b.add); err != nil {
		return Result{}, err
	}
	b.out.Installed = append(b.out.Installed, b.fresh...)
	b.out.RestartRequired = b.place.Online
	return b.out, nil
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
	if users := dependents(gone, items, t); !gone.Disabled() && len(users) > 0 && !force {
		return Item{}, fault.Conflict("«%s» hace falta para %s; quítalo también o confirma que quieres seguir", gone.Name, joinAnd(users))
	}
	before := entriesOf(items, true)
	after := slices.DeleteFunc(slices.Clone(before), func(e Entry) bool { return e.File == gone.File })
	c := change{Action: ActionRemove, User: place.User, At: s.now().UTC().Truncate(time.Millisecond), Names: []string{gone.Name}, Before: before, Moved: []moved{{File: gone.File}}}
	return gone, apply(root, c, after, nil)
}

// dependents son los nombres de lo que necesita x y se quedaría sin ello. Lo desactivado no necesita nada.
func dependents(x Item, items []Item, t Target) []string {
	var out []string
	for _, o := range items {
		if o.File != x.File && !o.Disabled() && o.needs(x, t) {
			out = append(out, "«"+o.Name+"»")
		}
	}
	return out
}

// needs indica si o necesita x en el servidor.
func (o Item) needs(x Item, t Target) bool {
	needs := slices.ContainsFunc(o.Dependencies, func(d Dependency) bool {
		return d.Kind == Required && x.covers(o.Source, d.ID, d.Name)
	})
	if d, ok := o.jar.For(t); ok {
		covered := func(id string) bool { return x.covers("", "", id) }
		// La tienda no dice en qué lado hace falta; el jar, sí.
		needs = needs && !slices.ContainsFunc(d.ClientDepends, covered) || slices.ContainsFunc(d.Depends, covered)
	}
	return needs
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

// Update actualiza lo que tenga versión nueva: todo lo activado o, si ids no está vacío, solo eso. Lo
// desactivado sigue desactivado. Con dry solo dice qué haría.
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
	chosen := func(i Item) bool {
		return i.Update != nil && (len(ids) == 0 && !i.Disabled() || slices.Contains(ids, i.ID))
	}
	out, plans, err := s.planUpdates(ctx, t, items, chosen)
	if err != nil || dry || len(out.Updates) == 0 {
		return out, err
	}
	out.Result, err = s.carry(ctx, root, t, place, haul{action: ActionUpdate, items: items, plans: plans}, p)
	return out, err
}

// planUpdates planea cada actualización por separado: la que no se pueda hacer no frena a las
// demás.
func (s *Service) planUpdates(ctx context.Context, t Target, items []Item, chosen func(Item) bool) (UpdateResult, []sourcePlan, error) {
	out := UpdateResult{Updates: []Update{}, Skipped: []Skipped{}, Adds: []string{}}
	have, idle := split(items)
	var plans []sourcePlan
	for _, src := range s.sources {
		var mine []want
		var list []Item
		for _, i := range items {
			if i.Source == src.Info().ID && chosen(i) {
				list = append(list, i)
				mine = append(mine, want{id: i.ID, chosen: i.Update, replaces: &i.Entry, off: i.Disabled()})
			}
		}
		if len(mine) == 0 {
			continue
		}
		pl := &planner{src: src, t: t, force: true, projects: map[string]Project{}}
		if err := pl.load(ctx, mine); err != nil {
			return UpdateResult{}, nil, err
		}
		var all plan
		for n, w := range mine {
			pl.have, pl.idle = have, idle
			one, err := pl.resolve(ctx, []want{w})
			if ctx.Err() != nil {
				return UpdateResult{}, nil, ctx.Err()
			}
			if err != nil {
				out.Skipped = append(out.Skipped, Skipped{list[n].Name, fault.Text(err)})
				continue
			}
			out.Updates = append(out.Updates, Update{list[n], *list[n].Update})
			have, idle = pl.have, pl.idle
			for _, e := range one.wake {
				out.Adds = append(out.Adds, e.Name)
			}
			for _, x := range one.picks {
				if x.replaces == nil {
					out.Adds = append(out.Adds, tidy(x.project.Name))
				}
				if x.off {
					continue
				}
				have = append(slices.DeleteFunc(slices.Clone(have), func(e Entry) bool { return x.replaces != nil && e.File == x.replaces.File }),
					entryFor(src.Info().ID, t, x.project, x.version, sums{}))
			}
			all.picks, all.wake = append(all.picks, one.picks...), append(all.wake, one.wake...)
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

// Rollback deshace el último cambio: instalar, actualizar, quitar, activar o desactivar. Repetido, el anterior a ese.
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
		name, want := path.Base(m.File), m.SHA512
		if i := slices.IndexFunc(c.Before, func(e Entry) bool { return e.File == m.File }); i >= 0 {
			name, want = c.Before[i].Name, cmp.Or(want, c.Before[i].SHA512)
		}
		if want == "" {
			continue // un cambio de antes de guardar huellas, de algo copiado a mano: no hay con qué comparar
		}
		if sum, err := hashFile(root, m.Stored); err == nil && sum.sha512 != want {
			return Undo{}, fault.Conflict("la copia guardada de «%s» cambió o está dañada; instálalo otra vez desde la tienda", name)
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
