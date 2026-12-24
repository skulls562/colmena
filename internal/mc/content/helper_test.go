package content

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/server"
)

var ctx = context.Background()

// jar hace un jar con esos archivos.
func jar(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func plugin(t testing.TB, name, extra string) []byte {
	return jar(t, map[string]string{"plugin.yml": "name: " + name + "\nversion: '1'\nmain: x\n" + extra})
}

func fabric(t testing.TB, id, extra string) []byte {
	return jar(t, map[string]string{"fabric.mod.json": `{"schemaVersion":1,"id":"` + id + `","version":"1","name":"` + id + `"` + extra + `}`})
}

func sum512(b []byte) string { s := sha512.Sum512(b); return hex.EncodeToString(s[:]) }

const host = "tienda.example"

// shop es una tienda de mentira que también sirve las descargas.
type shop struct {
	id       string
	projects map[string]Project
	versions map[string][]Version // por proyecto, en cualquier orden
	files    map[string][]byte
	needsKey bool
	err      error

	mu      sync.Mutex
	fetched []string
}

func newShop(id string) *shop {
	return &shop{id: id, projects: map[string]Project{}, versions: map[string][]Version{}, files: map[string][]byte{}}
}

func (s *shop) Info() Info {
	return Info{ID: s.id, Name: "Tienda", NeedsKey: s.needsKey, Kinds: []Kind{Plugin, Mod}}
}
func (s *shop) Hosts() []string { return []string{host} }
func (s *shop) Search(context.Context, Query) (Results, error) {
	return Results{Hits: []Hit{{Project: Project{ID: "x"}}}, Total: 1}, s.err
}

func (s *shop) Projects(_ context.Context, ids []string) ([]Project, error) {
	var out []Project
	for _, id := range ids {
		if p, ok := s.projects[id]; ok {
			out = append(out, p)
		}
	}
	return out, s.err
}

func (s *shop) Versions(_ context.Context, id string, _ Target) ([]Version, error) {
	return s.versions[id], s.err
}

func (s *shop) Version(_ context.Context, _, id string) (Version, error) {
	for _, list := range s.versions {
		for _, v := range list {
			if v.ID == id {
				return v, s.err
			}
		}
	}
	return Version{}, fault.NotFound("no existe")
}

func (s *shop) Fetch(_ context.Context, root *os.Root, f install.File) error {
	s.mu.Lock()
	s.fetched = append(s.fetched, path.Base(f.URL))
	s.mu.Unlock()
	body, ok := s.files[f.URL]
	if !ok {
		return errors.New("404")
	}
	if sum512(body) != f.Sum {
		return errors.New("la huella no coincide")
	}
	return root.WriteFile(f.Dest, body, 0o600)
}

var day = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// publish añade una versión. days la hace más nueva.
func (s *shop) publish(id, version string, days int, body []byte, loaders []string, deps ...Dependency) *Version {
	if _, ok := s.projects[id]; !ok {
		s.projects[id] = Project{ID: id, Slug: strings.ToLower(id), Name: id, Side: Side{SupportOptional, SupportOptional}}
	}
	name := id + "-" + version + ".jar"
	url := "https://" + host + "/" + name
	s.files[url] = body
	s.versions[id] = append(s.versions[id], Version{
		ID: id + "-v" + version, ProjectID: id, Number: version, Channel: Release, Published: day.AddDate(0, 0, days), Loaders: loaders,
		MCVersions: []string{"26.3"}, Dependencies: deps, File: File{Name: name, URL: url, Algorithm: "sha512", Sum: sum512(body), Size: int64(len(body))},
	})
	return &s.versions[id][len(s.versions[id])-1]
}

func needs(id string) Dependency { return Dependency{ID: id, Kind: Required} }

var paperOnly, fabricOnly = []string{"paper"}, []string{"fabric"}

// fixture es una instancia con un servidor «instalado» y una tienda.
type fixture struct {
	*Service
	t     *testing.T
	shop  *shop
	dir   string
	place Place
}

func setup(t *testing.T, software string) *fixture {
	t.Helper()
	f := &fixture{t: t, shop: newShop("tienda"), dir: t.TempDir()}
	f.Service, f.place = New(f.shop, f.shop), Place{Dir: f.dir, User: "ana"}
	f.write(server.LockFile, `{"schema":1,"minecraft":{"software":"`+software+`","mc_version":"26.3","build":"1","java_major":25,"launch":{"jar":"server.jar"}}}`)
	return f
}

func (f *fixture) write(name, body string) {
	f.t.Helper()
	full := filepath.Join(f.dir, filepath.FromSlash(name))
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(body), 0o600)); err != nil {
		f.t.Fatal(err)
	}
}

// jars son los nombres de los jar de la carpeta de contenido.
func (f *fixture) jars() []string {
	f.t.Helper()
	target, err := TargetOf(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	items, _ := os.ReadDir(filepath.Join(f.dir, target.Dir))
	out := []string{}
	for _, i := range items {
		out = append(out, i.Name())
	}
	return out
}

func (f *fixture) expect(names ...string) {
	f.t.Helper()
	if got := f.jars(); !slices.Equal(got, append([]string{}, names...)) {
		f.t.Errorf("hay %q; quería %q", got, names)
	}
}

func (f *fixture) install(id string) Result {
	f.t.Helper()
	out, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: id}, nil)
	if err != nil {
		f.t.Fatalf("%s: %v", id, err)
	}
	return out
}

func (f *fixture) list() []Item {
	f.t.Helper()
	items, _, _, err := f.List(ctx, f.dir, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return items
}

func (f *fixture) codes() map[string]Finding {
	f.t.Helper()
	list, err := f.Audit(ctx, f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]Finding{}
	for _, x := range list {
		if x.Title == "" || x.Fix == "" || x.Items == nil {
			f.t.Errorf("hallazgo incompleto: %+v", x)
		}
		out[x.Code] = x
	}
	return out
}

func fails(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%v; quería %q", err, want)
	}
}

func code(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return ""
}
