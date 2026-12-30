package instance

import (
	"testing"
	"time"
	_ "time/tzdata"
)

// La zona se dice por su nombre solo si da la misma hora con la que corren las tareas.
func TestNameZone(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	load := func(name string) *time.Location {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	for _, c := range []struct {
		local      *time.Location
		candidates []string
		want       string
	}{
		{time.UTC, []string{"", "Etc/UTC"}, "Etc/UTC"},
		{time.UTC, nil, "UTC"},
		{load("America/Bogota"), []string{"America/Bogota"}, "America/Bogota"},
		{load("Europe/Madrid"), []string{"Europe/Madrid"}, "Europe/Madrid"},
		{load("Europe/Madrid"), []string{"Africa/Lagos", "Europe/Paris"}, "Europe/Paris"}, // Lagos solo coincide en invierno
		{load("America/Bogota"), []string{"Local", "no/existe", "UTC"}, "Etc/GMT+5"},
		{time.FixedZone("", 5*3600+1800), nil, "+05:30"},
		{time.FixedZone("", -3*3600-1800), nil, "-03:30"},
	} {
		if got := nameZone(c.local, c.candidates, now); got != c.want {
			t.Errorf("%v %v: %q, quería %q", c.local, c.candidates, got, c.want)
		}
	}
	if got := zoneName("Asia/Tokyo"); got != "Asia/Tokyo" {
		t.Error(got)
	}
	if got := zoneName(""); got == "" || got == "Local" || got != systemZone() {
		t.Errorf("%q", got)
	}
	if loc, err := time.LoadLocation(systemZone()); err == nil && !sameClock(time.Local, loc, now) {
		t.Error("la zona anunciada no es la de este equipo:", systemZone())
	}
	t.Log(systemZone())
}
