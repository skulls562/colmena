package instance

import (
	"context"
	"fmt"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

// DefaultIdleMinutes es lo que se espera sin jugadores antes de apagar, si no se dice otra cosa.
const (
	DefaultIdleMinutes = 15
	maxIdleMinutes     = 24 * 60
)

// Wake enciende el servidor cuando intenta entrar alguien que puede, y lo apaga si se queda vacío.
type Wake struct {
	On bool `json:"on"`
	// IdleMinutes sin jugadores apagan el servidor; 0, nunca.
	IdleMinutes int `json:"idle_minutes"`
}

// Waker es lo que usa quien escucha mientras la instancia está apagada.
type Waker interface {
	// Ready dice si se puede encender ahora.
	Ready() bool
	Wake()
}

// Wake es la opción elegida.
func (i *Instance) Wake() Wake {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cfg.Wake
}

// Asleep indica que está apagada con su puerto atendido por Colmena.
func (i *Instance) Asleep() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.sleep != nil
}

// SetWake cambia la opción. Vale al momento.
func (m *Manager) SetWake(ctx context.Context, id string, w Wake) error {
	i, err := m.Get(id)
	if err != nil {
		return err
	}
	if w.IdleMinutes < 0 || w.IdleMinutes > maxIdleMinutes {
		return invalid("idle_minutes", "entre 0 (no apagar) y %d minutos", maxIdleMinutes)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.deleted {
		return errNotFound
	}
	if _, ok := i.tpl.GatePort(); !ok || m.opts.Sleepers == nil {
		return conflict("esta instancia no admite encenderse al entrar")
	}
	cfg := i.cfg
	cfg.Wake, cfg.Off = w, false
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := m.save(ctx, i.id, cfg, i.createdAt, now); err != nil {
		return err
	}
	i.cfg, i.updatedAt = cfg, now
	if i.run != nil {
		i.run.emptySince = time.Time{}
	}
	i.resleep()
	return nil
}

// resleep deja el puerto atendido si la instancia está apagada y lo pide, y si no, lo suelta.
// Llamar con mu.
func (i *Instance) resleep() {
	i.unsleep()
	port, ok := i.tpl.GatePort()
	if !ok || !i.cfg.Wake.On || i.cfg.Off || i.m.opts.Sleepers == nil || i.deleted || i.m.closing.Load() ||
		!i.idle() || i.state != StateStopped || i.cfg.Install.Status != InstallReady || i.broken != "" {
		return
	}
	release, err := i.m.opts.Sleepers(Door{
		Instance: i.id, Gated: i.cfg.Gate.On, Public: i.cfg.Ports[port.Key], Host: i.cfg.Listen, Dir: i.dir,
	}, sleeper{i})
	if err != nil {
		i.m.log.Warn("escuchar por un servidor apagado", "instance", i.id, "error", err)
		i.system("No se podrá encender al entrar: " + i.redactor.Replace(err.Error()))
		return
	}
	i.sleep = release
}

// unsleep suelta el puerto. Llamar con mu.
func (i *Instance) unsleep() {
	if i.sleep != nil {
		i.sleep()
		i.sleep = nil
	}
}

// canSleep dice si la instancia admite dormir: apagada, con su puerto atendido por Colmena. Llamar con mu.
func (i *Instance) canSleep() bool {
	_, ok := i.tpl.GatePort()
	return ok && i.m.opts.Sleepers != nil && i.cfg.Install.Status == InstallReady && i.broken == ""
}

// Sleep apaga guardando el mundo y deja el puerto atendido para que se encienda al entrar alguien que pueda. Si
// «encender al entrar» estaba apagado, solo lo enciende con allowEnable; sin ello rechaza el cambio.
func (m *Manager) Sleep(id string, allowEnable bool) (View, error) {
	i, err := m.Get(id)
	if err != nil {
		return View{}, err
	}
	i.mu.Lock()
	ok, wake := i.canSleep(), i.cfg.Wake
	i.mu.Unlock()
	if !ok {
		return View{}, conflict("esta instancia no se puede dormir ahora")
	}
	if !wake.On {
		if !allowEnable {
			return View{}, fault.Forbidden("solo un administrador puede activar «encender al entrar»")
		}
		ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
		defer cancel()
		if err := m.SetWake(ctx, id, Wake{On: true, IdleMinutes: DefaultIdleMinutes}); err != nil {
			return View{}, err
		}
	}
	return m.act(id, (*Instance).fallAsleep)
}

func (i *Instance) fallAsleep() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.cfg.Wake.On {
		return fault.Forbidden("solo un administrador puede activar «encender al entrar»")
	}
	i.setOff(false)
	if i.run != nil {
		return i.requestStopLocked(false) // onExit deja el puerto atendido
	}
	if i.cancelRetry() || i.state == StateCrashed {
		i.setState(StateStopped)
	}
	if i.sleep == nil {
		i.resleep()
	}
	if i.sleep == nil {
		return conflict("no se pudo dejar el puerto atendido; mira la consola")
	}
	return nil
}

// setOff recuerda si la apagó una persona. Llamar con mu.
func (i *Instance) setOff(off bool) {
	if i.cfg.Off == off {
		return
	}
	i.cfg.Off = off
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := i.m.save(ctx, i.id, i.cfg, i.createdAt, i.updatedAt); err != nil {
		i.m.log.Error("guardar el apagado", "instance", i.id, "error", err)
	}
}

// turnOff es el botón Apagar: la deja detenida, no dormida, aunque «encender al entrar» esté activo.
func (i *Instance) turnOff() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	switch {
	case i.deleted:
		return errNotFound
	case i.run != nil:
		i.setOff(true)
		return i.requestStopLocked(false)
	case i.cancelRetry():
		i.setState(StateStopped)
	case i.sleep == nil:
		return conflict("la instancia ya está apagada")
	}
	i.setOff(true)
	i.unsleep()
	return nil
}

type sleeper struct{ i *Instance }

// wakeable dice si se puede despertar ahora. Llamar con mu.
func (i *Instance) wakeable() bool {
	return i.cfg.Wake.On && !i.deleted && !i.m.closing.Load() && i.idle() && i.state == StateStopped &&
		i.cfg.Install.Status == InstallReady && i.broken == "" && i.exclusive == "" && i.writers == 0
}

func (s sleeper) Ready() bool {
	s.i.mu.Lock()
	defer s.i.mu.Unlock()
	return s.i.wakeable()
}

func (s sleeper) Wake() {
	i := s.i
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.wakeable() {
		return
	}
	i.system("Alguien quiere entrar: se enciende el servidor")
	if err := i.startLocked(true); err != nil {
		i.m.log.Warn("encender al entrar", "instance", i.id, "error", err)
	}
}

// stopIfEmpty apaga la instancia cuando lleva demasiado tiempo sin jugadores. Llamar con mu.
func (i *Instance) stopIfEmpty(r *run, players int, now time.Time) {
	idle := i.cfg.Wake.IdleMinutes
	if !i.cfg.Wake.On || idle == 0 || i.state != StateRunning || players > 0 || len(r.players) > 0 ||
		i.exclusive != "" || i.writers > 0 {
		r.emptySince = time.Time{}
		return
	}
	if r.emptySince.IsZero() {
		r.emptySince = now
	}
	if now.Sub(r.emptySince) >= time.Duration(idle)*60*i.m.opts.Second {
		i.system(fmt.Sprintf("%d min sin jugadores: se apaga el servidor", idle))
		_ = i.requestStopLocked(false)
	}
}
