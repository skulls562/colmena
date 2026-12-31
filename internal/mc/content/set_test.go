package content

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/server"
)

// mall descarga de varias tiendas de mentira.
type mall []*shop

func (m mall) Fetch(ctx context.Context, root *os.Root, f install.File) error {
	i := slices.IndexFunc(m, func(s *shop) bool { return s.files[f.URL] != nil })
	return m[max(i, 0)].Fetch(ctx, root, f)
}

// setupMall es una instancia de Fabric con dos tiendas: la de siempre y «otra».
func setupMall(t *testing.T) (*fixture, *shop) {
	t.Helper()
	f, other := setup(t, "fabric"), newShop("otra")
	f.Service = New(mall{f.shop, other}, f.shop, other)
	return f, other
}

func wanted(source, id string) SetItem {
	return SetItem{Source: source, ID: id, Name: id, Enabled: true}
}

func (f *fixture) order(replace bool, items ...SetItem) SetOrder {
	return SetOrder{Software: "fabric", MCVersion: "26.3", Items: items, Replace: replace}
}

// apply enseña y aplica un conjunto, y comprueba que hace lo que enseñó.
func (f *fixture) apply(o SetOrder) SetPlan {
	f.t.Helper()
	seen, err := f.PlanSet(ctx, f.dir, o)
	if err != nil {
		f.t.Fatal(err)
	}
	done, _, err := f.ApplySet(ctx, f.place, o, func(p SetPlan) error {
		if len(p.Install) != len(seen.Install) || len(p.Remove) != len(seen.Remove) || len(p.Change) != len(seen.Change) {
			f.t.Errorf("enseñó %+v y hace %+v", seen, p)
		}
		return nil
	}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return done
}

func (f *fixture) undo() {
	f.t.Helper()
	if _, err := f.Rollback(ctx, f.place); err != nil {
		f.t.Fatal(err)
	}
}

func itemNames(list []Item) []string {
	out := []string{}
	for _, i := range list {
		out = append(out, i.Name)
	}
	return out
}

func TestSetMixesStoresInOneChange(t *testing.T) {
	f, other := setupMall(t)
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly, needs("Lib"))
	f.shop.publish("A", "2", 5, fabric(t, "a", ""), fabricOnly, needs("Lib"))
	other.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	other.publish("C", "1", 0, fabric(t, "c", ""), fabricOnly, needs("falta"))
	f.write("mods/mio.jar", string(fabric(t, "mio", "")))

	pinned, off := wanted("tienda", "A"), wanted("otra", "C")
	pinned.VersionID, pinned.Version, off.Enabled = "A-v1", "1", false
	o := f.order(false, pinned, wanted("otra", "B"), off, wanted("otra", "nada"))
	seen, err := f.PlanSet(ctx, f.dir, o)
	if err != nil || len(seen.Install) != 4 || len(seen.Skipped) != 1 || seen.Skipped[0].Name != "nada" || !slices.Equal(itemNames(seen.Manual), []string{"mio"}) {
		t.Fatalf("%+v %v", seen, err)
	}
	f.expect("mio.jar") // mirar no cambia nada
	f.apply(o)
	f.expect("A-1.jar", "B-1.jar", "C-1.jar.disabled", "Lib-1.jar", "mio.jar")
	if a, lib := f.item("A"), f.item("Lib"); !a.Requested || lib.Requested {
		t.Errorf("%+v %+v", a, lib)
	}
	again := f.apply(o)
	if len(again.Install) != 0 || again.Same != 3 {
		t.Errorf("repetido no hace nada: %+v", again)
	}
	undone, err := f.Rollback(ctx, f.place)
	if err != nil || undone.Action != ActionSet || !slices.Contains(undone.Names, "B") {
		t.Errorf("%+v %v", undone, err)
	}
	f.expect("mio.jar")
	if _, err := f.Rollback(ctx, f.place); !fault.Is(err, fault.KindConflict) {
		t.Errorf("era un solo cambio: %v", err)
	}
}

// Una dependencia que el conjunto trae de otra tienda no se descarga dos veces.
func TestSetCoversDependenciesAcrossStores(t *testing.T) {
	f, other := setupMall(t)
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly, needs("Lib"))
	other.publish("Lib", "9", 0, fabric(t, "lib", ""), fabricOnly)
	f.apply(f.order(false, wanted("tienda", "A"), wanted("otra", "Lib")))
	f.expect("A-1.jar", "Lib-9.jar")
	f.undo()

	// Si la del conjunto no se puede poner, viene la de la tienda de quien la pide.
	other.versions["Lib"][0].MCVersions = []string{"1.0"}
	got := f.apply(f.order(false, wanted("tienda", "A"), wanted("otra", "Lib")))
	f.expect("A-1.jar", "Lib-1.jar")
	if len(got.Skipped) != 1 {
		t.Errorf("%+v", got)
	}
	f.undo()

	// Y si el conjunto la trae desactivada, se activa: sin ella no arranca.
	other.versions["Lib"][0].MCVersions = []string{"26.3"}
	off := wanted("otra", "Lib")
	off.Enabled = false
	got = f.apply(f.order(false, wanted("tienda", "A"), off))
	f.expect("A-1.jar", "Lib-9.jar")
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "Lib") {
		t.Errorf("%+v", got.Warnings)
	}
}

func TestSetReplacesWhatIsThere(t *testing.T) {
	f, _ := setupMall(t)
	for _, id := range []string{"Lib", "Old", "Off", "Solo"} {
		f.shop.publish(id, "1", 0, fabric(t, strings.ToLower(id), ""), fabricOnly)
	}
	f.shop.publish("Keep", "1", 0, fabric(t, "keep", `,"depends":{"lib":"*"}`), fabricOnly, needs("Lib"))
	f.shop.publish("Keep", "2", 5, fabric(t, "keep", `,"depends":{"lib":"*"}`), fabricOnly, needs("Lib"))
	for _, id := range []string{"Keep", "Old", "Off", "Solo"} {
		f.install(id)
	}
	f.toggle(false, "Solo")
	f.write("mods/mio.jar", string(fabric(t, "mio", "")))
	before := []string{"Keep-2.jar", "Lib-1.jar", "Off-1.jar", "Old-1.jar", "Solo-1.jar.disabled", "mio.jar"}
	f.expect(before...)

	keep, off, solo := wanted("tienda", "Keep"), wanted("tienda", "Off"), wanted("tienda", "Solo")
	keep.VersionID, off.Enabled = "Keep-v1", false
	got := f.apply(f.order(true, keep, off, solo))
	f.expect("Keep-1.jar", "Lib-1.jar", "Off-1.jar.disabled", "Solo-1.jar", "mio.jar")
	if len(got.Change) != 1 || got.Change[0].To.Number != "1" || !slices.Equal(itemNames(got.Remove), []string{"Old"}) || !slices.Equal(itemNames(got.Kept), []string{"Lib"}) ||
		!slices.Equal(itemNames(got.Manual), []string{"mio"}) || !slices.Equal(itemNames(got.Enable), []string{"Solo"}) || !slices.Equal(itemNames(got.Disable), []string{"Off"}) {
		t.Errorf("%+v", got)
	}
	if len(got.Warnings) == 0 || !strings.Contains(strings.Join(got.Warnings, " "), "mundo") {
		t.Errorf("avisa de lo que se pierde en el mundo: %q", got.Warnings)
	}
	f.undo()
	f.expect(before...)

	// Añadir no toca la versión, no desactiva y no quita nada.
	got = f.apply(f.order(false, keep, off, solo))
	f.expect("Keep-2.jar", "Lib-1.jar", "Off-1.jar", "Old-1.jar", "Solo-1.jar", "mio.jar")
	if len(got.Remove)+len(got.Change)+len(got.Disable) != 0 {
		t.Errorf("%+v", got)
	}
	f.undo()

	// Lo subido a mano solo se quita si se pide, y se dice.
	o := f.order(true, solo)
	o.RemoveManual = true
	got = f.apply(o)
	f.expect("Solo-1.jar")
	if !slices.Contains(itemNames(got.Remove), "mio") || len(got.Manual) != 0 {
		t.Errorf("%+v", got)
	}
	f.undo()
	f.expect(before...)
}

func TestSetRefuses(t *testing.T) {
	f, _ := setupMall(t)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	f.install("A")
	plugins := f.order(false, wanted("tienda", "B"))
	plugins.Software = "paper"
	_, err := f.PlanSet(ctx, f.dir, plugins)
	fails(t, err, "plugins")

	online := f.place
	online.Online = true
	yes := func(SetPlan) error { return nil }
	_, _, err = f.ApplySet(ctx, online, f.order(true, wanted("tienda", "B")), yes, nil)
	fails(t, err, "apaga el servidor")
	f.expect("A-1.jar")
	if _, out, err := f.ApplySet(ctx, online, f.order(false, wanted("tienda", "B")), yes, nil); err != nil || !out.RestartRequired {
		t.Errorf("solo añadir sí: %+v %v", out, err)
	}
	f.undo()
	no := fault.Conflict("cambió")
	if _, _, err := f.ApplySet(ctx, f.place, f.order(true, wanted("tienda", "B")), func(SetPlan) error { return no }, nil); err != no {
		t.Errorf("%v", err)
	}
	f.expect("A-1.jar")
	// Una descarga que falla no deja nada a medias.
	clear(f.shop.files)
	if _, _, err := f.ApplySet(ctx, f.place, f.order(true, wanted("tienda", "B")), yes, nil); err == nil {
		t.Error("sin la descarga no se puede")
	}
	f.expect("A-1.jar")
	f.shop.err = fault.Unavailable("sin red")
	if _, err := f.PlanSet(ctx, f.dir, f.order(true, wanted("tienda", "B"))); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("sin red no se quita nada: %v", err)
	}
}

func TestSetSkipsWhatDoesNotFit(t *testing.T) {
	f, other := setupMall(t)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly).MCVersions = []string{"1.0"}
	f.shop.publish("A", "2", 5, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly, Dependency{ID: "A", Kind: Incompatible})
	f.shop.publish("Fake", "1", 0, plugin(t, "Fake", ""), fabricOnly) // dice que es de Fabric y no lo es
	f.shop.publish("Client", "1", 0, fabric(t, "client", ""), fabricOnly)
	x := f.shop.projects["Client"]
	x.Side.Server = SupportUnsupported
	f.shop.projects["Client"] = x
	other.publish("a", "7", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("Twin", "1", 0, fabric(t, "mio", ""), fabricOnly) // el mismo mod que el subido a mano, con otro nombre
	f.write("mods/mio.jar", string(fabric(t, "mio", "")))
	other.needsKey = false

	pinned := wanted("tienda", "A")
	pinned.VersionID, pinned.Version = "A-v1", "1"
	got := f.apply(f.order(false, pinned, wanted("tienda", "B"), wanted("tienda", "Fake"), wanted("tienda", "Client"), wanted("otra", "a"), wanted("tienda", "Twin"), wanted("nadie", "x")))
	f.expect("A-2.jar", "mio.jar")
	reasons := ""
	for _, s := range got.Skipped {
		reasons += s.Name + ": " + s.Reason + "\n"
	}
	for _, want := range []string{"B: ", "Client: ", "a: ", "x: "} {
		if !strings.Contains(reasons, want) {
			t.Errorf("falta %q en %q", want, reasons)
		}
	}
	if w := strings.Join(got.Warnings, "\n"); !strings.Contains(w, "A 1") {
		t.Errorf("dice que la versión cambia: %q", w)
	}
}

func TestSetFollowsWhatTheJarSays(t *testing.T) {
	f, _ := setupMall(t)
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.shop.publish("Old", "1", 0, fabric(t, "old", ""), fabricOnly)
	f.shop.publish("New", "1", 0, fabric(t, "new", `,"depends":{"lib":"*"}`), fabricOnly) // la tienda no lo dice
	f.install("Lib")
	f.install("Old")
	_, out, err := f.ApplySet(ctx, f.place, f.order(true, wanted("tienda", "New")), func(SetPlan) error { return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.expect("Lib-1.jar", "New-1.jar")
	if !strings.Contains(strings.Join(out.Warnings, " "), "«Lib»") {
		t.Errorf("%q", out.Warnings)
	}
}

func TestSnapshot(t *testing.T) {
	f, _ := setupMall(t)
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly, needs("Lib"))
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	f.install("A")
	f.install("B")
	f.toggle(false, "B")
	f.write("mods/mio.jar", string(fabric(t, "mio", "")))
	items, left := Snapshot(f.list())
	want := []SetItem{{"tienda", "A", "a", "A", "A-v1", "1", true}, {"tienda", "B", "b", "B", "B-v1", "1", false}}
	if !slices.Equal(items, want) || !slices.Equal(itemNames(left), []string{"mio"}) {
		t.Errorf("%+v %+v", items, left)
	}
	if err := os.Remove(filepath.Join(f.dir, "mods", "A-1.jar")); err != nil {
		t.Fatal(err)
	}
	f.apply(f.order(true, items...))
	f.expect("A-1.jar", "B-1.jar.disabled", "Lib-1.jar", "mio.jar")
}

func TestSetActivatesWhatALaterItemNeeds(t *testing.T) {
	f, _ := setupMall(t)
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly, needs("Lib"))
	off := wanted("tienda", "Lib")
	off.Enabled = false
	got := f.apply(f.order(false, off, wanted("tienda", "A")))
	f.expect("A-1.jar", "Lib-1.jar")
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "Lib") {
		t.Errorf("%q", got.Warnings)
	}
}

// El juego puede escribir la anotación: lo que diga no llega sin medida a los conjuntos de una cuenta.
func TestSnapshotOfATamperedLockIsSmall(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.install("A")
	e := f.item("A").Entry
	e.Slug = strings.Repeat("x", 1<<20) + "\u202e"
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := server.WriteSections(root, map[string]any{keyContent: []Entry{e}}); err != nil {
		t.Fatal(err)
	}
	set, _ := Snapshot(f.list())
	if data, err := json.Marshal(set); err != nil || len(set) != 1 || len(data) > 1<<10 {
		t.Errorf("%d elementos, %d bytes, %v", len(set), len(data), err)
	}
}
