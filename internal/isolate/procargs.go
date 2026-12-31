package isolate

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// Este archivo no depende del sistema para poder probarlo en cualquier equipo, pero solo lo usa macOS
// (orphans_darwin.go), para encontrar los juegos que quedaron vivos.

// envValue busca en una respuesta de «kern.procargs2» la variable que empieza por prefix y la devuelve entera, o "".
// El formato es: número de argumentos, ruta del programa, ceros de relleno, argumentos y entorno, todos acabados en cero.
func envValue(data []byte, prefix string) string {
	if len(data) < 4 {
		return ""
	}
	argc := int(int32(binary.LittleEndian.Uint32(data)))
	_, rest, found := bytes.Cut(data[4:], []byte{0})
	if !found || argc < 0 {
		return ""
	}
	parts := strings.Split(string(bytes.TrimLeft(rest, "\x00")), "\x00")
	// Un argumento puede parecer la marca: solo cuenta lo que viene después de todos ellos.
	for _, env := range parts[min(argc, len(parts)):] {
		if env == "" {
			break
		}
		if strings.HasPrefix(env, prefix) {
			return env
		}
	}
	return ""
}
