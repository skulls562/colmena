package server

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/java"
)

// tailLines es cuánto se conserva de lo que dice un instalador, para explicar un fallo.
const tailLines = 8

// runInstaller ejecuta el instalador de un cargador de mods en la carpeta de la instancia, sin
// shell y con opciones fijas. Si se cancela o se agota el tiempo, cierra todo su árbol.
func (p *Provider) runInstaller(ctx context.Context, job install.Job, name string, vm java.Runtime, args []string) error {
	proc, err := p.Isolator.Start(isolate.Spec{
		ID: job.Instance, Command: vm.Path, Dir: job.Dir, Root: job.Dir, Env: isolate.BaseEnv(),
		Args: append([]string{"-Djava.awt.headless=true", "-Dfile.encoding=UTF-8", "-jar", installJar}, args...),
	})
	if err != nil {
		return fmt.Errorf("abrir el instalador de %s: %w", name, err)
	}
	var tail []string
	var reading sync.WaitGroup
	reading.Go(func() {
		defer proc.Output().Close()
		// Que la lectura se corte solo deja sin detalle el mensaje de error.
		_ = console.ReadLines(proc.Output(), func(line string, _ bool) {
			if tail = append(tail, line); len(tail) > tailLines {
				tail = tail[1:]
			}
		})
	})
	stop := context.AfterFunc(ctx, func() { _ = proc.Kill() })
	code := proc.Wait()
	stop()
	closeErr := proc.Close()
	reading.Wait()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("el instalador de %s no terminó: %w", name, ctx.Err())
	case code != 0:
		return fmt.Errorf("el instalador de %s falló (código %d): %s", name, code, strings.Join(tail, " | "))
	}
	return closeErr
}
