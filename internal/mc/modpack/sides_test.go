package modpack

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/mc/content"
)

// forgeJar es un mod de Forge; needs son parejas de mod y lado, como en su ficha.
func forgeJar(t testing.TB, id string, needs ...string) string {
	text := "[[mods]]\nmodId=\"" + id + "\"\ndisplayName=\"" + id + "\"\n"
	for i := 0; i+1 < len(needs); i += 2 {
		text += "[[dependencies." + id + "]]\nmodId=\"" + needs[i] + "\"\nmandatory=true\nside=\"" + needs[i+1] + "\"\n"
	}
	return string(zipOf(t, e("META-INF/mods.toml", text)))
}

// clientOnly hace que la tienda reconozca esas huellas como de un mod solo de cliente.
func (f *fixture) clientOnly(id string, sums ...string) {
	if f.store.known == nil {
		f.store.known = map[string]content.Version{}
	}
	for _, x := range sums {
		f.store.known[x] = content.Version{ID: id + "-v1", ProjectID: id}
	}
	f.store.projects = append(f.store.projects, content.Project{ID: id, Name: id, Side: content.Side{Client: content.SupportRequired, Server: content.SupportUnsupported}})
}

// groups resume una vista previa: archivo → grupo y por qué.
func groups(mods []content.PackMod) map[string]string {
	out := map[string]string{}
	for _, m := range mods {
		out[m.File[strings.LastIndex(m.File, "/")+1:]] = strings.TrimSpace(string(m.Group) + " " + m.Why)
	}
	return out
}

func same(t *testing.T, got, want map[string]string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("grupos:\n%v\nquería:\n%v", got, want)
	}
}

func (f *fixture) leftOut() []content.LeftOut {
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	defer root.Close()
	pack, err := content.ReadPack(root)
	if err != nil {
		f.t.Fatal(err)
	}
	return pack.LeftOut
}

const curseAPI = "https://api.curseforge.com/v1/"

// curseFile es un archivo de CurseForge de la prueba.
type curseFile struct {
	id, mod    int
	name, body string
	tags       []string
	needs      []int
	manual     bool
	serverPack int
	isServer   bool
}

func curseURL(name string) string { return "https://edge.forgecdn.net/files/" + name }

func (f *fixture) curseJSON(x curseFile) string {
	url, _ := json.Marshal(curseURL(x.name))
	if x.manual {
		url = []byte("null")
	}
	f.web.files[curseURL(x.name)] = x.body
	deps := []map[string]int{}
	for _, n := range x.needs {
		deps = append(deps, map[string]int{"modId": n, "relationType": 3})
	}
	tags, _ := json.Marshal(append([]string{"1.20.1", "Forge"}, x.tags...))
	needs, _ := json.Marshal(deps)
	return fmt.Sprintf(`{"id":%d,"modId":%d,"isAvailable":true,"fileName":%q,"displayName":%q,"downloadUrl":%s,"gameVersions":%s,"dependencies":%s,"isServerPack":%t,"serverPackFileId":%d,"hashes":[{"value":"%040x","algo":1}]}`,
		x.id, x.mod, x.name, x.name, url, tags, needs, x.isServer, x.serverPack, x.id)
}

func sha1Of(id int) string { return fmt.Sprintf("%040x", id) }

// curseShop publica un modpack (proyecto 900) con esos mods y devuelve su zip normal.
func (f *fixture) curseShop(mods ...curseFile) string {
	f.key = "una-clave-cualquiera-larga"
	projects, list, refs := []string{`{"id":900,"name":"Pack","classId":4471}`}, []string{}, []string{}
	for _, m := range mods {
		projects = append(projects, fmt.Sprintf(`{"id":%d,"name":%q,"classId":6}`, m.mod, strings.TrimSuffix(m.name, ".jar")))
		list = append(list, f.curseJSON(m))
		refs = append(refs, fmt.Sprintf(`{"projectID":%d,"fileID":%d,"required":true}`, m.mod, m.id))
	}
	f.curse.Set(curseAPI+"mods", []byte(`{"data":[`+strings.Join(projects, ",")+`]}`))
	f.curse.Set(curseAPI+"mods/files", []byte(`{"data":[`+strings.Join(list, ",")+`]}`))
	return string(zipOf(f.t, e(curseManifest, `{"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.4.32","primary":true}]},"manifestType":"minecraftModpack","manifestVersion":1,"name":"Mundo","version":"2","files":[`+
		strings.Join(refs, ",")+`],"overrides":"overrides"}`), e("overrides/config/a", "1"), e("overrides/mods/dentro.jar", forgeJar(f.t, "dentro"))))
}

// El caso real de «Create: Perfect World»: mods de cliente sin etiquetar, uno que otro pide solo en el
// cliente y descargas manuales.
func TestCursePackLeavesClientModsOut(t *testing.T) {
	for name, c := range map[string]struct {
		side, preview, final string
		tree                 []string
	}{
		"Athena solo en el cliente": {"CLIENT", "unknown undecided", "client store", []string{"mods/chipped.jar", "mods/dentro.jar"}},
		"Athena en los dos lados":   {"BOTH", "unknown undecided", "both needed", []string{"mods/athena.jar", "mods/chipped.jar", "mods/dentro.jar"}},
	} {
		f := setup(t)
		f.serve("forge", "1.20.1")
		zip := f.curseShop(
			curseFile{id: 1, mod: 101, name: "chipped.jar", body: forgeJar(t, "chipped", "minecraft", "BOTH", "athena", c.side), tags: []string{"Client", "Server"}, needs: []int{102}},
			curseFile{id: 2, mod: 102, name: "athena.jar", body: forgeJar(t, "athena"), tags: []string{"Client"}},
			curseFile{id: 3, mod: 103, name: "freecam.jar", body: forgeJar(t, "freecam")},
			curseFile{id: 4, mod: 104, name: "mapa.jar", manual: true, tags: []string{"Client"}},
			curseFile{id: 5, mod: 105, name: "motor.jar", manual: true},
		)
		f.clientOnly("Freecam", sha1Of(3))
		p, err := f.Receive(ctx, "ana", strings.NewReader(zip))
		if err != nil {
			t.Fatal(err)
		}
		same(t, groups(p.Mods), map[string]string{"chipped.jar": "both", "athena.jar": c.preview, "freecam.jar": "client store", "mapa.jar": "client store", "motor.jar": "unknown", "dentro.jar": "unknown"})
		if p.ClientOnly != 2 || p.Files != 2 || len(p.Manual) != 1 || p.Manual[0].File != "motor.jar" || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "1 mod viene dentro") {
			t.Errorf("%s: %+v", name, p)
		}
		out, err := f.install(p.Token, Choice{})
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.DeleteFunc(f.tree(), func(n string) bool { return !strings.HasPrefix(n, "mods/") }); !slices.Equal(got, c.tree) {
			t.Errorf("%s: %q", name, got)
		}
		if slices.Contains(f.web.asked, curseURL("freecam.jar")) {
			t.Error("lo que ya se sabe que es de cliente no se descarga")
		}
		left := f.leftOut()
		if i := slices.IndexFunc(left, func(x content.LeftOut) bool { return x.File == "athena.jar" }); (i >= 0) != (c.final == "client store") || len(left) != len(out.LeftOut) || len(out.Manual) != 1 {
			t.Errorf("%s: %+v %+v", name, left, out)
		}
		if i := slices.IndexFunc(left, func(x content.LeftOut) bool { return x.File == "freecam.jar" }); i < 0 || left[i].Why != content.WhyStore || left[i].Source != "tienda" || left[i].ID != "Freecam" {
			t.Errorf("%s: %+v", name, left)
		}
		if !strings.Contains(out.Summary(), "solo para el cliente") {
			t.Errorf("%s", out.Summary())
		}
		list, err := f.Content.Audit(ctx, f.dir)
		if err != nil || len(list) != 1 || list[0].Code != "manual_download" {
			t.Errorf("%s: la revisión queda limpia: %+v, %v", name, list, err)
		}
	}
}

// El pack dice que un mod es de cliente, pero el jar de otro lo pide en el servidor y nadie lo avisó antes.
func TestNeededClientModIsFetched(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	lib := f.mod("mods/lib.jar", modJar(t, "lib"))
	lib.Env = map[string]string{"server": "unsupported", "client": "required"}
	other := f.mod("mods/otro.jar", modJar(t, "otro"))
	other.Env = lib.Env
	user := f.mod("mods/usa.jar", string(zipOf(t, e("fabric.mod.json", `{"id":"usa","version":"1","depends":{"lib":"*","minecraft":"*"}}`))))
	texture := f.mod("shaderpacks/luz.zip", "x")
	texture.Env = lib.Env
	p, err := f.receive(e(modrinthIndex, index(lib, other, user, texture)))
	if err != nil {
		t.Fatal(err)
	}
	same(t, groups(p.Mods), map[string]string{"lib.jar": "client pack", "otro.jar": "client pack", "usa.jar": "unknown", "luz.zip": "client pack"})
	if p.Files != 1 || p.ClientOnly != 3 {
		t.Errorf("%+v", p)
	}
	out, err := f.install(p.Token, Choice{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"colmena.lock.json", "mods/lib.jar", "mods/usa.jar", "server.properties"}; !slices.Equal(f.tree(), want) || len(out.LeftOut) != 2 {
		t.Errorf("%q %+v", f.tree(), out.LeftOut)
	}
}

func TestSidesInsideZip(t *testing.T) {
	f := setup(t)
	f.serve("fabric", "26.3")
	client := string(zipOf(t, e("fabric.mod.json", `{"id":"cli","version":"1","environment":"client"}`)))
	only := string(zipOf(t, e("fabric.mod.json", `{"id":"srv","version":"1","environment":"server"}`)))
	free := modJar(t, "free")
	f.clientOnly("Free", sum(free))
	items := []entry{e("Pack/mods/cli.jar", client), e("Pack/mods/srv.jar", only), e("Pack/mods/free.jar", free), e("Pack/mods/uno.jar", modJar(t, "uno")), e("Pack/config/x", "1")}
	p, err := f.receive(items...)
	if err != nil {
		t.Fatal(err)
	}
	same(t, groups(p.Mods), map[string]string{"cli.jar": "client file", "srv.jar": "server", "free.jar": "client store", "uno.jar": "unknown"})
	// Lo que se vio en la vista previa vale aunque al instalar la tienda no conteste.
	f.store.down = true
	out, err := f.install(p.Token, Choice{Software: "fabric", MCVersion: "26.3"})
	if err != nil || !out.Unsure || len(out.LeftOut) != 2 || !strings.Contains(out.Summary(), "No se pudo preguntar") {
		t.Fatalf("%+v, %v", out, err)
	}
	if want := []string{"colmena.lock.json", "config/x", "mods/srv.jar", "mods/uno.jar", "server.properties"}; !slices.Equal(f.tree(), want) {
		t.Errorf("%q", f.tree())
	}
	p, err = f.receive(items...)
	if err != nil || len(p.Warnings) != 2 || groups(p.Mods)["free.jar"] != "unknown" || groups(p.Mods)["cli.jar"] != "client file" {
		t.Errorf("sin red se avisa: %+v, %v", p, err)
	}
	if left, _ := os.ReadDir(f.Dir); len(left) != 1 {
		t.Errorf("deja restos: %v", left)
	}
}

func TestServerPackOfTheAuthor(t *testing.T) {
	mods := func(f *fixture) string {
		return f.curseShop(
			curseFile{id: 1, mod: 101, name: "uno.jar", body: forgeJar(f.t, "uno"), tags: []string{"Client", "Server"}},
			curseFile{id: 2, mod: 102, name: "menu.jar", body: forgeJar(f.t, "menu"), tags: []string{"Client"}},
			curseFile{id: 3, mod: 103, name: "motor.jar", manual: true, tags: []string{"Client", "Server"}})
	}
	// Sin manifest, con los mods sueltos, uno de cliente colado, un índice de adorno y guiones.
	body := func(t *testing.T) string {
		return string(zipOf(t, e("Server/mods/uno.jar", forgeJar(t, "uno")), e("Server/mods/menu.jar", forgeJar(t, "menu")), e("Server/mods/motor.jar", forgeJar(t, "motor")),
			e("Server/config/a", "servidor"), e("Server/run.sh", "#!/bin/sh\necho"), e("Server/forge-1.20.1-47.1.0-installer.jar", "x"), e("Server/user_jvm_args.txt", "-Xmx1G")))
	}
	pack := curseFile{id: 11, mod: 900, name: "pack.zip", serverPack: 12}
	server := curseFile{id: 12, mod: 900, name: "pack-server.zip", isServer: true}
	publish := func(f *fixture, normal, forServer curseFile) {
		f.curse.Set(curseAPI+"mods/900/files/11", []byte(`{"data":`+f.curseJSON(normal)+`}`))
		f.curse.Set(curseAPI+"mods/900/files/12", []byte(`{"data":`+f.curseJSON(forServer)+`}`))
	}

	f := setup(t)
	f.serve("forge", "1.20.1")
	pack.body, server.body = mods(f), body(t)
	publish(f, pack, server)
	p, err := f.Fetch(ctx, "ana", "curseforge", "900", "11")
	if err != nil {
		t.Fatal(err)
	}
	if !p.ServerPack || p.Software != "forge" || p.MCVersion != "1.20.1" || p.Loader != "47.4.32" || p.Name != "Mundo" || p.Version != "2" || p.Files != 0 || len(p.Manual) != 0 || len(p.Scripts) != 1 || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "2 mods vienen dentro") {
		t.Errorf("%+v", p)
	}
	same(t, groups(p.Mods), map[string]string{"uno.jar": "both", "menu.jar": "client store", "motor.jar": "both"})
	if left, _ := os.ReadDir(f.Dir); len(left) != 1 {
		t.Errorf("deja restos: %v", left)
	}
	if _, err := f.install(p.Token, Choice{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"colmena.lock.json", "config/a", "mods/motor.jar", "mods/uno.jar", "server.properties"}; !slices.Equal(f.tree(), want) || f.read("config/a") != "servidor" {
		t.Errorf("%q", f.tree())
	}
	if left := f.leftOut(); len(left) != 1 || left[0].File != "menu.jar" {
		t.Errorf("%+v", left)
	}

	for name, c := range map[string]struct {
		change func(x *curseFile)
		want   string
	}{
		"no se descarga":  {func(x *curseFile) { x.body = "" }, "no parece un modpack"},
		"sin permiso":     {func(x *curseFile) { x.manual = true }, "no deja que lo descargue"},
		"de otro":         {func(x *curseFile) { x.mod = 901 }, "de otro proyecto"},
		"solo instalador": {func(x *curseFile) { x.body = string(zipOf(t, e("instalar.jar", "x"), e("config/a", "x"))) }, "no parece un modpack"},
		"con trampa":      {func(x *curseFile) { x.body = string(zipOf(t, e("mods/a.jar", "x"), e("../fuera", "x"))) }, "ruta no permitida"},
	} {
		f := setup(t)
		bad := server
		bad.body = body(t)
		c.change(&bad)
		pack.body = mods(f)
		publish(f, pack, bad)
		p, err := f.Fetch(ctx, "ana", "curseforge", "900", "11")
		if err != nil {
			t.Errorf("%s: debía seguir con el normal: %v", name, err)
			continue
		}
		if p.ServerPack || len(p.Warnings) != 2 || !strings.Contains(p.Warnings[0], "paquete para servidores") || p.Loader != "47.4.32" || p.ClientOnly != 1 || len(p.Manual) != 1 {
			t.Errorf("%s: %+v", name, p)
		}
		if name != "no se descarga" && !strings.Contains(p.Warnings[0], c.want) {
			t.Errorf("%s: %q", name, p.Warnings)
		}
		if left, _ := os.ReadDir(f.Dir); len(left) != 1 {
			t.Errorf("%s deja restos: %v", name, left)
		}
	}
}
