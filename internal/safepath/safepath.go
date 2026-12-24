// Package safepath valida rutas relativas que vienen de una plantilla, de un zip o
// de un cliente antes de usarlas dentro de la carpeta de una instancia.
//
// Es la primera barrera (texto). La segunda es os.Root, con la que se abren los
// archivos y que impide salir de la carpeta también a través de enlaces simbólicos.
package safepath

import (
	"errors"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPath    = 512
	maxSegment = 200
)

var (
	errEmpty    = errors.New("la ruta está vacía")
	errLong     = errors.New("la ruta es demasiado larga")
	errAbsolute = errors.New("la ruta debe ser relativa a la instancia")
	errEscapes  = errors.New("la ruta se sale de la carpeta de la instancia")
	errChars    = errors.New("la ruta tiene caracteres no permitidos")
	errReserved = errors.New("la ruta usa un nombre reservado de Windows")
)

// Nombres de dispositivo de Windows. Se rechazan en todos los sistemas para que una
// plantilla se comporte igual en cualquiera.
var reserved = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true, "conin$": true, "conout$": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// Clean devuelve la ruta normalizada con "/" o un error si no es una ruta relativa
// segura. "." significa la propia carpeta de la instancia.
func Clean(p string) (string, error) {
	if p == "" {
		return "", errEmpty
	}
	if len(p) > maxPath {
		return "", errLong
	}
	if !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
		return "", errChars
	}
	p = strings.ReplaceAll(p, `\`, "/")
	if strings.HasPrefix(p, "/") {
		return "", errAbsolute
	}
	for segment := range strings.SplitSeq(p, "/") {
		if err := checkSegment(segment); err != nil {
			return "", err
		}
	}
	return path.Clean(p), nil
}

func checkSegment(s string) error {
	switch {
	case s == "" || s == ".":
		return nil
	case s == "..":
		return errEscapes
	case len(s) > maxSegment:
		return errLong
	case strings.ContainsAny(s, `<>:"|?*`): // ":" cubre también "C:" y los flujos NTFS
		return errChars
	case strings.HasSuffix(s, ".") || strings.HasSuffix(s, " "):
		return errChars // Windows los recorta: "a." y "a" serían el mismo archivo
	}
	base, _, _ := strings.Cut(strings.ToLower(s), ".")
	if reserved[strings.TrimSpace(base)] {
		return errReserved
	}
	return nil
}
