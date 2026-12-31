package content

import (
	"context"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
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

// Bulk es una Source que lee muchas versiones concretas de una vez.
type Bulk interface {
	VersionsByID(ctx context.Context, ids []string) ([]Version, error)
}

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

// Describe completa unos elementos con el nombre y la versión que dice su tienda. Falla si alguno no existe o no puede
// ir en un servidor como t; la versión de Minecraft no se mira, que un conjunto vale para varias.
func (s *Service) Describe(ctx context.Context, t Target, list []SetItem) ([]SetItem, error) {
	out := slices.Clone(list)
	for _, x := range list {
		if _, err := s.usable(x.Source); err != nil {
			return nil, err
		}
		if !ValidID(x.ID) || x.VersionID != "" && !ValidID(x.VersionID) {
			return nil, fault.Invalid("items", "«%s» no es un identificador válido", tidy(x.ID))
		}
	}
	for _, src := range s.sources {
		var ids, pinned []string
		for _, x := range list {
			if x.Source == src.Info().ID {
				ids = append(ids, x.ID)
				if x.VersionID != "" {
					pinned = append(pinned, x.VersionID)
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		found, err := src.Projects(ctx, ids)
		if err != nil {
			return nil, err
		}
		exact, err := bulkVersions(ctx, src, pinned)
		if err != nil {
			return nil, err
		}
		err = each(ctx, len(out), func(ctx context.Context, n int) (err error) {
			if out[n].Source == src.Info().ID {
				out[n], err = describe(ctx, src, t, out[n], found, exact)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func describe(ctx context.Context, src Source, t Target, x SetItem, found []Project, exact map[string]Version) (SetItem, error) {
	i := slices.IndexFunc(found, func(p Project) bool { return p.ID == x.ID || strings.EqualFold(p.Slug, x.ID) })
	if i < 0 {
		return x, fault.NotFound("«%s» no existe en %s", tidy(x.ID), src.Info().Name)
	}
	p := found[i]
	if p.Kind == Modpack || len(p.Loaders) > 0 && !t.Accepts(p.Loaders) {
		sw, _ := versions.Find(t.Software)
		return x, problem(CodeWrongFile, "«%s» no es para %s", tidy(p.Name), sw.Name)
	}
	x.ID, x.Slug, x.Name, x.Version = p.ID, tidy(p.Slug), tidy(p.Name), ""
	if x.VersionID == "" {
		return x, nil
	}
	v, ok := exact[x.VersionID]
	if !ok && exact != nil { // ya se preguntó por ella: volver a hacerlo una a una gastaría el cupo de la tienda
		return x, fault.NotFound("eso no existe en %s", src.Info().Name)
	}
	if !ok {
		var err error
		if v, err = src.Version(ctx, p.ID, x.VersionID); err != nil {
			return x, err
		}
	}
	if v.ProjectID != p.ID {
		return x, fault.Invalid("items", "esa versión no es de «%s»", x.Name)
	}
	x.VersionID, x.Version = v.ID, tidy(v.Number)
	return x, nil
}

// bulkVersions lee versiones concretas de una vez; nil si la tienda no sabe y hay que preguntar por cada una.
func bulkVersions(ctx context.Context, src Source, ids []string) (map[string]Version, error) {
	bulk, ok := src.(Bulk)
	if !ok {
		return nil, nil
	}
	out := map[string]Version{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := bulk.VersionsByID(ctx, ids)
	for _, v := range list {
		out[v.ID] = v
	}
	return out, err
}
