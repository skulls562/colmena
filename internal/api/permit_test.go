package api

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/push"
	"github.com/skulls562/colmena/internal/schedule"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// account es la cuenta de ese nombre, como está ahora en la base.
func (h *harness) account(name string) store.User {
	h.t.Helper()
	u, err := h.api.Store.UserByName(ctx, name)
	if err != nil {
		h.t.Fatal(err)
	}
	return u
}

// areas deja a una cuenta con esas áreas y filas, sin tocar sus sesiones.
func (h *harness) areas(name string, def store.Caps, servers map[string]store.Caps) {
	h.t.Helper()
	p := &store.Permissions{Default: def, Servers: servers}
	if err := h.api.Store.UpdateUser(ctx, h.account(name).ID, store.UserChange{Permissions: p}); err != nil {
		h.t.Fatal(err)
	}
	h.api.recheckAccounts()
}

func TestUnclassifiedRoutesAreRefused(t *testing.T) {
	h := setup(t, "")
	saved := routes
	t.Cleanup(func() { routes = saved })
	for _, bad := range []route{
		{"GET", "/api/nueva", viewer, unclassified, (*Server).health},
		{"GET", "/api/instances/{id}/nueva", viewer, global, (*Server).health},
		{"GET", "/api/nueva", viewer, inView, (*Server).health},
		{"GET", "/api/instances/{id}/nueva", viewer, global | inView, (*Server).health},
	} {
		routes = append(slices.Clone(saved), bad)
		if _, err := New(h.api.Options); err == nil {
			t.Errorf("New admitió %s %s con área %d", bad.method, bad.path, bad.area)
		}
	}
	routes = saved
	admin := store.User{Role: store.RoleAdmin}
	for _, a := range []area{unclassified, global | inView, filtered | global} {
		if err := permit(ctx, h.api.Auth, admin, route{access: viewer, area: a}, "x"); err != errForbidden {
			t.Errorf("área %d: %v", a, err)
		}
	}
}

var pathValue = regexp.MustCompile(`\{[a-z]+\}`)

// Cada ruta de una instancia: sin view no existe, sin su área se niega y con ella pasa.
func TestEveryInstanceRouteEnforcesItsArea(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	c := h.editor(adm, "edita")
	for _, rt := range routes {
		if !isInstanceRoute(rt.path) {
			continue
		}
		path := pathValue.ReplaceAllString(strings.Replace(rt.path, "{id}", id, 1), "x")
		unknown := pathValue.ReplaceAllString(strings.Replace(rt.path, "{id}", "noexiste00", 1), "x")

		h.areas("edita", store.CapsAll, map[string]store.Caps{id: 0})
		hidden, none := c.do(rt.method, path, ""), c.do(rt.method, unknown, "")
		if hidden.status != none.status || hidden.body != none.body {
			t.Errorf("%s %s escondido = %d %s, inventado = %d %s", rt.method, path, hidden.status, hidden.body, none.status, none.body)
		}
		if rt.access > editor {
			continue // solo de administradores, que tienen todas las áreas
		}
		if hidden.status != 404 {
			t.Errorf("%s %s sin view = %d %s", rt.method, path, hidden.status, hidden.body)
		}
		for bit := store.CapPower; bit <= store.CapPlayers; bit <<= 1 {
			if store.Caps(rt.area)&bit == 0 {
				continue
			}
			h.areas("edita", 0, map[string]store.Caps{id: store.CapsAll &^ bit})
			if r := c.do(rt.method, path, ""); r.status != 403 || !strings.Contains(r.body, "api.no_area") {
				t.Errorf("%s %s sin %v = %d %s", rt.method, path, bit.Names(), r.status, r.body)
			}
		}
		h.areas("edita", 0, map[string]store.Caps{id: store.Caps(rt.area) | store.CapView})
		if r := c.do(rt.method, path, ""); r.body == hidden.body || r.status == 401 || strings.Contains(r.body, "api.no_area") {
			t.Errorf("%s %s con su área = %d %s", rt.method, path, r.status, r.body)
		}
	}
}

// without lee del WebSocket hasta que cond acierte y falla si antes llega algo prohibido.
func (s *socket) without(what string, banned []string, cond func(wsMessage) bool) {
	s.t.Helper()
	s.next(what, func(m wsMessage) bool {
		if slices.Contains(banned, m.Type) {
			s.t.Errorf("esperando %s llegó %+v", what, m)
		}
		return cond(m)
	})
}

func TestConsoleFollowsTheAreas(t *testing.T) {
	h := setup(t, "")
	h.api.sessionCheck = time.Hour // lo que se ve cambiar es el aviso al instante, no la revisión periódica
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.RoleOperator)
	state := func(want instance.State) func(wsMessage) bool {
		return func(m wsMessage) bool { return m.Type == "state" && m.State == string(want) }
	}
	line := func(text string) func(wsMessage) bool {
		return func(m wsMessage) bool { return m.Type == "line" && strings.Contains(m.Text, text) }
	}

	full := adm.socket(id)
	live := op.socket(id)
	adm.want(202, "POST", "/api/instances/"+id+"/start", "")
	adm.state(id, instance.StateRunning)
	full.command("antes")
	full.next("la orden", line("antes"))
	live.next("la orden", line("antes"))

	h.areas("opera", store.CapsAll&^store.CapConsole, nil)
	full.command("secreta")
	full.next("la orden", line("secreta"))
	live.command("intento")
	live.without("el rechazo", nil, func(m wsMessage) bool {
		if strings.Contains(m.Text, "secreta") {
			t.Errorf("sin consola llegó %+v", m)
		}
		return m.Type == "error" && m.Code == "forbidden"
	})

	late := op.socket(id) // lo atrasado tampoco lleva líneas
	adm.want(202, "POST", "/api/instances/"+id+"/stop", "")
	late.without("el apagado", []string{"line"}, state(instance.StateStopped))
	live.without("el apagado", []string{"line"}, state(instance.StateStopped))

	h.areas("opera", 0, nil)
	if code := live.closed(); code != websocket.StatusCode(4404) {
		t.Errorf("sin view = %d", code)
	}
	if _, resp, err := op.dial(id, h.server.URL); err == nil || resp == nil || resp.StatusCode != 404 {
		t.Errorf("no debía abrir: %v", err)
	}
}

func TestHiddenServersStayHidden(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	c := h.editor(adm, "edita")
	h.areas("edita", store.CapsAll, map[string]store.Caps{id: 0})

	// Ni el original ni su copia, que hereda la fila.
	name := "copia"
	copied, done, err := h.api.Manager.Duplicate(ctx, id, instance.Input{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
	var list []instance.View
	c.want(200, "GET", "/api/instances", "").into(t, &list)
	if len(list) != 0 {
		t.Errorf("la lista enseña %+v", list)
	}
	c.want(404, "GET", "/api/instances/"+copied.ID(), "")
	c.want(404, "GET", "/api/minecraft/content/modrinth/x?instance="+id, "")
	allowed := NoticeAllowed(h.api.Auth)
	for _, kind := range []push.Kind{push.Crash, push.Access, push.Backup} {
		if allowed(context.Background(), h.account("edita"), kind, id) == nil {
			t.Errorf("recibiría %s de un servidor que no ve", kind)
		}
		if err := allowed(context.Background(), h.account("admin"), kind, id); err != nil {
			t.Errorf("el administrador sí recibe %s: %v", kind, err)
		}
	}

	// Visible solo con sus archivos: las tareas y los avisos de lo demás no salen.
	h.areas("edita", 0, map[string]store.Caps{id: store.CapView | store.CapFiles})
	ids := map[string]string{}
	for _, kind := range []string{"backup", "file.copy", "world.reset"} {
		tk, err := h.api.Tasks.Start(task.Spec{Instance: id, Kind: kind, User: "admin", Run: func(context.Context, *task.Progress) error { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.api.Tasks.Wait(ctx, id, tk.ID); err != nil {
			t.Fatal(err)
		}
		ids[kind] = tk.ID
	}
	var tasks []task.Task
	c.want(200, "GET", "/api/instances/"+id+"/tasks", "").into(t, &tasks)
	if len(tasks) != 1 || tasks[0].Kind != "file.copy" {
		t.Errorf("tareas: %+v", tasks)
	}
	c.want(403, "GET", "/api/instances/"+id+"/tasks/"+ids["backup"], "")
	c.want(403, "POST", "/api/instances/"+id+"/tasks/"+ids["backup"]+"/cancel", "")
	c.want(200, "GET", "/api/instances/"+id+"/tasks/"+ids["file.copy"], "")
	if allowed(context.Background(), h.account("edita"), push.Backup, id) == nil {
		t.Error("sin copias no recibe sus avisos")
	}
	var view instance.View
	c.want(200, "GET", "/api/instances/"+id, "").into(t, &view)
	if !slices.Equal(view.Caps, []string{"view", "files"}) {
		t.Errorf("caps: %v", view.Caps)
	}
}

func TestMinecraftFollowsTheAreas(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	c := h.editor(adm, "edita")
	base := "/api/instances/" + id + "/minecraft/"

	h.areas("edita", store.CapView, nil)
	var actions actionsView
	c.want(200, "GET", base+"actions", "").into(t, &actions)
	if len(actions.Actions) != 0 {
		t.Errorf("acciones sin áreas: %+v", actions.Actions)
	}
	var overview overviewView
	c.want(200, "GET", base+"overview", "").into(t, &overview)
	if overview.World.Seed != "" || overview.LastBackupAt != nil || overview.Address["tunnel"]+overview.Address["playit"]+overview.Address["tailscale"] != "" {
		t.Errorf("resumen: %+v", overview)
	}
	for _, check := range overview.Preflight {
		if !slices.Contains([]string{"eula", "version", "java", "port", "ram"}, check.ID) {
			t.Errorf("comprobación de server.properties sin files: %s", check.ID)
		}
	}
	c.want(403, "GET", base+"invite", "")

	preview := func(status int, action string) {
		t.Helper()
		c.want(status, "POST", base+"actions/preview", `{"action":"`+action+`","params":{"player":"Ana"}}`)
	}
	preview(403, "op")
	preview(403, "kick")
	h.areas("edita", store.CapView|store.CapPlayers, nil)
	preview(200, "kick")
	preview(403, "op")
	h.areas("edita", store.CapView|store.CapConsole, nil)
	preview(200, "op")
	preview(403, "kick")
}

func TestAreaRules(t *testing.T) {
	for id, want := range map[string]store.Caps{"op": store.CapConsole, "deop": store.CapConsole, "ban": store.CapPlayers, "whitelist_toggle": store.CapPlayers,
		"stop": store.CapPower, "set_port": store.CapFiles, "say": store.CapConsole, "time": store.CapConsole} {
		a, ok := players.Find(id)
		if !ok || actionArea(a) != want {
			t.Errorf("%s: %v", id, actionArea(a).Names())
		}
	}
	if actionArea(players.Action{}) != store.CapsAll || taskArea("algo.nuevo") != store.CapsAll {
		t.Error("lo desconocido pide todas las áreas")
	}
	steps := []schedule.Step{{Action: schedule.ActionCommand}, {Action: schedule.ActionBackup}, {Action: schedule.ActionWait}, {Action: schedule.ActionStop}}
	if got := stepsArea(steps); got != store.CapConsole|store.CapBackups|store.CapPower {
		t.Errorf("pasos: %v", got.Names())
	}
	if stepsArea([]schedule.Step{{Action: schedule.ActionNotify}}) != store.CapsAll {
		t.Error("notify las pide todas")
	}
	in := doctor.Incident{Title: "Falla el plugin X", Detail: "d", Params: map[string]string{"plugin": "X"}, Examples: []string{"linea"}, Fixes: []doctor.Fix{{}}}
	out := incidentsWithoutConsole([]doctor.Incident{in})[0]
	if strings.Contains(out.Title, "X") || out.Detail != "" || out.Params != nil || len(out.Examples)+len(out.Fixes) != 0 || in.Detail != "d" {
		t.Errorf("%+v", out)
	}
}

// Una programación hace lo que dicen sus pasos: lanzarla pide poder con cada uno.
func TestSchedulesFollowTheAreas(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.RoleOperator)
	base := "/api/instances/" + id + "/schedules"
	var created schedule.Schedule
	adm.want(201, "POST", base, `{"name":"copia","trigger":{"type":"interval","every_s":3600},"steps":[{"action":"backup"}]}`).into(t, &created)
	h.areas("opera", store.CapView|store.CapPower, nil)
	op.want(403, "POST", base+"/"+created.ID+"/run", "")
	h.areas("opera", store.CapView|store.CapPower|store.CapBackups, nil)
	op.want(202, "POST", base+"/"+created.ID+"/run", "")
	adm.want(200, "PATCH", base+"/"+created.ID, `{"enabled":false}`)
	op.want(403, "POST", base+"/"+created.ID+"/run", "")

	hidden := h.api.scheduleFor(h.account("opera"), id, schedule.Schedule{Steps: []schedule.Step{{Action: schedule.ActionCommand, Command: "c"}, {Action: schedule.ActionNotify, Webhook: "w"}}})
	if hidden.Steps[0].Command != "" || hidden.Steps[1].Webhook != "" {
		t.Errorf("%+v", hidden.Steps)
	}
}

func TestPermissionsOverTheAPI(t *testing.T) {
	h := setup(t, "")
	h.api.sessionCheck = time.Hour
	adm := h.admin()
	id := adm.instance()
	create := func(extra m) reply {
		in := m{"username": "mira", "password": password, "role": "viewer"}
		for k, v := range extra {
			in[k] = v
		}
		return adm.do("POST", "/api/users", body(in))
	}
	perms := func(def []string, servers m) m { return m{"default": def, "servers": servers} }
	if r := create(m{"permissions": perms([]string{"view"}, m{})}); r.status != 400 || !strings.Contains(r.body, "admin_password") {
		t.Errorf("elegir áreas pide la contraseña: %d %s", r.status, r.body)
	}
	for name, bad := range map[string]m{
		"administrador":     {"role": "admin", "permissions": perms([]string{"view"}, m{})},
		"área desconocida":  {"permissions": perms([]string{"todo"}, m{})},
		"servidor que no":   {"permissions": perms(nil, m{"noexiste00": []string{"view"}})},
		"área en el server": {"permissions": perms(nil, m{id: []string{"todo"}})},
	} {
		bad["admin_password"] = password
		if r := create(bad); r.status != 400 || !strings.Contains(r.body, `"permissions"`) {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	var u userView
	r := create(m{"permissions": perms(nil, m{id: []string{"console"}}), "admin_password": password})
	if r.status != 201 {
		t.Fatal(r.status, r.body)
	}
	r.into(t, &u)
	if u.Permissions == nil || len(u.Permissions.Default) != 0 || !slices.Equal(u.Permissions.Servers[id], []string{"view", "console"}) {
		t.Errorf("%+v", u.Permissions)
	}
	c := &client{h: h}
	if r := c.want(200, "POST", "/api/login", creds("mira", password)); strings.Contains(r.body, "permissions") {
		t.Errorf("la cuenta propia no lista servidores: %s", r.body)
	}
	live := c.socket(id)
	live.next("el estado", func(m wsMessage) bool { return m.Type == "state" })

	if r := adm.do("PATCH", "/api/users/"+u.ID, body(m{"permissions": perms(nil, m{})})); r.status != 400 {
		t.Errorf("cambiar áreas pide la contraseña: %d %s", r.status, r.body)
	}
	adm.want(200, "PATCH", "/api/users/"+u.ID, body(m{"permissions": perms(nil, m{}), "admin_password": password}))
	if code := live.closed(); code != websocket.StatusCode(4404) {
		t.Errorf("quitar el servidor cierra al instante: %d", code)
	}
	c.want(404, "GET", "/api/instances/"+id, "")
	if r := adm.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, "«Mundo»: view+console") || !strings.Contains(r.body, "áreas por defecto: ninguna") {
		t.Errorf("la auditoría no nombra las áreas: %s", r.body)
	}
	role := adm.want(200, "PATCH", "/api/users/"+u.ID, body(m{"role": "operator", "admin_password": password}))
	role.into(t, &u)
	if len(u.Permissions.Default) != 0 {
		t.Errorf("cambiar de rol conserva las áreas: %+v", u.Permissions)
	}
}
