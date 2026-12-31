//go:build !linux && !windows

package isolate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// Respaldo para macOS y otros Unix sin cgroups ni Job Objects. Agrupa los procesos del
// juego para poder cerrarlos juntos, pero no limita recursos. No hay Pdeathsig, así que si Colmena
// muere de golpe el juego sigue vivo: en macOS se le reconoce por una marca en su entorno y se cierra al
// volver a arrancar o antes de encender esa instancia. En los demás Unix no.

// markerEnv marca cada proceso del juego, como en Linux.
const markerEnv = "COLMENA_INSTANCE"

const noLimitsWarning = "este sistema no tiene aislamiento de recursos: los límites de RAM y CPU no se aplican"

type unixIsolator struct{ opts Options }

// New crea el aislador de Unix genérico.
func New(o Options) (Isolator, error) {
	// Lo que dejara una Colmena que murió de golpe. Si algo no se cierra, se reintenta al encender esa instancia.
	_ = sweep(markerEnv+"=", true)
	return unixIsolator{o}, nil
}

func (unixIsolator) Name() string { return "unix-pgroup" }

// Confinement: aquí no hay con qué cerrar el resto del equipo a un juego.
func (unixIsolator) Confinement() Confinement { return Confinement{Level: LevelUnsupported} }

type unixProcess struct {
	*base
	pgid   int
	closed bool // tras Close el número de grupo puede ser de otro programa
}

func (i unixIsolator) Start(spec Spec) (Process, error) {
	if err := i.opts.admit(i.Confinement()); err != nil {
		return nil, err
	}
	// Dos servidores sobre el mismo mundo lo dañarían.
	prefix := fmt.Sprintf("%s=%s-", markerEnv, spec.ID)
	if err := sweep(prefix, false); err != nil {
		return nil, err
	}
	spec.Env = append(slices.Clone(spec.Env), prefix+strconv.FormatInt(time.Now().UnixNano(), 10))
	b, err := launch(spec, &syscall.SysProcAttr{Setpgid: true})
	if err != nil {
		return nil, err
	}
	if spec.Limits != (Limits{}) {
		b.warnings = []string{noLimitsWarning}
	}
	go b.reap()
	return &unixProcess{base: b, pgid: b.PID()}, nil
}

func (p *unixProcess) Interrupt() error {
	select {
	case <-p.done:
		return errClosed
	default:
	}
	return ignoreGone(syscall.Kill(-p.pgid, syscall.SIGINT))
}

func (p *unixProcess) Kill() error {
	if p.closed {
		return errClosed
	}
	return ignoreGone(syscall.Kill(-p.pgid, syscall.SIGKILL))
}

// ignoreGone da por cerrado un grupo que ya no existe. macOS responde EPERM, no ESRCH, cuando solo quedan procesos
// terminados sin recoger; si de verdad quedara alguno vivo, Close lo dice al esperar a que el grupo desaparezca.
func ignoreGone(err error) error {
	if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
		return nil
	}
	return err
}

// groupGone dice si ya no queda ningún proceso en el grupo.
func (p *unixProcess) groupGone() bool {
	return errors.Is(syscall.Kill(-p.pgid, 0), syscall.ESRCH)
}

func (p *unixProcess) Usage() (Usage, error) {
	if p.closed {
		return Usage{}, errClosed
	}
	out, err := exec.Command("ps", "-A", "-o", "pgid=,rss=,time=").Output()
	if err != nil {
		return Usage{}, err
	}
	var u Usage
	var kb int
	for _, row := range parsePS(string(out), p.pgid) {
		u.CPUTime += row.cpu
		kb += row.rssKB
	}
	u.RAMMB = kb >> 10
	return u, nil
}

// OutOfMemory es siempre falso: sin límites no hay nadie que corte al juego por memoria.
func (p *unixProcess) OutOfMemory() bool { return false }

func (p *unixProcess) Close() error {
	var err error
	p.closeOnce.Do(func() {
		err = p.Kill()
		p.closed = true
		if !waitUntil(treeExitTimeout, p.groupGone) {
			err = errors.Join(err, errors.New("quedaron procesos sin cerrar"))
		}
		err = errors.Join(err, p.stdin.Close())
	})
	return err
}

func exitCode(state *os.ProcessState) int {
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return state.ExitCode()
}

// MaybeRunHelper no hace nada en Unix: las señales se envían directamente.
func MaybeRunHelper() {}

// TotalRAMMB devuelve la memoria física del equipo, o 0 si no se sabe.
func TotalRAMMB() int { return totalRAMMB() }

// FreeRAMMB devuelve la memoria que se puede usar, o 0 si no se sabe (solo se sabe en macOS).
func FreeRAMMB() int { return freeRAMMB() }
