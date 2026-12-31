package isolate

import (
	"strconv"
	"strings"
)

// Solo lo usa macOS; sin etiqueta de sistema para poder probarlo en cualquiera.

// availableMB saca de «vm_stat» la memoria que se puede usar: la libre y la que el sistema suelta en cuanto se pide
// (inactiva y especulativa). Devuelve 0 si no entiende la salida.
func availableMB(out string) int {
	const marker = "page size of "
	_, rest, found := strings.Cut(out, marker)
	if !found {
		return 0
	}
	size, _, _ := strings.Cut(rest, " ")
	page, err := strconv.Atoi(size)
	if err != nil {
		return 0
	}
	var pages int
	for line := range strings.Lines(out) {
		name, value, _ := strings.Cut(line, ":")
		switch name {
		case "Pages free", "Pages inactive", "Pages speculative":
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(value), "."))
			if err != nil {
				return 0
			}
			pages += n
		}
	}
	return int(int64(pages) * int64(page) >> 20)
}
