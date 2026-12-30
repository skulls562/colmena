package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/update"
)

type fakeUpdates struct {
	latest    string
	err       error
	asked     int
	canApply  bool
	installed string
	handsOver bool
	progress  *update.Progress
	apply     func(context.Context) (string, error)
}

func (f *fakeUpdates) Refresh(ctx context.Context) (string, error) { return f.Latest(ctx) }
func (f *fakeUpdates) CanApply() bool                              { return f.canApply }
func (f *fakeUpdates) Installed() string                           { return f.installed }
func (f *fakeUpdates) HandsOver() bool                             { return f.handsOver }
func (f *fakeUpdates) Progress() *update.Progress                  { return f.progress }
func (f *fakeUpdates) Apply(ctx context.Context) (string, error) {
	if f.apply != nil {
		return f.apply(ctx)
	}
	if f.err == nil {
		f.installed = f.latest
	}
	return f.installed, f.err
}

func (f *fakeUpdates) Latest(context.Context) (string, error) { f.asked++; return f.latest, f.err }
func (f *fakeUpdates) Command() string                        { return "colmena update" }

func TestUpdateNotice(t *testing.T) {
	const path = "/api/settings/updates"
	h := setup(t, "")
	adm := h.admin()

	// Sin quien pregunte (una compilación de prueba) contesta sin novedades.
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"check":true,"current":"prueba","latest":""`) {
		t.Error(r.body)
	}

	fake := &fakeUpdates{latest: "0.2.0"}
	h.api.Updates = fake
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"latest":"0.2.0"`) || !strings.Contains(r.body, `/releases/tag/v0.2.0"`) || !strings.Contains(r.body, `"command":"colmena update"`) {
		t.Error(r.body)
	}

	// Un fallo se dice sin contar por qué, y queda en el registro.
	fake.latest, fake.err = "", errors.New("sin red en 10.0.0.1")
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"failed":true`) || strings.Contains(r.body, "10.0.0.1") || !strings.Contains(h.log.String(), "10.0.0.1") {
		t.Error(r.body)
	}

	// Apagado no se pregunta a nadie, tampoco después de reiniciar.
	fake.asked = 0
	adm.want(400, "PUT", path, `{}`)
	if r := adm.want(200, "PUT", path, `{"check":false}`); !strings.Contains(r.body, `"check":false`) {
		t.Error(r.body)
	}
	adm.want(200, "GET", path, "")
	if saved, err := h.api.Store.Setting(t.Context(), settingUpdateCheck); err != nil || saved != "false" || fake.asked != 0 {
		t.Errorf("guardado %q, %v; preguntó %d veces", saved, err, fake.asked)
	}
	if r := adm.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, "avisar de versiones nuevas: no") {
		t.Error(r.body)
	}
	adm.want(200, "PUT", path, `{"check":true}`)
	if fake.asked == 0 {
		t.Error("encendido no preguntó")
	}
}

func TestApplyUpdate(t *testing.T) {
	const path = "/api/settings/updates"
	h := setup(t, "")
	adm := h.admin()
	fake := &fakeUpdates{latest: "0.2.0"}
	h.api.Updates = fake

	// El menú pide la versión sin preguntar a GitHub; «Buscar» pregunta aunque el aviso esté apagado.
	adm.want(200, "GET", path+"?ask=no", "")
	adm.want(200, "PUT", path, `{"check":false}`)
	fake.asked = 0
	adm.want(200, "GET", path+"?ask=no", "")
	if r := adm.want(200, "GET", path+"?ask=now", ""); fake.asked != 1 || !strings.Contains(r.body, `"latest":"0.2.0"`) {
		t.Errorf("preguntó %d veces: %s", fake.asked, r.body)
	}

	proof := `{"admin_password":"` + password + `"}`
	adm.want(415, "POST", path+"/apply", "")
	adm.want(400, "POST", path+"/apply", `{"admin_password":"otra-cualquiera"}`)
	adm.want(409, "POST", path+"/apply", proof)
	fake.canApply = true
	fake.err = errors.New("sin permiso en C:\\secreto")
	if r := adm.want(409, "POST", path+"/apply", proof); strings.Contains(r.body, "secreto") {
		t.Error(r.body)
	}
	// Sin versión nueva: 409 y auditoría marcada como fallida.
	fake.latest, fake.installed, fake.err = "", "", nil
	if r := adm.want(409, "POST", path+"/apply", proof); !strings.Contains(r.body, `"api.update_none"`) {
		t.Error(r.body)
	}
	var audit []struct {
		Action string `json:"action"`
		OK     bool   `json:"ok"`
	}
	adm.want(200, "GET", "/api/audit?limit=1", "").into(t, &audit)
	if len(audit) != 1 || audit[0].Action != "update.apply" || audit[0].OK {
		t.Errorf("auditoría inesperada sin versión nueva: %+v", audit)
	}
	// Actualización en curso: 409 sin apilar.
	fake.err = update.ErrBusy
	if r := adm.want(409, "POST", path+"/apply", proof); !strings.Contains(r.body, `"api.update_busy"`) {
		t.Error(r.body)
	}
	// Fallo de restore: no dice «no se cambió nada» ni filtra rutas.
	fake.err = fmt.Errorf("%w: C:\\secreto", update.ErrRestoreFailed)
	if r := adm.want(409, "POST", path+"/apply", proof); !strings.Contains(r.body, `"api.update_restore_failed"`) || strings.Contains(r.body, "no se cambió nada") || strings.Contains(r.body, "secreto") {
		t.Error(r.body)
	}
	fake.latest, fake.err = "0.2.0", nil
	if r := adm.want(200, "POST", path+"/apply", proof); !strings.Contains(r.body, `"installed":"0.2.0"`) {
		t.Error(r.body)
	}
}

// TestApplyUpdateHandedOver: en Linux la web solo la encarga; nada de lo que mande llega al ayudante.
func TestApplyUpdateHandedOver(t *testing.T) {
	const path = "/api/settings/updates"
	h := setup(t, "")
	adm := h.admin()
	fake := &fakeUpdates{latest: "0.2.0", canApply: true, handsOver: true}
	h.api.Updates = fake
	fake.apply = func(context.Context) (string, error) { return "0.2.0", nil }
	proof := `{"admin_password":"` + password + `"}`

	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"apply":true`) || !strings.Contains(r.body, `"restarts":true`) || strings.Contains(r.body, "progress") {
		t.Error(r.body)
	}
	adm.want(400, "POST", path+"/apply", `{"admin_password":"`+password+`","version":"0.0.1"}`)
	adm.want(400, "POST", path+"/apply", `{"admin_password":"otra-cualquiera"}`)
	if r := adm.want(200, "POST", path+"/apply", proof); !strings.Contains(r.body, `"progress":{"state":"running","version":"0.2.0"}`) || strings.Contains(r.body, "installed") {
		t.Error(r.body)
	}
	fake.progress = &update.Progress{State: update.StateReverted, From: "0.1.0", Version: "0.2.0", At: time.Now()}
	if r := adm.want(200, "GET", path+"?ask=no", ""); !strings.Contains(r.body, `"progress":{"state":"reverted","version":"0.2.0"}`) {
		t.Error(r.body)
	}
	fake.apply = func(context.Context) (string, error) { return "", fmt.Errorf("%w: /run/colmena", update.ErrNoHelper) }
	if r := adm.want(409, "POST", path+"/apply", proof); !strings.Contains(r.body, `"api.update_no_helper"`) || strings.Contains(r.body, "/run") {
		t.Error(r.body)
	}
	// Las demás cuentas ni lo ven ni lo piden.
	other := h.owner("otra")
	other.want(403, "GET", path, "")
	other.want(403, "POST", path+"/apply", proof)
}

func TestApplyUpdateCancelsOnShutdown(t *testing.T) {
	h := setup(t, "")
	adm := h.admin()
	entered := make(chan struct{})
	canceled := make(chan error, 1)
	h.api.Updates = &fakeUpdates{
		canApply: true,
		apply: func(ctx context.Context) (string, error) {
			close(entered)
			<-ctx.Done()
			canceled <- ctx.Err()
			return "", ctx.Err()
		},
	}
	done := make(chan reply, 1)
	go func() {
		done <- adm.do("POST", "/api/settings/updates/apply", `{"admin_password":"`+password+`"}`)
	}()
	<-entered
	h.stop()
	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ctx.Err = %v; quería context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Apply no se canceló al apagar el servidor")
	}
	if r := <-done; r.status != 409 {
		t.Errorf("status = %d %s; quería 409", r.status, r.body)
	}
}
