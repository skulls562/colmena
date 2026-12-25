package server

import (
	"errors"
	"os"

	"github.com/skulls562/colmena/internal/mc/props"
)

// HasWorld indica si ya hay un mundo empezado en la carpeta de una instancia.
func HasWorld(dir string) bool {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	return hasWorld(root)
}

// Installation lee lo instalado en la carpeta de una instancia.
func Installation(dir string) (Installed, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Installed{}, err
	}
	defer root.Close()
	return ReadLock(root)
}

// quieted son los servicios de red que abre el propio juego con un puerto fijo: en una copia chocarían con los
// de la original, o se podría administrar la copia con su misma clave.
var quieted = map[string]string{"enable-rcon": "false", "enable-query": "false", "management-server-enabled": "false"}

// Detach separa una copia de su original: escucha solo en este equipo, salvo que network sea true, y no abre
// más puertos que el del juego. Lo que hubiera de la portería de la original se olvida.
func Detach(dir string, network bool) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	now, err := ReadLock(root)
	if err != nil {
		return err
	}
	if now, err = syncRealIP(root, now, false); err != nil {
		return err
	}
	applied := map[string]string{}
	for key, value := range now.Applied {
		if key != props.ServerIP {
			applied[key] = value
		}
	}
	_, file, err := Properties(root, now.MCVersion)
	if err != nil {
		return err
	}
	changes := map[string]string{props.ServerIP: Loopback}
	if network {
		changes[props.ServerIP] = ""
	}
	for key, value := range quieted {
		if _, there := file.Get(key); there {
			changes[key] = value
		}
	}
	return errors.Join(replace(root, props.FileName, file.With(changes).Bytes()), writeLock(root, now.with(applied)))
}
