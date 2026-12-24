package template

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Catalog es el conjunto de plantillas disponibles. Es de solo lectura tras cargarse.
type Catalog struct {
	byID map[string]*Template
	ids  []string
}

// LoadCatalog lee los *.yaml de cada carpeta, en orden. Las plantillas que fallan
// no detienen a las demás: el error reúne todos los problemas y el catálogo queda
// utilizable. Una carpeta posterior no puede suplantar un id ya cargado.
func LoadCatalog(sources ...fs.FS) (*Catalog, error) {
	c := &Catalog{byID: map[string]*Template{}}
	var errs []error
	for _, source := range sources {
		entries, err := fs.ReadDir(source, ".")
		if err != nil {
			errs = append(errs, fmt.Errorf("leer plantillas: %w", err))
			continue
		}
		for _, e := range entries {
			ext := strings.ToLower(path.Ext(e.Name()))
			if e.IsDir() || (ext != ".yaml" && ext != ".yml") {
				continue
			}
			if err := c.load(source, e.Name()); err != nil {
				errs = append(errs, err)
			}
		}
	}
	slices.Sort(c.ids)
	return c, errors.Join(errs...)
}

func (c *Catalog) load(source fs.FS, name string) error {
	info, err := fs.Stat(source, name)
	if err != nil {
		return fmt.Errorf("plantilla %s: %w", name, err)
	}
	if info.Size() > maxTemplateBytes {
		return fmt.Errorf("plantilla %s: supera %d KiB", name, maxTemplateBytes>>10)
	}
	data, err := fs.ReadFile(source, name)
	if err != nil {
		return fmt.Errorf("plantilla %s: %w", name, err)
	}
	t, err := Parse(name, data)
	if err != nil {
		return err
	}
	if _, exists := c.byID[t.ID]; exists {
		return fmt.Errorf("plantilla %s: el id %q ya existe y no se reemplaza", name, t.ID)
	}
	c.byID[t.ID] = t
	c.ids = append(c.ids, t.ID)
	return nil
}

// Get busca una plantilla por id.
func (c *Catalog) Get(id string) (*Template, bool) {
	t, ok := c.byID[id]
	return t, ok
}

// All devuelve las plantillas ordenadas por id.
func (c *Catalog) All() []*Template {
	out := make([]*Template, 0, len(c.ids))
	for _, id := range c.ids {
		out = append(out, c.byID[id])
	}
	return out
}
