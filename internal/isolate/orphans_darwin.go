package isolate

import (
	"errors"
	"os"
	"slices"
	"syscall"

	"golang.org/x/sys/unix"
)

// En macOS no hay Pdeathsig: si Colmena muere de golpe, los juegos siguen vivos. Cada uno lleva una marca en su
// entorno y, al volver a arrancar, se buscan por ella.

const zombie = 5 // SZOMB de <sys/proc.h>

// marked devuelve los procesos de esta cuenta cuya marca empieza por prefix. Con orphaned, solo los que se quedaron
// sin padre: los de otra Colmena que siga en marcha tienen el suyo.
func marked(prefix string, orphaned bool) []int {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	var pids []int
	for _, p := range procs {
		pid := int(p.Proc.P_pid)
		if pid == os.Getpid() || p.Proc.P_stat == zombie || int(p.Eproc.Ucred.Uid) != os.Getuid() || orphaned && p.Eproc.Ppid != 1 {
			continue
		}
		// De los programas protegidos del sistema no se ve el entorno: no son juegos.
		data, err := unix.SysctlRaw("kern.procargs2", pid)
		if err == nil && envValue(data, prefix) != "" {
			pids = append(pids, pid)
		}
	}
	return pids
}

// sweep cierra los procesos marcados. Primero lo pide, para que un servidor de Minecraft guarde el mundo, y si no
// basta los corta.
func sweep(prefix string, orphaned bool) error {
	signaled := []int{}
	gone := func(sig syscall.Signal, every bool) func() bool {
		return func() bool {
			found := marked(prefix, orphaned)
			for _, pid := range found {
				if every || !slices.Contains(signaled, pid) {
					signaled = append(signaled, pid)
					_ = syscall.Kill(pid, sig)
				}
			}
			return len(found) == 0
		}
	}
	if waitUntil(treeExitTimeout, gone(syscall.SIGTERM, false)) || waitUntil(treeExitTimeout, gone(syscall.SIGKILL, true)) {
		return nil
	}
	return errors.New("sigue vivo un proceso anterior de esta instancia y no se pudo cerrar")
}
