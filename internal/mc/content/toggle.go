package content

import (
	"context"
	"slices"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

// Ref es un contenido instalado. Source puede ir vacío si su id no se repite.
type Ref struct {
	Source string `json:"source"`
	ID     string `json:"id"`
}

// Toggled es lo que cambió al activar o desactivar.
type Toggled struct {
	Changed  []Item
	Warnings []string
}

// Toggle activa o desactiva contenido sin borrarlo, en un solo cambio que se puede deshacer. Al activar vuelve
// también lo que haga falta y esté desactivado. Desactivar algo que otro necesita, o activar algo que se lleva mal
// con lo que hay, pide force.
func (s *Service) Toggle(ctx context.Context, place Place, list []Ref, on, force bool) (Toggled, error) {
	if len(list) == 0 || len(list) > maxEntries {
		return Toggled{}, fault.Invalid("items", "elige al menos un plugin o mod")
	}
	root, t, err := open(place.Dir)
	if err != nil {
		return Toggled{}, err
	}
	defer root.Close()
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return Toggled{}, err
	}
	w := &switching{t: t, items: items, on: on}
	for _, ref := range list {
		i, err := find(items, ref.Source, ref.ID)
		if err != nil {
			return Toggled{}, err
		}
		if i.Missing {
			return Toggled{}, fault.Conflict("falta el archivo de «%s»; quítalo de la lista e instálalo otra vez", i.Name)
		}
		w.choose(i)
	}
	if place.Online {
		return Toggled{}, errOnline
	}
	if len(w.chosen) == 0 {
		return Toggled{}, nil
	}
	check := w.off
	if on {
		check = w.enable
	}
	if err := check(force); err != nil {
		return Toggled{}, err
	}
	c := change{Action: ActionDisable, User: place.User, At: s.now().UTC().Truncate(time.Millisecond), Before: entriesOf(items, true)}
	if on {
		c.Action = ActionEnable
	}
	out := Toggled{Warnings: w.warnings}
	after := slices.Clone(items)
	for n, i := range after {
		if !w.has(i) {
			continue
		}
		c.turn(i.Entry, on)
		c.Names = append(c.Names, i.Name)
		after[n].Entry = i.turn(on)
		out.Changed = append(out.Changed, after[n])
	}
	return out, apply(root, c, entriesOf(after, true), nil)
}

// switching es lo que se va a activar o desactivar.
type switching struct {
	t        Target
	items    []Item
	on       bool
	chosen   []Item
	warnings []string
}

func (w *switching) has(i Item) bool {
	return slices.ContainsFunc(w.chosen, func(o Item) bool { return o.File == i.File })
}

// choose apunta algo, salvo que ya esté como se pide.
func (w *switching) choose(i Item) {
	if i.Disabled() == w.on && !w.has(i) {
		w.chosen = append(w.chosen, i)
	}
}

// active es lo que carga el servidor sin contar lo elegido.
func (w *switching) active() []Item {
	return slices.DeleteFunc(slices.Clone(w.items), func(i Item) bool { return i.Missing || i.Disabled() || w.has(i) })
}

func (w *switching) off(force bool) error {
	rest := w.active()
	for _, i := range w.chosen {
		if users := dependents(i, rest, w.t); len(users) > 0 && !force {
			return fault.Conflict("«%s» hace falta para %s; desactívalo también o confirma que quieres seguir", i.Name, joinAnd(users))
		}
	}
	return nil
}

func (w *switching) enable(force bool) error {
	for n := 0; n < len(w.chosen); n++ { // crece con lo que hace falta
		w.wake(w.chosen[n])
	}
	on := w.active()
	for _, i := range w.chosen {
		if other, ok := twin(i.Entry, on); ok {
			return fault.Conflict("«%s» ya está activado en %s; dos copias a la vez impiden que el servidor arranque", i.Name, other.File)
		}
		for _, o := range on {
			if !force && (i.rejects(o.Entry) || o.rejects(i.Entry)) {
				return fault.Conflict("«%s» no funciona junto a «%s»; desactiva uno de los dos", i.Name, o.Name)
			}
		}
		if warning, _ := check(i.Entry, i.jar, w.t, true); warning != "" {
			w.warnings = append(w.warnings, warning)
		}
		on = append(on, Item{Entry: i.turn(true), Managed: i.Managed, jar: i.jar})
	}
	w.gaps(on)
	return nil
}

// wake elige también lo desactivado que necesita i, si nadie activo lo cubre ya.
func (w *switching) wake(i Item) {
	for _, x := range w.items {
		if !x.Disabled() || x.Missing || w.has(x) || !i.needs(x, w.t) {
			continue
		}
		names := append([]string{x.Name, x.Slug}, x.Declares...)
		if slices.ContainsFunc(slices.Concat(w.active(), w.chosen), func(o Item) bool { return o.covers(x.Source, x.ID, names...) }) {
			continue
		}
		w.choose(x)
		w.warnings = append(w.warnings, "«"+x.Name+"» se activa también: lo necesita «"+i.Name+"»")
	}
}

// gaps avisa de lo que necesita lo que se activa y no está.
func (w *switching) gaps(on []Item) {
	a := newAuditor(w.t, on)
	a.dependencies()
	for _, f := range a.list {
		if slices.ContainsFunc(w.chosen, func(i Item) bool { return slices.Contains(f.Items, turned(i.File, true)) }) {
			w.warnings = append(w.warnings, f.Title+". "+f.Detail)
		}
	}
}
