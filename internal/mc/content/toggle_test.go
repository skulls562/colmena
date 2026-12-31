package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

func (f *fixture) toggle(on bool, ids ...string) Toggled {
	f.t.Helper()
	out, err := f.Toggle(ctx, f.place, refs(ids...), on, false)
	if err != nil {
		f.t.Fatalf("%v → %v: %v", ids, on, err)
	}
	return out
}

func refs(ids ...string) []Ref {
	var out []Ref
	for _, id := range ids {
		out = append(out, Ref{ID: id})
	}
	return out
}

func (f *fixture) item(id string) Item {
	f.t.Helper()
	i, err := find(f.list(), "", id)
	if err != nil {
		f.t.Fatalf("%s: %v", id, err)
	}
	return i
}

func TestToggleKeepsTheJarAndCanBeUndone(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("Mod", "1", 0, fabric(t, "mod", ""), fabricOnly)
	f.install("Mod")
	before := f.item("Mod")
	out := f.toggle(false, "Mod")
	f.expect("Mod-1.jar.disabled")
	if len(out.Changed) != 1 || !out.Changed[0].Disabled() {
		t.Errorf("%+v", out)
	}
	off := f.item("Mod")
	if !off.Disabled() || !off.Managed || off.Missing || off.SHA512 != before.SHA512 || off.VersionID != before.VersionID {
		t.Errorf("sigue anotado igual: %+v", off)
	}
	if again := f.toggle(false, "Mod"); len(again.Changed) != 0 {
		t.Errorf("ya estaba: %+v", again)
	}
	undone, err := f.Rollback(ctx, f.place)
	if err != nil || undone.Action != ActionDisable || !slices.Equal(undone.Names, []string{"Mod"}) {
		t.Fatalf("%+v %v", undone, err)
	}
	f.expect("Mod-1.jar")
	if f.item("Mod").Disabled() {
		t.Error("vuelve activado")
	}
	f.toggle(false, "Mod")
	f.toggle(true, "Mod")
	f.expect("Mod-1.jar")
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("Mod-1.jar.disabled")
	if _, err := f.Toggle(ctx, f.place, refs("nada"), true, false); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := f.Toggle(ctx, f.place, nil, true, false); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("%v", err)
	}
	online := f.place
	online.Online = true
	_, err = f.Toggle(ctx, online, refs("Mod"), true, false)
	fails(t, err, "apaga el servidor")
	f.expect("Mod-1.jar.disabled")
}

func TestToggleMindsDependencies(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.shop.publish("Main", "1", 0, fabric(t, "main", `,"depends":{"lib":"*"}`), fabricOnly, needs("Lib"))
	f.shop.publish("Other", "1", 0, fabric(t, "other", ""), fabricOnly, needs("Lib"))
	f.install("Main")
	_, err := f.Toggle(ctx, f.place, refs("Lib"), false, false)
	fails(t, err, "hace falta para «Main»")
	f.expect("Lib-1.jar", "Main-1.jar")
	f.toggle(false, "Lib", "Main") // los dos a la vez sí, y en un solo cambio
	f.expect("Lib-1.jar.disabled", "Main-1.jar.disabled")
	if codes := f.codes(); len(codes) != 0 {
		t.Errorf("lo desactivado no da problemas: %+v", codes)
	}
	out := f.toggle(true, "Main") // trae lo que necesita
	f.expect("Lib-1.jar", "Main-1.jar")
	if len(out.Changed) != 2 || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Lib") {
		t.Errorf("%+v", out)
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("Lib-1.jar.disabled", "Main-1.jar.disabled")

	// Lo que instala otro y ya estaba desactivado se activa en vez de descargarse otra vez.
	got := f.install("Other")
	f.expect("Lib-1.jar", "Main-1.jar.disabled", "Other-1.jar")
	if len(got.Installed) != 1 || len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "«Lib»") {
		t.Errorf("%+v", got)
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("Lib-1.jar.disabled", "Main-1.jar.disabled")
	online := f.place
	online.Online = true
	_, err = f.Install(ctx, online, Install{Source: "tienda", ID: "Other"}, nil)
	fails(t, err, "apaga el servidor")
	_, err = f.Install(ctx, f.place, Install{Source: "tienda", ID: "Main"}, nil)
	fails(t, err, "desactivado")

	// A la fuerza se queda sin lo que necesita, y la revisión propone activarlo.
	f.toggle(true, "Main")
	if _, err := f.Toggle(ctx, f.place, refs("Lib"), false, true); err != nil {
		t.Fatal(err)
	}
	c, ok := f.codes()["missing_dependency"]
	if !ok || c.Action == nil || *c.Action != (Fix{ActionEnable, "tienda", "Lib"}) || !strings.Contains(c.Detail, "desactivado") {
		t.Errorf("%+v", c)
	}
	// Quitar lo desactivado no molesta a nadie.
	if _, err := f.Remove(ctx, f.place, "", "Lib", false); err != nil {
		t.Error(err)
	}
}

func TestToggleRefusesClashes(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly, Dependency{ID: "A", Kind: Incompatible})
	f.install("A")
	f.toggle(false, "A")
	f.install("B") // con A desactivado no hay choque
	_, err := f.Toggle(ctx, f.place, refs("A"), true, false)
	fails(t, err, "no funciona junto a")
	if _, err := f.Toggle(ctx, f.place, refs("A"), true, true); err != nil {
		t.Errorf("a la fuerza sí: %v", err)
	}
	f.toggle(false, "A")
	// Otro jar del mismo mod, copiado a mano: activar los dos tumbaría el servidor.
	f.write("mods/copia.jar", string(fabric(t, "a", "")))
	_, err = f.Toggle(ctx, f.place, refs("A"), true, true)
	fails(t, err, "mods/copia.jar")
	// Y nunca se pisa un archivo.
	if err := os.Remove(filepath.Join(f.dir, "mods", "copia.jar")); err != nil {
		t.Fatal(err)
	}
	f.write("mods/A-1.jar", string(fabric(t, "distinto", "")))
	_, err = f.Toggle(ctx, f.place, refs("A"), true, true)
	fails(t, err, "ya hay un archivo")
	f.expect("A-1.jar", "A-1.jar.disabled", "B-1.jar")
}

func TestDisabledByHandIsRecognized(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("Mod", "1", 0, fabric(t, "mod", ""), fabricOnly)
	f.install("Mod")
	f.write("mods/mio.jar", string(fabric(t, "mio", "")))
	mine := f.list()[1]
	for _, name := range []string{"Mod-1.jar", "mio.jar"} {
		full := filepath.Join(f.dir, "mods", name)
		if err := os.Rename(full, full+".disabled"); err != nil {
			t.Fatal(err)
		}
	}
	list := f.list()
	if len(list) != 2 || list[0].Missing || !list[0].Managed || !list[0].Disabled() || !list[1].Disabled() || list[1].ID != mine.ID || list[1].Name != "mio" {
		t.Fatalf("%+v", list)
	}
	f.toggle(true, "Mod", mine.ID)
	f.expect("Mod-1.jar", "mio.jar")
	// Los dos a la vez son dos cosas, y se distinguen.
	f.write("mods/mio.jar.disabled", string(fabric(t, "mio", "")))
	list = f.list()
	if len(list) != 3 || list[1].ID == list[2].ID {
		t.Errorf("%+v", list)
	}
}

func TestUpdatesLeaveDisabledAlone(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	f.shop.publish("Lib", "1", 0, fabric(t, "lib", ""), fabricOnly)
	f.install("A")
	f.install("B")
	f.shop.publish("A", "2", 5, fabric(t, "a", ""), fabricOnly, needs("Lib"))
	f.shop.publish("B", "2", 5, fabric(t, "b", ""), fabricOnly)
	f.toggle(false, "A")
	out, err := f.Update(ctx, f.place, nil, false, nil)
	if err != nil || len(out.Updates) != 1 || out.Updates[0].Item.ID != "B" {
		t.Fatalf("%+v %v", out, err)
	}
	f.expect("A-1.jar.disabled", "B-2.jar")
	// Pedido por su nombre sí: sigue desactivado y no trae lo que necesitaría activado.
	if _, err = f.Update(ctx, f.place, []string{"A"}, false, nil); err != nil {
		t.Fatal(err)
	}
	f.expect("A-2.jar.disabled", "B-2.jar")
	if a := f.item("A"); !a.Disabled() || a.Version != "2" {
		t.Errorf("%+v", a)
	}
	if got := f.toggle(true, "A"); len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "Lib") {
		t.Errorf("al activarlo avisa de lo que falta: %+v", got)
	}
	now, err := TargetOf(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	f.toggle(false, "A")
	now.MCVersion = "27.1"
	look, err := f.Prospect(ctx, f.dir, now)
	if err != nil || len(look.Stuck) != 1 || look.Stuck[0].ID != "B" {
		t.Errorf("lo desactivado no frena un cambio de versión: %+v %v", look, err)
	}
}

func TestMergeCarriesTheSwitch(t *testing.T) {
	f, copied := setup(t, "fabric"), setup(t, "fabric")
	copied.shop, copied.Service = f.shop, f.Service
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	for _, x := range []*fixture{f, copied} {
		x.install("A")
		x.install("B")
	}
	f.toggle(false, "B")
	copied.toggle(false, "B")
	base, err := f.Marks(ctx, copied.dir)
	if err != nil {
		t.Fatal(err)
	}
	copied.toggle(false, "A")
	copied.toggle(true, "B")
	d, err := f.Merge(ctx, f.place, copied.dir, base, nil)
	if err != nil || len(d.Put) != 2 || len(d.Remove) != 0 || len(d.Clash) != 0 {
		t.Fatalf("%+v %v", d, err)
	}
	f.expect("A-1.jar.disabled", "B-1.jar")
	if a := f.item("A"); !a.Managed || !a.Disabled() {
		t.Errorf("%+v", a)
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("A-1.jar", "B-1.jar.disabled")
}

func TestStoreCannotInstallSomethingAsDisabled(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("Mod", "1", 0, fabric(t, "mod", ""), fabricOnly).File.Name = "raro.jar.disabled"
	f.install("Mod")
	if f.item("Mod").Disabled() {
		t.Errorf("%q", f.jars())
	}
}

// Un corte a mitad de un cambio se deshace igual que el cambio entero.
func TestHalfDoneToggleReverts(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly)
	f.install("A")
	f.install("B")
	f.toggle(false, "A", "B")
	full := filepath.Join(f.dir, "mods", "B-1.jar")
	if err := os.Rename(full+".disabled", full); err != nil { // como si no se hubiera llegado a tocar
		t.Fatal(err)
	}
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("A-1.jar", "B-1.jar")
}
