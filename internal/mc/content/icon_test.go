package content

import (
	"context"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

// gallery es una tienda de mentira que publica iconos y cuenta las consultas de fichas.
type gallery struct {
	*shop
	asked int
}

func (g *gallery) IconHosts() []string { return []string{"cdn." + host} }

func (g *gallery) Projects(ctx context.Context, ids []string) ([]Project, error) {
	g.asked++
	return g.shop.Projects(ctx, ids)
}

func TestIconsComeFromTheStore(t *testing.T) {
	f := setup(t, "fabric")
	g := &gallery{shop: f.shop}
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	f.install("A") // instalado antes de que hubiera iconos: no hay nada anotado
	f.install("B")
	a := f.shop.projects["A"]
	a.Icon = "https://cdn." + host + "/a.webp"
	f.shop.projects["A"] = a
	f.Service = New(f.shop, g)

	if !f.HasIcon("tienda", "A") || f.HasIcon("nadie", "A") || f.HasIcon("tienda", "../a") {
		t.Error("mientras no se sabe, puede tener")
	}
	if _, _, _, err := f.List(ctx, f.dir, true); err != nil {
		t.Fatal(err)
	}
	if g.asked != 1 {
		t.Errorf("una consulta para todo lo instalado, no %d", g.asked)
	}
	address, hosts, err := f.Icon(ctx, "tienda", "A")
	if err != nil || address != a.Icon || len(hosts) != 1 || g.asked != 1 {
		t.Errorf("%q %q %v (%d consultas)", address, hosts, err, g.asked)
	}
	if f.HasIcon("tienda", "B") {
		t.Error("B no tiene y ya se sabe")
	}
	if address, _, err := f.Icon(ctx, "tienda", "nada"); err != nil || address != "" {
		t.Errorf("%q %v", address, err)
	}
	if _, _, err := f.Icon(ctx, "nadie", "A"); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
}

func TestJarIcon(t *testing.T) {
	f := setup(t, "fabric")
	with := func(descriptor string, more map[string]string) string {
		more["fabric.mod.json"] = descriptor
		return string(jar(t, more))
	}
	f.write("mods/uno.jar", with(`{"id":"uno","icon":"assets/uno/icon.png"}`, map[string]string{"assets/uno/icon.png": "imagen"}))
	f.write("mods/varios.jar.disabled", with(`{"id":"varios","icon":{"16":"16.png","128":"128.png","512":"512.png"}}`, map[string]string{"16.png": "a", "128.png": "b", "512.png": "c"}))
	f.write("mods/falta.jar", with(`{"id":"falta","icon":"no.png"}`, map[string]string{}))
	f.write("mods/fuera.jar", with(`{"id":"fuera","icon":"../../server.properties"}`, map[string]string{}))
	f.write("mods/enorme.jar", with(`{"id":"enorme","icon":"x.png"}`, map[string]string{"x.png": strings.Repeat("x", maxJarIcon+1)}))
	f.write("mods/sin.jar", with(`{"id":"sin"}`, map[string]string{}))
	f.write("server.properties", "secreto=1")
	want := map[string]string{"uno": "imagen", "varios": "b"}
	for _, i := range f.list() {
		got, err := f.JarIcon(ctx, f.dir, i.Source, i.ID)
		if string(got) != want[i.Name] || (err == nil) != (want[i.Name] != "") || err != nil && !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%s: %q %v", i.Name, got, err)
		}
		if i.Name == "sin" && i.OwnIcon() != "" {
			t.Error("no trae icono")
		}
	}
	forge := setup(t, "neoforge")
	forge.write("mods/f.jar", string(jar(t, map[string]string{"META-INF/neoforge.mods.toml": "logoFile=\"logo.png\"\n[[mods]]\nmodId=\"f\"\n", "logo.png": "logo"})))
	if got, err := forge.JarIcon(ctx, forge.dir, "", forge.list()[0].ID); err != nil || string(got) != "logo" {
		t.Errorf("%q %v", got, err)
	}
}
