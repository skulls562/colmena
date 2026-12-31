package content

import (
	"context"
	"errors"
	"io"
	"slices"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
)

const (
	// maxIcons es de cuántos contenidos se recuerda la dirección del icono.
	maxIcons = 20_000
	// maxJarIcon es lo más que ocupa un icono dentro de un jar.
	maxJarIcon = 1 << 20
)

// Illustrated es una Source que publica iconos.
type Illustrated interface {
	// IconHosts son los únicos servidores de los que salen.
	IconHosts() []string
}

func (s *Service) keepIcon(source string, p Project) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.icons) >= maxIcons {
		clear(s.icons)
	}
	s.icons[source+"/"+p.ID] = p.Icon
}

func (s *Service) knownIcon(source, id string) (address string, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	address, known = s.icons[source+"/"+id]
	return address, known
}

// KnowsIcon indica si ya se sabe, sin preguntar a la tienda, si algo tiene icono y dónde está.
func (s *Service) KnowsIcon(source, id string) bool {
	_, known := s.knownIcon(source, id)
	return known
}

// HasIcon indica si algo de una tienda puede tener icono: es falso solo si se sabe que no.
func (s *Service) HasIcon(source, id string) bool {
	src, err := s.Source(source)
	if err != nil || !ValidID(id) {
		return false
	}
	_, draws := src.(Illustrated)
	address, known := s.knownIcon(source, id)
	return draws && (!known || address != "")
}

// Icon es la dirección del icono de un contenido, vacía si no tiene, y los servidores de los que puede salir. La dirección
// es la que da la tienda para ese id: quien pide no la elige.
func (s *Service) Icon(ctx context.Context, source, id string) (address string, hosts []string, err error) {
	src, err := s.usable(source)
	if err != nil {
		return "", nil, err
	}
	draws, ok := src.(Illustrated)
	if !ok || !ValidID(id) {
		return "", nil, nil
	}
	address, known := s.knownIcon(source, id)
	if !known {
		found, err := src.Projects(ctx, []string{id})
		if err != nil {
			return "", nil, err
		}
		if i := slices.IndexFunc(found, func(p Project) bool { return p.ID == id }); i >= 0 {
			address = found[i].Icon
		}
		s.keepIcon(source, Project{ID: id, Icon: address})
	}
	return address, draws.IconHosts(), nil
}

// WarmIcons pregunta de una vez por los iconos que todavía no se conocen, para no hacerlo luego de uno en uno. Es una
// comodidad: si una tienda no contesta no pasa nada.
func (s *Service) WarmIcons(ctx context.Context, list []Ref) {
	for _, src := range s.sources {
		source := src.Info().ID
		var ids []string
		for _, x := range list {
			if _, known := s.knownIcon(source, x.ID); x.Source == source && !known && ValidID(x.ID) && !slices.Contains(ids, x.ID) {
				ids = append(ids, x.ID)
			}
		}
		if _, draws := src.(Illustrated); !draws || len(ids) == 0 {
			continue
		}
		if _, err := s.usable(source); err != nil {
			continue
		}
		found, err := src.Projects(ctx, ids)
		for _, p := range found {
			s.keepIcon(source, p)
		}
		if err != nil {
			continue
		}
		for _, id := range ids { // los que ya no existen, tampoco se vuelven a preguntar
			if _, known := s.knownIcon(source, id); !known {
				s.keepIcon(source, Project{ID: id})
			}
		}
	}
}

func refsOf(items []Item) []Ref {
	var out []Ref
	for _, i := range items {
		out = append(out, Ref{i.Source, i.ID})
	}
	return out
}

// OwnIcon es la ruta del icono que trae el propio jar, vacía si no trae.
func (i Item) OwnIcon() string {
	for _, d := range i.jar.Descriptors {
		if d.Icon != "" {
			return d.Icon
		}
	}
	return ""
}

// JarIcon lee el icono que trae dentro un jar de la instancia. Es lo que diga el jar, sin comprobar que sea una imagen.
func (s *Service) JarIcon(ctx context.Context, dir, source, id string) ([]byte, error) {
	root, t, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return nil, err
	}
	i, err := find(items, source, id)
	if err != nil {
		return nil, err
	}
	none := fault.NotFound("«%s» no trae icono", i.Name)
	name := i.OwnIcon()
	if name == "" || i.Missing {
		return nil, none
	}
	f, info, err := archive.OpenRegular(root, i.File)
	if err != nil {
		return nil, files.Explain(err)
	}
	defer f.Close()
	var data []byte
	same := func(name string) (string, error) { return name, nil }
	visit := func(e archive.Entry, entry string, r io.Reader) (io.Reader, bool, error) { // no escribe nada, como en inspect
		if entry != name || e.Dir || e.Special {
			return r, true, nil
		}
		var err error
		data, err = io.ReadAll(io.LimitReader(r, maxJarIcon+1)) // el tamaño lo dice el propio zip: no vale fiarse
		return r, true, errors.Join(err, errFound)
	}
	_, err = archive.Extract(ctx, root, ".", archive.Zip, f, info.Size(), archive.Limits{Entries: maxJarEntries}, same, nil, visit)
	if !errors.Is(err, errFound) || len(data) == 0 || len(data) > maxJarIcon {
		return nil, none
	}
	return data, nil
}

// errFound corta la lectura de un jar cuando ya se tiene lo que se buscaba.
var errFound = errors.New("encontrado")
