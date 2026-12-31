package modpack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	modrinthIndex  = "modrinth.index.json"
	curseManifest  = "manifest.json"
	creatorFile    = "variables.txt" // lo deja ServerPackCreator
	maxIndex       = 4 << 20
	maxCreator     = 64 << 10
	maxFiles       = 5000
	maxMirrors     = 50 // direcciones de un archivo
	maxEntries     = 50_000
	maxContents    = 16 << 30
	maxDownload    = 1 << 30
	maxScripts     = 50
	maxScriptText  = 20 << 10
	maxText        = 200
	maxOrigins     = 6 // repositorios que se nombran en un aviso
	formatModrinth = "modrinth"
	formatCurse    = "curseforge"
	formatFiles    = "files"
)

// download es un archivo que el pack pide bajar.
type download struct {
	path, url, algorithm, sum string
	size                      int64
}

// parsed es un pack leído y comprobado, pero no instalado.
type parsed struct {
	format, name, version      string
	software, mc, loader       string
	files                      []download
	hosts                      []string
	manual                     []content.ManualFile
	mods                       []content.PackMod // los que trae, también los que no se instalan, cada uno en su grupo
	hints                      []content.PackMod // en un paquete para servidores, los del pack normal
	fromServerPack             bool              // es el paquete para servidores que publica el autor del modpack
	jars                       int64             // lo que ocupan los mods que van dentro del zip
	bundled                    []string          // esos mismos mods, por dónde se instalan
	folders                    []string          // carpetas del zip que se copian encima, en orden; "" es la raíz
	scripts                    []Script
	ignored                    []string
	warnings                   []string
	extracted                  int64 // lo que ocupa descomprimido, según el propio zip
	source, project, versionID string
}

// Script es un programa o guion que trae un pack.
type Script struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Text es el principio de su contenido, vacío si no es texto.
	Text string `json:"text"`
	// Truncated indica que hay más de lo que se enseña.
	Truncated bool `json:"truncated"`
	// Keepable indica que se puede conservar: solo si se enseña entero, tal como es.
	Keepable bool `json:"keepable"`
}

func invalid(format string, args ...any) error { return fault.Invalid("file", format, args...) }

// tidy limpia un texto ajeno para enseñarlo.
func tidy(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > maxText {
		s = string([]rune(s)[:maxText])
	}
	return s
}

// listing es lo que se ve de un zip sin extraerlo.
type listing struct {
	names   []string
	indexes map[string][]byte
	size    int64
}

// visitZip recorre un zip con las defensas de archive y sin escribir nada.
func visitZip(ctx context.Context, root *os.Root, name string, visit func(e archive.Entry, name string, r io.Reader) error) error {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = archive.Extract(ctx, root, ".", archive.Zip, f, info.Size(), archive.Limits{Entries: maxEntries, Bytes: maxContents}, safepath.Clean, nil,
		func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
			if e.Dir {
				return r, true, nil
			}
			return r, true, visit(e, name, r)
		})
	return err
}

func list(ctx context.Context, root *os.Root, name string) (listing, error) {
	l := listing{indexes: map[string][]byte{}}
	err := visitZip(ctx, root, name, func(e archive.Entry, name string, r io.Reader) error {
		l.names = append(l.names, name)
		if l.size += e.Size; l.size > maxContents {
			return fault.TooLarge("el modpack ocupa demasiado descomprimido")
		}
		key, limit := name, int64(maxIndex)
		if path.Base(name) == creatorFile && strings.Count(name, "/") <= 1 {
			key, limit = creatorFile, maxCreator
		}
		if key != modrinthIndex && key != curseManifest && key != creatorFile {
			return nil
		}
		if l.indexes[key] != nil {
			return invalid("el modpack trae dos veces %s", key)
		}
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		if int64(len(data)) > limit {
			return fault.TooLarge("el índice del modpack es demasiado grande")
		}
		l.indexes[key] = append([]byte{}, data...)
		return err
	})
	return l, err
}

// parse lee un pack. files se queda sin resolver en los de CurseForge: refs son sus números. forServer
// indica que es el paquete para servidores de un autor: si trae los mods, un índice que quede dentro
// no cuenta.
func parse(ctx context.Context, root *os.Root, name string, forServer bool) (p parsed, refs []int, err error) {
	l, err := list(ctx, root, name)
	if err != nil {
		return parsed{}, nil, err
	}
	ready := false
	if forServer {
		p, err = parseFiles(l)
		ready = err == nil
	}
	switch {
	case ready:
	case l.indexes[modrinthIndex] != nil:
		p, err = parseModrinth(l.indexes[modrinthIndex])
	case l.indexes[curseManifest] != nil && json.Valid(l.indexes[curseManifest]) && strings.Contains(string(l.indexes[curseManifest]), "minecraftModpack"):
		p, refs, err = parseCurse(l.indexes[curseManifest])
	default:
		p, err = parseFiles(l)
	}
	if err != nil {
		return parsed{}, nil, err
	}
	p.name, p.version, p.extracted = tidy(p.name), tidy(p.version), l.size
	return p, refs, p.survey(ctx, root, name)
}

// place dice dónde iría una entrada del zip dentro de la instancia, y si va a algún sitio.
func (p *parsed) place(name string) (target string, folder int, ok bool) {
	for i, dir := range p.folders {
		if dir == "" {
			return name, i, true
		}
		if rest, found := strings.CutPrefix(name, dir+"/"); found {
			return rest, i, true
		}
	}
	return "", 0, false
}

// survey apunta los guiones que trae y lo que no se va a instalar.
func (p *parsed) survey(ctx context.Context, root *os.Root, name string) error {
	for _, f := range p.files {
		switch classify(f.path) {
		case script:
			p.scripts = append(p.scripts, Script{Path: f.path, Size: f.size})
		case ignored, settings:
			p.ignored = append(p.ignored, f.path)
		case keep:
		}
	}
	err := visitZip(ctx, root, name, func(e archive.Entry, name string, r io.Reader) error {
		target, _, ok := p.place(name)
		if !ok || e.Special {
			return nil
		}
		what := classify(target)
		if what == keep && content.IsMod(target) {
			p.jars += e.Size
		}
		head := make([]byte, 2)
		n := 0
		if what == keep && path.Ext(target) == "" { // un guion no siempre lleva extensión
			n, _ = io.ReadFull(r, head)
			if string(head[:n]) == "#!" {
				what = script
			}
		}
		switch what {
		case ignored:
			if len(p.ignored) < maxFiles {
				p.ignored = append(p.ignored, target)
			}
		case script:
			if len(p.scripts) >= maxScripts {
				return invalid("el modpack trae más de %d programas o guiones: eso no es normal", maxScripts)
			}
			data, err := io.ReadAll(io.LimitReader(r, maxScriptText+1))
			if err != nil {
				return err
			}
			p.scripts = append(p.scripts, newScript(target, e.Size, append(head[:n:n], data...)))
		case keep, settings:
		}
		return nil
	})
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, s := range p.scripts {
		if seen[strings.ToLower(s.Path)] { // ¿cuál se enseñaría y cuál quedaría?
			return invalid("el modpack trae dos versiones distintas de «%s»", tidy(s.Path))
		}
		seen[strings.ToLower(s.Path)] = true
	}
	return nil
}

func newScript(name string, size int64, data []byte) Script {
	s := Script{Path: name, Size: size, Truncated: len(data) > maxScriptText}
	data = data[:min(len(data), maxScriptText)]
	if text := strings.ToValidUTF8(string(data), ""); len(data)-len(text) < utf8.UTFMax && !strings.ContainsRune(text, 0) {
		s.Text = text
	}
	s.Keepable = s.Text != "" && len(s.Text) == len(data) && !s.Truncated && !misleading(s.Text)
	return s
}

type modrinthPack struct {
	Format       int               `json:"formatVersion"`
	Game         string            `json:"game"`
	Version      string            `json:"versionId"`
	Name         string            `json:"name"`
	Dependencies map[string]string `json:"dependencies"`
	Files        indexFiles        `json:"files"`
}

type indexFile struct {
	Path   string `json:"path"`
	Hashes struct {
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
	Env *struct {
		Client string `json:"client"`
		Server string `json:"server"`
	} `json:"env"`
	Downloads mirrors `json:"downloads"`
	Size      int64   `json:"fileSize"`
}

type (
	indexFiles []indexFile
	mirrors    []string
)

func (l *indexFiles) UnmarshalJSON(data []byte) (err error) {
	*l, err = atMost[indexFile](data, maxFiles)
	return err
}

func (l *mirrors) UnmarshalJSON(data []byte) (err error) {
	*l, err = atMost[string](data, maxMirrors)
	return err
}

// atMost lee una lista y para en cuanto pasa de limit: unos KB comprimidos con millones de «{}» ocuparían cientos de MB si
// se contaran después de leerlos.
func atMost[T any](data []byte, limit int) ([]T, error) {
	var out []T
	dec := json.NewDecoder(bytes.NewReader(data))
	if start, err := dec.Token(); err != nil || start == nil { // «null» es como si no estuviera
		return nil, err
	} else if start != json.Delim('[') {
		return nil, invalid("el índice del modpack no es válido")
	}
	for dec.More() {
		if len(out) == limit {
			return nil, fault.TooLarge("el índice del modpack trae una lista de más de %d elementos", limit)
		}
		var x T
		if err := dec.Decode(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// packHosts son los únicos sitios desde los que el formato .mrpack permite descargar.
var packHosts = []string{"cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com"}

var packLoaders = map[string]string{
	"fabric-loader": versions.Fabric, "quilt-loader": versions.Quilt, "forge": versions.Forge, "neoforge": versions.NeoForge,
}

var sha512Pattern = regexp.MustCompile(`^[0-9a-f]{128}$`)

func parseModrinth(data []byte) (parsed, error) {
	var in modrinthPack
	if err := json.Unmarshal(data, &in); fault.Is(err, fault.KindTooLarge) {
		return parsed{}, err
	} else if err != nil {
		return parsed{}, invalid("el índice del modpack no es válido")
	}
	if in.Format != 1 || in.Game != "minecraft" {
		return parsed{}, invalid("ese modpack usa un formato que Colmena no conoce")
	}
	p := parsed{format: formatModrinth, name: in.Name, version: in.Version, mc: in.Dependencies["minecraft"], hosts: packHosts,
		folders: []string{"overrides", "server-overrides"}}
	for _, key := range slices.Sorted(maps.Keys(packLoaders)) {
		if v := in.Dependencies[key]; v != "" {
			if p.software != "" {
				return parsed{}, invalid("el modpack pide dos cargadores de mods a la vez")
			}
			p.software, p.loader = packLoaders[key], v
		}
	}
	if err := p.checkServer(); err != nil {
		return parsed{}, err
	}
	for _, f := range in.Files {
		// Se comprueba todo, también lo que no se va a instalar: un pack con trampas se rechaza entero.
		name, err := safepath.Clean(f.Path)
		if err != nil || name == "." {
			return parsed{}, invalid("el modpack tiene una ruta no permitida (%q)", tidy(f.Path))
		}
		if !sha512Pattern.MatchString(f.Hashes.SHA512) {
			return parsed{}, invalid("«%s» no trae su huella SHA-512", tidy(name))
		}
		address, err := pickURL(f.Downloads)
		if err != nil {
			return parsed{}, invalid("«%s» se descarga de un sitio que no se permite", tidy(name))
		}
		m := content.PackMod{File: name, Sum: f.Hashes.SHA512, Why: content.WhyPack}
		if f.Env != nil {
			m.Side = content.Side{Client: support(f.Env.Client), Server: support(f.Env.Server)}
		}
		clientOnly := m.Side.Server == content.SupportUnsupported
		if clientOnly {
			m.Group = content.ClientSide
		}
		if clientOnly || content.IsMod(name) {
			p.mods = append(p.mods, m)
		}
		// Un mod de cliente se apunta por si resulta que otro lo necesita; lo demás del cliente, no.
		if clientOnly && (!content.IsMod(name) || f.Size <= 0 || f.Size > maxDownload) {
			continue
		}
		if f.Size <= 0 || f.Size > maxDownload { // con esto se mira si cabe en el disco
			return parsed{}, invalid("«%s» no dice cuánto ocupa, o es demasiado", tidy(name))
		}
		p.files = append(p.files, download{name, address, "sha512", f.Hashes.SHA512, f.Size})
	}
	return p, p.checkFiles()
}

func support(s string) content.Support {
	switch x := content.Support(s); x {
	case content.SupportRequired, content.SupportOptional, content.SupportUnsupported:
		return x
	}
	return ""
}

// pickURL elige la primera dirección. Todas tienen que ser de sitios permitidos.
func pickURL(list []string) (string, error) {
	for _, address := range list {
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains(packHosts, u.Host) {
			return "", invalid("dirección no permitida")
		}
	}
	if len(list) == 0 {
		return "", invalid("sin dirección")
	}
	return list[0], nil
}

// outside dice de qué repositorio sale una descarga que no es de la tienda, vacío si es de ella.
func (d download) outside() string {
	u, err := url.Parse(d.url)
	if err != nil {
		return ""
	}
	host := u.Host
	switch host {
	case "raw.githubusercontent.com":
		host = "github.com"
	case "github.com", "gitlab.com":
	default:
		return ""
	}
	// Se limpia para que «famoso/../otro» no se lea como del primero.
	parts := strings.SplitN(strings.TrimPrefix(path.Clean("/"+u.Path), "/"), "/", 3)
	return tidy(host + "/" + strings.Join(parts[:min(len(parts), 2)], "/"))
}

// unchecked avisa de lo que se va a instalar sin que ninguna tienda lo haya publicado.
func (p *parsed) unchecked() []string {
	var out, from []string
	n := 0
	for _, f := range p.files {
		if origin := f.outside(); origin != "" && !p.leaves(f.path) {
			n++
			from = append(from, origin)
		}
	}
	if n > 0 {
		slices.Sort(from)
		from = slices.Compact(from)
		list := strings.Join(from[:min(len(from), maxOrigins)], ", ")
		if more := len(from) - maxOrigins; more > 0 {
			list += fmt.Sprintf(" y %d sitios más", more)
		}
		out = append(out, plural(n, "1 archivo se descarga", "%d archivos se descargan")+" de GitHub o GitLab, no de una tienda de mods: "+list+
			". La huella la pone el propio modpack, así que no dice de quién son: instálalo solo si te fías de su autor.")
	}
	n = 0
	for _, name := range p.bundled {
		if !p.leaves(name) {
			n++
		}
	}
	if n > 0 {
		out = append(out, plural(n, "1 mod viene", "%d mods vienen")+" dentro del modpack, sin descargarse de una tienda: Colmena no comprueba si son los originales.")
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// checkFiles mira el conjunto de lo que se descarga.
func (p *parsed) checkFiles() error {
	seen, total := map[string]bool{}, int64(0)
	for _, f := range p.files {
		if total += f.size; total > maxContents {
			return fault.TooLarge("el modpack descarga más de %d GB", maxContents>>30)
		}
		key := strings.ToLower(f.path)
		if seen[key] {
			return invalid("el modpack repite el archivo «%s»", tidy(f.path))
		}
		seen[key] = true
	}
	return nil
}

var loaderPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,40}$`)

func (p *parsed) checkServer() error {
	switch {
	case !versions.IsRelease(p.mc):
		return invalid("el modpack es para «%s», que no es una versión publicada de Minecraft", tidy(p.mc))
	case p.software == "":
		return invalid("el modpack no usa Fabric, Quilt, Forge ni NeoForge: no hay mods que instalar en el servidor")
	case !loaderPattern.MatchString(p.loader):
		return invalid("la versión del cargador de mods no es válida")
	}
	return nil
}

type cursePack struct {
	Minecraft struct {
		Version string `json:"version"`
		Loaders []struct {
			ID      string `json:"id"`
			Primary bool   `json:"primary"`
		} `json:"modLoaders"`
	} `json:"minecraft"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Files   []struct {
		File     int   `json:"fileID"`
		Required *bool `json:"required"`
	} `json:"files"`
	Overrides string `json:"overrides"`
}

func parseCurse(data []byte) (parsed, []int, error) {
	var in cursePack
	if err := json.Unmarshal(data, &in); err != nil {
		return parsed{}, nil, invalid("el manifest.json del modpack no es válido")
	}
	if len(in.Files) > maxFiles {
		return parsed{}, nil, fault.TooLarge("el modpack pide más de %d archivos", maxFiles)
	}
	p := parsed{format: formatCurse, name: in.Name, version: in.Version, mc: in.Minecraft.Version, folders: []string{"overrides"}}
	if in.Overrides != "" {
		dir, err := safepath.Clean(in.Overrides)
		if err != nil || dir == "." {
			return parsed{}, nil, invalid("el modpack tiene una ruta no permitida (%q)", tidy(in.Overrides))
		}
		p.folders = []string{dir}
	}
	for _, l := range in.Minecraft.Loaders {
		software, version, _ := strings.Cut(l.ID, "-")
		if p.software == "" || l.Primary {
			p.software, p.loader = software, version
		}
	}
	// NeoForge lleva a veces la versión de Minecraft delante: neoforge-1.20.1-47.1.3.
	p.loader = strings.TrimPrefix(p.loader, p.mc+"-")
	if !slices.Contains(slices.Collect(maps.Values(packLoaders)), p.software) {
		p.software = ""
	}
	if err := p.checkServer(); err != nil {
		return parsed{}, nil, err
	}
	var refs []int
	optional := 0
	for _, f := range in.Files {
		if f.Required != nil && !*f.Required {
			optional++
			continue
		}
		refs = append(refs, f.File)
	}
	if optional > 0 {
		p.warnings = append(p.warnings, "El modpack trae mods opcionales que no se instalan; añádelos desde la tienda si los quieres.")
	}
	return p, refs, nil
}

var (
	// Lo que dejan los instaladores en un paquete de servidor, para adivinar qué necesita.
	forgeTrace    = regexp.MustCompile(`(?:^|/)(?:libraries/net/minecraftforge/forge/|forge-)(\d+(?:\.\d+){1,2})-(\d+(?:\.\d+){1,3})[/-]`)
	neoForgeTrace = regexp.MustCompile(`(?:^|/)(?:libraries/net/neoforged/neoforge/|neoforge-)(\d+(?:\.\d+){2,3}(?:-beta)?)[/-]`)
	fabricTrace   = regexp.MustCompile(`(?:^|/)fabric-server-mc\.(\d+(?:\.\d+){1,2})-loader\.(\d+(?:\.\d+){1,3})-`)
	creatorLine   = regexp.MustCompile(`(?m)^(MINECRAFT_VERSION|MODLOADER|MODLOADER_VERSION)="?([0-9A-Za-z.+-]+)"?\s*$`)
)

// parseFiles lee un paquete de servidor: un zip con las carpetas ya preparadas y sin índice. Lo
// que no se pueda adivinar lo tendrá que decir el usuario.
func parseFiles(l listing) (parsed, error) {
	prefix := ""
	hasMods := func(prefix string) bool {
		return slices.ContainsFunc(l.names, func(n string) bool {
			return strings.HasPrefix(n, prefix+"mods/") && strings.HasSuffix(strings.ToLower(n), ".jar")
		})
	}
	if !hasMods("") && len(l.names) > 0 {
		top, _, _ := strings.Cut(l.names[0], "/")
		if prefix = top; slices.ContainsFunc(l.names, func(n string) bool { return !strings.HasPrefix(n, top+"/") }) {
			prefix = ""
		}
	}
	if (prefix == "" && !hasMods("")) || prefix != "" && !hasMods(prefix+"/") {
		return parsed{}, invalid("eso no parece un modpack: no trae modrinth.index.json, ni el manifest.json de CurseForge, ni una carpeta «mods»")
	}
	p := parsed{format: formatFiles, folders: []string{prefix}}
	for _, n := range l.names {
		if m := neoForgeTrace.FindStringSubmatch(n); m != nil {
			p.software, p.loader = versions.NeoForge, m[1]
		} else if m := forgeTrace.FindStringSubmatch(n); m != nil {
			p.software, p.mc, p.loader = versions.Forge, m[1], m[2]
		} else if m := fabricTrace.FindStringSubmatch(n); m != nil {
			p.software, p.mc, p.loader = versions.Fabric, m[1], m[2]
		}
	}
	for _, m := range creatorLine.FindAllStringSubmatch(string(l.indexes[creatorFile]), -1) {
		switch m[1] {
		case "MINECRAFT_VERSION":
			p.mc = m[2]
		case "MODLOADER":
			p.software = strings.ToLower(m[2])
		case "MODLOADER_VERSION":
			p.loader = m[2]
		}
	}
	if p.software == versions.NeoForge && p.mc == "" {
		p.mc = versions.NeoForgeMinecraft(p.loader)
	}
	if p.checkServer() != nil { // a medias no sirve
		p.software, p.mc, p.loader = "", "", ""
	}
	return p, nil
}
