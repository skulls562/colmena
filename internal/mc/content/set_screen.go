package content

import (
	"context"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
)

// Por qué algo de un perfil importado no entra.
const (
	LeftMissing      = "missing"      // no existe en su tienda
	LeftIncompatible = "incompatible" // no es para ese software
	LeftVersion      = "version"      // la versión fijada no existe o es de otra cosa
	LeftStore        = "store"        // la tienda no está disponible aquí
	LeftClient       = "client"       // es solo para el juego de quien juega
	LeftUnknown      = "unknown"      // la tienda no reconoce el archivo
)

// Left es algo que se queda fuera. Name es lo mejor que se sabe de él.
type Left struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Why    string `json:"reason"`
}

// Screen es Describe para una lista ajena: lo que no se puede poner no la tumba, sale en left. Falla solo si una tienda no
// contesta.
func (s *Service) Screen(ctx context.Context, t Target, list []SetItem) (ok []SetItem, left []Left, err error) {
	out := slices.Clone(list)
	why := make([]Left, len(list))
	for n, x := range list {
		if _, err := s.usable(x.Source); err != nil {
			why[n] = Left{x.Source, tidy(x.ID), LeftStore}
		}
	}
	for _, src := range s.sources {
		var ids, pinned []string
		for n, x := range list {
			if x.Source == src.Info().ID && why[n].Why == "" {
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
			return nil, nil, err
		}
		exact, err := bulkVersions(ctx, src, pinned)
		if err != nil {
			return nil, nil, err
		}
		if exact != nil {
			// Las que faltan no existen: sin apuntarlas, describe preguntaría por cada una y un archivo con cientos de
			// versiones inventadas gastaría el cupo de la tienda.
			for _, id := range pinned {
				if _, ok := exact[id]; !ok {
					exact[id] = Version{}
				}
			}
		}
		err = each(ctx, len(out), func(ctx context.Context, n int) (err error) {
			x := list[n]
			if x.Source != src.Info().ID || why[n].Why != "" {
				return nil
			}
			if out[n], err = describe(ctx, src, t, x, found, exact); err == nil {
				return nil
			}
			i := slices.IndexFunc(found, func(p Project) bool { return p.ID == x.ID || strings.EqualFold(p.Slug, x.ID) })
			name, reason := tidy(x.ID), LeftMissing
			if i >= 0 {
				name, reason = tidy(found[i].Name), LeftVersion
				if found[i].Kind == Modpack || len(found[i].Loaders) > 0 && !t.Accepts(found[i].Loaders) {
					reason = LeftIncompatible
				}
			}
			if !fault.Is(err, fault.KindNotFound) && !fault.Is(err, fault.KindInvalid) && reason != LeftIncompatible {
				return err
			}
			why[n] = Left{x.Source, name, reason}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	ok, left = []SetItem{}, []Left{}
	for n := range list {
		if why[n].Why == "" {
			ok = append(ok, out[n])
		} else {
			left = append(left, why[n])
		}
	}
	return ok, left, nil
}

// Identify reconoce archivos por su huella en una tienda que sepa hacerlo.
func (s *Service) Identify(ctx context.Context, source string, sums []string) (map[string]Version, error) {
	src, err := s.usable(source)
	if err != nil {
		return nil, err
	}
	known, ok := src.(Identifier)
	if !ok {
		return nil, fault.Conflict("esa tienda no reconoce archivos por su huella")
	}
	return known.Identify(ctx, sums)
}
