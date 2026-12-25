//go:build !windows

// Command colmena-app es la aplicación de Colmena para Windows. En los demás sistemas el panel se abre en el navegador.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "colmena-app solo existe para Windows; aquí abre el panel en tu navegador.")
	os.Exit(1)
}
