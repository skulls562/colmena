package content

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/server"
)

func TestInstallBringsDependencies(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Lib", "1.0", 0, plugin(t, "Lib", ""), paperOnly)
	f.shop.publish("Lib", "2.0", 5, plugin(t, "Lib", ""), paperOnly)
	f.shop.publish("Mid", "1.0", 0, plugin(t, "Mid", "depend: [Lib]"), paperOnly, needs("Lib"))
	f.shop.publish("Extra", "1.0", 0, plugin(t, "Extra", ""), paperOnly)
	f.shop.publish("Main", "1.0", 0, plugin(t, "Main", "depend: [Mid]"), paperOnly, needs("Mid"), needs("Lib"),
		Dependency{ID: "Extra", Kind: Optional}, Dependency{Name: "Vault", Kind: Required})
	out := f.install("Main")
	f.expect("Lib-2.0.jar", "Main-1.0.jar", "Mid-1.0.jar")
	if len(out.Installed) != 3 || out.Installed[0].Name != "Main" || !out.Installed[0].Requested || out.Installed[1].Requested || out.RestartRequired {
		t.Errorf("%+v", out)
	}
	if len(out.Optional) != 1 || out.Optional[0].Name != "Extra" || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Vault") {
		t.Errorf("opcionales %+v, avisos %q", out.Optional, out.Warnings)
	}
	e := f.list()[0]
	if e.InstalledBy != "ana" || e.SHA512 == "" || e.SHA1 == "" || e.VersionID != "Main-v1.0" || !e.Managed || e.Dependencies[0].Name != "Mid" {
		t.Errorf("%+v", e)
	}
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if now, err := server.ReadLock(root); err != nil || now.Software != "paper" {
		t.Errorf("el candado del servidor sigue valiendo: %+v, %v", now, err)
	}
	if left, _ := os.ReadDir(filepath.Join(f.dir, ".colmena", "tmp")); len(left) != 0 {
		t.Errorf("dejó restos: %v", left)
	}
	_, err = f.Install(ctx, f.place, Install{Source: "tienda", ID: "Lib"}, nil)
	fails(t, err, "ya está instalado")
	if codes := f.codes(); len(codes) != 0 {
		t.Errorf("%+v", codes)
	}
}

func TestInstallRejects(t *testing.T) {
	f := setup(t, "fabric")
	client := f.shop.publish("Client", "1", 0, fabric(t, "client", ""), fabricOnly)
	client.Side = Side{SupportRequired, SupportUnsupported}
	f.shop.publish("Sneaky", "1", 0, fabric(t, "sneaky", `,"environment":"client"`), fabricOnly)
	f.shop.publish("Needy", "1", 0, fabric(t, "needy", ""), fabricOnly, needs("Old"))
	f.shop.publish("Old", "1", 0, fabric(t, "old", ""), fabricOnly).MCVersions = []string{"1.20.1"}
	f.shop.publish("Orphan", "1", 0, fabric(t, "orphan", ""), fabricOnly, needs("Nothing"))
	f.shop.publish("Manual", "1", 0, fabric(t, "manual", ""), fabricOnly).Manual = "https://autor.example"
	f.shop.publish("WantsManual", "1", 0, fabric(t, "wm", ""), fabricOnly, needs("Manual"))
	f.shop.publish("Forged", "1", 0, jar(t, map[string]string{"META-INF/mods.toml": "[[mods]]\nmodId='forged'"}), fabricOnly)
	f.shop.publish("Evil", "1", 0, fabric(t, "evil", ""), fabricOnly).File.URL = "https://malo.example/x.jar"
	f.shop.publish("Plain", "1", 0, fabric(t, "plain", ""), fabricOnly).File.URL = "http://" + host + "/x.jar"
	f.shop.publish("Changed", "1", 0, fabric(t, "changed", ""), fabricOnly).File.Sum = strings.Repeat("0", 128)
	f.shop.publish("Text", "1", 0, []byte("no es un jar"), fabricOnly)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly, needs("B"))
	f.shop.publish("B", "1", 0, fabric(t, "b", ""), fabricOnly, Dependency{ID: "A", Kind: Incompatible})
	for id, want := range map[string]struct{ code, text string }{
		"Client": {CodeClientOnly, "solo para el cliente"}, "Sneaky": {CodeClientOnly, "según su propio archivo"},
		"Old": {"", "ninguna versión para Fabric 26.3"}, "Needy": {"", "«Needy» necesita «Old»"}, "Orphan": {"", "ya no está"},
		"Manual": {CodeManual, "https://autor.example"}, "WantsManual": {CodeManual, "que necesita «WantsManual»"},
		"Forged": {CodeWrongFile, "está hecho para forge"}, "Evil": {"", "sitio conocido"}, "Plain": {"", "sitio conocido"},
		"Changed": {"", "no se pudo descargar"}, "Text": {"", "no es un jar válido"}, "A": {"", "no funciona junto a"}, "Nada": {"", "no existe"},
		"../x": {"", "no es válido"},
	} {
		_, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: id}, nil)
		if fails(t, err, want.text); code(err) != want.code {
			t.Errorf("%s: código %q", id, code(err))
		}
	}
	f.expect()
	if _, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: "Old", VersionID: "Old-v1"}, nil); code(err) != CodeWrongFile {
		t.Errorf("versión concreta de otro Minecraft: %v", err)
	}
	if _, err := f.Install(ctx, f.place, Install{Source: "otra", ID: "A"}, nil); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("%v", err)
	}
	out, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: "Client", Force: true}, nil)
	if err != nil || len(out.Installed) != 1 {
		t.Errorf("a la fuerza sí: %+v, %v", out, err)
	}
	if c, ok := f.codes()["client_only"]; !ok || c.Severity != Bad || c.Action == nil || c.Action.Action != ActionRemove {
		t.Errorf("la revisión lo recuerda: %+v", c)
	}
	f.shop.needsKey = true
	if _, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: "A"}, nil); code(err) != CodeKeyMissing {
		t.Errorf("%v", err)
	}
	if _, err := setup(t, "vanilla").Install(ctx, f.place, Install{Source: "tienda", ID: "A"}, nil); err == nil {
		t.Error("sin clave tampoco")
	}
}

func TestVanillaHasNoContent(t *testing.T) {
	f := setup(t, "vanilla")
	_, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: "A"}, nil)
	fails(t, err, "no admite plugins ni mods")
	empty := Place{Dir: t.TempDir()}
	_, err = f.Install(ctx, empty, Install{Source: "tienda", ID: "A"}, nil)
	fails(t, err, "no está instalado")
}

func TestClientDependencyIsSkipped(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("Menu", "1", 0, fabric(t, "menu", ""), fabricOnly)
	menu := f.shop.projects["Menu"]
	menu.Side.Server = SupportUnsupported
	f.shop.projects["Menu"] = menu
	f.shop.publish("Mod", "1", 0, fabric(t, "mod", ""), fabricOnly, needs("Menu"))
	out := f.install("Mod")
	f.expect("Mod-1.jar")
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "solo para el cliente") {
		t.Errorf("%q", out.Warnings)
	}
}

func TestUpdateRemoveAndRollback(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Lib", "1", 0, plugin(t, "Lib", ""), paperOnly)
	f.shop.publish("Main", "1", 0, plugin(t, "Main", "depend: [Lib]"), paperOnly, needs("Lib"))
	f.install("Main")
	if out, err := f.Update(ctx, f.place, nil, false, nil); err != nil || len(out.Updates) != 0 {
		t.Fatalf("no hay nada nuevo: %+v, %v", out, err)
	}
	f.shop.publish("New", "1", 0, plugin(t, "New", ""), paperOnly)
	f.shop.publish("Main", "2", 9, plugin(t, "Main", "depend: [Lib, New]"), paperOnly, needs("Lib"), needs("New"))
	f.shop.publish("Lib", "2", 9, plugin(t, "Lib", ""), paperOnly).Channel = Beta // no se pasa sola a una de prueba

	items, undo, offline, err := f.List(ctx, f.dir, true)
	if err != nil || offline || items[0].Update == nil || items[0].Update.Number != "2" || items[1].Update != nil || undo == nil || undo.Action != ActionInstall {
		t.Fatalf("%+v, %+v, %v, %v", items, undo, offline, err)
	}
	dry, err := f.Update(ctx, f.place, nil, true, nil)
	if err != nil || len(dry.Updates) != 1 || dry.Updates[0].To.Number != "2" || !slices.Equal(dry.Adds, []string{"New"}) || dry.Installed != nil {
		t.Fatalf("%+v, %v", dry, err)
	}
	f.expect("Lib-1.jar", "Main-1.jar")

	online := f.place
	online.Online = true
	_, err = f.Update(ctx, online, nil, false, nil)
	fails(t, err, "apaga el servidor")
	_, err = f.Update(ctx, f.place, []string{"Nada"}, false, nil)
	fails(t, err, "no está instalado")

	if _, err := f.Update(ctx, f.place, []string{"Main"}, false, nil); err != nil {
		t.Fatal(err)
	}
	f.expect("Lib-1.jar", "Main-2.jar", "New-1.jar")

	_, err = f.Remove(ctx, f.place, "", "Lib", false)
	fails(t, err, "hace falta para «Main»")
	_, err = f.Remove(ctx, online, "", "Lib", true)
	fails(t, err, "apaga el servidor")
	_, err = f.Remove(ctx, f.place, "", "Nada", false)
	fails(t, err, "no está instalado")
	if _, err := f.Remove(ctx, f.place, "tienda", "Lib", true); err != nil {
		t.Fatal(err)
	}
	f.expect("Main-2.jar", "New-1.jar")
	if c := f.codes()["missing_dependency"]; c.Severity != Bad || c.Action == nil || c.Action.ID != "Lib" {
		t.Errorf("%+v", c)
	}

	_, err = f.Rollback(ctx, online)
	fails(t, err, "apaga el servidor")
	for _, want := range []struct {
		action string
		jars   []string
	}{
		{ActionRemove, []string{"Lib-1.jar", "Main-2.jar", "New-1.jar"}}, {ActionUpdate, []string{"Lib-1.jar", "Main-1.jar"}}, {ActionInstall, nil},
	} {
		undo, err := f.Rollback(ctx, f.place)
		if err != nil || undo.Action != want.action || undo.User != "ana" {
			t.Fatalf("%+v, %v", undo, err)
		}
		f.expect(want.jars...)
		if got := f.list(); len(got) != len(want.jars) {
			t.Errorf("anotados %d, hay %d", len(got), len(want.jars))
		}
	}
	_, err = f.Rollback(ctx, f.place)
	fails(t, err, "no hay ningún cambio")
}

func TestUpdateSkipsWhatItCannotDo(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Good", "1", 0, plugin(t, "Good", ""), paperOnly)
	f.shop.publish("Stuck", "1", 0, plugin(t, "Stuck", ""), paperOnly)
	f.install("Good")
	f.install("Stuck")
	f.shop.publish("Good", "2", 9, plugin(t, "Good", ""), paperOnly)
	f.shop.publish("Stuck", "2", 9, plugin(t, "Stuck", ""), paperOnly, needs("Nada"))
	out, err := f.Update(ctx, f.place, nil, false, nil)
	if err != nil || len(out.Installed) != 1 || len(out.Skipped) != 1 || out.Skipped[0].Name != "Stuck" {
		t.Fatalf("%+v, %v", out, err)
	}
	f.expect("Good-2.jar", "Stuck-1.jar")
}

func TestUpdateFollowsTheServerVersion(t *testing.T) {
	f := setup(t, "fabric")
	f.shop.publish("Mod", "2-new", 9, fabric(t, "mod", ""), fabricOnly)
	f.install("Mod")
	older := f.shop.publish("Mod", "1-for-1.21", 0, fabric(t, "mod", `,"x":1`), fabricOnly)
	older.MCVersions = []string{"1.21.1"}
	lock := filepath.Join(f.dir, server.LockFile)
	data, _ := os.ReadFile(lock)
	f.write(server.LockFile, strings.Replace(string(data), `"mc_version": "26.3"`, `"mc_version": "1.21.1"`, 1))
	if c := f.codes()["wrong_version"]; c.Severity != Warn {
		t.Errorf("%+v", c)
	}
	out, err := f.Update(ctx, f.place, nil, false, nil)
	if err != nil || len(out.Installed) != 1 || out.Installed[0].Version != "1-for-1.21" {
		t.Errorf("%+v, %v", out, err)
	}
}

func TestInstallWhileOnlineOnlyAdds(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.place.Online = true
	if out := f.install("A"); !out.RestartRequired {
		t.Error("hará efecto al reiniciar")
	}
}

func TestExistingFilesAreRespected(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.write("plugins/A-1.jar", string(plugin(t, "Otro", "")))
	_, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: "A"}, nil)
	fails(t, err, "ya hay un archivo")
	if got, _ := os.ReadFile(filepath.Join(f.dir, "plugins", "A-1.jar")); string(got) != string(plugin(t, "Otro", "")) {
		t.Error("se tocó un archivo ajeno")
	}
	f.shop.publish("B", "1", 0, plugin(t, "Otro", ""), paperOnly)
	_, err = f.Install(ctx, f.place, Install{Source: "tienda", ID: "B"}, nil)
	fails(t, err, "ya está en plugins/A-1.jar")
	items := f.list()
	if len(items) != 1 || items[0].Managed || items[0].Source != Local || items[0].Name != "Otro" {
		t.Errorf("%+v", items)
	}
	// Lo copiado a mano también se puede quitar y devolver.
	if _, err := f.Remove(ctx, f.place, "", items[0].ID, false); err != nil {
		t.Fatal(err)
	}
	f.expect()
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("A-1.jar")
}

// El juego puede escribir en su carpeta: ni el candado ni la historia mandan sobre otros archivos.
func TestTamperedFilesAreHarmless(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.install("A")
	good := f.list()[0].Entry
	bad := []Entry{}
	for _, file := range []string{"../x.jar", "server.jar", "plugins/../server.jar", "plugins/sub/x.jar", "plugins/x.txt", `plugins\x.jar`} {
		e := good
		e.File = file
		bad = append(bad, e)
	}
	e := good
	e.Name = "A\u202e\n"
	bad = append(bad, e)
	root, _ := os.OpenRoot(f.dir)
	defer root.Close()
	if err := server.WriteSections(root, map[string]any{keyContent: append(bad, good)}); err != nil {
		t.Fatal(err)
	}
	if items := f.list(); len(items) != 1 || items[0].File != good.File {
		t.Errorf("%+v", items)
	}
	fake := fmt.Sprintf("%013d-aaaaaaaaaa", time.Now().Add(time.Hour).UnixMilli())
	dir := historyDir + "/" + fake
	f.write(historyDir+"/9999999999999-aaaaaaaaaa/"+changeFile, "{}")
	for name, c := range map[string]change{
		"borrar otra cosa": {Added: []string{"server.jar"}}, "salir": {Added: []string{"../x.jar"}},
		"robar": {Moved: []moved{{File: "plugins/x.jar", Stored: "server.properties"}}}, "colar": {Before: bad},
	} {
		data, _ := json.Marshal(c)
		f.write(dir+"/"+changeFile, string(data))
		if undo := undoOf(root, Target{Dir: "plugins"}); undo == nil || undo.ID == fake {
			t.Errorf("%s: %+v", name, undo)
		}
	}
	if err := server.WriteSections(root, map[string]any{keyContent: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.List(ctx, f.dir, false); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
}

func TestRollbackChecksTheStoredCopy(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.install("A")
	if _, err := f.Remove(ctx, f.place, "", "A", false); err != nil {
		t.Fatal(err)
	}
	root, _ := os.OpenRoot(f.dir)
	defer root.Close()
	f.write(historyDir+"/"+history(root)[0]+"/0.jar", "otra cosa")
	_, err := f.Rollback(ctx, f.place)
	fails(t, err, "cambió o está dañada")
	f.expect()
}

func TestHistoryIsBounded(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	for range keepChanges {
		f.install("A")
		if _, err := f.Remove(ctx, f.place, "", "A", false); err != nil {
			t.Fatal(err)
		}
	}
	root, _ := os.OpenRoot(f.dir)
	defer root.Close()
	if n := len(history(root)); n != keepChanges {
		t.Errorf("%d cambios guardados", n)
	}
}

func TestListSurvivesABrokenShop(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.install("A")
	f.shop.err = errors.New("sin red")
	items, _, offline, err := f.List(ctx, f.dir, true)
	if err != nil || !offline || len(items) != 1 {
		t.Errorf("%+v, %v, %v", items, offline, err)
	}
	if _, err := f.Update(ctx, f.place, nil, false, nil); err == nil {
		t.Error("actualizar sin red sí falla")
	}
}

func TestPick(t *testing.T) {
	target, _ := TargetFor("purpur", "26.3")
	v := func(id string, c Channel, days int, loaders ...string) Version {
		return Version{ID: id, Channel: c, Published: day.AddDate(0, 0, days), Loaders: loaders}
	}
	list := []Version{v("beta", Beta, 9, "paper"), v("bukkit", Release, 5, "bukkit"), v("vieja", Release, 1, "paper"), v("paper", Release, 2, "paper")}
	if got, ok := Pick(list, target, Alpha); !ok || got.ID != "paper" {
		t.Errorf("%+v", got)
	}
	if got, ok := Pick(list[:1], target, Release); ok {
		t.Errorf("%+v", got)
	}
	if !target.Matches([]string{"26.3"}) || !target.Matches([]string{"26.x"}) || target.Matches([]string{"26.31", "1.21"}) {
		t.Error("versiones")
	}
	mods, _ := TargetFor("quilt", "1.21.4")
	if mods.Matches([]string{"1.21"}) || !mods.Accepts([]string{"fabric"}) || mods.Accepts([]string{"forge"}) {
		t.Error("los mods piden la versión exacta")
	}
}

// Si algo falla a mitad de un cambio, todo queda como estaba.
func TestApplyIsAllOrNothing(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly)
	f.install("A")
	root, _ := os.OpenRoot(f.dir)
	defer root.Close()
	before, _ := readEntries(root, Target{Dir: "plugins"})
	f.write("nuevo", "B")
	c := change{Action: ActionUpdate, At: day, Before: before, Moved: []moved{{File: "plugins/A-1.jar"}}}
	err := apply(root, c, nil, []staged{{"nuevo", "plugins/A-1.jar"}, {"no-existe", "plugins/C.jar"}})
	if err == nil {
		t.Fatal("debía fallar")
	}
	f.expect("A-1.jar")
	if items := f.list(); len(items) != 1 || items[0].Missing || len(f.codes()) != 0 {
		t.Errorf("%+v, %+v", items, f.codes())
	}
	if ids := history(root); len(ids) != 1 {
		t.Errorf("un cambio que no se hizo no se puede deshacer: %q", ids)
	}
}
