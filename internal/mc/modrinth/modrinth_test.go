package modrinth

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

var ctx = context.Background()

// recorder guarda las direcciones pedidas, con sus parámetros, que mctest no distingue.
type recorder struct {
	next http.RoundTripper
	urls []string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.urls = append(r.urls, req.URL.String())
	return r.next.RoundTrip(req)
}

func setup(t *testing.T) (*Source, *mctest.Fake, *recorder) {
	t.Helper()
	fake := mctest.New(t)
	for path, name := range map[string]string{
		"search": "search", "versions": "versions", "projects": "projects", "project/viabackwards/version": "project_versions", "version_files/update": "update",
		"version_files": "update",
	} {
		body, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		fake.Set(api+path, body)
	}
	client := fake.Client()
	r := &recorder{next: client.Transport}
	client.Transport = r
	f := feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: "Colmena/prueba", HTTP: client, Sleep: func(context.Context, time.Duration) error { return nil }})
	return New(f), fake, r
}

func TestSearch(t *testing.T) {
	s, _, r := setup(t)
	got, err := s.Search(ctx, content.Query{Kind: content.Plugin, Text: "vía", Loaders: []string{"paper", "spigot"}, MCVersion: "26.3", Page: 2})
	if err != nil || len(got.Hits) != 3 || got.Total < 3 {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, want := range []string{"offset=20", "query=v%C3%ADa", "index=relevance", "%5B%22project_type%3Aplugin%22%5D%2C%5B%22categories%3Apaper%22%2C%22categories%3Aspigot%22%5D%2C%5B%22versions%3A26.3%22%5D"} {
		if !strings.Contains(r.urls[0], want) {
			t.Errorf("falta %s en %s", want, r.urls[0])
		}
	}
	i := slices.IndexFunc(got.Hits, func(h content.Hit) bool { return h.Slug == "viabackwards" })
	if i < 0 {
		t.Fatalf("%+v", got.Hits)
	}
	h := got.Hits[i]
	if h.ID != "NpvuJQoq" || h.Name != "ViaBackwards" || h.Kind != content.Plugin || h.Author == "" || h.Downloads == 0 || !slices.Contains(h.Loaders, "paper") ||
		slices.Contains(h.Loaders, "utility") || h.Latest.Number == "" || h.Side.Server != content.SupportOptional {
		t.Errorf("%+v", h)
	}
	if n := slices.IndexFunc(h.Latest.Dependencies, func(d content.Dependency) bool { return d.Name == "ViaVersion" && d.Kind == content.Required }); n < 0 {
		t.Errorf("dependencias con nombre: %+v", h.Latest.Dependencies)
	}
	if _, err := s.Search(ctx, content.Query{Kind: content.Mod}); err != nil {
		t.Fatal(err)
	}
	last := r.urls[len(r.urls)-1]
	if !strings.Contains(last, "index=downloads") && !strings.Contains(strings.Join(r.urls, " "), "index=downloads") {
		t.Error("sin texto, por descargas")
	}
	if !strings.Contains(strings.Join(r.urls, " "), "server_side%3Arequired") {
		t.Error("los mods de cliente no interesan")
	}
}

func TestVersionsAndProjects(t *testing.T) {
	s, fake, r := setup(t)
	target, _ := content.TargetFor("paper", "26.3")
	list, err := s.Versions(ctx, "viabackwards", target)
	if err != nil || len(list) != 4 {
		t.Fatalf("%+v, %v", list, err)
	}
	if u := r.urls[0]; !strings.Contains(u, "include_changelog=false") || !strings.Contains(u, "loaders=%5B%22paper%22%2C%22spigot%22") || !strings.Contains(u, "game_versions=%5B%2226.3%22%5D") {
		t.Error(u)
	}
	v, ok := content.Pick(list, target, content.Alpha)
	if !ok || v.Channel != content.Release || v.File.Algorithm != "sha512" || len(v.File.Sum) != 128 || !strings.HasPrefix(v.File.URL, "https://"+Host+"/") ||
		v.Published.IsZero() || slices.Contains(v.MCVersions, "26.4-rc-1") || v.Side.Server != content.SupportOptional {
		t.Errorf("%+v", v)
	}
	if !slices.ContainsFunc(v.Dependencies, func(d content.Dependency) bool { return d.ID == "P1OZGk5p" && d.Kind == content.Required }) {
		t.Errorf("%+v", v.Dependencies)
	}
	projects, err := s.Projects(ctx, []string{"AANobbMI", "../malo"})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(projects, func(p content.Project) bool { return p.Slug == "sodium" })
	if i < 0 || projects[i].Side.Server != content.SupportUnsupported || projects[i].Kind != content.Mod {
		t.Errorf("sodium es solo de cliente: %+v", projects)
	}
	if strings.Contains(r.urls[len(r.urls)-1], "malo") {
		t.Error("un identificador raro no se pide")
	}
	fake.Set(api+"version/abc", []byte(`{"id":"abc","project_id":"p","version_type":"rara","environment":"singleplayer_only","files":[{"filename":"a.jar"}],"dependencies":[{"version_id":"v2","dependency_type":"required"},{"dependency_type":"embedded","project_id":"x"},{"file_name":"otro.jar","dependency_type":"optional"}]}`))
	one, err := s.Version(ctx, "", "abc")
	if err != nil || one.ProjectID != "p" || one.Side.Server != content.SupportUnsupported || len(one.Dependencies) != 2 || one.Dependencies[0].VersionID != "v2" || one.Channel.Rank() != 2 {
		t.Errorf("%+v, %v", one, err)
	}
	for name, err := range map[string]error{
		"no está":       second(s.Version(ctx, "", "nada")),
		"id malo":       second(s.Version(ctx, "", "../x")),
		"proyecto malo": second(s.Versions(ctx, "a/b", target)),
		"proyecto":      second(s.Versions(ctx, "nada", target)),
	} {
		if !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestByHash(t *testing.T) {
	s, fake, _ := setup(t)
	target, _ := content.TargetFor("paper", "26.3")
	var sum string
	found, err := s.Latest(ctx, []string{"b", "a"}, target, []content.Channel{content.Release})
	for k, v := range found {
		sum = k
		if v.ProjectID != "NpvuJQoq" || v.Channel != content.Release {
			t.Errorf("%+v", v)
		}
	}
	if err != nil || len(sum) != 128 {
		t.Fatalf("%v, %v", found, err)
	}
	if found, err := s.Identify(ctx, []string{sum}); err != nil || len(found) != 1 {
		t.Errorf("%v, %v", found, err)
	}
	if found, err := s.Identify(ctx, nil); err != nil || len(found) != 0 {
		t.Errorf("%v, %v", found, err)
	}
	fake.Fail(500)
	if _, err := s.Identify(ctx, []string{"otra"}); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("%v", err)
	}
}

func TestModpackSearch(t *testing.T) {
	s, fake, _ := setup(t)
	body, _ := os.ReadFile("testdata/modpacks.json")
	fake.Set(api+"search", body)
	fake.Set(api+"versions", nil) // aunque falle lo demás, la búsqueda vale
	got, err := s.Search(ctx, content.Query{Kind: content.Modpack, Text: "vanilla"})
	if err != nil || len(got.Hits) != 2 || got.Hits[0].Kind != content.Modpack {
		t.Errorf("%+v, %v", got, err)
	}
	if info := s.Info(); info.ID != ID || info.NeedsKey || !slices.Contains(s.Hosts(), Host) {
		t.Errorf("%+v", info)
	}
}

type answer func(*http.Request) *http.Response

func (a answer) RoundTrip(r *http.Request) (*http.Response, error) { return a(r), nil }

func TestLimiter(t *testing.T) {
	clock := time.Unix(1000, 0)
	var slept time.Duration
	left := "200"
	l := &limiter{
		next: answer(func(*http.Request) *http.Response {
			return &http.Response{Header: http.Header{"X-Ratelimit-Remaining": {left}, "X-Ratelimit-Reset": {"10"}}}
		}),
		now: func() time.Time { return clock },
		sleep: func(ctx context.Context, d time.Duration) error {
			slept += d
			clock = clock.Add(d)
			return ctx.Err()
		},
	}
	req, _ := http.NewRequest(http.MethodGet, api, nil)
	ask := func() error { _, err := l.RoundTrip(req); return err }
	for range perMinute {
		if err := ask(); err != nil || slept != 0 {
			t.Fatal(err, slept)
		}
	}
	if err := ask(); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("con el cupo propio agotado hay que esperar un minuto entero: %v", err)
	}
	clock = clock.Add(window - 5*time.Second)
	if err := ask(); err != nil || slept != 5*time.Second {
		t.Errorf("%v, esperó %v", err, slept)
	}
	clock, slept, left = clock.Add(window), 0, "2"
	_ = ask()
	if err := ask(); err != nil || slept != 10*time.Second {
		t.Errorf("Modrinth avisa de que queda poco: %v, esperó %v", err, slept)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	req = req.WithContext(canceled)
	if err := ask(); err == nil {
		t.Error("si quien pregunta se va, no se espera")
	}
	if c := Limit(&http.Client{Timeout: time.Second}); c.Timeout != time.Second || c.Transport == nil {
		t.Error("conserva lo demás del cliente")
	}
	if err := pause(canceled, time.Hour); err == nil {
		t.Error("pausa cancelada")
	}
	if err := pause(ctx, 0); err != nil {
		t.Error(err)
	}
}

func TestSideAndKind(t *testing.T) {
	for env, want := range map[string]content.Support{
		"client_only": content.SupportUnsupported, "singleplayer_only": content.SupportUnsupported, "client_only_server_optional": content.SupportOptional,
		"client_and_server": content.SupportRequired, "client_or_server_prefers_both": content.SupportOptional, "dedicated_server_only": content.SupportRequired,
		"server_only_client_optional": content.SupportRequired, "unknown": "",
	} {
		if got := side(env).Server; got != want {
			t.Errorf("%s: %q", env, got)
		}
	}
	if kindOf("mod", []string{"paper"}) != content.Plugin || kindOf("mod", []string{"paper", "fabric"}) != content.Mod || kindOf("modpack", nil) != content.Modpack {
		t.Error("clases")
	}
}

func TestVersionsByID(t *testing.T) {
	s, _, r := setup(t)
	var bulk content.Bulk = s
	list, err := bulk.VersionsByID(ctx, []string{"zz", "../malo", "aa"})
	if err != nil || len(list) == 0 || list[0].ProjectID == "" {
		t.Fatalf("%+v %v", list, err)
	}
	if len(r.urls) != 1 || !strings.HasSuffix(r.urls[0], "versions?ids=%5B%22aa%22%2C%22zz%22%5D") {
		t.Errorf("una sola consulta: %q", r.urls)
	}
}
