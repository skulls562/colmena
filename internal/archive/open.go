package archive

import (
	"errors"
	"io/fs"
	"os"
)

// ErrNotRegular indica que no es un archivo normal.
var ErrNotRegular = errors.New("no es un archivo normal")

// OpenRegular abre un archivo normal para leerlo. El juego controla su carpeta: podría poner
// ahí una tubería o un dispositivo, también entre una comprobación y la apertura, así que se
// abre sin esperar y se mira lo que se abrió de verdad.
func OpenRegular(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = ErrNotRegular
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// ErrNotDir indica que no es una carpeta.
var ErrNotDir = errors.New("no es una carpeta")

// OpenDir abre una carpeta de la instancia ("." es la propia raíz) para listarla. Como OpenRegular,
// no espera si el juego puso en su lugar una tubería: os.Root.OpenRoot la abre sin O_DIRECTORY y en
// Linux se quedaba bloqueado para siempre.
func OpenDir(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.IsDir() {
		err = ErrNotDir
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
