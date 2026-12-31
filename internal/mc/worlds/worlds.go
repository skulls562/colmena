// Package worlds se ocupa de los mundos de un servidor de Minecraft: enseñarlos, subirlos, bajarlos,
// empezarlos de nuevo y sus paquetes de datos. No confía en nada de lo que hay en la carpeta de la
// instancia ni en lo que se sube: todo pasa por os.Root, safepath y los topes de archive y nbt.
//
// Quien llama reserva la instancia y hace la copia de seguridad previa; aquí solo se tocan archivos.
package worlds

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/mc/worlds/nbt"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	levelFile = "level.dat"
	lockFile  = "session.lock" // lo tiene cogido el juego y lo vuelve a crear

	// Paper y los demás servidores con plugins guardaron hasta la 1.21 el Nether y el End en carpetas aparte.
	netherSuffix, endSuffix = "_nether", "_the_end"

	// sizeTTL evita recorrer un mundo grande en cada consulta.
	sizeTTL = time.Minute

	maxWorlds     = 100
	maxDimensions = 50
	maxLevelCache = 512
	maxPackCache  = 1024
	dirPerm       = 0o750
	filePerm      = 0o640
	renameWait    = 3 * time.Second
)

// Dimensiones que tiene cualquier mundo. Las de los mods se llaman «espacio:nombre».
const (
	Overworld = "overworld"
	Nether    = "nether"
	End       = "end"
)

// Dimension es una parte de un mundo y lo que ocupa.
type Dimension struct {
	ID   string
	Size int64
}

// World es un mundo de la instancia.
type World struct {
	// Name es su carpeta.
	Name string
	// Active indica que es el que abre el servidor (level-name).
	Active bool
	// Exists es false si aún no se ha creado: lo hará el servidor al encenderse.
	Exists     bool
	Size       int64
	ModifiedAt time.Time
	// Seed y MCVersion quedan vacíos si no se pudieron leer.
	Seed      string
	MCVersion string
	// Folders son las carpetas que lo forman.
	Folders    []string
	Dimensions []Dimension
	Datapacks  []Datapack
	// Problem explica por qué este mundo no se pudo leer del todo; vacío si está bien.
	Problem string
}

// Listing es lo que hay en una instancia.
type Listing struct {
	Worlds []World
	// NextSeed es la semilla elegida para el próximo mundo nuevo, vacía si será al azar.
	NextSeed string
}

// Service recuerda lo que cuesta averiguar.
type Service struct {
	mu    sync.Mutex
	sizes map[string]usage // carpeta de la instancia, separador y mundo
}

type usage struct {
	dimensions []Dimension
	total      int64
	until      time.Time
	// stamp cambia cuando el servidor guarda el mundo o aparece otra de sus carpetas.
	stamp string
}

// New crea un Service.
func New() *Service { return &Service{sizes: map[string]usage{}} }

var errNoWorld = fault.NotFound("ese mundo no existe en esta instancia")

// List enseña los mundos: primero el que usa el servidor y luego los demás por nombre. wanted es la
// versión elegida en la instancia, por si aún no hay ninguna instalada.
func (s *Service) List(ctx context.Context, root *os.Root, wanted string) (Listing, error) {
	_, file, err := server.Properties(root, wanted)
	if err != nil {
		return Listing{}, err
	}
	var out Listing
	out.NextSeed, _ = file.Get("level-seed")
	names, err := folders(root)
	if err != nil {
		return Listing{}, files.Explain(err)
	}
	active, valid := activeName(root, file)
	if valid && !slices.Contains(names, active) {
		names = append(names, active)
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return Listing{}, err
		}
		if base := baseOf(name); base != "" && hasFolder(names, base) {
			continue // es el Nether o el End de otro
		}
		if len(out.Worlds) >= maxWorlds {
			break
		}
		w, err := s.describe(ctx, root, name)
		if err != nil {
			if ctx.Err() != nil {
				return Listing{}, ctx.Err()
			}
			w.Problem = fault.Text(files.Explain(err))
		}
		w.Active = valid && name == active
		out.Worlds = append(out.Worlds, w)
	}
	slices.SortStableFunc(out.Worlds, func(a, b World) int {
		if a.Active != b.Active {
			if a.Active {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

// Find busca un mundo por su nombre exacto.
func (s *Service) Find(ctx context.Context, root *os.Root, wanted, name string) (World, error) {
	list, err := s.List(ctx, root, wanted)
	if err != nil {
		return World{}, err
	}
	for _, w := range list.Worlds {
		if w.Name == name {
			return w, nil
		}
	}
	return World{}, errNoWorld
}

// activeName es el mundo que abre el servidor. No vale si el nombre lleva a otra parte: con un
// server.properties editado a mano podría ser cualquier cosa.
func activeName(root *os.Root, f props.File) (string, bool) {
	name := server.LevelName(f)
	return name, folderName(root, name) && !isReserved(name)
}

func isReserved(name string) bool {
	return slices.Contains(reserved, strings.ToLower(name))
}

func hasFolder(names []string, target string) bool {
	if slices.Contains(names, target) {
		return true
	}
	// Windows y macOS no distinguen mayúsculas en los nombres de archivo.
	return (runtime.GOOS == "windows" || runtime.GOOS == "darwin") && slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, target) })
}

// folderName indica si un nombre es el de una carpeta de primer nivel en la que puede haber un mundo.
func folderName(root *os.Root, name string) bool {
	clean, err := safepath.Clean(name)
	return err == nil && clean == name && !strings.HasPrefix(name, ".") && !strings.Contains(name, "/") && !strings.EqualFold(name, files.Private) && !files.IsPrivateAlias(root, name)
}

// baseOf quita el sufijo de una carpeta aparte de Paper; vacío si no lo lleva.
func baseOf(name string) string {
	for _, suffix := range []string{netherSuffix, endSuffix} {
		if len(name) > len(suffix) && strings.EqualFold(name[len(name)-len(suffix):], suffix) {
			return name[:len(name)-len(suffix)]
		}
	}
	return ""
}

// folders son las carpetas de primer nivel que tienen un level.dat.
func folders(root *os.Root) ([]string, error) {
	items, err := archive.ReadDir(root, ".")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, item := range items {
		if item.IsDir() && folderName(root, item.Name()) && !isReserved(item.Name()) && isFile(root, path.Join(item.Name(), levelFile)) {
			out = append(out, item.Name())
		}
	}
	return out, nil
}

func isFile(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	return err == nil && info.Mode().IsRegular()
}

func isDir(root *os.Root, name string) bool {
	info, err := root.Lstat(name)
	return err == nil && info.IsDir()
}

// begun indica que en esa carpeta hay un mundo, aunque el servidor aún no haya guardado su level.dat: eso no
// pasa hasta unos minutos después de crearlo.
func begun(root *os.Root, name string) bool {
	return isFile(root, path.Join(name, levelFile)) || isFile(root, path.Join(name, lockFile)) ||
		isDir(root, path.Join(name, "region")) || isDir(root, path.Join(name, dimensionsDir))
}

// parts son las carpetas que forman un mundo, la suya primero.
func parts(root *os.Root, name string) []string {
	var out []string
	for _, n := range []string{name, name + netherSuffix, name + endSuffix} {
		if isDir(root, n) {
			out = append(out, n)
		}
	}
	return out
}

func (s *Service) describe(ctx context.Context, root *os.Root, name string) (World, error) {
	w := World{Name: name, Folders: parts(root, name), Dimensions: []Dimension{}, Datapacks: []Datapack{}}
	if info, err := root.Lstat(name); err == nil && !info.IsDir() {
		return w, fault.Invalid("path", "la carpeta del mundo es un enlace o un archivo, no una carpeta")
	}
	level := path.Join(name, levelFile)
	if w.Exists = begun(root, name); w.Exists {
		if info, err := root.Lstat(level); err == nil {
			w.ModifiedAt = info.ModTime().UTC().Truncate(time.Second)
		}
	}
	var enabled, disabled []string
	if w.Exists {
		if err := ctx.Err(); err != nil {
			return w, err
		}
		facts, _ := readLevel(root, level) // dañado: se enseña igual, sin esos datos
		if err := ctx.Err(); err != nil {
			return w, err
		}
		w.MCVersion, enabled, disabled = facts.version, facts.enabled, facts.disabled
		if !facts.played.IsZero() {
			w.ModifiedAt = facts.played
		}
		w.Seed, _ = server.WorldSeed(root, name)
	}
	u, err := s.measure(ctx, root, name, w.Folders, fmt.Sprint(w.ModifiedAt.UnixMilli(), w.Folders))
	if err != nil {
		return w, err
	}
	w.Size, w.Dimensions = u.total, u.dimensions
	packs, err := datapacks(ctx, root, name, enabled, disabled)
	if err != nil {
		return w, err
	}
	w.Datapacks = packs
	return w, nil
}

// level es lo que interesa de un level.dat.
type level struct {
	version           string
	played            time.Time
	enabled, disabled []string
}

type cachedLevel struct {
	val level
	err error
}

type fileStamp struct {
	size    int64
	modTime int64
}

type cacheEntry[V any] struct {
	stamp fileStamp
	val   V
	seq   uint64
}

// fileCache recuerda resultados decodificados por (ruta, tamaño, fecha) con un tope acotado (LRU).
type fileCache[V any] struct {
	mu    sync.Mutex
	limit int
	seq   uint64
	items map[string]cacheEntry[V]
}

func (c *fileCache[V]) get(key string, stamp fileStamp) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok || e.stamp != stamp {
		var zero V
		return zero, false
	}
	c.seq++
	e.seq = c.seq
	c.items[key] = e
	return e.val, true
}

func (c *fileCache[V]) put(key string, stamp fileStamp, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]cacheEntry[V]{}
	}
	if _, exists := c.items[key]; !exists && len(c.items) >= c.limit {
		var victim string
		var oldest uint64
		for k, e := range c.items {
			if victim == "" || e.seq < oldest {
				victim, oldest = k, e.seq
			}
		}
		if victim != "" {
			delete(c.items, victim)
		}
	}
	c.seq++
	c.items[key] = cacheEntry[V]{stamp: stamp, val: val, seq: c.seq}
}

func (c *fileCache[V]) delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, key)
}

func (c *fileCache[V]) forgetPrefix(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.items {
		if strings.HasPrefix(k, prefix) {
			delete(c.items, k)
		}
	}
}

var (
	levelCache = fileCache[cachedLevel]{limit: maxLevelCache}
	packCache  = fileCache[cachedPack]{limit: maxPackCache}
	levelPaths = []string{"Data", "Data/Version/Name", "Data/LastPlayed", "Data/DataPacks/Enabled", "Data/DataPacks/Disabled"}
	openLevel  = nbt.Open
)

func cloneLevel(l level) level {
	l.enabled = slices.Clone(l.enabled)
	l.disabled = slices.Clone(l.disabled)
	return l
}

func readLevel(root *os.Root, name string) (level, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return level{}, err
	}
	if !info.Mode().IsRegular() {
		return level{}, nbt.ErrInvalid
	}
	key := cacheKey(root, name)
	stamp := fileStamp{size: info.Size(), modTime: info.ModTime().UnixNano()}
	if hit, ok := levelCache.get(key, stamp); ok {
		return cloneLevel(hit.val), hit.err
	}
	doc, err := openLevel(root, name, levelPaths...)
	if err != nil {
		var pe *fs.PathError
		if !errors.As(err, &pe) {
			levelCache.put(key, stamp, cachedLevel{err: err})
		}
		return level{}, err
	}
	if !doc.Has("Data") {
		levelCache.put(key, stamp, cachedLevel{err: nbt.ErrInvalid})
		return level{}, nbt.ErrInvalid
	}
	l := level{version: doc.Text("Data/Version/Name"), enabled: doc.List("Data/DataPacks/Enabled"), disabled: doc.List("Data/DataPacks/Disabled")}
	if !versionPattern.MatchString(l.version) {
		l.version = "" // lo escribe cualquiera: solo se enseña si parece una versión
	}
	if ms, ok := doc.Int("Data/LastPlayed"); ok && ms > 0 && ms < time.Now().Add(24*time.Hour).UnixMilli() {
		l.played = time.UnixMilli(ms).UTC().Truncate(time.Second)
	}
	levelCache.put(key, stamp, cachedLevel{val: cloneLevel(l)})
	return l, nil
}

var versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z ._-]{0,39}$`)

// VersionOf es la versión de Minecraft con la que se guardó por última vez un mundo, vacía si no hay
// mundo o no se sabe (antes de la 1.9 no se anotaba).
func VersionOf(root *os.Root, name string) string {
	if !folderName(root, name) || isReserved(name) {
		return ""
	}
	l, _ := readLevel(root, path.Join(name, levelFile))
	return l.version
}

// Newer indica si un mundo se usó con un Minecraft más nuevo que mc: abrirlo lo estropearía. De las
// versiones de prueba, que no se pueden comparar, dice que no.
func Newer(world, mc string) bool {
	return versions.IsRelease(world) && versions.IsRelease(mc) && versions.Compare(world, mc) > 0
}

func cacheKey(root *os.Root, name string) string { return root.Name() + "\x00" + name }

// measure suma lo que ocupa cada dimensión.
func (s *Service) measure(ctx context.Context, root *os.Root, name string, dirs []string, stamp string) (usage, error) {
	key := cacheKey(root, name)
	s.mu.Lock()
	known, ok := s.sizes[key]
	s.mu.Unlock()
	if ok && known.stamp == stamp && time.Now().Before(known.until) {
		return known, nil
	}
	sizes := map[string]int64{}
	for _, dir := range dirs {
		err := archive.Walk(ctx, root, dir, func(full string, info fs.FileInfo) error {
			id := dimensionOf(name, dir, strings.TrimPrefix(strings.TrimPrefix(full, dir), "/"))
			if id == "" || (len(sizes) >= maxDimensions && sizes[id] == 0) {
				id = Overworld
			}
			if info.Mode().IsRegular() {
				sizes[id] += info.Size()
			} else if id != Overworld {
				sizes[id] += 0 // una dimensión vacía también existe
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return usage{}, err
		}
	}
	u := usage{until: time.Now().Add(sizeTTL), stamp: stamp, dimensions: []Dimension{}}
	for id, size := range sizes {
		u.dimensions = append(u.dimensions, Dimension{id, size})
		u.total += size
	}
	slices.SortFunc(u.dimensions, func(a, b Dimension) int {
		return cmp.Or(cmp.Compare(rank(a.ID), rank(b.ID)), cmp.Compare(a.ID, b.ID))
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sizes[key] = u
	return u, nil
}

func rank(id string) int {
	if n := slices.Index([]string{Overworld, Nether, End}, id); n >= 0 {
		return n
	}
	return 3
}

// forget olvida los tamaños y cachés de una instancia, porque se acaba de cambiar algo.
func (s *Service) forget(root *os.Root) {
	prefix := root.Name() + "\x00"
	s.mu.Lock()
	for key := range s.sizes {
		if strings.HasPrefix(key, prefix) {
			delete(s.sizes, key)
		}
	}
	s.mu.Unlock()
	levelCache.forgetPrefix(prefix)
	packCache.forgetPrefix(prefix)
}

const (
	dimensionsDir = "dimensions"
	minecraftNS   = "minecraft"
)

var (
	// plainFolders son las carpetas de siempre, y modernNames, los nombres dentro de dimensions/minecraft.
	plainFolders = map[string]string{"DIM-1": Nether, "DIM1": End}
	modernNames  = map[string]string{"overworld": Overworld, "the_nether": Nether, "the_end": End}
	// modName es un nombre de recurso de Minecraft.
	modName = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)
)

// dimensionOf dice a qué dimensión pertenece rel, una ruta dentro de la carpeta dir del mundo name.
// Vacío es que a ninguna en particular, que cuenta como el mundo normal.
func dimensionOf(name, dir, rel string) string {
	switch {
	case strings.EqualFold(dir, name+netherSuffix):
		return Nether
	case strings.EqualFold(dir, name+endSuffix):
		return End
	}
	segments := strings.SplitN(rel, "/", 4)
	if id, ok := plainFolders[segments[0]]; ok {
		return id
	}
	if segments[0] != dimensionsDir || len(segments) < 3 {
		return ""
	}
	if segments[1] == minecraftNS {
		if id, ok := modernNames[segments[2]]; ok {
			return id
		}
	}
	if modName.MatchString(segments[1]) && modName.MatchString(segments[2]) {
		return segments[1] + ":" + segments[2]
	}
	return ""
}

// dimensionPaths son los sitios donde puede estar una dimensión, según la época y el servidor.
func dimensionPaths(name, id string) []string {
	switch id {
	case Nether:
		return []string{name + netherSuffix, path.Join(name, "DIM-1"), path.Join(name, dimensionsDir, minecraftNS, "the_nether")}
	case End:
		return []string{name + endSuffix, path.Join(name, "DIM1"), path.Join(name, dimensionsDir, minecraftNS, "the_end")}
	}
	ns, rest, ok := strings.Cut(id, ":")
	if !ok || !modName.MatchString(ns) || !modName.MatchString(rest) || rest == "." || rest == ".." || ns == "." || ns == ".." {
		return nil
	}
	return []string{path.Join(name, dimensionsDir, ns, rest)}
}

// Active es la carpeta del mundo que abre el servidor; falso si su nombre no vale.
func Active(root *os.Root, wanted string) (string, bool) {
	_, file, err := server.Properties(root, wanted)
	if err != nil {
		return "", false
	}
	return activeName(root, file)
}
