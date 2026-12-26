package firewall

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const queryTimeout = 30 * time.Second

// New prepara la consulta para este ejecutable y los Java de la carpeta de datos.
func New(dataDir string) *Service {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return &Service{exe: exe, runtimes: filepath.Join(dataDir, "runtimes"), run: powershell}
}

func powershell(ctx context.Context, encoded string, elevated bool) (string, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	exe := filepath.Join(system, `WindowsPowerShell\v1.0\powershell.exe`)
	args := "-NoProfile -NonInteractive -WindowStyle Hidden -EncodedCommand " + encoded
	if elevated {
		verb, _ := windows.UTF16PtrFromString("runas")
		file, err := windows.UTF16PtrFromString(exe)
		if err != nil {
			return "", err
		}
		params, err := windows.UTF16PtrFromString(args)
		if err != nil {
			return "", err
		}
		// Espera a que la persona conteste al aviso de Windows: en otra goroutine, para no dejar colgada la
		// petición. Si lo rechaza, la regla sigue faltando y el panel ofrece reintentar.
		go func() { _ = windows.ShellExecute(0, verb, file, params, nil, windows.SW_HIDE) }()
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" ` + args, HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	return string(out), err
}
