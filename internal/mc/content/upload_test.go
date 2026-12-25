package content

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

type file struct {
	name string
	body []byte
}

func (f *fixture) upload(o UploadOptions, list ...file) (Result, error) {
	f.t.Helper()
	up, err := f.Upload(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	defer up.Close()
	for _, x := range list {
		if err := up.Add(ctx, x.name, bytes.NewReader(x.body)); err != nil {
			return Result{}, err
		}
	}
	return up.Commit(ctx, f.place, o)
}

func TestUpload(t *testing.T) {
	f := setup(t, "paper")
	out, err := f.upload(UploadOptions{}, file{`C:\Descargas\Mio.jar`, plugin(t, "Mio", "x: 3")})
	if err != nil || len(out.Installed) != 1 || out.Installed[0].Source != Local || out.Installed[0].Name != "Mio" {
		t.Fatalf("%+v, %v", out, err)
	}
	f.expect("Mio.jar")
	if items := f.list(); !items[0].Managed || items[0].InstalledBy != "ana" {
		t.Errorf("%+v", items)
	}
	next := file{"Mio-4.jar", plugin(t, "Mio", "x: 4")}
	_, err = f.upload(UploadOptions{}, next)
	if e, ok := fault.As(err); !ok || e.Field != "replace" {
		t.Errorf("%v", err)
	}
	if _, err := f.upload(UploadOptions{Replace: true}, next); err != nil {
		t.Fatal(err)
	}
	f.expect("Mio-4.jar")
	if _, err := f.Rollback(ctx, f.place); err != nil {
		t.Fatal(err)
	}
	f.expect("Mio.jar")

	pack := jar(t, map[string]string{"A.jar": string(plugin(t, "A", "")), "B.jar": string(plugin(t, "B", "")), "leeme.txt": "x", "sub/C.jar": "x"})
	if out, err := f.upload(UploadOptions{}, file{"varios.zip", pack}); err != nil || len(out.Installed) != 2 {
		t.Errorf("%+v, %v", out, err)
	}
	f.expect("A.jar", "B.jar", "Mio.jar")

	mod := file{"Mod.jar", fabric(t, "mod", "")}
	for name, c := range map[string]struct {
		list []file
		want string
	}{
		"nada": {nil, "ningún archivo"}, "otra cosa": {[]file{{"virus.exe", nil}}, "sube un archivo .jar"}, "roto": {[]file{{"x.jar", []byte("x")}}, "dañado"},
		"nombre": {[]file{{"x?.jar", plugin(t, "X", "")}}, "caracteres no permitidos"}, "zip sin jar": {[]file{{"x.zip", jar(t, map[string]string{"a": "b"})}}, "modpack"},
		"de otro cargador": {[]file{mod}, "está hecho para fabric"}, "repetidos": {[]file{{"X.jar", plugin(t, "X", "")}, {"x.jar", plugin(t, "Y", "")}}, "se llaman"},
	} {
		if _, err := f.upload(UploadOptions{}, c.list...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v; quería %q", name, err, c.want)
		}
	}
	f.expect("A.jar", "B.jar", "Mio.jar")
	if out, err := f.upload(UploadOptions{Force: true}, mod); err != nil || len(out.Warnings) != 1 {
		t.Errorf("a la fuerza: %+v, %v", out, err)
	}
	f.place.Online = true
	_, err = f.upload(UploadOptions{Replace: true}, next)
	fails(t, err, "apaga el servidor")
}

// clever es una tienda que además reconoce archivos y busca actualizaciones de una vez.
type clever struct {
	*shop
	asked [][]Channel
}

func (c *clever) Identify(_ context.Context, sums []string) (map[string]Version, error) {
	out := map[string]Version{}
	for _, list := range c.versions {
		for _, v := range list {
			for _, sum := range []string{v.File.Sum, sum1(c.files[v.File.URL])} {
				if slices.Contains(sums, sum) {
					out[sum] = v
				}
			}
		}
	}
	return out, c.err
}

func (c *clever) Latest(_ context.Context, sums []string, t Target, channels []Channel) (map[string]Version, error) {
	c.asked = append(c.asked, channels)
	known, err := c.Identify(ctx, sums)
	for sum, v := range known {
		best, _ := Pick(c.versions[v.ProjectID], t, channels[len(channels)-1])
		known[sum] = best
	}
	return known, err
}

func TestUploadIsRecognizedByTheShop(t *testing.T) {
	f := setup(t, "paper")
	smart := &clever{shop: f.shop}
	f.Service = New(smart, smart)
	body := plugin(t, "Vía", "")
	f.shop.publish("Via", "1", 0, body, paperOnly, needs("Lib")).Channel = Beta
	f.shop.publish("Lib", "1", 0, plugin(t, "Lib", ""), paperOnly)
	out, err := f.upload(UploadOptions{}, file{"descargado.jar", body})
	if err != nil || out.Installed[0].Source != "tienda" || out.Installed[0].ID != "Via" || out.Installed[0].File != "plugins/descargado.jar" || out.Installed[0].Dependencies[0].Name != "Lib" {
		t.Fatalf("%+v, %v", out, err)
	}
	f.shop.publish("Via", "2", 5, plugin(t, "Vía", "x: 1"), paperOnly).Channel = Beta
	items, _, _, err := f.List(ctx, f.dir, true)
	if err != nil || items[0].Update == nil || items[0].Update.Number != "2" {
		t.Fatalf("%+v, %v", items, err)
	}
	if len(smart.asked) != 1 || !slices.Equal(smart.asked[0], []Channel{Release, Beta}) {
		t.Errorf("canales %v", smart.asked)
	}
	f.shop.err = errors.New("sin red")
	if out, err := f.upload(UploadOptions{}, file{"Otro.jar", plugin(t, "Otro", "")}); err != nil || out.Installed[0].Source != Local {
		t.Errorf("sin red vale igual: %+v, %v", out, err)
	}
}

func TestAdopt(t *testing.T) {
	f := setup(t, "fabric")
	f.write("mods/uno.jar", string(fabric(t, "uno", "")))
	f.write("mods/leeme.txt", "x")
	root, _ := os.OpenRoot(f.dir)
	defer root.Close()
	target, _ := TargetFor("fabric", "26.3")
	pack := Pack{Source: Local, Name: "Mi pack", Version: "1", Manual: []ManualFile{{"Dos", "dos.jar", "https://autor.example/dos", ""}, {"Tres", "tres.jar", "javascript:x", ""}}}
	list, err := f.Adopt(ctx, root, target, "ana", pack)
	if err != nil || len(list) != 1 || list[0].Source != Bundled || list[0].InstalledBy != "ana" {
		t.Fatalf("%+v, %v", list, err)
	}
	if got, err := ReadPack(root); err != nil || got.Name != "Mi pack" {
		t.Errorf("%+v, %v", got, err)
	}
	found, _ := f.Audit(ctx, f.dir)
	if len(found) != 2 || found[0].Code != "manual_download" || !strings.Contains(found[0].Fix, "https://autor.example/dos") || strings.Contains(found[1].Fix, "javascript") {
		t.Errorf("%+v", found)
	}
	f.write("mods/dos.jar", string(fabric(t, "dos", "")))
	if found, _ := f.Audit(ctx, f.dir); len(found) != 1 {
		t.Errorf("%+v", found)
	}
}

func TestBrowse(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("A", "1", 0, plugin(t, "A", ""), paperOnly, needs("B"))
	f.shop.publish("A", "2", 3, plugin(t, "A", ""), paperOnly)
	f.shop.publish("A", "3", 9, plugin(t, "A", ""), []string{"velocity"})
	f.shop.publish("B", "1", 0, plugin(t, "B", ""), paperOnly)
	b := f.shop.projects["B"]
	b.Name = "Biblioteca"
	f.shop.projects["B"] = b
	target, err := TargetOf(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.Detail(ctx, "tienda", "A", target)
	if err != nil || d.Pick != "A-v2" || len(d.Versions) != 2 || d.Versions[0].Number != "2" || d.Versions[1].Dependencies[0].Name != "Biblioteca" {
		t.Errorf("%+v, %v", d, err)
	}
	if d, err := f.Detail(ctx, "tienda", "A", Target{}); err != nil || len(d.Versions) != 3 || d.Pick != "" {
		t.Errorf("%+v, %v", d, err)
	}
	for _, id := range []string{"Nada", "../x", ""} {
		if _, err := f.Detail(ctx, "tienda", id, target); !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if r, err := f.Search(ctx, "tienda", Query{Kind: Plugin, Text: " a "}); err != nil || len(r.Hits) != 1 {
		t.Errorf("%+v, %v", r, err)
	}
	if r, err := f.Search(ctx, "tienda", Query{Kind: Modpack}); err != nil || len(r.Hits) != 0 {
		t.Errorf("%+v, %v", r, err)
	}
	for _, q := range []Query{{Kind: Plugin, Text: strings.Repeat("a", 101)}, {Kind: Plugin, Page: -1}, {Kind: Plugin, Page: 101}, {Kind: Plugin, Text: "\xff"}} {
		if _, err := f.Search(ctx, "tienda", q); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%+v: %v", q, err)
		}
	}
	if len(f.Sources()) != 1 || !slices.Equal(LoadersFor("paper"), []string{"paper", "spigot", "bukkit"}) || !slices.Equal(LoadersFor("velocity"), []string{"velocity"}) {
		t.Error("tiendas y cargadores")
	}
}

func TestFileName(t *testing.T) {
	target, _ := TargetFor("fabric", "26.3")
	for name, want := range map[string]string{
		"Geophilic v3.7.mod.jar": "mods/Geophilic v3.7.mod.jar", "../../x.jar": "mods/mimod-1.0+a.jar", "a/b.jar": "mods/mimod-1.0+a.jar", `a\b.jar`: "mods/mimod-1.0+a.jar",
		"x.exe": "mods/mimod-1.0+a.jar", "": "mods/mimod-1.0+a.jar", "nul.jar": "mods/mimod-1.0+a.jar", "a\x00.jar": "mods/mimod-1.0+a.jar",
	} {
		if got := fileName(target, Project{Name: "Mi Mod"}, Version{Number: "1.0+a/", File: File{Name: name}}); got != want {
			t.Errorf("%q → %q", name, got)
		}
	}
}
