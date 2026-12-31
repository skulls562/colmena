package api

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/store"

	"github.com/skulls562/colmena/internal/instance"
)

type setReply struct {
	setView
	Error apiError
}

func TestSetsArePrivate(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	ana, luis := h.member(adm, "ana", "viewer"), h.member(adm, "luis", "viewer")
	var x setReply
	ana.want(201, "POST", "/api/minecraft/sets", `{"name":"Lo de siempre","software":"paper","mc_version":"26.3","items":[{"source":"modrinth","id":"main"}]}`).into(t, &x)
	if x.Rev != 1 || x.Kind != "plugin" || x.Count != 1 || x.Items[0].Name != "Main" || !x.Items[0].Enabled {
		t.Fatalf("%+v", x)
	}
	path := "/api/minecraft/sets/" + x.ID
	ana.want(200, "POST", path+"/items", `{"source":"modrinth","id":"lib","version_id":"libv1","enabled":false}`).into(t, &x)
	if x.Rev != 2 || x.Count != 2 || x.Items[1].Version != "1.0" || x.Items[1].Enabled {
		t.Errorf("%+v", x)
	}
	ana.want(200, "PATCH", path, `{"rev":2,"name":"Otro","items":[{"source":"modrinth","id":"lib"},{"source":"modrinth","id":"main"}]}`).into(t, &x)
	if x.Name != "Otro" || x.Items[0].ID != "lib" || x.Items[0].VersionID != "" {
		t.Errorf("%+v", x)
	}
	ana.want(409, "PATCH", path, `{"rev":2,"name":"Tarde"}`)
	for body, status := range map[string]int{
		`{"name":"","software":"paper","mc_version":"26.3"}`:                                                      400,
		`{"name":"x","software":"vanilla","mc_version":"26.3"}`:                                                   400,
		`{"name":"x","software":"paper","mc_version":"26.3","items":[{"source":"nadie","id":"main"}]}`:            400,
		`{"name":"x","software":"paper","mc_version":"26.3","items":[{"source":"curseforge","id":"1"}]}`:          409,
		`{"name":"x","software":"paper","mc_version":"26.3","items":[{"source":"modrinth","id":"x","name":"y"}]}`: 400,
	} {
		if r := ana.do("POST", "/api/minecraft/sets", body); r.status != status {
			t.Errorf("%s: %d %s", body, r.status, r.body)
		}
	}
	var list struct {
		Sets []setView
		Max  int `json:"max_sets"`
	}
	ana.want(200, "GET", "/api/minecraft/sets", "").into(t, &list)
	if len(list.Sets) != 1 || list.Sets[0].Count != 2 || list.Max == 0 {
		t.Errorf("%+v", list)
	}
	// Ni otra cuenta ni la dueña del equipo.
	for _, c := range []*client{luis, adm} {
		c.want(200, "GET", "/api/minecraft/sets", "").into(t, &list)
		if len(list.Sets) != 0 {
			t.Errorf("%+v", list)
		}
		c.want(404, "GET", path, "")
		c.want(404, "PATCH", path, `{"rev":3,"name":"mío"}`)
		c.want(404, "POST", path+"/items", `{"source":"modrinth","id":"main"}`)
		c.want(404, "DELETE", path, "")
	}
	if strings.Contains(adm.audit().body, "Lo de siempre") {
		t.Error("los conjuntos de una cuenta no salen en la auditoría")
	}
	ana.want(204, "DELETE", path, "")
	ana.want(404, "GET", path, "")
}

func TestSaveAndApplySet(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	from, to := adm.minecraft(), adm.minecraft()
	op, look := h.editor(adm, "opera"), h.member(adm, "mira", "viewer")
	base, dest := "/api/instances/"+from+"/content", "/api/instances/"+to+"/content"
	op.want(201, "POST", base, `{"source":"modrinth","content_id":"main"}`)
	if r := op.send(base+"/upload", "Mio.jar", pluginJar(t, "Mio")); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	var saved struct {
		Set  setView
		Left []presentView `json:"left_out"`
	}
	before := look.want(200, "GET", base+"?updates=false", "").body
	look.want(201, "POST", base+"/save-set", `{"name":"De la vista"}`) // ver el contenido basta para guardarlo
	if after := look.want(200, "GET", base+"?updates=false", "").body; after != before {
		t.Errorf("guardar un conjunto cambió el servidor:\n%s\n%s", before, after)
	}
	h.shareWith("sinarchivos", store.Grant{Caps: store.CapView, Level: store.LevelViewer}).want(403, "POST", base+"/save-set", `{"name":"x"}`)
	op.want(201, "POST", base+"/save-set", `{"name":"El bueno"}`).into(t, &saved)
	if saved.Set.Count != 1 || saved.Set.Items[0].ID != "main" || saved.Set.Items[0].VersionID != "mainv1" || len(saved.Left) != 1 || saved.Left[0].Name != "Mio" {
		t.Fatalf("%+v", saved)
	}

	body := func(more string) string { return `{"set":"` + saved.Set.ID + `",` + more + `}` }
	look.want(403, "POST", dest+"/apply-set", body(`"mode":"add","dry_run":true`))
	adm.want(404, "POST", dest+"/apply-set", body(`"mode":"add","dry_run":true`)) // el conjunto es de otra cuenta
	for more, status := range map[string]int{
		`"mode":"otro","dry_run":true`:                     400,
		`"mode":"add","remove_manual":true,"dry_run":true`: 400,
		`"mode":"add"`: 400, // sin sello
		`"mode":"add","confirm":"aaaaaaaaaaaaaaaaaaaaaaaa"`: 409,
	} {
		if r := op.do("POST", dest+"/apply-set", body(more)); r.status != status {
			t.Errorf("%s: %d %s", more, r.status, r.body)
		}
	}

	if r := op.send(dest+"/upload", "Suyo.jar", pluginJar(t, "Suyo")); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	op.want(201, "POST", dest, `{"source":"modrinth","content_id":"lib"}`)
	var plan struct {
		setPlanView
		Installed []itemView
	}
	op.want(200, "POST", dest+"/apply-set", body(`"mode":"replace","remove_manual":true,"dry_run":true`)).into(t, &plan)
	if !plan.DryRun || !plan.NeedsStop || len(plan.Install) != 1 || len(plan.Remove) != 1 || plan.Remove[0].Name != "Suyo" || len(plan.Kept) != 1 || plan.Confirm == "" {
		t.Fatalf("%+v", plan)
	}
	withManual := plan.Confirm
	op.want(200, "POST", dest+"/apply-set", body(`"mode":"replace","dry_run":true`)).into(t, &plan)
	if len(plan.Remove) != 0 || len(plan.Manual) != 1 || plan.NeedsStop {
		t.Fatalf("lo subido a mano se queda y se dice: %+v", plan)
	}
	// Un sello solo vale para lo que enseñó.
	if r := op.do("POST", dest+"/apply-set", body(`"mode":"replace","confirm":"`+withManual+`"`)); r.status != 409 || r.code() != "plan_changed" {
		t.Errorf("%d %s", r.status, r.body)
	}
	op.want(200, "POST", dest+"/apply-set", body(`"mode":"replace","confirm":"`+plan.Confirm+`"`)).into(t, &plan)
	if len(plan.Installed) != 1 || plan.Installed[0].ID != "main" || plan.Installed[0].Version != "1.0" {
		t.Errorf("%+v", plan)
	}
	inst, err := h.api.Manager.Get(to)
	if err != nil {
		t.Fatal(err)
	}
	jars := func() []string {
		var out []string
		found, _ := os.ReadDir(filepath.Join(inst.Dir(), "plugins"))
		for _, f := range found {
			if strings.HasSuffix(f.Name(), ".jar") {
				out = append(out, f.Name())
			}
		}
		return out
	}
	if got := jars(); !slices.Equal(got, []string{"Lib-1.0.jar", "Main-1.0.jar", "Suyo.jar"}) {
		t.Errorf("%q", got)
	}
	var list struct{ Undo *struct{ Action string } }
	op.want(200, "GET", dest+"?updates=false", "").into(t, &list)
	if list.Undo == nil || list.Undo.Action != "set" {
		t.Errorf("%+v", list)
	}
	op.want(200, "POST", dest+"/rollback", "")
	if got := jars(); !slices.Equal(got, []string{"Lib-1.0.jar", "Suyo.jar"}) {
		t.Errorf("se deshace de una vez: %q", got)
	}
	if entries := adm.audit().body; !strings.Contains(entries, "content.set") || !strings.Contains(entries, "+ Main 1.0") || strings.Contains(entries, "El bueno") {
		t.Errorf("auditoría: %s", entries)
	}

	op.want(202, "POST", "/api/instances/"+to+"/start", "")
	op.state(to, instance.StateRunning)
	op.want(200, "POST", dest+"/apply-set", body(`"mode":"replace","remove_manual":true,"dry_run":true`)).into(t, &plan)
	if r := op.do("POST", dest+"/apply-set", body(`"mode":"replace","remove_manual":true,"confirm":"`+plan.Confirm+`"`)); r.status != 409 || !strings.Contains(r.body, "apaga el servidor") {
		t.Errorf("%d %s", r.status, r.body)
	}
}
