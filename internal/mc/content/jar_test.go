package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func look(t *testing.T, body []byte, mc string) (Jar, error) {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("a.jar", body, 0o600); err != nil {
		t.Fatal(err)
	}
	j, err := Inspect(ctx, root, "a.jar", mc)
	if left, _ := os.ReadDir(root.Name()); len(left) != 1 {
		t.Errorf("inspeccionar escribió algo: %v", left)
	}
	return j, err
}

func TestInspect(t *testing.T) {
	paper, _ := TargetFor("paper", "26.3")
	folia, _ := TargetFor("folia", "26.3")
	fabricT, _ := TargetFor("fabric", "26.3")
	quilt, _ := TargetFor("quilt", "26.3")
	forge, _ := TargetFor("forge", "1.20.1")
	neo, _ := TargetFor("neoforge", "1.21.1")
	oldNeo, _ := TargetFor("neoforge", "1.20.4")
	inner := string(fabric(t, "fabric-api-base", `,"provides":["base-alias"]`))
	for name, c := range map[string]struct {
		files map[string]string
		t     Target
		want  Descriptor
	}{
		"bukkit": {map[string]string{"plugin.yml": "name: Vía\nversion: 1.10\napi-version: 1.20\ndepend: [ViaVersion, Vault]\n"}, paper,
			Descriptor{ID: "Vía", Name: "Vía", Version: "1.10", API: "1.20", Depends: []string{"ViaVersion", "Vault"}}},
		"depend suelto": {map[string]string{"plugin.yml": "name: A\ndepend: Vault\n"}, paper, Descriptor{ID: "A", Name: "A", Depends: []string{"Vault"}}},
		"folia":         {map[string]string{"plugin.yml": "name: A\nfolia-supported: true\n"}, folia, Descriptor{ID: "A", Name: "A"}},
		"paper antes que bukkit": {map[string]string{"plugin.yml": "name: Viejo\n",
			"paper-plugin.yml": "name: Nuevo\ndependencies:\n  server:\n    Luck: {required: true}\n    Map: {required: false}\n    Core: {load: BEFORE}\n"}, paper,
			Descriptor{ID: "Nuevo", Name: "Nuevo", Depends: []string{"Core", "Luck"}}},
		"fabric": {map[string]string{"fabric.mod.json": "{\"id\":\"a\",\"name\":\"A\nB\",\"version\":\"2\",\"environment\":\"client\",\"depends\":{\"z\":\"*\",\"b\":[\"1\"]}}"}, fabricT,
			Descriptor{ID: "a", Name: "A B", Version: "2", ClientOnly: true, Depends: []string{"b", "z"}}},
		"quilt": {map[string]string{"quilt.mod.json": `{"quilt_loader":{"id":"q","version":"3","metadata":{"name":"Q"},"provides":[{"id":"p"}],"depends":["x",{"id":"y"},{"id":"o","optional":true}]},"minecraft":{"environment":"client"}}`,
			"fabric.mod.json": `{"id":"f"}`}, quilt, Descriptor{ID: "q", Name: "Q", Version: "3", ClientOnly: true, Depends: []string{"x", "y"}, Provides: []string{"p"}}},
		"forge": {map[string]string{"META-INF/mods.toml": "[[mods]]\nmodId='m'\nversion='${file.jarVersion}'\ndisplayName='M'\n[[mods]]\nmodId='otro'\n[[dependencies.m]]\nmodId='lib'\nmandatory=true\nside='BOTH'\n[[dependencies.m]]\nmodId='opt'\nmandatory=false\n[[dependencies.m]]\nmodId='cli'\nmandatory=true\nside='CLIENT'\n"}, forge,
			Descriptor{ID: "m", Name: "M", Depends: []string{"lib"}, Provides: []string{"otro"}}},
		"neoforge": {map[string]string{"META-INF/neoforge.mods.toml": "clientSideOnly=true\n[[mods]]\nmodId='n'\nprovides=['x']\n[[dependencies.n]]\nmodId='lib'\ntype='required'\n[[dependencies.n]]\nmodId='no'\ntype='optional'\n"}, neo,
			Descriptor{ID: "n", Name: "n", ClientOnly: true, Depends: []string{"lib"}, Provides: []string{"x"}}},
		"neoforge antiguo": {map[string]string{"META-INF/mods.toml": "[[mods]]\nmodId='m'\n[[dependencies.m]]\nmodId='minecraft'\nmandatory=true\nside='CLIENT'\n"}, oldNeo,
			Descriptor{ID: "m", Name: "m", ClientOnly: true}},
		"forge antiguo":           {map[string]string{"mcmod.info": `[{"modid":"v","name":"Viejo"}]`}, forge, Descriptor{ID: "v", Name: "Viejo"}},
		"forge antiguo con lista": {map[string]string{"mcmod.info": `{"modList":[{"modid":"v"}]}`}, forge, Descriptor{ID: "v", Name: "v"}},
	} {
		j, err := look(t, jar(t, c.files), c.t.MCVersion)
		got, ok := j.For(c.t)
		if err != nil || !ok {
			t.Errorf("%s: %+v, %v", name, j, err)
			continue
		}
		if got.ID != c.want.ID || got.Name != c.want.Name || got.Version != c.want.Version || got.ClientOnly != c.want.ClientOnly || got.API != c.want.API ||
			!slices.Equal(got.Depends, c.want.Depends) || !slices.Equal(got.Provides, c.want.Provides) {
			t.Errorf("%s: %+v; quería %+v", name, got, c.want)
		}
	}
	if j, _ := look(t, jar(t, map[string]string{"plugin.yml": "name: A\n"}), "26.3"); len(j.Descriptors) != 1 {
		t.Error("falta la ficha")
	} else if _, ok := j.For(folia); ok {
		t.Error("Folia pide que el plugin lo declare")
	}
	j, err := look(t, jar(t, map[string]string{"META-INF/jars/base.jar": inner, "META-INF/jars/roto.jar": "x", "suelto.jar": "x", "sub/otro.jar": "x"}), "26.3")
	if err != nil || !slices.Equal(j.Bundled, []string{"fabric-api-base", "base-alias"}) || !slices.Equal(j.Archives, []string{"suelto.jar"}) {
		t.Errorf("%+v, %v", j, err)
	}
	j, _ = look(t, jar(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nFMLModType: LIBRARY\r\n"}), "1.21.1")
	if !j.supports(neo) || j.supports(fabricT) {
		t.Errorf("%+v", j)
	}
}

// Una ficha mal hecha o con trampas no rompe nada ni cuela textos raros.
func TestInspectHostileJars(t *testing.T) {
	long := strings.Repeat("a", maxDescriptor+1)
	bomb := "a: &a [x,x,x,x,x,x,x,x,x]\nb: &b [*a,*a,*a,*a,*a,*a,*a,*a,*a]\nc: &c [*b,*b,*b,*b,*b,*b,*b,*b,*b]\nd: &d [*c,*c,*c,*c,*c,*c,*c,*c,*c]\ne: &e [*d,*d,*d,*d,*d,*d,*d,*d,*d]\nf: &f [*e,*e,*e,*e,*e,*e,*e,*e,*e]\nname: B\ndepend: *f\n"
	for name, files := range map[string]map[string]string{
		"vacías":  {"plugin.yml": "", "fabric.mod.json": "", "quilt.mod.json": "[]", "META-INF/mods.toml": "", "mcmod.info": "", "velocity-plugin.json": "1"},
		"rotas":   {"plugin.yml": "\t: [", "fabric.mod.json": "{", "META-INF/mods.toml": "[[mods", "mcmod.info": "{", "bungee.yml": "- a"},
		"tipos":   {"plugin.yml": "name: [a]\n", "fabric.mod.json": `{"id":7,"depends":7}`, "META-INF/mods.toml": "mods=1\ndependencies=2", "quilt.mod.json": `{"quilt_loader":7}`},
		"enormes": {"plugin.yml": "name: " + long, "fabric.mod.json": `{"id":"` + long + `"}`},
	} {
		if j, err := look(t, jar(t, files), "26.3"); err != nil || len(j.Descriptors) != 0 {
			t.Errorf("%s: %+v, %v", name, j, err)
		}
	}
	if j, _ := look(t, jar(t, map[string]string{"plugin.yml": bomb}), "26.3"); len(j.Descriptors) > 1 {
		t.Errorf("%+v", j)
	}
	j, _ := look(t, jar(t, map[string]string{"fabric.mod.json": `{"id":"a\u0000\u001b[31m","name":"\u202eevil` + strings.Repeat("x", 500) + `"}`}), "26.3")
	if d := j.Descriptors[0]; d.ID != "a[31m" || strings.ContainsRune(d.Name, '\u202e') || len([]rune(d.Name)) != maxName {
		t.Errorf("%q %q", d.ID, d.Name)
	}
	if _, err := look(t, []byte("no"), "26.3"); err == nil {
		t.Error("eso no es un zip")
	}
}

func TestAudit(t *testing.T) {
	f := setup(t, "paper")
	f.shop.publish("Lib", "1", 0, plugin(t, "Lib", ""), paperOnly)
	f.shop.publish("Main", "1", 0, plugin(t, "Main", ""), paperOnly, Dependency{ID: "Enemy", Kind: Incompatible})
	f.shop.publish("Enemy", "1", 0, plugin(t, "Enemy", ""), paperOnly)
	f.install("Lib")
	f.install("Main")
	if codes := f.codes(); len(codes) != 0 {
		t.Fatalf("%+v", codes)
	}
	_, err := f.Install(ctx, f.place, Install{Source: "tienda", ID: "Enemy"}, nil)
	fails(t, err, "«Main» no funciona junto a «Enemy»")
	f.write("plugins/Copia.jar", string(plugin(t, "Main", "")))
	f.write("plugins/Roto.jar", "x")
	f.write("plugins/Mod.jar", string(fabric(t, "mod", "")))
	f.write("plugins/Futuro.jar", string(plugin(t, "Futuro", "api-version: '99.1'\ndepend: [NoEsta]")))
	f.write("plugins/Lib-1.jar", string(plugin(t, "Lib", "load: STARTUP")))
	f.write("mods/x.jar", "x")
	if err := os.Remove(filepath.Join(f.dir, "plugins", "Main-1.jar")); err != nil {
		t.Fatal(err)
	}
	f.write("plugins/Copia2.jar", string(plugin(t, "Main", "")))
	codes := f.codes()
	for code, severity := range map[string]string{
		"duplicate": Bad, "not_recognized": Bad, "wrong_loader": Bad, "wrong_version": Bad, "missing_dependency": Bad, "changed_file": Warn,
		"missing_file": Bad, "wrong_folder": Warn,
	} {
		if got, ok := codes[code]; !ok || got.Severity != severity {
			t.Errorf("%s: %+v", code, got)
		}
		delete(codes, code)
	}
	if len(codes) != 0 {
		t.Errorf("de más: %+v", codes)
	}
	list, _ := f.Audit(ctx, f.dir)
	if list[0].Severity != Bad || list[len(list)-1].Severity != Warn {
		t.Error("primero lo grave")
	}
}

func TestAuditMods(t *testing.T) {
	f := setup(t, "fabric")
	api := jar(t, map[string]string{"fabric.mod.json": `{"id":"fabric-api"}`, "META-INF/jars/base.jar": string(fabric(t, "fabric-api-base", ""))})
	f.write("mods/api.jar", string(api))
	f.write("mods/uno.jar", string(fabric(t, "uno", `,"depends":{"fabric-api-base":"*","minecraft":"*","fabricloader":"*"}`)))
	if codes := f.codes(); len(codes) != 0 {
		t.Fatalf("lo cubre lo que lleva dentro: %+v", codes)
	}
	f.write("mods/dos.jar", string(fabric(t, "dos", `,"depends":{"falta":"*"}`)))
	f.write("mods/cliente.jar", string(fabric(t, "cliente", `,"environment":"client","depends":{"tampoco":"*"}`)))
	codes := f.codes()
	if c := codes["missing_dependency"]; c.Severity != Warn || !strings.Contains(c.Title, "falta") {
		t.Errorf("%+v", c)
	}
	if c := codes["client_only"]; c.Severity != Warn || len(codes) != 2 {
		t.Errorf("%+v", codes)
	}
}
