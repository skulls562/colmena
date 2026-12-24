package players

import (
	"slices"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

func TestRepairs(t *testing.T) {
	for _, a := range repairs {
		if _, ok := Find(a.ID); ok || slices.Contains(IDs(), a.ID) {
			t.Errorf("%s no debe salir en el catálogo: lo leen la interfaz y el asistente", a.ID)
		}
		p, err := Prepare(a.ID, nil, Env{Phase: PhaseStopped})
		if err != nil || p.Command != a.Template || a.Kind != KindSetting || a.Title == "" || a.Description == "" || len(a.Params) != 0 {
			t.Errorf("%s: %+v, %v", a.ID, p, err)
		}
		if _, err := Prepare(a.ID, map[string]string{"state": "x"}, Env{}); !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%s: %v", a.ID, err)
		}
	}
	if a, ok := Lookup("op"); !ok || a.ID != "op" {
		t.Error("Lookup encuentra también las del catálogo")
	}
	if _, ok := Lookup("rm -rf"); ok {
		t.Error("no existe")
	}
	if p, _ := Prepare(RepairWhitelist, nil, Env{}); !p.Danger {
		t.Error("abrir el servidor se confirma")
	}
	if validIDs([]string{RepairWhitelist}) {
		t.Error("no se pueden fijar en las preferencias")
	}
}
