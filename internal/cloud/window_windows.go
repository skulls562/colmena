package cloud

import (
	"os/exec"
	"syscall"
)

// hideWindow evita que se abra una consola cuando Colmena corre sin ella.
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
