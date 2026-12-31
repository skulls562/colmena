package api

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/loan"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

func (c *client) loan(id string) (out loan.Status) {
	c.h.t.Helper()
	c.want(200, "GET", "/api/instances/"+id+"/loan", "").into(c.h.t, &out)
	return out
}

// loanTask hace una petición que deja una tarea y espera a que termine bien.
func (c *client) loanTask(id, path, body string) {
	c.h.t.Helper()
	var job task.Task
	c.want(202, "POST", "/api/instances/"+id+path, body).into(c.h.t, &job)
	if err := c.h.api.Tasks.Wait(ctx, id, job.ID); err != nil {
		c.h.t.Fatal(err)
	}
}

func (c *client) receive(data string) loan.Received {
	c.h.t.Helper()
	body, typ := multipartFile(c.h.t, []byte(data))
	res := c.request("POST", "/api/loans/receive?accept=true", body, typ)
	if res.status != 202 {
		c.h.t.Fatalf("%d %s", res.status, res.body)
	}
	var out loan.Received
	res.into(c.h.t, &out)
	if err := c.h.api.Tasks.Wait(ctx, out.Instance, out.Task.ID); err != nil {
		c.h.t.Fatal(err)
	}
	return out
}

func (c *client) befriend(name, code string) (out loan.Person) {
	c.h.t.Helper()
	c.want(201, "POST", "/api/friends", `{"name":"`+name+`","code":"`+code+`"}`).into(c.h.t, &out)
	return out
}

func (c *client) friendCode() string {
	c.h.t.Helper()
	var out friendsView
	c.want(200, "GET", "/api/friends", "").into(c.h.t, &out)
	return out.Me.Code
}

func TestLendingBetweenTwoAccounts(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	luis := h.owner("luis")
	id := adm.instance()
	at := "/api/instances/" + id

	// Viene apagado, y solo lo enciende la dueña del equipo.
	if r := adm.want(200, "GET", "/api/loans", ""); !strings.Contains(r.body, `"on":false`) {
		t.Error(r.body)
	}
	adm.want(404, "GET", "/api/friends", "")
	adm.want(404, "POST", at+"/loan", `{"friend":"x"}`)
	luis.want(403, "PUT", "/api/settings/loans", `{"on":true}`)
	adm.want(400, "PUT", "/api/settings/loans", `{}`)
	adm.want(200, "PUT", "/api/settings/loans", `{"on":true}`)

	him := adm.befriend("Luis", luis.friendCode())
	luis.befriend("Ana", adm.friendCode())
	adm.want(400, "POST", "/api/friends", `{"name":"Yo","code":"`+adm.friendCode()+`"}`)
	adm.want(400, "POST", "/api/friends", `{"name":"Mal","code":"colmena1xx"}`)

	inst, err := h.api.Manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(inst.Dir(), "plugins"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inst.Dir(), "plugins", "a.jar"), []byte("PK\x03\x04"), 0o640); err != nil {
		t.Fatal(err)
	}
	adm.want(409, "GET", at+"/loan/file", "")
	adm.loanTask(id, "/loan", `{"friend":"`+him.ID+`"}`)
	if r := adm.do("POST", at+"/start", ""); r.status != 409 || !strings.Contains(r.body, "loan.lent") {
		t.Errorf("%d %s", r.status, r.body)
	}
	if r := adm.do("PUT", at+"/sync", ""); r.status == 200 {
		t.Error("se sincroniza lo prestado")
	}

	// Con quien se comparte ve que está prestado, pero no a quién, y no puede llevárselo ni recuperarlo.
	guest := h.shareWith("amiga", store.Grant{Caps: store.CapsAll, Level: store.LevelOperator})
	if r := guest.want(200, "GET", at+"/loan", ""); !strings.Contains(r.body, `"lent"`) || strings.Contains(r.body, "Luis") {
		t.Error(r.body)
	}
	guest.want(403, "GET", at+"/loan/file", "")
	for _, path := range []string{"/loan", "/loan/return", "/loan/recover", "/loan/review"} {
		guest.want(403, "POST", at+path, `{}`)
	}
	if r := luis.want(200, "GET", "/api/loans", ""); strings.Contains(r.body, id) {
		t.Errorf("ve un servidor que no es suyo: %s", r.body)
	}

	sent := adm.want(200, "GET", at+"/loan/file", "")
	if !strings.Contains(sent.header.Get("Content-Disposition"), ".colmena-prestamo") || strings.Contains(sent.body, "plugins") {
		t.Errorf("%v", sent.header)
	}
	got := luis.receive(sent.body)
	his := "/api/instances/" + got.Instance
	st := luis.loan(got.Instance)
	if st.Role != loan.RoleBorrowed || len(st.Review) != 1 || !st.Blocked {
		t.Fatalf("%+v", st)
	}
	if r := luis.do("POST", his+"/start", ""); r.status != 409 || !strings.Contains(r.body, "loan.review_first") {
		t.Errorf("%d %s", r.status, r.body)
	}
	luis.want(400, "POST", his+"/loan/review", `{}`)
	luis.want(409, "POST", his+"/loan/review", `{"approve":[{"path":"plugins/a.jar","sha256":"otra"}]}`)
	luis.want(200, "POST", his+"/loan/review", `{"approve":[{"path":"plugins/a.jar","sha256":"`+st.Review[0].SHA256+`"}]}`)
	luis.want(202, "POST", his+"/start", "")
	luis.state(got.Instance, instance.StateRunning)
	luis.want(202, "POST", his+"/stop", "")
	luis.state(got.Instance, instance.StateStopped)
	luis.loanTask(got.Instance, "/loan/return", "")

	back := adm.receive(luis.want(200, "GET", his+"/loan/file", "").body)
	if !back.Returned || back.Instance != id || adm.loan(id).Blocked {
		t.Errorf("%+v %+v", back, adm.loan(id))
	}
	adm.want(202, "POST", at+"/start", "")
	adm.state(id, instance.StateRunning)
	audit := h.recorded(id)
	for _, action := range []string{"loan.lend.begin", "loan.lend", "loan.download", "loan.receive"} {
		if !strings.Contains(audit, action) {
			t.Errorf("sin auditoría de %s", action)
		}
	}
}

// Un Minecraft de verdad: quien lo recibe se descarga el servidor por su cuenta, en la misma versión, y no el que le manden.
func TestLendingMinecraft(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	luis := h.owner("luis")
	adm.want(200, "PUT", "/api/settings/loans", `{"on":true}`)
	him := adm.befriend("Luis", luis.friendCode())
	luis.befriend("Ana", adm.friendCode())
	id := adm.fabric()
	dir := func(id string) string {
		i, err := h.api.Manager.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return i.Dir()
	}
	mine := server.Pinned(dir(id))
	if mine["software"] != "fabric" || mine["loader_version"] == nil {
		t.Fatalf("%v", mine)
	}
	adm.loanTask(id, "/loan", `{"friend":"`+him.ID+`"}`)
	got := luis.receive(adm.want(200, "GET", "/api/instances/"+id+"/loan/file", "").body)
	v := luis.until(got.Instance, func(v instance.View) bool { return v.Install.Status == instance.InstallReady })
	if !maps.Equal(server.Pinned(dir(got.Instance)), mine) || v.Variables["loader_version"] != mine["loader_version"] {
		t.Errorf("%v, quería %v: %v", server.Pinned(dir(got.Instance)), mine, v.Variables)
	}
	if st := luis.loan(got.Instance); st.Blocked {
		t.Errorf("%+v", st)
	}
	luis.loanTask(got.Instance, "/loan/return", "")
	back := adm.receive(luis.want(200, "GET", "/api/instances/"+got.Instance+"/loan/file", "").body)
	if !back.Returned || adm.loan(id).Blocked || !maps.Equal(server.Pinned(dir(id)), mine) {
		t.Errorf("%+v %+v", back, adm.loan(id))
	}
}
