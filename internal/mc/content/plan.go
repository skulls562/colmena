package content

import (
	"context"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
)

// maxPicks es lo más que se instala de una vez con sus dependencias.
const maxPicks = 100

// pick es algo que se va a instalar.
type pick struct {
	project   Project
	version   Version
	requested bool
	replaces  *Entry // en una actualización, lo que había
}

// plan es lo que hay que hacer para instalar o actualizar algo.
type plan struct {
	picks    []pick
	optional []Dependency
	warnings []string
}

func (p *plan) warn(text string) {
	if !slices.Contains(p.warnings, text) {
		p.warnings = append(p.warnings, text)
	}
}

// want es un contenido pedido, o que necesita otro.
type want struct {
	id, version string
	needed      string // quién lo necesita; vacío si lo pidió el usuario
	replaces    *Entry
	chosen      *Version // ya elegida, en una actualización
}

// planner resuelve las dependencias de una tienda.
type planner struct {
	src   Source
	t     Target
	have  []Entry
	force bool // instalar aunque la tienda diga que es solo para el cliente

	out plan
	// projects son las fichas ya leídas.
	projects map[string]Project
}

// resolve decide qué versiones instalar, por niveles: lo pedido, lo que necesita, lo que necesita
// eso… Falla entera si algo no tiene una versión que sirva.
func (p *planner) resolve(ctx context.Context, wants []want) (plan, error) {
	p.out = plan{}
	if p.projects == nil {
		p.projects = map[string]Project{}
	}
	seen := map[string]bool{}
	for len(wants) > 0 {
		if err := p.load(ctx, wants); err != nil {
			return plan{}, err
		}
		var next []want
		for _, w := range wants {
			if seen[w.id] {
				continue
			}
			seen[w.id] = true
			deps, err := p.choose(ctx, w)
			if err != nil {
				return plan{}, err
			}
			next = append(next, deps...)
			if len(p.out.picks) > maxPicks {
				return plan{}, fault.Conflict("instalar esto arrastra más de %d archivos; hazlo por partes", maxPicks)
			}
		}
		wants = next
	}
	if err := p.conflicts(); err != nil {
		return plan{}, err
	}
	return p.out, p.suggest(ctx)
}

// load pide las fichas que falten, todas juntas.
func (p *planner) load(ctx context.Context, wants []want) error {
	var ids []string
	for i, w := range wants {
		if w.id == "" { // algunas dependencias solo dicen la versión
			v, err := p.src.Version(ctx, "", w.version)
			if err != nil {
				return err
			}
			wants[i].id = v.ProjectID
		}
		if _, ok := p.projects[wants[i].id]; !ok && !slices.Contains(ids, wants[i].id) {
			ids = append(ids, wants[i].id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	list, err := p.src.Projects(ctx, ids)
	if err != nil {
		return err
	}
	for _, x := range list {
		p.projects[x.ID] = x
	}
	return nil
}

func (p *planner) installed(x Project) (Entry, bool) {
	i := slices.IndexFunc(p.have, func(e Entry) bool { return e.covers(p.src.Info().ID, x.ID, x.Name, x.Slug) })
	if i < 0 {
		return Entry{}, false
	}
	return p.have[i], true
}

// choose elige la versión de algo y devuelve lo que necesita.
func (p *planner) choose(ctx context.Context, w want) ([]want, error) {
	x, ok := p.projects[w.id]
	switch {
	case !ok && w.needed != "":
		return nil, fault.Conflict("«%s» necesita algo que ya no está en %s (%s); instálalo a mano antes", w.needed, p.src.Info().Name, w.id)
	case !ok:
		return nil, fault.NotFound("eso no existe en %s", p.src.Info().Name)
	}
	if e, ok := p.installed(x); ok && w.replaces == nil {
		if w.needed == "" {
			return nil, fault.Conflict("«%s» ya está instalado (%s)", x.Name, e.Version)
		}
		return nil, nil
	}
	v, err := p.version(ctx, x, w)
	if err != nil {
		return nil, err
	}
	side := x.Side
	if v.Side.Server != "" {
		side = v.Side
	}
	if side.Server == SupportUnsupported && !p.force {
		if w.needed != "" {
			p.out.warn("«" + w.needed + "» pide «" + x.Name + "», que es solo para el cliente: no se instala en el servidor")
			return nil, nil
		}
		return nil, problem(CodeClientOnly, "«%s» es solo para el cliente: no sirve en un servidor y puede impedir que arranque. Tus jugadores lo instalan en su juego", x.Name)
	}
	if v.Manual != "" {
		return nil, manual(x.Name, w.needed, v)
	}
	x.Side = side
	p.out.picks = append(p.out.picks, pick{x, v, w.needed == "", w.replaces})
	var next []want
	for _, d := range v.Dependencies {
		switch {
		case d.Kind == Required && d.ID == "" && d.VersionID == "":
			p.out.warn("«" + x.Name + "» necesita «" + d.Name + "», que no está en " + p.src.Info().Name + ": súbelo a mano")
		case d.Kind == Required:
			next = append(next, want{id: d.ID, version: d.VersionID, needed: x.Name})
		case d.Kind == Optional && d.ID != "" && len(p.out.optional) < maxPicks:
			p.out.optional = append(p.out.optional, d)
		}
	}
	return next, nil
}

func manual(name, needed string, v Version) error {
	why := ""
	if needed != "" {
		why = ", que necesita «" + needed + "»"
	}
	return problem(CodeManual, "el autor de «%s»%s no deja que lo descargue un programa: bájalo de %s y súbelo aquí", name, why, v.Manual)
}

// version busca la versión que toca. Una dependencia que pide una exacta la recibe si sirve para
// este servidor; si no, la mejor de las que sirven.
func (p *planner) version(ctx context.Context, x Project, w want) (Version, error) {
	if w.chosen != nil {
		return *w.chosen, nil
	}
	if w.version != "" {
		v, err := p.src.Version(ctx, x.ID, w.version)
		switch {
		case err != nil && w.needed == "":
			return Version{}, err
		case err == nil && v.ProjectID == x.ID && p.t.Fits(v):
			return v, nil
		case w.needed == "":
			return Version{}, problem(CodeWrongFile, "esa versión de «%s» no es para %s", x.Name, p.t.Name())
		}
	}
	list, err := p.src.Versions(ctx, x.ID, p.t)
	if err != nil {
		return Version{}, err
	}
	v, ok := Pick(slices.DeleteFunc(slices.Clone(list), func(v Version) bool { return !p.t.Fits(v) }), p.t, Alpha)
	switch {
	case ok:
		return v, nil
	case w.needed != "":
		return Version{}, fault.Conflict("«%s» necesita «%s», que no tiene ninguna versión para %s", w.needed, x.Name, p.t.Name())
	}
	return Version{}, fault.Conflict("«%s» no tiene ninguna versión para %s", x.Name, p.t.Name())
}

// conflicts rechaza lo que se declara incompatible con lo demás, en los dos sentidos.
func (p *planner) conflicts() error {
	source := p.src.Info().ID
	clash := func(name string, deps []Dependency, other, id, versionID string) error {
		for _, d := range deps {
			if d.Kind == Incompatible && d.ID == id && (d.VersionID == "" || d.VersionID == versionID) {
				return fault.Conflict("«%s» no funciona junto a «%s»; quita uno de los dos", name, other)
			}
		}
		return nil
	}
	for _, a := range p.out.picks {
		for _, b := range p.out.picks {
			if err := clash(a.project.Name, a.version.Dependencies, b.project.Name, b.project.ID, b.version.ID); err != nil && a.project.ID != b.project.ID {
				return err
			}
		}
		for _, e := range p.have {
			replaced := slices.ContainsFunc(p.out.picks, func(x pick) bool { return x.replaces != nil && x.replaces.File == e.File })
			if replaced || e.Source != source {
				continue
			}
			if err := clash(a.project.Name, a.version.Dependencies, e.Name, e.ID, e.VersionID); err != nil {
				return err
			}
			if err := clash(e.Name, e.Dependencies, a.project.Name, a.project.ID, a.version.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// suggest pone nombre a las dependencias, para anotarlas y para proponer las opcionales que no
// están.
func (p *planner) suggest(ctx context.Context) error {
	names, err := p.names(ctx)
	if err != nil {
		return err
	}
	for i := range p.out.picks {
		v := &p.out.picks[i].version
		v.Dependencies = name(v.Dependencies, names)
	}
	var out []Dependency
	for _, d := range name(p.out.optional, names) {
		planned := slices.ContainsFunc(p.out.picks, func(x pick) bool { return x.project.ID == d.ID })
		known := slices.ContainsFunc(out, func(o Dependency) bool { return o.ID == d.ID })
		x := p.projects[d.ID]
		if _, have := p.installed(x); x.ID != "" && !have && !planned && !known && x.Side.Server != SupportUnsupported {
			out = append(out, d)
		}
	}
	p.out.optional = out
	return nil
}

func (p *planner) names(ctx context.Context) (map[string]Project, error) {
	var missing []want
	for _, x := range p.out.picks {
		for _, d := range x.version.Dependencies {
			if d.ID != "" {
				missing = append(missing, want{id: d.ID})
			}
		}
	}
	return p.projects, p.load(ctx, missing)
}

// name devuelve las dependencias con el nombre de su ficha, sin las que no se pueden identificar.
func name(deps []Dependency, known map[string]Project) []Dependency {
	out := []Dependency{}
	for _, d := range deps {
		if d.ID == "" {
			continue
		}
		if x, ok := known[d.ID]; ok {
			d.Name = x.Name
		}
		if d.Name = tidy(d.Name); d.Name == "" {
			d.Name = d.ID
		}
		out = append(out, d)
	}
	return out
}

// fileName decide cómo se llama un jar en el disco. El nombre viene de Internet: si tiene algo
// raro se cambia por uno propio.
func fileName(t Target, x Project, v Version) string {
	name := t.Dir + "/" + v.File.Name
	if !strings.ContainsAny(v.File.Name, `/\`) && validFile(name, t.Dir) {
		return name
	}
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._+-", r) {
			return r
		}
		return -1
	}, plain(x.Name)+"-"+v.Number)
	return t.Dir + "/" + strings.Trim(safe[:min(len(safe), maxName)], ".-") + jarSuffix
}

// ModPath es la ruta donde se instala una versión de un mod.
func ModPath(x Project, v Version) string { return fileName(Target{Dir: modsDir}, x, v) }

// ManualNeeded es el error de algo que su autor no deja descargar a un programa.
func ManualNeeded(what, page string) error {
	return problem(CodeManual, "el autor de %s no deja que lo descargue un programa: bájalo de %s y súbelo aquí", what, page)
}
