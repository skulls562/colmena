package versions

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/mctest"
)

var ctx = context.Background()

type fixture struct {
	*Service
	fake *mctest.Fake
	now  time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{fake: mctest.New(t), now: time.Now()}
	f.Service = New(feed.New(feed.Options{
		CacheDir: t.TempDir(), HTTP: f.fake.Client(),
		Now:   func() time.Time { return f.now },
		Sleep: func(context.Context, time.Duration) error { return nil },
	}))
	return f
}

func TestCompareAndJava(t *testing.T) {
	sorted := []string{"1.8", "1.8.8", "1.12.2", "1.16.5", "1.17", "1.17.1", "1.18", "1.20.4", "1.20.5", "1.21", "1.21.1", "1.21.11", "26.1", "26.1.2", "26.4.1"}
	java := []int{8, 8, 8, 8, 16, 16, 17, 17, 21, 21, 21, 21, 25, 25, 25}
	for i := range sorted {
		if JavaFor(sorted[i]) != java[i] {
			t.Errorf("Java de %s = %d", sorted[i], JavaFor(sorted[i]))
		}
		if i > 0 && (Compare(sorted[i-1], sorted[i]) >= 0 || Compare(sorted[i], sorted[i-1]) <= 0) {
			t.Errorf("%s debe ir antes que %s", sorted[i-1], sorted[i])
		}
	}
	if Compare("1.21", "1.21.0") != 0 {
		t.Error("1.21 y 1.21.0 son la misma")
	}
	for id, want := range map[string]bool{"1.21": true, "26.4.1": true, "26.4.1-rc-4": false, "26w14a": false, "": false, "1": false, "1.2.3.4": false, "../x": false} {
		if IsRelease(id) != want {
			t.Errorf("IsRelease(%q)", id)
		}
	}
}

func TestVersions(t *testing.T) {
	f := setup(t)
	for software, want := range map[string]struct{ stable, unstable, absent string }{
		Vanilla:  {"26.4.1", "", "26.4.1-rc-4"},
		Paper:    {"26.3", "26.4.1", "1.7.10"},
		Folia:    {"26.3", "1.20.6", "26.4.1"},
		Velocity: {"4.4.1", "", "4.4.2-SNAPSHOT"},
		Purpur:   {"26.3", "26.4.1", "1.8.8"},
		Fabric:   {"26.4.1", "", "1.12.2"},
		Quilt:    {"26.3", "", "26.4.1"},
		NeoForge: {"1.21.1", "26.4.1", "26.1"},
		Forge:    {"1.20.1", "26.4.1", "1.7.10"},
	} {
		list, err := f.Versions(ctx, software)
		if err != nil {
			t.Errorf("%s: %v", software, err)
			continue
		}
		if list.Offline || list.CachedAt.IsZero() {
			t.Errorf("%s: origen %+v", software, list)
		}
		find := func(id string) *Version {
			i := slices.IndexFunc(list.Versions, func(v Version) bool { return v.ID == id })
			if i < 0 {
				return nil
			}
			return &list.Versions[i]
		}
		if v := find(want.stable); v == nil || !v.Stable || v.JavaMajor < 8 || (software != Velocity && v.ReleasedAt.IsZero()) {
			t.Errorf("%s %s = %+v", software, want.stable, v)
		}
		if want.unstable != "" {
			if v := find(want.unstable); v == nil || v.Stable {
				t.Errorf("%s %s = %+v, se esperaba inestable", software, want.unstable, v)
			}
		}
		if v := find(want.absent); v != nil {
			t.Errorf("%s no debe ofrecer %s", software, want.absent)
		}
		if !slices.IsSortedFunc(list.Versions, func(a, b Version) int { return Compare(b.ID, a.ID) }) {
			t.Errorf("%s: lista desordenada", software)
		}
	}
	if _, err := f.Versions(ctx, "spigot"); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("software desconocido: %v", err)
	}
}

func TestResolve(t *testing.T) {
	f := setup(t)
	for _, c := range []struct {
		software, mc, want, build string
		java                      int
		algorithm, url            string
	}{
		{Vanilla, "26.4.1", "26.4.1", "26.4.1", 25, SHA1, "https://piston-data.mojang.com/"},
		{Vanilla, "latest", "26.4.1", "26.4.1", 25, SHA1, "https://piston-data.mojang.com/"},
		{Paper, "latest", "26.3", "278", 25, SHA256, "https://fill-data.papermc.io/"},
		{Paper, "1.21.11", "1.21.11", "133", 21, SHA256, "https://fill-data.papermc.io/"},
		{Velocity, "latest", "4.4.1", "1", 25, SHA256, "https://fill-data.papermc.io/"},
		{Folia, "26.3", "26.3", "31", 25, SHA256, "https://fill-data.papermc.io/"},
		{Purpur, "26.3", "26.3", "2662", 25, MD5, "https://api.purpurmc.org/v2/purpur/26.3/2662/download"},
		{Fabric, "1.16.5", "1.16.5", "0.20.1", 8, SHA256, "https://maven.fabricmc.net/"},
		{Quilt, "26.3", "26.3", "0.30.2", 25, SHA256, "https://maven.quiltmc.org/"},
		{NeoForge, "26.3", "26.3", "26.3.0.119", 25, SHA256, "https://maven.neoforged.net/"},
		{NeoForge, "1.21.1", "1.21.1", "21.1.209", 21, SHA256, "https://maven.neoforged.net/"},
		{Forge, "1.20.1", "1.20.1", "47.4.32", 17, SHA256, "https://maven.minecraftforge.net/"},
	} {
		r, err := f.Resolve(ctx, c.software, c.mc)
		if err != nil {
			t.Errorf("%s %s: %v", c.software, c.mc, err)
			continue
		}
		if r.Software != c.software || r.MCVersion != c.want || r.Build != c.build || r.JavaMajor != c.java ||
			r.File.Algorithm != c.algorithm || !strings.HasPrefix(r.File.URL, c.url) || !trusted(r.File) {
			t.Errorf("%s %s = %+v", c.software, c.mc, r)
		}
		if needs := c.software == Fabric || c.software == Quilt; needs != (r.Vanilla != nil) {
			t.Errorf("%s: servidor oficial = %v", c.software, r.Vanilla)
		}
		if (r.LogConfig != nil) != (c.mc == "1.16.5") {
			t.Errorf("%s %s: configuración de registro = %v", c.software, c.mc, r.LogConfig)
		}
	}
}

func TestResolveBuild(t *testing.T) {
	f := setup(t)
	for _, c := range []struct{ software, mc, build, url string }{
		{Fabric, "26.3", "0.20.1", "https://maven.fabricmc.net/"}, {Quilt, "26.3", "0.30.2", "https://maven.quiltmc.org/"},
		{NeoForge, "1.21.1", "21.1.209", "https://maven.neoforged.net/"}, {Forge, "1.20.1", "47.4.32", "https://maven.minecraftforge.net/"},
	} {
		r, err := f.ResolveBuild(ctx, c.software, c.mc, c.build)
		if err != nil || r.Build != c.build || r.MCVersion != c.mc || !strings.HasPrefix(r.File.URL, c.url) {
			t.Errorf("%s: %+v, %v", c.software, r, err)
		}
	}
	for _, c := range []struct{ software, mc, build string }{
		{Fabric, "26.3", "0.0.1"}, {Quilt, "26.3", "9.9.9"}, {NeoForge, "26.3", "21.1.209"}, {Forge, "1.20.1", "1.0.0"},
		{Paper, "26.3", "278"}, {Fabric, Latest, "0.20.1"}, {Forge, "1.20.1", "../x"}, {Forge, "1.20.1", "1..2"},
	} {
		if _, err := f.ResolveBuild(ctx, c.software, c.mc, c.build); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%s %s %s: %v", c.software, c.mc, c.build, err)
		}
	}
}

func TestResolveRejects(t *testing.T) {
	f := setup(t)
	for _, c := range []struct{ software, mc, text string }{
		{Paper, "26.4.1", "compilación estable"},
		{Purpur, "26.4.1", "compilación estable"},
		{NeoForge, "26.4.1", "compilación estable"},
		{Forge, "1.21.9", "compilación estable"},
		{Paper, "1.99", "elige otra"},
		{Purpur, "1.99", "elige otra"},
		{Fabric, "1.99", "elige otra"},
		{Quilt, "26.4.1", "elige otra"},
		{NeoForge, "1.20.6", "elige otra"},
		{Forge, "1.99", "elige otra"},
		{Vanilla, "1.99", "elige otra"},
		{Vanilla, "1.7.10", "elige otra"},
		{Vanilla, "26.4.1-rc-4", "elige otra"},
		{Paper, "../../x", "elige otra"},
		{"spigot", "1.21", "no existe"},
	} {
		if _, err := f.Resolve(ctx, c.software, c.mc); !fault.Is(err, fault.KindInvalid) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s %s: %v", c.software, c.mc, err)
		}
	}
}

// Una respuesta manipulada no puede llevar la descarga a otro sitio ni quitar la huella.
func TestResolveOnlyTrustsKnownHosts(t *testing.T) {
	const builds = "https://fill.papermc.io/v3/projects/paper/versions/26.3/builds"
	sum := strings.Repeat("a", 64)
	for name, download := range map[string]string{
		"otro sitio": `{"url":"https://malo.example/v1/objects/x.jar","checksums":{"sha256":"` + sum + `"}}`,
		"sin https":  `{"url":"http://fill-data.papermc.io/v1/objects/x.jar","checksums":{"sha256":"` + sum + `"}}`,
		"parecido":   `{"url":"https://fill-data.papermc.io.malo.example/v1/objects/x.jar","checksums":{"sha256":"` + sum + `"}}`,
		"sin huella": `{"url":"https://fill-data.papermc.io/v1/objects/x.jar"}`,
		"subcarpeta": `{"url":"https://fill-data.papermc.io/v1/objects/../../x.jar","checksums":{"sha256":"` + sum + `"}}`,
	} {
		f := setup(t)
		f.fake.Set(builds, []byte(`[{"id":1,"channel":"STABLE","downloads":{"server:default":`+download+`}}]`))
		if r, err := f.Resolve(ctx, Paper, "26.3"); !fault.Is(err, fault.KindUnavailable) {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
}

// Fabric no debe pedir el .sha256 de una URL que no sea de su Maven confiable.
func TestFabricDoesNotFetchUntrustedSum(t *testing.T) {
	const installers = "https://meta.fabricmc.net/v2/versions/installer"
	for name, badURL := range map[string]string{
		"otro sitio": "https://malo.example/fabric-installer.jar",
		"sin https":  "http://maven.fabricmc.net/net/fabricmc/fabric-installer/1.0/fabric-installer-1.0.jar",
		"subcarpeta": "https://maven.fabricmc.net/net/fabricmc/../../otro.jar",
		"con query":  "https://maven.fabricmc.net/net/fabricmc/fabric-installer/1.0/x.jar?a=1",
		"otro host":  "https://piston-data.mojang.com/v1/objects/x.jar",
	} {
		f := setup(t)
		f.fake.Set(installers, []byte(`[{"version":"1.0.0","stable":true,"url":"`+badURL+`"}]`))
		if r, err := f.Resolve(ctx, Fabric, "26.3"); !fault.Is(err, fault.KindUnavailable) {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
		for _, hit := range f.fake.Hits() {
			if strings.Contains(hit, "malo.example") || strings.HasSuffix(hit, ".sha256") {
				t.Errorf("%s: consultó %s antes de validar la URL", name, hit)
			}
		}
	}
}

func TestMojangRecordIsVerified(t *testing.T) {
	f := setup(t)
	for _, v := range must(f.manifest(ctx)).Versions {
		if v.ID == "26.3" {
			f.fake.Set(v.URL, []byte(`{"downloads":{"server":{"url":"https://piston-data.mojang.com/v1/objects/x","sha1":"`+strings.Repeat("a", 40)+`"}}}`))
		}
	}
	if _, err := f.Resolve(ctx, Vanilla, "26.3"); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("ficha alterada: %v", err)
	}
	// Otros programas solo la usan para saber el Java: tiran de la tabla.
	if r, err := f.Resolve(ctx, Paper, "26.3"); err != nil || r.JavaMajor != 25 {
		t.Errorf("%+v, %v", r, err)
	}
}

func must[T any](v T, _ feed.Origin, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestOffline(t *testing.T) {
	f := setup(t)
	first, err := f.Versions(ctx, Paper)
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * listTTL)
	f.fake.Cut(true)
	old, err := f.Versions(ctx, Paper)
	if err != nil || !old.Offline || len(old.Versions) != len(first.Versions) || f.now.Sub(old.CachedAt) < listTTL {
		t.Fatalf("sin red: %+v, %v", old, err)
	}
	if _, err := f.Versions(ctx, Purpur); !fault.Is(err, fault.KindUnavailable) || !strings.Contains(err.Error(), "api.purpurmc.org") {
		t.Errorf("sin red ni copia: %v", err)
	}
}

// GraphQL responde 200 también cuando falla.
func TestGraphQLErrorsAreFailures(t *testing.T) {
	for _, bad := range []string{`{"errors":[{"message":"x"}]}`, `{}`} {
		f := setup(t)
		f.fake.Set("https://fill.papermc.io/graphql-paper", []byte(bad))
		if _, err := f.Versions(ctx, Paper); !fault.Is(err, fault.KindUnavailable) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestVelocityJava(t *testing.T) {
	for v, want := range map[string]int{"3.1.0": 17, "3.4.0": 17, "3.5.1": 21, "4.4.1": 25} {
		if got := velocityJava(v); got != want {
			t.Errorf("%s: %d", v, got)
		}
	}
}

func TestLogConfig(t *testing.T) {
	for mc, want := range map[string]string{"1.8.8": "17-111", "1.11.2": "17-111", "1.12": "112-116", "1.16.5": "112-116", "1.17": "", "26.3": ""} {
		got := logConfig(mc)
		if (got == nil) != (want == "") || (got != nil && (!strings.Contains(got.URL, want) || !trusted(*got))) {
			t.Errorf("%s: %+v", mc, got)
		}
	}
}

func TestCatalog(t *testing.T) {
	for _, s := range Catalog() {
		if s.Name == "" || s.Description == "" || !IsRelease(s.Oldest) || (s.Kind == KindMods) != (s.Loader != "") {
			t.Errorf("%+v", s)
		}
	}
}
