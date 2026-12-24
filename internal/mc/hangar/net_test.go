//go:build net

package hangar

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/netguard"
)

// TestRealHangar comprueba contra Internet lo que usa Colmena de Hangar.
// go test -tags net ./internal/mc/...
func TestRealHangar(t *testing.T) {
	const agent = "Colmena/0.0.0-prueba (+https://github.com/skulls562/colmena)"
	s := New(feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: agent}))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	paper, _ := content.TargetFor("paper", "1.21.11")
	r, err := s.Search(ctx, content.Query{Kind: content.Plugin, Text: "ViaBackwards", MCVersion: paper.MCVersion, Loaders: paper.Loaders})
	if err != nil || len(r.Hits) == 0 || r.Hits[0].Name != "ViaBackwards" {
		t.Fatalf("%+v, %v", r, err)
	}
	popular, err := s.Search(ctx, content.Query{Kind: content.Plugin})
	if err != nil || len(popular.Hits) < 2 || popular.Hits[0].Downloads < popular.Hits[1].Downloads {
		t.Errorf("sin texto, por descargas: %v", err)
	}
	list, err := s.Versions(ctx, r.Hits[0].ID, paper)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := content.Pick(list, paper, content.Alpha)
	if !ok || !paper.Fits(v) || v.Channel != content.Release || !slices.ContainsFunc(v.Dependencies, func(d content.Dependency) bool { return d.Name == "ViaVersion" && d.Kind == content.Required }) {
		t.Fatalf("%+v", v)
	}
	if same, err := s.Version(ctx, "", v.ID); err != nil || same.File != v.File {
		t.Errorf("%+v, %v", same, err)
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
	t.Logf("ViaBackwards %s, %d bytes", v.Number, v.File.Size)
}
