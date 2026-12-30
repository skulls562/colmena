package tandem

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		if st := sala.Status(a, true); st.Device != "" || st.Where == WhereStale || st.Where == WhereElsewhere {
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
	if st := sala.Status(a, true); st.Where != WhereNone {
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

// Mirar sin ser la dueña no escribe nada en su Drive, por mucho que se mire.
func TestLookingWithoutRefreshTouchesNothing(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	d.Advance(time.Hour)
	before := strings.Join(d.Names(""), "\n")
	if st := sala.Status(a, false); !st.On {
		t.Errorf("%+v", st)
	}
	sala.wg.Wait()
	if after := strings.Join(d.Names(""), "\n"); after != before {
		t.Errorf("cambió la nube:\n%s\n---\n%s", before, after)
	}
	sala.Status(a, true)
	sala.wg.Wait()
	if after := strings.Join(d.Names(""), "\n"); after == before {
		t.Error("la dueña sí debía mirar")
	}
}

// Lo que quedó de servidores que ya no existen se borra al abrir; lo de los demás se queda.
func TestOpenSweepsForgottenWork(t *testing.T) {
	_, sala, _, a, _ := dos(t, 0)
	sala.close()
	old := filepath.Join(sala.Dir, "borradohacetiempo")
	must(t, os.MkdirAll(old, dirPerm))
	must(t, os.WriteFile(filepath.Join(old, tableFile), []byte("{}"), filePerm))
	sala.open()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("quedó la carpeta de un servidor que no existe")
	}
	if readTable(sala.Sealer, sala.work(a)).Point.none() {
		t.Error("borró la de uno que sí")
	}
}

// Un servidor borrado justo antes de cerrar suelta el turno al cerrar.
func TestFinishReleasesDeletedServers(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	must(t, sala.enciende(a, ""))
	sala.apaga(a)
	nonce := sala.Service.read(sala.get(a)).Held.Nonce
	must(t, sala.Manager.Delete(ctx, a))
	sala.Finish(ctx)
	if !slices.ContainsFunc(d.Names(""), func(n string) bool { return contains(n, "free.") && contains(n, nonce) }) {
		t.Error("el turno quedó cogido")
	}
	if _, err := os.Stat(sala.work(a)); !os.IsNotExist(err) {
		t.Error("quedó la carpeta de trabajo")
	}
}
