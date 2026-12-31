package content

import (
	"cmp"
	"context"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Gravedad de un hallazgo.
const (
	Warn = "warn"
	Bad  = "bad"
)

// Fix es lo que arreglaría un hallazgo con un botón.
type Fix struct {
	// Action es install, update, remove o enable.
	Action string `json:"action"`
	Source string `json:"source"`
	ID     string `json:"id"`
}

// Finding es un problema de lo instalado, con cómo arreglarlo.
type Finding struct {
	ID       string            `json:"id"`
	Severity string            `json:"severity"`
	Code     string            `json:"code"`
	Title    string            `json:"title"`
	Detail   string            `json:"detail"`
	Fix      string            `json:"fix"`
	Params   map[string]string `json:"params,omitempty"`
	Action   *Fix              `json:"action,omitempty"`
	Items    []string          `json:"items"`
}

// auditor acumula hallazgos.
type auditor struct {
	t     Target
	items []Item
	list  []Finding
	// ids y names son lo instalado, para no recorrerlo entero por cada dependencia.
	ids   map[string]bool
	names map[string]bool
	// left son los mods de cliente que el modpack dejó fuera, como tienda/id.
	left map[string]bool
}

func newAuditor(t Target, items []Item) *auditor {
	a := &auditor{t: t, items: items, list: []Finding{}, ids: map[string]bool{}, names: map[string]bool{}, left: map[string]bool{}}
	for _, i := range items {
		if i.Missing || i.Disabled() {
			continue
		}
		a.ids[i.Source+"/"+i.ID] = true
		for _, name := range slices.Concat([]string{i.Name, i.Slug}, i.Declares, i.jar.Bundled) {
			a.names[plain(name)] = true
		}
	}
	return a
}

func (a *auditor) add(f Finding, items ...Item) {
	for _, i := range items {
		f.Items = append(f.Items, i.File)
	}
	if f.Items == nil {
		f.Items = []string{}
	}
	a.list = append(a.list, f)
}

func removing(i Item) *Fix { return &Fix{ActionRemove, i.Source, i.ID} }

// Audit revisa lo instalado sin encender nada: duplicados, mods de cliente, dependencias que
// faltan, archivos para otro servidor, dañados o cambiados. No usa la red.
func (s *Service) Audit(ctx context.Context, dir string) ([]Finding, error) {
	root, t, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	items, err := s.scan(ctx, root, t)
	if err != nil {
		return nil, err
	}
	pack, err := ReadPack(root)
	if err != nil {
		return nil, fault.Conflict("%v", err)
	}
	a := newAuditor(t, items)
	if pack != nil {
		a.manual(pack.Manual)
		for _, x := range pack.LeftOut {
			a.left[x.Source+"/"+x.ID] = true
		}
	}
	for _, i := range items {
		if !i.Managed || i.Missing {
			continue
		}
		c, err := s.inspect(ctx, root, i.File, t, true)
		if err != nil {
			return nil, files.Explain(err)
		}
		if c.sums.sha512 != i.SHA512 {
			a.add(Finding{ID: "changed:" + i.ID, Severity: Warn, Code: "changed_file", Title: "«" + i.Name + "» cambió desde que se instaló",
				Detail: "El archivo ya no es el que descargó Colmena. Algunos plugins se actualizan solos; si no lo esperabas, desconfía.",
				Fix:    "Quítalo e instálalo otra vez desde la tienda.", Params: map[string]string{"name": i.Name}}, i)
		}
	}
	for _, i := range items {
		a.file(i)
	}
	a.duplicates()
	a.dependencies()
	a.incompatible()
	if err := a.known(); err != nil {
		return nil, err
	}
	if err := a.misplaced(func(dir string) (int, error) { return activeJars(root, dir) }); err != nil {
		return nil, files.Explain(err)
	}
	slices.SortStableFunc(a.list, func(x, y Finding) int { return cmp.Compare(rank(x.Severity), rank(y.Severity)) })
	return a.list, nil
}

func activeJars(root *os.Root, dir string) (n int, err error) {
	list, err := jarFiles(root, dir)
	for _, i := range list {
		if isJar(i.Name()) {
			n++
		}
	}
	return n, err
}

func rank(severity string) int {
	if severity == Bad {
		return 0
	}
	return 1
}

// file mira un jar por su cuenta.
func (a *auditor) file(i Item) {
	if i.Missing {
		fix := &Fix{ActionRemove, i.Source, i.ID}
		a.add(Finding{ID: "missing:" + i.ID, Severity: Bad, Code: "missing_file", Title: "Falta el archivo de «" + i.Name + "»",
			Detail: "Está anotado como instalado, pero alguien borró o movió su jar.", Fix: "Quítalo de la lista e instálalo otra vez si lo quieres.",
			Params: map[string]string{"name": i.Name}, Action: fix}, i)
		return
	}
	if i.Disabled() {
		return // el servidor no lo carga: que no sirva da igual
	}
	d, ok := i.jar.For(a.t)
	switch {
	case !ok && i.jar.supports(a.t):
	case !ok && len(i.jar.Descriptors) == 0:
		a.add(Finding{ID: "unknown:" + i.ID, Severity: Bad, Code: "not_recognized", Title: "«" + i.Name + "» no parece un plugin ni un mod",
			Detail: "El archivo está dañado o es de otra cosa: el servidor lo ignorará o dará un error.", Fix: "Quítalo y descárgalo de nuevo de su página oficial.",
			Params: map[string]string{"name": i.Name}, Action: removing(i)}, i)
	case !ok:
		loaders := i.jar.Loaders()
		a.add(Finding{ID: "loader:" + i.ID, Severity: Bad, Code: "wrong_loader", Title: "«" + i.Name + "» no es para " + a.t.Name(),
			Detail: "Está hecho para " + joinAnd(loaders) + ".", Fix: "Quítalo y busca en la tienda la versión para tu servidor.",
			Params: map[string]string{"name": i.Name, "target": a.t.Name(), "loaders": strings.Join(loaders, "\n")}, Action: removing(i)}, i)
	case d.ClientOnly:
		a.add(Finding{ID: "client:" + i.ID, Severity: Warn, Code: "client_only", Title: "«" + i.Name + "» es solo para el cliente",
			Detail: "Su propio archivo dice que no se usa en servidores: aquí no hace nada.", Fix: "Quítalo; tus jugadores lo instalan en su juego.",
			Params: map[string]string{"name": i.Name, "source": "file"}, Action: removing(i)}, i)
	case i.Side.Server == SupportUnsupported:
		a.add(Finding{ID: "client:" + i.ID, Severity: Bad, Code: "client_only", Title: "«" + i.Name + "» es solo para el cliente",
			Detail: "Su tienda dice que no funciona en servidores y puede impedir que arranque.", Fix: "Quítalo; tus jugadores lo instalan en su juego.",
			Params: map[string]string{"name": i.Name, "source": "store"}, Action: removing(i)}, i)
	}
	a.version(i, d)
}

func (a *auditor) version(i Item, d Descriptor) {
	update := &Fix{ActionUpdate, i.Source, i.ID}
	if d.API != "" && versions.IsRelease(d.API) && versions.Compare(d.API, a.t.MCVersion) > 0 {
		a.add(Finding{ID: "version:" + i.ID, Severity: Bad, Code: "wrong_version", Title: "«" + i.Name + "» es para un Minecraft más nuevo",
			Detail: "Pide la versión " + d.API + " o posterior y este servidor es " + a.t.MCVersion + ": no se cargará.", Fix: "Instala una versión anterior del plugin o actualiza el servidor.",
			Params: map[string]string{"name": i.Name, "kind": "api", "need": d.API, "have": a.t.MCVersion}, Action: a.replacing(i, update)}, i)
		return
	}
	if len(i.MCVersions) > 0 && !a.t.Matches(i.MCVersions) {
		shown := i.MCVersions
		params := map[string]string{"name": i.Name, "kind": "listed", "have": a.t.MCVersion}
		if len(shown) > 4 {
			shown = shown[len(shown)-4:]
			params["truncated"] = "true"
		}
		params["versions"] = strings.Join(shown, "\n")
		a.add(Finding{ID: "version:" + i.ID, Severity: Warn, Code: "wrong_version", Title: "«" + i.Name + "» no dice que funcione con " + a.t.MCVersion,
			Detail: "Se publicó para " + shortList(i.MCVersions) + ". Puede funcionar, pero es la primera sospecha si algo falla.", Fix: "Actualízalo desde la tienda.",
			Params: params, Action: update}, i)
	}
}

// replacing propone cambiar algo por la versión que sirva para el servidor, si salió de una tienda; si no,
// quitarlo.
func (a *auditor) replacing(i Item, update *Fix) *Fix {
	if i.Managed && i.Source != Local && i.Source != Bundled && !a.t.Matches(i.MCVersions) {
		return update
	}
	return removing(i)
}

func shortList(list []string) string {
	const shown = 4
	if len(list) > shown {
		return "…, " + joinAnd(list[len(list)-shown:])
	}
	return joinAnd(list)
}

func (a *auditor) duplicates() {
	groups, order := map[string][]Item{}, []string{}
	for _, i := range a.items {
		key := plain(i.Name)
		if len(i.Declares) > 0 {
			key = plain(i.Declares[0])
		}
		if i.Missing || i.Disabled() || key == "" {
			continue
		}
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], i)
	}
	for _, key := range order {
		if group := groups[key]; len(group) > 1 {
			a.add(Finding{ID: "dup:" + key, Severity: Bad, Code: "duplicate", Title: "«" + group[0].Name + "» está " + times(len(group)),
				Detail: "Dos archivos del mismo plugin o mod suelen impedir que el servidor arranque.", Fix: "Deja solo el más nuevo y quita los demás.",
				Params: map[string]string{"name": group[0].Name, "count": strconv.Itoa(len(group))},
				Action: removing(oldest(group))}, group...)
		}
	}
}

// oldest es el que sobra de un grupo repetido: el de fecha más vieja en su tienda o, si no se sabe, en el disco.
func oldest(group []Item) Item {
	return slices.MinFunc(group, func(a, b Item) int {
		if a.Published.IsZero() || b.Published.IsZero() {
			return a.InstalledAt.Compare(b.InstalledAt)
		}
		return a.Published.Compare(b.Published)
	})
}

func times(n int) string {
	if n == 2 {
		return "dos veces"
	}
	return "varias veces"
}

// builtin son los nombres que pone el propio servidor o su cargador.
var builtin = []string{
	"minecraft", "java", "fabricloader", "fabric-loader", "quilt_loader", "quilt_base", "forge", "neoforge", "fml", "javafml", "mixinextras",
}

// dependencies busca lo que alguien necesita y no está, según la tienda y según el propio jar.
func (a *auditor) dependencies() {
	type gap struct {
		name   string
		fix    *Fix
		by     []Item
		severe bool
		off    bool // está, pero desactivado
	}
	gaps, order := map[string]*gap{}, []string{}
	miss := func(name string, by Item, fix *Fix, severe bool) {
		key := plain(name)
		g := gaps[key]
		if g == nil {
			g = &gap{name: name}
			gaps[key], order = g, append(order, key)
		}
		if g.fix == nil && fix != nil {
			g.fix, g.name = fix, name
		}
		g.severe = g.severe || severe
		source, id := "", ""
		if fix != nil {
			source, id = fix.Source, fix.ID
		}
		if off, ok := a.resting(source, id, name); ok {
			g.fix, g.off = &Fix{ActionEnable, off.Source, off.ID}, true
		}
		if !slices.ContainsFunc(g.by, func(i Item) bool { return i.File == by.File }) {
			g.by = append(g.by, by)
		}
	}
	for _, i := range a.items {
		if i.Missing || i.Disabled() || i.Side.Server == SupportUnsupported {
			continue
		}
		own, _ := i.jar.For(a.t)
		for _, d := range i.Dependencies {
			clientSide := a.left[i.Source+"/"+d.ID] || named(own.ClientDepends, d.Name)
			if d.Kind == Required && !clientSide && !a.has(i.Source, d.ID, d.Name) {
				miss(d.Name, i, &Fix{ActionInstall, i.Source, d.ID}, true)
			}
		}
		for _, id := range own.Depends {
			if !slices.Contains(builtin, strings.ToLower(id)) && !a.has("", "", id) && !named(i.jar.Bundled, id) && !named(own.Provides, id) {
				if fabricAPIPart(a.t, id) { // son muchos trozos de lo mismo, y sin ellos el servidor no arranca
					miss(fabricAPIName, i, &Fix{ActionInstall, fabricAPIStore, fabricAPIID}, true)
					continue
				}
				// Un mod puede cubrir a otro de formas que aquí no se ven: eso solo se avisa.
				miss(id, i, nil, a.t.Kind == Plugin)
			}
		}
	}
	for _, key := range order {
		g := gaps[key]
		f := Finding{ID: "dep:" + key, Severity: Warn, Code: "missing_dependency", Title: "Falta «" + g.name + "»", Action: g.fix, Fix: "Búscalo en la tienda e instálalo."}
		var names, rawNames []string
		for _, i := range g.by {
			names = append(names, "«"+i.Name+"»")
			rawNames = append(rawNames, i.Name)
		}
		limit := min(len(names), 5)
		f.Detail = "Lo necesita " + joinAnd(names[:limit]) + "."
		f.Params = map[string]string{"name": g.name, "by": strings.Join(rawNames[:limit], "\n")}
		if g.off {
			f.Detail, f.Fix, f.Params["disabled"] = f.Detail+" Está instalado, pero desactivado.", "Actívalo.", "true"
		}
		if g.severe {
			f.Severity = Bad
		}
		a.add(f, g.by...)
	}
}

func named(list []string, name string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return is(x, name) })
}

// has indica si algo instalado, o lo que lleva dentro, cubre una dependencia.
func (a *auditor) has(source, id, name string) bool {
	key := plain(name)
	return a.ids[source+"/"+id] || key != "" && a.names[key]
}

// resting busca entre lo desactivado algo que cubra una dependencia.
func (a *auditor) resting(source, id, name string) (Item, bool) {
	i := slices.IndexFunc(a.items, func(i Item) bool { return i.Disabled() && !i.Missing && i.covers(source, id, name) })
	if i < 0 {
		return Item{}, false
	}
	return a.items[i], true
}

func (a *auditor) incompatible() {
	for _, i := range a.items {
		for _, d := range i.Dependencies {
			if d.Kind != Incompatible || i.Missing || i.Disabled() || !a.ids[i.Source+"/"+d.ID] {
				continue
			}
			for _, o := range a.items {
				if o.Source == i.Source && o.ID == d.ID && !o.Missing && !o.Disabled() && (d.VersionID == "" || d.VersionID == o.VersionID) {
					a.add(Finding{ID: "clash:" + i.ID + ":" + o.ID, Severity: Bad, Code: "incompatible", Title: "«" + i.Name + "» no funciona junto a «" + o.Name + "»",
						Detail: "Lo dice el autor de «" + i.Name + "».", Fix: "Quita uno de los dos.",
						Params: map[string]string{"name": i.Name, "other": o.Name}, Action: removing(i)}, i, o)
				}
			}
		}
	}
}

// misplaced avisa de los jar que están en la carpeta de la otra clase de servidor.
func (a *auditor) misplaced(count func(dir string) (int, error)) error {
	other, what := modsDir, "mods"
	if a.t.Dir == modsDir {
		other, what = pluginsDir, "plugins"
	}
	n, err := count(other)
	if n > 0 {
		a.add(Finding{ID: "folder:" + other, Severity: Warn, Code: "wrong_folder", Title: "Hay archivos en «" + other + "» que no se usan",
			Detail: a.t.Name() + " no carga " + what + ": solo mira la carpeta «" + a.t.Dir + "».", Fix: "Busca su equivalente en la tienda o crea otro servidor para ellos.",
			Params: map[string]string{"other": other, "what": what, "target": a.t.Name(), "dir": a.t.Dir}})
	}
	return err
}

// manual recuerda lo que hay que descargar a mano para completar un modpack.
func (a *auditor) manual(list []ManualFile) {
	for _, m := range list[:min(len(list), maxEntries)] {
		there := slices.ContainsFunc(a.items, func(i Item) bool {
			return !i.Missing && (m.SHA1 != "" && i.SHA1 == m.SHA1 || fold(path.Base(turned(i.File, true))) == fold(m.File))
		})
		if !there {
			page := tidy(m.URL)
			url := page
			if !strings.HasPrefix(page, "https://") {
				page, url = "su página oficial", ""
			}
			name := tidy(m.Name)
			params := map[string]string{"name": name}
			if url != "" {
				params["page"] = url
			}
			a.add(Finding{ID: "manual:" + plain(m.File), Severity: Bad, Code: "manual_download", Title: "Falta «" + name + "» del modpack",
				Detail: "Su autor no deja que lo descargue un programa.", Fix: "Bájalo de " + page + " y súbelo aquí.", Params: params})
		}
	}
}
