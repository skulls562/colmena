// Package task lleva los trabajos largos de cada instancia (copias, descargas,
// compresiones): uno a la vez por instancia, con avance, cancelación y resultado.
package task

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

// Status es la situación de una tarea.
type Status string

// Situaciones.
const (
	Queued   Status = "queued"
	Running  Status = "running"
	Done     Status = "done"
	Failed   Status = "failed"
	Canceled Status = "canceled"
)

const (
	keepFinished  = 20
	maxParallel   = 2
	maxNetwork    = 4
	publishEvery  = 250 * time.Millisecond
	idLength      = 10
	closedMessage = "Colmena se está cerrando"
)

// Task es una foto de una tarea. Su JSON es parte del contrato de la API.
type Task struct {
	ID            string            `json:"id"`
	Kind          string            `json:"kind"`
	Status        Status            `json:"status"`
	Step          string            `json:"step"`
	StepCode      string            `json:"step_code,omitempty"`
	StepParams    map[string]string `json:"step_params,omitempty"`
	Done          int64             `json:"done"`
	Total         int64             `json:"total"`
	Message       string            `json:"message"`
	MessageCode   string            `json:"message_code,omitempty"`
	MessageParams map[string]string `json:"message_params,omitempty"`
	Error         string            `json:"error"`
	ErrorCode     string            `json:"error_code,omitempty"`
	ErrorParams   map[string]string `json:"error_params,omitempty"`
	Ref           string            `json:"ref"`
	User          string            `json:"user"`
	CreatedAt     time.Time         `json:"created_at"`
	FinishedAt    *time.Time        `json:"finished_at"`
}

// Finished indica si ya terminó, bien o mal.
func (t Task) Finished() bool { return t.FinishedAt != nil }

// Spec describe una tarea nueva.
type Spec struct {
	Instance, Kind, User string
	// Ref identifica lo que produce o usa, por ejemplo el id de una copia.
	Ref string
	// Network es para lo que sobre todo espera a la red: tiene turnos aparte, para que unas
	// descargas lentas no dejen en cola las copias de los demás.
	Network bool
	Run     func(context.Context, *Progress) error
	// After se llama siempre al terminar, también si no llegó a empezar.
	After func(error)
}

type entry struct {
	Task
	instance string
	cancel   context.CancelFunc
	done     chan struct{}
	err      error
}

// Runner ejecuta las tareas.
type Runner struct {
	log     *slog.Logger
	publish func(instance string, t Task)
	ctx     context.Context
	stop    context.CancelFunc
	slots   chan struct{}
	network chan struct{}
	wg      sync.WaitGroup

	mu     sync.Mutex
	closed bool
	list   map[string][]*entry
	kept   map[string]string // instancias que no admiten tareas ahora, con el porqué
}

// NewRunner crea un Runner. publish recibe cada cambio; no debe bloquear.
func NewRunner(log *slog.Logger, publish func(instance string, t Task)) *Runner {
	r := &Runner{log: log, publish: publish, slots: make(chan struct{}, maxParallel), network: make(chan struct{}, maxNetwork), list: map[string][]*entry{}, kept: map[string]string{}}
	r.ctx, r.stop = context.WithCancel(context.Background())
	return r
}

// NewID crea un identificador aleatorio con la misma forma que el de las instancias.
func NewID() string { return strings.ToLower(rand.Text()[:idLength]) }

// Start pone en marcha una tarea. Si no puede, no llama a After.
func (r *Runner) Start(s Spec) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Task{}, fault.Conflict(closedMessage)
	}
	if err := r.busy(s.Instance); err != nil {
		return Task{}, err
	}
	ctx, cancel := context.WithCancel(r.ctx)
	e := &entry{instance: s.Instance, cancel: cancel, done: make(chan struct{}), Task: Task{
		ID: NewID(), Kind: s.Kind, Status: Queued, Ref: s.Ref, User: s.User, CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}}
	list := append(r.list[s.Instance], e)
	r.list[s.Instance] = list[max(0, len(list)-keepFinished):]
	r.wg.Go(func() { r.run(ctx, e, s) })
	return e.Task, nil
}

// busy dice por qué una instancia no admite otra tarea. Llamar con mu.
func (r *Runner) busy(instance string) error {
	for _, e := range r.list[instance] {
		if !e.Finished() {
			return fault.Conflict("ya hay otra tarea en marcha en esta instancia; espera a que termine")
		}
	}
	if why, ok := r.kept[instance]; ok {
		return fault.Conflict("%s", why)
	}
	return nil
}

// Keep impide que empiece ninguna tarea en una instancia hasta release. Es para algo breve que no se enseña como tarea.
// Falla si ya hay una.
func (r *Runner) Keep(instance, why string) (release func(), err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.busy(instance); err != nil {
		return nil, err
	}
	r.kept[instance] = why
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.kept, instance)
	}), nil
}

func (r *Runner) run(ctx context.Context, e *entry, s Spec) {
	defer e.cancel()
	r.publish(e.instance, r.snapshot(e))
	err := r.execute(ctx, e, s)
	if s.After != nil {
		s.After(err)
	}
	r.mu.Lock()
	now := time.Now().UTC().Truncate(time.Millisecond)
	e.FinishedAt, e.err = &now, err
	switch {
	case err == nil:
		e.Status = Done
	case errors.Is(err, context.Canceled):
		e.Status, e.Error, e.ErrorCode = Canceled, "cancelada", "task.canceled"
	default:
		e.Status, e.Error = Failed, fault.Text(err)
		if f, ok := fault.As(err); ok {
			e.ErrorCode, e.ErrorParams = f.Code, f.Params
		} else {
			e.ErrorCode = "task.internal"
		}
		r.log.Warn("tarea fallida", "instance", e.instance, "kind", e.Kind, "error", err)
	}
	t := e.Task
	r.mu.Unlock()
	r.publish(e.instance, t)
	close(e.done)
}

func (r *Runner) execute(ctx context.Context, e *entry, s Spec) (err error) {
	slots := r.slots
	if s.Network {
		slots = r.network
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	e.Status = Running
	r.mu.Unlock()
	// Un archivo malicioso que haga fallar a un descompresor no debe tirar los juegos.
	defer func() {
		if v := recover(); v != nil {
			r.log.Error("fallo interno en una tarea", "kind", e.Kind, "panic", v, "stack", string(debug.Stack()))
			err = errors.New("fallo interno")
		}
	}()
	return s.Run(ctx, &Progress{r: r, e: e})
}

func (r *Runner) snapshot(e *entry) Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	return e.Task
}

func (r *Runner) find(instance, id string) (*entry, error) {
	for _, e := range r.list[instance] {
		if e.ID == id {
			return e, nil
		}
	}
	return nil, fault.NotFound("la tarea no existe")
}

// Get busca una tarea.
func (r *Runner) Get(instance, id string) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, err := r.find(instance, id)
	if err != nil {
		return Task{}, err
	}
	return e.Task, nil
}

// List devuelve las tareas recientes de una instancia, la más nueva primero.
func (r *Runner) List(instance string) []Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Task{}
	for _, e := range slices.Backward(r.list[instance]) {
		out = append(out, e.Task)
	}
	return out
}

// Cancel pide detener una tarea.
func (r *Runner) Cancel(instance, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, err := r.find(instance, id)
	if err != nil {
		return err
	}
	if e.Finished() {
		return fault.Conflict("la tarea ya terminó")
	}
	e.cancel()
	return nil
}

// Wait espera a que termine una tarea y devuelve su error. Si ctx se cancela antes, la
// cancela y espera a que pare.
func (r *Runner) Wait(ctx context.Context, instance, id string) error {
	r.mu.Lock()
	e, err := r.find(instance, id)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-e.done:
	case <-ctx.Done():
		e.cancel()
		<-e.done
	}
	return e.err
}

// Forget olvida las tareas de una instancia borrada.
func (r *Runner) Forget(instance string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.list, instance)
}

// Shutdown cancela todo y espera.
func (r *Runner) Shutdown() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.stop()
	r.wg.Wait()
}

// Progress es lo que una tarea usa para contar su avance. Solo lo usa una goroutine.
type Progress struct {
	r    *Runner
	e    *entry
	last time.Time
}

func (p *Progress) update(force bool, change func(*Task)) {
	if p == nil || p.r == nil {
		return
	}
	p.r.mu.Lock()
	change(&p.e.Task)
	t := p.e.Task
	p.r.mu.Unlock()
	if now := time.Now(); force || now.Sub(p.last) >= publishEvery {
		p.last = now
		p.r.publish(p.e.instance, t)
	}
}

// Step empieza una etapa con total unidades de trabajo (0 si no se sabe).
func (p *Progress) Step(name string, total int64) { p.StepCoded(name, "", nil, total) }

// StepCoded empieza una etapa con clave de traducción y parámetros opcionales.
func (p *Progress) StepCoded(name, code string, params map[string]string, total int64) {
	p.update(true, func(t *Task) {
		t.Step, t.StepCode, t.StepParams, t.Done, t.Total = name, code, maps.Clone(params), 0, total
	})
}

// Add suma trabajo hecho.
func (p *Progress) Add(n int64) { p.update(false, func(t *Task) { t.Done += n }) }

// Message deja una nota para el usuario, visible al terminar.
func (p *Progress) Message(text string) { p.MessageCoded(text, "", nil) }

// MessageCoded deja una nota con clave de traducción y parámetros opcionales.
func (p *Progress) MessageCoded(text, code string, params map[string]string) {
	p.update(false, func(t *Task) { t.Message, t.MessageCode, t.MessageParams = text, code, maps.Clone(params) })
}
