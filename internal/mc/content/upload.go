package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/task"
)

const (
	maxUploads = 50
	// maxUploadTotal es lo que puede ocupar un envío una vez descomprimido.
	maxUploadTotal  = 1 << 30
	identifyTimeout = 8 * time.Second
)

// Upload es un envío de jar en marcha. Hay que cerrarlo.
type Upload struct {
	s     *Service
	root  *os.Root
	t     Target
	dir   string
	tmp   string
	clean func()
	list  []uploaded
	total int64 // bytes escritos entre todos
}

type uploaded struct {
	tmp, name string
	jar       Jar
}

// Upload empieza un envío de jar propios o descargados a mano. Recibirlos no toca nada de la
// instancia, así que no hace falta reservarla hasta Commit.
func (s *Service) Upload(dir string) (*Upload, error) {
	root, t, err := open(dir)
	if err != nil {
		return nil, err
	}
	tmp, clean, err := TempDir(root)
	if err != nil {
		root.Close()
		return nil, err
	}
	return &Upload{s: s, root: root, t: t, dir: dir, tmp: tmp, clean: clean}, nil
}

// Close borra lo que no se instaló.
func (u *Upload) Close() {
	u.clean()
	u.root.Close()
}

// Add recibe un .jar, o un .zip con varios dentro. Los errores de r llegan tal cual.
func (u *Upload) Add(ctx context.Context, name string, r io.Reader) error {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	lower := strings.ToLower(name)
	if !isJar(name) && !strings.HasSuffix(lower, ".zip") {
		return fault.Invalid("file", "sube un archivo .jar, o un .zip con varios dentro")
	}
	tmp, err := u.receive(name, r)
	if err != nil {
		return err
	}
	j, err := Inspect(ctx, u.root, tmp, u.t.MCVersion)
	if err != nil {
		return files.Explain(err)
	}
	if isJar(name) {
		return u.keep(tmp, name, j)
	}
	if len(j.Archives) == 0 {
		return fault.Invalid("file", "ese .zip no tiene ningún .jar en su primer nivel; si es un modpack, crea un servidor a partir de él")
	}
	return u.unpack(ctx, tmp, j.Archives)
}

func (u *Upload) keep(tmp, name string, j Jar) error {
	if len(u.list) >= maxUploads {
		return fault.TooLarge("máximo %d archivos por envío", maxUploads)
	}
	if !validFile(u.t.Dir+"/"+name, u.t.Dir) {
		return fault.Invalid("file", "el nombre del archivo tiene caracteres no permitidos")
	}
	u.list = append(u.list, uploaded{tmp, name, j})
	return nil
}

// receive guarda un archivo sin pasarse de lo que admite un envío ni llenar el disco.
func (u *Upload) receive(name string, r io.Reader) (string, error) {
	free, err := disk.Free(u.dir)
	if err != nil {
		return "", err
	}
	limit := max(0, min(maxJar, maxUploadTotal-u.total))
	if err := files.Room(u.dir, 1, files.MinFree); err != nil {
		return "", err
	}
	tmp := path.Join(u.tmp, task.NewID())
	out, err := u.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return "", files.Explain(err)
	}
	n, err := io.Copy(out, io.LimitReader(r, min(limit, free-files.MinFree)+1))
	u.total += n
	if err = errors.Join(err, out.Close()); err != nil {
		return "", err
	}
	if n > limit {
		return "", fault.TooLarge("«%s» no cabe: cada archivo puede ocupar %d MB y todo el envío, %d", tidy(name), maxJar>>20, maxUploadTotal>>20)
	}
	if n > free-files.MinFree {
		return "", fault.NoSpace("no queda espacio en el disco")
	}
	return tmp, nil
}

// unpack saca los jar de un zip.
func (u *Upload) unpack(ctx context.Context, name string, jars []string) error {
	f, info, err := archive.OpenRegular(u.root, name)
	if err != nil {
		return files.Explain(err)
	}
	defer f.Close()
	var found []string
	same := func(name string) (string, error) { return name, nil }
	_, err = archive.Extract(ctx, u.root, ".", archive.Zip, f, info.Size(), archive.Limits{}, same, nil, func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
		if e.Dir || e.Special || !slices.Contains(jars, name) {
			return r, true, nil
		}
		tmp, err := u.receive(name, r)
		if err != nil {
			return r, true, err
		}
		found = append(found, tmp)
		return r, true, u.keep(tmp, name, Jar{})
	})
	if err != nil {
		return files.Explain(err)
	}
	for i := range u.list {
		if slices.Contains(found, u.list[i].tmp) {
			if u.list[i].jar, err = Inspect(ctx, u.root, u.list[i].tmp, u.t.MCVersion); err != nil {
				return files.Explain(err)
			}
		}
	}
	return nil
}

// UploadOptions decide qué hacer con lo dudoso.
type UploadOptions struct {
	// Force instala aunque sea solo para el cliente o para otro cargador.
	Force bool
	// Replace cambia el que ya hubiera con el mismo nombre de plugin o mod.
	Replace bool
}

// Commit instala lo recibido. place es la instancia de Upload, ya reservada.
func (u *Upload) Commit(ctx context.Context, place Place, o UploadOptions) (Result, error) {
	if len(u.list) == 0 {
		return Result{}, fault.Invalid("file", "no llegó ningún archivo")
	}
	items, err := u.s.scan(ctx, u.root, u.t)
	if err != nil {
		return Result{}, err
	}
	c := change{Action: ActionInstall, User: place.User, At: u.s.now().UTC().Truncate(time.Millisecond), Before: entriesOf(items, true)}
	named := make([]Named, 0, len(u.list))
	for _, x := range u.list {
		named = append(named, Named{x.tmp, u.t.Dir + "/" + x.name, x.jar})
	}
	fresh, err := u.s.describe(ctx, u.root, u.t, named)
	if err != nil {
		return Result{}, err
	}
	var out Result
	var add []staged
	for i, e := range fresh {
		warning, err := check(e, u.list[i].jar, u.t, o.Force)
		if err != nil {
			return Result{}, err
		}
		if warning != "" {
			out.Warnings = append(out.Warnings, warning)
		}
		if old, ok := previous(e, items); ok {
			if !o.Replace {
				return Result{}, &fault.Error{Kind: fault.KindConflict, Field: "replace", Message: fmt.Sprintf("«%s» ya está instalado (%s); confirma que quieres cambiarlo", e.Name, old.File)}
			}
			c.Action = ActionUpdate
			c.Moved = append(c.Moved, moved{File: old.File})
			items = slices.DeleteFunc(items, func(i Item) bool { return i.File == old.File })
		}
		e.InstalledBy, e.InstalledAt = tidy(place.User), c.At
		fresh[i] = e
		c.Names = append(c.Names, e.Name)
		add = append(add, staged{u.list[i].tmp, e.File})
	}
	if err := unique(add); err != nil {
		return Result{}, err
	}
	if len(c.Moved) > 0 && place.Online {
		return Result{}, errOnline
	}
	if err := apply(u.root, c, append(entriesOf(items, true), fresh...), add); err != nil {
		return Result{}, err
	}
	for _, e := range fresh {
		out.Installed = append(out.Installed, Item{Entry: e, Managed: true})
	}
	out.RestartRequired = place.Online
	return out, nil
}

// previous busca lo que e vendría a sustituir.
func previous(e Entry, items []Item) (Item, bool) {
	if x, ok := twin(e, items); ok {
		return x, true
	}
	i := slices.IndexFunc(items, func(o Item) bool {
		return fold(turned(o.File, true)) == fold(e.File) || o.Managed && o.Source == e.Source && o.ID == e.ID
	})
	if i < 0 {
		return Item{}, false
	}
	return items[i], true
}

// Named es un jar que describir: dónde está ahora y dónde irá.
type Named struct {
	Now, File string
	Jar       Jar
}

// describe anota unos jar que no vienen de una tienda. Pregunta a las que reconocen archivos por
// su huella: así lo descargado a mano también se podrá actualizar. Si no contestan, no importa.
func (s *Service) describe(ctx context.Context, root *os.Root, t Target, list []Named) ([]Entry, error) {
	entries, hashes := make([]Entry, len(list)), make([]string, len(list))
	for i, x := range list {
		sum, err := hashFile(root, x.Now)
		if err != nil {
			return nil, files.Explain(err)
		}
		hashes[i] = sum.sha512
		entries[i] = localEntry(x.File, x.Jar, t)
		entries[i].Size, entries[i].SHA512, entries[i].SHA1 = sum.size, sum.sha512, sum.sha1
	}
	ctx, cancel := context.WithTimeout(ctx, identifyTimeout)
	defer cancel()
	s.identify(ctx, t, entries, hashes, func(i int) Jar { return list[i].Jar })
	return entries, nil
}

// identify completa las anotaciones de los archivos que alguna tienda reconoce por su huella. Las
// huellas son todas del mismo tipo; una vacía se salta. Devuelve false si alguna tienda no contestó.
func (s *Service) identify(ctx context.Context, t Target, entries []Entry, hashes []string, jar func(int) Jar) bool {
	answered := true
	asked := slices.DeleteFunc(slices.Clone(hashes), func(h string) bool { return h == "" })
	for _, src := range s.sources {
		known, ok := src.(Identifier)
		if !ok {
			continue
		}
		found, err := known.Identify(ctx, asked)
		if err != nil || len(found) == 0 {
			answered = answered && err == nil
			continue
		}
		projects, err := s.projects(ctx, src, found)
		if err != nil {
			answered = false
			continue
		}
		for i, old := range entries {
			v, ok := found[hashes[i]]
			x, named := projects[v.ProjectID]
			if !ok || !named || old.Source != Local {
				continue
			}
			if v.Side.Server != "" {
				x.Side = v.Side
			}
			v.Dependencies = name(v.Dependencies, projects)
			e := entryFor(src.Info().ID, t, x, v, sums{old.SHA512, old.SHA1, old.Size}).declare(jar(i), t)
			e.File, e.Requested = old.File, true
			entries[i] = e
		}
	}
	return answered
}

// projects busca las fichas de unas versiones y de lo que necesitan.
func (s *Service) projects(ctx context.Context, src Source, found map[string]Version) (map[string]Project, error) {
	var ids []string
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, v := range found {
		add(v.ProjectID)
		for _, d := range v.Dependencies {
			add(d.ID)
		}
	}
	slices.Sort(ids) // así la consulta es siempre la misma y vale la guardada
	list, err := src.Projects(ctx, ids)
	out := map[string]Project{}
	for _, x := range list {
		out[x.ID] = x
	}
	return out, err
}

// Adopt anota lo que ha dejado un modpack en la carpeta de contenido, junto con el propio pack.
func (s *Service) Adopt(ctx context.Context, root *os.Root, t Target, user string, pack Pack) ([]Entry, error) {
	found, err := jarFiles(root, t.Dir)
	if err != nil {
		return nil, files.Explain(err)
	}
	var list []Named
	for _, info := range found {
		name := t.Dir + "/" + info.Name()
		if !validFile(name, t.Dir) {
			continue
		}
		c, err := s.inspect(ctx, root, name, t, false)
		if err != nil {
			return nil, files.Explain(err)
		}
		list = append(list, Named{name, name, c.jar})
	}
	entries, err := s.describe(ctx, root, t, list)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if entries[i].Source == Local {
			entries[i].Source = Bundled
		}
		entries[i].InstalledBy, entries[i].InstalledAt = tidy(user), pack.InstalledAt
	}
	return entries, writeAll(root, entries, pack)
}
