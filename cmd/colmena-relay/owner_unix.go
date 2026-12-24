//go:build unix

package main

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// checkOwner evita que root use los datos de otro usuario: los archivos que creara serían suyos y
// el servicio ya no podría escribir en ellos.
func checkOwner(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || os.Geteuid() != 0 {
		return nil // si falta la carpeta, lo dirá Open
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return nil
	}
	name := strconv.Itoa(int(st.Uid))
	if u, err := user.LookupId(name); err == nil {
		name = u.Username
	}
	return fmt.Errorf("los datos son del usuario %s; repite la orden con «sudo -u %s colmena-relay ...»", name, name)
}
