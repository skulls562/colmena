package content

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Un nombre que Colmena no pondría, copiado a mano, hacía que el cambio no contara como tal: «deshacer» pasaba al
// anterior, que ya no correspondía a lo que había, y el jar quitado se quedaba sin camino de vuelta.
func TestUndoBringsBackJarsWithOddNames(t *testing.T) {
	f, _ := setupMall(t)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly)
	f.shop.publish("Z", "1", 0, fabric(t, "z", ""), fabricOnly)
	f.install("Z")
	long := strings.Repeat("m", 205) + ".jar"
	f.write("mods/"+long, string(fabric(t, "mio", "")))
	o := f.order(true, wanted("tienda", "A"))
	o.RemoveManual = true
	f.apply(o)
	f.expect("A-1.jar")
	undone, err := f.Rollback(ctx, f.place)
	if err != nil || undone.Action != ActionSet {
		t.Errorf("%+v %v", undone, err)
	}
	f.expect("Z-1.jar", long)
}

// Al desactivarlo el nombre crece: uno muy largo de la tienda dejaba de estar anotado y de poder deshacerse.
func TestLongStoreNamesCanBeDisabled(t *testing.T) {
	f, _ := setupMall(t)
	f.shop.publish("A", "1", 0, fabric(t, "a", ""), fabricOnly).File.Name = strings.Repeat("n", 190) + ".jar"
	x := wanted("tienda", "A")
	x.Enabled = false
	f.apply(f.order(false, x))
	if a := f.item("A"); !a.Managed || !a.Disabled() {
		t.Errorf("%+v", a)
	}
	f.toggle(true, "A")
	f.toggle(false, "A")
	for range 3 {
		f.undo()
	}
	f.expect()
}

// Algunos plugins se actualizan solos: lo que vuelve es lo que se quitó, no lo que se instaló en su día.
func TestUndoAfterAJarUpdatedItself(t *testing.T) {
	f, _ := setupMall(t)
	for _, id := range []string{"A", "B", "C"} {
		f.shop.publish(id, "1", 0, fabric(t, strings.ToLower(id), ""), fabricOnly)
	}
	f.install("A")
	f.install("B")
	now := string(fabric(t, "a", `,"description":"nueva"`))
	f.write("mods/A-1.jar", now)
	f.apply(f.order(true, wanted("tienda", "C")))
	f.expect("C-1.jar")
	f.undo()
	f.expect("A-1.jar", "B-1.jar")
	if read(t, f.dir, "mods/A-1.jar") != now {
		t.Error("no volvió el que había")
	}
}

// Si un cambio falla y además no se puede volver atrás, lo que se quitó no se borra: es la única copia.
func TestFailedRevertKeepsTheOnlyCopy(t *testing.T) {
	f := setup(t, "fabric")
	f.write("mods/a.jar", "valioso")
	f.write("carpeta/algo", "x") // al ponerla en el sitio de a.jar no se deja borrar
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	c := change{Action: ActionSet, At: day, Moved: []moved{{File: "mods/a.jar"}}}
	if err := apply(root, c, nil, []staged{{"carpeta", "mods/a.jar"}, {"no-existe", "mods/b.jar"}}); err == nil {
		t.Fatal("debía fallar")
	}
	if err := os.RemoveAll(filepath.Join(f.dir, "mods", "a.jar")); err != nil {
		t.Fatal(err)
	}
	f.write("mods/b.jar", "ajeno") // no lo puso el cambio: deshacer no lo toca
	f.undo()
	f.expect("a.jar", "b.jar")
	if read(t, f.dir, "mods/a.jar") != "valioso" {
		t.Error("no es el que había")
	}
}

// Rename pisa lo que haya: colocar un jar comprueba antes que el sitio esté libre.
func TestPlacingNeverOverwrites(t *testing.T) {
	f := setup(t, "fabric")
	f.write("uno", "1")
	f.write("dos", "2")
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fails(t, apply(root, change{Action: ActionSet, At: day}, nil, []staged{{"uno", "mods/a.jar"}, {"dos", "mods/a.jar"}}), "ya hay un archivo")
	f.expect()

	// Donde a.jar y A.jar son dos archivos, quitar uno no da permiso para pisar el otro.
	f.write("mods/a.jar", "a")
	f.write("mods/A.jar", "A")
	if len(f.jars()) != 2 {
		t.Skip("aquí las mayúsculas no distinguen archivos")
	}
	f.write("nuevo", "nuevo")
	fails(t, apply(root, change{Action: ActionSet, At: day, Moved: []moved{{File: "mods/A.jar"}}}, nil, []staged{{"nuevo", "mods/a.jar"}}), "ya hay un archivo")
	if read(t, f.dir, "mods/a.jar") != "a" || read(t, f.dir, "mods/A.jar") != "A" {
		t.Error("se perdió un archivo")
	}
}

func TestJarInFolder(t *testing.T) {
	for _, name := range []string{"mods/a.jar", "mods/A.JAR.disabled", "mods/" + strings.Repeat("a", 205) + ".jar"} {
		if !jarIn(name, "mods") {
			t.Errorf("%q está en la carpeta", name)
		}
	}
	for _, name := range []string{"", "mods", "mods/", "a.jar", "../mods/a.jar", "/mods/a.jar", "mods/../a.jar", "mods/x/../a.jar", "mods//a.jar", "mods/x/a.jar", "mods/a.txt", "server.properties"} {
		if jarIn(name, "mods") {
			t.Errorf("%q no", name)
		}
	}
	odd := []string{`mods/..\server.jar`, "mods/a.txt:b.jar"}
	if windows := filepath.Separator == '\\'; slices.ContainsFunc(odd, func(name string) bool { return jarIn(name, "mods") == windows || path.Dir(name) != "mods" }) {
		t.Error("en Windows «\\» y «:» salen del nombre; en los demás son una letra más")
	}
}
