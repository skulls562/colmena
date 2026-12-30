package tandem

import (
	"slices"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/cloud/cloudtest"
)

// tarda hace que la nube no enseñe a nadie lo que se suba desde ahora, menos los latidos y lo que diga ve.
func tarda(d *cloudtest.Drive, ve func(name string) bool) {
	known := d.Names("")
	d.Set(func(d *cloudtest.Drive) {
		d.Hide = func(name string) bool {
			return !slices.Contains(known, name) && !contains(name, "beat.") && !ve(name)
		}
	})
}

func muestra(d *cloudtest.Drive) { d.Set(func(d *cloudtest.Drive) { d.Hide = nil }) }

func nada(string) bool { return false }

func tomas(name string) bool { return contains(name, "claim.") }

// Una toma que la nube tarda en enseñar se suelta y se repite. La que vale tiene que quedar por encima: si empatara, al
// aparecer la primera, ya suelta, otro equipo creería que el servidor está libre y lo encendería a la vez.
func TestRetriedTurnGoesAboveTheHiddenOne(t *testing.T) {
	d, sala, portatil, a, b := dos(t, 0)
	tarda(d, nada)
	if err := sala.enciende(a, ""); code(err) != "sync.not_visible" {
		t.Fatal("la toma no se ve todavía:", err)
	}
	pasa(3*time.Minute, sala) // la suelta, y eso tampoco se ve
	if l := sala.Service.read(sala.get(a)); l.Trying != nil {
		t.Fatalf("%+v", l)
	}
	hidden := []string{}
	for _, name := range d.Names("") {
		if d.Hide(name) {
			hidden = append(hidden, name)
		}
	}
	if len(hidden) < 2 {
		t.Fatal("debían quedar ocultas la toma y su suelta:", hidden)
	}
	d.Set(func(d *cloudtest.Drive) { d.Hide = func(name string) bool { return slices.Contains(hidden, name) } })
	must(t, sala.enciende(a, ""))
	muestra(d)
	pasa(2*time.Minute, sala, portatil)
	if w := portatil.where(b); w != WhereElsewhere {
		t.Errorf("el portátil lo ve %s", w)
	}
	if err := portatil.enciende(b, ""); err == nil {
		t.Error("encendido en los dos a la vez")
	}
	if !sala.inst(a).Online() || sala.Service.read(sala.get(a)).Held == nil {
		t.Error("la sala perdió su turno")
	}
}

// Volver a encender antes de que la nube enseñe lo último que subió este equipo no puede traer lo anterior.
func TestOwnHiddenPointIsNotRolledBack(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	const file = "mundo/region/r.0.0.mca"
	must(t, sala.enciende(a, ""))
	sala.write(a, file, "v2")
	tarda(d, tomas)
	sala.sube(a)
	if err := sala.enciende(a, ""); code(err) != "sync.not_visible" {
		t.Error("encendió sin ver lo último:", err)
	}
	if got := sala.read(a, file); got != "v2" || len(sala.aparte(a)) != 0 {
		t.Errorf("mundo %q, aparte %v", got, sala.aparte(a))
	}
	muestra(d)
	pasa(time.Minute, sala) // la negativa se recuerda unos segundos
	must(t, sala.enciende(a, ""))
	if got := sala.read(a, file); got != "v2" || len(sala.aparte(a)) != 0 {
		t.Errorf("mundo %q, aparte %v", got, sala.aparte(a))
	}
	sala.sube(a)
}

// Lo mismo con la primera subida, cuando no hay ninguna anterior: antes encendía y ya no volvía a guardar nunca.
func TestOwnHiddenFirstPoint(t *testing.T) {
	d := cloudtest.New()
	sala := newPC(t, d, "PC de la sala", 0)
	a := sala.create()
	sala.write(a, "mundo/region/r.0.0.mca", "v1")
	tarda(d, tomas)
	must(t, sala.Enable(ctx, a))
	pasa(4*time.Minute, sala)
	if l := sala.Service.read(sala.get(a)); l.Held != nil || l.SavedAt == nil {
		t.Fatalf("no se subió: %+v", l)
	}
	if err := sala.enciende(a, ""); code(err) != "sync.not_visible" {
		t.Error("encendió sin ver lo último:", err)
	}
	muestra(d)
	pasa(time.Minute, sala) // la negativa se recuerda unos segundos
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "v2")
	sala.sube(a)
	if err := sala.get(a).problem; err != nil {
		t.Error(err)
	}
}

// Quien siguió jugando sin Internet justo después de soltar su turno sigue donde estaba: no hay otro equipo del que apartarse.
func TestOfflineAfterOwnHiddenRelease(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	const file = "mundo/region/r.0.0.mca"
	must(t, sala.enciende(a, ""))
	sala.write(a, file, "v2")
	tarda(d, tomas)
	sala.sube(a)
	sala.net.Offline(true)
	must(t, sala.enciende(a, "offline"))
	sala.write(a, file, "v3")
	sala.net.Offline(false)
	pasa(3*time.Minute, sala)
	if l := sala.Service.read(sala.get(a)); l.Held == nil || l.Loose || l.Evicted {
		t.Errorf("no recuperó el turno: %+v, %v", l, sala.get(a).problem)
	}
	if got := sala.read(a, file); got != "v3" || len(sala.aparte(a)) != 0 {
		t.Errorf("mundo %q, aparte %v", got, sala.aparte(a))
	}
	muestra(d)
	sala.sube(a)
}
