// Package isolate lanza procesos de juego aislados: con límites de recursos y con
// la garantía de poder cerrar el árbol completo de subprocesos.
//
// Cada sistema operativo tiene su implementación (Job Objects en Windows; grupo de
// procesos y cgroups v2 en Linux). Otros motores, como contenedores, pueden añadirse
// implementando Isolator.
package isolate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Spec describe el proceso a lanzar. Los argumentos se pasan tal cual, sin shell.
type Spec struct {
	// ID identifica la instancia; solo letras y números.
	ID      string
	Command string
	Args    []string
	Env     []string
	Dir     string
	// Root es la carpeta de la instancia: lo único que puede cambiar un juego confinado. Dir está dentro.
	Root   string
	Limits Limits
}

// Limits son los recursos máximos del árbol de procesos. Cero es sin límite.
type Limits struct {
	RAMMB int
	// CPUPercent es el porcentaje del equipo entero (1-100).
	CPUPercent int
}

// Usage es el consumo del árbol completo.
type Usage struct {
	CPUTime time.Duration
	RAMMB   int
}

// Isolator lanza procesos aislados.
type Isolator interface {
	Name() string
	// Confinement dice si este equipo cierra a cada juego lo que no es suyo.
	Confinement() Confinement
	Start(Spec) (Process, error)
}

// Process es un árbol de procesos en marcha. Sus métodos se pueden llamar a la vez
// desde varias goroutines.
type Process interface {
	PID() int
	Stdin() io.Writer
	// Output es la salida estándar y la de errores, mezcladas en orden. Quien la lee la cierra.
	Output() io.ReadCloser
	// Wait espera a que termine el proceso principal y devuelve su código de salida.
	Wait() int
	// Interrupt pide un cierre limpio, como Ctrl+C en la consola del juego.
	Interrupt() error
	// Kill cierra a la fuerza el árbol completo.
	Kill() error
	Usage() (Usage, error)
	// Warnings explica qué protecciones no se pudieron aplicar.
	Warnings() []string
	// OutOfMemory indica si el árbol agotó su límite de memoria. Es fiable tras Close.
	OutOfMemory() bool
	// Close cierra lo que quede del árbol y libera recursos. Llámalo tras Wait.
	Close() error
}

var errClosed = errors.New("el proceso ya terminó")

// treeExitTimeout es lo que se espera a que el sistema retire los procesos cerrados.
const treeExitTimeout = 5 * time.Second

// base es la parte común a todos los sistemas: tuberías y espera.
type base struct {
	cmd      *exec.Cmd
	stdin    *os.File
	output   *os.File
	done     chan struct{}
	exitCode int
	warnings []string

	closeOnce sync.Once
}

// launch arranca el proceso con la entrada y la salida conectadas a tuberías. Usa
// os.Pipe (no StdoutPipe) para que Wait no dependa de que un subproceso cierre la salida. extra son
// archivos que hereda además, desde el descriptor 3.
func launch(spec Spec, attr *syscall.SysProcAttr, extra ...*os.File) (*base, error) {
	inRead, inWrite, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("crear la entrada: %w", err)
	}
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		inRead.Close()
		inWrite.Close()
		return nil, fmt.Errorf("crear la salida: %w", err)
	}
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir, cmd.Env, cmd.SysProcAttr, cmd.ExtraFiles = spec.Dir, spec.Env, attr, extra
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inRead, outWrite, outWrite
	err = cmd.Start()
	inRead.Close()
	outWrite.Close()
	if err != nil {
		inWrite.Close()
		outRead.Close()
		return nil, fmt.Errorf("lanzar el proceso: %w", err)
	}
	return &base{cmd: cmd, stdin: inWrite, output: outRead, done: make(chan struct{})}, nil
}

// reap espera al proceso principal. Se ejecuta una sola vez.
func (b *base) reap() {
	defer close(b.done)
	state, err := b.cmd.Process.Wait()
	if err != nil {
		b.exitCode = -1
		return
	}
	b.exitCode = exitCode(state)
}

func (b *base) PID() int              { return b.cmd.Process.Pid }
func (b *base) Stdin() io.Writer      { return b.stdin }
func (b *base) Output() io.ReadCloser { return b.output }
func (b *base) Warnings() []string    { return b.warnings }

func (b *base) Wait() int {
	<-b.done
	return b.exitCode
}

// waitUntil espera a que cond se cumpla o venza el plazo.
func waitUntil(timeout time.Duration, cond func() bool) bool {
	for deadline := time.Now().Add(timeout); ; time.Sleep(10 * time.Millisecond) {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}
