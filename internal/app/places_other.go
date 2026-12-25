//go:build !windows

package app

import (
	"github.com/skulls562/colmena/internal/api"
	"github.com/skulls562/colmena/internal/instance"
)

// Fuera de Windows los servidores van siempre en la carpeta de datos: Landlock y el servicio de systemd solo dejan esa.
func newPlaces() instance.Places { return nil }

func newFolders() api.Folders { return nil }
