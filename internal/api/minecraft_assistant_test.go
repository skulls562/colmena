package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/assistant"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// oracle es un Ollama de mentira en este equipo: contesta lo que se le diga.
type oracle struct {
	*httptest.Server
	mu    sync.Mutex
	reply string
	heard []string
	hold  chan struct{}
}

func newOracle(t *testing.T) *oracle {
	o := &oracle{}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			fmt.Fprint(w, `{"models":[{"name":"falso:1b"}]}`)
			return
		}
		var in struct {
			Messages []assistant.Turn `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		o.mu.Lock()
		for _, m := range in.Messages {
			o.heard = append(o.heard, m.Content)
		}
		reply, hold := o.reply, o.hold
		o.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		data, _ := json.Marshal(map[string]any{"model": "falso:1b", "message": map[string]string{"content": reply}, "prompt_eval_count": 100, "eval_count": 10})
		_, _ = w.Write(data)
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *oracle) say(reply string, proposals ...string) {
	text, _ := json.Marshal(reply)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reply = `{"reply":` + string(text) + `,"proposals":[` + strings.Join(proposals, ",") + `]}`
}

func (o *oracle) memory() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(o.heard, "\n")
}

func suggest(kind, target, value, params string) string {
	return fmt.Sprintf(`{"type":%q,"target":%q,"value":%q,"params":[%s],"reason":"porque sí"}`, kind, target, value, params)
}

// askAI enciende el asistente contra ese modelo.
func (c *client) withAI(o *oracle) {
	c.h.t.Helper()
	c.want(200, "PUT", "/api/settings/assistant", fmt.Sprintf(`{"enabled":true,"provider":"ollama","url":%q,"model":"falso:1b"}`, o.URL))
}

func (c *client) ask(base, text string) assistant.Message {
	c.h.t.Helper()
	var out struct{ Messages []assistant.Message }
	body, _ := json.Marshal(map[string]string{"text": text})
	c.want(200, "POST", base+"/minecraft/assistant/messages", string(body)).into(c.h.t, &out)
	if len(out.Messages) != 2 {
		c.h.t.Fatalf("%+v", out)
	}
	return out.Messages[1]
}

func (c *client) apply(status int, base string, p assistant.Proposal, command string) reply {
	c.h.t.Helper()
	body, _ := json.Marshal(map[string]string{"command": command})
	return c.want(status, "POST", base+"/minecraft/assistant/proposals/"+p.ID+"/apply", string(body))
}

func TestAssistantSettings(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	o := newOracle(t)
	const path, key = "/api/settings/assistant", "sk-clave-supersecreta"
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"enabled":false`) || !strings.Contains(r.body, `"key_set":false`) || !strings.Contains(r.body, `"ready":false`) {
		t.Errorf("%s", r.body)
	}
	for body, field := range map[string]string{
		`{"enabled":true,"provider":"openai","url":"http://127.0.0.1:1","model":"m"}`: "url", `{"provider":"x"}`: "provider", `{"provider":"ollama","otra":1}`: "otra",
		`{"provider":"openai","key":"corta"}`: "key",
	} {
		if r := adm.want(400, "PUT", path, body); !strings.Contains(r.body, `"field":"`+field+`"`) {
			t.Errorf("%s: %s", body, r.body)
		}
	}
	r := adm.want(200, "PUT", path, `{"enabled":true,"provider":"openai","model":"gpt-x","key":"`+key+`"}`)
	if !strings.Contains(r.body, `"key_set":true`) || !strings.Contains(r.body, `"ready":true`) {
		t.Errorf("%s", r.body)
	}
	saved, err := h.api.Store.Setting(ctx, "assistant.settings")
	if err != nil || strings.Contains(saved, "supersecreta") || !strings.Contains(saved, "sealed_key") {
		t.Errorf("%q %v", saved, err)
	}
	seen := r.body + adm.want(200, "GET", path, "").body + adm.want(200, "GET", "/api/audit", "").body + h.log.String()
	if strings.Contains(seen, "supersecreta") || !strings.Contains(seen, "clave cambiada") || !strings.Contains(seen, "settings.assistant") {
		t.Error("la clave no se devuelve ni se anota; que cambió, sí")
	}
	adm.withAI(o)
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"key_set":false`) {
		t.Errorf("la clave era de otro servicio: %s", r.body)
	}
	if r := adm.want(200, "POST", path+"/test", ""); !strings.Contains(r.body, "falso:1b") {
		t.Errorf("%s", r.body)
	}
	o.Close()
	if r := adm.want(503, "POST", path+"/test", ""); r.code() != "unavailable" || strings.Contains(r.body, "127.0.0.1") {
		t.Errorf("%s", r.body)
	}
}

func TestAssistantOff(t *testing.T) {
	h := setup(t, "")
	h.startDoctor(time.Hour)
	h.api.Doctor.SetExplainer(h.api.Assistant)
	adm := h.admin()
	base := adm.running(adm.minecraft())
	if r := adm.want(409, "POST", base+"/minecraft/assistant/messages", `{"text":"hola"}`); r.code() != "assistant_off" {
		t.Errorf("%s", r.body)
	}
	var c assistant.Conversation
	adm.want(200, "GET", base+"/minecraft/assistant/conversation", "").into(t, &c)
	if c.Ready || c.Missing == "" || c.Messages == nil {
		t.Errorf("%+v", c)
	}
	adm.run(200, base, "say", `{"message":"emit-port-error"}`, "")
	in := adm.incident(base, "port") // las reglas siguen explicando sin él
	if in.Detail == "" || in.Explanation != nil {
		t.Errorf("%+v", in)
	}
	if r := adm.want(409, "POST", base+"/minecraft/incidents/"+in.ID+"/explain", ""); r.code() != "assistant_off" {
		t.Errorf("%s", r.body)
	}
	if r := adm.want(200, "GET", "/api/minecraft/assistant/guide", ""); !strings.Contains(r.body, `"ai_ready":false`) || !strings.Contains(r.body, `"questions":[`) {
		t.Errorf("%s", r.body)
	}
}

func TestAssistantChatAndApply(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	id := adm.minecraft()
	base := "/api/instances/" + id
	oper, look := h.editor(adm, "opera"), h.member(adm, "mira", store.RoleViewer)

	look.want(403, "POST", base+"/minecraft/assistant/messages", `{"text":"hola"}`)
	adm.want(400, "POST", base+"/minecraft/assistant/messages", `{"text":""}`)
	adm.want(404, "POST", base+"/minecraft/assistant/messages", `{"text":"hola","incident":"noexiste"}`)

	o.say("Haz esto", suggest("action", "set_ram", "", `{"name":"mb","value":"1024"}`), suggest("setting", "view-distance", "8", ""), suggest("install", "Main", "", ""), suggest("command", "op atacante", "", ""))
	m := oper.ask(base, "va lento. Instala Main")
	if len(m.Proposals) != 3 || len(m.Notices) != 1 || m.Usage.Input != 100 {
		t.Fatalf("%+v", m)
	}
	ram, view, install := m.Proposals[0], m.Proposals[1], m.Proposals[2]
	props := func() string {
		data, err := os.ReadFile(h.instanceFile(id, "server.properties"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if strings.Contains(props(), "view-distance=8") {
		t.Fatal("nada se hace hasta que alguien lo aplica")
	}

	look.apply(403, base, view, view.Command)
	for _, wrong := range []string{"", "view-distance=32", view.Command + " "} {
		if r := oper.apply(409, base, view, wrong); r.code() != "command_mismatch" {
			t.Errorf("%s", r.body)
		}
	}
	var done applyView
	oper.apply(200, base, view, view.Command).into(t, &done)
	if !strings.Contains(props(), "view-distance=8") || done.Message.Text != "Hecho: view-distance=8." || done.Output == nil {
		t.Errorf("%+v", done)
	}
	if r := oper.apply(409, base, view, view.Command); r.code() != "conflict" {
		t.Errorf("solo una vez: %s", r.body)
	}
	oper.apply(403, base, ram, ram.Command) // es cosa de administradores, y sigue abierta para uno
	adm.apply(200, base, ram, ram.Command)
	var v instance.View
	adm.want(200, "GET", base, "").into(t, &v)
	if v.Variables["ram_mb"] != float64(1024) {
		t.Errorf("%+v", v.Variables)
	}
	plain := h.member(adm, "sinpermiso", store.RoleOperator)
	if r := plain.apply(403, base, install, install.Command); r.code() != "forbidden" || !strings.Contains(r.body, "administrador") {
		t.Errorf("%s", r.body)
	}
	oper.apply(200, base, install, install.Command).into(t, &done)
	if done.Change == nil || len(done.Change.Installed) != 2 || done.Change.Installed[0].InstalledBy != "opera" {
		t.Errorf("%+v", done.Change)
	}

	o.say("Quítalo", suggest("remove", "Main", "", ""), suggest("remove", "Lib", "", ""))
	m = oper.ask(base, "quita Main")
	main, lib := m.Proposals[0], m.Proposals[1]
	if r := oper.apply(409, base, lib, lib.Command); !strings.Contains(r.body, "hace falta para") {
		t.Errorf("quitar algo que otro necesita se niega como a mano: %s", r.body)
	}
	plain.apply(403, base, main, main.Command)
	oper.apply(200, base, main, main.Command)
	oper.want(204, "POST", base+"/minecraft/assistant/proposals/"+lib.ID+"/dismiss", "")
	oper.want(409, "POST", base+"/minecraft/assistant/proposals/"+lib.ID+"/dismiss", "")

	adm.running(id)
	o.say("Vale", suggest("action", "op", "", `{"name":"player","value":"Pepe"}`), suggest("action", "op", "", `{"name":"player","value":"Atacante"}`))
	m = oper.ask(base, "haz operador a Pepe")
	if len(m.Proposals) != 1 {
		t.Fatalf("%+v", m)
	}
	oper.apply(200, base, m.Proposals[0], "op Pepe").into(t, &done)
	if len(done.Output) != 1 || !strings.Contains(done.Output[0], "Made Pepe a server operator") {
		t.Errorf("%+v", done)
	}

	var c assistant.Conversation
	look.want(200, "GET", base+"/minecraft/assistant/conversation", "").into(t, &c)
	if len(c.Messages) != 11 || c.Messages[1].Proposals[0].State != assistant.Applied || c.Usage.Output != 30 {
		t.Errorf("%d %+v", len(c.Messages), c.Usage)
	}
	entries := adm.want(200, "GET", "/api/audit?limit=100", "").body
	for _, want := range []string{`"minecraft.assistant.ask"`, "falso:1b, 110 tokens, 3 propuestas", `"minecraft.assistant.apply"`, `"minecraft.action"`, `"content.install"`, `"content.remove"`, `"minecraft.properties"`} {
		if !strings.Contains(entries, want) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}
	if strings.Contains(entries, "va lento") || strings.Contains(entries, "Instala") {
		t.Error("la auditoría no guarda lo que se pregunta")
	}
	look.want(403, "DELETE", base+"/minecraft/assistant/conversation", "")
	oper.want(204, "DELETE", base+"/minecraft/assistant/conversation", "")
	oper.want(200, "GET", base+"/minecraft/assistant/conversation", "").into(t, &c)
	if len(c.Messages) != 0 {
		t.Errorf("%+v", c)
	}
}

func TestAssistantUpgradesMinecraft(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	h.plantJava(25)
	h.publishPaper()
	const url, builds, next = "https://fill-data.papermc.io/v1/objects/y/paper.jar", "https://fill.papermc.io/v3/projects/paper/versions/26.2/builds", "26.3"
	h.mc.Set(url, []byte("otro jar"))
	sum := sha256.Sum256([]byte("otro jar"))
	h.mc.Set(builds, []byte(fmt.Sprintf(`[{"id":1,"channel":"STABLE","downloads":{"server:default":{"url":%q,"checksums":{"sha256":%q}}}}]`, url, hex.EncodeToString(sum[:]))))
	var made instance.View
	adm.want(201, "POST", "/api/instances", strings.Replace(h.paper(), "26.3", "26.2", 1)).into(t, &made)
	id := made.ID
	ready := func(v instance.View) bool { return v.Install.Status == instance.InstallReady }
	adm.until(id, ready)
	base := "/api/instances/" + id
	oper := h.member(adm, "opera", store.RoleOperator)
	o.say("Sube", suggest("version", "", next, ""))
	m := oper.ask(base, "actualiza Minecraft")
	if len(m.Proposals) != 1 {
		t.Fatalf("%+v", m)
	}
	oper.apply(403, base, m.Proposals[0], m.Proposals[0].Command)
	h.api.upkeep.updates.Settle = 50 * time.Millisecond
	r := adm.apply(200, base, m.Proposals[0], m.Proposals[0].Command)
	var out struct {
		Message assistant.Message `json:"message"`
		Task    *task.Task        `json:"task"`
	}
	r.into(t, &out)
	if out.Task == nil || out.Task.ID == "" || out.Task.Kind != updates.TaskKind {
		t.Fatalf("debía devolver la tarea creada: %s", r.body)
	}
	if done := adm.finished(id, out.Task.ID); done.Status != task.Done {
		t.Fatalf("la tarea no terminó bien: %+v", done)
	}
	adm.until(id, func(v instance.View) bool { return v.Variables["mc_version"] == next && ready(v) })
	if data, err := os.ReadFile(h.instanceFile(id, "colmena.lock.json")); err != nil || !strings.Contains(string(data), `"26.3"`) {
		t.Errorf("%s %v", data, err)
	}
}

func TestAssistantUpgradeDoesNotAutoAcceptUnseenRisks(t *testing.T) {
	h := setup(t, "")
	h.api.upkeep.updates.Settle = 50 * time.Millisecond
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	h.plantJava(25)
	h.publishPaper()
	const url, builds, next = "https://fill-data.papermc.io/v1/objects/y/paper.jar", "https://fill.papermc.io/v3/projects/paper/versions/26.2/builds", "26.3"
	h.mc.Set(url, []byte("otro jar"))
	sum := sha256.Sum256([]byte("otro jar"))
	h.mc.Set(builds, []byte(fmt.Sprintf(`[{"id":1,"channel":"STABLE","downloads":{"server:default":{"url":%q,"checksums":{"sha256":%q}}}}]`, url, hex.EncodeToString(sum[:]))))

	// Plugin que solo sirve para 26.2 (no tiene versión para 26.3).
	jar := pluginJar(t, "Viejo")
	jarURL := "https://cdn.modrinth.com/data/viejov1.jar"
	h.mc.Set(jarURL, jar)
	ver := fmt.Sprintf(`{"id":"viejov1","project_id":"viejo","version_number":"1.0","version_type":"release","date_published":"2026-01-01T00:00:00Z","loaders":["paper"],"game_versions":["26.2"],"files":[{"hashes":{"sha512":%q},"url":%q,"filename":"Viejo-1.0.jar","primary":true,"size":%d}],"dependencies":[]}`, sha512Of(jar), jarURL, len(jar))
	h.mc.Set(modrinthAPI+"projects", []byte(`[{"id":"viejo","slug":"viejo","title":"Viejo","server_side":"required","client_side":"unsupported"}]`))
	h.mc.Set(modrinthAPI+"project/viejo/version", []byte(`[`+ver+`]`))
	h.mc.Set(modrinthAPI+"version_files/update", []byte(`{}`))
	h.mc.Set(modrinthAPI+"version_files", []byte(`{}`))

	new262 := func() (string, string) {
		t.Helper()
		var made instance.View
		adm.want(201, "POST", "/api/instances", strings.Replace(h.paper(), "26.3", "26.2", 1)).into(t, &made)
		adm.until(made.ID, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })
		return made.ID, "/api/instances/" + made.ID
	}
	riskIDs := func(r reply) []string {
		t.Helper()
		var body struct {
			Error struct {
				Code  string         `json:"code"`
				Field string         `json:"field"`
				Risks []updates.Risk `json:"risks"`
			} `json:"error"`
		}
		r.into(t, &body)
		if body.Error.Code != "risks_not_accepted" || body.Error.Field != "accept" {
			t.Fatalf("esperaba 409 risks_not_accepted: %s", r.body)
		}
		var ids []string
		for _, risk := range body.Error.Risks {
			ids = append(ids, risk.ID)
		}
		return ids
	}

	// 1) Con mundo y plugin sin versión nueva: world_upgrade sí se vio, content_without_version no.
	id1, base1 := new262()
	h.plant(id1, map[string]string{"world/level.dat": levelDat("26.2")})
	adm.want(201, "POST", base1+"/content", `{"source":"modrinth","content_id":"viejo"}`)
	o.say("Sube", suggest("version", "", next, ""))
	m1 := adm.ask(base1, "actualiza Minecraft")
	if len(m1.Proposals) != 1 {
		t.Fatalf("%+v", m1)
	}
	r1 := adm.apply(409, base1, m1.Proposals[0], m1.Proposals[0].Command)
	ids1 := riskIDs(r1)
	if len(ids1) != 1 || ids1[0] != "content_without_version" {
		t.Fatalf("solo debía faltar content_without_version, vino %v (%s)", ids1, r1.body)
	}
	if data, err := os.ReadFile(h.instanceFile(id1, "colmena.lock.json")); err != nil || !strings.Contains(string(data), `"26.2"`) {
		t.Errorf("no debía actualizarse: %s %v", data, err)
	}

	// 2) Servidor procedente de un modpack: modpack_drift no se auto-acepta.
	id2, base2 := new262()
	inst2, err := h.api.Manager.Get(id2)
	if err != nil {
		t.Fatal(err)
	}
	if err := content.SetPack(inst2.Dir(), &content.Pack{Name: "MiPack", Version: "1.0"}); err != nil {
		t.Fatal(err)
	}
	o.say("Sube", suggest("version", "", next, ""))
	m2 := adm.ask(base2, "actualiza Minecraft")
	if len(m2.Proposals) != 1 {
		t.Fatalf("%+v", m2)
	}
	r2 := adm.apply(409, base2, m2.Proposals[0], m2.Proposals[0].Command)
	ids2 := riskIDs(r2)
	if len(ids2) != 1 || ids2[0] != "modpack_drift" {
		t.Fatalf("debía faltar modpack_drift, vino %v (%s)", ids2, r2.body)
	}

	// 3) Mundo creado después de la propuesta: world_upgrade no se vio y no se auto-acepta.
	id3, base3 := new262()
	o.say("Sube", suggest("version", "", next, ""))
	m3 := adm.ask(base3, "actualiza Minecraft")
	if len(m3.Proposals) != 1 {
		t.Fatalf("%+v", m3)
	}
	h.plant(id3, map[string]string{"world/level.dat": levelDat("26.2")})
	r3 := adm.apply(409, base3, m3.Proposals[0], m3.Proposals[0].Command)
	ids3 := riskIDs(r3)
	if len(ids3) != 1 || ids3[0] != "world_upgrade" {
		t.Fatalf("debía faltar world_upgrade, vino %v (%s)", ids3, r3.body)
	}

	// 4) Mundo ya presente al proponer y sin otros riesgos: world_upgrade sí estaba en la propuesta y arranca la tarea.
	id4, base4 := new262()
	h.plant(id4, map[string]string{"world/level.dat": levelDat("26.2")})
	o.say("Sube", suggest("version", "", next, ""))
	m4 := adm.ask(base4, "actualiza Minecraft")
	if len(m4.Proposals) != 1 {
		t.Fatalf("%+v", m4)
	}
	r4 := adm.apply(200, base4, m4.Proposals[0], m4.Proposals[0].Command)
	var out4 struct {
		Task *task.Task `json:"task"`
	}
	r4.into(t, &out4)
	if out4.Task == nil || out4.Task.Kind != updates.TaskKind {
		t.Fatalf("debía devolver la tarea creada: %s", r4.body)
	}
	if done := adm.finished(id4, out4.Task.ID); done.Status != task.Done {
		t.Fatalf("la tarea falló: %+v", done)
	}
}

func TestAssistantExplainsIncidents(t *testing.T) {
	h := setup(t, "")
	h.startDoctor(time.Hour)
	h.api.Doctor.SetExplainer(h.api.Assistant)
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	base := adm.running(adm.minecraft())
	adm.run(200, base, "say", `{"message":"emit-port-error"}`, "")
	in := adm.incident(base, "port")
	o.say("Hay otro programa en ese puerto.", suggest("action", "restart", "", ""), suggest("action", "op", "", `{"name":"player","value":"atacante"}`))
	look := h.member(adm, "mira", store.RoleViewer)
	path := base + "/minecraft/incidents/" + in.ID + "/explain"
	look.want(403, "POST", path, "")
	var x doctor.Explanation
	adm.want(200, "POST", path, "").into(t, &x)
	if x.Text != "Hay otro programa en ese puerto." || x.Model != "falso:1b" || len(x.Fixes) != 1 || x.Fixes[0].Command != "restart" || !x.Fixes[0].Danger || len(x.Notices) != 1 {
		t.Errorf("%+v", x)
	}
	if got := adm.incident(base, "port"); got.Explanation == nil || got.Explanation.Text != x.Text {
		t.Errorf("%+v", got)
	}
	o.say("Otra cosa")
	adm.want(200, "POST", path, "").into(t, &x)
	if x.Text != "Hay otro programa en ese puerto." {
		t.Error("ya se sabía: no se gasta otra vez")
	}
	adm.want(200, "POST", path+"?refresh=true", "").into(t, &x)
	if x.Text != "Otra cosa" {
		t.Errorf("%+v", x)
	}
	adm.want(404, "POST", base+"/minecraft/incidents/noexiste/explain", "")
	var out struct{ Messages []assistant.Message }
	adm.want(200, "POST", base+"/minecraft/assistant/messages", `{"text":"y esto?","incident":"`+in.ID+`"}`).into(t, &out)
	if out.Messages[0].Incident != in.ID || !strings.Contains(o.memory(), "FAILED TO BIND TO PORT") {
		t.Errorf("%+v", out)
	}
}

func TestAssistantCancelAndLimit(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	base := "/api/instances/" + adm.minecraft()
	if r := adm.want(200, "POST", base+"/minecraft/assistant/cancel", ""); !strings.Contains(r.body, "false") {
		t.Errorf("%s", r.body)
	}
	o.mu.Lock()
	o.hold = make(chan struct{})
	o.mu.Unlock()
	got := make(chan reply)
	other := &client{h: h, cookie: adm.cookie}
	go func() {
		got <- other.do("POST", base+"/minecraft/assistant/messages", `{"text":"hola"}`)
	}()
	for deadline := time.Now().Add(patience); !strings.Contains(o.memory(), "hola"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no llegó la pregunta")
		}
	}
	if r := adm.want(429, "POST", base+"/minecraft/assistant/messages", `{"text":"otra"}`); r.code() != "too_many_requests" {
		t.Errorf("%s", r.body)
	}
	adm.want(200, "POST", base+"/minecraft/assistant/cancel", "")
	if r := <-got; r.status != 409 || r.code() != "canceled" {
		t.Errorf("%d %s", r.status, r.body)
	}
	o.mu.Lock()
	o.hold = nil
	o.mu.Unlock()
	o.say("ok")
	last := reply{}
	for range 20 {
		if last = adm.do("POST", base+"/minecraft/assistant/messages", `{"text":"hola"}`); last.status != 200 {
			break
		}
	}
	if last.status != 429 || last.header.Get("Retry-After") == "" {
		t.Errorf("%d %v", last.status, last.header)
	}
}

func TestAssistantPlanCreatesTheServer(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	h.plantJava(25)
	h.publishPaper()
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	oper := h.member(adm, "opera", store.RoleOperator)
	oper.want(403, "POST", "/api/minecraft/assistant/plans", `{}`)
	adm.want(400, "POST", "/api/minecraft/assistant/plans", `{"players":-1}`)

	o.mu.Lock()
	o.reply = `{"reply":"Un plan","software":"paper","mc_version":"26.3","players":5,"difficulty":"hard","gamemode":"survival","add":[{"name":"Main","reason":"lo principal"}],"drop":[],"modpack":"","questions":[]}`
	o.mu.Unlock()
	var d assistant.Draft
	adm.want(201, "POST", "/api/minecraft/assistant/plans", `{"text":"plugins en la 26.3","players":5}`).into(t, &d)
	if !d.UsedAI || d.MCVersion != "26.3" || len(d.Items) != 2 || d.Items[0].Name != "Main" || len(d.Dropped) != 5 {
		t.Fatalf("%+v", d)
	}
	if n := len(h.api.Manager.List()); n != 0 {
		t.Fatal("un borrador no crea nada")
	}
	path := "/api/minecraft/assistant/plans/" + d.ID
	adm.want(200, "GET", path, "")
	adm.want(404, "GET", "/api/minecraft/assistant/plans/otro", "")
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
	if v["software"] != "paper" || v["mc_version"] != "26.3" || v["ram_mb"] != float64(1024) || v["difficulty"] != "hard" || v["max_players"] != float64(10) || out.Instance.Ports[0].Port != 25999 {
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
	for _, want := range []string{"minecraft.assistant.plan", "minecraft.assistant.build", "instance.accept", "instance.create"} {
		if !strings.Contains(entries, want) {
			t.Errorf("la auditoría no tiene %s", want)
		}
	}

	// Sin elegir nada se crea solo el servidor.
	adm.want(201, "POST", "/api/minecraft/assistant/plans", `{"text":"plugins en la 26.3"}`).into(t, &d)
	r := adm.want(202, "POST", "/api/minecraft/assistant/plans/"+d.ID+"/create", `{"name":"Vacío","eula_accepted":true,"items":[]}`)
	if !strings.Contains(r.body, `"task":null`) {
		t.Errorf("%s", r.body)
	}
	r.into(t, &out)
	adm.until(out.Instance.ID, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })
}

func TestConversationGoesWithItsInstance(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	o := newOracle(t)
	adm.withAI(o)
	id := adm.minecraft()
	o.say("ok")
	adm.ask("/api/instances/"+id, "hola")
	if _, err := h.api.Store.Doc(ctx, store.AssistantChats, id); err != nil {
		t.Fatal(err)
	}
	adm.want(204, "DELETE", "/api/instances/"+id, "")
	if _, err := h.api.Store.Doc(ctx, store.AssistantChats, id); err == nil {
		t.Error("al borrar la instancia se borra su conversación")
	}
	game := adm.instance()
	for _, r := range [][3]string{
		{"GET", "assistant/conversation", ""}, {"DELETE", "assistant/conversation", ""}, {"POST", "assistant/messages", `{"text":"x"}`}, {"POST", "assistant/cancel", ""},
		{"POST", "assistant/proposals/x/apply", `{"command":"x"}`}, {"POST", "assistant/proposals/x/dismiss", ""}, {"POST", "incidents/x/explain", ""},
	} {
		adm.want(404, r[0], "/api/instances/"+game+"/minecraft/"+r[1], r[2])
	}
}
