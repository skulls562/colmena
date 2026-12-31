package content

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// maxJar es el tamaño máximo de un plugin o mod.
	maxJar        = 512 << 20
	parallel      = 4
	updateTimeout = 12 * time.Second
	// maxHeld es lo que se guarda en memoria de los jar ya leídos.
	maxHeld = 64 << 20
)

// Fetcher descarga un archivo comprobando su huella. Es install.Installer.
type Fetcher interface {
	Fetch(ctx context.Context, root *os.Root, f install.File) error
}

// Service gestiona el contenido de las instancias.
type Service struct {
	sources []Source
	fetcher Fetcher
	now     func() time.Time

	mu    sync.Mutex
	cache map[string]cached // carpeta, nombre, tamaño y fecha → lo que dice el jar
	held  int               // letras que ocupa cache, más o menos
	icons map[string]string // tienda y contenido → dirección de su icono, vacía si no tiene
}

type cached struct {
	jar  Jar
	sums sums // vacías hasta que hacen falta
}

// weight es lo que ocupa una ficha en memoria, más o menos. Las escribe cualquiera: se cuenta.
func (j Jar) weight() int {
	n := 500
	count := func(list ...string) {
		for _, x := range list {
			n += len(x) + 16
		}
	}
	for _, d := range j.Descriptors {
		count(d.ID, d.Name, d.Version, d.API, d.Icon)
		count(d.Depends...)
		count(d.ClientDepends...)
		count(d.Provides...)
	}
	count(j.Bundled...)
	count(j.Archives...)
	return n
}

// New crea un Service con esas tiendas, en el orden en que se enseñan.
func New(fetcher Fetcher, sources ...Source) *Service {
	return &Service{sources: sources, fetcher: fetcher, now: time.Now, cache: map[string]cached{}, icons: map[string]string{}}
}

// Place es la instancia sobre la que se trabaja y quién lo pide. Quien llama tiene que impedir
// que otro la cambie o la encienda mientras tanto.
type Place struct {
	Dir    string
	Online bool
	User   string
}

// Item es un contenido de la instancia.
type Item struct {
	Entry
	// Managed indica que está anotado; si no, alguien copió el jar a mano.
	Managed bool
	// Missing indica que está anotado, pero su jar ya no está.
	Missing bool
	// Update es la versión a la que se puede actualizar, si se sabe de alguna.
	Update *Version

	jar Jar
}

// Result es lo que hizo una instalación o una actualización.
type Result struct {
	Installed []Item
	// Switched es lo que ya estaba y se activó o se desactivó.
	Switched []Item
	// Removed es lo que se quitó al poner un conjunto.
	Removed  []Item
	Warnings []string
	// Optional son dependencias opcionales que no están instaladas.
	Optional []Dependency
	// RestartRequired indica que no hará efecto hasta reiniciar.
	RestartRequired bool
}

// Sources describe las tiendas.
func (s *Service) Sources() []Info {
	out := []Info{}
	for _, x := range s.sources {
		out = append(out, x.Info())
	}
	return out
}

// Source busca una tienda.
func (s *Service) Source(id string) (Source, error) {
	i := slices.IndexFunc(s.sources, func(x Source) bool { return x.Info().ID == id })
	if i < 0 {
		return nil, fault.Invalid("source", "esa tienda no existe")
	}
	return s.sources[i], nil
}

// open abre la carpeta y mira qué servidor tiene.
func open(dir string) (*os.Root, Target, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, Target{}, err
	}
	now, err := server.ReadLock(root)
	var t Target
	if err != nil {
		err = fault.Conflict("%v", err)
	} else {
		t, err = TargetFor(now.Software, now.MCVersion)
	}
	if err != nil {
		root.Close()
		return nil, Target{}, err
	}
	return root, t, nil
}

// TargetOf dice qué servidor hay en una carpeta.
func TargetOf(dir string) (Target, error) {
	root, t, err := open(dir)
	if err != nil {
		return Target{}, err
	}
	return t, root.Close()
}

// inspect lee un jar de la carpeta de contenido, con memoria. hashes pide además sus huellas.
func (s *Service) inspect(ctx context.Context, root *os.Root, name string, t Target, hashes bool) (cached, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return cached{}, err
	}
	key := fmt.Sprint(root.Name(), "\x00", name, "\x00", info.Size(), "\x00", info.ModTime().UnixNano(), "\x00", t.MCVersion)
	s.mu.Lock()
	c, ok := s.cache[key]
	s.mu.Unlock()
	if ok && (!hashes || c.sums.sha512 != "") {
		return c, nil
	}
	if !ok {
		c.jar, err = Inspect(ctx, root, name, t.MCVersion)
		if _, damaged := fault.As(err); err != nil && !damaged {
			return cached{}, err // uno dañado simplemente no trae ficha
		}
	}
	if hashes {
		if c.sums, err = hashFile(root, name); err != nil {
			return cached{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held >= maxHeld {
		clear(s.cache)
		s.held = 0
	}
	if _, again := s.cache[key]; !again {
		s.held += c.jar.weight()
	}
	s.cache[key] = c
	return c, nil
}

// scan junta lo anotado con lo que hay de verdad en la carpeta.
func (s *Service) scan(ctx context.Context, root *os.Root, t Target) ([]Item, error) {
	entries, err := readEntries(root, t)
	if err != nil {
		return nil, fault.Conflict("%v", err)
	}
	found, err := jarFiles(root, t.Dir)
	if err != nil {
		return nil, files.Explain(err)
	}
	items := []Item{}
	onDisk := func(name string) bool {
		return slices.ContainsFunc(found, func(i os.FileInfo) bool { return fold(t.Dir+"/"+i.Name()) == fold(name) })
	}
	noted := func(name string) bool {
		return slices.ContainsFunc(entries, func(e Entry) bool { return fold(e.File) == fold(name) })
	}
	for i, e := range entries {
		there := onDisk(e.File)
		// Alguien lo activó o desactivó a mano, cambiándole el nombre.
		if other := e.turn(e.Disabled()); !there && onDisk(other.File) && !noted(other.File) {
			e, entries[i], there = other, other, true
		}
		item := Item{Entry: e, Managed: true, Missing: !there}
		if there {
			c, err := s.inspect(ctx, root, e.File, t, false)
			if err != nil {
				return nil, files.Explain(err)
			}
			item.jar = c.jar
		}
		items = append(items, item)
	}
	for _, info := range found[:min(len(found), maxEntries)] {
		name := t.Dir + "/" + info.Name()
		if noted(name) {
			continue
		}
		c, err := s.inspect(ctx, root, name, t, false)
		if err != nil {
			return nil, files.Explain(err)
		}
		e := localEntry(name, c.jar, t)
		if slices.ContainsFunc(items, func(i Item) bool { return i.Source == e.Source && i.ID == e.ID }) {
			e.ID = exactID(name) // está dos veces, activado y desactivado
		}
		e.Size, e.InstalledAt = info.Size(), info.ModTime().UTC().Truncate(time.Second)
		items = append(items, Item{Entry: e, jar: c.jar})
	}
	return items, nil
}

// localEntry describe un jar solo con lo que dice él mismo.
func localEntry(file string, j Jar, t Target) Entry {
	e := Entry{
		Source: Local, ID: localID(file), Name: tidy(path.Base(turned(file, true))), Kind: t.Kind, File: file,
		Loaders: j.Loaders(), MCVersions: []string{}, Dependencies: []Dependency{}, Requested: true,
	}
	d, ok := j.For(t)
	if !ok && len(j.Descriptors) > 0 {
		d = j.Descriptors[0]
	}
	if d.ID != "" {
		e.Name, e.Version = d.Name, d.Version
	}
	return e.declare(j, t)
}

// declare anota lo que el jar dice de sí mismo.
func (e Entry) declare(j Jar, t Target) Entry {
	if d, ok := j.For(t); ok {
		e.Declares = append([]string{d.ID}, d.Provides[:min(len(d.Provides), maxVersion)]...)
		if d.ClientOnly {
			e.Side.Server = SupportUnsupported
		}
		if d.ServerOnly {
			e.Side.Client = SupportUnsupported
		}
	}
	return e
}

// split separa lo que el servidor carga de lo desactivado.
func split(items []Item) (on, off []Entry) {
	on, off = []Entry{}, []Entry{}
	for _, i := range items {
		if i.Disabled() && !i.Missing {
			off = append(off, i.Entry)
		} else {
			on = append(on, i.Entry)
		}
	}
	return on, off
}

func entriesOf(items []Item, managed bool) []Entry {
	out := []Entry{}
	for _, i := range items {
		if i.Managed || !managed {
			out = append(out, i.Entry)
		}
	}
	return out
}

// List devuelve lo que hay en la instancia. Con updates busca además versiones nuevas; si las
// tiendas no contestan, la lista sale igual y offline es true.
func (s *Service) List(ctx context.Context, dir string, updates bool) (items []Item, undo *Undo, offline bool, err error) {
	root, t, err := open(dir)
	if err != nil {
		return nil, nil, false, err
	}
	defer root.Close()
	if items, err = s.scan(ctx, root, t); err != nil {
		return nil, nil, false, err
	}
	if updates {
		ctx, cancel := context.WithTimeout(ctx, updateTimeout)
		defer cancel()
		refs := refsOf(items) // antes de empezar: updates escribe en items
		var wg sync.WaitGroup
		wg.Go(func() { _ = safely(func() error { s.WarmIcons(ctx, refs); return nil }) }) // sin iconos no pasa nada
		offline = s.updates(ctx, items, t) != nil
		wg.Wait()
	}
	return items, undoOf(root, t), offline, nil
}

// updates apunta en cada elemento su versión nueva, si la hay. Que falle una tienda no quita lo
// que se supo de las demás.
func (s *Service) updates(ctx context.Context, items []Item, t Target) error {
	var errs []error
	for _, src := range s.sources {
		info := src.Info()
		mine := []int{}
		for i, x := range items {
			if x.Managed && x.Source == info.ID {
				mine = append(mine, i)
			}
		}
		if len(mine) == 0 || info.NeedsKey && !info.KeySet {
			continue
		}
		var err error
		if bulk, ok := src.(Updater); ok {
			err = updatesAtOnce(ctx, bulk, items, mine, t)
		} else {
			err = updatesEach(ctx, src, items, mine, t)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// newer indica si v mejora lo instalado. Si lo instalado ya no sirve para el servidor, porque se
// cambió su versión, vale cualquiera que sí.
func (e Entry) newer(v Version, t Target) bool {
	if v.ID == "" || v.ID == e.VersionID || v.Manual != "" || !t.Fits(v) {
		return false
	}
	return v.Published.After(e.Published) || !t.Accepts(e.Loaders) || !t.Matches(e.MCVersions)
}

// channels son los canales que se admiten al actualizar algo: nunca uno menos probado.
func (e Entry) channels() []Channel {
	all := []Channel{Release, Beta, Alpha}
	return all[:e.Channel.Rank()+1]
}

func updatesAtOnce(ctx context.Context, src Updater, items []Item, mine []int, t Target) error {
	var errs []error
	for _, worst := range []Channel{Release, Beta, Alpha} {
		var hashes []string
		for _, i := range mine {
			if items[i].Channel.Rank() == worst.Rank() {
				hashes = append(hashes, items[i].SHA512)
			}
		}
		if len(hashes) == 0 {
			continue
		}
		found, err := src.Latest(ctx, hashes, t, Entry{Channel: worst}.channels())
		errs = append(errs, err)
		for _, i := range mine {
			if v, ok := found[items[i].SHA512]; ok && items[i].Channel.Rank() == worst.Rank() && v.ProjectID == items[i].ID && items[i].newer(v, t) {
				items[i].Update = &v
			}
		}
	}
	return errors.Join(errs...)
}

func updatesEach(ctx context.Context, src Source, items []Item, mine []int, t Target) error {
	return each(ctx, len(mine), func(ctx context.Context, n int) error {
		item := &items[mine[n]]
		list, err := src.Versions(ctx, item.ID, t)
		if err != nil {
			return err
		}
		list = slices.DeleteFunc(slices.Clone(list), func(v Version) bool { return !t.Fits(v) })
		if v, ok := Pick(list, t, item.Channel); ok && item.newer(v, t) {
			item.Update = &v
		}
		return nil
	})
}

// each reparte n trabajos entre unas pocas goroutines y para al primer fallo.
func each(ctx context.Context, n int, do func(context.Context, int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(parallel, n) {
		wg.Go(func() {
			for i := range next {
				if ctx.Err() != nil {
					continue
				}
				if err := safely(func() error { return do(ctx, i) }); err != nil {
					cancel(err)
				}
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
	return context.Cause(ctx)
}

// safely convierte un pánico en un error: en una goroutine suelta tiraría Colmena con sus juegos.
func safely(do func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("fallo interno: %v\n%s", v, debug.Stack())
		}
	}()
	return do()
}

// Each es each para quien instala modpacks.
func Each(ctx context.Context, n int, do func(context.Context, int) error) error {
	return each(ctx, n, do)
}

// FetchFrom descarga f solo si es HTTPS y de uno de esos servidores. Las redirecciones las vigila
// el cliente de descargas (netguard) y el contenido, su huella.
func FetchFrom(ctx context.Context, fetcher Fetcher, root *os.Root, hosts []string, f install.File) error {
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(hosts, u.Host) {
		return fault.Conflict("la descarga no viene de un sitio conocido; no se instaló nada")
	}
	if err := fetcher.Fetch(ctx, root, f); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, known := fault.As(err); known {
			return err
		}
		return fault.Unavailable("no se pudo descargar %s: %v", path.Base(u.Path), err)
	}
	return nil
}

// ceiling es lo más que puede ocupar una descarga: lo que anunció, que es con lo que se miró si
// cabía en el disco.
func ceiling(announced, limit int64) int64 {
	if announced > 0 {
		return min(announced, limit)
	}
	return limit
}

// meter cuenta el avance desde varias goroutines.
type meter struct {
	mu sync.Mutex
	p  *task.Progress
}

func (m *meter) add(n int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.p.Add(n)
}

// TempDir crea una carpeta de trabajo dentro de la zona reservada de la instancia. Lo que quede si
// Colmena se cierra de golpe se borra al volver a abrirla.
func TempDir(root *os.Root) (name string, remove func(), err error) {
	name = files.Private + "/tmp/" + task.NewID()
	if err := root.MkdirAll(name, dirPerm); err != nil {
		return "", nil, files.Explain(err)
	}
	return name, func() { _ = root.RemoveAll(name) }, nil
}

// stage descarga lo elegido a tmp y lo comprueba. Devuelve lo que se anotaría de cada uno.
func (s *Service) stage(ctx context.Context, root *os.Root, tmp string, t Target, src Source, picks []pick, m *meter) ([]Entry, []Jar, error) {
	entries, jars := make([]Entry, len(picks)), make([]Jar, len(picks))
	err := each(ctx, len(picks), func(ctx context.Context, i int) error {
		x := picks[i]
		dest := path.Join(tmp, src.Info().ID+strconv.Itoa(i)+jarSuffix)
		f := x.version.File
		if err := FetchFrom(ctx, s.fetcher, root, src.Hosts(), install.File{URL: f.URL, Algorithm: f.Algorithm, Sum: f.Sum, Dest: dest, Max: ceiling(f.Size, maxJar)}); err != nil {
			return err
		}
		sum, err := hashFile(root, dest)
		if err != nil {
			return files.Explain(err)
		}
		if jars[i], err = Inspect(ctx, root, dest, t.MCVersion); err != nil {
			return fault.Conflict("lo que se descargó como «%s» no es un jar válido", x.project.Name)
		}
		entries[i] = entryFor(src.Info().ID, t, x.project, x.version, sum).declare(jars[i], t)
		if x.off {
			entries[i] = entries[i].turn(false)
		}
		entries[i].Requested = x.requested
		if x.replaces != nil {
			entries[i].Requested = x.replaces.Requested
		}
		m.add(f.Size)
		return nil
	})
	return entries, jars, err
}

// entryFor es la anotación de una versión de una tienda.
func entryFor(source string, t Target, x Project, v Version, sum sums) Entry {
	return Entry{
		Source: source, ID: x.ID, Slug: tidy(x.Slug), Name: tidy(x.Name), Kind: t.Kind, VersionID: v.ID, Version: tidy(v.Number),
		Channel: v.Channel, Published: v.Published, File: fileName(t, x, v), Size: sum.size, SHA512: sum.sha512, SHA1: sum.sha1,
		Loaders: append([]string{}, v.Loaders...), MCVersions: trim(v.MCVersions, t.MCVersion), Side: x.Side,
		Dependencies: append([]Dependency{}, v.Dependencies...),
	}
}
