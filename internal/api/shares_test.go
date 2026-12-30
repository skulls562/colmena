package api

import (
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
)

func TestSharingAServer(t *testing.T) {
	h := setup(t, "")
	h.api.sessionCheck = time.Hour
	h.admin()
	ana, beto, caro := h.owner("ana"), h.owner("beto"), h.owner("caro")
	id := ana.instance()
	path := "/api/instances/" + id
	shares := path + "/shares"

	for name, bad := range map[string]m{
		"sin áreas":           {"username": "beto", "level": "viewer"},
		"área desconocida":    {"username": "beto", "level": "viewer", "areas": []string{"todo"}},
		"nivel desconocido":   {"username": "beto", "level": "owner", "areas": []string{"view"}},
		"modify sin archivos": {"username": "beto", "level": "operator", "areas": []string{"view"}, "modify": true, "password": password},
		"modify mirando":      {"username": "beto", "level": "viewer", "areas": []string{"files"}, "modify": true, "password": password},
		"sin contraseña":      {"username": "beto", "level": "viewer", "areas": []string{"files"}},
		"mala contraseña":     {"username": "beto", "level": "viewer", "areas": []string{"files"}, "password": "no es la mía"},
	} {
		if r := ana.do("PUT", shares, body(bad)); r.status != 400 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	beto.want(404, "GET", path, "")
	// No existe y es ella misma contestan igual.
	for _, who := range []string{"nadie", "ana"} {
		if r := ana.want(404, "PUT", shares, body(m{"username": who, "level": "viewer", "areas": []string{"view"}})); !strings.Contains(r.body, "api.share_who") {
			t.Error(r.body)
		}
	}

	var list []shareView
	ana.want(200, "PUT", shares, body(m{"username": " Beto ", "level": "viewer", "areas": []string{"console"}})).into(t, &list)
	if len(list) != 1 || list[0].Username != "beto" || strings.Join(list[0].Areas, "+") != "view+console" || list[0].Level != store.LevelViewer || list[0].Modify {
		t.Errorf("%+v", list)
	}
	var v instance.View
	beto.want(200, "GET", path, "").into(t, &v)
	if v.Access != "viewer" || v.SharedBy != "ana" || v.Dir != "" {
		t.Errorf("%+v", v)
	}
	caro.want(404, "GET", path, "")
	if r := beto.want(403, "POST", path+"/start", ""); !strings.Contains(r.body, "api.view_only") {
		t.Error(r.body)
	}
	// Quien lo recibe no lo comparte, ni ve con quién se comparte, ni lo borra.
	for _, c := range [][2]string{{"GET", shares}, {"PUT", shares}, {"DELETE", shares + "/" + h.account("beto").ID}, {"DELETE", path}, {"GET", path + "/audit"}} {
		if r := beto.want(403, c[0], c[1], ""); !strings.Contains(r.body, "api.owner_only") {
			t.Errorf("%v: %s", c, r.body)
		}
	}

	// Más permiso, con la contraseña; con la misma sesión.
	ana.want(200, "PUT", shares, body(m{"username": "beto", "level": "operator", "areas": []string{"power", "files"}, "password": password}))
	write := body(m{"path": "a.txt", "content": "x"})
	if r := beto.want(403, "PUT", path+"/files/content", write); !strings.Contains(r.body, "api.no_modify") || !strings.Contains(r.body, "dueño") {
		t.Error(r.body)
	}
	ana.want(200, "PUT", shares, body(m{"username": "beto", "level": "operator", "areas": []string{"power", "files"}, "modify": true, "password": password}))
	beto.want(200, "PUT", path+"/files/content", write)

	// Quitarlo cierra al instante lo que tuviera abierto.
	live := beto.socket(id)
	live.next("el estado", func(m wsMessage) bool { return m.Type == "state" })
	ana.want(204, "DELETE", shares+"/"+h.account("beto").ID, "")
	if code := live.closed(); code != websocket.StatusCode(4404) {
		t.Errorf("la consola siguió abierta: %d", code)
	}
	beto.want(404, "GET", path, "")
	ana.want(404, "DELETE", shares+"/"+h.account("beto").ID, "")

	// Quien lo recibe se puede salir; su dueña, no.
	ana.want(200, "PUT", shares, body(m{"username": "caro", "level": "viewer", "areas": []string{"view"}}))
	caro.want(204, "DELETE", shares+"/me", "")
	caro.want(404, "GET", path, "")
	ana.want(409, "DELETE", shares+"/me", "")

	audit := ana.want(200, "GET", path+"/audit", "").body
	for _, want := range []string{"share.save", "share.delete", "share.leave", "con beto: operator, view+power+files, puede instalar y cambiar archivos"} {
		if !strings.Contains(audit, want) {
			t.Errorf("la auditoría no tiene %q: %s", want, audit)
		}
	}
	if strings.Contains(audit, password) {
		t.Error("la contraseña quedó en la auditoría")
	}
}

// Sin límite, compartir serviría para averiguar qué cuentas hay.
func TestSharingIsRateLimited(t *testing.T) {
	h := setup(t, "")
	h.admin()
	ana := h.owner("ana")
	shares := "/api/instances/" + ana.instance() + "/shares"
	in := body(m{"username": "nadie", "level": "viewer", "areas": []string{"view"}})
	for range sharesPerMinute {
		ana.want(404, "PUT", shares, in)
	}
	if r := ana.want(429, "PUT", shares, in); r.header.Get("Retry-After") == "" {
		t.Errorf("%v", r.header)
	}
}

func TestReviewSharesNotice(t *testing.T) {
	h := setup(t, "")
	adm, ana := h.admin(), h.owner("ana")
	if err := h.api.Store.SetSetting(ctx, settingReviewShares, h.account("admin").ID); err != nil {
		t.Fatal(err)
	}
	notice := func(c *client) bool {
		return strings.Contains(c.want(200, "GET", "/api/me", "").body, `"review_shares":true`)
	}
	if !notice(adm) || notice(ana) {
		t.Error("el aviso es solo para la cuenta que se quedó los servidores")
	}
	ana.want(204, "POST", "/api/me/shares/reviewed", "")
	if !notice(adm) {
		t.Error("lo apagó otra cuenta")
	}
	adm.want(204, "POST", "/api/me/shares/reviewed", "")
	if notice(adm) {
		t.Error("sigue tras revisarlo")
	}
}

// Una cuenta nueva crea su primer servidor, dentro de sus límites y sin lo que toca al equipo.
func TestNewAccountsCreateServers(t *testing.T) {
	h := setup(t, "")
	h.api.ShowTestTemplate = true
	adm := h.admin()
	ana := &client{h: h}
	ana.want(201, "POST", "/api/register", creds("ana", password))
	ana.want(200, "GET", "/api/templates", "")
	ana.want(200, "GET", "/api/webhooks", "")
	in := func(extra m) string {
		out := m{"name": "Uno", "template": "testgame", "limits": m{"ram_mb": 512}}
		for k, v := range extra {
			out[k] = v
		}
		return body(out)
	}
	ana.want(403, "POST", "/api/instances", in(m{"dir": t.TempDir()}))
	ana.want(409, "POST", "/api/instances", in(m{"limits": m{"ram_mb": store.DefaultMaxRAMMB + 1}}))
	if len(h.api.Manager.List()) != 0 {
		t.Fatal("quedó algo de lo rechazado")
	}
	id := ana.named("Uno")
	ana.want(202, "POST", "/api/instances/"+id+"/start", "")
	ana.state(id, instance.StateRunning)
	// Lo suyo lo maneja entero, menos lo que da acceso al equipo.
	base := "/api/instances/" + id
	ana.want(403, "PUT", base+"/backups/settings", body(m{"dir": t.TempDir()}))
	ana.want(200, "PUT", base+"/backups/settings", `{"keep":3}`)
	ana.want(403, "POST", base+"/files/fetch", `{"url":"http://127.0.0.1/a","to":"a","allow_private":true}`)
	ana.want(403, "POST", base+"/folder/open", "")
	ana.want(403, "POST", "/api/webhooks", `{"name":"x","url":"https://192.168.1.1/x","allow_private":true}`)
	ana.named("Dos")
	if r := ana.want(409, "POST", "/api/instances", in(nil)); !strings.Contains(r.body, "2 servidores") {
		t.Error(r.body)
	}
	adm.want(404, "GET", base, "")
}

// Los avisos son de quien los crea: ni quien administra los ve, ni sirven en el servidor de otra persona.
func TestWebhooksBelongToTheirOwner(t *testing.T) {
	h := setup(t, "")
	adm, ana := h.admin(), h.owner("ana")
	id := ana.instance()
	var mine, theirs struct{ ID string }
	ana.want(201, "POST", "/api/webhooks", `{"name":"De Ana","url":"https://example.com/a"}`).into(t, &mine)
	adm.want(201, "POST", "/api/webhooks", `{"name":"Del equipo","url":"https://example.com/b"}`).into(t, &theirs)
	if r := adm.want(200, "GET", "/api/webhooks", "").body; strings.Contains(r, "De Ana") || !strings.Contains(r, "Del equipo") {
		t.Error(r)
	}
	adm.want(404, "DELETE", "/api/webhooks/"+mine.ID, "")
	notify := func(webhook string) string {
		return `{"name":"aviso","trigger":{"type":"interval","every_s":3600},"steps":[{"action":"notify","webhook":"` + webhook + `","message":"hola"}]}`
	}
	ana.want(400, "POST", "/api/instances/"+id+"/schedules", notify(theirs.ID))
	ana.want(201, "POST", "/api/instances/"+id+"/schedules", notify(mine.ID))
}

// Actualizar apaga todo: se dice cuántos servidores ajenos hay encendidos, sin decir cuáles.
func TestUpdatesCountOthersServers(t *testing.T) {
	h := setup(t, "")
	adm, ana := h.admin(), h.owner("ana")
	mine, id := adm.instance(), ana.named("Mundo privado")
	const path = "/api/settings/updates"
	adm.want(202, "POST", "/api/instances/"+mine+"/start", "")
	adm.state(mine, instance.StateRunning)
	if r := adm.want(200, "GET", path, ""); strings.Contains(r.body, "others_running") {
		t.Error(r.body)
	}
	ana.want(202, "POST", "/api/instances/"+id+"/start", "")
	ana.state(id, instance.StateRunning)
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"others_running":1`) || strings.Contains(r.body, id) || strings.Contains(r.body, "privado") {
		t.Error(r.body)
	}
}

// La nube del equipo es de quien la conectó: ni otra cuenta ni otra administradora ven sus copias.
func TestCloudBelongsToWhoConnectedIt(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	connectDrive(t, h, newFakeGoogle(t, h, adm), adm)
	adm.want(200, "POST", "/api/cloud/key", proof)
	other, ana := h.otherAdmin("otra"), h.owner("ana")
	for _, c := range [][2]string{{"GET", "/api/cloud"}, {"POST", "/api/cloud/key"}, {"POST", "/api/cloud/key/show"}} {
		if r := other.want(409, c[0], c[1], proof); !strings.Contains(r.body, "cloud.taken") {
			t.Errorf("%v: %s", c, r.body)
		}
		ana.want(403, c[0], c[1], proof)
	}
	id := other.instance()
	copyID := makeBackup(other, id)
	if r := other.want(409, "POST", "/api/instances/"+id+"/backups/"+copyID+"/upload", ""); !strings.Contains(r.body, "cloud.no_drive") {
		t.Error(r.body)
	}
}
