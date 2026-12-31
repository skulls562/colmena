package content

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	maxQuery    = 100
	maxPage     = 100
	maxVersions = 50
)

// Search busca en una tienda.
func (s *Service) Search(ctx context.Context, source string, q Query) (Results, error) {
	src, err := s.usable(source)
	if err != nil {
		return Results{}, err
	}
	if q.Text = strings.TrimSpace(q.Text); utf8.RuneCountInString(q.Text) > maxQuery || !utf8.ValidString(q.Text) {
		return Results{}, fault.Invalid("q", "la búsqueda admite hasta %d caracteres", maxQuery)
	}
	if q.Page = cmp.Or(q.Page, 1); q.Page < 1 || q.Page > maxPage {
		return Results{}, fault.Invalid("page", "la página debe estar entre 1 y %d", maxPage)
	}
	if !slices.Contains(src.Info().Kinds, q.Kind) {
		return Results{Hits: []Hit{}}, nil // Hangar, por ejemplo, solo tiene plugins
	}
	out, err := src.Search(ctx, q)
	for _, h := range out.Hits {
		s.keepIcon(source, h.Project)
	}
	return out, err
}

func (s *Service) usable(source string) (Source, error) {
	src, err := s.Source(source)
	if err != nil {
		return nil, err
	}
	if i := src.Info(); i.NeedsKey && !i.KeySet {
		return nil, KeyMissing(i.Name)
	}
	return src, nil
}

// Detail es la ficha de un contenido con sus versiones, la más nueva primero.
type Detail struct {
	Project  Project
	Versions []Version
	// Pick es la versión que se instalaría en el servidor, vacía si ninguna sirve.
	Pick string
}

// Detail lee la ficha de un contenido y sus versiones para t, o todas con el cero.
func (s *Service) Detail(ctx context.Context, source, id string, t Target) (Detail, error) {
	src, err := s.usable(source)
	if err != nil {
		return Detail{}, err
	}
	if !ValidID(id) {
		return Detail{}, fault.NotFound("eso no existe en %s", src.Info().Name)
	}
	found, err := src.Projects(ctx, []string{id})
	if err != nil {
		return Detail{}, err
	}
	if len(found) == 0 {
		return Detail{}, fault.NotFound("eso no existe en %s", src.Info().Name)
	}
	s.keepIcon(source, found[0])
	list, err := src.Versions(ctx, found[0].ID, t)
	if err != nil {
		return Detail{}, err
	}
	out := Detail{Project: found[0]}
	if t.Software != "" {
		list = slices.DeleteFunc(slices.Clone(list), func(v Version) bool { return !t.Fits(v) })
		if v, ok := Pick(list, t, Alpha); ok {
			out.Pick = v.ID
		}
	}
	slices.SortStableFunc(list, func(a, b Version) int { return b.Published.Compare(a.Published) })
	out.Versions = list[:min(len(list), maxVersions)]
	return out, s.nameDependencies(ctx, src, out.Versions)
}

func (s *Service) nameDependencies(ctx context.Context, src Source, list []Version) error {
	byID := map[string]Version{}
	for _, v := range list {
		byID[v.ID] = v
	}
	if !slices.ContainsFunc(list, func(v Version) bool { return len(v.Dependencies) > 0 }) {
		return nil
	}
	known, err := s.projects(ctx, src, byID)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Dependencies = name(list[i].Dependencies, known)
	}
	return nil
}
