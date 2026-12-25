package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(f, body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pluginJar(t *testing.T, name string) []byte {
	return zipped(t, map[string]string{"plugin.yml": "name: " + name + "\nversion: '1'\n"})
}

func sha1Of(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

func sha512Of(b []byte) string { s := sha512.Sum512(b); return hex.EncodeToString(s[:]) }

const modrinthAPI = "https://api.modrinth.com/v2/"

// publishModrinth pone en la tienda de mentira dos plugins, uno que necesita al otro.
func (h *harness) publishModrinth() {
	version := func(id, project, number, name, date, deps string) string {
		body := pluginJar(h.t, name)
		url := "https://cdn.modrinth.com/data/" + id + ".jar"
		h.mc.Set(url, body)
		return fmt.Sprintf(`{"id":%q,"project_id":%q,"version_number":%q,"version_type":"release","date_published":%q,"loaders":["paper"],"game_versions":["26.3"],
			"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"%s-%s.jar","primary":true,"size":%d}],"dependencies":[%s]}`, id, project, number, date, sha512Of(body), url, name, number, len(body), deps)
	}
	main := version("mainv1", "main", "1.0", "Main", "2026-01-01T00:00:00Z", `{"project_id":"lib","dependency_type":"required"}`)
	next := version("mainv2", "main", "2.0", "Main", "2026-02-01T00:00:00Z", `{"project_id":"lib","dependency_type":"required"}`)
	lib := version("libv1", "lib", "1.0", "Lib", "2026-01-01T00:00:00Z", "")
	h.mc.Set(modrinthAPI+"projects", []byte(`[{"id":"main","slug":"main","title":"Main","server_side":"required","client_side":"unsupported"},{"id":"lib","slug":"lib","title":"Lib","server_side":"optional","client_side":"optional"}]`))
	h.mc.Set(modrinthAPI+"project/main/version", []byte(`[`+main+`]`))
	h.mc.Set(modrinthAPI+"project/lib/version", []byte(`[`+lib+`]`))
	h.mc.Set(modrinthAPI+"version_files/update", []byte(`{"`+sha512Of(pluginJar(h.t, "Main"))+`":`+next+`}`))
	h.mc.Set(modrinthAPI+"version_files", []byte(`{}`))
	h.mc.Set(modrinthAPI+"search", []byte(`{"total_hits":1,"hits":[{"project_id":"main","slug":"main","title":"Main","author":"ana","latest_version":"mainv1","categories":["paper","utility"],"versions":["26.3"],"server_side":"unknown","client_side":"unknown"}]}`))
	h.mc.Set(modrinthAPI+"versions", []byte(`[`+main+`]`))
	h.mc.Set(modrinthAPI+"version/mainv1", []byte(main))
}

// expireStoreCache hace como si hubieran pasado los minutos que las tiendas guardan sus listas:
// lo que se publique ahora se ve en la siguiente consulta.
func (h *harness) expireStoreCache() {
	h.t.Helper()
	if err := os.RemoveAll(filepath.Join(h.dir, "cache")); err != nil {
		h.t.Fatal(err)
	}
}

func (c *client) send(path, name string, body []byte) reply {
	c.h.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, err := w.CreateFormFile("file", name)
	if err != nil {
		c.h.t.Fatal(err)
	}
	_, _ = f.Write(body)
	_ = w.Close()
	return c.request("POST", path, b.String(), func(r *http.Request) { r.Header.Set("Content-Type", w.FormDataContentType()) })
}

func TestContentStore(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	id := adm.minecraft()
	look, op := h.member(adm, "mira", store.RoleViewer), h.member(adm, "opera", store.RoleOperator)

	var sources []struct {
		ID        string
		Available bool
		NeedsKey  bool `json:"needs_key"`
	}
	look.want(200, "GET", "/api/minecraft/content/sources", "").into(t, &sources)
	if len(sources) != 3 || sources[0].ID != "modrinth" || !sources[0].Available || sources[2].Available || !sources[2].NeedsKey {
		t.Errorf("%+v", sources)
	}
	var found struct {
		Hits  []hitView
		Total int
	}
	look.want(200, "GET", "/api/minecraft/content/search?source=modrinth&q=main&kind=plugin&mc_version=26.3&loader=paper&page=1", "").into(t, &found)
	if len(found.Hits) != 1 || found.Hits[0].Latest.Version != "1.0" || found.Hits[0].Latest.Dependencies[0].Name != "Lib" || found.Hits[0].Side.Server != "optional" || !slices.Equal(found.Hits[0].Loaders, []string{"paper"}) {
		t.Errorf("%+v", found)
	}
	for query, want := range map[string]int{
		"kind=mapa": 400, "source=nada": 400, "page=x": 400, "page=0": 200, "mc_version=../x": 400, "loader=A%20B": 400, "source=curseforge": 409, "q=" + strings.Repeat("a", 200): 400,
	} {
		if r := look.do("GET", "/api/minecraft/content/search?"+query, ""); r.status != want || query == "source=curseforge" && r.code() != "key_missing" {
			t.Errorf("%s = %d %s", query, r.status, r.body)
		}
	}
	var detail struct {
		Name, Recommended string
		Versions          []struct{ ID string }
	}
	look.want(200, "GET", "/api/minecraft/content/modrinth/main?instance="+id, "").into(t, &detail)
	if detail.Name != "Main" || detail.Recommended != "mainv1" || len(detail.Versions) != 1 {
		t.Errorf("%+v", detail)
	}
	look.want(404, "GET", "/api/minecraft/content/modrinth/nada?instance=nada", "")

	base := "/api/instances/" + id + "/content"
	look.want(403, "POST", base, `{"source":"modrinth","content_id":"main"}`)
	var out changeView
	op.want(201, "POST", base, `{"source":"modrinth","content_id":"main"}`).into(t, &out)
	if len(out.Installed) != 2 || out.Installed[0].ID != "main" || out.Installed[1].Name != "Lib" || out.Installed[0].InstalledBy != "opera" {
		t.Fatalf("%+v", out)
	}
	if r := op.do("POST", base, `{"source":"modrinth","content_id":"main"}`); r.status != 409 {
		t.Errorf("ya está: %d %s", r.status, r.body)
	}
	type listing struct {
		Items []itemView
		Undo  *struct{ Action string }
	}
	var list listing
	look.want(200, "GET", base, "").into(t, &list)
	if len(list.Items) != 2 || list.Items[0].UpdateTo != "2.0" || list.Undo == nil || list.Undo.Action != "install" {
		t.Errorf("%+v", list)
	}
	var update struct {
		Installed []itemView
		Updates   []updateView
		DryRun    bool `json:"dry_run"`
	}
	op.want(200, "POST", base+"/update-all", `{"dry_run":true}`).into(t, &update)
	if !update.DryRun || len(update.Updates) != 1 || update.Updates[0].To != "2.0" || len(update.Installed) != 0 {
		t.Errorf("%+v", update)
	}
	op.want(200, "POST", base+"/update", `{"ids":["main"]}`).into(t, &update)
	if len(update.Installed) != 1 || update.Installed[0].Version != "2.0" {
		t.Errorf("%+v", update)
	}
	op.want(409, "DELETE", base+"/lib", "")
	op.want(204, "DELETE", base+"/lib?force=true&source=modrinth", "")
	op.want(404, "DELETE", base+"/lib", "")
	var audit struct {
		Findings []struct{ Code, Fix string }
	}
	look.want(200, "GET", base+"/audit", "").into(t, &audit)
	if len(audit.Findings) != 1 || audit.Findings[0].Code != "missing_dependency" || audit.Findings[0].Fix == "" {
		t.Errorf("%+v", audit)
	}
	op.want(200, "POST", base+"/rollback", "").into(t, &list)
	if len(list.Items) != 2 {
		t.Errorf("%+v", list)
	}

	if r := op.send(base+"/upload", "Mio.jar", pluginJar(t, "Mio")); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	for name, c := range map[string]struct {
		file, query string
		body        []byte
		status      int
		code        string
	}{
		"repetido":  {"Mio2.jar", "", pluginJar(t, "Mio"), 409, "conflict"},
		"cambiado":  {"Mio2.jar", "?replace=true", pluginJar(t, "Mio"), 201, ""},
		"de fabric": {"Mod.jar", "", zipped(t, map[string]string{"fabric.mod.json": `{"id":"x"}`}), 409, "wrong_loader"},
		"exe":       {"x.exe", "", []byte("x"), 400, "invalid_request"},
	} {
		if r := op.send(base+"/upload"+c.query, c.file, c.body); r.status != c.status || r.code() != c.code {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if r := op.do("POST", base+"/upload", `{}`); r.status != 415 {
		t.Errorf("%d %s", r.status, r.body)
	}
	op.want(202, "POST", "/api/instances/"+id+"/start", "")
	op.state(id, instance.StateRunning)
	if r := op.do("DELETE", base+"/main", ""); r.status != 409 || !strings.Contains(r.body, "apaga el servidor") {
		t.Errorf("%d %s", r.status, r.body)
	}
	op.want(202, "POST", "/api/instances/"+id+"/stop", "")
	op.state(id, instance.StateStopped)

	entries := adm.want(200, "GET", "/api/audit?limit=100", "").body
	for _, want := range []string{"content.install", "Main 1.0, Lib 1.0", "content.update", "content.remove", "content.rollback", "content.upload"} {
		if !strings.Contains(entries, want) {
			t.Errorf("la auditoría no tiene %q", want)
		}
	}
	var game instance.View
	adm.want(201, "POST", "/api/instances", `{"name":"Otro","template":"testgame"}`).into(t, &game)
	look.want(404, "GET", "/api/instances/"+game.ID+"/content", "")
}

func (h *harness) modpack(extra map[string]string) []byte {
	files := map[string]string{
		"modrinth.index.json":    `{"formatVersion":1,"game":"minecraft","versionId":"1.0","name":"Mi pack","files":[],"dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"}}`,
		"overrides/mods/uno.jar": string(zipped(h.t, map[string]string{"fabric.mod.json": `{"id":"uno","version":"1"}`})), "overrides/start.sh": "#!/bin/sh\n",
	}
	for name, body := range extra {
		files[name] = body
	}
	return zipped(h.t, files)
}

func TestModpackCreatesInstance(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	h.plantJava(25)
	adm := h.admin()
	op := h.member(adm, "opera", store.RoleOperator)
	if r := op.send("/api/minecraft/modpacks/upload", "p.mrpack", h.modpack(nil)); r.status != 403 {
		t.Errorf("crear instancias es de administradores: %d", r.status)
	}
	var pack packView
	r := adm.send("/api/minecraft/modpacks/upload", "p.mrpack", h.modpack(map[string]string{
		"overrides/mods/freecam.jar": string(zipped(t, map[string]string{"fabric.mod.json": `{"id":"freecam","name":"Freecam","version":"1","environment":"client"}`})),
	}))
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r.into(t, &pack)
	if pack.Software != "fabric" || pack.Loader != "0.20.1" || len(pack.Scripts) != 1 || pack.Scripts[0].Path != "start.sh" || pack.RecommendedRAM == 0 {
		t.Errorf("%+v", pack)
	}
	if pack.ServerPack || pack.ClientOnly != 1 || len(pack.Mods) != 2 || pack.Mods[1].Group != content.UnknownSide ||
		!reflect.DeepEqual(pack.Mods[0], packModView{Name: "Freecam", File: "freecam.jar", Group: content.ClientSide, Why: content.WhyFile}) {
		t.Errorf("%+v", pack.Mods)
	}
	for body, field := range map[string]string{
		`{"token":"` + pack.Token + `"}`:                                                         "variables.eula_accepted",
		`{"token":"nada","variables":{"eula_accepted":true}}`:                                    "",
		`{"source":"modrinth","id":"p","keep_scripts":["x"],"variables":{"eula_accepted":true}}`: "keep_scripts",
		`{"source":"hangar","id":"p","variables":{"eula_accepted":true}}`:                        "source",
	} {
		r := adm.do("POST", "/api/minecraft/modpacks/install", body)
		var e struct{ Error apiError }
		r.into(t, &e)
		if r.status < 400 || r.status >= 500 || e.Error.Field != field {
			t.Errorf("%s = %d %s", body, r.status, r.body)
		}
	}
	if n := len(h.api.Manager.List()); n != 0 {
		t.Errorf("un pedido malo no crea nada: %d", n)
	}
	h.publishFabric()
	var out struct {
		Instance instance.View
		Task     task.Task
	}
	r = adm.want(202, "POST", "/api/minecraft/modpacks/install", `{"token":"`+pack.Token+`","keep_scripts":["start.sh"],"variables":{"eula_accepted":true,"ram_mb":1024}}`)
	r.into(t, &out)
	if out.Instance.Name != "Mi pack" || out.Instance.Variables["software"] != "fabric" || out.Instance.Variables["loader_version"] != "0.20.1" || out.Task.Kind != "modpack.install" {
		t.Errorf("%+v", out)
	}
	done := adm.finished(out.Instance.ID, out.Task.ID)
	if done.Status != task.Done || !strings.Contains(done.Message, "1 mods instalados") {
		t.Fatalf("%+v", done)
	}
	dir := out.Instance.Dir
	for _, name := range []string{"mods/uno.jar", "start.sh"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Error(err)
		}
	}
	if !strings.Contains(adm.want(200, "GET", "/api/audit?limit=100", "").body, "modpack.install") {
		t.Error("falta en la auditoría")
	}
	var list struct {
		LeftOut []content.LeftOut `json:"left_out"`
	}
	adm.want(200, "GET", "/api/instances/"+out.Instance.ID+"/content?updates=false", "").into(t, &list)
	if len(list.LeftOut) != 1 || list.LeftOut[0].File != "freecam.jar" || list.LeftOut[0].Why != content.WhyFile {
		t.Errorf("%+v", list)
	}
	if _, err := os.Stat(filepath.Join(dir, "mods/freecam.jar")); err == nil {
		t.Error("un mod de cliente no se instala")
	}
}

func TestModpackSearchAndPreview(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	pack := h.modpack(nil)
	url := "https://cdn.modrinth.com/data/p.mrpack"
	h.mc.Set(url, pack)
	v := fmt.Sprintf(`{"id":"pv","project_id":"p","version_number":"3","version_type":"release","loaders":["fabric"],"game_versions":["26.3"],"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"p.mrpack"}],"dependencies":[{"project_id":"a","dependency_type":"embedded"}]}`, sha512Of(pack), url)
	h.mc.Set(modrinthAPI+"search", []byte(`{"total_hits":1,"hits":[{"project_id":"p","title":"Pack","latest_version":"pv","categories":["fabric"],"versions":["26.3"]}]}`))
	h.mc.Set(modrinthAPI+"versions", []byte("["+v+"]"))
	h.mc.Set(modrinthAPI+"project/p/version", []byte("["+v+"]"))
	var found struct {
		Hits []struct {
			ID, Loader string
			MCVersion  string `json:"mc_version"`
			Mods       int
		}
	}
	adm.want(200, "GET", "/api/minecraft/modpacks/search?q=pack", "").into(t, &found)
	if len(found.Hits) != 1 || found.Hits[0].Loader != "fabric" || found.Hits[0].MCVersion != "26.3" || found.Hits[0].Mods != 1 {
		t.Errorf("%+v", found)
	}
	var view packView
	adm.want(200, "POST", "/api/minecraft/modpacks/preview", `{"source":"modrinth","id":"p"}`).into(t, &view)
	if view.Token == "" || view.Name != "Mi pack" {
		t.Errorf("%+v", view)
	}
}

// maybeRunFakeInstaller convierte el ejecutable de pruebas en un «java» que finge ser el instalador
// de Fabric.
func maybeRunFakeInstaller() {
	if !slices.Contains(os.Args, "-mcversion") {
		return
	}
	if err := os.WriteFile("fabric-server-launch.jar", nil, 0o600); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// publishFabric deja descargar Fabric para Minecraft 26.3.
func (h *harness) publishFabric() {
	h.t.Helper()
	const maven = "https://maven.fabricmc.net/net/fabricmc/fabric-installer/2.0.1/fabric-installer-2.0.1.jar"
	h.mc.Set(maven, []byte("instalador"))
	sum := sha256.Sum256([]byte("instalador"))
	h.mc.Set(maven+".sha256", []byte(hex.EncodeToString(sum[:])))
	const vanilla = "https://piston-data.mojang.com/v1/objects/x/server.jar"
	h.mc.Set(vanilla, []byte("servidor"))
	const record = "https://piston-meta.mojang.com/v1/packages/x/26.3.json"
	body := fmt.Sprintf(`{"id":"26.3","downloads":{"server":{"sha1":%q,"url":%q}},"javaVersion":{"majorVersion":25}}`, sha1Of("servidor"), vanilla)
	h.mc.Set(record, []byte(body))
	h.mc.Set("https://piston-meta.mojang.com/mc/game/version_manifest_v2.json", []byte(fmt.Sprintf(`{"versions":[{"id":"26.3","type":"release","url":%q,"sha1":%q}]}`, record, sha1Of(body))))
}

func (c *client) finished(id, taskID string) task.Task {
	c.h.t.Helper()
	// Instalar un servidor lanza procesos: con el detector de carreras y el equipo ocupado tarda.
	for deadline := time.Now().Add(4 * patience); ; time.Sleep(20 * time.Millisecond) {
		var got task.Task
		c.want(200, "GET", "/api/instances/"+id+"/tasks/"+taskID, "").into(c.h.t, &got)
		if got.Finished() {
			return got
		}
		if time.Now().After(deadline) {
			c.h.t.Fatalf("no terminó: %+v", got)
		}
	}
}

func TestCurseForgeKey(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	const path, key = "/api/settings/minecraft/curseforge", "$2a$10$una-clave-secreta-larga"
	status := func(want bool) {
		t.Helper()
		if r := adm.want(200, "GET", path, ""); strings.Contains(r.body, "true") != want || strings.Contains(r.body, "secreta") {
			t.Errorf("%s", r.body)
		}
	}
	status(false)
	adm.want(400, "PUT", path, `{}`)
	adm.want(400, "PUT", path, `{"key":"corta"}`)
	h.mc.Fail(403)
	if r := adm.want(400, "PUT", path, `{"key":"`+key+`"}`); strings.Contains(r.body, "secreta") {
		t.Errorf("%s", r.body)
	}
	status(false)
	h.mc.Fail(0)
	h.mc.Set("https://api.curseforge.com/v1/games/432", []byte(`{}`))
	if r := adm.want(200, "PUT", path, `{"key":" `+key+` "}`); !strings.Contains(r.body, `"verified":true`) {
		t.Errorf("%s", r.body)
	}
	status(true)
	saved, err := h.api.Store.Setting(ctx, "minecraft.curseforge_key")
	if err != nil || saved == "" || strings.Contains(saved, "secreta") {
		t.Errorf("%q, %v", saved, err)
	}
	if logs := h.log.String() + adm.want(200, "GET", "/api/audit?limit=100", "").body; strings.Contains(logs, "secreta") || !strings.Contains(logs, "settings.curseforge") {
		t.Error("la clave no se anota; el cambio, sí")
	}
	adm.want(200, "PUT", path, `{"key":""}`)
	status(false)
}

func TestContentUpdatePlanSeal(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	id := adm.minecraft()
	op := h.member(adm, "opera", store.RoleOperator)
	base := "/api/instances/" + id + "/content"

	op.want(201, "POST", base, `{"source":"modrinth","content_id":"main"}`)

	type updateResp struct {
		Installed []itemView   `json:"installed"`
		Updates   []updateView `json:"updates"`
		DryRun    bool         `json:"dry_run"`
		Confirm   string       `json:"confirm"`
	}

	var prev updateResp
	op.want(200, "POST", base+"/update-all", `{"dry_run":true}`).into(t, &prev)
	if !prev.DryRun || len(prev.Updates) != 1 || prev.Confirm == "" {
		t.Fatalf("vista previa sin sello: %+v", prev)
	}

	var prevOne updateResp
	op.want(200, "POST", base+"/update", `{"ids":["main"],"dry_run":true}`).into(t, &prevOne)
	if prevOne.Confirm == "" || prevOne.Confirm != prev.Confirm {
		t.Fatalf("sello distinto para el mismo plan: %q vs %q", prevOne.Confirm, prev.Confirm)
	}

	// Sello equivocado: 409 plan_changed y nada cambia.
	r := op.want(409, "POST", base+"/update", `{"ids":["main"],"confirm":"000000000000000000000000"}`)
	if r.code() != "plan_changed" || !strings.Contains(r.body, `"field":"confirm"`) {
		t.Fatalf("esperaba 409 plan_changed con field=confirm: %s", r.body)
	}

	// Cambia la versión publicada entre la vista previa y la aplicación.
	jar3 := pluginJar(t, "Main3")
	url3 := "https://cdn.modrinth.com/data/mainv3.jar"
	h.mc.Set(url3, jar3)
	v3 := fmt.Sprintf(`{"id":"mainv3","project_id":"main","version_number":"3.0","version_type":"release","date_published":"2026-03-01T00:00:00Z","loaders":["paper"],"game_versions":["26.3"],"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"Main-3.0.jar","primary":true,"size":%d}],"dependencies":[{"project_id":"lib","dependency_type":"required"}]}`, sha512Of(jar3), url3, len(jar3))
	h.mc.Set(modrinthAPI+"version_files/update", []byte(`{"`+sha512Of(pluginJar(t, "Main"))+`":`+v3+`}`))
	h.expireStoreCache()

	r = op.want(409, "POST", base+"/update-all", fmt.Sprintf(`{"confirm":%q}`, prev.Confirm))
	if r.code() != "plan_changed" || !strings.Contains(r.body, `"field":"confirm"`) {
		t.Fatalf("plan cambiado debía dar 409 plan_changed: %s", r.body)
	}

	// Nueva vista previa → nuevo sello → aplicar con ese sello sí entra.
	var prev2 updateResp
	op.want(200, "POST", base+"/update-all", `{"dry_run":true}`).into(t, &prev2)
	if prev2.Confirm == "" || prev2.Confirm == prev.Confirm {
		t.Fatalf("el sello debía cambiar: antes=%q después=%q", prev.Confirm, prev2.Confirm)
	}
	var applied updateResp
	op.want(200, "POST", base+"/update-all", fmt.Sprintf(`{"confirm":%q}`, prev2.Confirm)).into(t, &applied)
	if len(applied.Installed) != 1 || applied.Installed[0].Version != "3.0" {
		t.Fatalf("aplicación con sello válido falló: %+v", applied)
	}
}

func TestModpackPlanSeal(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	h.plantJava(25)
	h.publishFabric()
	adm := h.admin()

	// 1) Subida directa de modpack: preview devuelve confirm, install valida si se envía.
	var uploaded struct {
		packView
		Confirm string `json:"confirm"`
	}
	r := adm.send("/api/minecraft/modpacks/upload", "p.mrpack", h.modpack(nil))
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r.into(t, &uploaded)
	if uploaded.Confirm == "" {
		t.Fatalf("upload de modpack sin confirm: %s", r.body)
	}

	bad := adm.want(409, "POST", "/api/minecraft/modpacks/install",
		fmt.Sprintf(`{"token":%q,"confirm":"000000000000000000000000","variables":{"eula_accepted":true,"ram_mb":1024}}`, uploaded.Token))
	if bad.code() != "plan_changed" || !strings.Contains(bad.body, `"field":"confirm"`) {
		t.Fatalf("esperaba 409 plan_changed: %s", bad.body)
	}
	if n := len(h.api.Manager.List()); n != 0 {
		t.Fatalf("un sello inválido no debe crear instancia: %d", n)
	}

	// 2) Desde tienda: cambia el pack entre preview e install con source+id+confirm.
	pack1 := h.modpack(nil)
	url1 := "https://cdn.modrinth.com/data/p1.mrpack"
	h.mc.Set(url1, pack1)
	v1 := fmt.Sprintf(`{"id":"pv1","project_id":"p","version_number":"1.0","version_type":"release","date_published":"2026-01-01T00:00:00Z","loaders":["fabric"],"game_versions":["26.3"],"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"p1.mrpack"}]}`, sha512Of(pack1), url1)
	h.mc.Set(modrinthAPI+"project/p/version", []byte("["+v1+"]"))

	var preview1 struct {
		Token   string `json:"token"`
		Confirm string `json:"confirm"`
	}
	adm.want(200, "POST", "/api/minecraft/modpacks/preview", `{"source":"modrinth","id":"p"}`).into(t, &preview1)
	if preview1.Confirm == "" {
		t.Fatalf("preview de modpack sin confirm")
	}

	// Cambia la versión del modpack en la tienda.
	pack2 := h.modpack(map[string]string{
		"modrinth.index.json": `{"formatVersion":1,"game":"minecraft","versionId":"2.0","name":"Mi pack","files":[],"dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"}}`,
	})
	url2 := "https://cdn.modrinth.com/data/p2.mrpack"
	h.mc.Set(url2, pack2)
	v2 := fmt.Sprintf(`{"id":"pv2","project_id":"p","version_number":"2.0","version_type":"release","date_published":"2026-02-01T00:00:00Z","loaders":["fabric"],"game_versions":["26.3"],"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"p2.mrpack"}]}`, sha512Of(pack2), url2)
	h.mc.Set(modrinthAPI+"project/p/version", []byte("["+v2+"]"))
	h.expireStoreCache()

	changed := adm.want(409, "POST", "/api/minecraft/modpacks/install",
		fmt.Sprintf(`{"source":"modrinth","id":"p","confirm":%q,"variables":{"eula_accepted":true,"ram_mb":1024}}`, preview1.Confirm))
	if changed.code() != "plan_changed" || !strings.Contains(changed.body, `"field":"confirm"`) {
		t.Fatalf("modpack cambiado debía dar 409 plan_changed: %s", changed.body)
	}
	if n := len(h.api.Manager.List()); n != 0 {
		t.Fatalf("un modpack cambiado no debe crear instancia: %d", n)
	}

	// Con el sello válido del token subido, sí instala.
	var out struct {
		Instance instance.View
		Task     task.Task
	}
	adm.want(202, "POST", "/api/minecraft/modpacks/install",
		fmt.Sprintf(`{"token":%q,"confirm":%q,"variables":{"eula_accepted":true,"ram_mb":1024}}`, uploaded.Token, uploaded.Confirm)).into(t, &out)
	if done := adm.finished(out.Instance.ID, out.Task.ID); done.Status != task.Done {
		t.Fatalf("instalación con sello válido falló: %+v", done)
	}
}
