//go:build net

package recipes

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/modrinth"
)

// TestRecipesAgainstTheRealStore resuelve cada receta contra Modrinth de verdad en una versión asentada de
// Minecraft: ningún id puede haber desaparecido y lo que no es opcional tiene que tener versión.
func TestRecipesAgainstTheRealStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := modrinth.Limit(&http.Client{Timeout: 30 * time.Second})
	shop := content.New(nil, modrinth.New(feed.New(feed.Options{CacheDir: t.TempDir(), UserAgent: "Colmena/prueba (+https://github.com/skulls562/colmena)", HTTP: client})))
	all, err := List("")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		var ids []string
		for _, i := range r.Items {
			ids = append(ids, i.ID)
		}
		cards, err := shop.Lookup(ctx, modrinth.ID, ids)
		if err != nil || len(cards) != len(ids) {
			t.Errorf("%s: %d de %d proyectos, %v", r.ID, len(cards), len(ids), err)
		}
		for _, card := range cards {
			for _, i := range r.Items {
				if i.ID == card.ID && !content.Resembles(i.Name, card.Name) && !content.Resembles(i.Name, card.Slug) {
					t.Errorf("%s: %s es «%s», no «%s»", r.ID, i.ID, card.Name, i.Name)
				}
			}
		}
		for _, mc := range []string{"26.2", "26.3", "26.4.1", "1.21.11"} {
			target, err := content.TargetFor(r.Software[0], mc)
			if err != nil {
				t.Fatal(err)
			}
			seen, err := shop.Forecast(ctx, modrinth.ID, target, nil, ids)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range seen.Skipped {
				t.Logf("%s en %s: falta %s (%s)", r.ID, target.Name(), x.Name, x.Reason)
			}
			if mc == "26.2" && len(seen.Skipped) > 1 {
				t.Errorf("%s: faltan %d en %s", r.ID, len(seen.Skipped), target.Name())
			}
		}
	}
}
