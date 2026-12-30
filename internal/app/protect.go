package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/store"
)

// unprotectedWarning es lo que ve el dueño; el motivo concreto queda en el registro.
const unprotectedWarning = "La carpeta de datos no se pudo proteger: no la dejes en un equipo con otras cuentas"

var errOtherOwner = errors.New("es de otra cuenta de este equipo, que podría cambiar sus permisos")

// sensitiveFiles se protegen también uno a uno, por si vienen de una carpeta que estaba abierta o
// la carpeta no se puede tocar. Los que acaban en -wal y -shm son partes de colmena.db mientras está en uso.
var sensitiveFiles = []string{"session.key", httpsKeyFile, "colmena.db", "colmena.db-wal", "colmena.db-shm", "colmena.db" + store.BeforeUpgrade, "colmena.db" + store.BeforeInstall}

// ownEntries es lo que Colmena crea en su carpeta de datos, además de lo que empieza por «colmena».
var ownEntries = []string{"session.key", "avatars", "backups", "cache", "cloud", "covers", "instances", "items", "modpacks", "playit", "runtimes", "sync", "templates", "textures", "trash"}

// protectDataDir deja la carpeta de datos solo para la cuenta que ejecuta Colmena. No poder hacerlo
// no impide arrancar: devuelve el aviso para el dueño y, en err, el motivo.
func protectDataDir(dir string) (warning string, err error) {
	if err := secureDir(dir); err != nil {
		return unprotectedWarning, err
	}
	return "", nil
}

// protectDataFiles hace lo mismo con los archivos sensibles que ya existen.
func protectDataFiles(dir string) (warning string, err error) {
	for _, name := range sensitiveFiles {
		serr := secureFile(filepath.Join(dir, name))
		if serr != nil && !errors.Is(serr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("%s: %w", name, serr))
		}
	}
	if err != nil {
		return unprotectedWarning, err
	}
	return "", nil
}

// onlyOurs comprueba que la carpeta es solo de Colmena. Cerrar una que comparte con otras cosas (la
// raíz de un disco, los juegos de la familia) dejaría a otras cuentas sin lo suyo.
func onlyOurs(dir string) error {
	if filepath.Dir(dir) == dir {
		return errors.New("es la raíz de un disco; usa una carpeta solo para Colmena")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "colmena") && !strings.HasPrefix(name, ".") && !slices.Contains(ownEntries, name) {
			return fmt.Errorf("tiene cosas que no son de Colmena (%s); usa una carpeta solo para Colmena", name)
		}
	}
	return nil
}
