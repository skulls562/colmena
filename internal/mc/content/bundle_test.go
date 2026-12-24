package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/server"
)

func TestInstallAllIsOneChange(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Lib", "1", 0, plugin(t, "Lib", ""), paperOnly)
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly, needs("Lib"))
	f.shop.publish("A", "2", 5, plugin(t, "A", ""), paperOnly, needs("Lib"))
	f.shop.publish("B", "1", 0, plugin(t, "B", ""), paperOnly, needs("Lib"))
	out, err := f.InstallAll(ctx, f.place, "tienda", []Install{{ID: "A", VersionID: "A-v1"}, {ID: "B"}}, nil)
	if err != nil || len(out.Installed) != 3 || !out.Installed[0].Requested || out.Installed[2].Requested {
		t.Fatalf("%+v %v", out, err)
	}
	f.expect("A-1.jar", "B-1.jar", "Lib-1.jar")
	if _, ok := Installed(f.list(), "tienda", "A"); !ok {
		t.Error("A está")
	}
	if _, ok := Installed(f.list(), "tienda", "x", "Nada"); ok {
		t.Error("x no")
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect() // todo de una vez
	for _, bad := range [][]Install{nil, {{ID: "../x"}}, {{ID: "A"}, {ID: "Nada"}}} {
		if _, err := f.InstallAll(ctx, f.place, "tienda", bad, nil); err == nil {
			t.Errorf("%+v", bad)
		}
	}
	f.expect()
	if _, err := f.InstallAll(ctx, f.place, "otra", []Install{{ID: "A"}}, nil); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
}

func TestProspectLooksAtAnotherVersion(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Moves", "1", 0, plugin(t, "Moves", ""), paperOnly)
	f.shop.publish("Stays", "1", 0, plugin(t, "Stays", ""), paperOnly)
	f.shop.publish("Both", "1", 0, plugin(t, "Both", ""), paperOnly).MCVersions = []string{"26.3", "26.4"}
	for _, id := range []string{"Moves", "Stays", "Both"} {
		f.install(id)
	}
	f.shop.publish("Moves", "2", 5, plugin(t, "Moves", ""), paperOnly).MCVersions = []string{"26.4"}
	f.write("plugins/Mano.jar", string(plugin(t, "Mano", "")))
	next, err := TargetFor("paper", "26.4")
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.Prospect(ctx, f.dir, next)
	if err != nil || len(out.Updates) != 1 || out.Updates[0].To.Number != "2" || len(out.Stuck) != 1 || out.Stuck[0].Name != "Stays" || len(out.Unknown) != 1 || out.Unknown[0].Name != "Mano" {
		t.Fatalf("%+v %v", out, err)
	}
	mods, _ := TargetFor("fabric", "26.4")
	if _, err := f.Prospect(ctx, f.dir, mods); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
	gone, err := f.RemoveMany(ctx, f.place, func(i Item) bool { return i.Name == "Stays" || i.Name == "Mano" })
	if err != nil || len(gone) != 2 {
		t.Fatalf("%+v %v", gone, err)
	}
	f.expect("Both-1.jar", "Moves-1.jar")
	if gone, err := f.RemoveMany(ctx, f.place, func(Item) bool { return false }); err != nil || gone != nil {
		t.Error(gone, err)
	}
	online := f.place
	online.Online = true
	if _, err := f.RemoveMany(ctx, online, func(Item) bool { return true }); err == nil {
		t.Error("encendido no")
	}
	f.shop.err = fault.Unavailable("sin red")
	if _, err := f.Prospect(ctx, f.dir, next); !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("sin saber no se adivina: %v", err)
	}
}

func TestForgetSince(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.shop.publish("B", "1", 0, plugin(t, "B", ""), paperOnly)
	f.install("A")
	time.Sleep(5 * time.Millisecond)
	cut := time.Now()
	f.install("B")
	if err := ForgetSince(f.dir, cut); err != nil {
		t.Fatal(err)
	}
	_, undo, _, err := f.List(ctx, f.dir, false)
	if err != nil || undo == nil || undo.Names[0] != "A" {
		t.Errorf("%+v %v", undo, err)
	}
	if err := ForgetSince(filepath.Join(f.dir, "nada"), cut); err == nil {
		t.Error("esa carpeta no existe")
	}
}

// twinOf crea una copia de una instancia, como la de pruebas.
func (f *fixture) twinOf() *fixture {
	f.t.Helper()
	c := &fixture{t: f.t, shop: f.shop, dir: f.t.TempDir(), Service: f.Service}
	c.place = Place{Dir: c.dir, User: "ana"}
	if err := os.CopyFS(c.dir, os.DirFS(f.dir)); err != nil {
		f.t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(c.dir, ".colmena")); err != nil {
		f.t.Fatal(err)
	}
	return c
}

func TestMergeBringsOnlyWhatChangedInTheCopy(t *testing.T) {
	f := setup(t, "paper")
	for _, id := range []string{"Same", "Gone", "Up", "Both", "Moved"} {
		f.shop.publish(id, "1", 0, plugin(t, id, ""), paperOnly)
		f.install(id)
	}
	base, err := f.Marks(ctx, f.dir)
	if err != nil || len(base) != 5 {
		t.Fatal(base, err)
	}
	copied := f.twinOf()
	f.shop.publish("Up", "2", 5, plugin(t, "Up", "x: 2"), paperOnly)
	f.shop.publish("Both", "2", 5, plugin(t, "Both", "x: 2"), paperOnly)
	f.shop.publish("New", "1", 0, plugin(t, "New", ""), paperOnly)
	f.shop.publish("OnlyReal", "1", 0, plugin(t, "OnlyReal", ""), paperOnly)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = copied.Update(ctx, copied.place, []string{"Up", "Both"}, false, nil)
	must(err)
	copied.install("New")
	for _, id := range []string{"Gone", "Moved"} {
		_, err = copied.Remove(ctx, copied.place, "tienda", id, false)
		must(err)
	}
	copied.write("plugins/Mano.jar", string(plugin(t, "Mano", "")))
	// Mientras tanto, en el de verdad también pasaron cosas.
	f.install("OnlyReal")
	f.shop.publish("Both", "3", 9, plugin(t, "Both", "x: 3"), paperOnly)
	f.shop.publish("Moved", "3", 9, plugin(t, "Moved", "x: 3"), paperOnly)
	_, err = f.Update(ctx, f.place, []string{"Both", "Moved"}, false, nil)
	must(err)

	d, err := f.Compare(ctx, base, copied.dir, f.dir)
	must(err)
	if len(d.Put) != 4 || len(d.Remove) != 1 || !slices.Equal(d.Clash, []string{"Both"}) || !slices.Equal(d.Kept, []string{"Moved"}) || d.Empty() {
		t.Fatalf("%+v", d)
	}
	online := f.place
	online.Online = true
	if _, err := f.Merge(ctx, online, copied.dir, base, nil); err == nil {
		t.Error("encendido no")
	}
	_, err = f.Merge(ctx, f.place, copied.dir, base, nil)
	must(err)
	f.expect("Both-2.jar", "Mano.jar", "Moved-3.jar", "New-1.jar", "OnlyReal-1.jar", "Same-1.jar", "Up-2.jar")
	for _, i := range f.list() {
		if i.Name == "Up" && (i.Version != "2" || !i.Managed) || i.Name == "Mano" && i.Managed {
			t.Errorf("%+v", i)
		}
	}
	if len(f.codes()) != 0 {
		t.Errorf("%+v", f.codes())
	}
	again, err := f.Compare(ctx, base, copied.dir, f.dir)
	must(err)
	if !again.Empty() {
		t.Errorf("ya está todo: %+v", again)
	}
	if _, err := f.Merge(ctx, f.place, copied.dir, base, nil); err != nil {
		t.Error(err)
	}
	_, err = f.Rollback(ctx, f.place)
	must(err)
	f.expect("Both-3.jar", "Gone-1.jar", "Moved-3.jar", "OnlyReal-1.jar", "Same-1.jar", "Up-1.jar")

	copied.write(server.LockFile, strings.ReplaceAll(read(t, copied.dir, server.LockFile), "26.3", "26.4"))
	if _, err := f.Merge(ctx, f.place, copied.dir, base, nil); !fault.Is(err, fault.KindConflict) {
		t.Errorf("de otra versión no: %v", err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPackNote(t *testing.T) {
	f := setup(t, "fabric")
	if PackOf(f.dir) != nil || PackOf(filepath.Join(f.dir, "nada")) != nil {
		t.Error("no hay ninguno")
	}
	if err := SetPack(f.dir, &Pack{Name: "Uno", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if p := PackOf(f.dir); p == nil || p.Name != "Uno" {
		t.Errorf("%+v", p)
	}
	if err := SetPack(f.dir, nil); err != nil || PackOf(f.dir) != nil {
		t.Error(err)
	}
}

func TestKnownIssues(t *testing.T) {
	list, err := knownIssues()
	if err != nil || len(list) < 8 {
		t.Fatalf("%d %v", len(list), err)
	}
	seen := map[string]bool{}
	for _, x := range list {
		if x.ID == "" || seen[x.ID] || len(x.Names) == 0 || x.Title == "" || x.Detail == "" || x.Fix == "" || x.Kind != Plugin && x.Kind != Mod || x.Severity != Warn && x.Severity != Bad {
			t.Errorf("%+v", x)
		}
		seen[x.ID] = true
	}
	f := setup(t, "paper")
	f.write("plugins/spark.jar", string(plugin(t, "spark", "")))
	f.write("plugins/we.jar", string(plugin(t, "WorldEdit", "")))
	if c := f.codes()["known_issue"]; c.ID != "known:spark-bundled" || c.Action == nil || c.Action.Action != ActionRemove || !strings.Contains(c.Title, "«spark»") {
		t.Errorf("WorldEdit solo no es un problema: %+v", c)
	}
	f.write("plugins/fawe.jar", string(plugin(t, "FastAsyncWorldEdit", "")))
	all, err := f.Audit(ctx, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(x Finding) bool { return x.ID == "known:fawe-and-worldedit" })
	if i < 0 || len(all[i].Items) != 2 || all[i].Items[0] != "plugins/we.jar" {
		t.Errorf("%+v", all)
	}
	old := setup(t, "paper")
	old.write(server.LockFile, strings.Replace(read(t, old.dir, server.LockFile), "26.3", "1.20.4", 1))
	old.write("plugins/spark.jar", string(plugin(t, "spark", "")))
	if codes := old.codes(); len(codes) != 0 {
		t.Errorf("en 1.20.4 el plugin hace falta: %+v", codes)
	}
}

func TestOutdatedAndActions(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Old", "1", 0, plugin(t, "Old", ""), paperOnly)
	f.shop.publish("Fine", "1", 0, plugin(t, "Fine", ""), paperOnly)
	f.install("Old")
	f.install("Fine")
	f.shop.publish("Old", "2", 300, plugin(t, "Old", ""), paperOnly)
	list, offline, err := f.Outdated(ctx, f.dir)
	if err != nil || offline || len(list) != 1 || list[0].Code != "outdated" || list[0].Action.Action != ActionUpdate || !strings.Contains(list[0].Detail, "medio año") {
		t.Fatalf("%+v %v %v", list, offline, err)
	}
	f.shop.err = fault.Unavailable("sin red")
	if list, offline, err := f.Outdated(ctx, f.dir); err != nil || !offline || len(list) != 0 {
		t.Errorf("%+v %v %v", list, offline, err)
	}
	// Un duplicado propone quitar el viejo.
	f.shop.err = nil
	f.write("plugins/Zeta.jar", string(plugin(t, "Fine", "")))
	past := time.Now().Add(-100 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(f.dir, "plugins", "Zeta.jar"), past, past); err != nil {
		t.Fatal(err)
	}
	if c := f.codes()["duplicate"]; c.Action == nil || c.Action.ID != localID("Zeta.jar") {
		t.Errorf("%+v", c)
	}
}
