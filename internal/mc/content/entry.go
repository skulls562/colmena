package content

import (
	"crypto/sha1" //nolint:gosec // CurseForge no publica otra huella
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/safepath"
)

// Orígenes que no son una tienda.
const (
	// Local es lo que subió o copió a mano el usuario.
	Local = "local"
	// Bundled es lo que venía dentro de un modpack, sin decir de dónde salió.
	Bundled = "modpack"
)

// Secciones de colmena.lock.json.
const (
	keyContent = "content"
	keyModpack = "modpack"
)

const (
	jarSuffix = ".jar"
	// offSuffix se añade al nombre de un jar para desactivarlo: ningún servidor carga lo que no acaba en .jar.
	offSuffix  = ".disabled"
	maxEntries = 2000
	maxDeps    = 100
	maxVersion = 64
)

// Entry es un contenido instalado, tal como queda anotado en colmena.lock.json. Los hashes son de
// lo que se colocó en el disco, calculados aquí.
type Entry struct {
	Source       string       `json:"source"`
	ID           string       `json:"id"`
	Slug         string       `json:"slug,omitempty"`
	Name         string       `json:"name"`
	Kind         Kind         `json:"kind"`
	VersionID    string       `json:"version_id,omitempty"`
	Version      string       `json:"version"`
	Channel      Channel      `json:"channel,omitempty"`
	Published    time.Time    `json:"published_at,omitzero"`
	File         string       `json:"file"`
	Size         int64        `json:"size"`
	SHA512       string       `json:"sha512"`
	SHA1         string       `json:"sha1"`
	Loaders      []string     `json:"loaders"`
	MCVersions   []string     `json:"mc_versions"`
	Side         Side         `json:"side"`
	Dependencies []Dependency `json:"dependencies"`
	// Declares son los nombres con que lo conoce el servidor (id del mod o nombre del plugin).
	Declares []string `json:"declares,omitempty"`
	// Requested es false si se instaló solo porque otro lo necesita.
	Requested   bool      `json:"requested"`
	InstalledBy string    `json:"installed_by"`
	InstalledAt time.Time `json:"installed_at"`
}

// Pack es el modpack del que salió la instancia.
type Pack struct {
	Source      string    `json:"source"`
	ID          string    `json:"id,omitempty"`
	VersionID   string    `json:"version_id,omitempty"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	InstalledBy string    `json:"installed_by"`
	InstalledAt time.Time `json:"installed_at"`
	// Manual son los archivos que su autor no deja descargar a un programa.
	Manual []ManualFile `json:"manual,omitempty"`
	// LeftOut son los mods que traía y no se instalaron por ser solo para el cliente.
	LeftOut []LeftOut `json:"left_out,omitempty"`
}

// LeftOut es un mod de un modpack que no se instaló en el servidor.
type LeftOut struct {
	Name string `json:"name"`
	File string `json:"file"`
	// Why es en qué se basó: WhyPack, WhyStore, WhyFile o WhyKnown.
	Why string `json:"why"`
	// Source e ID lo identifican en su tienda, si se sabe cuál es.
	Source string `json:"source,omitempty"`
	ID     string `json:"id,omitempty"`
}

// ManualFile es algo que el usuario tiene que descargar y subir.
type ManualFile struct {
	Name string `json:"name"`
	File string `json:"file"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1,omitempty"`
}

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	sumPattern = regexp.MustCompile(`^[0-9a-f]{128}$`)
)

// ValidID indica si puede ser el identificador de un contenido o de una versión en una tienda.
func ValidID(id string) bool { return idPattern.MatchString(id) && !strings.Contains(id, "..") }

// valid comprueba una anotación. El juego puede escribir el archivo, así que lo que no tenga
// sentido se descarta y su jar se trata como uno copiado a mano.
func (e Entry) valid(dir string) bool {
	return ValidID(e.ID) && idPattern.MatchString(e.Source) && sumPattern.MatchString(e.SHA512) && (e.VersionID == "" || ValidID(e.VersionID)) &&
		validFile(e.File, dir) && e.Name != "" && e.Name == tidy(e.Name) && e.Version == tidy(e.Version)
}

// validFile indica si es la ruta de un jar, activado o no, que está justo en dir.
func validFile(name, dir string) bool {
	clean, err := safepath.Clean(name)
	return err == nil && clean == name && path.Dir(name) == dir && (isJar(name) || isOff(name))
}

// jarIn es validFile para lo que ya estaba en dir: quien lo copió a mano pudo ponerle un nombre que Colmena no usaría.
func jarIn(name, dir string) bool {
	base := path.Base(name)
	// En Windows «\» separa carpetas y «:» abre un flujo del archivo.
	odd := filepath.Separator == '\\' && strings.ContainsAny(base, `\:`)
	return name == dir+"/"+base && !odd && (isJar(base) || isOff(base))
}

func isJar(name string) bool { return strings.HasSuffix(strings.ToLower(name), jarSuffix) }

// isOff indica si es el nombre de un jar desactivado.
func isOff(name string) bool { return strings.HasSuffix(strings.ToLower(name), jarSuffix+offSuffix) }

// turned es cómo se llama un jar al activarlo o desactivarlo.
func turned(name string, on bool) string {
	switch {
	case on && isOff(name):
		return name[:len(name)-len(offSuffix)]
	case !on && !isOff(name):
		return name + offSuffix
	}
	return name
}

// Disabled indica si está desactivado: su jar sigue en la carpeta, pero el servidor no lo carga. Lo dice el nombre
// del archivo y nada más, así que no se puede desajustar.
func (e Entry) Disabled() bool { return isOff(e.File) }

// turn es la misma anotación, activada o desactivada.
func (e Entry) turn(on bool) Entry {
	e.File = turned(e.File, on)
	return e
}

// readEntries lee lo anotado para la carpeta de t.
func readEntries(root *os.Root, t Target) ([]Entry, error) {
	var raw []json.RawMessage
	if _, err := server.ReadSection(root, keyContent, &raw); err != nil {
		return nil, err
	}
	list, files := []Entry{}, map[string]bool{}
	for _, one := range raw[:min(len(raw), maxEntries)] {
		var e Entry
		if json.Unmarshal(one, &e) != nil || !e.valid(t.Dir) || files[fold(e.File)] {
			continue
		}
		files[fold(e.File)] = true
		e.Slug = tidy(e.Slug)
		e.Dependencies = slices.DeleteFunc(e.Dependencies[:min(len(e.Dependencies), maxDeps)], func(d Dependency) bool { return !ValidID(d.ID) })
		for i := range e.Dependencies {
			e.Dependencies[i].Name = tidy(e.Dependencies[i].Name)
		}
		list = append(list, e)
	}
	return list, nil
}

// ReadPack lee el modpack instalado; nil si no hay.
func ReadPack(root *os.Root) (*Pack, error) {
	var p Pack
	found, err := server.ReadSection(root, keyModpack, &p)
	if err != nil || !found {
		return nil, err
	}
	p.Name, p.Version = tidy(p.Name), tidy(p.Version)
	p.LeftOut = p.LeftOut[:min(len(p.LeftOut), maxEntries)]
	for i, x := range p.LeftOut { // el juego puede escribir este archivo
		p.LeftOut[i] = LeftOut{tidy(x.Name), tidy(x.File), tidy(x.Why), tidy(x.Source), tidy(x.ID)}
	}
	return &p, nil
}

// fold iguala nombres que en Windows y macOS son el mismo archivo.
func fold(name string) string { return strings.ToLower(name) }

// sums son las huellas de un archivo.
type sums struct {
	sha512, sha1 string
	size         int64
}

func hashFile(root *os.Root, name string) (sums, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return sums{}, err
	}
	defer f.Close()
	a, b := sha512.New(), sha1.New() //nolint:gosec // ver el import
	n, err := io.Copy(io.MultiWriter(a, b), f)
	if err != nil {
		return sums{}, err
	}
	text := func(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }
	return sums{text(a), text(b), n}, nil
}

// jarFiles lista los jar de una carpeta de la instancia, también los desactivados, sin seguir enlaces.
func jarFiles(root *os.Root, dir string) ([]fs.FileInfo, error) {
	items, err := archive.ReadDir(root, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(i fs.FileInfo) bool { return !i.Mode().IsRegular() || !isJar(i.Name()) && !isOff(i.Name()) }), nil
}

// localID identifica un jar que no es de ninguna tienda por su nombre, el mismo activado que desactivado.
func localID(file string) string { return exactID(turned(file, true)) }

func exactID(file string) string {
	sum := sha256.Sum256([]byte(fold(path.Base(file))))
	return "local-" + hex.EncodeToString(sum[:8])
}

// plain reduce un nombre a letras y números para comparar los de sitios distintos.
func plain(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(name))
}

// is indica si dos nombres son el mismo. Uno sin letras ni números no se parece a ninguno.
func is(a, b string) bool { return plain(a) != "" && plain(a) == plain(b) }

// covers indica si una anotación es ese contenido, aunque venga de otra tienda.
func (e Entry) covers(source, id string, names ...string) bool {
	if e.Source == source && e.ID == id {
		return true
	}
	own := append([]string{e.Name, e.Slug}, e.Declares...)
	return slices.ContainsFunc(own, func(mine string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return is(mine, name) })
	})
}

// trim limita una lista para que el archivo no crezca sin medida. Conserva la versión del servidor.
func trim(list []string, keep string) []string {
	if len(list) <= maxVersion {
		return append([]string{}, list...)
	}
	out := slices.Clone(list[len(list)-maxVersion:])
	if keep != "" && slices.Contains(list, keep) && !slices.Contains(out, keep) {
		out[0] = keep
	}
	return out
}

func writeAll(root *os.Root, entries []Entry, pack Pack) error {
	return server.WriteSections(root, map[string]any{keyContent: entries, keyModpack: pack})
}
