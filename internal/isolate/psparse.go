package isolate

import (
	"strconv"
	"strings"
	"time"
)

// Este archivo no depende del sistema para poder probarlo en cualquier equipo, pero
// solo lo usa el respaldo de Unix genérico (isolate_unix.go), que mide con `ps`.

// psRow es una fila de `ps -A -o pgid=,rss=,time=`.
type psRow struct {
	pgid  int
	rssKB int
	cpu   time.Duration
}

// parsePS lee la salida de `ps -A -o pgid=,rss=,time=` y devuelve las filas del grupo.
// Las líneas que no se entienden se saltan: ps es de terceros y varía entre sistemas.
func parsePS(out string, pgid int) []psRow {
	var rows []psRow
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		g, err1 := strconv.Atoi(f[0])
		rss, err2 := strconv.Atoi(f[1])
		cpu, ok := parseCPUTime(f[2])
		if err1 != nil || err2 != nil || !ok || g != pgid {
			continue
		}
		rows = append(rows, psRow{pgid: g, rssKB: rss, cpu: cpu})
	}
	return rows
}

// parseCPUTime entiende "[[dd-]hh:]mm:ss[.cc]", el formato de ps en Linux, macOS y BSD.
func parseCPUTime(s string) (time.Duration, bool) {
	var days int
	if d, rest, found := strings.Cut(s, "-"); found {
		n, err := strconv.Atoi(d)
		if err != nil || n < 0 {
			return 0, false
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var seconds float64
	for i, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || v < 0 || (i < len(parts)-1 && strings.Contains(p, ".")) {
			return 0, false
		}
		seconds = seconds*60 + v
	}
	return time.Duration((seconds + float64(days)*86400) * float64(time.Second)), true
}
