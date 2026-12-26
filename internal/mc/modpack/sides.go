package modpack

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

// download baja y lee una versión de un pack.
func (s *Service) download(ctx context.Context, root *os.Root, src content.Source, v content.Version, name string, forServer bool) (parsed, error) {
	f := install.File{URL: v.File.URL, Algorithm: v.File.Algorithm, Sum: v.File.Sum, Dest: name, Max: MaxPack}
	if err := content.FetchFrom(ctx, s.Fetcher, root, src.Hosts(), f); err != nil {
		return parsed{}, err
	}
	return s.read(ctx, root, name, forServer)
}

// preferServerPack cambia p, un pack normal ya leído, por el paquete para servidores de su autor. Si no
// se puede usar deja el normal y lo avisa. Del normal salen siempre el servidor que hace falta, que el
// otro no suele decir, y lo que su tienda sabe de cada mod.
func (s *Service) preferServerPack(ctx context.Context, root *os.Root, src content.Source, v content.Version, name string, p *parsed) error {
	tmp := name + ".server"
	better, err := s.serverPack(ctx, root, src, v, tmp)
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.RemoveAll(tmp) // si queda, se borra al volver a abrir Colmena
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.warnings = append(p.warnings, "El autor publica un paquete para servidores, pero no se pudo usar: "+fault.Text(err)+". Se usa el pack normal, sin los mods que son solo de cliente.")
		return nil
	}
	better.name, better.version = p.name, p.version
	better.software, better.mc, better.loader = p.software, p.mc, p.loader
	better.fromServerPack, better.hints = true, p.mods
	*p = better
	return nil
}

func (s *Service) serverPack(ctx context.Context, root *os.Root, src content.Source, v content.Version, name string) (parsed, error) {
	pack, err := src.Version(ctx, v.ProjectID, v.ServerPack)
	switch {
	case err != nil:
		return parsed{}, err
	case pack.ProjectID != v.ProjectID:
		return parsed{}, fault.Conflict("es de otro proyecto")
	case pack.Manual != "":
		return parsed{}, fault.Conflict("su autor no deja que lo descargue un programa (está en %s)", pack.Manual)
	}
	if err := files.Room(s.Dir, max(pack.File.Size, 0), files.MinFree); err != nil {
		return parsed{}, err
	}
	p, err := s.download(ctx, root, src, pack, name, true)
	if err == nil && p.jars == 0 && len(p.files) == 0 {
		err = fault.Conflict("no trae ningún mod")
	}
	return p, err
}

func fold(name string) string { return strings.ToLower(name) }

func manualPath(m content.ManualFile) string { return "mods/" + m.File }

// leaves indica si un archivo del pack se deja fuera por ser solo para el cliente.
func (p *parsed) leaves(name string) bool {
	return content.IsMod(name) && slices.ContainsFunc(p.mods, func(m content.PackMod) bool { return m.Group == content.ClientSide && strings.EqualFold(m.File, name) })
}

// byHand son los mods que faltan por descargar a mano, sin los que son solo de cliente.
func (p *parsed) byHand() []content.ManualFile {
	out := []content.ManualFile{}
	for _, m := range p.manual {
		if !p.leaves(manualPath(m)) {
			out = append(out, m)
		}
	}
	return out
}

// sort pone cada mod de un pack recién leído en su grupo. Saca aparte los que van dentro del zip para
// leerlos; de los que hay que descargar solo se sabe lo que dicen el pack y las tiendas, y se vuelve a
// mirar al instalar.
func (s *Service) sort(ctx context.Context, root *os.Root, name string, p *parsed) error {
	t := content.AnyMods()
	if p.software != "" {
		var err error
		if t, err = content.TargetFor(p.software, p.mc); err != nil {
			return err
		}
	}
	if err := files.Room(s.Dir, p.jars, files.MinFree); err != nil {
		return err
	}
	tmp := strings.TrimSuffix(name, suffix) + "-mods"
	defer func() { _ = root.RemoveAll(tmp) }() // si queda, se borra al volver a abrir Colmena
	var inside map[string]string
	if p.jars > 0 {
		var err error
		if inside, err = p.unpackMods(ctx, root, name, tmp); err != nil {
			return files.Explain(err)
		}
		p.bundled = slices.Sorted(maps.Keys(inside))
	}
	offline, _, err := p.separate(ctx, s.Content, root, t, inside)
	if err != nil {
		return err
	}
	if offline {
		p.warnings = append(p.warnings, "No se pudo preguntar a la tienda de qué lado es cada mod: puede quedar alguno de cliente sin separar. Vuelve a elegir el modpack más tarde o mira la revisión después de instalarlo.")
	}
	return nil
}

// unpackMods saca a tmp los mods que van dentro del zip. Devuelve dónde quedó el que vale de cada uno.
func (p *parsed) unpackMods(ctx context.Context, root *os.Root, name, tmp string) (map[string]string, error) {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	inside, level := map[string]string{}, map[string]int{}
	_, err = archive.Extract(ctx, root, tmp, archive.Zip, f, info.Size(), archive.Limits{Entries: maxEntries, Bytes: maxContents}, safepath.Clean, nil,
		func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
			target, folder, ok := p.place(name)
			if !ok || e.Dir || e.Special || !content.IsMod(target) || classify(target) != keep {
				return r, true, nil
			}
			if old, seen := level[target]; !seen || folder >= old { // la última carpeta va encima
				inside[target], level[target] = path.Join(tmp, name), folder
			}
			return r, false, nil
		})
	return inside, err
}

// separate pone los mods en su grupo. have dice dónde están los jar que ya se tienen. more indica que
// hay que descargar también los que parecían de cliente: a otro le falta algo que puede ser uno de ellos.
func (p *parsed) separate(ctx context.Context, shop *content.Service, root *os.Root, t content.Target, have map[string]string) (offline, more bool, err error) {
	var mods, others []content.PackMod
	at := map[string]int{}
	for _, m := range p.mods {
		if !content.IsMod(m.File) {
			others = append(others, m) // texturas y demás, que el propio pack dice que son del cliente
			continue
		}
		at[fold(m.File)] = len(mods)
		m.Now = ""
		mods = append(mods, m)
	}
	for _, file := range slices.Sorted(maps.Keys(have)) {
		i, ok := at[fold(file)]
		if !ok {
			i = len(mods)
			at[fold(file)] = i
			mods = append(mods, p.hint(file))
		}
		mods[i].Now = have[file]
	}
	out, err := shop.Sides(ctx, root, t, mods)
	if err != nil {
		return false, false, err
	}
	p.mods = append(out.Mods, others...)
	for i := range p.mods {
		if p.mods[i].Name = tidy(p.mods[i].Name); p.mods[i].Name == "" {
			p.mods[i].Name = tidy(path.Base(p.mods[i].File))
		}
	}
	slices.SortFunc(p.mods, func(a, b content.PackMod) int {
		return cmp.Or(cmp.Compare(fold(a.Name), fold(b.Name)), cmp.Compare(a.File, b.File))
	})
	return out.Offline, out.Gaps, nil
}

// hint empieza la ficha de un mod que va dentro de un zip. En un paquete para servidores se aprovecha lo
// que se sabe del mismo archivo en el pack normal.
func (p *parsed) hint(file string) content.PackMod {
	i := slices.IndexFunc(p.hints, func(m content.PackMod) bool { return fold(path.Base(m.File)) == fold(path.Base(file)) })
	if i < 0 {
		return content.PackMod{File: file}
	}
	m := p.hints[i]
	m.File = file
	return m
}

// separate vuelve a separar los mods ya descargados, ahora con todos sus jar delante.
func (p *Plan) separate(ctx context.Context, root *os.Root, tmp string, t content.Target, prog *task.Progress) (offline bool, err error) {
	for {
		prog.StepCoded("Separando los mods de cliente", "modpack.step.separate", nil, 0)
		have, err := p.jars(root, tmp)
		if err != nil {
			return false, files.Explain(err)
		}
		off, more, err := p.pack.separate(ctx, p.s.Content, root, t, have)
		if err != nil {
			return false, err
		}
		offline = off
		pending := func(f download) bool { return p.wants(f.path) && !p.got[f.path] }
		if !slices.ContainsFunc(p.pack.files, func(f download) bool { return pending(f) && (more || !p.pack.leaves(f.path)) }) {
			return offline, nil
		}
		if err := p.fetch(ctx, root, tmp, prog, pending); err != nil {
			return false, err
		}
	}
}

// jars dice dónde está el jar que valdría de cada mod.
func (p *Plan) jars(root *os.Root, tmp string) (map[string]string, error) {
	have, real := map[string]string{}, map[string]string{} // en Windows y macOS mods/A.jar y mods/a.jar son el mismo
	put := func(file, now string) {
		if old, ok := real[fold(file)]; ok {
			delete(have, old)
		}
		have[file], real[fold(file)] = now, file
	}
	for i, f := range p.pack.files {
		if p.got[f.path] && p.wants(f.path) && content.IsMod(f.path) {
			put(f.path, downloaded(tmp, i))
		}
	}
	for _, dir := range p.pack.folders {
		base := path.Join(tmp, "over", dir)
		found, err := jarsIn(root, path.Join(base, "mods"))
		if err != nil {
			return nil, err
		}
		for _, name := range found {
			put("mods/"+name, path.Join(base, "mods", name))
		}
	}
	return have, nil
}

// jarsIn son los nombres de los jar de una carpeta, que puede no estar.
func jarsIn(root *os.Root, dir string) ([]string, error) {
	items, err := archive.ReadDir(root, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, i := range items {
		if i.Mode().IsRegular() && content.IsMod("mods/"+i.Name()) {
			out = append(out, i.Name())
		}
	}
	return out, nil
}
