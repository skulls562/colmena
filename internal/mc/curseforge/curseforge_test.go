package curseforge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

const goodKey = "$2a$10$abcdefghijklmnopqrstuv"

// Las respuestas siguen los esquemas de docs.curseforge.com: sin una clave no se pudieron
// comparar con las de verdad.
const (
	modJSON = `{"id":238222,"name":"Just Enough Items","slug":"jei","summary":"Recetas","links":{"websiteUrl":"https://www.curseforge.com/minecraft/mc-mods/jei"},
		"logo":{"thumbnailUrl":"https://media.forgecdn.net/avatars/thumbnails/29/69/256/256/x.png"},"downloadCount":3.5e8,"classId":6,"authors":[{"name":"mezz"}],"allowModDistribution":true,
		"latestFiles":[` + fileJSON + `],"latestFilesIndexes":[{"gameVersion":"1.21.1","modLoader":6},{"gameVersion":"1.20.1","modLoader":1},{"gameVersion":"1.21-Snapshot","modLoader":null}]}`
	fileJSON = `{"id":5101,"modId":238222,"isAvailable":true,"displayName":"jei 19","fileName":"jei-19.jar","releaseType":2,"fileDate":"2026-01-02T03:04:05Z","fileLength":10,
		"downloadUrl":"https://edge.forgecdn.net/files/5101/jei-19.jar","hashes":[{"value":"ABCDEF0123456789ABCDEF0123456789ABCDEF01","algo":1},{"value":"x","algo":2}],
		"gameVersions":["1.21.1","NeoForge","Server","Client"],"dependencies":[{"modId":1,"relationType":3},{"modId":2,"relationType":2},{"modId":3,"relationType":5},{"modId":4,"relationType":1},{"modId":5,"relationType":6}]}`
	closedJSON = `{"id":77,"name":"Cerrado","slug":"cerrado","classId":6,"links":{"websiteUrl":"https://malo.example/x"},"allowModDistribution":false}`
)

func TestIcon(t *testing.T) {
	s, _ := setup(t, goodKey)
	list, err := s.Projects(ctx, []string{"238222", "77"})
	if err != nil || len(list) != 2 || list[0].Icon != "https://media.forgecdn.net/avatars/thumbnails/29/69/256/256/x.png" || list[1].Icon != "" {
		t.Errorf("%+v %v", list, err)
	}
}

func setup(t *testing.T, key string) (*Source, *mctest.Fake) {
	t.Helper()
	fake := mctest.New(t)
	get := func() string { return key }
	client := fake.Client()
	client.Transport = guard{t, client.Transport}
	f := feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: "Colmena/prueba", HTTP: WithKey(client, get), Sleep: func(context.Context, time.Duration) error { return nil }})
	fake.Set(api+"mods", []byte(`{"data":[`+modJSON+`,`+closedJSON+`]}`))
	fake.Set(api+"mods/search", []byte(`{"data":[`+modJSON+`],"pagination":{"totalCount":41}}`))
	fake.Set(api+"mods/238222/files", []byte(`{"data":[`+fileJSON+`,{"id":9,"modId":238222,"isAvailable":true,"isServerPack":true},{"id":8,"modId":238222}]}`))
	fake.Set(api+"mods/238222/files/5101", []byte(`{"data":`+fileJSON+`}`))
	return New(f, get), fake
}

// guard comprueba que cada petición lleve la clave.
type guard struct {
	t    *testing.T
	next http.RoundTripper
}

func (g guard) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get(header) != goodKey {
		g.t.Errorf("%s sin clave", r.URL)
	}
	return g.next.RoundTrip(r)
}

func TestReading(t *testing.T) {
	s, _ := setup(t, goodKey)
	got, err := s.Search(ctx, content.Query{Kind: content.Mod, Text: "jei", MCVersion: "1.21.1", Loaders: []string{"neoforge"}})
	if err != nil || got.Total != 41 || len(got.Hits) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	h := got.Hits[0]
	if h.ID != "238222" || h.Author != "mezz" || h.Downloads != 350_000_000 || h.Kind != content.Mod || !slices.Equal(h.MCVersions, []string{"1.20.1", "1.21.1"}) ||
		!slices.Equal(h.Loaders, []string{"neoforge", "forge"}) || h.Latest.Number != "jei 19" || h.URL == "" {
		t.Errorf("%+v", h)
	}
	target, _ := content.TargetFor("neoforge", "1.21.1")
	list, err := s.Versions(ctx, "238222", target)
	if err != nil || len(list) != 1 {
		t.Fatalf("sin paquetes de servidor ni archivos retirados: %+v, %v", list, err)
	}
	v := list[0]
	if !target.Fits(v) || v.Channel != content.Beta || v.File.Algorithm != "sha1" || v.File.Sum != "abcdef0123456789abcdef0123456789abcdef01" || v.Manual != "" || v.Side != (content.Side{Client: content.SupportOptional, Server: content.SupportOptional}) {
		t.Errorf("%+v", v)
	}
	want := []content.Dependency{{ID: "1", Kind: content.Required}, {ID: "2", Kind: content.Optional}, {ID: "3", Kind: content.Incompatible}}
	if !slices.Equal(v.Dependencies, want) {
		t.Errorf("%+v", v.Dependencies)
	}
	if one, err := s.Version(ctx, "238222", "5101"); err != nil || one.ID != "5101" {
		t.Errorf("%+v, %v", one, err)
	}
	projects, err := s.Projects(ctx, []string{"238222", "77", "x"})
	if err != nil || len(projects) != 2 || projects[1].URL != "" {
		t.Errorf("%+v, %v", projects, err)
	}
	if i := s.Info(); !i.NeedsKey || !i.KeySet || len(s.Hosts()) != 2 {
		t.Errorf("%+v", i)
	}
	for _, id := range []string{"x", "-1", "0"} {
		if _, err := s.Version(ctx, "238222", id); !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := s.Version(ctx, "238222", "404"); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
}

// Quien no deja que otros programas descarguen sus archivos se respeta, aunque la API dé la dirección.
func TestDistributionIsRespected(t *testing.T) {
	no, yes := false, true
	f := modFile{ID: 7, ModID: 77, FileName: "a.jar", URL: "https://edge.forgecdn.net/a.jar", GameVersions: []string{"1.20.1", "Client"}}
	f.Hashes = append(f.Hashes, struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	}{"ab", 1})
	for name, c := range map[string]struct {
		m      mod
		url    string
		manual string
	}{
		"prohibido": {mod{ID: 77, ClassID: classMod, AllowDistribution: &no}, f.URL, "https://www.curseforge.com/projects/77"},
		"sin url":   {mod{ID: 77, ClassID: classMod, AllowDistribution: &yes}, "", "https://www.curseforge.com/projects/77"},
		"permitido": {mod{ID: 77, ClassID: classMod}, f.URL, ""},
	} {
		x := f
		x.URL = c.url
		v := x.view(c.m)
		if v.Manual != c.manual || (c.manual != "") != (v.File.URL == "") {
			t.Errorf("%s: %+v", name, v)
		}
		if v.Side.Server != content.SupportUnsupported || !slices.Equal(v.Loaders, []string{"forge"}) || v.Channel != content.Alpha {
			t.Errorf("%s: %+v", name, v)
		}
	}
	f.GameVersions, f.ServerPackID = []string{"1.20.1", "Server"}, 8
	if v := f.view(mod{ClassID: classModpack}); v.Side.Client != content.SupportUnsupported || v.Side.Server != content.SupportRequired || v.ServerPack != "8" {
		t.Errorf("%+v", v)
	}
	if v := f.view(mod{ClassID: classPlugin}); !slices.Equal(v.Loaders, []string{"bukkit"}) {
		t.Errorf("%+v", v)
	}
}

func TestPackFiles(t *testing.T) {
	s, fake := setup(t, goodKey)
	fake.Set(api+"mods/files", []byte(`{"data":[`+fileJSON+`,{"id":6,"modId":77,"fileName":"c.jar"},{"id":7,"modId":999}]}`))
	got, err := s.Files(ctx, []int{5101, 6, 7, 6})
	if err != nil || len(got) != 2 || got[0].Project.Name != "Just Enough Items" || got[1].Version.Manual == "" {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestKeyProblems(t *testing.T) {
	s, _ := setup(t, "")
	var p *content.Problem
	if _, err := s.Search(ctx, content.Query{}); !errors.As(err, &p) || p.Code != content.CodeKeyMissing {
		t.Errorf("%v", err)
	}
	s, fake := setup(t, goodKey)
	fake.Fail(http.StatusForbidden)
	if _, err := s.Search(ctx, content.Query{Text: "otra"}); err == nil || !strings.Contains(err.Error(), "rechazó la clave") {
		t.Errorf("%v", err)
	}
	client := fake.Client()
	if err := CheckKey(ctx, client, "Colmena/x", goodKey); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("%v", err)
	}
	fake.Fail(http.StatusInternalServerError)
	if err := CheckKey(ctx, client, "Colmena/x", goodKey); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("%v", err)
	}
	fake.Fail(0)
	fake.Set(api+"games/432", []byte(`{}`))
	if err := CheckKey(ctx, client, "Colmena/x", goodKey); err != nil {
		t.Error(err)
	}
	fake.Cut(true)
	if err := CheckKey(ctx, client, "Colmena/x", goodKey); !fault.Is(err, fault.KindUnavailable) || strings.Contains(err.Error(), goodKey) {
		t.Errorf("%v", err)
	}
}

// Una redirección no se lleva la clave a otro servidor.
func TestKeyStaysWithCurseForge(t *testing.T) {
	leaked := "nada"
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = r.Header.Get(header) }))
	defer other.Close()
	redirect := transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != apiHost {
			return http.DefaultTransport.RoundTrip(r)
		}
		if r.Header.Get(header) != goodKey {
			t.Error("a la API sí")
		}
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {other.URL}}, Body: http.NoBody, Request: r}, nil
	})
	resp, err := WithKey(&http.Client{Transport: redirect}, func() string { return goodKey }).Get(api + "x")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if leaked != "" {
		t.Errorf("llegó %q", leaked)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type memory struct {
	values map[string]string
	err    error
}

func (m *memory) Setting(_ context.Context, key string) (string, error) { return m.values[key], m.err }
func (m *memory) SetSetting(_ context.Context, key, value string) error {
	if m.err == nil {
		m.values[key] = value
	}
	return m.err
}
func (m *memory) SealSecret(name, secret string) string { return "cifrado:" + name + ":" + secret }
func (m *memory) OpenSecret(name, sealed string) (string, error) {
	secret, ok := strings.CutPrefix(sealed, "cifrado:"+name+":")
	if !ok {
		return "", errors.New("ilegible")
	}
	return secret, nil
}

func TestKey(t *testing.T) {
	m := &memory{values: map[string]string{}}
	k, err := LoadKey(ctx, m, m)
	if err != nil || k.Get() != "" {
		t.Fatal(err)
	}
	for _, bad := range []string{"corta", strings.Repeat("a", MaxKey+1), goodKey + "\r\nX: y", goodKey + "ñ"} {
		if err := k.Set(ctx, bad); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := k.Set(ctx, goodKey); err != nil || k.Get() != goodKey || !strings.HasPrefix(m.values[settingKey], "cifrado:") {
		t.Errorf("%v, %v", err, m.values)
	}
	if again, err := LoadKey(ctx, m, m); err != nil || again.Get() != goodKey {
		t.Errorf("%v", err)
	}
	m.values[settingKey] = "otra cosa"
	if again, err := LoadKey(ctx, m, m); err == nil || again == nil || again.Get() != "" {
		t.Errorf("%v", err)
	}
	if err := k.Set(ctx, ""); err != nil || k.Get() != "" || m.values[settingKey] != "" {
		t.Errorf("%v", err)
	}
	m.err = errors.New("disco lleno")
	if err := k.Set(ctx, goodKey); err == nil || k.Get() != "" {
		t.Error("si no se guarda, no se usa")
	}
}
