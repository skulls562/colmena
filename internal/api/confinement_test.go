package api

import (
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/isolate"
)

func TestRequireConfinement(t *testing.T) {
	const path = "/api/settings/security"
	h := setup(t, "")
	adm := h.admin()

	// Un cliente que no conoce el ajuste no lo toca, y un equipo que no puede confinar no deja exigirlo.
	if r := adm.want(200, "PUT", path, `{"totp_required_roles":[]}`); !strings.Contains(r.body, `"require_confinement":false`) || !strings.Contains(r.body, `"confinement":{"level":`) {
		t.Error(r.body)
	}
	h.api.Confinement = isolate.Confinement{Level: isolate.LevelMissing, Detail: "núcleo viejo"}
	if r := adm.want(200, "GET", path, ""); !strings.Contains(r.body, `"confinement":{"level":"missing","detail":"núcleo viejo"}`) {
		t.Error(r.body)
	}
	adm.want(409, "PUT", path, `{"totp_required_roles":[],"require_confinement":true}`)

	h.api.Confinement = isolate.Confinement{Level: isolate.LevelFull}
	if r := adm.want(200, "PUT", path, `{"totp_required_roles":[],"require_confinement":true}`); !strings.Contains(r.body, `"require_confinement":true`) {
		t.Error(r.body)
	}
	saved, err := LoadRequireConfined(t.Context(), h.api.Store)
	if err != nil || !saved.Load() || !h.api.RequireConfined.Load() {
		t.Errorf("no quedó guardado: %v", err)
	}
	if r := adm.want(200, "GET", "/api/audit", ""); !strings.Contains(r.body, "exigir juegos confinados: sí") {
		t.Error(r.body)
	}

	// Un intento de cambiar los roles que falla no cambia tampoco esto.
	adm.want(409, "PUT", path, `{"totp_required_roles":["admin"],"require_confinement":true}`)

	// Aunque el equipo deje de poder, guardar otra cosa no obliga a quitarlo. Quitarlo pide la contraseña.
	h.api.Confinement = isolate.Confinement{Level: isolate.LevelMissing}
	adm.want(200, "PUT", path, `{"totp_required_roles":[],"require_confinement":true}`)
	if r := adm.want(400, "PUT", path, `{"totp_required_roles":[],"require_confinement":false}`); !strings.Contains(r.body, `"field":"admin_password"`) {
		t.Error(r.body)
	}
	if !h.api.RequireConfined.Load() {
		t.Error("se quitó sin la contraseña")
	}
	adm.want(200, "PUT", path, `{"totp_required_roles":[],"require_confinement":false,"admin_password":"`+password+`"}`)
	if h.api.RequireConfined.Load() {
		t.Error("sigue puesto")
	}
}
