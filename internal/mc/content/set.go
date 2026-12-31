package content

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/task"
)

// SetItem es algo de un conjunto: contenido de una tienda que se quiere tener junto a lo demás.
type SetItem struct {
	Source string `json:"source"`
	ID     string `json:"id"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	// VersionID fija una versión; vacía es la que mejor sirva a cada servidor.
	VersionID string `json:"version_id"`
	Version   string `json:"version"`
	Enabled   bool   `json:"enabled"`
}

// SetOrder es un conjunto que se quiere poner en un servidor.
type SetOrder struct {
	// Software y MCVersion son para los que se hizo.
	Software, MCVersion string
	Items               []SetItem
	// Replace deja solo lo del conjunto y lo que necesite. Si no, se añade a lo que hay.
	Replace bool
	// RemoveManual quita también, al sustituir, los jar que no son de ninguna tienda.
	RemoveManual bool
}

// SetPick es algo que se instalaría.
type SetPick struct {
	Source string
	Foreseen
	Enabled bool
}

// SetPlan es lo que haría aplicar un conjunto.
type SetPlan struct {
	Install []SetPick
	// Change es lo que cambia a la versión que fija el conjunto.
	Change          []Update
	Enable, Disable []Item
	Remove          []Item
	// Kept no está en el conjunto, pero se queda porque algo lo necesita.
	Kept []Item
	// Manual son los jar que no son de ninguna tienda y se quedan.
	Manual []Item
	// Same es cuánto del conjunto ya está como se pide.
	Same     int
	Skipped  []Skipped
	Warnings []string
}

// Empty indica que no hay nada que hacer.
func (p SetPlan) Empty() bool {
	return len(p.Install)+len(p.Change)+len(p.Enable)+len(p.Disable)+len(p.Remove) == 0
}

// Bulk es una Source que lee muchas versiones concretas de una vez.
type Bulk interface {
	VersionsByID(ctx context.Context, ids []string) ([]Version, error)
}

// byHand indica si no se sabe de qué tienda salió: quitarlo es perderlo.
func (i Item) byHand() bool { return !i.Managed || i.Source == Local || i.Source == Bundled }

// Snapshot convierte lo instalado en los elementos de un conjunto, con su versión. No lleva lo que solo está porque
// otro lo necesita, que vuelve solo, ni lo que no es de una tienda, que devuelve en left.
func Snapshot(items []Item) (set []SetItem, left []Item) {
	set, left = []SetItem{}, []Item{}
	for _, i := range items {
		switch {
		case i.byHand():
			left = append(left, i)
		case i.Requested:
			set = append(set, SetItem{i.Source, i.ID, i.Slug, i.Name, i.VersionID, i.Version, !i.Disabled()})
		}
	}
	return set, left
}

// PlanSet dice qué haría aplicar un conjunto, sin cambiar nada.
func (s *Service) PlanSet(ctx context.Context, dir string, o SetOrder) (SetPlan, error) {
	root, t, err := open(dir)
	if err != nil {
		return SetPlan{}, err
	}
	defer root.Close()
	a, err := s.arrange(ctx, root, t, o)
	if err != nil {
		return SetPlan{}, err
	}
	return a.out, nil
}

// ApplySet pone un conjunto en un servidor, en un solo cambio que se deshace de una vez. approve recibe lo que se va a
// hacer justo antes de hacerlo y puede impedirlo.
func (s *Service) ApplySet(ctx context.Context, place Place, o SetOrder, approve func(SetPlan) error, p *task.Progress) (SetPlan, Result, error) {
	root, t, err := open(place.Dir)
	if err != nil {
		return SetPlan{}, Result{}, err
	}
	defer root.Close()
	p.StepCoded("Buscando lo que hace falta", "content.step.resolve", nil, 0)
	a, err := s.arrange(ctx, root, t, o)
	if err != nil {
		return SetPlan{}, Result{}, err
	}
	if err := approve(a.out); err != nil || a.out.Empty() {
		return a.out, Result{}, err
	}
	if place.Online && len(a.out.Change)+len(a.out.Enable)+len(a.out.Disable)+len(a.out.Remove) > 0 {
		return SetPlan{}, Result{}, errOnline
	}
	out, err := s.carry(ctx, root, t, place, haul{action: ActionSet, items: a.items, plans: a.plans, drops: a.out.Remove, turns: a.turns, lenient: true}, p)
	return a.out, out, err
}

// memo recuerda las listas de versiones, que cada pasada vuelve a pedir.
type memo struct {
	Source
	lists map[string][]Version
}

func (m *memo) Versions(ctx context.Context, id string, t Target) ([]Version, error) {
	if list, ok := m.lists[id]; ok {
		return list, nil
	}
	list, err := m.Source.Versions(ctx, id, t)
	if err == nil {
		m.lists[id] = list
	}
	return list, err
}

// member es un elemento del conjunto mientras se mira qué hacer con él.
type member struct {
	SetItem
	have   *Item    // lo instalado que es lo mismo
	choice *Version // la versión que hay que poner; nil si no hay que descargar nada
	why    string   // por qué se deja fuera; vacío si no
	forced bool     // se activa aunque el conjunto lo traiga desactivado, porque otro lo necesita
}

// spot es el nombre de archivo que representa lo que todavía no está.
func (m member) spot() string {
	if m.have != nil {
		return m.have.File
	}
	return "nuevo/" + m.Source + "/" + m.ID + jarSuffix
}

func (m member) entry() Entry {
	if m.have != nil {
		return m.have.Entry
	}
	e := Entry{Source: m.Source, ID: m.ID, Slug: m.Slug, Name: m.Name, File: m.spot()}
	if m.choice != nil {
		e.VersionID = m.choice.ID
	}
	return e
}

func (m member) label() string { return strings.TrimSpace(m.Name + " " + m.Version) }

// arranging decide cómo se pone un conjunto.
type arranging struct {
	s       *Service
	t       Target
	order   SetOrder
	items   []Item
	members []member

	planners map[string]*planner // por tienda, con sus fichas ya leídas

	// Lo que sigue se rehace en cada pasada.
	have, idle []Entry
	woken      []string // archivos que se quedan o se activan porque algo los necesita
	plans      []sourcePlan
	turns      []Item
	out        SetPlan
}

func (s *Service) arrange(ctx context.Context, root *os.Root, t Target, o SetOrder) (*arranging, error) {
	made, err := TargetFor(o.Software, o.MCVersion)
	if err != nil {
		return nil, err
	}
	if made.Kind != t.Kind {
		what := map[Kind]string{Plugin: "plugins", Mod: "mods"}
		return nil, fault.Conflict("ese conjunto es de %s y %s usa %s", what[made.Kind], t.Name(), what[t.Kind])
	}
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return nil, err
	}
	a := &arranging{s: s, t: t, order: o, items: items, planners: map[string]*planner{}}
	a.match()
	if err := a.choose(ctx); err != nil {
		return nil, err
	}
	fixed := a.notes(made, PackOf(root.Name()))
	// Cada pasada deja fuera algo más o activa algo más, así que se acaba.
	for {
		again, err := a.pass(ctx)
		if err != nil {
			return nil, err
		}
		if !again {
			break
		}
	}
	a.summary(fixed)
	return a, nil
}

// match busca cada elemento entre lo instalado: primero el mismo de la misma tienda y luego por su nombre.
func (a *arranging) match() {
	for n, x := range a.order.Items {
		m := member{SetItem: x}
		same := func(o member) bool { return o.why == "" && o.entry().covers(x.Source, x.ID, x.Name, x.Slug) }
		if i := slices.IndexFunc(a.members[:n], same); i >= 0 {
			m.why = "ya viene en el conjunto como «" + a.members[i].Name + "»"
		}
		a.members = append(a.members, m)
	}
	taken := map[string]bool{}
	find := func(is func(member, Item) bool) {
		for n := range a.members {
			m := &a.members[n]
			if m.why != "" || m.have != nil {
				continue
			}
			i := slices.IndexFunc(a.items, func(i Item) bool {
				return !taken[i.File] && !(a.order.Replace && a.order.RemoveManual && i.byHand()) && is(*m, i)
			})
			if i >= 0 {
				m.have, taken[a.items[i].File] = &a.items[i], true
			}
		}
	}
	find(func(m member, i Item) bool { return i.Source == m.Source && i.ID == m.ID })
	find(func(m member, i Item) bool { return i.covers(m.Source, m.ID, m.Name, m.Slug) })
}

func (m member) missing() bool { return m.have == nil || m.have.Missing }

// moves indica si hay que cambiar la versión instalada por la del conjunto.
func (a *arranging) moves(m member) bool {
	return a.order.Replace && !m.missing() && m.VersionID != "" && m.have.Source == m.Source && m.have.VersionID != m.VersionID
}

// choose elige la versión de todo lo que hay que descargar, varias a la vez.
func (a *arranging) choose(ctx context.Context) error {
	for _, src := range a.s.sources {
		var mine []int
		var wants []want
		for n, m := range a.members {
			if m.Source == src.Info().ID && m.why == "" && (m.missing() || a.moves(m)) {
				mine, wants = append(mine, n), append(wants, want{id: m.ID})
			}
		}
		if len(mine) == 0 {
			continue
		}
		if _, err := a.s.usable(src.Info().ID); err != nil {
			for _, n := range mine {
				a.leave(n, fault.Text(err))
			}
			continue
		}
		pl := &planner{src: src, t: a.t, projects: map[string]Project{}}
		if err := pl.load(ctx, wants); err != nil {
			return err
		}
		a.planners[src.Info().ID] = &planner{src: &memo{src, map[string][]Version{}}, t: a.t, projects: pl.projects}
		exact, err := a.exact(ctx, src, mine)
		if err != nil {
			return err
		}
		err = each(ctx, len(mine), func(ctx context.Context, i int) error {
			m := &a.members[mine[i]]
			v, err := a.version(ctx, pl, *m, exact)
			if fault.Is(err, fault.KindUnavailable) || ctx.Err() != nil {
				return err
			}
			if err != nil {
				a.leave(mine[i], fault.Text(err))
				return nil
			}
			m.choice = &v
			return nil
		})
		if err != nil {
			return err
		}
	}
	for n, m := range a.members {
		if m.why == "" && m.missing() && m.choice == nil {
			a.leave(n, "no es de ninguna tienda que se pueda usar aquí")
		}
	}
	return nil
}

// leave deja algo fuera. Si solo iba a cambiar de versión, se queda como estaba.
func (a *arranging) leave(n int, why string) {
	m := &a.members[n]
	m.choice = nil
	if m.missing() {
		m.why = why
	}
}

// exact lee de una vez las versiones que fija el conjunto, si la tienda sabe.
func (a *arranging) exact(ctx context.Context, src Source, mine []int) (map[string]Version, error) {
	bulk, ok := src.(Bulk)
	var ids []string
	for _, n := range mine {
		if id := a.members[n].VersionID; id != "" {
			ids = append(ids, id)
		}
	}
	out := map[string]Version{}
	if !ok || len(ids) == 0 {
		return out, nil
	}
	list, err := bulk.VersionsByID(ctx, ids)
	for _, v := range list {
		out[v.ID] = v
	}
	return out, err
}

// version elige la versión de un elemento: la que fija el conjunto si sirve aquí y, si no, la mejor.
func (a *arranging) version(ctx context.Context, pl *planner, m member, exact map[string]Version) (Version, error) {
	x, ok := pl.projects[m.ID]
	if !ok {
		return Version{}, fault.NotFound("ya no existe en %s", pl.src.Info().Name)
	}
	if v, ok := exact[m.VersionID]; ok && v.ProjectID == m.ID && a.t.Fits(v) {
		return v, nil
	}
	v, err := pl.version(ctx, x, want{id: m.ID, version: m.VersionID})
	if err == nil || m.VersionID == "" || !m.missing() || fault.Is(err, fault.KindUnavailable) {
		return v, err
	}
	return pl.version(ctx, x, want{id: m.ID})
}

// on indica si un elemento acaba activado. Añadir nunca desactiva lo que ya se usaba.
func (a *arranging) on(m member) bool {
	return m.Enabled || m.forced || !a.order.Replace && !m.missing() && !m.have.Disabled()
}

// goes indica si algo instalado sobra al sustituir.
func (a *arranging) goes(i Item) bool {
	return a.order.Replace && !a.belongs(i) && (!i.byHand() || a.order.RemoveManual)
}

func (a *arranging) belongs(i Item) bool {
	return slices.ContainsFunc(a.members, func(m member) bool { return m.have != nil && m.have.File == i.File })
}

// pass planea todo con lo que se sabe hasta ahora. Devuelve true si aprendió algo y hay que repetirlo.
func (a *arranging) pass(ctx context.Context) (again bool, err error) {
	a.have, a.idle, a.woken, a.plans, a.turns, a.out = nil, nil, nil, nil, nil, SetPlan{}
	for _, i := range a.items {
		switch {
		case a.belongs(i):
		case a.goes(i) && i.byHand(), a.goes(i) && i.Missing: // se va del todo
		case a.goes(i) || i.Disabled() && !i.Missing:
			a.idle = append(a.idle, i.Entry)
		default:
			a.have = append(a.have, i.Entry)
		}
	}
	for _, m := range a.members {
		switch {
		case m.why != "":
		case a.on(m):
			a.have = append(a.have, m.entry())
		default:
			a.idle = append(a.idle, m.entry())
		}
	}
	for _, src := range a.s.sources {
		more, err := a.plan(ctx, src)
		if err != nil {
			return false, err
		}
		again = again || more
	}
	return again || a.settle() || a.clashes(), nil
}

// plan planea lo que se descarga de una tienda.
func (a *arranging) plan(ctx context.Context, src Source) (again bool, err error) {
	pl := a.planners[src.Info().ID]
	var all plan
	for n := range a.members {
		m := a.members[n]
		if m.Source != src.Info().ID || m.why != "" || m.choice == nil {
			continue
		}
		mine := func(e Entry) bool { return e.File == m.spot() }
		pl.have, pl.idle = slices.DeleteFunc(slices.Clone(a.have), mine), slices.DeleteFunc(slices.Clone(a.idle), mine)
		w := want{id: m.ID, chosen: m.choice, off: !a.on(m)}
		if m.have != nil {
			w.replaces = &m.have.Entry
		}
		one, err := pl.resolve(ctx, []want{w})
		if ctx.Err() != nil || fault.Is(err, fault.KindUnavailable) {
			return false, cmp.Or(ctx.Err(), err)
		}
		if err == nil {
			err = a.fits(one, src)
		}
		if err != nil {
			a.leave(n, fault.Text(err))
			a.have, a.idle, again = slices.DeleteFunc(a.have, mine), slices.DeleteFunc(a.idle, mine), true
			continue
		}
		a.have, a.idle = pl.have, pl.idle
		for _, e := range one.wake {
			again = a.wake(e) || again
		}
		for _, x := range one.picks {
			e := entryFor(src.Info().ID, a.t, x.project, x.version, sums{})
			if x.off {
				a.idle = append(a.idle, e.turn(false))
			} else {
				a.have = append(a.have, e)
			}
		}
		all.picks, all.wake, all.optional = append(all.picks, one.picks...), append(all.wake, one.wake...), append(all.optional, one.optional...)
		for _, w := range one.warnings {
			all.warn(w)
		}
	}
	if len(all.picks) > 0 {
		a.plans = append(a.plans, sourcePlan{src, all})
	}
	return again, nil
}

// fits comprueba que lo que se descarga no caiga encima de otro archivo.
func (a *arranging) fits(one plan, src Source) error {
	for _, x := range one.picks {
		file := entryFor(src.Info().ID, a.t, x.project, x.version, sums{}).turn(!x.off).File
		if i := slices.IndexFunc(a.items, func(i Item) bool { return fold(i.File) == fold(file) }); i >= 0 {
			if o := a.items[i]; !o.Missing && !a.goes(o) && (x.replaces == nil || x.replaces.File != o.File) {
				return fault.Conflict("ya hay un archivo %s", o.File)
			}
		}
	}
	return nil
}

// wake apunta que algo que iba a sobrar hace falta. Devuelve true si es del propio conjunto y hay que rehacer el plan.
func (a *arranging) wake(e Entry) bool {
	for n := range a.members {
		if m := &a.members[n]; m.why == "" && m.spot() == e.File {
			m.forced = true
			return true
		}
	}
	a.woken = append(a.woken, e.File)
	return false
}

// settle recupera lo que necesita lo que ya estaba y se queda: nada que hoy funciona se rompe por irse otro.
func (a *arranging) settle() (again bool) {
	for more := true; more; {
		more = false
		for _, o := range a.items {
			if !slices.ContainsFunc(a.have, func(e Entry) bool { return turned(e.File, true) == turned(o.File, true) }) {
				continue
			}
			for _, x := range a.items {
				i := slices.IndexFunc(a.idle, func(e Entry) bool { return e.File == x.File })
				// Si los dos siguen como estaban, no es cosa de este cambio.
				if i < 0 || x.Disabled() && !o.Disabled() || !o.needs(x, a.t) || a.covered(x) {
					continue
				}
				a.idle = slices.Delete(slices.Clone(a.idle), i, i+1)
				a.have = append(a.have, x.turn(true))
				again, more = a.wake(x.Entry) || again, true
			}
		}
	}
	return again
}

// covered indica si algo que se queda hace lo mismo que x.
func (a *arranging) covered(x Item) bool {
	names := append([]string{x.Name, x.Slug}, x.Declares...)
	return slices.ContainsFunc(a.have, func(e Entry) bool { return e.covers(x.Source, x.ID, names...) })
}

// clashes deja como estaba lo que se iba a activar y se lleva mal con lo demás.
func (a *arranging) clashes() (again bool) {
	for n := range a.members {
		m := &a.members[n]
		if m.why != "" || m.missing() || m.choice != nil || !m.have.Disabled() || !a.on(*m) {
			continue
		}
		for _, o := range a.have {
			if turned(o.File, true) == turned(m.have.File, true) {
				continue
			}
			twins := len(o.Declares) > 0 && len(m.have.Declares) > 0 && is(o.Declares[0], m.have.Declares[0])
			if twins || m.have.rejects(o) || o.rejects(m.have.Entry) {
				m.why, again = "sigue desactivado: no funciona junto a «"+o.Name+"»", true
				break
			}
		}
	}
	return again
}

// notes son los avisos que no dependen de cómo quede el plan.
func (a *arranging) notes(made Target, pack *Pack) []string {
	var out []string
	if made.Software != a.t.Software || made.MCVersion != a.t.MCVersion {
		out = append(out, "El conjunto se hizo para "+made.Name()+" y este servidor es "+a.t.Name()+": se ponen versiones que sirvan aquí")
	}
	if pack != nil && a.order.Replace {
		out = append(out, "Este servidor salió del modpack «"+pack.Name+"»: al sustituir deja de ser el mismo pack")
	}
	return out
}

// maxNamed es cuántos nombres se dicen en un aviso.
const maxNamed = 10

// summary escribe lo que se va a hacer con el plan ya cerrado.
func (a *arranging) summary(notes []string) {
	out := &a.out
	out.Warnings = append([]string{}, notes...)
	warn := func(text string) {
		if !slices.Contains(out.Warnings, text) {
			out.Warnings = append(out.Warnings, text)
		}
	}
	var other []string
	for _, m := range a.members {
		switch {
		case m.why != "":
			out.Skipped = append(out.Skipped, Skipped{m.Name, m.why})
			continue
		case m.VersionID == "":
		case m.choice != nil && m.choice.ID != m.VersionID:
			other = append(other, m.label()+" → "+tidy(m.choice.Number))
		case m.choice == nil && a.moves(m):
			other = append(other, m.label()+" → "+m.have.Version)
		}
		if m.forced && !m.Enabled {
			warn("«" + m.Name + "» viene desactivado en el conjunto y se activa: otro lo necesita")
		}
		if m.missing() || m.choice != nil {
			continue
		}
		switch on := a.on(m); {
		case on == !m.have.Disabled():
			out.Same++
		case on:
			out.Enable, a.turns = append(out.Enable, *m.have), append(a.turns, *m.have)
		default:
			out.Disable, a.turns = append(out.Disable, *m.have), append(a.turns, *m.have)
		}
	}
	if len(other) > 0 {
		more := ""
		if len(other) > maxNamed {
			other, more = other[:maxNamed], "…"
		}
		warn("Aquí no sirve la versión que fija el conjunto y va otra: " + strings.Join(other, ", ") + more)
	}
	for _, i := range a.items {
		needed := slices.Contains(a.woken, i.File)
		switch {
		case a.belongs(i):
		case needed && i.Disabled():
			out.Enable, a.turns = append(out.Enable, i), append(a.turns, i)
		case needed:
			out.Kept = append(out.Kept, i)
		case a.goes(i):
			out.Remove = append(out.Remove, i)
		case i.byHand():
			out.Manual = append(out.Manual, i)
		}
	}
	a.picks(warn)
	if len(out.Remove) > 0 && a.t.Kind == Mod {
		warn("Al quitar un mod, el mundo pierde sus bloques, objetos y criaturas en cuanto se enciende el servidor, y deshacer no los devuelve: haz antes una copia de la instancia")
	}
}

func (a *arranging) picks(warn func(string)) {
	for _, x := range a.plans {
		for _, p := range x.plan.picks {
			if p.replaces != nil && !slices.ContainsFunc(a.items, func(i Item) bool { return i.File == p.replaces.File && i.Missing }) {
				i := slices.IndexFunc(a.items, func(i Item) bool { return i.File == p.replaces.File })
				a.out.Change = append(a.out.Change, Update{a.items[i], p.version})
				continue
			}
			a.out.Install = append(a.out.Install, SetPick{x.src.Info().ID, Foreseen{p.project, p.version, p.requested}, !p.off})
		}
		for _, w := range x.plan.warnings {
			warn(w)
		}
	}
}
