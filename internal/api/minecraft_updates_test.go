package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/auth"
	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/library"
	"github.com/skulls562/colmena/internal/mc/mctest"
	"github.com/skulls562/colmena/internal/mc/perf"
	"github.com/skulls562/colmena/internal/mc/recipes"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/staging"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

func setupWithoutUpkeep(t *testing.T, withMinecraft, withLibrary bool) *harness {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	iso, err := isolate.New(isolate.Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	var logs safeBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := &harness{t: t, log: &logs, mc: mctest.New(t)}
	installer := install.New(h.mc.Client(), "Colmena/prueba")
	m, err := instance.NewManager(ctx, instance.Options{
		Store: db, Catalog: catalog, Isolator: iso, Installer: installer, Log: log, DataDir: dir, Exe: exe,
	})
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := auth.New(db, bytes.Repeat([]byte{1}, 32), auth.Params{MemoryKB: 64, Time: 1, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	tasks := task.NewRunner(log, m.PublishTask)
	backups, err := backup.New(backup.Options{Store: db, Manager: m, Tasks: tasks, Log: log, Dir: filepath.Join(dir, "copias")})
	if err != nil {
		t.Fatal(err)
	}
	var mcMod *server.Module
	if withMinecraft {
		mcMod = server.New(server.Options{
			DataDir: dir, UserAgent: "Colmena/prueba", Installer: installer, Isolator: iso, HTTP: h.mc.Client(),
			JavaHomes: func() []string { return h.javas },
		})
	}
	var shop *library.Library
	if withLibrary {
		shop, err = library.New(ctx, library.Options{DataDir: dir, UserAgent: "Colmena/prueba", Fetcher: installer, Settings: db, Sealer: accounts, HTTP: h.mc.Client()})
		if err != nil {
			t.Fatal(err)
		}
	}
	c, cancel := context.WithCancel(ctx)
	s, err := New(Options{
		Manager: m, Minecraft: mcMod, Library: shop, Auth: accounts, Tasks: tasks, Backups: backups,
		Store: db, Catalog: catalog, Log: log, Version: "prueba", Context: c,
		UI: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.api, h.server, h.stop = s, httptest.NewServer(s), cancel
	t.Cleanup(func() {
		cancel()
		down, done := context.WithTimeout(ctx, patience)
		defer done()
		tasks.Shutdown()
		m.Shutdown(down)
		h.server.Close()
	})
	return h
}

func TestUpkeepRoutesReturn501WithoutUpkeep(t *testing.T) {
	cases := []struct {
		name      string
		minecraft bool
		library   bool
	}{
		{"sin_library", true, false},
		{"sin_minecraft", false, true},
		{"sin_ambos", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := setupWithoutUpkeep(t, tc.minecraft, tc.library)
			adm := h.admin()
			id := "cualquiera"
			if tc.minecraft {
				id = adm.minecraft()
			}
			base := "/api/instances/" + id + "/minecraft"
			endpoints := [][3]string{
				{"GET", base + "/updates", ""},
				{"POST", base + "/updates", `{"kind":"content","dry_run":true}`},
				{"GET", base + "/updates/u1", ""},
				{"POST", base + "/updates/u1/revert", ""},
				{"GET", base + "/staging", ""},
				{"POST", base + "/staging", `{"name":"prueba"}`},
				{"POST", base + "/staging/c1/promote", `{"dry_run":true}`},
				{"DELETE", base + "/staging/c1", ""},
				{"GET", "/api/minecraft/recipes", ""},
				{"POST", base + "/recipes/administrar/preview", `{}`},
				{"POST", base + "/recipes/administrar/apply", `{"confirm":"x"}`},
				{"GET", base + "/performance", ""},
				{"POST", base + "/performance/install", `{"dry_run":true}`},
				{"POST", base + "/performance/profile", `{"seconds":10}`},
			}
			for _, ep := range endpoints {
				r := adm.do(ep[0], ep[1], ep[2])
				if r.status != http.StatusNotImplemented || r.code() != "not_implemented" {
					t.Errorf("%s %s = %d %s; quería 501 not_implemented", ep[0], ep[1], r.status, r.body)
				}
			}
			if h.api.Recover(ctx) != nil {
				t.Error("Recover sin upkeep debe devolver nil")
			}
		})
	}
}

func setupUpkeep(t *testing.T) *harness {
	t.Helper()
	h := setup(t, "")
	h.api.upkeep.updates.Settle = 20 * time.Millisecond
	h.api.upkeep.perf.Second = time.Millisecond
	return h
}

func publishPaperBuild(h *harness, mc string, build int) {
	h.t.Helper()
	jar := fmt.Appendf(nil, "paper %s %d", mc, build)
	sum := sha256.Sum256(jar)
	url := fmt.Sprintf("https://fill-data.papermc.io/v1/objects/%s-%d/paper.jar", mc, build)
	h.mc.Set(url, jar)
	h.mc.Set("https://fill.papermc.io/v3/projects/paper/versions/"+mc+"/builds", fmt.Appendf(nil,
		`[{"id":%d,"channel":"STABLE","downloads":{"server:default":{"url":%q,"checksums":{"sha256":%q}}}}]`,
		build, url, hex.EncodeToString(sum[:])))
}

func upkeepJar(t *testing.T, loader, name, version string) []byte {
	t.Helper()
	if loader == "fabric" {
		return zipped(t, map[string]string{
			"fabric.mod.json": fmt.Sprintf(`{"schemaVersion":1,"id":%q,"version":%q,"name":%q}`, strings.ToLower(name), version, name),
		})
	}
	return zipped(t, map[string]string{
		"plugin.yml": fmt.Sprintf("name: %s\nversion: '%s'\n", name, version),
	})
}

// publishUpkeepModrinth publica en el Modrinth de prueba plugins para actualizaciones y recetas
// (Paper 26.3) y spark para rendimiento (Fabric 26.3).
func (h *harness) publishUpkeepModrinth() {
	h.t.Helper()
	type ver struct {
		json string
		hash string
	}
	makeVer := func(id, project, number, name, loader, date string) ver {
		body := upkeepJar(h.t, loader, name, number)
		sum := sha512Of(body)
		url := "https://cdn.modrinth.com/data/" + id + ".jar"
		h.mc.Set(url, body)
		j := fmt.Sprintf(
			`{"id":%q,"project_id":%q,"version_number":%q,"version_type":"release","date_published":%q,"loaders":[%q],"game_versions":["26.3"],`+
				`"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"%s-%s.jar","primary":true,"size":%d}],"dependencies":[]}`,
			id, project, number, date, loader, sum, url, name, number, len(body),
		)
		h.mc.Set(modrinthAPI+"version/"+id, []byte(j))
		return ver{json: j, hash: sum}
	}

	main1 := makeVer("mainv1", "main", "1.0", "Main", "paper", "2026-01-01T00:00:00Z")
	main2 := makeVer("mainv2", "main", "2.0", "Main", "paper", "2026-02-01T00:00:00Z")
	lp1 := makeVer("lpv1", "Vebnzrzj", "1.0", "LuckPerms", "paper", "2026-01-02T00:00:00Z")
	cp1 := makeVer("cpv1", "Lu3KuzdV", "1.0", "CoreProtect", "paper", "2026-01-03T00:00:00Z")
	spark1 := makeVer("sparkv1", "l6YH9Als", "1.10", "spark", "fabric", "2026-01-04T00:00:00Z")

	h.mc.Set(modrinthAPI+"projects", []byte(`[
		{"id":"main","slug":"main","title":"Main","server_side":"required","client_side":"unsupported"},
		{"id":"Vebnzrzj","slug":"luckperms","title":"LuckPerms","server_side":"required","client_side":"unsupported"},
		{"id":"Lu3KuzdV","slug":"coreprotect","title":"CoreProtect","server_side":"required","client_side":"unsupported"},
		{"id":"l6YH9Als","slug":"spark","title":"spark","server_side":"optional","client_side":"optional"}
	]`))
	h.mc.Set(modrinthAPI+"project/main/version", []byte(`[`+main2.json+`,`+main1.json+`]`))
	h.mc.Set(modrinthAPI+"project/Vebnzrzj/version", []byte(`[`+lp1.json+`]`))
	h.mc.Set(modrinthAPI+"project/Lu3KuzdV/version", []byte(`[`+cp1.json+`]`))
	h.mc.Set(modrinthAPI+"project/l6YH9Als/version", []byte(`[`+spark1.json+`]`))
	h.mc.Set(modrinthAPI+"versions", []byte(`[`+main2.json+`,`+main1.json+`,`+lp1.json+`,`+cp1.json+`,`+spark1.json+`]`))
	h.mc.Set(modrinthAPI+"version_files/update", []byte(`{"`+main1.hash+`":`+main2.json+`}`))
	h.mc.Set(modrinthAPI+"version_files", []byte(`{}`))
}

func (c *client) fabric() string {
	c.h.t.Helper()
	c.h.plantJava(25)
	c.h.publishFabric()
	port := freePort(c.h.t)
	var v instance.View
	body := fmt.Sprintf(
		`{"name":"Mods","template":"minecraft-java","ports":{"game":%d},"variables":{"software":"fabric","mc_version":"26.3","eula_accepted":true,"motd":"Hola"}}`,
		port,
	)
	c.want(201, "POST", "/api/instances", body).into(c.h.t, &v)
	v = c.until(v.ID, func(v instance.View) bool {
		return v.Install.Status == instance.InstallReady || v.Install.Status == instance.InstallFailed
	})
	if v.Install.Error != "" {
		c.h.t.Fatal(v.Install.Error)
	}
	return v.ID
}

func listJars(t *testing.T, dir, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, folder))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jar") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

func TestUpkeepRoleMatrix(t *testing.T) {
	h := setupUpkeep(t)
	h.publishUpkeepModrinth()
	h.publishFabric()
	adm := h.admin()
	viewer := h.member(adm, "usuario", store.RoleViewer)
	oper := h.editor(adm, "ana")
	plain := h.member(adm, "sinpermiso", store.RoleOperator)
	anon := &client{h: h}

	paperID := adm.minecraft()
	base := "/api/instances/" + paperID + "/minecraft"

	// Instalar Main 1.0 y ejecutar una actualización para tener un update real revertible.
	oper.want(201, "POST", "/api/instances/"+paperID+"/content", `{"source":"modrinth","content_id":"main","version_id":"mainv1"}`)
	var started struct {
		Update updates.Update `json:"update"`
		Task   task.Task      `json:"task"`
	}
	oper.want(202, "POST", base+"/updates", `{"kind":"content"}`).into(t, &started)
	if tk := adm.finished(paperID, started.Task.ID); tk.Status != task.Done {
		t.Fatalf("actualización inicial falló: %+v", tk)
	}
	updID := started.Update.ID

	check := func(name, method, path, body string, wantAnon, wantViewer, wantOper, wantAdmin int) reply {
		t.Helper()
		var last reply
		for _, tc := range []struct {
			who  string
			c    *client
			want int
		}{
			{"anon", anon, wantAnon},
			{"viewer", viewer, wantViewer},
			{"operator", oper, wantOper},
			{"admin", adm, wantAdmin},
		} {
			if tc.want == 0 {
				continue
			}
			r := tc.c.do(method, path, body)
			if r.status != tc.want {
				t.Errorf("%s (%s): %s %s = %d %s; quería %d", name, tc.who, method, path, r.status, r.body, tc.want)
			}
			if tc.want == http.StatusUnauthorized && r.code() != "unauthorized" {
				t.Errorf("%s (%s): code=%q; quería unauthorized", name, tc.who, r.code())
			}
			if tc.want == http.StatusForbidden && r.code() != "forbidden" {
				t.Errorf("%s (%s): code=%q; quería forbidden", name, tc.who, r.code())
			}
			last = r
		}
		return last
	}

	plain.want(403, "POST", "/api/instances/"+paperID+"/content", `{"source":"modrinth","content_id":"main"}`)
	plain.want(403, "POST", base+"/updates", `{"kind":"content","dry_run":true}`)

	// ---- updates ----
	check("updates.list", "GET", base+"/updates", "", 401, 200, 200, 200)
	check("updates.get", "GET", base+"/updates/"+updID, "", 401, 200, 200, 200)
	check("updates.start.content", "POST", base+"/updates", `{"kind":"content","dry_run":true}`, 401, 403, 200, 200)
	check("updates.start.server", "POST", base+"/updates", `{"kind":"server","mc_version":"26.3","dry_run":true}`, 401, 403, 403, 200)

	var revertTask task.Task
	check("updates.revert", "POST", base+"/updates/"+updID+"/revert", "", 401, 403, 403, 202).into(t, &revertTask)
	if tk := adm.finished(paperID, revertTask.ID); tk.Status != task.Done {
		t.Fatalf("reversión en matriz falló: %+v", tk)
	}

	// ---- staging ----
	check("staging.list", "GET", base+"/staging", "", 401, 200, 200, 200)
	var staged struct {
		Copy staging.Copy `json:"copy"`
		Task task.Task    `json:"task"`
	}
	rStage := check("staging.create", "POST", base+"/staging", `{"name":"Copia prueba"}`, 401, 403, 403, 202)
	rStage.into(t, &staged)
	if loc := rStage.header.Get("Location"); loc != "/api/instances/"+staged.Copy.ID {
		t.Errorf("Location=%q; quería /api/instances/%s", loc, staged.Copy.ID)
	}
	if tk := adm.finished(paperID, staged.Task.ID); tk.Status != task.Done {
		t.Fatalf("creación de staging falló: %+v", tk)
	}
	check("staging.promote", "POST", base+"/staging/"+staged.Copy.ID+"/promote", `{"dry_run":true}`, 401, 403, 403, 200)
	check("staging.discard", "DELETE", base+"/staging/"+staged.Copy.ID, "", 401, 403, 403, 204)

	// ---- recipes ----
	check("recipes.list", "GET", "/api/minecraft/recipes?software=paper", "", 401, 200, 200, 200)
	var prevLP recipes.Preview
	check("recipes.preview", "POST", base+"/recipes/administrar/preview", `{"items":["Vebnzrzj"]}`, 401, 403, 200, 200).into(t, &prevLP)
	// apply: primero anon y viewer (rechazados), luego operator con LuckPerms, luego admin con CoreProtect.
	check("recipes.apply.denied", "POST", base+"/recipes/administrar/apply", fmt.Sprintf(`{"items":["Vebnzrzj"],"confirm":%q}`, prevLP.Confirm), 401, 403, 0, 0)
	var recOp struct {
		Task task.Task `json:"task"`
	}
	oper.want(202, "POST", base+"/recipes/administrar/apply", fmt.Sprintf(`{"items":["Vebnzrzj"],"confirm":%q}`, prevLP.Confirm)).into(t, &recOp)
	if tk := adm.finished(paperID, recOp.Task.ID); tk.Status != task.Done {
		t.Fatalf("receta por operator falló: %+v", tk)
	}
	var prevCP recipes.Preview
	adm.want(200, "POST", base+"/recipes/administrar/preview", `{"items":["Lu3KuzdV"]}`).into(t, &prevCP)
	var recAdm struct {
		Task task.Task `json:"task"`
	}
	adm.want(202, "POST", base+"/recipes/administrar/apply", fmt.Sprintf(`{"items":["Lu3KuzdV"],"confirm":%q}`, prevCP.Confirm)).into(t, &recAdm)
	if tk := adm.finished(paperID, recAdm.Task.ID); tk.Status != task.Done {
		t.Fatalf("receta por admin falló: %+v", tk)
	}

	// ---- updates kind=modpack y performance (en Fabric donde spark está missing y profile no usa spark) ----
	fabID := adm.fabric()
	fabBase := "/api/instances/" + fabID + "/minecraft"

	var pack packView
	if r := adm.send("/api/minecraft/modpacks/upload", "p.mrpack", h.modpack(nil)); r.status != 201 {
		t.Fatalf("upload modpack: %d %s", r.status, r.body)
	} else {
		r.into(t, &pack)
	}
	check("updates.start.modpack", "POST", fabBase+"/updates", fmt.Sprintf(`{"kind":"modpack","token":%q,"dry_run":true}`, pack.Token), 401, 403, 403, 200)

	var st perf.Status
	check("performance.get", "GET", fabBase+"/performance", "", 401, 200, 200, 200).into(t, &st)
	if st.Spark != perf.SparkMissing {
		t.Errorf("en Fabric spark=%q; quería %q", st.Spark, perf.SparkMissing)
	}
	check("performance.install", "POST", fabBase+"/performance/install", `{"dry_run":true}`, 401, 403, 200, 200)

	adm.running(fabID)
	check("performance.profile.denied", "POST", fabBase+"/performance/profile", `{"seconds":10}`, 401, 403, 0, 0)
	var profOp task.Task
	oper.want(202, "POST", fabBase+"/performance/profile", `{"seconds":10}`).into(t, &profOp)
	if tk := adm.finished(fabID, profOp.ID); tk.Status != task.Done {
		t.Fatalf("profile por operator falló: %+v", tk)
	}
	var profAdm task.Task
	adm.want(202, "POST", fabBase+"/performance/profile", `{"seconds":10}`).into(t, &profAdm)
	if tk := adm.finished(fabID, profAdm.ID); tk.Status != task.Done {
		t.Fatalf("profile por admin falló: %+v", tk)
	}
	adm.want(202, "POST", "/api/instances/"+fabID+"/stop", "")
	adm.state(fabID, instance.StateStopped)
}

func TestUpkeepDryRunHasNoSideEffects(t *testing.T) {
	h := setupUpkeep(t)
	h.publishUpkeepModrinth()
	publishPaperBuild(h, "26.4", 7)
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft"

	adm.want(201, "POST", "/api/instances/"+id+"/content", `{"source":"modrinth","content_id":"main","version_id":"mainv1"}`)

	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	jarsBefore := listJars(t, inst.Dir(), "plugins")
	instBefore, err := server.Installation(inst.Dir())
	if err != nil {
		t.Fatal(err)
	}
	var tasksBefore []task.Task
	adm.want(200, "GET", "/api/instances/"+id+"/tasks", "").into(t, &tasksBefore)

	// 1) dry_run de actualización de contenido.
	var pContent updates.Preview
	adm.want(200, "POST", base+"/updates", `{"kind":"content","dry_run":true}`).into(t, &pContent)
	if pContent.Kind != updates.Content || len(pContent.Changes) != 1 || pContent.Changes[0].Name != "Main" || pContent.Changes[0].To != "2.0" {
		t.Errorf("preview content inesperada: %+v", pContent)
	}

	// 2) dry_run de actualización de servidor.
	var pServer updates.Preview
	adm.want(200, "POST", base+"/updates", `{"kind":"server","mc_version":"26.4","dry_run":true}`).into(t, &pServer)
	if pServer.Kind != updates.Server || len(pServer.Changes) == 0 || !strings.Contains(pServer.Changes[0].To, "26.4") {
		t.Errorf("preview server inesperada: %+v", pServer)
	}

	// 3) vista previa (dry_run) de receta.
	var pRecipe recipes.Preview
	adm.want(200, "POST", base+"/recipes/administrar/preview", `{"items":["Vebnzrzj"]}`).into(t, &pRecipe)
	if pRecipe.Confirm == "" || !slices.ContainsFunc(pRecipe.Lines, func(l recipes.Line) bool {
		return l.ID == "Vebnzrzj" && l.Status == recipes.StatusInstall
	}) {
		t.Errorf("preview recipe inesperada: %+v", pRecipe)
	}

	// Verificar cero efectos secundarios.
	if got := listJars(t, inst.Dir(), "plugins"); !slices.Equal(got, jarsBefore) {
		t.Errorf("plugins cambió tras dry_run: antes=%v después=%v", jarsBefore, got)
	}
	if now, err := server.Installation(inst.Dir()); err != nil || now.Software != instBefore.Software || now.MCVersion != instBefore.MCVersion || now.Build != instBefore.Build {
		t.Errorf("instalación cambió tras dry_run: antes=%+v después=%+v err=%v", instBefore, now, err)
	}
	var updList struct {
		Updates []updates.Update `json:"updates"`
	}
	adm.want(200, "GET", base+"/updates", "").into(t, &updList)
	if len(updList.Updates) != 0 {
		t.Errorf("dry_run creó actualizaciones: %+v", updList.Updates)
	}
	var tasksAfter []task.Task
	adm.want(200, "GET", "/api/instances/"+id+"/tasks", "").into(t, &tasksAfter)
	if len(tasksAfter) != len(tasksBefore) {
		t.Errorf("dry_run creó tareas: antes=%d después=%d (%+v)", len(tasksBefore), len(tasksAfter), tasksAfter)
	}
	var backups []any
	adm.want(200, "GET", "/api/instances/"+id+"/backups", "").into(t, &backups)
	if len(backups) != 0 {
		t.Errorf("dry_run creó copias de seguridad: %+v", backups)
	}
	if audit := adm.want(200, "GET", "/api/audit?limit=100", "").body; strings.Contains(audit, "minecraft.update.start") {
		t.Errorf("dry_run no debe auditar minecraft.update.start: %s", audit)
	}
}

func TestUpkeepConflicts409(t *testing.T) {
	h := setupUpkeep(t)
	h.publishUpkeepModrinth()
	publishPaperBuild(h, "26.4", 7)
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft"

	// Instalar Main 1.0 (solo tiene versión para 26.3, no para 26.4).
	adm.want(201, "POST", "/api/instances/"+id+"/content", `{"source":"modrinth","content_id":"main","version_id":"mainv1"}`)

	// 1) risks_not_accepted: actualizar Paper a 26.4 sin aceptar content_without_version.
	rRisk := adm.want(409, "POST", base+"/updates", `{"kind":"server","mc_version":"26.4"}`)
	var riskBody struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Field   string         `json:"field"`
			Risks   []updates.Risk `json:"risks"`
		} `json:"error"`
	}
	rRisk.into(t, &riskBody)
	if riskBody.Error.Code != "risks_not_accepted" || riskBody.Error.Field != "accept" ||
		!slices.ContainsFunc(riskBody.Error.Risks, func(r updates.Risk) bool {
			return r.ID == "content_without_version" && r.Level == updates.Confirm
		}) {
		t.Errorf("risks_not_accepted inesperado: %s", rRisk.body)
	}

	// 2) plan_changed: previsualizar una selección de receta y aplicar otra con el confirm anterior.
	var prev recipes.Preview
	adm.want(200, "POST", base+"/recipes/administrar/preview", `{"items":["Vebnzrzj"]}`).into(t, &prev)
	rChanged := adm.want(409, "POST", base+"/recipes/administrar/apply",
		fmt.Sprintf(`{"items":["Vebnzrzj","Lu3KuzdV"],"confirm":%q}`, prev.Confirm))
	var apiErr struct {
		Error apiError `json:"error"`
	}
	rChanged.into(t, &apiErr)
	if apiErr.Error.Code != "plan_changed" || apiErr.Error.Field != "confirm" {
		t.Errorf("plan_changed inesperado: %s", rChanged.body)
	}

	// Ninguno de los dos conflictos anteriores creó actualizaciones.
	var updList struct {
		Updates []updates.Update `json:"updates"`
	}
	adm.want(200, "GET", base+"/updates", "").into(t, &updList)
	if len(updList.Updates) != 0 {
		t.Errorf("los 409 no deben crear actualizaciones: %+v", updList.Updates)
	}

	// 3) upload_notice: en Paper 26.3 (spark bundled), pedir share sin accept_upload.
	adm.running(id)
	rNotice := adm.want(409, "POST", base+"/performance/profile", `{"seconds":10,"share":true}`)
	apiErr = struct {
		Error apiError `json:"error"`
	}{}
	rNotice.into(t, &apiErr)
	if apiErr.Error.Code != "upload_notice" || apiErr.Error.Field != "accept_upload" || !strings.Contains(apiErr.Error.Message, "spark.lucko.me") {
		t.Errorf("upload_notice inesperado: %s", rNotice.body)
	}
	adm.want(202, "POST", "/api/instances/"+id+"/stop", "")
	adm.state(id, instance.StateStopped)
}

func TestUpkeepDoubleAndConcurrentRevert(t *testing.T) {
	h := setupUpkeep(t)
	h.publishUpkeepModrinth()
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft"

	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	adm.want(201, "POST", "/api/instances/"+id+"/content", `{"source":"modrinth","content_id":"main","version_id":"mainv1"}`)

	runContentUpdate := func() string {
		t.Helper()
		var out struct {
			Update updates.Update `json:"update"`
			Task   task.Task      `json:"task"`
		}
		adm.want(202, "POST", base+"/updates", `{"kind":"content"}`).into(t, &out)
		if tk := adm.finished(id, out.Task.ID); tk.Status != task.Done {
			t.Fatalf("actualización falló: %+v", tk)
		}
		if jars := listJars(t, inst.Dir(), "plugins"); !slices.Equal(jars, []string{"Main-2.0.jar"}) {
			t.Fatalf("esperaba Main-2.0.jar tras actualizar, hay: %v", jars)
		}
		return out.Update.ID
	}

	t.Run("secuencial", func(t *testing.T) {
		updID := runContentUpdate()
		var revTask task.Task
		adm.want(202, "POST", base+"/updates/"+updID+"/revert", "").into(t, &revTask)
		if tk := adm.finished(id, revTask.ID); tk.Status != task.Done {
			t.Fatalf("primera reversión falló: %+v", tk)
		}
		var u updates.Update
		adm.want(200, "GET", base+"/updates/"+updID, "").into(t, &u)
		if u.Status != updates.Reverted || u.Revertible || u.RevertedBy != "admin" {
			t.Fatalf("estado tras revertir inesperado: %+v", u)
		}
		if jars := listJars(t, inst.Dir(), "plugins"); !slices.Equal(jars, []string{"Main-1.0.jar"}) {
			t.Fatalf("esperaba Main-1.0.jar tras revertir, hay: %v", jars)
		}

		// Segunda reversión seguida debe dar 409 conflict.
		r := adm.want(409, "POST", base+"/updates/"+updID+"/revert", "")
		if r.code() != "conflict" {
			t.Errorf("segunda reversión: code=%q body=%s", r.code(), r.body)
		}
	})

	t.Run("simultanea", func(t *testing.T) {
		updID := runContentUpdate()
		url := h.server.URL + base + "/updates/" + updID + "/revert"
		cookie := cookieName + "=" + adm.cookie

		type outcome struct {
			status int
			body   string
			err    error
		}
		const n = 2
		start := make(chan struct{})
		results := make(chan outcome, n)
		var wg sync.WaitGroup
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req, err := http.NewRequest("POST", url, nil)
				if err != nil {
					results <- outcome{err: err}
					return
				}
				req.Header.Set("Origin", h.server.URL)
				req.Header.Set("Cookie", cookie)
				<-start
				resp, err := http.DefaultTransport.RoundTrip(req)
				if err != nil {
					results <- outcome{err: err}
					return
				}
				data, rerr := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				results <- outcome{status: resp.StatusCode, body: string(data), err: rerr}
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		var won []task.Task
		conflicts := 0
		for res := range results {
			if res.err != nil {
				t.Fatalf("error de red en reversión simultánea: %v", res.err)
			}
			switch res.status {
			case http.StatusAccepted:
				var tk task.Task
				if err := json.Unmarshal([]byte(res.body), &tk); err != nil {
					t.Fatalf("JSON de 202 inválido (%v): %s", err, res.body)
				}
				won = append(won, tk)
			case http.StatusConflict:
				var e struct{ Error apiError }
				_ = json.Unmarshal([]byte(res.body), &e)
				if e.Error.Code != "conflict" {
					t.Errorf("409 con código inesperado: %s", res.body)
				}
				conflicts++
			default:
				t.Errorf("estado inesperado en reversión simultánea: %d %s", res.status, res.body)
			}
		}
		if len(won) != 1 || conflicts != n-1 {
			t.Fatalf("solo una petición simultánea debía aceptarse: aceptadas=%d conflictos=%d", len(won), conflicts)
		}
		if tk := adm.finished(id, won[0].ID); tk.Status != task.Done {
			t.Fatalf("la reversión ganadora falló: %+v", tk)
		}

		// Solo una tarea de reversión fue creada para esta actualización.
		var tasks []task.Task
		adm.want(200, "GET", "/api/instances/"+id+"/tasks", "").into(t, &tasks)
		revertTasks := 0
		for _, tk := range tasks {
			if tk.Kind == updates.RevertTask && tk.Ref == updID {
				revertTasks++
			}
		}
		if revertTasks != 1 {
			t.Errorf("esperaba 1 tarea %s para %s, encontré %d", updates.RevertTask, updID, revertTasks)
		}

		var u updates.Update
		adm.want(200, "GET", base+"/updates/"+updID, "").into(t, &u)
		if u.Status != updates.Reverted || u.Revertible {
			t.Errorf("estado final inesperado: %+v", u)
		}
		if jars := listJars(t, inst.Dir(), "plugins"); !slices.Equal(jars, []string{"Main-1.0.jar"}) {
			t.Errorf("esperaba Main-1.0.jar tras reversión simultánea, hay: %v", jars)
		}
		// La instancia no quedó reservada ni bloqueada.
		release, err := inst.Seize("libre")
		if err != nil {
			t.Fatalf("la instancia quedó bloqueada tras la reversión simultánea: %v", err)
		}
		release()
	})
}

func TestUpkeepUpdatePlanSeal(t *testing.T) {
	h := setupUpkeep(t)
	h.publishUpkeepModrinth()
	h.publishFabric()
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id + "/minecraft"

	adm.want(201, "POST", "/api/instances/"+id+"/content", `{"source":"modrinth","content_id":"main","version_id":"mainv1"}`)

	var prev struct {
		updates.Preview
		Confirm string `json:"confirm"`
	}
	adm.want(200, "POST", base+"/updates", `{"kind":"content","dry_run":true}`).into(t, &prev)
	if prev.Confirm == "" {
		t.Fatalf("preview de updates sin confirm: %+v", prev)
	}

	bad := adm.want(409, "POST", base+"/updates", `{"kind":"content","confirm":"000000000000000000000000"}`)
	if bad.code() != "plan_changed" || !strings.Contains(bad.body, `"field":"confirm"`) {
		t.Fatalf("esperaba 409 plan_changed: %s", bad.body)
	}

	var started struct {
		Update updates.Update `json:"update"`
		Task   task.Task      `json:"task"`
	}
	adm.want(202, "POST", base+"/updates", fmt.Sprintf(`{"kind":"content","confirm":%q}`, prev.Confirm)).into(t, &started)
	if tk := adm.finished(id, started.Task.ID); tk.Status != task.Done {
		t.Fatalf("actualización con sello válido falló: %+v", tk)
	}

	// También para kind=modpack.
	fabID := adm.fabric()
	fabBase := "/api/instances/" + fabID + "/minecraft"
	var pack packView
	if r := adm.send("/api/minecraft/modpacks/upload", "p.mrpack", h.modpack(nil)); r.status != 201 {
		t.Fatalf("upload modpack: %d %s", r.status, r.body)
	} else {
		r.into(t, &pack)
	}
	var mpPrev struct {
		updates.Preview
		Confirm string `json:"confirm"`
	}
	adm.want(200, "POST", fabBase+"/updates", fmt.Sprintf(`{"kind":"modpack","token":%q,"dry_run":true}`, pack.Token)).into(t, &mpPrev)
	if mpPrev.Confirm == "" {
		t.Fatalf("preview de modpack update sin confirm: %+v", mpPrev)
	}
	badMP := adm.want(409, "POST", fabBase+"/updates", fmt.Sprintf(`{"kind":"modpack","token":%q,"confirm":"000000000000000000000000"}`, pack.Token))
	if badMP.code() != "plan_changed" || !strings.Contains(badMP.body, `"field":"confirm"`) {
		t.Fatalf("esperaba 409 plan_changed para modpack update: %s", badMP.body)
	}
}
