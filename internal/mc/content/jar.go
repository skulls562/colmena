package content

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/mc/versions"
)

const (
	// maxDescriptor es el tamaño de una ficha dentro de un jar; las de verdad ocupan pocos KB.
	maxDescriptor = 256 << 10
	// Los jar que van dentro de otro se leen en memoria, de uno en uno.
	maxNested      = 32 << 20
	maxNestedTotal = 128 << 20
	maxNestedCount = 300
	maxJarEntries  = 200_000
	maxName        = 120
	maxList        = 200
	maxBundled     = 1000
)

// Descriptor es la ficha que un jar trae para un cargador. Un mismo jar puede traer varias.
type Descriptor struct {
	Loaders []string
	// ID es como lo conoce su cargador, y Name, el nombre para personas.
	ID, Name, Version string
	// ClientOnly y ServerOnly indican que solo se usa en ese lado.
	ClientOnly, ServerOnly bool
	// Depends son los ID que necesita, sin los que solo pide en el cliente, que van en ClientDepends.
	Depends, ClientDepends []string
	// Provides son otros ID que también cubre.
	Provides []string
	// API es la versión mínima de Minecraft de un plugin.
	API string
	// Icon es la ruta de su icono dentro del jar.
	Icon string
}

// Jar es lo que un jar dice de sí mismo.
type Jar struct {
	Descriptors []Descriptor
	// Library indica un jar de Forge sin ficha propia, que solo da soporte a otros.
	Library bool
	// Bundled son los ID de lo que lleva dentro.
	Bundled []string
	// Archives son los jar de primer nivel de un zip cualquiera.
	Archives []string
}

// For devuelve la ficha que usaría un servidor.
func (j Jar) For(t Target) (Descriptor, bool) {
	best, found := Descriptor{}, false
	for _, d := range j.Descriptors {
		if t.Accepts(d.Loaders) && (!found || t.rank(d.Loaders) < t.rank(best.Loaders)) {
			best, found = d, true
		}
	}
	return best, found
}

// Loaders son los cargadores para los que trae ficha.
func (j Jar) Loaders() []string {
	out := []string{}
	for _, d := range j.Descriptors {
		for _, l := range d.Loaders {
			if !slices.Contains(out, l) {
				out = append(out, l)
			}
		}
	}
	return out
}

// Inspect lee las fichas de un jar sin fiarse de él: ni se extrae ni se ejecuta nada. mc ayuda a
// interpretar las de NeoForge, que al principio usó las de Forge.
func Inspect(ctx context.Context, root *os.Root, name, mc string) (Jar, error) {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return Jar{}, err
	}
	defer f.Close()
	return inspect(ctx, root, f, info.Size(), mc, true)
}

func inspect(ctx context.Context, root *os.Root, src io.ReaderAt, size int64, mc string, nested bool) (Jar, error) {
	var j Jar
	count, total := 0, int64(0)
	read := map[string]bool{}
	same := func(name string) (string, error) { return name, nil }
	// visit se queda con todas las entradas, así que Extract no escribe nada: solo aporta sus
	// defensas contra índices enormes y archivos dañados.
	visit := func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
		if e.Dir || e.Special {
			return r, true, nil
		}
		if read[name] { // un zip puede repetir una entrada miles de veces
			return r, true, nil
		}
		if parse, ok := descriptors[name]; ok {
			read[name] = true
			data, err := io.ReadAll(io.LimitReader(r, maxDescriptor+1))
			if err != nil {
				return r, true, err
			}
			if len(data) <= maxDescriptor {
				parse(&j, data, mc)
			}
			return r, true, nil
		}
		if !strings.HasSuffix(strings.ToLower(name), ".jar") || !nested {
			return r, true, nil
		}
		if !strings.Contains(name, "/") && len(j.Archives) < maxList {
			j.Archives = append(j.Archives, name)
		}
		dir := path.Dir(name)
		if dir != "META-INF/jars" && dir != "META-INF/jarjar" || count >= maxNestedCount || total >= maxNestedTotal {
			return r, true, nil
		}
		data, err := io.ReadAll(io.LimitReader(r, maxNested+1))
		if err != nil {
			return r, true, err
		}
		read[name], count, total = true, count+1, total+int64(len(data))
		if len(data) <= maxNested {
			if inner, err := inspect(ctx, root, bytes.NewReader(data), int64(len(data)), mc, false); err == nil {
				for _, d := range inner.Descriptors {
					j.Bundled = append(append(j.Bundled, d.ID), d.Provides...)
				}
				j.Bundled = j.Bundled[:min(len(j.Bundled), maxBundled)]
			}
		}
		return r, true, nil
	}
	_, err := archive.Extract(ctx, root, ".", archive.Zip, src, size, archive.Limits{Entries: maxJarEntries}, same, nil, visit)
	return j, err
}

// descriptors son las fichas que se entienden. Una mal escrita se ignora: ya se quejará el juego.
var descriptors = map[string]func(j *Jar, data []byte, mc string){
	"plugin.yml":                  bukkitPlugin,
	"paper-plugin.yml":            paperPlugin,
	"velocity-plugin.json":        velocityPlugin,
	"bungee.yml":                  bungeePlugin,
	"fabric.mod.json":             fabricMod,
	"quilt.mod.json":              quiltMod,
	"META-INF/mods.toml":          forgeMod,
	"META-INF/neoforge.mods.toml": neoForgeMod,
	"mcmod.info":                  oldForgeMod,
	"META-INF/MANIFEST.MF":        manifest,
}

// tidy limpia un texto ajeno para poder guardarlo y enseñarlo.
func tidy(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > maxName {
		s = string([]rune(s)[:maxName])
	}
	return s
}

func (j *Jar) add(d Descriptor) {
	d.ID, d.Version, d.Icon = tidy(d.ID), tidy(d.Version), tidy(strings.TrimLeft(d.Icon, "./"))
	if d.Name = tidy(d.Name); d.Name == "" {
		d.Name = d.ID
	}
	if d.ID == "" || len(j.Descriptors) >= maxList {
		return
	}
	j.Descriptors = append(j.Descriptors, d)
}

// text, table y names leen valores de una ficha sin suponer su forma.
func text(v any) string { s, _ := v.(string); return s }

func table(v any) map[string]any { m, _ := v.(map[string]any); return m }

// tables lee una lista de tablas.
func tables(v any) []map[string]any {
	switch list := v.(type) {
	case []map[string]any:
		return list[:min(len(list), maxList)]
	case []any:
		var out []map[string]any
		for _, x := range list[:min(len(list), maxList)] {
			if m := table(x); m != nil {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

// names lee una lista de nombres: textos, objetos con id o una tabla cuyas claves son los nombres.
func names(v any) []string {
	var out []string
	add := func(s string) {
		if s = tidy(s); s != "" && len(out) < maxList {
			out = append(out, s)
		}
	}
	switch list := v.(type) {
	case string:
		add(list)
	case map[string]any:
		for key := range list {
			add(key)
		}
		slices.Sort(out)
	case []any:
		for _, x := range list {
			if m := table(x); m != nil {
				if optional, _ := m["optional"].(bool); !optional {
					add(text(m["id"]))
				}
				continue
			}
			add(text(x))
		}
	}
	return out
}

// parseYAML lee una ficha como árbol. Volcarla a una estructura compara cada clave con todas las
// demás y anota cada repetida: 40 KB de claves iguales gastaban 4 GB de memoria.
func parseYAML(data []byte) *yaml.Node {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
		return &yaml.Node{}
	}
	return doc.Content[0]
}

// child busca una clave en una tabla. Los alias no se siguen: ninguna ficha de verdad los necesita.
func child(n *yaml.Node, key string) *yaml.Node {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				return n.Content[i+1]
			}
		}
	}
	return &yaml.Node{}
}

// scalars lee un texto suelto o una lista de textos.
func scalars(n *yaml.Node) []string {
	list := n.Content
	switch n.Kind {
	case yaml.ScalarNode:
		list = []*yaml.Node{n}
	case yaml.SequenceNode:
	default:
		return nil
	}
	var out []string
	for _, x := range list {
		if s := tidy(x.Value); x.Kind == yaml.ScalarNode && s != "" && len(out) < maxList {
			out = append(out, s)
		}
	}
	return out
}

func pluginDescriptor(n *yaml.Node, loader string) Descriptor {
	d := Descriptor{
		Loaders: []string{loader}, ID: child(n, "name").Value, Version: child(n, "version").Value, API: tidy(child(n, "api-version").Value),
		Depends: scalars(child(n, "depend")),
	}
	if child(n, "folia-supported").Value == "true" {
		d.Loaders = append(d.Loaders, "folia")
	}
	return d
}

func bukkitPlugin(j *Jar, data []byte, _ string) { j.add(pluginDescriptor(parseYAML(data), "bukkit")) }

func paperPlugin(j *Jar, data []byte, _ string) {
	n := parseYAML(data)
	d := pluginDescriptor(n, "paper")
	servers := child(child(n, "dependencies"), "server")
	for i := 0; servers.Kind == yaml.MappingNode && i+1 < len(servers.Content) && len(d.Depends) < maxList; i += 2 {
		if child(servers.Content[i+1], "required").Value != "false" {
			d.Depends = append(d.Depends, tidy(servers.Content[i].Value))
		}
	}
	slices.Sort(d.Depends)
	j.add(d)
}

func bungeePlugin(j *Jar, data []byte, _ string) {
	n := parseYAML(data)
	j.add(Descriptor{Loaders: []string{"bungeecord"}, ID: child(n, "name").Value, Version: child(n, "version").Value})
}

// parseJSON lee un objeto. Los cargadores toleran saltos de línea dentro de los textos.
func parseJSON(data []byte) map[string]any {
	var v map[string]any
	if json.Unmarshal(data, &v) == nil {
		return v
	}
	plain := bytes.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, data)
	_ = json.Unmarshal(plain, &v) // si tampoco, no hay ficha
	return v
}

func velocityPlugin(j *Jar, data []byte, _ string) {
	v := parseJSON(data)
	j.add(Descriptor{Loaders: []string{"velocity"}, ID: text(v["id"]), Name: text(v["name"]), Version: text(v["version"])})
}

func fabricMod(j *Jar, data []byte, _ string) {
	v := parseJSON(data)
	j.add(Descriptor{
		Loaders: []string{"fabric"}, ID: text(v["id"]), Name: text(v["name"]), Version: text(v["version"]),
		ClientOnly: text(v["environment"]) == "client", ServerOnly: text(v["environment"]) == "server", Depends: names(v["depends"]), Provides: names(v["provides"]),
		Icon: iconPath(v["icon"]),
	})
}

func quiltMod(j *Jar, data []byte, _ string) {
	v := parseJSON(data)
	q := table(v["quilt_loader"])
	j.add(Descriptor{
		Loaders: []string{"quilt"}, ID: text(q["id"]), Name: text(table(q["metadata"])["name"]), Version: text(q["version"]),
		ClientOnly: text(table(v["minecraft"])["environment"]) == "client", Depends: names(q["depends"]), Provides: names(q["provides"]),
		Icon: iconPath(table(q["metadata"])["icon"]),
	})
}

// iconPath lee un icono: una ruta o una tabla de tamaño a ruta, de la que se toma la más pequeña que no se vea borrosa.
func iconPath(v any) string {
	if one := text(v); one != "" {
		return one
	}
	const enough = 64
	best, size := "", 0
	for key, value := range table(v) {
		n, err := strconv.Atoi(key)
		if err != nil || text(value) == "" {
			continue
		}
		if better := size < enough && n > size || n >= enough && n < size; best == "" || better {
			best, size = text(value), n
		}
	}
	return best
}

// neoForgeSplit es desde cuándo NeoForge usa su propia ficha.
const neoForgeSplit = "1.20.5"

func forgeMod(j *Jar, data []byte, mc string) {
	loaders := []string{"forge"}
	if mc != "" && versions.Compare(mc, neoForgeSplit) < 0 {
		loaders = append(loaders, "neoforge")
	}
	tomlMod(j, data, loaders)
}

func neoForgeMod(j *Jar, data []byte, _ string) { tomlMod(j, data, []string{"neoforge"}) }

func tomlMod(j *Jar, data []byte, loaders []string) {
	d := Descriptor{Loaders: loaders}
	for _, t := range parseTOML(data) {
		id := tidy(text(t.values["modId"]))
		switch {
		case t.name == "":
			d.ClientOnly, _ = t.values["clientSideOnly"].(bool)
			d.Icon = cmp.Or(d.Icon, text(t.values["logoFile"]))
		case t.name == "mods" && d.ID == "":
			d.ID, d.Name, d.Version = id, text(t.values["displayName"]), text(t.values["version"])
			d.Icon = cmp.Or(text(t.values["logoFile"]), d.Icon)
			d.provide(names(t.values["provides"])...)
		case t.name == "mods":
			d.provide(append(names(t.values["provides"]), id)...)
		case strings.HasPrefix(t.name, "dependencies."):
			side := strings.ToUpper(text(t.values["side"]))
			if id == "minecraft" && side == "CLIENT" {
				d.ClientOnly = true // solo pide el juego en el cliente
			}
			mandatory, _ := t.values["mandatory"].(bool)
			switch {
			case !mandatory && text(t.values["type"]) != "required":
			case side == "CLIENT" && len(d.ClientDepends) < maxList:
				d.ClientDepends = append(d.ClientDepends, id)
			case side != "CLIENT" && len(d.Depends) < maxList:
				d.Depends = append(d.Depends, id)
			}
		}
	}
	if strings.Contains(d.Version, "${") { // el número de verdad está en el manifiesto del jar
		d.Version = ""
	}
	slices.Sort(d.Depends)
	d.Depends = slices.Compact(d.Depends)
	j.add(d)
}

func (d *Descriptor) provide(ids ...string) {
	for _, id := range ids {
		if id != "" && len(d.Provides) < maxList {
			d.Provides = append(d.Provides, id)
		}
	}
}

// oldForgeMod es la ficha de Forge hasta 1.12: una lista, a veces dentro de un objeto.
func oldForgeMod(j *Jar, data []byte, _ string) {
	var list []map[string]any
	if json.Unmarshal(data, &list) != nil {
		list = tables(parseJSON(data)["modList"])
	}
	if len(list) > 0 {
		j.add(Descriptor{Loaders: []string{"forge"}, ID: text(list[0]["modid"]), Name: text(list[0]["name"])})
	}
}

func manifest(j *Jar, data []byte, _ string) {
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, "FMLModType:") || strings.HasPrefix(line, "FMLCorePlugin:") {
			j.Library = true
		}
	}
}
