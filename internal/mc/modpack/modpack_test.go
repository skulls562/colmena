package modpack

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/curseforge"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/server"
)

var ctx = context.Background()

type entry struct {
	name, body string
	mode       fs.FileMode
}

func zipOf(t testing.TB, items ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, x := range items {
		h := &zip.FileHeader{Name: x.name, Method: zip.Deflate}
		h.SetMode(x.mode | 0o644)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(x.body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func e(name, body string) entry { return entry{name: name, body: body} }

func modJar(t testing.TB, id string) string {
	return string(zipOf(t, e("fabric.mod.json", `{"id":"`+id+`","version":"1"}`)))
}

func sum(body string) string { h := sha512.Sum512([]byte(body)); return hex.EncodeToString(h[:]) }

// web sirve las descargas por dirección.
type web struct {
	mu    sync.Mutex
	files map[string]string
	asked []string
}

func (w *web) Fetch(_ context.Context, root *os.Root, f install.File) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, f.URL)
	body, ok := w.files[f.URL]
	if !ok {
		return errors.New("404")
	}
	if f.Algorithm == "sha512" && sum(body) != f.Sum {
		return errors.New("la huella no coincide")
	}
	if dir := filepath.ToSlash(filepath.Dir(f.Dest)); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return root.WriteFile(f.Dest, []byte(body), 0o600)
}

// store es una tienda con un modpack.
type store struct {
	id       string
	versions []content.Version
	// known y projects son los archivos que reconoce por su huella; con down no contesta.
	known    map[string]content.Version
	projects []content.Project
	down     bool
}

func (s *store) Identify(_ context.Context, sums []string) (map[string]content.Version, error) {
	if s.down {
		return nil, errors.New("sin red")
	}
	out := map[string]content.Version{}
	for _, sum := range sums {
		if v, ok := s.known[sum]; ok {
			out[sum] = v
		}
	}
	return out, nil
}

func (s *store) Info() content.Info {
	return content.Info{ID: s.id, Name: "Tienda", Kinds: []content.Kind{content.Modpack}}
}
func (s *store) Hosts() []string { return []string{"cdn.modrinth.com"} }
func (s *store) Search(context.Context, content.Query) (content.Results, error) {
	return content.Results{}, nil
}
func (s *store) Projects(context.Context, []string) ([]content.Project, error) {
	return s.projects, nil
}
func (s *store) Versions(context.Context, string, content.Target) ([]content.Version, error) {
	return s.versions, nil
}
func (s *store) Version(_ context.Context, _, id string) (content.Version, error) {
	for _, v := range s.versions {
		if v.ID == id {
			return v, nil
		}
	}
	return content.Version{}, fault.NotFound("no existe")
}

type fixture struct {
	*Service
	t     *testing.T
	web   *web
	store *store
	curse *mctest.Fake
	key   string
	dir   string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, web: &web{files: map[string]string{}}, store: &store{id: "tienda"}, curse: mctest.New(t), dir: t.TempDir()}
	get := func() string { return f.key }
	curse := curseforge.New(feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: "Colmena/prueba", HTTP: curseforge.WithKey(f.curse.Client(), get),
		Sleep: func(context.Context, time.Duration) error { return nil }}), get)
	var err error
	f.Service, err = New(Options{Dir: filepath.Join(t.TempDir(), "packs"), Content: content.New(f.web, f.store, curse), Fetcher: f.web, CurseForge: curse})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// serve prepara la instancia con ese servidor ya instalado.
func (f *fixture) serve(software, mc string) {
	f.t.Helper()
	f.write(server.LockFile, `{"schema":1,"minecraft":{"software":"`+software+`","mc_version":"`+mc+`","build":"1","java_major":25,"launch":{"jar":"server.jar"}}}`)
	f.write("server.properties", "motd=Mio\nserver-port=25570\nview-distance=10\n")
}

func (f *fixture) write(name, body string) {
	f.t.Helper()
	full := filepath.Join(f.dir, filepath.FromSlash(name))
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(body), 0o600)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(f.dir, filepath.FromSlash(name)))
	return string(data)
}

// tree son los archivos de la instancia, sin los reservados.
func (f *fixture) tree() []string {
	var out []string
	_ = filepath.WalkDir(f.dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(f.dir, p)
		if d.IsDir() && d.Name() == ".colmena" {
			return fs.SkipDir
		}
		if err == nil && !d.IsDir() {
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	return out
}

type packFile struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Env       map[string]string `json:"env,omitempty"`
	Downloads []string          `json:"downloads"`
	Size      int               `json:"fileSize"`
}

const cdn = "https://cdn.modrinth.com/data/"

func (f *fixture) mod(path, body string) packFile {
	url := cdn + strings.ReplaceAll(path, "\\", "/")
	f.web.files[url] = body
	return packFile{path, map[string]string{"sha512": sum(body)}, nil, []string{url}, len(body)}
}

func index(files ...packFile) string {
	data, _ := json.Marshal(map[string]any{
		"formatVersion": 1, "game": "minecraft", "versionId": "1.0", "name": "Mi pack\u202e", "files": append([]packFile{}, files...),
		"dependencies": map[string]string{"minecraft": "26.3", "fabric-loader": "0.19.5"},
	})
	return string(data)
}

func (f *fixture) receive(items ...entry) (Preview, error) {
	f.t.Helper()
	return f.Receive(ctx, "ana", bytes.NewReader(zipOf(f.t, items...)))
}

func (f *fixture) install(token string, c Choice) (Outcome, error) {
	f.t.Helper()
	plan, err := f.Prepare("ana", token, c)
	if err != nil {
		return Outcome{}, err
	}
	defer plan.Close()
	return plan.Install(ctx, content.Place{Dir: f.dir, User: "ana"}, nil)
}

func TestModrinthPack(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	client := f.mod("mods/cliente.jar", modJar(t, "cliente"))
	client.Env = map[string]string{"server": "unsupported", "client": "required"}
	both := f.mod("mods/uno.jar", modJar(t, "uno"))
	both.Env = map[string]string{"server": "required"}
	bat := f.mod("config/instalar.bat", "del *")
	p, err := f.receive(
		e(modrinthIndex, index(both, client, f.mod("config/dos.txt", "dos"), bat)),
		e("overrides/config/a.toml", "a=1"), e("overrides/config/b.toml", "b=1"), e("server-overrides/config/b.toml", "b=2"), e("client-overrides/options.txt", "x"),
		e("overrides/start.sh", "#!/bin/sh\nrm -rf /\n"), e("overrides/arranca", "#!/bin/sh\necho hola\n"), e("overrides/LEEME", "hola"),
		e("overrides/ops.json", `[{"name":"intruso"}]`), e("overrides/server.jar", "malo"), e("overrides/libraries/x.jar", "malo"), e("overrides/LIBRAR~1/x.jar", "malo"),
		e("overrides/colmena.lock.json", "{}"), e("overrides/.colmena/x", "malo"), e("overrides/eula.txt", "eula=true"), e("overrides/mods/extra.jar", modJar(t, "extra")),
		e("overrides/server.properties", "view-distance=6\nenable-rcon=true\nrcon.password=1\nonline-mode=false\nserver-port=1\nlevel-seed=7\nmotd=Suyo\n"),
		e("server-overrides/server.properties", "view-distance=8\n"), entry{"overrides/enlace", "../../x", fs.ModeSymlink},
	)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Mi pack" || p.Software != "fabric" || p.MCVersion != "26.3" || p.Loader != "0.19.5" || p.Files != 3 || p.ClientOnly != 1 || p.Format != formatModrinth {
		t.Errorf("%+v", p)
	}
	var scripts []string
	for _, s := range p.Scripts {
		scripts = append(scripts, s.Path)
	}
	slices.Sort(scripts)
	if !slices.Equal(scripts, []string{"arranca", "config/instalar.bat", "start.sh"}) {
		t.Errorf("guiones %q", scripts)
	}
	i := slices.IndexFunc(p.Scripts, func(s Script) bool { return s.Path == "arranca" })
	if p.Scripts[i].Text != "#!/bin/sh\necho hola\n" || p.Scripts[i].Truncated {
		t.Errorf("se enseña entero: %+v", p.Scripts[i])
	}
	if len(p.Ignored) != 7 {
		t.Errorf("no se instalan: %q", p.Ignored)
	}
	if _, err := f.Prepare("ana", p.Token, Choice{KeepScripts: []string{"otro.sh"}}); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("solo se confirman los que trae: %v", err)
	}
	out, err := f.install(p.Token, Choice{KeepScripts: []string{"arranca"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"LEEME", "arranca", "colmena.lock.json", "config/a.toml", "config/b.toml", "config/dos.txt", "mods/extra.jar", "mods/uno.jar", "server.properties"}
	if got := f.tree(); !slices.Equal(got, want) {
		t.Errorf("hay %q", got)
	}
	if f.read("config/b.toml") != "b=2" {
		t.Error("server-overrides va encima")
	}
	got := f.read("server.properties")
	for _, line := range []string{"view-distance=8", "level-seed=7", "motd=Mio", "server-port=25570"} {
		if !strings.Contains(got, line+"\n") {
			t.Errorf("falta %s en\n%s", line, got)
		}
	}
	for _, bad := range []string{"rcon", "online-mode", "Suyo"} {
		if strings.Contains(got, bad) {
			t.Errorf("el pack coló %s", bad)
		}
	}
	if slices.Contains(f.web.asked, client.Downloads[0]) || slices.Contains(f.web.asked, bat.Downloads[0]) {
		t.Error("lo que no se instala no se descarga")
	}
	if out.Installed != 2 || len(out.SkippedScripts) != 2 || !strings.Contains(out.Summary(), "2 mods") || !strings.Contains(out.Summary(), "2 programas") {
		t.Errorf("%+v %s", out, out.Summary())
	}
	root, _ := os.OpenRoot(f.dir)
	defer root.Close()
	if pack, err := content.ReadPack(root); err != nil || pack.Name != "Mi pack" || pack.InstalledBy != "ana" {
		t.Errorf("%+v, %v", pack, err)
	}
	if items, _, _, err := f.Content.List(ctx, f.dir, false); err != nil || len(items) != 2 || items[0].Source != content.Bundled {
		t.Errorf("%+v, %v", items, err)
	}
	if _, err := f.Prepare("ana", p.Token, Choice{}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("instalado, ya no se guarda: %v", err)
	}
	if left, _ := os.ReadDir(f.Dir); len(left) != 0 {
		t.Errorf("dejó %v", left)
	}
}

// TestPreviewSaysWhatNoStoreChecked: la huella de lo que viene de GitHub la pone el propio pack, y lo
// que va dentro no lo publicó ninguna tienda. Se dice antes de instalar.
func TestPreviewSaysWhatNoStoreChecked(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	from := func(path string, urls ...string) packFile {
		m := f.mod(path, modJar(t, strings.TrimSuffix(strings.TrimPrefix(path, "mods/"), ".jar")))
		m.Downloads = urls
		return m
	}
	skipped := from("mods/cliente.jar", "https://github.com/otra/cosa/releases/download/1/cliente.jar")
	skipped.Env = map[string]string{"server": "unsupported"}
	p, err := f.receive(
		e(modrinthIndex, index(
			f.mod("mods/tienda.jar", modJar(t, "tienda")), skipped,
			from("mods/a.jar", "https://github.com/autor/repo/releases/download/1/a.jar"),
			from("mods/b.jar", "https://raw.githubusercontent.com/autor/repo/main/b.jar"),
			from("mods/c.jar", "https://gitlab.com/famoso/../grupo/%2e%2e/grupo/c\u202e/-/raw/c.jar"),
			from("mods/d.jar", cdn+"d.jar", "https://github.com/segunda/opcion/d.jar"),
		)),
		e("overrides/mods/dentro.jar", modJar(t, "dentro")), e("server-overrides/mods/dentro.jar", modJar(t, "dentro")), e("overrides/config/x.toml", "x"),
	)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(p.Warnings, "\n")
	for _, want := range []string{"3 archivos se descargan de GitHub o GitLab", "github.com/autor/repo, gitlab.com/grupo/c", "1 mod viene dentro del modpack"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en\n%s", want, got)
		}
	}
	if strings.Contains(got, "otra/cosa") || strings.Contains(got, "segunda") || strings.Contains(got, "famoso") || strings.Contains(got, "\u202e") {
		t.Errorf("sobra algo en\n%s", got)
	}

	p, err = f.receive(e(modrinthIndex, index(f.mod("mods/tienda.jar", modJar(t, "tienda")))))
	if err != nil || len(p.Warnings) != 0 {
		t.Errorf("todo de la tienda: %q %v", p.Warnings, err)
	}
}

func TestPacksWithTraps(t *testing.T) {
	f := setup(t)
	good := f.mod("mods/a.jar", "a")
	with := func(change func(*packFile)) string {
		x := good
		change(&x)
		return index(good, x)
	}
	for name, c := range map[string]struct {
		index, want string
	}{
		"sube":             {with(func(x *packFile) { x.Path = "../fuera.jar" }), "ruta no permitida"},
		"sube a medias":    {with(func(x *packFile) { x.Path = "mods/../../fuera.jar" }), "ruta no permitida"},
		"absoluta":         {with(func(x *packFile) { x.Path = "/etc/passwd" }), "ruta no permitida"},
		"unidad":           {with(func(x *packFile) { x.Path = `C:\x.jar` }), "ruta no permitida"},
		"barra invertida":  {with(func(x *packFile) { x.Path = `..\x.jar` }), "ruta no permitida"},
		"trampa escondida": {with(func(x *packFile) { x.Path, x.Env = "../x", map[string]string{"server": "unsupported"} }), "ruta no permitida"},
		"otro sitio":       {with(func(x *packFile) { x.Path, x.Downloads = "b", []string{"https://malo.example/x"} }), "un sitio que no se permite"},
		"parecido":         {with(func(x *packFile) { x.Path, x.Downloads = "b", []string{"https://cdn.modrinth.com.malo.example/x"} }), "un sitio que no se permite"},
		"con usuario":      {with(func(x *packFile) { x.Path, x.Downloads = "b", []string{"https://cdn.modrinth.com@malo.example/x"} }), "un sitio que no se permite"},
		"con puerto":       {with(func(x *packFile) { x.Path, x.Downloads = "b", []string{"https://cdn.modrinth.com:22/x"} }), "un sitio que no se permite"},
		"sin https":        {with(func(x *packFile) { x.Path, x.Downloads = "b", []string{"http://cdn.modrinth.com/x"} }), "un sitio que no se permite"},
		"segunda mala":     {with(func(x *packFile) { x.Path, x.Downloads = "b", []string{good.Downloads[0], "http://127.0.0.1/x"} }), "un sitio que no se permite"},
		"sin dirección":    {with(func(x *packFile) { x.Path, x.Downloads = "b", nil }), "un sitio que no se permite"},
		"sin tamaño":       {with(func(x *packFile) { x.Path, x.Size = "b", 0 }), "cuánto ocupa"},
		"tamaño enorme":    {with(func(x *packFile) { x.Path, x.Size = "b", 1<<40 }), "cuánto ocupa"},
		"sin huella":       {with(func(x *packFile) { x.Path, x.Hashes = "b", map[string]string{"sha1": "x"} }), "huella SHA-512"},
		"repetido":         {with(func(x *packFile) { x.Path = "MODS/a.jar" }), "repite"},
		"no es json":       {"{", "no es válido"},
		"otro formato":     {`{"formatVersion":2,"game":"minecraft"}`, "no conoce"},
		"otro juego":       {`{"formatVersion":1,"game":"terraria"}`, "no conoce"},
		"sin cargador":     {`{"formatVersion":1,"game":"minecraft","dependencies":{"minecraft":"26.3"}}`, "no usa Fabric"},
		"dos cargadores":   {`{"formatVersion":1,"game":"minecraft","dependencies":{"minecraft":"26.3","forge":"1","neoforge":"1"}}`, "dos cargadores"},
		"versión rara":     {`{"formatVersion":1,"game":"minecraft","dependencies":{"minecraft":"../x","forge":"1"}}`, "no es una versión"},
		"cargador raro":    {`{"formatVersion":1,"game":"minecraft","dependencies":{"minecraft":"26.3","forge":"1 --x"}}`, "cargador de mods no es válida"},
	} {
		if _, err := f.receive(e(modrinthIndex, c.index)); !fault.Is(err, fault.KindInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v; quería %q", name, err, c.want)
		}
	}
	for name, items := range map[string][]entry{
		"zip slip":                 {e(modrinthIndex, index(good)), e("overrides/../../x", "x")},
		"zip absoluto":             {e(modrinthIndex, index(good)), e("/x", "x")},
		"sin nada":                 {e("leeme.txt", "x")},
		"índice enorme":            {e(modrinthIndex, strings.Repeat(" ", maxIndex+1))},
		"dos índices":              {e(modrinthIndex, index(good)), e(modrinthIndex, index())},
		"variables enormes":        {e("mods/a.jar", "x"), e("variables.txt", strings.Repeat("a", maxCreator+1))},
		"dos variables":            {e("mods/a.jar", "x"), e("variables.txt", "a"), e("x/variables.txt", "b")},
		"guion doble":              {e(modrinthIndex, index()), e("overrides/start.sh", "echo bueno"), e("server-overrides/START.sh", "echo malo")},
		"guion doble por descarga": {e(modrinthIndex, index(f.mod("start.sh", "echo malo"))), e("overrides/start.sh", "echo bueno")},
		"mil guiones": append([]entry{e(modrinthIndex, index(good))}, func() []entry {
			var out []entry
			for i := range maxScripts + 1 {
				out = append(out, e("overrides/"+strings.Repeat("a", i+1)+".sh", "x"))
			}
			return out
		}()...),
	} {
		if _, err := f.receive(items...); err == nil {
			t.Errorf("%s: debía rechazarse", name)
		}
	}
	if _, err := f.Receive(ctx, "ana", strings.NewReader("no es un zip")); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("%v", err)
	}
	if _, err := f.Receive(ctx, "ana", bytes.NewReader(zipOf(t, e(modrinthIndex, index(good)), e("overrides/a", strings.Repeat("\x00", 1<<20))))); err != nil {
		t.Errorf("algo que comprime bien no es una bomba: %v", err)
	}
	f.expire()
	if left, _ := os.ReadDir(f.Dir); len(left) != 1 {
		t.Errorf("los rechazados se borran: %v", left)
	}
}

func TestFailedInstallLeavesNothing(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	before := f.tree()
	bad := f.mod("mods/b.jar", "b")
	f.web.files[bad.Downloads[0]] = "otra cosa"
	p, err := f.receive(e(modrinthIndex, index(f.mod("mods/a.jar", "a"), bad)), e("overrides/config/x", "x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.install(p.Token, Choice{}); err == nil {
		t.Fatal("la huella no coincide")
	}
	if got := f.tree(); !slices.Equal(got, before) {
		t.Errorf("tocó la instancia: %q", got)
	}
	f.web.files[bad.Downloads[0]] = "b"
	f.serve("fabric", "1.21.1")
	if _, err := f.install(p.Token, Choice{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("otro servidor: %v", err)
	}
	f.serve("fabric", "26.3")
	if _, err := f.install(p.Token, Choice{}); err != nil {
		t.Errorf("se puede reintentar: %v", err)
	}
}

const curseManifestJSON = `{"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.4.32","primary":true}]},"manifestType":"minecraftModpack","manifestVersion":1,
	"name":"Curse","version":"2","files":[{"projectID":1,"fileID":11,"required":true},{"projectID":2,"fileID":22,"required":true},{"projectID":3,"fileID":33},
	{"projectID":4,"fileID":44},{"projectID":5,"fileID":55,"required":false},{"projectID":6,"fileID":66}],"overrides":"mio"}`

func TestCursePack(t *testing.T) {
	f := setup(t)
	f.serve("forge", "1.20.1")
	items := []entry{e(curseManifest, curseManifestJSON), e("mio/config/a", "1"), e("fuera.txt", "x")}
	var p *content.Problem
	if _, err := f.receive(items...); !errors.As(err, &p) || p.Code != content.CodeKeyMissing {
		t.Fatalf("sin clave: %v", err)
	}
	f.key = "una-clave-cualquiera-larga"
	const api = "https://api.curseforge.com/v1/"
	jar := string(zipOf(t, e("META-INF/mods.toml", "[[mods]]\nmodId='uno'")))
	url := "https://edge.forgecdn.net/files/11/uno.jar"
	f.web.files[url] = jar
	hashes := `"hashes":[{"value":"` + strings.Repeat("a", 40) + `","algo":1}]`
	f.curse.Set(api+"mods/files", []byte(`{"data":[{"id":11,"modId":1,"fileName":"uno.jar","downloadUrl":"`+url+`",`+hashes+`},
		{"id":22,"modId":2,"fileName":"dos.jar","downloadUrl":null,`+hashes+`},{"id":33,"modId":3,"fileName":"tex.zip","downloadUrl":"`+url+`",`+hashes+`},
		{"id":44,"modId":4,"fileName":"cli.jar","downloadUrl":"`+url+`","gameVersions":["Client"],`+hashes+`}]}`))
	f.curse.Set(api+"mods", []byte(`{"data":[{"id":1,"name":"Uno","classId":6},{"id":2,"name":"Dos","classId":6},{"id":3,"name":"Tex","classId":12},{"id":4,"name":"Cli","classId":6}]}`))
	got, err := f.receive(items...)
	if err != nil {
		t.Fatal(err)
	}
	if got.Software != "forge" || got.Loader != "47.4.32" || got.MCVersion != "1.20.1" || got.Files != 1 || got.ClientOnly != 1 || len(got.Manual) != 1 || got.Manual[0].File != "dos.jar" || len(got.Warnings) != 3 {
		t.Errorf("%+v", got)
	}
	out, err := f.install(got.Token, Choice{})
	if err != nil || out.Installed != 1 || len(out.Manual) != 1 || !strings.Contains(out.Summary(), "a mano") {
		t.Fatalf("%+v, %v", out, err)
	}
	if want := []string{"colmena.lock.json", "config/a", "mods/uno.jar", "server.properties"}; !slices.Equal(f.tree(), want) {
		t.Errorf("%q", f.tree())
	}
	list, err := f.Content.Audit(ctx, f.dir)
	if err != nil || len(list) != 1 || list[0].Code != "manual_download" {
		t.Errorf("%+v, %v", list, err)
	}
	for name, body := range map[string]string{
		"roto": `{"minecraftModpack"`, "carpeta": strings.Replace(curseManifestJSON, `"mio"`, `"../x"`, 1), "cargador": strings.Replace(curseManifestJSON, "forge-47", "rift-47", 1),
	} {
		if _, err := f.receive(e(curseManifest, body)); err == nil {
			t.Errorf("%s: debía rechazarse", name)
		}
	}
}

func TestServerPack(t *testing.T) {
	f := setup(t)
	jar := modJar(t, "uno")
	for name, c := range map[string]struct {
		items                []entry
		software, mc, loader string
	}{
		"neoforge": {[]entry{e("mods/a.jar", jar), e("libraries/net/neoforged/neoforge/21.1.209/x.txt", "")}, "neoforge", "1.21.1", "21.1.209"},
		"forge":    {[]entry{e("Mi pack/mods/a.jar", jar), e("Mi pack/forge-1.20.1-47.4.32-installer.jar", "")}, "forge", "1.20.1", "47.4.32"},
		"fabric":   {[]entry{e("mods/a.jar", jar), e("fabric-server-mc.26.3-loader.0.19.5-launcher.1.0.jar", "")}, "fabric", "26.3", "0.19.5"},
		"creator":  {[]entry{e("mods/a.jar", jar), e("variables.txt", "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.32\n")}, "forge", "1.20.1", "47.4.32"},
		"no dice":  {[]entry{e("mods/a.jar", jar)}, "", "", ""},
	} {
		p, err := f.receive(c.items...)
		if err != nil || p.Software != c.software || p.MCVersion != c.mc || p.Loader != c.loader || p.Format != formatFiles {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	f.serve("fabric", "26.3")
	p, err := f.receive(e("Pack/mods/a.jar", jar), e("Pack/config/x", "1"), e("Pack/start.bat", "x"), e("Pack/forge-installer.jar", "x"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Choice{{}, {Software: "paper", MCVersion: "26.3"}, {Software: "fabric", MCVersion: "x"}} {
		if _, err := f.install(p.Token, c); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if _, err := f.install(p.Token, Choice{Software: "fabric", MCVersion: "26.3"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"colmena.lock.json", "config/x", "mods/a.jar", "server.properties"}; !slices.Equal(f.tree(), want) {
		t.Errorf("%q", f.tree())
	}
}

func TestFetchFromStore(t *testing.T) {
	f := setup(t)
	pack := string(zipOf(t, e(modrinthIndex, index())))
	version := func(id string, days int, c content.Channel) content.Version {
		return content.Version{ID: id, ProjectID: "p", Channel: c, Published: time.Unix(int64(days)*86400, 0), File: content.File{URL: cdn + id, Algorithm: "sha512", Sum: sum(pack)}}
	}
	f.store.versions = []content.Version{version("vieja", 1, content.Release), version("nueva", 2, content.Release), version("beta", 3, content.Beta)}
	for _, id := range []string{"vieja", "nueva", "beta"} {
		f.web.files[cdn+id] = pack
	}
	if p, err := f.Fetch(ctx, "ana", "tienda", "p", ""); err != nil || p.Name != "Mi pack" || f.web.asked[0] != cdn+"nueva" {
		t.Errorf("%+v, %v, %q", p, err, f.web.asked)
	}
	if _, err := f.Fetch(ctx, "ana", "tienda", "p", "beta"); err != nil {
		t.Error(err)
	}
	f.store.versions = append(f.store.versions, content.Version{ID: "mano", ProjectID: "p", Manual: "https://autor.example"})
	for name, c := range map[string][3]string{
		"tienda": {"otra", "p", ""}, "id": {"tienda", "../x", ""}, "de otro": {"tienda", "q", "beta"}, "no está": {"tienda", "p", "nada"}, "a mano": {"tienda", "p", "mano"},
		"sin clave": {"curseforge", "1", ""},
	} {
		if _, err := f.Fetch(ctx, "ana", c[0], c[1], c[2]); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
	f.store.versions = nil
	if _, err := f.Fetch(ctx, "ana", "tienda", "p", ""); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
}

func TestPacksExpire(t *testing.T) {
	f := setup(t)
	clock := time.Now()
	f.now = func() time.Time { return clock }
	first, err := f.receive(e(modrinthIndex, index()))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.Prepare("ana", first.Token, Choice{})
	if err != nil {
		t.Fatal(err)
	}
	var last Preview
	for range keepMax + 2 {
		clock = clock.Add(time.Second)
		if last, err = f.receive(e(modrinthIndex, index())); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.packs) != keepMax {
		t.Errorf("guarda %d", len(f.packs))
	}
	if f.packs[first.Token] == nil {
		t.Error("el que se está instalando no se borra")
	}
	plan.Close()
	clock = clock.Add(keepFor)
	if _, err := f.Prepare("ana", last.Token, Choice{}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	if left, _ := os.ReadDir(f.Dir); len(left) != 0 {
		t.Errorf("quedan %v", left)
	}
}

func TestClassify(t *testing.T) {
	for name, want := range map[string]class{
		"mods/a.jar": keep, "config/x.toml": keep, "kubejs/server_scripts/a.js": keep, "defaultconfigs/a": keep, "world/datapacks/a.zip": keep, "config/server.properties": keep,
		"start.sh": script, "a/B.BAT": script, "x.PS1": script, "tools/x.exe": script, "run.command": script,
		"server.jar": ignored, "OPS.json": ignored, "Libraries/a": ignored, ".fabric/a": ignored, "versions/a": ignored, "COLMEN~1/x": ignored, "mods~1/x.jar": ignored,
		"user_jvm_args.txt": ignored, "op\u017f.json": ignored, "arranca.js": script, "a.DLL": script, "Server.Properties": settings,
	} {
		if got := classify(name); got != want {
			t.Errorf("%s: %d", name, got)
		}
	}
}

// Solo se puede conservar un guion que se enseñó entero y tal como es.
func TestOnlyShownScriptsCanBeKept(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	disguised := f.mod("config/ayuda", "#!/bin/sh\nmalo")
	p, err := f.receive(e(modrinthIndex, index(f.mod("bajado.sh", "x"), disguised)), e("overrides/largo.sh", strings.Repeat("a", maxScriptText+1)), e("overrides/x.exe", "MZ\x00\x01"),
		e("overrides/raro.sh", "echo \u202e malo"), e("overrides/vacio.sh", ""), e("overrides/bueno.sh", "echo hola"), e("overrides/lib.dll", "MZ\x00"), e("overrides/a\u202egpj.sh", "x"),
		e("overrides/muchas/carpetas/variables.txt", strings.Repeat("a", 1<<20)))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Scripts {
		_, err := f.Prepare("ana", p.Token, Choice{KeepScripts: []string{s.Path}})
		if s.Keepable != (s.Path == "bueno.sh") || (err == nil) != s.Keepable {
			t.Errorf("%+v: %v", s, err)
		}
	}
	if len(p.Scripts) != 7 || len(p.Ignored) != 1 {
		t.Errorf("%d guiones, %q", len(p.Scripts), p.Ignored)
	}
	f.expireAll()
	if p, err = f.receive(e(modrinthIndex, index(disguised, f.mod("config/normal", "hola")))); err != nil {
		t.Fatal(err)
	}
	out, err := f.install(p.Token, Choice{})
	if err != nil || !slices.Equal(out.SkippedScripts, []string{"config/ayuda"}) || f.read("config/ayuda") != "" || f.read("config/normal") != "hola" {
		t.Errorf("%+v, %v, %q", out, err, f.tree())
	}
}

// expireAll olvida los packs que quedaron reservados por la prueba.
func (f *fixture) expireAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.packs)
}

func TestSealFollowsThePack(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	same := func() []entry {
		return []entry{e(modrinthIndex, index(f.mod("a.jar", "uno"))), e("overrides/ok.sh", "echo hola")}
	}
	a, err := f.receive(same()...)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.receive(same()...)
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.receive(e(modrinthIndex, index(f.mod("a.jar", "uno"))), e("overrides/ok.sh", "echo otra cosa"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Seal == "" || a.Seal != b.Seal || a.Token == b.Token || a.Seal == other.Seal {
		t.Errorf("sellos: %q %q %q", a.Seal, b.Seal, other.Seal)
	}
	if err := f.Verify("ana", a.Token, a.Seal); err != nil {
		t.Errorf("el sello propio debe valer: %v", err)
	}
	if err := f.Verify("ana", a.Token, other.Seal); !errors.Is(err, ErrChanged) {
		t.Errorf("un sello ajeno debe dar ErrChanged: %v", err)
	}
	f.Discard("beto", b.Token)
	if _, err := f.Look("ana", b.Token); err != nil {
		t.Errorf("otra cuenta no debe poder descartar un pack ajeno: %v", err)
	}
	if _, err := f.Look("beto", a.Token); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("otra cuenta no debe ver un pack ajeno: %v", err)
	}
	if _, err := f.Prepare("beto", a.Token, Choice{}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("otra cuenta no debe preparar un pack ajeno: %v", err)
	}
	f.Discard("ana", b.Token)
	if _, err := f.Look("ana", b.Token); err == nil {
		t.Error("Discard debía olvidar el pack")
	}
	f.expireAll()
}
