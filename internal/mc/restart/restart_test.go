package restart

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
)

var ctx = context.Background()

// world es un servidor de mentira con su propio reloj, que solo avanza cuando el servicio duerme.
type world struct {
	mu     sync.Mutex
	start  time.Time
	now    time.Time
	state  instance.State
	people func(second int) int
	// at son cosas que pasan al llegar a un segundo. Se llaman sin mu.
	at map[int]func()

	log      []string
	stopErr  error
	startErr error
	hold     chan struct{} // si no es nil, Stop espera
}

func (w *world) second() int { return int(w.now.Sub(w.start) / time.Second) }

func (w *world) Now() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now }

func (w *world) After(d time.Duration) <-chan time.Time {
	w.mu.Lock()
	from := w.second()
	w.now = w.now.Add(d)
	var due []func()
	for s := from + 1; s <= w.second(); s++ {
		if fn := w.at[s]; fn != nil {
			due = append(due, fn)
		}
	}
	now := w.now
	w.mu.Unlock()
	for _, fn := range due {
		fn()
	}
	c := make(chan time.Time, 1)
	c <- now
	return c
}

func (w *world) note(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.log = append(w.log, fmt.Sprintf("%d:", w.second())+fmt.Sprintf(format, args...))
}

func (w *world) set(s instance.State) { w.mu.Lock(); defer w.mu.Unlock(); w.state = s }

func (w *world) State(id string) (instance.State, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if id != "i" {
		return "", fault.NotFound("la instancia no existe")
	}
	return w.state, nil
}

func (w *world) Players(context.Context, string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.people(w.second())
}

func (w *world) Announce(_, text string) error { w.note("%s", text); return nil }

func (w *world) Stop(ctx context.Context, _ string) error {
	if w.hold != nil {
		select {
		case <-w.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	w.note("stop")
	if w.stopErr != nil {
		return w.stopErr
	}
	w.set(instance.StateStopped)
	return nil
}

func (w *world) Start(context.Context, string) error {
	w.note("start")
	if w.startErr != nil {
		return w.startErr
	}
	w.set(instance.StateRunning)
	return nil
}

type fixture struct {
	*Service
	w      *world
	mu     sync.Mutex
	phases []string
	audit  []string
}

func setup(t *testing.T, people func(second int) int) *fixture {
	t.Helper()
	at := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	f := &fixture{w: &world{start: at, now: at, state: instance.StateRunning, people: people, at: map[int]func(){}}}
	f.Service = New(Config{Servers: f.w, Log: slog.New(slog.DiscardHandler), After: f.w.After, Now: f.w.Now,
		Publish: func(_ string, o Operation) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if n := len(f.phases); n == 0 || f.phases[n-1] != string(o.Phase) {
				f.phases = append(f.phases, string(o.Phase))
			}
		},
		Audit: func(user, action, target, detail string, _ error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.audit = append(f.audit, strings.Join([]string{user, action, target, detail}, " "))
		}})
	t.Cleanup(f.Shutdown)
	return f
}

func always(n int) func(int) int { return func(int) int { return n } }

func (f *fixture) story() string {
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	return strings.Join(f.w.log, "|")
}
func (f *fixture) path() string { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.phases, " ") }

func TestCountdownWarnsAndRestarts(t *testing.T) {
	f := setup(t, always(2))
	if err := f.Do(ctx, "i", "ana", Options{Seconds: 70}); err != nil {
		t.Fatal(err)
	}
	want := "0:El servidor se reinicia en 1 minuto y 10 segundos|10:El servidor se reinicia en 1 minuto|40:El servidor se reinicia en 30 segundos|60:El servidor se reinicia en 10 segundos|" +
		"65:El servidor se reinicia en 5 segundos|66:El servidor se reinicia en 4 segundos|67:El servidor se reinicia en 3 segundos|68:El servidor se reinicia en 2 segundos|69:El servidor se reinicia en 1 segundo|70:stop|70:start"
	if got := f.story(); got != want {
		t.Errorf("%s", got)
	}
	if got := f.path(); got != "countdown stopping starting done" {
		t.Error(got)
	}
	o, ok := f.Current("i")
	if !ok || o.Phase != PhaseDone || o.FinishedAt == nil || o.User != "ana" || o.Players != 2 || o.Until != nil || o.Cancelable() {
		t.Errorf("%+v", o)
	}
	if len(f.audit) != 1 || f.audit[0] != "ana minecraft.restart_end i restart: done" {
		t.Errorf("%q", f.audit)
	}
}

func TestCountdownIsShorterWithoutPeople(t *testing.T) {
	f := setup(t, always(0))
	if err := f.Do(ctx, "i", "ana", Options{Action: ActionStop, Seconds: 60}); err != nil || f.story() != "0:stop" {
		t.Errorf("vacío no espera: %v, %s", err, f.story())
	}
	// Se van a mitad: se comprueba dos veces antes de adelantarse.
	f = setup(t, func(s int) int { return max(0, 12-s) })
	if err := f.Do(ctx, "i", "ana", Options{Action: ActionStop, Seconds: 60}); err != nil || f.story() != "0:El servidor se apaga en 1 minuto|20:stop" {
		t.Errorf("%v, %s", err, f.story())
	}
	f = setup(t, always(0))
	if err := f.Do(ctx, "i", "ana", Options{Action: ActionStop, Seconds: 5, AlwaysCount: true}); err != nil || !strings.HasSuffix(f.story(), "4:El servidor se apaga en 1 segundo|5:stop") {
		t.Errorf("%v, %s", err, f.story())
	}
}

func TestWhenEmpty(t *testing.T) {
	// Alguien se reconecta a los pocos segundos: aún no está vacío.
	f := setup(t, func(s int) int {
		if s < 100 || s == 105 {
			return 1
		}
		return 0
	})
	if err := f.Do(ctx, "i", "ana", Options{Mode: ModeWhenEmpty}); err != nil || f.story() != "115:stop|115:start" {
		t.Errorf("%v, %s", err, f.story())
	}
	if f.path() != "waiting stopping starting done" {
		t.Error(f.path())
	}

	f = setup(t, always(3))
	if err := f.Do(ctx, "i", "ana", Options{Mode: ModeWhenEmpty, MaxWaitS: 60, Seconds: 5}); err != nil || !strings.HasPrefix(f.story(), "60:El servidor se reinicia en 5 segundos|") || !strings.HasSuffix(f.story(), "65:stop|65:start") {
		t.Errorf("%v, %s", err, f.story())
	}

	f = setup(t, always(3))
	err := f.Do(ctx, "i", "ana", Options{Mode: ModeWhenEmpty, MaxWaitS: 60, OnTimeout: TimeoutCancel})
	if o, _ := f.Current("i"); !fault.Is(err, fault.KindConflict) || f.story() != "" || o.Phase != PhaseFailed || !strings.Contains(o.Error, "seguía habiendo gente") {
		t.Errorf("%v, %s, %+v", err, f.story(), o)
	}
}

func TestCancel(t *testing.T) {
	f := setup(t, always(1))
	reached := make(chan struct{})
	resume := make(chan struct{})
	f.w.at[20] = func() { close(reached); <-resume }
	o, err := f.Begin("i", "ana", Options{Seconds: 60})
	if err != nil || o.Phase != PhaseCountdown || o.Until == nil || o.FinishedAt != nil {
		t.Fatalf("%+v, %v", o, err)
	}
	<-reached
	if _, err := f.Begin("i", "eva", Options{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("dos a la vez: %v", err)
	}
	go func() { time.Sleep(20 * time.Millisecond); close(resume) }()
	o, err = f.Cancel("i")
	if err != nil || o.Phase != PhaseCanceled {
		t.Fatalf("%+v, %v", o, err)
	}
	if got := f.story(); strings.Contains(got, "stop") || !strings.HasSuffix(got, "Falsa alarma: el servidor ya no se reinicia") {
		t.Error(got)
	}
	if _, err := f.Cancel("i"); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := f.Cancel("otra"); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	// Y se puede volver a empezar.
	if err := f.Do(ctx, "i", "ana", Options{Seconds: 5}); err != nil {
		t.Error(err)
	}
	f.Forget("i")
	if _, ok := f.Current("i"); ok {
		t.Error("debía olvidarla")
	}
}

func TestTooLateToCancel(t *testing.T) {
	f := setup(t, always(0))
	f.w.hold = make(chan struct{})
	if _, err := f.Begin("i", "ana", Options{}); err != nil {
		t.Fatal(err)
	}
	for o, _ := f.Current("i"); o.Phase != PhaseStopping; o, _ = f.Current("i") {
		time.Sleep(time.Millisecond)
	}
	if _, err := f.Cancel("i"); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	close(f.w.hold)
	for o, _ := f.Current("i"); o.FinishedAt == nil; o, _ = f.Current("i") {
		time.Sleep(time.Millisecond)
	}
	if f.story() != "0:stop|0:start" {
		t.Error(f.story())
	}
}

func TestServerGoesAwayMeanwhile(t *testing.T) {
	for _, o := range []Options{{Seconds: 60}, {Mode: ModeWhenEmpty}} {
		f := setup(t, always(1))
		f.w.at[25] = func() { f.w.set(instance.StateStopped) }
		err := f.Do(ctx, "i", "ana", o)
		got, _ := f.Current("i")
		if !fault.Is(err, fault.KindConflict) || got.Phase != PhaseCanceled || got.Error == "" || strings.Contains(f.story(), "start") {
			t.Errorf("%v, %+v, %s", err, got, f.story())
		}
	}
}

func TestDoWithTheServerOff(t *testing.T) {
	f := setup(t, always(0))
	f.w.set(instance.StateStopped)
	if err := f.Do(ctx, "i", "ana", Options{Action: ActionStop}); err != nil || f.story() != "" {
		t.Errorf("%v, %s", err, f.story())
	}
	if err := f.Do(ctx, "i", "ana", Options{}); err != nil || f.story() != "0:start" {
		t.Errorf("%v, %s", err, f.story())
	}
	f.w.set(instance.StateStarting)
	if err := f.Do(ctx, "i", "ana", Options{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
	if err := f.Do(ctx, "otra", "ana", Options{}); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("%v", err)
	}
	if err := f.Do(ctx, "i", "ana", Options{Action: "x"}); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("%v", err)
	}
}

func TestDoStopsWithItsContext(t *testing.T) {
	f := setup(t, always(1))
	c, cancel := context.WithCancel(ctx)
	f.w.at[10] = cancel
	err := f.Do(c, "i", "ana", Options{Seconds: 600})
	if o, _ := f.Current("i"); !errors.Is(err, context.Canceled) || o.Phase != PhaseCanceled || strings.Contains(f.story(), "stop") {
		t.Errorf("%v, %+v, %s", err, o, f.story())
	}
}

func TestFailures(t *testing.T) {
	f := setup(t, always(0))
	f.w.stopErr = fault.Conflict("no se dejó")
	if err := f.Do(ctx, "i", "ana", Options{}); !fault.Is(err, fault.KindConflict) || f.story() != "0:stop" {
		t.Errorf("%v, %s", err, f.story())
	}
	f = setup(t, always(0))
	f.w.startErr = errors.New("detalle interno")
	if o, err := (Operation{}), f.Do(ctx, "i", "ana", Options{}); err == nil {
		t.Errorf("%+v", o)
	}
	if o, _ := f.Current("i"); o.Phase != PhaseFailed || strings.Contains(o.Error, "detalle interno") {
		t.Errorf("%+v", o)
	}
}

func TestUpdate(t *testing.T) {
	f := setup(t, always(0))
	if _, err := f.Begin("i", "ana", Options{Action: ActionUpdate}); !fault.Is(err, fault.KindInvalid) {
		t.Errorf("sin quien actualice: %v", err)
	}
	f.Update = func(_ context.Context, id, user string) error { f.w.note("update %s %s", id, user); return nil }
	if err := f.Do(ctx, "i", "ana", Options{Action: ActionUpdate}); err != nil || f.story() != "0:stop|0:update i ana|0:start" || !strings.HasSuffix(f.path(), "stopping updating starting done") {
		t.Errorf("%v, %s, %s", err, f.story(), f.path())
	}
	// Si falla, el servidor vuelve a encenderse igual y se cuenta el fallo.
	f.Update = func(context.Context, string, string) error { return fault.Conflict("no hay versión") }
	err := f.Do(ctx, "i", "ana", Options{Action: ActionUpdate})
	if o, _ := f.Current("i"); err == nil || o.Phase != PhaseFailed || o.Error != "no hay versión" || !strings.HasSuffix(f.story(), "stop|0:start") {
		t.Errorf("%v, %+v, %s", err, o, f.story())
	}
}

func TestShutdown(t *testing.T) {
	f := setup(t, always(1))
	reached := make(chan struct{})
	f.w.at[7] = func() { close(reached); <-f.ctx.Done() }
	if _, err := f.Begin("i", "ana", Options{Seconds: 60}); err != nil {
		t.Fatal(err)
	}
	<-reached
	f.Shutdown()
	if strings.Contains(f.story(), "Falsa alarma") || strings.Contains(f.story(), "stop") {
		t.Error(f.story())
	}
	if _, err := f.Begin("i", "ana", Options{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("%v", err)
	}
}

func TestOptions(t *testing.T) {
	o, err := Options{}.Clean()
	if err != nil || o != (Options{Action: "restart", Mode: "countdown", Seconds: 60}) {
		t.Errorf("%+v, %v", o, err)
	}
	o, err = Options{Mode: "when_empty"}.Clean()
	if err != nil || o != (Options{Action: "restart", Mode: "when_empty", Seconds: 60, MaxWaitS: 3600, OnTimeout: "force"}) {
		t.Errorf("%+v, %v", o, err)
	}
	for field, bad := range map[string]Options{
		"action": {Action: "kill"}, "mode": {MaxWaitS: 60}, "seconds": {Seconds: 4}, "max_wait_s": {Mode: "when_empty", MaxWaitS: 1}, "on_timeout": {Mode: "when_empty", OnTimeout: "x"},
		"always_count": {Mode: "when_empty", AlwaysCount: true},
	} {
		_, err := bad.Clean()
		if e, ok := fault.As(err); !ok || e.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	for _, bad := range []Options{{Seconds: 3601}, {Seconds: -1}, {Mode: "x"}, {OnTimeout: "force"}, {Mode: "when_empty", MaxWaitS: 90000}} {
		if _, err := bad.Clean(); err == nil {
			t.Errorf("%+v", bad)
		}
	}
	if remaining(3600) != "60 minutos" || remaining(61) != "1 minuto y 1 segundo" {
		t.Error(remaining(3600), remaining(61))
	}
	if !slices.IsSortedFunc(marks, func(a, b int) int { return b - a }) {
		t.Error("los avisos van de más a menos")
	}
}
