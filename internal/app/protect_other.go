//go:build !windows

package app

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

const (
	othersPerm   = 0o077 // cualquier permiso para el grupo o para los demás
	dataFilePerm = 0o600
)

func secureDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm()&othersPerm == 0 {
		return err
	}
	if info.Mode()&fs.ModeSticky != 0 {
		return errors.New("es una carpeta compartida, como /tmp; usa una solo para Colmena")
	}
	if err := onlyOurs(dir); err != nil {
		return err
	}
	return restrict(dir, info, dataDirPerm)
}

func secureFile(path string) error {
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&othersPerm == 0 {
		return err
	}
	return restrict(path, info, dataFilePerm)
}

// restrict cambia el modo si el dueño somos nosotros y comprueba que el disco lo guardó: exFAT y
// algunas unidades de red lo aceptan sin hacer nada.
func restrict(path string, info fs.FileInfo, perm fs.FileMode) error {
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return errOtherOwner
	}
	if err := os.Chmod(path, perm); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&othersPerm != 0 {
		return errors.New("el disco no guarda permisos")
	}
	return nil
}
