// Package web incrusta la interfaz ya compilada en el ejecutable.
//
// La salida real vive en web/build (la genera Node y no se guarda en git).
// El patrón "build*" también abarca web/build-reserva, así que el programa
// siempre compila aunque nadie haya construido la interfaz.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:build*
var files embed.FS

const (
	builtDir    = "build"
	fallbackDir = "build-reserva"
)

// FS devuelve la interfaz compilada o, si no existe, la página de reserva.
func FS() (fs.FS, error) {
	if _, err := fs.Stat(files, builtDir+"/index.html"); err == nil {
		return fs.Sub(files, builtDir)
	}
	return fs.Sub(files, fallbackDir)
}
