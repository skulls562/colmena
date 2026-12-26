package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/planner"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

func TestPlanCreatesTheServer(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	// "main" hace de EssentialsX, que es lo que pide la receta.
	h.mc.Set(modrinthAPI+"projects", []byte(`[{"id":"main","slug":"essentialsx","title":"Main","server_side":"required","client_side":"unsupported"},{"id":"lib","slug":"lib","title":"Lib","server_side":"optional","client_side":"optional"}]`))
	h.plantJava(25)
	h.publishPaper()
	adm := h.admin()
	oper := h.member(adm, "opera", store.RoleOperator)
	oper.want(403, "POST", "/api/minecraft/plans", `{}`)
	adm.want(400, "POST", "/api/minecraft/plans", `{"players":-1}`)

	var d planner.Draft
	adm.want(201, "POST", "/api/minecraft/plans", `{"kind":"plugins","style":"survival","mc_version":"26.3","players":5}`).into(t, &d)
	if d.MCVersion != "26.3" || len(d.Items) != 2 || d.Items[0].Name != "Main" || len(d.Dropped) != 4 {
		t.Fatalf("%+v", d)
	}
	if n := len(h.api.Manager.List()); n != 0 {
		t.Fatal("un borrador no crea nada")
	}
	path := "/api/minecraft/plans/" + d.ID
	adm.want(200, "GET", path, "")
	adm.want(404, "GET", "/api/minecraft/plans/otro", "")
	if r := adm.want(400, "POST", path+"/create", `{"name":"Amigos"}`); !strings.Contains(r.body, "eula_accepted") {
		t.Errorf("%s", r.body)
	}
	adm.want(400, "POST", path+"/create", `{"name":"","eula_accepted":true}`)
	adm.want(400, "POST", path+"/create", `{"name":"Amigos","eula_accepted":true,"items":["otro"]}`)
	var out struct {
		Instance instance.View
		Task     task.Task
	}
	adm.want(202, "POST", path+"/create", `{"name":"Amigos","eula_accepted":true,"ram_mb":1024,"port":25999}`).into(t, &out)
	v := out.Instance.Variables
	if v["software"] != "paper" || v["mc_version"] != "26.3" || v["ram_mb"] != float64(1024) || v["difficulty"] != "normal" || v["max_players"] != float64(10) || out.Instance.Ports[0].Port != 25999 {
		t.Errorf("%+v", out.Instance)
	}
	done := adm.finished(out.Instance.ID, out.Task.ID)
	if done.Status != task.Done || !strings.Contains(done.Message, "Instalado: Main 1.0, Lib 1.0.") {
		t.Errorf("%+v", done)
	}
	if _, err := os.Stat(filepath.Join(out.Instance.Dir, "plugins", "Main-1.0.jar")); err != nil {
		t.Error(err)
	}
	adm.want(404, "POST", path+"/create", `{"name":"Otra vez","eula_accepted":true}`)
	entries := adm.want(200, "GET", "/api/audit?limit=100", "").body
	for _, want := range []string{"minecraft.plan", "minecraft.plan.build", "instance.accept", "instance.create"} {
		if !strings.Contains(entries, want) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}

	// Sin elegir nada se crea solo el servidor.
	adm.want(201, "POST", "/api/minecraft/plans", `{"mc_version":"26.3"}`).into(t, &d)
	r := adm.want(202, "POST", "/api/minecraft/plans/"+d.ID+"/create", `{"name":"Vacío","eula_accepted":true,"items":[]}`)
	if !strings.Contains(r.body, `"task":null`) {
		t.Errorf("%s", r.body)
	}
	r.into(t, &out)
	adm.until(out.Instance.ID, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })
}
