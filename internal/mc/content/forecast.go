package content

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
)

// Foreseen es algo que se instalaría.
type Foreseen struct {
	Project Project
	Version Version
	// Requested es false si solo viene porque otro lo necesita.
	Requested bool
}

// Forecast es lo que haría una instalación que todavía no se ha hecho.
type Forecast struct {
	Picks    []Foreseen
	Skipped  []Skipped
	Warnings []string
}

// Lookup lee las fichas de varios contenidos por su id o su nombre corto. Los que no existan no
// vienen.
func (s *Service) Lookup(ctx context.Context, source string, ids []string) ([]Project, error) {
	src, err := s.usable(source)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return src.Projects(ctx, ids)
}

// Forecast dice qué se instalaría en un servidor como t que ya tiene have, con las mismas reglas que
// Install y sin descargar nada. Lo que no se pueda instalar no frena a lo demás: sale en Skipped.
func (s *Service) Forecast(ctx context.Context, source string, t Target, have []Item, ids []string) (Forecast, error) {
	src, err := s.usable(source)
	if err != nil {
		return Forecast{}, err
	}
	out := Forecast{Picks: []Foreseen{}, Skipped: []Skipped{}, Warnings: []string{}}
	pl := &planner{src: src, t: t, projects: map[string]Project{}}
	pl.have, pl.idle = split(have)
	for _, id := range ids {
		if !ValidID(id) {
			return Forecast{}, fault.Invalid("content_id", "ese identificador no es válido")
		}
		if i := slices.IndexFunc(out.Picks, func(f Foreseen) bool { return f.Project.ID == id }); i >= 0 {
			out.Picks[i].Requested = true // ya venía como dependencia
			continue
		}
		one, err := pl.resolve(ctx, []want{{id: id}})
		if ctx.Err() != nil {
			return Forecast{}, ctx.Err()
		}
		if fault.Is(err, fault.KindUnavailable) {
			return Forecast{}, err
		}
		if err != nil {
			out.Skipped = append(out.Skipped, Skipped{tidy(cmp.Or(pl.projects[id].Name, id)), fault.Text(err)})
			continue
		}
		for _, p := range one.picks {
			out.Picks = append(out.Picks, Foreseen{p.project, p.version, p.requested})
			pl.have = append(pl.have, entryFor(src.Info().ID, t, p.project, p.version, sums{}))
		}
		out.Warnings = append(out.Warnings, one.warnings...)
	}
	return out, nil
}

// Same indica si dos nombres de contenido son el mismo, sin mirar mayúsculas, espacios ni signos.
func Same(a, b string) bool { return is(a, b) }

// Resembles indica si un nombre está dentro del otro, como «Chunky» en «Chunky Border».
func Resembles(a, b string) bool {
	x, y := plain(a), plain(b)
	return len(x) >= 3 && len(y) >= 3 && (strings.Contains(x, y) || strings.Contains(y, x))
}
