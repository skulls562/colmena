package isolate

import (
	"testing"
	"time"
)

func TestParseCPUTime(t *testing.T) {
	good := map[string]time.Duration{
		"0:00.50":    500 * time.Millisecond,
		"00:00:05":   5 * time.Second,
		"1:02:03.5":  time.Hour + 2*time.Minute + 3500*time.Millisecond,
		"2-01:00:00": 49 * time.Hour,
		"12:30":      12*time.Minute + 30*time.Second,
	}
	for in, want := range good {
		if got, ok := parseCPUTime(in); !ok || got != want {
			t.Errorf("%q: %v, %v; esperaba %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "5", "a:b", "1:2:3:4", "x-1:00", "-1-00:00", "1.5:00:00", "-1:00"} {
		if _, ok := parseCPUTime(bad); ok {
			t.Errorf("%q no es un tiempo válido", bad)
		}
	}
}

func TestParsePSKeepsOnlyTheGroup(t *testing.T) {
	out := "  100   2048   0:01.50\n  200   9999   0:09.00\n  100   1024 1:00:00\n\nbasura\n  100 x 0:00.10\n  100 5 mal\n"
	rows := parsePS(out, 100)
	if len(rows) != 2 || rows[0].rssKB != 2048 || rows[0].cpu != 1500*time.Millisecond ||
		rows[1].rssKB != 1024 || rows[1].cpu != time.Hour {
		t.Errorf("filas: %+v", rows)
	}
	if rows := parsePS(out, 7); len(rows) != 0 {
		t.Errorf("grupo inexistente: %+v", rows)
	}
}
