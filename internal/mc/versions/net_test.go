//go:build net

package versions

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/netguard"
)

// TestRealSources comprueba cada fuente contra Internet: que la lista no venga vacía, que la
// última estable se resuelva y que su descarga exista. go test -tags net ./internal/mc/...
func TestRealSources(t *testing.T) {
	const agent = "Colmena/0.0.0-prueba (+https://github.com/skulls562/colmena)"
	s := New(feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: agent}))
	client := netguard.Policy{HTTPSOnly: true}.Client(time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cases := map[string][]string{
		Vanilla: {Latest, "1.21.11", "1.16.5", "1.8.8"}, Paper: {Latest, "1.21.11", "1.20.6", "1.16.5", "1.8.8"}, Folia: {Latest},
		Velocity: {Latest}, Purpur: {Latest, "1.20.6"}, Fabric: {Latest, "1.16.5"}, Quilt: {Latest, "1.21.11"},
		NeoForge: {Latest, "1.21.1"}, Forge: {Latest, "1.20.1", "1.16.5", "1.12.2"},
	}
	for software, versions := range cases {
		list, err := s.Versions(ctx, software)
		if err != nil || len(list.Versions) < 5 || list.Offline {
			t.Errorf("%s: %d versiones, %v", software, len(list.Versions), err)
			continue
		}
		for _, mc := range versions {
			r, err := s.Resolve(ctx, software, mc)
			if err != nil {
				t.Errorf("%s %s: %v", software, mc, err)
				continue
			}
			for _, f := range []*File{&r.File, r.Vanilla, r.LogConfig} {
				if f == nil {
					continue
				}
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
				req.Header.Set("User-Agent", agent)
				resp, err := client.Do(req)
				if err != nil {
					t.Errorf("%s: %v", f.URL, err)
					continue
				}
				resp.Body.Close() // basta con saber que está
				if resp.StatusCode != http.StatusOK || (f.Size > 0 && resp.ContentLength > 0 && resp.ContentLength != f.Size) {
					t.Errorf("%s: %s, %d bytes de %d", f.URL, resp.Status, resp.ContentLength, f.Size)
				}
			}
			t.Logf("%-8s %-8s → %-8s build %-12s Java %d %s", software, mc, r.MCVersion, r.Build, r.JavaMajor, r.File.Algorithm)
		}
	}
}
