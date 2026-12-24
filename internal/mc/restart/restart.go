package restart

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
)

// Phase es en qué va una operación.
type Phase string

// Fases, en su orden. Las tres últimas son finales.
const (
	PhaseWaiting   Phase = "waiting"   // espera a que se vacíe
	PhaseCountdown Phase = "countdown" // avisando en el chat
	PhaseStopping  Phase = "stopping"
	PhaseUpdating  Phase = "updating"
	PhaseStarting  Phase = "starting"
	PhaseDone      Phase = "done"
	PhaseFailed    Phase = "failed"
	PhaseCanceled  Phase = "canceled"
)

// Operation es una foto de una operación. Su JSON es parte del contrato de la API.
type Operation struct {
	Action string `json:"action"`
	Mode   string `json:"mode"`
	Phase  Phase  `json:"phase"`
	// Until es cuándo acaba la cuenta atrás o, esperando, cuándo se deja de esperar; null en las demás fases.
	Until *time.Time `json:"until"`
	// Players son los que había la última vez que se miró.
	Players    int        `json:"players"`
	Error      string     `json:"error"`
	User       string     `json:"user"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// Cancelable indica si todavía se puede dar marcha atrás.
func (o Operation) Cancelable() bool { return o.Phase == PhaseWaiting || o.Phase == PhaseCountdown }

const (
	pollEvery = 5 * time.Second
	// calmPolls son las veces seguidas que hay que verlo vacío: quien se reconecta tarda unos segundos.
	calmPolls = 2
)

// Servers es lo que se le puede hacer a un servidor. Stop y Start vuelven cuando terminó de verdad.
type Servers interface {
	State(id string) (instance.State, error)
	// Players cuenta quién está dentro.
	Players(ctx context.Context, id string) int
	// Announce escribe en el chat.
	Announce(id, text string) error
	Stop(ctx context.Context, id string) error
	Start(ctx context.Context, id string) error
}

// Config son las piezas del servicio.
type Config struct {
	Servers Servers
	Log     *slog.Logger
	// Publish recibe cada cambio; no debe bloquear.
	Publish func(id string, o Operation)
	// Audit anota cómo acabó, porque nadie está esperando la respuesta.
	Audit func(user, action, target, detail string, err error)
	// Update actualiza un servidor apagado y vuelve al terminar; nil si no se puede.
	Update func(ctx context.Context, id, user string) error
	// After es time.After salvo en pruebas, y Now, time.Now.
	After func(time.Duration) <-chan time.Time
	Now   func() time.Time
}

// Service lleva como mucho una operación por instancia. No sobrevive a un reinicio de Colmena: un servidor
// que se iba a reiniciar sigue como estaba.
type Service struct {
	Config
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu     sync.Mutex
	closed bool
	last   map[string]*job
}

// job es una operación en marcha o la última que hubo.
type job struct {
	id     string
	opts   Options
	cancel context.CancelFunc
	done   chan struct{}
	warned bool // solo lo toca la goroutine de run

	// Protegidos por Service.mu.
	view Operation
	err  error
}

// New prepara el servicio.
func New(c Config) *Service {
	if c.After == nil {
		c.After = time.After
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	s := &Service{Config: c, last: map[string]*job{}}
	s.ctx, s.stop = context.WithCancel(context.Background())
	return s
}

func (s *Service) now() time.Time { return s.Now().UTC().Truncate(time.Millisecond) }

// Begin empieza una operación con el servidor encendido y vuelve enseguida.
func (s *Service) Begin(id, user string, o Options) (Operation, error) {
	j, err := s.begin(s.ctx, id, user, o)
	if err != nil {
		return Operation{}, err
	}
	return s.snapshot(j), nil
}

// begin empieza una operación que se cancela con parent o al cerrar Colmena.
func (s *Service) begin(parent context.Context, id, user string, o Options) (*job, error) {
	o, err := o.Clean()
	if err != nil {
		return nil, err
	}
	if o.Action == ActionUpdate && s.Update == nil {
		return nil, fault.Invalid("action", "este Colmena no sabe actualizar así; usa restart o stop")
	}
	state, err := s.Servers.State(id)
	if err != nil {
		return nil, err
	}
	if state != instance.StateRunning {
		return nil, fault.Conflict("el servidor no está encendido: no hay a quién avisar")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fault.Conflict("Colmena se está cerrando")
	}
	if old := s.last[id]; old != nil && old.view.FinishedAt == nil {
		return nil, fault.Conflict("ya hay un apagado o un reinicio en marcha; cancélalo antes")
	}
	ctx, cancel := context.WithCancel(parent)
	context.AfterFunc(s.ctx, cancel)
	at := s.now()
	phase, until := PhaseCountdown, at.Add(time.Duration(o.Seconds)*time.Second)
	if o.Mode == ModeWhenEmpty {
		phase, until = PhaseWaiting, at.Add(time.Duration(o.MaxWaitS)*time.Second)
	}
	j := &job{id: id, opts: o, cancel: cancel, done: make(chan struct{}),
		view: Operation{Action: o.Action, Mode: o.Mode, Phase: phase, Until: &until, User: user, StartedAt: at}}
	s.last[id] = j
	s.wg.Go(func() { s.run(ctx, j) })
	return j, nil
}

// Do hace la operación entera y espera. Con el servidor ya apagado, reiniciar lo enciende y apagar no
// hace nada: es lo que se quería conseguir. Si ctx se cancela, la operación también.
func (s *Service) Do(ctx context.Context, id, user string, o Options) error {
	o, err := o.Clean()
	if err != nil {
		return err
	}
	state, err := s.Servers.State(id)
	switch {
	case err != nil:
		return err
	case state == instance.StateStopped || state == instance.StateCrashed:
		switch o.Action {
		case ActionStop:
			return nil
		case ActionRestart:
			return s.Servers.Start(ctx, id)
		}
	}
	j, err := s.begin(ctx, id, user, o)
	if err != nil {
		return err
	}
	<-j.done
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return j.err
}

// Current devuelve la operación en marcha o la última que hubo desde que se abrió Colmena.
func (s *Service) Current(id string) (Operation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.last[id]
	if j == nil {
		return Operation{}, false
	}
	return j.view, true
}

// Cancel da marcha atrás y espera a que quede cancelada. Cuando ya se está apagando es tarde.
func (s *Service) Cancel(id string) (Operation, error) {
	s.mu.Lock()
	j := s.last[id]
	if j == nil || j.view.FinishedAt != nil {
		s.mu.Unlock()
		return Operation{}, fault.NotFound("no hay ningún apagado ni reinicio en marcha")
	}
	if !j.view.Cancelable() {
		s.mu.Unlock()
		return Operation{}, fault.Conflict("ya se está apagando: es tarde para cancelarlo")
	}
	j.cancel() // con mu: advance no puede pasar a apagar entre la comprobación y esto
	s.mu.Unlock()
	<-j.done
	return s.snapshot(j), nil
}

// Forget olvida una instancia borrada.
func (s *Service) Forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.last[id]; j != nil && j.view.FinishedAt != nil {
		delete(s.last, id)
	}
}

// Shutdown cancela lo que esté en marcha y espera.
func (s *Service) Shutdown() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.stop()
	s.wg.Wait()
}

func (s *Service) snapshot(j *job) Operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return j.view
}

// change cambia la foto y la reparte.
func (s *Service) change(j *job, edit func(*Operation)) {
	s.mu.Lock()
	edit(&j.view)
	view := j.view
	s.mu.Unlock()
	if s.Publish != nil {
		s.Publish(j.id, view)
	}
}

var (
	// errGone es que el servidor se apagó por otro lado mientras se esperaba.
	errGone = errors.New("el servidor se apagó mientras tanto")
	// ErrCanceled es que alguien lo canceló a propósito: no hay que repetirlo.
	ErrCanceled = fault.Conflict("se canceló")
	errNotCalm  = fault.Conflict("seguía habiendo gente al acabar el plazo, así que se dejó como estaba")
)

func (s *Service) run(ctx context.Context, j *job) {
	defer close(j.done)
	defer j.cancel()
	err := s.steps(ctx, j)
	at := s.now()
	phase, text := PhaseDone, ""
	switch {
	case errors.Is(err, errGone):
		phase, text = PhaseCanceled, errGone.Error()
	case err != nil && ctx.Err() != nil:
		phase = PhaseCanceled
		if j.warned && s.ctx.Err() == nil { // al cerrar Colmena el servidor se apaga de verdad
			s.say(j, calledOff(j.opts.Action))
		}
	case err != nil:
		phase, text = PhaseFailed, fault.Text(err)
		s.Log.Warn("reinicio con aviso", "instance", j.id, "action", j.opts.Action, "error", err)
	}
	s.mu.Lock()
	if j.err = err; phase == PhaseCanceled {
		j.err = ErrCanceled
		if text != "" {
			j.err = fault.Conflict("%s", text)
		}
	}
	s.mu.Unlock()
	s.change(j, func(o *Operation) { o.Phase, o.Error, o.Until, o.FinishedAt = phase, text, nil, &at })
	if s.Audit != nil {
		s.Audit(j.view.User, "minecraft.restart_end", j.id, j.opts.Action+": "+string(phase), err)
	}
}

func (s *Service) steps(ctx context.Context, j *job) error {
	if j.opts.Mode == ModeWhenEmpty {
		empty, err := s.waitEmpty(ctx, j)
		switch {
		case err != nil:
			return err
		case empty:
			return s.act(ctx, j)
		case j.opts.OnTimeout == TimeoutCancel:
			return errNotCalm
		}
	}
	if err := s.countdown(ctx, j); err != nil {
		return err
	}
	return s.act(ctx, j)
}

// alive comprueba que el servidor sigue encendido.
func (s *Service) alive(j *job) error {
	state, err := s.Servers.State(j.id)
	if err != nil {
		return err
	}
	if state != instance.StateRunning {
		return errGone
	}
	return nil
}

func (s *Service) sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.After(d):
		return ctx.Err()
	}
}

// waitEmpty espera a que no quede nadie; false si se acabó el plazo.
func (s *Service) waitEmpty(ctx context.Context, j *job) (bool, error) {
	until := s.now().Add(time.Duration(j.opts.MaxWaitS) * time.Second)
	s.change(j, func(o *Operation) { o.Phase, o.Until = PhaseWaiting, &until })
	for calm := 0; ; {
		if err := s.alive(j); err != nil {
			return false, err
		}
		n := s.count(ctx, j)
		if calm++; n > 0 {
			calm = 0
		}
		if calm >= calmPolls {
			return true, nil
		}
		if !s.now().Before(until) {
			return false, nil
		}
		if err := s.sleep(ctx, pollEvery); err != nil {
			return false, err
		}
	}
}

// count mira cuántos hay y lo publica si cambió.
func (s *Service) count(ctx context.Context, j *job) int {
	n := s.Servers.Players(ctx, j.id)
	if s.snapshot(j).Players != n {
		s.change(j, func(o *Operation) { o.Players = n })
	}
	return n
}

// countdown avisa en el chat y vuelve cuando se acaba el tiempo, o antes si no queda nadie a quien avisar.
func (s *Service) countdown(ctx context.Context, j *job) error {
	until := s.now().Add(time.Duration(j.opts.Seconds) * time.Second)
	s.change(j, func(o *Operation) { o.Phase, o.Until = PhaseCountdown, &until })
	calm := 0
	for left := j.opts.Seconds; left > 0; left-- {
		if err := s.alive(j); err != nil {
			return err
		}
		if passed := j.opts.Seconds - left; !j.opts.AlwaysCount && passed%int(pollEvery/time.Second) == 0 {
			if calm++; s.count(ctx, j) > 0 {
				calm = 0
			}
			// Vacío ya de entrada, no hay cuenta; si se vacía a mitad, se comprueba otra vez.
			if calm >= calmPolls || (calm > 0 && passed == 0) {
				return ctx.Err()
			}
		}
		if left == j.opts.Seconds || slices.Contains(marks, left) {
			s.say(j, warning(j.opts.Action, left))
			j.warned = true
		}
		// Se duerme hasta el segundo que toca, no un segundo más: contar gente también lleva tiempo.
		if wait := until.Add(-time.Duration(left-1) * time.Second).Sub(s.now()); wait > 0 {
			if err := s.sleep(ctx, wait); err != nil {
				return err
			}
		}
	}
	return s.alive(j)
}

// say avisa en el chat. Que falle un aviso no detiene lo demás.
func (s *Service) say(j *job, text string) {
	if err := s.Servers.Announce(j.id, text); err != nil {
		s.Log.Info("avisar en el chat", "instance", j.id, "error", err)
	}
}

// commit pasa a apagar, salvo que alguien cancelara justo antes.
func (s *Service) commit(ctx context.Context, j *job) error {
	s.mu.Lock()
	err := ctx.Err()
	if err == nil {
		j.view.Phase, j.view.Until = PhaseStopping, nil
	}
	view := j.view
	s.mu.Unlock()
	if err == nil && s.Publish != nil {
		s.Publish(j.id, view)
	}
	return err
}

func (s *Service) act(ctx context.Context, j *job) error {
	if err := s.commit(ctx, j); err != nil {
		return err
	}
	if err := s.Servers.Stop(ctx, j.id); err != nil {
		return err
	}
	if j.opts.Action == ActionStop {
		return nil
	}
	var failed error
	if j.opts.Action == ActionUpdate {
		s.change(j, func(o *Operation) { o.Phase = PhaseUpdating })
		if failed = s.Update(ctx, j.id, j.view.User); ctx.Err() != nil {
			return ctx.Err()
		}
	}
	// Aunque actualizar falle, el servidor vuelve: quien actualiza lo deja como estaba.
	s.change(j, func(o *Operation) { o.Phase = PhaseStarting })
	return errors.Join(failed, s.Servers.Start(ctx, j.id))
}
