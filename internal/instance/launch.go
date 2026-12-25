package instance

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/safepath"
	"github.com/skulls562/colmena/internal/template"
)

var shellExtensions = []string{".bat", ".cmd", ".ps1", ".sh"}

// launchSpec convierte la plantilla y los ajustes en el proceso exacto a lanzar. command es lo que dijo el
// proveedor, con lo que hace falta para abrir el paso a los jugadores.
func (i *Instance) launchSpec(c template.Context, start template.Start) (spec isolate.Spec, command install.Command, err error) {
	t := i.tpl
	command, err = i.program(c, start)
	if err != nil {
		return isolate.Spec{}, install.Command{}, err
	}
	spec = isolate.Spec{ID: i.id, Command: command.Path, Args: command.Args, Dir: i.workdir(start.Workdir), Root: i.dir, Limits: isolateLimits(c.Limits)}
	for _, arg := range start.Args {
		value, err := t.ExpandArg(arg, c)
		if err != nil {
			return isolate.Spec{}, install.Command{}, err
		}
		spec.Args = append(spec.Args, value)
	}
	spec.Env = isolate.BaseEnv()
	for key, value := range start.Env {
		value, err := t.Expand(value, c)
		if err != nil {
			return isolate.Spec{}, install.Command{}, err
		}
		spec.Env = append(spec.Env, key+"="+value)
	}
	return spec, command, nil
}

// program decide qué se ejecuta: lo dice el proveedor de la plantilla o su propio comando.
func (i *Instance) program(c template.Context, start template.Start) (install.Command, error) {
	if start.Provider != "" {
		return i.m.opts.Installer.Prepare(i.dir, i.tpl, c)
	}
	raw, err := i.tpl.Expand(start.Command, c)
	if err != nil {
		return install.Command{}, err
	}
	path, err := resolveCommand(i.dir, raw)
	return install.Command{Path: path}, err
}

// resolveCommand localiza el ejecutable: ruta absoluta (solo la de Colmena), ruta
// relativa a la instancia, o nombre suelto buscado en el PATH del sistema.
func resolveCommand(dir, command string) (string, error) {
	resolved := command
	switch {
	case filepath.IsAbs(command):
	case strings.ContainsAny(command, `/\`):
		clean, err := safepath.Clean(command)
		if err != nil {
			return "", err
		}
		resolved = filepath.Join(dir, filepath.FromSlash(clean))
		if runtime.GOOS == "windows" && filepath.Ext(resolved) == "" {
			resolved += ".exe"
		}
	default:
		found, err := exec.LookPath(command)
		if err != nil {
			return "", fmt.Errorf("no se encontró el programa «%s» en este equipo", command)
		}
		resolved = found
	}
	if slices.Contains(shellExtensions, strings.ToLower(filepath.Ext(resolved))) {
		return "", fmt.Errorf("«%s» es un script de shell y no se permite", filepath.Base(resolved))
	}
	if info, err := os.Stat(resolved); err != nil || info.IsDir() {
		return "", fmt.Errorf("no existe el programa «%s»", filepath.Base(resolved))
	}
	return resolved, nil
}
