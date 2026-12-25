package schedule

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/templates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

// manualTimers son los temporizadores de los reintentos: solo saltan cuando la prueba lo dice.
type manualTimers struct {
	mu      sync.Mutex
	pending []*manualTimer
}

type manualTimer struct {
	owner *manualTimers
	delay time.Duration
	fn    func()
}

func (m *manualTimers) afterFunc(d time.Duration, fn func()) instance.Timer {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &manualTimer{m, d, fn}
	m.pending = append(m.pending, t)
	return t
}

func (t *manualTimer) Stop() bool {
	t.owner.mu.Lock()
	defer t.owner.mu.Unlock()
	before := len(t.owner.pending)
	t.owner.pending = slices.DeleteFunc(t.owner.pending, func(o *manualTimer) bool { return o == t })
	return len(t.owner.pending) < before
}

func (m *manualTimers) delays() []time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []time.Duration
	for _, t := range m.pending {
		out = append(out, t.delay)
	}
	return out
}

func (m *manualTimers) fire() {
	m.mu.Lock()
	due := m.pending
	m.pending = nil
	m.mu.Unlock()
	for _, t := range due {
		t.fn()
	}
}

// spyIsolator recuerda el último proceso lanzado para poder matarlo desde fuera.
type spyIsolator struct {
	isolate.Isolator
	pid atomic.Int64
}

func (s *spyIsolator) Start(spec isolate.Spec) (isolate.Process, error) {
	p, err := s.Isolator.Start(spec)
	if err == nil {
		s.pid.Store(int64(p.PID()))
	}
	return p, err
}

// live es el programador unido a un juego (falso) de verdad. El reloj del programador y los
// reintentos los mueve la prueba; lo único real es el proceso.
type live struct {
	*Engine
	t       *testing.T
	opts    Options
	clock   *fakeClock
	timers  *manualTimers
	spy     *spyIsolator
	manager *instance.Manager
	backups *backup.Service
	inst    *instance.Instance
	id      string
}

func setupLive(t *testing.T, in instance.Input) *live {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "a.db"))
	must(t, err)
	t.Cleanup(func() { db.Close() })
	catalog, err := template.LoadCatalog(templates.FS)
	must(t, err)
	iso, err := isolate.New(isolate.Options{Confine: true})
	must(t, err)
	exe, err := os.Executable()
	must(t, err)
	log := slog.New(slog.DiscardHandler)
	l := &live{t: t, clock: &fakeClock{now: time.Now()}, timers: &manualTimers{}, spy: &spyIsolator{Isolator: iso}}
	l.manager, err = instance.NewManager(ctx, instance.Options{Store: db, Catalog: catalog, Isolator: l.spy, Installer: install.New(nil, ""),
		Log: log, DataDir: dir, Exe: exe, AfterFunc: l.timers.afterFunc})
	must(t, err)
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		l.manager.Shutdown(c)
	})
	tasks := task.NewRunner(log, l.manager.PublishTask)
	t.Cleanup(tasks.Shutdown)
	audit := func(string, string, string, string, error) {}
	l.backups, err = backup.New(backup.Options{Store: db, Manager: l.manager, Tasks: tasks, Log: log, Dir: filepath.Join(dir, "copias"), Audit: audit})
	must(t, err)
	l.opts = Options{Store: db, Actions: Live{Manager: l.manager, Backups: l.backups, Notifier: Notifier{Store: db, Sealer: fakeSealer("k")}}, Sealer: fakeSealer("k"), Clock: l.clock, Log: log, Audit: audit}
	l.open()

	in.Name, in.Template, in.Variables = ptr("Mundo"), ptr("testgame"), map[string]any{"bots": 0}
	v, err := l.manager.Create(ctx, in)
	must(t, err)
	l.id = v.ID
	l.inst, err = l.manager.Get(v.ID)
	must(t, err)
	l.until("instalada", func() bool { return l.inst.View().Install.Status == instance.InstallReady })
	return l
}

// open pone un programador nuevo sobre la misma base de datos, como al abrir Colmena.
func (l *live) open() {
	l.t.Helper()
	if l.Engine != nil {
		l.Shutdown()
	}
	l.Engine = New(l.opts)
	must(l.t, l.Load(ctx))
	l.manager.Observe(l.Handle)
	l.t.Cleanup(l.Engine.Shutdown)
}

func (l *live) until(what string, cond func() bool) {
	l.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			l.t.Fatalf("no llegó a: %s\n%+v\n%s", what, l.inst.View(), strings.Join(l.lines(""), "\n"))
		}
	}
}

func (l *live) start() {
	l.t.Helper()
	_, err := l.manager.Start(l.id)
	must(l.t, err)
	must(l.t, l.inst.AwaitReady(ctx))
}

func (l *live) add(name string, tr Trigger, steps ...Step) Schedule {
	l.t.Helper()
	s, err := l.Create(ctx, l.id, Input{Name: &name, Trigger: &tr, Steps: &steps})
	must(l.t, err)
	return s
}

// finished espera a que una tarea lleve n ejecuciones y la última haya acabado del todo.
func (l *live) finished(id string, n int) Run {
	l.t.Helper()
	var last Run
	l.until("ejecución terminada", func() bool {
		runs, err := l.Runs(ctx, id)
		must(l.t, err)
		s, err := l.Get(l.id, id)
		must(l.t, err)
		if len(runs) > n {
			l.t.Fatalf("se ejecutó de más: %+v", runs)
		}
		if len(runs) < n || s.Running {
			return false
		}
		last = runs[0]
		return last.FinishedAt != nil
	})
	return last
}

// lines son las líneas de la consola de un nivel, o todas.
func (l *live) lines(level string) []string {
	events, sub := l.inst.Subscribe(1000)
	sub.Cancel()
	var out []string
	for _, ev := range events {
		if ev.Line != nil && (level == "" || ev.Line.Level == level) {
			out = append(out, ev.Line.Text)
		}
	}
	return out
}

// said cuenta las líneas de la consola que terminan así.
func (l *live) said(end string) int {
	n := 0
	for _, line := range l.lines("") {
		if strings.HasSuffix(line, end) {
			n++
		}
	}
	return n
}

func (l *live) world() string {
	data, err := os.ReadFile(filepath.Join(l.inst.Dir(), "mundo", "partida.txt"))
	if err != nil {
		return err.Error()
	}
	return string(data)
}

// TestLiveInstance une el programador con un juego (falso) de verdad: avisa, copia y reinicia.
func TestLiveInstance(t *testing.T) {
	l := setupLive(t, instance.Input{})
	nightly, err := l.Create(ctx, l.id, Input{Name: ptr("Noche"), Trigger: &Trigger{Type: TriggerInterval, EveryS: 3600}, Steps: &[]Step{
		{Action: ActionStart}, {Action: ActionCommand, Command: "say", Args: map[string]any{"text": "Reinicio de {instance}"}}, {Action: ActionBackup}, {Action: ActionRestart},
	}})
	must(t, err)
	rescue, err := l.Create(ctx, l.id, Input{Name: ptr("Rescate"), Trigger: &Trigger{Type: TriggerEvent, Event: instance.EventCrashed}, Steps: &[]Step{{Action: ActionStart}}})
	must(t, err)
	l.clock.advance(time.Hour)
	l.tick()
	if run := l.finished(nightly.ID, 1); run.Status != RunOK || run.Step != 3 {
		t.Fatalf("%+v", run)
	}
	if got := l.inst.View(); got.State != instance.StateRunning || time.Since(*got.StartedAt) > 20*time.Second {
		t.Errorf("no quedó encendida: %+v", got)
	}
	list, err := l.backups.List(ctx, l.id)
	must(t, err)
	if len(list) != 1 || list[0].Reason != backup.ReasonScheduled || !list[0].Hot || list[0].User != systemUser || list[0].Name != "Noche" {
		t.Errorf("%+v", list)
	}
	starts, said := l.said("Servidor listo en el puerto 27500"), l.said("<Servidor> Reinicio de Mundo")
	if starts != 2 || said != 1 {
		t.Errorf("encendidos %d, mensajes %d", starts, said)
	}

	// Una caída real dispara la tarea de rescate.
	must(t, l.manager.Command(l.id, "crash"))
	if run := l.finished(rescue.ID, 1); run.Status != RunOK || run.Cause != string(instance.EventCrashed) {
		t.Errorf("%+v", run)
	}
	if !l.inst.Online() {
		t.Error("no se recuperó")
	}
	acts := l.Actions.(Live)
	must(t, acts.Start(ctx, l.id)) // ya encendida: nada que hacer
	must(t, acts.Stop(ctx, l.id))
	must(t, acts.Stop(ctx, l.id))
	if err := acts.Smart(ctx, l.id, "ana", restart.Options{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("sin servicio: %v", err)
	}
	acts.Restarts = restart.New(restart.Config{Servers: restart.Live{Manager: l.manager, Cycle: acts}, Log: slog.New(slog.DiscardHandler)})
	defer acts.Restarts.Shutdown()
	must(t, acts.Smart(ctx, l.id, "ana", restart.Options{Action: restart.ActionStop})) // ya apagada
	if err := acts.Command(ctx, l.id, "say x"); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	must(t, l.manager.Delete(ctx, l.id))
	if len(l.List(l.id)) != 0 {
		t.Error("quedaron tareas")
	}
	for _, err := range []error{acts.Start(ctx, l.id), acts.Backup(ctx, l.id, ""), second(acts.Instance(l.id))} {
		if !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%v", err)
		}
	}
}
