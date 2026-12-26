// Package versions sabe qué versiones de cada servidor de Minecraft existen y de dónde se
// descarga cada una, preguntando a las fuentes oficiales.
//
// Todo va por HTTPS y cada descarga lleva la huella que publica su fuente. Las respuestas se
// guardan en disco: ahorran consultas y permiten seguir sin conexión con lo último que se supo.
// Colmena nunca incluye ni reparte estos archivos; los descarga cada equipo de su origen.
package versions

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/feed"
)

const (
	listTTL = time.Hour
	// fixedTTL es para lo que no cambia nunca, como la huella de un archivo ya publicado.
	fixedTTL = 90 * 24 * time.Hour
)

// Clases de software.
const (
	KindVanilla = "vanilla"
	KindPlugins = "plugins"
	KindMods    = "mods"
	KindProxy   = "proxy"
)

// Software que se sabe instalar.
const (
	Vanilla  = "vanilla"
	Paper    = "paper"
	Purpur   = "purpur"
	Folia    = "folia"
	Velocity = "velocity"
	Fabric   = "fabric"
	Quilt    = "quilt"
	Forge    = "forge"
	NeoForge = "neoforge"
)

// Algoritmos de huella, tal como los entiende internal/install.
const (
	MD5    = "md5"
	SHA1   = "sha1"
	SHA256 = "sha256"
)

// Software describe un servidor.
type Software struct {
	ID          string
	Kind        string
	Name        string
	Description string
	// Loader es el cargador de mods, vacío si no usa.
	Loader       string
	Experimental bool
	// Oldest es la versión más antigua que se ofrece.
	Oldest string
}

var softwares = []Software{
	{Vanilla, KindVanilla, "Vanilla", "El servidor oficial de Mojang, sin plugins ni mods.", "", false, "1.8"},
	{Paper, KindPlugins, "Paper", "El más usado para plugins: rápido, estable y compatible con los de Bukkit y Spigot.", "", false, "1.8.8"},
	{Purpur, KindPlugins, "Purpur", "Paper con muchos más ajustes de juego. Acepta los mismos plugins.", "", false, "1.14.1"},
	{Folia, KindPlugins, "Folia", "Reparte el mundo en regiones para muchísimos jugadores. Solo sirven los plugins hechos para él y sus copias conviene hacerlas apagado.", "", true, "1.19.4"},
	{Fabric, KindMods, "Fabric", "Cargador de mods ligero que se actualiza enseguida con cada versión.", Fabric, false, "1.14"},
	{Quilt, KindMods, "Quilt", "Derivado de Fabric; carga también la mayoría de sus mods.", Quilt, true, "1.14"},
	{NeoForge, KindMods, "NeoForge", "Continuación de Forge para mods grandes en versiones recientes.", NeoForge, false, "1.20.2"},
	{Forge, KindMods, "Forge", "El cargador de mods clásico, con la mayor biblioteca para versiones antiguas.", Forge, false, "1.12.2"},
}

// velocity es un intermediario entre servidores: se sabe resolver, pero todavía no hay plantilla
// que lo instale, así que no sale en el catálogo.
var velocity = Software{ID: Velocity, Kind: KindProxy, Name: "Velocity", Oldest: "3.1.0"}

// Catalog devuelve el software que se puede instalar.
func Catalog() []Software { return slices.Clone(softwares) }

// Find busca un software por su id.
func Find(id string) (Software, bool) {
	if id == Velocity {
		return velocity, true
	}
	i := slices.IndexFunc(softwares, func(s Software) bool { return s.ID == id })
	if i < 0 {
		return Software{}, false
	}
	return softwares[i], true
}

// Version es una versión que se puede elegir.
type Version struct {
	ID string
	// Stable indica que hay una compilación estable: solo esas se instalan.
	Stable    bool
	JavaMajor int
	// ReleasedAt es cuándo publicó Mojang esa versión; cero si no se sabe.
	ReleasedAt time.Time
}

// List son las versiones de un software, de la más nueva a la más vieja.
type List struct {
	Versions []Version
	// CachedAt es de cuándo son los datos y Offline, si son una copia porque no hubo conexión.
	CachedAt time.Time
	Offline  bool
}

// File es una descarga con la huella que publica su fuente.
type File struct {
	URL       string
	Algorithm string
	Sum       string
	// Size es el tamaño anunciado, 0 si la fuente no lo dice.
	Size int64
}

// Release es lo que hace falta para instalar una versión.
type Release struct {
	Software  string
	MCVersion string
	// Build es la compilación del servidor o la versión del cargador de mods.
	Build     string
	JavaMajor int
	// File es el servidor o, en los cargadores de mods, su instalador.
	File File
	// Vanilla es el servidor oficial, que Fabric y Quilt necesitan aparte. Nil en los demás.
	Vanilla *File
	// LogConfig es la configuración de registro con la que Mojang tapa Log4Shell en servidores
	// antiguos. Nil si no hace falta.
	LogConfig *File
}

// Service responde qué versiones hay y cómo instalarlas.
type Service struct{ f *feed.Client }

// New crea un Service que consulta a través de f.
func New(f *feed.Client) *Service { return &Service{f} }

// candidate es una versión tal como la anuncia una fuente.
type candidate struct {
	id     string
	stable bool
}

// source es cómo se pregunta por un software.
type source struct {
	list func(*Service, context.Context) ([]candidate, feed.Origin, error)
	// resolve recibe la versión de Minecraft y, en los cargadores de mods, la suya («» elige).
	resolve func(*Service, context.Context, string, string) (Release, error)
}

// unpinned adapta el software del que no se elige la compilación.
func unpinned(resolve func(*Service, context.Context, string) (Release, error)) func(*Service, context.Context, string, string) (Release, error) {
	return func(s *Service, ctx context.Context, mc, build string) (Release, error) {
		if build != "" {
			return Release{}, fault.Invalid("loader_version", "la versión del cargador solo se elige con Fabric, Quilt, Forge o NeoForge")
		}
		return resolve(s, ctx, mc)
	}
}

func sourceOf(id string) source {
	switch id {
	case Vanilla:
		return source{(*Service).listVanilla, unpinned((*Service).resolveVanilla)}
	case Paper, Folia, Velocity:
		return source{paperList(id), unpinned(paperResolve(id))}
	case Purpur:
		return source{(*Service).listPurpur, unpinned((*Service).resolvePurpur)}
	case Fabric:
		return source{(*Service).listFabric, (*Service).resolveFabric}
	case Quilt:
		return source{(*Service).listQuilt, (*Service).resolveQuilt}
	case NeoForge:
		return source{(*Service).listNeoForge, (*Service).resolveNeoForge}
	}
	return source{(*Service).listForge, (*Service).resolveForge}
}

var errSoftware = fault.Invalid("software", "ese software no existe")

// Versions lista las versiones publicadas de un software. No incluye las de prueba.
func (s *Service) Versions(ctx context.Context, software string) (List, error) {
	sw, ok := Find(software)
	if !ok {
		return List{}, errSoftware
	}
	found, from, err := sourceOf(sw.ID).list(s, ctx)
	if err != nil {
		return List{}, explain(err, sw, "")
	}
	dates := map[string]time.Time{}
	if sw.Kind != KindProxy {
		if m, o, err := s.manifest(ctx); err == nil { // sin fechas la lista también sirve
			from = from.And(o)
			for _, v := range m.Versions {
				dates[v.ID] = v.ReleaseTime
			}
		}
	}
	out := List{Versions: []Version{}, CachedAt: from.At, Offline: from.Offline}
	for _, c := range found {
		if !IsRelease(c.id) || Compare(c.id, sw.Oldest) < 0 {
			continue
		}
		v := Version{ID: c.id, Stable: c.stable, JavaMajor: JavaFor(c.id), ReleasedAt: dates[c.id]}
		if sw.Kind == KindProxy {
			v.JavaMajor = velocityJava(c.id)
		}
		out.Versions = append(out.Versions, v)
	}
	slices.SortFunc(out.Versions, func(a, b Version) int { return Compare(b.ID, a.ID) })
	out.Versions = slices.CompactFunc(out.Versions, func(a, b Version) bool { return a.ID == b.ID })
	return out, nil
}

// Resolve decide qué se descarga para una versión; Latest elige la estable más nueva.
func (s *Service) Resolve(ctx context.Context, software, mc string) (Release, error) {
	return s.ResolveBuild(ctx, software, mc, "")
}

// ResolveBuild es Resolve con una versión concreta del cargador de mods, como la que pide un
// modpack; vacía elige la estable más nueva.
func (s *Service) ResolveBuild(ctx context.Context, software, mc, build string) (Release, error) {
	sw, ok := Find(software)
	if !ok {
		return Release{}, errSoftware
	}
	if build != "" && (mc == Latest || !idPattern.MatchString(build) || strings.Contains(build, "..")) {
		return Release{}, fault.Invalid("loader_version", "esa versión del cargador no es válida; elige también la versión de Minecraft")
	}
	if mc == Latest {
		list, err := s.Versions(ctx, software)
		if err != nil {
			return Release{}, err
		}
		i := slices.IndexFunc(list.Versions, func(v Version) bool { return v.Stable })
		if i < 0 {
			return Release{}, fault.Conflict("%s no tiene ninguna versión estable ahora mismo", sw.Name)
		}
		mc = list.Versions[i].ID
	}
	if !IsRelease(mc) || Compare(mc, sw.Oldest) < 0 {
		return Release{}, explain(feed.ErrMissing, sw, mc)
	}
	r, err := sourceOf(sw.ID).resolve(s, ctx, mc, build)
	if build != "" && (errors.Is(err, feed.ErrMissing) || errors.Is(err, errUnstable)) {
		return Release{}, fault.Invalid("loader_version", "no existe %s %s para Minecraft %s", sw.Name, build, mc)
	}
	if err != nil {
		return Release{}, explain(err, sw, mc)
	}
	r.Software, r.MCVersion = sw.ID, mc
	for _, f := range []*File{&r.File, r.Vanilla, r.LogConfig} {
		if f != nil && !trusted(*f) {
			return Release{}, fault.Unavailable("la respuesta de %s apunta a una descarga que Colmena no reconoce", sw.Name)
		}
	}
	return r, nil
}

// downloads son los únicos sitios de los que se descarga. Así una respuesta manipulada no
// puede llevar la descarga a otra parte.
var downloads = []string{
	"https://piston-data.mojang.com/v1/objects/", "https://launcher.mojang.com/v1/objects/",
	"https://fill-data.papermc.io/v1/objects/", "https://api.purpurmc.org/v2/purpur/",
	"https://maven.fabricmc.net/net/fabricmc/", "https://maven.quiltmc.org/repository/release/org/quiltmc/",
	"https://maven.neoforged.net/releases/net/neoforged/", "https://maven.minecraftforge.net/net/minecraftforge/",
}

var sumLength = map[string]int{MD5: 32, SHA1: 40, SHA256: 64}

func trustedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	return !strings.Contains(raw, "..") &&
		slices.ContainsFunc(downloads, func(prefix string) bool { return strings.HasPrefix(raw, prefix) })
}

func trusted(f File) bool {
	return isHex(f.Sum, sumLength[f.Algorithm]) && trustedURL(f.URL)
}

func isHex(s string, length int) bool {
	return length > 0 && len(s) == length && strings.Trim(s, "0123456789abcdef") == ""
}

// errUnstable es una versión que existe pero solo con compilaciones de prueba.
var (
	errUnstable  = errors.New("sin compilación estable")
	errUntrusted = errors.New("descarga no reconocida")
)

func explain(err error, sw Software, mc string) error {
	what := strings.TrimSpace(sw.Name + " " + mc)
	switch {
	case errors.Is(err, feed.ErrMissing):
		return fault.Invalid("mc_version", "no hay %s; elige otra versión de la lista", what)
	case errors.Is(err, errUnstable):
		return fault.Invalid("mc_version", "%s todavía no tiene una compilación estable; elige una versión anterior", what)
	case errors.Is(err, errUntrusted):
		return fault.Unavailable("la respuesta de %s apunta a una descarga que Colmena no reconoce", sw.Name)
	}
	return err
}

// java pregunta a Mojang qué Java pide una versión; si no se puede, usa la tabla.
func (s *Service) java(ctx context.Context, mc string) int {
	v, err := s.version(ctx, mc)
	if err != nil {
		return JavaFor(mc)
	}
	return cmp.Or(v.JavaVersion.MajorVersion, JavaFor(mc))
}
