package content

import (
	"cmp"
	"context"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/files"
)

// Group es de qué lado es un mod.
type Group string

// Grupos.
const (
	BothSides   Group = "both"
	ServerSide  Group = "server"
	ClientSide  Group = "client"
	UnknownSide Group = "unknown"
)

// Por qué un mod se toma por solo de cliente, o por qué se queda aunque lo parezca.
const (
	// WhyPack: lo dice el modpack; WhyStore, su tienda; WhyFile, su propio jar; WhyKnown, known.yaml.
	WhyPack  = "pack"
	WhyStore = "store"
	WhyFile  = "file"
	WhyKnown = "known"
	// WhyNeeded: parece de cliente, pero otro que se queda lo necesita en el servidor.
	WhyNeeded = "needed"
	// WhyUndecided: parece de cliente y otro lo necesita, pero sin leer su jar no se sabe en qué lado.
	WhyUndecided = "undecided"
)

// sha512Length es lo que mide una huella SHA-512 escrita en hexadecimal.
const sha512Length = 128

// sortTimeout es lo que se espera a las tiendas al separar los mods de un pack.
const sortTimeout = 25 * time.Second

// PackMod es un mod de un modpack que hay que poner en su grupo.
type PackMod struct {
	// Name puede ir vacío: se busca.
	Name string
	// File es dónde se instalaría y Now, dónde está el jar mientras tanto; vacío si no se tiene.
	File, Now string
	// Sum es su huella SHA-512 o SHA-1; solo hace falta si no se tiene el jar.
	Sum string
	// Side es lo que ya se sabe de él, y Why, por quién.
	Side Side
	Why  string
	// Source, ID y Dependencies son los de la tienda de la que lo saca el pack, si lo dice.
	Source, ID   string
	Dependencies []Dependency

	// Group es el resultado; By son los que lo necesitan, con WhyNeeded y WhyUndecided.
	Group Group
	By    []string

	// basis es por qué parece de cliente, aunque se quede; foundIn y foundID, cuál es en la tienda que lo
	// reconoció por su huella.
	basis, foundIn, foundID string
}

// LeftOut es cómo se anota si no se instala.
func (m PackMod) LeftOut() LeftOut {
	return LeftOut{Name: m.Name, File: path.Base(m.File), Why: m.Why, Source: cmp.Or(m.foundIn, m.Source), ID: cmp.Or(m.foundID, m.ID)}
}

// Sorted son los mods de un pack, cada uno en su grupo.
type Sorted struct {
	Mods []PackMod
	// Gaps indica que a algún mod que se queda le falta algo que no está entre los jar que se tienen.
	Gaps bool
	// Offline indica que alguna tienda no contestó: puede haber mods de cliente sin reconocer.
	Offline bool
}

// AnyMods es el Target de un pack que no dice para qué cargador es.
func AnyMods() Target { return Target{Kind: Mod, Dir: modsDir, Loaders: modLoaders} }

var modLoaders = []string{"fabric", "quilt", "forge", "neoforge"}

// IsMod indica si una ruta es de un jar de la carpeta de mods.
func IsMod(name string) bool { return strings.EqualFold(path.Dir(name), modsDir) && isJar(name) }

// packed es un PackMod con todo lo que se sabe de él.
type packed struct {
	PackMod
	item Item
	why  string // por qué parece de cliente; vacío si no lo parece
	kept bool   // lo parece, pero otro lo necesita
}

// demand es algo que un mod necesita. sure indica que hace falta en el servidor; si no, solo lo dice
// una tienda, que no distingue los lados.
type demand struct {
	source, id, name string
	sure             bool
}

// Sides separa los mods de un pack con lo mismo que usa Audit: el jar, lo que dicen las tiendas por su
// huella y los problemas conocidos. Lo que no se sabe se queda, y también lo que otro necesita.
func (s *Service) Sides(ctx context.Context, root *os.Root, t Target, mods []PackMod) (Sorted, error) {
	list, answered, err := s.study(ctx, root, t, mods)
	if err != nil {
		return Sorted{}, err
	}
	gaps, err := keepNeeded(ctx, t, list)
	if err != nil {
		return Sorted{}, err
	}
	out := Sorted{Mods: make([]PackMod, len(list)), Gaps: gaps, Offline: !answered}
	for i, x := range list {
		out.Mods[i] = x.result(t, list)
	}
	return out, nil
}

// study reúne lo que se sabe de cada mod.
func (s *Service) study(ctx context.Context, root *os.Root, t Target, mods []PackMod) ([]packed, bool, error) {
	list, entries := make([]packed, len(mods)), make([]Entry, len(mods))
	near, far := make([]string, len(mods)), make([]string, len(mods)) // SHA-512 y SHA-1: van en consultas distintas
	for i, m := range mods {
		list[i].PackMod = m
		if m.Now == "" {
			entries[i] = localEntry(m.File, Jar{}, t)
			if len(m.Sum) == sha512Length {
				near[i] = m.Sum
			} else {
				far[i] = m.Sum
			}
			continue
		}
		c, err := s.inspect(ctx, root, m.Now, t, true)
		if err != nil {
			return nil, false, files.Explain(err)
		}
		list[i].item.jar, near[i] = c.jar, c.sums.sha512
		entries[i] = localEntry(m.File, c.jar, t)
	}
	asking, cancel := context.WithTimeout(ctx, sortTimeout)
	defer cancel()
	jar := func(i int) Jar { return list[i].item.jar }
	answered := true
	for _, hashes := range [][]string{near, far} {
		if slices.ContainsFunc(hashes, func(h string) bool { return h != "" }) {
			answered = s.identify(asking, t, entries, hashes, jar) && answered
		}
	}
	for i := range list {
		list[i].item.Entry = entries[i]
		if err := list[i].judge(t); err != nil {
			return nil, false, err
		}
	}
	return list, answered, ctx.Err()
}

// judge decide si un mod parece solo de cliente.
func (x *packed) judge(t Target) error {
	e := x.item.Entry
	if x.Name == "" {
		x.Name = e.Name
	}
	known, err := knownClient(t, e)
	d, _ := x.item.jar.For(t)
	server := x.Side.Client == SupportUnsupported || e.Side.Client == SupportUnsupported
	switch {
	case d.ClientOnly:
		x.why = WhyFile
	case known:
		x.why = WhyKnown
	case server: // si unos dicen cliente y otros servidor, no se sabe: se queda
	case x.Side.Server == SupportUnsupported:
		x.why = cmp.Or(x.basis, x.Why, WhyStore)
	case e.Side.Server == SupportUnsupported:
		x.why = WhyStore
	}
	return err
}

func (x *packed) stays() bool { return x.why == "" || x.kept }

// demands es lo que necesita un mod. Si se tiene su jar decide él, que sí dice en qué lado.
func (x *packed) demands(t Target) []demand {
	var out []demand
	if own, ok := x.item.jar.For(t); ok {
		for _, id := range own.Depends {
			if !slices.Contains(builtin, strings.ToLower(id)) && !named(x.item.jar.Bundled, id) && !named(own.Provides, id) {
				out = append(out, demand{name: id, sure: true})
			}
		}
		return out
	}
	add := func(source string, deps []Dependency) {
		for _, d := range deps {
			if d.Kind == Required {
				out = append(out, demand{source, d.ID, d.Name, x.Now != ""})
			}
		}
	}
	add(x.Source, x.Dependencies)
	add(x.item.Source, x.item.Dependencies)
	return out
}

func (x *packed) covers(d demand) bool {
	return d.id != "" && x.Source == d.source && x.ID == d.id || x.item.covers(d.source, d.id, d.name) || is(x.Name, d.name) || d.name != "" && named(x.item.jar.Bundled, d.name)
}

// keepNeeded conserva lo que parece de cliente pero necesita alguno que se queda, y lo que necesite eso a
// su vez. Devuelve si a alguno le falta algo que no está.
func keepNeeded(ctx context.Context, t Target, list []packed) (gaps bool, err error) {
	met := map[demand]bool{} // lo que ya cubre alguno que se queda: nada deja de quedarse
	for again := true; again; {
		again, gaps = false, false
		for i := range list {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !list[i].stays() {
				continue
			}
			for _, d := range list[i].demands(t) {
				if met[d] {
					continue
				}
				covers := func(x packed) bool { return x.covers(d) }
				if slices.ContainsFunc(list, func(x packed) bool { return x.stays() && x.covers(d) }) {
					met[d] = true
					continue
				}
				if !slices.ContainsFunc(list, covers) {
					gaps = gaps || d.sure
					continue
				}
				for j := range list {
					if list[j].covers(d) {
						list[j].kept, again = true, true
					}
				}
			}
		}
	}
	return gaps, nil
}

// result es el PackMod ya en su grupo.
func (x *packed) result(t Target, list []packed) PackMod {
	m, e := x.PackMod, x.item.Entry
	m.Name, m.Group, m.Why, m.By = tidy(m.Name), UnknownSide, "", nil
	m.Side = Side{worse(m.Side.Client, e.Side.Client), worse(m.Side.Server, e.Side.Server)}
	m.basis = cmp.Or(x.why, m.basis)
	if e.Source != Local {
		m.foundIn, m.foundID = e.Source, e.ID
	}
	switch {
	case !x.stays():
		m.Group, m.Why = ClientSide, x.why
		m.Side = Side{SupportRequired, SupportUnsupported}
	case x.kept:
		m.Why = WhyUndecided
		for i := range list {
			for _, d := range list[i].demands(t) {
				if !list[i].stays() || &list[i] == x || !x.covers(d) {
					continue
				}
				if d.sure {
					m.Group, m.Why = BothSides, WhyNeeded
				}
				if by := tidy(list[i].Name); !slices.Contains(m.By, by) {
					m.By = append(m.By, by)
				}
			}
		}
	case m.Side.Client == SupportUnsupported && m.Side.Server != SupportUnsupported:
		m.Group = ServerSide
	case m.Side != Side{} && m.Side.Client != SupportUnsupported:
		m.Group = BothSides
	}
	return m
}

// worse junta lo que dicen dos sitios: si uno dice que no funciona, vale ese.
func worse(a, b Support) Support {
	if a == "" || b == SupportUnsupported {
		return b
	}
	return a
}
