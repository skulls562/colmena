package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/store"
)

// fakeCommand es la parte del «java» de pruebas que hace de servidor de Minecraft con la gente: las
// órdenes del catálogo dejan sus archivos y su respuesta, con el formato de Paper.
func fakeCommand(line string) {
	words := strings.Fields(line)
	write := func(file, entry string) { _ = os.WriteFile(file, []byte("["+entry+"]\n"), 0o600) }
	switch {
	case len(words) == 2 && words[0] == "op":
		write("ops.json", fmt.Sprintf(`{"uuid":"678d6c50-88e3-3a42-89e7-db7a7dbaf5cb","name":%q,"level":4,"bypassesPlayerLimit":false}`, words[1]))
		fmt.Printf("[10:00:02 INFO]: Made %s a server operator\n", words[1])
	case len(words) >= 2 && words[0] == "ban":
		reason := "Banned by an operator."
		if len(words) > 2 {
			reason = strings.Join(words[2:], " ")
		}
		write("banned-players.json", fmt.Sprintf(`{"uuid":"x","name":%q,"created":"2026-12-24 09:28:58 -0500","source":"Server","expires":"forever","reason":%q}`, words[1], reason))
		fmt.Printf("[10:00:02 INFO]: Banned %s: %s\n", words[1], reason)
	case len(words) == 3 && words[0] == "whitelist" && words[1] == "add":
		write("whitelist.json", fmt.Sprintf(`{"uuid":"x","name":%q}`, words[2]))
		fmt.Printf("[10:00:02 INFO]: Added %s to the whitelist\n", words[2])
	case line == "time set day":
		fmt.Println("[10:00:02 INFO]: Set the time to 1000")
	case line == "say crash-now":
		os.Exit(3)
	case line == "say emit-port-error":
		fmt.Println("[10:00:05 WARN]: **** FAILED TO BIND TO PORT!")
		fmt.Println("[10:00:05 WARN]: Perhaps a server is already running on that port?")
	case line == "say emit-join":
		fmt.Println("[10:00:05 INFO]: Amigo joined the game")
	case line == "say emit-leave":
		fmt.Println("[10:00:06 INFO]: Amigo left the game")
	case strings.HasPrefix(line, "say "):
		// Lo que dice un operador sale como «[Server] texto»; nunca es una línea del propio servidor.
		fmt.Printf("[10:00:07 INFO]: [Not Secure] [Server] %s\n", strings.TrimPrefix(line, "say "))
	}
}

// startDoctor sustituye el doctor del servidor por uno con esperas cortas y lo pone a vigilar.
func (h *harness) startDoctor(restartDelay time.Duration) {
	h.t.Helper()
	d := doctor.New(doctor.Options{
		Host: doctor.FromManager(h.api.Manager), Settings: h.api.Store, Sinks: []doctor.Sink{h.api.Tracker}, Log: slog.New(slog.DiscardHandler),
		Audit: func(user, action, target, detail string, err error) {
			Audit(h.api.Store, slog.New(slog.DiscardHandler), "", user, action, target, detail, err)
		},
		Discover: 10 * time.Millisecond, Poll: 50 * time.Millisecond, RestartDelay: restartDelay,
	})
	h.api.Doctor = d
	ctx, cancel := context.WithCancel(context.Background())
	d.Start(ctx)
	h.t.Cleanup(func() { cancel(); d.Stop() })
}

func (c *client) run(status int, base, action, params, command string) reply {
	c.h.t.Helper()
	body := fmt.Sprintf(`{"action":%q,"params":%s,"command":%q}`, action, params, command)
	return c.want(status, "POST", base+"/minecraft/actions/run", body)
}

func (c *client) players(base string) playersView {
	c.h.t.Helper()
	var v playersView
	c.want(200, "GET", base+"/minecraft/players", "").into(c.h.t, &v)
	return v
}

func (c *client) incidents(base string) incidentsView {
	c.h.t.Helper()
	var v incidentsView
	c.want(200, "GET", base+"/minecraft/incidents", "").into(c.h.t, &v)
	return v
}

func (c *client) incident(base, rule string) doctor.Incident {
	c.h.t.Helper()
	deadline := time.Now().Add(patience)
	for {
		for _, in := range c.incidents(base).Incidents {
			if in.Rule == rule {
				return in
			}
		}
		if time.Now().After(deadline) {
			c.h.t.Fatalf("no apareció el incidente %s: %+v", rule, c.incidents(base))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (c *client) running(id string) string {
	c.h.t.Helper()
	c.want(202, "POST", "/api/instances/"+id+"/start", "")
	c.state(id, instance.StateRunning)
	return "/api/instances/" + id
}

func TestMinecraftActionsCatalogAndPreferences(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id
	var v actionsView
	adm.want(200, "GET", base+"/minecraft/actions", "").into(t, &v)
	if len(v.Actions) != len(players.IDs()) || v.Actions[0].ID != "op" || v.Actions[0].Available || v.Actions[0].WhyNot == "" || !v.Actions[0].Danger {
		t.Errorf("%+v", v.Actions[0])
	}
	byID := map[string]players.View{}
	for _, a := range v.Actions {
		byID[a.ID] = a
	}
	if !byID["start"].Available || byID["stop"].Available || byID["whitelist_toggle"].Danger || !byID["set_ram"].Available || !byID["set_ram"].Admin {
		t.Errorf("disponibilidad con la instancia apagada: start=%+v stop=%+v", byID["start"], byID["stop"])
	}
	if len(byID["give"].Params) != 3 || byID["give"].Params[1].Type != "item" {
		t.Errorf("%+v", byID["give"].Params)
	}
	if r := adm.want(200, "GET", base+"/minecraft/actions", ""); strings.Contains(r.body, `"params":null`) || strings.Contains(r.body, "null,") && strings.Contains(r.body, `"order":null`) {
		t.Errorf("las listas vacías deben ser []: %s", r.body)
	}

	// Preferencias: orden, fijadas y ocultas, por instancia.
	var p players.Prefs
	adm.want(200, "PUT", base+"/minecraft/actions/preferences", `{"order":["kick","op"],"pinned":["op"],"hidden":["say"]}`).into(t, &p)
	if p.Order[0] != "kick" || p.Order[1] != "op" || len(p.Order) != len(players.IDs()) || !slices.Equal(p.Pinned, []string{"op"}) {
		t.Errorf("%+v", p)
	}
	adm.want(200, "GET", base+"/minecraft/actions", "").into(t, &v)
	if v.Actions[0].ID != "kick" || !slices.Equal(v.Prefs.Hidden, []string{"say"}) {
		t.Errorf("%+v", v.Prefs)
	}
	for _, bad := range []string{`{"order":["rm -rf"]}`, `{"pinned":["op","op"]}`, `{"hidden":["op; stop"]}`, `{"orden":[]}`} {
		adm.want(400, "PUT", base+"/minecraft/actions/preferences", bad)
	}
	viewer := h.member(adm, "mira", store.LevelViewer)
	viewer.want(200, "GET", base+"/minecraft/actions", "")
	viewer.want(403, "PUT", base+"/minecraft/actions/preferences", `{}`)
}

func TestMinecraftPreviewAndRunAreStrict(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id
	oper := h.member(adm, "opera", store.LevelOperator)
	viewer := h.member(adm, "mira", store.LevelViewer)

	// La vista previa dice lo que se haría y si se puede, sin hacerlo.
	var pv previewView
	viewer.want(200, "POST", base+"/minecraft/actions/preview", `{"action":"op","params":{"player":"Amigo"}}`).into(t, &pv)
	if pv.Command != "op Amigo" || !pv.Danger || pv.Available || pv.WhyNot == "" {
		t.Errorf("%+v", pv)
	}
	adm.want(200, "POST", base+"/minecraft/actions/preview", `{"action":"give","params":{"player":".Gamer_1","item":"minecraft:bread","count":16}}`).into(t, &pv)
	if pv.Command != "give .Gamer_1 minecraft:bread 16" {
		t.Errorf("%+v", pv)
	}
	for body, field := range map[string]string{
		`{"action":"op","params":{"player":"@a"}}`:                         "params.player",
		`{"action":"op","params":{"player":"Amigo; stop"}}`:                "params.player",
		`{"action":"op","params":{"player":"Amigo\nstop"}}`:                "params.player",
		`{"action":"op","params":{}}`:                                      "params.player",
		`{"action":"op","params":{"player":"Amigo","x":"y"}}`:              "params.x",
		`{"action":"nada","params":{}}`:                                    "action",
		`{"action":"say","params":{"message":"a\nb"}}`:                     "params.message",
		`{"action":"give","params":{"player":"A","item":"a b","count":1}}`: "params.item",
		`{"action":"set_ram","params":{"mb":"100"}}`:                       "params.mb",
	} {
		if r := adm.want(400, "POST", base+"/minecraft/actions/preview", body); !strings.Contains(r.body, `"field":"`+field+`"`) {
			t.Errorf("%s: %s", body, r.body)
		}
	}
	for _, bad := range []string{`{"action":"op","params":{"player":true}}`, `{"action":"op","params":{"player":null}}`, `{"action":"op","params":{"player":["a"]}}`,
		`{"action":"op","params":{"player":1.5}}`, `{"action":"op","params":"x"}`} {
		adm.want(400, "POST", base+"/minecraft/actions/preview", bad)
	}

	// Apagado: nada de comandos, y lo dice con un 409.
	if r := oper.run(409, base, "op", `{"player":"Amigo"}`, "op Amigo"); r.code() != "conflict" {
		t.Error(r.body)
	}
	viewer.want(403, "POST", base+"/minecraft/actions/run", `{"action":"op","params":{"player":"Amigo"},"command":"op Amigo"}`)

	adm.running(id)
	// Una acción peligrosa pide el comando exacto: sin él, o con otro, no se hace.
	for _, wrong := range []string{"", "op Otro", "op Amigo ", "OP Amigo", "op Amigo\nstop"} {
		if r := oper.run(409, base, "op", `{"player":"Amigo"}`, wrong); r.code() != "command_mismatch" || !strings.Contains(r.body, `"field":"command"`) {
			t.Errorf("%q: %s", wrong, r.body)
		}
	}
	if _, err := os.Stat(h.instanceFile(id, "ops.json")); err == nil {
		t.Error("no debió ejecutarse nada")
	}
	// Una no peligrosa admite no confirmar, pero si confirma debe coincidir.
	if r := oper.run(409, base, "time", `{"when":"day"}`, "time set night"); r.code() != "command_mismatch" {
		t.Error(r.body)
	}
	var out runView
	oper.run(200, base, "time", `{"when":"day"}`, "").into(t, &out)
	if out.Command != "time set day" || !slices.Equal(out.Output, []string{"[10:00:02 INFO]: Set the time to 1000"}) {
		t.Errorf("%+v", out)
	}
	oper.run(200, base, "op", `{"player":"Amigo"}`, "op Amigo").into(t, &out)
	if out.Command != "op Amigo" || len(out.Output) != 1 || !strings.Contains(out.Output[0], "Made Amigo a server operator") {
		t.Errorf("%+v", out)
	}
	if pl := adm.players(base); !slices.Equal(pl.Ops, []string{"Amigo"}) || len(pl.OpLevels) != 1 || pl.OpLevels[0].Level != 4 {
		t.Errorf("%+v", pl)
	}

	// Un operador no cambia la configuración de la instancia; un administrador sí.
	oper.want(403, "POST", base+"/minecraft/actions/run", `{"action":"set_ram","params":{"mb":3072},"command":"memoria del juego: 3072 MB"}`)
	// La acción que cambia lo guardado exige la instancia apagada.
	adm.run(409, base, "set_ram", `{"mb":3072}`, "memoria del juego: 3072 MB")

	if r := adm.audit(); !strings.Contains(r.body, `"minecraft.action"`) || !strings.Contains(r.body, "op Amigo") {
		t.Errorf("las acciones deben quedar en la auditoría: %s", r.body)
	}
}

func (h *harness) instanceFile(id, name string) string {
	v, _ := h.api.Manager.Get(id)
	return v.Dir() + string(os.PathSeparator) + name
}

func TestMinecraftPlayersFromDiskAndConsole(t *testing.T) {
	h := setup(t, "")
	h.startDoctor(time.Hour)
	adm := h.admin()
	id := adm.minecraft()
	base := adm.running(id)

	if pl := adm.players(base); len(pl.Online) != 0 || len(pl.Ops)+len(pl.Banned)+len(pl.Whitelist) != 0 || pl.Count.Source != "console" ||
		pl.Online == nil || pl.Banned == nil || pl.History == nil || pl.Problems == nil {
		t.Errorf("%+v", pl)
	}
	adm.run(200, base, "ban", `{"player":"Tramposo","reason":"Trampas"}`, "ban Tramposo Trampas")
	adm.run(200, base, "whitelist_add", `{"player":".Gamer_1"}`, "")
	var pv previewView
	adm.want(200, "POST", base+"/minecraft/actions/preview", `{"action":"whitelist_add","params":{"player":".Gamer_1"}}`).into(t, &pv)
	if !strings.Contains(pv.Warning, "fwhitelist") {
		t.Errorf("Bedrock debe avisar de lo pendiente: %+v", pv)
	}
	// Entradas y salidas, también con un chat de jugador que imita una entrada.
	adm.run(200, base, "say", `{"message":"emit-join"}`, "")
	adm.run(200, base, "say", `{"message":"Otro joined the game"}`, "")
	// Quién está sale de la consola y desde cuándo, del seguimiento: cada uno lee la línea por su lado.
	var pl playersView
	deadline := time.Now().Add(patience)
	for {
		pl = adm.players(base)
		if len(pl.Online) == 1 && pl.Online[0].Name == "Amigo" && pl.Online[0].Since != nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(pl.Online) != 1 || pl.Online[0].Since == nil || pl.Count.Online != 1 || pl.Count.Source != "console" {
		t.Fatalf("%+v", pl)
	}
	if len(pl.Banned) != 1 || pl.Banned[0] != (banView{"Tramposo", "Trampas", pl.Banned[0].At}) || pl.Banned[0].At == nil {
		t.Errorf("%+v", pl.Banned)
	}
	if !slices.Equal(pl.Whitelist, []string{".Gamer_1"}) {
		t.Errorf("%+v", pl.Whitelist)
	}
	adm.run(200, base, "say", `{"message":"emit-leave"}`, "")
	for deadline = time.Now().Add(patience); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if pl = adm.players(base); len(pl.Online) == 0 && len(pl.History) == 1 && pl.History[0].Sessions[0].Left != nil {
			break
		}
	}
	if len(pl.Online) != 0 || len(pl.History) != 1 || pl.History[0].Name != "Amigo" || pl.History[0].Sessions[0].Left == nil {
		t.Errorf("%+v", pl)
	}
	// Los archivos son entrada no confiable.
	for name, text := range map[string]string{"ops.json": `[{"name":"@a","level":4},{"name":"Bien","level":9}]`, "usercache.json": "no es json"} {
		if err := os.WriteFile(h.instanceFile(id, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pl = adm.players(base)
	if !slices.Equal(pl.Ops, []string{"Bien"}) || pl.OpLevels[0].Level != 4 || !slices.Equal(pl.Problems, []string{"usercache.json"}) {
		t.Errorf("%+v", pl)
	}
	adm.want(404, "GET", "/api/instances/noexiste00/minecraft/players", "")
}

func TestMinecraftIncidentsAndDismiss(t *testing.T) {
	h := setup(t, "")
	h.startDoctor(time.Hour)
	adm := h.admin()
	id := adm.minecraft()
	oper := h.member(adm, "opera", store.LevelOperator)
	viewer := h.member(adm, "mira", store.LevelViewer)
	base := adm.running(id)

	// Un anuncio y un chat con el texto de un error no crean incidentes.
	adm.run(200, base, "say", `{"message":"**** FAILED TO BIND TO PORT!"}`, "")
	adm.run(200, base, "say", `{"message":"java.lang.OutOfMemoryError: Java heap space"}`, "")
	adm.run(200, base, "say", `{"message":"emit-port-error"}`, "")
	in := adm.incident(base, "port")
	if len(adm.incidents(base).Incidents) != 1 {
		t.Fatalf("solo la línea real del servidor cuenta: %+v", adm.incidents(base).Incidents)
	}
	if in.Severity != doctor.Bad || in.Count != 2 || in.Title == "" || in.Hint == "" || in.Source != doctor.SourceConsole || len(in.Examples) != 2 {
		t.Errorf("%+v", in)
	}
	// El arreglo es solo una propuesta del catálogo, con el comando exacto, y no cambia nada.
	if len(in.Fixes) != 1 || in.Fixes[0].Action != "set_port" || in.Fixes[0].Command != fmt.Sprintf("puerto del juego: %d", h.port+1) || in.Fixes[0].Available || !in.Fixes[0].Admin {
		t.Errorf("%+v", in.Fixes)
	}
	var v instance.View
	adm.want(200, "GET", base, "").into(t, &v)
	if v.Ports[0].Port != h.port {
		t.Error("el doctor no aplica arreglos")
	}
	if st := adm.incidents(base).AutoRestart; st.Enabled || st.Max != 3 || st.WindowSeconds != 1800 {
		t.Errorf("%+v", st)
	}
	viewer.want(403, "POST", base+"/minecraft/incidents/"+in.ID+"/dismiss", "")
	oper.want(204, "POST", base+"/minecraft/incidents/"+in.ID+"/dismiss", "")
	if len(adm.incidents(base).Incidents) != 0 {
		t.Error("descartado no debe verse")
	}
	adm.want(404, "POST", base+"/minecraft/incidents/"+in.ID+"/dismiss", "")
	adm.run(200, base, "say", `{"message":"emit-port-error"}`, "")
	if got := adm.incident(base, "port"); got.Count != 2 { // las dos líneas de un mismo aviso
		t.Errorf("tras descartarlo vuelve a contar de cero: %+v", got)
	}
	if r := adm.audit(); !strings.Contains(r.body, `"minecraft.incident.dismiss"`) {
		t.Error("descartar queda en la auditoría")
	}
	adm.want(404, "GET", "/api/instances/noexiste00/minecraft/incidents", "")
}

func TestMinecraftAutoRestartRoles(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id
	oper := h.member(adm, "opera", store.LevelOperator)
	oper.want(403, "PUT", base+"/minecraft/autorestart", `{"enabled":true}`)
	adm.want(400, "PUT", base+"/minecraft/autorestart", `{}`)
	adm.want(400, "PUT", base+"/minecraft/autorestart", `{"enabled":"si"}`)
	var st doctor.AutoRestartStatus
	adm.want(200, "PUT", base+"/minecraft/autorestart", `{"enabled":true}`).into(t, &st)
	if !st.Enabled || st.GaveUp {
		t.Errorf("%+v", st)
	}
	if inc := oper.incidents(base); !inc.AutoRestart.Enabled {
		t.Errorf("%+v", inc)
	}
	adm.want(200, "PUT", base+"/minecraft/autorestart", `{"enabled":false}`).into(t, &st)
	if st.Enabled {
		t.Error("debía apagarse")
	}
	if r := adm.audit(); !strings.Contains(r.body, `"minecraft.autorestart"`) {
		t.Error("cambiarlo queda en la auditoría")
	}
}

func TestMinecraftAutoRestartRestartsACrashedServer(t *testing.T) {
	h := setup(t, "")
	h.startDoctor(300 * time.Millisecond)
	adm := h.admin()
	id := adm.minecraft()
	base := adm.running(id)
	adm.want(200, "PUT", base+"/minecraft/autorestart", `{"enabled":true}`)
	// El servidor se cae solo (sale con un código de error): Colmena lo ve y lo vuelve a encender.
	adm.run(200, base, "say", `{"message":"crash-now"}`, "")
	crashed := adm.incident(base, "crashed")
	if crashed.Severity != doctor.Bad || !strings.Contains(crashed.Detail, "código 3") {
		t.Errorf("%+v", crashed)
	}
	adm.incident(base, "autorestart")
	adm.state(id, instance.StateRunning)
	if r := adm.audit(); !strings.Contains(r.body, `"minecraft.autorestart"`) || !strings.Contains(r.body, "intento 1 de 3") {
		t.Errorf("el intento queda en la auditoría: %s", r.body)
	}
}

func TestMinecraftSettingActions(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := "/api/instances/" + id
	adm.run(200, base, "set_ram", `{"mb":3072}`, "")
	adm.run(200, base, "set_port", `{"port":25999}`, "")
	adm.run(409, base, "accept_eula", `{}`, "")
	adm.run(200, base, "accept_eula", `{}`, "aceptar el EULA de Minecraft (https://aka.ms/MinecraftEULA)")
	var v instance.View
	adm.want(200, "GET", base, "").into(t, &v)
	if v.Variables["ram_mb"] != float64(3072) || v.Ports[0].Port != 25999 || v.Variables["eula_accepted"] != true {
		t.Errorf("%+v %+v", v.Variables, v.Ports)
	}
	adm.run(200, base, "view_distance", `{"n":"8"}`, "view-distance=8")
	data, err := os.ReadFile(h.instanceFile(id, "server.properties"))
	if err != nil || !strings.Contains(string(data), "view-distance=8") {
		t.Errorf("%v %s", err, data)
	}
	adm.run(400, base, "view_distance", `{"n":1}`, "")
	adm.run(400, base, "set_port", `{"port":80}`, "")
	// Con la instancia encendida, lo que exige apagarla da un 409 claro.
	adm.running(id)
	if r := adm.run(409, base, "set_ram", `{"mb":4096}`, ""); r.code() != "conflict" {
		t.Error(r.body)
	}
	// Apagarla desde el catálogo: peligrosa, con confirmación.
	adm.run(409, base, "stop", `{}`, "")
	adm.run(200, base, "stop", `{}`, "stop")
	adm.state(id, instance.StateStopped)
	adm.run(200, base, "start", `{}`, "")
	adm.state(id, instance.StateRunning)
}

func TestMinecraftPlayersRoutesAreOnlyForMinecraft(t *testing.T) {
	h := setup(t, "")
	c := h.admin()
	id := c.instance()
	base := "/api/instances/" + id + "/minecraft/"
	for _, r := range [][3]string{
		{"GET", "players", ""}, {"GET", "actions", ""}, {"POST", "actions/preview", `{"action":"save","params":{}}`},
		{"POST", "actions/run", `{"action":"save","params":{}}`}, {"PUT", "actions/preferences", `{}`}, {"GET", "incidents", ""},
		{"POST", "incidents/x/dismiss", ""}, {"PUT", "autorestart", `{"enabled":true}`},
	} {
		if got := c.do(r[0], base+r[1], r[2]); got.status != http.StatusNotFound {
			t.Errorf("%s %s = %d %s", r[0], r[1], got.status, got.body)
		}
	}
}

// El comando que se escribe en la consola es el del catálogo, palabra por palabra, también con
// nombres que intentan colar otra orden.
func TestMinecraftRunNeverSendsAnythingButTheCatalog(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.minecraft()
	base := adm.running(id)
	inst, _ := h.api.Manager.Get(id)
	events, sub := inst.Subscribe(500)
	_ = events
	defer sub.Cancel()
	hostile := []string{"@a", "Amigo;stop", "Amigo\\nop x", "Amigo op", "%s", "Amigo\u202e", "../x", "a\u0000b", "ñ", "x" + strings.Repeat("a", 20)}
	for _, name := range hostile {
		body, _ := json.Marshal(map[string]any{"action": "op", "params": map[string]string{"player": name}, "command": "op " + name})
		if r := adm.do("POST", base+"/minecraft/actions/run", string(body)); r.status != 400 {
			t.Errorf("%q = %d %s", name, r.status, r.body)
		}
	}
	for _, name := range []string{"Amigo", ".Gamer_1"} {
		adm.run(200, base, "pardon", fmt.Sprintf(`{"player":%q}`, name), "")
	}
	var sent []string
	deadline := time.After(2 * time.Second)
collect:
	for {
		select {
		case e, ok := <-sub.C:
			if !ok {
				break collect
			}
			if e.Line != nil && e.Level == "command" {
				sent = append(sent, e.Text)
			}
			if len(sent) == 2 {
				break collect
			}
		case <-deadline:
			break collect
		}
	}
	if !slices.Equal(sent, []string{"pardon Amigo", "pardon .Gamer_1"}) {
		t.Errorf("a la consola solo debe llegar lo del catálogo: %q", sent)
	}
}

func TestPlayitAddressPort(t *testing.T) {
	for address, want := range map[string]bool{
		"a.playit.gg": true, "a.playit.gg:1": true, "a.playit.gg:65535": true,
		"a.playit.gg:0": false, "a.playit.gg:65536": false, "a.playit.gg:99999": false,
	} {
		if validAddress(address) != want {
			t.Errorf("%s: se esperaba %v", address, want)
		}
	}
}
