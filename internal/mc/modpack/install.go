package modpack

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/task"
)

// Outcome es lo que quedó instalado.
type Outcome struct {
	Name, Version  string
	Installed      int
	SkippedScripts []string
	Manual         []content.ManualFile
	// LeftOut son los que no se instalaron por ser solo para el cliente.
	LeftOut []content.LeftOut
	// Unsure indica que alguna tienda no contestó y pudo colarse alguno de cliente.
	Unsure bool
}

// Summary lo cuenta en una frase.
func (o Outcome) Summary() string {
	text := fmt.Sprintf("%s %s: %d mods instalados.", o.Name, o.Version, o.Installed)
	if n := len(o.LeftOut); n > 0 {
		text += fmt.Sprintf(" Se dejaron fuera %d que son solo para el cliente; la lista está en la revisión.", n)
	}
	if o.Unsure {
		text += " No se pudo preguntar a la tienda de qué lado es cada mod: mira la revisión antes de encenderlo."
	}
	if n := len(o.SkippedScripts); n > 0 {
		text += fmt.Sprintf(" No se instalaron %d programas o guiones que traía.", n)
	}
	if n := len(o.Manual); n > 0 {
		text += fmt.Sprintf(" Faltan %d mods que hay que descargar a mano; mira la revisión.", n)
	}
	return text
}

// Install pone el pack en una instancia recién instalada con su servidor. Descarga y extrae todo
// aparte antes de colocar nada. Quien llama tiene la instancia reservada y apagada.
func (p *Plan) Install(ctx context.Context, place content.Place, prog *task.Progress) (Outcome, error) {
	root, err := os.OpenRoot(place.Dir)
	if err != nil {
		return Outcome{}, err
	}
	defer root.Close()
	now, err := server.ReadLock(root)
	if err != nil {
		return Outcome{}, fault.Conflict("%v", err)
	}
	if now.Software != p.Software || now.MCVersion != p.MCVersion || place.Online {
		return Outcome{}, fault.Conflict("el servidor cambió mientras se preparaba el modpack; vuelve a empezar")
	}
	t, err := content.TargetFor(now.Software, now.MCVersion)
	if err != nil {
		return Outcome{}, err
	}
	need := p.pack.extracted
	for _, f := range p.pack.files {
		need += f.size
	}
	if err := files.Room(place.Dir, need, files.MinFree); err != nil {
		return Outcome{}, err
	}
	tmp, clean, err := content.TempDir(root)
	if err != nil {
		return Outcome{}, err
	}
	defer clean()
	if err := p.fetch(ctx, root, tmp, prog, func(f download) bool { return p.wants(f.path) && !p.pack.leaves(f.path) }); err != nil {
		return Outcome{}, err
	}
	if err := p.extract(ctx, root, tmp, prog); err != nil {
		return Outcome{}, err
	}
	unsure, err := p.separate(ctx, root, tmp, t, prog)
	if err != nil {
		return Outcome{}, err
	}
	prog.StepCoded("Colocando los archivos", "modpack.step.place", nil, 0)
	// A partir de aquí no se corta: a medias no serviría de nada.
	ctx = context.WithoutCancel(ctx)
	if err := p.settle(ctx, root, tmp); err != nil {
		return Outcome{}, files.Explain(err)
	}
	if err := mergeSettings(root, now.MCVersion, path.Join(tmp, "settings")); err != nil {
		return Outcome{}, files.Explain(err)
	}
	prog.StepCoded("Reconociendo los mods", "modpack.step.adopt", nil, 0)
	pack := content.Pack{
		Source: p.pack.source, ID: p.pack.project, VersionID: p.pack.versionID, Name: p.pack.name, Version: p.pack.version,
		InstalledBy: tidy(place.User), InstalledAt: time.Now().UTC().Truncate(time.Second), Manual: p.pack.byHand(),
	}
	for _, m := range p.pack.mods {
		if m.Group == content.ClientSide {
			pack.LeftOut = append(pack.LeftOut, m.LeftOut())
		}
	}
	entries, err := p.s.Content.Adopt(ctx, root, t, place.User, pack)
	if err != nil {
		return Outcome{}, err
	}
	p.done = true
	out := Outcome{Name: p.pack.name, Version: p.pack.version, Installed: len(entries), Manual: pack.Manual, LeftOut: pack.LeftOut, Unsure: unsure}
	out.SkippedScripts = append(out.SkippedScripts, p.hidden...)
	for _, x := range p.pack.scripts {
		if !slices.Contains(p.keep, x.Path) {
			out.SkippedScripts = append(out.SkippedScripts, x.Path)
		}
	}
	return out, nil
}

// wants indica si una ruta se instala.
func (p *Plan) wants(name string) bool {
	if slices.Contains(p.hidden, name) {
		return false
	}
	if slices.ContainsFunc(p.pack.scripts, func(s Script) bool { return s.Path == name }) {
		return slices.Contains(p.keep, name)
	}
	return classify(name) == keep
}

// downloaded es dónde queda el archivo i del pack al descargarlo.
func downloaded(tmp string, i int) string { return path.Join(tmp, "files", strconv.Itoa(i)) }

// fetch descarga los archivos del pack que diga pick.
func (p *Plan) fetch(ctx context.Context, root *os.Root, tmp string, prog *task.Progress, pick func(download) bool) error {
	var list []int
	var total int64
	for i, f := range p.pack.files {
		if pick(f) {
			list, total = append(list, i), total+f.size
		}
	}
	prog.StepCoded(fmt.Sprintf("Descargando %d archivos (%s)", len(list), mb(total)), "modpack.step.download", map[string]string{"n": strconv.Itoa(len(list)), "size": mb(total)}, total)
	return content.Each(ctx, len(list), func(ctx context.Context, n int) error {
		f := p.pack.files[list[n]]
		err := content.FetchFrom(ctx, p.s.Fetcher, root, p.pack.hosts, install.File{
			URL: f.url, Algorithm: f.algorithm, Sum: f.sum, Dest: downloaded(tmp, list[n]), Max: cmp.Or(f.size, maxDownload),
		})
		if err != nil {
			return err
		}
		disguised, err := startsLikeScript(root, downloaded(tmp, list[n]))
		if err != nil {
			return files.Explain(err)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.got[f.path] = true
		if disguised {
			p.hidden = append(p.hidden, f.path)
		}
		prog.Add(f.size)
		return nil
	})
}

// startsLikeScript mira si un archivo empieza por «#!», como los guiones de Unix.
func startsLikeScript(root *os.Root, name string) (bool, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, 2)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return string(head[:n]) == "#!", nil
}

// extract saca a tmp/over los archivos propios del pack. Vuelve a comprobar cada ruta.
func (p *Plan) extract(ctx context.Context, root *os.Root, tmp string, prog *task.Progress) error {
	from, err := p.s.open()
	if err != nil {
		return err
	}
	defer from.Close()
	f, info, err := archive.OpenRegular(from, p.token+suffix)
	if err != nil {
		return files.Explain(err)
	}
	defer f.Close()
	prog.StepCoded("Extrayendo la configuración", "modpack.step.extract", nil, info.Size())
	over := path.Join(tmp, "over")
	_, err = archive.Extract(ctx, root, over, archive.Zip, f, info.Size(), archive.Limits{Entries: maxEntries, Bytes: maxContents}, safepath.Clean, prog.Add,
		func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
			target, folder, ok := p.pack.place(name)
			if !ok || e.Dir || e.Special {
				return r, true, nil
			}
			if classify(target) == settings {
				return r, true, saveSettings(root, path.Join(tmp, "settings"), folder, r)
			}
			return r, !p.wants(target), nil
		})
	return files.Explain(err)
}

// saveSettings guarda el server.properties de cada carpeta del pack, en orden.
func saveSettings(root *os.Root, dir string, folder int, r io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(r, maxSettings+1))
	if err != nil {
		return err
	}
	if len(data) > maxSettings {
		return nil // no es un archivo de ajustes de verdad
	}
	if err := root.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	return root.WriteFile(path.Join(dir, strconv.Itoa(folder)), data, filePerm)
}

const maxSettings = 256 << 10

// settle coloca lo descargado y, encima, las carpetas del pack en su orden, sin los mods de cliente.
func (p *Plan) settle(ctx context.Context, root *os.Root, tmp string) error {
	for i, f := range p.pack.files {
		if p.wants(f.path) && !p.pack.leaves(f.path) {
			if err := put(root, downloaded(tmp, i), f.path); err != nil {
				return err
			}
		}
	}
	for _, dir := range p.pack.folders {
		base := path.Join(tmp, "over", dir)
		err := archive.Walk(ctx, root, base, func(name string, info fs.FileInfo) error {
			if !info.Mode().IsRegular() {
				return nil
			}
			target := strings.TrimPrefix(name, base+"/")
			if p.pack.leaves(target) {
				return nil
			}
			return put(root, name, target)
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// put mueve un archivo a su sitio, reemplazando el que hubiera, sin permiso de ejecución.
func put(root *os.Root, from, to string) error {
	if err := root.MkdirAll(path.Dir(to), dirPerm); err != nil {
		return err
	}
	if info, err := root.Lstat(to); err == nil && !info.Mode().IsRegular() {
		return fault.Conflict("el modpack trae un archivo donde hay una carpeta: %s", to)
	}
	if err := root.Chmod(from, filePerm); err != nil {
		return err
	}
	return root.Rename(from, to)
}

// mergeSettings pasa al server.properties de la instancia los ajustes del juego que trae el pack.
func mergeSettings(root *os.Root, mc, dir string) error {
	changes := map[string]string{}
	items, err := archive.ReadDir(root, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, i := range items { // ordenados: el último manda
		data, err := root.ReadFile(path.Join(dir, i.Name()))
		if err != nil {
			return err
		}
		theirs := props.Parse(data)
		for _, key := range gameplay {
			if value, ok := theirs.Get(key); ok && value != "" {
				changes[key] = value
			}
		}
	}
	_, mine, err := server.Properties(root, mc)
	if err != nil || len(changes) == 0 {
		return err
	}
	// Uno a uno: que esta versión no admita un ajuste no impide los demás.
	for _, key := range gameplay {
		value, ok := changes[key]
		if !ok {
			continue
		}
		if next, _, err := props.Change(mc, mine, map[string]string{key: value}); err == nil {
			mine = next
		}
	}
	return server.ReplaceFile(root, props.FileName, mine.Bytes())
}
