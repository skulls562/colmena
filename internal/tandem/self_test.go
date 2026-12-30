package tandem

import (
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/cloud/cloudtest"
)

// Con un solo equipo no hay «otro equipo»: ni entre la activación y la primera subida, ni justo después de soltar el
// turno, cuando la lista que hay en memoria todavía enseña la toma propia sin soltar.
func TestThisDeviceIsNeverTheOther(t *testing.T) {
	d := cloudtest.New()
	sala := newPC(t, d, "PC de la sala", 0)
	a := sala.create()
	ajeno := func(when string) {
		t.Helper()
		if st := sala.Status(a); st.Device != "" || st.Where == WhereStale || st.Where == WhereElsewhere {
			t.Errorf("%s: se enseña como si fuera otro equipo: %+v", when, st)
		}
	}
	must(t, sala.Enable(ctx, a))
	ajeno("recién activado")

	// La toma llega a la nube, pero no se puede comprobar: queda pendiente y la siguiente lista la enseña.
	claimed := false
	sala.net.Fail(func(op, name string) (error, bool) {
		if op == "put" && contains(name, "claim.") {
			claimed = true
			return errCut, true
		}
		return nil, true
	})
	pasa(time.Minute, sala)
	must(t, sala.pass(ctx, sala.account(user)))
	if !claimed || sala.Service.read(sala.get(a)).Held != nil {
		t.Fatal("debía quedar una toma sin confirmar")
	}
	ajeno("toma sin confirmar")

	sala.net.Fail(nil)
	for range 20 {
		pasa(15*time.Second, sala)
		ajeno("subiendo")
	}
	if l := sala.Service.read(sala.get(a)); l.Held != nil || l.SavedAt == nil {
		t.Fatalf("no se subió: %+v", l)
	}
	if st := sala.Status(a); st.Where != WhereNone {
		t.Errorf("tras subirlo: %+v", st)
	}
	must(t, sala.enciende(a, ""))
	sala.sube(a)
	ajeno("tras apagar y subir")
}

// Una toma que este equipo dejó sin soltar no pide tomar el control de nadie.
func TestOwnForgottenTurnNeedsNoTakeover(t *testing.T) {
	d := cloudtest.New()
	sala := newPC(t, d, "PC de la sala", 0)
	a := sala.create()
	sala.write(a, "mundo/region/r.0.0.mca", "v1")
	must(t, sala.Enable(ctx, a))
	pasa(4*time.Minute, sala)
	must(t, sala.enciende(a, ""))
	sala.net.Fail(func(op, name string) (error, bool) {
		if contains(name, "free.") {
			return errCut, false
		}
		return nil, true
	})
	must(t, sala.Disable(ctx, a))
	sala.net.Fail(nil)
	sala.apaga(a)
	b := sala.usa()
	if w := sala.where(b); w != WhereNone {
		t.Errorf("el turno es de este mismo equipo: %s", w)
	}
	must(t, sala.enciende(b, ""))
	if got := sala.read(b, "mundo/region/r.0.0.mca"); got != "v1" {
		t.Errorf("mundo: %q", got)
	}
}
