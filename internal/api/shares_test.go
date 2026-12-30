package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/schedule"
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

// Los modpacks subidos o preparados pertenecen a quien los subió: otra cuenta no puede verlos ni instalarlos con su token.
func TestModpackTokensBelongToTheirUploader(t *testing.T) {
	h := setup(t, "")
	h.publishModrinth()
	h.plantJava(25)
	h.publishFabric()
	h.admin()
	ana, beto := h.owner("ana"), h.owner("beto")

	var pack packView
	r := ana.send("/api/minecraft/modpacks/upload", "p.mrpack", h.modpack(nil))
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r.into(t, &pack)

	// Beto no puede instalar ni previsualizar el modpack de Ana usando su token.
	beto.want(404, "POST", "/api/minecraft/modpacks/install",
		fmt.Sprintf(`{"token":%q,"confirm":%q,"variables":{"eula_accepted":true,"ram_mb":1024}}`, pack.Token, pack.Confirm))
	beto.want(404, "POST", "/api/minecraft/modpacks/install",
		fmt.Sprintf(`{"token":%q,"variables":{"eula_accepted":true,"ram_mb":1024}}`, pack.Token))

	betoFab := beto.fabric()
	beto.want(404, "POST", "/api/instances/"+betoFab+"/minecraft/updates",
		fmt.Sprintf(`{"kind":"modpack","token":%q,"dry_run":true}`, pack.Token))

	// Ana sí sigue pudiendo usar su propio token.
	anaFab := ana.fabric()
	ana.want(200, "POST", "/api/instances/"+anaFab+"/minecraft/updates",
		fmt.Sprintf(`{"kind":"modpack","token":%q,"dry_run":true}`, pack.Token))
}

// Otra administradora no puede conectar su Drive por encima ni robar la clave tras desconectar Drive o borrar la cuenta.
func TestCloudKeyCannotBeTakenOverByAnotherAdmin(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	connectDrive(t, h, f, adm)
	var made cloudKeyView
	adm.want(200, "POST", "/api/cloud/key", proof).into(t, &made)
	other := h.otherAdmin("otra")

	// Otra administradora no puede iniciar el vínculo de Drive ni guardarlo en la base.
	if r := other.want(409, "POST", "/api/me/google", body(m{"password": password, "drive": true})); !strings.Contains(r.body, "cloud.taken") {
		t.Fatalf("pudo iniciar vínculo Drive: %s", r.body)
	}
	if err := h.api.Store.LinkGoogle(ctx, store.GoogleAccount{
		UserID: h.account("otra").ID, Subject: "sub-otra", Email: "otra@ejemplo.com",
		SealedRefresh: "cifrado", DriveState: store.DriveOK, LinkedAt: time.Now(),
	}); !errors.Is(err, store.ErrDriveTaken) {
		t.Fatalf("LinkGoogle debía dar ErrDriveTaken: %v", err)
	}

	// Aunque adm desconecte Drive, su clave sigue protegida frente a otra administradora.
	adm.want(200, "DELETE", "/api/cloud/drive", "")
	if r := other.want(409, "POST", "/api/cloud/key/show", proof); !strings.Contains(r.body, "cloud.taken") {
		t.Fatalf("pudo ver la clave tras desconectar Drive: %s", r.body)
	}
	if r := other.want(409, "POST", "/api/me/google", body(m{"password": password, "drive": true})); !strings.Contains(r.body, "cloud.taken") {
		t.Fatalf("pudo tomar Drive con clave ajena: %s", r.body)
	}
	// La dueña sí puede volver a conectar su Drive.
	connectDrive(t, h, f, adm)

	// Al borrar la cuenta dueña de la nube, la clave guardada se borra y la otra administradora no puede leerla.
	other.want(204, "DELETE", "/api/users/"+h.account("admin").ID, body(m{"servers": 0, "admin_password": password}))
	other.want(409, "POST", "/api/cloud/key/show", proof)
	if sealed, err := h.api.Store.Setting(ctx, "cloud.key"); err != nil || sealed != "" {
		t.Fatalf("quedó cloud.key tras borrar a su dueña: %q %v", sealed, err)
	}
	// Con la nube libre, la otra administradora sí puede conectar su Drive.
	connectDrive(t, h, f, other)
}

// Registrar una cuenta con un nombre igual al id de una instancia ajena no oculta su auditoría ni la filtra a esa instancia.
func TestUsernameMatchingInstanceIDDoesNotHijackAudit(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	id := ana.instance()

	attacker := &client{h: h}
	attacker.want(201, "POST", "/api/register", creds(id, password))
	attacker.want(200, "POST", "/api/login", creds(id, password))

	machineAudit := adm.audit().body
	if !strings.Contains(machineAudit, `"action":"register"`) || !strings.Contains(machineAudit, `"target":"`+id+`"`) {
		t.Fatalf("la acción de cuenta desapareció de la auditoría del equipo: %s", machineAudit)
	}
	instAudit := ana.want(200, "GET", "/api/instances/"+id+"/audit", "").body
	for _, leaked := range []string{`"action":"register"`, `"action":"login"`} {
		if strings.Contains(instAudit, leaked) {
			t.Fatalf("se filtró %s en la auditoría de la instancia: %s", leaked, instAudit)
		}
	}
}

// Al hacer setup sobre una base con instancias sin dueño, Manager actualiza su dueño en memoria sin reiniciar.
func TestSetupAdoptsOwnerlessInstancesInMemory(t *testing.T) {
	h := setup(t, "")
	name, tpl := "Vieja", "testgame"
	v, err := h.api.Manager.Create(ctx, instance.Input{Name: &name, Template: &tpl})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := h.api.Manager.Get(v.ID)
	if err != nil || inst.Owner() != "" {
		t.Fatalf("esperaba instancia sin dueño: %q %v", inst.Owner(), err)
	}

	adm := h.admin()
	admID := h.account("admin").ID
	if inst.Owner() != admID {
		t.Fatalf("inst.Owner()=%q; quería %q", inst.Owner(), admID)
	}
	if u := h.api.Manager.UsageOf(admID); u.Servers != 1 {
		t.Fatalf("UsageOf=%+v; quería 1 servidor", u)
	}
	copyName := "Copia"
	dupInst, done, err := h.api.Manager.Duplicate(ctx, v.ID, instance.Input{Name: &copyName})
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
	if dupInst.Owner() != admID {
		t.Fatalf("la copia heredó dueño %q; quería %q", dupInst.Owner(), admID)
	}
	adm.want(200, "GET", "/api/instances/"+dupInst.ID(), "")
}

// deleteUser no borra servidores de más si la cuenta creó otros mientras tanto, ni deja la cuenta suspendida al rechazar.
func TestDeleteUserRejectsStaleServerCount(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	ana := h.owner("ana")
	id1 := ana.named("Uno")
	id2 := ana.named("Dos")
	anaUser := h.account("ana")

	// Confirmar menos servidores que los reales falla con 409 api.user_servers y no suspende ni borra nada.
	r := adm.want(409, "DELETE", "/api/users/"+anaUser.ID, body(m{"servers": 1, "admin_password": password}))
	if !strings.Contains(r.body, "api.user_servers") {
		t.Fatalf("esperaba api.user_servers: %s", r.body)
	}
	if got := h.account("ana"); got.Suspended || len(got.Owned) != 2 {
		t.Fatalf("modificó la cuenta tras rechazo: %+v", got)
	}

	// Simular TOCTOU: deleteServersOf llamado con expected=1 cuando Manager ya tiene 2 instancias de ana.
	ana.want(201, "POST", "/api/instances/"+id2+"/schedules", `{"name":"t","trigger":{"type":"interval","every_s":3600},"steps":[{"action":"stop"}]}`)
	stale := anaUser
	stale.Owned = map[string]bool{id1: true}
	req := httptest.NewRequest("DELETE", "/api/users/"+anaUser.ID, nil)
	err := h.api.deleteServersOf(httptest.NewRecorder(), req, stale, 1)
	var ae *apiError
	if !errors.As(err, &ae) || ae.Status != http.StatusConflict || ae.MessageCode != "api.user_servers" {
		t.Fatalf("deleteServersOf debía rechazar con api.user_servers: %v", err)
	}
	if got := h.account("ana"); got.Suspended || len(h.api.Manager.OwnedBy(anaUser.ID)) != 2 {
		t.Fatalf("dejó la cuenta suspendida o borró servidores de más: suspended=%v owned=%d", got.Suspended, len(h.api.Manager.OwnedBy(anaUser.ID)))
	}

	// Con el recuento real sí borra y limpia todas sus instancias (incluidas sus programaciones).
	adm.want(204, "DELETE", "/api/users/"+anaUser.ID, body(m{"servers": 2, "admin_password": password}))
	if len(h.api.Manager.OwnedBy(anaUser.ID)) != 0 || len(h.api.Schedules.List(id2)) != 0 {
		t.Fatalf("quedaron restos tras borrar la cuenta")
	}
}

// Si un administrador baja a cuenta normal, sus avisos privados ya no pueden conectar a la red local.
func TestDemotedAdminCannotUsePrivateWebhook(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	other := h.otherAdmin("otra")
	var hook struct{ ID string }
	other.want(201, "POST", "/api/webhooks", `{"name":"Local","url":"https://127.0.0.1:1/hook","allow_private":true}`).into(t, &hook)

	member := store.RoleMember
	adm.want(200, "PATCH", "/api/users/"+h.account("otra").ID, body(m{"role": member, "admin_password": password}))

	n := schedule.Notifier{Store: h.api.Store, Sealer: h.api.Auth}
	err := n.Send(ctx, hook.ID, schedule.Notice{Message: "hola"})
	if err == nil || !strings.Contains(err.Error(), "red privada") {
		t.Fatalf("un aviso privado de un ex-administrador debía bloquearse: %v", err)
	}
}
