//go:build net

package modrinth

import (
	"context"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/netguard"
)

// TestRealModrinth comprueba contra Internet lo que usa Colmena de Modrinth: búsqueda, versiones,
// dependencias, reconocimiento por huella, actualizaciones y una descarga con su SHA-512.
// go test -tags net ./internal/mc/...
func TestRealModrinth(t *testing.T) {
	const agent = "Colmena/0.0.0-prueba (+https://github.com/skulls562/colmena)"
	client := netguard.Policy{HTTPSOnly: true}.Client(time.Minute)
	s := New(feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: agent, HTTP: Limit(client)}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	paper, _ := content.TargetFor("paper", "1.21.11")
	fabric, _ := content.TargetFor("fabric", "1.21.11")

	for _, q := range []content.Query{
		{Kind: content.Plugin, Text: "viabackwards", Loaders: paper.Loaders, MCVersion: paper.MCVersion}, {Kind: content.Mod, Text: "lithium", Loaders: fabric.Loaders, MCVersion: fabric.MCVersion},
		{Kind: content.Modpack}, {Kind: content.Plugin, Page: 2},
	} {
		r, err := s.Search(ctx, q)
		if err != nil || len(r.Hits) == 0 || r.Total == 0 || r.Hits[0].Latest.Number == "" {
			t.Errorf("%+v: %d resultados, %v", q, len(r.Hits), err)
			continue
		}
		if q.Text != "" && r.Hits[0].Slug != q.Text {
			t.Errorf("buscando %s sale antes %s", q.Text, r.Hits[0].Slug)
		}
	}
	list, err := s.Versions(ctx, "viabackwards", paper)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := content.Pick(list, paper, content.Alpha)
	if !ok || !paper.Fits(v) || !slices.ContainsFunc(v.Dependencies, func(d content.Dependency) bool { return d.ID == "P1OZGk5p" && d.Kind == content.Required }) {
		t.Fatalf("%+v", v)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	in := install.New(netguard.Policy{HTTPSOnly: true}.Client(0), agent)
	if err := content.FetchFrom(ctx, in, root, s.Hosts(), install.File{URL: v.File.URL, Algorithm: v.File.Algorithm, Sum: v.File.Sum, Dest: "x.jar", Max: 64 << 20}); err != nil {
		t.Error(err)
	}
	known, err := s.Identify(ctx, []string{v.File.Sum})
	if err != nil || known[v.File.Sum].ID != v.ID {
		t.Errorf("%+v, %v", known, err)
	}
	oldest := slices.MinFunc(list, func(a, b content.Version) int { return a.Published.Compare(b.Published) })
	latest, err := s.Latest(ctx, []string{oldest.File.Sum}, paper, []content.Channel{content.Release})
	if err != nil || latest[oldest.File.Sum].Channel != content.Release {
		t.Errorf("%+v, %v", latest, err)
	}
	projects, err := s.Projects(ctx, []string{"AANobbMI", "P7dR8mSH"})
	if err != nil || len(projects) != 2 {
		t.Fatalf("%+v, %v", projects, err)
	}
	for _, p := range projects {
		if (p.Slug == "sodium") != (p.Side.Server == content.SupportUnsupported) {
			t.Errorf("%s: %+v", p.Slug, p.Side)
		}
	}
	resp, err := client.Get(api + "tag/loader")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Ratelimit-Remaining") == "" || resp.Header.Get("X-Ratelimit-Reset") == "" {
		t.Errorf("cabeceras de límite: %v", resp.Header)
	}
	t.Logf("ViaBackwards %s, %d bytes", v.Number, v.File.Size)
}
