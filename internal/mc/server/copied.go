package server

import (
	"context"
	"errors"
	"os"
	"path"
	"runtime"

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

// Ready prepara para este equipo un servidor instalado en otro: baja el Java que anotó su instalación. Con reinstall no
// está el archivo con el que se arranca aquí, como el de Forge que es distinto en cada sistema, y hay que instalar encima.
func (m *Module) Ready(ctx context.Context, dir string, step func(string)) (reinstall bool, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	now, err := ReadLock(root)
	if errors.Is(err, ErrNotInstalled) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := m.Inspector.Java.Ensure(ctx, now.JavaMajor, step); err != nil {
		return false, err
	}
	if now.Launch.ArgsDir != "" {
		return !isFile(root, path.Join(now.Launch.ArgsDir, argsFile(runtime.GOOS))), nil
	}
	return !isFile(root, now.Launch.Jar), nil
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
