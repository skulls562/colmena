package content

import (
	"context"
	"crypto/sha1" //nolint:gosec // CurseForge no publica otra huella
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"testing"
)

// forge hace un jar de Forge. deps son bloques de dependencias ya escritos.
func forge(t testing.TB, id, extra string) []byte {
	return jar(t, map[string]string{"META-INF/mods.toml": extra + "\n[[mods]]\nmodId=\"" + id + "\"\ndisplayName=\"" + id + "\"\n"})
}

// needsForge es un jar que pide otro mod en ese lado, con la forma de la ficha real de Chipped para Forge 1.20.1.
func needsForge(t testing.TB, id, dep, side string) []byte {
	return jar(t, map[string]string{"META-INF/mods.toml": "[[mods]]\nmodId = \"" + id + "\"\n[[dependencies." + id + "]]\nmodId = \"minecraft\"\nmandatory = true\nside = \"BOTH\"\n" +
		"[[dependencies." + id + "]]\nmodId = \"" + dep + "\"\nmandatory = true\nversionRange = \"[3.1.1,)\"\nordering = \"NONE\"\nside = \"" + side + "\"\n"})
}

func sum1(b []byte) string { s := sha1.Sum(b); return hex.EncodeToString(s[:]) } //nolint:gosec // ver el import

var forgeOnly = []string{"forge"}

// sorter es una tienda que reconoce archivos y una carpeta con los mods de un pack.
type sorter struct {
	*fixture
	root *os.Root
	t    Target
}

func newSorter(t *testing.T) *sorter {
	f := setup(t, "forge")
	smart := &clever{shop: f.shop}
	f.Service = New(smart, smart)
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	target, _ := TargetFor("forge", "26.3")
	return &sorter{f, root, target}
}

// shopSays publica un mod diciendo de qué lado es.
func (s *sorter) shopSays(id string, body []byte, side Side, deps ...Dependency) {
	s.shop.publish(id, "1", 0, body, forgeOnly, deps...)
	p := s.shop.projects[id]
	p.Side = side
	s.shop.projects[id] = p
}

func (s *sorter) here(name string, body []byte) PackMod {
	s.write("tmp/"+name, string(body))
	return PackMod{File: "mods/" + name, Now: "tmp/" + name}
}

func (s *sorter) sort(mods ...PackMod) (map[string]PackMod, Sorted) {
	s.fixture.t.Helper()
	out, err := s.Sides(ctx, s.root, s.t, mods)
	if err != nil {
		s.fixture.t.Fatal(err)
	}
	got := map[string]PackMod{}
	for _, m := range out.Mods {
		got[m.File[len("mods/"):]] = m
	}
	return got, out
}

var clientSide = Side{SupportRequired, SupportUnsupported}

func TestSidesByEvidence(t *testing.T) {
	s := newSorter(t)
	freecam, menu, both, server := forge(t, "freecam", ""), forge(t, "menu", ""), forge(t, "jei", ""), forge(t, "chunky", "")
	s.shopSays("Freecam", freecam, clientSide)
	s.shopSays("Jei", both, Side{SupportOptional, SupportRequired})
	s.shopSays("Chunky", server, Side{SupportUnsupported, SupportRequired})
	tagged := s.here("menu.jar", menu)
	tagged.Side, tagged.Why = clientSide, WhyStore
	got, out := s.sort(s.here("freecam.jar", freecam), tagged, s.here("jei.jar", both), s.here("chunky.jar", server), s.here("propio.jar", forge(t, "propio", "")),
		s.here("cliente.jar", forge(t, "cliente", "clientSideOnly=true")), s.here("OptiFine.jar", forge(t, "optifine", "")), s.here("roto.jar", []byte("no es un zip")),
		PackMod{File: "mods/lejos.jar", Sum: sum1(freecam)})
	for name, want := range map[string]struct {
		group Group
		why   string
	}{
		"freecam.jar": {ClientSide, WhyStore}, "menu.jar": {ClientSide, WhyStore}, "jei.jar": {BothSides, ""}, "chunky.jar": {ServerSide, ""}, "propio.jar": {UnknownSide, ""},
		"cliente.jar": {ClientSide, WhyFile}, "OptiFine.jar": {ClientSide, WhyKnown}, "roto.jar": {UnknownSide, ""}, "lejos.jar": {ClientSide, WhyStore},
	} {
		if m := got[name]; m.Group != want.group || m.Why != want.why || m.Name == "" {
			t.Errorf("%s: %+v; quería %+v", name, m, want)
		}
	}
	if out.Gaps || out.Offline {
		t.Errorf("%+v", out)
	}
}

// La tienda dice que Athena es solo de cliente y que Chipped la necesita. Quien decide es el jar de Chipped.
func TestSidesRespectDependencies(t *testing.T) {
	athena := func(s *sorter) []byte {
		body := forge(t, "athena", "")
		s.shopSays("Athena", body, clientSide)
		return body
	}
	for name, c := range map[string]struct {
		side  string
		group Group
		why   string
	}{"solo en el cliente": {"CLIENT", ClientSide, WhyStore}, "en los dos": {"BOTH", BothSides, WhyNeeded}, "en el servidor": {"SERVER", BothSides, WhyNeeded}} {
		s := newSorter(t)
		chipped := needsForge(t, "chipped", "athena", c.side)
		a := athena(s)
		s.shopSays("Chipped", chipped, Side{SupportRequired, SupportRequired}, needs("Athena"))
		got, out := s.sort(s.here("athena.jar", a), s.here("chipped.jar", chipped))
		if m := got["athena.jar"]; m.Group != c.group || m.Why != c.why || (c.why == WhyNeeded) != slices.Equal(m.By, []string{"Chipped"}) || out.Gaps {
			t.Errorf("%s: %+v", name, m)
		}
		// Sin los jar no se sabe en qué lado hace falta: se dice, y no se quita.
		got, _ = s.sort(PackMod{File: "mods/athena.jar", Sum: sum512(a)}, PackMod{File: "mods/chipped.jar", Sum: sum512(chipped)})
		if m := got["athena.jar"]; m.Group != UnknownSide || m.Why != WhyUndecided || !slices.Equal(m.By, []string{"Chipped"}) {
			t.Errorf("%s, sin descargar: %+v", name, m)
		}
	}

	// Lo que necesita algo que se conserva también se conserva; lo que solo piden otros de cliente, no.
	s := newSorter(t)
	a, lib, menu, base := needsForge(t, "athena", "lib", "BOTH"), forge(t, "lib", "clientSideOnly=true"), needsForge(t, "menu", "base", "BOTH"), forge(t, "base", "")
	s.shopSays("Athena", a, clientSide)
	s.shopSays("Menu", menu, clientSide)
	s.shopSays("Base", base, clientSide)
	got, out := s.sort(s.here("a.jar", a), s.here("lib.jar", lib), s.here("menu.jar", menu), s.here("base.jar", base), s.here("c.jar", needsForge(t, "chipped", "athena", "BOTH")))
	if got["a.jar"].Group != BothSides || got["lib.jar"].Why != WhyNeeded || got["menu.jar"].Group != ClientSide || got["base.jar"].Group != ClientSide || out.Gaps {
		t.Errorf("%+v", got)
	}
	if _, out := s.sort(s.here("c.jar", needsForge(t, "chipped", "athena", "BOTH"))); !out.Gaps {
		t.Error("falta athena: hay que decirlo")
	}
	if _, out := s.sort(s.here("c.jar", needsForge(t, "chipped", "athena", "CLIENT"))); out.Gaps {
		t.Error("en el servidor no falta nada")
	}
}

func TestSidesWithoutNetwork(t *testing.T) {
	s := newSorter(t)
	body := forge(t, "freecam", "")
	s.shopSays("Freecam", body, clientSide)
	s.shop.err = errors.New("sin red")
	got, out := s.sort(s.here("a.jar", body), s.here("b.jar", forge(t, "b", "clientSideOnly=true")))
	if !out.Offline || got["a.jar"].Group != UnknownSide || got["b.jar"].Group != ClientSide {
		t.Errorf("%+v %+v", out, got)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Sides(stopped, s.root, s.t, []PackMod{s.here("a.jar", body)}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelado: %v", err)
	}
}

// Dejar fuera un mod de cliente no puede acabar en «falta Athena» ni impedir quitarlo a mano.
func TestAuditAcceptsClientSideDependencies(t *testing.T) {
	s := newSorter(t)
	athena, chipped := forge(t, "athena", ""), needsForge(t, "chipped", "athena", "CLIENT")
	s.shopSays("Athena", athena, clientSide)
	s.shopSays("Chipped", chipped, Side{SupportRequired, SupportRequired}, needs("Athena"))
	s.write("mods/athena.jar", string(athena))
	s.write("mods/chipped.jar", string(chipped))
	if _, err := s.Adopt(ctx, s.root, s.t, "ana", Pack{Name: "P"}); err != nil {
		t.Fatal(err)
	}
	if got := s.codes(); len(got) != 1 || got["client_only"].Items[0] != "mods/athena.jar" {
		t.Errorf("%+v", got)
	}
	if _, err := s.Remove(ctx, s.place, "tienda", "Athena", false); err != nil {
		t.Errorf("Chipped solo la pide en el cliente: %v", err)
	}
	if got := s.codes(); len(got) != 0 {
		t.Errorf("%+v", got)
	}

	// Con un jar que no dice nada manda lo que apuntó el pack.
	s = newSorter(t)
	quiet := forge(t, "quiet", "")
	s.shopSays("Quiet", quiet, Side{SupportRequired, SupportRequired}, needs("Athena"))
	s.write("mods/quiet.jar", string(quiet))
	if _, err := s.Adopt(ctx, s.root, s.t, "ana", Pack{Name: "P"}); err != nil {
		t.Fatal(err)
	}
	if got := s.codes(); got["missing_dependency"].Code == "" {
		t.Errorf("%+v", got)
	}
	if _, err := s.Adopt(ctx, s.root, s.t, "ana", Pack{Name: "P", LeftOut: []LeftOut{{Name: "Athena", File: "athena.jar", Why: WhyStore, Source: "tienda", ID: "Athena"}}}); err != nil {
		t.Fatal(err)
	}
	if got := s.codes(); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
