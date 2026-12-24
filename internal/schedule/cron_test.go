package schedule

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestCronNext(t *testing.T) {
	cases := []struct{ expr, zone, from, want string }{
		{"0 4 * * *", "America/Bogota", "2026-12-23T03:59:59-05:00", "2026-12-23T04:00:00-05:00"},
		{"0 4 * * *", "America/Bogota", "2026-12-23T04:00:00-05:00", "2026-12-24T04:00:00-05:00"},
		{"*/15 * * * *", "UTC", "2026-01-01T00:14:30Z", "2026-01-01T00:15:00Z"},
		{"5/20 * * * *", "UTC", "2026-01-01T00:06:00Z", "2026-01-01T00:25:00Z"},
		{"30 8-18/5 * * 1-5", "UTC", "2026-01-02T18:31:00Z", "2026-01-05T08:30:00Z"},
		{"0 0 1 1 *", "UTC", "2026-01-01T00:00:00Z", "2027-01-01T00:00:00Z"},
		{"0 0 29 2 *", "UTC", "2026-01-01T00:00:00Z", "2028-02-29T00:00:00Z"},
		{"0 0 * * 7", "UTC", "2026-12-23T00:00:00Z", "2026-12-27T00:00:00Z"},
		{"0 0 * * 0", "UTC", "2026-12-23T00:00:00Z", "2026-12-27T00:00:00Z"},
		// Día del mes o de la semana, el que llegue antes.
		{"0 0 25 * 4", "UTC", "2026-12-23T00:00:00Z", "2026-12-24T00:00:00Z"},
		{"0 0 24 * 5", "UTC", "2026-12-24T00:00:00Z", "2026-12-25T00:00:00Z"},
		// Cambio de hora en Nueva York: el 8 de marzo de 2026 no existen las 2:30...
		{"30 2 * * *", "America/New_York", "2026-03-08T00:00:00-05:00", "2026-03-08T03:00:00-04:00"},
		{"30 2 * * *", "America/New_York", "2026-03-08T03:00:00-04:00", "2026-03-09T02:30:00-04:00"},
		{"*/30 * * * *", "America/New_York", "2026-03-08T01:30:00-05:00", "2026-03-08T03:00:00-04:00"},
		// ...y el 1 de noviembre la 1:30 pasa dos veces.
		{"30 1 * * *", "America/New_York", "2026-11-01T00:00:00-04:00", "2026-11-01T01:30:00-04:00"},
		{"30 1 * * *", "America/New_York", "2026-11-01T01:30:00-04:00", "2026-11-02T01:30:00-05:00"},
		{"*/30 * * * *", "America/New_York", "2026-11-01T01:30:00-04:00", "2026-11-01T01:00:00-05:00"},
		{"*/30 * * * *", "America/New_York", "2026-11-01T01:30:00-05:00", "2026-11-01T02:00:00-05:00"},
		// Zona con cambio de media hora.
		{"15 2 * * *", "Australia/Lord_Howe", "2026-10-04T00:00:00+10:30", "2026-10-04T02:30:00+11:00"},
	}
	for _, c := range cases {
		parsed, err := parseCron(c.expr)
		if err != nil {
			t.Fatalf("%s: %v", c.expr, err)
		}
		from, _ := time.Parse(time.RFC3339, c.from)
		if got := parsed.next(from, zone(t, c.zone)).Format(time.RFC3339); got != c.want {
			t.Errorf("%s en %s desde %s = %s; quería %s", c.expr, c.zone, c.from, got, c.want)
		}
	}
}

func TestCronAlwaysAdvances(t *testing.T) {
	loc := zone(t, "Europe/Madrid")
	c, _ := parseCron("*/7 * * * *")
	at := time.Date(2026, 3, 28, 0, 0, 0, 0, loc)
	for range 2000 {
		next := c.next(at, loc)
		if !next.After(at) || next.Sub(at) > 8*time.Minute {
			t.Fatalf("de %v a %v", at, next)
		}
		at = next
	}
}

func TestCronRejects(t *testing.T) {
	for _, bad := range []string{
		"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8", "5-1 * * * *", "*/0 * * * *", "a * * * *",
		"-1 * * * *", "+5 * * * *", "1,,2 * * * *", "1- * * * *", "*/x * * * *", "@daily", "TZ=UTC 0 0 * * *", "0 0 31 2 *", "0 0 30 2 *", strings.Repeat("1,", 200) + "1 * * * *",
	} {
		if _, err := parseCron(bad); err == nil {
			t.Errorf("%q aceptado", bad)
		}
	}
}
