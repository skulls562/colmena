package schedule

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/templates"
)

var ctx = context.Background()

// fakeClock solo avanza cuando la prueba lo dice.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiting []waiter
}

type waiter struct {
	at time.Time
	c  chan time.Time
}

func (f *fakeClock) Now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now }

func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := make(chan time.Time, 1)
	f.waiting = append(f.waiting, waiter{f.now.Add(d), c})
	return c
}

func (f *fakeClock) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	f.waiting = slices.DeleteFunc(f.waiting, func(w waiter) bool {
		if w.at.After(f.now) {
			return false
		}
		w.c <- f.now
		return true
	})
}

func (f *fakeClock) sleepers() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.waiting) }

// fakeActions apunta lo que se le pide.
type fakeActions struct {
	tpl *template.Template

	mu    sync.Mutex
	calls []string
	loc   *time.Location
	fail  map[string]int // cuántas veces falla cada acción
	block chan struct{}  // si no es nil, Backup espera
	// canceled hace que Smart acabe como si alguien lo cancelara.
	canceled bool
}

func (f *fakeActions) do(ctx context.Context, name, detail string) error {
	f.mu.Lock()
	f.calls = append(f.calls, strings.TrimSpace(name+" "+detail))
	left := f.fail[name]
	f.fail[name] = max(0, left-1)
	block := f.block
	f.mu.Unlock()
	if left > 0 {
		return fault.Conflict("falló %s", name)
	}
	if name == "backup" && block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (f *fakeActions) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "|")
}

func (f *fakeActions) Instance(id string) (Target, error) {
	if id != "i" {
		return Target{}, fault.NotFound("la instancia no existe")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return Target{"Mundo", "ana", f.tpl, f.loc}, nil
}
func (f *fakeActions) Start(c context.Context, _ string) error   { return f.do(c, "start", "") }
func (f *fakeActions) Stop(c context.Context, _ string) error    { return f.do(c, "stop", "") }
func (f *fakeActions) Restart(c context.Context, _ string) error { return f.do(c, "restart", "") }
func (f *fakeActions) Smart(c context.Context, _, user string, o restart.Options) error {
	err := f.do(c, "smart", fmt.Sprintf("%s %+v", user, o))
	if f.canceled {
		return restart.ErrCanceled
	}
	return err
}
func (f *fakeActions) Backup(c context.Context, _, n string) error { return f.do(c, "backup", n) }
func (f *fakeActions) Command(c context.Context, _, l string) error {
	return f.do(c, "command", l)
}
func (f *fakeActions) Notify(c context.Context, w string, n Notice) error {
	return f.do(c, "notify", n.Event+": "+n.Message)
}

type fixture struct {
	*Engine
	t     *testing.T
	clock *fakeClock
	act   *fakeActions
	db    *store.Store
	mu    sync.Mutex
	audit []string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	must(t, err)
	must(t, db.SaveInstance(ctx, store.InstanceRecord{ID: "i", Config: []byte("{}")}))
	catalog, err := template.LoadCatalog(templates.FS)
	must(t, err)
	tpl, _ := catalog.Get("testgame")
	f := &fixture{t: t, db: db, clock: &fakeClock{now: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)},
		act: &fakeActions{tpl: tpl, loc: time.UTC, fail: map[string]int{}}}
	f.reopen()
	t.Cleanup(func() { f.Shutdown(); db.Close() })
	return f
}

// reopen simula apagar y volver a arrancar Colmena.
func (f *fixture) reopen() {
	f.t.Helper()
	if f.Engine != nil {
		f.Shutdown()
	}
	f.Engine = New(Options{Store: f.db, Sealer: fakeSealer("k"), Actions: f.act, Clock: f.clock, Log: slog.New(slog.DiscardHandler),
		Audit: func(user, action, _, detail string, _ error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.audit = append(f.audit, user+" "+action+" "+detail)
		}})
	must(f.t, f.Load(ctx))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func (f *fixture) add(tr Trigger, steps ...Step) Schedule {
	f.t.Helper()
	return f.addInput(Input{Name: ptr("Tarea"), Trigger: &tr, Steps: &steps})
}

func (f *fixture) addInput(in Input) Schedule {
	f.t.Helper()
	s, err := f.Create(ctx, "i", in)
	must(f.t, err)
	return s
}

func (f *fixture) runs(id string) []Run {
	f.t.Helper()
	runs, err := f.Runs(ctx, id)
	must(f.t, err)
	return runs
}

// idle espera a que ninguna tarea esté en marcha y devuelve las ejecuciones.
func (f *fixture) idle(id string, count int) []Run {
	f.t.Helper()
	f.until(func() bool {
		s, err := f.Get("i", id)
		runs := f.runs(id)
		return err == nil && !s.Running && len(runs) == count && runs[0].Status != RunRunning
	})
	return f.runs(id)
}

func (f *fixture) until(cond func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("tiempo agotado; acciones: %s", f.act.log())
		}
	}
}

func (f *fixture) pass(d time.Duration) { f.clock.advance(d); f.tick() }

var backupStep = Step{Action: ActionBackup}

func TestInterval(t *testing.T) {
	f := setup(t)
	s := f.add(Trigger{Type: TriggerInterval, EveryS: 600}, backupStep)
	if s.NextRunAt == nil || !s.NextRunAt.Equal(f.clock.Now().Add(10*time.Minute)) || !s.Enabled || s.Missed != MissedSkip || s.Retry.DelayS != defRetryDelay {
		t.Fatalf("%+v", s)
	}
	f.pass(9 * time.Minute)
	if f.act.log() != "" {
		t.Fatal("se adelantó")
	}
	f.pass(time.Minute)
	runs := f.idle(s.ID, 1)
	if runs[0].Status != RunOK || runs[0].Cause != TriggerInterval || runs[0].Attempts != 1 || runs[0].FinishedAt == nil {
		t.Errorf("%+v", runs[0])
	}
	// Renombrar no cambia la próxima; cambiar el disparador la cuenta desde ahora.
	f.pass(4 * time.Minute)
	got, err := f.Update(ctx, "i", s.ID, Input{Name: ptr("Otra")})
	must(t, err)
	if !got.NextRunAt.Equal(f.clock.Now().Add(6 * time.Minute)) {
		t.Errorf("renombrar movió la próxima ejecución a %v", got.NextRunAt)
	}
	got, _ = f.Update(ctx, "i", s.ID, Input{Trigger: &Trigger{Type: TriggerInterval, EveryS: 60}})
	if !got.NextRunAt.Equal(f.clock.Now().Add(time.Minute)) {
		t.Errorf("%v", got.NextRunAt)
	}
	got, _ = f.Update(ctx, "i", s.ID, Input{Enabled: ptr(false)})
	f.pass(time.Hour)
	if got.NextRunAt != nil || f.act.log() != "backup Tarea" {
		t.Errorf("desactivada: %v %s", got.NextRunAt, f.act.log())
	}
}

func TestCronUsesInstanceZone(t *testing.T) {
	f := setup(t)
	f.act.loc = zone(t, "America/Bogota")
	s := f.add(Trigger{Type: TriggerCron, Cron: "0 4 * * *"}, backupStep)
	if want := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC); !s.NextRunAt.Equal(want) {
		t.Fatalf("%v", s.NextRunAt)
	}
	// Cambiar la zona de la instancia recalcula sin tocar la tarea.
	f.act.mu.Lock()
	f.act.loc = time.UTC
	f.act.mu.Unlock()
	f.tick()
	if s, _ = f.Get("i", s.ID); !s.NextRunAt.Equal(time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("%v", s.NextRunAt)
	}
	f.clock.advance(16*time.Hour + 30*time.Second)
	f.tick()
	if runs := f.idle(s.ID, 1); runs[0].Cause != TriggerCron {
		t.Errorf("%+v", runs[0])
	}
}

func TestChainWaitsAndRetries(t *testing.T) {
	f := setup(t)
	f.act.fail["restart"] = 2
	s := f.addInput(Input{Name: ptr("Reinicio"), Trigger: &Trigger{Type: TriggerInterval, EveryS: 3600}, Retry: &Retry{MaxAttempts: 2, DelayS: 30}, Steps: &[]Step{
		{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "Reinicio de {instance} en 1 minuto"}},
		{Action: ActionWait, Seconds: 60}, {Action: ActionRestart}, {Action: ActionStop}, {Action: ActionStart},
	}})
	run, err := f.RunNow("i", s.ID, "admin")
	must(t, err)
	if run.Status != RunRunning || run.Cause != CauseManual || run.User != "admin" || run.ID == 0 {
		t.Errorf("%+v", run)
	}
	if _, err := f.RunNow("i", s.ID, "admin"); !fault.Is(err, fault.KindConflict) {
		t.Errorf("dos a la vez: %v", err)
	}
	for _, wait := range []time.Duration{60 * time.Second, 30 * time.Second, 30 * time.Second} {
		f.until(func() bool { return f.clock.sleepers() == 1 })
		f.clock.advance(wait - time.Second)
		time.Sleep(5 * time.Millisecond)
		if f.clock.sleepers() != 1 {
			t.Fatal("no esperó lo suficiente")
		}
		f.clock.advance(time.Second)
	}
	runs := f.idle(s.ID, 1)
	if want := "command say Reinicio de Mundo en 1 minuto|restart|restart|restart|stop|start"; f.act.log() != want || runs[0].Status != RunOK || runs[0].Step != 4 {
		t.Errorf("%s %+v", f.act.log(), runs[0])
	}
}

func TestFailureStopsTheChain(t *testing.T) {
	f := setup(t)
	f.act.fail["backup"] = 1
	s := f.add(Trigger{Type: TriggerInterval, EveryS: 60}, backupStep, Step{Action: ActionStop})
	f.pass(time.Minute)
	runs := f.idle(s.ID, 1)
	if runs[0].Status != RunFailed || runs[0].Error != "falló backup" || runs[0].Step != 0 || f.act.log() != "backup Tarea" {
		t.Errorf("%+v %s", runs[0], f.act.log())
	}
	if len(f.audit) != 1 || !strings.Contains(f.audit[0], "(programador) schedule.failed Tarea, paso 1") {
		t.Errorf("%v", f.audit)
	}
}

func TestSmartRestartStep(t *testing.T) {
	f := setup(t)
	s := f.addInput(Input{Name: ptr("Noche"), Trigger: &Trigger{Type: TriggerInterval, EveryS: 3600}, Retry: &Retry{MaxAttempts: 3, DelayS: 1}, Steps: &[]Step{
		{Action: ActionSmart}, {Action: ActionSmart, Restart: &restart.Options{Action: "stop", Mode: "when_empty", MaxWaitS: 600}},
	}})
	_, err := f.RunNow("i", s.ID, "ana")
	must(t, err)
	if runs := f.idle(s.ID, 1); runs[0].Status != RunOK || !strings.HasPrefix(f.act.log(), "smart ana {Action: Mode:") || !strings.Contains(f.act.log(), "|smart ana {Action:stop Mode:when_empty Seconds:0 MaxWaitS:600") {
		t.Errorf("%+v %s", runs, f.act.log())
	}
	// Si una persona lo cancela, no se vuelve a intentar.
	f.act.canceled = true
	before := f.act.log()
	f.pass(time.Hour)
	runs := f.idle(s.ID, 2)
	if runs[0].Status != RunFailed || runs[0].Attempts != 1 || runs[0].Error != "se canceló" || strings.Count(f.act.log(), "smart") != strings.Count(before, "smart")+1 {
		t.Errorf("%+v %s", runs[0], f.act.log())
	}
}

func TestNoOverlap(t *testing.T) {
	f := setup(t)
	f.act.block = make(chan struct{})
	s := f.add(Trigger{Type: TriggerInterval, EveryS: 60}, backupStep)
	f.pass(time.Minute)
	f.until(func() bool { return f.act.log() != "" })
	f.pass(time.Minute)
	f.until(func() bool { return len(f.runs(s.ID)) == 2 })
	if runs := f.runs(s.ID); runs[0].Status != RunSkipped || runs[1].Status != RunRunning {
		t.Errorf("%+v", runs)
	}
	close(f.act.block)
	f.until(func() bool { return f.runs(s.ID)[1].Status == RunOK })
	if f.act.log() != "backup Tarea" {
		t.Error(f.act.log())
	}
}

func TestDisableAndDeleteCancel(t *testing.T) {
	f := setup(t)
	f.act.block = make(chan struct{})
	s := f.add(Trigger{Type: TriggerInterval, EveryS: 60}, backupStep)
	_, err := f.RunNow("i", s.ID, "")
	must(t, err)
	_, err = f.Update(ctx, "i", s.ID, Input{Enabled: ptr(false)})
	must(t, err)
	if runs := f.idle(s.ID, 1); runs[0].Status != RunCanceled {
		t.Errorf("%+v", runs[0])
	}
	_, err = f.RunNow("i", s.ID, "") // desactivada, a mano sí
	must(t, err)
	_, err = f.Engine.Delete(ctx, "i", s.ID)
	must(t, err)
	f.until(func() bool { return len(f.runs(s.ID)) == 0 })
	for _, err := range []error{second(f.Engine.Delete(ctx, "i", s.ID)), second(f.Get("i", s.ID)), second(f.Update(ctx, "i", s.ID, Input{})), second(f.RunNow("i", s.ID, ""))} {
		if !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%v", err)
		}
	}
	f.Shutdown() // debe terminar: nada queda colgado
}

func second[T any](_ T, err error) error { return err }

func TestMissedRuns(t *testing.T) {
	for policy, want := range map[string]string{MissedSkip: "", MissedRun: "backup Tarea"} {
		f := setup(t)
		s := f.addInput(Input{Name: ptr("Tarea"), Trigger: &Trigger{Type: TriggerCron, Cron: "0 4 * * *"}, Steps: &[]Step{backupStep}, Missed: &policy})
		f.Shutdown()
		f.clock.advance(3*24*time.Hour + time.Hour) // tres madrugadas perdidas
		f.reopen()
		f.tick()
		runs := f.idle(s.ID, 1) // una sola, no tres
		if f.act.log() != want || runs[0].Cause != CauseMissed || (runs[0].Status == RunSkipped) != (policy == MissedSkip) {
			t.Errorf("%s: %s %+v", policy, f.act.log(), runs[0])
		}
		got, _ := f.Get("i", s.ID)
		if !got.NextRunAt.Equal(time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)) {
			t.Errorf("próxima: %v", got.NextRunAt)
		}
		f.reopen()
		f.tick()
		if len(f.runs(s.ID)) != 1 {
			t.Error("volvió a contar la misma ejecución perdida")
		}
	}
}

func TestReopenClosesOpenRuns(t *testing.T) {
	f := setup(t)
	s := f.add(Trigger{Type: TriggerInterval, EveryS: 600}, backupStep)
	_, err := f.db.AddRun(ctx, s.ID, toJSON(Run{Status: RunRunning}), keepRuns)
	must(t, err)
	f.reopen()
	if runs := f.runs(s.ID); runs[0].Status != RunCanceled || runs[0].FinishedAt == nil {
		t.Errorf("%+v", runs[0])
	}
	// Una plantilla que deja de admitir un paso desactiva la tarea en vez de ejecutarla.
	must(t, f.db.UpdateDoc(ctx, store.Schedules, s.ID, toJSON(stored{Schedule: Schedule{ID: s.ID, Name: "x", Enabled: true, Missed: MissedSkip,
		Trigger: Trigger{Type: TriggerInterval, EveryS: 60}, Steps: []Step{{Action: ActionCommand, Command: "retirado"}}}})))
	f.reopen()
	if got, _ := f.Get("i", s.ID); got.Enabled || got.NextRunAt != nil {
		t.Errorf("%+v", got)
	}
	must(t, f.db.UpdateDoc(ctx, store.Schedules, s.ID, []byte("{")))
	if err := New(f.Options).Load(ctx); err == nil {
		t.Error("cargó una tarea dañada")
	}
}

func TestEvents(t *testing.T) {
	f := setup(t)
	hook, err := f.CreateWebhook(ctx, "ana", WebhookInput{Name: "Discord", URL: "https://discord.example/api/webhooks/1/clave"})
	must(t, err)
	join := f.add(Trigger{Type: TriggerEvent, Event: instance.EventJoin, CooldownS: 10},
		Step{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "Hola {player}"}},
		Step{Action: ActionNotify, Webhook: hook.ID, Message: "{player} entró en {instance} ({schedule}): {line}"})
	line := f.add(Trigger{Type: TriggerEvent, Event: instance.EventLine, Pattern: `sin memoria \d+`}, Step{Action: ActionRestart})
	if join.NextRunAt != nil {
		t.Error("un suceso no tiene próxima hora")
	}
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventJoin, Player: "{line}", Text: "x entró"})
	f.idle(join.ID, 1)
	if want := "command say Hola line|notify player_join: {line} entró en Mundo (Tarea): x entró"; f.act.log() != want {
		t.Errorf("%s", f.act.log())
	}
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventJoin, Player: "Ana"}) // aún en espera
	f.Handle(instance.Event{Instance: "otra", Kind: instance.EventJoin, Player: "Ana"})
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventLine, Text: "todo bien"})
	f.clock.advance(11 * time.Second)
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventJoin, Player: "Ana"})
	f.idle(join.ID, 2)
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventLine, Text: "se quedó sin memoria 5"})
	f.idle(line.ID, 1)
	if strings.Count(f.act.log(), "command") != 2 || strings.Count(f.act.log(), "restart") != 1 {
		t.Error(f.act.log())
	}
	// Un nombre que no cumple las reglas del parámetro no llega a la consola.
	bad := f.add(Trigger{Type: TriggerEvent, Event: instance.EventLeave}, Step{Action: ActionCommand, Command: "join", Args: map[string]any{"player": "{player}"}})
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventLeave, Player: "a; op yo"})
	if runs := f.idle(bad.ID, 1); runs[0].Status != RunFailed || strings.Contains(f.act.log(), "op yo") {
		t.Errorf("%+v", runs[0])
	}
	_, err = f.DeleteWebhook(ctx, "ana", hook.ID)
	if !fault.Is(err, fault.KindConflict) {
		t.Errorf("borró un aviso en uso: %v", err)
	}
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventDeleted})
	if len(f.List("i")) != 0 {
		t.Error("quedaron tareas de una instancia borrada")
	}
	if _, err := f.DeleteWebhook(ctx, "ana", hook.ID); err != nil {
		t.Error(err)
	}
	if _, err := f.DeleteWebhook(ctx, "ana", hook.ID); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
}

func TestValidation(t *testing.T) {
	f := setup(t)
	ok := Trigger{Type: TriggerInterval, EveryS: 60}
	one := &[]Step{backupStep}
	name := ptr("x")
	step := func(s Step) Input { return Input{Name: name, Trigger: &ok, Steps: &[]Step{s}} }
	trigger := func(tr Trigger) Input { return Input{Name: name, Trigger: &tr, Steps: one} }
	cases := []struct {
		field string
		in    Input
	}{
		{"trigger", Input{Name: name, Steps: one}}, {"name", Input{Trigger: &ok, Steps: one}}, {"name", Input{Name: ptr(strings.Repeat("a", 61)), Trigger: &ok, Steps: one}},
		{"steps", Input{Name: name, Trigger: &ok}}, {"steps", Input{Name: name, Trigger: &ok, Steps: ptr(slices.Repeat(*one, 21))}},
		{"missed", Input{Name: name, Trigger: &ok, Steps: one, Missed: ptr("x")}}, {"retry", Input{Name: name, Trigger: &ok, Steps: one, Retry: &Retry{MaxAttempts: 6}}},
		{"trigger.type", trigger(Trigger{Type: "x"})}, {"trigger.every_s", trigger(Trigger{Type: TriggerInterval, EveryS: 59})},
		{"trigger", trigger(Trigger{Type: TriggerInterval, EveryS: 60, Cron: "x"})}, {"trigger", trigger(Trigger{Type: TriggerCron, EveryS: 60})},
		{"trigger.cron", trigger(Trigger{Type: TriggerCron, Cron: "mal"})}, {"trigger", trigger(Trigger{Type: TriggerEvent, EveryS: 5})},
		{"trigger.event", trigger(Trigger{Type: TriggerEvent, Event: "deleted"})}, {"trigger.cooldown_s", trigger(Trigger{Type: TriggerEvent, Event: "ready", CooldownS: 1})},
		{"trigger.pattern", trigger(Trigger{Type: TriggerEvent, Event: "ready", Pattern: "x"})}, {"trigger.pattern", trigger(Trigger{Type: TriggerEvent, Event: "console"})},
		{"trigger.pattern", trigger(Trigger{Type: TriggerEvent, Event: "console", Pattern: "("})}, {"trigger.pattern", trigger(Trigger{Type: TriggerEvent, Event: "console", Pattern: "a*"})},
		{"steps.action", step(Step{Action: "rm"})}, {"steps.seconds", step(Step{Action: ActionWait, Seconds: 3601})}, {"steps.command", step(Step{Action: ActionStop, Command: "say"})},
		// Lista cerrada: ni un comando fuera de ella, ni texto libre, ni saltos de línea.
		{"steps.command", step(Step{Action: ActionCommand, Command: "crash"})}, {"steps.command", step(Step{Action: ActionCommand, Command: "say hola"})},
		{"steps.args.text", step(Step{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "a\nstop"}})},
		{"steps.args.otro", step(Step{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "a", "otro": "b"}})},
		{"steps.args", step(Step{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "{player}"}})},
		{"steps.webhook", step(Step{Action: ActionNotify, Webhook: "nada", Message: "x"})},
		{"steps.restart", step(Step{Action: ActionRestart, Restart: &restart.Options{}})}, {"steps.restart.seconds", step(Step{Action: ActionSmart, Restart: &restart.Options{Seconds: 1}})},
		{"steps.restart.action", step(Step{Action: ActionSmart, Restart: &restart.Options{Action: "update"}})}, {"steps.seconds", step(Step{Action: ActionSmart, Seconds: 5})},
	}
	for i, c := range cases {
		_, err := f.Create(ctx, "i", c.in)
		if e, ok := fault.As(err); !ok || e.Kind != fault.KindInvalid || e.Field != c.field {
			t.Errorf("caso %d: %v (%+v); quería %s", i, err, e, c.field)
		}
	}
	if _, err := f.Create(ctx, "nada", Input{Name: name, Trigger: &ok, Steps: one}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	for range maxSchedules {
		f.add(ok, backupStep)
	}
	if _, err := f.Create(ctx, "i", Input{Name: name, Trigger: &ok, Steps: one}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("sin límite de tareas: %v", err)
	}
}

func TestLoopAndClosedEngine(t *testing.T) {
	f := setup(t)
	s := f.add(Trigger{Type: TriggerInterval, EveryS: 60}, backupStep)
	f.Run()
	for range 61 {
		f.until(func() bool { return f.clock.sleepers() == 1 })
		f.clock.advance(time.Second)
	}
	f.idle(s.ID, 1)
	f.Shutdown()
	if _, err := f.RunNow("i", s.ID, ""); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	f.Handle(instance.Event{Instance: "i", Kind: instance.EventReady})
	var real realClock
	if real.Now().IsZero() || real.After(0) == nil {
		t.Error("reloj real")
	}
}
