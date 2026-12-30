package schedule

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
)

const (
	tickEvery = time.Second
	// missGrace es el retraso a partir del cual una ejecución cuenta como perdida: Colmena
	// estaba apagada o el equipo, suspendido.
	missGrace    = 90 * time.Second
	keepRuns     = 50
	storeTimeout = 10 * time.Second
	systemUser   = "(programador)"
)

// Clock es el reloj del programador. Las pruebas usan uno falso.
type Clock interface {
	Now() time.Time
	After(time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Actions es lo que una tarea puede hacer. Cada orden vuelve cuando terminó de verdad.
type Actions interface {
	Instance(id string) (Target, error)
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
	Restart(ctx context.Context, id string) error
	Smart(ctx context.Context, id, user string, o restart.Options) error
	Backup(ctx context.Context, id, name string) error
	Command(ctx context.Context, id, line string) error
	Notify(ctx context.Context, webhook string, n Notice) error
}

// Target es lo que el programador necesita saber de una instancia.
type Target struct {
	Name string
	// Owner es la cuenta dueña: sus tareas solo usan los avisos de esa cuenta.
	Owner    string
	Template *template.Template
	Location *time.Location
}

// Notice es un aviso saliente.
type Notice struct{ Instance, InstanceName, Schedule, Event, Message string }

// Options configura el programador.
type Options struct {
	Store   *store.Store
	Actions Actions
	// Sealer cifra las direcciones de los avisos.
	Sealer Sealer
	Clock  Clock
	Log    *slog.Logger
	// Audit anota lo que pasa sin una petición delante.
	Audit func(user, action, target, detail string, err error)
}

// stored es lo que se guarda de una tarea.
type stored struct {
	Schedule
	// Anchor es desde cuándo se cuentan los intervalos.
	Anchor time.Time `json:"anchor"`
	// LastDue es hasta cuándo están atendidas las ejecuciones por tiempo.
	LastDue time.Time `json:"last_due"`
}

type entry struct {
	stored
	instance string
	rule     rule
	loc      *time.Location
	next     time.Time // cero si no toca por tiempo
	fired    time.Time // último suceso atendido
	running  bool
	cancel   context.CancelFunc
}

// Engine es el programador.
//
// mu nunca se tiene mientras se llama a Actions o a la base de datos: los sucesos llegan con
// la instancia bloqueada y esperarían por él.
type Engine struct {
	Options
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	writing sync.Mutex // ordena los cambios guardados; se toma antes que mu
	mu      sync.Mutex
	entries map[string]*entry
	closed  bool
}

// New prepara el programador. Load lee las tareas y Run las pone en marcha.
func New(o Options) *Engine {
	if o.Clock == nil {
		o.Clock = realClock{}
	}
	e := &Engine{Options: o, entries: map[string]*entry{}}
	e.ctx, e.stop = context.WithCancel(context.Background())
	return e
}

func (e *Engine) now() time.Time { return e.Clock.Now().UTC().Truncate(time.Millisecond) }

func (e *Engine) dbContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), storeTimeout)
}

// Load lee las tareas guardadas y cierra las ejecuciones que quedaron abiertas.
func (e *Engine) Load(ctx context.Context) error {
	if err := e.sealWebhooks(ctx); err != nil {
		e.Log.Warn("quedan direcciones de avisos sin cifrar en la base de datos; se intentará al volver a arrancar", "error", err)
	}
	docs, err := e.Store.Docs(ctx, store.Schedules, "")
	if err != nil {
		return fmt.Errorf("leer las tareas programadas: %w", err)
	}
	for _, d := range docs {
		en := &entry{instance: d.InstanceID}
		if err := json.Unmarshal(d.Data, &en.stored); err != nil {
			return fmt.Errorf("la tarea %s está dañada: %w", d.ID, err)
		}
		if err := e.closeRuns(ctx, en.ID); err != nil {
			return err
		}
		target, err := e.Actions.Instance(en.instance)
		if err != nil {
			continue
		}
		hooks, err := e.webhookIDs(ctx, target.Owner)
		if err != nil {
			return err
		}
		en.loc = target.Location
		if _, en.rule, err = apply(en.Schedule, Input{}, target.Template, func(id string) bool { return hooks[id] }); err != nil {
			// La plantilla cambió y ya no la admite: queda a la vista, pero no se ejecuta.
			e.Log.Warn("tarea programada desactivada", "instance", en.instance, "schedule", en.ID, "error", err)
			en.Enabled = false
		}
		en.plan()
		e.mu.Lock()
		e.entries[en.ID] = en
		e.mu.Unlock()
	}
	return nil
}

func (e *Engine) closeRuns(ctx context.Context, id string) error {
	runs, err := e.Runs(ctx, id)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.Status == RunRunning {
			at := e.now()
			r.Status, r.Error, r.ErrorCode, r.FinishedAt = RunCanceled, "Colmena se cerró antes de que terminara", "schedule.err.interrupted", &at
			if err := e.Store.UpdateRun(ctx, r.ID, toJSON(r)); err != nil {
				return err
			}
		}
	}
	return nil
}

// plan calcula la próxima ejecución por tiempo a partir de LastDue.
func (en *entry) plan() {
	en.next = time.Time{}
	if !en.Enabled {
		return
	}
	switch en.Trigger.Type {
	case TriggerInterval:
		every := time.Duration(en.Trigger.EveryS) * time.Second
		en.next = en.Anchor.Add((en.LastDue.Sub(en.Anchor)/every + 1) * every)
	case TriggerCron:
		en.next = en.rule.cron.next(en.LastDue, en.loc)
	}
}

func (en *entry) view() Schedule {
	s := en.Schedule
	s.Running, s.Steps = en.running, slices.Clone(en.Steps)
	if !en.next.IsZero() {
		next := en.next.UTC()
		s.NextRunAt = &next
	}
	return s
}

// Run atiende el reloj hasta Shutdown.
func (e *Engine) Run() {
	e.wg.Go(func() {
		for {
			select {
			case <-e.ctx.Done():
				return
			case <-e.Clock.After(tickEvery):
				e.tick()
			}
		}
	})
}

// Shutdown cancela lo que esté en marcha y espera.
func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	e.stop()
	e.wg.Wait()
}

// tick lanza lo que ya toca.
func (e *Engine) tick() {
	locations := e.locations()
	now := e.now()
	type due struct {
		en   *entry
		late bool
	}
	var list []due
	e.mu.Lock()
	for _, en := range e.entries {
		if loc := locations[en.instance]; loc != nil && loc.String() != en.loc.String() {
			en.loc = loc
			en.plan()
		}
		if en.next.IsZero() || en.next.After(now) {
			continue
		}
		list = append(list, due{en, now.Sub(en.next) > missGrace})
		en.LastDue = now
		en.plan()
	}
	e.mu.Unlock()
	for _, d := range list {
		e.persist(d.en.ID)
		switch {
		case d.late && d.en.Missed == MissedSkip:
			e.note(d.en.ID, CauseMissed, "Colmena no estaba en marcha a esa hora", "schedule.err.missed")
		case d.late:
			e.fire(d.en.ID, CauseMissed, facts{})
		default:
			e.fire(d.en.ID, d.en.Trigger.Type, facts{})
		}
	}
}

func (e *Engine) locations() map[string]*time.Location {
	e.mu.Lock()
	ids := map[string]*time.Location{}
	for _, en := range e.entries {
		if en.Trigger.Type == TriggerCron {
			ids[en.instance] = nil
		}
	}
	e.mu.Unlock()
	for id := range ids {
		if t, err := e.Actions.Instance(id); err == nil {
			ids[id] = t.Location
		}
	}
	return ids
}

// persist guarda la tarea tal como está ahora.
func (e *Engine) persist(id string) {
	e.writing.Lock()
	defer e.writing.Unlock()
	e.mu.Lock()
	en, ok := e.entries[id]
	var data []byte
	if ok {
		data = toJSON(en.stored)
	}
	e.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := e.dbContext()
	defer cancel()
	if err := e.Store.UpdateDoc(ctx, store.Schedules, id, data); err != nil && !errors.Is(err, store.ErrNotFound) {
		e.Log.Error("guardar una tarea programada", "schedule", id, "error", err)
	}
}

// note deja constancia de una ejecución que no se hizo.
func (e *Engine) note(id, cause, why, code string) {
	at := e.now()
	ctx, cancel := e.dbContext()
	defer cancel()
	run := Run{Cause: cause, Status: RunSkipped, Error: why, ErrorCode: code, StartedAt: at, FinishedAt: &at}
	if _, err := e.Store.AddRun(ctx, id, toJSON(run), keepRuns); err != nil && !errors.Is(err, store.ErrNotFound) {
		e.Log.Error("guardar una ejecución", "schedule", id, "error", err)
	}
}

// Handle recibe un suceso de una instancia (ver instance.Manager.Observe). No espera a nada.
func (e *Engine) Handle(ev instance.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	for id, en := range e.entries {
		if en.instance != ev.Instance {
			continue
		}
		if ev.Kind == instance.EventDeleted {
			en.drop()
			delete(e.entries, id)
			continue
		}
		t := en.Trigger
		if !en.Enabled || t.Type != TriggerEvent || t.Event != ev.Kind || en.running || e.closed {
			continue
		}
		if en.rule.pattern != nil && !en.rule.pattern.MatchString(ev.Text) {
			continue
		}
		if !en.fired.IsZero() && now.Sub(en.fired) < time.Duration(t.CooldownS)*time.Second {
			continue
		}
		en.fired = now
		// En otra goroutine: aquí la instancia está bloqueada.
		e.wg.Go(func() { e.fire(id, string(ev.Kind), facts{player: ev.Player, line: ev.Text}) })
	}
}

func (en *entry) drop() {
	if en.cancel != nil {
		en.cancel()
	}
}

// job es una ejecución a punto de empezar, con su propia copia de la tarea.
type job struct {
	Schedule
	instance string
	facts    facts
	run      Run
	ctx      context.Context
	cancel   context.CancelFunc
}

// fire empieza una ejecución automática. Si la anterior sigue en marcha, lo anota y no la solapa.
func (e *Engine) fire(id, cause string, f facts) {
	j, err := e.begin(id, cause, "", f)
	if err == nil {
		go e.execute(j)
		return
	}
	if fault.Is(err, fault.KindConflict) && f == (facts{}) && e.ctx.Err() == nil {
		e.note(id, cause, "la ejecución anterior no había terminado", "schedule.err.overlap")
	}
}

// RunNow ejecuta una tarea a petición de alguien, aunque esté desactivada.
func (e *Engine) RunNow(instanceID, id, user string) (Run, error) {
	if _, err := e.Get(instanceID, id); err != nil {
		return Run{}, err
	}
	j, err := e.begin(id, CauseManual, user, facts{player: sample.player, line: sample.line})
	if err != nil {
		return Run{}, err
	}
	run := j.run // execute la irá cambiando
	go e.execute(j)
	return run, nil
}

func (e *Engine) begin(id, cause, user string, f facts) (*job, error) {
	e.mu.Lock()
	en, ok := e.entries[id]
	switch {
	case !ok:
		e.mu.Unlock()
		return nil, fault.NotFound("la tarea programada no existe")
	case e.closed:
		e.mu.Unlock()
		return nil, fault.Conflict("Colmena se está cerrando")
	case en.running:
		e.mu.Unlock()
		return nil, fault.Conflict("esa tarea ya se está ejecutando")
	}
	j := &job{Schedule: en.view(), instance: en.instance, facts: f}
	j.ctx, j.cancel = context.WithCancel(e.ctx)
	en.running, en.cancel = true, j.cancel
	e.wg.Add(1) // con mu y sin cerrar: Shutdown todavía no espera
	e.mu.Unlock()

	j.run = Run{Cause: cause, Status: RunRunning, User: user, StartedAt: e.now()}
	ctx, cancel := e.dbContext()
	defer cancel()
	runID, err := e.Store.AddRun(ctx, id, toJSON(j.run), keepRuns)
	if err != nil {
		e.end(j)
		return nil, err
	}
	j.run.ID = runID
	return j, nil
}

// end cierra lo que abrió begin.
func (e *Engine) end(j *job) {
	defer e.wg.Done()
	j.cancel()
	e.mu.Lock()
	defer e.mu.Unlock()
	if en, ok := e.entries[j.ID]; ok {
		en.running, en.cancel = false, nil
	}
}

func (e *Engine) saveRun(j *job) {
	ctx, cancel := e.dbContext()
	defer cancel()
	if err := e.Store.UpdateRun(ctx, j.run.ID, toJSON(j.run)); err != nil && !errors.Is(err, store.ErrNotFound) {
		e.Log.Error("guardar una ejecución", "schedule", j.ID, "error", err)
	}
}

func (e *Engine) execute(j *job) {
	defer e.end(j)
	err := e.steps(j)
	at := e.now()
	j.run.FinishedAt = &at
	switch {
	case err == nil:
		j.run.Status = RunOK
	case j.ctx.Err() != nil:
		j.run.Status, j.run.Error, j.run.ErrorCode = RunCanceled, "cancelada", "task.canceled"
	default:
		j.run.Status, j.run.Error = RunFailed, fault.Text(err)
		if _, ok := fault.As(err); !ok {
			j.run.ErrorCode = "task.internal"
		}
		e.Log.Warn("tarea programada fallida", "instance", j.instance, "schedule", j.ID, "step", j.run.Step, "error", err)
		e.Audit(cmp.Or(j.run.User, systemUser), "schedule.failed", j.instance, fmt.Sprintf("%s, paso %d: %s", j.Name, j.run.Step+1, j.run.Error), err)
	}
	e.saveRun(j)
}

func (e *Engine) steps(j *job) error {
	for n, st := range j.Steps {
		j.run.Step, j.run.Attempts = n, 0
		for {
			j.run.Attempts++
			e.saveRun(j)
			err := e.step(j, st)
			if err == nil {
				break
			}
			if j.ctx.Err() != nil || errors.Is(err, restart.ErrCanceled) || j.run.Attempts > j.Retry.MaxAttempts {
				return err
			}
			if err := e.sleep(j.ctx, j.Retry.DelayS); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) sleep(ctx context.Context, seconds int) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-e.Clock.After(time.Duration(seconds) * time.Second):
		return nil
	}
}

func (e *Engine) step(j *job, st Step) error {
	target, err := e.Actions.Instance(j.instance)
	if err != nil {
		return err
	}
	f := j.facts
	f.instance, f.schedule = target.Name, j.Name
	switch st.Action {
	case ActionStart:
		return e.Actions.Start(j.ctx, j.instance)
	case ActionStop:
		return e.Actions.Stop(j.ctx, j.instance)
	case ActionRestart:
		return e.Actions.Restart(j.ctx, j.instance)
	case ActionSmart:
		return e.Actions.Smart(j.ctx, j.instance, cmp.Or(j.run.User, systemUser), st.smart())
	case ActionBackup:
		return e.Actions.Backup(j.ctx, j.instance, j.Name)
	case ActionWait:
		return e.sleep(j.ctx, st.Seconds)
	case ActionNotify:
		return e.Actions.Notify(j.ctx, st.Webhook, Notice{j.instance, target.Name, j.Name, j.run.Cause, f.fill(st.Message)})
	case ActionCommand:
		line, err := st.render(target.Template, f)
		if err != nil {
			return err
		}
		return e.Actions.Command(j.ctx, j.instance, line)
	}
	return fmt.Errorf("acción desconocida: %q", st.Action)
}

// List devuelve las tareas de una instancia por orden de creación.
func (e *Engine) List(instanceID string) []Schedule {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Schedule{}
	for _, en := range e.entries {
		if en.instance == instanceID {
			out = append(out, en.view())
		}
	}
	slices.SortFunc(out, func(a, b Schedule) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID)) })
	return out
}

func (e *Engine) lookup(instanceID, id string) (*entry, error) {
	en, ok := e.entries[id]
	if !ok || en.instance != instanceID {
		return nil, fault.NotFound("la tarea programada no existe")
	}
	return en, nil
}

// Get busca una tarea.
func (e *Engine) Get(instanceID, id string) (Schedule, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	en, err := e.lookup(instanceID, id)
	if err != nil {
		return Schedule{}, err
	}
	return en.view(), nil
}

// Create añade una tarea.
func (e *Engine) Create(ctx context.Context, instanceID string, in Input) (Schedule, error) {
	if in.Trigger == nil {
		return Schedule{}, fault.Invalid("trigger", "es obligatorio")
	}
	at := e.now()
	base := Schedule{ID: task.NewID(), Enabled: true, Missed: MissedSkip, Steps: []Step{}, CreatedAt: at, UpdatedAt: at}
	if len(e.List(instanceID)) >= maxSchedules {
		return Schedule{}, fault.Conflict("esta instancia ya tiene %d tareas programadas", maxSchedules)
	}
	return e.put(ctx, instanceID, base, in, true)
}

// Update cambia una tarea. Si estaba en marcha, esa ejecución sigue como empezó, salvo que se
// desactive: entonces se cancela.
func (e *Engine) Update(ctx context.Context, instanceID, id string, in Input) (Schedule, error) {
	current, err := e.Get(instanceID, id)
	if err != nil {
		return Schedule{}, err
	}
	return e.put(ctx, instanceID, current, in, false)
}

func (e *Engine) put(ctx context.Context, instanceID string, base Schedule, in Input, create bool) (Schedule, error) {
	target, err := e.Actions.Instance(instanceID)
	if err != nil {
		return Schedule{}, err
	}
	hooks, err := e.webhookIDs(ctx, target.Owner)
	if err != nil {
		return Schedule{}, err
	}
	next, compiled, err := apply(base, in, target.Template, func(id string) bool { return hooks[id] })
	if err != nil {
		return Schedule{}, err
	}
	at := e.now()
	next.UpdatedAt, next.Running, next.NextRunAt = at, false, nil

	e.writing.Lock()
	defer e.writing.Unlock()
	en := &entry{instance: instanceID, stored: stored{Schedule: next, Anchor: at, LastDue: at}, rule: compiled, loc: target.Location}
	if !create {
		e.mu.Lock()
		old, err := e.lookup(instanceID, base.ID)
		if err != nil {
			e.mu.Unlock()
			return Schedule{}, err
		}
		if in.Trigger == nil && old.Enabled && next.Enabled {
			en.Anchor, en.LastDue = old.Anchor, old.LastDue // renombrar no retrasa un intervalo
		}
		e.mu.Unlock()
	}
	err = e.Store.PutDoc(ctx, store.Schedules, store.Doc{ID: next.ID, InstanceID: instanceID, Data: toJSON(en.stored), CreatedAt: next.CreatedAt})
	if errors.Is(err, store.ErrNotFound) {
		return Schedule{}, fault.NotFound("la instancia no existe")
	}
	if err != nil {
		return Schedule{}, err
	}
	en.plan()
	e.mu.Lock()
	defer e.mu.Unlock()
	if old, ok := e.entries[next.ID]; ok {
		en.running, en.cancel, en.fired = old.running, old.cancel, old.fired
		if !next.Enabled {
			old.drop()
		}
	}
	e.entries[next.ID] = en
	return en.view(), nil
}

// Delete quita una tarea y cancela su ejecución.
func (e *Engine) Delete(ctx context.Context, instanceID, id string) (Schedule, error) {
	e.writing.Lock()
	defer e.writing.Unlock()
	s, err := e.Get(instanceID, id)
	if err != nil {
		return Schedule{}, err
	}
	if err := e.Store.DeleteDoc(ctx, store.Schedules, id); err != nil {
		return Schedule{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if en, ok := e.entries[id]; ok {
		en.drop()
		delete(e.entries, id)
	}
	return s, nil
}

// Runs devuelve las últimas ejecuciones de una tarea, la más nueva primero.
func (e *Engine) Runs(ctx context.Context, id string) ([]Run, error) {
	rows, err := e.Store.Runs(ctx, id, keepRuns)
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(rows))
	for _, row := range rows {
		var r Run
		if err := json.Unmarshal(row.Data, &r); err != nil {
			return nil, fmt.Errorf("la ejecución %d está dañada: %w", row.ID, err)
		}
		r.ID = row.ID
		out = append(out, r)
	}
	return out, nil
}
