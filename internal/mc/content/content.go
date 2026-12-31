// Package content instala, actualiza, revisa y quita plugins y mods de un servidor de Minecraft.
//
// Las tiendas (Modrinth, Hangar, CurseForge) son Source; lo que dicen, igual que lo que trae un
// jar o lo que hay en la carpeta del juego, no es de fiar y se comprueba antes de usarlo.
package content

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Kind es una clase de contenido.
type Kind string

// Clases.
const (
	Plugin  Kind = "plugin"
	Mod     Kind = "mod"
	Modpack Kind = "modpack"
)

// Support dice si algo hace falta en un lado (cliente o servidor).
type Support string

// Grados de Support. Vacío es que no se sabe.
const (
	SupportRequired    Support = "required"
	SupportOptional    Support = "optional"
	SupportUnsupported Support = "unsupported"
)

// Side es dónde funciona.
type Side struct {
	Client Support `json:"client"`
	Server Support `json:"server"`
}

// Known rellena lo que no se sabe: nadie ha dicho que no funcione.
func (s Side) Known() Side {
	return Side{cmp.Or(s.Client, SupportOptional), cmp.Or(s.Server, SupportOptional)}
}

// Channel es lo probada que está una versión, de más a menos.
type Channel string

// Canales.
const (
	Release Channel = "release"
	Beta    Channel = "beta"
	Alpha   Channel = "alpha"
)

// Rank ordena los canales: 0 es el más estable. Uno desconocido cuenta como el menos.
func (c Channel) Rank() int {
	if i := slices.Index([]Channel{Release, Beta, Alpha}, c); i >= 0 {
		return i
	}
	return 2
}

// DepKind es un tipo de dependencia.
type DepKind string

// Tipos de dependencia. Las que van dentro del propio archivo no se anotan.
const (
	Required     DepKind = "required"
	Optional     DepKind = "optional"
	Incompatible DepKind = "incompatible"
)

// Dependency es algo que necesita, aprovecha o no soporta un contenido.
type Dependency struct {
	ID string `json:"id"`
	// VersionID es la versión exacta, vacía si vale cualquiera.
	VersionID string  `json:"version_id,omitempty"`
	Name      string  `json:"name"`
	Kind      DepKind `json:"kind"`
}

// Project es la ficha de un contenido en su tienda.
type Project struct {
	ID         string
	Slug       string
	Name       string
	Summary    string
	Author     string
	URL        string
	Downloads  int64
	Kind       Kind
	Loaders    []string
	MCVersions []string
	Side       Side
	// Icon es la dirección del icono que publica la tienda, vacía si no tiene. No sale de Colmena: ver Service.Icon.
	Icon string
}

// Version es una versión publicada de un contenido.
type Version struct {
	ID           string
	ProjectID    string
	Number       string
	Channel      Channel
	Published    time.Time
	Loaders      []string
	MCVersions   []string
	Side         Side // lo que dice esta versión; vacío si solo lo dice el proyecto
	Dependencies []Dependency
	// Embedded es cuántos proyectos lleva dentro; en un modpack, sus mods.
	Embedded int
	File     File
	// Manual es la página donde descargarla a mano, si su autor no deja que lo haga un programa.
	Manual string
	// ServerPack es la versión con el paquete para servidores de un modpack, si su autor publica uno.
	ServerPack string
}

// File es la descarga de una versión con la huella que publica su tienda.
type File struct {
	Name      string
	URL       string
	Algorithm string
	Sum       string
	Size      int64
}

// Query es una búsqueda. Loaders y MCVersion vacíos no filtran.
type Query struct {
	Kind      Kind
	Text      string
	Loaders   []string
	MCVersion string
	Page      int // desde 1
}

// PageSize es cuántos resultados trae cada página.
const PageSize = 20

// Hit es un resultado de búsqueda. Latest es la última versión publicada, que puede no ser la que
// se instale: esa se elige para cada servidor.
type Hit struct {
	Project
	Latest Version
}

// Results es una página de resultados.
type Results struct {
	Hits    []Hit
	Total   int
	Offline bool
}

// Info describe una tienda.
type Info struct {
	ID       string
	Name     string
	NeedsKey bool
	// KeySet indica que ya hay clave. Solo si NeedsKey.
	KeySet bool
	Kinds  []Kind
}

// Source es una tienda de contenido.
type Source interface {
	Info() Info
	Search(ctx context.Context, q Query) (Results, error)
	// Projects busca varias fichas a la vez; las que no existan no vienen.
	Projects(ctx context.Context, ids []string) ([]Project, error)
	// Versions lista las versiones que sirven para t; con el cero, todas.
	Versions(ctx context.Context, project string, t Target) ([]Version, error)
	// Version busca una concreta. project puede ir vacío si la tienda no lo necesita.
	Version(ctx context.Context, project, id string) (Version, error)
	// Hosts son los únicos servidores de los que se descargan sus archivos.
	Hosts() []string
}

// Updater es una Source que sabe buscar actualizaciones de una vez para muchos.
type Updater interface {
	// Latest devuelve, por huella SHA-512, la última versión para t con un canal de la lista.
	Latest(ctx context.Context, sums []string, t Target, channels []Channel) (map[string]Version, error)
}

// Identifier es una Source que reconoce un archivo por su huella SHA-512 o SHA-1; todas las de una
// consulta son del mismo tipo.
type Identifier interface {
	Identify(ctx context.Context, sums []string) (map[string]Version, error)
}

// Target es el servidor para el que se busca contenido.
type Target struct {
	Software  string
	MCVersion string
	Kind      Kind
	// Loaders son las etiquetas de las tiendas que le sirven, la propia primero.
	Loaders []string
	// Dir es la carpeta donde van los jar.
	Dir string
}

// accepted dice qué etiquetas sirven a cada software. La misma tabla está en la interfaz
// (web/src/lib/minecraft/compat.ts).
var accepted = map[string][]string{
	versions.Paper:    {"paper", "spigot", "bukkit"},
	versions.Purpur:   {"purpur", "paper", "spigot", "bukkit"},
	versions.Folia:    {"folia"},
	versions.Fabric:   {"fabric"},
	versions.Quilt:    {"quilt", "fabric"},
	versions.Forge:    {"forge"},
	versions.NeoForge: {"neoforge"},
}

// Carpetas de contenido.
const (
	pluginsDir = "plugins"
	modsDir    = "mods"
)

// TargetFor describe un servidor. Vanilla no admite contenido.
func TargetFor(software, mc string) (Target, error) {
	loaders, ok := accepted[software]
	if !ok {
		return Target{}, fault.Conflict("este servidor no admite plugins ni mods; crea uno con Paper (plugins) o con Fabric o NeoForge (mods)")
	}
	t := Target{Software: software, MCVersion: mc, Kind: Mod, Loaders: loaders, Dir: modsDir}
	if sw, _ := versions.Find(software); sw.Kind == versions.KindPlugins {
		t.Kind, t.Dir = Plugin, pluginsDir
	}
	return t, nil
}

// Name es cómo se le llama al hablar con el usuario.
func (t Target) Name() string {
	sw, _ := versions.Find(t.Software)
	return strings.TrimSpace(sw.Name + " " + t.MCVersion)
}

// Accepts indica si alguna de esas etiquetas le sirve.
func (t Target) Accepts(loaders []string) bool { return t.rank(loaders) < len(t.Loaders) }

// rank es la posición de la mejor etiqueta: 0 es la propia del software.
func (t Target) rank(loaders []string) int {
	if i := slices.IndexFunc(t.Loaders, func(l string) bool { return slices.Contains(loaders, l) }); i >= 0 {
		return i
	}
	return len(t.Loaders)
}

// Matches indica si una lista de versiones incluye la del servidor. En los plugins «1.21» vale por
// toda su serie: se publican a menudo así. Un mod sí depende de la versión exacta.
func (t Target) Matches(list []string) bool {
	return slices.ContainsFunc(list, func(v string) bool {
		return v == t.MCVersion || t.Kind == Plugin && strings.HasPrefix(t.MCVersion, strings.TrimSuffix(v, ".x")+".")
	})
}

// Fits indica si una versión sirve para el servidor.
func (t Target) Fits(v Version) bool { return t.Accepts(v.Loaders) && t.Matches(v.MCVersions) }

// Pick elige la mejor versión: la más estable, la hecha para ese software y la más nueva. worst es
// el canal menos estable que se admite.
func Pick(list []Version, t Target, worst Channel) (Version, bool) {
	list = slices.DeleteFunc(slices.Clone(list), func(v Version) bool { return v.Channel.Rank() > worst.Rank() })
	if len(list) == 0 {
		return Version{}, false
	}
	return slices.MinFunc(list, func(a, b Version) int {
		return cmp.Or(cmp.Compare(a.Channel.Rank(), b.Channel.Rank()), cmp.Compare(t.rank(a.Loaders), t.rank(b.Loaders)), b.Published.Compare(a.Published))
	}), true
}

// Códigos de Problem, que la API devuelve tal cual.
const (
	CodeClientOnly = "client_only"
	CodeManual     = "manual_download"
	CodeKeyMissing = "key_missing"
	CodeWrongFile  = "wrong_loader"
)

// Problem es un impedimento que la interfaz sabe tratar de una forma especial.
type Problem struct {
	Code string
	error
}

func problem(code, format string, args ...any) error {
	return &Problem{code, fault.Conflict(format, args...)}
}

// Unwrap deja ver el error de dentro.
func (p *Problem) Unwrap() error { return p.error }

// KeyMissing es el error de una tienda que pide una clave que no se ha puesto.
func KeyMissing(source string) error {
	return problem(CodeKeyMissing, "%s pide una clave propia y todavía no la has puesto; la cuenta dueña del equipo puede guardarla en Ajustes", source)
}

// LoadersFor amplía un cargador a los que también le sirven, para buscar.
func LoadersFor(loader string) []string {
	if list, ok := accepted[loader]; ok {
		return slices.Clone(list)
	}
	return []string{loader}
}
