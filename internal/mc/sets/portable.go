package sets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
)

// El archivo con el que un conjunto pasa de una persona o un equipo a otro. No lleva jar, rutas, cuentas ni nada del equipo.
const (
	fileFormat  = "colmena-profile"
	fileVersion = 1
	// MaxFile es lo más que se lee de uno.
	MaxFile = 256 << 10
	// modrinth es la tienda de la que hablan los .mrpack.
	modrinth = "modrinth"
)

// File es ese archivo.
type File struct {
	Format    string     `json:"format"`
	Version   int        `json:"version"`
	Name      string     `json:"name"`
	Software  string     `json:"software"`
	MCVersion string     `json:"mc_version"`
	Items     []fileItem `json:"items"`
}

type fileItem struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	VersionID string `json:"version_id,omitempty"`
	Enabled   *bool  `json:"enabled"`
}

// Export escribe un conjunto como archivo.
func Export(x Set) File {
	f := File{fileFormat, fileVersion, x.Name, x.Software, x.MCVersion, []fileItem{}}
	for _, i := range x.Items {
		f.Items = append(f.Items, fileItem{i.Source, i.ID, i.VersionID, &i.Enabled})
	}
	return f
}

// Parse lee un archivo ajeno. Da un conjunto sin guardar, con los elementos tal como vienen y sin repetidos.
func Parse(data []byte) (Set, error) {
	if len(data) > MaxFile {
		return Set{}, fault.TooLarge("el archivo del perfil es demasiado grande")
	}
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil || !errors.Is(dec.Decode(new(json.RawMessage)), io.EOF) || f.Format != fileFormat {
		return Set{}, fault.Invalid("file", "ese archivo no es un perfil de Colmena")
	}
	if f.Version != fileVersion {
		return Set{}, fault.Invalid("file", "ese perfil es de una versión de Colmena que esta no entiende")
	}
	x := Set{Name: f.Name, Software: f.Software, MCVersion: f.MCVersion, Items: []content.SetItem{}}
	for _, i := range f.Items {
		if !content.ValidID(i.Source) || !content.ValidID(i.ID) || i.VersionID != "" && !content.ValidID(i.VersionID) {
			return Set{}, fault.Invalid("file", "el perfil trae un identificador que no es válido")
		}
		x.Items = append(x.Items, content.SetItem{Source: i.Source, ID: i.ID, VersionID: i.VersionID, Enabled: i.Enabled == nil || *i.Enabled})
	}
	if err := x.check(); err != nil {
		return Set{}, err
	}
	x.Items = unique(x.Items)
	return x, nil
}

func unique(list []content.SetItem) []content.SetItem {
	out := []content.SetItem{}
	for _, i := range list {
		if !slices.ContainsFunc(out, func(o content.SetItem) bool { return o.Source == i.Source && o.ID == i.ID }) {
			out = append(out, i)
		}
	}
	return out
}

// Preview es lo que se crearía al importar. Left es lo que no entra, y por qué.
type Preview struct {
	Set  Set
	Left []content.Left
}

// Preview pregunta a las tiendas por un conjunto leído, sin guardar nada.
func (s *Service) Preview(ctx context.Context, x Set) (Preview, error) {
	if err := x.check(); err != nil {
		return Preview{}, err
	}
	t, err := content.TargetFor(x.Software, x.MCVersion)
	if err != nil {
		return Preview{}, err
	}
	items, left, err := s.content.Screen(ctx, t, x.Items)
	if err != nil {
		return Preview{}, err
	}
	x.Items = unique(items)
	return Preview{x, left}, nil
}

// FromPack es la vista previa de un modpack de Modrinth como conjunto: cada mod se reconoce por su huella en la tienda.
// Lo que diga el paquete de dónde bajarlo no se usa.
func (s *Service) FromPack(ctx context.Context, name, software, mc string, mods []content.PackMod) (Preview, error) {
	if len(mods) > MaxItems {
		return Preview{}, fault.TooLarge("un conjunto admite hasta %d elementos", MaxItems)
	}
	var sums []string
	left := []content.Left{}
	for _, m := range mods {
		if m.Group == content.ClientSide {
			left = append(left, content.Left{Name: visible(path.Base(m.File)), Why: content.LeftClient})
		} else {
			sums = append(sums, m.Sum)
		}
	}
	found := map[string]content.Version{}
	if len(sums) > 0 {
		var err error
		if found, err = s.content.Identify(ctx, modrinth, sums); err != nil {
			return Preview{}, err
		}
	}
	x := Set{Name: packName(name), Software: software, MCVersion: mc}
	for _, m := range mods {
		if m.Group == content.ClientSide {
			continue
		}
		if v, ok := found[m.Sum]; ok {
			x.Items = append(x.Items, content.SetItem{Source: modrinth, ID: v.ProjectID, VersionID: v.ID, Enabled: true})
		} else {
			left = append(left, content.Left{Name: visible(path.Base(m.File)), Why: content.LeftUnknown})
		}
	}
	x.Items = unique(x.Items)
	out, err := s.Preview(ctx, x)
	out.Left = append(left, out.Left...)
	return out, err
}

// packName deja un nombre ajeno como para un conjunto: sin caracteres ocultos y sin pasarse de largo.
func packName(s string) string {
	s = visible(s)
	if r := []rune(s); len(r) > maxName {
		s = strings.TrimSpace(string(r[:maxName]))
	}
	if s == "" {
		return "Modpack"
	}
	return s
}

// visible quita de un texto ajeno lo que no se ve o lo haría leer al revés.
func visible(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || hidden(r) {
			return -1
		}
		return r
	}, s))
}
