package content

import (
	"context"
	"regexp"
	"slices"

	"github.com/skulls562/colmena/internal/mc/versions"
)

// Muchos mods de Fabric piden trozos de Fabric API en su propio jar y no lo dicen en su tienda (spark, por
// ejemplo): instalados solos, el servidor ni arranca. Aquí se reconocen esos trozos y se trae Fabric API.
const (
	fabricAPIStore = "modrinth"
	fabricAPIID    = "P7dR8mSH"
	fabricAPIName  = "Fabric API"
)

var (
	fabricModule = regexp.MustCompile(`^fabric(?:-api(?:-base)?|-[a-z0-9-]+-v\d+)?$`)
	// foreignModules parecen de Fabric API por el nombre, pero son otros mods.
	foreignModules = []string{"fabric-permissions-api-v0"}
)

// fabricAPIPart indica si un mod es Fabric API o uno de sus trozos.
func fabricAPIPart(t Target, id string) bool {
	return (t.Software == versions.Fabric || t.Software == versions.Quilt) && fabricModule.MatchString(id) && !slices.Contains(foreignModules, id)
}

// wantsFabricAPI busca un mod que necesite Fabric API y no la tenga entre have.
func wantsFabricAPI(t Target, have []Item) (Item, bool) {
	a := newAuditor(t, have)
	for _, i := range have {
		own, _ := i.jar.For(t)
		for _, id := range own.Depends {
			if fabricAPIPart(t, id) && !i.Missing && !i.Disabled() && !a.has("", "", id) && !named(i.jar.Bundled, id) {
				return i, true
			}
		}
	}
	return Item{}, false
}

// fabricAPI planea instalar Fabric API si algo de have la necesita y nadie la trae; nil si no hace falta o no
// se puede: entonces la revisión lo sigue avisando.
func (s *Service) fabricAPI(ctx context.Context, t Target, have []Item) (*sourcePlan, error) {
	by, ok := wantsFabricAPI(t, have)
	if !ok {
		return nil, nil
	}
	src, err := s.usable(fabricAPIStore)
	if err != nil {
		return nil, nil
	}
	pl := &planner{src: src, t: t}
	pl.have, pl.idle = split(have)
	todo, err := pl.resolve(ctx, []want{{id: fabricAPIID, needed: by.Name}})
	if err != nil || len(todo.picks) == 0 && len(todo.wake) == 0 {
		return nil, ctx.Err()
	}
	if len(todo.picks) == 0 {
		return &sourcePlan{src, todo}, nil
	}
	todo.warn("«" + by.Name + "» necesita " + fabricAPIName + " aunque su tienda no lo diga: se instala también")
	return &sourcePlan{src, todo}, nil
}
