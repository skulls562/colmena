package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/perf"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/mc/updates"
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

// Sin consola, el historial de actualizaciones, las tareas y el rendimiento no filtran incidentes ni rutas locales.
func TestUpdatesAndTasksHideConsoleIncidents(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	c := h.editor(adm, "edita")

	// Guardar una actualización con incidentes y error de consola.
	u := updates.Update{
		ID: "upd0000001", Kind: updates.Content, Title: "Actualizar", Status: updates.Failed,
		Error:     "el servidor no arrancó bien después del cambio: Falla el plugin Secreto",
		ErrorCode: "update.check_failed", CreatedAt: time.Now().UTC(),
		Check: &updates.Check{
			Error: "se cerró antes de terminar de arrancar: /ruta/privada/java", ErrorCode: "check.exited", ErrorParams: map[string]string{"last": "/ruta/privada/java"},
			Incidents: []updates.Incident{{ID: "i1", Rule: "plugin", Title: "Falla el plugin Secreto", Detail: "traza-privada", Params: map[string]string{"plugin": "Secreto"}}},
		},
		RevertCheck: &updates.Check{
			Incidents: []updates.Incident{{ID: "i2", Rule: "plugin", Title: "Falla el plugin Revert", Detail: "traza-revert", Params: map[string]string{"plugin": "Revert"}}},
		},
	}
	raw, _ := json.Marshal(u)
	if err := h.api.Store.PutDoc(ctx, store.MinecraftUpdates, store.Doc{ID: u.ID, InstanceID: id, Data: raw, CreatedAt: u.CreatedAt}); err != nil {
		t.Fatal(err)
	}
	// Informe de rendimiento con incident_rules.
	rep, _ := json.Marshal([]perf.Report{{ID: "r1", Source: "colmena", At: time.Now().UTC(), Incidents: []string{"lag"}, IncidentRules: []string{"lag"}}})
	if err := h.api.Store.SetSetting(ctx, "mc.performance."+id, string(rep)); err != nil {
		t.Fatal(err)
	}
	// Tarea fallida de actualización con título de incidente en el error.
	tk, err := h.api.Tasks.Start(task.Spec{
		Instance: id, Kind: updates.TaskKind, User: "admin",
		Run: func(context.Context, *task.Progress) error {
			return errors.New("el servidor no arrancó bien después del cambio: Falla el plugin Secreto")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = h.api.Tasks.Wait(ctx, id, tk.ID)

	h.areas("edita", 0, map[string]store.Caps{id: store.CapView | store.CapFiles})
	for _, path := range []string{"/api/instances/" + id + "/minecraft/updates", "/api/instances/" + id + "/minecraft/updates/" + u.ID} {
		r := c.want(200, "GET", path, "").body
		for _, leak := range []string{"Secreto", "Revert", "/ruta/privada/java", "traza-privada", "traza-revert"} {
			if strings.Contains(r, leak) {
				t.Errorf("%s sin consola filtró %q: %s", path, leak, r)
			}
		}
	}
	if r := c.want(200, "GET", "/api/instances/"+id+"/minecraft/performance", "").body; strings.Contains(r, "incident_rules") || strings.Contains(r, `"lag"`) {
		t.Errorf("performance sin consola filtró incidentes: %s", r)
	}
	if r := c.want(200, "GET", "/api/instances/"+id+"/tasks/"+tk.ID, "").body; strings.Contains(r, "Secreto") {
		t.Errorf("tarea sin consola filtró incidente: %s", r)
	}
	moved := h.api.taskFor(h.account("edita"), id, task.Task{Kind: taskMove, Message: "sobra C:/secreto", MessageCode: "instance.move.msg.leftover", MessageParams: map[string]string{"dir": "C:/secreto"}})
	if strings.Contains(moved.Message, "secreto") || moved.MessageParams != nil {
		t.Errorf("mudanza filtró ruta local: %+v", moved)
	}

	h.areas("edita", 0, map[string]store.Caps{id: store.CapView | store.CapFiles | store.CapConsole})
	if r := c.want(200, "GET", "/api/instances/"+id+"/minecraft/updates/"+u.ID, "").body; !strings.Contains(r, "Secreto") {
		t.Errorf("con consola debía ver el incidente: %s", r)
	}
}

// Los errores de ejecuciones programadas respetan el área del paso que falló y el rol admin para avisos.
func TestScheduleRunsHideForeignStepErrors(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.RoleOperator)

	var wh schedule.Webhook
	adm.want(201, "POST", "/api/webhooks", `{"name":"DiscordPrivado","url":"https://example.com/hook"}`).into(t, &wh)
	makeSched := func(name, stepJSON string) schedule.Schedule {
		t.Helper()
		var s schedule.Schedule
		adm.want(201, "POST", "/api/instances/"+id+"/schedules", `{"name":"`+name+`","trigger":{"type":"interval","every_s":3600},"steps":[`+stepJSON+`]}`).into(t, &s)
		return s
	}
	sCmd := makeSched("cmd", `{"action":"command","command":"say","args":{"text":"hola"}}`)
	sBak := makeSched("bak", `{"action":"backup"}`)
	sHook := makeSched("hook", `{"action":"notify","webhook":"`+wh.ID+`","message":"aviso"}`)

	addRun := func(schedID string, run schedule.Run) {
		t.Helper()
		data, _ := json.Marshal(run)
		if _, err := h.api.Store.AddRun(ctx, schedID, data, 10); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Add(time.Second)
	addRun(sCmd.ID, schedule.Run{Cause: "manual", Status: schedule.RunFailed, Step: 0, Error: "error de consola secreto", StartedAt: now})
	addRun(sCmd.ID, schedule.Run{Cause: "missed", Status: schedule.RunSkipped, Step: 0, Error: "Colmena no estaba en marcha a esa hora", ErrorCode: "schedule.err.missed", StartedAt: now})
	addRun(sBak.ID, schedule.Run{Cause: "manual", Status: schedule.RunFailed, Step: 0, Error: "fallo de copia secreto", StartedAt: now})
	addRun(sHook.ID, schedule.Run{Cause: "manual", Status: schedule.RunFailed, Step: 0, Error: "el servidor del aviso «DiscordPrivado» respondió 500", StartedAt: now})

	// Con power sin console ni backups: ni errores de consola, ni de copias, ni de webhook; los del sistema sí.
	h.areas("opera", 0, map[string]store.Caps{id: store.CapView | store.CapPower})
	if r := op.want(200, "GET", "/api/instances/"+id+"/schedules/"+sCmd.ID+"/runs", "").body; strings.Contains(r, "secreto") || !strings.Contains(r, "schedule.err.missed") {
		t.Errorf("cmd sin console: %s", r)
	}
	if r := op.want(200, "GET", "/api/instances/"+id+"/schedules/"+sBak.ID+"/runs", "").body; strings.Contains(r, "secreto") {
		t.Errorf("bak sin backups: %s", r)
	}
	// Con backups ve su error, pero no el del webhook aunque tenga todas las áreas.
	h.areas("opera", 0, map[string]store.Caps{id: store.CapsAll})
	if r := op.want(200, "GET", "/api/instances/"+id+"/schedules/"+sBak.ID+"/runs", "").body; !strings.Contains(r, "fallo de copia secreto") {
		t.Errorf("bak con backups: %s", r)
	}
	if r := op.want(200, "GET", "/api/instances/"+id+"/schedules/"+sHook.ID+"/runs", "").body; strings.Contains(r, "DiscordPrivado") {
		t.Errorf("notify sin admin filtró webhook: %s", r)
	}
	if r := adm.want(200, "GET", "/api/instances/"+id+"/schedules/"+sHook.ID+"/runs", "").body; !strings.Contains(r, "DiscordPrivado") {
		t.Errorf("admin debía ver el error de notify: %s", r)
	}
}

// last_error e install.error no se enseñan sin su área.
func TestLastErrorAndInstallErrorFollowAreas(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	_ = h.member(adm, "mira", store.RoleViewer)

	sample := instance.View{
		ID: id, LastError: "no se pudo encender: /ruta/secreta", LastErrorCode: "instance.err.start_failed",
		LastErrorParams: map[string]string{"error": "/ruta/secreta"},
		Install:         instance.Install{Status: instance.InstallFailed, Error: "error de instalación", ErrorCode: "x", ErrorParams: map[string]string{"a": "b"}},
	}
	reqFor := func(u store.User) *instance.View {
		r := httptest.NewRequest("GET", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, u))
		v := visible(r, sample)
		return &v
	}

	h.areas("mira", 0, map[string]store.Caps{id: store.CapView})
	v := reqFor(h.account("mira"))
	if v.LastError != "" || v.LastErrorCode != "" || v.LastErrorParams != nil || v.Install.Error != "" || v.Install.ErrorParams != nil {
		t.Errorf("solo view filtró errores: %+v", v)
	}
	h.areas("mira", 0, map[string]store.Caps{id: store.CapView | store.CapFiles})
	v = reqFor(h.account("mira"))
	if v.LastError != "" || v.Install.Error == "" {
		t.Errorf("con files sin console: %+v", v)
	}
	h.areas("mira", 0, map[string]store.Caps{id: store.CapView | store.CapConsole})
	v = reqFor(h.account("mira"))
	if v.LastError == "" {
		t.Errorf("con console debía ver last_error: %+v", v)
	}
}

// Ni las áreas por defecto parciales ni el 2FA pendiente revelan si un servidor existe y está escondido.
func TestHiddenServerHasNoExistenceOracle(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	c := h.editor(adm, "edita")

	// DefaultCaps = view (sin files), id escondido (0): id e inventado deben devolver el mismo 404.
	h.areas("edita", store.CapView, map[string]store.Caps{id: 0})
	hidden, none := c.do("GET", "/api/instances/"+id+"/files", ""), c.do("GET", "/api/instances/noexiste00/files", "")
	if hidden.status != 404 || none.status != 404 || hidden.body != none.body {
		t.Errorf("oráculo en ruta: escondido=%d %s, inventado=%d %s", hidden.status, hidden.body, none.status, none.body)
	}
	h2, n2 := c.do("GET", "/api/minecraft/content/modrinth/x?instance="+id, ""), c.do("GET", "/api/minecraft/content/modrinth/x?instance=noexiste00", "")
	if h2.status != 404 || n2.status != 404 || h2.body != n2.body {
		t.Errorf("oráculo en ?instance=: escondido=%d %s, inventado=%d %s", h2.status, h2.body, n2.status, n2.body)
	}

	// Con 2FA pendiente, un servidor escondido y uno inventado devuelven el mismo totp_setup_required.
	h.areas("edita", store.CapsAll, map[string]store.Caps{id: 0})
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":["operator"]}`)
	h3, n3 := c.do("GET", "/api/instances/"+id, ""), c.do("GET", "/api/instances/noexiste00", "")
	if h3.status != 403 || h3.code() != "totp_setup_required" || h3.body != n3.body {
		t.Errorf("oráculo con 2FA: escondido=%d %s, inventado=%d %s", h3.status, h3.body, n3.status, n3.body)
	}
}

func TestExternalAddressHidesHostnames(t *testing.T) {
	for addr, want := range map[string]bool{
		"localhost:25565":         false,
		"127.0.0.1:25565":         false,
		"[::1]:25565":             false,
		"192.168.1.8:25565":       false,
		"10.0.0.5:25565":          false,
		"203.0.113.5:25565":       true,
		"100.74.222.44:25565":     true,
		"mc.ejemplo.com:25565":    true,
		"sin-puerto":              true,
	} {
		if got := externalAddress(addr); got != want {
			t.Errorf("externalAddress(%q) = %v, quería %v", addr, got, want)
		}
	}
}

// Actualizar, aplicar receta o instalar spark sin dry_run exige power antes de planear.
func TestUpkeepRequiresPowerBeforePlanning(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	c := h.editor(adm, "edita")
	h.areas("edita", 0, map[string]store.Caps{id: store.CapView | store.CapFiles})
	base := "/api/instances/" + id + "/minecraft/"
	for _, tc := range []struct{ path, body string }{
		{base + "updates", `{"kind":"content","ids":["x"]}`},
		{base + "recipes/noexiste/apply", `{"items":[],"confirm":"x"}`},
		{base + "performance/install", `{}`},
	} {
		if r := c.do("POST", tc.path, tc.body); r.status != 403 || !strings.Contains(r.body, "api.no_area") {
			t.Errorf("%s sin power = %d %s", tc.path, r.status, r.body)
		}
	}
}

// Exigir 2FA o activarlo cierra al instante los WebSocket afectados, sin esperar a la revisión periódica.
func TestSecurityPolicyAndTOTPCloseOpenSockets(t *testing.T) {
	h := setup(t, "")
	h.api.sessionCheck = time.Hour
	adm := h.admin()
	id := adm.instance()
	op := h.member(adm, "opera", store.RoleOperator)
	other := &client{h: h}
	other.want(200, "POST", "/api/login", creds("opera", password))

	// Activar 2FA en una sesión cierra el WebSocket de la otra al instante.
	sOther := other.socket(id)
	sOther.next("estado", func(m wsMessage) bool { return m.Type == "state" })
	var begun struct{ Secret string }
	op.want(200, "POST", "/api/me/totp", `{"password":"`+password+`"}`).into(t, &begun)
	op.want(200, "POST", "/api/me/totp/confirm", `{"code":"`+appCode(t, begun.Secret, 0)+`"}`)
	if code := sOther.closed(); code != websocket.StatusCode(4401) {
		t.Errorf("confirmTOTP no cerró el WS de la otra sesión: %d", code)
	}

	// Exigir 2FA a un rol cierra al instante el WebSocket de quien no lo tiene.
	view := h.member(adm, "mira", store.RoleViewer)
	sView := view.socket(id)
	sView.next("estado", func(m wsMessage) bool { return m.Type == "state" })
	adm.want(200, "PUT", "/api/settings/security", `{"totp_required_roles":["viewer"]}`)
	if code := sView.closed(); code != websocket.StatusCode(4401) {
		t.Errorf("putSecurity no cerró el WS sin 2FA: %d", code)
	}
}
