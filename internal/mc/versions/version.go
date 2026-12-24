package versions

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

var (
	// releasePattern son las versiones publicadas: 1.21.11, 26.3. Fuera quedan pruebas y candidatas.
	releasePattern = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){1,2}$`)
	// idPattern es lo que se admite como versión en una dirección.
	idPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,40}$`)
)

// Latest pide la versión estable más nueva del software elegido.
const Latest = "latest"

// IsRelease indica si es una versión publicada de Minecraft (ni prueba ni candidata).
func IsRelease(id string) bool { return releasePattern.MatchString(id) }

// Compare ordena dos versiones número a número; lo que no es un número cuenta como 0, así que
// solo tiene sentido con versiones publicadas.
func Compare(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		if c := cmp.Compare(part(x, i), part(y, i)); c != 0 {
			return c
		}
	}
	return 0
}

func part(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(parts[i]) // si no es un número, 0
	return n
}

// JavaFor es la versión de Java que pide una versión de Minecraft según la tabla conocida. La
// fuente oficial es el campo javaVersion de Mojang; esto sirve para las listas y sin conexión.
func JavaFor(mc string) int {
	for _, row := range []struct {
		from string
		java int
	}{{"26.1", 25}, {"1.20.5", 21}, {"1.18", 17}, {"1.17", 16}} {
		if Compare(mc, row.from) >= 0 {
			return row.java
		}
	}
	return 8
}
