package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tandem"
)

func (c *client) sync(id string) tandem.Status {
	c.h.t.Helper()
	var st tandem.Status
	c.want(200, "GET", "/api/instances/"+id+"/sync", "").into(c.h.t, &st)
	return st
}

func TestSyncIsPerServerAndPrivate(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	id := adm.instance()
	at := "/api/instances/" + id
	if st := adm.sync(id); st.On || st.Where != tandem.WhereNone {
		t.Errorf("viene apagada: %+v", st)
	}
	// Sin nube no se puede activar.
	if r := adm.do("PUT", at+"/sync", ""); r.status == 200 {
		t.Error(r.body)
	}
	connectDrive(t, h, f, adm)
	adm.want(200, "POST", "/api/cloud/key", proof)
	adm.want(200, "PUT", at+"/sync", "")
	h.api.Sync.Run()

	// Encender pasa por el turno y acaba encendido.
	adm.want(202, "POST", at+"/start", "")
	adm.state(id, instance.StateRunning)
	for deadline := time.Now().Add(patience); adm.sync(id).Where != tandem.WhereHere; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", adm.sync(id))
		}
	}

	// Con quien se comparte ve lo justo y no puede tocar nada de esto.
	guest := h.shareWith("amiga", store.Grant{Caps: store.CapsAll, Level: store.LevelOperator})
	if r := guest.want(200, "GET", at+"/sync", ""); strings.Contains(r.body, "PC de pruebas") || strings.Contains(r.body, "device") {
		t.Errorf("se ve el equipo: %s", r.body)
	}
	for _, x := range [][2]string{{"PUT", "/sync"}, {"DELETE", "/sync"}, {"POST", "/sync/start"}} {
		if r := guest.do(x[0], at+x[1], `{"force":"takeover"}`); r.status != 403 {
			t.Errorf("%v: %d %s", x, r.status, r.body)
		}
	}
	if r := guest.want(200, "GET", "/api/sync", ""); !strings.Contains(r.body, id) {
		t.Error(r.body)
	}
	if r := h.owner("ajena").want(200, "GET", "/api/sync", ""); strings.TrimSpace(r.body) != "{}" {
		t.Errorf("ve un servidor que no es suyo ni se le compartió: %s", r.body)
	}
	if r := guest.do("GET", "/api/cloud/servers", ""); r.status == 200 {
		t.Error("cada cuenta ve solo su nube")
	}

	adm.want(400, "POST", at+"/sync/start", `{"force":"ya"}`)
	adm.want(200, "PUT", "/api/cloud/device", `{"name":"PC de la sala","limit_kb":2048}`)
	if r := adm.want(200, "GET", "/api/cloud/device", ""); !strings.Contains(r.body, "PC de la sala") || !strings.Contains(r.body, "2048") {
		t.Error(r.body)
	}
	adm.want(400, "PUT", "/api/cloud/device", `{"name":"","limit_kb":0}`)
	adm.want(200, "DELETE", at+"/sync", "")
	if st := adm.sync(id); st.On {
		t.Errorf("%+v", st)
	}
	adm.want(404, "POST", at+"/sync/start", `{"force":"offline"}`)
}

func TestSyncStartTaskIsForWhoCanStart(t *testing.T) {
	if taskArea(tandem.StartKind) != store.CapPower || taskArea(tandem.UseKind) != store.CapBackups {
		t.Error("quien puede encender debe ver por qué no enciende")
	}
}

func TestSeparateCopyIsNotSharedWithGuests(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	id := adm.instance()
	guest := h.owner("invitada")
	if err := h.api.Store.SaveShare(ctx, id, "id-invitada", store.Grant{Caps: store.CapsAll, Level: store.LevelOperator}); err != nil {
		t.Fatal(err)
	}
	guest.want(200, "GET", "/api/instances/"+id, "")
	name := "Mundo (copia de «PC secreto» del 29/12 14:05)"
	copied, done, err := h.api.Manager.DuplicatePrivate(ctx, id, instance.Input{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
	adm.want(200, "GET", "/api/instances/"+copied.ID(), "")
	guest.want(404, "GET", "/api/instances/"+copied.ID(), "")
	if r := guest.want(200, "GET", "/api/instances", ""); strings.Contains(r.body, copied.ID()) || strings.Contains(r.body, "PC secreto") {
		t.Errorf("la invitada vio la copia aparte: %s", r.body)
	}
}

// Quien mira un servidor compartido no hace que se escriba en el Drive de su dueña.
func TestGuestsDoNotTouchTheOwnersDrive(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	f := newFakeGoogle(t, h, adm)
	id := adm.instance()
	connectDrive(t, h, f, adm)
	adm.want(200, "POST", "/api/cloud/key", proof)
	guest := h.shareWith("amiga", store.Grant{Caps: store.CapView, Level: store.LevelViewer})
	if err := h.api.Sync.Enable(ctx, id); err != nil { // sin nadie que la mire después
		t.Fatal(err)
	}
	before := uploaded(h)
	guest.want(200, "GET", "/api/instances/"+id+"/sync", "")
	guest.want(200, "GET", "/api/sync", "")
	h.api.Sync.Shutdown() // espera a lo que estuviera en marcha
	if uploaded(h) != before {
		t.Error("la visita de una invitada escribió en la nube")
	}
}

// Borrar un servidor, o la cuenta entera, suelta el turno en la nube y no deja nada suyo aquí.
func TestDeletingLetsGoOfTheTurn(t *testing.T) {
	for _, whole := range []bool{false, true} {
		h := setup(t, "")
		adm := h.admin()
		f := newFakeGoogle(t, h, adm)
		ana := h.owner("ana")
		id := ana.instance()
		connectDriveAs(t, h, f, ana, "sub-ana")
		ana.want(200, "POST", "/api/cloud/key", proof)
		ana.want(200, "PUT", "/api/instances/"+id+"/sync", "")
		h.api.Sync.Run()
		ana.want(202, "POST", "/api/instances/"+id+"/start", "")
		ana.state(id, instance.StateRunning)
		user := h.account("ana").ID
		if whole {
			adm.want(204, "DELETE", "/api/users/"+user, body(m{"servers": 1, "admin_password": password}))
		} else {
			ana.want(202, "POST", "/api/instances/"+id+"/stop", "")
			ana.state(id, instance.StateStopped)
			ana.want(204, "DELETE", "/api/instances/"+id, "")
		}
		if !strings.Contains(uploaded(h), "sync/state/free.") {
			t.Errorf("cuenta %v: el turno quedó cogido", whole)
		}
		if _, err := os.Stat(filepath.Join(h.api.Sync.Dir, id)); !os.IsNotExist(err) {
			t.Errorf("cuenta %v: quedó su carpeta de trabajo", whole)
		}
		if v, err := h.api.Store.Setting(ctx, store.SyncDeviceSetting(user)); err != nil || (v == "") != whole {
			t.Errorf("cuenta %v: identidad %q, %v", whole, v, err)
		}
	}
}
