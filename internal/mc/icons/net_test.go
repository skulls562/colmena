//go:build net

package icons_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/library"
)

type noKey struct{}

func (noKey) Setting(context.Context, string) (string, error)  { return "", nil }
func (noKey) SetSetting(context.Context, string, string) error { return nil }
func (noKey) SealSecret(_, _ string) string                    { return "" }
func (noKey) OpenSecret(_, _ string) (string, error)           { return "", nil }

// TestRealIcons comprueba contra Internet que los iconos de las tiendas salen de los servidores admitidos.
// go test -tags net ./internal/mc/...
func TestRealIcons(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	l, err := library.New(ctx, library.Options{DataDir: filepath.Join(t.TempDir(), "x"), UserAgent: "Colmena/0.0.0-prueba (+https://github.com/skulls562/colmena)", Settings: noKey{}, Sealer: noKey{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"modrinth", "hangar"} {
		found, err := l.Content.Search(ctx, source, content.Query{Kind: content.Plugin})
		if err != nil || len(found.Hits) == 0 {
			t.Fatalf("%s: %v", source, err)
		}
		got := 0
		for _, h := range found.Hits {
			address, hosts, err := l.Content.Icon(ctx, source, h.ID)
			if err != nil {
				t.Fatal(err)
			}
			if address == "" {
				got++ // no tiene, y es una respuesta válida
				continue
			}
			if data, kind := l.Icons.Get(ctx, address, hosts); data != nil {
				got++
			} else {
				t.Errorf("%s %s: %s %q", source, h.Name, address, kind)
			}
		}
		t.Logf("%s: %d de %d", source, got, len(found.Hits))
	}
}
