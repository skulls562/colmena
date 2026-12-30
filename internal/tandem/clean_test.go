package tandem

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRetain(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	at := func(n int, nonce string, age time.Duration) stored {
		x := stored{point: ref{Epoch: 1, N: n, Nonce: nonce, ID: "x"}}
		if age >= 0 {
			x.at = now.Add(-age)
		}
		return x
	}
	day := 24 * time.Hour
	data := []stored{
		at(1, "aaaaaaaa", 20*day), // viejo
		at(2, "aaaaaaaa", 5*day+2*time.Hour),
		at(3, "aaaaaaaa", 5*day), // el último de su día
		at(4, "aaaaaaaa", 5*time.Hour),
		at(5, "aaaaaaaa", 3*time.Hour),
		at(6, "aaaaaaaa", 2*time.Hour),
		at(7, "aaaaaaaa", time.Hour),
		at(8, "aaaaaaaa", 0),
		at(5, "bbbbbbbb", 29*day), // de quien perdió el turno
		at(6, "bbbbbbbb", 31*day),
		at(9, "bbbbbbbb", -1), // sin fecha no se sabe si es viejo
	}
	slices.SortFunc(data, func(a, b stored) int { return a.point.N - b.point.N })
	last := ref{Epoch: 1, N: 8, Nonce: "aaaaaaaa", ID: "x"}
	keep, drop := retain(data, table{Point: last}, ref{Epoch: 1, N: 1, Nonce: "aaaaaaaa", ID: "x"}, now)
	var got []string
	for _, r := range drop {
		got = append(got, fmt.Sprintf("%d%s", r.N, r.Nonce[:1]))
	}
	slices.Sort(got)
	if want := []string{"2a", "4a", "5a", "6b"}; !slices.Equal(got, want) {
		t.Errorf("borra %v; quería %v (conserva %v)", got, want, keep)
	}
}

// Jugar muchos días no llena la nube, y lo que queda se puede seguir abriendo.
func TestCloudDoesNotGrowForever(t *testing.T) {
	d, sala, portatil, a, b := dos(t, 0)
	must(t, sala.enciende(a, ""))
	for i := range 40 {
		sala.write(a, "mundo/region/r.0.0.mca", strings.Repeat(fmt.Sprint("vuelta ", i, " "), 50))
		pasa(6*time.Minute, sala)
		d.Advance(6 * time.Hour)
		pasa(2*time.Minute, sala)
	}
	sala.sube(a)
	points, packs := 0, 0
	for _, n := range d.Names("") {
		if contains(n, "point.") {
			points++
		}
		if contains(n, "pack.") {
			packs++
		}
	}
	if points < keepLast || points > keepLast+keepDays+6 || packs > points+8 {
		t.Errorf("quedan %d puntos y %d paquetes", points, packs)
	}
	must(t, portatil.enciende(b, ""))
	if got := portatil.read(b, "mundo/region/r.0.0.mca"); !contains(got, "vuelta 39") {
		t.Errorf("%q", got)
	}
}

// Si no se puede leer un punto no se sabe qué paquetes nombra: no se borra ninguno.
func TestUnreadablePointDeletesNothing(t *testing.T) {
	d, sala, _, a, _ := dos(t, 0)
	must(t, sala.enciende(a, ""))
	for i := range 4 {
		sala.write(a, "mundo/region/r.0.0.mca", fmt.Sprint("vuelta ", i))
		pasa(6*time.Minute, sala)
	}
	sv := sala.get(a)
	table := readTable(sala.Sealer, sala.work(a))
	// Otro punto, dañado, de los que se conservan; y sin la copia leída de este disco.
	d.Edit(func(name string, data []byte) []byte {
		if contains(name, "point.") && !contains(name, table.Point.String()) {
			return []byte("roto")
		}
		return data
	})
	sala.forgetPoints(sv, map[string]bool{})
	d.Advance(48 * time.Hour)
	pasa(3*time.Minute, sala)
	before := d.Names("sync/data")
	remote, err := sala.Cloud.Open(ctx, user)
	must(t, err)
	j := &job{s: sala.Service, sv: sv}
	if err := j.cleanData(ctx, remote, d.Now()); err == nil {
		t.Error("debía decir que no pudo leer un punto")
	}
	if after := d.Names("sync/data"); !slices.Equal(before, after) {
		t.Errorf("se borró algo:\n%v\n%v", before, after)
	}
}
