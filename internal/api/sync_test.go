package api

import (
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
